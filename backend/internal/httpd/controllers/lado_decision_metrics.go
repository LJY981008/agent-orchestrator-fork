package controllers

// LADO fork: the developer's decision metrics over a period (issue #280):
// decision waits, project switches and messages asking how work stands. The
// route only reads.

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladodecision"
)

// LadoDecisionMetricsService computes the decision metrics of a period.
// *ladodecision.Service implements it.
type LadoDecisionMetricsService interface {
	Metrics(ctx context.Context, q ladodecision.Query) (ladodecision.Metrics, error)
}

const ladoDecisionMetricsPath = "/api/v1/lado/decision-metrics"

func (c *LadoController) registerDecisionMetrics(r chi.Router) {
	r.Get("/lado/decision-metrics", c.getDecisionMetrics)
}

func (c *LadoController) getDecisionMetrics(w http.ResponseWriter, r *http.Request) {
	if c.DecisionMetrics == nil {
		apispec.NotImplemented(w, r, http.MethodGet, ladoDecisionMetricsPath)
		return
	}
	from, fromErr := time.Parse(time.RFC3339, r.URL.Query().Get("from"))
	to, toErr := time.Parse(time.RFC3339, r.URL.Query().Get("to"))
	if fromErr != nil || toErr != nil {
		envelope.WriteAPIError(w, r, http.StatusBadRequest, "bad_request", "INVALID_QUERY", "from and to must be RFC 3339 times", nil)
		return
	}
	if from.After(to) {
		envelope.WriteAPIError(w, r, http.StatusBadRequest, "bad_request", "INVALID_QUERY", "from must not be later than to", nil)
		return
	}
	m, err := c.DecisionMetrics.Metrics(r.Context(), ladodecision.Query{From: from, To: to})
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoDecisionMetricsResponse(m))
}

func ladoDecisionMetricsResponse(m ladodecision.Metrics) LadoDecisionMetricsResponse {
	resp := LadoDecisionMetricsResponse{
		From: m.From.UTC(), To: m.To.UTC(),
		Decisions: LadoDecisionMetricsDecisions{
			Count: m.Decisions.Count, PerDayMedian: roundLadoMetric(m.Decisions.PerDayMedian),
			PerDayMax: m.Decisions.PerDayMax, WithinOneMinute: m.Decisions.WithinOneMinute,
		},
		Waits: make([]LadoDecisionMetricsWait, 0, len(m.Waits)),
		ProjectSwitches: LadoDecisionMetricsProjectSwitches{
			PerDayAverage:              roundLadoMetric(m.ProjectSwitches.PerDayAverage),
			OutsideMyTurnPerDayAverage: roundLadoMetric(m.ProjectSwitches.OutsideMyTurnPerDayAverage),
			ProjectsPerDayMedian:       roundLadoMetric(m.ProjectSwitches.ProjectsPerDayMedian),
		},
		StatusMessages: LadoDecisionMetricsStatusMessages{
			Count: m.StatusMessages.Count, PerDayAverage: roundLadoMetric(m.StatusMessages.PerDayAverage),
		},
	}
	for _, wait := range m.Waits {
		resp.Waits = append(resp.Waits, LadoDecisionMetricsWait{
			Kind: wait.Kind, Count: wait.Count,
			MedianSeconds: roundLadoMetric(wait.MedianSeconds), P90Seconds: roundLadoMetric(wait.P90Seconds),
		})
	}
	return resp
}
