package ladotask

import (
	"context"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// #257: the run input carries the heavy run turns and the worker CPU cap of
// the dispatch settings, resolved on this computer's cores, which the
// dispatcher writes into every worker's prompt. A failed settings read falls
// back to the automatic values.
func TestLadoRunInputCarriesTheHeavyLimits(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()
	rev := pf.planned(t)
	if _, err := pf.svc.ApprovePlan(ctx, rev.ID, rev.SHA256, policyA, pf.proof(rev.ID)); err != nil {
		t.Fatalf("ApprovePlan: %v", err)
	}
	old := numCPU
	numCPU = func() int { return 20 }
	t.Cleanup(func() { numCPU = old })
	limits := func(t *testing.T) (runs, cpuLimit int) {
		t.Helper()
		in, err := pf.svc.RunInput(ctx, pf.latest(t))
		if err != nil {
			t.Fatalf("RunInput: %v", err)
		}
		return in.HeavyMaxRuns, in.WorkerCPULimit
	}
	set := func(t *testing.T, cpuLimit, heavyRuns int) {
		t.Helper()
		settings, err := pf.store.LadoDispatchSettings(ctx)
		if err != nil {
			t.Fatal(err)
		}
		settings.WorkerCPULimit, settings.MaxHeavyRuns = cpuLimit, heavyRuns
		if _, err := pf.store.SetLadoDispatchSettings(ctx, settings, domain.LadoAuditEvent{
			At: pf.now, Actor: "api", Action: "dispatch.settings_changed", SubjectKind: "dispatch_settings", SubjectID: "global",
		}); err != nil {
			t.Fatal(err)
		}
	}

	// The defaults are automatic: 2 runs and 4 cores on 20 cores.
	if runs, cpuLimit := limits(t); runs != 2 || cpuLimit != 4 {
		t.Fatalf("defaults on 20 cores: runs %d, cap %d; want 2 and 4", runs, cpuLimit)
	}
	// Set values go as they are.
	set(t, 6, 3)
	if runs, cpuLimit := limits(t); runs != 3 || cpuLimit != 6 {
		t.Fatalf("set: runs %d, cap %d; want 3 and 6", runs, cpuLimit)
	}
	// 0 turns each off.
	set(t, 0, 0)
	if runs, cpuLimit := limits(t); runs != 0 || cpuLimit != 0 {
		t.Fatalf("off: runs %d, cap %d; want 0 and 0", runs, cpuLimit)
	}

	// The settings cannot be read: the worker still starts, with the
	// automatic values rather than the stored zeros.
	if _, err := pf.raw.ExecContext(ctx, "DROP TABLE lado_dispatch_settings"); err != nil {
		t.Fatalf("drop the settings: %v", err)
	}
	if _, err := pf.store.LadoDispatchSettings(ctx); err == nil {
		t.Fatal("the settings still read after the table went")
	}
	if runs, cpuLimit := limits(t); runs != 2 || cpuLimit != 4 {
		t.Fatalf("unreadable settings: runs %d, cap %d; want the automatic 2 and 4", runs, cpuLimit)
	}
}
