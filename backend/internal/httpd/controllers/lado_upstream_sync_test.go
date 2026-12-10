package controllers_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
)

var ladoUpstreamTime = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

// fakeLadoUpstreamSync is a LadoUpstreamSyncService that keeps what it was
// given, pins a URL the way the service does, and records its calls.
type fakeLadoUpstreamSync struct {
	state      domain.LadoUpstreamSync
	err        error
	gets       int
	puts       int
	checks     int
	gotProject domain.ProjectID
	gotInput   domain.LadoUpstreamSync
}

var _ controllers.LadoUpstreamSyncService = (*fakeLadoUpstreamSync)(nil)

func (f *fakeLadoUpstreamSync) Get(_ context.Context, project domain.ProjectID) (domain.LadoUpstreamSync, error) {
	f.gets++
	f.gotProject = project
	if f.err != nil {
		return domain.LadoUpstreamSync{}, f.err
	}
	if f.state.ProjectID == "" {
		return domain.DefaultLadoUpstreamSync(project), nil
	}
	return f.state, nil
}

func (f *fakeLadoUpstreamSync) Put(_ context.Context, project domain.ProjectID, in domain.LadoUpstreamSync) (domain.LadoUpstreamSync, error) {
	f.puts++
	f.gotProject, f.gotInput = project, in
	if f.err != nil {
		return domain.LadoUpstreamSync{}, f.err
	}
	s := f.state
	if s.ProjectID == "" {
		s = domain.DefaultLadoUpstreamSync(project)
	}
	s.Remote, s.Branch, s.CheckEnabled = in.Remote, in.Branch, in.CheckEnabled
	s.IntervalDays, s.CommitThreshold, s.OverlapThreshold = in.IntervalDays, in.CommitThreshold, in.OverlapThreshold
	s.RemoteURL, s.UpdatedAt = "https://github.com/acme/upstream.git", ladoUpstreamTime
	f.state = s
	return s, nil
}

func (f *fakeLadoUpstreamSync) CheckNow(_ context.Context, project domain.ProjectID) (domain.LadoUpstreamSync, error) {
	f.checks++
	f.gotProject = project
	if f.err != nil {
		return domain.LadoUpstreamSync{}, f.err
	}
	f.state.SyncTaskID, f.state.SyncIssueRef = "lado-task-9", "github:acme/demo#12"
	f.state.LastCheck = &domain.LadoUpstreamCheck{
		At: ladoUpstreamTime.Add(time.Hour), UpstreamSHA: strings.Repeat("a", 40), BaseSHA: strings.Repeat("b", 40),
		NewCommits: 240, OverlapFiles: 3, Outcome: domain.LadoUpstreamIssueCreated,
	}
	return f.state, nil
}

const ladoUpstreamBody = `{"remote":"upstream","branch":"main","checkEnabled":true,"intervalDays":14,"commitThreshold":150,"overlapThreshold":5}`

// A project without a setting reads the defaults, off; a PUT reaches the
// service as the domain setting and answers it with the pinned URL; a check
// answers the last check and the sync task it created.
func TestLadoAPI_UpstreamSync(t *testing.T) {
	svc := &fakeLadoUpstreamSync{}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoUpstreamSync: svc})
	const path = "/api/v1/lado/projects/mer/upstream-sync"

	body, status, _ := doRequest(t, srv, "GET", path, "")
	if status != http.StatusOK {
		t.Fatalf("GET = %d %s", status, body)
	}
	got := decodeLadoJSON[controllers.LadoUpstreamSyncResponse](t, body)
	if got.ProjectID != "mer" || got.Remote != "" || got.Ref != "" || got.Branch != "main" || got.CheckEnabled ||
		got.IntervalDays != 7 || got.CommitThreshold != 200 || got.OverlapThreshold != 0 || got.UpdatedAt != nil ||
		got.LastCheck != nil || got.SyncTaskID != "" {
		t.Fatalf("GET = %+v, want the defaults, off", got)
	}
	if got.MinIntervalDays != 1 || got.MaxIntervalDays != 30 || got.MinCommitThreshold != 1 || got.MaxCommitThreshold != 100000 || got.MaxOverlapThreshold != 10000 {
		t.Fatalf("limits = %+v, want the domain's", got)
	}
	for _, key := range []string{`"lastCheck"`, `"updatedAt"`, `"syncTaskId"`, `"syncIssueRef"`} {
		if strings.Contains(string(body), key) {
			t.Fatalf("GET of the defaults has %s: %s", key, body)
		}
	}

	body, status, _ = doRequest(t, srv, "PUT", path, ladoUpstreamBody)
	if status != http.StatusOK {
		t.Fatalf("PUT = %d %s", status, body)
	}
	wantIn := domain.LadoUpstreamSync{
		ProjectID: "mer", Remote: "upstream", Branch: "main", CheckEnabled: true,
		IntervalDays: 14, CommitThreshold: 150, OverlapThreshold: 5,
	}
	if svc.puts != 1 || svc.gotProject != "mer" || svc.gotInput != wantIn {
		t.Fatalf("Put(%s, %+v) ×%d, want %+v once", svc.gotProject, svc.gotInput, svc.puts, wantIn)
	}
	got = decodeLadoJSON[controllers.LadoUpstreamSyncResponse](t, body)
	if got.Remote != "upstream" || got.RemoteURL != "https://github.com/acme/upstream.git" || got.Ref != "refs/remotes/upstream/main" ||
		!got.CheckEnabled || got.IntervalDays != 14 || got.CommitThreshold != 150 || got.OverlapThreshold != 5 ||
		got.UpdatedAt == nil || !got.UpdatedAt.Equal(ladoUpstreamTime) {
		t.Fatalf("PUT = %+v, want the saved setting", got)
	}

	body, status, _ = doRequest(t, srv, "POST", path+"/check", "")
	if status != http.StatusOK {
		t.Fatalf("check = %d %s", status, body)
	}
	got = decodeLadoJSON[controllers.LadoUpstreamSyncResponse](t, body)
	want := controllers.LadoUpstreamCheckResponse{
		At: ladoUpstreamTime.Add(time.Hour), UpstreamSHA: strings.Repeat("a", 40), BaseSHA: strings.Repeat("b", 40),
		NewCommits: 240, OverlapFiles: 3, Outcome: "issue_created",
	}
	if svc.checks != 1 || got.LastCheck == nil || *got.LastCheck != want || got.SyncTaskID != "lado-task-9" || got.SyncIssueRef != "github:acme/demo#12" {
		t.Fatalf("check = %+v (last %+v), want the check's result and its task", got, got.LastCheck)
	}
}

// The controller refuses a setting out of range with the domain's field
// before the service reads any remote, and gives the service's own refusals
// and failures their codes, whether they come back as domain errors or as
// apierr errors.
func TestLadoAPI_UpstreamSyncRefusals(t *testing.T) {
	svc := &fakeLadoUpstreamSync{}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoUpstreamSync: svc})
	const path = "/api/v1/lado/projects/mer/upstream-sync"

	for _, tc := range []struct {
		name, body, field string
	}{
		{"interval too long", `{"remote":"upstream","branch":"main","checkEnabled":true,"intervalDays":31,"commitThreshold":200,"overlapThreshold":0}`, "intervalDays"},
		{"interval zero", `{"remote":"upstream","branch":"main","intervalDays":0,"commitThreshold":200,"overlapThreshold":0}`, "intervalDays"},
		{"commit threshold zero", `{"remote":"upstream","branch":"main","intervalDays":7,"commitThreshold":0,"overlapThreshold":0}`, "commitThreshold"},
		{"commit threshold too high", `{"remote":"upstream","branch":"main","intervalDays":7,"commitThreshold":100001,"overlapThreshold":0}`, "commitThreshold"},
		{"overlap negative", `{"remote":"upstream","branch":"main","intervalDays":7,"commitThreshold":200,"overlapThreshold":-1}`, "overlapThreshold"},
		{"overlap too high", `{"remote":"upstream","branch":"main","intervalDays":7,"commitThreshold":200,"overlapThreshold":10001}`, "overlapThreshold"},
		{"remote is an option", `{"remote":"-x","branch":"main","intervalDays":7,"commitThreshold":200,"overlapThreshold":0}`, "remote"},
		{"branch empty", `{"remote":"upstream","branch":"","intervalDays":7,"commitThreshold":200,"overlapThreshold":0}`, "branch"},
		{"branch with a range", `{"remote":"upstream","branch":"main..dev","intervalDays":7,"commitThreshold":200,"overlapThreshold":0}`, "branch"},
	} {
		body, status, _ := doRequest(t, srv, "PUT", path, tc.body)
		apiErr := decodeLadoJSON[envelope.APIError](t, body)
		if status != http.StatusBadRequest || apiErr.Code != "LADO_UPSTREAM_SYNC_INVALID" || ladoLogErrorField(t, body) != tc.field {
			t.Fatalf("%s: PUT = %d %s, want 400 LADO_UPSTREAM_SYNC_INVALID on %s", tc.name, status, body, tc.field)
		}
	}
	if svc.puts != 0 {
		t.Fatalf("Put ran %d times for refused settings", svc.puts)
	}
	if body, status, _ := doRequest(t, srv, "PUT", path, `{"remote":`); status != http.StatusBadRequest {
		t.Fatalf("broken JSON = %d %s, want 400", status, body)
	}

	// The service refuses what only it can see: a remote with the base
	// remote's URL, or a workspace project.
	for _, err := range []error{
		&domain.LadoUpstreamSyncInvalidError{Field: "remote", Message: "the remote has the base remote's URL"},
		errors.Errorf("save: %w", &domain.LadoUpstreamSyncInvalidError{Field: "remote", Message: "a workspace project has no upstream"}),
	} {
		svc.err = err
		body, status, _ := doRequest(t, srv, "PUT", path, ladoUpstreamBody)
		if status != http.StatusBadRequest || decodeLadoJSON[envelope.APIError](t, body).Code != "LADO_UPSTREAM_SYNC_INVALID" || ladoLogErrorField(t, body) != "remote" {
			t.Fatalf("PUT refused by the service (%v) = %d %s, want 400 on remote", err, status, body)
		}
	}

	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{domain.ErrLadoUpstreamSyncNotFound, http.StatusNotFound, "LADO_UPSTREAM_SYNC_NOT_FOUND"},
		{errors.Errorf("fetch upstream: %w", domain.ErrLadoUpstreamSyncFailed), http.StatusInternalServerError, "LADO_UPSTREAM_SYNC_FAILED"},
		{apierr.Invalid("LADO_UPSTREAM_SYNC_INVALID", "workspace", map[string]any{"field": "remote"}), http.StatusBadRequest, "LADO_UPSTREAM_SYNC_INVALID"},
		{apierr.NotFound("LADO_UPSTREAM_SYNC_NOT_FOUND", "Unknown project"), http.StatusNotFound, "LADO_UPSTREAM_SYNC_NOT_FOUND"},
	} {
		svc.err = tc.err
		for _, req := range []struct{ method, path, body string }{
			{"GET", path, ""}, {"PUT", path, ladoUpstreamBody}, {"POST", path + "/check", ""},
		} {
			body, status, _ := doRequest(t, srv, req.method, req.path, req.body)
			if status != tc.status || decodeLadoJSON[envelope.APIError](t, body).Code != tc.code {
				t.Fatalf("%s %s with %v = %d %s, want %d %s", req.method, req.path, tc.err, status, body, tc.status, tc.code)
			}
		}
	}
}

// Without the service every route answers 501.
func TestLadoAPI_UpstreamSyncNotImplemented(t *testing.T) {
	srv := newLadoTestServer(t, httpd.APIDeps{})
	for _, req := range []struct{ method, path, body string }{
		{"GET", "/api/v1/lado/projects/mer/upstream-sync", ""},
		{"PUT", "/api/v1/lado/projects/mer/upstream-sync", ladoUpstreamBody},
		{"POST", "/api/v1/lado/projects/mer/upstream-sync/check", ""},
	} {
		if body, status, _ := doRequest(t, srv, req.method, req.path, req.body); status != http.StatusNotImplemented {
			t.Fatalf("%s %s = %d %s, want 501", req.method, req.path, status, body)
		}
	}
}
