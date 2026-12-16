package ladosetup

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// TestProjectItemChangeRules is issue #119 in changes: a project item's
// name is its own within the project, it is a Claude Code setting, skill,
// agent or command, its project must exist, and it binds only in its
// project and that project's tasks.
func TestProjectItemChangeRules(t *testing.T) {
	ctx := context.Background()
	f := newProjectChangeFixture(t)
	const otherTask = "task-other"
	if _, err := f.store.CreateLadoTask(ctx, domain.LadoTask{
		ID: otherTask, ProjectID: otherProject, Repo: domain.TrackerRepo{Provider: domain.TrackerProviderGitHub, Native: "acme/other"},
		IssueRef: "github:acme/other#3", Agent: "claude-code", CreatedAt: scanAt, UpdatedAt: scanAt,
	}); err != nil {
		t.Fatal(err)
	}
	ids := f.adopt(claudeMove(domain.LadoSetupKindSetting, "model"), claudeMove(domain.LadoSetupKindAgent, "a.md"))
	claude := domain.LadoSetupToolClaudeCode
	create := func(project domain.ProjectID, tool domain.LadoSetupTool, kind domain.LadoSetupKind, name string, content json.RawMessage) error {
		_, err := f.svc.Apply(ctx, Change{Op: OpCreate, Tool: tool, Kind: kind, Name: name, ProjectID: project, Content: content}, f.presence())
		return err
	}

	// A project cannot own instructions, MCP servers or Codex items.
	for _, tc := range []struct {
		tool    domain.LadoSetupTool
		kind    domain.LadoSetupKind
		name    string
		content json.RawMessage
	}{
		{claude, domain.LadoSetupKindInstructions, "CLAUDE.md", jsonText("# demo\n")},
		{claude, domain.LadoSetupKindMCPServer, "docs", json.RawMessage(`{"command":"docs-mcp"}`)},
		{claude, domain.LadoSetupKindOutputStyle, "terse.md", jsonText("terse\n")},
		{domain.LadoSetupToolCodex, domain.LadoSetupKindMCPServer, "docs", json.RawMessage(`{"command":"docs-mcp"}`)},
	} {
		details := wantAPIError(t, create(testProject, tc.tool, tc.kind, tc.name, tc.content), CodeChangeInvalid)
		if details["field"] != "kind" || details["reason"] != reasonNotForProject {
			t.Errorf("%s %s of a project refused with %v, want kind %s", tc.tool, tc.kind, details, reasonNotForProject)
		}
	}
	// A project LADO does not know owns nothing.
	wantAPIError(t, create("gone", claude, domain.LadoSetupKindSetting, "model", json.RawMessage(`"sonnet"`)), codeScopeNotFound)
	// Only create takes a project.
	details := wantAPIError(t, func() error {
		_, err := f.svc.Apply(ctx, Change{Op: OpDelete, ItemID: ids["model"], ProjectID: testProject, DryRun: true}, nil)
		return err
	}(), CodeChangeInvalid)
	if details["field"] != "projectId" || details["reason"] != reasonNotTaken {
		t.Fatalf("a delete with a project refused with %v", details)
	}

	// A name is unique within its owner: the global model and agent leave
	// room for a project's, two projects hold one name each, and a second
	// of a name in one project is refused.
	dry, err := f.svc.Apply(ctx, Change{Op: OpCreate, Tool: claude, Kind: domain.LadoSetupKindSetting, Name: "model", ProjectID: testProject,
		Content: json.RawMessage(`"sonnet"`), DryRun: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	globalDry := f.dryRun(Change{Op: OpCreate, Tool: claude, Kind: domain.LadoSetupKindSetting, Name: "effortLevel", Content: json.RawMessage(`"high"`)})
	if dry.Item.ProjectID != testProject || globalDry.Item.ProjectID != "" {
		t.Fatalf("dry runs made items of %q and %q", dry.Item.ProjectID, globalDry.Item.ProjectID)
	}
	noProject := Change{Op: OpCreate, Tool: claude, Kind: domain.LadoSetupKindSetting, Name: "model", Content: json.RawMessage(`"sonnet"`)}
	withProject := noProject
	withProject.ProjectID = testProject
	if a, b := mustChangeSum(t, noProject), mustChangeSum(t, withProject); a == b || b != dry.ChangeSHA256 {
		t.Fatalf("changeSha256 %s without the project, %s with it, the dry run's %s", a, b, dry.ChangeSHA256)
	}
	demoModel := f.createProjectItem(testProject, domain.LadoSetupKindSetting, "model", json.RawMessage(`"sonnet"`))
	f.createProjectItem(otherProject, domain.LadoSetupKindSetting, "model", json.RawMessage(`"haiku"`))
	demoAgent := f.createProjectItem(testProject, domain.LadoSetupKindAgent, "a.md", jsonText("demo's agent\n"))
	wantAPIError(t, create(testProject, claude, domain.LadoSetupKindSetting, "model", json.RawMessage(`"opus"`)), CodeItemExists)
	wantAPIError(t, create(testProject, claude, domain.LadoSetupKindAgent, "A.md", jsonText("again\n")), CodeItemExists)
	// A second global model is refused for the global one.
	wantAPIError(t, create("", claude, domain.LadoSetupKindSetting, "model", json.RawMessage(`"opus"`)), CodeItemExists)

	// Bindings of a project item: its project and its project's tasks only.
	for _, tc := range []struct {
		name  string
		b     ChangeBinding
		scope bool
	}{
		{"its project", ChangeBinding{Scope: domain.LadoScopeProject, ScopeID: testProject, State: domain.LadoBindingForceOff}, true},
		{"a task of its project", ChangeBinding{Scope: domain.LadoScopeTask, ScopeID: testTask, State: domain.LadoBindingForceOff}, true},
		{"Global", ChangeBinding{Scope: domain.LadoScopeGlobal, State: domain.LadoBindingOff}, false},
		{"another project", ChangeBinding{Scope: domain.LadoScopeProject, ScopeID: otherProject, State: domain.LadoBindingForceOn}, false},
		{"a task of another project", ChangeBinding{Scope: domain.LadoScopeTask, ScopeID: otherTask, State: domain.LadoBindingForceOn}, false},
	} {
		for _, item := range []domain.LadoSetupItemID{demoModel, demoAgent} {
			c := Change{Op: OpBinding, ItemID: item, Binding: tc.b}
			_, err := f.svc.Apply(ctx, c, f.presence())
			if tc.scope {
				if err != nil {
					t.Errorf("binding %s of %s: %v", tc.name, item, err)
				}
				continue
			}
			details := wantAPIError(t, err, CodeProjectItemScope)
			if details["item"] != string(item) || details["projectId"] != testProject || details["scope"] != string(tc.b.Scope) {
				t.Errorf("binding %s of %s refused with %v", tc.name, item, details)
			}
			c.DryRun = true
			_, err = f.svc.Apply(ctx, c, nil)
			wantAPIError(t, err, CodeProjectItemScope)
		}
	}
	// A global item binds anywhere, as before.
	for _, b := range []ChangeBinding{
		{Scope: domain.LadoScopeGlobal, State: domain.LadoBindingOff},
		{Scope: domain.LadoScopeProject, ScopeID: otherProject, State: domain.LadoBindingForceOn},
		{Scope: domain.LadoScopeTask, ScopeID: otherTask, State: domain.LadoBindingForceOff},
	} {
		f.mustApply(Change{Op: OpBinding, ItemID: ids["model"], Binding: b}, true)
	}
}

func mustChangeSum(t *testing.T, c Change) string {
	t.Helper()
	sum, err := c.sha256()
	if err != nil {
		t.Fatal(err)
	}
	return sum
}
