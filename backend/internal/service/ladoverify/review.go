package ladoverify

// LADO fork: the review item (decision j of the step 8 plan; PRD VER-002,
// VER-003; docs/LJY-PRD/TDD.md §8.5). AO's code review runs only when the
// approved plan says review: required. LADO starts it through AO's review
// service when the project's review start lets it (#107): with the checks,
// once the head's commit messages and paths neither wait nor fail, or after
// them, once its checks, commands, commit messages and paths neither wait
// nor fail. It starts at most LadoReviewRoundCap counted rounds per
// execution (reviewRoundsUsed) and LadoReviewRoundLimit rounds in all, and a
// head still without an approval after the last round goes to the developer
// as review_inconclusive. The newest verdict on the head decides, whoever
// asked for the review.

import (
	"context"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// Reviews is AO's review service as LADO uses it.
type Reviews interface {
	// Trigger starts a review of the worker's PR at its head and returns the
	// ids of the runs it created. An empty harness leaves the reviewer to AO,
	// and an empty config its model and effort (#106: the boundary review's
	// stage model).
	Trigger(ctx context.Context, worker domain.SessionID, prURL string, harness domain.ReviewerHarness, config domain.AgentConfig) ([]string, error)
	// Runs returns the worker's review runs, from any source.
	Runs(ctx context.Context, worker domain.SessionID) ([]domain.ReviewRun, error)
	// Cancel cancels the worker's running review.
	Cancel(ctx context.Context, worker domain.SessionID) error
}

// ReviewInput is what the review item reads.
type ReviewInput struct {
	// Required and Reviewer are the approved plan's review: required and its
	// reviewer as written.
	Required bool
	Reviewer string
	PRURL    string
	HeadSHA  string
	// Rounds are the review rounds LADO started for the execution, on any
	// head; Runs are the worker's review runs.
	Rounds []domain.LadoExecutionReview
	Runs   []domain.ReviewRun
	// Ready says whether the head's items let its review start under Start
	// (ReviewReady).
	Ready bool
	// Start is the project's review start (#107); empty reads as
	// LadoReviewStartWithChecks.
	Start domain.LadoReviewStart
	Now   time.Time
	// Parts are each part's last part review of a parts run's integration
	// execution (#106, LastPartReviews); empty for any other execution and
	// for a parts run started before part reviews. Boundary is then the
	// boundary_review stage's choice (BoundaryReviewer).
	Parts    []domain.LadoPartReview
	Boundary BoundaryAgent
}

// ReviewAction is what the loop does for the review: start a round with
// Harness, AO's choice when empty, and Config, AO's model and effort when
// empty, or cancel the stalled LADO run CancelRunID. The zero action does
// nothing.
type ReviewAction struct {
	Trigger     bool
	Harness     domain.ReviewerHarness
	Config      domain.AgentConfig
	CancelRunID string
}

// ReviewReady reports whether a head's items let its review start under the
// project's review start (#107). After the checks, none of required_checks,
// commands, commit_messages and paths waits or fails. With the checks (and
// for an empty start), only commit_messages and paths count: those decide
// fast and locally, and a head that fails them has to change anyway, while
// the required CI checks and the check commands run alongside the review.
func ReviewReady(items []domain.LadoVerifyItem, start domain.LadoReviewStart) bool {
	afterChecks := start.OrDefault() == domain.LadoReviewStartAfterChecks
	for _, item := range items {
		switch item.Kind {
		case domain.LadoVerifyRequiredChecks, domain.LadoVerifyCommands:
			if !afterChecks {
				continue
			}
		case domain.LadoVerifyCommitMessages, domain.LadoVerifyPaths:
		default:
			continue
		}
		if item.Outcome == domain.LadoVerifyWait || item.Outcome == domain.LadoVerifyFail {
			return false
		}
	}
	return true
}

// EvaluateReview computes the review item and what to do next. Without a
// required review it is info not_required. Otherwise the newest verdict
// among the runs on the head (the PR's URL and head commit) decides, from
// any source: an approval passes and a request for changes fails as
// changes_requested. Without one the item waits as review_pending: for the
// other items while the head is not ready, for a run still going on the
// head, which LADO cancels when it is its own round and has run longer than
// LadoReviewStallAfter, and for a new round, which it starts while fewer
// than LadoReviewRoundCap rounds count (reviewRoundsUsed) and fewer than
// LadoReviewRoundLimit were started. With every round used, the developer
// confirms review_inconclusive. A required check that fails while a run goes
// on does not cancel it (#107): its findings reach the worker with the
// failure, and a new head supersedes it. With the checks, a record that
// waits while a run goes on the head says so in its details (Running).
//
// The plan's reviewer, compared without case, picks the reviewer of a new
// round when AO knows it; AO chooses otherwise, and the details note an
// unknown one. The details count the rounds and name the deciding run, its
// verdict and its reviewer, or else the reviewer LADO asks for.
//
// With part reviews (#106) the AO review is the boundary review: the item
// waits as review_pending while a part's review has not settled, and an
// approval passes only when every part's review approved too; else the
// developer confirms part_review_unapproved. The details then list the
// part reviews and say the review is the boundary review, a round starts
// with the boundary_review stage's model (boundaryConfig), and the note
// says when that model was skipped.
func EvaluateReview(in ReviewInput) (domain.LadoVerifyItem, ReviewAction, error) {
	if !in.Required {
		item, err := domain.NewLadoVerifyItem(domain.LadoVerifyReview, domain.LadoVerifyInfo, domain.LadoCodeNotRequired, nil)
		return item, ReviewAction{}, err
	}
	if in.PRURL == "" || in.HeadSHA == "" {
		return domain.LadoVerifyItem{}, ReviewAction{}, errors.New("evaluate the review: no PR head")
	}
	harness, note := planReviewer(in.Reviewer)
	details := domain.LadoReviewDetails{Rounds: reviewRoundsUsed(in.Rounds, in.Runs, in.HeadSHA, in.Start), Harness: string(harness), Note: note}
	parts := len(in.Parts) > 0
	var config domain.AgentConfig
	partsSettled, partsApproved := true, true
	if parts {
		details.Parts, details.Boundary = partReviewSummaries(in.Parts), true
		var skipped bool
		if config, skipped = boundaryConfig(harness, in.Boundary); skipped {
			details.Note = joinNote(details.Note, boundaryModelSkipped)
		}
		partsSettled, partsApproved = partReviewsSettled(in.Parts)
	}
	answer := func(outcome domain.LadoVerifyOutcome, code string, action ReviewAction) (domain.LadoVerifyItem, ReviewAction, error) {
		item, err := domain.NewLadoVerifyItem(domain.LadoVerifyReview, outcome, code, details)
		if err != nil {
			return domain.LadoVerifyItem{}, ReviewAction{}, err
		}
		return item, action, nil
	}

	if !partsSettled {
		// The integration starts once every part merged, and a part merges
		// once its review settled; a part review that has not settled is
		// one a later attempt still runs.
		return answer(domain.LadoVerifyWait, domain.LadoCodeReviewPending, ReviewAction{})
	}

	var decided *domain.ReviewRun
	var running []domain.ReviewRun
	for i, run := range in.Runs {
		if run.PRURL != in.PRURL || run.TargetSHA != in.HeadSHA {
			continue
		}
		switch {
		case run.Verdict == domain.VerdictApproved || run.Verdict == domain.VerdictChangesRequested:
			if decided == nil || newerVerdict(run, *decided) {
				decided = &in.Runs[i]
			}
		case run.Status.IsActive():
			// AO's review runs are a state machine now: queued, launching,
			// running and cancelling all hold the PR head's review lock.
			running = append(running, run)
		}
	}
	if decided != nil {
		details.RunID, details.Verdict, details.Harness = decided.ID, string(decided.Verdict), string(decided.Harness)
		if decided.Verdict == domain.VerdictApproved {
			if !partsApproved {
				return answer(domain.LadoVerifyConfirm, domain.LadoCodePartReviewUnapproved, ReviewAction{})
			}
			return answer(domain.LadoVerifyPass, "", ReviewAction{})
		}
		return answer(domain.LadoVerifyFail, domain.LadoCodeChangesRequested, ReviewAction{})
	}
	// Only a record that waits says a run goes on alongside the checks: a
	// record that passes, fails or asks for confirmation, and every record
	// after the checks, keeps the hash it had before #107.
	details.Running = len(running) > 0 && in.Start.OrDefault() == domain.LadoReviewStartWithChecks
	switch {
	case !in.Ready:
		return answer(domain.LadoVerifyWait, domain.LadoCodeReviewPending, ReviewAction{})
	case len(running) > 0:
		return answer(domain.LadoVerifyWait, domain.LadoCodeReviewPending, ReviewAction{CancelRunID: stalledRound(in.Rounds, running, in.Now)})
	case details.Rounds < domain.LadoReviewRoundCap && reviewRoundsStarted(in.Rounds) < domain.LadoReviewRoundLimit:
		return answer(domain.LadoVerifyWait, domain.LadoCodeReviewPending, ReviewAction{Trigger: true, Harness: harness, Config: config})
	default:
		return answer(domain.LadoVerifyConfirm, domain.LadoCodeReviewInconclusive, ReviewAction{})
	}
}

// planReviewer maps the plan's reviewer to AO's reviewer of that id,
// compared without case. Without a reviewer AO chooses; for one AO does not
// know it chooses too, and the note says so.
func planReviewer(reviewer string) (domain.ReviewerHarness, string) {
	reviewer = strings.Join(strings.Fields(reviewer), " ")
	if reviewer == "" {
		return "", ""
	}
	if harness := domain.ReviewerHarness(strings.ToLower(reviewer)); harness.IsKnown() {
		return harness, ""
	}
	return "", "unknown reviewer " + reviewer + "; AO chose"
}

// reviewRoundsStarted counts the rounds LADO started, counted or not.
func reviewRoundsStarted(rounds []domain.LadoExecutionReview) int {
	seen := map[int]bool{}
	for _, round := range rounds {
		seen[round.Round] = true
	}
	return len(seen)
}

// reviewRoundsUsed counts the rounds that count toward LadoReviewRoundCap.
// After the checks every round LADO started counts. With the checks (#107)
// the review starts on heads the CI may fail, so only the rounds the review
// made the head change count, or that may have: a round counts unless each
// of its runs, on another head than head, either approved it or ended
// superseded or still goes on without a verdict (a new head's trigger
// supersedes it). So a round counts when a run of it requested changes,
// reviewed head, was cancelled by LADO as stalled, failed or was cancelled
// without a verdict, or is not among runs.
func reviewRoundsUsed(rounds []domain.LadoExecutionReview, runs []domain.ReviewRun, head string, start domain.LadoReviewStart) int {
	if start.OrDefault() == domain.LadoReviewStartAfterChecks {
		return reviewRoundsStarted(rounds)
	}
	byID := make(map[string]domain.ReviewRun, len(runs))
	for _, run := range runs {
		byID[run.ID] = run
	}
	counted := map[int]bool{}
	for _, round := range rounds {
		if reviewRoundCounts(round, byID, head) {
			counted[round.Round] = true
		}
	}
	return len(counted)
}

// reviewRoundCounts reports whether one run of a round counts toward the
// cap with the checks (reviewRoundsUsed).
func reviewRoundCounts(round domain.LadoExecutionReview, runs map[string]domain.ReviewRun, head string) bool {
	run, ok := runs[round.ReviewRunID]
	switch {
	case !ok, round.HeadSHA == head, run.TargetSHA == head, !round.CancelledAt.IsZero():
		return true
	case run.Verdict == domain.VerdictApproved:
		return false
	case run.Verdict == domain.VerdictChangesRequested:
		return true
	case run.Status == domain.ReviewRunSuperseded, run.Status.IsActive():
		return false
	default:
		return true
	}
}

// newerVerdict reports whether run's verdict is newer than than's. Of two
// verdicts given at the same time, a request for changes wins.
func newerVerdict(run, than domain.ReviewRun) bool {
	if !run.CreatedAt.Equal(than.CreatedAt) {
		return run.CreatedAt.After(than.CreatedAt)
	}
	return run.Verdict == domain.VerdictChangesRequested && than.Verdict != domain.VerdictChangesRequested
}

// stalledRound returns the oldest running run that is a LADO round not yet
// cancelled and has run longer than LadoReviewStallAfter, empty when none
// has.
func stalledRound(rounds []domain.LadoExecutionReview, running []domain.ReviewRun, now time.Time) string {
	var oldest *domain.ReviewRun
	for i, run := range running {
		if run.Status == domain.ReviewRunCancelling {
			// A stop was asked for already; asking again does nothing.
			continue
		}
		ours := false
		for _, round := range rounds {
			if round.ReviewRunID == run.ID && round.CancelledAt.IsZero() {
				ours = true
			}
		}
		if ours && now.Sub(run.CreatedAt) > domain.LadoReviewStallAfter && (oldest == nil || run.CreatedAt.Before(oldest.CreatedAt)) {
			oldest = &running[i]
		}
	}
	if oldest == nil {
		return ""
	}
	return oldest.ID
}
