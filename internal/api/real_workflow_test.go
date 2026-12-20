package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"shaadi-seating-solver/internal/domain"
)

func createRealPlanAndSolve(t *testing.T, baseURL string, body map[string]any) domain.SeatingPlan {
	t.Helper()
	resp, raw := doJSON(t, http.MethodPost, baseURL+"/api/plans", body, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/plans status %d: %s", resp.StatusCode, string(raw))
	}
	var created domain.SeatingPlan
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatalf("decode created plan: %v", err)
	}

	resp, raw = doJSON(t, http.MethodPost, baseURL+"/api/plans/"+created.ID+"/solve", map[string]any{
		"mode":         "initial",
		"timeBudgetMs": 500,
		"seed":         7,
	}, nil)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST /solve status %d: %s", resp.StatusCode, string(raw))
	}
	var job domain.SolveJob
	_ = json.Unmarshal(raw, &job)
	done := pollJobHTTP(t, baseURL, job.ID)
	if done.Status != domain.JobCompleted {
		t.Fatalf("solve job failed: %+v", done)
	}

	resp, raw = doJSON(t, http.MethodGet, baseURL+"/api/plans/"+created.ID, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET plan status %d: %s", resp.StatusCode, string(raw))
	}
	var solved domain.SeatingPlan
	if err := json.Unmarshal(raw, &solved); err != nil {
		t.Fatalf("decode solved plan: %v", err)
	}
	return solved
}

// Scenario 1: Add 5 guests with actual names and generate a seating plan.
func TestScenario01_FiveRealGuestsExactNames(t *testing.T) {
	ts, _ := setupTestServer(t)
	solved := createRealPlanAndSolve(t, ts.URL, map[string]any{
		"name": "Asha & Rohan Reception",
		"guests": []map[string]any{
			{"name": "Ramesh Kulkarni"},
			{"name": "Suresh Kulkarni"},
			{"name": "Meenakshi Iyer"},
			{"name": "Vikram Desai"},
			{"name": "Kavita Nair"},
		},
		"tables": []map[string]any{
			{"name": "Table A", "capacity": 4, "zone": "warm", "accessible": true},
			{"name": "Table B", "capacity": 4, "zone": "neutral", "accessible": false},
		},
	})
	if solved.IsDemo {
		t.Fatalf("expected IsDemo=false for real event")
	}
	if len(solved.Guests) != 5 || len(solved.Assignments) != 5 {
		t.Fatalf("expected 5 real guests seated, got guests=%d assignments=%d", len(solved.Guests), len(solved.Assignments))
	}
	if !solved.Metrics.Feasible {
		t.Fatalf("expected feasible solution, got violations: %+v", solved.Violations)
	}
	names := make(map[string]bool)
	for _, g := range solved.Guests {
		names[g.Name] = true
		if _, seated := solved.Assignments[g.ID]; !seated {
			t.Fatalf("guest %q was not assigned a table", g.Name)
		}
	}
	for _, want := range []string{"Ramesh Kulkarni", "Suresh Kulkarni", "Meenakshi Iyer", "Vikram Desai", "Kavita Nair"} {
		if !names[want] {
			t.Fatalf("missing real guest %q in solved plan", want)
		}
	}
}

// Scenario 2: Add a wheelchair user and verify assignment to an accessible table.
func TestScenario02_WheelchairUserAssignedAccessibleTable(t *testing.T) {
	ts, _ := setupTestServer(t)
	solved := createRealPlanAndSolve(t, ts.URL, map[string]any{
		"name": "Accessibility Test",
		"guests": []map[string]any{
			{"id": "g_wc", "name": "Ramesh Kulkarni", "wheelchairRequired": true, "ageCategory": "senior"},
			{"id": "g_2", "name": "Asha Rao"},
			{"id": "g_3", "name": "Deepak Rao"},
		},
		"tables": []map[string]any{
			{"id": "t_door", "name": "Door Table", "capacity": 4, "zone": "near-door", "accessible": false, "nearDoor": true, "draughtExposed": true},
			{"id": "t_acc", "name": "Warm Accessible", "capacity": 4, "zone": "warm", "accessible": true, "nearDoor": false, "draughtExposed": false},
		},
	})
	if solved.Assignments["g_wc"] != "t_acc" {
		t.Fatalf("expected wheelchair user Ramesh at accessible table t_acc, got %s", solved.Assignments["g_wc"])
	}
}

// Scenario 3: Add a must-separate pair and verify they receive different tables.
func TestScenario03_MustSeparatePairDifferentTables(t *testing.T) {
	ts, _ := setupTestServer(t)
	solved := createRealPlanAndSolve(t, ts.URL, map[string]any{
		"name": "Separation Test",
		"guests": []map[string]any{
			{"id": "g1", "name": "Arjun Mehta", "mustSeparateFrom": []string{"g2"}},
			{"id": "g2", "name": "Rohan Malhotra"},
			{"id": "g3", "name": "Neha Mehta"},
			{"id": "g4", "name": "Pooja Malhotra"},
		},
		"tables": []map[string]any{
			{"id": "t1", "name": "Table A", "capacity": 3, "zone": "neutral", "accessible": true},
			{"id": "t2", "name": "Table B", "capacity": 3, "zone": "neutral", "accessible": false},
		},
	})
	if solved.Assignments["g1"] == solved.Assignments["g2"] {
		t.Fatalf("must_separate violated: g1 and g2 both at %s", solved.Assignments["g1"])
	}
}

// Scenario 4: Add a must-sit-together pair and verify they share a table.
func TestScenario04_MustSitTogetherShareTable(t *testing.T) {
	ts, _ := setupTestServer(t)
	solved := createRealPlanAndSolve(t, ts.URL, map[string]any{
		"name": "Keep Together Test",
		"guests": []map[string]any{
			{"id": "g1", "name": "Ramesh", "familyId": "fam1", "ageCategory": "senior", "wheelchairRequired": true, "mustSitWith": []string{"g2"}},
			{"id": "g2", "name": "Suresh", "familyId": "fam1", "ageCategory": "adult"},
			{"id": "g3", "name": "Kiran"},
			{"id": "g4", "name": "Meera"},
			{"id": "g5", "name": "Dev"},
		},
		"tables": []map[string]any{
			{"id": "t1", "name": "Table A", "capacity": 3, "zone": "warm", "accessible": true},
			{"id": "t2", "name": "Table B", "capacity": 3, "zone": "neutral", "accessible": false},
		},
	})
	if solved.Assignments["g1"] != solved.Assignments["g2"] {
		t.Fatalf("must_sit_together violated: g1 at %s, g2 at %s", solved.Assignments["g1"], solved.Assignments["g2"])
	}
	if solved.Assignments["g1"] != "t1" {
		t.Fatalf("expected pair with wheelchair guest at accessible table t1, got %s", solved.Assignments["g1"])
	}
}

// Scenario 5: Senior guests draught-avoidance affects scoring and table selection.
func TestScenario05_SeniorDraughtAvoidanceAffectsScoring(t *testing.T) {
	ts, _ := setupTestServer(t)
	solved := createRealPlanAndSolve(t, ts.URL, map[string]any{
		"name": "Senior Draught Test",
		"guests": []map[string]any{
			{"id": "s1", "name": "Dadi Joshi", "ageCategory": "senior", "avoidDraught": true},
			{"id": "s2", "name": "Nana Joshi", "ageCategory": "senior"},
			{"id": "a1", "name": "Karan Joshi", "ageCategory": "adult"},
			{"id": "a2", "name": "Riya Joshi", "ageCategory": "adult"},
		},
		"tables": []map[string]any{
			{"id": "t_warm", "name": "Inner Warm", "capacity": 2, "zone": "warm", "accessible": true, "nearDoor": false, "draughtExposed": false},
			{"id": "t_door", "name": "Door Breeze", "capacity": 2, "zone": "near-door", "accessible": false, "nearDoor": true, "draughtExposed": true},
		},
	})
	if solved.Assignments["s1"] != "t_warm" || solved.Assignments["s2"] != "t_warm" {
		t.Fatalf("expected both seniors away from door table: s1=%s s2=%s", solved.Assignments["s1"], solved.Assignments["s2"])
	}

	// Verify pinning a senior to the draught table increases soft penalty.
	pinnedSolved := createRealPlanAndSolve(t, ts.URL, map[string]any{
		"name": "Senior Pinned Draught Score Test",
		"guests": []map[string]any{
			{"id": "s1", "name": "Dadi Joshi", "ageCategory": "senior", "avoidDraught": true, "pinnedTableId": "t_door"},
			{"id": "a1", "name": "Karan Joshi", "ageCategory": "adult"},
		},
		"tables": []map[string]any{
			{"id": "t_warm", "name": "Inner Warm", "capacity": 2, "zone": "warm", "nearDoor": false, "draughtExposed": false},
			{"id": "t_door", "name": "Door Breeze", "capacity": 2, "zone": "near-door", "nearDoor": true, "draughtExposed": true},
		},
	})
	if pinnedSolved.Metrics.SoftPenalty <= solved.Metrics.SoftPenalty {
		t.Fatalf("expected draught violation to increase soft penalty: pinned=%.1f vs clean=%.1f",
			pinnedSolved.Metrics.SoftPenalty, solved.Metrics.SoftPenalty)
	}
}

// Scenario 6: Family stays together (strict and soft).
func TestScenario06_FamilyGroupingStaysTogether(t *testing.T) {
	ts, _ := setupTestServer(t)
	solved := createRealPlanAndSolve(t, ts.URL, map[string]any{
		"name": "Family Grouping Test",
		"groups": []map[string]any{
			{"id": "fam_iyer", "name": "Iyer Family", "strictTogether": true},
		},
		"guests": []map[string]any{
			{"id": "i1", "name": "Lakshmi Iyer", "familyId": "fam_iyer"},
			{"id": "i2", "name": "Srinivas Iyer", "familyId": "fam_iyer"},
			{"id": "i3", "name": "Meera Iyer", "familyId": "fam_iyer"},
			{"id": "o1", "name": "Tarun Bansal"},
			{"id": "o2", "name": "Divya Bansal"},
		},
		"tables": []map[string]any{
			{"id": "t1", "name": "Table A", "capacity": 3, "zone": "warm"},
			{"id": "t2", "name": "Table B", "capacity": 3, "zone": "neutral"},
		},
	})
	tbl := solved.Assignments["i1"]
	if solved.Assignments["i2"] != tbl || solved.Assignments["i3"] != tbl {
		t.Fatalf("expected strict family Iyer together, got i1=%s i2=%s i3=%s",
			tbl, solved.Assignments["i2"], solved.Assignments["i3"])
	}
}

// Scenario 7: Insufficient table capacity returns proper infeasibility explanation (HTTP 422).
func TestScenario07_InsufficientCapacityReportsInfeasibility(t *testing.T) {
	ts, _ := setupTestServer(t)
	resp, raw := doJSON(t, http.MethodPost, ts.URL+"/api/plans", map[string]any{
		"name": "Too Small Hall",
		"guests": []map[string]any{
			{"name": "Anil"}, {"name": "Sunita"}, {"name": "Rajesh"}, {"name": "Komal"}, {"name": "Priya"},
		},
		"tables": []map[string]any{
			{"name": "Tiny Table", "capacity": 3, "zone": "neutral"},
		},
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create status %d: %s", resp.StatusCode, string(raw))
	}
	var created domain.SeatingPlan
	_ = json.Unmarshal(raw, &created)

	// /validate returns feasible=false & explanatory error
	resp, raw = doJSON(t, http.MethodPost, ts.URL+"/api/plans/"+created.ID+"/validate", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("validate status %d: %s", resp.StatusCode, string(raw))
	}
	var report domain.ValidationReport
	_ = json.Unmarshal(raw, &report)
	if report.Feasible || report.CanSolve || len(report.Errors) == 0 {
		t.Fatalf("expected infeasible validation report, got %+v", report)
	}

	// /solve must reject with 422 INFEASIBLE rather than silently overflowing capacity.
	resp, raw = doJSON(t, http.MethodPost, ts.URL+"/api/plans/"+created.ID+"/solve", map[string]any{}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 Unprocessable Entity on infeasible solve, got %d: %s", resp.StatusCode, string(raw))
	}
}

// Scenario 8: Edit a guest's constraints via PUT and re-solve.
func TestScenario08_EditGuestConstraintsAndResolve(t *testing.T) {
	ts, _ := setupTestServer(t)
	solved := createRealPlanAndSolve(t, ts.URL, map[string]any{
		"name": "Edit Constraint Event",
		"guests": []map[string]any{
			{"id": "g1", "name": "Ramesh", "mustSitWith": []string{"g2"}},
			{"id": "g2", "name": "Suresh"},
			{"id": "g3", "name": "Nikhil"},
			{"id": "g4", "name": "Sneha"},
		},
		"tables": []map[string]any{
			{"id": "t1", "name": "Table A", "capacity": 2, "accessible": true, "zone": "warm"},
			{"id": "t2", "name": "Table B", "capacity": 2, "accessible": false, "zone": "neutral"},
		},
	})
	if solved.Assignments["g1"] != solved.Assignments["g2"] {
		t.Fatalf("initially expected g1 & g2 together")
	}

	// Edit g1: remove mustSitWith g2, add mustSeparateFrom g2 and wheelchairRequired=true!
	resp, raw := doJSON(t, http.MethodPut, ts.URL+"/api/plans/"+solved.ID+"/guests/g1", map[string]any{
		"id":                 "g1",
		"name":               "Ramesh",
		"wheelchairRequired": true,
		"mustSitWith":        []string{},
		"mustSeparateFrom":   []string{"g2"},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT guest status %d: %s", resp.StatusCode, string(raw))
	}

	resp, raw = doJSON(t, http.MethodPost, ts.URL+"/api/plans/"+solved.ID+"/solve", map[string]any{
		"mode":         "minimal_disruption",
		"timeBudgetMs": 400,
		"seed":         9,
	}, nil)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("re-solve status %d: %s", resp.StatusCode, string(raw))
	}
	var job domain.SolveJob
	_ = json.Unmarshal(raw, &job)
	pollJobHTTP(t, ts.URL, job.ID)

	resp, raw = doJSON(t, http.MethodGet, ts.URL+"/api/plans/"+solved.ID, nil, nil)
	var updated domain.SeatingPlan
	_ = json.Unmarshal(raw, &updated)
	if updated.Assignments["g1"] == updated.Assignments["g2"] {
		t.Fatalf("after edit expected g1 and g2 separated, both at %s", updated.Assignments["g1"])
	}
	if updated.Assignments["g1"] != "t1" {
		t.Fatalf("after edit expected wheelchair user g1 at t1, got %s", updated.Assignments["g1"])
	}
}

// Scenario 9: Last-minute RSVP achieves minimal disruption.
func TestScenario09_LastMinuteRSVPMinimalDisruption(t *testing.T) {
	ts, _ := setupTestServer(t)
	solved := createRealPlanAndSolve(t, ts.URL, map[string]any{
		"name": "RSVP Event",
		"guests": []map[string]any{
			{"id": "g1", "name": "Aarav"}, {"id": "g2", "name": "Diya"},
			{"id": "g3", "name": "Kabir"}, {"id": "g4", "name": "Ananya"},
		},
		"tables": []map[string]any{
			{"id": "t1", "name": "Table A", "capacity": 4, "accessible": true, "zone": "warm"},
			{"id": "t2", "name": "Table B", "capacity": 4, "accessible": false, "zone": "neutral"},
		},
	})

	resp, raw := doJSON(t, http.MethodPost, ts.URL+"/api/plans/"+solved.ID+"/rsvp", map[string]any{
		"expectedVersion": solved.Version,
		"guests":          []map[string]any{{"id": "g_late", "name": "Late Uncle Prakash"}},
		"timeBudgetMs":    400,
	}, nil)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("RSVP status %d: %s", resp.StatusCode, string(raw))
	}
	var rsvpResp struct {
		JobID string `json:"jobId"`
	}
	_ = json.Unmarshal(raw, &rsvpResp)
	done := pollJobHTTP(t, ts.URL, rsvpResp.JobID)
	if done.Status != domain.JobCompleted || !done.Metrics.Feasible {
		t.Fatalf("RSVP solve failed: %+v", done)
	}
	if done.Metrics.DisruptionCount != 0 {
		t.Fatalf("expected 0 moved guests when spare seats exist, got %d", done.Metrics.DisruptionCount)
	}
}

// Scenario 10: Verify backend starts empty and NEVER silently substitutes demo data for user input.
func TestScenario10_NoSilentDemoDataSubstitution(t *testing.T) {
	ts, _ := setupTestServer(t)

	// Fresh server must return 0 plans (no auto-seeded demo plan).
	resp, raw := doJSON(t, http.MethodGet, ts.URL+"/api/plans", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/plans status %d: %s", resp.StatusCode, string(raw))
	}
	var listResp struct {
		Count int `json:"count"`
	}
	_ = json.Unmarshal(raw, &listResp)
	if listResp.Count != 0 {
		t.Fatalf("expected 0 plans on fresh server, got %d", listResp.Count)
	}

	// Empty real event created via POST /api/plans must stay empty (no fake guests/tables injected).
	resp, raw = doJSON(t, http.MethodPost, ts.URL+"/api/plans", map[string]any{
		"name":   "My Real Wedding",
		"guests": []any{},
		"tables": []any{},
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create empty plan status %d: %s", resp.StatusCode, string(raw))
	}
	var plan domain.SeatingPlan
	_ = json.Unmarshal(raw, &plan)
	if len(plan.Guests) != 0 || len(plan.Tables) != 0 || plan.IsDemo {
		t.Fatalf("expected empty non-demo plan, got guests=%d tables=%d isDemo=%v", len(plan.Guests), len(plan.Tables), plan.IsDemo)
	}

	// Explicit CRUD workflow: add table, group, guest, constraint, interpret-notes, metrics, delete plan.
	resp, _ = doJSON(t, http.MethodPost, ts.URL+"/api/plans/"+plan.ID+"/tables", map[string]any{
		"name": "Mandap Table", "capacity": 4, "accessible": true, "zone": "warm",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add table failed: %d", resp.StatusCode)
	}
	resp, _ = doJSON(t, http.MethodPost, ts.URL+"/api/plans/"+plan.ID+"/guests", map[string]any{
		"name": "Radhika Menon", "notes": "Likes jazz music",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add guest failed: %d", resp.StatusCode)
	}
	resp, raw = doJSON(t, http.MethodPost, ts.URL+"/api/plans/"+plan.ID+"/interpret-notes", map[string]any{"apply": false}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("interpret-notes failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doJSON(t, http.MethodGet, ts.URL+"/api/plans/"+plan.ID+"/metrics", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get metrics failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, _ = doJSON(t, http.MethodDelete, ts.URL+"/api/plans/"+plan.ID, nil, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete plan failed: %d", resp.StatusCode)
	}
}
