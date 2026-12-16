package ladosetup

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

const otherProject = "other"

// newProjectChangeFixture is the change fixture with a second project, so a
// test can make items of two projects.
func newProjectChangeFixture(t *testing.T) *changeFixture {
	t.Helper()
	f := newChangeFixture(t)
	projects := f.deps.Projects.(fakeProjects)
	f.deps.Projects = append(projects, domain.ProjectRecord{ID: otherProject, DisplayName: "Other", Path: f.mkdir(filepath.Join(f.root, "other"))})
	f.svc = f.service()
	return f
}

// createProjectItem makes an item of project in LADO, confirmed, and returns
// its id.
func (f *changeFixture) createProjectItem(project domain.ProjectID, kind domain.LadoSetupKind, name string, content json.RawMessage) domain.LadoSetupItemID {
	f.t.Helper()
	res := f.mustApply(Change{Op: OpCreate, Tool: domain.LadoSetupToolClaudeCode, Kind: kind, Name: name, ProjectID: project, Content: content}, true)
	if res.Item.ProjectID != project || res.Item.ID == "" {
		f.t.Fatalf("created %+v, want an item of %s", res.Item, project)
	}
	return res.Item.ID
}

// TestProjectItemsHaveTheirOwnManagedCopies is issue #119 decision 2 in the
// managed folder: a project's items live under projects/<id>/, its keys in a
// settings.json of its own. The global managed copy stays byte for byte with
// a project's model and hooks beside the global ones, two projects' keys do
// not write over each other, deleting a project's key leaves the global key,
// and none of it is drift.
func TestProjectItemsHaveTheirOwnManagedCopies(t *testing.T) {
	ctx := context.Background()
	f := newProjectChangeFixture(t)
	ids := f.adopt(
		claudeMove(domain.LadoSetupKindSetting, "model"),
		claudeMove(domain.LadoSetupKindSetting, "hooks"),
		claudeMove(domain.LadoSetupKindAgent, "a.md"),
	)
	harness := filepath.Join(f.state, "lado", "harness")
	globalSettings := filepath.Join(harness, "claude", "settings.json")
	globalAgent := filepath.Join(harness, "claude", "agents", "a.md")
	global := readFile(t, globalSettings)
	demoSettings := filepath.Join(harness, "projects", testProject, "claude", "settings.json")
	otherSettings := filepath.Join(harness, "projects", otherProject, "claude", "settings.json")

	hooks := json.RawMessage(`{"PostToolUse":[{"matcher":"Edit","hooks":[{"type":"command","command":"lint-all"}]}]}`)
	demoModel := f.createProjectItem(testProject, domain.LadoSetupKindSetting, "model", json.RawMessage(`"sonnet"`))
	demoHooks := f.createProjectItem(testProject, domain.LadoSetupKindSetting, "hooks", hooks)
	otherModel := f.createProjectItem(otherProject, domain.LadoSetupKindSetting, "model", json.RawMessage(`"haiku"`))
	demoAgent := f.createProjectItem(testProject, domain.LadoSetupKindAgent, "a.md", jsonText("demo's agent a\n"))

	if got := readFile(t, globalSettings); got != global {
		t.Fatalf("the global managed settings.json changed:\n%s\nwant\n%s", got, global)
	}
	wantFile(t, globalAgent, "agent a\n", 0o600)
	wantJSON(t, "demo's model", jsonKeys(t, demoSettings)["model"], `"sonnet"`)
	wantJSON(t, "demo's hooks", jsonKeys(t, demoSettings)["hooks"], string(hooks))
	wantJSON(t, "other's model", jsonKeys(t, otherSettings)["model"], `"haiku"`)
	if _, ok := jsonKeys(t, otherSettings)["hooks"]; ok {
		t.Fatal("other's settings.json holds demo's hooks")
	}
	demoAgentPath := filepath.Join(harness, "projects", testProject, "claude", "agents", "a.md")
	wantFile(t, demoAgentPath, "demo's agent a\n", 0o600)
	if drift := editedOnly(mustDrift(t, f.svc)); len(drift) > 0 {
		t.Fatalf("drift %+v, want none", drift)
	}

	// The inventory and the item views name each item's own copy.
	inv := mustScan(t, f.svc.deps)
	want := map[domain.LadoSetupItemID]struct {
		path    string
		project domain.ProjectID
	}{
		ids["model"]: {globalSettings + "#model", ""},
		ids["a.md"]:  {globalAgent, ""},
		demoModel:    {demoSettings + "#model", testProject},
		demoHooks:    {demoSettings + "#hooks", testProject},
		otherModel:   {otherSettings + "#model", otherProject},
		demoAgent:    {demoAgentPath, testProject},
	}
	seen := 0
	for _, e := range inv.Entries {
		w, ok := want[e.ItemID]
		if !ok || e.Location != domain.LadoSetupLocationManaged {
			continue
		}
		seen++
		if e.Path != w.path || e.ProjectID != w.project {
			t.Errorf("managed entry %s at %s of %q, want %s of %q", e.Name, e.Path, e.ProjectID, w.path, w.project)
		}
	}
	if seen != len(want) {
		t.Fatalf("the inventory lists %d of the %d items:\n%s", seen, len(want), dumpEntries(inv))
	}
	view, err := f.svc.Item(ctx, demoModel)
	if err != nil || view.ManagedPath != demoSettings+"#model" {
		t.Fatalf("item view at %q (%v), want %s#model", view.ManagedPath, err, demoSettings)
	}

	// Deleting demo's model leaves the global key and other's.
	f.mustApply(Change{Op: OpDelete, ItemID: demoModel}, true)
	if got := readFile(t, globalSettings); got != global {
		t.Fatalf("deleting demo's model changed the global settings.json:\n%s", got)
	}
	if _, ok := jsonKeys(t, demoSettings)["model"]; ok {
		t.Fatal("demo's settings.json keeps its deleted model")
	}
	wantJSON(t, "demo's hooks after the delete", jsonKeys(t, demoSettings)["hooks"], string(hooks))
	wantJSON(t, "other's model after the delete", jsonKeys(t, otherSettings)["model"], `"haiku"`)

	// An edit by hand of a project copy is that item's drift, at its path,
	// and the revert writes the project copy only.
	f.writeMode(demoAgentPath, "edited by hand\n", 0o600)
	drift := editedOnly(mustDrift(t, f.svc))
	if len(drift) != 1 || drift[0].ItemID != demoAgent || drift[0].Path != demoAgentPath {
		t.Fatalf("drift %+v, want demo's agent at %s", drift, demoAgentPath)
	}
	f.mustApply(Change{Op: OpDriftRevert, ItemID: demoAgent}, false)
	wantFile(t, demoAgentPath, "demo's agent a\n", 0o600)
	wantFile(t, globalAgent, "agent a\n", 0o600)

	// A project key file that no longer parses is written again from that
	// project's items only.
	f.writeMode(demoSettings, "{not json", 0o600)
	if drift := editedOnly(mustDrift(t, f.svc)); len(drift) != 1 || drift[0].ItemID != demoHooks {
		t.Fatalf("drift %+v, want demo's hooks", drift)
	}
	f.mustApply(Change{Op: OpDriftRevert, ItemID: demoHooks}, false)
	if keys := jsonKeys(t, demoSettings); len(keys) != 1 || string(keys["hooks"]) == "" {
		t.Fatalf("demo's settings.json rewritten as %v, want its hooks only", keys)
	}
	if got := readFile(t, globalSettings); got != global {
		t.Fatalf("the rewrite changed the global settings.json:\n%s", got)
	}
	if drift := editedOnly(mustDrift(t, f.svc)); len(drift) > 0 {
		t.Fatalf("drift %+v after the reverts, want none", drift)
	}
}

// TestManagedPathsOfOwners checks the managed paths of global and project
// items, and that a project id that is no folder name has none.
func TestManagedPathsOfOwners(t *testing.T) {
	state := filepath.Join(string(os.PathSeparator), "state")
	harness := filepath.Join(state, "lado", "harness")
	claude, codex := domain.LadoSetupToolClaudeCode, domain.LadoSetupToolCodex
	cases := []struct {
		it   domain.LadoSetupItem
		want string
	}{
		{domain.LadoSetupItem{Tool: claude, Kind: domain.LadoSetupKindSetting, Name: "model"}, filepath.Join(harness, "claude", "settings.json") + "#model"},
		{domain.LadoSetupItem{Tool: claude, Kind: domain.LadoSetupKindMCPServer, Name: "docs"}, filepath.Join(harness, "claude", "mcp.json") + "#mcpServers.docs"},
		{domain.LadoSetupItem{Tool: codex, Kind: domain.LadoSetupKindMCPServer, Name: "docs"}, filepath.Join(harness, "codex", "config.toml") + "#mcp_servers.docs"},
		{domain.LadoSetupItem{Tool: claude, Kind: domain.LadoSetupKindInstructions, Name: "CLAUDE.md"}, filepath.Join(harness, "claude", "CLAUDE.md")},
		{domain.LadoSetupItem{Tool: claude, Kind: domain.LadoSetupKindAgent, Name: "team/b.md"}, filepath.Join(harness, "claude", "agents", "team", "b.md")},
		{domain.LadoSetupItem{Tool: claude, Kind: domain.LadoSetupKindSetting, Name: "model", ProjectID: "demo"}, filepath.Join(harness, "projects", "demo", "claude", "settings.json") + "#model"},
		{domain.LadoSetupItem{Tool: claude, Kind: domain.LadoSetupKindSkill, Name: "review", ProjectID: "demo.v2_x-1"}, filepath.Join(harness, "projects", "demo.v2_x-1", "claude", "skills", "review")},
		{domain.LadoSetupItem{Tool: claude, Kind: domain.LadoSetupKindCommand, Name: "c.md", ProjectID: "demo"}, filepath.Join(harness, "projects", "demo", "claude", "commands", "c.md")},
		{domain.LadoSetupItem{Tool: claude, Kind: domain.LadoSetupKindAgent, Name: "a.md", ProjectID: "../x"}, ""},
		{domain.LadoSetupItem{Tool: claude, Kind: domain.LadoSetupKindSetting, Name: "model", ProjectID: "a/b"}, ""},
		{domain.LadoSetupItem{Tool: claude, Kind: domain.LadoSetupKindSetting, Name: "model", ProjectID: ".hidden"}, ""},
		{domain.LadoSetupItem{Tool: claude, Kind: domain.LadoSetupKindSetting, Name: "model", ProjectID: "a..b"}, ""},
	}
	for _, tc := range cases {
		if got := managedPath(state, tc.it); got != tc.want {
			t.Errorf("managedPath(%+v) = %q, want %q", tc.it, got, tc.want)
		}
	}
	if got := managedPath("", cases[0].it); got != "" {
		t.Errorf("managedPath without a state dir = %q", got)
	}
	if got := managedKeyFile(state, domain.LadoSetupItem{Tool: claude, Kind: domain.LadoSetupKindAgent, ProjectID: "demo"}); got != "" {
		t.Errorf("an agent's key file = %q, want none", got)
	}
}
