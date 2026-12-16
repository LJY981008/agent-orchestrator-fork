package store_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

func ladoProjectSetupItem(id string, kind domain.LadoSetupKind, name string, project domain.ProjectID) domain.LadoSetupItem {
	item := ladoSetupItem(id, kind, name)
	item.ProjectID, item.OriginPath = project, ""
	return item
}

// Project items live beside the global item of their name, a project holds a
// name once, and they bind only in their project.
func TestLadoSetupProjectItems(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	ctx := context.Background()
	global := ladoSetupItem("g-model", domain.LadoSetupKindSetting, "model")
	pModel := ladoProjectSetupItem("p-model", domain.LadoSetupKindSetting, "model", "p")
	qModel := ladoProjectSetupItem("q-model", domain.LadoSetupKindSetting, "model", "q")
	for _, item := range []domain.LadoSetupItem{pModel, qModel, global} {
		mustCreateLadoSetupItem(t, s, item)
	}
	if got, want := liveLadoSetup(t, s), []string{"g-model@g-model-v1", "p-model@p-model-v1", "q-model@q-model-v1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("live items = %v, want %v (the global item first)", got, want)
	}
	if item, _ := mustLadoSetupItem(t, s, "p-model"); item.ProjectID != "p" {
		t.Errorf("p-model project = %q", item.ProjectID)
	}
	if item, _ := mustLadoSetupItem(t, s, "g-model"); item.ProjectID != "" {
		t.Errorf("g-model project = %q", item.ProjectID)
	}
	again := ladoProjectSetupItem("p-model-2", domain.LadoSetupKindSetting, "model", "p")
	if err := s.CreateLadoSetupItem(ctx, again, ladoFirstVersions(again)[0], ladoSetupEvent("setup.item_created", "p-model-2", ladoSetupAt), nil); !errors.Is(err, domain.ErrLadoSetupItemExists) {
		t.Errorf("second live item of a project: err = %v", err)
	}
	mcp := ladoProjectSetupItem("p-mcp", domain.LadoSetupKindMCPServer, "github", "p")
	if err := s.CreateLadoSetupItem(ctx, mcp, ladoFirstVersions(mcp)[0], ladoSetupEvent("setup.item_created", "p-mcp", ladoSetupAt), nil); !errors.Is(err, domain.ErrLadoSetupProjectItemKind) {
		t.Errorf("project MCP server item: err = %v", err)
	}

	if _, err := raw.Exec(`INSERT INTO lado_tasks (id, project_id, issue_repo, issue_ref, created_at, updated_at)
		VALUES ('task-p', 'p', 'github:o/r', 'github:o/r#1', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
		       ('task-q', 'q', 'github:o/r', 'github:o/r#2', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	set := func(item domain.LadoSetupItemID, scope domain.LadoRuleScope, scopeID string, state domain.LadoBindingState, inherit bool) error {
		b := domain.LadoSetupBinding{ItemID: item, Scope: scope, ScopeID: scopeID, State: state, UpdatedAt: ladoSetupAt}
		return s.SetLadoSetupBinding(ctx, b, inherit, ladoSetupEvent("setup.binding_set", string(item), ladoSetupAt), nil)
	}
	for _, b := range []struct {
		scope   domain.LadoRuleScope
		scopeID string
		state   domain.LadoBindingState
	}{
		{domain.LadoScopeGlobal, "", domain.LadoBindingOff},
		{domain.LadoScopeProject, "q", domain.LadoBindingForceOn},
		{domain.LadoScopeTask, "task-q", domain.LadoBindingForceOff},
		{domain.LadoScopeTask, "missing", domain.LadoBindingForceOff},
	} {
		if err := set("p-model", b.scope, b.scopeID, b.state, false); !errors.Is(err, domain.ErrLadoSetupProjectItemScope) {
			t.Errorf("binding %s %q: err = %v, want the project scope refusal", b.scope, b.scopeID, err)
		}
	}
	if err := set("p-model", domain.LadoScopeProject, "p", domain.LadoBindingForceOff, false); err != nil {
		t.Errorf("binding in its project: %v", err)
	}
	if err := set("p-model", domain.LadoScopeTask, "task-p", domain.LadoBindingForceOn, false); err != nil {
		t.Errorf("binding in a task of its project: %v", err)
	}
	if err := set("p-model", domain.LadoScopeGlobal, "", "", true); err != nil {
		t.Errorf("removing a Global binding: %v", err)
	}
	if err := set("g-model", domain.LadoScopeProject, "q", domain.LadoBindingForceOff, false); err != nil {
		t.Errorf("a global item's project binding: %v", err)
	}
}

func ladoSplit(id string, project domain.ProjectID) domain.LadoSetupRepoSplit {
	return domain.LadoSetupRepoSplit{
		ID: domain.LadoSetupRepoSplitID(id), ProjectID: project, State: domain.LadoSetupRepoSplitPendingMerge,
		BaseRef: "origin/main", BaseCommit: strings.Repeat("c", 40), PlanSHA256: ladoSHA('d'), ProofNonce: "nonce-" + id,
		OS: "linux", Actor: "human", CreatedAt: ladoSetupAt,
	}
}

// ladoSplitEntries are an agent item, a connector and CLAUDE.md.
func ladoSplitEntries() []domain.LadoSetupRepoSplitEntry {
	base := domain.LadoSetupRepoSplitEntry{
		Tool: domain.LadoSetupToolClaudeCode, OriginalSHA256: ladoSHA('1'), ContentSHA256: ladoSHA('2'),
		ContentKind: domain.LadoSetupContentFile, Size: 5, State: domain.LadoSetupRepoSplitEntryPending,
	}
	agent, connector, instructions := base, base, base
	agent.Position, agent.Target, agent.Kind, agent.Name, agent.RepoPath =
		0, domain.LadoSetupRepoSplitTargetItem, domain.LadoSetupKindAgent, "reviewer.md", ".claude/agents/reviewer.md"
	connector.Position, connector.Target, connector.Kind, connector.Name, connector.RepoPath, connector.Key, connector.ConnectorKey, connector.ContentKind =
		1, domain.LadoSetupRepoSplitTargetConnector, domain.LadoSetupKindMCPServer, "github", ".mcp.json", "github", "github", domain.LadoSetupContentJSON
	instructions.Position, instructions.Target, instructions.Kind, instructions.Name, instructions.RepoPath, instructions.InstructionTarget =
		2, domain.LadoSetupRepoSplitTargetInstructions, domain.LadoSetupKindInstructions, "CLAUDE.md", "CLAUDE.md", domain.LadoSetupInstructionBoth
	return []domain.LadoSetupRepoSplitEntry{agent, connector, instructions}
}

func splitEvent(action, id string) domain.LadoAuditEvent {
	return domain.LadoAuditEvent{At: ladoSetupAt, Actor: "human", Action: action, SubjectKind: domain.LadoAuditSubjectSetupRepoSplit, SubjectID: id}
}

func mustCreateLadoSplit(t *testing.T, s *sqlite.Store, split domain.LadoSetupRepoSplit, entries []domain.LadoSetupRepoSplitEntry) {
	t.Helper()
	if err := s.CreateLadoSetupRepoSplit(context.Background(), split, entries, splitEvent(domain.LadoAuditSetupRepoSplitApproved, string(split.ID)),
		ladoSetupProof(split.ProofNonce, domain.LadoPresenceSetupRepoSplit, split.PlanSHA256)); err != nil {
		t.Fatalf("CreateLadoSetupRepoSplit %s: %v", split.ID, err)
	}
}

func mustLadoSplit(t *testing.T, s *sqlite.Store, id domain.LadoSetupRepoSplitID) (domain.LadoSetupRepoSplit, []domain.LadoSetupRepoSplitEntry) {
	t.Helper()
	split, entries, ok, err := s.LadoSetupRepoSplit(context.Background(), id)
	if err != nil || !ok {
		t.Fatalf("LadoSetupRepoSplit %s = (%v, %v)", id, ok, err)
	}
	return split, entries
}

// A split is recorded pending_merge, records its tasks once, activates its
// entries with the items it creates, and reverts them.
func TestLadoSetupRepoSplitLifecycle(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	ctx := context.Background()
	audits := func(action string) int {
		t.Helper()
		var n int
		if err := raw.QueryRow(`SELECT COUNT(*) FROM lado_audit_events WHERE action = ? AND subject_kind = 'setup_repo_split'`, action).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	later := ladoSetupAt.Add(time.Hour)

	bad := ladoSplitEntries()
	bad[1].Position = 0
	if err := s.CreateLadoSetupRepoSplit(ctx, ladoSplit("s0", "p"), bad, splitEvent("x", "s0"), nil); !errors.Is(err, domain.ErrLadoSetupRepoSplitInvalid) {
		t.Errorf("two entries at one position: err = %v", err)
	}
	if err := s.CreateLadoSetupRepoSplit(ctx, ladoSplit("s0", "p"), nil, splitEvent("x", "s0"), nil); !errors.Is(err, domain.ErrLadoSetupRepoSplitInvalid) {
		t.Errorf("no entries: err = %v", err)
	}

	mustCreateLadoSplit(t, s, ladoSplit("s1", "p"), ladoSplitEntries())
	split, entries := mustLadoSplit(t, s, "s1")
	want := ladoSplit("s1", "p")
	want.UpdatedAt = ladoSetupAt
	if !reflect.DeepEqual(split, want) {
		t.Errorf("split = %+v, want %+v", split, want)
	}
	wantEntries := ladoSplitEntries()
	for i := range wantEntries {
		wantEntries[i].SplitID = "s1"
	}
	if !reflect.DeepEqual(entries, wantEntries) {
		t.Errorf("entries = %+v, want %+v", entries, wantEntries)
	}
	if n := audits(domain.LadoAuditSetupRepoSplitApproved); n != 1 {
		t.Errorf("%d approval events, want 1", n)
	}
	// One open split per project; another project is free.
	other := ladoSplit("s2", "p")
	if err := s.CreateLadoSetupRepoSplit(ctx, other, ladoSplitEntries(), splitEvent("x", "s2"), ladoSetupProof("nonce-s2", "setup.repo_split", other.PlanSHA256)); !errors.Is(err, domain.ErrLadoSetupRepoSplitPending) {
		t.Errorf("second open split: err = %v", err)
	}
	if used, _ := s.LadoPresenceProofUsed(ctx, "nonce-s2"); used {
		t.Error("the refused split kept its proof")
	}
	replay := ladoSplit("q1", "q")
	replay.ProofNonce = "nonce-s1"
	if err := s.CreateLadoSetupRepoSplit(ctx, replay, ladoSplitEntries(), splitEvent("x", "q1"), ladoSetupProof("nonce-s1", "setup.repo_split", replay.PlanSHA256)); !errors.Is(err, domain.ErrLadoPresenceReplayed) {
		t.Errorf("replayed proof: err = %v", err)
	}
	mustCreateLadoSplit(t, s, ladoSplit("q1", "q"), ladoSplitEntries())
	if open, err := s.ListOpenLadoSetupRepoSplits(ctx); err != nil || len(open) != 2 {
		t.Errorf("open splits = %v, %v", open, err)
	}

	if err := s.SetLadoSetupRepoSplitTask(ctx, "s1", "task-1", later); err != nil {
		t.Fatalf("SetLadoSetupRepoSplitTask: %v", err)
	}
	if err := s.SetLadoSetupRepoSplitTask(ctx, "s1", "task-2", later); !errors.Is(err, domain.ErrLadoSetupRepoSplitState) {
		t.Errorf("second task: err = %v", err)
	}
	if err := s.SetLadoSetupRepoSplitRevertTask(ctx, "s1", "task-r", later); !errors.Is(err, domain.ErrLadoSetupRepoSplitState) {
		t.Errorf("revert task while pending: err = %v", err)
	}
	if err := s.SetLadoSetupRepoSplitError(ctx, "s1", "issue tracker down", later); err != nil {
		t.Fatal(err)
	}
	if err := s.SetLadoSetupRepoSplitError(ctx, "missing", "x", later); err != nil {
		t.Errorf("error of a missing split: %v", err)
	}
	if split, _ := mustLadoSplit(t, s, "s1"); split.TaskID != "task-1" || split.Error != "issue tracker down" || !split.UpdatedAt.Equal(later) {
		t.Errorf("split after task and error = %+v", split)
	}
	// A discard needs a split without a task.
	if err := s.AbandonLadoSetupRepoSplit(ctx, "s1", domain.LadoSetupRepoSplitDiscarded, later, splitEvent("x", "s1")); !errors.Is(err, domain.ErrLadoSetupRepoSplitState) {
		t.Errorf("discarding a split with a task: err = %v", err)
	}

	// Activation needs every pending entry and the connector's id.
	item := ladoProjectSetupItem("p-reviewer", domain.LadoSetupKindAgent, "reviewer.md", "p")
	item.CreatedAt = later
	items := []domain.LadoSetupItemWithVersion{{Item: item, Version: ladoSetupVersion("", "p-reviewer-v1", '2', later)}}
	activate := []domain.LadoSetupRepoSplitEntry{
		{Position: 0, ItemID: "p-reviewer"},
		{Position: 1},
		{Position: 2, RulesBeforeSHA256: ladoSHA('3'), RulesAfterSHA256: ladoSHA('4')},
	}
	activated := splitEvent(domain.LadoAuditSetupRepoSplitActivated, "s1")
	if err := s.ActivateLadoSetupRepoSplit(ctx, "s1", later, items, activate, activated); !errors.Is(err, domain.ErrLadoSetupRepoSplitState) {
		t.Errorf("activation before the connector id: err = %v", err)
	}
	if err := s.SetLadoSetupRepoSplitEntryConnector(ctx, "s1", 0, "conn-x"); !errors.Is(err, domain.ErrLadoSetupRepoSplitState) {
		t.Errorf("connector id on an item entry: err = %v", err)
	}
	if err := s.SetLadoSetupRepoSplitEntryConnector(ctx, "s1", 1, "conn-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.ActivateLadoSetupRepoSplit(ctx, "s1", later, items, activate[:2], activated); !errors.Is(err, domain.ErrLadoSetupRepoSplitInvalid) {
		t.Errorf("activation that leaves an entry pending: err = %v", err)
	}
	wrongProject := []domain.LadoSetupItemWithVersion{{Item: ladoProjectSetupItem("x", domain.LadoSetupKindAgent, "reviewer.md", "q"), Version: items[0].Version}}
	if err := s.ActivateLadoSetupRepoSplit(ctx, "s1", later, wrongProject, activate, activated); !errors.Is(err, domain.ErrLadoSetupRepoSplitInvalid) {
		t.Errorf("activation with another project's item: err = %v", err)
	}
	// A live project item of the name rolls the whole activation back.
	taken := ladoProjectSetupItem("p-taken", domain.LadoSetupKindAgent, "reviewer.md", "p")
	mustCreateLadoSetupItem(t, s, taken)
	if err := s.ActivateLadoSetupRepoSplit(ctx, "s1", later, items, activate, activated); !errors.Is(err, domain.ErrLadoSetupItemExists) {
		t.Errorf("activation over a live item: err = %v", err)
	}
	if split, entries := mustLadoSplit(t, s, "s1"); split.State != domain.LadoSetupRepoSplitPendingMerge || entries[0].State != domain.LadoSetupRepoSplitEntryPending {
		t.Errorf("a failed activation changed the split: %s, entry %s", split.State, entries[0].State)
	}
	if err := s.DeleteLadoSetupItem(ctx, "p-taken", ladoSetupAt, ladoSetupEvent("setup.item_deleted", "p-taken", ladoSetupAt)); err != nil {
		t.Fatal(err)
	}
	if err := s.ActivateLadoSetupRepoSplit(ctx, "s1", later, items, activate, activated); err != nil {
		t.Fatalf("ActivateLadoSetupRepoSplit: %v", err)
	}
	split, entries = mustLadoSplit(t, s, "s1")
	if split.State != domain.LadoSetupRepoSplitActive || !split.ActivatedAt.Equal(later) || split.Error != "" {
		t.Errorf("activated split = %+v", split)
	}
	if e := entries[0]; e.State != domain.LadoSetupRepoSplitEntryActive || e.ItemID != "p-reviewer" {
		t.Errorf("item entry = %+v", e)
	}
	if e := entries[1]; e.State != domain.LadoSetupRepoSplitEntryActive || e.ConnectorID != "conn-1" {
		t.Errorf("connector entry = %+v", e)
	}
	if e := entries[2]; e.State != domain.LadoSetupRepoSplitEntryActive || e.RulesBeforeSHA256 != ladoSHA('3') || e.RulesAfterSHA256 != ladoSHA('4') {
		t.Errorf("instructions entry = %+v", e)
	}
	created, versions := mustLadoSetupItem(t, s, "p-reviewer")
	if created.ProjectID != "p" || len(versions) != 1 || versions[0].Version != 1 || versions[0].ItemID != "p-reviewer" {
		t.Errorf("created item = %+v, versions %+v", created, versions)
	}
	if err := s.ActivateLadoSetupRepoSplit(ctx, "s1", later, nil, nil, activated); !errors.Is(err, domain.ErrLadoSetupRepoSplitState) {
		t.Errorf("second activation: err = %v", err)
	}
	if n := audits(domain.LadoAuditSetupRepoSplitActivated); n != 1 {
		t.Errorf("%d activation events, want 1", n)
	}

	// A revert can be cancelled, and completes by deleting the items.
	revertAt := later.Add(time.Hour)
	requested := splitEvent(domain.LadoAuditSetupRepoSplitRevertRequested, "s1")
	if err := s.BeginLadoSetupRepoSplitRevert(ctx, "s1", revertAt, requested, ladoSetupProof("nonce-r1", domain.LadoPresenceSetupRepoSplitRevert, "s1")); err != nil {
		t.Fatalf("BeginLadoSetupRepoSplitRevert: %v", err)
	}
	if err := s.SetLadoSetupRepoSplitRevertTask(ctx, "s1", "task-r1", revertAt); err != nil {
		t.Fatal(err)
	}
	if err := s.CancelLadoSetupRepoSplitRevert(ctx, "s1", revertAt, splitEvent(domain.LadoAuditSetupRepoSplitRevertCancelled, "s1")); err != nil {
		t.Fatal(err)
	}
	if err := s.CompleteLadoSetupRepoSplitRevert(ctx, "s1", revertAt, splitEvent("x", "s1")); !errors.Is(err, domain.ErrLadoSetupRepoSplitState) {
		t.Errorf("completing a revert of an active split: err = %v", err)
	}
	if err := s.BeginLadoSetupRepoSplitRevert(ctx, "s1", revertAt, requested, ladoSetupProof("nonce-r1", domain.LadoPresenceSetupRepoSplitRevert, "s1")); !errors.Is(err, domain.ErrLadoPresenceReplayed) {
		t.Errorf("replayed revert proof: err = %v", err)
	}
	if err := s.BeginLadoSetupRepoSplitRevert(ctx, "s1", revertAt, requested, ladoSetupProof("nonce-r2", domain.LadoPresenceSetupRepoSplitRevert, "s1")); err != nil {
		t.Fatal(err)
	}
	if split, _ := mustLadoSplit(t, s, "s1"); split.State != domain.LadoSetupRepoSplitReverting || split.RevertTaskID != "" {
		t.Errorf("second revert = %+v, want reverting without the old revert task", split)
	}
	// A reverting split blocks a new one in its project.
	if err := s.CreateLadoSetupRepoSplit(ctx, ladoSplit("s2", "p"), ladoSplitEntries(), splitEvent("x", "s2"), nil); !errors.Is(err, domain.ErrLadoSetupRepoSplitPending) {
		t.Errorf("new split beside a reverting one: err = %v", err)
	}
	if err := s.SetLadoSetupRepoSplitRevertTask(ctx, "s1", "task-r2", revertAt); err != nil {
		t.Fatal(err)
	}
	if err := s.CompleteLadoSetupRepoSplitRevert(ctx, "s1", revertAt, splitEvent(domain.LadoAuditSetupRepoSplitReverted, "s1")); err != nil {
		t.Fatalf("CompleteLadoSetupRepoSplitRevert: %v", err)
	}
	split, entries = mustLadoSplit(t, s, "s1")
	if split.State != domain.LadoSetupRepoSplitReverted || !split.EndedAt.Equal(revertAt) || split.RevertTaskID != "task-r2" {
		t.Errorf("reverted split = %+v", split)
	}
	for _, e := range entries {
		if e.State != domain.LadoSetupRepoSplitEntryReverted {
			t.Errorf("entry %d = %s, want reverted", e.Position, e.State)
		}
	}
	if item, _ := mustLadoSetupItem(t, s, "p-reviewer"); item.Live() || !item.DeletedAt.Equal(revertAt) {
		t.Errorf("the reverted item = %+v, want deleted at the revert", item)
	}
	if n := audits(domain.LadoAuditSetupRepoSplitReverted); n != 1 {
		t.Errorf("%d revert events, want 1", n)
	}
}

// A split without a task is discarded, one with a task abandoned for its
// task; a connector that fails its check is skipped while the rest
// activates; and a revert waits for the project's open split.
func TestLadoSetupRepoSplitAbandonAndSkip(t *testing.T) {
	s, _ := openLadoAuditStore(t)
	ctx := context.Background()
	later := ladoSetupAt.Add(time.Hour)

	// Without a task a split is discarded or ends as missing its task.
	mustCreateLadoSplit(t, s, ladoSplit("a1", "p"), ladoSplitEntries())
	if err := s.AbandonLadoSetupRepoSplit(ctx, "a1", "gone", later, splitEvent("x", "a1")); !errors.Is(err, domain.ErrLadoSetupRepoSplitInvalid) {
		t.Errorf("unknown reason: err = %v", err)
	}
	if err := s.AbandonLadoSetupRepoSplit(ctx, "a1", domain.LadoSetupRepoSplitDiscarded, later, splitEvent(domain.LadoAuditSetupRepoSplitAbandoned, "a1")); err != nil {
		t.Fatal(err)
	}
	if split, _ := mustLadoSplit(t, s, "a1"); split.State != domain.LadoSetupRepoSplitAbandoned || split.AbandonReason != domain.LadoSetupRepoSplitDiscarded || !split.EndedAt.Equal(later) {
		t.Errorf("discarded split = %+v", split)
	}
	if err := s.AbandonLadoSetupRepoSplit(ctx, "a1", domain.LadoSetupRepoSplitTaskCancelled, later, splitEvent("x", "a1")); !errors.Is(err, domain.ErrLadoSetupRepoSplitState) {
		t.Errorf("abandoning twice: err = %v", err)
	}

	// With a task it ends as cancelled.
	mustCreateLadoSplit(t, s, ladoSplit("a2", "p"), ladoSplitEntries())
	if err := s.SetLadoSetupRepoSplitTask(ctx, "a2", "task-a2", later); err != nil {
		t.Fatal(err)
	}
	if err := s.AbandonLadoSetupRepoSplit(ctx, "a2", domain.LadoSetupRepoSplitTaskMissing, later, splitEvent("x", "a2")); !errors.Is(err, domain.ErrLadoSetupRepoSplitState) {
		t.Errorf("task_missing with a task: err = %v", err)
	}
	if err := s.AbandonLadoSetupRepoSplit(ctx, "a2", domain.LadoSetupRepoSplitTaskCancelled, later, splitEvent("x", "a2")); err != nil {
		t.Fatal(err)
	}

	// A connector that fails its check is skipped; the rest activates.
	mustCreateLadoSplit(t, s, ladoSplit("a3", "p"), ladoSplitEntries())
	if err := s.SkipLadoSetupRepoSplitEntry(ctx, "a3", 0, domain.LadoSetupRepoSplitReasonConnectorKeyTaken, splitEvent("x", "a3")); !errors.Is(err, domain.ErrLadoSetupRepoSplitState) {
		t.Errorf("skipping an item entry: err = %v", err)
	}
	if err := s.SkipLadoSetupRepoSplitEntry(ctx, "a3", 1, domain.LadoSetupRepoSplitReasonConnectorKeyTaken, splitEvent(domain.LadoAuditSetupRepoSplitEntrySkipped, "a3")); err != nil {
		t.Fatal(err)
	}
	item := ladoProjectSetupItem("a3-reviewer", domain.LadoSetupKindAgent, "reviewer.md", "p")
	if err := s.ActivateLadoSetupRepoSplit(ctx, "a3", later,
		[]domain.LadoSetupItemWithVersion{{Item: item, Version: ladoSetupVersion("", "a3-reviewer-v1", '2', later)}},
		[]domain.LadoSetupRepoSplitEntry{{Position: 0, ItemID: "a3-reviewer"}, {Position: 2, RulesBeforeSHA256: ladoSHA('3'), RulesAfterSHA256: ladoSHA('4')}},
		splitEvent(domain.LadoAuditSetupRepoSplitActivated, "a3")); err != nil {
		t.Fatalf("activation with a skipped connector: %v", err)
	}
	_, entries := mustLadoSplit(t, s, "a3")
	if e := entries[1]; e.State != domain.LadoSetupRepoSplitEntrySkipped || e.SkipReason != domain.LadoSetupRepoSplitReasonConnectorKeyTaken {
		t.Errorf("skipped entry = %+v", e)
	}

	// An active split cannot start its revert while another split of the
	// project waits for its cleanup.
	mustCreateLadoSplit(t, s, ladoSplit("a4", "p"), ladoSplitEntries())
	if err := s.BeginLadoSetupRepoSplitRevert(ctx, "a3", later, splitEvent("x", "a3"), ladoSetupProof("nonce-rv", domain.LadoPresenceSetupRepoSplitRevert, "a3")); !errors.Is(err, domain.ErrLadoSetupRepoSplitPending) {
		t.Errorf("revert beside a pending split: err = %v", err)
	}
	if splits, err := s.ListLadoSetupRepoSplits(ctx, "p"); err != nil || len(splits) != 4 {
		t.Errorf("project splits = %d, %v", len(splits), err)
	}
}
