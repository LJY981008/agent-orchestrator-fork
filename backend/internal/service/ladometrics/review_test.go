package ladometrics

import (
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func run(id, session, pr, target string, minutes int, verdict domain.ReviewVerdict) domain.LadoMetricsReviewRun {
	return domain.LadoMetricsReviewRun{
		ID: id, SessionID: domain.SessionID(session), PRURL: pr, TargetSHA: target,
		Status: domain.ReviewRunCompleted, Verdict: verdict, CreatedAt: at(minutes),
	}
}

func seenRecord(session, pr, head string, firstSeen int) domain.LadoMetricsVerification {
	r := record(session, pr, head, firstSeen+5)
	r.FirstSeenAt = at(firstSeen)
	return r
}

func TestSummarizeReview(t *testing.T) {
	cr, ok := domain.VerdictChangesRequested, domain.VerdictApproved
	for _, tc := range []struct {
		name    string
		runs    []domain.LadoMetricsReviewRun
		records []domain.LadoMetricsVerification
		want    ReviewSummary
	}{
		{
			name:    "a change request followed by a push and an approval",
			runs:    []domain.LadoMetricsReviewRun{run("r1", "s", prA, "h1", 10, cr), run("r2", "s", prA, "h2", 30, ok)},
			records: []domain.LadoMetricsVerification{seenRecord("s", prA, "h1", 5), seenRecord("s", prA, "h2", 20)},
			want:    ReviewSummary{ChangesRequested: 1, FollowedByPush: 1, ApprovedAfter: 1},
		},
		{
			name:    "a head first seen before the run is not a push",
			runs:    []domain.LadoMetricsReviewRun{run("r1", "s", prA, "h2", 10, cr)},
			records: []domain.LadoMetricsVerification{seenRecord("s", prA, "h1", 5), seenRecord("s", prA, "h2", 8)},
			want:    ReviewSummary{ChangesRequested: 1},
		},
		{
			name:    "only the run's PR counts",
			runs:    []domain.LadoMetricsReviewRun{run("r1", "s", prA, "h1", 10, cr), run("r2", "s", prB, "g2", 30, ok)},
			records: []domain.LadoMetricsVerification{seenRecord("s", prB, "g2", 20)},
			want:    ReviewSummary{ChangesRequested: 1},
		},
		{
			name: "runs without a verdict are not counted",
			runs: []domain.LadoMetricsReviewRun{
				run("r1", "s", prA, "h1", 10, domain.VerdictNone),
				run("r2", "s", prA, "h1", 12, ""),
			},
			records: []domain.LadoMetricsVerification{seenRecord("s", prA, "h2", 20)},
			want:    ReviewSummary{},
		},
		{
			name:    "an approval before the change request does not count",
			runs:    []domain.LadoMetricsReviewRun{run("r0", "s", prA, "h0", 5, ok), run("r1", "s", prA, "h1", 10, cr)},
			records: []domain.LadoMetricsVerification{seenRecord("s", prA, "h2", 20)},
			want:    ReviewSummary{ChangesRequested: 1, FollowedByPush: 1},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := summarizeReview(facts{runs: tc.runs, records: tc.records})
			if got != tc.want {
				t.Fatalf("review = %+v, want %+v", got, tc.want)
			}
		})
	}
}
