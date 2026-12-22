package daemon

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/ladoblob"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// ladoSkillPlan is an approved single plan whose first step names the
// repository's skill design and whose second names a skill it has none of.
const ladoSkillPlan = `---
task: lado-task-1
issue: github:acme/demo#12
base_ref: main
steps:
  - "Build the login screen (스킬: design)"
  - "Write the documents (스킬: missing)"
acceptance_criteria:
  - A user can sign in
affected_paths:
  - web/**
test_commands: []
risk: low
permission_ceiling: auto
review:
  required: false
plan_source: issue
---

Plan.
`

// seedLadoSkillRun gives project mer, a git repository with the skill
// .claude/skills/design, a task whose ladoSkillPlan is pinned and approved,
// and one worker of the approval whose Claude transcript is registered as a
// usage source. It returns the revision, the worker and the transcript.
func seedLadoSkillRun(t *testing.T, dir string, store *sqlite.Store, cfg config.Config, at time.Time) (domain.LadoPlanRevisionID, domain.SessionID, string) {
	t.Helper()
	ctx := context.Background()
	repo := t.TempDir()
	writeLadoFile(t, filepath.Join(repo, ".claude", "skills", "design", "SKILL.md"), "---\nname: design\ndescription: Screen rules\n---\n# design\n")
	ladoGit(t, repo, "init", "-q", "-b", "main")
	ladoGit(t, repo, "add", "--", ".claude/skills/design/SKILL.md")
	ladoGit(t, repo, "-c", "user.name=LADO", "-c", "user.email=lado@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "--no-verify", "-m", "skills")
	origin := "https://github.com/acme/demo.git"
	tracker, err := domain.LadoTrackerRepoFromOrigin(origin)
	if err != nil {
		t.Fatalf("origin: %v", err)
	}
	if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: "mer", Path: repo, RepoOriginURL: origin, RegisteredAt: at}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if _, err := store.SetLadoMode(ctx, "mer", true, at); err != nil {
		t.Fatalf("turn LADO mode on: %v", err)
	}
	blobs := ladoblob.New(cfg.StateDir)
	t.Cleanup(func() { _ = blobs.Close() })
	plan, err := blobs.Put([]byte(ladoSkillPlan))
	if err != nil {
		t.Fatalf("pin the plan: %v", err)
	}
	issue := strings.Repeat("1", 64)
	if _, err := store.CreateLadoTask(ctx, domain.LadoTask{
		ID: "lado-task-1", ProjectID: "mer", Repo: tracker, IssueRef: domain.LadoIssueRef(domain.TrackerID{Provider: tracker.Provider, Native: tracker.Native + "#12"}),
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
	snapshot := domain.LadoPolicySnapshot{ID: "lado-snapshot-1", SHA256: strings.Repeat("3", 64), Content: json.RawMessage(`{"permissionCeiling":"auto","validators":[]}`)}
	proof := domain.LadoPresenceProof{Nonce: "AAAAAAAAAAAAAAAAAAAAAA", Action: domain.LadoPresencePlanApprove, SubjectID: string(rev.ID), ExpiresAt: at.Add(time.Minute), UsedAt: at}
	event := domain.LadoAuditEvent{At: at, Actor: "human", Action: "plan.approved", SubjectKind: "plan_revision", SubjectID: string(rev.ID), Payload: []byte("{}")}
	if _, _, err := store.ApproveLadoPlan(ctx, domain.LadoPlanApproval{ID: "approval-1", RevisionID: rev.ID, TaskID: rev.TaskID, SHA256: plan, ApprovedAt: at},
		proof, event, &snapshot, &domain.LadoQueueEntry{ID: "lado-queue-1"}); err != nil {
		t.Fatalf("ApproveLadoPlan: %v", err)
	}
	worker, err := store.CreateSession(ctx, domain.SessionRecord{ProjectID: "mer", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, CreatedAt: at, UpdatedAt: at})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	transcript := filepath.Join(t.TempDir(), "main.jsonl")
	if err := os.WriteFile(transcript, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// The execution and the usage rows go in through a connection without
	// foreign keys, as the other wiring tests seed them.
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	if _, err := raw.Exec(`INSERT INTO lado_executions (session_id, task_id, queue_entry_id, plan_revision_id, plan_approval_id, policy_snapshot_id, attempt,
			started_at, base_branch, base_remote, role, part_id)
		VALUES (?, 'lado-task-1', 'lado-queue-1', ?, 'approval-1', 'lado-snapshot-1', 1, ?, 'main', 'origin', '', '')`, string(worker.ID), string(rev.ID), at); err != nil {
		t.Fatalf("seed the execution: %v", err)
	}
	res, err := raw.Exec(`INSERT INTO usage_bindings (session_id, harness, native_root_id, state, updated_at)
		VALUES (?, 'claude-code', 'root', 'active', CURRENT_TIMESTAMP)`, string(worker.ID))
	if err != nil {
		t.Fatalf("seed usage binding: %v", err)
	}
	binding, _ := res.LastInsertId()
	if _, err := raw.Exec(`INSERT INTO usage_sources (binding_id, kind, native_session_id, subagent_id, artifact_path, state, updated_at)
		VALUES (?, 'claude_main', 'native', '', ?, 'active', CURRENT_TIMESTAMP)`, binding, transcript); err != nil {
		t.Fatalf("seed usage source: %v", err)
	}
	return rev.ID, worker.ID, transcript
}

// skillStates is "name=state" for each named skill of the session.
func skillStates(t *testing.T, view domain.LadoSkillUseView, session domain.SessionID) []string {
	t.Helper()
	var out []string
	for _, s := range view.Sessions {
		if s.SessionID != session {
			continue
		}
		for _, skill := range s.Skills {
			out = append(out, skill.Name+"="+string(skill.State))
		}
	}
	return out
}

// The daemon's LADO wiring joins the skill read check (#236) four ways: the
// task service has the setup's skill list (a plan view warns of the name the
// repository has no skill of), the worker watch's tick reads the
// transcripts, the verification loop hands the evidence files' skills
// sections to the same service, and the API serves it.
func TestLadoSkillWiring(t *testing.T) {
	ctx := context.Background()
	useLadoStoredTokens(t, nil)
	dir := t.TempDir()
	store := sqlitetest.MustOpenAt(t, dir)
	cfg := config.Config{DataDir: t.TempDir(), StateDir: t.TempDir()}
	at := time.Now().UTC().Truncate(time.Second)
	rev, worker, transcript := seedLadoSkillRun(t, dir, store, cfg, at)
	log := slog.New(slog.DiscardHandler)
	work := wireLadoWork(ctx, cfg, store, &recordingProjectCloner{}, ladoWorkDeps{}, log)
	if work.skills == nil {
		t.Fatal("wireLadoWork built no skill service")
	}

	// The skill list: without deps.References the plan view warns of nothing.
	view, err := work.tasks.Plan(ctx, rev)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if !slices.Equal(view.UnknownSkills, []string{"missing"}) {
		t.Fatalf("plan view's unknown skills = %q, want [missing]: the task service has no skill list", view.UnknownSkills)
	}

	// The tick: only the worker watch's pass reads the transcript.
	line := `{"isSidechain":false,"type":"assistant","timestamp":"2026-12-22T08:00:00.000Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Read","input":{"file_path":"/work/repo/.claude/skills/design/SKILL.md"}}]}}
{"isSidechain":false,"type":"user","timestamp":"2026-12-22T08:00:01.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":[{"type":"text","text":"1\t---\n"}]}]}}
`
	if err := os.WriteFile(transcript, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := work.skills.SkillUse(ctx, worker)
	if err != nil {
		t.Fatalf("SkillUse before the pass: %v", err)
	}
	if got := skillStates(t, before, worker); slices.Contains(got, "design=read") {
		t.Fatalf("skill use before any pass = %q; nothing read the transcript yet", got)
	}
	runLadoWatchPass(ctx, work.watch, log)
	after, err := work.skills.SkillUse(ctx, worker)
	if err != nil {
		t.Fatalf("SkillUse after the pass: %v", err)
	}
	if got := skillStates(t, after, worker); !slices.Equal(got, []string{"design=read", "missing=" + string(domain.LadoSkillUnconfirmed)}) {
		t.Fatalf("skill use after the watch's pass = %q, want design read and the unlisted missing unconfirmed: the tick does not read skill use", got)
	}

	// The evidence reports: the verification loop's SkillReports is the
	// same service. The loop reads it only on a verification pass, so the
	// field is read here.
	reports := reflect.ValueOf(work.verify).Elem().FieldByName("deps").FieldByName("SkillReports")
	if !reports.IsValid() {
		t.Fatal("ladoverify.Service has no deps.SkillReports; update this test with the field")
	}
	if reports.IsNil() || reports.Elem().Kind() != reflect.Pointer || reports.Elem().Pointer() != reflect.ValueOf(work.skills).Pointer() {
		t.Fatal("the verification loop's SkillReports is not the skill service: evidence files' skills sections reach nobody")
	}

	// The API: the router serves the service, and daemon.go hands it over.
	api := httptest.NewServer(httpd.NewRouterWithControl(config.Config{}, log, nil, httpd.APIDeps{LadoSkills: work.skills}, httpd.ControlDeps{}))
	defer api.Close()
	resp, err := http.Get(api.URL + "/api/v1/lado/executions/" + string(worker) + "/skill-use")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"name":"design"`) || !strings.Contains(string(body), `"state":"read"`) {
		t.Fatalf("GET skill-use = %d %s", resp.StatusCode, body)
	}
	src, err := os.ReadFile("daemon.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(strings.Fields(string(src)), " "), "LadoSkills: lado.skills,") {
		t.Error("daemon.go lost \"LadoSkills: lado.skills\" in httpd.APIDeps: the skill routes answer 501")
	}
}
