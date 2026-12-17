package controllers_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
)

var ladoSelfTime = time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)

// fakeLadoSelfWatch is a LadoSelfWatchService that keeps the settings it
// was given and records its calls.
type fakeLadoSelfWatch struct {
	view        domain.LadoSelfWatchView
	err         error
	reportErr   error
	updates     int
	reports     int
	gotProject  domain.ProjectID
	gotInput    domain.LadoSelfWatchInput
	gotIncident domain.LadoSelfIncidentID
	gotIgnored  bool
	gotSession  domain.SessionID
	gotContent  string
}

var _ controllers.LadoSelfWatchService = (*fakeLadoSelfWatch)(nil)

func newFakeLadoSelfWatch() *fakeLadoSelfWatch {
	return &fakeLadoSelfWatch{view: domain.LadoSelfWatchView{
		Settings: domain.DefaultLadoSelfWatchSettings("fork"),
		LadoMode: true,
	}}
}

func (f *fakeLadoSelfWatch) View(_ context.Context, project domain.ProjectID) (domain.LadoSelfWatchView, error) {
	f.gotProject = project
	if f.err != nil && !errors.Is(f.err, domain.ErrLadoSelfWatchTaken) {
		return domain.LadoSelfWatchView{}, f.err
	}
	return f.view, nil
}

func (f *fakeLadoSelfWatch) UpdateSettings(_ context.Context, project domain.ProjectID, in domain.LadoSelfWatchInput) (domain.LadoSelfWatchView, error) {
	f.updates++
	f.gotProject, f.gotInput = project, in
	if f.err != nil {
		return domain.LadoSelfWatchView{}, f.err
	}
	s := domain.DefaultLadoSelfWatchSettings(project)
	s.Enabled, s.Sources, s.Repository = in.Enabled, in.Sources, in.Repository
	s.ErrorMinCount, s.WarnMinCount, s.DailyIssueCap = in.ErrorMinCount, in.WarnMinCount, in.DailyIssueCap
	s.AutoPlan, s.AutoPlanDailyCap, s.AnalysisDailyCap = in.AutoPlan, in.AutoPlanDailyCap, in.AnalysisDailyCap
	s.AnalysisTimeoutMinutes, s.RedactTerms, s.UpdatedAt = in.AnalysisTimeoutMinutes, in.RedactTerms, ladoSelfTime
	f.view.Settings = s
	return f.view, nil
}

func (f *fakeLadoSelfWatch) SetIgnored(_ context.Context, project domain.ProjectID, id domain.LadoSelfIncidentID, ignored bool) (domain.LadoSelfIncident, error) {
	f.gotProject, f.gotIncident, f.gotIgnored = project, id, ignored
	if f.err != nil {
		return domain.LadoSelfIncident{}, f.err
	}
	incident := ladoSelfIncident(id)
	incident.Ignored, incident.IgnoredAt = ignored, ladoSelfTime
	return incident, nil
}

func (f *fakeLadoSelfWatch) SubmitReport(_ context.Context, id domain.LadoSelfIncidentID, session domain.SessionID, content string) (domain.LadoSelfIncident, error) {
	f.reports++
	f.gotIncident, f.gotSession, f.gotContent = id, session, content
	if f.reportErr != nil {
		return domain.LadoSelfIncident{}, f.reportErr
	}
	incident := ladoSelfIncident(id)
	incident.State, incident.TaskID, incident.IssueRef = domain.LadoSelfIncidentFiled, "lado-task-1", "github:acme/fork#200"
	return incident, nil
}

// ladoSelfIncident is a collecting incident with the fields no response may
// carry filled in.
func ladoSelfIncident(id domain.LadoSelfIncidentID) domain.LadoSelfIncident {
	return domain.LadoSelfIncident{
		ID: id, ProjectID: "fork", Fingerprint: "fp-secret-fingerprint",
		Source: domain.LadoSelfSourceDaemonLog, Level: domain.LadoSelfLevelError,
		Kind: "chat reconnect timed out", Location: "chat",
		Samples: []string{"sample line from 192.0.2.7"}, Count: 4, CycleCount: 3,
		FirstSeenAt: ladoSelfTime, LastSeenAt: ladoSelfTime, CycleStartedAt: ladoSelfTime,
		AffectedSessions: []domain.SessionID{"s-1"}, AffectedTasks: []domain.LadoTaskID{"lado-task-9"},
		State:               domain.LadoSelfIncidentCollecting,
		DuplicateCandidates: []domain.IssueID{"github:acme/fork#99"},
		Analysis:            "## 원인 후보\nsecret analysis text",
	}
}

const ladoSelfReportContent = "---\nincident: 7\nduplicate_of: none\nupstream_candidate: false\n---\n" +
	"## 원인 후보\n1. 재연결 조회가 표 전체를 훑는다 — 근거: `backend/internal/service/chat/x.go:12`\n## 영향\n## 확인 방법\n"

func ladoSelfWatchBody(sources string) string {
	return `{"enabled":true,"sources":` + sources + `,"repository":"github:acme/fork","errorMinCount":3,"warnMinCount":20,` +
		`"dailyIssueCap":3,"autoPlan":true,"autoPlanDailyCap":2,"analysisDailyCap":3,"analysisTimeoutMinutes":30,"redactTerms":["Acme"]}`
}

func ladoSelfError(t *testing.T, body []byte) envelope.APIError {
	t.Helper()
	var apiErr envelope.APIError
	if err := json.Unmarshal(body, &apiErr); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return apiErr
}

// The defaults read before a save; a PUT reaches the service as the domain
// input and the view comes back with its incidents, never their samples,
// analysis or candidates.
func TestLadoAPI_SelfWatchSettings(t *testing.T) {
	svc := newFakeLadoSelfWatch()
	srv := newLadoTestServer(t, httpd.APIDeps{LadoSelfWatch: svc})

	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/projects/fork/self-watch", "")
	if status != http.StatusOK {
		t.Fatalf("GET = %d %s", status, body)
	}
	got := decodeLadoJSON[controllers.LadoSelfWatchResponse](t, body)
	if svc.gotProject != "fork" || got.ProjectID != "fork" || !got.LadoMode || got.TakenBy != "" || got.Settings.Enabled ||
		len(got.Settings.Sources) != 5 || got.Settings.ErrorMinCount != 3 || got.Settings.WarnMinCount != 20 ||
		got.Settings.AnalysisTimeoutMinutes != 30 || got.Settings.RedactTerms == nil || got.Settings.UpdatedAt != nil ||
		got.Incidents == nil || len(got.Incidents) != 0 {
		t.Fatalf("defaults = %+v", got)
	}
	if strings.Contains(string(body), `"takenBy"`) || strings.Contains(string(body), `"updatedAt"`) {
		t.Fatalf("defaults carry empty optional keys: %s", body)
	}

	body, status, _ = doRequest(t, srv, "PUT", "/api/v1/lado/projects/fork/self-watch", ladoSelfWatchBody(`["daemon_log","ci_flake"]`))
	if status != http.StatusOK {
		t.Fatalf("PUT = %d %s", status, body)
	}
	in := svc.gotInput
	if svc.updates != 1 || !in.Enabled || len(in.Sources) != 2 || in.Sources[1] != domain.LadoSelfSourceCIFlake ||
		in.Repository != "github:acme/fork" || !in.AutoPlan || in.AutoPlanDailyCap != 2 || len(in.RedactTerms) != 1 {
		t.Fatalf("input = %+v", in)
	}
	got = decodeLadoJSON[controllers.LadoSelfWatchResponse](t, body)
	if !got.Settings.Enabled || len(got.Settings.Sources) != 2 || got.Settings.UpdatedAt == nil || got.Settings.RedactTerms[0] != "Acme" {
		t.Fatalf("PUT response = %+v", got)
	}

	// The view's incidents and today's counts.
	held := ladoSelfIncident(8)
	held.State, held.Held, held.AnalysisFailure = domain.LadoSelfIncidentHeld, domain.LadoSelfHoldIssueCap, domain.LadoSelfAnalysisTimedOut
	held.AutoPlanHeld, held.AutoPlanRequestedAt = domain.LadoLogAutoPlanHeldCap, ladoSelfTime
	held.LinkedTaskID, held.DuplicateOf, held.UpstreamCandidate = "lado-task-3", "github:acme/fork#99", true
	svc.view.Incidents = []domain.LadoSelfIncident{ladoSelfIncident(7), held}
	svc.view.Today = domain.LadoSelfWatchToday{Issues: 1, Plans: 2, Analyses: 3}
	svc.view.TakenBy = "other"
	body, _, _ = doRequest(t, srv, "GET", "/api/v1/lado/projects/fork/self-watch", "")
	got = decodeLadoJSON[controllers.LadoSelfWatchResponse](t, body)
	if got.TakenBy != "other" || got.Today != (controllers.LadoSelfWatchTodayResponse{Issues: 1, Plans: 2, Analyses: 3}) || len(got.Incidents) != 2 {
		t.Fatalf("view = %+v", got)
	}
	first, second := got.Incidents[0], got.Incidents[1]
	if first.ID != 7 || first.Source != "daemon_log" || first.Level != "error" || first.Count != 4 || first.CycleCount != 3 ||
		first.State != "collecting" || first.Held != "" || first.AutoPlanRequestedAt != nil ||
		len(first.AffectedSessions) != 1 || len(first.AffectedTasks) != 1 || !first.FirstSeenAt.Equal(ladoSelfTime) {
		t.Fatalf("first incident = %+v", first)
	}
	if second.State != "held" || second.Held != "issue_cap" || second.AnalysisFailure != "timed_out" || second.AutoPlanHeld != "cap" ||
		second.AutoPlanRequestedAt == nil || second.LinkedTaskID != "lado-task-3" || second.DuplicateOf != "github:acme/fork#99" || !second.UpstreamCandidate {
		t.Fatalf("second incident = %+v", second)
	}
	for _, leak := range []string{"fp-secret-fingerprint", "sample line", "192.0.2.7", "secret analysis text", `"held":""`, `"taskId":""`} {
		if strings.Contains(string(body), leak) {
			t.Fatalf("response carries %q: %s", leak, body)
		}
	}
}

// A refused setting is 400 LADO_SELF_WATCH_INVALID naming its field and
// never reaches the service; the service's own errors get their codes.
func TestLadoAPI_SelfWatchSettingsErrors(t *testing.T) {
	svc := newFakeLadoSelfWatch()
	srv := newLadoTestServer(t, httpd.APIDeps{LadoSelfWatch: svc})
	for _, tc := range []struct{ name, body, field string }{
		{"unknown source", ladoSelfWatchBody(`["journald"]`), "sources[0]"},
		{"repeated source", ladoSelfWatchBody(`["daemon_log","daemon_log"]`), "sources[1]"},
		{"error count", strings.Replace(ladoSelfWatchBody(`[]`), `"errorMinCount":3`, `"errorMinCount":0`, 1), "errorMinCount"},
		{"timeout", strings.Replace(ladoSelfWatchBody(`[]`), `"analysisTimeoutMinutes":30`, `"analysisTimeoutMinutes":200`, 1), "analysisTimeoutMinutes"},
		{"short term", strings.Replace(ladoSelfWatchBody(`[]`), `["Acme"]`, `["A"]`, 1), "redactTerms[0]"},
	} {
		body, status, _ := doRequest(t, srv, "PUT", "/api/v1/lado/projects/fork/self-watch", tc.body)
		apiErr := ladoSelfError(t, body)
		if status != http.StatusBadRequest || apiErr.Code != "LADO_SELF_WATCH_INVALID" || apiErr.Details["field"] != tc.field {
			t.Fatalf("%s = %d %s", tc.name, status, body)
		}
	}
	if svc.updates != 0 {
		t.Fatalf("the service saw %d refused inputs", svc.updates)
	}

	// Another project has it on: 409 naming that project.
	svc.err = domain.ErrLadoSelfWatchTaken
	svc.view.TakenBy = "other"
	body, status, _ := doRequest(t, srv, "PUT", "/api/v1/lado/projects/fork/self-watch", ladoSelfWatchBody(`["daemon_log"]`))
	if apiErr := ladoSelfError(t, body); status != http.StatusConflict || apiErr.Code != "LADO_SELF_WATCH_TAKEN" || apiErr.Details["projectId"] != "other" {
		t.Fatalf("taken = %d %s", status, body)
	}

	// The service's own invalid error (a repository not of the project).
	svc.err = &domain.LadoSelfWatchInvalidError{Field: "repository", Message: "프로젝트의 저장소가 아닙니다"}
	body, status, _ = doRequest(t, srv, "PUT", "/api/v1/lado/projects/fork/self-watch", ladoSelfWatchBody(`["daemon_log"]`))
	if apiErr := ladoSelfError(t, body); status != http.StatusBadRequest || apiErr.Code != "LADO_SELF_WATCH_INVALID" || apiErr.Details["field"] != "repository" {
		t.Fatalf("repository = %d %s", status, body)
	}

	svc.err = apierr.NotFound("PROJECT_NOT_FOUND", "Unknown project")
	body, status, _ = doRequest(t, srv, "GET", "/api/v1/lado/projects/nope/self-watch", "")
	if apiErr := ladoSelfError(t, body); status != http.StatusNotFound || apiErr.Code != "PROJECT_NOT_FOUND" {
		t.Fatalf("unknown project = %d %s", status, body)
	}

	svc.err = errors.New("database is broken")
	body, status, _ = doRequest(t, srv, "GET", "/api/v1/lado/projects/fork/self-watch", "")
	if apiErr := ladoSelfError(t, body); status != http.StatusInternalServerError || apiErr.Code != "LADO_SELF_WATCH_FAILED" {
		t.Fatalf("failure = %d %s", status, body)
	}
}

// Ignoring reaches the service with the project and incident; a bad or
// unknown incident is 404.
func TestLadoAPI_SelfWatchIgnore(t *testing.T) {
	svc := newFakeLadoSelfWatch()
	srv := newLadoTestServer(t, httpd.APIDeps{LadoSelfWatch: svc})

	body, status, _ := doRequest(t, srv, "POST", "/api/v1/lado/projects/fork/self-watch/incidents/7/ignore", `{"ignored":true}`)
	if status != http.StatusOK {
		t.Fatalf("ignore = %d %s", status, body)
	}
	got := decodeLadoJSON[controllers.LadoSelfIncidentResponse](t, body)
	if svc.gotProject != "fork" || svc.gotIncident != 7 || !svc.gotIgnored || got.ID != 7 || !got.Ignored {
		t.Fatalf("ignore = %+v (%s %d %v)", got, svc.gotProject, svc.gotIncident, svc.gotIgnored)
	}

	for _, path := range []string{"0", "x", "-3"} {
		body, status, _ = doRequest(t, srv, "POST", "/api/v1/lado/projects/fork/self-watch/incidents/"+path+"/ignore", `{"ignored":true}`)
		if apiErr := ladoSelfError(t, body); status != http.StatusNotFound || apiErr.Code != "LADO_SELF_INCIDENT_NOT_FOUND" {
			t.Fatalf("incident %q = %d %s", path, status, body)
		}
	}
	svc.err = domain.ErrLadoSelfIncidentNotFound
	body, status, _ = doRequest(t, srv, "POST", "/api/v1/lado/projects/fork/self-watch/incidents/9/ignore", `{"ignored":false}`)
	if apiErr := ladoSelfError(t, body); status != http.StatusNotFound || apiErr.Code != "LADO_SELF_INCIDENT_NOT_FOUND" {
		t.Fatalf("unknown incident = %d %s", status, body)
	}
}

// A report reaches the service with its session and raw content; a report
// that does not parse, names another incident or has no session is 400
// LADO_SELF_REPORT_INVALID before the service, and the service's refusals
// keep their codes.
func TestLadoAPI_SelfWatchReport(t *testing.T) {
	svc := newFakeLadoSelfWatch()
	srv := newLadoTestServer(t, httpd.APIDeps{LadoSelfWatch: svc})
	request := func(session, content string) string {
		raw, err := json.Marshal(controllers.SubmitLadoSelfAnalysisReportRequest{SessionID: session, Content: content})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}

	body, status, _ := doRequest(t, srv, "POST", "/api/v1/lado/self-watch/incidents/7/report", request("s-analyst", ladoSelfReportContent))
	if status != http.StatusOK {
		t.Fatalf("report = %d %s", status, body)
	}
	got := decodeLadoJSON[controllers.LadoSelfIncidentResponse](t, body)
	if svc.reports != 1 || svc.gotIncident != 7 || svc.gotSession != "s-analyst" || svc.gotContent != ladoSelfReportContent ||
		got.State != "filed" || got.IssueRef != "github:acme/fork#200" || got.TaskID != "lado-task-1" {
		t.Fatalf("report = %+v", got)
	}

	for _, tc := range []struct{ name, session, content, field string }{
		{"no session", "", ladoSelfReportContent, "sessionId"},
		{"no front matter", "s-analyst", "## 원인 후보\n1. x\n", "content"},
		{"other incident", "s-analyst", strings.Replace(ladoSelfReportContent, "incident: 7", "incident: 8", 1), "incident"},
		{"no causes", "s-analyst", strings.Replace(ladoSelfReportContent, "## 원인 후보\n1. 재연결 조회가 표 전체를 훑는다 — 근거: `backend/internal/service/chat/x.go:12`\n", "", 1), "body"},
	} {
		body, status, _ := doRequest(t, srv, "POST", "/api/v1/lado/self-watch/incidents/7/report", request(tc.session, tc.content))
		apiErr := ladoSelfError(t, body)
		if status != http.StatusBadRequest || apiErr.Code != "LADO_SELF_REPORT_INVALID" || apiErr.Details["field"] != tc.field {
			t.Fatalf("%s = %d %s", tc.name, status, body)
		}
	}
	if svc.reports != 1 {
		t.Fatalf("the service saw %d reports", svc.reports)
	}

	for _, tc := range []struct {
		name   string
		err    error
		status int
		code   string
		field  string
	}{
		{"outside candidates", &domain.LadoSelfWatchInvalidError{Field: "duplicate_of", Message: "후보 목록에 없습니다"}, http.StatusBadRequest, "LADO_SELF_REPORT_INVALID", "duplicate_of"},
		{"not the analysis", domain.ErrLadoSelfIncidentChanged, http.StatusConflict, "LADO_SELF_ANALYSIS_CLOSED", ""},
		{"service closed", apierr.Conflict("LADO_SELF_ANALYSIS_CLOSED", "closed", nil), http.StatusConflict, "LADO_SELF_ANALYSIS_CLOSED", ""},
		{"unknown", domain.ErrLadoSelfIncidentNotFound, http.StatusNotFound, "LADO_SELF_INCIDENT_NOT_FOUND", ""},
	} {
		svc.reportErr = tc.err
		body, status, _ := doRequest(t, srv, "POST", "/api/v1/lado/self-watch/incidents/7/report", request("s-analyst", ladoSelfReportContent))
		apiErr := ladoSelfError(t, body)
		if field, _ := apiErr.Details["field"].(string); status != tc.status || apiErr.Code != tc.code || field != tc.field {
			t.Fatalf("%s = %d %s", tc.name, status, body)
		}
	}

	body, status, _ = doRequest(t, srv, "POST", "/api/v1/lado/self-watch/incidents/0/report", request("s-analyst", ladoSelfReportContent))
	if apiErr := ladoSelfError(t, body); status != http.StatusNotFound || apiErr.Code != "LADO_SELF_INCIDENT_NOT_FOUND" {
		t.Fatalf("incident 0 = %d %s", status, body)
	}
}

// Without a service the routes stay mounted and answer 501.
func TestLadoAPI_SelfWatchNotImplemented(t *testing.T) {
	srv := newLadoTestServer(t, httpd.APIDeps{})
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/api/v1/lado/projects/fork/self-watch", ""},
		{"PUT", "/api/v1/lado/projects/fork/self-watch", ladoSelfWatchBody(`["daemon_log"]`)},
		{"POST", "/api/v1/lado/projects/fork/self-watch/incidents/7/ignore", `{"ignored":true}`},
		{"POST", "/api/v1/lado/self-watch/incidents/7/report", `{"sessionId":"s","content":"x"}`},
	} {
		if body, status, _ := doRequest(t, srv, tc.method, tc.path, tc.body); status != http.StatusNotImplemented {
			t.Fatalf("%s %s = %d %s", tc.method, tc.path, status, body)
		}
	}
}
