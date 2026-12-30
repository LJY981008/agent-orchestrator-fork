package controllers

// LADO fork: the rule change proposal routes (issue #125, HAR-006 in
// docs/LJY-PRD/HARNESS.md §8). A periodic run turns review comments and
// verification failures that repeat across tasks into pending proposals; the
// developer approves one, possibly changed, and only then the rule service
// creates or archives a rule. Like the rest of /api/v1/lado, the routes serve
// the loopback listener only.

import (
	"context"
	"net/http"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
)

// LadoRuleProposalService serves the rule change proposals
// (ladoproposal.Service). It uses domain types only.
//
// Settings answers the defaults (off) until settings were saved; SetSettings
// validates and saves them, recording enabledAt the first time they are
// turned on. List answers the proposals newest first, each with its impact
// read again. Runs answers the runs newest first. RequestRun starts a run
// over one project, scheduled runs on or off, and answers it running; while
// a run of the project is running it answers that run. Approve applies a
// pending proposal through the rule service with the developer's changes and
// answers it approved; an issue proposal it files as an issue instead, or
// files again when retry is set and its filing was interrupted. Reject
// answers it rejected.
//
// It returns apierr errors as they are (409
// LADO_RULE_PROPOSAL_NEEDS_REJUDGE for a proposal without a failure case,
// 400 LADO_RULE_ISSUE_* for an issue body it refuses, 503
// LADO_RULE_ISSUE_UNAVAILABLE without a task service), or the domain's:
// ErrLadoRuleProposalNotFound (404), ErrLadoRuleProposalDecided,
// ErrLadoRuleProposalStale and ErrLadoRuleProposalLimit (409),
// ErrLadoRuleProposalInvalid and ErrLadoRuleProposalSettingsInvalid (400),
// each under its LADO_RULE_PROPOSAL code.
type LadoRuleProposalService interface {
	Settings(ctx context.Context) (domain.LadoRuleProposalSettings, error)
	SetSettings(ctx context.Context, settings domain.LadoRuleProposalSettings) (domain.LadoRuleProposalSettings, error)
	List(ctx context.Context, filter domain.LadoRuleProposalFilter) ([]domain.LadoRuleProposalView, error)
	Runs(ctx context.Context, project domain.ProjectID) ([]domain.LadoRuleProposalRun, error)
	RequestRun(ctx context.Context, project domain.ProjectID) (domain.LadoRuleProposalRun, error)
	Approve(ctx context.Context, id domain.LadoRuleProposalID, approval domain.LadoRuleProposalApproval) (domain.LadoRuleProposal, error)
	Reject(ctx context.Context, id domain.LadoRuleProposalID, reason string) (domain.LadoRuleProposal, error)
}

const (
	ladoRuleProposalsPath        = "/api/v1/lado/rule-proposals"
	ladoRuleProposalSettingsPath = ladoRuleProposalsPath + "/settings"
	ladoRuleProposalRunsPath     = ladoRuleProposalsPath + "/runs"
	ladoRuleProposalApprovePath  = ladoRuleProposalsPath + "/{proposalId}/approve"
	ladoRuleProposalRejectPath   = ladoRuleProposalsPath + "/{proposalId}/reject"
	// maxLadoRuleProposalBody fits an approval's instruction of 2000
	// characters, every one escaped.
	maxLadoRuleProposalBody = 32 << 10
)

func (c *LadoController) registerRuleProposals(r chi.Router) {
	r.Get("/lado/rule-proposals/settings", c.getRuleProposalSettings)
	r.Put("/lado/rule-proposals/settings", c.putRuleProposalSettings)
	r.Get("/lado/rule-proposals", c.listRuleProposals)
	r.Get("/lado/rule-proposals/runs", c.listRuleProposalRuns)
	r.Post("/lado/rule-proposals/runs", c.requestRuleProposalRun)
	r.Post("/lado/rule-proposals/{proposalId}/approve", c.approveRuleProposal)
	r.Post("/lado/rule-proposals/{proposalId}/reject", c.rejectRuleProposal)
}

func (c *LadoController) getRuleProposalSettings(w http.ResponseWriter, r *http.Request) {
	if c.RuleProposals == nil {
		apispec.NotImplemented(w, r, http.MethodGet, ladoRuleProposalSettingsPath)
		return
	}
	settings, err := c.RuleProposals.Settings(r.Context())
	if err != nil {
		writeLadoRuleProposalError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoRuleProposalSettingsResponse(settings))
}

func (c *LadoController) putRuleProposalSettings(w http.ResponseWriter, r *http.Request) {
	if c.RuleProposals == nil {
		apispec.NotImplemented(w, r, http.MethodPut, ladoRuleProposalSettingsPath)
		return
	}
	var req UpdateLadoRuleProposalSettingsRequest
	if !decodeLadoBody(w, r, maxLadoRuleProposalBody, &req) {
		return
	}
	settings := domain.LadoRuleProposalSettings{
		Enabled:         req.Enabled,
		IntervalHours:   req.IntervalHours,
		WindowDays:      req.WindowDays,
		MaxCandidates:   req.MaxCandidates,
		MaxInputKiB:     req.MaxInputKiB,
		MaxRunsPerDay:   req.MaxRunsPerDay,
		RetireAfterDays: req.RetireAfterDays,
	}
	if err := settings.Validate(); err != nil {
		writeLadoRuleProposalError(w, r, err)
		return
	}
	saved, err := c.RuleProposals.SetSettings(r.Context(), settings)
	if err != nil {
		writeLadoRuleProposalError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoRuleProposalSettingsResponse(saved))
}

func (c *LadoController) listRuleProposals(w http.ResponseWriter, r *http.Request) {
	if c.RuleProposals == nil {
		apispec.NotImplemented(w, r, http.MethodGet, ladoRuleProposalsPath)
		return
	}
	query := r.URL.Query()
	filter := domain.LadoRuleProposalFilter{
		State:     domain.LadoRuleProposalState(query.Get("state")),
		ProjectID: domain.ProjectID(query.Get("projectId")),
	}
	if filter.State != "" && !filter.State.Valid() {
		writeLadoRuleProposalInvalid(w, r, "state", "state is pending, approved, rejected or stale")
		return
	}
	views, err := c.RuleProposals.List(r.Context(), filter)
	if err != nil {
		writeLadoRuleProposalError(w, r, err)
		return
	}
	resp := LadoRuleProposalListResponse{Proposals: make([]LadoRuleProposalResponse, 0, len(views))}
	for _, v := range views {
		resp.Proposals = append(resp.Proposals, ladoRuleProposalResponse(v))
	}
	envelope.WriteJSON(w, http.StatusOK, resp)
}

func (c *LadoController) listRuleProposalRuns(w http.ResponseWriter, r *http.Request) {
	if c.RuleProposals == nil {
		apispec.NotImplemented(w, r, http.MethodGet, ladoRuleProposalRunsPath)
		return
	}
	runs, err := c.RuleProposals.Runs(r.Context(), domain.ProjectID(r.URL.Query().Get("projectId")))
	if err != nil {
		writeLadoRuleProposalError(w, r, err)
		return
	}
	resp := LadoRuleProposalRunListResponse{Runs: make([]LadoRuleProposalRunResponse, 0, len(runs))}
	for _, run := range runs {
		resp.Runs = append(resp.Runs, ladoRuleProposalRunResponse(run))
	}
	envelope.WriteJSON(w, http.StatusOK, resp)
}

func (c *LadoController) requestRuleProposalRun(w http.ResponseWriter, r *http.Request) {
	if c.RuleProposals == nil {
		apispec.NotImplemented(w, r, http.MethodPost, ladoRuleProposalRunsPath)
		return
	}
	var req RequestLadoRuleProposalRunRequest
	if !decodeLadoBody(w, r, maxLadoRuleProposalBody, &req) {
		return
	}
	if req.ProjectID == "" {
		writeLadoRuleProposalInvalid(w, r, "projectId", "projectId names the project to run over")
		return
	}
	run, err := c.RuleProposals.RequestRun(r.Context(), domain.ProjectID(req.ProjectID))
	if err != nil {
		writeLadoRuleProposalError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusAccepted, ladoRuleProposalRunResponse(run))
}

func (c *LadoController) approveRuleProposal(w http.ResponseWriter, r *http.Request) {
	if c.RuleProposals == nil {
		apispec.NotImplemented(w, r, http.MethodPost, ladoRuleProposalApprovePath)
		return
	}
	var req ApproveLadoRuleProposalRequest
	if !decodeLadoBody(w, r, maxLadoRuleProposalBody, &req) {
		return
	}
	approval := domain.LadoRuleProposalApproval{
		Name: req.Name, Category: req.Category, Instruction: req.Instruction, Scope: domain.LadoRuleScope(req.Scope),
		Retry: req.Retry,
	}
	if in := req.Issue; in != nil {
		approval.Issue = &domain.LadoRuleIssueApproval{
			Title: in.Title, Body: in.Body, ProjectID: domain.ProjectID(in.ProjectID), Repository: in.Repository,
		}
	}
	if err := approval.Validate(); err != nil {
		writeLadoRuleProposalInvalid(w, r, "scope", "scope is project or global")
		return
	}
	proposal, err := c.RuleProposals.Approve(r.Context(), ladoRuleProposalID(r), approval)
	if err != nil {
		writeLadoRuleProposalError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoRuleProposalResponse(domain.LadoRuleProposalView{LadoRuleProposal: proposal}))
}

func (c *LadoController) rejectRuleProposal(w http.ResponseWriter, r *http.Request) {
	if c.RuleProposals == nil {
		apispec.NotImplemented(w, r, http.MethodPost, ladoRuleProposalRejectPath)
		return
	}
	var req RejectLadoRuleProposalRequest
	if !decodeLadoBody(w, r, maxLadoRuleProposalBody, &req) {
		return
	}
	if utf8.RuneCountInString(req.Reason) > domain.LadoRuleDecisionReasonMax {
		writeLadoRuleProposalInvalid(w, r, "reason", "reason is at most 500 characters")
		return
	}
	proposal, err := c.RuleProposals.Reject(r.Context(), ladoRuleProposalID(r), req.Reason)
	if err != nil {
		writeLadoRuleProposalError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoRuleProposalResponse(domain.LadoRuleProposalView{LadoRuleProposal: proposal}))
}

func ladoRuleProposalID(r *http.Request) domain.LadoRuleProposalID {
	return domain.LadoRuleProposalID(chi.URLParam(r, "proposalId"))
}

// writeLadoRuleProposalInvalid refuses a request field with 400
// LADO_RULE_PROPOSAL_INVALID.
func writeLadoRuleProposalInvalid(w http.ResponseWriter, r *http.Request, field, message string) {
	envelope.WriteAPIError(w, r, http.StatusBadRequest, "bad_request", domain.LadoRuleProposalInvalidCode, message, map[string]any{"field": field})
}

// writeLadoRuleProposalError writes the service's apierr errors as they are
// (the rule service's, such as LADO_RULE_CHANGED, among them), and gives the
// domain's proposal errors their codes.
func writeLadoRuleProposalError(w http.ResponseWriter, r *http.Request, err error) {
	var apiErr *apierr.Error
	if errors.As(err, &apiErr) {
		envelope.WriteError(w, r, err)
		return
	}
	switch {
	case errors.Is(err, domain.ErrLadoRuleProposalNotFound):
		envelope.WriteAPIError(w, r, http.StatusNotFound, "not_found", domain.LadoRuleProposalNotFoundCode, "No rule proposal has this id", nil)
	case errors.Is(err, domain.ErrLadoRuleProposalDecided):
		envelope.WriteAPIError(w, r, http.StatusConflict, "conflict", domain.LadoRuleProposalDecidedCode, "The rule proposal is already decided", nil)
	case errors.Is(err, domain.ErrLadoRuleProposalStale):
		envelope.WriteAPIError(w, r, http.StatusConflict, "conflict", domain.LadoRuleProposalStaleCode, "The target rule changed since the proposal was made", nil)
	case errors.Is(err, domain.ErrLadoRuleProposalLimit):
		envelope.WriteAPIError(w, r, http.StatusConflict, "conflict", domain.LadoRuleProposalLimitCode, "The daily limit of rule proposal runs is reached", nil)
	case errors.Is(err, domain.ErrLadoRuleProposalSettingsInvalid):
		envelope.WriteAPIError(w, r, http.StatusBadRequest, "bad_request", domain.LadoRuleProposalSettingsInvalidCode, err.Error(), nil)
	case errors.Is(err, domain.ErrLadoRuleProposalInvalid):
		envelope.WriteAPIError(w, r, http.StatusBadRequest, "bad_request", domain.LadoRuleProposalInvalidCode, err.Error(), nil)
	default:
		envelope.WriteError(w, r, err)
	}
}
