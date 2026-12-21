package controllers_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoproject"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

type fakeLadoProjectService struct {
	settings  domain.LadoProjectSettings
	err       error
	gotID     domain.ProjectID
	gotUpdate ladoproject.UpdateInput
	updates   int
}

func (f *fakeLadoProjectService) Settings(_ context.Context, projectID domain.ProjectID) (domain.LadoProjectSettings, error) {
	f.gotID = projectID
	return f.settings, f.err
}

func (f *fakeLadoProjectService) UpdateSettings(_ context.Context, projectID domain.ProjectID, in ladoproject.UpdateInput) (domain.LadoProjectSettings, error) {
	f.updates++
	f.gotID = projectID
	f.gotUpdate = in
	return f.settings, f.err
}

func newLadoTestServer(t *testing.T, deps httpd.APIDeps) *httptest.Server {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(httpd.NewRouterWithControl(config.Config{}, log, nil, deps, httpd.ControlDeps{}))
	t.Cleanup(srv.Close)
	return srv
}

func decodeLadoSettings(t *testing.T, body []byte) controllers.LadoProjectSettingsResponse {
	t.Helper()
	var resp controllers.LadoProjectSettingsResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return resp
}

func TestLadoAPI_GetProjectSettings(t *testing.T) {
	svc := &fakeLadoProjectService{settings: domain.LadoProjectSettings{ProjectID: "mer", LadoMode: true}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoProjects: svc})

	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/projects/mer/settings", "")
	if status != http.StatusOK {
		t.Fatalf("status = %d, body %s", status, body)
	}
	if got := decodeLadoSettings(t, body); !reflect.DeepEqual(got, controllers.LadoProjectSettingsResponse{ProjectID: "mer", LadoMode: true, CheckCommands: []controllers.LadoCheckCommandBody{},
		CheckCommandsSHA256: domain.LadoCheckCommandsSHA256(nil), OverlapIgnore: domain.LadoDefaultOverlapIgnore, OverlapIgnoreIsDefault: true,
		ReviewStart: "with_checks", BrowserRoles: controllers.LadoBrowserRolesBody{Single: true, Part: true, Integration: true}}) {
		t.Fatalf("response = %+v", got)
	}
	if svc.gotID != "mer" {
		t.Fatalf("service asked for %q, want mer", svc.gotID)
	}
}

func TestLadoAPI_PutProjectSettings(t *testing.T) {
	svc := &fakeLadoProjectService{settings: domain.LadoProjectSettings{ProjectID: "mer", LadoMode: true}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoProjects: svc})

	body, status, _ := doRequest(t, srv, "PUT", "/api/v1/lado/projects/mer/settings", `{"ladoMode":true}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body %s", status, body)
	}
	if got := decodeLadoSettings(t, body); !got.LadoMode || got.ProjectID != "mer" {
		t.Fatalf("response = %+v", got)
	}
	if svc.gotID != "mer" || svc.gotUpdate.LadoMode == nil || !*svc.gotUpdate.LadoMode {
		t.Fatalf("service got project %q update %+v, want mer with ladoMode true", svc.gotID, svc.gotUpdate)
	}
}

// #107: the review start goes to the service and comes back.
func TestLadoAPI_PutProjectReviewStart(t *testing.T) {
	svc := &fakeLadoProjectService{settings: domain.LadoProjectSettings{ProjectID: "mer", ReviewStart: domain.LadoReviewStartAfterChecks}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoProjects: svc})

	body, status, _ := doRequest(t, srv, "PUT", "/api/v1/lado/projects/mer/settings", `{"reviewStart":"after_checks"}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body %s", status, body)
	}
	if got := decodeLadoSettings(t, body); got.ReviewStart != "after_checks" {
		t.Fatalf("response = %+v", got)
	}
	if svc.gotUpdate.ReviewStart == nil || *svc.gotUpdate.ReviewStart != domain.LadoReviewStartAfterChecks || svc.gotUpdate.LadoMode != nil {
		t.Fatalf("service got %+v, want reviewStart after_checks alone", svc.gotUpdate)
	}
	doRequest(t, srv, "PUT", "/api/v1/lado/projects/mer/settings", `{"ladoMode":true}`)
	if svc.gotUpdate.ReviewStart != nil {
		t.Fatalf("an update without reviewStart sent %q", *svc.gotUpdate.ReviewStart)
	}
}

// #186: the orchestrator auto clear goes to the service alone and comes
// back; a partial object and the service's range refusal are 400s.
func TestLadoAPI_PutProjectOrchestratorAutoClear(t *testing.T) {
	value := domain.LadoOrchestratorAutoClear{Enabled: false, IdleMinutes: 30, ContextTokens: 150000}
	svc := &fakeLadoProjectService{settings: domain.LadoProjectSettings{ProjectID: "mer", OrchestratorAutoClear: value}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoProjects: svc})

	body, status, _ := doRequest(t, srv, "PUT", "/api/v1/lado/projects/mer/settings", `{"orchestratorAutoClear":{"enabled":false,"idleMinutes":30,"contextTokens":150000}}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body %s", status, body)
	}
	if got := decodeLadoSettings(t, body); got.OrchestratorAutoClear != (controllers.LadoOrchestratorAutoClearBody{Enabled: false, IdleMinutes: 30, ContextTokens: 150000}) {
		t.Fatalf("response = %+v", got)
	}
	if svc.gotUpdate.OrchestratorAutoClear == nil || *svc.gotUpdate.OrchestratorAutoClear != value || svc.gotUpdate.LadoMode != nil || svc.gotUpdate.ReviewStart != nil {
		t.Fatalf("service got %+v, want orchestratorAutoClear %+v alone", svc.gotUpdate, value)
	}
	doRequest(t, srv, "PUT", "/api/v1/lado/projects/mer/settings", `{"ladoMode":true}`)
	if svc.gotUpdate.OrchestratorAutoClear != nil {
		t.Fatalf("an update without orchestratorAutoClear sent %+v", *svc.gotUpdate.OrchestratorAutoClear)
	}

	updates := svc.updates
	for _, partial := range []string{
		`{"orchestratorAutoClear":{"enabled":true}}`,
		`{"orchestratorAutoClear":{"enabled":true,"idleMinutes":60}}`,
		`{"orchestratorAutoClear":{"enabled":true,"idleMinutes":60,"contextTokens":null}}`,
	} {
		body, status, _ := doRequest(t, srv, "PUT", "/api/v1/lado/projects/mer/settings", partial)
		if status != http.StatusBadRequest || ladoErrorCode(t, body) != "LADO_ORCHESTRATOR_AUTO_CLEAR_INVALID" {
			t.Fatalf("%s: status = %d, body %s", partial, status, body)
		}
	}
	if svc.updates != updates {
		t.Fatalf("a partial object reached the service: %d calls, want %d", svc.updates, updates)
	}

	svc.err = apierr.Invalid("LADO_ORCHESTRATOR_AUTO_CLEAR_INVALID", "orchestratorAutoClear needs idleMinutes 5 to 1440", nil)
	body, status, _ = doRequest(t, srv, "PUT", "/api/v1/lado/projects/mer/settings", `{"orchestratorAutoClear":{"enabled":true,"idleMinutes":4,"contextTokens":80000}}`)
	if status != http.StatusBadRequest || ladoErrorCode(t, body) != "LADO_ORCHESTRATOR_AUTO_CLEAR_INVALID" {
		t.Fatalf("out of range: status = %d, body %s", status, body)
	}
}

// #193: a project without a settings row, and one whose row another setting
// created, answer every browser role on. A change needs the app's proof over
// the exact body and is stored; a partial object is a 400 that writes nothing.
func TestLadoAPI_ProjectBrowserRolesNeedPresence(t *testing.T) {
	ctx := context.Background()
	store := sqlitetest.MustOpen(t)
	if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: "mer", Path: "/tmp/mer", RegisteredAt: time.Now().UTC().Truncate(time.Second)}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoProjects: ladoproject.New(ladoproject.Deps{Store: store, Projects: store}), LadoPresence: presenceVerifier()})
	path := "/api/v1/lado/projects/mer/settings"
	allOn := controllers.LadoBrowserRolesBody{Single: true, Part: true, Integration: true}
	expect := func(step string, want controllers.LadoBrowserRolesBody) {
		t.Helper()
		body, status, _ := doRequest(t, srv, "GET", path, "")
		if status != http.StatusOK {
			t.Fatalf("%s: status = %d, body %s", step, status, body)
		}
		if got := decodeLadoSettings(t, body).BrowserRoles; got != want {
			t.Fatalf("%s: browserRoles = %+v, want %+v", step, got, want)
		}
	}
	expect("no row", allOn)
	if body, status, _ := doRequest(t, srv, "PUT", path, `{"maxConcurrent":2}`); status != http.StatusOK {
		t.Fatalf("create the row: status = %d, body %s", status, body)
	}
	expect("another setting's row", allOn)

	for _, partial := range []string{
		`{"browserRoles":{}}`,
		`{"browserRoles":{"single":true,"part":true}}`,
		`{"browserRoles":{"single":true,"integration":true}}`,
		`{"browserRoles":{"part":true,"integration":true}}`,
		`{"browserRoles":{"single":true,"part":null,"integration":true}}`,
	} {
		body, status := signedRequest(t, srv, "PUT", path, partial, partial)
		wantLadoErrorCode(t, body, status, http.StatusBadRequest, "LADO_BROWSER_ROLES_INVALID")
	}

	// The current value needs no proof.
	if body, status, _ := doRequest(t, srv, "PUT", path, `{"browserRoles":{"single":true,"part":true,"integration":true}}`); status != http.StatusOK {
		t.Fatalf("the current value: status = %d, body %s", status, body)
	}
	change := `{"browserRoles":{"single":false,"part":true,"integration":false}}`
	body, status, _ := doRequest(t, srv, "PUT", path, change)
	wantLadoErrorCode(t, body, status, http.StatusForbidden, "LADO_PRESENCE_REQUIRED")
	body, status = signedRequest(t, srv, "PUT", path, `{"browserRoles":{"single":true,"part":false,"integration":true}}`, change)
	wantLadoErrorCode(t, body, status, http.StatusForbidden, "LADO_PRESENCE_INVALID")
	expect("after refused changes", allOn)

	want := controllers.LadoBrowserRolesBody{Part: true}
	body, status = signedRequest(t, srv, "PUT", path, change, change)
	if status != http.StatusOK {
		t.Fatalf("signed change: status = %d, body %s", status, body)
	}
	if got := decodeLadoSettings(t, body); got.BrowserRoles != want || got.MaxConcurrent != 2 {
		t.Fatalf("settings = %+v, want browserRoles %+v and the cap kept", got, want)
	}
	expect("after the change", want)
	back := `{"browserRoles":{"single":true,"part":true,"integration":true}}`
	body, status = signedRequest(t, srv, "PUT", path, back, back)
	wantLadoErrorCode(t, body, status, http.StatusForbidden, "LADO_PRESENCE_REPLAYED")
	expect("after a used proof", want)
}

func TestLadoAPI_PutLeavesAMissingLadoModeToTheService(t *testing.T) {
	svc := &fakeLadoProjectService{}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoProjects: svc})

	doRequest(t, srv, "PUT", "/api/v1/lado/projects/mer/settings", `{}`)
	if svc.updates != 1 || svc.gotUpdate.LadoMode != nil {
		t.Fatalf("service calls = %d with %+v, want one call without ladoMode", svc.updates, svc.gotUpdate)
	}
}

func TestLadoAPI_PutRejectsMalformedBodies(t *testing.T) {
	for _, body := range []string{`not json`, `{"ladoMode":true,"commands":[]}`} {
		t.Run(body, func(t *testing.T) {
			svc := &fakeLadoProjectService{}
			srv := newLadoTestServer(t, httpd.APIDeps{LadoProjects: svc})

			resp, status, _ := doRequest(t, srv, "PUT", "/api/v1/lado/projects/mer/settings", body)
			if status != http.StatusBadRequest {
				t.Fatalf("status = %d, body %s", status, resp)
			}
			if svc.updates != 0 {
				t.Fatalf("service calls = %d, want none", svc.updates)
			}
		})
	}
}

func TestLadoAPI_ServiceErrorsKeepTheirEnvelope(t *testing.T) {
	svc := &fakeLadoProjectService{err: apierr.Conflict("LADO_TRACKER_INTAKE_ENABLED", "intake is on", nil)}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoProjects: svc})

	body, status, _ := doRequest(t, srv, "PUT", "/api/v1/lado/projects/mer/settings", `{"ladoMode":true}`)
	if status != http.StatusConflict {
		t.Fatalf("status = %d, body %s", status, body)
	}
	var apiErr envelope.APIError
	if err := json.Unmarshal(body, &apiErr); err != nil || apiErr.Code != "LADO_TRACKER_INTAKE_ENABLED" {
		t.Fatalf("envelope = %s (%v), want code LADO_TRACKER_INTAKE_ENABLED", body, err)
	}
}

func TestLadoAPI_WithoutAServiceAnswersNotImplemented(t *testing.T) {
	srv := newLadoTestServer(t, httpd.APIDeps{})
	for _, method := range []string{"GET", "PUT"} {
		body, status, _ := doRequest(t, srv, method, "/api/v1/lado/projects/mer/settings", `{"ladoMode":true}`)
		if status != http.StatusNotImplemented {
			t.Fatalf("%s status = %d, body %s", method, status, body)
		}
	}
}
