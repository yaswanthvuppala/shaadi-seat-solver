package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"shaadi-seating-solver/internal/domain"
)

const maxRequestBodyBytes = 16 << 20 // 16 MiB (supports 2,000+ guest imports safely)

type apiErrorEnvelope struct {
	Error apiErrorDetail `json:"error"`
}

type apiErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, message, field string) {
	writeJSON(w, status, apiErrorEnvelope{
		Error: apiErrorDetail{
			Code:    code,
			Message: message,
			Field:   field,
		},
	})
}

func writeServiceError(w http.ResponseWriter, err error) {
	var valErr *domain.ValidationError
	if errors.As(err, &valErr) {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", valErr.Message, valErr.Field)
		return
	}

	var verErr *domain.VersionConflictError
	if errors.As(err, &verErr) {
		writeError(w, http.StatusConflict, "VERSION_CONFLICT", verErr.Error(), "expectedVersion")
		return
	}

	var infErr *domain.InfeasibleError
	if errors.As(err, &infErr) {
		reasons := make([]string, 0, len(infErr.Report.Errors))
		for _, issue := range infErr.Report.Errors {
			reasons = append(reasons, issue.Message)
		}
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": apiErrorDetail{
				Code:    "INFEASIBLE",
				Message: infErr.Error(),
			},
			"infeasibilityReasons": reasons,
			"validation":           infErr.Report,
		})
		return
	}

	switch {
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, "NOT_FOUND", err.Error(), "")
	case errors.Is(err, domain.ErrAlreadyExists):
		writeError(w, http.StatusConflict, "ALREADY_EXISTS", err.Error(), "")
	case errors.Is(err, domain.ErrInfeasible):
		writeError(w, http.StatusUnprocessableEntity, "INFEASIBLE", err.Error(), "")
	case errors.Is(err, domain.ErrValidation):
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error(), "")
	default:
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error", "")
	}
}

// readJSON decodes a single JSON object from r.Body with strict size and syntax checks.
// Returns nil without error if allowEmpty is true and body is completely empty.
func readJSON(w http.ResponseWriter, r *http.Request, dst any, allowEmpty bool) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	defer r.Body.Close()

	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) && allowEmpty {
			return nil
		}
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return &httpDecodeError{
				status:  http.StatusRequestEntityTooLarge,
				code:    "PAYLOAD_TOO_LARGE",
				message: fmt.Sprintf("request body exceeds %d bytes", maxBytesErr.Limit),
			}
		}
		var syntaxErr *json.SyntaxError
		if errors.As(err, &syntaxErr) {
			return &httpDecodeError{
				status:  http.StatusBadRequest,
				code:    "INVALID_JSON",
				message: fmt.Sprintf("malformed JSON at byte offset %d", syntaxErr.Offset),
			}
		}
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) {
			return &httpDecodeError{
				status:  http.StatusBadRequest,
				code:    "INVALID_FIELD_TYPE",
				message: fmt.Sprintf("invalid type for field %q (expected %s)", typeErr.Field, typeErr.Type),
				field:   typeErr.Field,
			}
		}
		if errors.Is(err, io.EOF) {
			return &httpDecodeError{
				status:  http.StatusBadRequest,
				code:    "EMPTY_BODY",
				message: "request body must contain a JSON object",
			}
		}
		return &httpDecodeError{
			status:  http.StatusBadRequest,
			code:    "INVALID_JSON",
			message: err.Error(),
		}
	}

	// Ensure there is no trailing non-whitespace garbage after the JSON payload.
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return &httpDecodeError{
			status:  http.StatusBadRequest,
			code:    "INVALID_JSON",
			message: "request body must contain a single JSON value",
		}
	}

	return nil
}

type httpDecodeError struct {
	status  int
	code    string
	message string
	field   string
}

func (e *httpDecodeError) Error() string {
	return e.message
}

func writeDecodeError(w http.ResponseWriter, err error) {
	var decErr *httpDecodeError
	if errors.As(err, &decErr) {
		writeError(w, decErr.status, decErr.code, decErr.message, decErr.field)
		return
	}
	writeError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error(), "")
}

// parseIfMatchVersion extracts an optional optimistic version from the If-Match header (e.g. `"3"` or `3`).
func parseIfMatchVersion(r *http.Request) (*int, error) {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	if raw == "" || raw == "*" {
		return nil, nil
	}
	raw = strings.TrimPrefix(raw, "W/")
	raw = strings.Trim(raw, `"`)
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return nil, &domain.ValidationError{
			Field:   "If-Match",
			Message: fmt.Sprintf("invalid version header %q", raw),
		}
	}
	return &v, nil
}
