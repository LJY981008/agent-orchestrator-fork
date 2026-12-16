package ladoqueue

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/store"
)

// The store keeps the completion checks the part gate reads and writes.
var _ CompletionStore = (*store.Store)(nil)

// setCompletion stores the completion settings at at: the mode's ModeSince
// becomes at when the mode changes.
func (pf *partsFixture) setCompletion(t *testing.T, mode domain.LadoCompletionMode, parts bool, at time.Time) domain.LadoCompletionSettings {
	t.Helper()
	got, err := pf.db.SetLadoCompletionSettings(context.Background(), domain.LadoCompletionSettings{Mode: mode, Parts: parts, MaxChecks: 5}, at)
	if err != nil {
		t.Fatalf("set the completion settings: %v", err)
	}
	return got
}

// checks returns the completion checks of a session.
func (pf *partsFixture) checks(t *testing.T, session domain.SessionID) []domain.LadoCompletionCheck {
	t.Helper()
	checks, err := pf.db.LadoCompletionChecksBySession(context.Background(), session)
	if err != nil {
		t.Fatalf("read the checks of %s: %v", session, err)
	}
	return checks
}

// judge records a verdict of the check as the judge loop would: state is
// complete, incomplete or escalated (with escalation).
func (pf *partsFixture) judge(t *testing.T, check domain.LadoCompletionCheck, state domain.LadoCompletionState, escalation domain.LadoCompletionEscalation) {
	t.Helper()
	ctx := context.Background()
	at := pf.clock()
	if ok, err := pf.db.StartLadoCompletionJudge(ctx, check.ID, check.Attempts, "sonnet", "", at); err != nil || !ok {
		t.Fatalf("start the judge of %s = %v, %v", check.ID, ok, err)
	}
	v := domain.LadoCompletionVerdict{Result: domain.LadoCompletionResultComplete, Summary: "the part is done", Missing: []domain.LadoCompletionMissing{}}
	if state != domain.LadoCompletionComplete {
		v = domain.LadoCompletionVerdict{Result: domain.LadoCompletionResultIncomplete, Summary: "a step is missing",
			Missing: []domain.LadoCompletionMissing{{ID: "S1", Reason: "svc/a.go does not add the service"}}}
	}
	if ok, err := pf.db.RecordLadoCompletionVerdict(ctx, check.ID, v, state, escalation, at); err != nil || !ok {
		t.Fatalf("record the verdict of %s = %v, %v", check.ID, ok, err)
	}
}

// workerFolder gives the session a worker folder, a repository with an
// untracked file, as AO records a worker's worktree.
func (pf *partsFixture) workerFolder(t *testing.T, session domain.SessionID, untracked string) {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, nil, "init", "-q", "-b", "main")
	if untracked != "" {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, untracked)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, untracked), []byte("left\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	rec, ok, err := pf.db.GetSession(ctx, session)
	if err != nil || !ok {
		t.Fatalf("read session %s: %v, %v", session, ok, err)
	}
	rec.Metadata.WorkspacePath = dir
	if err := pf.db.UpdateSession(ctx, rec); err != nil {
		t.Fatalf("give session %s a folder: %v", session, err)
	}
}

// In observe with parts judged, a part's done records its check before
// LADO stops the worker: the branch tip and what the folder left
// uncommitted. The part merges at once, as without a check.
func TestCompletionObservedPartRecordsItsHeadBeforeTheWorkerStops(t *testing.T) {
	pf := newPartsFixture(t)
	pf.setCompletion(t, domain.LadoCompletionObserve, true, t0.Add(-time.Hour))
	pf.tick(t, t0)
	a := pf.parts(t, storeEntry)["a"]
	pf.workerFolder(t, a.SessionID, "notes/scratch.txt")
	tip := commitOn(t, pf.repo, a.Branch, map[string]string{"svc/a.go": "package svc\n"})
	pf.reportDone(t, a.SessionID, "S1: svc/a.go")
	pf.tick(t, t0.Add(time.Minute))

	checks := pf.checks(t, a.SessionID)
	if len(checks) != 1 {
		t.Fatalf("checks = %+v, want one", checks)
	}
	c := checks[0]
	if c.Mode != domain.LadoCompletionObserve || c.Role != domain.LadoRolePart || c.PartID != "a" || c.Heads[""] != tip ||
		!slices.Equal(c.Dirty, []string{"notes/scratch.txt"}) || c.State != domain.LadoCompletionWaiting {
		t.Fatalf("check = %+v, want an observe check of a's tip %s with the untracked file", c, tip)
	}
	if ids := conditionIDs(c.Conditions); !slices.Equal(ids, []string{"W1", "S1"}) {
		t.Fatalf("conditions = %v, want W1 and a's step", ids)
	}
	if got := pf.parts(t, storeEntry)["a"]; got.State != domain.LadoPartMerged {
		t.Fatalf("part a = %+v, want it merged without waiting for the judge", got)
	}
	if !slices.Contains(pf.sessions.killed(), a.SessionID) {
		t.Fatal("a's worker was not stopped after its check was recorded")
	}
	// The next pass makes no second check of the same done.
	pf.tick(t, t0.Add(2*time.Minute))
	if n := len(pf.checks(t, a.SessionID)); n != 1 {
		t.Fatalf("checks = %d after another pass, want 1", n)
	}
}

// With parts not judged, a part merges with no check, as before #122.
func TestCompletionPartsOffMergesWithoutACheck(t *testing.T) {
	pf := newPartsFixture(t)
	pf.setCompletion(t, domain.LadoCompletionEnforce, false, t0.Add(-time.Hour))
	pf.tick(t, t0)
	a := pf.parts(t, storeEntry)["a"]
	pf.commitParts(t, "a")
	pf.reportDone(t, a.SessionID, "done")
	pf.tick(t, t0.Add(time.Minute))
	if n := len(pf.checks(t, a.SessionID)); n != 0 {
		t.Fatalf("checks = %d, want none with parts off", n)
	}
	if got := pf.parts(t, storeEntry)["a"]; got.State != domain.LadoPartMerged {
		t.Fatalf("part a = %+v, want merged", got)
	}
}

// An enforced part waits, its worker kept, until its check passes; it then
// merges the tip the check read. A tip that moved after the check holds it.
func TestCompletionEnforcedPartMergesOnlyTheCheckedHeadAfterItPasses(t *testing.T) {
	pf := newPartsFixture(t)
	sender := &fakeSender{}
	pf.svc.deps.Sender = sender
	pf.setCompletion(t, domain.LadoCompletionEnforce, true, t0.Add(-time.Hour))
	pf.tick(t, t0)
	a := pf.parts(t, storeEntry)["a"]
	if !strings.Contains(pf.sessions.spawned()[0].Prompt, "## Completion check") ||
		!strings.Contains(pf.sessions.spawned()[0].Prompt, "LADO merges your part only after a check passes") {
		t.Fatalf("an enforced part's prompt lacks the completion section:\n%s", pf.sessions.spawned()[0].Prompt)
	}
	integration := domain.LadoIntegrationBranch("task-1", storeEntry)
	tip := commitOn(t, pf.repo, a.Branch, map[string]string{"svc/a.go": "package svc\n"})
	pf.reportDone(t, a.SessionID, "S1: svc/a.go")
	pf.tick(t, t0.Add(time.Minute))

	got := pf.parts(t, storeEntry)["a"]
	checks := pf.checks(t, a.SessionID)
	if len(checks) != 1 || checks[0].Mode != domain.LadoCompletionEnforce {
		t.Fatalf("checks = %+v, want one enforce check", checks)
	}
	if got.State != domain.LadoPartRunning || got.WaitingReason != domain.LadoWaitingCompletionCheck || got.WaitingDetail != string(checks[0].ID) {
		t.Fatalf("part a = %+v, want it running and waiting for its check", got)
	}
	if slices.Contains(pf.sessions.killed(), a.SessionID) || pf.branch(t, integration) != pf.main {
		t.Fatal("an enforced part was stopped or merged before its check passed")
	}

	// The check passes, but the worker committed again meanwhile: LADO
	// does not merge what the judge did not read.
	pf.judge(t, checks[0], domain.LadoCompletionComplete, "")
	moved := commitOn(t, pf.repo, a.Branch, map[string]string{"svc/b.go": "package svc\n"})
	pf.tick(t, t0.Add(2*time.Minute))
	if got := pf.parts(t, storeEntry)["a"]; got.State != domain.LadoPartRunning || got.WaitingReason != domain.LadoWaitingCompletionCheck ||
		pf.branch(t, integration) != pf.main {
		t.Fatalf("part a = %+v, integration %s; want it held while its tip %s is not the checked %s", got, pf.branch(t, integration), moved, tip)
	}
	// No new check comes without a new done: LADO asks the worker for one,
	// once (review of PR #183).
	pf.tick(t, t0.Add(2*time.Minute+30*time.Second))
	if sent := sender.messages(); len(sent) != 1 || !strings.HasPrefix(sent[0], string(a.SessionID)+": ") ||
		!strings.Contains(sent[0], string(checks[0].ID)) || !strings.Contains(sent[0], "ao report --done") {
		t.Fatalf("messages = %q, want one asking the worker to report done again", sent)
	}

	// A new done is checked again; once that check passes, the part merges.
	pf.setClock(t0.Add(3 * time.Minute))
	pf.reportDone(t, a.SessionID, "S1: svc/a.go and svc/b.go")
	pf.tick(t, t0.Add(3*time.Minute))
	checks = pf.checks(t, a.SessionID)
	if len(checks) != 2 || checks[1].Heads[""] != moved {
		t.Fatalf("checks = %+v, want a second check of %s", checks, moved)
	}
	pf.judge(t, checks[1], domain.LadoCompletionComplete, "")
	pf.tick(t, t0.Add(4*time.Minute))
	got = pf.parts(t, storeEntry)["a"]
	if got.State != domain.LadoPartMerged || got.WaitingReason != "" || !slices.Contains(pf.sessions.killed(), a.SessionID) {
		t.Fatalf("part a = %+v, want it merged and its worker stopped once its check passed", got)
	}
	if parents := strings.Fields(gitIn(t, pf.repo, nil, "rev-list", "--parents", "-n", "1", pf.branch(t, integration))); parents[2] != moved {
		t.Fatalf("merge parents = %v, want the checked tip %s", parents[1:], moved)
	}
}

// An incomplete verdict keeps the part waiting while its worker fixes it; a
// worker that ends with an incomplete check fails its attempt.
func TestCompletionIncompletePartWaitsAndFailsWhenItsWorkerEnds(t *testing.T) {
	pf := newPartsFixture(t)
	pf.setCompletion(t, domain.LadoCompletionEnforce, true, t0.Add(-time.Hour))
	pf.tick(t, t0)
	a := pf.parts(t, storeEntry)["a"]
	pf.commitParts(t, "a")
	pf.reportDone(t, a.SessionID, "done")
	pf.tick(t, t0.Add(time.Minute))
	pf.judge(t, pf.checks(t, a.SessionID)[0], domain.LadoCompletionIncomplete, "")
	pf.tick(t, t0.Add(2*time.Minute))
	if got := pf.parts(t, storeEntry)["a"]; got.State != domain.LadoPartRunning || got.WaitingReason != domain.LadoWaitingCompletionCheck {
		t.Fatalf("part a = %+v, want it waiting for a fix", got)
	}
	endStoreSession(t, pf.storeFixture, a.SessionID)
	pf.tick(t, t0.Add(3*time.Minute))
	if got := pf.parts(t, storeEntry)["a"]; got.Attempts != 2 || got.SessionID == a.SessionID ||
		!strings.Contains(got.Error, "completion check found conditions missing") {
		t.Fatalf("part a = %+v, want a new attempt after its worker ended incomplete", got)
	}
}

// A part whose check passed while its branch moved on, and whose worker
// ended without a new done, fails its attempt instead of waiting forever
// (review of PR #183).
func TestCompletionStalePartFailsWhenItsWorkerEnds(t *testing.T) {
	pf := newPartsFixture(t)
	pf.setCompletion(t, domain.LadoCompletionEnforce, true, t0.Add(-time.Hour))
	pf.tick(t, t0)
	a := pf.parts(t, storeEntry)["a"]
	pf.commitParts(t, "a")
	pf.reportDone(t, a.SessionID, "done")
	pf.tick(t, t0.Add(time.Minute))
	pf.judge(t, pf.checks(t, a.SessionID)[0], domain.LadoCompletionComplete, "")
	commitOn(t, pf.repo, a.Branch, map[string]string{"svc/late.go": "package svc\n"})
	pf.tick(t, t0.Add(2*time.Minute))
	if got := pf.parts(t, storeEntry)["a"]; got.State != domain.LadoPartRunning || got.WaitingReason != domain.LadoWaitingCompletionCheck {
		t.Fatalf("part a = %+v, want it held while its tip is not the checked one", got)
	}
	endStoreSession(t, pf.storeFixture, a.SessionID)
	pf.tick(t, t0.Add(3*time.Minute))
	if got := pf.parts(t, storeEntry)["a"]; got.Attempts != 2 || got.SessionID == a.SessionID ||
		!strings.Contains(got.Error, "moved past the tip its passing completion check judged") {
		t.Fatalf("part a = %+v, want a new attempt after its worker ended with a stale check", got)
	}
}

// An escalated part waits for a human: it shows why, its deadline does not
// stop it, and lowering the mode releases it into the merge.
func TestCompletionEscalatedPartOutlivesItsDeadlineAndIsReleasedByTheMode(t *testing.T) {
	pf := newPartsFixture(t)
	pf.setCompletion(t, domain.LadoCompletionEnforce, true, t0.Add(-time.Hour))
	pf.tick(t, t0)
	a := pf.parts(t, storeEntry)["a"]
	pf.commitParts(t, "a")
	pf.reportDone(t, a.SessionID, "done")
	pf.tick(t, t0.Add(time.Minute))
	check := pf.checks(t, a.SessionID)[0]
	pf.judge(t, check, domain.LadoCompletionEscalated, domain.LadoCompletionSameReason)
	pf.tick(t, t0.Add(2*time.Minute))
	if got := pf.parts(t, storeEntry)["a"]; got.State != domain.LadoPartRunning || got.WaitingReason != domain.LadoWaitingCompletionEscalated {
		t.Fatalf("part a = %+v, want it waiting as escalated", got)
	}

	// Past its deadline, the escalated part is not stopped.
	exec := pf.execution(t, a.SessionID)
	exec.DeadlineAt = t0.Add(time.Minute)
	overdue := &overdueStore{Store: pf.db, overdue: []domain.LadoExecution{exec}}
	svc := pf.dispatcher(overdue, pf.git)
	if err := svc.stopOverdue(context.Background(), t0.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(pf.sessions.killed(), a.SessionID) {
		t.Fatal("the deadline stopped a part whose escalated check waits for a human")
	}
	if svc.completionHoldsDeadline(context.Background(), domain.LadoExecution{SessionID: "no-checks", Role: domain.LadoRolePart}) {
		t.Fatal("an execution without checks held its deadline")
	}

	// Lowering the mode releases the held part: it merges.
	pf.setCompletion(t, domain.LadoCompletionObserve, true, t0.Add(4*time.Minute))
	pf.tick(t, t0.Add(4*time.Minute))
	if got := pf.parts(t, storeEntry)["a"]; got.State != domain.LadoPartMerged {
		t.Fatalf("part a = %+v, want it merged once the mode was lowered", got)
	}
	if n := pf.auditCount(t, domain.LadoCompletionAuditReleased, string(check.ID)); n != 1 {
		t.Fatalf("completion.released events = %d, want 1", n)
	}
}

// A part of a run started before the switch to enforce stays observe: it
// records its check and merges at once.
func TestCompletionPartStartedBeforeEnforceStaysObserve(t *testing.T) {
	pf := newPartsFixture(t)
	pf.setCompletion(t, domain.LadoCompletionObserve, true, t0.Add(-time.Hour))
	pf.tick(t, t0)
	a := pf.parts(t, storeEntry)["a"]
	pf.setCompletion(t, domain.LadoCompletionEnforce, true, t0.Add(30*time.Second))
	pf.commitParts(t, "a")
	pf.reportDone(t, a.SessionID, "done")
	pf.tick(t, t0.Add(time.Minute))
	checks := pf.checks(t, a.SessionID)
	if len(checks) != 1 || checks[0].Mode != domain.LadoCompletionObserve {
		t.Fatalf("checks = %+v, want one observe check", checks)
	}
	if got := pf.parts(t, storeEntry)["a"]; got.State != domain.LadoPartMerged {
		t.Fatalf("part a = %+v, want merged", got)
	}
}

// A part of a run in several repositories records its tip in each, with
// the uncommitted paths under their folders, and is only observed: no gate
// holds it even in enforce.
func TestCompletionMultiRepoPartIsObserved(t *testing.T) {
	pf := newPartsFixture(t)
	pf.setCompletion(t, domain.LadoCompletionEnforce, true, t0.Add(-time.Hour))
	pf.tick(t, t0)
	ctx := context.Background()
	a := pf.parts(t, storeEntry)["a"]
	workspace := t.TempDir()
	repos := make([]domain.LadoPartRunRepo, 0, 2)
	tips := map[string]string{}
	for _, name := range []string{"back", "front"} {
		dir := filepath.Join(workspace, name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		gitIn(t, dir, nil, "init", "-q", "-b", "main")
		if err := os.WriteFile(filepath.Join(dir, "x.txt"), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		gitIn(t, dir, nil, "add", "x.txt")
		gitIn(t, dir, nil, "commit", "-q", "-m", "init")
		gitIn(t, dir, nil, "branch", a.Branch)
		tips[name] = commitOn(t, dir, a.Branch, map[string]string{"y.txt": name})
		repos = append(repos, domain.LadoPartRunRepo{Relative: name, Dir: dir})
	}
	if err := os.WriteFile(filepath.Join(workspace, "front", "left.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec, _, _ := pf.db.GetSession(ctx, a.SessionID)
	rec.Metadata.WorkspacePath = workspace
	if err := pf.db.UpdateSession(ctx, rec); err != nil {
		t.Fatal(err)
	}
	pf.reportDone(t, a.SessionID, "done")

	entries, _ := pf.db.ActiveLadoPartRuns(ctx)
	task, _, _ := pf.db.LadoTask(ctx, "task-1")
	execs, _ := pf.db.LadoExecutionsForEntry(ctx, storeEntry)
	r := &partRun{run: entries[0].Run, entry: entries[0].Entry, task: task, parts: []domain.LadoTaskPart{a}, execs: map[domain.SessionID]domain.LadoExecution{}, repos: repos}
	for _, exec := range execs {
		r.execs[exec.SessionID] = exec
	}
	gate, err := pf.svc.partCompletion(ctx, r, 0)
	if err != nil {
		t.Fatal(err)
	}
	if gate.hold || gate.heads != nil {
		t.Fatalf("gate = %+v, want no gate on a run in several repositories", gate)
	}
	checks := pf.checks(t, a.SessionID)
	if len(checks) != 1 || checks[0].Mode != domain.LadoCompletionObserve || checks[0].Heads["back"] != tips["back"] ||
		checks[0].Heads["front"] != tips["front"] || !slices.Equal(checks[0].Dirty, []string{"front/left.txt"}) {
		t.Fatalf("checks = %+v, want one observe check with both tips and front/left.txt", checks)
	}
}

// auditCount counts the audit events of action about subject.
func (pf *partsFixture) auditCount(t *testing.T, action, subject string) int {
	t.Helper()
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(pf.dir, "ao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open the database: %v", err)
	}
	defer func() { _ = raw.Close() }()
	var n int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM lado_audit_events WHERE action = ? AND subject_id = ?`, action, subject).Scan(&n); err != nil {
		t.Fatalf("count the audit events: %v", err)
	}
	return n
}

// overdueStore lists the given executions as past their deadline.
type overdueStore struct {
	*store.Store
	overdue []domain.LadoExecution
}

func (o *overdueStore) LadoExecutionsPastDeadline(context.Context, time.Time) ([]domain.LadoExecution, error) {
	return o.overdue, nil
}

func conditionIDs(conditions []domain.LadoCompletionCondition) []string {
	ids := make([]string, len(conditions))
	for i, c := range conditions {
		ids[i] = c.ID
	}
	return ids
}
