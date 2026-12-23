package controllers_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoskill"
)

// fakeLadoSkillService answers from its fields and records the calls.
type fakeLadoSkillService struct {
	use     domain.LadoSkillUseView
	notes   domain.LadoSkillNotesView
	upkeep  domain.LadoSkillUpkeepResult
	err     error
	calls   []string
	session domain.SessionID
	project domain.ProjectID
	noteID  domain.LadoSkillNoteID
	repo    string
}

func (f *fakeLadoSkillService) SkillUse(_ context.Context, session domain.SessionID) (domain.LadoSkillUseView, error) {
	f.calls, f.session = append(f.calls, "use"), session
	return f.use, f.err
}

func (f *fakeLadoSkillService) SkillNotes(_ context.Context, project domain.ProjectID) (domain.LadoSkillNotesView, error) {
	f.calls, f.project = append(f.calls, "notes"), project
	return f.notes, f.err
}

func (f *fakeLadoSkillService) DismissSkillNote(_ context.Context, project domain.ProjectID, id domain.LadoSkillNoteID) error {
	f.calls, f.project, f.noteID = append(f.calls, "dismiss"), project, id
	return f.err
}

func (f *fakeLadoSkillService) CreateSkillUpkeep(_ context.Context, project domain.ProjectID, repo string) (domain.LadoSkillUpkeepResult, error) {
	f.calls, f.project, f.repo = append(f.calls, "upkeep"), project, repo
	return f.upkeep, f.err
}

func ladoSkillsServer(t *testing.T, service controllers.LadoSkillService) *httptest.Server {
	t.Helper()
	c := &controllers.LadoSkillsController{Service: service}
	r := chi.NewRouter()
	r.Route("/api/v1", c.Register)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

// ladoSkillsCall sends a request and returns the status and the raw body.
func ladoSkillsCall(t *testing.T, srv *httptest.Server, method, path string) (int, string) {
	t.Helper()
	return ladoSkillsSend(t, srv, method, path, "")
}

// ladoSkillsSend is ladoSkillsCall with a request body; an empty body sends
// none.
func ladoSkillsSend(t *testing.T, srv *httptest.Server, method, path, payload string) (int, string) {
	t.Helper()
	var reqBody io.Reader
	if payload != "" {
		reqBody = strings.NewReader(payload)
	}
	req, err := http.NewRequest(method, srv.URL+path, reqBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

func TestLadoSkillUseRoute(t *testing.T) {
	read := time.Date(2026, 12, 4, 9, 30, 0, 0, time.FixedZone("KST", 9*3600))
	scanned := time.Date(2026, 12, 4, 1, 0, 0, 0, time.UTC)
	service := &fakeLadoSkillService{use: domain.LadoSkillUseView{Sessions: []domain.LadoSkillUseSession{
		{
			SessionID: "w-1", Role: domain.LadoRolePart, PartID: "core", ScannedAt: scanned,
			Skills: []domain.LadoSkillUse{
				{Name: "verify", Path: "back/.claude/skills/verify/SKILL.md", Repo: "back", State: domain.LadoSkillRead, How: domain.LadoSkillHowSkillTool, ReadAt: read},
				{Name: "bug-triage", State: domain.LadoSkillNotRead},
			},
			Extra: []domain.LadoSkillUseExtra{{Name: "pr-description", Repo: ".", State: domain.LadoSkillUnconfirmed}},
		},
		{SessionID: "w-2", Role: domain.LadoRoleIntegration, Problem: "transcript not found"},
	}}}
	srv := ladoSkillsServer(t, service)
	status, body := ladoSkillsCall(t, srv, http.MethodGet, "/api/v1/lado/executions/w-1/skill-use")
	if status != http.StatusOK {
		t.Fatalf("status = %d, body %s", status, body)
	}
	if service.session != "w-1" {
		t.Fatalf("session = %q, want w-1", service.session)
	}
	want := `{"sessions":[` +
		`{"sessionId":"w-1","role":"part","partId":"core","scannedAt":"2026-12-04T01:00:00Z",` +
		`"skills":[{"name":"verify","repo":"back","path":"back/.claude/skills/verify/SKILL.md","state":"read","how":"skill_tool","readAt":"2026-12-04T00:30:00Z"},` +
		`{"name":"bug-triage","state":"not_read"}],` +
		`"extra":[{"name":"pr-description","repo":".","state":"unconfirmed"}]},` +
		`{"sessionId":"w-2","role":"integration","problem":"transcript not found","skills":[],"extra":[]}]}`
	if got := strings.TrimSpace(body); got != want {
		t.Fatalf("body =\n%s\nwant\n%s", got, want)
	}

	// No session is an empty list, not null.
	service.use = domain.LadoSkillUseView{}
	if _, body := ladoSkillsCall(t, srv, http.MethodGet, "/api/v1/lado/executions/w-3/skill-use"); strings.TrimSpace(body) != `{"sessions":[]}` {
		t.Fatalf("empty body = %s", body)
	}
}

func TestLadoSkillNotesRoute(t *testing.T) {
	created := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	service := &fakeLadoSkillService{notes: domain.LadoSkillNotesView{
		Open: []domain.LadoSkillOpenNote{
			{LadoSkillNote: domain.LadoSkillNote{
				ID: 7, ProjectID: "p", TaskID: "task-1", SessionID: "w-1", Kind: domain.LadoSkillNoteUpdate,
				Skill: "verify", Wrong: "port 3000", Right: "port 5173", State: domain.LadoSkillNoteOpen, CreatedAt: created,
			}, IssueRef: "github:o/r#12"},
			{LadoSkillNote: domain.LadoSkillNote{
				ID: 8, ProjectID: "p", TaskID: "task-2", SessionID: "w-2", Kind: domain.LadoSkillNoteCandidate,
				Skill: "release-flow", Wrong: "how a release is cut", State: domain.LadoSkillNoteOpen, CreatedAt: created,
			}},
		},
		Waiting:      3,
		UpkeepTaskID: "upkeep-1",
	}}
	srv := ladoSkillsServer(t, service)
	status, body := ladoSkillsCall(t, srv, http.MethodGet, "/api/v1/lado/projects/p/skill-notes")
	if status != http.StatusOK || service.project != "p" {
		t.Fatalf("status = %d project %q, body %s", status, service.project, body)
	}
	want := `{"open":[` +
		`{"id":7,"kind":"update","skill":"verify","wrong":"port 3000","right":"port 5173","taskId":"task-1","issueRef":"github:o/r#12","createdAt":"2026-12-05T09:00:00Z"},` +
		`{"id":8,"kind":"candidate","skill":"release-flow","wrong":"how a release is cut","taskId":"task-2","createdAt":"2026-12-05T09:00:00Z"}],` +
		`"waiting":3,"upkeepTaskId":"upkeep-1"}`
	if got := strings.TrimSpace(body); got != want {
		t.Fatalf("body =\n%s\nwant\n%s", got, want)
	}

	// A workspace project's notes carry their repository and the card counts
	// them per repository.
	service.notes = domain.LadoSkillNotesView{
		Open: []domain.LadoSkillOpenNote{{LadoSkillNote: domain.LadoSkillNote{
			ID: 9, ProjectID: "p", TaskID: "task-3", SessionID: "w-3", Kind: domain.LadoSkillNoteUpdate,
			Repo: "back", Skill: "verify", Wrong: "a", Right: "b", State: domain.LadoSkillNoteOpen, CreatedAt: created,
		}}},
		Repos: []domain.LadoSkillNoteRepo{
			{Repo: "back", Open: 1, Waiting: 0, UpkeepTaskID: "upkeep-3"},
			{Repo: ".", Open: 0, Waiting: 2, Blocked: domain.LadoSkillNoteRepoRoot},
		},
		Unread: []string{"front"},
	}
	_, body = ladoSkillsCall(t, srv, http.MethodGet, "/api/v1/lado/projects/p/skill-notes")
	want = `{"open":[` +
		`{"id":9,"kind":"update","repo":"back","skill":"verify","wrong":"a","right":"b","taskId":"task-3","createdAt":"2026-12-05T09:00:00Z"}],` +
		`"waiting":0,` +
		`"repos":[{"repo":"back","open":1,"waiting":0,"upkeepTaskId":"upkeep-3"},{"repo":".","open":0,"waiting":2,"blocked":"root"}],` +
		`"unread":["front"]}`
	if got := strings.TrimSpace(body); got != want {
		t.Fatalf("workspace body =\n%s\nwant\n%s", got, want)
	}

	service.notes = domain.LadoSkillNotesView{}
	if _, body := ladoSkillsCall(t, srv, http.MethodGet, "/api/v1/lado/projects/p/skill-notes"); strings.TrimSpace(body) != `{"open":[],"waiting":0}` {
		t.Fatalf("empty body = %s", body)
	}
}

func TestLadoSkillDismissRoute(t *testing.T) {
	service := &fakeLadoSkillService{}
	srv := ladoSkillsServer(t, service)
	status, body := ladoSkillsCall(t, srv, http.MethodPost, "/api/v1/lado/projects/p/skill-notes/7/dismiss")
	if status != http.StatusNoContent || body != "" {
		t.Fatalf("status = %d, body %q", status, body)
	}
	if service.project != "p" || service.noteID != 7 {
		t.Fatalf("dismissed %q/%d, want p/7", service.project, service.noteID)
	}
	// An id that is not a positive number is an unknown note; the service is
	// not asked.
	for _, id := range []string{"0", "-1", "x", "99999999999999999999"} {
		service.calls = nil
		status, body := ladoSkillsCall(t, srv, http.MethodPost, "/api/v1/lado/projects/p/skill-notes/"+id+"/dismiss")
		if status != http.StatusNotFound || ladoSkillCode(t, body) != "LADO_SKILL_NOTE_NOT_FOUND" || len(service.calls) != 0 {
			t.Errorf("id %s: status %d body %s calls %v", id, status, body, service.calls)
		}
	}
}

func TestLadoSkillUpkeepRoute(t *testing.T) {
	service := &fakeLadoSkillService{upkeep: domain.LadoSkillUpkeepResult{TaskID: "upkeep-2", Items: 4}}
	srv := ladoSkillsServer(t, service)
	status, body := ladoSkillsCall(t, srv, http.MethodPost, "/api/v1/lado/projects/p/skill-notes/upkeep")
	if status != http.StatusOK || service.project != "p" {
		t.Fatalf("status = %d project %q, body %s", status, service.project, body)
	}
	if got := strings.TrimSpace(body); got != `{"taskId":"upkeep-2","items":4}` {
		t.Fatalf("body = %s", got)
	}
	if service.repo != "" {
		t.Fatalf("repo without a body = %q, want none", service.repo)
	}

	// A workspace project names the repository whose notes to fix.
	status, body = ladoSkillsSend(t, srv, http.MethodPost, "/api/v1/lado/projects/p/skill-notes/upkeep", `{"repo":" back "}`)
	if status != http.StatusOK || service.repo != "back" {
		t.Fatalf("status = %d repo %q, body %s", status, service.repo, body)
	}
	status, _ = ladoSkillsSend(t, srv, http.MethodPost, "/api/v1/lado/projects/p/skill-notes/upkeep", `{}`)
	if status != http.StatusOK || service.repo != "" {
		t.Fatalf("empty object: status = %d repo %q", status, service.repo)
	}

	// A broken or unknown body is refused before the service is asked.
	for _, payload := range []string{`{"repo":`, `{"folder":"back"}`, `["back"]`} {
		service.calls = nil
		status, body := ladoSkillsSend(t, srv, http.MethodPost, "/api/v1/lado/projects/p/skill-notes/upkeep", payload)
		if status != http.StatusBadRequest || ladoSkillCode(t, body) != "INVALID_JSON" || len(service.calls) != 0 {
			t.Errorf("body %s: status %d body %s calls %v", payload, status, body, service.calls)
		}
	}
}

// A workspace project without a repository is told to choose one; a single
// repository project with one is refused as a folder outside the project.
func TestLadoSkillUpkeepRepoErrors(t *testing.T) {
	service := &fakeLadoSkillService{err: errors.Errorf("upkeep: %w", ladoskill.ErrRepoRequired)}
	srv := ladoSkillsServer(t, service)
	status, body := ladoSkillsCall(t, srv, http.MethodPost, "/api/v1/lado/projects/p/skill-notes/upkeep")
	if status != http.StatusBadRequest || ladoSkillCode(t, body) != "LADO_SKILL_REPO_REQUIRED" {
		t.Fatalf("status = %d, body %s", status, body)
	}
	service.err = apierr.Invalid("LADO_REPOSITORY_NOT_IN_PROJECT", "not a workspace project", nil)
	status, body = ladoSkillsSend(t, srv, http.MethodPost, "/api/v1/lado/projects/p/skill-notes/upkeep", `{"repo":"back"}`)
	if status != http.StatusBadRequest || ladoSkillCode(t, body) != "LADO_REPOSITORY_NOT_IN_PROJECT" {
		t.Fatalf("status = %d, body %s", status, body)
	}
}

func TestLadoSkillRouteErrors(t *testing.T) {
	routes := []struct{ method, path string }{
		{http.MethodGet, "/api/v1/lado/executions/w-1/skill-use"},
		{http.MethodGet, "/api/v1/lado/projects/p/skill-notes"},
		{http.MethodPost, "/api/v1/lado/projects/p/skill-notes/7/dismiss"},
		{http.MethodPost, "/api/v1/lado/projects/p/skill-notes/upkeep"},
	}
	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{errors.Errorf("upkeep: %w", domain.ErrLadoSkillUpkeepOpen), http.StatusConflict, "LADO_SKILL_UPKEEP_OPEN"},
		{domain.ErrLadoSkillNotesEmpty, http.StatusConflict, "LADO_SKILL_NOTES_EMPTY"},
		{errors.Errorf("dismiss: %w", domain.ErrLadoSkillNoteNotFound), http.StatusNotFound, "LADO_SKILL_NOTE_NOT_FOUND"},
		{errors.New("database is closed"), http.StatusInternalServerError, "LADO_SKILL_USE_FAILED"},
	} {
		srv := ladoSkillsServer(t, &fakeLadoSkillService{err: c.err})
		for _, route := range routes {
			status, body := ladoSkillsCall(t, srv, route.method, route.path)
			if status != c.status || ladoSkillCode(t, body) != c.code {
				t.Errorf("%s %s with %v: status %d body %s, want %d %s", route.method, route.path, c.err, status, body, c.status, c.code)
			}
			if strings.Contains(body, "database is closed") {
				t.Errorf("%s %s leaked the cause: %s", route.method, route.path, body)
			}
		}
	}
}

func TestLadoSkillRoutesWithoutService(t *testing.T) {
	srv := ladoSkillsServer(t, nil)
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/lado/executions/w-1/skill-use"},
		{http.MethodGet, "/api/v1/lado/projects/p/skill-notes"},
		{http.MethodPost, "/api/v1/lado/projects/p/skill-notes/7/dismiss"},
		{http.MethodPost, "/api/v1/lado/projects/p/skill-notes/upkeep"},
	} {
		if status, body := ladoSkillsCall(t, srv, route.method, route.path); status != http.StatusNotImplemented {
			t.Errorf("%s %s: status %d body %s, want 501", route.method, route.path, status, body)
		}
	}
}

// ladoSkillCode is the error code of an error body.
func ladoSkillCode(t *testing.T, body string) string {
	t.Helper()
	var envelope struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal([]byte(body), &envelope); err != nil {
		t.Fatalf("error body %q: %v", body, err)
	}
	return envelope.Code
}
