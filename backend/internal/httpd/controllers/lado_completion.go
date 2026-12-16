package controllers

// LADO fork: the completion check routes (issue #122,
// docs/LJY-PRD/adr/0016-completion-check.md). A separate model judges each
// done report of a run against its plan's conditions. The routes read the
// settings, the stats and a task's checks, take a judge's verdict, and take
// the developer's acceptance and rating.
//
// They find their services by optional interfaces on the task service
// (*ladotask.Service) and the usage service (*ladousage.Service), as the
// timings routes do, so the API's deps stay as they are. Without them a
// route answers 501. Changing the settings and accepting a session's work
// weaken the completion gate, so both read their body whole and hand the
// service a presence check over exactly those bytes.

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladousage"
)

// LadoCompletionService keeps the completion checks and settings
// (*ladotask.Service).
type LadoCompletionService interface {
	CompletionSettings(ctx context.Context) (domain.LadoCompletionSettings, error)
	SetCompletionSettings(ctx context.Context, next domain.LadoCompletionSettings, presence ladotask.PresenceCheck) (domain.LadoCompletionSettings, error)
	CompletionChecks(ctx context.Context, taskID domain.LadoTaskID) ([]domain.LadoCompletionCheck, error)
	SubmitCompletionVerdict(ctx context.Context, id domain.LadoCompletionCheckID, sessionID domain.SessionID, content string) (domain.LadoCompletionCheck, error)
	AcceptCompletionCheck(ctx context.Context, id domain.LadoCompletionCheckID, presence ladotask.PresenceCheck) (domain.LadoCompletionCheck, error)
	RateCompletionCheck(ctx context.Context, id domain.LadoCompletionCheckID, rating domain.LadoCompletionRating) (domain.LadoCompletionCheck, error)
}

// LadoCompletionStatsService adds up the completion checks of a period with
// their judges' cost (*ladousage.Service).
type LadoCompletionStatsService interface {
	CompletionStats(ctx context.Context, since time.Time) (domain.LadoCompletionStats, error)
}

var (
	_ LadoCompletionService      = (*ladotask.Service)(nil)
	_ LadoCompletionStatsService = (*ladousage.Service)(nil)
)

const (
	ladoCompletionSettingsPath   = "/api/v1/lado/completion-settings"
	ladoCompletionStatsPath      = "/api/v1/lado/completion-stats"
	ladoTaskCompletionChecksPath = "/api/v1/lado/tasks/{taskId}/completion-checks"
	ladoCompletionVerdictPath    = "/api/v1/lado/completion-checks/{checkId}/verdict"
	ladoCompletionAcceptPath     = "/api/v1/lado/completion-checks/{checkId}/accept"
	ladoCompletionRatingPath     = "/api/v1/lado/completion-checks/{checkId}/rating"
	// maxLadoCompletionVerdictBody fits a verdict at its limit
	// (domain.LadoCompletionVerdictMaxBytes) escaped in JSON.
	maxLadoCompletionVerdictBody = 8 * domain.LadoCompletionVerdictMaxBytes
	// maxLadoCompletionSmallBody bounds the settings, acceptance and rating
	// bodies.
	maxLadoCompletionSmallBody = 4 << 10
)

func (c *LadoController) registerCompletion(r chi.Router) {
	r.Get("/lado/completion-settings", c.getCompletionSettings)
	r.Put("/lado/completion-settings", c.putCompletionSettings)
	r.Get("/lado/completion-stats", c.getCompletionStats)
	r.Get("/lado/tasks/{taskId}/completion-checks", c.listCompletionChecks)
	r.Post("/lado/completion-checks/{checkId}/verdict", c.submitCompletionVerdict)
	r.Post("/lado/completion-checks/{checkId}/accept", c.acceptCompletionCheck)
	r.Post("/lado/completion-checks/{checkId}/rating", c.rateCompletionCheck)
}

func (c *LadoController) completionService() (LadoCompletionService, bool) {
	if c.Tasks == nil {
		return nil, false
	}
	svc, ok := c.Tasks.(LadoCompletionService)
	return svc, ok
}

func (c *LadoController) completionStatsService() (LadoCompletionStatsService, bool) {
	if c.Usage == nil {
		return nil, false
	}
	svc, ok := c.Usage.(LadoCompletionStatsService)
	return svc, ok
}

func ladoCompletionCheckID(r *http.Request) domain.LadoCompletionCheckID {
	return domain.LadoCompletionCheckID(chi.URLParam(r, "checkId"))
}

func (c *LadoController) getCompletionSettings(w http.ResponseWriter, r *http.Request) {
	svc, ok := c.completionService()
	if !ok {
		apispec.NotImplemented(w, r, "GET", ladoCompletionSettingsPath)
		return
	}
	settings, err := svc.CompletionSettings(r.Context())
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoCompletionSettingsResponse(settings, time.Now()))
}

func (c *LadoController) putCompletionSettings(w http.ResponseWriter, r *http.Request) {
	svc, ok := c.completionService()
	if !ok {
		apispec.NotImplemented(w, r, "PUT", ladoCompletionSettingsPath)
		return
	}
	// Every change needs a presence proof over these exact bytes.
	body, ok := readLadoPresenceBody(w, r, maxLadoCompletionSmallBody)
	if !ok {
		return
	}
	var req UpdateLadoCompletionSettingsRequest
	if !decodeLadoBytes(w, r, body, &req) {
		return
	}
	if req.Mode == nil || req.Parts == nil || req.MaxChecks == nil {
		envelope.WriteError(w, r, apierr.Invalid(ladotask.CodeCompletionSettingsInvalid,
			"Send the whole settings: mode, parts and maxChecks.", nil))
		return
	}
	next := domain.LadoCompletionSettings{Mode: domain.LadoCompletionMode(*req.Mode), Parts: *req.Parts, MaxChecks: *req.MaxChecks}
	settings, err := svc.SetCompletionSettings(r.Context(), next, c.presenceCheck(r, body))
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoCompletionSettingsResponse(settings, time.Now()))
}

func (c *LadoController) getCompletionStats(w http.ResponseWriter, r *http.Request) {
	stats, ok := c.completionStatsService()
	if !ok {
		apispec.NotImplemented(w, r, "GET", ladoCompletionStatsPath)
		return
	}
	var since time.Time
	if raw := strings.TrimSpace(r.URL.Query().Get("since")); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			envelope.WriteAPIError(w, r, http.StatusBadRequest, "bad_request", "INVALID_QUERY", "since must be an RFC 3339 time", nil)
			return
		}
		since = parsed.UTC()
	} else {
		// The stats of the current mode: from when it last changed.
		svc, ok := c.completionService()
		if !ok {
			apispec.NotImplemented(w, r, "GET", ladoCompletionStatsPath)
			return
		}
		settings, err := svc.CompletionSettings(r.Context())
		if err != nil {
			envelope.WriteError(w, r, err)
			return
		}
		since = settings.ModeSince
	}
	out, err := stats.CompletionStats(r.Context(), since)
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoCompletionStatsResponse(since, out))
}

func (c *LadoController) listCompletionChecks(w http.ResponseWriter, r *http.Request) {
	svc, ok := c.completionService()
	if !ok {
		apispec.NotImplemented(w, r, "GET", ladoTaskCompletionChecksPath)
		return
	}
	checks, err := svc.CompletionChecks(r.Context(), ladoTaskID(r))
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	resp := LadoCompletionCheckListResponse{Checks: make([]LadoCompletionCheckResponse, 0, len(checks))}
	for _, check := range checks {
		resp.Checks = append(resp.Checks, ladoCompletionCheckResponse(check))
	}
	envelope.WriteJSON(w, http.StatusOK, resp)
}

// submitCompletionVerdict takes a judge's verdict. The service checks that
// the session it names is the check's judge, as the critic's route does.
func (c *LadoController) submitCompletionVerdict(w http.ResponseWriter, r *http.Request) {
	svc, ok := c.completionService()
	if !ok {
		apispec.NotImplemented(w, r, "POST", ladoCompletionVerdictPath)
		return
	}
	var req SubmitLadoCompletionVerdictRequest
	if !decodeLadoBody(w, r, maxLadoCompletionVerdictBody, &req) {
		return
	}
	check, err := svc.SubmitCompletionVerdict(r.Context(), ladoCompletionCheckID(r), domain.SessionID(strings.TrimSpace(req.SessionID)), req.Content)
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoCompletionCheckResponse(check))
}

func (c *LadoController) acceptCompletionCheck(w http.ResponseWriter, r *http.Request) {
	svc, ok := c.completionService()
	if !ok {
		apispec.NotImplemented(w, r, "POST", ladoCompletionAcceptPath)
		return
	}
	// The acceptance needs a presence proof over these exact bytes; the
	// check is in the path the proof signs.
	body, ok := readLadoPresenceBody(w, r, maxLadoCompletionSmallBody)
	if !ok {
		return
	}
	if strings.TrimSpace(string(body)) != "" {
		var req AcceptLadoCompletionCheckRequest
		if !decodeLadoBytes(w, r, body, &req) {
			return
		}
	}
	check, err := svc.AcceptCompletionCheck(r.Context(), ladoCompletionCheckID(r), c.presenceCheck(r, body))
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoCompletionCheckResponse(check))
}

func (c *LadoController) rateCompletionCheck(w http.ResponseWriter, r *http.Request) {
	svc, ok := c.completionService()
	if !ok {
		apispec.NotImplemented(w, r, "POST", ladoCompletionRatingPath)
		return
	}
	var req RateLadoCompletionCheckRequest
	if !decodeLadoBody(w, r, maxLadoCompletionSmallBody, &req) {
		return
	}
	check, err := svc.RateCompletionCheck(r.Context(), ladoCompletionCheckID(r), domain.LadoCompletionRating(req.Rating))
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoCompletionCheckResponse(check))
}

func ladoCompletionSettingsResponse(s domain.LadoCompletionSettings, now time.Time) LadoCompletionSettingsResponse {
	resp := LadoCompletionSettingsResponse{
		Mode: string(s.Mode), Parts: s.Parts, MaxChecks: s.MaxChecks, ModeSince: s.ModeSince.UTC(),
		ObservationDue: s.ObservationDue(now),
	}
	if s.Mode == domain.LadoCompletionObserve && !s.ModeSince.IsZero() {
		ends := s.ModeSince.Add(domain.LadoCompletionObservation).UTC()
		resp.ObservationEndsAt = &ends
	}
	return resp
}

// ladoCompletionRole names the execution role a check judges; a single run's
// role is empty in the domain.
func ladoCompletionRole(role string) string {
	if role == domain.LadoRoleSingle {
		return "single"
	}
	return role
}

func ladoCompletionCheckResponse(c domain.LadoCompletionCheck) LadoCompletionCheckResponse {
	resp := LadoCompletionCheckResponse{
		ID: string(c.ID), TaskID: string(c.TaskID), ExecutionSessionID: string(c.ExecutionSessionID),
		ReportID: c.ReportID, ReportedAt: c.ReportedAt.UTC(), Mode: string(c.Mode),
		Role: ladoCompletionRole(c.Role), PartID: c.PartID,
		Heads:      make([]LadoCompletionHeadResponse, 0, len(c.Heads)),
		Dirty:      ladoOrEmptyStrings(c.Dirty),
		Conditions: make([]LadoCompletionConditionResponse, 0, len(c.Conditions)),
		State:      string(c.State), Result: string(c.Result), Summary: c.Summary,
		Missing:        make([]LadoCompletionMissingResponse, 0, len(c.Missing)),
		Escalation:     string(c.Escalation),
		JudgeSessionID: string(c.JudgeSessionID),
		JudgeSessions:  make([]string, 0, len(c.JudgeSessions)),
		JudgeModel:     c.JudgeModel, JudgeEffort: c.JudgeEffort, Attempts: c.Attempts,
		Rating:    string(c.Rating),
		CreatedAt: c.CreatedAt.UTC(),
		StartedAt: ladoOptionalUTC(c.StartedAt),
		JudgedAt:  ladoOptionalUTC(c.JudgedAt),
	}
	repos := make([]string, 0, len(c.Heads))
	for repo := range c.Heads {
		repos = append(repos, repo)
	}
	slices.Sort(repos)
	for _, repo := range repos {
		resp.Heads = append(resp.Heads, LadoCompletionHeadResponse{Repo: repo, SHA: c.Heads[repo]})
	}
	for _, cond := range c.Conditions {
		resp.Conditions = append(resp.Conditions, LadoCompletionConditionResponse{ID: cond.ID, Kind: string(cond.Kind), Text: cond.Text})
	}
	for _, m := range c.Missing {
		resp.Missing = append(resp.Missing, LadoCompletionMissingResponse{ID: m.ID, Reason: m.Reason})
	}
	for _, id := range c.JudgeSessions {
		resp.JudgeSessions = append(resp.JudgeSessions, string(id))
	}
	if !c.StartedAt.IsZero() && !c.JudgedAt.IsZero() && !c.JudgedAt.Before(c.StartedAt) {
		resp.JudgeMs = c.JudgedAt.Sub(c.StartedAt).Milliseconds()
	}
	return resp
}

func ladoCompletionStatsResponse(since time.Time, s domain.LadoCompletionStats) LadoCompletionStatsResponse {
	resp := LadoCompletionStatsResponse{
		Since: since.UTC(), Checks: s.Checks, Judged: s.Judged, Complete: s.Complete, Incomplete: s.Incomplete,
		ByState: make([]LadoCompletionStateCountResponse, 0, len(domain.LadoCompletionStates)),
		Agree:   s.Agree, Disagree: s.Disagree, IncompleteAgree: s.IncompleteAgree,
		IncompleteDisagree: s.IncompleteDisagree, IncompleteUnrated: s.IncompleteUnrated,
		JudgeMedianMs: s.JudgeMedian.Milliseconds(), JudgeMaxMs: s.JudgeMax.Milliseconds(),
		CostNanos: s.CostNanos, PricedChecks: s.PricedChecks, CostAverageNanos: s.CostAverageNanos,
	}
	for _, state := range domain.LadoCompletionStates {
		resp.ByState = append(resp.ByState, LadoCompletionStateCountResponse{State: string(state), Count: s.ByState[state]})
	}
	return resp
}
