package ladometrics

// The AO review's change requests and what followed them.

import (
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// ReviewSummary is what the AO review asked over the period and what
// followed.
type ReviewSummary struct {
	// ChangesRequested counts the review runs that asked for changes. A run
	// without a verdict (cancelled, superseded or failed) is not counted.
	ChangesRequested int
	// FollowedByPush counts those after which the PR got a new head: a
	// verification record of the run's PR at another head that LADO first
	// saw after the run was created. The first-seen time is an
	// approximation (see domain.LadoMetricsVerification).
	FollowedByPush int
	// ApprovedAfter counts those after which a later review run of the same
	// PR approved.
	ApprovedAfter int
	Comments      CommentSummary
}

// summarizeReview counts the change requests of the executions' review runs
// and the priorities of the review's inline comments.
func summarizeReview(f facts) ReviewSummary {
	var out ReviewSummary
	for _, run := range f.runs {
		if run.Verdict != domain.VerdictChangesRequested {
			continue
		}
		out.ChangesRequested++
		if pushedAfter(f.records, run) {
			out.FollowedByPush++
		}
		if approvedAfter(f.runs, run) {
			out.ApprovedAfter++
		}
	}
	out.Comments = classifyComments(f)
	return out
}

// pushedAfter reports whether the run's PR got a head other than the one
// the run reviewed, first seen after the run was created.
func pushedAfter(records []domain.LadoMetricsVerification, run domain.LadoMetricsReviewRun) bool {
	for _, record := range records {
		if record.SessionID == run.SessionID && record.PRURL == run.PRURL &&
			record.HeadSHA != run.TargetSHA && record.FirstSeenAt.After(run.CreatedAt) {
			return true
		}
	}
	return false
}

// approvedAfter reports whether a later run of the same session and PR
// approved.
func approvedAfter(runs []domain.LadoMetricsReviewRun, run domain.LadoMetricsReviewRun) bool {
	for _, later := range runs {
		if later.SessionID == run.SessionID && later.PRURL == run.PRURL &&
			later.Verdict == domain.VerdictApproved && later.CreatedAt.After(run.CreatedAt) {
			return true
		}
	}
	return false
}
