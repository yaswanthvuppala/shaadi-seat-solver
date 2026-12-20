package api

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"shaadi-seating-solver/internal/domain"
	"shaadi-seating-solver/internal/service"
)

// Handler exposes HTTP endpoints backed by PlanService using stdlib net/http only.
type Handler struct {
	svc *service.PlanService
}

// NewHandler creates an HTTP Handler wired to the PlanService.
func NewHandler(svc *service.PlanService) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) handleHealth(w http.ResponseWriter, _ *http.Request) {
	info := h.svc.RuntimeInfo()
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"service":        "shaadi-seating-solver",
		"storeMode":      info.StoreMode,
		"notesProvider":  info.NotesProvider,
		"awsRegion":      info.AWSRegion,
		"bedrockModelId": info.BedrockModelID,
		"time":           time.Now().UTC(),
	})
}

func (h *Handler) handleCreatePlan(w http.ResponseWriter, r *http.Request) {
	var req service.CreatePlanRequest
	if err := readJSON(w, r, &req, false); err != nil {
		writeDecodeError(w, err)
		return
	}

	plan, err := h.svc.CreatePlan(r.Context(), req)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	w.Header().Set("Location", fmt.Sprintf("/api/plans/%s", plan.ID))
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, plan.Version))
	writeJSON(w, http.StatusCreated, plan)
}

func (h *Handler) handleListPlans(w http.ResponseWriter, r *http.Request) {
	plans, err := h.svc.ListPlans(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"plans": plans,
		"count": len(plans),
	})
}

func (h *Handler) handleGetPlan(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	plan, err := h.svc.GetPlan(r.Context(), planID)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, plan.Version))
	writeJSON(w, http.StatusOK, plan)
}

func (h *Handler) handleUpdatePlan(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	var req service.UpdatePlanRequest
	if err := readJSON(w, r, &req, false); err != nil {
		writeDecodeError(w, err)
		return
	}
	if req.ExpectedVersion == nil {
		hdrVer, err := parseIfMatchVersion(r)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		req.ExpectedVersion = hdrVer
	}
	plan, err := h.svc.UpdatePlan(r.Context(), planID, req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, plan.Version))
	writeJSON(w, http.StatusOK, plan)
}

func (h *Handler) handleDeletePlan(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	if err := h.svc.DeletePlan(r.Context(), planID); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleAddGuest(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	var guest domain.Guest
	if err := readJSON(w, r, &guest, false); err != nil {
		writeDecodeError(w, err)
		return
	}
	expectedVer, err := parseIfMatchVersion(r)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	plan, added, err := h.svc.AddGuests(r.Context(), planID, service.BulkGuestsRequest{
		ExpectedVersion: expectedVer,
		Guests:          []domain.Guest{guest},
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, plan.Version))
	writeJSON(w, http.StatusCreated, map[string]any{
		"guest": added[0],
		"plan":  plan,
	})
}

func (h *Handler) handleAddGuestsBulk(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	var req service.BulkGuestsRequest
	if err := readJSON(w, r, &req, false); err != nil {
		writeDecodeError(w, err)
		return
	}
	if req.ExpectedVersion == nil {
		hdrVer, err := parseIfMatchVersion(r)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		req.ExpectedVersion = hdrVer
	}
	plan, added, err := h.svc.AddGuests(r.Context(), planID, req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, plan.Version))
	writeJSON(w, http.StatusCreated, map[string]any{
		"added": added,
		"count": len(added),
		"plan":  plan,
	})
}

func (h *Handler) handleUpdateGuest(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	guestID := r.PathValue("guestId")
	var guest domain.Guest
	if err := readJSON(w, r, &guest, false); err != nil {
		writeDecodeError(w, err)
		return
	}
	expectedVer, err := parseIfMatchVersion(r)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	plan, saved, err := h.svc.UpdateGuest(r.Context(), planID, guestID, guest, expectedVer)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, plan.Version))
	writeJSON(w, http.StatusOK, map[string]any{
		"guest": saved,
		"plan":  plan,
	})
}

func (h *Handler) handleDeleteGuest(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	guestID := r.PathValue("guestId")
	expectedVer, err := parseIfMatchVersion(r)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	plan, err := h.svc.DeleteGuest(r.Context(), planID, guestID, expectedVer)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, plan.Version))
	writeJSON(w, http.StatusOK, plan)
}

func (h *Handler) handleAddGroup(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	var req service.CreateGroupRequest
	if err := readJSON(w, r, &req, false); err != nil {
		writeDecodeError(w, err)
		return
	}
	if req.ExpectedVersion == nil {
		hdrVer, err := parseIfMatchVersion(r)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		req.ExpectedVersion = hdrVer
	}
	plan, saved, err := h.svc.AddGroup(r.Context(), planID, req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, plan.Version))
	writeJSON(w, http.StatusCreated, map[string]any{
		"group": saved,
		"plan":  plan,
	})
}

func (h *Handler) handleUpdateGroup(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	groupID := r.PathValue("groupId")
	var grp domain.Group
	if err := readJSON(w, r, &grp, false); err != nil {
		writeDecodeError(w, err)
		return
	}
	expectedVer, err := parseIfMatchVersion(r)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	plan, saved, err := h.svc.UpdateGroup(r.Context(), planID, groupID, grp, expectedVer)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, plan.Version))
	writeJSON(w, http.StatusOK, map[string]any{
		"group": saved,
		"plan":  plan,
	})
}

func (h *Handler) handleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	groupID := r.PathValue("groupId")
	expectedVer, err := parseIfMatchVersion(r)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	plan, err := h.svc.DeleteGroup(r.Context(), planID, groupID, expectedVer)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, plan.Version))
	writeJSON(w, http.StatusOK, plan)
}

func (h *Handler) handleAddTable(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	var tbl domain.Table
	if err := readJSON(w, r, &tbl, false); err != nil {
		writeDecodeError(w, err)
		return
	}
	expectedVer, err := parseIfMatchVersion(r)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	plan, saved, err := h.svc.AddTable(r.Context(), planID, tbl, expectedVer)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, plan.Version))
	writeJSON(w, http.StatusCreated, map[string]any{
		"table": saved,
		"plan":  plan,
	})
}

func (h *Handler) handleUpdateTable(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	tableID := r.PathValue("tableId")
	var tbl domain.Table
	if err := readJSON(w, r, &tbl, false); err != nil {
		writeDecodeError(w, err)
		return
	}
	expectedVer, err := parseIfMatchVersion(r)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	plan, saved, err := h.svc.UpdateTable(r.Context(), planID, tableID, tbl, expectedVer)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, plan.Version))
	writeJSON(w, http.StatusOK, map[string]any{
		"table": saved,
		"plan":  plan,
	})
}

func (h *Handler) handleDeleteTable(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	tableID := r.PathValue("tableId")
	expectedVer, err := parseIfMatchVersion(r)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	plan, err := h.svc.DeleteTable(r.Context(), planID, tableID, expectedVer)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, plan.Version))
	writeJSON(w, http.StatusOK, plan)
}

func (h *Handler) handleAddConstraint(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	var c domain.Constraint
	if err := readJSON(w, r, &c, false); err != nil {
		writeDecodeError(w, err)
		return
	}
	expectedVer, err := parseIfMatchVersion(r)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	plan, saved, err := h.svc.AddConstraint(r.Context(), planID, c, expectedVer)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, plan.Version))
	writeJSON(w, http.StatusCreated, map[string]any{
		"constraint": saved,
		"plan":       plan,
	})
}

func (h *Handler) handleUpdateConstraint(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	constraintID := r.PathValue("constraintId")
	var c domain.Constraint
	if err := readJSON(w, r, &c, false); err != nil {
		writeDecodeError(w, err)
		return
	}
	expectedVer, err := parseIfMatchVersion(r)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	plan, saved, err := h.svc.UpdateConstraint(r.Context(), planID, constraintID, c, expectedVer)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, plan.Version))
	writeJSON(w, http.StatusOK, map[string]any{
		"constraint": saved,
		"plan":       plan,
	})
}

func (h *Handler) handleDeleteConstraint(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	constraintID := r.PathValue("constraintId")
	expectedVer, err := parseIfMatchVersion(r)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	plan, err := h.svc.DeleteConstraint(r.Context(), planID, constraintID, expectedVer)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, plan.Version))
	writeJSON(w, http.StatusOK, plan)
}

func (h *Handler) handleValidatePlan(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	report, err := h.svc.ValidatePlan(r.Context(), planID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h *Handler) handleInterpretNotes(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	var req service.InterpretNotesRequest
	if err := readJSON(w, r, &req, true); err != nil {
		writeDecodeError(w, err)
		return
	}
	if req.ExpectedVersion == nil {
		hdrVer, err := parseIfMatchVersion(r)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		req.ExpectedVersion = hdrVer
	}
	res, updatedPlan, err := h.svc.InterpretNotes(r.Context(), planID, req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	resp := map[string]any{
		"entries":              res.Entries,
		"suggestedConstraints": res.SuggestedConstraints,
		"wheelchairGuestIds":   res.WheelchairGuestIDs,
		"provider":             res.Provider,
	}
	if res.FallbackReason != "" {
		resp["fallbackReason"] = res.FallbackReason
	}
	if updatedPlan != nil {
		w.Header().Set("ETag", fmt.Sprintf(`"%d"`, updatedPlan.Version))
		resp["plan"] = updatedPlan
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleGetPlanMetrics(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	metrics, err := h.svc.GetPlanMetrics(r.Context(), planID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, metrics)
}

func (h *Handler) handleListPlanVersions(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	versions, err := h.svc.ListPlanVersions(r.Context(), planID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"planId":   planID,
		"versions": versions,
	})
}

func (h *Handler) handleGetPlanVersion(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	verStr := r.PathValue("version")
	ver, err := strconv.Atoi(verStr)
	if err != nil || ver <= 0 {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", fmt.Sprintf("invalid version %q", verStr), "version")
		return
	}

	plan, err := h.svc.GetPlanVersion(r.Context(), planID, ver)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, plan.Version))
	writeJSON(w, http.StatusOK, plan)
}

func (h *Handler) handleSolvePlan(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	var req service.SolvePlanRequest
	if err := readJSON(w, r, &req, true); err != nil {
		writeDecodeError(w, err)
		return
	}

	if req.ExpectedVersion == nil {
		hdrVer, err := parseIfMatchVersion(r)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		req.ExpectedVersion = hdrVer
	}

	job, err := h.svc.StartSolve(r.Context(), planID, req)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	w.Header().Set("Location", fmt.Sprintf("/api/jobs/%s", job.ID))
	writeJSON(w, http.StatusAccepted, job)
}

func (h *Handler) handleSubmitRSVP(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	var req service.RSVPRequest
	if err := readJSON(w, r, &req, false); err != nil {
		writeDecodeError(w, err)
		return
	}

	if req.ExpectedVersion == nil {
		hdrVer, err := parseIfMatchVersion(r)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		req.ExpectedVersion = hdrVer
	}

	updatedPlan, job, err := h.svc.SubmitRSVP(r.Context(), planID, req)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	w.Header().Set("Location", fmt.Sprintf("/api/jobs/%s", job.ID))
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, updatedPlan.Version))
	writeJSON(w, http.StatusAccepted, map[string]any{
		"jobId":   job.ID,
		"planId":  updatedPlan.ID,
		"version": updatedPlan.Version,
		"job":     job,
		"plan":    updatedPlan,
	})
}

func (h *Handler) handleGetJob(w http.ResponseWriter, r *http.Request) {
	jobID := r.PathValue("jobId")
	job, err := h.svc.GetJob(r.Context(), jobID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (h *Handler) handleSeed(w http.ResponseWriter, r *http.Request) {
	var req service.SeedRequest
	if err := readJSON(w, r, &req, false); err != nil {
		writeDecodeError(w, err)
		return
	}

	plan, job, err := h.svc.SeedPlan(r.Context(), req)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	w.Header().Set("Location", fmt.Sprintf("/api/plans/%s", plan.ID))
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, plan.Version))
	resp := map[string]any{
		"planId":  plan.ID,
		"version": plan.Version,
		"plan":    plan,
	}
	if job != nil {
		resp["jobId"] = job.ID
		resp["job"] = job
	}
	writeJSON(w, http.StatusCreated, resp)
}
