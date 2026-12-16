package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/procmem"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/connectors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladosetup"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	projectsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/project"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/ladoblob"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// ladoSplitTaskStore is the daemon's store with the split tasks' states set
// by the test: a real task would need a queue entry, a run and a merged
// pull request to complete.
type ladoSplitTaskStore struct {
	*sqlite.Store
	mu    sync.Mutex
	tasks map[domain.LadoTaskID]domain.LadoTask
}

func (s *ladoSplitTaskStore) LadoTask(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error) {
	s.mu.Lock()
	t, ok := s.tasks[id]
	s.mu.Unlock()
	if ok {
		return t, true, nil
	}
	return s.Store.LadoTask(ctx, id)
}

// complete makes a task of the project completed: its pull request merged.
func (s *ladoSplitTaskStore) complete(id domain.LadoTaskID, project domain.ProjectID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := domain.LadoTask{ID: id, ProjectID: project, Issue: domain.LadoObservedIssue{URL: "https://example.com/issues/" + string(id)}}
	t.Execution = domain.LadoExecution{SessionID: domain.SessionID("s-" + string(id))}
	t.Execution.PR.URL, t.Execution.PR.Merged = "https://example.com/pr/"+string(id), true
	s.tasks[id] = t
}

// ladoFakeSplitTaskService stands in for the LADO task service, whose task
// creation opens a tracker issue. It records the language and the requests
// the daemon's adapter passes.
type ladoFakeSplitTaskService struct {
	store     *sqlite.Store
	at        time.Time
	mu        sync.Mutex
	requests  []ladotask.SetupSplitInput
	readyErrs map[domain.ProjectID]error
}

func (f *ladoFakeSplitTaskService) SetupSplitRepositories(_ context.Context, project domain.ProjectID) ([]ladotask.ProjectRepo, error) {
	return nil, f.readyErrs[project]
}

func (f *ladoFakeSplitTaskService) CreateFromSetupSplit(ctx context.Context, in ladotask.SetupSplitInput) (domain.LadoTask, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, in)
	n := len(f.requests)
	return f.store.CreateLadoTask(ctx, domain.LadoTask{
		ID: domain.LadoTaskID(fmt.Sprintf("split-%s-%d", in.Request.Kind, n)), ProjectID: in.Request.Split.ProjectID,
		Repo:     domain.TrackerRepo{Provider: domain.TrackerProviderGitHub, Native: "acme/demo"},
		IssueRef: domain.IssueID(fmt.Sprintf("github:acme/demo#%d", 100+n)), Agent: "claude-code", CreatedAt: f.at, UpdatedAt: f.at,
	})
}

// The daemon's wiring gives the setup service its split ports over the real
// project service and AO connectors, and a split runs end to end on them:
// the approval moves nothing; once the cleanup task completes the owner
// project's sessions get the moved items in their Claude Code home, its
// instructions hold the moved CLAUDE.md as a block that its reviewers get
// too, and it has the moved server as a project connector, while another
// project's sessions get none of it; once the revert task completes all of
// it is gone again.
func TestLadoRepoSplitWiring(t *testing.T) {
	if !domain.LadoSetupDeliveryVerified(runtime.GOOS, domain.LadoSetupToolClaudeCode) {
		t.Skipf("LADO has not verified the setup's delivery on %s, which a split's approval needs", runtime.GOOS)
	}
	ctx := context.Background()
	cfg := config.Config{DataDir: t.TempDir(), StateDir: t.TempDir()}
	base := sqlitetest.MustOpen(t)
	store := &ladoSplitTaskStore{Store: base, tasks: map[domain.LadoTaskID]domain.LadoTask{}}
	at := time.Now().UTC().Truncate(time.Second)
	log := slog.New(slog.DiscardHandler)

	// The owner project's repository holds a way-of-working harness; origin's
	// default branch points at it, as after a fetch.
	repo := t.TempDir()
	for path, content := range map[string]string{
		"CLAUDE.md":                  "# Demo\nWork in small steps.\n",
		".claude/settings.json":      `{"model":"opus"}`,
		".claude/agents/reviewer.md": "Review the change.\n",
		".mcp.json":                  `{"mcpServers":{"docs":{"command":"npx","args":["-y","docs-mcp"]}}}`,
		"main.go":                    "package main\n",
	} {
		writeLadoFile(t, filepath.Join(repo, filepath.FromSlash(path)), content)
	}
	ladoGit(t, repo, "init", "-q", "-b", "main")
	ladoGit(t, repo, "add", "-A")
	ladoGit(t, repo, "-c", "user.name=LADO", "-c", "user.email=lado@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "--no-verify", "-m", "harness")
	ladoGit(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	ladoGit(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	const owner, other = "mer", "oth"
	for _, p := range []domain.ProjectRecord{{ID: owner, Path: repo, RegisteredAt: at}, {ID: other, Path: t.TempDir(), RegisteredAt: at}} {
		if err := base.UpsertProject(ctx, p); err != nil {
			t.Fatalf("seed project %s: %v", p.ID, err)
		}
		if _, err := base.SetLadoMode(ctx, domain.ProjectID(p.ID), true, at); err != nil {
			t.Fatalf("turn LADO mode on for %s: %v", p.ID, err)
		}
	}
	projects := projectsvc.NewWithDeps(projectsvc.Deps{Store: base, Logger: log})
	agentRules, orchRules := "Keep the API stable.\n", "Ask before merging."
	if _, err := projects.SetInstructions(ctx, owner, projectsvc.SetInstructionsInput{AgentRules: &agentRules, OrchestratorRules: &orchRules}); err != nil {
		t.Fatalf("seed the project's instructions: %v", err)
	}

	home := t.TempDir()
	setup := ladosetup.New(ladosetup.Deps{
		Store: store, Blobs: ladoblob.New(cfg.StateDir), StateDir: cfg.StateDir,
		ClaudeDir: filepath.Join(home, ".claude"), ClaudeJSON: filepath.Join(home, ".claude.json"), CodexHome: filepath.Join(home, ".codex"),
		Projects: base, Sessions: base,
		Processes: func(context.Context) ([]procmem.Process, error) { return nil, nil },
		Log:       log,
	})
	tasks := &ladoFakeSplitTaskService{store: base, at: at}
	conns := connectors.New(cfg.DataDir, "")
	loopCtx, stopLoop := context.WithCancel(ctx)
	// The daemon passes the LADO task service; the test passes the fake
	// through the same adapter. The loop's first round runs at once and
	// finds no split; the test then drives the rounds itself.
	loopDone := startLadoRepoSplits(loopCtx, cfg, setup, tasks, base, projects, conns, log)
	stopLoop()
	select {
	case <-loopDone:
	case <-time.After(30 * time.Second):
		t.Fatal("the split loop did not stop within 30s of its context ending")
	}
	drive := func() {
		t.Helper()
		if err := setup.DriveRepoSplits(ctx); err != nil {
			t.Fatalf("DriveRepoSplits: %v", err)
		}
	}

	nonces := 0
	presence := func(action, subject string) (domain.LadoPresenceProof, error) {
		nonces++
		return domain.LadoPresenceProof{Nonce: fmt.Sprintf("split-wiring-nonce-%04d-abc", nonces), Action: action, SubjectID: subject, ExpiresAt: at.Add(time.Minute), UsedAt: at}, nil
	}
	move := func(kind domain.LadoSetupKind, name string) ladosetup.RepoSplitChoice {
		return ladosetup.RepoSplitChoice{Tool: domain.LadoSetupToolClaudeCode, Kind: kind, Name: name, Action: domain.LadoSetupRepoSplitActionMove}
	}
	choices := []ladosetup.RepoSplitChoice{
		move(domain.LadoSetupKindSetting, "model"),
		move(domain.LadoSetupKindAgent, "reviewer.md"),
		move(domain.LadoSetupKindInstructions, "CLAUDE.md"),
		move(domain.LadoSetupKindMCPServer, "docs"),
	}
	dry, err := setup.ApproveRepoSplit(ctx, ladosetup.RepoSplitRequest{ProjectID: owner, Entries: choices, DryRun: true})
	if err != nil || dry.Preview == nil || len(dry.Preview.Conflicts) != 0 {
		t.Fatalf("dry run = %+v, %v", dry, err)
	}
	approved, err := setup.ApproveRepoSplit(ctx, ladosetup.RepoSplitRequest{ProjectID: owner, Entries: choices, PlanSHA256: dry.Preview.PlanSHA256, Presence: presence})
	if err != nil || approved.Split == nil {
		t.Fatalf("approve = %+v, %v", approved, err)
	}
	split := approved.Split.ID
	if len(tasks.requests) != 1 || tasks.requests[0].Request.Kind != ladosetup.SplitTaskCleanup ||
		tasks.requests[0].Language != domain.LadoResponseLanguageKorean {
		t.Fatalf("task requests = %+v; want one cleanup task in the default language, Korean", tasks.requests)
	}
	cleanup := approved.Split.TaskID
	if cleanup == "" {
		t.Fatalf("the split recorded no cleanup task: %+v", approved.Split)
	}

	session := func(project domain.ProjectID) (domain.SessionID, string) {
		t.Helper()
		rec, err := base.CreateSession(ctx, domain.SessionRecord{ProjectID: project, Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, CreatedAt: at, UpdatedAt: at})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		vars, err := setup.PrepareClaudeHome(ctx, ports.LadoSetupHomeInput{SessionID: rec.ID, ProjectID: project, Env: map[string]string{}})
		if err != nil {
			t.Fatalf("PrepareClaudeHome for %s: %v", project, err)
		}
		return rec.ID, vars["CLAUDE_CONFIG_DIR"]
	}
	// hasMoved reports whether a session's Claude Code home holds the moved
	// agent and the moved model setting.
	hasMoved := func(configDir string) (agent, model bool) {
		if configDir == "" {
			return false, false
		}
		_, err := os.Stat(filepath.Join(configDir, "agents", "reviewer.md"))
		data, _ := os.ReadFile(filepath.Join(configDir, "settings.json"))
		return err == nil, strings.Contains(string(data), `"model"`)
	}
	rules := func() (string, string) {
		t.Helper()
		rec, ok, err := base.GetProject(ctx, string(owner))
		if err != nil || !ok {
			t.Fatalf("GetProject: %v, %v", ok, err)
		}
		return rec.Config.AgentRules, rec.Config.OrchestratorRules
	}
	projectConnectors := func() []connectors.Connector {
		t.Helper()
		list, err := conns.List(ctx)
		if err != nil {
			t.Fatalf("List connectors: %v", err)
		}
		return list
	}

	// Before the cleanup merges nothing moved.
	drive()
	if _, dir := session(owner); dir != "" {
		if agent, model := hasMoved(dir); agent || model {
			t.Fatalf("an owner session got the moved items before the cleanup merged: agent %v, model %v", agent, model)
		}
	}
	if a, o := rules(); a != agentRules || o != orchRules {
		t.Fatalf("the instructions changed before the cleanup merged: %q, %q", a, o)
	}
	if list := projectConnectors(); len(list) != 0 {
		t.Fatalf("connectors before the cleanup merged: %+v", list)
	}

	// The cleanup task completes: the next round activates the split.
	store.complete(cleanup, owner)
	drive()
	view, err := setup.RepoSplit(ctx, split)
	if err != nil || view.State != domain.LadoSetupRepoSplitActive {
		t.Fatalf("split after the cleanup = %+v, %v; want active", view, err)
	}
	worker, dir := session(owner)
	if agent, model := hasMoved(dir); !agent || !model {
		t.Fatalf("the owner session's Claude Code home %q lacks the moved items: agent %v, model %v", dir, agent, model)
	}
	a, o := rules()
	for _, r := range []struct{ name, got, kept string }{{"agentRules", a, agentRules}, {"orchestratorRules", o, orchRules}} {
		if !strings.HasPrefix(r.got, r.kept) || strings.Count(r.got, "Work in small steps.") != 1 ||
			len(domain.LadoRepoSplitInstructionBlocks(r.got)) != 1 {
			t.Fatalf("%s after activation = %q; want the old text then one block of CLAUDE.md", r.name, r.got)
		}
	}
	section, err := setup.ReviewerSection(ctx, worker, domain.HarnessClaudeCode)
	if err != nil || !strings.Contains(section, "### Project working rules (moved from the repository)") || !strings.Contains(section, "Work in small steps.") {
		t.Fatalf("the owner worker's reviewer section = %q, %v; want the moved block", section, err)
	}
	if list := projectConnectors(); len(list) != 1 || list[0].Key != "docs" || list[0].ProjectID != string(owner) {
		t.Fatalf("connectors after activation = %+v; want docs of %s", list, owner)
	}
	// Another project's sessions get none of it.
	otherWorker, otherDir := session(other)
	if agent, model := hasMoved(otherDir); agent || model {
		t.Fatalf("another project's session got the moved items: agent %v, model %v", agent, model)
	}
	if section, err := setup.ReviewerSection(ctx, otherWorker, domain.HarnessClaudeCode); err != nil || strings.Contains(section, "Work in small steps.") {
		t.Fatalf("another project's reviewer section = %q, %v; want no moved block", section, err)
	}

	// The revert task completes: the items, the block and the connector go.
	reverting, err := setup.RevertRepoSplit(ctx, ladosetup.RevertRequest{SplitID: split, Presence: presence})
	if err != nil || reverting.Split == nil || reverting.Split.State != domain.LadoSetupRepoSplitReverting {
		t.Fatalf("revert = %+v, %v", reverting, err)
	}
	if len(tasks.requests) != 2 || tasks.requests[1].Request.Kind != ladosetup.SplitTaskRevert {
		t.Fatalf("task requests = %+v; want a revert task after the cleanup", tasks.requests)
	}
	store.complete(reverting.Split.RevertTaskID, owner)
	drive()
	if view, err := setup.RepoSplit(ctx, split); err != nil || view.State != domain.LadoSetupRepoSplitReverted {
		t.Fatalf("split after the revert = %+v, %v; want reverted", view, err)
	}
	if _, dir := session(owner); dir != "" {
		if agent, model := hasMoved(dir); agent || model {
			t.Fatalf("an owner session still gets the moved items after the revert: agent %v, model %v", agent, model)
		}
	}
	if a, o := rules(); a != agentRules || o != orchRules {
		t.Fatalf("the instructions after the revert = %q, %q; want the old text", a, o)
	}
	if list := projectConnectors(); len(list) != 0 {
		t.Fatalf("connectors after the revert: %+v", list)
	}
}

// ladoCountingDriver counts the rounds of the split loop.
type ladoCountingDriver struct{ rounds atomic.Int32 }

func (d *ladoCountingDriver) DriveRepoSplits(context.Context) error {
	d.rounds.Add(1)
	return nil
}

// The split loop drives once at start, then at each interval, and stops
// when its context ends.
func TestLadoRepoSplitLoopRunsAtStartAndEachInterval(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	driver := &ladoCountingDriver{}
	done := runLadoRepoSplits(ctx, driver, 10*time.Millisecond, slog.New(slog.DiscardHandler))
	deadline := time.Now().Add(30 * time.Second)
	for driver.rounds.Load() < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("the loop drove %d rounds in 30s; want 3", driver.rounds.Load())
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("the loop did not stop within 30s of its context ending")
	}
}
