package controllers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladometrics"
)

// fakeLadoReviewMetrics answers the metrics it was given and records what
// it was asked for.
type fakeLadoReviewMetrics struct {
	metrics    ladometrics.Metrics
	err        error
	calls      int
	gotProject domain.ProjectID
	gotDays    int
}

func (f *fakeLadoReviewMetrics) ProjectMetrics(_ context.Context, projectID domain.ProjectID, days int) (ladometrics.Metrics, error) {
	f.calls++
	f.gotProject, f.gotDays = projectID, days
	return f.metrics, f.err
}

func sampleLadoReviewMetrics() ladometrics.Metrics {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.FixedZone("KST", 9*3600))
	sameHead := at.Add(-48 * time.Hour)
	return ladometrics.Metrics{
		ProjectID: "demo", Days: 30, Since: at.Add(-30 * 24 * time.Hour), ComputedAt: at, Truncated: true,
		SameHeadSince: &sameHead,
		Merged: ladometrics.MergedSummary{
			Total: 5, Reverted: 1, FollowedByFix: 1, Clean: 2, Unknown: 1,
			Bases: []ladometrics.MergedBase{{Repo: "acme/demo", Ref: "origin/main", TipSHA: "abc123", TipAt: at.Add(-time.Hour)}},
			Items: []ladometrics.MergedItem{
				{
					TaskID: "lado-task-1", IssueRef: "github:acme/demo#12", PRURL: "https://github.com/acme/demo/pull/20", PRNumber: 20,
					Repo: "acme/demo", Kind: ladometrics.MergedReverted, CommitSHA: "def456", Subject: `Revert "feat(x): y (#20)"`, MergedAt: at.Add(-72 * time.Hour),
				},
				{
					TaskID: "lado-task-2", PRURL: "https://github.com/acme/demo/pull/21", PRNumber: 21, Repo: "acme/demo",
					Kind: ladometrics.MergedUnknown, Reason: ladometrics.ReasonNoMergeCommit, MergedAt: at.Add(-24 * time.Hour),
				},
			},
		},
		BeforeIntegration: ladometrics.BeforeIntegration{Executions: 9, Approved: 6, Merged: 5, Rejected: 2, Replanned: 1, Relayed: 3},
		Review: ladometrics.ReviewSummary{
			ChangesRequested: 4, FollowedByPush: 3, ApprovedAfter: 2,
			Comments: ladometrics.CommentSummary{P0: 1, P1: 2, P2: 3, Untagged: 4, Approximate: true},
		},
		Verify: []ladometrics.VerifyKindSummary{
			{Kind: domain.LadoVerifyCommands, Blocked: 4, Fixed: 2, SameHead: 1, Open: 1},
			{Kind: domain.LadoVerifyCommitMessages, Blocked: 3, ResolvedOffCode: 2, Overridden: 1},
			{Kind: domain.LadoVerifyBaseBranch, Blocked: 1, Abandoned: 1},
		},
		Parallel: ladometrics.ParallelSummary{
			PartRuns: 4, CompleteRuns: 3,
			MedianWall: time.Hour, MedianWork: 90 * time.Minute,
			MedianMultiplier: 1.5, MedianPartsShare: 0.5, MedianOverallMultiplier: 1.254999,
			ByPhases: []ladometrics.PhaseBucket{
				{Phases: "1", Runs: 1, MedianParts: 2, MedianWall: 30 * time.Minute, MedianMultiplier: 1.333333},
				{Phases: "2", Runs: 2, MedianParts: 3, MedianWall: time.Hour, MedianMultiplier: 1.5},
				{Phases: "3"},
				{Phases: "4+"},
			},
			Serial: ladometrics.SerialSpans{
				IntegrationToPR:    ladometrics.Span{Count: 3, Median: 10 * time.Minute},
				PRToVerified:       ladometrics.Span{Count: 3, Median: 5 * time.Minute},
				VerifiedToApproval: ladometrics.Span{Count: 2, Median: 2 * time.Hour},
			},
			PerPart: ladometrics.PerPartCost{
				SpawnToFirstSignal: ladometrics.Span{Count: 7, Median: 1500 * time.Millisecond},
				DoneToMerged:       ladometrics.Span{Count: 6, Median: 4 * time.Minute},
			},
			Overlap:     ladometrics.OverlapSummary{ApprovalsRevoked: 1, SiblingsRevoked: 2, BaseOverlapBlocks: 3, WaitingTasksNow: 4, WaitingPartsNow: 5},
			Concurrency: ladometrics.Concurrency{AvgWorkers: 1.25, PeakWorkers: 2, Workers: 3, UnknownEnd: 1},
		},
	}
}

func TestLadoAPI_ReviewMetrics(t *testing.T) {
	svc := &fakeLadoReviewMetrics{metrics: sampleLadoReviewMetrics()}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoReviewMetrics: svc})

	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/projects/demo/review-metrics?days=30", "")
	if status != http.StatusOK || svc.gotProject != "demo" || svc.gotDays != 30 {
		t.Fatalf("GET = %d %s, asked for %q %d days", status, body, svc.gotProject, svc.gotDays)
	}
	got := decodeLadoJSON[controllers.LadoReviewMetricsResponse](t, body)
	if got.ProjectID != "demo" || got.Days != 30 || !got.Truncated {
		t.Fatalf("head = %+v", got)
	}
	if got.ComputedAt.Location() != time.UTC || !got.ComputedAt.Equal(svc.metrics.ComputedAt) || !got.Since.Equal(svc.metrics.Since) {
		t.Fatalf("times = since %v computed %v, want UTC of the service's", got.Since, got.ComputedAt)
	}
	if got.SameHeadSince == nil || !got.SameHeadSince.Equal(*svc.metrics.SameHeadSince) {
		t.Fatalf("sameHeadSince = %v", got.SameHeadSince)
	}

	merged := got.Merged
	if merged.Total != 5 || merged.Reverted != 1 || merged.FollowedByFix != 1 || merged.Clean != 2 || merged.Unknown != 1 {
		t.Fatalf("merged counts = %+v", merged)
	}
	if len(merged.Bases) != 1 || merged.Bases[0].Ref != "origin/main" || merged.Bases[0].TipSHA != "abc123" || merged.Bases[0].Repo != "acme/demo" {
		t.Fatalf("bases = %+v", merged.Bases)
	}
	if len(merged.Items) != 2 {
		t.Fatalf("items = %+v", merged.Items)
	}
	if item := merged.Items[0]; item.Kind != "revert" || item.TaskID != "lado-task-1" || item.IssueRef != "github:acme/demo#12" ||
		item.PRNumber != 20 || item.CommitSHA != "def456" || item.Subject != `Revert "feat(x): y (#20)"` || item.Reason != "" {
		t.Fatalf("revert item = %+v", item)
	}
	if item := merged.Items[1]; item.Kind != "unknown" || item.Reason != "no_merge_commit" || item.CommitSHA != "" {
		t.Fatalf("unknown item = %+v", item)
	}

	if bi := got.BeforeIntegration; bi != (controllers.LadoReviewMetricsBeforeIntegrationBody{Executions: 9, Approved: 6, Merged: 5, Rejected: 2, Replanned: 1, Relayed: 3}) {
		t.Fatalf("beforeIntegration = %+v", bi)
	}
	review := got.Review
	if review.ChangesRequested != 4 || review.FollowedByPush != 3 || review.ApprovedAfter != 2 {
		t.Fatalf("review = %+v", review)
	}
	if review.Comments != (controllers.LadoReviewMetricsCommentsResponse{P0: 1, P1: 2, P2: 3, Untagged: 4, Approximate: true}) {
		t.Fatalf("comments = %+v", review.Comments)
	}

	if len(got.Verify) != 3 {
		t.Fatalf("verify = %+v", got.Verify)
	}
	if v := got.Verify[0]; v != (controllers.LadoReviewMetricsVerifyKindResponse{Kind: "commands", Blocked: 4, Fixed: 2, SameHead: 1, Open: 1}) {
		t.Fatalf("commands = %+v", v)
	}
	if v := got.Verify[1]; v != (controllers.LadoReviewMetricsVerifyKindResponse{Kind: "commit_messages", Blocked: 3, ResolvedOffCode: 2, Overridden: 1}) {
		t.Fatalf("commit_messages = %+v", v)
	}
	if v := got.Verify[2]; v.Kind != "base_branch" || v.Abandoned != 1 {
		t.Fatalf("base_branch = %+v", v)
	}

	p := got.Parallel
	if p.PartRuns != 4 || p.CompleteRuns != 3 || p.MedianWallMs != 3_600_000 || p.MedianWorkMs != 5_400_000 {
		t.Fatalf("parallel counts = %+v", p)
	}
	if p.MedianMultiplier != 1.5 || p.MedianPartsShare != 0.5 || p.MedianOverallMultiplier != 1.25 {
		t.Fatalf("parallel ratios = %v %v %v, want two decimals", p.MedianMultiplier, p.MedianPartsShare, p.MedianOverallMultiplier)
	}
	if len(p.ByPhases) != 4 || p.ByPhases[0].Phases != "1" || p.ByPhases[3].Phases != "4+" {
		t.Fatalf("byPhases = %+v", p.ByPhases)
	}
	if b := p.ByPhases[0]; b.Runs != 1 || b.MedianParts != 2 || b.MedianWallMs != 1_800_000 || b.MedianMultiplier != 1.33 {
		t.Fatalf("1 phase = %+v", b)
	}
	if b := p.ByPhases[2]; b.Runs != 0 || b.MedianWallMs != 0 || b.MedianMultiplier != 0 {
		t.Fatalf("3 phases = %+v", b)
	}
	wantSerial := controllers.LadoReviewMetricsSerialResponse{
		IntegrationToPR:    controllers.LadoReviewMetricsSpanResponse{Count: 3, MedianMs: 600_000},
		PRToVerified:       controllers.LadoReviewMetricsSpanResponse{Count: 3, MedianMs: 300_000},
		VerifiedToApproval: controllers.LadoReviewMetricsSpanResponse{Count: 2, MedianMs: 7_200_000},
	}
	if p.Serial != wantSerial {
		t.Fatalf("serial = %+v", p.Serial)
	}
	if p.PerPart.SpawnToFirstSignal != (controllers.LadoReviewMetricsSpanResponse{Count: 7, MedianMs: 1500}) ||
		p.PerPart.DoneToMerged != (controllers.LadoReviewMetricsSpanResponse{Count: 6, MedianMs: 240_000}) {
		t.Fatalf("perPart = %+v", p.PerPart)
	}
	if p.Overlap != (controllers.LadoReviewMetricsOverlapResponse{ApprovalsRevoked: 1, SiblingsRevoked: 2, BaseOverlapBlocks: 3, WaitingTasksNow: 4, WaitingPartsNow: 5}) {
		t.Fatalf("overlap = %+v", p.Overlap)
	}
	if p.Concurrency != (controllers.LadoReviewMetricsConcurrencyResponse{AvgWorkers: 1.25, PeakWorkers: 2, Workers: 3, UnknownEnd: 1}) {
		t.Fatalf("concurrency = %+v", p.Concurrency)
	}
}

// TestLadoAPI_ReviewMetricsEmptyShape: with no records the lists are empty
// arrays and sameHeadSince is null, not missing.
func TestLadoAPI_ReviewMetricsEmptyShape(t *testing.T) {
	svc := &fakeLadoReviewMetrics{metrics: ladometrics.Metrics{ProjectID: "demo", Days: 90}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoReviewMetrics: svc})

	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/projects/demo/review-metrics", "")
	if status != http.StatusOK || svc.gotDays != ladometrics.DefaultDays {
		t.Fatalf("GET = %d %s, asked for %d days; want the default %d", status, body, svc.gotDays, ladometrics.DefaultDays)
	}
	var raw struct {
		SameHeadSince *json.RawMessage `json:"sameHeadSince"`
		Verify        json.RawMessage  `json:"verify"`
		Merged        struct {
			Bases json.RawMessage `json:"bases"`
			Items json.RawMessage `json:"items"`
		} `json:"merged"`
		Parallel struct {
			ByPhases json.RawMessage `json:"byPhases"`
		} `json:"parallel"`
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	if _, ok := top["sameHeadSince"]; !ok {
		t.Fatalf("sameHeadSince is missing in %s; want null", body)
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	if raw.SameHeadSince != nil {
		t.Fatalf("sameHeadSince = %s, want null", *raw.SameHeadSince)
	}
	for name, list := range map[string]json.RawMessage{
		"verify": raw.Verify, "merged.bases": raw.Merged.Bases, "merged.items": raw.Merged.Items, "parallel.byPhases": raw.Parallel.ByPhases,
	} {
		if string(list) != "[]" {
			t.Fatalf("%s = %s, want []", name, list)
		}
	}
}

func TestLadoAPI_ReviewMetricsRejectsDays(t *testing.T) {
	svc := &fakeLadoReviewMetrics{}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoReviewMetrics: svc})
	for _, days := range []string{"0", "3651", "abc", "-1", "1.5"} {
		body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/projects/demo/review-metrics?days="+days, "")
		if status != http.StatusBadRequest || ladoErrorCode(t, body) != "INVALID_QUERY" {
			t.Fatalf("days=%s: %d %s, want 400 INVALID_QUERY", days, status, body)
		}
	}
	if svc.calls != 0 {
		t.Fatalf("the service was asked %d times for a bad days", svc.calls)
	}
	for _, days := range []string{"1", "3650"} {
		if body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/projects/demo/review-metrics?days="+days, ""); status != http.StatusOK {
			t.Fatalf("days=%s: %d %s, want 200", days, status, body)
		}
	}
}

func TestLadoAPI_ReviewMetricsUnknownProject(t *testing.T) {
	svc := &fakeLadoReviewMetrics{err: apierr.NotFound("PROJECT_NOT_FOUND", "Unknown project")}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoReviewMetrics: svc})
	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/projects/nope/review-metrics", "")
	if status != http.StatusNotFound || ladoErrorCode(t, body) != "PROJECT_NOT_FOUND" {
		t.Fatalf("GET = %d %s, want 404 PROJECT_NOT_FOUND", status, body)
	}
}

func TestLadoAPI_ReviewMetricsNotImplemented(t *testing.T) {
	srv := newLadoTestServer(t, httpd.APIDeps{})
	if body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/projects/demo/review-metrics", ""); status != http.StatusNotImplemented {
		t.Fatalf("GET = %d %s, want 501", status, body)
	}
}
