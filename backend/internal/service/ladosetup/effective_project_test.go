package ladosetup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
)

// projectItem stores a live item of project made in LADO whose version 1
// holds content, and returns it with that version.
func (f *effectiveFixture) projectItem(project domain.ProjectID, kind domain.LadoSetupKind, name, content string) domain.LadoSetupItemWithVersion {
	f.t.Helper()
	f.items++
	id := domain.LadoSetupItemID(fmt.Sprintf("setup-%d", f.items))
	sum, err := f.blobs.Put([]byte(content))
	if err != nil {
		f.t.Fatal(err)
	}
	contentKind := domain.LadoSetupContentFile
	if isKeyKind(kind) {
		contentKind = domain.LadoSetupContentJSON
	}
	item := domain.LadoSetupItem{ID: id, Tool: domain.LadoSetupToolClaudeCode, Kind: kind, Name: name, ProjectID: project, CreatedAt: scanAt}
	v := domain.LadoSetupItemVersion{ID: domain.LadoSetupItemVersionID(string(id) + "-v1"), ItemID: id, Version: 1, ContentKind: contentKind, SHA256: sum, Size: int64(len(content)), Actor: "api", CreatedAt: scanAt}
	if err := f.store.CreateLadoSetupItem(context.Background(), item, v,
		domain.LadoAuditEvent{At: scanAt, Actor: "api", Action: "setup.item_created", SubjectKind: "setup_item", SubjectID: string(id), Payload: json.RawMessage(`{}`)},
		nil); err != nil {
		f.t.Fatal(err)
	}
	return domain.LadoSetupItemWithVersion{Item: item, Version: v}
}

// itemsByID are a resolution's items by id.
func itemsByID(res ladopolicy.SetupResolution) map[domain.LadoSetupItemID]ladopolicy.SetupItemState {
	out := map[domain.LadoSetupItemID]ladopolicy.SetupItemState{}
	for _, it := range res.Items {
		out[it.ItemID] = it
	}
	return out
}

func sortedIDs(ids ...domain.LadoSetupItemID) []domain.LadoSetupItemID {
	slices.Sort(ids)
	return ids
}

func resolvedIDs(res ladopolicy.SetupResolution) []domain.LadoSetupItemID {
	ids := []domain.LadoSetupItemID{}
	for _, it := range res.Items {
		ids = append(ids, it.ItemID)
	}
	slices.Sort(ids)
	return ids
}

// TestEffectiveSetupScopesProjectItems is issue #119 decision 3 in
// resolution: a project's items are in its effective setup only, where an
// agent or a plain settings key takes the place of the global item of its
// name and a merged key keeps both. A change to a project item reaches no
// other scope, and removing a project item brings the global one back.
func TestEffectiveSetupScopesProjectItems(t *testing.T) {
	f := newEffectiveFixture(t, nil)
	claude := func(project domain.ProjectID) ladopolicy.SetupScope {
		return ladopolicy.SetupScope{ProjectID: project, Harness: domain.HarnessClaudeCode}
	}
	gAgent := f.item(domain.LadoSetupToolClaudeCode, domain.LadoSetupKindAgent, "reviewer.md", "global reviewer\n")
	gModel := f.item(domain.LadoSetupToolClaudeCode, domain.LadoSetupKindSetting, "model", `"sonnet"`)
	gHooks := f.item(domain.LadoSetupToolClaudeCode, domain.LadoSetupKindSetting, "hooks", `{"Stop":[{"hooks":[{"type":"command","command":"bell"}]}]}`)
	demoAgent := f.projectItem("demo", domain.LadoSetupKindAgent, "reviewer.md", "demo reviewer\n")
	demoModel := f.projectItem("demo", domain.LadoSetupKindSetting, "model", `"opus"`)
	demoHooks := f.projectItem("demo", domain.LadoSetupKindSetting, "hooks", `{"Stop":[{"hooks":[{"type":"command","command":"notify"}]}]}`)
	demoSkill := f.projectItem("demo", domain.LadoSetupKindSkill, "plan", "plan\n")
	otherCommand := f.projectItem("other", domain.LadoSetupKindCommand, "ship.md", "ship\n")

	demo := f.effective(claude("demo"))
	if got, want := resolvedIDs(demo), sortedIDs(demoAgent.Item.ID, demoModel.Item.ID, gHooks, demoHooks.Item.ID, demoSkill.Item.ID); !slices.Equal(got, want) {
		t.Fatalf("demo resolves %v, want its own items in place of the global agent and model, and both hooks %v", got, want)
	}
	for id, it := range itemsByID(demo) {
		if !it.On {
			t.Errorf("item %s is off for demo", id)
		}
	}
	if got, want := resolvedIDs(f.effective(claude("other"))), sortedIDs(gAgent, gModel, gHooks, otherCommand.Item.ID); !slices.Equal(got, want) {
		t.Fatalf("other resolves %v, want the global items and its command %v", got, want)
	}
	global := sortedIDs(gAgent, gModel, gHooks)
	for _, project := range []domain.ProjectID{"", "unknown"} {
		if got := resolvedIDs(f.effective(claude(project))); !slices.Equal(got, global) {
			t.Fatalf("project %q resolves %v, want the global items only %v", project, got, global)
		}
	}
	// A Codex scope gets no Claude Code project item.
	if got := f.effective(ladopolicy.SetupScope{ProjectID: "demo", Harness: domain.HarnessCodex}).Items; len(got) != 0 {
		t.Fatalf("Codex scope of demo resolves %v, want nothing", got)
	}

	// A new version of demo's model reaches demo and nothing else.
	next := demoModel
	next.Version.ID, next.Version.Version, next.Version.SHA256 = "demo-model-v2", 2, sumOf([]byte(`"haiku"`))
	edit := &ladopolicy.SetupChange{Item: &next, Content: []byte(`"haiku"`)}
	for _, project := range []domain.ProjectID{"other", ""} {
		scope := claude(project)
		before := f.effective(scope)
		scope.Change = edit
		if after := f.effective(scope); !slices.Equal(after.Items, before.Items) {
			t.Fatalf("an edit of demo's model changes project %q: %v, was %v", project, after.Items, before.Items)
		}
	}
	scope := claude("demo")
	scope.Change = edit
	if got := itemsByID(f.effective(scope))[demoModel.Item.ID]; got.VersionID != "demo-model-v2" {
		t.Fatalf("demo with the edit resolves the model at %s, want demo-model-v2", got.VersionID)
	}
	// A new project item of another project's name reaches only its owner.
	added := domain.LadoSetupItemWithVersion{
		Item:    domain.LadoSetupItem{ID: "setup-new", Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindAgent, Name: "reviewer.md", ProjectID: "other"},
		Version: domain.LadoSetupItemVersion{ID: "setup-new-v1", ItemID: "setup-new", Version: 1, ContentKind: domain.LadoSetupContentFile, SHA256: sumOf([]byte("x"))},
	}
	scope = claude("demo")
	scope.Change = &ladopolicy.SetupChange{Item: &added, Content: []byte("x")}
	if got := resolvedIDs(f.effective(scope)); !slices.Equal(got, resolvedIDs(demo)) {
		t.Fatalf("demo with a new item of other resolves %v, want %v", got, resolvedIDs(demo))
	}
	scope.ProjectID = "other"
	if got, want := resolvedIDs(f.effective(scope)), sortedIDs("setup-new", gModel, gHooks, otherCommand.Item.ID); !slices.Equal(got, want) {
		t.Fatalf("other with its new agent resolves %v, want %v", got, want)
	}
	// Removing demo's agent brings the global one back there.
	scope = claude("demo")
	scope.Change = &ladopolicy.SetupChange{Remove: demoAgent.Item.ID}
	if got := itemsByID(f.effective(scope)); got[gAgent].ItemID != gAgent || len(got) != len(demo.Items) {
		t.Fatalf("demo without its agent resolves %v, want the global agent back", resolvedIDs(f.effective(scope)))
	}
}

// approvedTask adds a task of the project run by Claude Code and approves
// its plan under the rules and setup as they are now, as the task service
// does.
func approvedTask(t *testing.T, f *effectiveFixture, policy *ladopolicy.Service, n int, project domain.ProjectID) domain.LadoTaskID {
	t.Helper()
	ctx := context.Background()
	id := domain.LadoTaskID(fmt.Sprintf("lado-task-%d", n))
	issue := domain.IssueID(fmt.Sprintf("github:acme/demo#%d", n))
	task, err := f.store.CreateLadoTask(ctx, domain.LadoTask{
		ID: id, ProjectID: project, Repo: domain.TrackerRepo{Provider: domain.TrackerProviderGitHub, Native: "acme/demo"}, IssueRef: issue,
		Issue: domain.LadoObservedIssue{Title: "Task", State: domain.IssueOpen, URL: fmt.Sprintf("https://github.com/acme/demo/issues/%d", n), SnapshotSHA256: strings.Repeat("1", 64), ObservedAt: scanAt},
		Agent: "claude-code", CreatedAt: scanAt, UpdatedAt: scanAt,
	})
	if err != nil {
		t.Fatalf("CreateLadoTask: %v", err)
	}
	plan := fmt.Sprintf("---\ntask: %s\nissue: %s\nbase_ref: main\nsteps:\n  - Step\nacceptance_criteria:\n  - Done\naffected_paths:\n  - backend/**\n"+
		"test_commands:\n  - go test ./...\nrisk: low\npermission_ceiling: auto\nreview:\n  required: false\nplan_source: issue\n---\n\nPlan.\n", task.ID, task.IssueRef)
	sum, err := f.blobs.Put([]byte(plan))
	if err != nil {
		t.Fatal(err)
	}
	req, err := f.store.CreateLadoPlanRequest(ctx, domain.LadoPlanRequest{
		ID: domain.LadoPlanRequestID(fmt.Sprintf("lado-plan-request-%d", n)), TaskID: id, SessionID: "orchestrator-1",
		IssueSnapshotSHA256: strings.Repeat("1", 64), RequestedAt: scanAt,
	})
	if err != nil {
		t.Fatalf("CreateLadoPlanRequest: %v", err)
	}
	rev, _, err := f.store.PinLadoPlanRevision(ctx, domain.LadoPlanRevision{
		ID: domain.LadoPlanRevisionID(fmt.Sprintf("lado-plan-%d", n)), TaskID: id, RequestID: req.ID, SessionID: "orchestrator-1",
		Path: domain.LadoPlanPath(id), ArtifactVersion: 1, Source: "agent", SHA256: sum, BaseRef: "main",
		BaseSHA: strings.Repeat("c", 40), IssueSnapshotSHA256: strings.Repeat("1", 64), CreatedAt: scanAt,
	})
	if err != nil {
		t.Fatalf("PinLadoPlanRevision: %v", err)
	}
	if task, _, err = f.store.LadoTask(ctx, id); err != nil {
		t.Fatal(err)
	}
	snapshot, err := policy.Snapshot(ctx, task, rev)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	proof := domain.LadoPresenceProof{
		Nonce: fmt.Sprintf("approve-%d-AAAAAAAAAAAAAAAA", n), Action: domain.LadoPresencePlanApprove, SubjectID: string(rev.ID),
		ExpiresAt: scanAt.Add(time.Minute), UsedAt: scanAt,
	}
	if _, _, err := f.store.ApproveLadoPlan(ctx,
		domain.LadoPlanApproval{ID: domain.LadoPlanApprovalID(fmt.Sprintf("lado-approval-%d", n)), RevisionID: rev.ID, TaskID: id, SHA256: rev.SHA256, ProofNonce: proof.Nonce, ApprovedAt: scanAt},
		proof,
		domain.LadoAuditEvent{At: scanAt, Actor: "human", Action: "plan.approved", SubjectKind: "plan_revision", SubjectID: string(rev.ID), Payload: json.RawMessage(`{}`)},
		&snapshot, &domain.LadoQueueEntry{ID: domain.LadoQueueEntryID(fmt.Sprintf("lado-queue-%d", n))},
	); err != nil {
		t.Fatalf("ApproveLadoPlan: %v", err)
	}
	return id
}

// TestProjectItemImpactReachesItsProject is the impact side of issue #119
// decision 3: editing a project item reaches the approved tasks and the
// project of its owner only, while a global item reaches every project.
func TestProjectItemImpactReachesItsProject(t *testing.T) {
	f := newEffectiveFixture(t, nil)
	ctx := context.Background()
	for _, id := range []string{"demo", "other"} {
		if err := f.store.UpsertProject(ctx, domain.ProjectRecord{ID: id, DisplayName: id, Path: t.TempDir(), RegisteredAt: scanAt,
			Config: domain.ProjectConfig{Worker: domain.RoleOverride{Harness: domain.HarnessClaudeCode}}}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.store.SetLadoMode(ctx, domain.ProjectID(id), true, scanAt); err != nil {
			t.Fatal(err)
		}
	}
	ids := 0
	policy := ladopolicy.New(ladopolicy.Deps{
		Store: f.store, Projects: f.store, Blobs: f.blobs, AOBuild: "1.0.0", Setup: f.svc,
		Clock: func() time.Time { return scanAt }, NewID: func() string { ids++; return strconv.Itoa(ids) },
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err := policy.EnsureBuiltins(ctx); err != nil {
		t.Fatal(err)
	}
	f.item(domain.LadoSetupToolClaudeCode, domain.LadoSetupKindAgent, "reviewer.md", "global reviewer\n")
	demoAgent := f.projectItem("demo", domain.LadoSetupKindAgent, "reviewer.md", "demo reviewer\n")
	demoTask := approvedTask(t, f, policy, 1, "demo")
	otherTask := approvedTask(t, f, policy, 2, "other")

	next := demoAgent
	next.Version.ID, next.Version.Version, next.Version.SHA256 = "demo-agent-v2", 2, sumOf([]byte("edited\n"))
	for _, c := range []struct {
		name     string
		change   ladopolicy.SetupChange
		tasks    []domain.LadoTaskID
		projects []domain.ProjectID
	}{
		{"editing demo's agent", ladopolicy.SetupChange{Item: &next, Content: []byte("edited\n")}, []domain.LadoTaskID{demoTask}, []domain.ProjectID{"demo"}},
		{"removing demo's agent", ladopolicy.SetupChange{Remove: demoAgent.Item.ID}, []domain.LadoTaskID{demoTask}, []domain.ProjectID{"demo"}},
		{"turning demo's agent off in demo", ladopolicy.SetupChange{Binding: &domain.LadoSetupBinding{
			ItemID: demoAgent.Item.ID, Scope: domain.LadoScopeProject, ScopeID: "demo", State: domain.LadoBindingForceOff,
		}}, []domain.LadoTaskID{demoTask}, []domain.ProjectID{"demo"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			impact, err := policy.ImpactOfSetupChange(ctx, c.change)
			if err != nil {
				t.Fatal(err)
			}
			tasks := []domain.LadoTaskID{}
			for _, task := range impact.Tasks {
				tasks = append(tasks, task.ID)
			}
			projects := []domain.ProjectID{}
			for _, p := range impact.Projects {
				projects = append(projects, p.ID)
			}
			if !slices.Equal(tasks, c.tasks) || !slices.Equal(projects, c.projects) {
				t.Fatalf("impact reaches tasks %v and projects %v, want %v and %v (other's task is %s)", tasks, projects, c.tasks, c.projects, otherTask)
			}
		})
	}
}
