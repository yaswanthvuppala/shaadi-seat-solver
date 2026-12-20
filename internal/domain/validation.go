package domain

import (
	"fmt"
	"sort"
	"strings"
)

// ValidationIssue describes a structural error, infeasibility explanation, or soft warning.
type ValidationIssue struct {
	Code       string   `json:"code"`
	Severity   string   `json:"severity"` // "error" | "warning"
	Category   string   `json:"category"` // "structure" | "reference" | "capacity" | "accessibility" | "conflict" | "note"
	Message    string   `json:"message"`
	GuestIDs   []string `json:"guestIds,omitempty"`
	TableIDs   []string `json:"tableIds,omitempty"`
	RuleIDs    []string `json:"ruleIds,omitempty"`
	Suggestion string   `json:"suggestion,omitempty"`
}

// ValidationReport summarizes readiness, counts, references, and hard-constraint feasibility.
type ValidationReport struct {
	Valid            bool              `json:"valid"`
	Feasible         bool              `json:"feasible"`
	CanSolve         bool              `json:"canSolve"`
	TotalGuests      int               `json:"totalGuests"`
	TotalSeats       int               `json:"totalSeats"`
	SeatSurplus      int               `json:"seatSurplus"`
	WheelchairGuests int               `json:"wheelchairGuests"`
	AccessibleTables int               `json:"accessibleTables"`
	AccessibleSeats  int               `json:"accessibleSeats"`
	SeniorGuests     int               `json:"seniorGuests"`
	DraughtFreeSeats int               `json:"draughtFreeSeats"`
	WarmSeats        int               `json:"warmSeats"`
	VIPSeats         int               `json:"vipSeats"`
	ActiveRuleCount  int               `json:"activeRuleCount"`
	HardRuleCount    int               `json:"hardRuleCount"`
	SoftRuleCount    int               `json:"softRuleCount"`
	Errors           []ValidationIssue `json:"errors"`
	Warnings         []ValidationIssue `json:"warnings"`
	UnparsedNotes    []InterpretedNote `json:"unparsedNotes,omitempty"`
}

// SyncGuestRelationConstraints keeps guest-level mustSitWith and mustSeparateFrom arrays
// materialized as real structured Constraint entries (source="guest_field") without duplicates.
func SyncGuestRelationConstraints(plan *SeatingPlan, makeID func(prefix string) string) {
	// Keep all constraints NOT auto-generated from guest fields.
	retained := make([]Constraint, 0, len(plan.Constraints))
	manualSepPairs := make(map[string]struct{})
	manualTogPairs := make(map[string]struct{})
	for _, c := range plan.Constraints {
		if c.Source == "guest_field" {
			continue
		}
		retained = append(retained, c)
		if !c.Active {
			continue
		}
		if c.Type == ConstraintMustSeparate && len(c.GuestIDs) == 2 {
			manualSepPairs[canonicalPair(c.GuestIDs[0], c.GuestIDs[1])] = struct{}{}
		}
		if c.Type == ConstraintKeepTogether && len(c.GuestIDs) == 2 && c.Severity == SeverityHard {
			manualTogPairs[canonicalPair(c.GuestIDs[0], c.GuestIDs[1])] = struct{}{}
		}
	}

	guestName := make(map[string]string, len(plan.Guests))
	for _, g := range plan.Guests {
		guestName[g.ID] = g.Name
	}

	seenSep := make(map[string]struct{})
	seenTog := make(map[string]struct{})

	for _, g := range plan.Guests {
		for _, otherID := range g.MustSitWith {
			if otherID == "" || otherID == g.ID {
				continue
			}
			if _, exists := guestName[otherID]; !exists {
				continue
			}
			key := canonicalPair(g.ID, otherID)
			if _, dup := seenTog[key]; dup {
				continue
			}
			if _, manual := manualTogPairs[key]; manual {
				continue
			}
			seenTog[key] = struct{}{}
			a, b := orderedPair(g.ID, otherID)
			id := fmt.Sprintf("cst_gf_tog_%s_%s", a, b)
			if makeID != nil {
				id = makeID("cst")
			}
			retained = append(retained, Constraint{
				ID:       id,
				Type:     ConstraintKeepTogether,
				Severity: SeverityHard,
				GuestIDs: []string{a, b},
				Reason:   fmt.Sprintf("Guest rule: keep %s and %s together", guestName[a], guestName[b]),
				Source:   "guest_field",
				Active:   true,
			})
		}

		for _, otherID := range g.MustSeparateFrom {
			if otherID == "" || otherID == g.ID {
				continue
			}
			if _, exists := guestName[otherID]; !exists {
				continue
			}
			key := canonicalPair(g.ID, otherID)
			if _, dup := seenSep[key]; dup {
				continue
			}
			if _, manual := manualSepPairs[key]; manual {
				continue
			}
			seenSep[key] = struct{}{}
			a, b := orderedPair(g.ID, otherID)
			id := fmt.Sprintf("cst_gf_sep_%s_%s", a, b)
			if makeID != nil {
				id = makeID("cst")
			}
			retained = append(retained, Constraint{
				ID:       id,
				Type:     ConstraintMustSeparate,
				Severity: SeverityHard,
				GuestIDs: []string{a, b},
				Reason:   fmt.Sprintf("Guest rule: separate %s from %s", guestName[a], guestName[b]),
				Source:   "guest_field",
				Active:   true,
			})
		}
	}

	plan.Constraints = retained
}

// AnalyzePlan validates structural references and detects provable hard-constraint infeasibilities.
func AnalyzePlan(plan SeatingPlan) ValidationReport {
	report := ValidationReport{
		Valid:    true,
		Feasible: true,
		Errors:   []ValidationIssue{},
		Warnings: []ValidationIssue{},
	}

	settings := plan.EffectiveSettings()

	if strings.TrimSpace(plan.Name) == "" {
		report.Valid = false
		report.Errors = append(report.Errors, ValidationIssue{
			Code:       "MISSING_EVENT_NAME",
			Severity:   "error",
			Category:   "structure",
			Message:    "Event name is required before generating a seating plan.",
			Suggestion: "Enter an event name in Event Setup.",
		})
	}

	tableByID := make(map[string]Table, len(plan.Tables))
	maxTableCap := 0
	maxAccessibleCap := 0
	for i, t := range plan.Tables {
		if strings.TrimSpace(t.ID) == "" {
			report.Valid = false
			report.Errors = append(report.Errors, ValidationIssue{
				Code:     "MISSING_TABLE_ID",
				Severity: "error",
				Category: "structure",
				Message:  fmt.Sprintf("Table at position %d is missing an ID.", i+1),
			})
			continue
		}
		if _, dup := tableByID[t.ID]; dup {
			report.Valid = false
			report.Errors = append(report.Errors, ValidationIssue{
				Code:     "DUPLICATE_TABLE_ID",
				Severity: "error",
				Category: "structure",
				Message:  fmt.Sprintf("Duplicate table ID %q.", t.ID),
				TableIDs: []string{t.ID},
			})
			continue
		}
		if t.Capacity <= 0 {
			report.Valid = false
			report.Errors = append(report.Errors, ValidationIssue{
				Code:     "INVALID_TABLE_CAPACITY",
				Severity: "error",
				Category: "structure",
				Message:  fmt.Sprintf("Table %q must have capacity greater than 0.", nonEmptyStr(t.Label, t.ID)),
				TableIDs: []string{t.ID},
			})
		}
		if !isValidZone(t.Zone) {
			report.Valid = false
			report.Errors = append(report.Errors, ValidationIssue{
				Code:     "INVALID_TABLE_ZONE",
				Severity: "error",
				Category: "structure",
				Message:  fmt.Sprintf("Table %q has invalid zone %q.", nonEmptyStr(t.Label, t.ID), t.Zone),
				TableIDs: []string{t.ID},
			})
		}
		tableByID[t.ID] = t
		report.TotalSeats += maxInt(0, t.Capacity)
		if t.Capacity > maxTableCap {
			maxTableCap = t.Capacity
		}
		if t.WheelchairAccessible {
			report.AccessibleTables++
			report.AccessibleSeats += maxInt(0, t.Capacity)
			if t.Capacity > maxAccessibleCap {
				maxAccessibleCap = t.Capacity
			}
		}
		if !t.HasDraught() {
			report.DraughtFreeSeats += maxInt(0, t.Capacity)
		}
		if ZonesMatch(t.Zone, ZoneWarm) {
			report.WarmSeats += maxInt(0, t.Capacity)
		}
		if ZonesMatch(t.Zone, ZoneVIP) {
			report.VIPSeats += maxInt(0, t.Capacity)
		}
	}

	groupByID := make(map[string]Group, len(plan.Groups))
	for i, grp := range plan.Groups {
		if strings.TrimSpace(grp.ID) == "" {
			report.Valid = false
			report.Errors = append(report.Errors, ValidationIssue{
				Code:     "MISSING_GROUP_ID",
				Severity: "error",
				Category: "structure",
				Message:  fmt.Sprintf("Family/group at position %d is missing an ID.", i+1),
			})
			continue
		}
		if _, dup := groupByID[grp.ID]; dup {
			report.Valid = false
			report.Errors = append(report.Errors, ValidationIssue{
				Code:     "DUPLICATE_GROUP_ID",
				Severity: "error",
				Category: "structure",
				Message:  fmt.Sprintf("Duplicate family/group ID %q.", grp.ID),
			})
			continue
		}
		groupByID[grp.ID] = grp
	}

	guestByID := make(map[string]Guest, len(plan.Guests))
	var wheelchairGuests []Guest
	var warmWant, vipWant, draughtWant int
	groupMembers := make(map[string][]Guest)

	for i, g := range plan.Guests {
		if strings.TrimSpace(g.ID) == "" {
			report.Valid = false
			report.Errors = append(report.Errors, ValidationIssue{
				Code:     "MISSING_GUEST_ID",
				Severity: "error",
				Category: "structure",
				Message:  fmt.Sprintf("Guest at position %d is missing an ID.", i+1),
			})
			continue
		}
		if strings.TrimSpace(g.Name) == "" {
			report.Valid = false
			report.Errors = append(report.Errors, ValidationIssue{
				Code:     "MISSING_GUEST_NAME",
				Severity: "error",
				Category: "structure",
				Message:  fmt.Sprintf("Guest %q is missing a name.", g.ID),
				GuestIDs: []string{g.ID},
			})
		}
		if _, dup := guestByID[g.ID]; dup {
			report.Valid = false
			report.Errors = append(report.Errors, ValidationIssue{
				Code:     "DUPLICATE_GUEST_ID",
				Severity: "error",
				Category: "structure",
				Message:  fmt.Sprintf("Duplicate guest ID %q.", g.ID),
				GuestIDs: []string{g.ID},
			})
			continue
		}
		guestByID[g.ID] = g
		if g.AgeCategory != "" && g.AgeCategory != AgeAdult && g.AgeCategory != AgeChild && g.AgeCategory != AgeSenior {
			report.Valid = false
			report.Errors = append(report.Errors, ValidationIssue{
				Code:     "INVALID_AGE_CATEGORY",
				Severity: "error",
				Category: "structure",
				Message:  fmt.Sprintf("Guest %q has invalid age category %q.", g.Name, g.AgeCategory),
				GuestIDs: []string{g.ID},
			})
		}
		if g.PreferredZone != "" && !isValidZone(g.PreferredZone) {
			report.Valid = false
			report.Errors = append(report.Errors, ValidationIssue{
				Code:     "INVALID_PREFERRED_ZONE",
				Severity: "error",
				Category: "structure",
				Message:  fmt.Sprintf("Guest %q has invalid preferred zone %q.", g.Name, g.PreferredZone),
				GuestIDs: []string{g.ID},
			})
		}
		if g.PinnedTableID != "" {
			if _, ok := tableByID[g.PinnedTableID]; !ok {
				report.Valid = false
				report.Errors = append(report.Errors, ValidationIssue{
					Code:     "INVALID_TABLE_REFERENCE",
					Severity: "error",
					Category: "reference",
					Message:  fmt.Sprintf("Guest %q is pinned to unknown table %q.", g.Name, g.PinnedTableID),
					GuestIDs: []string{g.ID},
					TableIDs: []string{g.PinnedTableID},
				})
			}
		}
		if g.GroupID != "" {
			groupMembers[g.GroupID] = append(groupMembers[g.GroupID], g)
			if _, ok := groupByID[g.GroupID]; !ok {
				report.Warnings = append(report.Warnings, ValidationIssue{
					Code:     "UNREGISTERED_GROUP",
					Severity: "warning",
					Category: "reference",
					Message:  fmt.Sprintf("Guest %q references group ID %q that has no registered family metadata; grouping by ID anyway.", g.Name, g.GroupID),
					GuestIDs: []string{g.ID},
				})
			}
		}
		if g.RequiresWheelchair {
			report.WheelchairGuests++
			wheelchairGuests = append(wheelchairGuests, g)
		}
		if g.IsEffectiveSenior() {
			report.SeniorGuests++
		}
		if g.AvoidDraught || (g.IsEffectiveSenior() && settings.SeniorAvoidDraught) {
			draughtWant++
		}
		if ZonesMatch(g.PreferredZone, ZoneWarm) && g.PreferredZone != "" {
			warmWant++
		}
		if ZonesMatch(g.PreferredZone, ZoneVIP) && g.PreferredZone != "" {
			vipWant++
		}
	}

	report.TotalGuests = len(guestByID)
	report.SeatSurplus = report.TotalSeats - report.TotalGuests

	if report.TotalGuests == 0 {
		report.Valid = false
		report.Errors = append(report.Errors, ValidationIssue{
			Code:       "NO_GUESTS",
			Severity:   "error",
			Category:   "structure",
			Message:    "No guests have been registered yet.",
			Suggestion: "Add at least one guest or import a CSV in Event Setup.",
		})
	}
	if len(tableByID) == 0 {
		report.Valid = false
		report.Errors = append(report.Errors, ValidationIssue{
			Code:       "NO_TABLES",
			Severity:   "error",
			Category:   "structure",
			Message:    "No tables have been configured yet.",
			Suggestion: "Add at least one table in Table Setup.",
		})
	}

	// Validate guest-level relationship references.
	for _, g := range plan.Guests {
		for _, otherID := range g.MustSitWith {
			if otherID == g.ID {
				report.Valid = false
				report.Errors = append(report.Errors, ValidationIssue{
					Code:     "SELF_REFERENCE",
					Severity: "error",
					Category: "reference",
					Message:  fmt.Sprintf("Guest %q cannot have a must-sit-with rule referencing themselves.", g.Name),
					GuestIDs: []string{g.ID},
				})
			} else if _, ok := guestByID[otherID]; !ok {
				report.Valid = false
				report.Errors = append(report.Errors, ValidationIssue{
					Code:     "INVALID_GUEST_REFERENCE",
					Severity: "error",
					Category: "reference",
					Message:  fmt.Sprintf("Guest %q references unknown guest %q in mustSitWith.", g.Name, otherID),
					GuestIDs: []string{g.ID, otherID},
				})
			}
		}
		for _, otherID := range g.MustSeparateFrom {
			if otherID == g.ID {
				report.Valid = false
				report.Errors = append(report.Errors, ValidationIssue{
					Code:     "SELF_REFERENCE",
					Severity: "error",
					Category: "reference",
					Message:  fmt.Sprintf("Guest %q cannot have a must-separate rule referencing themselves.", g.Name),
					GuestIDs: []string{g.ID},
				})
			} else if _, ok := guestByID[otherID]; !ok {
				report.Valid = false
				report.Errors = append(report.Errors, ValidationIssue{
					Code:     "INVALID_GUEST_REFERENCE",
					Severity: "error",
					Category: "reference",
					Message:  fmt.Sprintf("Guest %q references unknown guest %q in mustSeparateFrom.", g.Name, otherID),
					GuestIDs: []string{g.ID, otherID},
				})
			}
		}
	}

	// Validate constraints and count active rules.
	guestIDSet := make(map[string]struct{}, len(guestByID))
	for id := range guestByID {
		guestIDSet[id] = struct{}{}
	}
	tableIDSet := make(map[string]struct{}, len(tableByID))
	for id := range tableByID {
		tableIDSet[id] = struct{}{}
	}

	uf := newUnionFind(plan.Guests)
	hardTogetherReason := make(map[string]string) // pair -> label
	var activeConstraints []Constraint
	pinnedTablesByGuest := make(map[string]map[string][]string) // guestID -> tableID -> ruleIDs

	recordPin := func(gid, tid, ruleID string) {
		if pinnedTablesByGuest[gid] == nil {
			pinnedTablesByGuest[gid] = make(map[string][]string)
		}
		pinnedTablesByGuest[gid][tid] = append(pinnedTablesByGuest[gid][tid], ruleID)
	}

	for _, g := range plan.Guests {
		if g.PinnedTableID != "" {
			if _, ok := tableByID[g.PinnedTableID]; ok {
				recordPin(g.ID, g.PinnedTableID, "guest_pin:"+g.ID)
			}
		}
		for _, otherID := range g.MustSitWith {
			if otherID != g.ID && otherID != "" {
				if _, ok := guestByID[otherID]; ok {
					uf.union(g.ID, otherID)
					hardTogetherReason[canonicalPair(g.ID, otherID)] = fmt.Sprintf("must-sit-with (%s & %s)", g.Name, guestByID[otherID].Name)
				}
			}
		}
	}

	// Strict families act as hard keep-together components.
	for grpID, members := range groupMembers {
		if len(members) <= 1 {
			continue
		}
		grp := groupByID[grpID]
		isStrict := grp.StrictTogether || settings.FamilyGroupingMode == FamilyGroupingStrict
		if isStrict {
			for i := 1; i < len(members); i++ {
				uf.union(members[0].ID, members[i].ID)
				hardTogetherReason[canonicalPair(members[0].ID, members[i].ID)] = fmt.Sprintf("strict family %q", nonEmptyStr(grp.Name, grpID))
			}
		} else if len(members) > maxTableCap && maxTableCap > 0 {
			report.Warnings = append(report.Warnings, ValidationIssue{
				Code:       "FAMILY_LARGER_THAN_TABLE",
				Severity:   "warning",
				Category:   "capacity",
				Message:    fmt.Sprintf("Family %q has %d guests, exceeding the largest table capacity (%d). Members will span multiple tables.", nonEmptyStr(grp.Name, grpID), len(members), maxTableCap),
				GuestIDs:   collectGuestIDs(members),
				Suggestion: "Increase table capacity or leave family grouping as a soft preference.",
			})
		}
	}

	for i, c := range plan.Constraints {
		if strings.TrimSpace(c.ID) == "" {
			report.Valid = false
			report.Errors = append(report.Errors, ValidationIssue{
				Code:     "MISSING_CONSTRAINT_ID",
				Severity: "error",
				Category: "structure",
				Message:  fmt.Sprintf("Rule at position %d is missing an ID.", i+1),
			})
			continue
		}
		if err := ValidateConstraint(c, guestIDSet, tableIDSet); err != nil {
			report.Valid = false
			report.Errors = append(report.Errors, ValidationIssue{
				Code:     "INVALID_CONSTRAINT",
				Severity: "error",
				Category: "reference",
				Message:  fmt.Sprintf("Rule %q is invalid: %s", c.ID, err.Error()),
				RuleIDs:  []string{c.ID},
				GuestIDs: c.GuestIDs,
			})
			continue
		}
		if !c.Active {
			continue
		}
		activeConstraints = append(activeConstraints, c)
		report.ActiveRuleCount++
		if c.Severity == SeverityHard || (c.Severity == "" && (c.Type == ConstraintMustSeparate || c.Type == ConstraintPinTable)) {
			report.HardRuleCount++
		} else {
			report.SoftRuleCount++
		}

		if c.Type == ConstraintKeepTogether && c.Severity == SeverityHard && len(c.GuestIDs) >= 2 {
			for k := 1; k < len(c.GuestIDs); k++ {
				uf.union(c.GuestIDs[0], c.GuestIDs[k])
				hardTogetherReason[canonicalPair(c.GuestIDs[0], c.GuestIDs[k])] = nonEmptyStr(c.Reason, fmt.Sprintf("rule %s", c.ID))
			}
		}
		if c.Type == ConstraintPinTable && c.Severity != SeveritySoft && c.TableID != "" {
			for _, gid := range c.GuestIDs {
				recordPin(gid, c.TableID, c.ID)
			}
		}
	}

	// --- Hard Infeasibility Checks ---
	if report.TotalGuests > 0 && len(tableByID) > 0 && report.TotalGuests > report.TotalSeats {
		short := report.TotalGuests - report.TotalSeats
		report.Feasible = false
		report.Errors = append(report.Errors, ValidationIssue{
			Code:       "INSUFFICIENT_CAPACITY",
			Severity:   "error",
			Category:   "capacity",
			Message:    fmt.Sprintf("Not enough seats: %d registered guests, %d total table seats (short by %d seat%s).", report.TotalGuests, report.TotalSeats, short, pluralS(short)),
			Suggestion: fmt.Sprintf("Add at least %d more seat%s across existing or new tables.", short, pluralS(short)),
		})
	}

	if report.WheelchairGuests > 0 && report.AccessibleTables == 0 {
		report.Feasible = false
		report.Errors = append(report.Errors, ValidationIssue{
			Code:       "NO_ACCESSIBLE_TABLES",
			Severity:   "error",
			Category:   "accessibility",
			Message:    fmt.Sprintf("%d wheelchair guest(s) (%s) require accessible seating, but no tables are marked wheelchair accessible.", report.WheelchairGuests, joinGuestNames(wheelchairGuests)),
			GuestIDs:   collectGuestIDs(wheelchairGuests),
			Suggestion: "Mark at least one table with sufficient capacity as wheelchair accessible in Table Setup.",
		})
	} else if report.WheelchairGuests > report.AccessibleSeats {
		report.Feasible = false
		report.Errors = append(report.Errors, ValidationIssue{
			Code:       "INSUFFICIENT_ACCESSIBLE_SEATS",
			Severity:   "error",
			Category:   "accessibility",
			Message:    fmt.Sprintf("Not enough accessible seats: %d wheelchair guests (%s), but accessible tables only offer %d seat(s).", report.WheelchairGuests, joinGuestNames(wheelchairGuests), report.AccessibleSeats),
			GuestIDs:   collectGuestIDs(wheelchairGuests),
			Suggestion: "Mark more tables as wheelchair accessible or increase their capacity.",
		})
	}

	// Check hard must-separate pairs (including guest-level mustSeparateFrom).
	hardSepPairs := make(map[string]string) // pairKey -> ruleID
	for _, g := range plan.Guests {
		for _, otherID := range g.MustSeparateFrom {
			if otherID != g.ID {
				if _, ok := guestByID[otherID]; ok {
					k := canonicalPair(g.ID, otherID)
					if _, exists := hardSepPairs[k]; !exists {
						hardSepPairs[k] = "guest_field:" + g.ID
					}
				}
			}
		}
	}
	for _, c := range activeConstraints {
		if c.Type == ConstraintMustSeparate && c.Severity != SeveritySoft && len(c.GuestIDs) == 2 {
			k := canonicalPair(c.GuestIDs[0], c.GuestIDs[1])
			hardSepPairs[k] = c.ID
		}
	}

	if len(hardSepPairs) > 0 && len(tableByID) == 1 {
		report.Feasible = false
		report.Errors = append(report.Errors, ValidationIssue{
			Code:       "ONLY_ONE_TABLE_FOR_SEPARATION",
			Severity:   "error",
			Category:   "conflict",
			Message:    "There is at least one hard must-separate rule, but only 1 table is configured.",
			Suggestion: "Add at least one more table in Table Setup.",
		})
	}

	sepKeys := make([]string, 0, len(hardSepPairs))
	for k := range hardSepPairs {
		sepKeys = append(sepKeys, k)
	}
	sort.Strings(sepKeys)
	for _, k := range sepKeys {
		parts := strings.SplitN(k, "|", 2)
		if len(parts) != 2 {
			continue
		}
		a, b := parts[0], parts[1]
		if uf.find(a) == uf.find(b) {
			report.Feasible = false
			ga, gb := guestByID[a], guestByID[b]
			reason := hardTogetherReason[k]
			if reason == "" {
				reason = "transitive hard keep-together / strict family grouping"
			}
			report.Errors = append(report.Errors, ValidationIssue{
				Code:       "CONTRADICTORY_CONSTRAINTS",
				Severity:   "error",
				Category:   "conflict",
				Message:    fmt.Sprintf("Contradiction: %s and %s must be separated, yet they are required to sit together (%s).", ga.Name, gb.Name, reason),
				GuestIDs:   []string{a, b},
				RuleIDs:    []string{hardSepPairs[k]},
				Suggestion: "Remove or downgrade one of the conflicting rules, or switch family grouping back to soft preference.",
			})
		}
	}

	// Hard keep-together component size & accessibility checks.
	comps := uf.components()
	for _, memberIDs := range comps {
		if len(memberIDs) <= 1 {
			continue
		}
		sort.Strings(memberIDs)
		names := make([]string, 0, len(memberIDs))
		needsWC := false
		pinnedTargets := make(map[string]struct{})
		for _, gid := range memberIDs {
			g := guestByID[gid]
			names = append(names, g.Name)
			if g.RequiresWheelchair {
				needsWC = true
			}
			for tid := range pinnedTablesByGuest[gid] {
				pinnedTargets[tid] = struct{}{}
			}
		}
		if maxTableCap > 0 && len(memberIDs) > maxTableCap {
			report.Feasible = false
			report.Errors = append(report.Errors, ValidationIssue{
				Code:       "GROUP_EXCEEDS_TABLE_CAPACITY",
				Severity:   "error",
				Category:   "conflict",
				Message:    fmt.Sprintf("Hard sit-together group (%d guests: %s) exceeds the largest table capacity (%d).", len(memberIDs), strings.Join(names, ", "), maxTableCap),
				GuestIDs:   memberIDs,
				Suggestion: "Increase table capacity or convert the group rule from strict/hard to a soft preference.",
			})
		}
		if needsWC && maxAccessibleCap > 0 && len(memberIDs) > maxAccessibleCap {
			report.Feasible = false
			report.Errors = append(report.Errors, ValidationIssue{
				Code:       "ACCESSIBLE_GROUP_EXCEEDS_CAPACITY",
				Severity:   "error",
				Category:   "accessibility",
				Message:    fmt.Sprintf("Hard sit-together group (%d guests: %s) includes a wheelchair user, but the largest accessible table only seats %d.", len(memberIDs), strings.Join(names, ", "), maxAccessibleCap),
				GuestIDs:   memberIDs,
				Suggestion: "Increase capacity of an accessible table, mark a larger table accessible, or make this keep-together rule soft.",
			})
		}
		if len(pinnedTargets) > 1 {
			tids := make([]string, 0, len(pinnedTargets))
			for tid := range pinnedTargets {
				tids = append(tids, tid)
			}
			sort.Strings(tids)
			report.Feasible = false
			report.Errors = append(report.Errors, ValidationIssue{
				Code:       "PIN_GROUP_CONFLICT",
				Severity:   "error",
				Category:   "conflict",
				Message:    fmt.Sprintf("Hard sit-together group (%s) is pinned to multiple different tables.", strings.Join(names, ", ")),
				GuestIDs:   memberIDs,
				TableIDs:   tids,
				Suggestion: "Pin all members to the same table or relax one of the rules.",
			})
		}
	}

	// Pin table checks.
	tablePinGuests := make(map[string][]Guest)
	for gid, tmap := range pinnedTablesByGuest {
		g := guestByID[gid]
		if len(tmap) > 1 {
			tids := make([]string, 0, len(tmap))
			for tid := range tmap {
				tids = append(tids, tid)
			}
			sort.Strings(tids)
			report.Feasible = false
			report.Errors = append(report.Errors, ValidationIssue{
				Code:       "CONFLICTING_PINS",
				Severity:   "error",
				Category:   "conflict",
				Message:    fmt.Sprintf("Guest %q has conflicting hard table pins.", g.Name),
				GuestIDs:   []string{gid},
				TableIDs:   tids,
				Suggestion: "Keep only one pinned table for this guest.",
			})
		}
		for tid := range tmap {
			tbl, ok := tableByID[tid]
			if !ok {
				continue
			}
			tablePinGuests[tid] = append(tablePinGuests[tid], g)
			if g.RequiresWheelchair && !tbl.WheelchairAccessible {
				report.Feasible = false
				report.Errors = append(report.Errors, ValidationIssue{
					Code:       "PIN_INACCESSIBLE_TABLE",
					Severity:   "error",
					Category:   "accessibility",
					Message:    fmt.Sprintf("Wheelchair guest %q is hard-pinned to non-accessible table %q.", g.Name, nonEmptyStr(tbl.Label, tbl.ID)),
					GuestIDs:   []string{gid},
					TableIDs:   []string{tid},
					Suggestion: "Pin the guest to an accessible table or mark this table wheelchair accessible.",
				})
			}
		}
	}
	for tid, pinned := range tablePinGuests {
		tbl := tableByID[tid]
		if len(pinned) > tbl.Capacity {
			report.Feasible = false
			report.Errors = append(report.Errors, ValidationIssue{
				Code:       "PIN_CAPACITY_EXCEEDED",
				Severity:   "error",
				Category:   "capacity",
				Message:    fmt.Sprintf("%d guests (%s) are pinned to table %q, which only has %d seat(s).", len(pinned), joinGuestNames(pinned), nonEmptyStr(tbl.Label, tbl.ID), tbl.Capacity),
				GuestIDs:   collectGuestIDs(pinned),
				TableIDs:   []string{tid},
				Suggestion: "Unpin some guests or increase this table's capacity.",
			})
		}
		for i := 0; i < len(pinned); i++ {
			for j := i + 1; j < len(pinned); j++ {
				k := canonicalPair(pinned[i].ID, pinned[j].ID)
				if ruleID, sep := hardSepPairs[k]; sep {
					report.Feasible = false
					report.Errors = append(report.Errors, ValidationIssue{
						Code:       "PIN_SEPARATION_CONFLICT",
						Severity:   "error",
						Category:   "conflict",
						Message:    fmt.Sprintf("Guests %q and %q must be separated, yet both are pinned to table %q.", pinned[i].Name, pinned[j].Name, nonEmptyStr(tbl.Label, tbl.ID)),
						GuestIDs:   []string{pinned[i].ID, pinned[j].ID},
						TableIDs:   []string{tid},
						RuleIDs:    []string{ruleID},
						Suggestion: "Change one guest's pinned table or remove the separation rule.",
					})
				}
			}
		}
	}

	// --- Soft / Informational Warnings ---
	if draughtWant > report.DraughtFreeSeats && len(tableByID) > 0 {
		report.Warnings = append(report.Warnings, ValidationIssue{
			Code:       "INSUFFICIENT_DRAUGHT_FREE_SEATS",
			Severity:   "warning",
			Category:   "capacity",
			Message:    fmt.Sprintf("%d guest(s) prefer draught-free tables away from doors, but only %d draught-free seat(s) are available.", draughtWant, report.DraughtFreeSeats),
			Suggestion: "Some senior/draught-avoiding guests may need to sit near a door/draught.",
		})
	}
	if warmWant > report.WarmSeats && len(tableByID) > 0 {
		report.Warnings = append(report.Warnings, ValidationIssue{
			Code:     "INSUFFICIENT_WARM_SEATS",
			Severity: "warning",
			Category: "capacity",
			Message:  fmt.Sprintf("%d guest(s) prefer the Warm zone, but Warm tables only provide %d seat(s).", warmWant, report.WarmSeats),
		})
	}
	if vipWant > report.VIPSeats && len(tableByID) > 0 {
		report.Warnings = append(report.Warnings, ValidationIssue{
			Code:     "INSUFFICIENT_VIP_SEATS",
			Severity: "warning",
			Category: "capacity",
			Message:  fmt.Sprintf("%d guest(s) prefer the VIP zone, but VIP tables only provide %d seat(s).", vipWant, report.VIPSeats),
		})
	}

	// Note: AnalyzePlan already filters strictly on status == "unsupported" and "suggested"
	// so "acknowledged" and "already_applied" notes never emit stale warnings.
	noteRes := InterpretNotes(plan)
	for _, entry := range noteRes.Entries {
		if entry.Status == "unsupported" {
			report.UnparsedNotes = append(report.UnparsedNotes, entry)
		}
	}
	if len(report.UnparsedNotes) > 0 {
		report.Warnings = append(report.Warnings, ValidationIssue{
			Code:       "UNSUPPORTED_NOTE_TEXT",
			Severity:   "warning",
			Category:   "note",
			Message:    fmt.Sprintf("%d free-text guest instruction(s) could not be converted to automated seating rules and are NOT enforced by the solver.", len(report.UnparsedNotes)),
			Suggestion: "Review unparsed notes in Seating Rules and add structured rules manually if required.",
		})
	}

	// Check if there are pending suggested notes that haven't been confirmed yet.
	suggestedCount := 0
	for _, entry := range noteRes.Entries {
		if entry.Status == "suggested" {
			suggestedCount++
		}
	}
	if suggestedCount > 0 {
		report.Warnings = append(report.Warnings, ValidationIssue{
			Code:       "UNCONFIRMED_NOTE_RULES",
			Severity:   "warning",
			Category:   "note",
			Message:    fmt.Sprintf("%d free-text instruction(s) look convertible into seating rules — review and confirm them in Seating Rules so they take effect.", suggestedCount),
		})
	}

	report.CanSolve = report.Valid && report.Feasible && report.TotalGuests > 0 && len(tableByID) > 0
	return report
}

// --- tiny helpers ---

type unionFind struct {
	parent map[string]string
}

func newUnionFind(guests []Guest) *unionFind {
	p := make(map[string]string, len(guests))
	for _, g := range guests {
		p[g.ID] = g.ID
	}
	return &unionFind{parent: p}
}

func (uf *unionFind) find(x string) string {
	root := x
	for uf.parent[root] != root {
		root = uf.parent[root]
	}
	for uf.parent[x] != root {
		next := uf.parent[x]
		uf.parent[x] = root
		x = next
	}
	return root
}

func (uf *unionFind) union(a, b string) {
	if _, ok := uf.parent[a]; !ok {
		return
	}
	if _, ok := uf.parent[b]; !ok {
		return
	}
	ra, rb := uf.find(a), uf.find(b)
	if ra != rb {
		if ra < rb {
			uf.parent[rb] = ra
		} else {
			uf.parent[ra] = rb
		}
	}
}

func (uf *unionFind) components() map[string][]string {
	out := make(map[string][]string)
	for id := range uf.parent {
		r := uf.find(id)
		out[r] = append(out[r], id)
	}
	return out
}

func canonicalPair(a, b string) string {
	x, y := orderedPair(a, b)
	return x + "|" + y
}

func orderedPair(a, b string) (string, string) {
	if a <= b {
		return a, b
	}
	return b, a
}

func joinGuestNames(guests []Guest) string {
	names := make([]string, 0, len(guests))
	for _, g := range guests {
		names = append(names, g.Name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func collectGuestIDs(guests []Guest) []string {
	ids := make([]string, 0, len(guests))
	for _, g := range guests {
		ids = append(ids, g.ID)
	}
	sort.Strings(ids)
	return ids
}

func nonEmptyStr(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}

func pluralS(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
