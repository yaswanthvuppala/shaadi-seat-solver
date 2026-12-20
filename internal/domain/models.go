package domain

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// TableZone classifies seating areas for soft preference scoring.
type TableZone string

const (
	ZoneStandard   TableZone = "standard"
	ZoneNeutral    TableZone = "neutral"
	ZoneVIP        TableZone = "vip"
	ZoneWarm       TableZone = "warm"
	ZoneDanceFloor TableZone = "dancefloor"
	ZoneNearDoor   TableZone = "near-door"
)

// AgeCategory classifies guests for seating guidance and accessibility context.
type AgeCategory string

const (
	AgeAdult  AgeCategory = "adult"
	AgeChild  AgeCategory = "child"
	AgeSenior AgeCategory = "senior"
)

// FamilyGroupingMode controls whether same-family seating is a soft preference or hard rule.
type FamilyGroupingMode string

const (
	FamilyGroupingSoft   FamilyGroupingMode = "soft"
	FamilyGroupingStrict FamilyGroupingMode = "strict"
)

// PlanSettings holds event-level seating rule toggles.
type PlanSettings struct {
	SeniorAvoidDraught bool               `json:"seniorAvoidDraught"`
	FamilyGroupingMode FamilyGroupingMode `json:"familyGroupingMode,omitempty"`
}

// DefaultPlanSettings returns sensible defaults (seniors prefer draught-free tables, families grouped softly).
func DefaultPlanSettings() PlanSettings {
	return PlanSettings{
		SeniorAvoidDraught: true,
		FamilyGroupingMode: FamilyGroupingSoft,
	}
}

// ConstraintType identifies the supported seating constraint types.
type ConstraintType string

const (
	ConstraintMustSeparate ConstraintType = "must_separate" // Hard: feuding guests at different tables
	ConstraintKeepTogether ConstraintType = "keep_together" // Soft (or Hard): keep named guests together
	ConstraintPinTable     ConstraintType = "pin_table"     // Hard/Soft: lock guest(s) to specific table
	ConstraintAvoidDraught ConstraintType = "avoid_draught" // Soft: keep away from door/draught tables
	ConstraintPreferZone   ConstraintType = "prefer_zone"   // Soft: prefer VIP or warm zone
)

// Severity distinguishes hard invariants from optimizable soft preferences.
type Severity string

const (
	SeverityHard Severity = "hard"
	SeveritySoft Severity = "soft"
)

// SolveMode determines whether to optimize from scratch or minimize disruption.
type SolveMode string

const (
	SolveModeInitial           SolveMode = "initial"
	SolveModeMinimalDisruption SolveMode = "minimal_disruption"
)

// JobStatus represents async solve lifecycle states.
type JobStatus string

const (
	JobQueued    JobStatus = "queued"
	JobRunning   JobStatus = "running"
	JobCompleted JobStatus = "completed"
	JobFailed    JobStatus = "failed"
)

// Guest represents an event attendee with accessibility and soft preference flags.
type Guest struct {
	ID                 string      `json:"id"`
	Name               string      `json:"name"`
	GroupID            string      `json:"groupId,omitempty"`
	AgeCategory        AgeCategory `json:"ageCategory,omitempty"`
	RequiresWheelchair bool        `json:"requiresWheelchair"`
	SpecialAssistance  string      `json:"specialAssistance,omitempty"`
	AvoidDraught       bool        `json:"avoidDraught,omitempty"`
	IsSenior           bool        `json:"isSenior"`
	PreferredZone      TableZone   `json:"preferredZone,omitempty"`
	PinnedTableID      string      `json:"pinnedTableId,omitempty"`
	MustSitWith        []string    `json:"mustSitWith,omitempty"`
	MustSeparateFrom   []string    `json:"mustSeparateFrom,omitempty"`
	Notes              string      `json:"notes,omitempty"`
	AcknowledgedNotes  []string    `json:"acknowledgedNotes,omitempty"`
	IsNewRSVP          bool        `json:"isNewRsvp,omitempty"`
	Tags               []string    `json:"tags,omitempty"`
}

// UnmarshalJSON supports both canonical fields (groupId, requiresWheelchair) and
// alternate schema aliases (familyId, wheelchairRequired), keeping ageCategory/isSenior coherent.
func (g *Guest) UnmarshalJSON(data []byte) error {
	type alias Guest
	aux := struct {
		*alias
		FamilyID           string `json:"familyId"`
		WheelchairRequired *bool  `json:"wheelchairRequired"`
		AvoidDraught       *bool  `json:"avoidDraught"`
	}{
		alias: (*alias)(g),
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if g.GroupID == "" && aux.FamilyID != "" {
		g.GroupID = aux.FamilyID
	}
	if aux.WheelchairRequired != nil {
		g.RequiresWheelchair = *aux.WheelchairRequired || g.RequiresWheelchair
	}
	g.AgeCategory = NormalizeAgeCategory(string(g.AgeCategory))
	if g.AgeCategory == AgeSenior {
		g.IsSenior = true
	} else if g.IsSenior && g.AgeCategory == "" {
		g.AgeCategory = AgeSenior
	}
	if aux.AvoidDraught != nil {
		g.AvoidDraught = *aux.AvoidDraught
	}
	g.PreferredZone = NormalizeZone(string(g.PreferredZone))
	return nil
}

// EffectiveAgeCategory returns the normalized age category, defaulting to adult.
func (g Guest) EffectiveAgeCategory() AgeCategory {
	if g.AgeCategory != "" {
		return NormalizeAgeCategory(string(g.AgeCategory))
	}
	if g.IsSenior {
		return AgeSenior
	}
	return AgeAdult
}

// IsEffectiveSenior reports whether the guest should be treated as a senior.
func (g Guest) IsEffectiveSenior() bool {
	return g.IsSenior || g.AgeCategory == AgeSenior
}

// Group represents a family unit or social circle that prefers sitting together.
type Group struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Side           string `json:"side,omitempty"`           // e.g. "bride", "groom", "mutual"
	Priority       int    `json:"priority,omitempty"`       // Multiplier >= 1 for cohesion weight
	Color          string `json:"color,omitempty"`
	StrictTogether bool   `json:"strictTogether,omitempty"` // Hard requirement when true
}

// Table represents a physical seating table with dynamic capacity and traits.
type Table struct {
	ID                   string    `json:"id"`
	Label                string    `json:"label"`
	Capacity             int       `json:"capacity"`
	Zone                 TableZone `json:"zone"`
	WheelchairAccessible bool      `json:"wheelchairAccessible"`
	NearDoorOrDraught    bool      `json:"nearDoorOrDraught"`
	NearDoor             bool      `json:"nearDoor,omitempty"`
	DraughtExposed       bool      `json:"draughtExposed,omitempty"`
	Notes                string    `json:"notes,omitempty"`
	Properties           []string  `json:"properties,omitempty"`
	SortOrder            int       `json:"sortOrder,omitempty"`
}

// UnmarshalJSON supports both canonical fields (label, wheelchairAccessible, nearDoorOrDraught)
// and alternate schema aliases (name, accessible, nearDoor, draughtExposed, zone: "near-door").
func (t *Table) UnmarshalJSON(data []byte) error {
	type alias Table
	aux := struct {
		*alias
		Name       string `json:"name"`
		Accessible *bool  `json:"accessible"`
	}{
		alias: (*alias)(t),
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if t.Label == "" && aux.Name != "" {
		t.Label = aux.Name
	}
	if aux.Accessible != nil {
		t.WheelchairAccessible = *aux.Accessible || t.WheelchairAccessible
	}
	t.Zone = NormalizeZone(string(t.Zone))
	if t.Zone == ZoneNearDoor {
		t.NearDoor = true
	}
	if t.NearDoor || t.DraughtExposed || t.NearDoorOrDraught {
		t.NearDoorOrDraught = true
	}
	return nil
}

// HasDraught reports whether this table is exposed to a door or draught.
func (t Table) HasDraught() bool {
	return t.NearDoorOrDraught || t.NearDoor || t.DraughtExposed || t.Zone == ZoneNearDoor
}

// InterpretedNote records how a free-text guest instruction was handled.
type InterpretedNote struct {
	ID           string `json:"id"`
	GuestID      string `json:"guestId,omitempty"`
	GuestName    string `json:"guestName,omitempty"`
	SourceText   string `json:"sourceText"`
	Status       string `json:"status"` // "applied" | "suggested" | "already_applied" | "acknowledged" | "unsupported"
	Summary      string `json:"summary"`
	ConstraintID string `json:"constraintId,omitempty"`
}

// Constraint models an explicit rule across one or more guests (and optionally a table/zone).
type Constraint struct {
	ID       string         `json:"id"`
	Type     ConstraintType `json:"type"`
	Severity Severity       `json:"severity"`
	Weight   float64        `json:"weight,omitempty"` // Optional override for soft constraints
	GuestIDs []string       `json:"guestIds"`
	TableID  string         `json:"tableId,omitempty"`
	Zone     TableZone      `json:"zone,omitempty"`
	Reason   string         `json:"reason,omitempty"`
	Source   string         `json:"source,omitempty"` // e.g. "manual", "guest_field", "note", "family"
	Active   bool           `json:"active"`
}

// UnmarshalJSON defaults Active to true when omitted from JSON input while respecting explicit false.
func (c *Constraint) UnmarshalJSON(data []byte) error {
	type alias Constraint
	aux := struct {
		*alias
		Active *bool `json:"active"`
	}{
		alias: (*alias)(c),
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if aux.Active == nil {
		c.Active = true
	} else {
		c.Active = *aux.Active
	}
	return nil
}

// PenaltyConfig controls relative weights between hard invariants, soft prefs, and move stability.
// Hard weights are orders of magnitude larger than soft weights so Simulated Annealing always
// eliminates hard conflicts before optimizing comfort preferences.
type PenaltyConfig struct {
	// Hard constraint penalties
	CapacityOverflow      float64 `json:"capacityOverflow"`
	WheelchairMismatch    float64 `json:"wheelchairMismatch"`
	MustSeparateViolation float64 `json:"mustSeparateViolation"`
	PinViolation          float64 `json:"pinViolation"`

	// Soft constraint penalties
	FamilySplitPenalty     float64 `json:"familySplitPenalty"`     // Per extra table spanned beyond theoretical minimum
	FamilyCohesionPenalty  float64 `json:"familyCohesionPenalty"`  // Smooth intra-group concentration penalty
	KeepTogetherPenalty    float64 `json:"keepTogetherPenalty"`    // Per unfulfilled custom keep_together pair
	SeniorDraughtPenalty   float64 `json:"seniorDraughtPenalty"`   // Senior seated at nearDoorOrDraught table
	ZonePreferencePenalty  float64 `json:"zonePreferencePenalty"`  // Requested VIP/warm zone unmet
	MoveDisruptionPenalty  float64 `json:"moveDisruptionPenalty"`  // Stability penalty per moved previously-seated guest
	KeepTogetherHardWeight float64 `json:"keepTogetherHardWeight"` // Hard penalty for explicit must-sit-together rules
}

// DefaultPenaltyConfig returns balanced, production-tested weights.
func DefaultPenaltyConfig() PenaltyConfig {
	return PenaltyConfig{
		CapacityOverflow:       10000.0,
		WheelchairMismatch:     12000.0,
		MustSeparateViolation:  15000.0,
		PinViolation:           10000.0,
		KeepTogetherHardWeight: 14000.0,

		FamilySplitPenalty:    60.0,
		FamilyCohesionPenalty: 80.0,
		KeepTogetherPenalty:   70.0,
		SeniorDraughtPenalty:  75.0,
		ZonePreferencePenalty: 45.0,
		MoveDisruptionPenalty: 150.0,
	}
}

// MergeOverrides fills zero fields from defaults (allowing partial weight overrides in API requests).
func (p PenaltyConfig) WithDefaults() PenaltyConfig {
	def := DefaultPenaltyConfig()
	if p.CapacityOverflow <= 0 {
		p.CapacityOverflow = def.CapacityOverflow
	}
	if p.WheelchairMismatch <= 0 {
		p.WheelchairMismatch = def.WheelchairMismatch
	}
	if p.MustSeparateViolation <= 0 {
		p.MustSeparateViolation = def.MustSeparateViolation
	}
	if p.PinViolation <= 0 {
		p.PinViolation = def.PinViolation
	}
	if p.FamilySplitPenalty <= 0 {
		p.FamilySplitPenalty = def.FamilySplitPenalty
	}
	if p.FamilyCohesionPenalty <= 0 {
		p.FamilyCohesionPenalty = def.FamilyCohesionPenalty
	}
	if p.KeepTogetherPenalty <= 0 {
		p.KeepTogetherPenalty = def.KeepTogetherPenalty
	}
	if p.SeniorDraughtPenalty <= 0 {
		p.SeniorDraughtPenalty = def.SeniorDraughtPenalty
	}
	if p.ZonePreferencePenalty <= 0 {
		p.ZonePreferencePenalty = def.ZonePreferencePenalty
	}
	if p.MoveDisruptionPenalty <= 0 {
		p.MoveDisruptionPenalty = def.MoveDisruptionPenalty
	}
	if p.KeepTogetherHardWeight <= 0 {
		p.KeepTogetherHardWeight = def.KeepTogetherHardWeight
	}
	return p
}

// Violation describes an unresolvable hard conflict or relaxed soft constraint in human-readable form.
type Violation struct {
	Code         string   `json:"code"`
	Severity     Severity `json:"severity"`
	Message      string   `json:"message"`
	TableID      string   `json:"tableId,omitempty"`
	GroupID      string   `json:"groupId,omitempty"`
	GuestIDs     []string `json:"guestIds,omitempty"`
	ConstraintID string   `json:"constraintId,omitempty"`
	Penalty      float64  `json:"penalty"`
}

// GuestMove records a single guest table change during re-solving.
type GuestMove struct {
	GuestID     string `json:"guestId"`
	GuestName   string `json:"guestName"`
	FromTableID string `json:"fromTableId,omitempty"`
	ToTableID   string `json:"toTableId"`
	Reason      string `json:"reason,omitempty"`
}

// DisruptionReport summarizes stability when re-solving after last-minute RSVPs or rule changes.
type DisruptionReport struct {
	BaseVersion     int         `json:"baseVersion"`
	PreviousSeated  int         `json:"previousSeated"`
	MovedCount      int         `json:"movedCount"`
	NewlyAddedCount int         `json:"newlyAddedCount"`
	ChurnPercent    float64     `json:"churnPercent"`
	MovedGuests     []GuestMove `json:"movedGuests,omitempty"`
}

// SolverMetrics summarizes solver output quality, speed, and disruption.
type SolverMetrics struct {
	TotalPenalty       float64 `json:"totalPenalty"`
	HardPenalty        float64 `json:"hardPenalty"`
	SoftPenalty        float64 `json:"softPenalty"`
	HardViolationCount int     `json:"hardViolationCount"`
	SoftRelaxedCount   int     `json:"softRelaxedCount"`
	Feasible           bool    `json:"feasible"`
	ExecutionTimeMs    int64   `json:"executionTimeMs"`
	DisruptionCount    int     `json:"disruptionCount"` // Number of previously seated guests moved
	NewlySeatedCount   int     `json:"newlySeatedCount"`
	FamiliesTogether   int     `json:"familiesTogether"`
	FamiliesTotal      int     `json:"familiesTotal"`
	SeatsUsed          int     `json:"seatsUsed"`
	SeatsCapacity      int     `json:"seatsCapacity"`
	Iterations         int64   `json:"iterations"`
	TimedOut           bool    `json:"timedOut"`
}

// SeatingPlan is the versioned aggregate root for an event's seating arrangement.
// In AWS, metadata lives in DynamoDB and full plan snapshots live in S3 keyed by PlanID + Version.
type SeatingPlan struct {
	ID                   string              `json:"id"`
	Name                 string              `json:"name"`
	Version              int                 `json:"version"`
	IsDemo               bool                `json:"isDemo,omitempty"`
	Settings             PlanSettings        `json:"settings"`
	Guests               []Guest             `json:"guests"`
	Groups               []Group             `json:"groups"`
	Tables               []Table             `json:"tables"`
	Constraints          []Constraint        `json:"constraints"`
	InterpretedNotes     []InterpretedNote   `json:"interpretedNotes,omitempty"`
	InfeasibilityReasons []string            `json:"infeasibilityReasons,omitempty"`
	PenaltyConfig        PenaltyConfig       `json:"penaltyConfig"`
	Assignments          map[string]string   `json:"assignments"`           // guestId -> tableId
	TableGuests          map[string][]string `json:"tableGuests"`           // tableId -> []guestId
	Metrics              *SolverMetrics      `json:"metrics,omitempty"`
	Violations           []Violation         `json:"violations,omitempty"`
	Disruption           *DisruptionReport   `json:"disruption,omitempty"`
	LastJobID            string              `json:"lastJobId,omitempty"`
	CreatedAt            time.Time           `json:"createdAt"`
	UpdatedAt            time.Time           `json:"updatedAt"`
}

// EffectiveSettings fills defaults when Settings is zero-valued (e.g., direct Go test construction).
func (p SeatingPlan) EffectiveSettings() PlanSettings {
	s := p.Settings
	if s.FamilyGroupingMode == "" {
		s.SeniorAvoidDraught = true
		s.FamilyGroupingMode = FamilyGroupingSoft
	}
	return s
}

// PlanSummary is a lightweight view returned when listing plans.
type PlanSummary struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Version     int            `json:"version"`
	IsDemo      bool           `json:"isDemo,omitempty"`
	GuestCount  int            `json:"guestCount"`
	TableCount  int            `json:"tableCount"`
	GroupCount  int            `json:"groupCount"`
	LastJobID   string         `json:"lastJobId,omitempty"`
	Metrics     *SolverMetrics `json:"metrics,omitempty"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
}

// SolveJob tracks an asynchronous solver execution so the UI can poll /api/jobs/{jobId}.
type SolveJob struct {
	ID             string         `json:"jobId"`
	PlanID         string         `json:"planId"`
	Status         JobStatus      `json:"status"`
	Progress       int            `json:"progress"` // 0..100
	Mode           SolveMode      `json:"mode"`
	BaseVersion    int            `json:"baseVersion"`
	ResultVersion  int            `json:"resultVersion,omitempty"`
	TimeBudgetMs   int            `json:"timeBudgetMs"`
	Metrics        *SolverMetrics `json:"metrics,omitempty"`
	ErrorCode      string         `json:"errorCode,omitempty"`
	ErrorMessage   string         `json:"errorMessage,omitempty"`
	CreatedAt      time.Time      `json:"createdAt"`
	StartedAt      *time.Time     `json:"startedAt,omitempty"`
	CompletedAt    *time.Time     `json:"completedAt,omitempty"`
}

// Clone produces a deep copy of SeatingPlan so async goroutines never race with concurrent reads/writes.
func (p SeatingPlan) Clone() SeatingPlan {
	cp := p

	cp.Guests = make([]Guest, len(p.Guests))
	for i, g := range p.Guests {
		cp.Guests[i] = g
		if len(g.Tags) > 0 {
			cp.Guests[i].Tags = append([]string(nil), g.Tags...)
		}
		if len(g.MustSitWith) > 0 {
			cp.Guests[i].MustSitWith = append([]string(nil), g.MustSitWith...)
		}
		if len(g.MustSeparateFrom) > 0 {
			cp.Guests[i].MustSeparateFrom = append([]string(nil), g.MustSeparateFrom...)
		}
		if len(g.AcknowledgedNotes) > 0 {
			cp.Guests[i].AcknowledgedNotes = append([]string(nil), g.AcknowledgedNotes...)
		}
	}

	cp.Groups = make([]Group, len(p.Groups))
	copy(cp.Groups, p.Groups)
	cp.Tables = make([]Table, len(p.Tables))
	for i, t := range p.Tables {
		cp.Tables[i] = t
		if len(t.Properties) > 0 {
			cp.Tables[i].Properties = append([]string(nil), t.Properties...)
		}
	}

	cp.Constraints = make([]Constraint, len(p.Constraints))
	for i, c := range p.Constraints {
		cp.Constraints[i] = c
		if len(c.GuestIDs) > 0 {
			cp.Constraints[i].GuestIDs = append([]string(nil), c.GuestIDs...)
		}
	}
	if len(p.InterpretedNotes) > 0 {
		cp.InterpretedNotes = append([]InterpretedNote(nil), p.InterpretedNotes...)
	}
	if len(p.InfeasibilityReasons) > 0 {
		cp.InfeasibilityReasons = append([]string(nil), p.InfeasibilityReasons...)
	}

	if p.Assignments != nil {
		cp.Assignments = make(map[string]string, len(p.Assignments))
		for k, v := range p.Assignments {
			cp.Assignments[k] = v
		}
	}
	if p.TableGuests != nil {
		cp.TableGuests = make(map[string][]string, len(p.TableGuests))
		for k, v := range p.TableGuests {
			cp.TableGuests[k] = append([]string(nil), v...)
		}
	}
	if p.Metrics != nil {
		m := *p.Metrics
		cp.Metrics = &m
	}
	if p.Violations != nil {
		cp.Violations = make([]Violation, len(p.Violations))
		for i, v := range p.Violations {
			cp.Violations[i] = v
			if len(v.GuestIDs) > 0 {
				cp.Violations[i].GuestIDs = append([]string(nil), v.GuestIDs...)
			}
		}
	}
	if p.Disruption != nil {
		d := *p.Disruption
		if len(d.MovedGuests) > 0 {
			d.MovedGuests = append([]GuestMove(nil), d.MovedGuests...)
		}
		cp.Disruption = &d
	}

	return cp
}

// Summary returns a compact PlanSummary without large guest/assignment payloads.
func (p *SeatingPlan) Summary() PlanSummary {
	var m *SolverMetrics
	if p.Metrics != nil {
		mc := *p.Metrics
		m = &mc
	}
	return PlanSummary{
		ID:         p.ID,
		Name:       p.Name,
		Version:    p.Version,
		IsDemo:     p.IsDemo,
		GuestCount: len(p.Guests),
		TableCount: len(p.Tables),
		GroupCount: len(p.Groups),
		LastJobID:  p.LastJobID,
		Metrics:    m,
		CreatedAt:  p.CreatedAt,
		UpdatedAt:  p.UpdatedAt,
	}
}

// Validate checks structural integrity of guests, tables, groups, and constraints.
func (p *SeatingPlan) Validate() error {
	if strings.TrimSpace(p.Name) == "" {
		return &ValidationError{Field: "name", Message: "plan name is required"}
	}

	tableIDs := make(map[string]struct{}, len(p.Tables))
	for i, t := range p.Tables {
		if strings.TrimSpace(t.ID) == "" {
			return &ValidationError{Field: fmt.Sprintf("tables[%d].id", i), Message: "table id is required"}
		}
		if _, dup := tableIDs[t.ID]; dup {
			return &ValidationError{Field: fmt.Sprintf("tables[%d].id", i), Message: fmt.Sprintf("duplicate table id %q", t.ID)}
		}
		if t.Capacity <= 0 {
			return &ValidationError{Field: fmt.Sprintf("tables[%d].capacity", i), Message: "table capacity must be > 0"}
		}
		if !isValidZone(t.Zone) {
			return &ValidationError{Field: fmt.Sprintf("tables[%d].zone", i), Message: fmt.Sprintf("invalid zone %q", t.Zone)}
		}
		tableIDs[t.ID] = struct{}{}
	}

	groupIDs := make(map[string]struct{}, len(p.Groups))
	for i, grp := range p.Groups {
		if strings.TrimSpace(grp.ID) == "" {
			return &ValidationError{Field: fmt.Sprintf("groups[%d].id", i), Message: "group id is required"}
		}
		if _, dup := groupIDs[grp.ID]; dup {
			return &ValidationError{Field: fmt.Sprintf("groups[%d].id", i), Message: fmt.Sprintf("duplicate group id %q", grp.ID)}
		}
		groupIDs[grp.ID] = struct{}{}
	}

	guestIDs := make(map[string]struct{}, len(p.Guests))
	for i, g := range p.Guests {
		if strings.TrimSpace(g.ID) == "" {
			return &ValidationError{Field: fmt.Sprintf("guests[%d].id", i), Message: "guest id is required"}
		}
		if strings.TrimSpace(g.Name) == "" {
			return &ValidationError{Field: fmt.Sprintf("guests[%d].name", i), Message: "guest name is required"}
		}
		if _, dup := guestIDs[g.ID]; dup {
			return &ValidationError{Field: fmt.Sprintf("guests[%d].id", i), Message: fmt.Sprintf("duplicate guest id %q", g.ID)}
		}
		if g.PreferredZone != "" && !isValidZone(g.PreferredZone) {
			return &ValidationError{Field: fmt.Sprintf("guests[%d].preferredZone", i), Message: fmt.Sprintf("invalid zone %q", g.PreferredZone)}
		}
		if g.PinnedTableID != "" {
			if _, ok := tableIDs[g.PinnedTableID]; !ok {
				return &ValidationError{Field: fmt.Sprintf("guests[%d].pinnedTableId", i), Message: fmt.Sprintf("unknown table %q", g.PinnedTableID)}
			}
		}
		guestIDs[g.ID] = struct{}{}
	}

	for i, g := range p.Guests {
		for _, otherID := range g.MustSitWith {
			if otherID == g.ID {
				return &ValidationError{Field: fmt.Sprintf("guests[%d].mustSitWith", i), Message: fmt.Sprintf("guest %q cannot require sitting with themselves", g.Name)}
			}
			if _, ok := guestIDs[otherID]; !ok {
				return &ValidationError{Field: fmt.Sprintf("guests[%d].mustSitWith", i), Message: fmt.Sprintf("unknown guest %q referenced by %q", otherID, g.Name)}
			}
		}
		for _, otherID := range g.MustSeparateFrom {
			if otherID == g.ID {
				return &ValidationError{Field: fmt.Sprintf("guests[%d].mustSeparateFrom", i), Message: fmt.Sprintf("guest %q cannot require separating from themselves", g.Name)}
			}
			if _, ok := guestIDs[otherID]; !ok {
				return &ValidationError{Field: fmt.Sprintf("guests[%d].mustSeparateFrom", i), Message: fmt.Sprintf("unknown guest %q referenced by %q", otherID, g.Name)}
			}
		}
	}

	for i, c := range p.Constraints {
		if strings.TrimSpace(c.ID) == "" {
			return &ValidationError{Field: fmt.Sprintf("constraints[%d].id", i), Message: "constraint id is required"}
		}
		if err := ValidateConstraint(c, guestIDs, tableIDs); err != nil {
			return err
		}
	}

	return nil
}

// ValidateConstraint validates a single constraint against known guest and table IDs.
func ValidateConstraint(c Constraint, guestIDs, tableIDs map[string]struct{}) error {
	switch c.Type {
	case ConstraintMustSeparate:
		if len(c.GuestIDs) != 2 {
			return &ValidationError{Field: "constraints.guestIds", Message: "must_separate requires exactly 2 guestIds"}
		}
		if c.GuestIDs[0] == c.GuestIDs[1] {
			return &ValidationError{Field: "constraints.guestIds", Message: "must_separate cannot target the same guest twice"}
		}
	case ConstraintKeepTogether:
		if len(c.GuestIDs) < 2 {
			return &ValidationError{Field: "constraints.guestIds", Message: "keep_together requires at least 2 guestIds"}
		}
	case ConstraintPinTable:
		if len(c.GuestIDs) < 1 {
			return &ValidationError{Field: "constraints.guestIds", Message: "pin_table requires at least 1 guestId"}
		}
		if _, ok := tableIDs[c.TableID]; !ok {
			return &ValidationError{Field: "constraints.tableId", Message: fmt.Sprintf("unknown table %q", c.TableID)}
		}
	case ConstraintAvoidDraught:
		if len(c.GuestIDs) < 1 {
			return &ValidationError{Field: "constraints.guestIds", Message: "avoid_draught requires at least 1 guestId"}
		}
	case ConstraintPreferZone:
		if len(c.GuestIDs) < 1 {
			return &ValidationError{Field: "constraints.guestIds", Message: "prefer_zone requires at least 1 guestId"}
		}
		if !isValidZone(c.Zone) || c.Zone == "" {
			return &ValidationError{Field: "constraints.zone", Message: fmt.Sprintf("invalid zone %q", c.Zone)}
		}
	default:
		return &ValidationError{Field: "constraints.type", Message: fmt.Sprintf("unsupported constraint type %q", c.Type)}
	}

	if c.Severity != "" && c.Severity != SeverityHard && c.Severity != SeveritySoft {
		return &ValidationError{Field: "constraints.severity", Message: fmt.Sprintf("invalid severity %q", c.Severity)}
	}

	for _, gid := range c.GuestIDs {
		if _, ok := guestIDs[gid]; !ok {
			return &ValidationError{Field: "constraints.guestIds", Message: fmt.Sprintf("unknown guest %q", gid)}
		}
	}
	return nil
}

// NormalizeZone canonicalizes alternate zone spellings from clients.
func NormalizeZone(raw string) TableZone {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "none", "no_preference", "no-preference", "any":
		return ""
	case "standard":
		return ZoneStandard
	case "neutral":
		return ZoneNeutral
	case "vip":
		return ZoneVIP
	case "warm":
		return ZoneWarm
	case "dancefloor", "dance_floor", "dance-floor":
		return ZoneDanceFloor
	case "near-door", "near_door", "neardoor", "door":
		return ZoneNearDoor
	default:
		return TableZone(strings.ToLower(strings.TrimSpace(raw)))
	}
}

// NormalizeAgeCategory canonicalizes guest age categories.
func NormalizeAgeCategory(raw string) AgeCategory {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return ""
	case "adult":
		return AgeAdult
	case "child", "kid":
		return AgeChild
	case "senior", "elder", "elderly":
		return AgeSenior
	default:
		return AgeCategory(strings.ToLower(strings.TrimSpace(raw)))
	}
}

// ZonesMatch returns true if tableZone satisfies preferredZone (treating neutral and standard as interchangeable).
func ZonesMatch(tableZone, preferredZone TableZone) bool {
	if preferredZone == "" {
		return true
	}
	tz := NormalizeZone(string(tableZone))
	pz := NormalizeZone(string(preferredZone))
	if tz == "" {
		tz = ZoneStandard
	}
	if tz == pz {
		return true
	}
	if (pz == ZoneNeutral || pz == ZoneStandard) && (tz == ZoneNeutral || tz == ZoneStandard) {
		return true
	}
	return false
}

func isValidZone(z TableZone) bool {
	switch NormalizeZone(string(z)) {
	case "", ZoneStandard, ZoneNeutral, ZoneVIP, ZoneWarm, ZoneDanceFloor, ZoneNearDoor:
		return true
	default:
		return false
	}
}
