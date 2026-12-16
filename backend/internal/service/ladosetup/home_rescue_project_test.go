package ladosetup

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// TestCleanupOfAProjectHome is issue #119 in home rescue: cleaning up the
// home of a session of the owning project that changed nothing leaves the
// global and the project managed copies byte for byte, and a project agent
// the session changed goes back to the project's managed copy only, where
// drift shows it.
func TestCleanupOfAProjectHome(t *testing.T) {
	ctx := context.Background()
	f := newAdoption(t)
	now := scanAt
	f.deps.Clock = func() time.Time { return now }
	const project = "p"
	f.deps.Projects = fakeProjects{{ID: project, DisplayName: "P", Path: f.mkdir(filepath.Join(f.root, "p"))}}
	svc := f.service()
	ids := itemIDs(homeAdoption(f, svc))
	create := func(kind domain.LadoSetupKind, name string, content json.RawMessage) domain.LadoSetupItemID {
		t.Helper()
		res, err := svc.Apply(ctx, Change{Op: OpCreate, Tool: domain.LadoSetupToolClaudeCode, Kind: kind, Name: name, ProjectID: project, Content: content}, f.presence())
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		return res.Item.ID
	}
	// The project has its own agent of the global agent's name, a command,
	// a model and hooks beside the global hooks.
	agent := create(domain.LadoSetupKindAgent, "team/b.md", jsonText("p's agent b\n"))
	create(domain.LadoSetupKindCommand, "deploy.md", jsonText("p's deploy\n"))
	create(domain.LadoSetupKindSetting, "model", json.RawMessage(`"sonnet"`))
	create(domain.LadoSetupKindSetting, "hooks", json.RawMessage(`{"Stop":[{"hooks":[{"type":"command","command":"notify"}]}]}`))
	harness := filepath.Join(f.state, "lado", "harness")
	globalManaged, projectManaged := filepath.Join(harness, "claude"), filepath.Join(harness, "projects", project, "claude")
	global, projectState := treeState(t, globalManaged), treeState(t, projectManaged)
	if len(projectState) == 0 {
		t.Fatal("the project's managed folder is empty")
	}

	// A session of the project that changes nothing.
	mustPrepare(t, svc, ports.LadoSetupHomeInput{SessionID: "s-1", ProjectID: project})
	wantFile(t, filepath.Join(f.sessionHome("s-1"), "agents", "team", "b.md"), "p's agent b\n", 0o600)
	now = now.Add(time.Hour)
	if err := svc.CleanupHomes(ctx); err != nil {
		t.Fatalf("CleanupHomes: %v", err)
	}
	wantMissing(t, filepath.Join(f.state, "lado", "homes", "s-1"))
	if diffs := diffStates(global, treeState(t, globalManaged)); len(diffs) > 0 {
		t.Fatalf("cleaning up an unchanged home changed the global managed folder:\n%s", strings.Join(diffs, "\n"))
	}
	if diffs := diffStates(projectState, treeState(t, projectManaged)); len(diffs) > 0 {
		t.Fatalf("cleaning up an unchanged home changed the project's managed folder:\n%s", strings.Join(diffs, "\n"))
	}
	if drift := editedOnly(mustDrift(t, svc)); len(drift) > 0 {
		t.Fatalf("drift %+v, want none", drift)
	}

	// A session of the project that changes the project's agent.
	mustPrepare(t, svc, ports.LadoSetupHomeInput{SessionID: "s-2", ProjectID: project})
	f.write(filepath.Join(f.sessionHome("s-2"), "agents", "team", "b.md"), "p's agent b, changed in the session\n")
	now = now.Add(time.Hour)
	if err := svc.CleanupHomes(ctx); err != nil {
		t.Fatalf("CleanupHomes: %v", err)
	}
	projectAgent := filepath.Join(projectManaged, "agents", "team", "b.md")
	if got := readFile(t, projectAgent); got != "p's agent b, changed in the session\n" {
		t.Fatalf("the project's managed agent holds %q, want the session's change", got)
	}
	if diffs := diffStates(global, treeState(t, globalManaged)); len(diffs) > 0 {
		t.Fatalf("the project agent's rescue changed the global managed folder:\n%s", strings.Join(diffs, "\n"))
	}
	if got := readFile(t, filepath.Join(globalManaged, "agents", "team", "b.md")); got != "agent b\n" {
		t.Fatalf("the global managed agent holds %q", got)
	}
	drift := editedOnly(mustDrift(t, svc))
	if len(drift) != 1 || drift[0].ItemID != agent || drift[0].Path != projectAgent {
		t.Fatalf("drift %+v, want the project's agent at %s (not the global %s)", drift, projectAgent, ids["team/b.md"])
	}
}
