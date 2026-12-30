package controllers

// LADO fork: LADO's project settings routes (docs/LJY-PRD/TDD.md §13).

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoproject"
)

// LadoProjectService is the controller-facing LADO project settings contract.
type LadoProjectService interface {
	Settings(ctx context.Context, projectID domain.ProjectID) (domain.LadoProjectSettings, error)
	UpdateSettings(ctx context.Context, projectID domain.ProjectID, in ladoproject.UpdateInput) (domain.LadoProjectSettings, error)
}

// LadoController owns the /api/v1/lado routes. A nil service answers 501, so
// the routes stay mounted for the route/spec parity test.
type LadoController struct {
	Projects    LadoProjectService
	Connections LadoConnectionService
	Tasks       LadoTaskService
	Rules       LadoRuleService
	Queue       LadoQueueService
	Setup       LadoSetupService
	Verify      LadoVerifyService
	Chrome      LadoClaudeChromeService
	// Usage adds up what tasks' sessions spent (issue #42).
	Usage LadoUsageService
	// Watch serves the worker watch settings and alerts (issue #42).
	Watch LadoWatchService
	// Compact tells a project's compact window and the settings that turn
	// auto-compact off, for the effective view (issue #42). Nil leaves the
	// view's compact fields at the default window without warnings.
	Compact LadoCompactService
	// Knowledge is the projects' knowledge store (issue #24).
	Knowledge LadoKnowledgeService
	// Presence checks the human-presence proofs approval routes need. Nil
	// refuses every such route.
	Presence LadoPresence
	// Relay relays a developer's instruction from an orchestrator to a
	// running worker and lists a task's relays (issue #49).
	Relay LadoRelayService
	// LogWatch is the production log watch of each project (issue #87).
	LogWatch LadoLogWatchService
	// AccountLimits lists the account usage limits LADO holds new workers
	// for and releases one by hand (issue #92).
	AccountLimits LadoAccountLimitService
	// DBChanges ties the production database SQL of a PR to its
	// integration approval (#97).
	DBChanges LadoDBChangeService
	// StageAgents is the model and effort each stage's workers run with
	// (issue #103).
	StageAgents LadoStageAgentService
	// ChatRetention cleans the parts of chats that only pile up (issue #110).
	ChatRetention LadoChatRetentionService
	// RuleProposals turns review comments and verification failures that
	// repeat across tasks into rule proposals the developer decides (issue
	// #125).
	RuleProposals LadoRuleProposalService
	// UpstreamSync is each project's upstream sync setting and periodic
	// check (issue #136).
	UpstreamSync LadoUpstreamSyncService
	// WorkspaceAssets lists the non-repository folders a workspace
	// project's sessions get (issues #22, #137).
	WorkspaceAssets LadoWorkspaceAssetsService
	// Asks is the Ask list of LADO workers' questions (issue #129).
	Asks LadoAskService
	// Bundles are the approval bundles orchestrators propose and the
	// developer approves with one proof (issue #141).
	Bundles LadoBundleService
	// ReviewMetrics computes a project's review and verification metrics
	// (issue #126).
	ReviewMetrics LadoReviewMetricsService
	// SelfWatch groups LADO's own failures into incidents and files them as
	// issues (issue #170).
	SelfWatch LadoSelfWatchService
	// Sessions reads the model and effort a LADO worker session resolved to
	// at spawn, for the execution reads (issue #103). Nil leaves them out.
	Sessions LadoSessionRecordReader
	// PartReviewSubmitter takes a part reviewer's verdict (issue #106).
	PartReviewSubmitter LadoPartReviewSubmitter
	// PartReviews reads a parts run's part reviews for the parts read (issue
	// #106). Nil leaves the parts without their reviews.
	PartReviews LadoPartReviewReader
	Turns       LadoMyTurnService
	// DecisionMetrics measures the developer's decisions (issue #280).
	DecisionMetrics LadoDecisionMetricsService
}

const (
	ladoProjectSettingsPath = "/api/v1/lado/projects/{projectId}/settings"
	// maxLadoSettingsBody fits ten check commands of 2000 characters each,
	// escaped.
	maxLadoSettingsBody = 128 << 10
)

// Register mounts the LADO routes.
func (c *LadoController) Register(r chi.Router) {
	r.Get("/lado/projects/{projectId}/settings", c.getProjectSettings)
	r.Put("/lado/projects/{projectId}/settings", c.putProjectSettings)
	r.Get("/lado/projects/{projectId}/issues", c.listProjectIssues)
	r.Get("/lado/projects/{projectId}/repositories", c.listProjectRepositories)
	r.Get("/lado/projects/{projectId}/usage", c.getProjectUsage)
	r.Get("/lado/projects/{projectId}/review-metrics", c.getReviewMetrics) // LADO fork: review and verification metrics (issue #126)
	r.Post("/lado/connections/check", c.checkConnection)
	r.Post("/lado/connections", c.createConnection)
	r.Get("/lado/credentials", c.listCredentials)
	r.Put("/lado/credentials/{host}", c.storeCredential)
	r.Delete("/lado/credentials/{host}", c.deleteCredential)
	r.Get("/lado/tasks", c.listTasks)
	r.Post("/lado/tasks", c.createTask)
	r.Post("/lado/tasks/imports", c.importTasks)
	r.Get("/lado/tasks/{taskId}", c.getTask)
	r.Patch("/lado/tasks/{taskId}", c.updateTask)
	r.Post("/lado/tasks/{taskId}/cancel", c.cancelTask)
	r.Post("/lado/tasks/{taskId}/plan-requests", c.requestPlan)
	r.Get("/lado/tasks/{taskId}/plans", c.listPlans)
	r.Get("/lado/plans/{revisionId}", c.getPlan)
	r.Post("/lado/plans/{revisionId}/approve", c.approvePlan)
	r.Post("/lado/plan-requests/{requestId}/submit", c.submitPlan)
	r.Post("/lado/plan-requests/{requestId}/critique", c.submitCritique)
	r.Get("/lado/rules", c.listRules)
	r.Post("/lado/rules", c.createRule)
	r.Get("/lado/rules/{ruleId}", c.getRule)
	r.Patch("/lado/rules/{ruleId}", c.updateRule)
	r.Delete("/lado/rules/{ruleId}", c.deleteRule)
	r.Get("/lado/rules/{ruleId}/observations", c.listRuleObservations)
	r.Put("/lado/bindings", c.setBinding)
	r.Get("/lado/effective", c.getEffective)
	r.Get("/lado/queue", c.listQueue)
	r.Get("/lado/executions/{sessionId}", c.getExecution)
	r.Get("/lado/tasks/{taskId}/parts", c.getTaskParts)
	r.Get("/lado/tasks/{taskId}/timings", c.getTaskTimings)
	r.Get("/lado/tasks/{taskId}/usage", c.getTaskUsage)
	r.Get("/lado/timings", c.getTimings)
	r.Get("/lado/dispatch-settings", c.getDispatchSettings)
	r.Put("/lado/dispatch-settings", c.putDispatchSettings)
	r.Get("/lado/claude-chrome", c.getClaudeChrome)
	r.Put("/lado/claude-chrome", c.putClaudeChrome)
	r.Get("/lado/claude-chrome/native-hosts", c.getClaudeChromeNativeHosts)
	r.Get("/lado/sessions/{sessionId}/claude-chrome", c.getSessionClaudeChrome)
	c.registerSetup(r)
	c.registerVerify(r)
	c.registerWatch(r)
	c.registerKnowledge(r)
	c.registerRelay(r)
	c.registerIssueGuard(r)
	c.registerLogWatch(r)
	c.registerAccountLimits(r)
	c.registerDBChanges(r)
	c.registerStageAgents(r)
	c.registerChatRetention(r)
	c.registerRuleProposals(r) // LADO fork: rule change proposals (issue #125)
	c.registerUpstreamSync(r)
	c.registerWorkspaceAssets(r)
	c.registerAsks(r) // LADO fork: the Ask list (issue #129)
	// LADO fork: approval bundles (issue #141).
	c.registerBundles(r)
	c.registerPartReviews(r) // LADO fork: part reviews (issue #106)
	// LADO fork: completion checks (issue #122).
	c.registerCompletion(r)
	// LADO fork: self-watch (issue #170).
	c.registerSelfWatch(r)
	c.registerMyTurn(r)
	c.registerDecisionMetrics(r)
}

func (c *LadoController) getProjectSettings(w http.ResponseWriter, r *http.Request) {
	if c.Projects == nil {
		apispec.NotImplemented(w, r, "GET", ladoProjectSettingsPath)
		return
	}
	settings, err := c.Projects.Settings(r.Context(), ladoProjectID(r))
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoProjectSettingsResponse(settings))
}

func (c *LadoController) putProjectSettings(w http.ResponseWriter, r *http.Request) {
	if c.Projects == nil {
		apispec.NotImplemented(w, r, "PUT", ladoProjectSettingsPath)
		return
	}
	// Turning LADO mode off, changing the check commands and changing the
	// browser roles need a presence proof over these exact bytes.
	body, ok := readLadoPresenceBody(w, r, maxLadoSettingsBody)
	if !ok {
		return
	}
	var req UpdateLadoProjectSettingsRequest
	if !decodeLadoBytes(w, r, body, &req) {
		return
	}
	in := ladoproject.UpdateInput{
		LadoMode:              req.LadoMode,
		MaxConcurrent:         req.MaxConcurrent,
		CheckTimeoutMinutes:   req.CheckTimeoutMinutes,
		CheckCommandsBase:     req.CheckCommandsBase,
		OverlapWait:           req.OverlapWait,
		OverlapIgnore:         req.OverlapIgnore,
		OverlapIgnoreDefaults: req.OverlapIgnoreDefaults,
		Presence:              c.presenceCheck(r, body),
	}
	if req.ReviewStart != nil {
		start := domain.LadoReviewStart(*req.ReviewStart)
		in.ReviewStart = &start
	}
	if req.OrchestratorAutoClear != nil {
		if !ladoAutoClearComplete(body) {
			envelope.WriteError(w, r, apierr.Invalid("LADO_ORCHESTRATOR_AUTO_CLEAR_INVALID",
				"orchestratorAutoClear needs enabled, idleMinutes and contextTokens", nil))
			return
		}
		in.OrchestratorAutoClear = &domain.LadoOrchestratorAutoClear{
			Enabled:       req.OrchestratorAutoClear.Enabled,
			IdleMinutes:   req.OrchestratorAutoClear.IdleMinutes,
			ContextTokens: req.OrchestratorAutoClear.ContextTokens,
		}
	}
	if req.BrowserRoles != nil {
		if !ladoBrowserRolesComplete(body) {
			envelope.WriteError(w, r, apierr.Invalid("LADO_BROWSER_ROLES_INVALID",
				"browserRoles needs single, part and integration", nil))
			return
		}
		roles := domain.NewLadoBrowserRoles(req.BrowserRoles.Single, req.BrowserRoles.Part, req.BrowserRoles.Integration)
		in.BrowserRoles = &roles
	}
	if req.CheckCommands != nil {
		commands := make([]domain.LadoCheckCommand, 0, len(*req.CheckCommands))
		for _, command := range *req.CheckCommands {
			commands = append(commands, domain.LadoCheckCommand{Name: command.Name, Command: command.Command})
		}
		in.CheckCommands = &commands
	}
	settings, err := c.Projects.UpdateSettings(r.Context(), ladoProjectID(r), in)
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoProjectSettingsResponse(settings))
}

// ladoAutoClearComplete says the request's orchestratorAutoClear names all
// three of its fields, so a partial object does not reset the ones it left
// out (#186).
func ladoAutoClearComplete(body []byte) bool {
	var raw struct {
		OrchestratorAutoClear map[string]json.RawMessage `json:"orchestratorAutoClear"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return false
	}
	for _, field := range []string{"enabled", "idleMinutes", "contextTokens"} {
		if value, ok := raw.OrchestratorAutoClear[field]; !ok || string(value) == "null" {
			return false
		}
	}
	return true
}

// ladoBrowserRolesComplete says the request's browserRoles names all three of
// its fields, so a partial object does not turn off the ones it left out
// (#193).
func ladoBrowserRolesComplete(body []byte) bool {
	var raw struct {
		BrowserRoles map[string]json.RawMessage `json:"browserRoles"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return false
	}
	for _, field := range []string{"single", "part", "integration"} {
		if value, ok := raw.BrowserRoles[field]; !ok || string(value) == "null" {
			return false
		}
	}
	return true
}

func ladoProjectID(r *http.Request) domain.ProjectID {
	return domain.ProjectID(chi.URLParam(r, "projectId"))
}

func ladoProjectSettingsResponse(settings domain.LadoProjectSettings) LadoProjectSettingsResponse {
	commands := make([]LadoCheckCommandBody, 0, len(settings.CheckCommands))
	for _, command := range settings.CheckCommands {
		commands = append(commands, LadoCheckCommandBody{Name: command.Name, Command: command.Command})
	}
	return LadoProjectSettingsResponse{
		ProjectID:              string(settings.ProjectID),
		LadoMode:               settings.LadoMode,
		MaxConcurrent:          settings.MaxConcurrent,
		CheckCommands:          commands,
		CheckCommandsSHA256:    domain.LadoCheckCommandsSHA256(settings.CheckCommands),
		CheckTimeoutMinutes:    settings.CheckTimeoutMinutes,
		OverlapWait:            settings.OverlapWait,
		OverlapIgnore:          settings.OverlapIgnoreOrDefault(),
		OverlapIgnoreIsDefault: settings.OverlapIgnore == nil,
		ReviewStart:            string(settings.ReviewStart.OrDefault()),
		OrchestratorAutoClear: LadoOrchestratorAutoClearBody{
			Enabled:       settings.OrchestratorAutoClear.Enabled,
			IdleMinutes:   settings.OrchestratorAutoClear.IdleMinutes,
			ContextTokens: settings.OrchestratorAutoClear.ContextTokens,
		},
		BrowserRoles: LadoBrowserRolesBody{
			Single:      settings.BrowserRoles.Single(),
			Part:        settings.BrowserRoles.Part(),
			Integration: settings.BrowserRoles.Integration(),
		},
	}
}
