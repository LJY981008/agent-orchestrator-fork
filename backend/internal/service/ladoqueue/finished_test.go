package ladoqueue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/store"
)

const (
	finishedFailed = "LADO could not stop a worker that reported done"
	finishedClosed = `msg="LADO closed a worker that reported done"`
)

// leftWorker is a worker that reported done, that LADO no longer uses and
// whose first close failed in the pass at at.
type leftWorker struct {
	*storeFixture
	id domain.SessionID
	at time.Time
}

// kills counts the closes of the worker so far.
func (l *leftWorker) kills() int {
	n := 0
	for _, id := range l.sessions.killed() {
		if id == l.id {
			n++
		}
	}
	return n
}

func (l *leftWorker) terminated(t *testing.T) bool {
	t.Helper()
	rec, ok, err := l.db.GetSession(context.Background(), l.id)
	if err != nil || !ok {
		t.Fatalf("read session %s: %v, %v", l.id, ok, err)
	}
	return rec.IsTerminated
}

// liveWorkers is the store's count of the workers that hold a slot
// (CountLiveLadoWorkers).
func (l *leftWorker) liveWorkers() (int, error) {
	load, err := l.db.LadoRunLoad(context.Background(), l.clock())
	return load.Workers, err
}

// restart replaces the dispatcher by a new one over the same store.
func (l *leftWorker) restart() {
	sender := l.svc.deps.Sender
	l.svc = l.dispatcher(l.db, l.git)
	l.svc.deps.Sender = sender
}

// parts returns the fixture's helpers for a parts run.
func (l *leftWorker) parts() *partsFixture { return &partsFixture{storeFixture: l.storeFixture} }

// raw runs a statement on the fixture's database.
func (l *leftWorker) raw(t *testing.T, statement string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(l.dir, "ao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(statement, args...); err != nil {
		t.Fatal(err)
	}
}

func errStop() error {
	return apierr.Conflict("SESSION_OPERATION_IN_PROGRESS", "another operation runs", nil)
}

// leftPartWorker leaves the worker of part a, which is merged.
func leftPartWorker(t *testing.T) *leftWorker {
	t.Helper()
	pf := newPartsFixture(t)
	pf.tick(t, t0)
	l := &leftWorker{storeFixture: pf.storeFixture, id: pf.parts(t, storeEntry)["a"].SessionID, at: t0.Add(time.Minute)}
	pf.commitParts(t, "a")
	pf.sessions.failKills(l.id, sessionmanager.KillStageOperationGuard, errStop())
	pf.setClock(l.at)
	pf.reportDone(t, l.id, "added the service")
	pf.tick(t, l.at)
	if a := pf.parts(t, storeEntry)["a"]; a.State != domain.LadoPartMerged {
		t.Fatalf("part a = %+v, want it merged though its worker runs on", a)
	}
	return l
}

// conflictingParts runs a and b to a conflict in shared.txt that a merge
// worker of b resolves, and returns that worker.
func conflictingParts(t *testing.T) (*partsFixture, domain.SessionID) {
	t.Helper()
	pf := newPartsFixture(t)
	pf.tick(t, t0)
	parts := pf.parts(t, storeEntry)
	commitOn(t, pf.repo, parts["a"].Branch, map[string]string{"svc/a.go": "a\n", "shared.txt": "start\na\n"})
	commitOn(t, pf.repo, parts["b"].Branch, map[string]string{"web/b.tsx": "b\n", "shared.txt": "start\nb\n"})
	pf.setClock(t0.Add(time.Minute))
	pf.reportDone(t, parts["a"].SessionID, "added the service")
	pf.tick(t, t0.Add(time.Minute))
	pf.setClock(t0.Add(2 * time.Minute))
	pf.reportDone(t, parts["b"].SessionID, "added the page")
	pf.tick(t, t0.Add(2*time.Minute))
	b := pf.parts(t, storeEntry)["b"]
	if b.State != domain.LadoPartConflict || b.MergeSessionID == "" {
		t.Fatalf("part b = %+v, want a merge worker on its conflict", b)
	}
	return pf, b.MergeSessionID
}

// resolveConflict commits the merge worker's result.
func resolveConflict(t *testing.T, pf *partsFixture) {
	t.Helper()
	b := pf.parts(t, storeEntry)["b"]
	commitOn(t, pf.repo, b.MergeBranch, map[string]string{"web/b.tsx": "b\n", "shared.txt": "start\na\nb\n"},
		pf.branch(t, domain.LadoIntegrationBranch("task-1", storeEntry)), pf.branch(t, b.Branch))
}

// leftMergeWorker leaves the merge worker of part b, which is merged.
func leftMergeWorker(t *testing.T) *leftWorker {
	t.Helper()
	pf, id := conflictingParts(t)
	l := &leftWorker{storeFixture: pf.storeFixture, id: id, at: t0.Add(3 * time.Minute)}
	resolveConflict(t, pf)
	pf.sessions.failKills(id, sessionmanager.KillStageOperationGuard, errStop())
	pf.setClock(l.at)
	pf.reportDone(t, id, "kept both lines")
	pf.tick(t, l.at)
	if b := pf.parts(t, storeEntry)["b"]; b.State != domain.LadoPartMerged {
		t.Fatalf("part b = %+v, want it merged though its merge worker runs on", b)
	}
	return l
}

// leftResolveWorker leaves the worker that resolved the PR's conflict.
func leftResolveWorker(t *testing.T) *leftWorker {
	t.Helper()
	rf := newResolveFixture(t)
	rf.exitRun(t)
	rf.tick(t, t0.Add(2*time.Minute))
	l := &leftWorker{storeFixture: rf.storeFixture, id: rf.resolver(t, 1).ID, at: t0.Add(5 * time.Minute)}
	head := rf.pushResolved(t)
	rf.sessions.failKills(l.id, sessionmanager.KillStageOperationGuard, errStop())
	rf.setClock(l.at)
	l.parts().reportDone(t, l.id, "merged main")
	rf.tick(t, l.at)
	if r := rf.resolve(t); r.State != domain.LadoResolveNone || r.Attempts != 0 {
		t.Fatalf("resolve = %+v, want the PR resolved though its worker runs on", r)
	}
	rf.writePR(t, head, domain.PRStateOpen, domain.MergeMergeable, l.at)
	return l
}

// A worker that reported done and did not stop is closed again on the next
// pass, then at growing waits, until it ends; after that nobody closes it
// again. Its slot comes free, the end is audited, and the next pass is asked
// for at once.
func TestAWorkerThatReportedDoneIsClosedUntilItEnds(t *testing.T) {
	for name, leave := range map[string]func(*testing.T) *leftWorker{
		"part": leftPartWorker, "merge": leftMergeWorker, "resolve": leftResolveWorker,
	} {
		t.Run(name, func(t *testing.T) {
			l := leave(t)
			if got := l.kills(); got != 1 {
				t.Fatalf("closes in the first pass = %d, want one", got)
			}
			at := l.at.Add(15 * time.Second)
			l.tick(t, at)
			if got := l.kills(); got != 2 {
				t.Fatalf("closes after the next pass = %d, want a second", got)
			}
			l.tick(t, at.Add(15*time.Second))
			if got := l.kills(); got != 2 {
				t.Fatalf("closes 15 seconds after the second = %d, want none before 30 seconds", got)
			}
			at = at.Add(30 * time.Second)
			l.tick(t, at)
			if got := l.kills(); got != 3 {
				t.Fatalf("closes 30 seconds after the second = %d, want a third", got)
			}

			before, err := l.liveWorkers()
			if err != nil {
				t.Fatal(err)
			}
			select { // The starts of the passes above may have asked for one.
			case <-l.svc.wake:
			default:
			}
			l.sessions.setKillErr(l.id, nil)
			at = at.Add(time.Minute)
			l.tick(t, at)
			if got := l.kills(); got != 4 || !l.terminated(t) {
				t.Fatalf("closes = %d, terminated %v; want the fourth to end it", got, l.terminated(t))
			}
			after, err := l.liveWorkers()
			if err != nil || after != before-1 {
				t.Fatalf("live workers %d, then %d (%v); want one slot freed", before, after, err)
			}
			select {
			case <-l.svc.wake:
			default:
				t.Fatal("the pass that closed the worker asked for no next one")
			}
			payloads := storeAudits(t, l.storeFixture, "execution.stopped")
			var payload struct{ Task, Session, Reason string }
			if len(payloads) != 1 || json.Unmarshal(payloads[0], &payload) != nil ||
				payload.Task != "task-1" || payload.Session != string(l.id) || payload.Reason != "reported_done" {
				t.Fatalf("execution.stopped events = %s, want one for %s", payloads, l.id)
			}
			l.tick(t, at.Add(time.Hour))
			if got := l.kills(); got != 4 {
				t.Fatalf("closes of an ended worker = %d, want none after the fourth", got)
			}
		})
	}
}

// LADO's own message to fix the review's findings does not take the worker
// up: it reports done again, and its close is tried until it ends (#216).
func TestAWorkerThatFixedItsReviewIsClosedAgainToo(t *testing.T) {
	pf, sender := newReviewFixture(t)
	pf.tick(t, t0)
	pf.doneA(t, t0.Add(time.Minute))
	pf.tick(t, t0.Add(time.Minute))
	pf.submit(t, pf.lastReview(t, "a"), domain.LadoPartReviewVerdictChangesRequested, "handle the empty name")
	pf.tick(t, t0.Add(2*time.Minute))
	a := pf.parts(t, storeEntry)["a"]
	if a.State != domain.LadoPartRunning || len(sender.messages()) != 1 {
		t.Fatalf("part a = %+v, messages %v; want the findings sent to its worker", a, sender.messages())
	}
	commitOn(t, pf.repo, a.Branch, map[string]string{"svc/a.go": "package svc // fixed\n"})
	pf.setClock(t0.Add(3 * time.Minute))
	pf.reportDone(t, a.SessionID, "handled the empty name")
	pf.tick(t, t0.Add(3*time.Minute))
	l := &leftWorker{storeFixture: pf.storeFixture, id: a.SessionID, at: t0.Add(4 * time.Minute)}
	if got := l.kills(); got != 0 {
		t.Fatalf("closes before the approval = %d, want none", got)
	}
	pf.sessions.failKills(l.id, sessionmanager.KillStageRuntime, errStop())
	pf.submit(t, pf.lastReview(t, "a"), domain.LadoPartReviewVerdictApproved, "")
	pf.tick(t, l.at)
	if a := pf.parts(t, storeEntry)["a"]; a.State != domain.LadoPartMerged || l.kills() != 1 {
		t.Fatalf("part a = %+v after %d closes, want it merged and one failed close", a, l.kills())
	}
	pf.sessions.setKillErr(l.id, nil)
	pf.tick(t, l.at.Add(15*time.Second))
	if got := l.kills(); got != 2 || !l.terminated(t) {
		t.Fatalf("closes = %d, terminated %v; want the next pass to end it", got, l.terminated(t))
	}
}

// A daemon that starts again knows nothing of the failed closes, and closes
// the workers left on its first pass.
func TestARestartedDaemonClosesTheWorkersLeft(t *testing.T) {
	l := leftPartWorker(t)
	l.sessions.setKillErr(l.id, nil)
	l.restart()
	l.tick(t, l.at.Add(time.Second))
	if got := l.kills(); got != 2 || !l.terminated(t) {
		t.Fatalf("closes = %d, terminated %v; want the first pass to end it", got, l.terminated(t))
	}
}

// A worker whose agent already exited still counts as a live worker until
// its session ends, so it is closed too.
func TestAWorkerWhoseAgentExitedIsClosed(t *testing.T) {
	t.Run("part", func(t *testing.T) {
		l := leftPartWorker(t)
		l.parts().setActivity(t, l.id, domain.ActivityExited, l.at)
		l.sessions.setKillErr(l.id, nil)
		requireClosedOnce(t, l, 1, func() { l.tick(t, l.at.Add(15*time.Second)) })
	})
	// LADO's resolve pass closes no exited resolve worker itself.
	t.Run("resolve", func(t *testing.T) {
		rf := newResolveFixture(t)
		rf.exitRun(t)
		rf.tick(t, t0.Add(2*time.Minute))
		l := &leftWorker{storeFixture: rf.storeFixture, id: rf.resolver(t, 1).ID, at: t0.Add(5 * time.Minute)}
		rf.pushResolved(t)
		rf.setClock(l.at)
		l.parts().reportDone(t, l.id, "merged main")
		l.parts().setActivity(t, l.id, domain.ActivityExited, l.at)
		requireClosedOnce(t, l, 0, func() { l.tick(t, l.at) })
	})
}

// requireClosedOnce checks that pass closes l's worker once, after before
// earlier closes, and frees its slot.
func requireClosedOnce(t *testing.T, l *leftWorker, before int, pass func()) {
	t.Helper()
	live, err := l.liveWorkers()
	if err != nil {
		t.Fatal(err)
	}
	pass()
	left, err := l.liveWorkers()
	if err != nil {
		t.Fatal(err)
	}
	if got := l.kills(); got != before+1 || !l.terminated(t) || left != live-1 {
		t.Fatalf("closes = %d, terminated %v, live workers %d then %d; want it closed and its slot freed", got, l.terminated(t), live, left)
	}
}

// A worker that a person or an orchestrator took up after it first reported
// done, that says it is not done, or that works or waits for a decision is
// never closed by the pass, whether or not a close of it failed before.
func TestAWorkerInUseIsNotClosed(t *testing.T) {
	prompt := func(t *testing.T, l *leftWorker) {
		ctx := context.Background()
		rec, _, err := l.db.GetSession(ctx, l.id)
		if err != nil {
			t.Fatal(err)
		}
		rec.Metadata.LatestUserPromptAt = l.at.Add(time.Second)
		if err := l.db.UpdateSession(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}
	activity := func(state domain.ActivityState) func(*testing.T, *leftWorker) {
		return func(t *testing.T, l *leftWorker) { l.parts().setActivity(t, l.id, state, l.at) }
	}
	for name, use := range map[string]func(*testing.T, *leftWorker){
		"a person wrote to it": prompt,
		"a person wrote to it and it is done again": func(t *testing.T, l *leftWorker) {
			prompt(t, l)
			l.setClock(l.at.Add(5 * time.Second))
			l.parts().reportDone(t, l.id, "did that too")
		},
		"an orchestrator wrote to it": func(t *testing.T, l *leftWorker) {
			ctx := context.Background()
			orchestrator, err := l.db.CreateSession(ctx, domain.SessionRecord{
				ProjectID: "proj-1", Kind: domain.KindOrchestrator, Harness: domain.HarnessClaudeCode, CreatedAt: l.at, UpdatedAt: l.at,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := l.db.RecordSessionInteraction(ctx, l.id, string(orchestrator.ID), l.at.Add(time.Second)); err != nil {
				t.Fatal(err)
			}
		},
		"it was opened again": func(t *testing.T, l *leftWorker) {
			l.raw(t, `UPDATE sessions SET cleanup_generation = 1 WHERE id = ?`, string(l.id))
		},
		"it asks for input": func(t *testing.T, l *leftWorker) {
			at := l.at.Add(time.Second)
			if _, err := l.db.CreateReport(context.Background(), domain.ReportRecord{
				ID: "report-ask", SessionID: l.id, ProjectID: "proj-1", State: domain.ReportNeedsInput, Note: "one more thing?",
				CreatedAt: at, AvailableAt: at, RepeatCount: 1, DeliveryState: domain.ReportPending,
			}); err != nil {
				t.Fatal(err)
			}
		},
		"it works":                activity(domain.ActivityActive),
		"it waits for a decision": activity(domain.ActivityBlocked),
	} {
		for _, restarted := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, restarted %v", name, restarted), func(t *testing.T) {
				l := leftPartWorker(t)
				l.sessions.setKillErr(l.id, nil)
				use(t, l)
				if restarted {
					l.restart()
				}
				for i := 1; i <= 4; i++ {
					l.tick(t, l.at.Add(time.Duration(i)*20*time.Minute))
				}
				if got := l.kills(); got != 1 || l.terminated(t) {
					t.Fatalf("closes = %d, terminated %v; want none after the first", got, l.terminated(t))
				}
			})
		}
	}
}

// settingsDown fails reading the dispatch settings, so that a pass moves no
// part and still ends with closing the workers left.
type settingsDown struct{ *store.Store }

func (settingsDown) LadoDispatchSettings(context.Context) (domain.LadoDispatchSettings, error) {
	return domain.LadoDispatchSettings{}, errors.New("the database is locked")
}

// A worker LADO still needs is not closed, though its newest report is done:
// one whose part waits for its completion check or its review, a merge
// worker of a conflict that is not settled, a resolve worker left to a person.
func TestAWorkerLadoStillNeedsIsNotClosed(t *testing.T) {
	// idlePass runs a pass that only closes the workers left.
	idlePass := func(t *testing.T, sf *storeFixture, at time.Time) {
		t.Helper()
		sf.svc = sf.dispatcher(settingsDown{sf.db}, sf.git)
		sf.setClock(at)
		if err := sf.svc.Tick(context.Background(), at); err == nil {
			t.Fatal("the pass read the settings")
		}
	}
	requireNoKill := func(t *testing.T, sf *storeFixture, id domain.SessionID) {
		t.Helper()
		if killed := sf.sessions.killed(); slices.Contains(killed, id) {
			t.Fatalf("killed %v, want %s left running", killed, id)
		}
	}
	t.Run("running", func(t *testing.T) {
		pf := newPartsFixture(t)
		pf.tick(t, t0)
		a := pf.parts(t, storeEntry)["a"]
		pf.setClock(t0.Add(time.Minute))
		pf.reportDone(t, a.SessionID, "added the service")
		idlePass(t, pf.storeFixture, t0.Add(time.Minute))
		if got := pf.parts(t, storeEntry)["a"]; got.State != domain.LadoPartRunning {
			t.Fatalf("part a = %+v, want it running", got)
		}
		requireNoKill(t, pf.storeFixture, a.SessionID)
	})
	t.Run("done, in review", func(t *testing.T) {
		pf, _ := newReviewFixture(t)
		pf.tick(t, t0)
		pf.doneA(t, t0.Add(time.Minute))
		for i := 1; i <= 3; i++ {
			pf.tick(t, t0.Add(time.Duration(i)*time.Minute))
		}
		a := pf.parts(t, storeEntry)["a"]
		if a.State != domain.LadoPartDone {
			t.Fatalf("part a = %+v, want it done until its verdict", a)
		}
		requireNoKill(t, pf.storeFixture, a.SessionID)
	})
	t.Run("conflict", func(t *testing.T) {
		pf, id := conflictingParts(t)
		pf.setClock(t0.Add(3 * time.Minute))
		pf.reportDone(t, id, "kept both lines")
		idlePass(t, pf.storeFixture, t0.Add(3*time.Minute))
		if b := pf.parts(t, storeEntry)["b"]; b.State != domain.LadoPartConflict {
			t.Fatalf("part b = %+v, want its conflict unsettled", b)
		}
		requireNoKill(t, pf.storeFixture, id)
	})
	t.Run("needs_input", func(t *testing.T) {
		rf := newResolveFixture(t)
		rf.exitRun(t)
		rf.tick(t, t0.Add(2*time.Minute))
		id, pf, at := rf.resolver(t, 1).ID, &partsFixture{storeFixture: rf.storeFixture}, t0.Add(3*time.Minute)
		if _, err := rf.db.CreateReport(context.Background(), domain.ReportRecord{
			ID: "report-ask", SessionID: id, ProjectID: "proj-1", State: domain.ReportNeedsInput, Note: "keep which side?",
			CreatedAt: at, AvailableAt: at, RepeatCount: 1, DeliveryState: domain.ReportPending,
		}); err != nil {
			t.Fatal(err)
		}
		rf.tick(t, at)
		// Even once it says it is done, the resolve is the person's.
		rf.setClock(at.Add(time.Minute))
		pf.reportDone(t, id, "asked")
		rf.tick(t, at.Add(time.Minute))
		if r := rf.resolve(t); r.State != domain.LadoResolveNeedsHuman || r.Attempts != 0 {
			t.Fatalf("resolve = %+v, want it left to a person", r)
		}
		requireNoKill(t, rf.storeFixture, id)
	})
}

// Which workers LADO may close, by where their part or resolve stands.
func TestWhichFinishedWorkersLadoMayClose(t *testing.T) {
	part := func(state domain.LadoPartState, session domain.SessionID) domain.LadoFinishedWorker {
		return domain.LadoFinishedWorker{SessionID: "w", Role: domain.LadoRolePart, PartID: "a", PartState: state, PartSessionID: session}
	}
	merge := func(state domain.LadoPartState, session domain.SessionID) domain.LadoFinishedWorker {
		return domain.LadoFinishedWorker{SessionID: "w", Role: domain.LadoRoleMerge, PartID: "a", PartState: state, PartMergeSessionID: session}
	}
	resolve := func(state domain.LadoResolveState, attempts int) domain.LadoFinishedWorker {
		return domain.LadoFinishedWorker{SessionID: "w", Role: domain.LadoRoleMerge, Resolve: true, ResolveState: state, ResolveAttempts: attempts}
	}
	for name, tt := range map[string]struct {
		worker domain.LadoFinishedWorker
		// want is the answer without, wantClosing with a close that failed.
		want, wantClosing bool
	}{
		"part running":                       {part(domain.LadoPartRunning, "w"), false, false},
		"part done":                          {part(domain.LadoPartDone, "w"), false, true},
		"part merging":                       {part(domain.LadoPartMerging, "w"), true, true},
		"part in conflict":                   {part(domain.LadoPartConflict, "w"), true, true},
		"part merged":                        {part(domain.LadoPartMerged, "w"), true, true},
		"part failed":                        {part(domain.LadoPartFailed, "w"), false, false},
		"part retried by another worker":     {part(domain.LadoPartRunning, "x"), true, true},
		"part waiting for another worker":    {part(domain.LadoPartWaiting, "w"), true, true},
		"merge worker of a conflict":         {merge(domain.LadoPartConflict, "w"), false, false},
		"merge worker of a merged part":      {merge(domain.LadoPartMerged, "w"), true, true},
		"merge worker after another":         {merge(domain.LadoPartConflict, "x"), true, true},
		"merge worker before another":        {merge(domain.LadoPartConflict, ""), true, true},
		"merge worker of a failed part":      {merge(domain.LadoPartFailed, "w"), false, false},
		"resolve worker at work":             {resolve(domain.LadoResolveResolving, 0), false, false},
		"resolve worker of a cleared one":    {resolve(domain.LadoResolveNone, 0), true, true},
		"resolve worker that asked a person": {resolve(domain.LadoResolveNeedsHuman, 0), false, false},
		"resolve worker of the last attempt": {resolve(domain.LadoResolveNeedsHuman, domain.LadoMaxResolveAttempts), true, true},
		"resolve worker after another":       {domain.LadoFinishedWorker{SessionID: "w", Role: domain.LadoRoleMerge}, true, true},
		"integration worker":                 {domain.LadoFinishedWorker{SessionID: "w", Role: domain.LadoRoleIntegration}, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := tt.worker
			w.FirstDoneAt = t0
			for state, rests := range map[domain.ActivityState]bool{
				domain.ActivityIdle: true, domain.ActivityWaitingInput: true, domain.ActivityExited: true,
				domain.ActivityActive: false, domain.ActivityBlocked: false,
			} {
				w.Activity = state
				if got, gotClosing := w.MayClose(false), w.MayClose(true); got != (tt.want && rests) || gotClosing != (tt.wantClosing && rests) {
					t.Fatalf("%s worker: MayClose = %v, %v once closing; want %v, %v", state, got, gotClosing, tt.want && rests, tt.wantClosing && rests)
				}
			}
			w.Activity = domain.ActivityIdle
			w.LatestUserPromptAt, w.LatestInteractionAt = t0.Add(-time.Second), t0.Add(-time.Second)
			if got := w.MayClose(true); got != tt.wantClosing {
				t.Fatalf("written to before done: MayClose = %v, want %v", got, tt.wantClosing)
			}
			for what, taken := range map[string]func(*domain.LadoFinishedWorker){
				"prompt":      func(w *domain.LadoFinishedWorker) { w.LatestUserPromptAt = t0 },
				"interaction": func(w *domain.LadoFinishedWorker) { w.LatestInteractionAt = t0 },
				"reopened":    func(w *domain.LadoFinishedWorker) { w.CleanupGeneration = 1 },
			} {
				used := w
				taken(&used)
				if used.MayClose(true) {
					t.Fatalf("%s since done: the worker may be closed", what)
				}
			}
		})
	}
}

// A worker whose attempt failed after it reported done, and that did not stop,
// holds the last worker slot while the part waits for a new worker. The next
// pass closes it, and the one after starts the new worker.
func TestAWorkerOfAFailedAttemptGivesItsSlotToTheNext(t *testing.T) {
	for name, tt := range map[string]struct {
		start func(*testing.T) (*partsFixture, domain.SessionID)
		// part is the part the worker worked on, state where its failed
		// attempt leaves it and next the start of the new worker.
		part  string
		state domain.LadoPartState
		next  string
	}{
		"part": {func(t *testing.T) (*partsFixture, domain.SessionID) {
			pf := newPartsFixture(t)
			pf.tick(t, t0)
			a := pf.parts(t, storeEntry)["a"]
			gitIn(t, pf.repo, nil, "branch", "-D", a.Branch)
			return pf, a.SessionID
		}, "a", domain.LadoPartWaiting, "lado:lado-queue-1/a/2"},
		// The merge worker reports done without having merged the part.
		"merge": {conflictingParts, "b", domain.LadoPartConflict, "lado:lado-queue-1/merge-b/2"},
	} {
		t.Run(name, func(t *testing.T) {
			pf, id := tt.start(t)
			l := &leftWorker{storeFixture: pf.storeFixture, id: id, at: t0.Add(10 * time.Minute)}
			workers, err := l.liveWorkers()
			if err != nil {
				t.Fatal(err)
			}
			settings := domain.DefaultLadoDispatchSettings()
			settings.MaxWorkers = workers
			if _, err := l.db.SetLadoDispatchSettings(context.Background(), settings, domain.LadoAuditEvent{
				At: l.at, Actor: "test", Action: "dispatch.settings_changed", SubjectKind: "dispatch_settings", SubjectID: "global",
			}); err != nil {
				t.Fatal(err)
			}
			l.sessions.failKills(id, sessionmanager.KillStageOperationGuard, errStop())
			pf.setClock(l.at)
			pf.reportDone(t, id, "done")
			pf.tick(t, l.at)
			part := pf.parts(t, storeEntry)[tt.part]
			if part.State != tt.state || part.WaitingReason != domain.LadoWaitingSlotWorkers || l.kills() != 1 {
				t.Fatalf("part = %+v after %d closes, want it %s for a worker slot after one", part, l.kills(), tt.state)
			}

			l.sessions.setKillErr(id, nil)
			pf.tick(t, l.at.Add(15*time.Second))
			if !l.terminated(t) {
				t.Fatalf("worker %s runs on after %d closes, want the next pass to close it", id, l.kills())
			}
			pf.tick(t, l.at.Add(30*time.Second))
			if spawned := spawnIDs(pf.sessions.spawned()); !slices.Contains(spawned, tt.next) {
				t.Fatalf("spawned %v, want %s in the freed slot", spawned, tt.next)
			}
		})
	}
}

// A failed close stops counting once LADO uses the worker again: a done part
// in review keeps its worker though a close of it failed before.
func TestAFailedCloseOfADonePartIsForgottenOnceLadoUsesTheWorkerAgain(t *testing.T) {
	pf, _ := newReviewFixture(t)
	pf.tick(t, t0)
	a := pf.parts(t, storeEntry)["a"]
	pf.svc.finished[a.SessionID] = finishedClose{failures: 1, stage: "runtime", cause: "unknown"}
	pf.doneA(t, t0.Add(time.Minute))
	pf.tick(t, t0.Add(time.Minute))
	if _, ok := pf.svc.finishedRecord(a.SessionID); ok || slices.Contains(pf.sessions.killed(), a.SessionID) {
		t.Fatalf("record kept %v, kills %v; want the review to forget the close", ok, pf.sessions.killed())
	}
}

// A close that keeps failing holds up nothing: the parts merge, the next part
// and the integration worker start, and no pass returns an error.
func TestAWorkerThatNeverStopsHoldsUpNothing(t *testing.T) {
	l := leftPartWorker(t)
	pf := l.parts()
	pf.repo = l.projects.project.Path
	parts := pf.parts(t, storeEntry)
	if parts["c"].State != domain.LadoPartRunning {
		t.Fatalf("part c = %+v, want it started after a merged", parts["c"])
	}
	for _, id := range []domain.SessionID{parts["b"].SessionID, parts["c"].SessionID} {
		pf.sessions.failKills(id, sessionmanager.KillStageRuntime, context.DeadlineExceeded)
	}
	pf.commitParts(t, "b", "c")
	at := l.at.Add(time.Minute)
	pf.setClock(at)
	pf.reportDone(t, parts["b"].SessionID, "added the page")
	pf.reportDone(t, parts["c"].SessionID, "added the docs")
	pf.tick(t, at)
	for id, part := range pf.parts(t, storeEntry) {
		if part.State != domain.LadoPartMerged {
			t.Fatalf("part %s = %+v, want it merged", id, part)
		}
	}
	spawned := spawnIDs(pf.sessions.spawned())
	if last := spawned[len(spawned)-1]; last != "lado:lado-queue-1/integration/1" {
		t.Fatalf("spawned %v, want the integration worker last", spawned)
	}
	for i := 1; i <= 5; i++ {
		pf.tick(t, at.Add(time.Duration(i)*15*time.Minute))
	}
}

// The pass closes the workers left only after it merged the parts and started
// the workers it could, and starts no further close once one took longer than
// the pass may spend.
func TestAPassClosesTheWorkersLeftLast(t *testing.T) {
	l := leftPartWorker(t)
	pf := l.parts()
	pf.repo = l.projects.project.Path
	ctx := context.Background()
	if err := l.db.SetLadoProjectMaxConcurrent(ctx, "proj-1", 2, domain.LadoAuditEvent{
		At: l.at, Actor: "test", Action: "project.cap_changed", SubjectKind: "project", SubjectID: "proj-1",
	}); err != nil {
		t.Fatal(err)
	}
	settings := domain.DefaultLadoDispatchSettings()
	settings.MaxConcurrent, settings.MaxWorkers = 2, 8
	if _, err := l.db.SetLadoDispatchSettings(ctx, settings, domain.LadoAuditEvent{
		At: l.at, Actor: "test", Action: "dispatch.settings_changed", SubjectKind: "dispatch_settings", SubjectID: "global",
	}); err != nil {
		t.Fatal(err)
	}
	b := pf.parts(t, storeEntry)["b"]
	pf.sessions.failKills(b.SessionID, sessionmanager.KillStageRuntime, context.DeadlineExceeded)
	pf.commitParts(t, "b")
	at := l.at.Add(time.Minute)
	pf.setClock(at)
	pf.reportDone(t, b.SessionID, "added the page")
	pf.queueTask(t, "7", "proj-1")
	in := pf.tasks.inputs["task-7"]
	in.PlanText = task2Plan
	pf.tasks.inputs["task-7"] = in

	seen := false
	pf.sessions.onKill = func(id domain.SessionID) {
		if id != l.id {
			return
		}
		seen = true
		if got := pf.parts(t, storeEntry)["b"]; got.State != domain.LadoPartMerged {
			t.Errorf("part b = %+v when the pass closed a's worker, want it merged", got)
		}
		if spawned := spawnIDs(pf.sessions.spawned()); !slices.Contains(spawned, "lado:lado-queue-7/e/1") || !slices.Contains(spawned, "lado:lado-queue-7/f/1") {
			t.Errorf("spawned %v when the pass closed a's worker, want task-7's parts started", spawned)
		}
	}
	pf.tick(t, at)
	if !seen {
		t.Fatal("the pass did not close a's worker")
	}

	// Both are left now. The first close takes 31 seconds, so the pass leaves
	// the other to the next one.
	at = at.Add(time.Hour)
	before := len(pf.sessions.killed())
	pf.sessions.onKill = func(domain.SessionID) { pf.setClock(pf.clock().Add(31 * time.Second)) }
	pf.tick(t, at)
	first := pf.sessions.killed()[before:]
	if len(first) != 1 {
		t.Fatalf("closes in a slow pass = %v, want one", first)
	}
	pf.sessions.onKill = nil
	pf.tick(t, at.Add(time.Minute))
	if second := pf.sessions.killed()[before+1:]; !slices.Contains(second, l.id) && first[0] != l.id || len(second) == 0 {
		t.Fatalf("closes in the next pass = %v after %v, want the other worker", second, first)
	}
}

// One failure is one warning however often it repeats; another stage or
// cause is another one, and the end is one line with the closes it took.
func TestARepeatedCloseFailureIsLoggedOnce(t *testing.T) {
	l := leftPartWorker(t)
	at := l.at
	pass := func(n int) {
		for range n {
			at = at.Add(11 * time.Minute)
			l.tick(t, at)
		}
	}
	warnings := func(want int) {
		t.Helper()
		if got := strings.Count(l.logs.String(), finishedFailed); got != want {
			t.Fatalf("warnings = %d, want %d\n%s", got, want, l.logs.String())
		}
	}
	pass(3)
	warnings(1)
	for _, want := range []string{"task=task-1", "session=" + string(l.id), "stage=operation_guard", "cause=SESSION_OPERATION_IN_PROGRESS", "attempts=1"} {
		if !strings.Contains(l.logs.String(), want) {
			t.Fatalf("the log lacks %q:\n%s", want, l.logs.String())
		}
	}
	l.sessions.failKills(l.id, sessionmanager.KillStageRuntime, errStop())
	pass(2)
	warnings(2)
	l.sessions.failKills(l.id, sessionmanager.KillStageRuntime, context.DeadlineExceeded)
	pass(2)
	warnings(3)
	if strings.Contains(l.logs.String(), finishedClosed) {
		t.Fatalf("the log says a running worker was closed:\n%s", l.logs.String())
	}
	l.sessions.setKillErr(l.id, nil)
	pass(2)
	warnings(3)
	var closed []string
	for line := range strings.Lines(l.logs.String()) {
		if strings.Contains(line, finishedClosed) {
			closed = append(closed, line)
		}
	}
	if len(closed) != 1 || !strings.Contains(closed[0], "level=INFO") || !strings.Contains(closed[0], "attempts=9") {
		t.Fatalf("lines of the end = %q, want one with 9 attempts", closed)
	}
}

// The record of a worker's failed closes goes once it ended, by LADO's close
// or another way, also when AO ended it and only failed to clean up.
func TestTheRecordOfAClosedWorkerIsDropped(t *testing.T) {
	for name, end := range map[string]func(*testing.T, *leftWorker){
		"closed": func(_ *testing.T, l *leftWorker) { l.sessions.setKillErr(l.id, nil) },
		"ended otherwise": func(t *testing.T, l *leftWorker) {
			endStoreSession(t, l.storeFixture, l.id)
		},
		"ended, cleaning up failed": func(t *testing.T, l *leftWorker) {
			l.sessions.failKills(l.id, sessionmanager.KillStageWorkspace, errors.New("the worktree is busy"))
			l.sessions.onKill = func(id domain.SessionID) { endStoreSession(t, l.storeFixture, id) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := leftPartWorker(t)
			if rec, ok := l.svc.finishedRecord(l.id); !ok || rec.failures != 1 {
				t.Fatalf("record = %+v, %v; want one failure", rec, ok)
			}
			end(t, l)
			l.tick(t, l.at.Add(15*time.Second))
			if len(l.svc.finished) != 0 {
				t.Fatalf("records = %+v, want none", l.svc.finished)
			}
			kills := l.kills()
			l.tick(t, l.at.Add(time.Hour))
			if got := l.kills(); got != kills {
				t.Fatalf("closes = %d after it ended, want %d", got, kills)
			}
		})
	}
}

// The log names the stage and the cause of a failed close and nothing of its
// error: neither a raw error's text nor an API error's message.
func TestAFailedCloseLogsNoSecret(t *testing.T) {
	const raw = "run `git push https://bot:hunter2@example.com/app.git --token=ghp_verysecret`: AO_API_KEY=sk-live-42 exited"
	secrets := []string{"hunter2", "bot:", "example.com", "ghp_verysecret", "--token", "git push", "AO_API_KEY", "sk-live-42"}
	for name, tt := range map[string]struct {
		err   error
		cause string
	}{
		"a raw error":              {errors.New(raw), "unknown"},
		"an API error's message":   {apierr.Conflict("SESSION_BUSY", raw, nil), "SESSION_BUSY"},
		"a wrapped internal error": {apierr.InternalCause("SESSION_KILL_FAILED", raw, errors.New(raw)), "SESSION_KILL_FAILED"},
		"a code that is no code":   {apierr.Conflict(raw, raw, nil), "unknown"},
		"a timeout":                {fmt.Errorf("%s: %w", raw, context.DeadlineExceeded), "timeout"},
		"a cancellation":           {fmt.Errorf("%s: %w", raw, context.Canceled), "canceled"},
		"a refused path":           {&fs.PathError{Op: raw, Path: raw, Err: fs.ErrPermission}, "permission_denied"},
		"a missing path":           {&fs.PathError{Op: raw, Path: raw, Err: fs.ErrNotExist}, "not_found"},
		"a failed command":         {fmt.Errorf("%s: %w", raw, &exec.ExitError{Stderr: []byte(raw)}), "command_failed"},
	} {
		t.Run(name, func(t *testing.T) {
			l := leftPartWorker(t)
			l.sessions.failKills(l.id, sessionmanager.KillStageNativeSession, tt.err)
			l.tick(t, l.at.Add(15*time.Second))
			logs := l.logs.String()
			for _, secret := range secrets {
				if strings.Contains(logs, secret) {
					t.Fatalf("the log holds %q:\n%s", secret, logs)
				}
			}
			if !strings.Contains(logs, "stage=native_session cause="+tt.cause+" attempts=2") {
				t.Fatalf("the log lacks stage native_session and cause %s:\n%s", tt.cause, logs)
			}
		})
	}
}

// Ten failed closes tell a person, once for the session, also after a
// restart; LADO goes on closing.
func TestAPersonHearsOnceOfAWorkerThatDoesNotStop(t *testing.T) {
	l := leftPartWorker(t)
	alerts := func() []domain.LadoAlert {
		t.Helper()
		all, err := l.db.ListLadoAlertsByTask(context.Background(), "task-1")
		if err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(all, func(a domain.LadoAlert) bool { return a.Kind != domain.LadoAlertCloseFailed })
	}
	at := l.at
	failUntil := func(kills int) {
		t.Helper()
		for l.kills() < kills {
			before := l.kills()
			at = at.Add(11 * time.Minute)
			l.tick(t, at)
			if l.kills() != before+1 {
				t.Fatalf("a pass after %d closes made %d", before, l.kills()-before)
			}
		}
	}
	failUntil(9)
	if got := alerts(); len(got) != 0 {
		t.Fatalf("alerts after 9 failures = %+v, want none", got)
	}
	failUntil(10)
	got := alerts()
	if len(got) != 1 || got[0].SessionID != l.id || got[0].Value != 10 || got[0].Level != domain.LadoAlertLevelCrossed {
		t.Fatalf("alerts after 10 failures = %+v, want one", got)
	}
	failUntil(13)
	l.restart()
	failUntil(25)
	if got := alerts(); len(got) != 1 {
		t.Fatalf("alerts after 25 failures and a restart = %+v, want still one", got)
	}
	l.sessions.setKillErr(l.id, nil)
	failUntil(26)
	if !l.terminated(t) {
		t.Fatal("the worker runs on after its close worked")
	}
}

// While a PR still shows its conflict, a new resolve worker waits for the one
// before it to end. That close shares the worker's pace and record, so it
// runs once a pass at most and does not fill the log.
func TestALeftoverResolverThatReportedDoneIsClosedAtOnePace(t *testing.T) {
	l := leftResolveWorker(t)
	rf := &resolveFixture{storeFixture: l.storeFixture, exec: l.session(t, 1).ID}
	rf.writePR(t, strings.Repeat("d", 40), domain.PRStateOpen, domain.MergeConflicting, l.at.Add(time.Second))
	at := l.at
	for want := 2; want <= 5; want++ {
		at = at.Add(11 * time.Minute)
		l.tick(t, at)
		if got := l.kills(); got != want {
			t.Fatalf("closes = %d, want %d: one a pass", got, want)
		}
		l.tick(t, at.Add(time.Second))
		if got := l.kills(); want > 2 && got != want {
			t.Fatalf("closes a second later = %d, want %d", got, want)
		}
	}
	if got := strings.Count(l.logs.String(), "could not stop a"); got != 1 {
		t.Fatalf("warnings = %d, want one:\n%s", got, l.logs.String())
	}
	l.sessions.setKillErr(l.id, nil)
	l.tick(t, at.Add(11*time.Minute))
	if !l.terminated(t) || len(storeAudits(t, l.storeFixture, "resolve.worker_stopped")) != 1 {
		t.Fatalf("terminated %v, want the leftover worker stopped and audited", l.terminated(t))
	}
}

// The waits between two closes: none before the next pass, then 30 seconds
// doubling up to 10 minutes.
func TestTheWaitsBetweenCloses(t *testing.T) {
	want := []time.Duration{0, 30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 10 * time.Minute, 10 * time.Minute}
	for i, wait := range want {
		if got := finishedRetryAfter(i + 1); got != wait {
			t.Errorf("wait after %d failures = %s, want %s", i+1, got, wait)
		}
	}
	if got := finishedRetryAfter(1000); got != finishedRetryMax {
		t.Errorf("wait after 1000 failures = %s, want %s", got, finishedRetryMax)
	}
}
