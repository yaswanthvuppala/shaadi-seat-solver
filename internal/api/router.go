package api

import (
	"log/slog"
	"net/http"

	"shaadi-seating-solver/internal/service"
)

// RouterOptions configures HTTP middleware and logging.
type RouterOptions struct {
	Logger        *slog.Logger
	AllowedOrigin string
}

// NewRouter builds the standard library net/http handler with Go 1.22+ method-and-path routing.
func NewRouter(svc *service.PlanService, opts RouterOptions) http.Handler {
	h := NewHandler(svc)
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", h.handleHealth)
	mux.HandleFunc("POST /api/seed", h.handleSeed)

	mux.HandleFunc("POST /api/plans", h.handleCreatePlan)
	mux.HandleFunc("GET /api/plans", h.handleListPlans)
	mux.HandleFunc("GET /api/plans/{id}", h.handleGetPlan)
	mux.HandleFunc("PUT /api/plans/{id}", h.handleUpdatePlan)
	mux.HandleFunc("DELETE /api/plans/{id}", h.handleDeletePlan)

	mux.HandleFunc("POST /api/plans/{id}/guests", h.handleAddGuest)
	mux.HandleFunc("POST /api/plans/{id}/guests/bulk", h.handleAddGuestsBulk)
	mux.HandleFunc("PUT /api/plans/{id}/guests/{guestId}", h.handleUpdateGuest)
	mux.HandleFunc("DELETE /api/plans/{id}/guests/{guestId}", h.handleDeleteGuest)

	mux.HandleFunc("POST /api/plans/{id}/groups", h.handleAddGroup)
	mux.HandleFunc("PUT /api/plans/{id}/groups/{groupId}", h.handleUpdateGroup)
	mux.HandleFunc("DELETE /api/plans/{id}/groups/{groupId}", h.handleDeleteGroup)

	mux.HandleFunc("POST /api/plans/{id}/tables", h.handleAddTable)
	mux.HandleFunc("PUT /api/plans/{id}/tables/{tableId}", h.handleUpdateTable)
	mux.HandleFunc("DELETE /api/plans/{id}/tables/{tableId}", h.handleDeleteTable)

	mux.HandleFunc("POST /api/plans/{id}/constraints", h.handleAddConstraint)
	mux.HandleFunc("PUT /api/plans/{id}/constraints/{constraintId}", h.handleUpdateConstraint)
	mux.HandleFunc("DELETE /api/plans/{id}/constraints/{constraintId}", h.handleDeleteConstraint)

	mux.HandleFunc("GET /api/plans/{id}/validate", h.handleValidatePlan)
	mux.HandleFunc("POST /api/plans/{id}/validate", h.handleValidatePlan)
	mux.HandleFunc("POST /api/plans/{id}/interpret-notes", h.handleInterpretNotes)
	mux.HandleFunc("GET /api/plans/{id}/metrics", h.handleGetPlanMetrics)

	mux.HandleFunc("GET /api/plans/{id}/versions", h.handleListPlanVersions)
	mux.HandleFunc("GET /api/plans/{id}/versions/{version}", h.handleGetPlanVersion)
	mux.HandleFunc("POST /api/plans/{id}/solve", h.handleSolvePlan)
	mux.HandleFunc("POST /api/plans/{id}/rsvp", h.handleSubmitRSVP)

	mux.HandleFunc("GET /api/jobs/{jobId}", h.handleGetJob)

	return Chain(
		mux,
		RecoveryMiddleware(opts.Logger),
		LoggingMiddleware(opts.Logger),
		CORSMiddleware(CORSConfig{AllowedOrigin: opts.AllowedOrigin}),
	)
}
