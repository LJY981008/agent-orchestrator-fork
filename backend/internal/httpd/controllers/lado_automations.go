package controllers

// LADO fork: how an AO automation runs in a project in LADO mode (issue
// #135). The access is lowered (read_only, writes) without a presence proof
// and raised to worker (#164) only with the desktop app's proof
// (automation.access on the automation id); the extra allowances of the
// automation's read-only sessions change only with the desktop app's proof
// (automation.allowances on the automation id). The reports LADO closed the
// automation's runs with are listed (#164).

import (
	"context"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoautomation"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
)

// LadoAutomationService reads and changes automations' LADO settings
// (*ladoautomation.Service). It returns apierr errors: 404
// AUTOMATION_NOT_FOUND, 400 LADO_AUTOMATION_ACCESS_INVALID and
// LADO_AUTOMATION_ALLOWANCES_INVALID{problems}, 409
// LADO_AUTOMATION_ALLOWANCES_CHANGED{allowancesSha256}, 403
// LADO_PRESENCE_REQUIRED and LADO_PRESENCE_REPLAYED. SetAllowances runs the
// presence check only when the list changes, SetAccess only when it raises
// the access to worker.
type LadoAutomationService interface {
	Access(ctx context.Context, id domain.AutomationID) (ladoautomation.View, error)
	SetAccess(ctx context.Context, id domain.AutomationID, access domain.LadoAutomationAccess,
		presence func(action, subject string) (domain.LadoPresenceProof, error)) (ladoautomation.View, error)
	RunReports(ctx context.Context, id domain.AutomationID, limit int) ([]domain.LadoAutomationRunReport, error)
	SetAllowances(ctx context.Context, id domain.AutomationID, list []domain.LadoAutomationAllowance, base string,
		presence func(action, subject string) (domain.LadoPresenceProof, error)) (ladoautomation.View, error)
}

// LadoAutomationsController serves the automation LADO settings routes.
type LadoAutomationsController struct {
	Svc LadoAutomationService
	// Presence checks the proof of an allowance change or a change to worker
	// access; nil refuses it with 403 LADO_PRESENCE_UNAVAILABLE.
	Presence LadoPresence
}

const (
	ladoAutomationAccessPath     = "/api/v1/lado/automations/{automationId}/access"
	ladoAutomationAllowancesPath = "/api/v1/lado/automations/{automationId}/allowances"
	ladoAutomationRunReportsPath = "/api/v1/lado/automations/{automationId}/run-reports"
	// maxLadoAutomationBody fits 20 allowances of 512 characters each,
	// escaped.
	maxLadoAutomationBody = 32 << 10
)

// Register mounts the routes.
func (c *LadoAutomationsController) Register(r chi.Router) {
	r.Get("/lado/automations/{automationId}/access", c.getAccess)
	r.Put("/lado/automations/{automationId}/access", c.putAccess)
	r.Put("/lado/automations/{automationId}/allowances", c.putAllowances)
	r.Get("/lado/automations/{automationId}/run-reports", c.listRunReports)
}

func (c *LadoAutomationsController) getAccess(w http.ResponseWriter, r *http.Request) {
	if c.Svc == nil {
		apispec.NotImplemented(w, r, "GET", ladoAutomationAccessPath)
		return
	}
	view, err := c.Svc.Access(r.Context(), ladoAutomationID(r))
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoAutomationAccessResponse(view))
}

func (c *LadoAutomationsController) putAccess(w http.ResponseWriter, r *http.Request) {
	if c.Svc == nil {
		apispec.NotImplemented(w, r, "PUT", ladoAutomationAccessPath)
		return
	}
	body, ok := readLadoPresenceBody(w, r, maxLadoAutomationBody)
	if !ok {
		return
	}
	var req UpdateLadoAutomationAccessRequest
	if !decodeLadoBytes(w, r, body, &req) {
		return
	}
	view, err := c.Svc.SetAccess(r.Context(), ladoAutomationID(r), domain.LadoAutomationAccess(req.Access), c.presenceCheck(r, body))
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoAutomationAccessResponse(view))
}

func (c *LadoAutomationsController) putAllowances(w http.ResponseWriter, r *http.Request) {
	if c.Svc == nil {
		apispec.NotImplemented(w, r, "PUT", ladoAutomationAllowancesPath)
		return
	}
	// The change needs a presence proof over these exact bytes.
	body, ok := readLadoPresenceBody(w, r, maxLadoAutomationBody)
	if !ok {
		return
	}
	var req UpdateLadoAutomationAllowancesRequest
	if !decodeLadoBytes(w, r, body, &req) {
		return
	}
	list := make([]domain.LadoAutomationAllowance, len(req.Allowances))
	for i, item := range req.Allowances {
		list[i] = domain.LadoAutomationAllowance{Kind: domain.LadoAutomationAllowanceKind(item.Kind), Value: item.Value}
	}
	view, err := c.Svc.SetAllowances(r.Context(), ladoAutomationID(r), list, req.AllowancesBase, c.presenceCheck(r, body))
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoAutomationAccessResponse(view))
}

// presenceCheck returns the check the service runs when the list changes.
func (c *LadoAutomationsController) presenceCheck(r *http.Request, body []byte) func(action, subject string) (domain.LadoPresenceProof, error) {
	return func(action, subject string) (domain.LadoPresenceProof, error) {
		if c.Presence == nil {
			return domain.LadoPresenceProof{}, apierr.Forbidden("LADO_PRESENCE_UNAVAILABLE", "Changing an automation's allowances or raising it to worker access needs the AO desktop app.")
		}
		return c.Presence.Verify(r.Header.Get(ladopresence.Header), r.Method, r.URL.EscapedPath(), body, action, subject)
	}
}

func (c *LadoAutomationsController) listRunReports(w http.ResponseWriter, r *http.Request) {
	if c.Svc == nil {
		apispec.NotImplemented(w, r, "GET", ladoAutomationRunReportsPath)
		return
	}
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > ladoautomation.MaxRunReportsLimit {
			envelope.WriteError(w, r, apierr.Invalid("INVALID_LIMIT", "limit must be between 1 and 200", map[string]any{"limit": raw}))
			return
		}
		limit = parsed
	}
	reports, err := c.Svc.RunReports(r.Context(), ladoAutomationID(r), limit)
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	items := make([]LadoAutomationRunReportBody, len(reports))
	for i, report := range reports {
		items[i] = LadoAutomationRunReportBody{
			RunID: string(report.RunID), SessionID: string(report.SessionID), ReportID: report.ReportID,
			State: string(report.State), Note: report.Note,
			ReportedAt: report.ReportedAt.UTC(), SettledAt: report.SettledAt.UTC(),
		}
	}
	envelope.WriteJSON(w, http.StatusOK, LadoAutomationRunReportsResponse{Items: items})
}

func ladoAutomationID(r *http.Request) domain.AutomationID {
	return domain.AutomationID(chi.URLParam(r, "automationId"))
}

func ladoAutomationAccessResponse(view ladoautomation.View) LadoAutomationAccessResponse {
	allowances := make([]LadoAutomationAllowanceBody, len(view.Allowances))
	for i, item := range view.Allowances {
		allowances[i] = LadoAutomationAllowanceBody{Kind: string(item.Kind), Value: item.Value}
	}
	return LadoAutomationAccessResponse{
		AutomationID:     string(view.AutomationID),
		Name:             view.Name,
		ProjectID:        string(view.ProjectID),
		LadoMode:         view.LadoMode,
		Access:           string(view.Access),
		Allowances:       allowances,
		AllowancesSha256: view.AllowancesSHA256,
	}
}
