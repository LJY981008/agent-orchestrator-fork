package ladosetup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/connectors"
)

// splitStore is the fixture's store with the split's tasks in memory, whose
// states a test sets, and failures a test can inject.
type splitStore struct {
	Store
	tasks map[domain.LadoTaskID]domain.LadoTask
	// failActivate and failSetConnector fail that many calls.
	failActivate     int
	failSetConnector int
}

func (s *splitStore) LadoTask(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error) {
	if t, ok := s.tasks[id]; ok {
		return t, true, nil
	}
	return s.Store.LadoTask(ctx, id)
}

func (s *splitStore) ActivateLadoSetupRepoSplit(ctx context.Context, id domain.LadoSetupRepoSplitID, at time.Time, items []domain.LadoSetupItemWithVersion, entries []domain.LadoSetupRepoSplitEntry, event domain.LadoAuditEvent) error {
	if s.failActivate > 0 {
		s.failActivate--
		return errors.New("injected activation failure")
	}
	return s.Store.ActivateLadoSetupRepoSplit(ctx, id, at, items, entries, event)
}

func (s *splitStore) SetLadoSetupRepoSplitEntryConnector(ctx context.Context, id domain.LadoSetupRepoSplitID, position int, connectorID string) error {
	if s.failSetConnector > 0 {
		s.failSetConnector--
		return errors.New("injected connector record failure")
	}
	return s.Store.SetLadoSetupRepoSplitEntryConnector(ctx, id, position, connectorID)
}

// setTask puts a task of the project in a state.
func (s *splitStore) setTask(id domain.LadoTaskID, state domain.LadoTaskState) {
	t := domain.LadoTask{ID: id, ProjectID: testProject, Issue: domain.LadoObservedIssue{URL: "https://example.com/issues/" + string(id)}}
	switch state {
	case domain.LadoTaskCompleted:
		t.Execution = domain.LadoExecution{SessionID: "s-" + domain.SessionID(id)}
		t.Execution.PR.URL, t.Execution.PR.Merged = "https://example.com/pr/1", true
	case domain.LadoTaskCancelled:
		t.CancelledAt = scanAt
	case domain.LadoTaskClosedUnmerged:
		t.Issue.State = domain.IssueCancelled
	case domain.LadoTaskFailed:
		t.Execution = domain.LadoExecution{SessionID: "s-" + domain.SessionID(id), SessionTerminated: true}
	case domain.LadoTaskRunning:
		t.Execution = domain.LadoExecution{SessionID: "s-" + domain.SessionID(id)}
	}
	s.tasks[id] = t
}

// fakeSplitTasks records the tasks it is asked for.
type fakeSplitTasks struct {
	ready    map[domain.ProjectID]error
	requests []SplitTaskRequest
	// fail makes the next create fail with it; failWithID returns an id too.
	fail       error
	failWithID bool
}

func (f *fakeSplitTasks) SetupSplitReady(_ context.Context, project domain.ProjectID) error {
	return f.ready[project]
}

func (f *fakeSplitTasks) CreateSetupSplitTask(_ context.Context, req SplitTaskRequest) (domain.LadoTaskID, error) {
	f.requests = append(f.requests, req)
	id := domain.LadoTaskID("split-task-" + string(rune('a'+len(f.requests)-1)))
	if err := f.fail; err != nil {
		f.fail = nil
		if f.failWithID {
			return id, err
		}
		return "", err
	}
	return id, nil
}

type projectRules struct{ agent, orch string }

// fakeInstructions keeps projects' instructions in memory.
type fakeInstructions struct {
	rules  map[domain.ProjectID]projectRules
	writes int
}

func (f *fakeInstructions) ProjectRules(_ context.Context, project domain.ProjectID) (string, string, error) {
	r := f.rules[project]
	return r.agent, r.orch, nil
}

func (f *fakeInstructions) SetProjectRules(_ context.Context, project domain.ProjectID, agent, orch *string) error {
	r := f.rules[project]
	if agent != nil {
		r.agent = *agent
	}
	if orch != nil {
		r.orch = *orch
	}
	f.rules[project] = r
	f.writes++
	return nil
}

type splitFixture struct {
	*changeFixture
	store *splitStore
	tasks *fakeSplitTasks
	rules *fakeInstructions
	conns *connectors.Service
	repo  string
	clock time.Time
}

const (
	demoAgentRules = "Keep the API stable.\n"
	demoOrchRules  = "Ask before merging."
)

func newSplitFixture(t *testing.T) *splitFixture {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	cf := newProjectChangeFixture(t)
	f := &splitFixture{
		changeFixture: cf,
		store:         &splitStore{Store: cf.store, tasks: map[domain.LadoTaskID]domain.LadoTask{}},
		tasks:         &fakeSplitTasks{ready: map[domain.ProjectID]error{}},
		rules:         &fakeInstructions{rules: map[domain.ProjectID]projectRules{testProject: {demoAgentRules, demoOrchRules}}},
		conns:         connectors.New(t.TempDir(), ""),
		repo:          filepath.Join(cf.root, "demo"),
		clock:         scanAt,
	}
	f.deps.Store = f.store
	f.deps.Clock = func() time.Time { return f.clock }
	n := 0
	f.deps.NewID = func() string {
		n++
		return fmt.Sprintf("id-%04d", n)
	}
	f.svc = New(f.deps)
	f.svc.SetRepoSplitPorts(f.tasks, f.rules, f.conns)

	f.writeRepo(map[string]string{
		"CLAUDE.md":                  "# Demo\nWork in small steps.\n",
		".claude/settings.json":      `{"model":"opus","env":{"FOO":"bar"},"hooks":{"PostToolUse":[{"hooks":[{"type":"command","command":"gofmt -w $FILE"}]}]}}`,
		".claude/agents/reviewer.md": "Review the change.\n",
		".mcp.json":                  `{"mcpServers":{"docs":{"command":"npx","args":["-y","docs-mcp"]},"stream":{"type":"sse","url":"https://e.com/sse"}}}`,
		"backend/main.go":            "package main\n",
	})
	return f
}

// writeRepo commits files in the project's repository and points origin's
// default branch at the commit.
func (f *splitFixture) writeRepo(files map[string]string) string {
	f.t.Helper()
	for p, content := range files {
		f.write(filepath.Join(f.repo, filepath.FromSlash(p)), content)
	}
	git := func(args ...string) string {
		f.t.Helper()
		cmd := exec.Command("git", append([]string{"-C", f.repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		out, err := cmd.CombinedOutput()
		if err != nil {
			f.t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if _, err := os.Stat(filepath.Join(f.repo, ".git")); err != nil {
		git("init", "-q", "-b", "main")
	}
	git("add", "-A")
	git("commit", "-q", "-m", "harness")
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	return git("rev-parse", "HEAD")
}

func moveSetting(name string) RepoSplitChoice {
	return RepoSplitChoice{Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindSetting, Name: name, Action: domain.LadoSetupRepoSplitActionMove}
}

var standardChoices = []RepoSplitChoice{
	moveSetting("model"),
	{Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindAgent, Name: "reviewer.md", Action: domain.LadoSetupRepoSplitActionMove},
	{Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindInstructions, Name: "CLAUDE.md", Action: domain.LadoSetupRepoSplitActionMove},
	{Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindMCPServer, Name: "docs", Action: domain.LadoSetupRepoSplitActionMove},
}

// approve previews the choices and approves them with a fresh proof.
func (f *splitFixture) approve(choices []RepoSplitChoice) (RepoSplitResult, error) {
	f.t.Helper()
	dry, err := f.svc.ApproveRepoSplit(context.Background(), RepoSplitRequest{ProjectID: testProject, Entries: choices, DryRun: true})
	if err != nil {
		f.t.Fatalf("dry run: %v", err)
	}
	return f.svc.ApproveRepoSplit(context.Background(), RepoSplitRequest{
		ProjectID: testProject, Entries: choices, PlanSHA256: dry.Preview.PlanSHA256, Presence: f.presence(),
	})
}

func (f *splitFixture) mustApprove(choices []RepoSplitChoice) RepoSplitView {
	f.t.Helper()
	res, err := f.approve(choices)
	if err != nil {
		f.t.Fatalf("approve: %v", err)
	}
	if !res.Applied || res.Split == nil {
		f.t.Fatalf("approve answered %+v", res)
	}
	return *res.Split
}

func (f *splitFixture) drive() {
	f.t.Helper()
	if err := f.svc.DriveRepoSplits(context.Background()); err != nil {
		f.t.Fatalf("drive: %v", err)
	}
}

func (f *splitFixture) split(id domain.LadoSetupRepoSplitID) RepoSplitView {
	f.t.Helper()
	view, err := f.svc.RepoSplit(context.Background(), id)
	if err != nil {
		f.t.Fatal(err)
	}
	return view
}

// projectItems returns the live items of the project by name.
func (f *splitFixture) projectItems() map[string]domain.LadoSetupItemWithVersion {
	f.t.Helper()
	items, err := f.store.ListLiveLadoSetupItems(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	out := map[string]domain.LadoSetupItemWithVersion{}
	for _, iv := range items {
		if iv.Item.ProjectID == testProject {
			out[iv.Item.Name] = iv
		}
	}
	return out
}

func (f *splitFixture) projectConnectors() []connectors.Connector {
	f.t.Helper()
	list, err := f.conns.List(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return list
}

func (f *splitFixture) auditActions() []string {
	var out []string
	for _, row := range f.query(`SELECT action FROM lado_audit_events WHERE subject_kind = 'setup_repo_split' ORDER BY id`) {
		out = append(out, row[0].(string))
	}
	return out
}

func TestRepoSplitPreviewReadsTheRemoteDefaultBranch(t *testing.T) {
	f := newSplitFixture(t)
	p, err := f.svc.RepoSplitPreview(context.Background(), testProject)
	if err != nil {
		t.Fatal(err)
	}
	if p.BaseRef != "origin/main" || len(p.BaseCommit) != 40 || p.HeadDiffers || !p.LadoMode || !p.RepositoryConnected || !p.OSVerified {
		t.Fatalf("preview %+v", p)
	}
	byID := map[string]RepoSplitEntry{}
	for _, e := range p.Entries {
		byID[e.RepoPath+"#"+e.Key] = e
	}
	if e := byID[".mcp.json#docs"]; e.ConnectorKey != "docs" || !e.Movable || e.Target != domain.LadoSetupRepoSplitTargetConnector {
		t.Fatalf("docs server %+v", e)
	}
	if e := byID[".mcp.json#stream"]; e.Movable || e.Reason != domain.LadoSetupRepoSplitReasonConnectorUnsupported {
		t.Fatalf("sse server %+v", e)
	}
	if e := byID[".claude/settings.json#hooks"]; e.Reason != domain.LadoSetupRepoSplitReasonFormatterHook {
		t.Fatalf("hooks %+v", e)
	}
	// A key another project's connector holds is not movable.
	if _, err := f.conns.Create(context.Background(), connectors.Input{Key: "docs", Name: "docs", Transport: connectors.TransportStdio, Command: "x", ProjectID: otherProject}); err != nil {
		t.Fatal(err)
	}
	p, err = f.svc.RepoSplitPreview(context.Background(), testProject)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range p.Entries {
		if e.Key == "docs" && (e.Movable || e.Reason != domain.LadoSetupRepoSplitReasonConnectorKeyTaken) {
			t.Fatalf("taken key %+v", e)
		}
	}

	// A local commit the remote does not have is a warning, not the base.
	f.write(filepath.Join(f.repo, "notes.txt"), "x\n")
	cmd := exec.Command("git", "-C", f.repo, "-c", "user.name=t", "-c", "user.email=t@e", "-c", "commit.gpgsign=false", "commit", "-qam", "x", "--allow-empty")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	p2, err := f.svc.RepoSplitPreview(context.Background(), testProject)
	if err != nil || !p2.HeadDiffers || p2.BaseCommit != p.BaseCommit {
		t.Fatalf("head differs: %+v %v", p2.HeadDiffers, err)
	}
}

func TestRepoSplitApprovalRefusals(t *testing.T) {
	ctx := context.Background()
	f := newSplitFixture(t)
	dry, err := f.svc.ApproveRepoSplit(ctx, RepoSplitRequest{ProjectID: testProject, Entries: standardChoices, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	pv := dry.Preview
	if pv.Items != 2 || len(pv.Instructions) != 1 || pv.Instructions[0].InstructionTarget != domain.LadoSetupInstructionBoth ||
		len(pv.Connectors) != 1 || pv.Connectors[0].Key != "docs" || len(pv.DeletePaths) != 2 || len(pv.EditKeys) != 2 || pv.Pending {
		t.Fatalf("dry run %+v", pv)
	}
	before := f.dbState()
	called := false
	spy := func(action, subject string) (domain.LadoPresenceProof, error) {
		called = true
		return f.presence()(action, subject)
	}
	apply := func(sum string, presence func(string, string) (domain.LadoPresenceProof, error)) error {
		_, err := f.svc.ApproveRepoSplit(ctx, RepoSplitRequest{ProjectID: testProject, Entries: standardChoices, PlanSHA256: sum, Presence: presence})
		return err
	}

	// LADO mode off and no repository are refused before the proof is read,
	// and nothing is written.
	f.tasks.ready[testProject] = apierr.Conflict("LADO_MODE_OFF", "off", nil)
	wantAPIError(t, apply(pv.PlanSHA256, spy), "LADO_MODE_OFF")
	f.tasks.ready[testProject] = apierr.Conflict("LADO_REPOSITORY_NOT_CONNECTED", "no repo", nil)
	wantAPIError(t, apply(pv.PlanSHA256, spy), "LADO_REPOSITORY_NOT_CONNECTED")
	delete(f.tasks.ready, testProject)
	if called {
		t.Fatal("the proof was read for a project that is not ready")
	}
	// An OS where delivery is not verified.
	darwin := f.deps
	darwin.GOOS = "darwin"
	other := New(darwin)
	other.SetRepoSplitPorts(f.tasks, f.rules, f.conns)
	_, err = other.ApproveRepoSplit(ctx, RepoSplitRequest{ProjectID: testProject, Entries: standardChoices, PlanSHA256: pv.PlanSHA256, Presence: spy})
	wantAPIError(t, err, CodeOSUnverified)
	// Without ports.
	bare := New(f.deps)
	_, err = bare.ApproveRepoSplit(ctx, RepoSplitRequest{ProjectID: testProject, Entries: standardChoices, PlanSHA256: pv.PlanSHA256, Presence: spy})
	wantAPIError(t, err, CodeSplitUnavailable)
	// Without a proof.
	wantAPIError(t, apply(pv.PlanSHA256, nil), "LADO_PRESENCE_REQUIRED")
	if called {
		t.Fatal("the proof was read before the preconditions passed")
	}
	// A repository that changed after the preview.
	wantAPIError(t, apply(strings.Repeat("a", 64), f.presence()), CodeChanged)
	// An entry that cannot move.
	notMovable := append(slices.Clone(standardChoices), RepoSplitChoice{Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindMCPServer, Name: "stream", Action: domain.LadoSetupRepoSplitActionMove})
	nd, err := f.svc.ApproveRepoSplit(ctx, RepoSplitRequest{ProjectID: testProject, Entries: notMovable, DryRun: true})
	if err != nil || len(nd.Preview.Conflicts) != 1 || nd.Preview.Conflicts[0].Code != CodeSplitNotMovable || nd.Preview.Conflicts[0].Details["reason"] != "connector_unsupported" {
		t.Fatalf("dry run of a not movable entry: %+v %v", nd.Preview, err)
	}
	_, err = f.svc.ApproveRepoSplit(ctx, RepoSplitRequest{ProjectID: testProject, Entries: notMovable, PlanSHA256: nd.Preview.PlanSHA256, Presence: f.presence()})
	if d := wantAPIError(t, err, CodeSplitNotMovable); d["reason"] != "connector_unsupported" {
		t.Fatalf("details %v", d)
	}
	// An entry the harness does not have.
	_, err = f.svc.ApproveRepoSplit(ctx, RepoSplitRequest{ProjectID: testProject, Entries: []RepoSplitChoice{moveSetting("nothing")}, DryRun: true})
	wantAPIError(t, err, CodeSplitInvalid)
	if after := f.dbState(); !mapsEqual(before, after) {
		t.Fatal("a refused approval wrote to the store")
	}

	// A repository without a remote default branch.
	for _, ref := range []string{"refs/remotes/origin/HEAD", "refs/remotes/origin/main"} {
		args := []string{"-C", f.repo, "update-ref", "-d", ref}
		if ref == "refs/remotes/origin/HEAD" {
			args = []string{"-C", f.repo, "symbolic-ref", "-d", ref}
		}
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	_, err = f.svc.ApproveRepoSplit(ctx, RepoSplitRequest{ProjectID: testProject, Entries: standardChoices, DryRun: true})
	wantAPIError(t, err, CodeSplitNoBase)
}

func mapsEqual(a, b map[string][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if !slices.Equal(v, b[k]) {
			return false
		}
	}
	return true
}

func TestRepoSplitActivatesOnlyAfterTheCleanupCompletes(t *testing.T) {
	ctx := context.Background()
	f := newSplitFixture(t)
	view := f.mustApprove(standardChoices)
	if view.State != domain.LadoSetupRepoSplitPendingMerge || view.TaskID == "" || len(view.Entries) != 4 {
		t.Fatalf("approved %+v", view)
	}
	// The cleanup task names paths, keys and hashes, never content.
	req := f.tasks.requests[0]
	if req.Kind != SplitTaskCleanup || len(req.Entries) != 4 {
		t.Fatalf("cleanup request %+v", req)
	}
	// A second approval while the first waits.
	_, err := f.approve(standardChoices)
	wantAPIError(t, err, CodeSplitPending)

	// Before the cleanup completes nothing reaches a session.
	f.store.setTask(view.TaskID, domain.LadoTaskRunning)
	f.drive()
	if len(f.projectItems()) != 0 || len(f.projectConnectors()) != 0 || f.rules.writes != 0 {
		t.Fatal("the split delivered something before its cleanup completed")
	}
	if v := f.split(view.ID); v.State != domain.LadoSetupRepoSplitPendingMerge || v.TaskState != domain.LadoTaskRunning {
		t.Fatalf("waiting split %+v", v)
	}

	f.store.setTask(view.TaskID, domain.LadoTaskCompleted)
	f.drive()
	f.drive()
	items := f.projectItems()
	if len(items) != 2 || items["model"].Version.Version != 1 || items["reviewer.md"].Item.ProjectID != testProject {
		t.Fatalf("items %+v", items)
	}
	conns := f.projectConnectors()
	if len(conns) != 1 || conns[0].Key != "docs" || conns[0].ProjectID != testProject || conns[0].Command != "npx" {
		t.Fatalf("connectors %+v", conns)
	}
	// The workers used the server from .mcp.json; they keep it (#253).
	if conns[0].Lado.Receivers != connectors.ReceiversAll {
		t.Fatalf("receivers of a moved server = %q", conns[0].Lado.Receivers)
	}
	r := f.rules.rules[testProject]
	for _, rules := range []string{r.agent, r.orch} {
		if blocks := domain.LadoRepoSplitInstructionBlocks(rules); len(blocks) != 1 || blocks[0].Text != "# Demo\nWork in small steps." {
			t.Fatalf("rules %q", rules)
		}
	}
	if !strings.HasPrefix(r.agent, demoAgentRules) || !strings.HasPrefix(r.orch, demoOrchRules) {
		t.Fatalf("the rules that were there changed: %q %q", r.agent, r.orch)
	}
	v := f.split(view.ID)
	if v.State != domain.LadoSetupRepoSplitActive || v.InstructionsMissing || len(v.StillInRepo) == 0 {
		t.Fatalf("active split %+v", v)
	}
	if got := f.auditActions(); !slices.Equal(got, []string{domain.LadoAuditSetupRepoSplitApproved, domain.LadoAuditSetupRepoSplitActivated}) {
		t.Fatalf("audit %v", got)
	}
	// The managed copy of the project's agent is under its project.
	if _, err := os.Stat(filepath.Join(f.state, "lado", "harness", "projects", testProject, "claude", "agents", "reviewer.md")); err != nil {
		t.Fatalf("managed copy: %v", err)
	}

	// Someone saves the instructions without the worker's block.
	f.rules.rules[testProject] = projectRules{demoAgentRules, r.orch}
	if v := f.split(view.ID); !v.InstructionsMissing {
		t.Fatal("a missing block is not reported")
	}
	f.rules.rules[testProject] = r

	// Revert: nothing changed, then a cancelled revert, then a completed one.
	dry, err := f.svc.RevertRepoSplit(ctx, RevertRequest{SplitID: view.ID, DryRun: true})
	if err != nil || len(dry.Preview.Entries) != 4 || dry.Preview.ChangedCount != 0 {
		t.Fatalf("revert dry run %+v %v", dry.Preview, err)
	}
	f.mustApply(Change{Op: OpEdit, ItemID: items["model"].Item.ID, BaseVersion: 1, Content: json.RawMessage(`"haiku"`)}, true)
	_, err = f.svc.RevertRepoSplit(ctx, RevertRequest{SplitID: view.ID})
	wantAPIError(t, err, "LADO_PRESENCE_REQUIRED")
	res, err := f.svc.RevertRepoSplit(ctx, RevertRequest{SplitID: view.ID, Presence: f.presence()})
	if err != nil || res.Split.State != domain.LadoSetupRepoSplitReverting {
		t.Fatalf("revert %+v %v", res, err)
	}
	revert := f.tasks.requests[len(f.tasks.requests)-1]
	var changed []SplitTaskEntry
	for _, e := range revert.Entries {
		if e.Changed {
			changed = append(changed, e)
		}
	}
	if revert.Kind != SplitTaskRevert || len(changed) != 1 || changed[0].Name != "model" || changed[0].Version != 2 {
		t.Fatalf("revert request %+v", revert)
	}
	if info, err := os.Stat(changed[0].LocalPath); err != nil || info.Mode().Perm() != 0o600 || readFile(t, changed[0].LocalPath) != `"haiku"` {
		t.Fatalf("revert file %v %v", info, err)
	}
	f.store.setTask(res.Split.RevertTaskID, domain.LadoTaskCancelled)
	f.drive()
	if v := f.split(view.ID); v.State != domain.LadoSetupRepoSplitActive {
		t.Fatalf("cancelled revert left %s", v.State)
	}
	if _, err := os.Stat(changed[0].LocalPath); !os.IsNotExist(err) {
		t.Fatalf("the revert files stayed: %v", err)
	}

	res, err = f.svc.RevertRepoSplit(ctx, RevertRequest{SplitID: view.ID, Presence: f.presence()})
	if err != nil {
		t.Fatal(err)
	}
	f.store.setTask(res.Split.RevertTaskID, domain.LadoTaskCompleted)
	f.drive()
	if v := f.split(view.ID); v.State != domain.LadoSetupRepoSplitReverted {
		t.Fatalf("completed revert left %s", v.State)
	}
	if len(f.projectItems()) != 0 || len(f.projectConnectors()) != 0 {
		t.Fatal("the revert left items or connectors")
	}
	if got := f.rules.rules[testProject]; got.agent != demoAgentRules || got.orch != demoOrchRules {
		t.Fatalf("the revert left the rules %q %q", got.agent, got.orch)
	}
	if got := f.auditActions(); !slices.Contains(got, domain.LadoAuditSetupRepoSplitReverted) || !slices.Contains(got, domain.LadoAuditSetupRepoSplitRevertCancelled) {
		t.Fatalf("audit %v", got)
	}
}

func TestRepoSplitRevertRefusesSecrets(t *testing.T) {
	ctx := context.Background()
	f := newSplitFixture(t)
	view := f.mustApprove([]RepoSplitChoice{moveSetting("env")})
	f.store.setTask(view.TaskID, domain.LadoTaskCompleted)
	f.drive()
	env := f.projectItems()["env"]
	f.mustApply(Change{Op: OpEdit, ItemID: env.Item.ID, BaseVersion: 1, Content: json.RawMessage(`{"FOO":"bar","API_TOKEN":"abcdef123456"}`)}, true)
	dry, err := f.svc.RevertRepoSplit(ctx, RevertRequest{SplitID: view.ID, DryRun: true})
	if err != nil || dry.Preview.ChangedCount != 1 || !dry.Preview.Entries[0].SecretSuspected {
		t.Fatalf("dry run %+v %v", dry.Preview, err)
	}
	_, err = f.svc.RevertRepoSplit(ctx, RevertRequest{SplitID: view.ID, Presence: f.presence()})
	if d := wantAPIError(t, err, CodeSplitRevertSecret); d["entries"] == nil {
		t.Fatalf("details %v", d)
	}
	if v := f.split(view.ID); v.State != domain.LadoSetupRepoSplitActive {
		t.Fatalf("a refused revert left %s", v.State)
	}
	if _, err := os.Stat(f.svc.revertDir(view.ID)); !os.IsNotExist(err) {
		t.Fatalf("a refused revert wrote files: %v", err)
	}
}

func TestRepoSplitAbandonment(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		state  domain.LadoTaskState
		reason domain.LadoSetupRepoSplitAbandonReason
	}{
		{domain.LadoTaskCancelled, domain.LadoSetupRepoSplitTaskCancelled},
		{domain.LadoTaskClosedUnmerged, domain.LadoSetupRepoSplitTaskClosedUnmerged},
		{domain.LadoTaskFailed, ""},
	} {
		t.Run(string(tc.state), func(t *testing.T) {
			f := newSplitFixture(t)
			view := f.mustApprove(standardChoices)
			f.store.setTask(view.TaskID, tc.state)
			f.drive()
			v := f.split(view.ID)
			if tc.reason == "" {
				if v.State != domain.LadoSetupRepoSplitPendingMerge || v.TaskState != domain.LadoTaskFailed {
					t.Fatalf("failed task: %+v", v)
				}
			} else if v.State != domain.LadoSetupRepoSplitAbandoned || v.AbandonReason != tc.reason {
				t.Fatalf("%s: %s %s", tc.state, v.State, v.AbandonReason)
			}
			if len(f.projectItems()) != 0 || len(f.projectConnectors()) != 0 || f.rules.writes != 0 {
				t.Fatal("an abandoned split created something")
			}
			// Only a split without a task can be discarded.
			_, err := f.svc.DiscardRepoSplit(ctx, view.ID)
			wantAPIError(t, err, CodeSplitState)
		})
	}

	t.Run("no task", func(t *testing.T) {
		f := newSplitFixture(t)
		f.tasks.fail = apierr.Internal("BOOM", "boom")
		_, err := f.approve(standardChoices)
		wantAPIError(t, err, "BOOM")
		splits, _ := f.store.ListLadoSetupRepoSplits(ctx, testProject)
		if len(splits) != 1 || splits[0].AbandonReason != domain.LadoSetupRepoSplitTaskMissing {
			t.Fatalf("a split whose task failed: %+v", splits)
		}
	})

	t.Run("unconfirmed task", func(t *testing.T) {
		f := newSplitFixture(t)
		f.tasks.fail, f.tasks.failWithID = apierr.Conflict("LADO_ISSUE_CREATE_UNCONFIRMED", "x", nil), true
		res, err := f.approve(standardChoices)
		if err != nil || res.Split.TaskID == "" || !slices.Contains(res.Warnings, "LADO_ISSUE_CREATE_UNCONFIRMED") {
			t.Fatalf("%+v %v", res, err)
		}
	})

	t.Run("task missing and discard", func(t *testing.T) {
		f := newSplitFixture(t)
		// The daemon stopped between the record and the task.
		split := domain.LadoSetupRepoSplit{
			ID: "lost", ProjectID: testProject, State: domain.LadoSetupRepoSplitPendingMerge, BaseCommit: strings.Repeat("a", 40),
			PlanSHA256: strings.Repeat("b", 64), OS: "linux", Actor: "human", CreatedAt: f.clock,
		}
		entry := domain.LadoSetupRepoSplitEntry{
			Target: domain.LadoSetupRepoSplitTargetItem, Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindSetting, Name: "model",
			RepoPath: ".claude/settings.json", Key: "model", OriginalSHA256: strings.Repeat("c", 64), ContentKind: domain.LadoSetupContentJSON,
			ContentSHA256: strings.Repeat("d", 64), State: domain.LadoSetupRepoSplitEntryPending,
		}
		if err := f.store.CreateLadoSetupRepoSplit(ctx, split, []domain.LadoSetupRepoSplitEntry{entry}, f.svc.loopEvent(domain.LadoAuditSetupRepoSplitApproved, "lost", map[string]any{}), nil); err != nil {
			t.Fatal(err)
		}
		f.drive()
		if v := f.split("lost"); v.State != domain.LadoSetupRepoSplitPendingMerge {
			t.Fatalf("abandoned before the grace: %s", v.State)
		}
		f.clock = f.clock.Add(splitTaskGrace + time.Second)
		f.drive()
		if v := f.split("lost"); v.State != domain.LadoSetupRepoSplitAbandoned || v.AbandonReason != domain.LadoSetupRepoSplitTaskMissing {
			t.Fatalf("after the grace: %s %s", v.State, v.AbandonReason)
		}

		split.ID = "discard-me"
		if err := f.store.CreateLadoSetupRepoSplit(ctx, split, []domain.LadoSetupRepoSplitEntry{entry}, f.svc.loopEvent(domain.LadoAuditSetupRepoSplitApproved, "discard-me", map[string]any{}), nil); err != nil {
			t.Fatal(err)
		}
		v, err := f.svc.DiscardRepoSplit(ctx, "discard-me")
		if err != nil || v.State != domain.LadoSetupRepoSplitAbandoned || v.AbandonReason != domain.LadoSetupRepoSplitDiscarded {
			t.Fatalf("discard %+v %v", v, err)
		}
	})
}

func TestRepoSplitActivationRetries(t *testing.T) {
	f := newSplitFixture(t)
	view := f.mustApprove(standardChoices)
	f.store.setTask(view.TaskID, domain.LadoTaskCompleted)

	// The connector is created, but recording its id fails: the next try
	// finds it by key and project instead of making a second one.
	f.store.failSetConnector = 1
	if err := f.svc.DriveRepoSplits(context.Background()); err == nil {
		t.Fatal("an injected failure passed")
	}
	if v := f.split(view.ID); v.State != domain.LadoSetupRepoSplitPendingMerge || v.Error == "" {
		t.Fatalf("after a failed try: %s %q", v.State, v.Error)
	}
	// The activation's transaction fails once.
	f.store.failActivate = 1
	if err := f.svc.DriveRepoSplits(context.Background()); err == nil {
		t.Fatal("an injected failure passed")
	}
	f.drive()
	if conns := f.projectConnectors(); len(conns) != 1 {
		t.Fatalf("connectors %+v", conns)
	}
	v := f.split(view.ID)
	if v.State != domain.LadoSetupRepoSplitActive || v.Error != "" {
		t.Fatalf("after the retries: %s %q", v.State, v.Error)
	}
	if blocks := domain.LadoRepoSplitInstructionBlocks(f.rules.rules[testProject].agent); len(blocks) != 1 {
		t.Fatalf("blocks %d", len(blocks))
	}
}

func TestRepoSplitSkipsAConnectorWhoseKeyWasTaken(t *testing.T) {
	ctx := context.Background()
	f := newSplitFixture(t)
	view := f.mustApprove(standardChoices)
	// Between the approval and the merge another project took the key.
	if _, err := f.conns.Create(ctx, connectors.Input{Key: "docs", Name: "docs", Transport: connectors.TransportStdio, Command: "x", ProjectID: otherProject}); err != nil {
		t.Fatal(err)
	}
	f.store.setTask(view.TaskID, domain.LadoTaskCompleted)
	f.drive()
	v := f.split(view.ID)
	if v.State != domain.LadoSetupRepoSplitActive {
		t.Fatalf("state %s", v.State)
	}
	for _, e := range v.Entries {
		if e.Target == domain.LadoSetupRepoSplitTargetConnector {
			if e.State != domain.LadoSetupRepoSplitEntrySkipped || e.SkipReason != domain.LadoSetupRepoSplitReasonConnectorKeyTaken || e.Content == "" {
				t.Fatalf("connector entry %+v", e)
			}
		} else if e.State != domain.LadoSetupRepoSplitEntryActive {
			t.Fatalf("entry %s is %s", e.Name, e.State)
		}
	}
	if len(f.projectItems()) != 2 {
		t.Fatal("the other entries were not activated")
	}
	if got := f.auditActions(); !slices.Contains(got, domain.LadoAuditSetupRepoSplitEntrySkipped) {
		t.Fatalf("audit %v", got)
	}
}
