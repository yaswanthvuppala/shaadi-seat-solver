package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"shaadi-seating-solver/internal/domain"
	"shaadi-seating-solver/internal/notes"
	"shaadi-seating-solver/internal/seed"
	"shaadi-seating-solver/internal/solver"
	"shaadi-seating-solver/internal/store"
)

const (
	defaultSolveBudgetMs = 2000
	minSolveBudgetMs     = 50
	maxSolveBudgetMs     = 30000
)

// RuntimeInfo describes the active persistence and note-interpretation backends.
type RuntimeInfo struct {
	StoreMode      string `json:"storeMode"`
	NotesProvider  string `json:"notesProvider"`
	AWSRegion      string `json:"awsRegion,omitempty"`
	BedrockModelID string `json:"bedrockModelId,omitempty"`
}

// PlanService coordinates validation, optimistic version locking, and async solver jobs.
type PlanService struct {
	repo        store.Repository
	interpreter notes.Interpreter
	runtimeInfo RuntimeInfo
	wg          sync.WaitGroup
}

// NewPlanService constructs a PlanService backed by the given Repository.
func NewPlanService(repo store.Repository) *PlanService {
	return &PlanService{
		repo:        repo,
		interpreter: notes.DeterministicInterpreter{},
		runtimeInfo: RuntimeInfo{
			StoreMode:     "memory",
			NotesProvider: "deterministic",
		},
	}
}

// SetNotesInterpreter swaps the note parser implementation (e.g., Amazon Bedrock Converse API).
func (s *PlanService) SetNotesInterpreter(interp notes.Interpreter) {
	if interp != nil {
		s.interpreter = interp
	}
}

// SetRuntimeInfo records active deployment metadata surfaced by /api/health.
func (s *PlanService) SetRuntimeInfo(info RuntimeInfo) {
	s.runtimeInfo = info
}

// RuntimeInfo returns active deployment metadata.
func (s *PlanService) RuntimeInfo() RuntimeInfo {
	return s.runtimeInfo
}

// Shutdown waits for in-flight background solve goroutines up to ctx deadline.
func (s *PlanService) Shutdown(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// CreatePlanRequest defines payload for POST /api/plans.
type CreatePlanRequest struct {
	ID            string                `json:"id,omitempty"`
	Name          string                `json:"name"`
	Settings      *domain.PlanSettings  `json:"settings,omitempty"`
	Guests        []domain.Guest        `json:"guests"`
	Groups        []domain.Group        `json:"groups,omitempty"`
	Tables        []domain.Table        `json:"tables"`
	Constraints   []domain.Constraint   `json:"constraints,omitempty"`
	PenaltyConfig *domain.PenaltyConfig `json:"penaltyConfig,omitempty"`
}

// UpdatePlanRequest defines payload for PUT /api/plans/{id}.
type UpdatePlanRequest struct {
	ExpectedVersion *int                  `json:"expectedVersion,omitempty"`
	Name            *string               `json:"name,omitempty"`
	Settings        *domain.PlanSettings  `json:"settings,omitempty"`
	Guests          []domain.Guest        `json:"guests,omitempty"`
	ReplaceGuests   bool                  `json:"replaceGuests,omitempty"`
	Groups          []domain.Group        `json:"groups,omitempty"`
	ReplaceGroups   bool                  `json:"replaceGroups,omitempty"`
	Tables          []domain.Table        `json:"tables,omitempty"`
	ReplaceTables   bool                  `json:"replaceTables,omitempty"`
	Constraints     []domain.Constraint   `json:"constraints,omitempty"`
	ReplaceRules    bool                  `json:"replaceConstraints,omitempty"`
	PenaltyConfig   *domain.PenaltyConfig `json:"penaltyConfig,omitempty"`
}

// BulkGuestsRequest supports adding one or more guests (and optionally new groups) at once.
type BulkGuestsRequest struct {
	ExpectedVersion *int           `json:"expectedVersion,omitempty"`
	Guests          []domain.Guest `json:"guests"`
	Groups          []domain.Group `json:"groups,omitempty"`
}

// CreateGroupRequest creates a family/group and optionally assigns or adds members.
type CreateGroupRequest struct {
	ExpectedVersion *int           `json:"expectedVersion,omitempty"`
	Group           domain.Group   `json:"group"`
	MemberIDs       []string       `json:"memberIds,omitempty"`
	Members         []domain.Guest `json:"members,omitempty"`
}

// PlanMetricsResponse bundles solver metrics, explanations, and disruption report.
type PlanMetricsResponse struct {
	PlanID               string                   `json:"planId"`
	Version              int                      `json:"version"`
	Metrics              *domain.SolverMetrics    `json:"metrics,omitempty"`
	Violations           []domain.Violation       `json:"violations,omitempty"`
	InfeasibilityReasons []string                 `json:"infeasibilityReasons,omitempty"`
	Disruption           *domain.DisruptionReport `json:"disruption,omitempty"`
	Validation           domain.ValidationReport  `json:"validation"`
}

// AcknowledgeNoteItem marks an unsupported free-text clause as informational only.
type AcknowledgeNoteItem struct {
	GuestID    string `json:"guestId"`
	SourceText string `json:"sourceText"`
}

// InterpretNotesRequest optionally applies suggested rules or acknowledges informational notes.
type InterpretNotesRequest struct {
	Apply           bool                  `json:"apply,omitempty"`
	ConstraintIDs   []string              `json:"constraintIds,omitempty"`
	ApplyWheelchair bool                  `json:"applyWheelchair,omitempty"`
	Acknowledge     []AcknowledgeNoteItem `json:"acknowledge,omitempty"`
	ExpectedVersion *int                  `json:"expectedVersion,omitempty"`
}

// SeedRequest defines payload for POST /api/seed.
type SeedRequest struct {
	Name          string `json:"name,omitempty"`
	GuestCount    int    `json:"guestCount"`
	TableCapacity int    `json:"tableCapacity"`
	AutoSolve     bool   `json:"autoSolve,omitempty"`
	TimeBudgetMs  int    `json:"timeBudgetMs,omitempty"`
	Seed          uint64 `json:"seed,omitempty"`
}

// SolvePlanRequest defines payload for POST /api/plans/{id}/solve.
type SolvePlanRequest struct {
	Mode            domain.SolveMode      `json:"mode,omitempty"`
	ExpectedVersion *int                  `json:"expectedVersion,omitempty"`
	TimeBudgetMs    int                   `json:"timeBudgetMs,omitempty"`
	Weights         *domain.PenaltyConfig `json:"weights,omitempty"`
	Seed            uint64                `json:"seed,omitempty"`
}

// RSVPRequest defines payload for POST /api/plans/{id}/rsvp.
type RSVPRequest struct {
	ExpectedVersion *int                  `json:"expectedVersion,omitempty"`
	Guests          []domain.Guest        `json:"guests,omitempty"`
	RemoveGuestIDs  []string              `json:"removeGuestIds,omitempty"`
	Constraints     []domain.Constraint   `json:"constraints,omitempty"`
	Tables          []domain.Table        `json:"tables,omitempty"`
	Groups          []domain.Group        `json:"groups,omitempty"`
	Weights         *domain.PenaltyConfig `json:"weights,omitempty"`
	TimeBudgetMs    int                   `json:"timeBudgetMs,omitempty"`
	Seed            uint64                `json:"seed,omitempty"`
}

func (s *PlanService) CreatePlan(ctx context.Context, req CreatePlanRequest) (domain.SeatingPlan, error) {
	now := time.Now().UTC()
	id := strings.TrimSpace(req.ID)
	if id == "" {
		id = newID("plan")
	}

	weights := domain.DefaultPenaltyConfig()
	if req.PenaltyConfig != nil {
		weights = req.PenaltyConfig.WithDefaults()
	}

	settings := domain.DefaultPlanSettings()
	if req.Settings != nil {
		settings = *req.Settings
		if settings.FamilyGroupingMode == "" {
			settings.FamilyGroupingMode = domain.FamilyGroupingSoft
		}
	}

	tables := normalizeTables(req.Tables, 0)
	groups := normalizeGroups(req.Groups)
	guests := normalizeGuests(req.Guests)
	constraints := normalizeConstraints(req.Constraints)

	plan := domain.SeatingPlan{
		ID:            id,
		Name:          strings.TrimSpace(req.Name),
		Version:       1,
		Settings:      settings,
		Guests:        guests,
		Groups:        groups,
		Tables:        tables,
		Constraints:   constraints,
		PenaltyConfig: weights,
		Assignments:   map[string]string{},
		TableGuests:   map[string][]string{},
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	if err := plan.Validate(); err != nil {
		return domain.SeatingPlan{}, err
	}
	domain.SyncGuestRelationConstraints(&plan, newID)
	if err := s.repo.CreatePlan(ctx, plan); err != nil {
		return domain.SeatingPlan{}, err
	}
	return plan, nil
}

func (s *PlanService) SeedPlan(ctx context.Context, req SeedRequest) (domain.SeatingPlan, *domain.SolveJob, error) {
	if req.GuestCount < 1 || req.GuestCount > 25000 {
		return domain.SeatingPlan{}, nil, &domain.ValidationError{
			Field:   "guestCount",
			Message: "guestCount must be between 1 and 25000",
		}
	}
	if req.TableCapacity < 2 || req.TableCapacity > 200 {
		return domain.SeatingPlan{}, nil, &domain.ValidationError{
			Field:   "tableCapacity",
			Message: "tableCapacity must be between 2 and 200",
		}
	}

	plan := seed.Generate(seed.Config{
		PlanID:        newID("plan"),
		Name:          strings.TrimSpace(req.Name),
		GuestCount:    req.GuestCount,
		TableCapacity: req.TableCapacity,
		Seed:          req.Seed,
	})
	plan.IsDemo = true
	plan.Settings = domain.DefaultPlanSettings()

	if err := s.repo.CreatePlan(ctx, plan); err != nil {
		return domain.SeatingPlan{}, nil, err
	}

	if !req.AutoSolve {
		return plan, nil, nil
	}

	job, err := s.StartSolve(ctx, plan.ID, SolvePlanRequest{
		Mode:         domain.SolveModeInitial,
		TimeBudgetMs: req.TimeBudgetMs,
		Seed:         req.Seed,
	})
	if err != nil {
		return domain.SeatingPlan{}, nil, err
	}
	// Refresh plan metadata so LastJobID matches returned job.
	updated, err := s.repo.GetPlan(ctx, plan.ID)
	if err == nil {
		plan = updated
	}
	return plan, &job, nil
}

func (s *PlanService) GetPlan(ctx context.Context, planID string) (domain.SeatingPlan, error) {
	return s.repo.GetPlan(ctx, planID)
}

func (s *PlanService) DeletePlan(ctx context.Context, planID string) error {
	return s.repo.DeletePlan(ctx, planID)
}

func (s *PlanService) UpdatePlan(ctx context.Context, planID string, req UpdatePlanRequest) (domain.SeatingPlan, error) {
	now := time.Now().UTC()
	return s.repo.UpdatePlanAtomic(ctx, planID, req.ExpectedVersion, func(plan *domain.SeatingPlan) error {
		if req.Name != nil {
			name := strings.TrimSpace(*req.Name)
			if name == "" {
				return &domain.ValidationError{Field: "name", Message: "event name is required"}
			}
			plan.Name = name
		}
		if req.Settings != nil {
			st := *req.Settings
			if st.FamilyGroupingMode == "" {
				st.FamilyGroupingMode = domain.FamilyGroupingSoft
			}
			plan.Settings = st
		}
		if req.PenaltyConfig != nil {
			plan.PenaltyConfig = req.PenaltyConfig.WithDefaults()
		}
		if req.ReplaceTables || len(req.Tables) > 0 {
			plan.Tables = normalizeTables(req.Tables, 0)
			pruneOrphanAssignments(plan)
		}
		if req.ReplaceGroups || len(req.Groups) > 0 {
			plan.Groups = normalizeGroups(req.Groups)
		}
		if req.ReplaceGuests || len(req.Guests) > 0 {
			plan.Guests = normalizeGuests(req.Guests)
			pruneOrphanAssignments(plan)
		}
		if req.ReplaceRules || len(req.Constraints) > 0 {
			plan.Constraints = normalizeConstraints(req.Constraints)
		}
		if err := plan.Validate(); err != nil {
			return err
		}
		domain.SyncGuestRelationConstraints(plan, newID)
		plan.InfeasibilityReasons = nil
		plan.Version++
		plan.UpdatedAt = now
		return nil
	})
}

func (s *PlanService) AddGuests(ctx context.Context, planID string, req BulkGuestsRequest) (domain.SeatingPlan, []domain.Guest, error) {
	if len(req.Guests) == 0 {
		return domain.SeatingPlan{}, nil, &domain.ValidationError{Field: "guests", Message: "at least one guest is required"}
	}
	now := time.Now().UTC()
	var added []domain.Guest
	updated, err := s.repo.UpdatePlanAtomic(ctx, planID, req.ExpectedVersion, func(plan *domain.SeatingPlan) error {
		existingGroups := make(map[string]struct{}, len(plan.Groups))
		for _, grp := range plan.Groups {
			existingGroups[grp.ID] = struct{}{}
		}
		for _, grp := range normalizeGroups(req.Groups) {
			if _, dup := existingGroups[grp.ID]; !dup {
				plan.Groups = append(plan.Groups, grp)
				existingGroups[grp.ID] = struct{}{}
			}
		}

		added = normalizeGuests(req.Guests)
		plan.Guests = append(plan.Guests, added...)
		if err := plan.Validate(); err != nil {
			return err
		}
		domain.SyncGuestRelationConstraints(plan, newID)
		plan.InfeasibilityReasons = nil
		plan.Version++
		plan.UpdatedAt = now
		return nil
	})
	if err != nil {
		return domain.SeatingPlan{}, nil, err
	}
	return updated, added, nil
}

func (s *PlanService) UpdateGuest(ctx context.Context, planID, guestID string, guest domain.Guest, expectedVersion *int) (domain.SeatingPlan, domain.Guest, error) {
	now := time.Now().UTC()
	var saved domain.Guest
	updated, err := s.repo.UpdatePlanAtomic(ctx, planID, expectedVersion, func(plan *domain.SeatingPlan) error {
		idx := -1
		for i, g := range plan.Guests {
			if g.ID == guestID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return domain.ErrNotFound
		}
		guest.ID = guestID
		normalized := normalizeGuests([]domain.Guest{guest})[0]
		plan.Guests[idx] = normalized
		saved = normalized
		if err := plan.Validate(); err != nil {
			return err
		}
		domain.SyncGuestRelationConstraints(plan, newID)
		plan.InfeasibilityReasons = nil
		plan.Version++
		plan.UpdatedAt = now
		return nil
	})
	if err != nil {
		return domain.SeatingPlan{}, domain.Guest{}, err
	}
	return updated, saved, nil
}

func (s *PlanService) DeleteGuest(ctx context.Context, planID, guestID string, expectedVersion *int) (domain.SeatingPlan, error) {
	now := time.Now().UTC()
	return s.repo.UpdatePlanAtomic(ctx, planID, expectedVersion, func(plan *domain.SeatingPlan) error {
		idx := -1
		for i, g := range plan.Guests {
			if g.ID == guestID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return domain.ErrNotFound
		}
		plan.Guests = append(plan.Guests[:idx], plan.Guests[idx+1:]...)
		for i := range plan.Guests {
			plan.Guests[i].MustSitWith = removeString(plan.Guests[i].MustSitWith, guestID)
			plan.Guests[i].MustSeparateFrom = removeString(plan.Guests[i].MustSeparateFrom, guestID)
		}
		filtered := make([]domain.Constraint, 0, len(plan.Constraints))
		for _, c := range plan.Constraints {
			keep := true
			for _, gid := range c.GuestIDs {
				if gid == guestID {
					keep = false
					break
				}
			}
			if keep {
				filtered = append(filtered, c)
			}
		}
		plan.Constraints = filtered
		pruneOrphanAssignments(plan)
		domain.SyncGuestRelationConstraints(plan, newID)
		plan.InfeasibilityReasons = nil
		plan.Version++
		plan.UpdatedAt = now
		return nil
	})
}

func (s *PlanService) AddGroup(ctx context.Context, planID string, req CreateGroupRequest) (domain.SeatingPlan, domain.Group, error) {
	now := time.Now().UTC()
	var saved domain.Group
	updated, err := s.repo.UpdatePlanAtomic(ctx, planID, req.ExpectedVersion, func(plan *domain.SeatingPlan) error {
		grp := normalizeGroups([]domain.Group{req.Group})[0]
		if strings.TrimSpace(grp.Name) == "" {
			return &domain.ValidationError{Field: "group.name", Message: "family/group name is required"}
		}
		for _, existing := range plan.Groups {
			if existing.ID == grp.ID {
				return &domain.ValidationError{Field: "group.id", Message: fmt.Sprintf("duplicate group id %q", grp.ID)}
			}
		}
		plan.Groups = append(plan.Groups, grp)
		saved = grp

		if len(req.MemberIDs) > 0 {
			memberSet := make(map[string]struct{}, len(req.MemberIDs))
			for _, id := range req.MemberIDs {
				memberSet[id] = struct{}{}
			}
			for i := range plan.Guests {
				if _, ok := memberSet[plan.Guests[i].ID]; ok {
					plan.Guests[i].GroupID = grp.ID
				}
			}
		}
		if len(req.Members) > 0 {
			normMembers := normalizeGuests(req.Members)
			for i := range normMembers {
				normMembers[i].GroupID = grp.ID
			}
			plan.Guests = append(plan.Guests, normMembers...)
		}
		if err := plan.Validate(); err != nil {
			return err
		}
		domain.SyncGuestRelationConstraints(plan, newID)
		plan.InfeasibilityReasons = nil
		plan.Version++
		plan.UpdatedAt = now
		return nil
	})
	if err != nil {
		return domain.SeatingPlan{}, domain.Group{}, err
	}
	return updated, saved, nil
}

func (s *PlanService) UpdateGroup(ctx context.Context, planID, groupID string, grp domain.Group, expectedVersion *int) (domain.SeatingPlan, domain.Group, error) {
	now := time.Now().UTC()
	var saved domain.Group
	updated, err := s.repo.UpdatePlanAtomic(ctx, planID, expectedVersion, func(plan *domain.SeatingPlan) error {
		idx := -1
		for i, existing := range plan.Groups {
			if existing.ID == groupID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return domain.ErrNotFound
		}
		grp.ID = groupID
		saved = normalizeGroups([]domain.Group{grp})[0]
		plan.Groups[idx] = saved
		plan.InfeasibilityReasons = nil
		plan.Version++
		plan.UpdatedAt = now
		return nil
	})
	if err != nil {
		return domain.SeatingPlan{}, domain.Group{}, err
	}
	return updated, saved, nil
}

func (s *PlanService) DeleteGroup(ctx context.Context, planID, groupID string, expectedVersion *int) (domain.SeatingPlan, error) {
	now := time.Now().UTC()
	return s.repo.UpdatePlanAtomic(ctx, planID, expectedVersion, func(plan *domain.SeatingPlan) error {
		idx := -1
		for i, existing := range plan.Groups {
			if existing.ID == groupID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return domain.ErrNotFound
		}
		plan.Groups = append(plan.Groups[:idx], plan.Groups[idx+1:]...)
		for i := range plan.Guests {
			if plan.Guests[i].GroupID == groupID {
				plan.Guests[i].GroupID = ""
			}
		}
		plan.InfeasibilityReasons = nil
		plan.Version++
		plan.UpdatedAt = now
		return nil
	})
}

func (s *PlanService) AddTable(ctx context.Context, planID string, tbl domain.Table, expectedVersion *int) (domain.SeatingPlan, domain.Table, error) {
	now := time.Now().UTC()
	var saved domain.Table
	updated, err := s.repo.UpdatePlanAtomic(ctx, planID, expectedVersion, func(plan *domain.SeatingPlan) error {
		norm := normalizeTables([]domain.Table{tbl}, len(plan.Tables))[0]
		plan.Tables = append(plan.Tables, norm)
		saved = norm
		if err := plan.Validate(); err != nil {
			return err
		}
		plan.InfeasibilityReasons = nil
		plan.Version++
		plan.UpdatedAt = now
		return nil
	})
	if err != nil {
		return domain.SeatingPlan{}, domain.Table{}, err
	}
	return updated, saved, nil
}

func (s *PlanService) UpdateTable(ctx context.Context, planID, tableID string, tbl domain.Table, expectedVersion *int) (domain.SeatingPlan, domain.Table, error) {
	now := time.Now().UTC()
	var saved domain.Table
	updated, err := s.repo.UpdatePlanAtomic(ctx, planID, expectedVersion, func(plan *domain.SeatingPlan) error {
		idx := -1
		for i, t := range plan.Tables {
			if t.ID == tableID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return domain.ErrNotFound
		}
		tbl.ID = tableID
		if tbl.SortOrder == 0 {
			tbl.SortOrder = plan.Tables[idx].SortOrder
		}
		norm := normalizeTables([]domain.Table{tbl}, idx)[0]
		plan.Tables[idx] = norm
		saved = norm
		if err := plan.Validate(); err != nil {
			return err
		}
		plan.InfeasibilityReasons = nil
		plan.Version++
		plan.UpdatedAt = now
		return nil
	})
	if err != nil {
		return domain.SeatingPlan{}, domain.Table{}, err
	}
	return updated, saved, nil
}

func (s *PlanService) DeleteTable(ctx context.Context, planID, tableID string, expectedVersion *int) (domain.SeatingPlan, error) {
	now := time.Now().UTC()
	return s.repo.UpdatePlanAtomic(ctx, planID, expectedVersion, func(plan *domain.SeatingPlan) error {
		idx := -1
		for i, t := range plan.Tables {
			if t.ID == tableID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return domain.ErrNotFound
		}
		plan.Tables = append(plan.Tables[:idx], plan.Tables[idx+1:]...)
		for i := range plan.Guests {
			if plan.Guests[i].PinnedTableID == tableID {
				plan.Guests[i].PinnedTableID = ""
			}
		}
		filtered := make([]domain.Constraint, 0, len(plan.Constraints))
		for _, c := range plan.Constraints {
			if c.Type == domain.ConstraintPinTable && c.TableID == tableID {
				continue
			}
			filtered = append(filtered, c)
		}
		plan.Constraints = filtered
		pruneOrphanAssignments(plan)
		plan.InfeasibilityReasons = nil
		plan.Version++
		plan.UpdatedAt = now
		return nil
	})
}

func (s *PlanService) AddConstraint(ctx context.Context, planID string, c domain.Constraint, expectedVersion *int) (domain.SeatingPlan, domain.Constraint, error) {
	now := time.Now().UTC()
	var saved domain.Constraint
	updated, err := s.repo.UpdatePlanAtomic(ctx, planID, expectedVersion, func(plan *domain.SeatingPlan) error {
		norm := normalizeConstraints([]domain.Constraint{c})[0]
		if norm.Source == "" {
			norm.Source = "manual"
		}
		plan.Constraints = append(plan.Constraints, norm)
		saved = norm
		if err := plan.Validate(); err != nil {
			return err
		}
		plan.InfeasibilityReasons = nil
		plan.Version++
		plan.UpdatedAt = now
		return nil
	})
	if err != nil {
		return domain.SeatingPlan{}, domain.Constraint{}, err
	}
	return updated, saved, nil
}

func (s *PlanService) UpdateConstraint(ctx context.Context, planID, constraintID string, c domain.Constraint, expectedVersion *int) (domain.SeatingPlan, domain.Constraint, error) {
	now := time.Now().UTC()
	var saved domain.Constraint
	updated, err := s.repo.UpdatePlanAtomic(ctx, planID, expectedVersion, func(plan *domain.SeatingPlan) error {
		idx := -1
		for i, existing := range plan.Constraints {
			if existing.ID == constraintID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return domain.ErrNotFound
		}
		c.ID = constraintID
		if c.Source == "" {
			c.Source = plan.Constraints[idx].Source
		}
		norm := normalizeConstraints([]domain.Constraint{c})[0]
		plan.Constraints[idx] = norm
		saved = norm
		if err := plan.Validate(); err != nil {
			return err
		}
		plan.InfeasibilityReasons = nil
		plan.Version++
		plan.UpdatedAt = now
		return nil
	})
	if err != nil {
		return domain.SeatingPlan{}, domain.Constraint{}, err
	}
	return updated, saved, nil
}

func (s *PlanService) DeleteConstraint(ctx context.Context, planID, constraintID string, expectedVersion *int) (domain.SeatingPlan, error) {
	now := time.Now().UTC()
	return s.repo.UpdatePlanAtomic(ctx, planID, expectedVersion, func(plan *domain.SeatingPlan) error {
		idx := -1
		for i, existing := range plan.Constraints {
			if existing.ID == constraintID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return domain.ErrNotFound
		}
		target := plan.Constraints[idx]
		plan.Constraints = append(plan.Constraints[:idx], plan.Constraints[idx+1:]...)
		if target.Source == "guest_field" && len(target.GuestIDs) == 2 {
			a, b := target.GuestIDs[0], target.GuestIDs[1]
			for i := range plan.Guests {
				if plan.Guests[i].ID == a {
					if target.Type == domain.ConstraintKeepTogether {
						plan.Guests[i].MustSitWith = removeString(plan.Guests[i].MustSitWith, b)
					} else if target.Type == domain.ConstraintMustSeparate {
						plan.Guests[i].MustSeparateFrom = removeString(plan.Guests[i].MustSeparateFrom, b)
					}
				} else if plan.Guests[i].ID == b {
					if target.Type == domain.ConstraintKeepTogether {
						plan.Guests[i].MustSitWith = removeString(plan.Guests[i].MustSitWith, a)
					} else if target.Type == domain.ConstraintMustSeparate {
						plan.Guests[i].MustSeparateFrom = removeString(plan.Guests[i].MustSeparateFrom, a)
					}
				}
			}
		}
		plan.InfeasibilityReasons = nil
		plan.Version++
		plan.UpdatedAt = now
		return nil
	})
}

func (s *PlanService) ValidatePlan(ctx context.Context, planID string) (domain.ValidationReport, error) {
	plan, err := s.repo.GetPlan(ctx, planID)
	if err != nil {
		return domain.ValidationReport{}, err
	}
	return domain.AnalyzePlan(plan), nil
}

func (s *PlanService) InterpretNotes(ctx context.Context, planID string, req InterpretNotesRequest) (domain.NoteInterpretationResult, *domain.SeatingPlan, error) {
	plan, err := s.repo.GetPlan(ctx, planID)
	if err != nil {
		return domain.NoteInterpretationResult{}, nil, err
	}

	// Handle explicit acknowledgment of unsupported informational notes.
	if len(req.Acknowledge) > 0 {
		now := time.Now().UTC()
		updated, err := s.repo.UpdatePlanAtomic(ctx, planID, req.ExpectedVersion, func(p *domain.SeatingPlan) error {
			for _, item := range req.Acknowledge {
				txt := strings.TrimSpace(item.SourceText)
				if txt == "" {
					continue
				}
				for i := range p.Guests {
					if p.Guests[i].ID != item.GuestID {
						continue
					}
					exists := false
					for _, a := range p.Guests[i].AcknowledgedNotes {
						if strings.EqualFold(strings.TrimSpace(a), txt) {
							exists = true
							break
						}
					}
					if !exists {
						p.Guests[i].AcknowledgedNotes = append(p.Guests[i].AcknowledgedNotes, txt)
					}
				}
			}
			p.Version++
			p.UpdatedAt = now
			return nil
		})
		if err != nil {
			return domain.NoteInterpretationResult{}, nil, err
		}
		res := s.interpreter.Interpret(ctx, updated)
		return res, &updated, nil
	}

	res := s.interpreter.Interpret(ctx, plan)
	if !req.Apply {
		return res, nil, nil
	}

	selected := make(map[string]struct{}, len(req.ConstraintIDs))
	for _, id := range req.ConstraintIDs {
		selected[id] = struct{}{}
	}
	wcSet := make(map[string]struct{}, len(res.WheelchairGuestIDs))
	for _, id := range res.WheelchairGuestIDs {
		wcSet[id] = struct{}{}
	}

	now := time.Now().UTC()
	updated, err := s.repo.UpdatePlanAtomic(ctx, planID, req.ExpectedVersion, func(p *domain.SeatingPlan) error {
		appliedMap := make(map[string]string)
		for _, sug := range res.SuggestedConstraints {
			if len(selected) > 0 {
				if _, ok := selected[sug.ID]; !ok {
					continue
				}
			}
			newC := sug
			newC.ID = newID("cst")
			newC.Active = true
			newC.Source = "note"
			p.Constraints = append(p.Constraints, newC)
			appliedMap[sug.ID] = newC.ID
		}
		if req.ApplyWheelchair && len(wcSet) > 0 {
			for i := range p.Guests {
				if _, ok := wcSet[p.Guests[i].ID]; ok {
					p.Guests[i].RequiresWheelchair = true
				}
			}
		}
		entries := make([]domain.InterpretedNote, len(res.Entries))
		for i, e := range res.Entries {
			entries[i] = e
			if newCID, ok := appliedMap[e.ConstraintID]; ok {
				entries[i].Status = "applied"
				entries[i].ConstraintID = newCID
			} else if req.ApplyWheelchair && e.ConstraintID == "" && e.Status == "suggested" {
				if _, ok := wcSet[e.GuestID]; ok {
					entries[i].Status = "applied"
				}
			}
		}
		p.InterpretedNotes = entries
		if err := p.Validate(); err != nil {
			return err
		}
		p.Version++
		p.UpdatedAt = now
		return nil
	})
	if err != nil {
		return domain.NoteInterpretationResult{}, nil, err
	}
	return res, &updated, nil
}

func (s *PlanService) GetPlanMetrics(ctx context.Context, planID string) (PlanMetricsResponse, error) {
	plan, err := s.repo.GetPlan(ctx, planID)
	if err != nil {
		return PlanMetricsResponse{}, err
	}
	return PlanMetricsResponse{
		PlanID:               plan.ID,
		Version:              plan.Version,
		Metrics:              plan.Metrics,
		Violations:           plan.Violations,
		InfeasibilityReasons: plan.InfeasibilityReasons,
		Disruption:           plan.Disruption,
		Validation:           domain.AnalyzePlan(plan),
	}, nil
}

func (s *PlanService) ListPlans(ctx context.Context) ([]domain.PlanSummary, error) {
	return s.repo.ListPlans(ctx)
}

func (s *PlanService) GetPlanVersion(ctx context.Context, planID string, version int) (domain.SeatingPlan, error) {
	return s.repo.GetPlanVersion(ctx, planID, version)
}

func (s *PlanService) ListPlanVersions(ctx context.Context, planID string) ([]domain.PlanSummary, error) {
	return s.repo.ListPlanVersions(ctx, planID)
}

func (s *PlanService) GetJob(ctx context.Context, jobID string) (domain.SolveJob, error) {
	return s.repo.GetJob(ctx, jobID)
}

// StartSolve queues an asynchronous solve job and returns the jobId immediately.
func (s *PlanService) StartSolve(ctx context.Context, planID string, req SolvePlanRequest) (domain.SolveJob, error) {
	mode := req.Mode
	if mode != "" && mode != domain.SolveModeInitial && mode != domain.SolveModeMinimalDisruption {
		return domain.SolveJob{}, &domain.ValidationError{
			Field:   "mode",
			Message: fmt.Sprintf("invalid solve mode %q (expected 'initial' or 'minimal_disruption')", mode),
		}
	}
	budgetMs := clampBudgetMs(req.TimeBudgetMs)
	jobID := newID("job")
	now := time.Now().UTC()

	var snapshot domain.SeatingPlan
	_, err := s.repo.UpdatePlanAtomic(ctx, planID, req.ExpectedVersion, func(plan *domain.SeatingPlan) error {
		report := domain.AnalyzePlan(*plan)
		if !report.Valid {
			return &domain.ValidationError{Field: "plan", Message: report.Errors[0].Message}
		}
		if !report.Feasible {
			return &domain.InfeasibleError{Report: report}
		}
		if mode == "" {
			if len(plan.Assignments) > 0 {
				mode = domain.SolveModeMinimalDisruption
			} else {
				mode = domain.SolveModeInitial
			}
		}
		plan.LastJobID = jobID
		plan.UpdatedAt = now
		snapshot = plan.Clone()
		return nil
	})
	if err != nil {
		return domain.SolveJob{}, err
	}

	job := domain.SolveJob{
		ID:           jobID,
		PlanID:       planID,
		Status:       domain.JobQueued,
		Progress:     0,
		Mode:         mode,
		BaseVersion:  snapshot.Version,
		TimeBudgetMs: budgetMs,
		CreatedAt:    now,
	}
	if err := s.repo.CreateJob(ctx, job); err != nil {
		return domain.SolveJob{}, err
	}

	opts := solver.SolveOptions{
		Mode:        mode,
		BaseVersion: snapshot.Version,
		TimeBudget:  time.Duration(budgetMs) * time.Millisecond,
		Weights:     req.Weights,
		Seed:        req.Seed,
	}
	s.launchSolveGoroutine(job, snapshot, nil, opts)
	return job, nil
}

// SubmitRSVP atomically updates the plan with last-minute RSVPs/constraints, increments Version
// to guard against concurrent stale overwrites, and starts an async ResolveMinimalDisruption job.
func (s *PlanService) SubmitRSVP(ctx context.Context, planID string, req RSVPRequest) (domain.SeatingPlan, domain.SolveJob, error) {
	if len(req.Guests) == 0 && len(req.RemoveGuestIDs) == 0 && len(req.Constraints) == 0 && len(req.Tables) == 0 && len(req.Groups) == 0 {
		return domain.SeatingPlan{}, domain.SolveJob{}, &domain.ValidationError{
			Message: "rsvp request must include at least one guest, removal, table, group, or constraint change",
		}
	}

	budgetMs := clampBudgetMs(req.TimeBudgetMs)
	jobID := newID("job")
	now := time.Now().UTC()

	var basePlanForSolver domain.SeatingPlan
	var normalizedRSVPs []domain.Guest

	updatedPlan, err := s.repo.UpdatePlanAtomic(ctx, planID, req.ExpectedVersion, func(plan *domain.SeatingPlan) error {
		// 1. Add any new tables or groups first so guest/constraint references validate.
		existingTables := make(map[string]struct{}, len(plan.Tables))
		for _, t := range plan.Tables {
			existingTables[t.ID] = struct{}{}
		}
		for i, t := range req.Tables {
			if strings.TrimSpace(t.ID) == "" {
				t.ID = newID("tbl")
			}
			if _, dup := existingTables[t.ID]; dup {
				return &domain.ValidationError{Field: fmt.Sprintf("tables[%d].id", i), Message: fmt.Sprintf("duplicate table id %q", t.ID)}
			}
			if t.Capacity <= 0 {
				return &domain.ValidationError{Field: fmt.Sprintf("tables[%d].capacity", i), Message: "table capacity must be > 0"}
			}
			if t.Label == "" {
				t.Label = t.ID
			}
			if t.Zone == "" {
				t.Zone = domain.ZoneStandard
			}
			if t.SortOrder == 0 {
				t.SortOrder = len(plan.Tables) + 1
			}
			plan.Tables = append(plan.Tables, t)
			existingTables[t.ID] = struct{}{}
		}

		existingGroups := make(map[string]struct{}, len(plan.Groups))
		for _, grp := range plan.Groups {
			existingGroups[grp.ID] = struct{}{}
		}
		for _, grp := range req.Groups {
			if strings.TrimSpace(grp.ID) == "" {
				grp.ID = newID("grp")
			}
			if _, dup := existingGroups[grp.ID]; !dup {
				if grp.Name == "" {
					grp.Name = grp.ID
				}
				plan.Groups = append(plan.Groups, grp)
				existingGroups[grp.ID] = struct{}{}
			}
		}

		// 2. Remove cancelled RSVPs and prune stale assignments/constraints referencing them.
		if len(req.RemoveGuestIDs) > 0 {
			removeSet := make(map[string]struct{}, len(req.RemoveGuestIDs))
			for _, id := range req.RemoveGuestIDs {
				removeSet[id] = struct{}{}
				delete(plan.Assignments, id)
			}
			filteredGuests := make([]domain.Guest, 0, len(plan.Guests))
			for _, g := range plan.Guests {
				if _, rem := removeSet[g.ID]; !rem {
					filteredGuests = append(filteredGuests, g)
				}
			}
			plan.Guests = filteredGuests

			filteredConstraints := make([]domain.Constraint, 0, len(plan.Constraints))
			for _, c := range plan.Constraints {
				touchesRemoved := false
				for _, gid := range c.GuestIDs {
					if _, rem := removeSet[gid]; rem {
						touchesRemoved = true
						break
					}
				}
				if !touchesRemoved {
					filteredConstraints = append(filteredConstraints, c)
				}
			}
			plan.Constraints = filteredConstraints
		}

		// Snapshot prior guests + updated tables/constraints for ResolveMinimalDisruption.
		basePlanForSolver = plan.Clone()

		// 3. Merge incoming RSVPs (new guests or attribute updates to existing guests).
		guestIdxByID := make(map[string]int, len(plan.Guests))
		guestIDSet := make(map[string]struct{}, len(plan.Guests)+len(req.Guests))
		for i, g := range plan.Guests {
			guestIdxByID[g.ID] = i
			guestIDSet[g.ID] = struct{}{}
		}

		normalizedRSVPs = make([]domain.Guest, 0, len(req.Guests))
		for i, g := range req.Guests {
			if strings.TrimSpace(g.Name) == "" {
				return &domain.ValidationError{Field: fmt.Sprintf("guests[%d].name", i), Message: "guest name is required"}
			}
			if strings.TrimSpace(g.ID) == "" {
				g.ID = newID("gst")
			}
			if idx, exists := guestIdxByID[g.ID]; exists {
				plan.Guests[idx] = g
			} else {
				g.IsNewRSVP = true
				plan.Guests = append(plan.Guests, g)
				guestIdxByID[g.ID] = len(plan.Guests) - 1
			}
			guestIDSet[g.ID] = struct{}{}
			normalizedRSVPs = append(normalizedRSVPs, g)
		}

		// 4. Validate and attach any new dynamic constraints.
		for _, c := range req.Constraints {
			if strings.TrimSpace(c.ID) == "" {
				c.ID = newID("cst")
			}
			if c.Severity == "" {
				if c.Type == domain.ConstraintMustSeparate || c.Type == domain.ConstraintPinTable {
					c.Severity = domain.SeverityHard
				} else {
					c.Severity = domain.SeveritySoft
				}
			}
			if err := domain.ValidateConstraint(c, guestIDSet, existingTables); err != nil {
				return err
			}
			plan.Constraints = append(plan.Constraints, c)
			basePlanForSolver.Constraints = append(basePlanForSolver.Constraints, c)
		}

		if err := plan.Validate(); err != nil {
			return err
		}
		domain.SyncGuestRelationConstraints(plan, newID)
		basePlanForSolver.Constraints = append([]domain.Constraint(nil), plan.Constraints...)

		// Bump Version immediately under the lock so older in-flight jobs cannot overwrite this state.
		plan.Version++
		plan.LastJobID = jobID
		plan.UpdatedAt = now
		basePlanForSolver.Version = plan.Version
		return nil
	})
	if err != nil {
		return domain.SeatingPlan{}, domain.SolveJob{}, err
	}

	job := domain.SolveJob{
		ID:           jobID,
		PlanID:       planID,
		Status:       domain.JobQueued,
		Progress:     0,
		Mode:         domain.SolveModeMinimalDisruption,
		BaseVersion:  updatedPlan.Version,
		TimeBudgetMs: budgetMs,
		CreatedAt:    now,
	}
	if err := s.repo.CreateJob(ctx, job); err != nil {
		return domain.SeatingPlan{}, domain.SolveJob{}, err
	}

	opts := solver.SolveOptions{
		Mode:        domain.SolveModeMinimalDisruption,
		BaseVersion: updatedPlan.Version,
		TimeBudget:  time.Duration(budgetMs) * time.Millisecond,
		Weights:     req.Weights,
		Seed:        req.Seed,
	}
	s.launchSolveGoroutine(job, basePlanForSolver, normalizedRSVPs, opts)
	return updatedPlan, job, nil
}

func (s *PlanService) launchSolveGoroutine(
	job domain.SolveJob,
	snapshot domain.SeatingPlan,
	newRSVPs []domain.Guest,
	opts solver.SolveOptions,
) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()

		// Run asynchronously in its own context bounded by TimeBudget inside the solver.
		bgCtx := context.Background()
		started := time.Now().UTC()
		_, _ = s.repo.UpdateJob(bgCtx, job.ID, func(j *domain.SolveJob) error {
			j.Status = domain.JobRunning
			j.Progress = 5
			j.StartedAt = &started
			return nil
		})

		lastPct := 5
		opts.ProgressFn = func(pct int) {
			if pct > lastPct && pct < 100 {
				lastPct = pct
				_, _ = s.repo.UpdateJob(bgCtx, job.ID, func(j *domain.SolveJob) error {
					if j.Status == domain.JobRunning && pct > j.Progress {
						j.Progress = pct
					}
					return nil
				})
			}
		}

		var (
			result solver.SolveResult
			err    error
		)
		if opts.Mode == domain.SolveModeMinimalDisruption {
			result, err = solver.ResolveMinimalDisruption(bgCtx, snapshot, newRSVPs, opts)
		} else {
			result, err = solver.Solve(bgCtx, snapshot, opts)
		}

		if err != nil {
			s.failJob(bgCtx, job.ID, "SOLVER_ERROR", err.Error())
			return
		}

		// Commit solved assignments ONLY if plan.Version still matches job.BaseVersion!
		// This prevents a slower solve job from overwriting a newer RSVP mutation.
		expectedVer := job.BaseVersion
		now := time.Now().UTC()
		committed, err := s.repo.UpdatePlanAtomic(bgCtx, job.PlanID, &expectedVer, func(plan *domain.SeatingPlan) error {
			plan.Assignments = result.Assignments
			plan.TableGuests = result.TableGuests
			m := result.Metrics
			plan.Metrics = &m
			plan.Violations = result.Violations
			plan.InfeasibilityReasons = result.InfeasibilityReasons
			plan.Disruption = result.Disruption
			for i := range plan.Guests {
				plan.Guests[i].IsNewRSVP = false
			}
			plan.Version++
			plan.UpdatedAt = now
			return nil
		})
		if err != nil {
			if errors.Is(err, domain.ErrVersionConflict) {
				s.failJob(bgCtx, job.ID, "STALE_VERSION", err.Error())
				return
			}
			s.failJob(bgCtx, job.ID, "COMMIT_ERROR", err.Error())
			return
		}

		completed := time.Now().UTC()
		_, _ = s.repo.UpdateJob(bgCtx, job.ID, func(j *domain.SolveJob) error {
			j.Status = domain.JobCompleted
			j.Progress = 100
			j.ResultVersion = committed.Version
			m := result.Metrics
			j.Metrics = &m
			j.CompletedAt = &completed
			return nil
		})
	}()
}

func (s *PlanService) failJob(ctx context.Context, jobID, code, msg string) {
	completed := time.Now().UTC()
	_, _ = s.repo.UpdateJob(ctx, jobID, func(j *domain.SolveJob) error {
		j.Status = domain.JobFailed
		j.ErrorCode = code
		j.ErrorMessage = msg
		j.CompletedAt = &completed
		return nil
	})
}

func clampBudgetMs(ms int) int {
	if ms <= 0 {
		return defaultSolveBudgetMs
	}
	if ms < minSolveBudgetMs {
		return minSolveBudgetMs
	}
	if ms > maxSolveBudgetMs {
		return maxSolveBudgetMs
	}
	return ms
}

func newID(prefix string) string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	}
	return fmt.Sprintf("%s_%s", prefix, hex.EncodeToString(b[:]))
}

func normalizeTables(in []domain.Table, startOrder int) []domain.Table {
	out := make([]domain.Table, len(in))
	for i, t := range in {
		if strings.TrimSpace(t.ID) == "" {
			t.ID = newID("tbl")
		}
		if strings.TrimSpace(t.Label) == "" {
			t.Label = t.ID
		}
		t.Zone = domain.NormalizeZone(string(t.Zone))
		if t.Zone == "" {
			t.Zone = domain.ZoneStandard
		}
		if t.Zone == domain.ZoneNearDoor {
			t.NearDoor = true
		}
		if t.NearDoor || t.DraughtExposed || t.NearDoorOrDraught {
			t.NearDoorOrDraught = true
		}
		if t.SortOrder == 0 {
			t.SortOrder = startOrder + i + 1
		}
		out[i] = t
	}
	return out
}

func normalizeGroups(in []domain.Group) []domain.Group {
	out := make([]domain.Group, len(in))
	for i, grp := range in {
		if strings.TrimSpace(grp.ID) == "" {
			grp.ID = newID("grp")
		}
		if strings.TrimSpace(grp.Name) == "" {
			grp.Name = grp.ID
		}
		if grp.Priority < 1 {
			grp.Priority = 1
		}
		out[i] = grp
	}
	return out
}

func normalizeGuests(in []domain.Guest) []domain.Guest {
	out := make([]domain.Guest, len(in))
	for i, g := range in {
		if strings.TrimSpace(g.ID) == "" {
			g.ID = newID("gst")
		}
		g.Name = strings.TrimSpace(g.Name)
		g.AgeCategory = domain.NormalizeAgeCategory(string(g.AgeCategory))
		if g.AgeCategory == domain.AgeSenior {
			g.IsSenior = true
		} else if g.IsSenior && g.AgeCategory == "" {
			g.AgeCategory = domain.AgeSenior
		} else if g.AgeCategory == "" {
			g.AgeCategory = domain.AgeAdult
		}
		g.PreferredZone = domain.NormalizeZone(string(g.PreferredZone))
		out[i] = g
	}
	return out
}

func normalizeConstraints(in []domain.Constraint) []domain.Constraint {
	out := make([]domain.Constraint, len(in))
	for i, c := range in {
		if strings.TrimSpace(c.ID) == "" {
			c.ID = newID("cst")
		}
		if c.Zone != "" {
			c.Zone = domain.NormalizeZone(string(c.Zone))
		}
		if c.Severity == "" {
			if c.Type == domain.ConstraintMustSeparate || c.Type == domain.ConstraintPinTable {
				c.Severity = domain.SeverityHard
			} else {
				c.Severity = domain.SeveritySoft
			}
		}
		if c.Source == "" {
			c.Source = "manual"
		}
		out[i] = c
	}
	return out
}

func pruneOrphanAssignments(plan *domain.SeatingPlan) {
	guestSet := make(map[string]struct{}, len(plan.Guests))
	for _, g := range plan.Guests {
		guestSet[g.ID] = struct{}{}
	}
	tableSet := make(map[string]struct{}, len(plan.Tables))
	for _, t := range plan.Tables {
		tableSet[t.ID] = struct{}{}
	}
	newAssign := make(map[string]string, len(plan.Assignments))
	newTableGuests := make(map[string][]string, len(plan.Tables))
	for _, t := range plan.Tables {
		newTableGuests[t.ID] = []string{}
	}
	for gid, tid := range plan.Assignments {
		if _, okG := guestSet[gid]; !okG {
			continue
		}
		if _, okT := tableSet[tid]; !okT {
			continue
		}
		newAssign[gid] = tid
		newTableGuests[tid] = append(newTableGuests[tid], gid)
	}
	plan.Assignments = newAssign
	plan.TableGuests = newTableGuests
}

func removeString(list []string, target string) []string {
	if len(list) == 0 {
		return list
	}
	out := make([]string, 0, len(list))
	for _, s := range list {
		if s != target {
			out = append(out, s)
		}
	}
	return out
}
