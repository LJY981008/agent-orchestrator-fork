package controllers

// LADO fork: the skill proposal routes (issue #237, a follow-up of #236). A
// run groups a project's merged tasks, skill notes and knowledge notes, and
// keeps what an agent proposes and a critique keeps as pending proposals to
// make or fix a project skill. The developer approves or rejects one; an
// approval files an issue in the project's repository and requests its plan.
// Like the rest of /api/v1/lado, the routes serve the loopback listener only.
//
// The routes are a thin layer over LadoSkillProposalService
// (service/ladoskillproposal).

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
)

// LadoSkillProposalService serves the skill proposals of a project
// (ladoskillproposal.Service). It uses domain types only.
//
// View answers the project's settings (the defaults, off, without a stored
// row), whether LADO can propose skills for it, its proposals (pending first,
// then the latest decided, at most 50) and its latest 10 runs. SetSettings
// saves the settings of settings.ProjectID and answers them saved. RequestRun
// starts a run by hand, scheduled runs on or off, and answers it running;
// while a run of the project is running it answers that run. Approve files
// the issue of a pending proposal (retry: of an interrupted approval) and
// answers the proposal; Reject closes a pending or interrupted proposal.
// A proposal of another project is ErrLadoSkillProposalNotFound.
//
// It returns the domain's errors, each written under its code:
// ErrLadoSkillProposalSettings (400), ErrLadoSkillProposalNotFound (404),
// ErrLadoSkillProposalDecided, ErrLadoSkillProposalStale,
// ErrLadoSkillProposalInterrupted, ErrLadoSkillProposalDailyLimit,
// ErrLadoSkillProposalUnsupported and ErrLadoSkillUpkeepOpen (409). An
// *apierr.Error, such as the task service's, is written as it is; anything
// else is 500 LADO_SKILL_PROPOSAL_FAILED.
type LadoSkillProposalService interface {
	View(ctx context.Context, project domain.ProjectID) (domain.LadoSkillProposalsView, error)
	SetSettings(ctx context.Context, s domain.LadoSkillProposalSettings) (domain.LadoSkillProposalSettings, error)
	RequestRun(ctx context.Context, project domain.ProjectID) (domain.LadoSkillProposalRun, error)
	Approve(ctx context.Context, project domain.ProjectID, id domain.LadoSkillProposalID, retry bool) (domain.LadoSkillProposal, error)
	Reject(ctx context.Context, project domain.ProjectID, id domain.LadoSkillProposalID, reason string) (domain.LadoSkillProposal, error)
}

// LadoSkillProposalsController serves the skill proposal routes.
type LadoSkillProposalsController struct {
	// Service runs and decides the proposals; nil answers 501.
	Service LadoSkillProposalService
	// Log records failures; nil discards them.
	Log *slog.Logger
}

const (
	ladoSkillProposalsPath        = "/api/v1/lado/projects/{projectId}/skill-proposals"
	ladoSkillProposalSettingsPath = ladoSkillProposalsPath + "/settings"
	ladoSkillProposalRunsPath     = ladoSkillProposalsPath + "/runs"
	ladoSkillProposalApprovePath  = ladoSkillProposalsPath + "/{proposalId}/approve"
	ladoSkillProposalRejectPath   = ladoSkillProposalsPath + "/{proposalId}/reject"
	// maxLadoSkillProposalBody fits a reject reason of 500 characters, every
	// one escaped.
	maxLadoSkillProposalBody = 16 << 10
)

// Register mounts the routes.
func (c *LadoSkillProposalsController) Register(r chi.Router) {
	r.Get("/lado/projects/{projectId}/skill-proposals", c.view)
	r.Put("/lado/projects/{projectId}/skill-proposals/settings", c.setSettings)
	r.Post("/lado/projects/{projectId}/skill-proposals/runs", c.requestRun)
	r.Post("/lado/projects/{projectId}/skill-proposals/{proposalId}/approve", c.approve)
	r.Post("/lado/projects/{projectId}/skill-proposals/{proposalId}/reject", c.reject)
}

func (c *LadoSkillProposalsController) view(w http.ResponseWriter, r *http.Request) {
	if c.Service == nil {
		apispec.NotImplemented(w, r, http.MethodGet, ladoSkillProposalsPath)
		return
	}
	project := ladoProjectID(r)
	view, err := c.Service.View(r.Context(), project)
	if err != nil {
		c.writeError(w, r, "read a project's skill proposals", project, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoSkillProposalsResponse(view))
}

func (c *LadoSkillProposalsController) setSettings(w http.ResponseWriter, r *http.Request) {
	if c.Service == nil {
		apispec.NotImplemented(w, r, http.MethodPut, ladoSkillProposalSettingsPath)
		return
	}
	var req LadoSkillProposalSettingsRequest
	if !decodeLadoBody(w, r, maxLadoSkillProposalBody, &req) {
		return
	}
	project := ladoProjectID(r)
	settings := domain.LadoSkillProposalSettings{
		ProjectID:     project,
		Enabled:       req.Enabled,
		WindowDays:    req.WindowDays,
		MinTasks:      req.MinTasks,
		MinReports:    req.MinReports,
		MinNotes:      req.MinNotes,
		MaxProposals:  req.MaxProposals,
		IntervalHours: req.IntervalHours,
		MaxRunsPerDay: req.MaxRunsPerDay,
		MaxInputKiB:   req.MaxInputKiB,
	}
	if err := settings.Validate(); err != nil {
		c.writeError(w, r, "save a project's skill proposal settings", project, err)
		return
	}
	saved, err := c.Service.SetSettings(r.Context(), settings)
	if err != nil {
		c.writeError(w, r, "save a project's skill proposal settings", project, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoSkillProposalSettingsResponse(saved))
}

func (c *LadoSkillProposalsController) requestRun(w http.ResponseWriter, r *http.Request) {
	if c.Service == nil {
		apispec.NotImplemented(w, r, http.MethodPost, ladoSkillProposalRunsPath)
		return
	}
	project := ladoProjectID(r)
	run, err := c.Service.RequestRun(r.Context(), project)
	if err != nil {
		c.writeError(w, r, "start a skill proposal run", project, err)
		return
	}
	envelope.WriteJSON(w, http.StatusAccepted, ladoSkillProposalRunResponse(run))
}

func (c *LadoSkillProposalsController) approve(w http.ResponseWriter, r *http.Request) {
	if c.Service == nil {
		apispec.NotImplemented(w, r, http.MethodPost, ladoSkillProposalApprovePath)
		return
	}
	// The body is optional: none approves without retry.
	var req LadoSkillProposalApproveRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxLadoSkillProposalBody)
	if err := decodeJSONStrict(r, &req); err != nil && !errors.Is(err, io.EOF) {
		envelope.WriteAPIError(w, r, http.StatusBadRequest, "bad_request", "INVALID_JSON", "Invalid JSON body", nil)
		return
	}
	project := ladoProjectID(r)
	proposal, err := c.Service.Approve(r.Context(), project, ladoSkillProposalID(r), req.Retry)
	if err != nil {
		c.writeError(w, r, "approve a skill proposal", project, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoSkillProposalResponse(proposal))
}

func (c *LadoSkillProposalsController) reject(w http.ResponseWriter, r *http.Request) {
	if c.Service == nil {
		apispec.NotImplemented(w, r, http.MethodPost, ladoSkillProposalRejectPath)
		return
	}
	var req LadoSkillProposalRejectRequest
	if !decodeLadoBody(w, r, maxLadoSkillProposalBody, &req) {
		return
	}
	if utf8.RuneCountInString(req.Reason) > domain.LadoSkillProposalRejectReasonMax {
		envelope.WriteAPIError(w, r, http.StatusBadRequest, "bad_request", "INVALID_REQUEST",
			"reason is at most 500 characters", map[string]any{"field": "reason"})
		return
	}
	project := ladoProjectID(r)
	proposal, err := c.Service.Reject(r.Context(), project, ladoSkillProposalID(r), req.Reason)
	if err != nil {
		c.writeError(w, r, "reject a skill proposal", project, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoSkillProposalResponse(proposal))
}

func ladoSkillProposalID(r *http.Request) domain.LadoSkillProposalID {
	return domain.LadoSkillProposalID(chi.URLParam(r, "proposalId"))
}

// writeError gives the domain's errors their codes, writes any other
// *apierr.Error (the task service's among them) as it is, and anything else as
// 500 LADO_SKILL_PROPOSAL_FAILED.
func (c *LadoSkillProposalsController) writeError(w http.ResponseWriter, r *http.Request, what string, project domain.ProjectID, err error) {
	conflict := func(code, message string) {
		envelope.WriteAPIError(w, r, http.StatusConflict, "conflict", code, message, nil)
	}
	switch {
	case errors.Is(err, domain.ErrLadoSkillProposalSettings):
		envelope.WriteAPIError(w, r, http.StatusBadRequest, "bad_request", domain.LadoSkillProposalSettingsInvalidCode, err.Error(), nil)
	case errors.Is(err, domain.ErrLadoSkillProposalNotFound):
		envelope.WriteAPIError(w, r, http.StatusNotFound, "not_found", domain.LadoSkillProposalNotFoundCode, "The project has no skill proposal with this id", nil)
	case errors.Is(err, domain.ErrLadoSkillProposalDecided):
		conflict(domain.LadoSkillProposalDecidedCode, "The skill proposal is already decided")
	case errors.Is(err, domain.ErrLadoSkillProposalStale):
		conflict(domain.LadoSkillProposalStaleCode, "The skill proposal's notes changed, so it was closed")
	case errors.Is(err, domain.ErrLadoSkillProposalInterrupted):
		conflict(domain.LadoSkillProposalInterruptedCode, "The approval was interrupted; check the board and the repository for its issue, then retry or reject it")
	case errors.Is(err, domain.ErrLadoSkillProposalDailyLimit):
		conflict(domain.LadoSkillProposalDailyLimitCode, "The runs of the last 24 hours reached maxRunsPerDay")
	case errors.Is(err, domain.ErrLadoSkillProposalUnsupported):
		conflict(domain.LadoSkillProposalUnsupportedCode, "LADO cannot list this project's skills, so it does not propose skills for it")
	case errors.Is(err, domain.ErrLadoSkillUpkeepOpen):
		conflict(CodeLadoSkillUpkeepOpen, "A skill upkeep task is already open; finish or cancel it first")
	default:
		var apiErr *apierr.Error
		if errors.As(err, &apiErr) {
			envelope.WriteError(w, r, err)
			return
		}
		if c.Log != nil {
			c.Log.Warn("LADO skill proposal route failed", "action", what, "project", string(project), "error", err)
		}
		envelope.WriteErrorWithCode(w, r, err, "LADO_SKILL_PROPOSAL_FAILED", "Skill proposal failed")
	}
}

func ladoSkillProposalsResponse(view domain.LadoSkillProposalsView) LadoSkillProposalsResponse {
	resp := LadoSkillProposalsResponse{
		Supported: view.Supported,
		Settings:  ladoSkillProposalSettingsResponse(view.Settings),
		Proposals: make([]LadoSkillProposalResponse, 0, len(view.Proposals)),
		Runs:      make([]LadoSkillProposalRunResponse, 0, len(view.Runs)),
	}
	for _, p := range view.Proposals {
		resp.Proposals = append(resp.Proposals, ladoSkillProposalResponse(p))
	}
	for _, run := range view.Runs {
		resp.Runs = append(resp.Runs, ladoSkillProposalRunResponse(run))
	}
	return resp
}

func ladoSkillProposalSettingsResponse(s domain.LadoSkillProposalSettings) LadoSkillProposalSettingsResponse {
	return LadoSkillProposalSettingsResponse{
		ProjectID:     string(s.ProjectID),
		Enabled:       s.Enabled,
		WindowDays:    s.WindowDays,
		MinTasks:      s.MinTasks,
		MinReports:    s.MinReports,
		MinNotes:      s.MinNotes,
		MaxProposals:  s.MaxProposals,
		IntervalHours: s.IntervalHours,
		MaxRunsPerDay: s.MaxRunsPerDay,
		MaxInputKiB:   s.MaxInputKiB,
		UpdatedAt:     ladoSkillTime(s.UpdatedAt),
	}
}

func ladoSkillProposalResponse(p domain.LadoSkillProposal) LadoSkillProposalResponse {
	evidence := make([]LadoSkillSignalBody, 0, len(p.Evidence))
	for _, s := range p.Evidence {
		evidence = append(evidence, LadoSkillSignalBody{Kind: string(s.Kind), Ref: s.Ref, Title: s.Title})
	}
	outline := p.Outline
	if outline == nil {
		outline = []string{}
	}
	folders := p.Folders
	if folders == nil {
		folders = []string{}
	}
	return LadoSkillProposalResponse{
		ID:              string(p.ID),
		ProjectID:       string(p.ProjectID),
		RunID:           string(p.RunID),
		Kind:            string(p.Kind),
		State:           string(p.State),
		TargetKey:       p.TargetKey,
		Skill:           p.Skill,
		Repo:            p.Repo,
		OtherRepos:      p.OtherRepos,
		Title:           p.Title,
		Feature:         p.Feature,
		Reason:          p.Reason,
		Outline:         outline,
		Folders:         folders,
		Evidence:        evidence,
		SignalCount:     len(p.Signals),
		RejectReason:    p.RejectReason,
		FilingState:     string(p.FilingState),
		TaskID:          string(p.TaskID),
		IssueRef:        p.IssueRef,
		PlanRequestedAt: ladoSkillTime(p.PlanRequestedAt),
		PlanAttempts:    p.PlanAttempts,
		PlanError:       p.PlanError,
		CreatedAt:       p.CreatedAt.UTC(),
		DecidedAt:       ladoSkillTime(p.DecidedAt),
		DecidedBy:       p.DecidedBy,
	}
}

func ladoSkillProposalRunResponse(run domain.LadoSkillProposalRun) LadoSkillProposalRunResponse {
	return LadoSkillProposalRunResponse{
		ID:            string(run.ID),
		ProjectID:     string(run.ProjectID),
		Trigger:       string(run.Trigger),
		State:         string(run.State),
		Reason:        run.Reason,
		SignalsSHA256: run.SignalsSHA256,
		Truncated:     run.Truncated,
		Groups:        run.Groups,
		Calls:         run.Calls,
		Proposed:      run.Proposed,
		StartedAt:     run.StartedAt.UTC(),
		FinishedAt:    ladoSkillTime(run.FinishedAt),
	}
}
