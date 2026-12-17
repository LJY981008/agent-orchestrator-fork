package controllers

// LADO fork: the self-watch routes (issue #170). LADO groups its own
// failures into incidents of one project, a read-only session analyses an
// incident and reports here, and LADO files the report as an issue. The
// responses never carry an incident's samples or analysis text.

import (
	"context"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
)

// LadoSelfWatchService serves self-watch (*ladoselfwatch.Service). It may
// return apierr errors, which are written as they are, or the domain's own:
// *domain.LadoSelfWatchInvalidError (400, details field),
// domain.ErrLadoSelfWatchTaken (409), domain.ErrLadoSelfIncidentNotFound
// (404) and, from SubmitReport, domain.ErrLadoSelfIncidentChanged (409
// LADO_SELF_ANALYSIS_CLOSED). An unknown project is apierr 404
// PROJECT_NOT_FOUND; any other failure is 500 LADO_SELF_WATCH_FAILED.
type LadoSelfWatchService interface {
	// View is a project's settings (the defaults before it saved any), what
	// self-watch did in the last 24 hours and its incidents.
	View(ctx context.Context, project domain.ProjectID) (domain.LadoSelfWatchView, error)
	// UpdateSettings validates and saves a project's settings and returns
	// the new view.
	UpdateSettings(ctx context.Context, project domain.ProjectID, in domain.LadoSelfWatchInput) (domain.LadoSelfWatchView, error)
	// SetIgnored ignores an incident of the project or takes it back.
	SetIgnored(ctx context.Context, project domain.ProjectID, id domain.LadoSelfIncidentID, ignored bool) (domain.LadoSelfIncident, error)
	// SubmitReport takes an analysis session's report (the raw content,
	// which it parses itself) on the incident the session analyses, and
	// files or links the incident.
	SubmitReport(ctx context.Context, id domain.LadoSelfIncidentID, session domain.SessionID, content string) (domain.LadoSelfIncident, error)
}

const (
	ladoSelfWatchPath       = "/api/v1/lado/projects/{projectId}/self-watch"
	ladoSelfWatchIgnorePath = "/api/v1/lado/projects/{projectId}/self-watch/incidents/{incidentId}/ignore"
	ladoSelfWatchReportPath = "/api/v1/lado/self-watch/incidents/{incidentId}/report"
	// maxLadoSelfWatchBody fits fifty redact terms of 100 characters,
	// escaped.
	maxLadoSelfWatchBody = 64 << 10
	// maxLadoSelfReportBody fits a report body of
	// domain.LadoSelfReportBodyMaxBytes with its front matter, escaped.
	maxLadoSelfReportBody = 256 << 10

	ladoSelfWatchInvalidCode  = "LADO_SELF_WATCH_INVALID"
	ladoSelfReportInvalidCode = "LADO_SELF_REPORT_INVALID"
)

func (c *LadoController) registerSelfWatch(r chi.Router) {
	r.Get("/lado/projects/{projectId}/self-watch", c.getSelfWatch)
	r.Put("/lado/projects/{projectId}/self-watch", c.putSelfWatch)
	r.Post("/lado/projects/{projectId}/self-watch/incidents/{incidentId}/ignore", c.ignoreSelfIncident)
	r.Post("/lado/self-watch/incidents/{incidentId}/report", c.submitSelfReport)
}

func (c *LadoController) getSelfWatch(w http.ResponseWriter, r *http.Request) {
	if c.SelfWatch == nil {
		apispec.NotImplemented(w, r, "GET", ladoSelfWatchPath)
		return
	}
	view, err := c.SelfWatch.View(r.Context(), ladoProjectID(r))
	if err != nil {
		c.writeLadoSelfWatchError(w, r, err, ladoSelfWatchInvalidCode)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoSelfWatchResponse(ladoProjectID(r), view))
}

func (c *LadoController) putSelfWatch(w http.ResponseWriter, r *http.Request) {
	if c.SelfWatch == nil {
		apispec.NotImplemented(w, r, "PUT", ladoSelfWatchPath)
		return
	}
	var req UpdateLadoSelfWatchRequest
	if !decodeLadoBody(w, r, maxLadoSelfWatchBody, &req) {
		return
	}
	in := ladoSelfWatchInput(req)
	// The service validates too; refusing here keeps a bad value from
	// reaching it at all.
	if err := domain.ValidateLadoSelfWatchInput(in); err != nil {
		c.writeLadoSelfWatchError(w, r, err, ladoSelfWatchInvalidCode)
		return
	}
	project := ladoProjectID(r)
	view, err := c.SelfWatch.UpdateSettings(r.Context(), project, in)
	if err != nil {
		c.writeLadoSelfWatchError(w, r, err, ladoSelfWatchInvalidCode)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoSelfWatchResponse(project, view))
}

func (c *LadoController) ignoreSelfIncident(w http.ResponseWriter, r *http.Request) {
	if c.SelfWatch == nil {
		apispec.NotImplemented(w, r, "POST", ladoSelfWatchIgnorePath)
		return
	}
	id, ok := ladoSelfIncidentID(r)
	if !ok {
		writeLadoSelfIncidentNotFound(w, r)
		return
	}
	var req SetLadoSelfIncidentIgnoredRequest
	if !decodeLadoBody(w, r, maxLadoSmallBody, &req) {
		return
	}
	incident, err := c.SelfWatch.SetIgnored(r.Context(), ladoProjectID(r), id, req.Ignored)
	if err != nil {
		c.writeLadoSelfWatchError(w, r, err, ladoSelfWatchInvalidCode)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoSelfIncidentResponse(incident))
}

func (c *LadoController) submitSelfReport(w http.ResponseWriter, r *http.Request) {
	if c.SelfWatch == nil {
		apispec.NotImplemented(w, r, "POST", ladoSelfWatchReportPath)
		return
	}
	id, ok := ladoSelfIncidentID(r)
	if !ok {
		writeLadoSelfIncidentNotFound(w, r)
		return
	}
	var req SubmitLadoSelfAnalysisReportRequest
	if !decodeLadoBody(w, r, maxLadoSelfReportBody, &req) {
		return
	}
	if req.SessionID == "" {
		writeLadoSelfInvalid(w, r, ladoSelfReportInvalidCode, "sessionId", "보고하는 분석 세션 id(AO_SESSION_ID)가 없습니다")
		return
	}
	// A report that does not parse, or names another incident, never
	// reaches the service; the service parses it again and checks it
	// against the incident.
	report, err := domain.ParseLadoSelfAnalysisReport(req.Content)
	if err != nil {
		c.writeLadoSelfWatchError(w, r, err, ladoSelfReportInvalidCode)
		return
	}
	if report.Incident != id {
		writeLadoSelfInvalid(w, r, ladoSelfReportInvalidCode, "incident",
			"보고서의 incident "+report.Incident.String()+" 가 사건 "+id.String()+" 과 다릅니다")
		return
	}
	incident, err := c.SelfWatch.SubmitReport(r.Context(), id, domain.SessionID(req.SessionID), req.Content)
	if err != nil {
		c.writeLadoSelfWatchError(w, r, err, ladoSelfReportInvalidCode)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoSelfIncidentResponse(incident))
}

// ladoSelfIncidentID reads the incidentId path parameter; false when it is
// not a positive integer.
func ladoSelfIncidentID(r *http.Request) (domain.LadoSelfIncidentID, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "incidentId"), 10, 64)
	if err != nil || id < 1 {
		return 0, false
	}
	return domain.LadoSelfIncidentID(id), true
}

func ladoSelfWatchInput(req UpdateLadoSelfWatchRequest) domain.LadoSelfWatchInput {
	sources := make([]domain.LadoSelfWatchSource, 0, len(req.Sources))
	for _, s := range req.Sources {
		sources = append(sources, domain.LadoSelfWatchSource(s))
	}
	return domain.LadoSelfWatchInput{
		Enabled:                req.Enabled,
		Sources:                sources,
		Repository:             req.Repository,
		ErrorMinCount:          req.ErrorMinCount,
		WarnMinCount:           req.WarnMinCount,
		DailyIssueCap:          req.DailyIssueCap,
		AutoPlan:               req.AutoPlan,
		AutoPlanDailyCap:       req.AutoPlanDailyCap,
		AnalysisDailyCap:       req.AnalysisDailyCap,
		AnalysisTimeoutMinutes: req.AnalysisTimeoutMinutes,
		RedactTerms:            ladoNonNilStrings(req.RedactTerms),
	}
}

// writeLadoSelfWatchError writes the service's apierr error as it is and
// gives the domain's own errors their codes. invalidCode is the 400 code of
// the route: LADO_SELF_WATCH_INVALID for settings, LADO_SELF_REPORT_INVALID
// for a report.
func (c *LadoController) writeLadoSelfWatchError(w http.ResponseWriter, r *http.Request, err error, invalidCode string) {
	var invalid *domain.LadoSelfWatchInvalidError
	switch {
	case errors.As(err, &invalid):
		writeLadoSelfInvalid(w, r, invalidCode, invalid.Field, invalid.Message)
	case errors.Is(err, domain.ErrLadoSelfIncidentNotFound):
		writeLadoSelfIncidentNotFound(w, r)
	case errors.Is(err, domain.ErrLadoSelfWatchTaken):
		envelope.WriteAPIError(w, r, http.StatusConflict, "conflict", "LADO_SELF_WATCH_TAKEN",
			"Self-watch is on in another project", c.ladoSelfWatchTakenDetails(r))
	case invalidCode == ladoSelfReportInvalidCode && errors.Is(err, domain.ErrLadoSelfIncidentChanged):
		envelope.WriteAPIError(w, r, http.StatusConflict, "conflict", "LADO_SELF_ANALYSIS_CLOSED",
			"The session is not the incident's running analysis", nil)
	default:
		envelope.WriteErrorWithCode(w, r, err, "LADO_SELF_WATCH_FAILED", "Self-watch failed")
	}
}

// ladoSelfWatchTakenDetails names the project that has self-watch on, read
// from the view; nil when the view does not tell.
func (c *LadoController) ladoSelfWatchTakenDetails(r *http.Request) map[string]any {
	view, err := c.SelfWatch.View(r.Context(), ladoProjectID(r))
	if err != nil || view.TakenBy == "" {
		return nil
	}
	return map[string]any{"projectId": string(view.TakenBy)}
}

func writeLadoSelfInvalid(w http.ResponseWriter, r *http.Request, code, field, message string) {
	envelope.WriteAPIError(w, r, http.StatusBadRequest, "bad_request", code, message, map[string]any{"field": field})
}

func writeLadoSelfIncidentNotFound(w http.ResponseWriter, r *http.Request) {
	envelope.WriteAPIError(w, r, http.StatusNotFound, "not_found", "LADO_SELF_INCIDENT_NOT_FOUND", "Unknown self-watch incident", nil)
}

// ladoSelfWatchResponse is the view as the app reads it. project fills the
// id when the settings were never saved and carry none.
func ladoSelfWatchResponse(project domain.ProjectID, view domain.LadoSelfWatchView) LadoSelfWatchResponse {
	s := view.Settings
	if s.ProjectID != "" {
		project = s.ProjectID
	}
	sources := make([]string, 0, len(s.Sources))
	for _, src := range s.Sources {
		sources = append(sources, string(src))
	}
	resp := LadoSelfWatchResponse{
		ProjectID: string(project),
		LadoMode:  view.LadoMode,
		TakenBy:   string(view.TakenBy),
		Settings: LadoSelfWatchSettingsResponse{
			Enabled:                s.Enabled,
			Sources:                sources,
			Repository:             s.Repository,
			ErrorMinCount:          s.ErrorMinCount,
			WarnMinCount:           s.WarnMinCount,
			DailyIssueCap:          s.DailyIssueCap,
			AutoPlan:               s.AutoPlan,
			AutoPlanDailyCap:       s.AutoPlanDailyCap,
			AnalysisDailyCap:       s.AnalysisDailyCap,
			AnalysisTimeoutMinutes: s.AnalysisTimeoutMinutes,
			RedactTerms:            ladoNonNilStrings(s.RedactTerms),
			UpdatedAt:              ladoOptionalUTC(s.UpdatedAt),
		},
		Today: LadoSelfWatchTodayResponse{
			Issues:   view.Today.Issues,
			Plans:    view.Today.Plans,
			Analyses: view.Today.Analyses,
		},
		Incidents: make([]LadoSelfIncidentResponse, 0, len(view.Incidents)),
	}
	for _, incident := range view.Incidents {
		resp.Incidents = append(resp.Incidents, ladoSelfIncidentResponse(incident))
	}
	return resp
}

// ladoSelfIncidentResponse leaves out the samples, the analysis text and
// the duplicate candidates: the filed issue carries what it needs, redacted.
func ladoSelfIncidentResponse(in domain.LadoSelfIncident) LadoSelfIncidentResponse {
	sessions := make([]string, 0, len(in.AffectedSessions))
	for _, s := range in.AffectedSessions {
		sessions = append(sessions, string(s))
	}
	tasks := make([]string, 0, len(in.AffectedTasks))
	for _, t := range in.AffectedTasks {
		tasks = append(tasks, string(t))
	}
	return LadoSelfIncidentResponse{
		ID:                  int64(in.ID),
		Source:              string(in.Source),
		Level:               string(in.Level),
		Kind:                in.Kind,
		Location:            in.Location,
		Count:               in.Count,
		CycleCount:          in.CycleCount,
		FirstSeenAt:         in.FirstSeenAt.UTC(),
		LastSeenAt:          in.LastSeenAt.UTC(),
		State:               string(in.State),
		Held:                string(in.Held),
		AnalysisAttempts:    in.AnalysisAttempts,
		AnalysisSessionID:   string(in.AnalysisSessionID),
		AnalysisFailure:     in.AnalysisFailure,
		UpstreamCandidate:   in.UpstreamCandidate,
		TaskID:              string(in.TaskID),
		IssueRef:            string(in.IssueRef),
		PreviousIssueRef:    string(in.PreviousIssueRef),
		LinkedTaskID:        string(in.LinkedTaskID),
		DuplicateOf:         string(in.DuplicateOf),
		AutoPlanRequestedAt: ladoOptionalUTC(in.AutoPlanRequestedAt),
		AutoPlanHeld:        string(in.AutoPlanHeld),
		Ignored:             in.Ignored,
		AffectedSessions:    sessions,
		AffectedTasks:       tasks,
	}
}
