package ladoverify

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/store"
)

// The daemon's store reads the completion checks the item follows.
var _ CompletionStore = (*store.Store)(nil)

// completionVerifyStore is the fixture's store with completion checks.
type completionVerifyStore struct {
	*verifyStore
	cmu      sync.Mutex
	settings domain.LadoCompletionSettings
	checks   map[domain.SessionID][]domain.LadoCompletionCheck
	done     map[domain.SessionID]domain.LadoCompletionDone
}

func (c *completionVerifyStore) LadoCompletionSettings(context.Context) (domain.LadoCompletionSettings, error) {
	c.cmu.Lock()
	defer c.cmu.Unlock()
	return c.settings, nil
}

func (c *completionVerifyStore) LadoCompletionChecksBySession(_ context.Context, id domain.SessionID) ([]domain.LadoCompletionCheck, error) {
	c.cmu.Lock()
	defer c.cmu.Unlock()
	return append([]domain.LadoCompletionCheck(nil), c.checks[id]...), nil
}

func (c *completionVerifyStore) LatestLadoDoneReport(_ context.Context, id domain.SessionID) (domain.LadoCompletionDone, bool, error) {
	c.cmu.Lock()
	defer c.cmu.Unlock()
	done, ok := c.done[id]
	return done, ok, nil
}

// setMode stores the settings with mode since at.
func (c *completionVerifyStore) setMode(mode domain.LadoCompletionMode, at time.Time) {
	c.cmu.Lock()
	defer c.cmu.Unlock()
	c.settings = domain.LadoCompletionSettings{Mode: mode, MaxChecks: 5, ModeSince: at}
}

// check gives the session a done report and its check of head in mode and
// state, replacing what it had.
func (c *completionVerifyStore) check(session domain.SessionID, mode domain.LadoCompletionMode, state domain.LadoCompletionState, head string) {
	c.cmu.Lock()
	defer c.cmu.Unlock()
	check := domain.LadoCompletionCheck{
		ID: domain.LadoCompletionCheckID("lado-completion-" + string(session)), ExecutionSessionID: session, ReportID: "report-" + string(session),
		Mode: mode, State: state, Heads: map[string]string{"": head}, CreatedAt: t0.Add(time.Minute),
	}
	switch state {
	case domain.LadoCompletionComplete:
		check.Result = domain.LadoCompletionResultComplete
	case domain.LadoCompletionIncomplete, domain.LadoCompletionEscalated:
		check.Result = domain.LadoCompletionResultIncomplete
		check.Missing = []domain.LadoCompletionMissing{{ID: "S2", Reason: "missing"}}
	}
	if state == domain.LadoCompletionEscalated {
		check.Escalation = domain.LadoCompletionSameReason
	}
	c.checks[session] = []domain.LadoCompletionCheck{check}
	c.done[session] = domain.LadoCompletionDone{ReportID: check.ReportID, At: t0.Add(time.Minute)}
}

func newCompletionFixture(t *testing.T) (*approveFixture, *completionVerifyStore) {
	t.Helper()
	var cs *completionVerifyStore
	f := newApproveFixture(t, func(d *Deps) {
		cs = &completionVerifyStore{verifyStore: d.Store.(*verifyStore),
			checks: map[domain.SessionID][]domain.LadoCompletionCheck{}, done: map[domain.SessionID]domain.LadoCompletionDone{}}
		d.Store = cs
	})
	// The executions start at t0: enforce since before then holds them.
	cs.setMode(domain.LadoCompletionEnforce, t0.Add(-time.Hour))
	return f, cs
}

func hasItem(record domain.LadoVerification, kind domain.LadoVerifyKind) bool {
	for _, item := range record.Items {
		if item.Kind == kind {
			return true
		}
	}
	return false
}

// A session that is not enforced and has no enforce check gets no
// completion item: its record, and so its hash, is what it was before
// #122, whether it has observe checks or none, even when the mode is
// enforce now (the run started before the switch).
func TestCompletionNoItemWithoutAnEnforceCheck(t *testing.T) {
	f, cs := newCompletionFixture(t)
	cs.setMode(domain.LadoCompletionEnforce, t0.Add(time.Hour))
	exec := f.add("1", verifyHead1)
	f.tick()
	before := f.record(exec.SessionID, verifyHead1)
	if hasItem(before, domain.LadoVerifyCompletion) {
		t.Fatalf("a record without checks has a completion item: %+v", before.Items)
	}
	for _, state := range []domain.LadoCompletionState{domain.LadoCompletionIncomplete, domain.LadoCompletionComplete} {
		cs.check(exec.SessionID, domain.LadoCompletionObserve, state, verifyHead1)
		f.tick()
		after := f.record(exec.SessionID, verifyHead1)
		if hasItem(after, domain.LadoVerifyCompletion) || verifySHA(t, after) != verifySHA(t, before) {
			t.Fatalf("an observe %s check changed the record: %+v", state, after.Items)
		}
	}
	// The integration approval goes through as before.
	preview := f.preview(exec)
	if _, err := f.approve(exec, preview.SHA256, preview.Confirm, "nonce-observe"); err != nil {
		t.Fatalf("approval of an observed run = %v", err)
	}
}

// An enforced run waits as completion_pending before it has a check: the
// worker has not reported done yet, or the judge loop has not recorded the
// check of its done. Its integration approval is refused until a check
// passes (review of PR #183).
func TestCompletionEnforcedRunWithoutACheckWaits(t *testing.T) {
	f, cs := newCompletionFixture(t)
	exec := f.add("1", verifyHead1)
	f.tick()
	item := verifyItemOf(t, f.record(exec.SessionID, verifyHead1), domain.LadoVerifyCompletion)
	if item.Outcome != domain.LadoVerifyWait || item.Code != domain.LadoCodeCompletionPending {
		t.Fatalf("item = %s %q, want wait completion_pending", item.Outcome, item.Code)
	}
	preview := f.preview(exec)
	_, err := f.approve(exec, preview.SHA256, preview.Confirm, "nonce-pending")
	requireAPIError(t, err, apierr.KindConflict, "LADO_INTEGRATION_NOT_READY")
	if f.store.approvalCount() != 0 {
		t.Fatalf("an enforced run without a passing check was approved")
	}

	cs.check(exec.SessionID, domain.LadoCompletionEnforce, domain.LadoCompletionComplete, verifyHead1)
	f.tick()
	if item := verifyItemOf(t, f.record(exec.SessionID, verifyHead1), domain.LadoVerifyCompletion); item.Outcome != domain.LadoVerifyPass {
		t.Fatalf("item after a passing check = %s %q, want pass", item.Outcome, item.Code)
	}
	preview = f.preview(exec)
	if _, err := f.approve(exec, preview.SHA256, preview.Confirm, "nonce-passed"); err != nil {
		t.Fatalf("approval after a passing check = %v", err)
	}
}

// LADO only observes a multi-repository run: one with several PRs gets no
// completion item under enforce, and neither does a run whose checks the
// judge loop recorded as observe (it found the worker's folder in several
// repositories). Either would otherwise wait as completion_pending for an
// enforce check that never comes.
func TestCompletionNoItemForAnObservedMultiRepositoryRun(t *testing.T) {
	f, cs := newCompletionFixture(t)
	exec := domain.LadoExecution{SessionID: "lado-multi", Role: domain.LadoRoleSingle, StartedAt: t0, PRRepos: []string{"back", "front"}}
	if item, ok := f.svc.completionItem(f.ctx, headInputs{exec: exec}); ok {
		t.Fatalf("a run with several PRs has a completion item: %+v", item)
	}
	exec.PRRepos = nil
	cs.check(exec.SessionID, domain.LadoCompletionObserve, domain.LadoCompletionIncomplete, verifyHead1)
	if item, ok := f.svc.completionItem(f.ctx, headInputs{exec: exec}); ok {
		t.Fatalf("a run the judge loop observed has a completion item: %+v", item)
	}
}

// An enforce check's item follows the gate: pending before the newest
// done's check is judged, incomplete, escalated (fail), and pass only when
// the checked head is the PR head or an ancestor of it (stale otherwise).
// The item is never a fix request.
func TestCompletionItemFollowsTheEnforceGate(t *testing.T) {
	f, cs := newCompletionFixture(t)
	exec := f.add("1", verifyHead1)
	f.git.setAncestor(verifyHead3, verifyHead1)
	for name, tc := range map[string]struct {
		state   domain.LadoCompletionState
		head    string
		newDone bool
		outcome domain.LadoVerifyOutcome
		code    string
	}{
		"waiting":                {domain.LadoCompletionWaiting, verifyHead1, false, domain.LadoVerifyWait, domain.LadoCodeCompletionPending},
		"judging":                {domain.LadoCompletionJudging, verifyHead1, false, domain.LadoVerifyWait, domain.LadoCodeCompletionPending},
		"a newer done":           {domain.LadoCompletionComplete, verifyHead1, true, domain.LadoVerifyWait, domain.LadoCodeCompletionPending},
		"incomplete":             {domain.LadoCompletionIncomplete, verifyHead1, false, domain.LadoVerifyWait, domain.LadoCodeCompletionIncomplete},
		"escalated":              {domain.LadoCompletionEscalated, verifyHead1, false, domain.LadoVerifyFail, domain.LadoCodeCompletionEscalated},
		"complete at the head":   {domain.LadoCompletionComplete, verifyHead1, false, domain.LadoVerifyPass, ""},
		"complete at an earlier": {domain.LadoCompletionComplete, verifyHead3, false, domain.LadoVerifyPass, ""},
		"complete off the head":  {domain.LadoCompletionComplete, verifyHead4, false, domain.LadoVerifyWait, domain.LadoCodeCompletionStale},
	} {
		cs.check(exec.SessionID, domain.LadoCompletionEnforce, tc.state, tc.head)
		if tc.newDone {
			cs.cmu.Lock()
			cs.done[exec.SessionID] = domain.LadoCompletionDone{ReportID: "report-newer", At: t0.Add(2 * time.Minute)}
			cs.cmu.Unlock()
		}
		f.tick()
		record := f.record(exec.SessionID, verifyHead1)
		item := verifyItemOf(t, record, domain.LadoVerifyCompletion)
		if item.Outcome != tc.outcome || item.Code != tc.code {
			t.Errorf("%s: item = %s %q, want %s %q", name, item.Outcome, item.Code, tc.outcome, tc.code)
		}
		if last := record.Items[len(record.Items)-1]; last.Kind != domain.LadoVerifyCompletion {
			t.Errorf("%s: the completion item is not last: %+v", name, record.Items)
		}
		if tc.state == domain.LadoCompletionEscalated && !strings.Contains(string(item.Details), `"escalation":"same_reason"`) {
			t.Errorf("%s: details = %s, want the escalation", name, item.Details)
		}
	}
	for _, message := range f.sender.to(exec.SessionID) {
		if strings.Contains(message, "completion") {
			t.Fatalf("LADO asked the worker to fix the completion item: %s", message)
		}
	}
}

// An escalated run fails its item and its integration approval is refused;
// lowering the mode releases it as completion_released, and the approval
// goes through.
func TestCompletionEscalatedBlocksApprovalUntilTheModeIsLowered(t *testing.T) {
	f, cs := newCompletionFixture(t)
	exec := f.add("1", verifyHead1)
	cs.check(exec.SessionID, domain.LadoCompletionEnforce, domain.LadoCompletionEscalated, verifyHead1)
	f.tick()
	preview := f.preview(exec)
	_, err := f.approve(exec, preview.SHA256, preview.Confirm, "nonce-escalated")
	requireAPIError(t, err, apierr.KindConflict, "LADO_INTEGRATION_NOT_READY")
	if f.store.approvalCount() != 0 {
		t.Fatalf("an escalated run was approved")
	}

	for _, mode := range []domain.LadoCompletionMode{domain.LadoCompletionObserve, domain.LadoCompletionOff} {
		cs.setMode(mode, t0.Add(2*time.Hour))
		f.tick()
		item := verifyItemOf(t, f.record(exec.SessionID, verifyHead1), domain.LadoVerifyCompletion)
		if item.Outcome != domain.LadoVerifyPass || item.Code != domain.LadoCodeCompletionReleased {
			t.Fatalf("mode %s: item = %s %q, want pass completion_released", mode, item.Outcome, item.Code)
		}
	}
	// Enforce again, but since after the run began: still released.
	cs.setMode(domain.LadoCompletionEnforce, t0.Add(3*time.Hour))
	f.tick()
	if item := verifyItemOf(t, f.record(exec.SessionID, verifyHead1), domain.LadoVerifyCompletion); item.Code != domain.LadoCodeCompletionReleased {
		t.Fatalf("enforce restarted after the run: item = %s %q, want released", item.Outcome, item.Code)
	}
	preview = f.preview(exec)
	if _, err := f.approve(exec, preview.SHA256, preview.Confirm, "nonce-released"); err != nil {
		t.Fatalf("approval of a released run = %v", err)
	}
}

// A complete run keeps the same record, and so its approval, when the mode
// is lowered: its gate passed already.
func TestCompletionLoweredModeKeepsACompleteRecordsHash(t *testing.T) {
	f, cs := newCompletionFixture(t)
	exec := f.add("1", verifyHead1)
	cs.check(exec.SessionID, domain.LadoCompletionEnforce, domain.LadoCompletionComplete, verifyHead1)
	f.tick()
	before := f.record(exec.SessionID, verifyHead1)
	if item := verifyItemOf(t, before, domain.LadoVerifyCompletion); item.Outcome != domain.LadoVerifyPass || item.Code != "" {
		t.Fatalf("item = %s %q, want pass", item.Outcome, item.Code)
	}
	preview := f.preview(exec)
	if _, err := f.approve(exec, preview.SHA256, preview.Confirm, "nonce-complete"); err != nil {
		t.Fatalf("approval of a complete run = %v", err)
	}
	cs.setMode(domain.LadoCompletionObserve, t0.Add(2*time.Hour))
	f.tick()
	if after := f.record(exec.SessionID, verifyHead1); verifySHA(t, after) != verifySHA(t, before) {
		t.Fatalf("lowering the mode changed a complete run's record: %+v", after.Items)
	}
	if n := f.store.approvalCount(); n != 1 {
		t.Fatalf("approvals = %d, want the one recorded", n)
	}
}

// A part, merge or resolve execution gets no completion item here: the part
// gate holds parts.
func TestCompletionItemOnlyForSingleAndIntegration(t *testing.T) {
	f, cs := newCompletionFixture(t)
	exec := f.add("1", verifyHead1)
	f.store.update(exec.SessionID, func(e *domain.LadoExecution) { e.Role = domain.LadoRoleMerge })
	cs.check(exec.SessionID, domain.LadoCompletionEnforce, domain.LadoCompletionEscalated, verifyHead1)
	f.tick()
	if hasItem(f.record(exec.SessionID, verifyHead1), domain.LadoVerifyCompletion) {
		t.Fatal("a merge execution got a completion item")
	}
	f.store.update(exec.SessionID, func(e *domain.LadoExecution) { e.Role = domain.LadoRoleIntegration })
	f.tick()
	if item := verifyItemOf(t, f.record(exec.SessionID, verifyHead1), domain.LadoVerifyCompletion); item.Outcome != domain.LadoVerifyFail {
		t.Fatalf("an integration execution's item = %s, want fail", item.Outcome)
	}
}
