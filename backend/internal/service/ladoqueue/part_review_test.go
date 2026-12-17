package ladoqueue

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/store"
)

// newReviewFixture is the parts fixture whose plan requires review, so every
// part with a commit is reviewed before it merges (#106), with a sender that
// records the messages to sessions.
func newReviewFixture(t *testing.T) (*partsFixture, *fakeSender) {
	t.Helper()
	pf := newPartsFixture(t)
	pf.tasks.input.PlanText = strings.Replace(partsPlanText, "required: false", "required: true", 1)
	sender := &fakeSender{}
	pf.svc.deps.Sender = sender
	return pf, sender
}

// reviews are the review rows of part, by round and attempt.
func (pf *partsFixture) reviews(t *testing.T, part string) []domain.LadoPartReview {
	t.Helper()
	rows, err := pf.db.LadoPartReviews(context.Background(), storeEntry)
	if err != nil {
		t.Fatalf("read the part reviews: %v", err)
	}
	return slices.DeleteFunc(rows, func(r domain.LadoPartReview) bool { return r.PartID != part })
}

func (pf *partsFixture) lastReview(t *testing.T, part string) domain.LadoPartReview {
	t.Helper()
	rows := pf.reviews(t, part)
	if len(rows) == 0 {
		t.Fatalf("part %s has no review", part)
	}
	return rows[len(rows)-1]
}

// submit is the reviewer of row submitting verdict.
func (pf *partsFixture) submit(t *testing.T, row domain.LadoPartReview, verdict domain.LadoPartReviewVerdict, findings string) {
	t.Helper()
	if _, err := pf.svc.SubmitPartReview(context.Background(), SubmitPartReviewInput{
		ReviewID: row.ID, SessionID: row.ReviewerSessionID, Verdict: verdict, Findings: findings,
	}); err != nil {
		t.Fatalf("submit %s on %s: %v", verdict, row.ID, err)
	}
}

// setActivity is AO showing the session in state since last.
func (pf *partsFixture) setActivity(t *testing.T, id domain.SessionID, state domain.ActivityState, last time.Time) {
	t.Helper()
	ctx := context.Background()
	rec, ok, err := pf.db.GetSession(ctx, id)
	if err != nil || !ok {
		t.Fatalf("read session %s: %v, %v", id, ok, err)
	}
	rec.Activity = domain.Activity{State: state, LastActivityAt: last}
	if err := pf.db.UpdateSession(ctx, rec); err != nil {
		t.Fatalf("update session %s: %v", id, err)
	}
}

// reviewerSpawns are the spawns of part reviewers.
func reviewerSpawns(cfgs []ports.SpawnConfig) []ports.SpawnConfig {
	return slices.DeleteFunc(slices.Clone(cfgs), func(cfg ports.SpawnConfig) bool {
		return !domain.IsLadoPartReviewerClientRequestID(cfg.ClientRequestID)
	})
}

// auditActions are the actions of the audit events the store holds.
func (pf *partsFixture) auditActions(t *testing.T) []string {
	t.Helper()
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(pf.dir, "ao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open the database: %v", err)
	}
	defer func() { _ = raw.Close() }()
	rows, err := raw.Query(`SELECT action FROM lado_audit_events ORDER BY id`)
	if err != nil {
		t.Fatalf("read the audit events: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var actions []string
	for rows.Next() {
		var action string
		if err := rows.Scan(&action); err != nil {
			t.Fatal(err)
		}
		actions = append(actions, action)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read the audit events: %v", err)
	}
	return actions
}

// doneA commits a change of part a and reports it done at at; it returns the
// part's tip.
func (pf *partsFixture) doneA(t *testing.T, at time.Time) string {
	t.Helper()
	a := pf.parts(t, storeEntry)["a"]
	tip := commitOn(t, pf.repo, a.Branch, map[string]string{"svc/a.go": "package svc\n"})
	pf.setClock(at)
	pf.reportDone(t, a.SessionID, "added the service")
	return tip
}

// A part that reports done stays done, its worker running, while a read-only
// reviewer spawned for it reads its change; another part runs meanwhile. Only
// the reviewer's approval merges it, after which LADO stops the reviewer and
// the part's worker. The verdict is taken once, from the reviewer only.
func TestAPartMergesOnlyOnceItsReviewerApproves(t *testing.T) {
	pf, _ := newReviewFixture(t)
	integration := domain.LadoIntegrationBranch("task-1", storeEntry)
	pf.tick(t, t0)
	aTip := pf.doneA(t, t0.Add(time.Minute))
	pf.tick(t, t0.Add(time.Minute))

	parts := pf.parts(t, storeEntry)
	if parts["a"].State != domain.LadoPartDone || parts["b"].State != domain.LadoPartRunning || pf.branch(t, integration) != pf.main {
		t.Fatalf("parts %+v, integration %s; want a done and unmerged while b runs", parts, pf.branch(t, integration))
	}
	if slices.Contains(pf.sessions.killed(), parts["a"].SessionID) {
		t.Fatal("a's worker was stopped before its review")
	}
	row := pf.lastReview(t, "a")
	if row.State != domain.LadoPartReviewRunning || row.Round != 1 || row.Attempt != 1 || row.PartSessionID != parts["a"].SessionID ||
		!slices.Equal(row.Ranges, []domain.LadoPartReviewRange{{BaseSHA: pf.main, HeadSHA: aTip}}) || row.ReviewerSessionID == "" ||
		row.Harness != domain.HarnessClaudeCode || row.StartedAt.IsZero() || row.PartDoneAt.IsZero() {
		t.Fatalf("review row = %+v", row)
	}
	spawns := reviewerSpawns(pf.sessions.spawned())
	if len(spawns) != 1 {
		t.Fatalf("reviewer spawns = %v", spawnIDs(spawns))
	}
	cfg := spawns[0]
	request := domain.LadoPartReviewerClientRequestID(row.ID)
	if cfg.ClientRequestID != request || cfg.ClientRequestHash != domain.LadoPartReviewerHash(request) || cfg.Kind != domain.KindWorker ||
		cfg.RequestedMode != domain.SessionModeChat || cfg.Branch != "" {
		t.Fatalf("reviewer spawn = %+v", cfg)
	}
	for _, want := range []string{"read-only part reviewer", "part `a`", "git diff " + pf.main + ".." + aTip, "Step 1: Add the service",
		"ao lado part-review submit --request " + string(row.ID) + " --verdict <approved|changes_requested> <<'LADO_REVIEW_EOF'", "\nLADO_REVIEW_EOF\n"} {
		if !strings.Contains(cfg.Prompt, want) {
			t.Fatalf("reviewer prompt lacks %q:\n%s", want, cfg.Prompt)
		}
	}

	pf.tick(t, t0.Add(2*time.Minute))
	if a := pf.parts(t, storeEntry)["a"]; a.State != domain.LadoPartDone {
		t.Fatalf("part a = %+v, want it done until the verdict", a)
	}
	// Another session cannot submit; the reviewer can, once.
	_, err := pf.svc.SubmitPartReview(context.Background(), SubmitPartReviewInput{ReviewID: row.ID, SessionID: parts["b"].SessionID, Verdict: "approved"})
	requireAPICode(t, err, CodePartReviewSubmitRefused)
	pf.submit(t, row, domain.LadoPartReviewVerdictApproved, "")
	_, err = pf.svc.SubmitPartReview(context.Background(), SubmitPartReviewInput{ReviewID: row.ID, SessionID: row.ReviewerSessionID, Verdict: "approved"})
	requireAPICode(t, err, CodePartReviewSubmitRefused)

	pf.tick(t, t0.Add(3*time.Minute))
	a := pf.parts(t, storeEntry)["a"]
	if a.State != domain.LadoPartMerged || a.MergeTipSHA != aTip {
		t.Fatalf("part a = %+v, want it merged at the approved head %s", a, aTip)
	}
	killed := pf.sessions.killed()
	if !slices.Contains(killed, row.ReviewerSessionID) || !slices.Contains(killed, a.SessionID) {
		t.Fatalf("kills %v, want the reviewer and a's worker stopped", killed)
	}
	if got := pf.lastReview(t, "a"); got.State != domain.LadoPartReviewApproved || got.SubmittedAt.IsZero() {
		t.Fatalf("review row = %+v, want approved with its submit time", got)
	}
	actions := pf.auditActions(t)
	for _, want := range []string{"part_review.started", "part_review.finished", "part.merged"} {
		if !slices.Contains(actions, want) {
			t.Fatalf("audit actions %v lack %s", actions, want)
		}
	}
}

// requireAPICode checks that err is the API error code.
func requireAPICode(t *testing.T, err error, code string) {
	t.Helper()
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Code != code {
		t.Fatalf("error = %v, want %s", err, code)
	}
}

// An approval of a head the part's worker has since moved does not merge:
// LADO stops the worker and reviews only the new commits in the next round.
func TestAnApprovedHeadThatMovedOpensTheNextRound(t *testing.T) {
	pf, _ := newReviewFixture(t)
	integration := domain.LadoIntegrationBranch("task-1", storeEntry)
	pf.tick(t, t0)
	aTip := pf.doneA(t, t0.Add(time.Minute))
	pf.tick(t, t0.Add(time.Minute))
	first := pf.lastReview(t, "a")
	worker := pf.parts(t, storeEntry)["a"].SessionID
	later := commitOn(t, pf.repo, "lado/task-1/1/a", map[string]string{"svc/later.go": "package svc\n"})
	pf.submit(t, first, domain.LadoPartReviewVerdictApproved, "")
	pf.tick(t, t0.Add(2*time.Minute))

	if a := pf.parts(t, storeEntry)["a"]; a.State != domain.LadoPartDone || pf.branch(t, integration) != pf.main {
		t.Fatalf("part a = %+v, want it unmerged", a)
	}
	if !slices.Contains(pf.sessions.killed(), worker) {
		t.Fatal("a's worker was not stopped before its branch was read again")
	}
	second := pf.lastReview(t, "a")
	if second.Round != 2 || second.State != domain.LadoPartReviewRunning ||
		!slices.Equal(second.Ranges, []domain.LadoPartReviewRange{{BaseSHA: aTip, HeadSHA: later}}) {
		t.Fatalf("second review = %+v, want round 2 over %s..%s", second, aTip, later)
	}
	pf.submit(t, second, domain.LadoPartReviewVerdictApproved, "looks fine")
	pf.tick(t, t0.Add(3*time.Minute))
	if a := pf.parts(t, storeEntry)["a"]; a.State != domain.LadoPartMerged || a.MergeTipSHA != later {
		t.Fatalf("part a = %+v, want it merged at %s", a, later)
	}
}

// Findings go to the live part worker and the part runs again; the done
// report from before the findings does not count, and the worker's next done
// report opens round 2 over the commits it added, with the findings in its
// reviewer's prompt.
func TestFindingsGoToThePartWorkerAndTheNextRoundReadsTheFixes(t *testing.T) {
	pf, sender := newReviewFixture(t)
	pf.tick(t, t0)
	aTip := pf.doneA(t, t0.Add(time.Minute))
	pf.tick(t, t0.Add(time.Minute))
	first := pf.lastReview(t, "a")
	worker := pf.parts(t, storeEntry)["a"].SessionID
	findings := "- [P1] svc/a.go:1 — the package has no function"
	pf.submit(t, first, domain.LadoPartReviewVerdictChangesRequested, findings)
	pf.tick(t, t0.Add(2*time.Minute))

	a := pf.parts(t, storeEntry)["a"]
	if a.State != domain.LadoPartRunning || a.SessionID != worker || a.Attempts != 1 {
		t.Fatalf("part a = %+v, want its worker running again", a)
	}
	sent := sender.messages()
	if len(sent) != 1 || !strings.HasPrefix(sent[0], string(worker)+": ") || !strings.Contains(sent[0], findings) || !strings.Contains(sent[0], "ao report --done") {
		t.Fatalf("messages %q, want the findings sent to a's worker", sent)
	}
	if got := pf.lastReview(t, "a"); got.State != domain.LadoPartReviewChanges || got.FixRequestedAt.IsZero() {
		t.Fatalf("review = %+v, want changes_requested with its fix request", got)
	}
	if killed := pf.sessions.killed(); !slices.Contains(killed, first.ReviewerSessionID) || slices.Contains(killed, worker) {
		t.Fatalf("kills %v, want the reviewer stopped and a's worker running", killed)
	}

	// The old done report does not count.
	pf.tick(t, t0.Add(3*time.Minute))
	if a := pf.parts(t, storeEntry)["a"]; a.State != domain.LadoPartRunning || len(pf.reviews(t, "a")) != 1 {
		t.Fatalf("part a = %+v with %d reviews, want it still fixing", a, len(pf.reviews(t, "a")))
	}

	fixed := commitOn(t, pf.repo, a.Branch, map[string]string{"svc/a.go": "package svc\n\nfunc A() {}\n"})
	pf.setClock(t0.Add(4 * time.Minute))
	pf.reportDone(t, worker, "fixed the finding")
	pf.tick(t, t0.Add(4*time.Minute))
	second := pf.lastReview(t, "a")
	if a := pf.parts(t, storeEntry)["a"]; a.State != domain.LadoPartDone || a.Summary != "fixed the finding" {
		t.Fatalf("part a = %+v, want done again", a)
	}
	if second.Round != 2 || !slices.Equal(second.Ranges, []domain.LadoPartReviewRange{{BaseSHA: aTip, HeadSHA: fixed}}) {
		t.Fatalf("second review = %+v, want round 2 over %s..%s", second, aTip, fixed)
	}
	prompt := reviewerSpawns(pf.sessions.spawned())[1].Prompt
	for _, want := range []string{"This is round 2", "Findings of the earlier rounds", findings, "git diff " + aTip + ".." + fixed} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("round 2 prompt lacks %q:\n%s", want, prompt)
		}
	}
	pf.submit(t, second, domain.LadoPartReviewVerdictApproved, "")
	pf.tick(t, t0.Add(5*time.Minute))
	if a := pf.parts(t, storeEntry)["a"]; a.State != domain.LadoPartMerged || a.MergeTipSHA != fixed {
		t.Fatalf("part a = %+v, want it merged at %s", a, fixed)
	}
}

// A third round that still asks for changes hands the findings to the
// integration worker: the part merges as it is, without a new part worker.
func TestTheThirdRoundOfChangesHandsTheFindingsOver(t *testing.T) {
	pf, _ := newReviewFixture(t)
	pf.tick(t, t0)
	pf.doneA(t, t0.Add(time.Minute))
	at := t0.Add(time.Minute)
	pf.tick(t, at)
	worker := pf.parts(t, storeEntry)["a"].SessionID
	var tip string
	for round := 1; round <= 3; round++ {
		row := pf.lastReview(t, "a")
		if row.Round != round {
			t.Fatalf("review = %+v, want round %d", row, round)
		}
		pf.submit(t, row, domain.LadoPartReviewVerdictChangesRequested, "- [P2] svc/a.go:1 — still wrong")
		at = at.Add(time.Minute)
		pf.tick(t, at)
		if round == 3 {
			break
		}
		tip = commitOn(t, pf.repo, "lado/task-1/1/a", map[string]string{"svc/a.go": "package svc // " + string(rune('a'+round)) + "\n"})
		at = at.Add(time.Minute)
		pf.setClock(at)
		pf.reportDone(t, worker, "fixed")
		pf.tick(t, at)
	}
	a := pf.parts(t, storeEntry)["a"]
	if a.State != domain.LadoPartMerged || a.Attempts != 1 || a.MergeTipSHA != tip {
		t.Fatalf("part a = %+v, want it merged as it is at %s", a, tip)
	}
	if got := pf.lastReview(t, "a"); got.State != domain.LadoPartReviewHandedOff || got.Findings == "" {
		t.Fatalf("review = %+v, want handed_off with its findings", got)
	}
	if !slices.Contains(pf.sessions.killed(), worker) {
		t.Fatal("a's worker was not stopped before the merge")
	}
}

// A part worker that ends while it fixes findings hands them over and its
// tip merges, without a new attempt; a part whose reviewer ends twice merges
// as failed; an empty part merges without review. The integration worker's
// prompt names the findings and the commits no reviewer approved.
func TestUnapprovedPartsReachTheIntegrationWorker(t *testing.T) {
	pf, _ := newReviewFixture(t)
	ctx := context.Background()
	pf.tick(t, t0)
	parts := pf.parts(t, storeEntry)
	aTip := pf.doneA(t, t0.Add(time.Minute))
	bTip := commitOn(t, pf.repo, parts["b"].Branch, map[string]string{"web/b.tsx": "export {}\n"})
	pf.reportDone(t, parts["b"].SessionID, "added the page")
	pf.tick(t, t0.Add(time.Minute))

	// a: changes, then its worker commits a fix and ends without done.
	findings := "- [P1] svc/a.go:1 — missing doc comment"
	pf.submit(t, pf.lastReview(t, "a"), domain.LadoPartReviewVerdictChangesRequested, findings)
	pf.tick(t, t0.Add(2*time.Minute))
	aFix := commitOn(t, pf.repo, parts["a"].Branch, map[string]string{"svc/a.go": "// Package svc.\npackage svc\n"})
	endStoreSession(t, pf.storeFixture, parts["a"].SessionID)

	// b: its first reviewer ends without a verdict.
	bFirst := pf.lastReview(t, "b")
	endStoreSession(t, pf.storeFixture, bFirst.ReviewerSessionID)
	pf.tick(t, t0.Add(3*time.Minute))

	a := pf.parts(t, storeEntry)["a"]
	if a.State != domain.LadoPartMerged || a.Attempts != 1 || a.MergeTipSHA != aFix {
		t.Fatalf("part a = %+v, want its tip %s merged without a new attempt", a, aFix)
	}
	if got := pf.lastReview(t, "a"); got.State != domain.LadoPartReviewHandedOff || got.Findings != findings {
		t.Fatalf("a's review = %+v, want handed_off", got)
	}
	bRows := pf.reviews(t, "b")
	if len(bRows) != 2 || bRows[0].State != domain.LadoPartReviewCancelled || bRows[1].Attempt != 2 || bRows[1].State != domain.LadoPartReviewRunning {
		t.Fatalf("b's reviews = %+v, want the first attempt cancelled and a second running", bRows)
	}
	endStoreSession(t, pf.storeFixture, bRows[1].ReviewerSessionID)
	pf.tick(t, t0.Add(4*time.Minute))
	if b := pf.parts(t, storeEntry)["b"]; b.State != domain.LadoPartMerged {
		t.Fatalf("part b = %+v, want it merged after its reviewer failed", b)
	}
	if got := pf.lastReview(t, "b"); got.State != domain.LadoPartReviewFailed || got.Error == "" {
		t.Fatalf("b's review = %+v, want failed", got)
	}

	// c, empty and allowed so, merges without a reviewer.
	c := pf.parts(t, storeEntry)["c"]
	pf.setClock(t0.Add(5 * time.Minute))
	pf.reportDone(t, c.SessionID, "nothing to change")
	pf.tick(t, t0.Add(5*time.Minute))
	if c := pf.parts(t, storeEntry)["c"]; c.State != domain.LadoPartMerged || len(pf.reviews(t, "c")) != 0 {
		t.Fatalf("part c = %+v with %d reviews, want it merged without review", c, len(pf.reviews(t, "c")))
	}

	last := pf.sessions.spawned()[len(pf.sessions.spawned())-1]
	if last.ClientRequestID != "lado:lado-queue-1/integration/1" {
		t.Fatalf("last spawn = %s, want the integration worker", last.ClientRequestID)
	}
	for _, want := range []string{partReviewHandoffHeading, "Part `a`", findings, "git diff " + aTip + ".." + aFix, "Part `b`", "git diff " + pf.main + ".." + bTip} {
		if !strings.Contains(last.Prompt, want) {
			t.Fatalf("integration prompt lacks %q:\n%s", want, last.Prompt)
		}
	}
	if task, _, _ := pf.db.LadoTask(ctx, "task-1"); task.Queue.ErrorMessage != "" {
		t.Fatalf("task error %q, want none", task.Queue.ErrorMessage)
	}
}

// A reviewer whose turn ends without a verdict is reminded once; when it ends
// again, its attempt gives way to a new reviewer. A reviewer past its time
// fails its attempt too, and the last attempt fails the review.
func TestAQuietReviewerIsRemindedThenReplaced(t *testing.T) {
	pf, sender := newReviewFixture(t)
	pf.tick(t, t0)
	pf.doneA(t, t0.Add(time.Minute))
	pf.tick(t, t0.Add(time.Minute))
	first := pf.lastReview(t, "a")
	pf.setActivity(t, first.ReviewerSessionID, domain.ActivityIdle, t0.Add(2*time.Minute))
	pf.tick(t, t0.Add(5*time.Minute))
	sent := sender.messages()
	if len(sent) != 1 || !strings.HasPrefix(sent[0], string(first.ReviewerSessionID)+": ") || !strings.Contains(sent[0], "part-review submit --request "+string(first.ID)) {
		t.Fatalf("messages %q, want one reminder to the reviewer", sent)
	}
	pf.tick(t, t0.Add(6*time.Minute))
	if got := pf.lastReview(t, "a"); got.ID != first.ID {
		t.Fatal("a reminded reviewer was replaced before its turn ended again")
	}
	pf.setActivity(t, first.ReviewerSessionID, domain.ActivityIdle, t0.Add(7*time.Minute))
	pf.tick(t, t0.Add(10*time.Minute))
	rows := pf.reviews(t, "a")
	if len(rows) != 2 || rows[0].State != domain.LadoPartReviewCancelled || rows[1].Attempt != 2 || rows[1].Round != 1 {
		t.Fatalf("reviews = %+v, want the second attempt of round 1", rows)
	}
	if !slices.Contains(pf.sessions.killed(), first.ReviewerSessionID) {
		t.Fatal("the replaced reviewer was not stopped")
	}
	pf.tick(t, t0.Add(10*time.Minute+domain.LadoPartReviewTimeout+time.Minute))
	if got := pf.lastReview(t, "a"); got.State != domain.LadoPartReviewFailed || !strings.Contains(got.Error, "no verdict within") {
		t.Fatalf("review = %+v, want failed past its time", got)
	}
	if a := pf.parts(t, storeEntry)["a"]; a.State != domain.LadoPartMerged {
		t.Fatalf("part a = %+v, want it merged as failed", a)
	}
}

// Cancelling the task stops the reviewers of its parts too and cancels their
// attempts.
func TestCancellingATaskStopsItsPartReviewers(t *testing.T) {
	pf, _ := newReviewFixture(t)
	pf.tick(t, t0)
	pf.doneA(t, t0.Add(time.Minute))
	pf.tick(t, t0.Add(time.Minute))
	row := pf.lastReview(t, "a")
	if _, _, err := pf.db.CancelLadoTask(context.Background(), "task-1", t0.Add(90*time.Second)); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	pf.tick(t, t0.Add(2*time.Minute))
	if !slices.Contains(pf.sessions.killed(), row.ReviewerSessionID) {
		t.Fatalf("kills %v, want the reviewer stopped", pf.sessions.killed())
	}
	if got := pf.lastReview(t, "a"); got.State != domain.LadoPartReviewCancelled {
		t.Fatalf("review = %+v, want cancelled", got)
	}
}

// crashBeforeReviewerLink stands for a daemon that stops after AO started a
// reviewer and before LADO linked it.
type crashBeforeReviewerLink struct {
	*store.Store
	crashed atomic.Bool
}

func (c *crashBeforeReviewerLink) LinkLadoPartReviewSession(ctx context.Context, id domain.LadoPartReviewID, session domain.SessionID, at time.Time) (bool, error) {
	if c.crashed.CompareAndSwap(false, true) {
		return false, errors.New("the daemon stopped")
	}
	return c.Store.LinkLadoPartReviewSession(ctx, id, session, at)
}

// A reviewer AO started before a stop is linked once its spawn expired; no
// second reviewer starts for the attempt.
func TestAReviewerStartedBeforeAStopIsLinked(t *testing.T) {
	pf, _ := newReviewFixture(t)
	pf.svc = pf.dispatcher(&crashBeforeReviewerLink{Store: pf.db}, pf.git)
	pf.tick(t, t0)
	pf.doneA(t, t0.Add(time.Minute))
	pf.setClock(t0.Add(time.Minute))
	if err := pf.svc.Tick(context.Background(), t0.Add(time.Minute)); err == nil {
		t.Fatal("the pass whose link failed reported no error")
	}
	row := pf.lastReview(t, "a")
	if row.State != domain.LadoPartReviewStarting {
		t.Fatalf("review = %+v, want it starting", row)
	}
	pf.tick(t, t0.Add(90*time.Second))
	if got := pf.lastReview(t, "a"); got.State != domain.LadoPartReviewStarting {
		t.Fatalf("review = %+v, want it starting until its spawn expires", got)
	}
	pf.tick(t, row.SpawnExpiresAt.Add(time.Second))
	got := pf.lastReview(t, "a")
	rec, _, _ := pf.db.GetSessionByClientRequestID(context.Background(), domain.LadoPartReviewerClientRequestID(row.ID))
	if got.State != domain.LadoPartReviewRunning || got.ReviewerSessionID != rec.ID || len(reviewerSpawns(pf.sessions.spawned())) != 1 {
		t.Fatalf("review = %+v, reviewer spawns %d; want the started reviewer linked", got, len(reviewerSpawns(pf.sessions.spawned())))
	}
}

// A submission names a known review, one of the two verdicts and findings
// within the cap; a request for changes needs findings.
func TestASubmissionIsChecked(t *testing.T) {
	pf, _ := newReviewFixture(t)
	ctx := context.Background()
	pf.tick(t, t0)
	pf.doneA(t, t0.Add(time.Minute))
	pf.tick(t, t0.Add(time.Minute))
	row := pf.lastReview(t, "a")
	submit := func(in SubmitPartReviewInput) error {
		_, err := pf.svc.SubmitPartReview(ctx, in)
		return err
	}
	requireAPICode(t, submit(SubmitPartReviewInput{ReviewID: "lado-part-review-unknown", SessionID: row.ReviewerSessionID, Verdict: "approved"}), CodePartReviewNotFound)
	for name, in := range map[string]SubmitPartReviewInput{
		"verdict":       {Verdict: "rejected"},
		"no findings":   {Verdict: domain.LadoPartReviewVerdictChangesRequested, Findings: " \n"},
		"long findings": {Verdict: domain.LadoPartReviewVerdictChangesRequested, Findings: strings.Repeat("x", domain.LadoPartReviewFindingsMaxBytes+1)},
	} {
		in.ReviewID, in.SessionID = row.ID, row.ReviewerSessionID
		if err := submit(in); err == nil {
			t.Fatalf("%s: accepted", name)
		} else {
			requireAPICode(t, err, CodePartReviewInvalid)
		}
	}
	if got := pf.lastReview(t, "a"); got.State != domain.LadoPartReviewRunning {
		t.Fatalf("review = %+v, want it still running after refused submissions", got)
	}
}

// A reviewer of a run in several repositories reads each repository's range
// in its folder; the integration paragraph names the folders too.
func TestPartReviewPromptsNameTheRepositoryFolders(t *testing.T) {
	in := ladotask.RunInput{PlanText: partsPlanText}
	part := domain.LadoTaskPart{PartID: "a", Title: "Service", Steps: []int{1}, AffectedPaths: []string{"svc/**"}, Branch: "lado/task-1/1/a"}
	row := domain.LadoPartReview{ID: "lado-part-review-1", Round: 1, Ranges: []domain.LadoPartReviewRange{
		{Repo: "back", BaseSHA: "b1", HeadSHA: "b2"}, {Repo: "front/", BaseSHA: "f1", HeadSHA: "f1"},
	}}
	prompt := partReviewerPrompt(testTask(), in, part, row, nil)
	if !strings.Contains(prompt, "git -C back diff b1..b2") || strings.Contains(prompt, "f1..f1") {
		t.Fatalf("prompt:\n%s", prompt)
	}
	text := partReviewHandoffParagraph([]partReviewHandoff{{part: "a", state: domain.LadoPartReviewFailed, round: 1,
		unreviewed: []domain.LadoPartReviewRange{{Repo: "back/", BaseSHA: "b1", HeadSHA: "b2"}}}})
	if !strings.Contains(text, "`back/`: `b1..b2` (`git -C back diff b1..b2`)") || !strings.Contains(text, "did not finish round 1") {
		t.Fatalf("handoff paragraph:\n%s", text)
	}
	if partReviewHandoffParagraph(nil) != "" {
		t.Fatal("a run without handoffs has a paragraph")
	}
}

// With the completion check enforced (#122), a part's review starts only
// once the check of its done report passes, over the head the check read;
// the done report after the findings is checked again before the next round
// starts.
func TestAPartIsReviewedOnlyAfterItsCompletionCheckPasses(t *testing.T) {
	pf, _ := newReviewFixture(t)
	pf.setCompletion(t, domain.LadoCompletionEnforce, true, t0.Add(-time.Hour))
	pf.tick(t, t0)
	aTip := pf.doneA(t, t0.Add(time.Minute))
	pf.tick(t, t0.Add(time.Minute))
	a := pf.parts(t, storeEntry)["a"]
	checks := pf.checks(t, a.SessionID)
	if len(checks) != 1 || a.State != domain.LadoPartRunning || a.WaitingReason != domain.LadoWaitingCompletionCheck {
		t.Fatalf("part a = %+v with checks %+v, want it held for its check", a, checks)
	}
	if spawns := reviewerSpawns(pf.sessions.spawned()); len(spawns) != 0 || len(pf.reviews(t, "a")) != 0 {
		t.Fatalf("a reviewer started before the completion check passed: %+v", spawns)
	}

	pf.judge(t, checks[0], domain.LadoCompletionComplete, "")
	pf.tick(t, t0.Add(2*time.Minute))
	first := pf.lastReview(t, "a")
	if a := pf.parts(t, storeEntry)["a"]; a.State != domain.LadoPartDone || a.WaitingReason != "" ||
		!slices.Equal(first.Ranges, []domain.LadoPartReviewRange{{BaseSHA: a.StartSHA, HeadSHA: aTip}}) {
		t.Fatalf("part a = %+v, review %+v; want it done and reviewed up to the checked %s", a, first, aTip)
	}
	if slices.Contains(pf.sessions.killed(), a.SessionID) {
		t.Fatal("the part's worker was stopped while its part is reviewed")
	}

	pf.submit(t, first, domain.LadoPartReviewVerdictChangesRequested, "- [P1] svc/a.go:1 — the package has no function")
	pf.tick(t, t0.Add(3*time.Minute))
	fixed := commitOn(t, pf.repo, a.Branch, map[string]string{"svc/a.go": "package svc\n\nfunc A() {}\n"})
	pf.setClock(t0.Add(4 * time.Minute))
	pf.reportDone(t, a.SessionID, "fixed the finding")
	pf.tick(t, t0.Add(4*time.Minute))
	checks = pf.checks(t, a.SessionID)
	if a := pf.parts(t, storeEntry)["a"]; len(checks) != 2 || checks[1].Heads[""] != fixed ||
		a.State != domain.LadoPartRunning || a.WaitingReason != domain.LadoWaitingCompletionCheck || len(pf.reviews(t, "a")) != 1 {
		t.Fatalf("part a = %+v with checks %+v, want the fix held for a check of %s", a, checks, fixed)
	}

	pf.judge(t, checks[1], domain.LadoCompletionComplete, "")
	pf.tick(t, t0.Add(5*time.Minute))
	second := pf.lastReview(t, "a")
	if second.Round != 2 || !slices.Equal(second.Ranges, []domain.LadoPartReviewRange{{BaseSHA: aTip, HeadSHA: fixed}}) {
		t.Fatalf("second review = %+v, want round 2 over %s..%s", second, aTip, fixed)
	}
	pf.submit(t, second, domain.LadoPartReviewVerdictApproved, "")
	pf.tick(t, t0.Add(6*time.Minute))
	if a := pf.parts(t, storeEntry)["a"]; a.State != domain.LadoPartMerged || a.MergeTipSHA != fixed {
		t.Fatalf("part a = %+v, want it merged at %s", a, fixed)
	}
}

// checkedRanges ends a range at the head the passing check read, by the
// repository's folder, and leaves ranges without one as they are.
func TestCheckedRangesEndAtTheCheckedHeads(t *testing.T) {
	ranges := []domain.LadoPartReviewRange{{Repo: "back/", BaseSHA: "b1", HeadSHA: "h1"}, {Repo: "front", BaseSHA: "b2", HeadSHA: "h2"}}
	got := checkedRanges(ranges, map[string]string{"back": "c1"})
	if want := []domain.LadoPartReviewRange{{Repo: "back/", BaseSHA: "b1", HeadSHA: "c1"}, {Repo: "front", BaseSHA: "b2", HeadSHA: "h2"}}; !slices.Equal(got, want) {
		t.Fatalf("checked ranges = %+v, want %+v", got, want)
	}
	if got := checkedRanges(ranges, nil); !slices.Equal(got, ranges) || ranges[0].HeadSHA != "h1" {
		t.Fatalf("ranges without checked heads = %+v", got)
	}
}
