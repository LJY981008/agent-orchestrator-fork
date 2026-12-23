package daemon

// LADO fork (#237): the skill proposal service through the daemon's own
// wiring, from the signals to the plan request. The store is real SQLite; the
// task, skill, setup and knowledge services are the ones wireLadoWork and
// newLadoKnowledge build; only the model (the background call) and the
// tracker (an HTTP fake of GitHub's or GitLab's API) are fakes. Each provider
// runs once: a manual run proposes a fix of the skill design from three open
// notes of two tasks, no issue exists before the approval, the approval files
// one issue and requests one plan, and a second approval adds neither.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// skillProposalModel is the plan stage's agent: the draft call proposes a
// fix of the first group's skill citing every note the prompt shows, and the
// critique call keeps it.
type skillProposalModel struct {
	mu    sync.Mutex
	calls int
}

var skillProposalNoteKey = regexp.MustCompile(`"key":\s*"(note:[0-9]+)"`)

func (m *skillProposalModel) RunLadoBackgroundTask(_ context.Context, _ domain.AgentHarness, _ string, _ domain.ProjectID, _, prompt string) (string, error) {
	m.mu.Lock()
	m.calls++
	m.mu.Unlock()
	if strings.HasPrefix(prompt, "TASK: critique") {
		return `{"verdicts":[{"group":"g1","verdict":"keep","reason":"근거가 분명하다"}]}`, nil
	}
	var cites []string
	for _, match := range skillProposalNoteKey.FindAllStringSubmatch(prompt, -1) {
		cites = append(cites, match[1])
	}
	reply, err := json.Marshal(map[string]any{"proposals": []map[string]any{{
		"group": "g1", "verdict": "propose", "skill": "design",
		"title": "design 스킬의 화면 규칙을 고친다", "feature": "화면 규칙",
		"reason": "두 작업의 워커가 같은 잘못을 보고했다", "outline": []string{"버튼 크기 규칙을 지금 코드에 맞춘다"},
		"cites": cites,
	}}})
	return "```json\n" + string(reply) + "\n```", err
}

func (m *skillProposalModel) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

// skillProposalTracker is GitHub's or GitLab's issue API: it creates issue
// 101 and serves it back with no comments, and counts the creations.
type skillProposalTracker struct {
	gitlab  bool
	mu      sync.Mutex
	created int
	title   string
	body    string
}

func (f *skillProposalTracker) server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		issues := "/repos/acme/demo/issues"
		if f.gitlab {
			issues = "/projects/group/project/issues"
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == issues:
			var in map[string]string
			_ = json.NewDecoder(r.Body).Decode(&in)
			f.mu.Lock()
			f.created++
			f.title = in["title"]
			f.body = in["body"] + in["description"]
			f.mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			f.writeIssue(w)
		case r.Method == http.MethodGet && r.URL.Path == issues+"/101":
			f.writeIssue(w)
		case r.Method == http.MethodGet && (r.URL.Path == issues+"/101/comments" || r.URL.Path == issues+"/101/notes"):
			_, _ = w.Write([]byte(`[]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (f *skillProposalTracker) writeIssue(w http.ResponseWriter) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var raw map[string]any
	if f.gitlab {
		raw = map[string]any{"iid": 101, "title": f.title, "description": f.body, "state": "opened", "web_url": "https://gitlab.com/group/project/-/issues/101"}
	} else {
		raw = map[string]any{"number": 101, "title": f.title, "body": f.body, "state": "open", "html_url": "https://github.com/acme/demo/issues/101"}
	}
	_ = json.NewEncoder(w).Encode(raw)
}

func (f *skillProposalTracker) creations() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.created
}

// skillProposalSender takes the daemon's messages to sessions.
type skillProposalSender struct{}

func (skillProposalSender) Send(context.Context, domain.SessionID, string, *ports.SpawnAttachment) error {
	return nil
}

// seedLadoSkillProposalProject gives project mer, a LADO mode project at
// origin whose repository has the skill design and whose plan stage runs on
// Claude Code, two tasks, and three open update notes on design from one
// worker of each task.
func seedLadoSkillProposalProject(t *testing.T, store *sqlite.Store, origin string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	repo := t.TempDir()
	writeLadoFile(t, filepath.Join(repo, ".claude", "skills", "design", "SKILL.md"), "---\nname: design\ndescription: Screen rules\n---\n# design\n")
	ladoGit(t, repo, "init", "-q", "-b", "main")
	ladoGit(t, repo, "add", "--", ".claude/skills/design/SKILL.md")
	ladoGit(t, repo, "-c", "user.name=LADO", "-c", "user.email=lado@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "--no-verify", "-m", "skills")
	tracker, err := domain.LadoTrackerRepoFromOrigin(origin)
	if err != nil {
		t.Fatalf("origin: %v", err)
	}
	project := domain.ProjectRecord{ID: "mer", Path: repo, RepoOriginURL: origin, RegisteredAt: at}
	project.Config.Worker.Harness = domain.HarnessClaudeCode
	if err := store.UpsertProject(ctx, project); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if _, err := store.SetLadoMode(ctx, "mer", true, at); err != nil {
		t.Fatalf("turn LADO mode on: %v", err)
	}
	for i, wrongs := range [][]string{{"buttons are 32px", "the title is bold"}, {"buttons are 32px"}} {
		number := strconv.Itoa(i + 1)
		task := domain.LadoTaskID("lado-task-src-" + number)
		if _, err := store.CreateLadoTask(ctx, domain.LadoTask{
			ID: task, ProjectID: "mer", Repo: tracker, IssueRef: domain.LadoIssueRef(domain.TrackerID{Provider: tracker.Provider, Native: tracker.Native + "#" + number, Host: tracker.Host}),
			CreatedAt: at, UpdatedAt: at,
			Issue: domain.LadoObservedIssue{Title: "Screen work " + number, State: domain.IssueOpen, SnapshotSHA256: strings.Repeat(number, 64), ObservedAt: at},
		}); err != nil {
			t.Fatalf("CreateLadoTask: %v", err)
		}
		worker, err := store.CreateSession(ctx, domain.SessionRecord{ProjectID: "mer", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, CreatedAt: at, UpdatedAt: at})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		var notes []domain.LadoSkillNote
		for _, wrong := range wrongs {
			notes = append(notes, domain.LadoSkillNote{ProjectID: "mer", TaskID: task, SessionID: worker.ID, Kind: domain.LadoSkillNoteUpdate, Skill: "design", Wrong: wrong, Right: "the code says otherwise"})
		}
		if err := store.ReplaceLadoSkillNotes(ctx, worker.ID, notes); err != nil {
			t.Fatalf("ReplaceLadoSkillNotes: %v", err)
		}
		stored, err := store.LadoSkillNotesOfSession(ctx, worker.ID)
		if err != nil {
			t.Fatal(err)
		}
		var ids []domain.LadoSkillNoteID
		for _, n := range stored {
			ids = append(ids, n.ID)
		}
		if moved, err := store.MoveLadoSkillNotes(ctx, ids, domain.LadoSkillNoteWaiting, domain.LadoSkillNoteOpen, ""); err != nil || moved != len(wrongs) {
			t.Fatalf("open the notes: %d, %v", moved, err)
		}
	}
}

// skillProposalPost posts body to the API and returns the status and body.
func skillProposalPost(t *testing.T, api *httptest.Server, path, body string) (int, string) {
	t.Helper()
	resp, err := http.Post(api.URL+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out)
}

func TestLadoSkillProposalWiring(t *testing.T) {
	for _, tc := range []struct {
		name   string
		origin string
		gitlab bool
	}{
		{name: "github", origin: "https://github.com/acme/demo.git"},
		{name: "gitlab", origin: "https://gitlab.com/group/project.git", gitlab: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			useLadoStoredTokens(t, nil)
			clearProviderTokenEnv(t)
			t.Setenv("AO_GITHUB_TOKEN", "tok-github")
			t.Setenv("AO_GITLAB_TOKEN", "tok-gitlab")
			t.Setenv("GLAB_CONFIG_DIR", t.TempDir())
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			store := sqlitetest.MustOpen(t)
			cfg := config.Config{DataDir: t.TempDir(), StateDir: t.TempDir()}
			at := time.Now().UTC().Truncate(time.Second)
			seedLadoSkillProposalProject(t, store, tc.origin, at)
			log := slog.New(slog.DiscardHandler)

			tracker := &skillProposalTracker{gitlab: tc.gitlab}
			work := wireLadoWork(ctx, cfg, store, &recordingProjectCloner{}, ladoWorkDeps{sessions: &ladoWorkerSessions{}, sender: skillProposalSender{}}, log)
			if tc.gitlab {
				work.clients.gitlabBaseURL = tracker.server(t).URL
			} else {
				work.clients.githubBaseURL = tracker.server(t).URL
			}
			model := &skillProposalModel{}
			svc := wireLadoSkillProposals(store, ladoSkillProposalDeps{
				sessions: model, tasks: work.tasks, setup: work.setup, knowledge: newLadoKnowledge(cfg, store, "", log),
				notes: work.skills, blobs: work.blobs,
			}, log)
			svc.Start(ctx)
			defer svc.Wait()
			defer cancel()
			api := httptest.NewServer(httpd.NewRouterWithControl(config.Config{}, log, nil, httpd.APIDeps{LadoSkillProposals: svc}, httpd.ControlDeps{}))
			defer api.Close()

			// The run, asked for by hand through the API: the scheduled runs
			// stay off.
			if status, body := skillProposalPost(t, api, "/api/v1/lado/projects/mer/skill-proposals/runs", ""); status != http.StatusAccepted && status != http.StatusOK {
				t.Fatalf("POST runs = %d %s", status, body)
			}
			deadline := time.Now().Add(10 * time.Second)
			for {
				runs, err := store.ListLadoSkillProposalRuns(ctx, "mer", 1)
				if err != nil {
					t.Fatalf("ListLadoSkillProposalRuns: %v", err)
				}
				if len(runs) == 1 && runs[0].State != domain.LadoSkillProposalRunRunning {
					if runs[0].State != domain.LadoSkillProposalRunDone || runs[0].Proposed != 1 || runs[0].Calls != 2 {
						t.Fatalf("run = %+v, want done with one proposal after two calls", runs[0])
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("the run did not end within 10s: %+v", runs)
				}
				time.Sleep(10 * time.Millisecond)
			}
			proposals, err := store.ListLadoSkillProposals(ctx, "mer")
			if err != nil || len(proposals) != 1 {
				t.Fatalf("proposals = %+v, %v; want one", proposals, err)
			}
			p := proposals[0]
			if p.State != domain.LadoSkillProposalPending || p.Kind != domain.LadoSkillProposalUpdate || p.Skill != "design" || len(p.Evidence) != 3 {
				t.Fatalf("proposal = %+v, want a pending update of design citing the three notes", p)
			}
			// Before the approval: no issue, no task, no plan request.
			if n := tracker.creations(); n != 0 {
				t.Fatalf("the tracker created %d issues before the approval", n)
			}

			path := "/api/v1/lado/projects/mer/skill-proposals/" + string(p.ID) + "/approve"
			if status, body := skillProposalPost(t, api, path, ""); status != http.StatusOK {
				t.Fatalf("approve = %d %s", status, body)
			}
			approved, ok, err := store.LadoSkillProposal(ctx, p.ID)
			if err != nil || !ok {
				t.Fatalf("read the proposal: %v, %v", ok, err)
			}
			if approved.State != domain.LadoSkillProposalApproved || approved.FilingState != domain.LadoSkillProposalFiled || approved.TaskID == "" ||
				!strings.HasSuffix(approved.IssueRef, "#101") || approved.PlanRequestedAt.IsZero() || approved.PlanAttempts != 1 || approved.PlanError != "" {
				t.Fatalf("approved proposal = %+v, want filed on issue 101 with its plan requested once", approved)
			}
			if n := tracker.creations(); n != 1 {
				t.Fatalf("the tracker created %d issues on the approval, want 1", n)
			}
			requests, err := store.ListLadoPlanRequests(ctx, approved.TaskID)
			if err != nil || len(requests) != 1 {
				t.Fatalf("plan requests of %s = %+v, %v; want one", approved.TaskID, requests, err)
			}
			// The notes went to the task of the issue.
			notes, err := store.LadoSkillNotes(ctx, "mer")
			if err != nil {
				t.Fatal(err)
			}
			for _, n := range notes {
				if n.State != domain.LadoSkillNoteAssigned || n.AssignedTaskID != approved.TaskID {
					t.Fatalf("note %+v, want assigned to %s", n, approved.TaskID)
				}
			}

			// A second approval adds neither an issue nor a plan request.
			if status, body := skillProposalPost(t, api, path, ""); status != http.StatusConflict {
				t.Fatalf("second approve = %d %s, want 409", status, body)
			}
			if n := tracker.creations(); n != 1 {
				t.Fatalf("the tracker created %d issues after a second approval, want 1", n)
			}
			if requests, err := store.ListLadoPlanRequests(ctx, approved.TaskID); err != nil || len(requests) != 1 {
				t.Fatalf("plan requests after a second approval = %+v, %v; want one", requests, err)
			}
			if n := model.count(); n != 2 {
				t.Fatalf("the model was called %d times, want 2", n)
			}
		})
	}
}

// daemon.go builds the service, starts and waits for it, and hands it to
// the API.
func TestLadoSkillProposalDaemonWiring(t *testing.T) {
	src, err := os.ReadFile("daemon.go")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(strings.Fields(string(src)), " ")
	for _, want := range []string{
		"ladoSkillProposals := wireLadoSkillProposals(store,",
		"ladoSkillProposals.Start(ctx)",
		"ladoSkillProposals.Wait()",
		"LadoSkillProposals: ladoSkillProposals,",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("daemon.go lost %q: the skill proposals do not run or their routes answer 501", want)
		}
	}
}
