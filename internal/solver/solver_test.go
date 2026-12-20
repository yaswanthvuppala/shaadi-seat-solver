package solver

import (
	"context"
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"shaadi-seating-solver/internal/domain"
	"shaadi-seating-solver/internal/seed"
)

func TestIncrementalScoringMatchesExactRecompute(t *testing.T) {
	plan := seed.Generate(seed.Config{
		PlanID:        "plan_inc",
		GuestCount:    120,
		TableCapacity: 8,
		Seed:          42,
	})
	// Add extra keep_together and pin constraints to exercise every scorer path.
	plan.Constraints = append(plan.Constraints,
		domain.Constraint{
			ID:       "keep_1",
			Type:     domain.ConstraintKeepTogether,
			Severity: domain.SeveritySoft,
			GuestIDs: []string{plan.Guests[0].ID, plan.Guests[5].ID, plan.Guests[12].ID},
			Active:   true,
		},
		domain.Constraint{
			ID:       "pin_1",
			Type:     domain.ConstraintPinTable,
			Severity: domain.SeverityHard,
			GuestIDs: []string{plan.Guests[1].ID},
			TableID:  plan.Tables[0].ID,
			Active:   true,
		},
	)

	// Build arbitrary previous assignments so minimal-disruption scoring is also exercised.
	prev := make(map[string]string, len(plan.Guests)/2)
	for i := 0; i < len(plan.Guests)/2; i++ {
		prev[plan.Guests[i].ID] = plan.Tables[i%len(plan.Tables)].ID
	}

	prob := compileProblem(plan, prev, domain.SolveModeMinimalDisruption, domain.DefaultPenaltyConfig())
	st := newSolverState(prob)
	greedyInitialPlacement(st)
	st.recomputeExactScore()

	rng := rand.New(rand.NewPCG(99, 12345))
	for step := 0; step < 2000; step++ {
		g1 := rng.IntN(len(prob.guests))
		if rng.IntN(2) == 0 {
			t2 := rng.IntN(len(prob.tables))
			expectedDelta := st.evalMoveDelta(g1, t2)
			beforeHard := st.hardPenalty
			beforeSoft := st.softPenalty

			st.applyMove(g1, t2)
			if math.Abs((st.hardPenalty-beforeHard)-expectedDelta.hardDelta) > 1e-6 {
				t.Fatalf("step %d evalMoveDelta hard mismatch: got %.4f want %.4f", step, st.hardPenalty-beforeHard, expectedDelta.hardDelta)
			}
			if math.Abs((st.softPenalty-beforeSoft)-expectedDelta.softDelta) > 1e-6 {
				t.Fatalf("step %d evalMoveDelta soft mismatch: got %.4f want %.4f", step, st.softPenalty-beforeSoft, expectedDelta.softDelta)
			}
		} else {
			g2 := rng.IntN(len(prob.guests))
			t1, t2 := st.assign[g1], st.assign[g2]
			if t1 != t2 {
				st.applyMove(g1, t2)
				st.applyMove(g2, t1)
			}
		}

		// Periodically compare incremental counters against full scratch recomputation.
		if step%25 == 0 {
			incHard := st.hardPenalty
			incSoft := st.softPenalty
			incViol := st.hardViolationCount()
			incMoved := st.movedCount

			st.recomputeExactScore()
			if math.Abs(incHard-st.hardPenalty) > 1e-5 {
				t.Fatalf("step %d hardPenalty drift: inc=%.6f exact=%.6f", step, incHard, st.hardPenalty)
			}
			if math.Abs(incSoft-st.softPenalty) > 1e-5 {
				t.Fatalf("step %d softPenalty drift: inc=%.6f exact=%.6f", step, incSoft, st.softPenalty)
			}
			if incViol != st.hardViolationCount() {
				t.Fatalf("step %d hardViolationCount drift: inc=%d exact=%d", step, incViol, st.hardViolationCount())
			}
			if incMoved != st.movedCount {
				t.Fatalf("step %d movedCount drift: inc=%d exact=%d", step, incMoved, st.movedCount)
			}
		}
	}
}

func TestSolveSmallToLargeScales(t *testing.T) {
	scales := []struct {
		guests int
		cap    int
		budget time.Duration
	}{
		{guests: 20, cap: 6, budget: 500 * time.Millisecond},
		{guests: 400, cap: 8, budget: 1500 * time.Millisecond},
		{guests: 1500, cap: 10, budget: 2500 * time.Millisecond},
	}

	for _, sc := range scales {
		plan := seed.Generate(seed.Config{
			PlanID:        "scale_test",
			GuestCount:    sc.guests,
			TableCapacity: sc.cap,
			Seed:          777,
		})

		res, err := Solve(context.Background(), plan, SolveOptions{
			Mode:       domain.SolveModeInitial,
			TimeBudget: sc.budget,
			Seed:       777,
		})
		if err != nil {
			t.Fatalf("Solve(%d) unexpected error: %v", sc.guests, err)
		}
		if len(res.Assignments) != sc.guests {
			t.Fatalf("Solve(%d): assigned %d guests, want %d", sc.guests, len(res.Assignments), sc.guests)
		}
		if !res.Metrics.Feasible || res.Metrics.HardViolationCount != 0 {
			t.Fatalf("Solve(%d): expected feasible solution, got %d hard violations: %+v",
				sc.guests, res.Metrics.HardViolationCount, res.Violations)
		}
		if res.Metrics.ExecutionTimeMs > sc.budget.Milliseconds()+250 {
			t.Fatalf("Solve(%d): exceeded budget: took %dms (budget %dms)",
				sc.guests, res.Metrics.ExecutionTimeMs, sc.budget.Milliseconds())
		}
		t.Logf("Scale %d guests (cap %d): feasible=true, time=%dms, iters=%d, penalty=%.1f, families=%d/%d, softRelaxed=%d",
			sc.guests, sc.cap, res.Metrics.ExecutionTimeMs, res.Metrics.Iterations,
			res.Metrics.TotalPenalty, res.Metrics.FamiliesTogether, res.Metrics.FamiliesTotal, res.Metrics.SoftRelaxedCount)
	}
}

func TestResolveMinimalDisruptionZeroChurnWhenSeatsAvailable(t *testing.T) {
	plan := seed.Generate(seed.Config{
		PlanID:        "min_disrupt_zero",
		GuestCount:    48,
		TableCapacity: 8,
		Seed:          11,
	})
	initial, err := Solve(context.Background(), plan, SolveOptions{
		Mode:       domain.SolveModeInitial,
		TimeBudget: 500 * time.Millisecond,
		Seed:       11,
	})
	if err != nil || !initial.Metrics.Feasible {
		t.Fatalf("initial solve failed: err=%v, feasible=%v", err, initial.Metrics.Feasible)
	}
	plan.Assignments = initial.Assignments
	plan.TableGuests = initial.TableGuests

	// Two late RSVPs arrive (there is plenty of spare slack across 6+ tables).
	newRSVPs := []domain.Guest{
		{ID: "late_1", Name: "Late Guest One", IsSenior: false},
		{ID: "late_2", Name: "Late Guest Two", IsSenior: false},
	}

	res, err := ResolveMinimalDisruption(context.Background(), plan, newRSVPs, SolveOptions{
		TimeBudget: 500 * time.Millisecond,
		Seed:       11,
	})
	if err != nil {
		t.Fatalf("ResolveMinimalDisruption error: %v", err)
	}
	if !res.Metrics.Feasible {
		t.Fatalf("expected feasible re-solve, got violations: %+v", res.Violations)
	}
	if res.Metrics.DisruptionCount != 0 {
		t.Fatalf("expected 0 moved guests when spare seats exist, got %d (%+v)",
			res.Metrics.DisruptionCount, res.Disruption.MovedGuests)
	}
	if res.Metrics.NewlySeatedCount != 2 {
		t.Fatalf("expected 2 newly seated guests, got %d", res.Metrics.NewlySeatedCount)
	}
}

func TestResolveMinimalDisruptionMovesMinimumForNewWheelchairAndConflict(t *testing.T) {
	// Table 1 (wheelchair, cap 4) is full of 4 non-wheelchair guests.
	// Table 2 (non-wheelchair, cap 4) has 3 guests + 1 empty seat.
	// Table 3 (non-wheelchair, cap 4) has 4 guests.
	plan := domain.SeatingPlan{
		ID:      "p_wc",
		Name:    "Tight Wheelchair Shift",
		Version: 1,
		Tables: []domain.Table{
			{ID: "t1", Label: "Accessible 1", Capacity: 4, Zone: domain.ZoneStandard, WheelchairAccessible: true},
			{ID: "t2", Label: "Standard 2", Capacity: 4, Zone: domain.ZoneStandard, WheelchairAccessible: false},
			{ID: "t3", Label: "Standard 3", Capacity: 4, Zone: domain.ZoneStandard, WheelchairAccessible: false},
		},
		Guests: []domain.Guest{
			{ID: "g1", Name: "G1"}, {ID: "g2", Name: "G2"}, {ID: "g3", Name: "G3"}, {ID: "g4", Name: "G4"},
			{ID: "g5", Name: "G5"}, {ID: "g6", Name: "G6"}, {ID: "g7", Name: "G7"},
			{ID: "g8", Name: "G8"}, {ID: "g9", Name: "G9"}, {ID: "g10", Name: "G10"}, {ID: "g11", Name: "G11"},
		},
		Assignments: map[string]string{
			"g1": "t1", "g2": "t1", "g3": "t1", "g4": "t1",
			"g5": "t2", "g6": "t2", "g7": "t2",
			"g8": "t3", "g9": "t3", "g10": "t3", "g11": "t3",
		},
		PenaltyConfig: domain.DefaultPenaltyConfig(),
	}

	// Late wheelchair guest arrives -> only 1 existing guest from t1 needs to move to t2!
	res, err := ResolveMinimalDisruption(context.Background(), plan, []domain.Guest{
		{ID: "g12", Name: "Wheelchair VIP", RequiresWheelchair: true},
	}, SolveOptions{TimeBudget: 400 * time.Millisecond, Seed: 5})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !res.Metrics.Feasible {
		t.Fatalf("expected feasible solution, got %+v", res.Violations)
	}
	if res.Assignments["g12"] != "t1" {
		t.Fatalf("expected wheelchair guest g12 at accessible table t1, got %s", res.Assignments["g12"])
	}
	if res.Metrics.DisruptionCount != 1 {
		t.Fatalf("expected exactly 1 displaced guest, got %d (%+v)",
			res.Metrics.DisruptionCount, res.Disruption.MovedGuests)
	}

	// Now add a hard must_separate conflict between g8 and g9 (both at t3) and verify only 1 moves?
	// Actually t1/t2/t3 are now 4/4, 4/4, 4/4 (full!), so resolving a conflict at t3 requires a 2-guest swap!
	plan2 := plan.Clone()
	plan2.Guests = append(plan2.Guests, domain.Guest{ID: "g12", Name: "Wheelchair VIP", RequiresWheelchair: true})
	plan2.Assignments = res.Assignments
	plan2.Constraints = append(plan2.Constraints, domain.Constraint{
		ID:       "feud",
		Type:     domain.ConstraintMustSeparate,
		Severity: domain.SeverityHard,
		GuestIDs: []string{"g8", "g9"},
		Reason:   "Must sit apart",
		Active:   true,
	})
	res2, err := ResolveMinimalDisruption(context.Background(), plan2, nil, SolveOptions{
		TimeBudget: 400 * time.Millisecond,
		Seed:       6,
	})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !res2.Metrics.Feasible {
		t.Fatalf("expected feasible conflict resolution, got %+v", res2.Violations)
	}
	if res2.Assignments["g8"] == res2.Assignments["g9"] {
		t.Fatalf("conflict pair g8 & g9 still at same table %s", res2.Assignments["g8"])
	}
	if res2.Metrics.DisruptionCount > 2 {
		t.Fatalf("expected minimal swap (<= 2 moves) on full hall, got %d", res2.Metrics.DisruptionCount)
	}
}

func TestImpossibleConstraintsReportHumanReadableViolations(t *testing.T) {
	// 5 guests, 1 table of capacity 3, non-wheelchair -> impossible capacity + impossible wheelchair.
	plan := domain.SeatingPlan{
		ID:      "p_impossible",
		Name:    "Overconstrained",
		Version: 1,
		Tables: []domain.Table{
			{ID: "t1", Label: "Single Table", Capacity: 3, WheelchairAccessible: false, NearDoorOrDraught: true},
		},
		Guests: []domain.Guest{
			{ID: "g1", Name: "Dadi", RequiresWheelchair: true, IsSenior: true},
			{ID: "g2", Name: "Raju"},
			{ID: "g3", Name: "Sonia"},
			{ID: "g4", Name: "Amit"},
			{ID: "g5", Name: "Neha"},
		},
		Constraints: []domain.Constraint{
			{ID: "c1", Type: domain.ConstraintMustSeparate, Severity: domain.SeverityHard, GuestIDs: []string{"g2", "g3"}, Active: true},
		},
	}

	res, err := Solve(context.Background(), plan, SolveOptions{TimeBudget: 150 * time.Millisecond})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Metrics.Feasible {
		t.Fatalf("expected infeasible solution")
	}
	if res.Metrics.HardViolationCount < 3 {
		t.Fatalf("expected at least 3 hard violations (capacity, wheelchair, conflict), got %d: %+v",
			res.Metrics.HardViolationCount, res.Violations)
	}
	if res.Metrics.SoftRelaxedCount < 1 {
		t.Fatalf("expected senior near door soft relaxation flagged")
	}
}
