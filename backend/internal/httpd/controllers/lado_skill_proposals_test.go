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
)

// fakeLadoSkillProposalService answers from its fields and records the calls.
// It is the smallest fake of the contract's controller interface.
type fakeLadoSkillProposalService struct {
	view     domain.LadoSkillProposalsView
	run      domain.LadoSkillProposalRun
	proposal domain.LadoSkillProposal
	err      error

	calls    []string
	project  domain.ProjectID
	id       domain.LadoSkillProposalID
	retry    bool
	reason   string
	settings domain.LadoSkillProposalSettings
}

func (f *fakeLadoSkillProposalService) View(_ context.Context, project domain.ProjectID) (domain.LadoSkillProposalsView, error) {
	f.calls, f.project = append(f.calls, "view"), project
	return f.view, f.err
}

func (f *fakeLadoSkillProposalService) SetSettings(_ context.Context, s domain.LadoSkillProposalSettings) (domain.LadoSkillProposalSettings, error) {
	f.calls, f.settings = append(f.calls, "settings"), s
	saved := s
	saved.UpdatedAt = time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)
	return saved, f.err
}

func (f *fakeLadoSkillProposalService) RequestRun(_ context.Context, project domain.ProjectID) (domain.LadoSkillProposalRun, error) {
	f.calls, f.project = append(f.calls, "run"), project
	return f.run, f.err
}

func (f *fakeLadoSkillProposalService) Approve(_ context.Context, project domain.ProjectID, id domain.LadoSkillProposalID, retry bool) (domain.LadoSkillProposal, error) {
	f.calls, f.project, f.id, f.retry = append(f.calls, "approve"), project, id, retry
	return f.proposal, f.err
}

func (f *fakeLadoSkillProposalService) Reject(_ context.Context, project domain.ProjectID, id domain.LadoSkillProposalID, reason string) (domain.LadoSkillProposal, error) {
	f.calls, f.project, f.id, f.reason = append(f.calls, "reject"), project, id, reason
	return f.proposal, f.err
}

func ladoSkillProposalsServer(t *testing.T, service controllers.LadoSkillProposalService) *httptest.Server {
	t.Helper()
	c := &controllers.LadoSkillProposalsController{Service: service}
	r := chi.NewRouter()
	r.Route("/api/v1", c.Register)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

// ladoSkillProposalsCall sends a request with an optional JSON body and
// returns the status and the raw body.
func ladoSkillProposalsCall(t *testing.T, srv *httptest.Server, method, path, body string) (int, string) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, srv.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func ladoSkillProposalErrorCode(t *testing.T, body string) string {
	t.Helper()
	var env struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal([]byte(body), &env); err != nil {
		t.Fatalf("decode error body %q: %v", body, err)
	}
	return env.Code
}

const ladoSkillProposalsBase = "/api/v1/lado/projects/p1/skill-proposals"

func TestLadoSkillProposalRoutesWithoutService(t *testing.T) {
	srv := ladoSkillProposalsServer(t, nil)
	for _, route := range []struct{ method, path, body string }{
		{http.MethodGet, ladoSkillProposalsBase, ""},
		{http.MethodPut, ladoSkillProposalsBase + "/settings", `{}`},
		{http.MethodPost, ladoSkillProposalsBase + "/runs", ""},
		{http.MethodPost, ladoSkillProposalsBase + "/sp1/approve", ""},
		{http.MethodPost, ladoSkillProposalsBase + "/sp1/reject", `{"reason":""}`},
	} {
		if status, body := ladoSkillProposalsCall(t, srv, route.method, route.path, route.body); status != http.StatusNotImplemented {
			t.Errorf("%s %s: %d %s, want 501", route.method, route.path, status, body)
		}
	}
}

// The view carries the settings, the proposals with their signals counted and
// not listed, and the runs; zero times are left out.
func TestLadoSkillProposalsViewRoute(t *testing.T) {
	created := time.Date(2026, 12, 22, 9, 0, 0, 0, time.FixedZone("KST", 9*3600))
	started := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	svc := &fakeLadoSkillProposalService{view: domain.LadoSkillProposalsView{
		Supported: true,
		Settings:  domain.DefaultLadoSkillProposalSettings("p1"),
		Proposals: []domain.LadoSkillProposal{{
			ID: "sp1", ProjectID: "p1", RunID: "run1", Kind: domain.LadoSkillProposalCreate,
			State: domain.LadoSkillProposalPending, TargetKey: "create:backend/internal/service/ladoqueue",
			Skill: "queue-parts", Title: "큐 파트", Feature: "queue", Reason: "자주 고침",
			Outline:  []string{"lanes"},
			Folders:  []string{"backend/internal/service/ladoqueue"},
			Evidence: []domain.LadoSkillSignal{{Kind: domain.LadoSkillSignalNote, Ref: "12", Title: "note"}},
			Signals: []domain.LadoSkillSignal{
				{Kind: domain.LadoSkillSignalNote, Ref: "12"}, {Kind: domain.LadoSkillSignalTask, Ref: "t1"},
				{Kind: domain.LadoSkillSignalKnowledge, Ref: "queue-map"},
			},
			CreatedAt: created,
		}},
		Runs: []domain.LadoSkillProposalRun{{
			ID: "run1", ProjectID: "p1", Trigger: domain.LadoSkillProposalRunManual,
			State: domain.LadoSkillProposalRunRunning, Truncated: true, StartedAt: started,
		}},
	}}
	srv := ladoSkillProposalsServer(t, svc)
	status, body := ladoSkillProposalsCall(t, srv, http.MethodGet, ladoSkillProposalsBase, "")
	if status != http.StatusOK {
		t.Fatalf("status %d %s", status, body)
	}
	if svc.project != "p1" {
		t.Fatalf("project %q, want p1", svc.project)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if got["supported"] != true {
		t.Errorf("supported %v", got["supported"])
	}
	settings := got["settings"].(map[string]any)
	if settings["enabled"] != false || settings["windowDays"] != float64(90) || settings["maxInputKiB"] != float64(64) || settings["projectId"] != "p1" {
		t.Errorf("settings %v", settings)
	}
	if _, ok := settings["updatedAt"]; ok {
		t.Errorf("default settings carry updatedAt: %v", settings)
	}
	proposal := got["proposals"].([]any)[0].(map[string]any)
	if proposal["signalCount"] != float64(3) {
		t.Errorf("signalCount %v, want 3", proposal["signalCount"])
	}
	for _, key := range []string{"signals", "decidedAt", "planRequestedAt", "filingState", "taskId", "rejectReason"} {
		if _, ok := proposal[key]; ok {
			t.Errorf("pending proposal carries %s: %v", key, proposal)
		}
	}
	if proposal["createdAt"] != "2026-12-22T00:00:00Z" {
		t.Errorf("createdAt %v, want UTC", proposal["createdAt"])
	}
	evidence := proposal["evidence"].([]any)[0].(map[string]any)
	if evidence["kind"] != "note" || evidence["ref"] != "12" {
		t.Errorf("evidence %v", evidence)
	}
	run := got["runs"].([]any)[0].(map[string]any)
	if run["truncated"] != true || run["state"] != "running" {
		t.Errorf("run %v", run)
	}
	if _, ok := run["finishedAt"]; ok {
		t.Errorf("running run carries finishedAt: %v", run)
	}

	// Empty lists are lists, not null.
	svc.view = domain.LadoSkillProposalsView{Settings: domain.DefaultLadoSkillProposalSettings("p1")}
	_, body = ladoSkillProposalsCall(t, srv, http.MethodGet, ladoSkillProposalsBase, "")
	if !strings.Contains(body, `"proposals":[]`) || !strings.Contains(body, `"runs":[]`) || !strings.Contains(body, `"supported":false`) {
		t.Errorf("empty view %s", body)
	}
}

// A workspace proposal names its repository and the others its feature
// changed; a proposal of one repository carries neither.
func TestLadoSkillProposalsViewRouteRepos(t *testing.T) {
	svc := &fakeLadoSkillProposalService{view: domain.LadoSkillProposalsView{
		Supported: true,
		Settings:  domain.DefaultLadoSkillProposalSettings("p1"),
		Proposals: []domain.LadoSkillProposal{
			{
				ID: "sp1", ProjectID: "p1", Kind: domain.LadoSkillProposalCreate, State: domain.LadoSkillProposalPending,
				TargetKey: "repo:back:create:internal/api", Skill: "api-flow", Repo: "back", OtherRepos: []string{"front"},
				Folders: []string{"back/internal/api", "front/src/api"},
			},
			{ID: "sp2", ProjectID: "p1", Kind: domain.LadoSkillProposalUpdate, State: domain.LadoSkillProposalPending, TargetKey: "update:verify", Skill: "verify"},
		},
	}}
	srv := ladoSkillProposalsServer(t, svc)
	status, body := ladoSkillProposalsCall(t, srv, http.MethodGet, ladoSkillProposalsBase, "")
	if status != http.StatusOK {
		t.Fatalf("status %d %s", status, body)
	}
	var got struct {
		Proposals []map[string]any `json:"proposals"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	ws := got.Proposals[0]
	if ws["repo"] != "back" || ws["targetKey"] != "repo:back:create:internal/api" {
		t.Errorf("workspace proposal %v", ws)
	}
	if others, _ := ws["otherRepos"].([]any); len(others) != 1 || others[0] != "front" {
		t.Errorf("otherRepos %v, want [front]", ws["otherRepos"])
	}
	for _, key := range []string{"repo", "otherRepos"} {
		if _, ok := got.Proposals[1][key]; ok {
			t.Errorf("single repository proposal carries %s: %v", key, got.Proposals[1])
		}
	}
}

func TestLadoSkillProposalSettingsRoute(t *testing.T) {
	svc := &fakeLadoSkillProposalService{}
	srv := ladoSkillProposalsServer(t, svc)
	valid := `{"enabled":true,"windowDays":30,"minTasks":3,"minReports":2,"minNotes":1,"maxProposals":5,"intervalHours":6,"maxRunsPerDay":6,"maxInputKiB":256}`
	status, body := ladoSkillProposalsCall(t, srv, http.MethodPut, ladoSkillProposalsBase+"/settings", valid)
	if status != http.StatusOK {
		t.Fatalf("status %d %s", status, body)
	}
	want := domain.LadoSkillProposalSettings{
		ProjectID: "p1", Enabled: true, WindowDays: 30, MinTasks: 3, MinReports: 2, MinNotes: 1,
		MaxProposals: 5, IntervalHours: 6, MaxRunsPerDay: 6, MaxInputKiB: 256,
	}
	if svc.settings != want {
		t.Fatalf("saved %+v, want %+v", svc.settings, want)
	}
	if !strings.Contains(body, `"updatedAt":"2026-12-22T03:00:00Z"`) || !strings.Contains(body, `"projectId":"p1"`) {
		t.Errorf("response %s", body)
	}

	// Out of range: 400 and the service is not called.
	svc.calls = nil
	bad := strings.Replace(valid, `"maxRunsPerDay":6`, `"maxRunsPerDay":7`, 1)
	status, body = ladoSkillProposalsCall(t, srv, http.MethodPut, ladoSkillProposalsBase+"/settings", bad)
	if status != http.StatusBadRequest || ladoSkillProposalErrorCode(t, body) != domain.LadoSkillProposalSettingsInvalidCode {
		t.Fatalf("out of range: %d %s", status, body)
	}
	if !strings.Contains(body, "maxRunsPerDay") {
		t.Errorf("message does not name the field: %s", body)
	}
	if len(svc.calls) != 0 {
		t.Errorf("service called for invalid settings: %v", svc.calls)
	}

	// The project and the time are not part of the body.
	status, body = ladoSkillProposalsCall(t, srv, http.MethodPut, ladoSkillProposalsBase+"/settings",
		strings.Replace(valid, "{", `{"projectId":"p2",`, 1))
	if status != http.StatusBadRequest || ladoSkillProposalErrorCode(t, body) != "INVALID_JSON" {
		t.Fatalf("unknown field: %d %s", status, body)
	}
}

func TestLadoSkillProposalRunRoute(t *testing.T) {
	svc := &fakeLadoSkillProposalService{run: domain.LadoSkillProposalRun{
		ID: "run1", ProjectID: "p1", Trigger: domain.LadoSkillProposalRunManual, State: domain.LadoSkillProposalRunRunning,
		StartedAt: time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC),
	}}
	srv := ladoSkillProposalsServer(t, svc)
	status, body := ladoSkillProposalsCall(t, srv, http.MethodPost, ladoSkillProposalsBase+"/runs", "")
	if status != http.StatusAccepted {
		t.Fatalf("status %d %s", status, body)
	}
	if svc.project != "p1" || !strings.Contains(body, `"id":"run1"`) || !strings.Contains(body, `"trigger":"manual"`) {
		t.Errorf("project %q body %s", svc.project, body)
	}
}

func TestLadoSkillProposalApproveRoute(t *testing.T) {
	decided := time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC)
	svc := &fakeLadoSkillProposalService{proposal: domain.LadoSkillProposal{
		ID: "sp1", ProjectID: "p1", Kind: domain.LadoSkillProposalUpdate, State: domain.LadoSkillProposalApproved,
		FilingState: domain.LadoSkillProposalFiled, TaskID: "task1", IssueRef: "github:o/r#9",
		CreatedAt: decided, DecidedAt: decided, DecidedBy: "developer",
	}}
	srv := ladoSkillProposalsServer(t, svc)

	// No body approves without retry.
	status, body := ladoSkillProposalsCall(t, srv, http.MethodPost, ladoSkillProposalsBase+"/sp1/approve", "")
	if status != http.StatusOK {
		t.Fatalf("status %d %s", status, body)
	}
	if svc.project != "p1" || svc.id != "sp1" || svc.retry {
		t.Fatalf("project %q id %q retry %v", svc.project, svc.id, svc.retry)
	}
	for _, want := range []string{`"filingState":"filed"`, `"taskId":"task1"`, `"decidedAt":"2026-12-22T01:00:00Z"`, `"planAttempts":0`} {
		if !strings.Contains(body, want) {
			t.Errorf("response lacks %s: %s", want, body)
		}
	}

	status, body = ladoSkillProposalsCall(t, srv, http.MethodPost, ladoSkillProposalsBase+"/sp1/approve", `{"retry":true}`)
	if status != http.StatusOK || !svc.retry {
		t.Fatalf("retry: %d %s retry %v", status, body, svc.retry)
	}
	status, body = ladoSkillProposalsCall(t, srv, http.MethodPost, ladoSkillProposalsBase+"/sp1/approve", `{"force":true}`)
	if status != http.StatusBadRequest || ladoSkillProposalErrorCode(t, body) != "INVALID_JSON" {
		t.Fatalf("unknown field: %d %s", status, body)
	}
}

func TestLadoSkillProposalRejectRoute(t *testing.T) {
	svc := &fakeLadoSkillProposalService{proposal: domain.LadoSkillProposal{
		ID: "sp1", ProjectID: "p1", State: domain.LadoSkillProposalRejected, RejectReason: "not useful",
	}}
	srv := ladoSkillProposalsServer(t, svc)
	status, body := ladoSkillProposalsCall(t, srv, http.MethodPost, ladoSkillProposalsBase+"/sp1/reject", `{"reason":"not useful"}`)
	if status != http.StatusOK || svc.reason != "not useful" || svc.id != "sp1" || svc.project != "p1" {
		t.Fatalf("status %d %s reason %q", status, body, svc.reason)
	}
	if !strings.Contains(body, `"rejectReason":"not useful"`) {
		t.Errorf("response %s", body)
	}

	svc.calls = nil
	status, _ = ladoSkillProposalsCall(t, srv, http.MethodPost, ladoSkillProposalsBase+"/sp1/reject",
		`{"reason":"`+strings.Repeat("가", 500)+`"}`)
	if status != http.StatusOK {
		t.Fatalf("500 characters refused: %d", status)
	}
	svc.calls = nil
	status, body = ladoSkillProposalsCall(t, srv, http.MethodPost, ladoSkillProposalsBase+"/sp1/reject",
		`{"reason":"`+strings.Repeat("가", 501)+`"}`)
	if status != http.StatusBadRequest || len(svc.calls) != 0 {
		t.Fatalf("501 characters: %d %s calls %v", status, body, svc.calls)
	}
}

// The domain's errors get their codes, an apierr error passes through as it
// is, and anything else is 500 LADO_SKILL_PROPOSAL_FAILED.
func TestLadoSkillProposalErrorCodes(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{errors.Errorf("save: %w", domain.ErrLadoSkillProposalSettings), http.StatusBadRequest, "LADO_SKILL_PROPOSAL_SETTINGS_INVALID"},
		{domain.ErrLadoSkillProposalNotFound, http.StatusNotFound, "LADO_SKILL_PROPOSAL_NOT_FOUND"},
		{domain.ErrLadoSkillProposalDecided, http.StatusConflict, "LADO_SKILL_PROPOSAL_DECIDED"},
		{domain.ErrLadoSkillProposalStale, http.StatusConflict, "LADO_SKILL_PROPOSAL_STALE"},
		{domain.ErrLadoSkillProposalInterrupted, http.StatusConflict, "LADO_SKILL_PROPOSAL_INTERRUPTED"},
		{domain.ErrLadoSkillProposalDailyLimit, http.StatusConflict, "LADO_SKILL_PROPOSAL_DAILY_LIMIT"},
		{domain.ErrLadoSkillProposalUnsupported, http.StatusConflict, "LADO_SKILL_PROPOSAL_UNSUPPORTED"},
		{errors.Errorf("notes: %w", domain.ErrLadoSkillUpkeepOpen), http.StatusConflict, "LADO_SKILL_UPKEEP_OPEN"},
		{apierr.Conflict("LADO_ISSUE_CREATE_UNCONFIRMED", "not confirmed", nil), http.StatusConflict, "LADO_ISSUE_CREATE_UNCONFIRMED"},
		{apierr.NotFound("LADO_PROJECT_NOT_FOUND", "no project"), http.StatusNotFound, "LADO_PROJECT_NOT_FOUND"},
		{errors.New("disk full"), http.StatusInternalServerError, "LADO_SKILL_PROPOSAL_FAILED"},
	}
	routes := []struct{ method, path, body string }{
		{http.MethodGet, ladoSkillProposalsBase, ""},
		{http.MethodPost, ladoSkillProposalsBase + "/runs", ""},
		{http.MethodPost, ladoSkillProposalsBase + "/sp1/approve", ""},
		{http.MethodPost, ladoSkillProposalsBase + "/sp1/reject", `{"reason":""}`},
	}
	for _, c := range cases {
		svc := &fakeLadoSkillProposalService{err: c.err}
		srv := ladoSkillProposalsServer(t, svc)
		for _, route := range routes {
			status, body := ladoSkillProposalsCall(t, srv, route.method, route.path, route.body)
			if status != c.status || ladoSkillProposalErrorCode(t, body) != c.code {
				t.Errorf("%v on %s %s: %d %s, want %d %s", c.err, route.method, route.path, status, body, c.status, c.code)
			}
		}
	}
}
