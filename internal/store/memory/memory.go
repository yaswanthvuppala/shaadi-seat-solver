package memory

import (
	"context"
	"sort"
	"sync"

	"shaadi-seating-solver/internal/domain"
	"shaadi-seating-solver/internal/store"
)

const maxHistoryPerPlan = 50

// Store is a thread-safe in-memory implementation of store.Repository backed by sync.RWMutex.
type Store struct {
	mu       sync.RWMutex
	plans    map[string]domain.SeatingPlan
	history  map[string]map[int]domain.SeatingPlan
	order    map[string][]int
	jobs     map[string]domain.SolveJob
}

var _ store.Repository = (*Store)(nil)

// New creates a ready-to-use in-memory repository.
func New() *Store {
	return &Store{
		plans:   make(map[string]domain.SeatingPlan),
		history: make(map[string]map[int]domain.SeatingPlan),
		order:   make(map[string][]int),
		jobs:    make(map[string]domain.SolveJob),
	}
}

func (s *Store) CreatePlan(_ context.Context, plan domain.SeatingPlan) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.plans[plan.ID]; exists {
		return domain.ErrAlreadyExists
	}

	cp := plan.Clone()
	s.plans[plan.ID] = cp
	s.recordHistoryLocked(cp)
	return nil
}

func (s *Store) GetPlan(_ context.Context, planID string) (domain.SeatingPlan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	p, ok := s.plans[planID]
	if !ok {
		return domain.SeatingPlan{}, domain.ErrNotFound
	}
	return p.Clone(), nil
}

func (s *Store) DeletePlan(_ context.Context, planID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.plans[planID]; !ok {
		return domain.ErrNotFound
	}
	delete(s.plans, planID)
	delete(s.history, planID)
	delete(s.order, planID)
	for jobID, job := range s.jobs {
		if job.PlanID == planID {
			delete(s.jobs, jobID)
		}
	}
	return nil
}

func (s *Store) ListPlans(_ context.Context) ([]domain.PlanSummary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]domain.PlanSummary, 0, len(s.plans))
	for _, p := range s.plans {
		out = append(out, p.Summary())
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out, nil
}

func (s *Store) GetPlanVersion(_ context.Context, planID string, version int) (domain.SeatingPlan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	hist, ok := s.history[planID]
	if !ok {
		return domain.SeatingPlan{}, domain.ErrNotFound
	}
	snap, ok := hist[version]
	if !ok {
		return domain.SeatingPlan{}, domain.ErrNotFound
	}
	return snap.Clone(), nil
}

func (s *Store) ListPlanVersions(_ context.Context, planID string) ([]domain.PlanSummary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	hist, ok := s.history[planID]
	if !ok {
		return nil, domain.ErrNotFound
	}
	versions := s.order[planID]
	out := make([]domain.PlanSummary, 0, len(versions))
	for i := len(versions) - 1; i >= 0; i-- {
		v := versions[i]
		if snap, exists := hist[v]; exists {
			out = append(out, snap.Summary())
		}
	}
	return out, nil
}

func (s *Store) UpdatePlanAtomic(
	_ context.Context,
	planID string,
	expectedVersion *int,
	mutator func(plan *domain.SeatingPlan) error,
) (domain.SeatingPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	current, ok := s.plans[planID]
	if !ok {
		return domain.SeatingPlan{}, domain.ErrNotFound
	}
	if expectedVersion != nil && current.Version != *expectedVersion {
		return domain.SeatingPlan{}, &domain.VersionConflictError{
			PlanID:          planID,
			ExpectedVersion: *expectedVersion,
			CurrentVersion:  current.Version,
		}
	}

	working := current.Clone()
	prevVersion := working.Version
	if err := mutator(&working); err != nil {
		return domain.SeatingPlan{}, err
	}

	s.plans[planID] = working
	if working.Version != prevVersion {
		s.recordHistoryLocked(working.Clone())
	} else {
		// Keep current version snapshot synchronized if mutated in place.
		s.updateCurrentHistoryLocked(working.Clone())
	}
	return working.Clone(), nil
}

func (s *Store) CreateJob(_ context.Context, job domain.SolveJob) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.jobs[job.ID]; exists {
		return domain.ErrAlreadyExists
	}
	s.jobs[job.ID] = cloneJob(job)
	return nil
}

func (s *Store) GetJob(_ context.Context, jobID string) (domain.SolveJob, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	job, ok := s.jobs[jobID]
	if !ok {
		return domain.SolveJob{}, domain.ErrNotFound
	}
	return cloneJob(job), nil
}

func (s *Store) UpdateJob(_ context.Context, jobID string, mutator func(job *domain.SolveJob) error) (domain.SolveJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	job, ok := s.jobs[jobID]
	if !ok {
		return domain.SolveJob{}, domain.ErrNotFound
	}
	working := cloneJob(job)
	if err := mutator(&working); err != nil {
		return domain.SolveJob{}, err
	}
	s.jobs[jobID] = working
	return cloneJob(working), nil
}

func (s *Store) recordHistoryLocked(snap domain.SeatingPlan) {
	if s.history[snap.ID] == nil {
		s.history[snap.ID] = make(map[int]domain.SeatingPlan)
	}
	if _, exists := s.history[snap.ID][snap.Version]; !exists {
		s.order[snap.ID] = append(s.order[snap.ID], snap.Version)
	}
	s.history[snap.ID][snap.Version] = snap

	// Trim oldest snapshots if history exceeds cap.
	for len(s.order[snap.ID]) > maxHistoryPerPlan {
		oldest := s.order[snap.ID][0]
		s.order[snap.ID] = s.order[snap.ID][1:]
		delete(s.history[snap.ID], oldest)
	}
}

func (s *Store) updateCurrentHistoryLocked(snap domain.SeatingPlan) {
	if s.history[snap.ID] == nil {
		s.recordHistoryLocked(snap)
		return
	}
	s.history[snap.ID][snap.Version] = snap
}

func cloneJob(j domain.SolveJob) domain.SolveJob {
	cp := j
	if j.Metrics != nil {
		m := *j.Metrics
		cp.Metrics = &m
	}
	if j.StartedAt != nil {
		t := *j.StartedAt
		cp.StartedAt = &t
	}
	if j.CompletedAt != nil {
		t := *j.CompletedAt
		cp.CompletedAt = &t
	}
	return cp
}
