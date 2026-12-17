package ladoverify

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

const reviewTestPR = "https://github.com/acme/demo/pull/7"

// reviewRunOn is a review run on a head of the test PR, by AO's Claude Code
// reviewer.
func reviewRunOn(id, head string, status domain.ReviewRunStatus, verdict domain.ReviewVerdict, created time.Time, source domain.ReviewTriggerSource) domain.ReviewRun {
	return domain.ReviewRun{ID: id, ReviewID: "review-1", SessionID: "lado-1", Harness: domain.ReviewerClaudeCode, TriggerSource: source, PRURL: reviewTestPR, TargetSHA: head, Status: status, Verdict: verdict, CreatedAt: created}
}

// ladoRoundFor is the review round LADO recorded for a run it started.
func ladoRoundFor(runID, head string, round int, created time.Time) domain.LadoExecutionReview {
	return domain.LadoExecutionReview{ReviewRunID: runID, ExecutionSessionID: "lado-1", HeadSHA: head, Round: round, CreatedAt: created}
}

func reviewDetailsOf(t *testing.T, item domain.LadoVerifyItem) domain.LadoReviewDetails {
	t.Helper()
	var details domain.LadoReviewDetails
	if err := json.Unmarshal(item.Details, &details); err != nil {
		t.Fatalf("review details %s: %v", item.Details, err)
	}
	return details
}

func TestReviewPolicyRounds(t *testing.T) {
	head, oldHead := strings.Repeat("a", 40), strings.Repeat("b", 40)
	now := t0.Add(3 * time.Hour)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	manual, auto := domain.ReviewTriggerManual, domain.ReviewTriggerAuto
	// Two rounds on the old head, both asking for changes.
	twoOldRounds := []domain.LadoExecutionReview{ladoRoundFor("rv1", oldHead, 1, ago(150*time.Minute)), ladoRoundFor("rv2", oldHead, 2, ago(100*time.Minute))}
	twoOldRuns := []domain.ReviewRun{
		reviewRunOn("rv1", oldHead, domain.ReviewRunCompleted, domain.VerdictChangesRequested, ago(150*time.Minute), manual),
		reviewRunOn("rv2", oldHead, domain.ReviewRunCompleted, domain.VerdictChangesRequested, ago(100*time.Minute), manual),
	}
	cancelled := ladoRoundFor("rv3", head, 3, ago(2*time.Hour))
	cancelled.CancelledAt = ago(time.Hour)

	cases := []struct {
		name    string
		edit    func(in *ReviewInput)
		outcome domain.LadoVerifyOutcome
		code    string
		action  ReviewAction
		details domain.LadoReviewDetails
	}{
		{
			name:    "not required",
			edit:    func(in *ReviewInput) { in.Required, in.Runs = false, twoOldRuns },
			outcome: domain.LadoVerifyInfo, code: domain.LadoCodeNotRequired,
		},
		{
			name:    "the other items are not ready",
			edit:    func(in *ReviewInput) { in.Ready = false },
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			details: domain.LadoReviewDetails{Harness: "codex"},
		},
		{
			name:    "ready without a run starts the first round",
			edit:    func(*ReviewInput) {},
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			action:  ReviewAction{Trigger: true, Harness: domain.ReviewerCodex},
			details: domain.LadoReviewDetails{Harness: "codex"},
		},
		{
			name: "an approval on the head passes, whoever asked and however ready",
			edit: func(in *ReviewInput) {
				in.Ready = false
				in.Runs = []domain.ReviewRun{reviewRunOn("auto1", head, domain.ReviewRunCompleted, domain.VerdictApproved, ago(time.Hour), auto)}
			},
			outcome: domain.LadoVerifyPass,
			details: domain.LadoReviewDetails{RunID: "auto1", Verdict: "approved", Harness: "claude-code"},
		},
		{
			name: "a request for changes on the head fails",
			edit: func(in *ReviewInput) {
				in.Rounds = []domain.LadoExecutionReview{ladoRoundFor("rv1", head, 1, ago(time.Hour))}
				in.Runs = []domain.ReviewRun{reviewRunOn("rv1", head, domain.ReviewRunCompleted, domain.VerdictChangesRequested, ago(time.Hour), manual)}
			},
			outcome: domain.LadoVerifyFail, code: domain.LadoCodeChangesRequested,
			details: domain.LadoReviewDetails{Rounds: 1, RunID: "rv1", Verdict: "changes_requested", Harness: "claude-code"},
		},
		{
			name: "the newest verdict on the head decides",
			edit: func(in *ReviewInput) {
				in.Runs = []domain.ReviewRun{
					reviewRunOn("new", head, domain.ReviewRunCompleted, domain.VerdictApproved, ago(time.Hour), manual),
					reviewRunOn("old", head, domain.ReviewRunCompleted, domain.VerdictChangesRequested, ago(2*time.Hour), manual),
				}
			},
			outcome: domain.LadoVerifyPass,
			details: domain.LadoReviewDetails{RunID: "new", Verdict: "approved", Harness: "claude-code"},
		},
		{
			name: "of two verdicts at once, the request for changes wins",
			edit: func(in *ReviewInput) {
				in.Runs = []domain.ReviewRun{
					reviewRunOn("yes", head, domain.ReviewRunCompleted, domain.VerdictApproved, ago(time.Hour), manual),
					reviewRunOn("no", head, domain.ReviewRunCompleted, domain.VerdictChangesRequested, ago(time.Hour), manual),
				}
			},
			outcome: domain.LadoVerifyFail, code: domain.LadoCodeChangesRequested,
			details: domain.LadoReviewDetails{RunID: "no", Verdict: "changes_requested", Harness: "claude-code"},
		},
		{
			name: "a failed run lets the next round start",
			edit: func(in *ReviewInput) {
				in.Rounds = []domain.LadoExecutionReview{ladoRoundFor("rv1", head, 1, ago(time.Hour))}
				in.Runs = []domain.ReviewRun{reviewRunOn("rv1", head, domain.ReviewRunFailed, domain.VerdictNone, ago(time.Hour), manual)}
			},
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			action:  ReviewAction{Trigger: true, Harness: domain.ReviewerCodex},
			details: domain.LadoReviewDetails{Rounds: 1, Harness: "codex"},
		},
		{
			name: "a cancelled run lets the next round start",
			edit: func(in *ReviewInput) {
				in.Rounds, in.Runs = twoOldRounds, slices.Concat([]domain.ReviewRun{reviewRunOn("m1", head, domain.ReviewRunCancelled, domain.VerdictNone, ago(time.Hour), manual)}, twoOldRuns)
			},
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			action:  ReviewAction{Trigger: true, Harness: domain.ReviewerCodex},
			details: domain.LadoReviewDetails{Rounds: 2, Harness: "codex"},
		},
		{
			name: "three rounds without an approval on the head are inconclusive",
			edit: func(in *ReviewInput) {
				in.Rounds = slices.Concat(twoOldRounds, []domain.LadoExecutionReview{ladoRoundFor("rv3", head, 3, ago(time.Hour))})
				in.Runs = slices.Concat([]domain.ReviewRun{reviewRunOn("rv3", head, domain.ReviewRunFailed, domain.VerdictNone, ago(time.Hour), manual)}, twoOldRuns)
			},
			outcome: domain.LadoVerifyConfirm, code: domain.LadoCodeReviewInconclusive,
			details: domain.LadoReviewDetails{Rounds: 3, Harness: "codex"},
		},
		{
			name: "a new head after the last round is inconclusive",
			edit: func(in *ReviewInput) {
				in.Rounds = slices.Concat(twoOldRounds, []domain.LadoExecutionReview{ladoRoundFor("rv3", oldHead, 3, ago(80*time.Minute))})
				in.Runs = slices.Concat(twoOldRuns, []domain.ReviewRun{reviewRunOn("rv3", oldHead, domain.ReviewRunCompleted, domain.VerdictChangesRequested, ago(80*time.Minute), manual)})
			},
			outcome: domain.LadoVerifyConfirm, code: domain.LadoCodeReviewInconclusive,
			details: domain.LadoReviewDetails{Rounds: 3, Harness: "codex"},
		},
		{
			name: "a LADO run going for over 30 minutes is cancelled",
			edit: func(in *ReviewInput) {
				in.Rounds = slices.Concat(twoOldRounds, []domain.LadoExecutionReview{ladoRoundFor("rv3", head, 3, ago(31*time.Minute))})
				in.Runs = slices.Concat([]domain.ReviewRun{reviewRunOn("rv3", head, domain.ReviewRunRunning, domain.VerdictNone, ago(31*time.Minute), manual)}, twoOldRuns)
			},
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			action:  ReviewAction{CancelRunID: "rv3"},
			details: domain.LadoReviewDetails{Rounds: 3, Harness: "codex"},
		},
		{
			name: "a LADO run going for 30 minutes goes on",
			edit: func(in *ReviewInput) {
				in.Rounds = []domain.LadoExecutionReview{ladoRoundFor("rv1", head, 1, ago(30*time.Minute))}
				in.Runs = []domain.ReviewRun{reviewRunOn("rv1", head, domain.ReviewRunRunning, domain.VerdictNone, ago(30*time.Minute), manual)}
			},
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			details: domain.LadoReviewDetails{Rounds: 1, Harness: "codex"},
		},
		{
			name: "a LADO round AO has queued or is launching is waited for, not started again",
			edit: func(in *ReviewInput) {
				in.Rounds = []domain.LadoExecutionReview{ladoRoundFor("rv1", head, 1, ago(time.Minute))}
				in.Runs = []domain.ReviewRun{
					reviewRunOn("rv1", head, domain.ReviewRunQueued, domain.VerdictNone, ago(time.Minute), manual),
					reviewRunOn("rv0", head, domain.ReviewRunLaunching, domain.VerdictNone, ago(time.Minute), manual),
				}
			},
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			details: domain.LadoReviewDetails{Rounds: 1, Harness: "codex"},
		},
		{
			name: "a stalled LADO round already being cancelled is not cancelled again",
			edit: func(in *ReviewInput) {
				in.Rounds = []domain.LadoExecutionReview{ladoRoundFor("rv1", head, 1, ago(2*time.Hour))}
				in.Runs = []domain.ReviewRun{reviewRunOn("rv1", head, domain.ReviewRunCancelling, domain.VerdictNone, ago(2*time.Hour), manual)}
			},
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			details: domain.LadoReviewDetails{Rounds: 1, Harness: "codex"},
		},
		{
			name: "a run LADO did not start is waited for, not cancelled",
			edit: func(in *ReviewInput) {
				in.Runs = []domain.ReviewRun{reviewRunOn("m1", head, domain.ReviewRunRunning, domain.VerdictNone, ago(2*time.Hour), manual)}
			},
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			details: domain.LadoReviewDetails{Harness: "codex"},
		},
		{
			name: "a round LADO cancelled already is not cancelled again",
			edit: func(in *ReviewInput) {
				in.Rounds = slices.Concat(twoOldRounds, []domain.LadoExecutionReview{cancelled})
				in.Runs = slices.Concat([]domain.ReviewRun{reviewRunOn("rv3", head, domain.ReviewRunRunning, domain.VerdictNone, ago(2*time.Hour), manual)}, twoOldRuns)
			},
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			details: domain.LadoReviewDetails{Rounds: 3, Harness: "codex"},
		},
		{
			name: "a verdict on another head says nothing",
			edit: func(in *ReviewInput) {
				in.Rounds = []domain.LadoExecutionReview{ladoRoundFor("rv1", oldHead, 1, ago(time.Hour))}
				in.Runs = []domain.ReviewRun{reviewRunOn("rv1", oldHead, domain.ReviewRunCompleted, domain.VerdictApproved, ago(time.Hour), manual)}
			},
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			action:  ReviewAction{Trigger: true, Harness: domain.ReviewerCodex},
			details: domain.LadoReviewDetails{Rounds: 1, Harness: "codex"},
		},
		{
			name: "a verdict on another PR says nothing",
			edit: func(in *ReviewInput) {
				other := reviewRunOn("x1", head, domain.ReviewRunCompleted, domain.VerdictApproved, ago(time.Hour), manual)
				other.PRURL = "https://github.com/acme/demo/pull/8"
				in.Runs = []domain.ReviewRun{other}
			},
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			action:  ReviewAction{Trigger: true, Harness: domain.ReviewerCodex},
			details: domain.LadoReviewDetails{Harness: "codex"},
		},
		{
			name:    "an unknown reviewer leaves the choice to AO",
			edit:    func(in *ReviewInput) { in.Reviewer = "gpt  reviewer" },
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			action:  ReviewAction{Trigger: true},
			details: domain.LadoReviewDetails{Note: "unknown reviewer gpt reviewer; AO chose"},
		},
		{
			name:    "a reviewer is matched without case",
			edit:    func(in *ReviewInput) { in.Reviewer = "Claude-Code" },
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			action:  ReviewAction{Trigger: true, Harness: domain.ReviewerClaudeCode},
			details: domain.LadoReviewDetails{Harness: "claude-code"},
		},
		{
			name:    "without a reviewer AO chooses",
			edit:    func(in *ReviewInput) { in.Reviewer = "" },
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			action: ReviewAction{Trigger: true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// #107: these are the rounds after the checks, as before.
			in := ReviewInput{Required: true, Reviewer: "codex", PRURL: reviewTestPR, HeadSHA: head, Ready: true, Start: domain.LadoReviewStartAfterChecks, Now: now}
			tc.edit(&in)
			item, action, err := EvaluateReview(in)
			if err != nil {
				t.Fatal(err)
			}
			expectItemOutcome(t, item, domain.LadoVerifyReview, tc.outcome, tc.code)
			if action != tc.action {
				t.Fatalf("action = %+v, want %+v", action, tc.action)
			}
			if tc.outcome == domain.LadoVerifyInfo {
				if string(item.Details) != "{}" {
					t.Fatalf("details = %s, want {}", item.Details)
				}
				return
			}
			if details := reviewDetailsOf(t, item); !reflect.DeepEqual(details, tc.details) {
				t.Fatalf("details = %+v, want %+v", details, tc.details)
			}
		})
	}

	// A required review needs the PR's head.
	if _, _, err := EvaluateReview(ReviewInput{Required: true, PRURL: reviewTestPR, Now: now}); err == nil {
		t.Fatal("EvaluateReview took a required review without a head")
	}
}

func TestReviewReadyWaitsForTheOtherItems(t *testing.T) {
	item := func(kind domain.LadoVerifyKind, outcome domain.LadoVerifyOutcome, code string) domain.LadoVerifyItem {
		t.Helper()
		i, err := domain.NewLadoVerifyItem(kind, outcome, code, nil)
		if err != nil {
			t.Fatal(err)
		}
		return i
	}
	ready := []domain.LadoVerifyItem{
		item(domain.LadoVerifyRequiredChecks, domain.LadoVerifyPass, domain.LadoCodeNoneReported),
		item(domain.LadoVerifyCommands, domain.LadoVerifyConfirm, domain.LadoCodeNoTests),
		item(domain.LadoVerifyCommitMessages, domain.LadoVerifyInfo, domain.LadoCodeNotRequired),
		item(domain.LadoVerifyPaths, domain.LadoVerifyConfirm, domain.LadoCodeOutsidePlan),
		// Items the review does not wait for.
		item(domain.LadoVerifyBaseBranch, domain.LadoVerifyConfirm, domain.LadoCodeBaseMoved),
		item(domain.LadoVerifyReview, domain.LadoVerifyWait, domain.LadoCodeReviewPending),
	}
	for _, start := range []domain.LadoReviewStart{"", domain.LadoReviewStartWithChecks, domain.LadoReviewStartAfterChecks} {
		if !ReviewReady(ready, start) {
			t.Fatalf("ReviewReady(%q) = false, want true", start)
		}
	}
	for _, blocking := range []domain.LadoVerifyItem{
		item(domain.LadoVerifyRequiredChecks, domain.LadoVerifyWait, domain.LadoCodeChecksPending),
		item(domain.LadoVerifyCommands, domain.LadoVerifyFail, domain.LadoCodeCommandsFailed),
		item(domain.LadoVerifyCommitMessages, domain.LadoVerifyFail, domain.LadoCodeCommitMessagesFailed),
		item(domain.LadoVerifyPaths, domain.LadoVerifyFail, domain.LadoCodeProtectedPath),
	} {
		if ReviewReady(append([]domain.LadoVerifyItem{blocking}, ready...), domain.LadoReviewStartAfterChecks) {
			t.Fatalf("ReviewReady after the checks = true with %s %s", blocking.Kind, blocking.Outcome)
		}
	}
	// #107: with the checks (the default) the review waits only for the
	// commit messages and the paths.
	for _, tc := range []struct {
		blocking domain.LadoVerifyItem
		ready    bool
	}{
		{item(domain.LadoVerifyRequiredChecks, domain.LadoVerifyWait, domain.LadoCodeChecksPending), true},
		{item(domain.LadoVerifyRequiredChecks, domain.LadoVerifyFail, domain.LadoCodeChecksFailed), true},
		{item(domain.LadoVerifyCommands, domain.LadoVerifyWait, domain.LadoCodeCommandsRunning), true},
		{item(domain.LadoVerifyCommands, domain.LadoVerifyFail, domain.LadoCodeCommandsFailed), true},
		{item(domain.LadoVerifyCommitMessages, domain.LadoVerifyFail, domain.LadoCodeCommitMessagesFailed), false},
		{item(domain.LadoVerifyCommitMessages, domain.LadoVerifyWait, domain.LadoCodeChecksPending), false},
		{item(domain.LadoVerifyPaths, domain.LadoVerifyFail, domain.LadoCodeProtectedPath), false},
		{item(domain.LadoVerifyPaths, domain.LadoVerifyWait, domain.LadoCodeChecksPending), false},
	} {
		for _, start := range []domain.LadoReviewStart{"", domain.LadoReviewStartWithChecks} {
			if got := ReviewReady(append([]domain.LadoVerifyItem{tc.blocking}, ready...), start); got != tc.ready {
				t.Errorf("ReviewReady(%q) with %s %s = %v, want %v", start, tc.blocking.Kind, tc.blocking.Outcome, got, tc.ready)
			}
		}
	}
}

// #107: with the checks the review starts while the CI and the check
// commands go on, a failing check does not stop it, and only the rounds the
// review made the head change count toward LadoReviewRoundCap, below
// LadoReviewRoundLimit rounds in all.
func TestReviewPolicyWithTheChecks(t *testing.T) {
	head := strings.Repeat("a", 40)
	old := func(n int) string { return strings.Repeat(string(rune('b'+n)), 40) }
	now := t0.Add(5 * time.Hour)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	manual := domain.ReviewTriggerManual
	item := func(kind domain.LadoVerifyKind, outcome domain.LadoVerifyOutcome, code string) domain.LadoVerifyItem {
		t.Helper()
		i, err := domain.NewLadoVerifyItem(kind, outcome, code, nil)
		if err != nil {
			t.Fatal(err)
		}
		return i
	}
	checksGoOn := []domain.LadoVerifyItem{
		item(domain.LadoVerifyRequiredChecks, domain.LadoVerifyWait, domain.LadoCodeChecksPending),
		item(domain.LadoVerifyCommands, domain.LadoVerifyWait, domain.LadoCodeCommandsRunning),
		item(domain.LadoVerifyCommitMessages, domain.LadoVerifyPass, ""),
		item(domain.LadoVerifyPaths, domain.LadoVerifyPass, ""),
	}
	with := func(items []domain.LadoVerifyItem, replaced ...domain.LadoVerifyItem) []domain.LadoVerifyItem {
		out := slices.Clone(items)
		for _, r := range replaced {
			for i := range out {
				if out[i].Kind == r.Kind {
					out[i] = r
				}
			}
		}
		return out
	}
	// oldRounds are n rounds on n older heads, each run ending as status
	// with verdict.
	oldRounds := func(n int, status domain.ReviewRunStatus, verdict domain.ReviewVerdict) ([]domain.LadoExecutionReview, []domain.ReviewRun) {
		var rounds []domain.LadoExecutionReview
		var runs []domain.ReviewRun
		for i := range n {
			id := "rv" + string(rune('1'+i))
			if i >= 9 {
				id = "rv1" + string(rune('0'+i-9))
			}
			created := ago(time.Duration(n-i) * time.Minute)
			rounds = append(rounds, ladoRoundFor(id, old(i%20), i+1, created))
			runs = append(runs, reviewRunOn(id, old(i%20), status, verdict, created, manual))
		}
		return rounds, runs
	}
	approved3, approvedRuns3 := oldRounds(3, domain.ReviewRunCompleted, domain.VerdictApproved)
	superseded3, supersededRuns3 := oldRounds(3, domain.ReviewRunSuperseded, domain.VerdictNone)
	changes3, changesRuns3 := oldRounds(3, domain.ReviewRunCompleted, domain.VerdictChangesRequested)
	approved10, approvedRuns10 := oldRounds(10, domain.ReviewRunCompleted, domain.VerdictApproved)
	approved9, approvedRuns9 := oldRounds(9, domain.ReviewRunCompleted, domain.VerdictApproved)
	trigger := ReviewAction{Trigger: true, Harness: domain.ReviewerCodex}

	cases := []struct {
		name    string
		start   domain.LadoReviewStart
		items   []domain.LadoVerifyItem
		rounds  []domain.LadoExecutionReview
		runs    []domain.ReviewRun
		outcome domain.LadoVerifyOutcome
		code    string
		action  ReviewAction
		details domain.LadoReviewDetails
	}{
		{
			name:  "a project without the setting starts while the CI and the commands go on",
			items: checksGoOn, outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			action: trigger, details: domain.LadoReviewDetails{Harness: "codex"},
		},
		{
			name: "with the checks it starts on a head whose CI fails", start: domain.LadoReviewStartWithChecks,
			items:   with(checksGoOn, item(domain.LadoVerifyRequiredChecks, domain.LadoVerifyFail, domain.LadoCodeChecksFailed)),
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			action: trigger, details: domain.LadoReviewDetails{Harness: "codex"},
		},
		{
			name: "after the checks it waits for them", start: domain.LadoReviewStartAfterChecks,
			items: checksGoOn, outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			details: domain.LadoReviewDetails{Harness: "codex"},
		},
		{
			name:    "failing commit messages hold it",
			items:   with(checksGoOn, item(domain.LadoVerifyCommitMessages, domain.LadoVerifyFail, domain.LadoCodeCommitMessagesFailed)),
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			details: domain.LadoReviewDetails{Harness: "codex"},
		},
		{
			name:    "failing paths hold it",
			items:   with(checksGoOn, item(domain.LadoVerifyPaths, domain.LadoVerifyFail, domain.LadoCodeProtectedPath)),
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			details: domain.LadoReviewDetails{Harness: "codex"},
		},
		{
			name:    "waiting paths hold it",
			items:   with(checksGoOn, item(domain.LadoVerifyPaths, domain.LadoVerifyWait, domain.LadoCodeChecksPending)),
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			details: domain.LadoReviewDetails{Harness: "codex"},
		},
		{
			name:    "a run on the head goes on, and a failing CI does not cancel it",
			items:   with(checksGoOn, item(domain.LadoVerifyRequiredChecks, domain.LadoVerifyFail, domain.LadoCodeChecksFailed)),
			rounds:  []domain.LadoExecutionReview{ladoRoundFor("rv1", head, 1, ago(10*time.Minute))},
			runs:    []domain.ReviewRun{reviewRunOn("rv1", head, domain.ReviewRunRunning, domain.VerdictNone, ago(10*time.Minute), manual)},
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			details: domain.LadoReviewDetails{Rounds: 1, Harness: "codex", Running: true},
		},
		{
			name: "after the checks a run on the head is not marked running", start: domain.LadoReviewStartAfterChecks,
			items:   with(checksGoOn, item(domain.LadoVerifyRequiredChecks, domain.LadoVerifyPass, "")),
			rounds:  []domain.LadoExecutionReview{ladoRoundFor("rv1", head, 1, ago(10*time.Minute))},
			runs:    []domain.ReviewRun{reviewRunOn("rv1", head, domain.ReviewRunRunning, domain.VerdictNone, ago(10*time.Minute), manual)},
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			details: domain.LadoReviewDetails{Rounds: 1, Harness: "codex"},
		},
		{
			name:    "an approval on the head passes while the CI goes on, without running",
			items:   checksGoOn,
			rounds:  []domain.LadoExecutionReview{ladoRoundFor("rv1", head, 1, ago(10*time.Minute))},
			runs:    []domain.ReviewRun{reviewRunOn("rv1", head, domain.ReviewRunCompleted, domain.VerdictApproved, ago(10*time.Minute), manual)},
			outcome: domain.LadoVerifyPass,
			details: domain.LadoReviewDetails{Rounds: 1, RunID: "rv1", Verdict: "approved", Harness: "claude-code"},
		},
		{
			name:  "three approvals of heads the CI failed leave room for a fourth head",
			items: checksGoOn, rounds: approved3, runs: approvedRuns3,
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			action: trigger, details: domain.LadoReviewDetails{Harness: "codex"},
		},
		{
			name:  "three rounds superseded by new heads leave room with the checks",
			items: checksGoOn, rounds: superseded3, runs: supersededRuns3,
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			action: trigger, details: domain.LadoReviewDetails{Harness: "codex"},
		},
		{
			name: "three rounds superseded by new heads are inconclusive after the checks", start: domain.LadoReviewStartAfterChecks,
			items:  with(checksGoOn, item(domain.LadoVerifyRequiredChecks, domain.LadoVerifyPass, ""), item(domain.LadoVerifyCommands, domain.LadoVerifyPass, "")),
			rounds: superseded3, runs: supersededRuns3,
			outcome: domain.LadoVerifyConfirm, code: domain.LadoCodeReviewInconclusive,
			details: domain.LadoReviewDetails{Rounds: 3, Harness: "codex"},
		},
		{
			name:  "three requests for changes are inconclusive with the checks too",
			items: checksGoOn, rounds: changes3, runs: changesRuns3,
			outcome: domain.LadoVerifyConfirm, code: domain.LadoCodeReviewInconclusive,
			details: domain.LadoReviewDetails{Rounds: 3, Harness: "codex"},
		},
		{
			name:  "nine rounds started leave room for the tenth",
			items: checksGoOn, rounds: approved9, runs: approvedRuns9,
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			action: trigger, details: domain.LadoReviewDetails{Harness: "codex"},
		},
		{
			name:  "ten rounds started are inconclusive though none counts",
			items: checksGoOn, rounds: approved10, runs: approvedRuns10,
			outcome: domain.LadoVerifyConfirm, code: domain.LadoCodeReviewInconclusive,
			details: domain.LadoReviewDetails{Harness: "codex"},
		},
		{
			name:  "a run of an older head still going does not count",
			items: checksGoOn,
			rounds: []domain.LadoExecutionReview{
				ladoRoundFor("rv1", old(1), 1, ago(50*time.Minute)), ladoRoundFor("rv2", old(2), 2, ago(40*time.Minute)), ladoRoundFor("rv3", old(3), 3, ago(30*time.Minute)),
			},
			runs: []domain.ReviewRun{
				reviewRunOn("rv1", old(1), domain.ReviewRunCompleted, domain.VerdictChangesRequested, ago(50*time.Minute), manual),
				reviewRunOn("rv2", old(2), domain.ReviewRunCompleted, domain.VerdictChangesRequested, ago(40*time.Minute), manual),
				reviewRunOn("rv3", old(3), domain.ReviewRunRunning, domain.VerdictNone, ago(30*time.Minute), manual),
			},
			outcome: domain.LadoVerifyWait, code: domain.LadoCodeReviewPending,
			action: trigger, details: domain.LadoReviewDetails{Rounds: 2, Harness: "codex"},
		},
		{
			name:  "a failed run, a stalled round LADO cancelled and a run AO lost count",
			items: checksGoOn,
			rounds: func() []domain.LadoExecutionReview {
				stalled := ladoRoundFor("rv2", old(2), 2, ago(90*time.Minute))
				stalled.CancelledAt = ago(50 * time.Minute)
				return []domain.LadoExecutionReview{ladoRoundFor("rv1", old(1), 1, ago(2*time.Hour)), stalled, ladoRoundFor("rv3", old(3), 3, ago(40*time.Minute))}
			}(),
			runs: []domain.ReviewRun{
				reviewRunOn("rv1", old(1), domain.ReviewRunFailed, domain.VerdictNone, ago(2*time.Hour), manual),
				reviewRunOn("rv2", old(2), domain.ReviewRunSuperseded, domain.VerdictNone, ago(90*time.Minute), manual),
			},
			outcome: domain.LadoVerifyConfirm, code: domain.LadoCodeReviewInconclusive,
			details: domain.LadoReviewDetails{Rounds: 3, Harness: "codex"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := ReviewInput{
				Required: true, Reviewer: "codex", PRURL: reviewTestPR, HeadSHA: head,
				Ready: ReviewReady(tc.items, tc.start), Start: tc.start,
				Rounds: tc.rounds, Runs: tc.runs, Now: now,
			}
			item, action, err := EvaluateReview(in)
			if err != nil {
				t.Fatal(err)
			}
			expectItemOutcome(t, item, domain.LadoVerifyReview, tc.outcome, tc.code)
			if action != tc.action {
				t.Fatalf("action = %+v, want %+v", action, tc.action)
			}
			if details := reviewDetailsOf(t, item); !reflect.DeepEqual(details, tc.details) {
				t.Fatalf("details = %+v, want %+v", details, tc.details)
			}
			if !tc.details.Running && strings.Contains(string(item.Details), "running") {
				t.Fatalf("details %s name running", item.Details)
			}
		})
	}
}
