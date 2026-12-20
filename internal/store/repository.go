package store

import (
	"context"

	"shaadi-seating-solver/internal/domain"
)

// Repository abstracts plan and job persistence.
// Local execution uses an in-memory sync.RWMutex implementation; AWS deployment
// swaps in DynamoDB (metadata/jobs/optimistic version lock) + S3 (plan snapshots).
type Repository interface {
	CreatePlan(ctx context.Context, plan domain.SeatingPlan) error
	GetPlan(ctx context.Context, planID string) (domain.SeatingPlan, error)
	DeletePlan(ctx context.Context, planID string) error
	ListPlans(ctx context.Context) ([]domain.PlanSummary, error)
	GetPlanVersion(ctx context.Context, planID string, version int) (domain.SeatingPlan, error)
	ListPlanVersions(ctx context.Context, planID string) ([]domain.PlanSummary, error)

	// UpdatePlanAtomic executes mutator while holding an exclusive lock on the plan.
	// If expectedVersion is non-nil and mismatches plan.Version, it returns VersionConflictError.
	// Whenever mutator increments plan.Version, the snapshot is persisted to version history.
	UpdatePlanAtomic(
		ctx context.Context,
		planID string,
		expectedVersion *int,
		mutator func(plan *domain.SeatingPlan) error,
	) (domain.SeatingPlan, error)

	CreateJob(ctx context.Context, job domain.SolveJob) error
	GetJob(ctx context.Context, jobID string) (domain.SolveJob, error)
	UpdateJob(ctx context.Context, jobID string, mutator func(job *domain.SolveJob) error) (domain.SolveJob, error)
}
