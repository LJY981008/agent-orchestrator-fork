package ladoqueue

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// movedTo is the registered account the fake picks while the default
// account is at its limit (#161).
const movedTo = "acct-2"

// requireMoved checks that a start's audit payload names the account it
// started on and the limited default account.
func requireMoved(t *testing.T, action string, payload json.RawMessage) {
	t.Helper()
	var got map[string]any
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatal(err)
	}
	if got["account"] != "claude:"+movedTo || got["limitedAccount"] != "claude:device-claude" {
		t.Fatalf("%s payload %s, want account claude:%s and limitedAccount claude:device-claude", action, payload, movedTo)
	}
}

// requireUnmoved checks that a start on the default account records no
// account fields, as before #161.
func requireUnmoved(t *testing.T, action string, payload json.RawMessage) {
	t.Helper()
	var got map[string]any
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["account"]; ok {
		t.Fatalf("%s payload %s names an account on the default account", action, payload)
	}
	if _, ok := got["limitedAccount"]; ok {
		t.Fatalf("%s payload %s names a limited account on the default account", action, payload)
	}
}

// A single worker whose default account is at its limit starts at once on
// the account the move picked, with the approved harness and model, and its
// start records both accounts; without a limit it starts on the default
// account and records neither.
func TestASingleWorkerStartsOnTheAccountThePickChose(t *testing.T) {
	for _, c := range []struct {
		name    string
		limits  *fakeAccountLimits
		account string
	}{
		{"default account limited", &fakeAccountLimits{resetAt: t0.Add(time.Hour), account: movedTo}, movedTo},
		{"no limit", &fakeAccountLimits{account: movedTo}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.tasks.input.Snapshot = stagedSnapshot()
			f.svc.deps.AccountLimits = c.limits
			f.store.add(testEntry("entry-1", t0.Add(-10*time.Minute)))

			f.tick(t, t0)

			spawned := f.sessions.spawned()
			if len(spawned) != 1 || spawned[0].AgentAccountID != c.account || spawned[0].AgentConfig != stagedExecution ||
				spawned[0].Harness != domain.HarnessClaudeCode {
				t.Fatalf("spawned %+v, want one worker on account %q with %+v", spawned, c.account, stagedExecution)
			}
			if e := f.store.entry("entry-1"); e.WaitingReason != "" {
				t.Fatalf("entry = %+v, want it started", e)
			}
			if asks := c.limits.asks(); !slices.Equal(asks, []string{"opus"}) {
				t.Fatalf("asked about models %v, want the execution stage's opus", asks)
			}
			var dispatched []domain.LadoAuditEvent
			for _, ev := range f.store.audited() {
				if ev.Action == "execution.dispatched" {
					dispatched = append(dispatched, ev)
				}
			}
			if len(dispatched) != 1 {
				t.Fatalf("execution.dispatched events %+v, want one", dispatched)
			}
			if c.account != "" {
				requireMoved(t, "execution.dispatched", dispatched[0].Payload)
			} else {
				requireUnmoved(t, "execution.dispatched", dispatched[0].Payload)
			}
		})
	}
}

// Part, merge and integration workers start on the picked account, each
// checked with its own stage's model, and every start records both accounts.
func TestPartsMergeAndIntegrationWorkersStartOnThePickedAccount(t *testing.T) {
	pf := newPartsFixture(t)
	pf.tasks.input.Snapshot = stagedSnapshot()
	limits := &fakeAccountLimits{resetAt: t0.Add(24 * time.Hour), account: movedTo}
	pf.svc.deps.AccountLimits = limits
	integration := domain.LadoIntegrationBranch("task-1", storeEntry)

	pf.tick(t, t0)
	parts := pf.parts(t, storeEntry)
	commitOn(t, pf.repo, "lado/task-1/1/a", map[string]string{"svc/a.go": "package svc\n", "shared.txt": "start\na\n"})
	pf.reportDone(t, parts["a"].SessionID, "a done")
	pf.tick(t, t0.Add(time.Minute))
	headA := pf.branch(t, integration)
	bTip := commitOn(t, pf.repo, "lado/task-1/1/b", map[string]string{"web/b.tsx": "export {}\n", "shared.txt": "start\nb\n"})
	pf.reportDone(t, parts["b"].SessionID, "b done")
	pf.tick(t, t0.Add(2*time.Minute))
	if b := pf.parts(t, storeEntry)["b"]; b.State != domain.LadoPartConflict || b.MergeSessionID == "" {
		t.Fatalf("part b = %+v, want a merge worker", b)
	}
	commitOn(t, pf.repo, "lado/task-1/1/c", map[string]string{"docs/c.md": "c\n"})
	pf.reportDone(t, pf.parts(t, storeEntry)["c"].SessionID, "c done")
	pf.tick(t, t0.Add(3*time.Minute))
	commitOn(t, pf.repo, "lado/task-1/1/merge-b", map[string]string{"web/b.tsx": "export {}\n", "shared.txt": "start\na\nb\n"}, headA, bTip)
	pf.reportDone(t, pf.parts(t, storeEntry)["b"].MergeSessionID, "kept both")
	pf.tick(t, t0.Add(4*time.Minute))

	spawned := pf.sessions.spawned()
	if len(spawned) != 5 || spawned[4].ClientRequestID != "lado:lado-queue-1/integration/1" {
		t.Fatalf("spawned %v, want three parts, a merge worker and the integration worker", spawnIDs(spawned))
	}
	for _, cfg := range spawned {
		want := stagedExecution
		if cfg.ClientRequestID == "lado:lado-queue-1/integration/1" {
			want = stagedIntegration
		}
		if cfg.AgentAccountID != movedTo || cfg.AgentConfig != want || cfg.Harness != domain.HarnessClaudeCode {
			t.Fatalf("%s spawned on account %q with %+v, want %s with %+v", cfg.ClientRequestID, cfg.AgentAccountID, cfg.AgentConfig, movedTo, want)
		}
	}
	asks := limits.asks()
	if !slices.Contains(asks, "opus") || !slices.Contains(asks, "sonnet") || slices.ContainsFunc(asks, func(m string) bool { return m != "opus" && m != "sonnet" }) {
		t.Fatalf("asked about models %v, want the execution's opus and the integration's sonnet", asks)
	}
	for _, c := range []struct {
		action string
		count  int
	}{{"part.dispatched", 3}, {"part.merge_dispatched", 1}, {"integration.dispatched", 1}} {
		payloads := storeAudits(t, pf.storeFixture, c.action)
		if len(payloads) != c.count {
			t.Fatalf("%d %s events, want %d", len(payloads), c.action, c.count)
		}
		for _, p := range payloads {
			requireMoved(t, c.action, p)
		}
	}
}

// A resolve worker is checked with the resolve stage's model and starts on
// the picked account; its start records both accounts.
func TestAResolveWorkerStartsOnThePickedAccount(t *testing.T) {
	rf := newResolveFixture(t)
	rf.tasks.input.Snapshot = stagedSnapshot()
	limits := &fakeAccountLimits{resetAt: t0.Add(24 * time.Hour), account: movedTo}
	rf.svc.deps.AccountLimits = limits
	rf.exitRun(t)
	rf.tick(t, t0.Add(3*time.Minute))

	spawns := rf.resolveSpawns()
	if len(spawns) != 1 || spawns[0].AgentAccountID != movedTo || spawns[0].AgentConfig != stagedResolve {
		t.Fatalf("resolve spawns = %+v, want one on %s with %+v", spawns, movedTo, stagedResolve)
	}
	if asks := limits.asks(); !slices.Contains(asks, "haiku") {
		t.Fatalf("asked about models %v, want the resolve stage's haiku", asks)
	}
	payloads := storeAudits(t, rf.storeFixture, "resolve.dispatched")
	if len(payloads) != 1 {
		t.Fatalf("%d resolve.dispatched events, want one", len(payloads))
	}
	requireMoved(t, "resolve.dispatched", payloads[0])
}

// A part reviewer starts on the account its own check picked, and its start
// records both accounts; on the default account it records neither.
func TestAPartReviewerStartsOnThePickedAccount(t *testing.T) {
	for _, moved := range []bool{true, false} {
		t.Run(map[bool]string{true: "default account limited", false: "no limit"}[moved], func(t *testing.T) {
			pf, _ := newReviewFixture(t)
			pf.tick(t, t0)
			limits := &fakeAccountLimits{account: movedTo}
			if moved {
				limits.resetAt = t0.Add(24 * time.Hour)
			}
			pf.svc.deps.AccountLimits = limits
			pf.doneA(t, t0.Add(time.Minute))
			pf.tick(t, t0.Add(time.Minute))

			spawns := reviewerSpawns(pf.sessions.spawned())
			want := map[bool]string{true: movedTo, false: ""}[moved]
			if len(spawns) != 1 || spawns[0].AgentAccountID != want {
				t.Fatalf("reviewer spawns = %+v, want one on account %q", spawns, want)
			}
			if asks := limits.asks(); !slices.Contains(asks, spawns[0].AgentConfig.Model) {
				t.Fatalf("asked about models %v, want the reviewer's %q", asks, spawns[0].AgentConfig.Model)
			}
			payloads := storeAudits(t, pf.storeFixture, "part_review.started")
			if len(payloads) != 1 {
				t.Fatalf("%d part_review.started events, want one", len(payloads))
			}
			if moved {
				requireMoved(t, "part_review.started", payloads[0])
			} else {
				requireUnmoved(t, "part_review.started", payloads[0])
			}
		})
	}
}
