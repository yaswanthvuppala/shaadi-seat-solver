package domain

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSchemaAliasesUnmarshalCorrectly(t *testing.T) {
	rawGuest := `{
		"id": "guest-1",
		"name": "Ramesh",
		"familyId": "family-1",
		"ageCategory": "senior",
		"wheelchairRequired": true,
		"avoidDraught": true,
		"preferredZone": "warm",
		"mustSitWith": ["guest-2"],
		"mustSeparateFrom": ["guest-5"],
		"notes": "Needs easy access to the entrance"
	}`
	var g Guest
	if err := json.Unmarshal([]byte(rawGuest), &g); err != nil {
		t.Fatalf("unmarshal guest: %v", err)
	}
	if g.GroupID != "family-1" {
		t.Fatalf("expected familyId mapped to GroupID, got %q", g.GroupID)
	}
	if !g.RequiresWheelchair {
		t.Fatalf("expected wheelchairRequired mapped to RequiresWheelchair=true")
	}
	if g.AgeCategory != AgeSenior || !g.IsSenior {
		t.Fatalf("expected senior ageCategory/isSenior coherence, got %q / %v", g.AgeCategory, g.IsSenior)
	}
	if !g.AvoidDraught || g.PreferredZone != ZoneWarm {
		t.Fatalf("expected avoidDraught=true and warm zone, got %v / %q", g.AvoidDraught, g.PreferredZone)
	}

	rawTable := `{
		"id": "table-2",
		"name": "Table B",
		"capacity": 8,
		"accessible": false,
		"zone": "near-door",
		"nearDoor": true,
		"draughtExposed": true
	}`
	var tbl Table
	if err := json.Unmarshal([]byte(rawTable), &tbl); err != nil {
		t.Fatalf("unmarshal table: %v", err)
	}
	if tbl.Label != "Table B" || tbl.Zone != ZoneNearDoor || !tbl.HasDraught() || tbl.WheelchairAccessible {
		t.Fatalf("unexpected table unmarshal result: %+v", tbl)
	}
}

func TestInterpretNotesSeparatesSupportedFromUnsupported(t *testing.T) {
	plan := SeatingPlan{
		Name: "Note Test",
		Guests: []Guest{
			{ID: "g1", Name: "Ramesh Kulkarni", Notes: "Avoid draught; must sit with Suresh Kulkarni; loves mango lassi"},
			{ID: "g2", Name: "Suresh Kulkarni", Notes: "Prefer VIP table"},
			{ID: "g3", Name: "Anita Desai", Notes: "Must separate from Vikram; vegan meal only"},
		},
		Tables: []Table{
			{ID: "t1", Label: "Table A", Capacity: 6, Zone: ZoneWarm, WheelchairAccessible: true},
		},
	}

	res := InterpretNotes(plan)
	if len(res.SuggestedConstraints) != 3 {
		t.Fatalf("expected 3 supported suggested constraints (avoid_draught, keep_together, prefer_zone), got %d: %+v",
			len(res.SuggestedConstraints), res.SuggestedConstraints)
	}

	foundUnsupportedNote := false
	foundUnknownGuest := false
	for _, entry := range res.Entries {
		if entry.Status == "unsupported" && strings.Contains(entry.SourceText, "mango lassi") {
			foundUnsupportedNote = true
		}
		if entry.Status == "unsupported" && strings.Contains(entry.SourceText, "Vikram") {
			foundUnknownGuest = true
		}
	}
	if !foundUnsupportedNote {
		t.Fatalf("expected unsupported note for 'loves mango lassi', got %+v", res.Entries)
	}
	if !foundUnknownGuest {
		t.Fatalf("expected unsupported note for unknown guest 'Vikram', got %+v", res.Entries)
	}
}

func TestInterpretNotesExpandedSynonymsMultiGuestFamilyDedupeAndAck(t *testing.T) {
	plan := SeatingPlan{
		Name: "Expanded Notes Test",
		Groups: []Group{
			{ID: "fam_sharma", Name: "Sharma Family"},
		},
		Guests: []Guest{
			{ID: "g1", Name: "Ramesh Kulkarni", Notes: "Away from AC; must sit with Suresh Kulkarni and Anita Desai; vegan meal", AcknowledgedNotes: []string{"vegan meal"}},
			{ID: "g2", Name: "Suresh Kulkarni", GroupID: "fam_sharma"},
			{ID: "g3", Name: "Anita Desai", Notes: "Prefer quiet corner"},
			{ID: "g4", Name: "Priya Sharma", GroupID: "fam_sharma", Notes: "Sit with the Sharma family"},
		},
		Tables: []Table{
			{ID: "t1", Label: "Table A", Capacity: 6, Zone: ZoneNeutral},
		},
		Constraints: []Constraint{
			{ID: "c_existing", Type: ConstraintAvoidDraught, Severity: SeveritySoft, GuestIDs: []string{"g1"}, Active: true},
		},
	}

	res := InterpretNotes(plan)
	var sawAlreadyApplied, sawAck, sawMultiTogether, sawQuiet, sawFamily bool
	for _, e := range res.Entries {
		if e.Status == "already_applied" && strings.Contains(e.SourceText, "AC") {
			sawAlreadyApplied = true
		}
		if e.Status == "acknowledged" && strings.Contains(e.SourceText, "vegan meal") {
			sawAck = true
		}
		if e.Status == "suggested" && strings.Contains(e.Summary, "Keep together: Ramesh Kulkarni, Suresh Kulkarni, Anita Desai") {
			sawMultiTogether = true
		}
		if e.Status == "suggested" && strings.Contains(e.Summary, "Neutral/quiet") {
			sawQuiet = true
		}
		if e.Status == "suggested" && strings.Contains(e.Summary, "Sharma Family") {
			sawFamily = true
		}
	}
	if !sawAlreadyApplied || !sawAck || !sawMultiTogether || !sawQuiet || !sawFamily {
		t.Fatalf("missing expected note statuses (already=%v ack=%v multi=%v quiet=%v fam=%v): %+v",
			sawAlreadyApplied, sawAck, sawMultiTogether, sawQuiet, sawFamily, res.Entries)
	}

	report := AnalyzePlan(plan)
	if len(report.UnparsedNotes) != 0 {
		t.Fatalf("acknowledged vegan meal note should not trigger UnparsedNotes warning, got %+v", report.UnparsedNotes)
	}
}

func TestAnalyzePlanDetectsContradictionsAndInfeasibility(t *testing.T) {
	plan := SeatingPlan{
		Name: "Contradiction Test",
		Guests: []Guest{
			{ID: "g1", Name: "Ramesh", RequiresWheelchair: true, MustSitWith: []string{"g2"}, MustSeparateFrom: []string{"g2"}},
			{ID: "g2", Name: "Suresh"},
			{ID: "g3", Name: "Priya"},
			{ID: "g4", Name: "Kiran"},
		},
		Tables: []Table{
			{ID: "t1", Label: "Table A", Capacity: 2, Zone: ZoneWarm, WheelchairAccessible: false},
		},
	}

	report := AnalyzePlan(plan)
	if report.CanSolve || report.Feasible {
		t.Fatalf("expected infeasible report, got %+v", report)
	}

	codes := make(map[string]bool)
	for _, err := range report.Errors {
		codes[err.Code] = true
	}
	for _, want := range []string{"INSUFFICIENT_CAPACITY", "NO_ACCESSIBLE_TABLES", "CONTRADICTORY_CONSTRAINTS"} {
		if !codes[want] {
			t.Fatalf("expected error code %s in %+v", want, report.Errors)
		}
	}
}

func TestClonePreservesEmptyNonNilSlicesForJSON(t *testing.T) {
	orig := SeatingPlan{
		ID:          "p_empty",
		Name:        "Empty Slices",
		Guests:      []Guest{},
		Groups:      []Group{},
		Tables:      []Table{},
		Constraints: []Constraint{},
	}
	cp := orig.Clone()
	raw, err := json.Marshal(cp)
	if err != nil {
		t.Fatalf("marshal clone: %v", err)
	}
	s := string(raw)
	for _, field := range []string{`"guests":[]`, `"groups":[]`, `"tables":[]`, `"constraints":[]`} {
		if !strings.Contains(s, field) {
			t.Fatalf("expected non-null empty array %s in JSON, got %s", field, s)
		}
	}
}
