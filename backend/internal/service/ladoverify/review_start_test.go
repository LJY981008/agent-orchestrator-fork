package ladoverify

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// #107: with the checks, the default, LADO starts the review while the CI
// goes on and on a head whose CI failed, says in the waiting record that the
// review runs, and cancels nothing when the CI fails.
func TestTickTriggersReviewWithTheChecks(t *testing.T) {
	f := newVerifyFixture(t)
	one := f.addExecution("1", verifyHead1)
	f.reads.updatePlan(one.PlanRevisionID, func(plan *domain.LadoPlan) { plan.ReviewRequired, plan.Reviewer = true, "Codex" })
	f.store.setCommitChecks(one.PR.URL, verifyHead1, domain.PullRequestCheck{Name: "build", CommitHash: verifyHead1, Status: domain.PRCheckInProgress})
	failing := f.addExecution("2", verifyHead3)
	f.reads.updatePlan(failing.PlanRevisionID, func(plan *domain.LadoPlan) { plan.ReviewRequired = true })
	f.store.setCommitChecks(failing.PR.URL, verifyHead3, domain.PullRequestCheck{Name: "build", CommitHash: verifyHead3, Status: domain.PRCheckFailed})

	f.tick()
	want := []verifyTrigger{{worker: one.SessionID, prURL: one.PR.URL, harness: domain.ReviewerCodex}, {worker: failing.SessionID, prURL: failing.PR.URL}}
	if triggers := f.reviews.triggered(); !slices.Equal(triggers, want) {
		t.Fatalf("triggers = %+v, want %+v", triggers, want)
	}
	if outcome, reason := f.record(one.SessionID, verifyHead1).Overall(); outcome != domain.LadoVerifyWait || reason != domain.LadoCodeChecksPending {
		t.Fatalf("record of %s = %s %s, want wait checks_pending", one.SessionID, outcome, reason)
	}

	f.reviews.setRuns(one.SessionID, domain.ReviewRun{ID: "review-run-1", SessionID: one.SessionID, PRURL: one.PR.URL, TargetSHA: verifyHead1, Status: domain.ReviewRunRunning, CreatedAt: f.clock.Now()})
	f.reviews.setRuns(failing.SessionID, domain.ReviewRun{ID: "review-run-2", SessionID: failing.SessionID, PRURL: failing.PR.URL, TargetSHA: verifyHead3, Status: domain.ReviewRunRunning, CreatedAt: f.clock.Now()})
	f.clock.advance(time.Minute)
	f.tick()
	if n, cancels := len(f.reviews.triggered()), f.reviews.cancelled(); n != 2 || len(cancels) != 0 {
		t.Fatalf("while the reviews run: %d triggers and cancels %v, want 2 and none", n, cancels)
	}
	record := f.record(one.SessionID, verifyHead1)
	if details := reviewDetailsOf(t, verifyItemOf(t, record, domain.LadoVerifyReview)); !details.Running || details.Rounds != 1 {
		t.Fatalf("review details = %+v, want round 1 running", details)
	}
	if outcome, reason := record.Overall(); outcome != domain.LadoVerifyWait || reason != domain.LadoCodeChecksPending {
		t.Fatalf("record while the review runs = %s %s, want wait checks_pending", outcome, reason)
	}
	if outcome, reason := f.record(failing.SessionID, verifyHead3).Overall(); outcome != domain.LadoVerifyFail || reason != domain.LadoCodeChecksFailed {
		t.Fatalf("record of %s = %s %s, want fail checks_failed", failing.SessionID, outcome, reason)
	}
	if details := reviewDetailsOf(t, verifyItemOf(t, f.record(failing.SessionID, verifyHead3), domain.LadoVerifyReview)); !details.Running {
		t.Fatalf("review details of the failing head = %+v, want running", details)
	}
}

// #107: an approval that comes before the CI passes counts once the CI
// passes on the same head, and the timing records the review start.
func TestTickVerifiesAReviewApprovedBeforeTheChecks(t *testing.T) {
	f := newVerifyFixture(t)
	f.store.setChecks([]domain.LadoCheckCommand{{Name: "unit", Command: "go test ./..."}}, 7)
	one := f.addExecution("1", verifyHead1)
	f.reads.updatePlan(one.PlanRevisionID, func(plan *domain.LadoPlan) { plan.ReviewRequired = true })
	f.store.setCommitChecks(one.PR.URL, verifyHead1, domain.PullRequestCheck{Name: "build", CommitHash: verifyHead1, Status: domain.PRCheckInProgress})

	f.tick() // unit runs and the CI goes on: the review starts
	if n := len(f.reviews.triggered()); n != 1 {
		t.Fatalf("triggers while unit runs = %d, want 1", n)
	}
	if item := verifyItemOf(t, f.record(one.SessionID, verifyHead1), domain.LadoVerifyCommands); item.Code != domain.LadoCodeCommandsRunning {
		t.Fatalf("commands item = %s %s, want commands_running", item.Outcome, item.Code)
	}
	f.finish(CommandResult{Status: domain.LadoCheckRunPassed, ExitCode: verifyExit(0), Output: []byte("ok")})
	f.reviews.setRuns(one.SessionID, domain.ReviewRun{ID: "review-run-1", SessionID: one.SessionID, PRURL: one.PR.URL, TargetSHA: verifyHead1, Status: domain.ReviewRunCompleted, Verdict: domain.VerdictApproved, CreatedAt: f.clock.Now()})
	f.clock.advance(time.Minute)
	f.tick()
	record := f.record(one.SessionID, verifyHead1)
	if outcome, reason := record.Overall(); outcome != domain.LadoVerifyWait || reason != domain.LadoCodeChecksPending {
		t.Fatalf("record with the review approved = %s %s, want wait checks_pending", outcome, reason)
	}
	if item := verifyItemOf(t, record, domain.LadoVerifyReview); item.Outcome != domain.LadoVerifyPass {
		t.Fatalf("review item = %s %s, want pass", item.Outcome, item.Code)
	}
	if _, verified, _, _ := f.store.timingsOf(one.SessionID); !verified.IsZero() {
		t.Fatalf("the head verified at %s before its CI passed", verified)
	}

	f.store.setCommitChecks(one.PR.URL, verifyHead1, domain.PullRequestCheck{Name: "build", CommitHash: verifyHead1, Status: domain.PRCheckPassed})
	f.clock.advance(time.Minute)
	f.tick()
	record = f.record(one.SessionID, verifyHead1)
	if outcome, reason := record.Overall(); outcome != domain.LadoVerifyPass {
		t.Fatalf("record once the CI passed = %s %s, want pass", outcome, reason)
	}
	if details := reviewDetailsOf(t, verifyItemOf(t, record, domain.LadoVerifyReview)); details.Running || details.RunID != "review-run-1" {
		t.Fatalf("review details = %+v, want review-run-1 and not running", details)
	}
	// The passing record keeps the shape it had before #107.
	if raw := string(verifyItemOf(t, record, domain.LadoVerifyReview).Details); strings.Contains(raw, "running") {
		t.Fatalf("passing review details %s name running", raw)
	}
	if _, verified, _, _ := f.store.timingsOf(one.SessionID); !verified.Equal(f.clock.Now()) {
		t.Fatalf("verified at %s, want now", verified)
	}
	if start := f.store.verifiedStartOf(one.SessionID); start != domain.LadoReviewStartWithChecks {
		t.Fatalf("timing review start = %q, want with_checks", start)
	}
	if n := len(f.reviews.triggered()); n != 1 {
		t.Fatalf("triggers = %d, want still 1", n)
	}
}

// #107: an older head's verdict does not decide a new head, which gets its
// own round.
func TestTickReviewsANewHeadAgain(t *testing.T) {
	f := newVerifyFixture(t)
	one := f.addExecution("1", verifyHead1)
	f.reads.updatePlan(one.PlanRevisionID, func(plan *domain.LadoPlan) { plan.ReviewRequired = true })
	f.tick()
	f.reviews.setRuns(one.SessionID, domain.ReviewRun{ID: "review-run-1", SessionID: one.SessionID, PRURL: one.PR.URL, TargetSHA: verifyHead1, Status: domain.ReviewRunCompleted, Verdict: domain.VerdictApproved, CreatedAt: f.clock.Now()})
	f.tick()
	if item := verifyItemOf(t, f.record(one.SessionID, verifyHead1), domain.LadoVerifyReview); item.Outcome != domain.LadoVerifyPass {
		t.Fatalf("review item of the first head = %s, want pass", item.Outcome)
	}

	f.push(one, verifyHead2)
	f.clock.advance(time.Minute)
	f.tick()
	item := verifyItemOf(t, f.record(one.SessionID, verifyHead2), domain.LadoVerifyReview)
	if details := reviewDetailsOf(t, item); item.Outcome != domain.LadoVerifyWait || details.RunID != "" || details.Verdict != "" {
		t.Fatalf("review item of the new head = %s %+v, want wait without the old verdict", item.Outcome, details)
	}
	rounds := f.store.roundsOf(one.SessionID)
	if n := len(f.reviews.triggered()); n != 2 || len(rounds) != 2 || rounds[1].Round != 2 || rounds[1].HeadSHA != verifyHead2 {
		t.Fatalf("%d triggers and rounds %+v, want round 2 on the new head", n, rounds)
	}
}

// #107: with the checks, rounds approved on heads the CI then failed do not
// use up the cap: a fourth head gets round 4.
func TestTickReviewsAFourthHeadAfterApprovedRounds(t *testing.T) {
	f := newVerifyFixture(t)
	one := f.addExecution("1", verifyHead1)
	f.reads.updatePlan(one.PlanRevisionID, func(plan *domain.LadoPlan) { plan.ReviewRequired = true })
	var runs []domain.ReviewRun
	for i, head := range []string{verifyHead1, verifyHead2, verifyHead3, verifyHead4} {
		if i > 0 {
			f.push(one, head)
		}
		f.store.setCommitChecks(one.PR.URL, head, domain.PullRequestCheck{Name: "build", CommitHash: head, Status: domain.PRCheckFailed})
		f.clock.advance(time.Minute)
		f.tick()
		if n := len(f.reviews.triggered()); n != i+1 {
			t.Fatalf("head %d: %d triggers, want %d", i+1, n, i+1)
		}
		rounds := f.store.roundsOf(one.SessionID)
		if len(rounds) != i+1 || rounds[i].Round != i+1 || rounds[i].HeadSHA != head {
			t.Fatalf("head %d: rounds = %+v, want round %d on it", i+1, rounds, i+1)
		}
		runs = append(runs, domain.ReviewRun{ID: rounds[i].ReviewRunID, SessionID: one.SessionID, PRURL: one.PR.URL, TargetSHA: head, Status: domain.ReviewRunCompleted, Verdict: domain.VerdictApproved, CreatedAt: f.clock.Now()})
		f.reviews.setRuns(one.SessionID, runs...)
		f.tick()
		if outcome, reason := f.record(one.SessionID, head).Overall(); outcome != domain.LadoVerifyFail || reason != domain.LadoCodeChecksFailed {
			t.Fatalf("head %d: record = %s %s, want fail checks_failed", i+1, outcome, reason)
		}
	}
}
