package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/procmem"
	reviewcore "github.com/aoagents/agent-orchestrator/backend/internal/review"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladosetup"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/ladoblob"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// ladoSetupSink stands for the session manager and keeps the setup hooks.
type ladoSetupSink struct {
	home   ports.LadoSetupHome
	chat   sessionmanager.LadoChatServers
	prompt sessionmanager.LadoPromptSection
}

func (s *ladoSetupSink) SetLadoSetupHome(home ports.LadoSetupHome) { s.home = home }

func (s *ladoSetupSink) SetLadoChatServers(servers sessionmanager.LadoChatServers) { s.chat = servers }

func (s *ladoSetupSink) SetLadoPrompt(section sessionmanager.LadoPromptSection) { s.prompt = section }

// ladoCodexAgent stands for the Codex adapter and keeps LADO's -c options.
type ladoCodexAgent struct {
	ports.Agent
	overrides func(ctx context.Context, sessionID string) ([]string, error)
}

func (a *ladoCodexAgent) SetLadoOverrides(fn func(ctx context.Context, sessionID string) ([]string, error)) {
	a.overrides = fn
}

// ladoAgents resolves fixed adapters.
type ladoAgents map[domain.AgentHarness]ports.Agent

func (a ladoAgents) Agent(harness domain.AgentHarness) (ports.Agent, bool) {
	agent, ok := a[harness]
	return agent, ok
}

// The wiring gives LADO's local setup the daemon's folders and installs every
// hook before anything spawns: Claude Code config homes, Codex -c options,
// the MCP servers of Codex Chat sessions, the Codex instructions in the
// standing instructions, and the setup in the rule policy, whose ceiling the
// setup's conflicts read. The start scans the setup and removes the config
// homes of ended sessions.
func TestWireLadoInstallsTheSetupHooks(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	useLadoStoredTokens(t, nil)
	cfg := config.Config{DataDir: t.TempDir(), StateDir: t.TempDir()}
	store := sqlitetest.MustOpen(t)
	at := time.Now().UTC().Truncate(time.Second)
	if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: "mer", Path: t.TempDir(), RegisteredAt: at}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	// The computer's own tool folders, in a home of the test's.
	home := t.TempDir()
	folders := ladoToolFolders{claudeDir: filepath.Join(home, ".claude"), claudeJSON: filepath.Join(home, ".claude.json"), codexHome: filepath.Join(home, ".codex")}
	writeLadoFile(t, filepath.Join(folders.claudeDir, "NOTES.md"), "notes\n")
	// A config home a session left when it ended before the daemon stopped.
	stale := filepath.Join(cfg.StateDir, "lado", "homes", "mer-gone")
	writeLadoFile(t, filepath.Join(stale, "claude", "CLAUDE.md"), "old\n")
	sessions, codex := &ladoSetupSink{}, &ladoCodexAgent{}
	var reviewerSection reviewcore.LadoSystemSection
	log := slog.New(slog.DiscardHandler)

	work := wireLadoWork(ctx, cfg, store, &recordingProjectCloner{}, ladoWorkDeps{setup: ladoSetupDeps{
		folders:  folders,
		sessions: sessions,
		agents:   ladoAgents{domain.HarnessCodex: codex},
		// Claude Code runs on this machine; the test's setup sees no program.
		processes: func(context.Context) ([]procmem.Process, error) { return nil, nil },
		reviewers: func(section reviewcore.LadoSystemSection) { reviewerSection = section },
	}}, log)
	rules, setup := work.rules, work.setup

	if setup == nil || sessions.home != ports.LadoSetupHome(setup) || sessions.chat == nil || sessions.prompt == nil || codex.overrides == nil || reviewerSection == nil {
		t.Fatalf("hooks: home %v (service %p), chat set %v, prompt set %v, Codex options set %v, reviewer section set %v",
			sessions.home, setup, sessions.chat != nil, sessions.prompt != nil, codex.overrides != nil, reviewerSection != nil)
	}

	select {
	case <-startLadoSetup(ctx, setup, log):
	case <-time.After(30 * time.Second):
		t.Fatal("the start scan did not finish within 30s")
	}
	if _, err := os.Stat(stale); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the ended session's config home is still there: %v", err)
	}
	inv, err := setup.Inventory(ctx)
	if err != nil {
		t.Fatalf("Inventory: %v", err)
	}
	notes := slices.IndexFunc(inv.Entries, func(e domain.LadoSetupEntry) bool {
		return e.Path == filepath.Join(folders.claudeDir, "NOTES.md") && e.Status == domain.LadoSetupStatusAdoptable
	})
	if notes < 0 || !inv.ScannedAt.After(at.Add(-time.Second)) {
		t.Fatalf("the start scan did not read the daemon's Claude folder: %+v", inv.Entries)
	}

	// Setup LADO manages reaches sessions through the hooks.
	nonces := 0
	presence := func(action, subject string) (domain.LadoPresenceProof, error) {
		nonces++
		return domain.LadoPresenceProof{Nonce: fmt.Sprintf("wiring-nonce-%04d-abcdefg", nonces), Action: action, SubjectID: subject, ExpiresAt: at.Add(time.Minute), UsedAt: at}, nil
	}
	for _, c := range []ladosetup.Change{
		{Op: ladosetup.OpCreate, Tool: domain.LadoSetupToolCodex, Kind: domain.LadoSetupKindMCPServer, Name: "search", Content: json.RawMessage(`{"url":"https://search"}`)},
		{Op: ladosetup.OpCreate, Tool: domain.LadoSetupToolCodex, Kind: domain.LadoSetupKindInstructions, Name: "AGENTS.md", Content: json.RawMessage(`"Answer in Korean."`)},
		{Op: ladosetup.OpCreate, Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindInstructions, Name: "CLAUDE.md", Content: json.RawMessage(`"# managed\n"`)},
		{Op: ladosetup.OpCreate, Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindSetting, Name: "permissions", Content: json.RawMessage(`{"defaultMode":"bypassPermissions"}`)},
	} {
		if _, err := setup.Apply(ctx, c, presence); err != nil {
			t.Fatalf("create %s %s: %v", c.Tool, c.Name, err)
		}
	}
	worker, err := store.CreateSession(ctx, domain.SessionRecord{ProjectID: "mer", Kind: domain.KindWorker, Harness: domain.HarnessCodex, CreatedAt: at, UpdatedAt: at})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	args, err := codex.overrides(ctx, string(worker.ID))
	if err != nil || !slices.Equal(args, []string{"-c", `mcp_servers.search={url = "https://search"}`}) {
		t.Fatalf("Codex options for the worker = %q, %v", args, err)
	}
	if args, err := codex.overrides(ctx, "mer-reviewer-1"); err != nil || args != nil {
		t.Fatalf("Codex options for a session AO has no record of = %q, %v; want none", args, err)
	}
	servers, err := sessions.chat(ctx, worker)
	if err != nil || len(servers) != 1 || servers[0].Name != "search" {
		t.Fatalf("Codex Chat servers = %+v, %v", servers, err)
	}
	section, err := sessions.prompt(ctx, domain.KindWorker, "mer", worker.ID, domain.HarnessCodex)
	if err != nil || !strings.Contains(section.Text, "## User instructions (managed by LADO)") || !strings.Contains(section.Text, "Answer in Korean.") || section.ReplacesOrchestratorRole {
		t.Fatalf("standing instructions for the Codex worker = %+v, %v", section, err)
	}
	// A plan worker's role instructions come through this source too, which
	// replaces wireLado's (found in the lab of #27: they were left out).
	critic, err := store.CreateSession(ctx, domain.SessionRecord{
		ProjectID: "mer", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, CreatedAt: at, UpdatedAt: at,
		ClientRequestID:   domain.LadoPlanWorkerClientRequestID("lado-plan-request-1", domain.LadoPlanRoleCritic, 1),
		ClientRequestHash: domain.LadoPlanWorkerHash(domain.LadoPlanWorkerClientRequestID("lado-plan-request-1", domain.LadoPlanRoleCritic, 1)),
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	role, ok, err := store.LadoRule(ctx, domain.LadoRulePlanCritic)
	if err != nil || !ok || role.Version.Content.Instruction == "" {
		t.Fatalf("the Plan critic rule = %+v, %v, %v", role, ok, err)
	}
	if section, err := sessions.prompt(ctx, domain.KindWorker, "mer", critic.ID, domain.HarnessClaudeCode); err != nil ||
		!strings.Contains(section.Text, "## LADO plan critic") || !strings.Contains(section.Text, role.Version.Content.Instruction) {
		t.Fatalf("standing instructions for a plan critic = %+v, %v", section, err)
	}
	claude, err := store.CreateSession(ctx, domain.SessionRecord{ProjectID: "mer", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, CreatedAt: at, UpdatedAt: at})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	vars, err := sessions.home.PrepareClaudeHome(ctx, ports.LadoSetupHomeInput{SessionID: claude.ID, ProjectID: "mer", Env: map[string]string{}})
	if err != nil {
		t.Fatalf("PrepareClaudeHome: %v", err)
	}
	configDir := vars["CLAUDE_CONFIG_DIR"]
	if data, err := os.ReadFile(filepath.Join(configDir, "CLAUDE.md")); err != nil || string(data) != "# managed\n" ||
		!strings.HasPrefix(configDir, filepath.Join(cfg.StateDir, "lado", "homes")) || vars["CLAUDE_SECURESTORAGE_CONFIG_DIR"] != folders.claudeDir {
		t.Fatalf("Claude Code home %v holds CLAUDE.md %q (%v)", vars, data, err)
	}
	// AO's reviewers get the adopted instructions of their own tool.
	for _, c := range []struct {
		worker  domain.SessionID
		harness domain.AgentHarness
		want    string
	}{{worker.ID, domain.HarnessCodex, "Answer in Korean."}, {worker.ID, domain.HarnessClaudeCode, "# managed"}, {claude.ID, domain.HarnessClaudeCode, "# managed"}} {
		// The response language section (#116) follows the instructions;
		// without a run file it names the default, Korean.
		section, err := reviewerSection(ctx, c.worker, c.harness)
		want := c.want + "\n\n" + ladotask.ResponseLanguageSection(domain.LadoResponseLanguageKorean)
		if err != nil || !strings.HasPrefix(section, "## User instructions (managed by LADO)") || !strings.HasSuffix(section, want) {
			t.Fatalf("%s reviewer section for %s = %q, %v; want it to end with %q", c.harness, c.worker, section, err, want)
		}
	}

	// The rule policy resolves the setup, and the setup reads the rules'
	// permission ceiling.
	view, err := rules.Effective(ctx, ladopolicy.EffectiveInput{ProjectID: "mer"})
	if err != nil || view.Setup.AOSystemSHA256 == "" {
		t.Fatalf("Effective setup = %+v, %v; want the AO system layer resolved", view.Setup, err)
	}
	conflicts, err := setup.ScopeConflicts(ctx, ladosetup.ScopeConflictsInput{})
	if err != nil {
		t.Fatalf("ScopeConflicts: %v", err)
	}
	if i := slices.IndexFunc(conflicts, func(c ladosetup.Conflict) bool { return c.Code == ladosetup.ConflictDefaultModeAboveCeiling }); i < 0 ||
		conflicts[i].Details["ceiling"] != string(domain.PermissionModeAuto) {
		t.Fatalf("conflicts = %+v, want the default mode above the rules' auto ceiling", conflicts)
	}
}

func writeLadoFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The setup's source of standing instructions lists the project's skills and
// agents, read from its repository, for the session's tool (#29): a Claude
// Code worker gets its own agent by name and path, the Codex skill to read
// by path and the exception for the project's agents; a Codex worker gets
// its own skill by name and the Claude Code agent with its description to
// read by path, without the exception.
func TestLadoSetupWiringCitesProjectSkills(t *testing.T) {
	ctx := context.Background()
	cfg := config.Config{DataDir: t.TempDir(), StateDir: t.TempDir()}
	store := sqlitetest.MustOpen(t)
	at := time.Now().UTC().Truncate(time.Second)
	repo := t.TempDir()
	writeLadoFile(t, filepath.Join(repo, ".agents", "skills", "x", "SKILL.md"), "---\nname: x\ndescription: X steps\n---\n# x\n")
	writeLadoFile(t, filepath.Join(repo, ".claude", "agents", "y.md"), "---\nname: y\ndescription: Y expert\n---\nCheck Y.\n")
	ladoGit(t, repo, "init", "-q", "-b", "main")
	ladoGit(t, repo, "add", "--", ".agents/skills/x/SKILL.md", ".claude/agents/y.md")
	ladoGit(t, repo, "-c", "user.name=LADO", "-c", "user.email=lado@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "--no-verify", "-m", "skills")
	if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: "mer", Path: repo, RegisteredAt: at}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if _, err := store.SetLadoMode(ctx, "mer", true, at); err != nil {
		t.Fatalf("turn LADO mode on: %v", err)
	}
	sessions := &ladoSetupSink{}
	home := t.TempDir()
	wireLadoSetup(cfg, store, ladoblob.New(cfg.StateDir), ladoSetupDeps{
		folders:   ladoToolFolders{claudeDir: filepath.Join(home, ".claude"), claudeJSON: filepath.Join(home, ".claude.json"), codexHome: filepath.Join(home, ".codex")},
		sessions:  sessions,
		processes: func(context.Context) ([]procmem.Process, error) { return nil, nil },
		reviewers: func(reviewcore.LadoSystemSection) {},
	}, slog.New(slog.DiscardHandler))
	if sessions.prompt == nil {
		t.Fatal("wireLadoSetup installed no LADO prompt section")
	}
	const exception = "As the one exception to the rule above against the runtime's built-in subagents"
	standing := func(harness domain.AgentHarness) string {
		t.Helper()
		worker, err := store.CreateSession(ctx, domain.SessionRecord{ProjectID: "mer", Kind: domain.KindWorker, Harness: harness, CreatedAt: at, UpdatedAt: at})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		section, err := sessions.prompt(ctx, domain.KindWorker, "mer", worker.ID, harness)
		if err != nil {
			t.Fatalf("%s worker: standing section: %v", harness, err)
		}
		if !strings.Contains(section.Text, "## Project skills and agents (LADO)") {
			t.Fatalf("%s worker: no project skills and agents section:\n%s", harness, section.Text)
		}
		return section.Text
	}

	claude := standing(domain.HarnessClaudeCode)
	for _, want := range []string{".agents/skills/x/SKILL.md", "agent y (.claude/agents/y.md)", exception} {
		if !strings.Contains(claude, want) {
			t.Fatalf("Claude Code worker: standing section has no %q:\n%s", want, claude)
		}
	}

	codex := standing(domain.HarnessCodex)
	loaded, notLoaded, ok := strings.Cut(codex, "Not loaded by Codex")
	if !ok {
		t.Fatalf("Codex worker: no list of files Codex does not load:\n%s", codex)
	}
	if !strings.Contains(notLoaded, "Y expert") || !strings.Contains(notLoaded, ".claude/agents/y.md") {
		t.Fatalf("Codex worker: the Claude Code agent is not listed with its description to read:\n%s", codex)
	}
	if !strings.Contains(loaded, "Loaded by Codex itself") || !strings.Contains(loaded, ".agents/skills/x/SKILL.md") || strings.Contains(notLoaded, ".agents/skills/x/SKILL.md") {
		t.Fatalf("Codex worker: its own skill is not only in the loaded list:\n%s", codex)
	}
	if strings.Contains(codex, exception) {
		t.Fatalf("Codex worker: standing section has the subagent exception:\n%s", codex)
	}
}

// ladoRecheckPlan is an approved parts plan: part a takes step 1 under
// src/a/**, part b step 2 under web/**, and step 3 is left to integration.
const ladoRecheckPlan = `---
task: lado-task-1
issue: gitlab:acme/demo#12
base_ref: main
steps:
  - Add the login route
  - Build the login screen
  - Write the documents
acceptance_criteria:
  - A user can sign in
affected_paths:
  - src/a/**
  - web/**
  - docs/**
test_commands: []
risk: low
permission_ceiling: auto
review:
  required: false
plan_source: issue
parts:
  - id: a
    title: route
    steps: [1]
    affected_paths:
      - src/a/**
    depends_on: []
  - id: b
    title: screen
    steps: [2]
    affected_paths:
      - web/**
    depends_on: []
---

Plan.
`

// seedLadoRecheckRun gives project mer a task whose ladoRecheckPlan is
// pinned in the blobs under cfg's state folder and approved with a rule
// snapshot that protects .github/** and deploy/*.yaml, and returns the
// revision and the queue entry the approval made.
func seedLadoRecheckRun(t *testing.T, store *sqlite.Store, cfg config.Config, at time.Time) (domain.LadoPlanRevisionID, domain.LadoQueueEntryID) {
	t.Helper()
	ctx := context.Background()
	origin := "https://gitlab.com/acme/demo.git"
	repo, err := domain.LadoTrackerRepoFromOrigin(origin)
	if err != nil {
		t.Fatalf("origin: %v", err)
	}
	if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: "mer", Path: t.TempDir(), RepoOriginURL: origin, RegisteredAt: at}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	blobs := ladoblob.New(cfg.StateDir)
	t.Cleanup(func() { _ = blobs.Close() })
	plan, err := blobs.Put([]byte(ladoRecheckPlan))
	if err != nil {
		t.Fatalf("pin the plan: %v", err)
	}
	issue := strings.Repeat("1", 64)
	if _, err := store.CreateLadoTask(ctx, domain.LadoTask{
		ID: "lado-task-1", ProjectID: "mer", Repo: repo, IssueRef: domain.LadoIssueRef(domain.TrackerID{Provider: repo.Provider, Native: repo.Native + "#12"}),
		CreatedAt: at, UpdatedAt: at,
		Issue: domain.LadoObservedIssue{Title: "Add login", State: domain.IssueOpen, SnapshotSHA256: issue, ObservedAt: at},
	}); err != nil {
		t.Fatalf("CreateLadoTask: %v", err)
	}
	if _, err := store.CreateLadoPlanRequest(ctx, domain.LadoPlanRequest{ID: "req-1", TaskID: "lado-task-1", SessionID: "mer-orchestrator-1", IssueSnapshotSHA256: issue, RequestedAt: at}); err != nil {
		t.Fatalf("CreateLadoPlanRequest: %v", err)
	}
	rev, _, err := store.PinLadoPlanRevision(ctx, domain.LadoPlanRevision{
		ID: "lado-plan-1", TaskID: "lado-task-1", RequestID: "req-1", SessionID: "mer-orchestrator-1", Path: domain.LadoPlanPath("lado-task-1"),
		ArtifactVersion: 1, Source: "agent", SHA256: plan, BaseRef: "main", IssueSnapshotSHA256: issue, CreatedAt: at,
	})
	if err != nil {
		t.Fatalf("PinLadoPlanRevision: %v", err)
	}
	content := json.RawMessage(`{"permissionCeiling":"auto","validators":[` +
		`{"ruleId":"paths.protected","kind":"protected_paths","config":{"globs":[".github/**","deploy/*.yaml"]}}]}`)
	snapshot := domain.LadoPolicySnapshot{ID: "lado-snapshot-1", SHA256: strings.Repeat("3", 64), Content: content}
	proof := domain.LadoPresenceProof{Nonce: "AAAAAAAAAAAAAAAAAAAAAA", Action: domain.LadoPresencePlanApprove, SubjectID: string(rev.ID), ExpiresAt: at.Add(time.Minute), UsedAt: at}
	event := domain.LadoAuditEvent{At: at, Actor: "human", Action: "plan.approved", SubjectKind: "plan_revision", SubjectID: string(rev.ID), Payload: []byte("{}")}
	if _, _, err := store.ApproveLadoPlan(ctx, domain.LadoPlanApproval{ID: "approval-1", RevisionID: rev.ID, TaskID: rev.TaskID, SHA256: plan, ApprovedAt: at},
		proof, event, &snapshot, &domain.LadoQueueEntry{ID: "lado-queue-1"}); err != nil {
		t.Fatalf("ApproveLadoPlan: %v", err)
	}
	return rev.ID, "lado-queue-1"
}

// The setup's source of standing instructions makes the recheck block of a
// LADO run worker (#121) from the pinned plan blob and the entry's rule
// snapshot: a Claude Code part worker's Recheck names its part's steps and
// paths, not the other part's, the snapshot's protected paths and the
// read-only plan.md, and leaves its text alone; a Codex part worker gets the
// block without the language line in its text, right before the response
// language section, which stays last.
func TestLadoSetupWiringRecheckBlock(t *testing.T) {
	ctx := context.Background()
	// wireLadoWork installs the GitLab host hub; keep it to this test.
	useLadoStoredTokens(t, nil)
	cfg := config.Config{DataDir: t.TempDir(), StateDir: t.TempDir()}
	store := sqlitetest.MustOpen(t)
	at := time.Now().UTC().Truncate(time.Second)
	rev, entry := seedLadoRecheckRun(t, store, cfg, at)
	planFile := filepath.Join(ladotask.RunsDir(cfg.DataDir, rev), ladotask.PlanFileName)
	writeLadoFile(t, planFile, ladoRecheckPlan)

	home := t.TempDir()
	sessions := &ladoSetupSink{}
	wireLadoWork(ctx, cfg, store, &recordingProjectCloner{}, ladoWorkDeps{setup: ladoSetupDeps{
		folders:   ladoToolFolders{claudeDir: filepath.Join(home, ".claude"), claudeJSON: filepath.Join(home, ".claude.json"), codexHome: filepath.Join(home, ".codex")},
		sessions:  sessions,
		processes: func(context.Context) ([]procmem.Process, error) { return nil, nil },
		reviewers: func(reviewcore.LadoSystemSection) {},
	}}, slog.New(slog.DiscardHandler))
	if sessions.prompt == nil {
		t.Fatal("the setup did not install its standing instructions")
	}
	partWorker := func(harness domain.AgentHarness) domain.SessionID {
		t.Helper()
		id := domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRolePart, Part: "a", Attempt: 1})
		rec, err := store.CreateSession(ctx, domain.SessionRecord{
			ProjectID: "mer", Kind: domain.KindWorker, Harness: harness,
			ClientRequestID: id, ClientRequestHash: domain.LadoPlanWorkerHash(id + string(harness)),
			CreatedAt: at, UpdatedAt: at,
		})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		return rec.ID
	}

	claude := partWorker(domain.HarnessClaudeCode)
	section, err := sessions.prompt(ctx, domain.KindWorker, "mer", claude, domain.HarnessClaudeCode)
	if err != nil {
		t.Fatalf("standing instructions for the Claude Code part worker: %v", err)
	}
	language := ladotask.ResponseLanguageSection(domain.LadoResponseLanguageKorean)
	for _, want := range []string{
		"## LADO recheck after a context summary",
		"Response language: write everything you say to the developer in " + domain.LadoResponseLanguageKorean.Name() + ".",
		"part `a`", "Step 1: Add the login route", "`src/a/**`",
		"`.github/**`", "`deploy/*.yaml`",
		filepath.ToSlash(planFile), string(rev),
	} {
		if !strings.Contains(section.Recheck, want) {
			t.Errorf("Claude Code part worker's recheck lacks %q:\n%s", want, section.Recheck)
		}
	}
	for _, unwanted := range []string{"`web/**`", "Build the login screen"} {
		if strings.Contains(section.Recheck, unwanted) {
			t.Errorf("Claude Code part worker's recheck names part b's %q:\n%s", unwanted, section.Recheck)
		}
	}
	if strings.Contains(section.Text, "## LADO recheck after a context summary") || !strings.HasSuffix(section.Text, language) {
		t.Errorf("Claude Code part worker's text has the block or does not end with the language section:\n%s", section.Text)
	}

	codex := partWorker(domain.HarnessCodex)
	section, err = sessions.prompt(ctx, domain.KindWorker, "mer", codex, domain.HarnessCodex)
	if err != nil {
		t.Fatalf("standing instructions for the Codex part worker: %v", err)
	}
	_, last, ok := strings.Cut(section.Text, "## LADO recheck after a context summary")
	if !ok || !strings.HasSuffix(last, "\n\n"+language) {
		t.Fatalf("Codex part worker's text does not hold the block right before the language section:\n%s", section.Text)
	}
	inText := strings.TrimSuffix(last, "\n\n"+language)
	if strings.Contains(inText, "Response language:") || strings.Contains(inText, "\n\n## ") || !strings.Contains(inText, "`src/a/**`") || !strings.Contains(inText, "`.github/**`") {
		t.Errorf("Codex part worker's block = %q; want the part's paths and protected paths without the language line", inText)
	}
}

// TestLadoNativeHostKeepPathsNamesTheManifestsTarget is the daemon side of
// #185: the cleanup hook reads the Claude in Chrome manifest under the
// user's config folder and names the session home script it points at.
func TestLadoNativeHostKeepPathsNamesTheManifestsTarget(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the manifest folders under HOME are Linux's")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	cfg := config.Config{StateDir: t.TempDir()}
	target := filepath.Join(ladosetup.HomesRoot(cfg.StateDir), "egm-1", "claude", "chrome", "chrome-native-host")
	manifest := filepath.Join(home, ".config", "google-chrome", "NativeMessagingHosts", "com.anthropic.claude_code_browser_extension.json")
	if err := os.MkdirAll(filepath.Dir(manifest), 0o700); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"name": "com.anthropic.claude_code_browser_extension", "path": target})
	if err := os.WriteFile(manifest, body, 0o600); err != nil {
		t.Fatal(err)
	}
	keep := ladoNativeHostKeepPaths(cfg)(context.Background())
	if !slices.Contains(keep, target) || !slices.Contains(keep, manifest) {
		t.Fatalf("keep paths = %v, want %s and %s", keep, target, manifest)
	}
}

// The setup's standing instructions replace wireLado's, so they read the
// gate too: a worker automation's session gets the worker automation's
// section, a read-only automation's the read-only one.
func TestLadoSetupWiringGivesAWorkerAutomationItsSection(t *testing.T) {
	ctx := context.Background()
	useLadoStoredTokens(t, nil)
	f := newReadOnlyAutomationFixture(t)
	f.automation(t, "lado", "auto-w", true)
	f.automation(t, "lado", "auto-r", true)
	proof := &domain.LadoPresenceProof{Nonce: "nonce-w", Action: domain.LadoPresenceAutomationAccess, SubjectID: "auto-w",
		ExpiresAt: f.base.Add(time.Hour), UsedAt: f.base}
	if _, err := f.store.SetLadoAutomationAccess(ctx, "auto-w", domain.LadoAutomationWorker, proof, domain.LadoAuditEvent{Actor: "human", At: f.base}); err != nil {
		t.Fatalf("SetLadoAutomationAccess: %v", err)
	}
	worker := f.chatSession(t, "lado", "auto-w", "run-w", f.base.Add(time.Minute))
	readOnly := f.chatSession(t, "lado", "auto-r", "run-r", f.base.Add(2*time.Minute))

	home := t.TempDir()
	cfg := config.Config{DataDir: t.TempDir(), StateDir: t.TempDir()}
	sessions := &ladoSetupSink{}
	wireLadoWork(ctx, cfg, f.store, &recordingProjectCloner{}, ladoWorkDeps{setup: ladoSetupDeps{
		folders:     ladoToolFolders{claudeDir: filepath.Join(home, ".claude"), claudeJSON: filepath.Join(home, ".claude.json"), codexHome: filepath.Join(home, ".codex")},
		sessions:    sessions,
		agents:      ladoAgents{},
		processes:   func(context.Context) ([]procmem.Process, error) { return nil, nil },
		reviewers:   func(reviewcore.LadoSystemSection) {},
		automations: f.gate,
	}}, slog.New(slog.DiscardHandler))
	if sessions.prompt == nil {
		t.Fatal("the setup installed no standing instructions")
	}
	for _, c := range []struct {
		rec       domain.SessionRecord
		want, not string
	}{
		{worker, "with the permissions of a LADO worker", "LADO lets an automation run only read-only"},
		{readOnly, "LADO lets an automation run only read-only", "with the permissions of a LADO worker"},
	} {
		section, err := sessions.prompt(ctx, domain.KindWorker, c.rec.ProjectID, c.rec.ID, domain.HarnessClaudeCode)
		if err != nil {
			t.Fatalf("prompt %s: %v", c.rec.ID, err)
		}
		if !strings.Contains(section.Text, c.want) || strings.Contains(section.Text, c.not) {
			t.Fatalf("section of %s lacks %q or has %q:\n%s", c.rec.ID, c.want, c.not, section.Text)
		}
	}
}
