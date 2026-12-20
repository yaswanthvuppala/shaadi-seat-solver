package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"shaadi-seating-solver/internal/domain"
	"shaadi-seating-solver/internal/store/memory"
)

func waitForJob(t *testing.T, svc *PlanService, jobID string) domain.SolveJob {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		job, err := svc.GetJob(context.Background(), jobID)
		if err != nil {
			t.Fatalf("GetJob error: %v", err)
		}
		if job.Status == domain.JobCompleted || job.Status == domain.JobFailed {
			return job
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for job %s", jobID)
	return domain.SolveJob{}
}

func TestConstraintActiveDefaultsToTrue(t *testing.T) {
	var c1, c2 domain.Constraint
	if err := json.Unmarshal([]byte(`{"id":"c1","type":"must_separate","guestIds":["a","b"]}`), &c1); err != nil {
		t.Fatalf("unmarshal c1: %v", err)
	}
	if !c1.Active {
		t.Fatalf("expected omitted active to default to true")
	}

	if err := json.Unmarshal([]byte(`{"id":"c2","type":"must_separate","guestIds":["a","b"],"active":false}`), &c2); err != nil {
		t.Fatalf("unmarshal c2: %v", err)
	}
	if c2.Active {
		t.Fatalf("expected explicit active=false to stay false")
	}
}

func TestAsyncSolveAndMinimalDisruptionRSVPWorkflow(t *testing.T) {
	repo := memory.New()
	svc := NewPlanService(repo)
	defer func() {
		_ = svc.Shutdown(context.Background())
	}()

	// 1. Seed 50 guests at capacity 8 without autoSolve
	plan, _, err := svc.SeedPlan(context.Background(), SeedRequest{
		GuestCount:    50,
		TableCapacity: 8,
		Seed:          101,
	})
	if err != nil {
		t.Fatalf("SeedPlan: %v", err)
	}
	if plan.Version != 1 {
		t.Fatalf("expected version 1, got %d", plan.Version)
	}

	// 2. Start async initial solve
	job1, err := svc.StartSolve(context.Background(), plan.ID, SolvePlanRequest{
		Mode:         domain.SolveModeInitial,
		TimeBudgetMs: 400,
		Seed:         101,
	})
	if err != nil {
		t.Fatalf("StartSolve: %v", err)
	}
	done1 := waitForJob(t, svc, job1.ID)
	if done1.Status != domain.JobCompleted || done1.Metrics == nil || !done1.Metrics.Feasible {
		t.Fatalf("job1 failed or infeasible: %+v", done1)
	}

	solvedPlan, err := svc.GetPlan(context.Background(), plan.ID)
	if err != nil {
		t.Fatalf("GetPlan: %v", err)
	}
	if solvedPlan.Version != 2 {
		t.Fatalf("expected plan version 2 after initial solve, got %d", solvedPlan.Version)
	}

	// 3. Reject stale expectedVersion
	staleVer := 1
	_, _, err = svc.SubmitRSVP(context.Background(), plan.ID, RSVPRequest{
		ExpectedVersion: &staleVer,
		Guests:          []domain.Guest{{Name: "Stale Guest"}},
	})
	if !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatalf("expected ErrVersionConflict for stale version 1, got %v", err)
	}

	// 4. Submit valid RSVP at version 2
	curVer := solvedPlan.Version
	updatedPlan, job2, err := svc.SubmitRSVP(context.Background(), plan.ID, RSVPRequest{
		ExpectedVersion: &curVer,
		Guests: []domain.Guest{
			{Name: "Last-Minute Auntie", IsSenior: true, PreferredZone: domain.ZoneWarm},
		},
		TimeBudgetMs: 350,
	})
	if err != nil {
		t.Fatalf("SubmitRSVP: %v", err)
	}
	if updatedPlan.Version != 3 {
		t.Fatalf("expected version 3 after RSVP submit, got %d", updatedPlan.Version)
	}

	done2 := waitForJob(t, svc, job2.ID)
	if done2.Status != domain.JobCompleted || done2.ResultVersion != 4 {
		t.Fatalf("expected job2 completed at version 4, got %+v", done2)
	}

	finalPlan, err := svc.GetPlan(context.Background(), plan.ID)
	if err != nil {
		t.Fatalf("GetPlan final: %v", err)
	}
	if len(finalPlan.Guests) != 51 || len(finalPlan.Assignments) != 51 {
		t.Fatalf("expected 51 seated guests, got guests=%d assignments=%d",
			len(finalPlan.Guests), len(finalPlan.Assignments))
	}
}

func TestBackToBackRSVPsPreventStaleJobOverwrite(t *testing.T) {
	repo := memory.New()
	svc := NewPlanService(repo)
	defer func() {
		_ = svc.Shutdown(context.Background())
	}()

	plan, _, err := svc.SeedPlan(context.Background(), SeedRequest{
		GuestCount:    200,
		TableCapacity: 10,
		Seed:          202,
	})
	if err != nil {
		t.Fatalf("SeedPlan: %v", err)
	}

	// Initial solve
	j0, err := svc.StartSolve(context.Background(), plan.ID, SolvePlanRequest{TimeBudgetMs: 300})
	if err != nil {
		t.Fatalf("StartSolve: %v", err)
	}
	waitForJob(t, svc, j0.ID)

	// Fire two back-to-back RSVPs rapidly without waiting for the first job to finish.
	_, j1, err := svc.SubmitRSVP(context.Background(), plan.ID, RSVPRequest{
		Guests:       []domain.Guest{{ID: "rsvp_a", Name: "RSVP A"}},
		TimeBudgetMs: 400,
	})
	if err != nil {
		t.Fatalf("SubmitRSVP A: %v", err)
	}

	_, j2, err := svc.SubmitRSVP(context.Background(), plan.ID, RSVPRequest{
		Guests:       []domain.Guest{{ID: "rsvp_b", Name: "RSVP B"}},
		TimeBudgetMs: 400,
	})
	if err != nil {
		t.Fatalf("SubmitRSVP B: %v", err)
	}

	res1 := waitForJob(t, svc, j1.ID)
	res2 := waitForJob(t, svc, j2.ID)

	// j1 must be rejected as STALE_VERSION rather than overwriting v3 with missing RSVP B.
	if res1.Status != domain.JobFailed || res1.ErrorCode != "STALE_VERSION" {
		t.Fatalf("expected j1 to fail with STALE_VERSION, got %+v", res1)
	}
	if res2.Status != domain.JobCompleted {
		t.Fatalf("expected j2 to complete cleanly, got %+v", res2)
	}

	latest, err := svc.GetPlan(context.Background(), plan.ID)
	if err != nil {
		t.Fatalf("GetPlan: %v", err)
	}
	if len(latest.Guests) != 202 {
		t.Fatalf("expected 202 guests preserved, got %d", len(latest.Guests))
	}
	if _, ok := latest.Assignments["rsvp_a"]; !ok {
		t.Fatalf("missing assignment for rsvp_a")
	}
	if _, ok := latest.Assignments["rsvp_b"]; !ok {
		t.Fatalf("missing assignment for rsvp_b")
	}
}
