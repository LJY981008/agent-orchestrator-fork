package controllers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladodecision"
)

type fakeLadoDecisionMetrics struct {
	calls int
	got   ladodecision.Query
}

func (f *fakeLadoDecisionMetrics) Metrics(_ context.Context, q ladodecision.Query) (ladodecision.Metrics, error) {
	f.calls++
	f.got = q
	return ladodecision.Metrics{
		From: q.From, To: q.To,
		Decisions: ladodecision.Decisions{Count: 7, PerDayMedian: 3.5, PerDayMax: 5, WithinOneMinute: 2},
		Waits: []ladodecision.Wait{
			{Kind: ladodecision.WaitPlanApproval, Count: 2, MedianSeconds: 322.4567, P90Seconds: 600},
			{Kind: ladodecision.WaitAsk},
		},
		ProjectSwitches: ladodecision.ProjectSwitches{PerDayAverage: 4.0 / 3, OutsideMyTurnPerDayAverage: 1, ProjectsPerDayMedian: 1.5},
		StatusMessages:  ladodecision.StatusMessages{Count: 3, PerDayAverage: 1.0 / 3},
	}, nil
}

func newLadoDecisionMetricsServer(t *testing.T, svc controllers.LadoDecisionMetricsService) *httptest.Server {
	t.Helper()
	r := chi.NewRouter()
	r.Route("/api/v1", func(r chi.Router) {
		(&controllers.LadoController{DecisionMetrics: svc}).Register(r)
	})
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

// A missing, unreadable or reversed period is a 400 before the service is
// asked; a valid one returns the metrics rounded to two decimals in UTC.
func TestLadoDecisionMetricsRoute(t *testing.T) {
	svc := &fakeLadoDecisionMetrics{}
	srv := newLadoDecisionMetricsServer(t, svc)
	for _, query := range []string{
		"", "?to=2026-12-02T00:00:00%2B09:00", "?from=2026-12-01T00:00:00%2B09:00",
		"?from=yesterday&to=2026-12-02T00:00:00%2B09:00",
		"?from=2026-12-03T00:00:00%2B09:00&to=2026-12-02T00:00:00%2B09:00",
	} {
		body, status, _ := doRequest(t, srv, http.MethodGet, "/api/v1/lado/decision-metrics"+query, "")
		if status != http.StatusBadRequest || svc.calls != 0 {
			t.Fatalf("%q: status = %d, calls = %d, body %s; want 400 without a call", query, status, svc.calls, body)
		}
	}

	body, status, _ := doRequest(t, srv, http.MethodGet,
		"/api/v1/lado/decision-metrics?from=2026-12-01T00:00:00%2B09:00&to=2026-12-02T00:00:00%2B09:00", "")
	if status != http.StatusOK {
		t.Fatalf("status = %d, body %s", status, body)
	}
	kst := time.FixedZone("", 9*3600)
	if !svc.got.From.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, kst)) || !svc.got.To.Equal(time.Date(2026, 12, 2, 0, 0, 0, 0, kst)) {
		t.Fatalf("query = %+v", svc.got)
	}
	got := decodeLadoJSON[controllers.LadoDecisionMetricsResponse](t, body)
	if !got.From.Equal(time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)) || got.Decisions != (controllers.LadoDecisionMetricsDecisions{Count: 7, PerDayMedian: 3.5, PerDayMax: 5, WithinOneMinute: 2}) {
		t.Fatalf("response = %+v", got)
	}
	wantWaits := []controllers.LadoDecisionMetricsWait{
		{Kind: "plan_approval", Count: 2, MedianSeconds: 322.46, P90Seconds: 600},
		{Kind: "ask"},
	}
	if !slices.Equal(got.Waits, wantWaits) {
		t.Fatalf("waits = %+v, want %+v", got.Waits, wantWaits)
	}
	if got.ProjectSwitches != (controllers.LadoDecisionMetricsProjectSwitches{PerDayAverage: 1.33, OutsideMyTurnPerDayAverage: 1, ProjectsPerDayMedian: 1.5}) ||
		got.StatusMessages != (controllers.LadoDecisionMetricsStatusMessages{Count: 3, PerDayAverage: 0.33}) {
		t.Fatalf("switches = %+v, status messages = %+v", got.ProjectSwitches, got.StatusMessages)
	}
}
