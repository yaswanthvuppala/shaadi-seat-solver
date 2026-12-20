package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"shaadi-seating-solver/internal/domain"
	"shaadi-seating-solver/internal/service"
	"shaadi-seating-solver/internal/store/memory"
)

func setupTestServer(t *testing.T) (*httptest.Server, *service.PlanService) {
	t.Helper()
	repo := memory.New()
	svc := service.NewPlanService(repo)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewRouter(svc, RouterOptions{
		Logger:        logger,
		AllowedOrigin: "*",
	})
	ts := httptest.NewServer(handler)
	t.Cleanup(func() {
		ts.Close()
		_ = svc.Shutdown(context.Background())
	})
	return ts, svc
}

func doJSON(t *testing.T, method, url string, body any, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	var buf io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		buf = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, buf)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request %s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	return resp, raw
}

func pollJobHTTP(t *testing.T, baseURL, jobID string) domain.SolveJob {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		resp, raw := doJSON(t, http.MethodGet, baseURL+"/api/jobs/"+jobID, nil, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("poll job status %d: %s", resp.StatusCode, string(raw))
		}
		var job domain.SolveJob
		if err := json.Unmarshal(raw, &job); err != nil {
			t.Fatalf("decode job: %v", err)
		}
		if job.Status == domain.JobCompleted || job.Status == domain.JobFailed {
			return job
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out polling job %s", jobID)
	return domain.SolveJob{}
}

func TestCORSPreflightAndHealth(t *testing.T) {
	ts, _ := setupTestServer(t)

	resp, raw := doJSON(t, http.MethodGet, ts.URL+"/api/health", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status %d: %s", resp.StatusCode, string(raw))
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("expected CORS header *, got %q", got)
	}

	req, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/plans", nil)
	optResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("options request: %v", err)
	}
	optResp.Body.Close()
	if optResp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 for OPTIONS preflight, got %d", optResp.StatusCode)
	}
	if optResp.Header.Get("Access-Control-Allow-Methods") == "" {
		t.Fatalf("expected Access-Control-Allow-Methods header")
	}
}

func TestEndToEndPlanCreateSolveRSVPAndVersionLock(t *testing.T) {
	ts, _ := setupTestServer(t)

	// 1. Create custom plan
	createBody := map[string]any{
		"name": "Meera & Kabir Reception",
		"tables": []map[string]any{
			{"id": "t_vip", "label": "Mandap VIP", "capacity": 4, "zone": "vip", "wheelchairAccessible": true},
			{"id": "t_warm", "label": "Garden Warm", "capacity": 4, "zone": "warm", "wheelchairAccessible": false},
			{"id": "t_door", "label": "Entry Breeze", "capacity": 4, "zone": "standard", "nearDoorOrDraught": true},
		},
		"groups": []map[string]any{
			{"id": "fam_a", "name": "Kapoor Family"},
		},
		"guests": []map[string]any{
			{"id": "g1", "name": "Dadi Kapoor", "groupId": "fam_a", "requiresWheelchair": true, "isSenior": true, "preferredZone": "vip"},
			{"id": "g2", "name": "Vikram Kapoor", "groupId": "fam_a", "preferredZone": "vip"},
			{"id": "g3", "name": "Rhea Kapoor", "groupId": "fam_a", "preferredZone": "vip"},
			{"id": "g4", "name": "Nana Verma", "isSenior": true, "preferredZone": "warm"},
			{"id": "g5", "name": "Feud Guest", "preferredZone": "warm"},
		},
		"constraints": []map[string]any{
			{"type": "must_separate", "guestIds": []string{"g2", "g5"}, "reason": "Old rivalry"},
		},
	}

	resp, raw := doJSON(t, http.MethodPost, ts.URL+"/api/plans", createBody, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create plan status %d: %s", resp.StatusCode, string(raw))
	}
	var created domain.SeatingPlan
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatalf("decode plan: %v", err)
	}
	if created.Version != 1 {
		t.Fatalf("expected version 1, got %d", created.Version)
	}

	// 2. Trigger async solve
	resp, raw = doJSON(t, http.MethodPost, ts.URL+"/api/plans/"+created.ID+"/solve", map[string]any{
		"mode":         "initial",
		"timeBudgetMs": 400,
		"seed":         42,
	}, nil)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("solve status %d: %s", resp.StatusCode, string(raw))
	}
	var job1 domain.SolveJob
	_ = json.Unmarshal(raw, &job1)

	done1 := pollJobHTTP(t, ts.URL, job1.ID)
	if done1.Status != domain.JobCompleted || done1.Metrics == nil || !done1.Metrics.Feasible {
		t.Fatalf("solve job failed or infeasible: %+v", done1)
	}

	// 3. Fetch solved plan
	resp, raw = doJSON(t, http.MethodGet, ts.URL+"/api/plans/"+created.ID, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get plan status %d: %s", resp.StatusCode, string(raw))
	}
	var solved domain.SeatingPlan
	_ = json.Unmarshal(raw, &solved)
	if solved.Version != 2 {
		t.Fatalf("expected version 2 after solve, got %d", solved.Version)
	}
	if solved.Assignments["g1"] != "t_vip" {
		t.Fatalf("expected wheelchair guest g1 at t_vip, got %s", solved.Assignments["g1"])
	}
	if solved.Assignments["g2"] == solved.Assignments["g5"] {
		t.Fatalf("must_separate violated between g2 and g5")
	}

	// 4. Stale version RSVP must fail with 409 Conflict
	resp, raw = doJSON(t, http.MethodPost, ts.URL+"/api/plans/"+created.ID+"/rsvp", map[string]any{
		"expectedVersion": 1,
		"guests":          []map[string]any{{"name": "Late Guest"}},
	}, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for stale version, got %d: %s", resp.StatusCode, string(raw))
	}

	// 5. Valid RSVP with current version
	resp, raw = doJSON(t, http.MethodPost, ts.URL+"/api/plans/"+created.ID+"/rsvp", map[string]any{
		"expectedVersion": solved.Version,
		"guests": []map[string]any{
			{"id": "g6", "name": "Cousin Priya", "groupId": "fam_a"},
		},
		"timeBudgetMs": 400,
		"seed":         42,
	}, nil)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("rsvp status %d: %s", resp.StatusCode, string(raw))
	}
	var rsvpResp struct {
		JobID   string `json:"jobId"`
		Version int    `json:"version"`
	}
	_ = json.Unmarshal(raw, &rsvpResp)
	if rsvpResp.Version != 3 {
		t.Fatalf("expected version 3 after rsvp submit, got %d", rsvpResp.Version)
	}

	done2 := pollJobHTTP(t, ts.URL, rsvpResp.JobID)
	if done2.Status != domain.JobCompleted || done2.ResultVersion != 4 {
		t.Fatalf("expected rsvp solve completed at v4, got %+v", done2)
	}

	// 6. Verify version history snapshots
	resp, raw = doJSON(t, http.MethodGet, ts.URL+"/api/plans/"+created.ID+"/versions", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("versions status %d: %s", resp.StatusCode, string(raw))
	}
	var verList struct {
		Versions []domain.PlanSummary `json:"versions"`
	}
	_ = json.Unmarshal(raw, &verList)
	if len(verList.Versions) != 4 {
		t.Fatalf("expected 4 versions in history, got %d", len(verList.Versions))
	}

	resp, _ = doJSON(t, http.MethodGet, fmt.Sprintf("%s/api/plans/%s/versions/2", ts.URL, created.ID), nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for historical version 2, got %d", resp.StatusCode)
	}
}

func TestSeedStressEndpoints400And1500Guests(t *testing.T) {
	ts, _ := setupTestServer(t)

	// 400 guests seeded & solved
	resp, raw := doJSON(t, http.MethodPost, ts.URL+"/api/seed", map[string]any{
		"guestCount":    400,
		"tableCapacity": 8,
		"autoSolve":     true,
		"timeBudgetMs":  1200,
		"seed":          99,
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("seed 400 status %d: %s", resp.StatusCode, string(raw))
	}
	var seedResp struct {
		PlanID string `json:"planId"`
		JobID  string `json:"jobId"`
	}
	_ = json.Unmarshal(raw, &seedResp)
	job400 := pollJobHTTP(t, ts.URL, seedResp.JobID)
	if job400.Status != domain.JobCompleted || job400.Metrics == nil || !job400.Metrics.Feasible {
		t.Fatalf("seed 400 solve failed: %+v", job400)
	}

	// 1,500 guests seeded & solved
	resp, raw = doJSON(t, http.MethodPost, ts.URL+"/api/seed", map[string]any{
		"guestCount":    1500,
		"tableCapacity": 10,
		"autoSolve":     true,
		"timeBudgetMs":  2000,
		"seed":          100,
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("seed 1500 status %d: %s", resp.StatusCode, string(raw))
	}
	var seedResp1500 struct {
		PlanID string `json:"planId"`
		JobID  string `json:"jobId"`
	}
	_ = json.Unmarshal(raw, &seedResp1500)
	job1500 := pollJobHTTP(t, ts.URL, seedResp1500.JobID)
	if job1500.Status != domain.JobCompleted || job1500.Metrics == nil || !job1500.Metrics.Feasible {
		t.Fatalf("seed 1500 solve failed: %+v", job1500)
	}
	t.Logf("HTTP 1500-guest async solve: %dms, feasible=%v, families=%d/%d",
		job1500.Metrics.ExecutionTimeMs, job1500.Metrics.Feasible,
		job1500.Metrics.FamiliesTogether, job1500.Metrics.FamiliesTotal)
}

func TestValidationAndMalformedJSONResponses(t *testing.T) {
	ts, _ := setupTestServer(t)

	// Invalid seed parameters
	resp, _ := doJSON(t, http.MethodPost, ts.URL+"/api/seed", map[string]any{
		"guestCount":    0,
		"tableCapacity": 8,
	}, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for guestCount=0, got %d", resp.StatusCode)
	}

	// Missing plan
	resp, _ = doJSON(t, http.MethodGet, ts.URL+"/api/plans/does_not_exist", nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown plan, got %d", resp.StatusCode)
	}

	// Malformed JSON
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/plans", bytes.NewBufferString(`{"name": `))
	req.Header.Set("Content-Type", "application/json")
	badResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("malformed json request err: %v", err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for malformed JSON, got %d", badResp.StatusCode)
	}
}
