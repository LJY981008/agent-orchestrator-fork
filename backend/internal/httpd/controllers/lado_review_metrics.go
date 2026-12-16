package controllers

// LADO fork: a project's review and verification metrics — what happened to
// merged PRs, how the developer turned executions back before an
// integration approval, what AO reviews led to, how verification blocks
// ended, and the parallel efficiency of parts runs (issue #126,
// docs/LJY-PRD/TDD.md §5.13). The route only reads, so it needs no presence
// proof.

import (
	"context"
	"math"
	"net/http"
	"strconv"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladometrics"
)

// LadoReviewMetricsService computes a project's metrics.
// *ladometrics.Service implements it; the daemon asserts that at compile
// time.
type LadoReviewMetricsService interface {
	ProjectMetrics(ctx context.Context, projectID domain.ProjectID, days int) (ladometrics.Metrics, error)
}

const ladoReviewMetricsPath = "/api/v1/lado/projects/{projectId}/review-metrics"

func (c *LadoController) getReviewMetrics(w http.ResponseWriter, r *http.Request) {
	if c.ReviewMetrics == nil {
		apispec.NotImplemented(w, r, http.MethodGet, ladoReviewMetricsPath)
		return
	}
	days := ladometrics.DefaultDays
	if raw := r.URL.Query().Get("days"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > ladometrics.MaxDays {
			envelope.WriteAPIError(w, r, http.StatusBadRequest, "bad_request", "INVALID_QUERY", "days must be a whole number from 1 to 3650", nil)
			return
		}
		days = value
	}
	metrics, err := c.ReviewMetrics.ProjectMetrics(r.Context(), ladoProjectID(r), days)
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoReviewMetricsResponse(metrics))
}

func ladoReviewMetricsResponse(m ladometrics.Metrics) LadoReviewMetricsResponse {
	resp := LadoReviewMetricsResponse{
		ProjectID: string(m.ProjectID), Days: m.Days, Since: m.Since.UTC(), ComputedAt: m.ComputedAt.UTC(),
		Truncated: m.Truncated,
		Merged:    ladoReviewMetricsMerged(m.Merged),
		BeforeIntegration: LadoReviewMetricsBeforeIntegrationBody{
			Executions: m.BeforeIntegration.Executions, Approved: m.BeforeIntegration.Approved,
			Merged: m.BeforeIntegration.Merged, Rejected: m.BeforeIntegration.Rejected,
			Replanned: m.BeforeIntegration.Replanned, Relayed: m.BeforeIntegration.Relayed,
		},
		Review: LadoReviewMetricsReviewResponse{
			ChangesRequested: m.Review.ChangesRequested, FollowedByPush: m.Review.FollowedByPush,
			ApprovedAfter: m.Review.ApprovedAfter,
			Comments: LadoReviewMetricsCommentsResponse{
				P0: m.Review.Comments.P0, P1: m.Review.Comments.P1, P2: m.Review.Comments.P2,
				Untagged: m.Review.Comments.Untagged, Approximate: m.Review.Comments.Approximate,
			},
		},
		Verify:   make([]LadoReviewMetricsVerifyKindResponse, 0, len(m.Verify)),
		Parallel: ladoReviewMetricsParallel(m.Parallel),
	}
	if m.SameHeadSince != nil {
		at := m.SameHeadSince.UTC()
		resp.SameHeadSince = &at
	}
	for _, v := range m.Verify {
		resp.Verify = append(resp.Verify, LadoReviewMetricsVerifyKindResponse{
			Kind: string(v.Kind), Blocked: v.Blocked, Fixed: v.Fixed, SameHead: v.SameHead,
			ResolvedOffCode: v.ResolvedOffCode, Overridden: v.Overridden, Abandoned: v.Abandoned, Open: v.Open,
		})
	}
	return resp
}

func ladoReviewMetricsMerged(m ladometrics.MergedSummary) LadoReviewMetricsMergedResponse {
	resp := LadoReviewMetricsMergedResponse{
		Total: m.Total, Reverted: m.Reverted, FollowedByFix: m.FollowedByFix, Clean: m.Clean, Unknown: m.Unknown,
		Bases: make([]LadoReviewMetricsBaseResponse, 0, len(m.Bases)),
		Items: make([]LadoReviewMetricsMergedItemResponse, 0, len(m.Items)),
	}
	for _, b := range m.Bases {
		resp.Bases = append(resp.Bases, LadoReviewMetricsBaseResponse{
			Repo: b.Repo, Ref: b.Ref, TipSHA: b.TipSHA, TipAt: b.TipAt.UTC(),
		})
	}
	for _, item := range m.Items {
		resp.Items = append(resp.Items, LadoReviewMetricsMergedItemResponse{
			TaskID: string(item.TaskID), IssueRef: string(item.IssueRef), PRURL: item.PRURL, PRNumber: item.PRNumber,
			Repo: item.Repo, Kind: string(item.Kind), CommitSHA: item.CommitSHA, Subject: item.Subject,
			Reason: item.Reason, MergedAt: item.MergedAt.UTC(),
		})
	}
	return resp
}

func ladoReviewMetricsParallel(p ladometrics.ParallelSummary) LadoReviewMetricsParallelResponse {
	resp := LadoReviewMetricsParallelResponse{
		PartRuns: p.PartRuns, CompleteRuns: p.CompleteRuns,
		MedianWallMs: p.MedianWall.Milliseconds(), MedianWorkMs: p.MedianWork.Milliseconds(),
		MedianMultiplier:        roundLadoMetric(p.MedianMultiplier),
		MedianPartsShare:        roundLadoMetric(p.MedianPartsShare),
		MedianOverallMultiplier: roundLadoMetric(p.MedianOverallMultiplier),
		ByPhases:                make([]LadoReviewMetricsPhaseBucketResponse, 0, len(p.ByPhases)),
		Serial: LadoReviewMetricsSerialResponse{
			IntegrationToPR:    ladoReviewMetricsSpan(p.Serial.IntegrationToPR),
			PRToVerified:       ladoReviewMetricsSpan(p.Serial.PRToVerified),
			VerifiedToApproval: ladoReviewMetricsSpan(p.Serial.VerifiedToApproval),
		},
		PerPart: LadoReviewMetricsPerPartResponse{
			SpawnToFirstSignal: ladoReviewMetricsSpan(p.PerPart.SpawnToFirstSignal),
			DoneToMerged:       ladoReviewMetricsSpan(p.PerPart.DoneToMerged),
		},
		Overlap: LadoReviewMetricsOverlapResponse{
			ApprovalsRevoked: p.Overlap.ApprovalsRevoked, SiblingsRevoked: p.Overlap.SiblingsRevoked,
			BaseOverlapBlocks: p.Overlap.BaseOverlapBlocks, WaitingTasksNow: p.Overlap.WaitingTasksNow,
			WaitingPartsNow: p.Overlap.WaitingPartsNow,
		},
		Concurrency: LadoReviewMetricsConcurrencyResponse{
			AvgWorkers: roundLadoMetric(p.Concurrency.AvgWorkers), PeakWorkers: p.Concurrency.PeakWorkers,
			Workers: p.Concurrency.Workers, UnknownEnd: p.Concurrency.UnknownEnd,
		},
	}
	for _, b := range p.ByPhases {
		resp.ByPhases = append(resp.ByPhases, LadoReviewMetricsPhaseBucketResponse{
			Phases: b.Phases, Runs: b.Runs, MedianParts: b.MedianParts,
			MedianWallMs: b.MedianWall.Milliseconds(), MedianMultiplier: roundLadoMetric(b.MedianMultiplier),
		})
	}
	return resp
}

func ladoReviewMetricsSpan(s ladometrics.Span) LadoReviewMetricsSpanResponse {
	return LadoReviewMetricsSpanResponse{Count: s.Count, MedianMs: s.Median.Milliseconds()}
}

// roundLadoMetric rounds a multiplier or a share to two decimals; a value
// that is not a number (no samples divided by none) reads 0.
func roundLadoMetric(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}
