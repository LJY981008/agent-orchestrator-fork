package daemon

// LADO fork (#239): a workspace project's skill notes and skills through the
// daemon's own wiring. The store is real SQLite and the services are the ones
// wireLadoWork builds; only the tracker is an HTTP fake of GitHub's API. A
// worker's report is stored by repository, the watch's settle opens the
// notes of the repository whose PR merged, the upkeep request makes one task
// in that child's own repository (one the workspace does not register is
// refused), a part reviewer's standing instructions list only the
// repositories its stored review range reads, and a single worker of a plan
// without repos whose paths lie in no child lists only its issue's
// repository (#242). A
// single-repository project in the same store keeps its upkeep without a
// repository.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/procmem"
	reviewcore "github.com/aoagents/agent-orchestrator/backend/internal/review"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/ladoblob"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// ladoSkillWorkspacePlan is an approved plan of workspace ws that changes
// both child repositories.
const ladoSkillWorkspacePlan = `---
task: lado-task-ws
issue: github:acme/back#7
base_ref: main
steps:
  - "Change the API (스킬: back/verify)"
  - "Change the screen (스킬: design)"
acceptance_criteria:
  - The screen shows the API's data
affected_paths:
  - back/**
  - front/**
repos:
  - back
  - front
test_commands: []
risk: low
permission_ceiling: auto
review:
  required: false
plan_source: issue
---

Plan.
`

// ladoSkillDocsPlan is an approved plan of workspace ws whose paths lie in no
// child repository and that has no repos list, so it runs in the repository
// that holds its issue, back (#242).
const ladoSkillDocsPlan = `---
task: lado-task-ws-docs
issue: github:acme/back#8
base_ref: main
steps:
  - "Write the docs"
acceptance_criteria:
  - The docs say how the API works
affected_paths:
  - docs/**
test_commands: []
risk: low
permission_ceiling: auto
review:
  required: false
plan_source: issue
---

Plan.
`

// skillIssueTracker is GitHub's issue API for any repository: it creates
// issue 101 there, serves it back with no comments, and keeps the paths it
// created issues at.
type skillIssueTracker struct {
	mu      sync.Mutex
	created []string
}

func (f *skillIssueTracker) server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) < 4 || parts[0] != "repos" || parts[3] != "issues" {
			http.NotFound(w, r)
			return
		}
		repo := parts[1] + "/" + parts[2]
		switch {
		case r.Method == http.MethodPost && len(parts) == 4:
			f.mu.Lock()
			f.created = append(f.created, r.URL.Path)
			f.mu.Unlock()
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodGet && len(parts) == 5 && parts[4] == "101":
		case r.Method == http.MethodGet && len(parts) == 6 && parts[4] == "101" && parts[5] == "comments":
			_, _ = w.Write([]byte(`[]`))
			return
		default:
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"number": 101, "title": "Skill upkeep", "body": "", "state": "open", "html_url": "https://github.com/" + repo + "/issues/101",
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (f *skillIssueTracker) creations() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.created)
}

// ladoSkillChild makes the git repository root/name with origin and the
// skills at paths.
func ladoSkillChild(t *testing.T, root, name, origin string, paths ...string) {
	t.Helper()
	repo := filepath.Join(root, name)
	for _, p := range paths {
		skill := filepath.Base(filepath.Dir(p))
		writeLadoFile(t, filepath.Join(repo, filepath.FromSlash(p)), "---\nname: "+skill+"\ndescription: Rules of "+name+"\n---\n# "+skill+"\n")
	}
	ladoGit(t, repo, "init", "-q", "-b", "main")
	ladoGit(t, repo, "remote", "add", "origin", origin)
	ladoGit(t, repo, append([]string{"add", "--"}, paths...)...)
	ladoGit(t, repo, "-c", "user.name=LADO", "-c", "user.email=lado@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "--no-verify", "-m", "skills")
}

// seedLadoSkillWorkspace gives workspace ws, a plain root folder with the
// child repositories back (skills verify and api-rules) and front (skills
// verify and design), whose ladoSkillWorkspacePlan is pinned and approved,
// with one worker of the approval. It returns the claimed queue entry and
// the worker.
func seedLadoSkillWorkspace(t *testing.T, dir string, store *sqlite.Store, cfg config.Config, at time.Time) (domain.LadoQueueEntry, domain.SessionID) {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	ladoSkillChild(t, root, "back", "https://github.com/acme/back.git", ".claude/skills/verify/SKILL.md", ".claude/skills/api-rules/SKILL.md")
	ladoSkillChild(t, root, "front", "https://github.com/acme/front.git", ".claude/skills/verify/SKILL.md", ".claude/skills/design/SKILL.md")
	if err := store.UpsertWorkspaceProject(ctx, domain.ProjectRecord{ID: "ws", Path: root, Kind: domain.ProjectKindWorkspace, RegisteredAt: at}, []domain.WorkspaceRepoRecord{
		{ProjectID: "ws", Name: "back", RelativePath: "back", RepoOriginURL: "https://github.com/acme/back.git", DefaultBranch: "main"},
		{ProjectID: "ws", Name: "front", RelativePath: "front", RepoOriginURL: "https://github.com/acme/front.git", DefaultBranch: "main"},
	}); err != nil {
		t.Fatalf("seed the workspace: %v", err)
	}
	if _, err := store.SetLadoMode(ctx, "ws", true, at); err != nil {
		t.Fatalf("turn LADO mode on: %v", err)
	}
	tracker, err := domain.LadoTrackerRepoFromOrigin("https://github.com/acme/back.git")
	if err != nil {
		t.Fatalf("origin: %v", err)
	}
	blobs := ladoblob.New(cfg.StateDir)
	t.Cleanup(func() { _ = blobs.Close() })
	plan, err := blobs.Put([]byte(ladoSkillWorkspacePlan))
	if err != nil {
		t.Fatalf("pin the plan: %v", err)
	}
	issue := strings.Repeat("7", 64)
	if _, err := store.CreateLadoTask(ctx, domain.LadoTask{
		ID: "lado-task-ws", ProjectID: "ws", Repo: tracker, IssueRef: domain.LadoIssueRef(domain.TrackerID{Provider: tracker.Provider, Native: tracker.Native + "#7"}),
		CreatedAt: at, UpdatedAt: at,
		Issue: domain.LadoObservedIssue{Title: "Show the API's data", State: domain.IssueOpen, SnapshotSHA256: issue, ObservedAt: at},
	}); err != nil {
		t.Fatalf("CreateLadoTask: %v", err)
	}
	if _, err := store.CreateLadoPlanRequest(ctx, domain.LadoPlanRequest{ID: "req-ws", TaskID: "lado-task-ws", SessionID: "ws-orchestrator-1", IssueSnapshotSHA256: issue, RequestedAt: at}); err != nil {
		t.Fatalf("CreateLadoPlanRequest: %v", err)
	}
	rev, _, err := store.PinLadoPlanRevision(ctx, domain.LadoPlanRevision{
		ID: "lado-plan-ws", TaskID: "lado-task-ws", RequestID: "req-ws", SessionID: "ws-orchestrator-1", Path: domain.LadoPlanPath("lado-task-ws"),
		ArtifactVersion: 1, Source: "agent", SHA256: plan, BaseRef: "main", IssueSnapshotSHA256: issue, CreatedAt: at,
	})
	if err != nil {
		t.Fatalf("PinLadoPlanRevision: %v", err)
	}
	snapshot := domain.LadoPolicySnapshot{ID: "lado-snapshot-ws", SHA256: strings.Repeat("4", 64), Content: json.RawMessage(`{"permissionCeiling":"auto","validators":[]}`)}
	proof := domain.LadoPresenceProof{Nonce: "BBBBBBBBBBBBBBBBBBBBBB", Action: domain.LadoPresencePlanApprove, SubjectID: string(rev.ID), ExpiresAt: at.Add(time.Minute), UsedAt: at}
	event := domain.LadoAuditEvent{At: at, Actor: "human", Action: "plan.approved", SubjectKind: "plan_revision", SubjectID: string(rev.ID), Payload: []byte("{}")}
	if _, _, err := store.ApproveLadoPlan(ctx, domain.LadoPlanApproval{ID: "approval-ws", RevisionID: rev.ID, TaskID: rev.TaskID, SHA256: plan, ApprovedAt: at},
		proof, event, &snapshot, &domain.LadoQueueEntry{ID: "lado-queue-ws"}); err != nil {
		t.Fatalf("ApproveLadoPlan: %v", err)
	}
	claimed, err := store.ClaimLadoQueueEntries(ctx, at, at.Add(time.Hour), 1, nil, func() string { return "lease-ws" })
	if err != nil || len(claimed) != 1 || claimed[0].ID != "lado-queue-ws" {
		t.Fatalf("claim = %+v, %v; want lado-queue-ws", claimed, err)
	}
	worker, err := store.CreateSession(ctx, domain.SessionRecord{ProjectID: "ws", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, CreatedAt: at, UpdatedAt: at})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	// The execution goes in through a connection without foreign keys, as
	// seedLadoSkillRun seeds it.
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	if _, err := raw.Exec(`INSERT INTO lado_executions (session_id, task_id, queue_entry_id, plan_revision_id, plan_approval_id, policy_snapshot_id, attempt,
			started_at, base_branch, base_remote, role, part_id)
		VALUES (?, 'lado-task-ws', 'lado-queue-ws', ?, 'approval-ws', 'lado-snapshot-ws', 1, ?, 'main', 'origin', '', '')`, string(worker.ID), string(rev.ID), at); err != nil {
		t.Fatalf("seed the execution: %v", err)
	}
	return claimed[0], worker.ID
}

// seedLadoSkillDocsRun gives workspace ws a second task, of back's issue 8,
// whose pinned ladoSkillDocsPlan has a single worker, and returns the
// worker. Only the rows its standing instructions read are seeded: the
// execution names the revision, so no approval or queue entry is needed.
func seedLadoSkillDocsRun(t *testing.T, dir string, store *sqlite.Store, cfg config.Config, at time.Time) domain.SessionID {
	t.Helper()
	ctx := context.Background()
	tracker, err := domain.LadoTrackerRepoFromOrigin("https://github.com/acme/back.git")
	if err != nil {
		t.Fatalf("origin: %v", err)
	}
	blobs := ladoblob.New(cfg.StateDir)
	t.Cleanup(func() { _ = blobs.Close() })
	plan, err := blobs.Put([]byte(ladoSkillDocsPlan))
	if err != nil {
		t.Fatalf("pin the plan: %v", err)
	}
	issue := strings.Repeat("8", 64)
	if _, err := store.CreateLadoTask(ctx, domain.LadoTask{
		ID: "lado-task-ws-docs", ProjectID: "ws", Repo: tracker, IssueRef: domain.LadoIssueRef(domain.TrackerID{Provider: tracker.Provider, Native: tracker.Native + "#8"}),
		CreatedAt: at, UpdatedAt: at,
		Issue: domain.LadoObservedIssue{Title: "Document the API", State: domain.IssueOpen, SnapshotSHA256: issue, ObservedAt: at},
	}); err != nil {
		t.Fatalf("CreateLadoTask: %v", err)
	}
	if _, err := store.CreateLadoPlanRequest(ctx, domain.LadoPlanRequest{ID: "req-ws-docs", TaskID: "lado-task-ws-docs", SessionID: "ws-orchestrator-1", IssueSnapshotSHA256: issue, RequestedAt: at}); err != nil {
		t.Fatalf("CreateLadoPlanRequest: %v", err)
	}
	rev, _, err := store.PinLadoPlanRevision(ctx, domain.LadoPlanRevision{
		ID: "lado-plan-ws-docs", TaskID: "lado-task-ws-docs", RequestID: "req-ws-docs", SessionID: "ws-orchestrator-1", Path: domain.LadoPlanPath("lado-task-ws-docs"),
		ArtifactVersion: 1, Source: "agent", SHA256: plan, BaseRef: "main", IssueSnapshotSHA256: issue, CreatedAt: at,
	})
	if err != nil {
		t.Fatalf("PinLadoPlanRevision: %v", err)
	}
	worker, err := store.CreateSession(ctx, domain.SessionRecord{
		ProjectID: "ws", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode,
		ClientRequestID: "lado:lado-queue-ws-docs/1", ClientRequestHash: strings.Repeat("e", 64), CreatedAt: at, UpdatedAt: at,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	if _, err := raw.Exec(`INSERT INTO lado_executions (session_id, task_id, queue_entry_id, plan_revision_id, plan_approval_id, policy_snapshot_id, attempt,
			started_at, base_branch, base_remote, role, part_id)
		VALUES (?, 'lado-task-ws-docs', 'lado-queue-ws-docs', ?, 'approval-ws-docs', 'lado-snapshot-ws', 1, ?, 'main', 'origin', '', '')`, string(worker.ID), string(rev.ID), at); err != nil {
		t.Fatalf("seed the execution: %v", err)
	}
	return worker.ID
}

// skillNoteRepos is "repo:open/waiting[blocked]" for each repository of the card.
func skillNoteRepos(view domain.LadoSkillNotesView) []string {
	var out []string
	for _, r := range view.Repos {
		line := fmt.Sprintf("%s:%d/%d", r.Repo, r.Open, r.Waiting)
		if r.Blocked != "" {
			line += "[" + r.Blocked + "]"
		}
		out = append(out, line)
	}
	return out
}

func TestLadoSkillWorkspaceWiring(t *testing.T) {
	ctx := context.Background()
	useLadoStoredTokens(t, nil)
	clearProviderTokenEnv(t)
	t.Setenv("AO_GITHUB_TOKEN", "tok-github")
	t.Setenv("GLAB_CONFIG_DIR", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	store := sqlitetest.MustOpenAt(t, dir)
	cfg := config.Config{DataDir: t.TempDir(), StateDir: t.TempDir()}
	at := time.Now().UTC().Truncate(time.Second)
	entry, worker := seedLadoSkillWorkspace(t, dir, store, cfg, at)
	seedLadoSkillProposalProject(t, store, "https://github.com/acme/demo.git", at)
	log := slog.New(slog.DiscardHandler)

	home := t.TempDir()
	sink := &ladoSetupSink{}
	work := wireLadoWork(ctx, cfg, store, &recordingProjectCloner{}, ladoWorkDeps{
		setup: ladoSetupDeps{
			folders:   ladoToolFolders{claudeDir: filepath.Join(home, ".claude"), claudeJSON: filepath.Join(home, ".claude.json"), codexHome: filepath.Join(home, ".codex")},
			sessions:  sink,
			processes: func(context.Context) ([]procmem.Process, error) { return nil, nil },
			reviewers: func(reviewcore.LadoSystemSection) {},
		},
		sessions: &ladoWorkerSessions{}, sender: skillProposalSender{},
	}, log)
	tracker := &skillIssueTracker{}
	work.clients.githubBaseURL = tracker.server(t).URL
	api := httptest.NewServer(httpd.NewRouterWithControl(config.Config{}, log, nil, httpd.APIDeps{LadoSkills: work.skills}, httpd.ControlDeps{}))
	defer api.Close()

	// The report: each entry is stored under its repository, the one it
	// wrote or the prefix of its name.
	if err := work.skills.RecordSkillReport(ctx, worker, domain.LadoSkillReport{
		Updates:    []domain.LadoSkillUpdate{{Repo: "back", Skill: "verify", Wrong: "the port is 8080", Right: "it is 3000"}},
		Candidates: []domain.LadoSkillCandidate{{Name: "front/forms", Covers: "the form rules"}},
	}); err != nil {
		t.Fatalf("RecordSkillReport: %v", err)
	}
	stored, err := store.LadoSkillNotesOfSession(ctx, worker)
	if err != nil {
		t.Fatal(err)
	}
	var placed []string
	for _, n := range stored {
		placed = append(placed, n.Repo+"/"+n.Skill+"="+string(n.State))
	}
	slices.Sort(placed)
	if want := []string{"back/verify=waiting", "front/forms=waiting"}; !slices.Equal(placed, want) {
		t.Fatalf("stored notes = %q, want %q: the report was not stored by repository", placed, want)
	}

	// The settle: back's PR merged, front's is open, so only back's note
	// opens, on the watch's own pass.
	for i, pr := range []struct {
		repo   string
		merged bool
	}{{"back", true}, {"front", false}} {
		url := "https://github.com/acme/" + pr.repo + "/pull/" + strconv.Itoa(i+1)
		if err := store.WriteSCMObservation(ctx, domain.PullRequest{
			URL: url, SessionID: worker, Number: i + 1, HeadSHA: strings.Repeat([]string{"c", "d"}[i], 40), TargetBranch: "main", Title: "Show the data", UpdatedAt: at,
			Provider: "github", Host: "github.com", Repo: "acme/" + pr.repo, Merged: pr.merged,
		}, nil, nil, nil, nil, ports.ReviewWritePreserve); err != nil {
			t.Fatalf("write the PR: %v", err)
		}
		if ok, err := store.TrackLadoExecutionPR(ctx, worker, url, pr.repo, i, at); err != nil || !ok {
			t.Fatalf("TrackLadoExecutionPR(%s) = %v, %v", pr.repo, ok, err)
		}
	}
	runLadoWatchPass(ctx, work.watch, log)
	notes, err := work.skills.SkillNotes(ctx, "ws")
	if err != nil {
		t.Fatalf("SkillNotes: %v", err)
	}
	if got, want := skillNoteRepos(notes), []string{"back:1/0", "front:0/1"}; !slices.Equal(got, want) {
		t.Fatalf("the card's repositories = %q, want %q: the settle did not follow each repository's PR", got, want)
	}

	// The upkeep: a workspace names its repository, one without open notes
	// has none to take, and back's goes to back's own repository.
	upkeep := "/api/v1/lado/projects/ws/skill-notes/upkeep"
	if status, body := skillProposalPost(t, api, upkeep, `{}`); status != http.StatusBadRequest || !strings.Contains(body, "LADO_SKILL_REPO_REQUIRED") {
		t.Fatalf("upkeep without a repository = %d %s, want 400 LADO_SKILL_REPO_REQUIRED", status, body)
	}
	if status, body := skillProposalPost(t, api, upkeep, `{"repo":"front"}`); status != http.StatusConflict || !strings.Contains(body, "LADO_SKILL_NOTES_EMPTY") {
		t.Fatalf("upkeep of front = %d %s, want 409 LADO_SKILL_NOTES_EMPTY", status, body)
	}
	if status, body := skillProposalPost(t, api, upkeep, `{"repo":"nope"}`); status != http.StatusBadRequest || !strings.Contains(body, "LADO_REPOSITORY_NOT_IN_PROJECT") {
		t.Fatalf("upkeep of a folder the workspace does not register = %d %s, want 400 LADO_REPOSITORY_NOT_IN_PROJECT", status, body)
	}
	if n := len(tracker.creations()); n != 0 {
		t.Fatalf("the tracker created %d issues before back's upkeep", n)
	}
	status, body := skillProposalPost(t, api, upkeep, `{"repo":"back"}`)
	if status != http.StatusOK {
		t.Fatalf("upkeep of back = %d %s", status, body)
	}
	var result struct {
		TaskID string `json:"taskId"`
	}
	if err := json.Unmarshal([]byte(body), &result); err != nil || result.TaskID == "" {
		t.Fatalf("upkeep of back = %s, %v; want a task id", body, err)
	}
	if got := tracker.creations(); !slices.Equal(got, []string{"/repos/acme/back/issues"}) {
		t.Fatalf("issues created at %q, want only back's repository", got)
	}
	upkeepTask, ok, err := store.LadoTask(ctx, domain.LadoTaskID(result.TaskID))
	if err != nil || !ok || upkeepTask.ProjectID != "ws" || upkeepTask.Repo.Native != "acme/back" {
		t.Fatalf("upkeep task = %+v, %v, %v; want one of ws in acme/back", upkeepTask, ok, err)
	}
	after, err := store.LadoSkillNotes(ctx, "ws")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range after {
		switch n.Repo {
		case "back":
			if n.State != domain.LadoSkillNoteAssigned || n.AssignedTaskID != upkeepTask.ID {
				t.Errorf("back's note = %+v, want assigned to %s", n, upkeepTask.ID)
			}
		case "front":
			if n.State != domain.LadoSkillNoteWaiting {
				t.Errorf("front's note = %+v, want still waiting", n)
			}
		}
	}

	// The single-repository project takes no repository, and its upkeep
	// still goes to its own one.
	single := "/api/v1/lado/projects/mer/skill-notes/upkeep"
	if status, body := skillProposalPost(t, api, single, `{"repo":"back"}`); status != http.StatusBadRequest || !strings.Contains(body, "LADO_REPOSITORY_NOT_IN_PROJECT") {
		t.Fatalf("single project's upkeep with a repository = %d %s, want 400 LADO_REPOSITORY_NOT_IN_PROJECT", status, body)
	}
	if status, body := skillProposalPost(t, api, single, `{}`); status != http.StatusOK {
		t.Fatalf("single project's upkeep = %d %s", status, body)
	}
	if got := tracker.creations(); !slices.Equal(got, []string{"/repos/acme/back/issues", "/repos/acme/demo/issues"}) {
		t.Fatalf("issues created at %q, want back's then demo's", got)
	}
	singleNotes, err := work.skills.SkillNotes(ctx, "mer")
	if err != nil || len(singleNotes.Repos) != 0 || singleNotes.UpkeepTaskID == "" {
		t.Fatalf("single project's card = %+v, %v; want no repositories and its upkeep task", singleNotes, err)
	}

	// The part reviewer: its stored review read only back, so its standing
	// instructions list back's skills and the root folder, not front's.
	sha := strings.Repeat("a", 40)
	if err := store.StartLadoPartRun(ctx, entry.LeaseToken, domain.LadoPartRun{
		QueueEntryID: entry.ID, TaskID: "lado-task-ws", ProjectID: "ws", PlanRevisionID: "lado-plan-ws", RepoDir: "/repo",
		Branch: "lado/task-ws/integration", BaseSHA: sha, HeadSHA: sha, StartedAt: at,
	}, []domain.LadoTaskPart{
		{PartID: "api", Title: "API", Phase: 1, Steps: []int{1}, AffectedPaths: []string{"back/**"}},
		{PartID: "ui", Title: "UI", Phase: 1, Steps: []int{2}, AffectedPaths: []string{"front/**"}},
	}, domain.LadoAuditEvent{At: at, Actor: "lado", Action: "parts.started", SubjectKind: "queue_entry", SubjectID: string(entry.ID)}); err != nil {
		t.Fatalf("StartLadoPartRun: %v", err)
	}
	review := domain.LadoPartReviewID("lado-part-review-ws")
	reviewer, err := store.CreateSession(ctx, domain.SessionRecord{
		ProjectID: "ws", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode,
		ClientRequestID: domain.LadoPartReviewerClientRequestID(review), ClientRequestHash: strings.Repeat("f", 64),
		CreatedAt: at, UpdatedAt: at,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if err := store.CreateLadoPartReview(ctx, domain.LadoPartReview{
		ID: review, QueueEntryID: entry.ID, TaskID: "lado-task-ws", PartID: "api", Round: 1, Attempt: 1,
		State: domain.LadoPartReviewRunning, ReviewerSessionID: reviewer.ID, PartDoneAt: at, StartedAt: at,
		Ranges: []domain.LadoPartReviewRange{
			{Repo: "back", BaseSHA: sha, HeadSHA: strings.Repeat("b", 40)},
			{Repo: "front", BaseSHA: sha, HeadSHA: sha},
		},
	}, nil); err != nil {
		t.Fatalf("CreateLadoPartReview: %v", err)
	}
	if sink.prompt == nil {
		t.Fatal("the setup did not install its standing instructions")
	}
	section, err := sink.prompt(ctx, domain.KindWorker, "ws", reviewer.ID, domain.HarnessClaudeCode)
	if err != nil {
		t.Fatalf("standing instructions for the part reviewer: %v", err)
	}
	for _, want := range []string{"Repository `back`", "back/.claude/skills/verify/SKILL.md", "back/.claude/skills/api-rules/SKILL.md"} {
		if !strings.Contains(section.Text, want) {
			t.Errorf("part reviewer's instructions lack %q:\n%s", want, section.Text)
		}
	}
	for _, unwanted := range []string{"Repository `front`", "front/.claude/skills/"} {
		if strings.Contains(section.Text, unwanted) {
			t.Errorf("part reviewer's instructions hold %q of the repository its review does not read:\n%s", unwanted, section.Text)
		}
	}

	// A single worker of a plan without repos whose paths lie in no child
	// runs in the issue's repository, back (#242): its standing instructions
	// list back's skills and the root folder, not front's. Without the
	// store's task and children wired in, they would list both.
	docs := seedLadoSkillDocsRun(t, dir, store, cfg, at)
	section, err = sink.prompt(ctx, domain.KindWorker, "ws", docs, domain.HarnessClaudeCode)
	if err != nil {
		t.Fatalf("standing instructions for the docs worker: %v", err)
	}
	for _, want := range []string{"Repository `back`", "back/.claude/skills/verify/SKILL.md", "back/.claude/skills/api-rules/SKILL.md"} {
		if !strings.Contains(section.Text, want) {
			t.Errorf("docs worker's instructions lack %q:\n%s", want, section.Text)
		}
	}
	for _, unwanted := range []string{"Repository `front`", "front/.claude/skills/"} {
		if strings.Contains(section.Text, unwanted) {
			t.Errorf("docs worker's instructions hold %q of a repository its plan does not run in:\n%s", unwanted, section.Text)
		}
	}
}
