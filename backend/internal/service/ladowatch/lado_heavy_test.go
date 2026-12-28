package ladowatch

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// fakeHeavyRuns is the contract's HeavyRuns side (ladoheavy.Board.Active)
// for these tests: the sessions that wait for or hold a heavy run turn.
type fakeHeavyRuns struct {
	mu     sync.Mutex
	active map[domain.SessionID]bool
	asked  int
}

func (f *fakeHeavyRuns) Active(session domain.SessionID) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked++
	return f.active[session]
}

func (f *fakeHeavyRuns) set(session domain.SessionID, active bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active[session] = active
}

func (f *fixture) withHeavyRuns() *fakeHeavyRuns {
	heavy := &fakeHeavyRuns{active: map[domain.SessionID]bool{}}
	f.svc.deps.HeavyRuns = heavy
	return heavy
}

// #257: a worker that rests while it waits for or holds a heavy run turn is
// not stalled; once the run ends, its quiet time counts from the last tick
// that saw the run.
func TestLadoHeavyRunIsNotAStall(t *testing.T) {
	f := newFixture(t)
	heavy := f.withHeavyRuns()
	stall := domain.LadoWatchDefaults().Stall()

	heavy.set(worker1, true)
	seen := t0.Add(stall + time.Hour)
	f.tick(t0.Add(stall))
	f.tick(seen)
	if len(f.msgs.texts()) != 0 || f.watch().StallState != domain.LadoStallNone {
		t.Fatalf("a worker in a heavy run stalled: sent %v, watch %+v", f.msgs.texts(), f.watch().LadoWatchStall)
	}

	// The run ended right after the last tick that saw it: the quiet time
	// starts there, not at the worker's last turn.
	heavy.set(worker1, false)
	f.tick(seen.Add(stall - time.Minute))
	if len(f.msgs.texts()) != 0 || f.watch().StallState != domain.LadoStallNone {
		t.Fatalf("stalled before the stall time after the run: sent %v", f.msgs.texts())
	}
	f.tick(seen.Add(stall))
	if !slices.Equal(f.msgs.texts(), []string{domain.LadoWakeStallNudgeText}) || f.watch().StallState != domain.LadoStallStalled {
		t.Fatalf("not stalled a stall time after the run: sent %v, watch %+v", f.msgs.texts(), f.watch().LadoWatchStall)
	}

	// A stalled worker that starts a heavy run is no longer stalled.
	heavy.set(worker1, true)
	f.tick(seen.Add(stall + time.Minute))
	if f.watch().StallState != domain.LadoStallNone {
		t.Fatalf("a stalled worker that went into a heavy run is still stalled: %+v", f.watch().LadoWatchStall)
	}

	// A worker that leaves LADO's runs is forgotten.
	f.store.mu.Lock()
	f.store.execs = nil
	f.store.mu.Unlock()
	f.tick(seen.Add(stall + 2*time.Minute))
	f.svc.mu.Lock()
	left := len(f.svc.heavySeen)
	f.svc.mu.Unlock()
	if left != 0 {
		t.Fatalf("heavy run sightings %d after the worker left, want none", left)
	}
}

// A busy worker is not asked about heavy runs: its own activity keeps it
// from stalling, so the board is read only for resting workers.
func TestLadoHeavyRunsAskedOnlyForRestingWorkers(t *testing.T) {
	f := newFixture(t)
	heavy := f.withHeavyRuns()
	f.work(t0)
	f.tick(t0.Add(time.Hour))
	if heavy.asked != 0 {
		t.Fatalf("asked the board %d times for a busy worker", heavy.asked)
	}
	f.endTurn(domain.TurnStateCompleted, "", t0.Add(time.Hour))
	f.rest(t0.Add(time.Hour))
	f.tick(t0.Add(time.Hour + time.Minute))
	if heavy.asked != 1 {
		t.Fatalf("asked the board %d times for a resting worker, want once", heavy.asked)
	}
}
