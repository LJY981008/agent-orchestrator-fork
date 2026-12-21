// Package ladogate is LADO's worker gate (docs/LJY-PRD/TDD.md §6): in a project
// with LADO mode on, workers start only when LADO dispatches them, and only a
// person or AO itself messages a worker. An execution, the worker LADO
// dispatched, keeps the agent, interface and permission ceiling it was
// approved with, and one LADO stopped for good is not restored. Client
// request ids of the form lado:<entry>/<attempt> are the dispatcher's alone,
// and those of the form lado:plan/<request>/<role>/<attempt> LADO's plan
// workers', which run read-only (docs/LJY-PRD/TDD.md §5.1), as do LADO's
// knowledge gardeners, lado:garden/<project>/<run>/<attempt> (#113),
// LADO's completion judges, lado:judge/<check>/<attempt> (#122), LADO's part
// reviewers, lado:part-review/<review> (#106), and LADO's self-watch
// analysts, lado:selfwatch/<project>/<incident>/<attempt> (#170).
package ladogate

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// Settings reads LADO's per-project settings.
type Settings interface {
	LadoProjectSettings(ctx context.Context, projectID domain.ProjectID) (domain.LadoProjectSettings, error)
}

// Sessions reads the session a message is addressed to.
type Sessions interface {
	GetSession(ctx context.Context, id domain.SessionID) (domain.SessionRecord, bool, error)
}

// Grants reads whether the dispatcher holds a queue entry for an attempt.
type Grants interface {
	LadoDispatchGrant(ctx context.Context, entryID domain.LadoQueueEntryID, attempt int, now time.Time) (domain.LadoDispatchGrant, error)
	// LadoPartSpawnGrant is the grant of a parts run worker's client request
	// id: active only while the dispatcher starts that worker
	// (docs/LJY-PRD/TDD.md §5.4).
	LadoPartSpawnGrant(ctx context.Context, clientRequestID string, now time.Time) (domain.LadoDispatchGrant, error)
	// LadoPartReviewSpawnGrant is the grant of a part reviewer's client
	// request id: active only while a starting part review row asks for it
	// (#106, part_reviewer.go).
	LadoPartReviewSpawnGrant(ctx context.Context, clientRequestID string, now time.Time) (domain.LadoPartReviewGrant, error)
}

// Policies reads what an execution keeps from its rule snapshot, found
// through the client request id its session was started with.
type Policies interface {
	LadoEntryPolicyByClientRequest(ctx context.Context, clientRequestID string) (domain.LadoEntryPolicy, bool, error)
}

// Executions reads LADO's executions and their tasks.
type Executions interface {
	LadoExecution(ctx context.Context, sessionID domain.SessionID) (domain.LadoExecution, bool, error)
	LadoTask(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error)
}

// PlanWorkers reads LADO's plan worker requests and the reviews of their
// drafts.
type PlanWorkers interface {
	LadoPlanRequest(ctx context.Context, id domain.LadoPlanRequestID) (domain.LadoPlanRequest, bool, error)
	LadoPlanCritique(ctx context.Context, id domain.LadoPlanRequestID, attempt int) (domain.LadoPlanCritique, bool, error)
}

// Gardens reads whether LADO's knowledge gardener loop starts a gardener
// now: the project's active gardener run is starting that attempt.
type Gardens interface {
	GardenSpawnGranted(ctx context.Context, projectID, runID string, attempt int) (bool, error)
}

// Completions reads LADO's completion checks: the judge loop starts a judge
// for a check it moved to judging (#122).
type Completions interface {
	LadoCompletionCheck(ctx context.Context, id domain.LadoCompletionCheckID) (domain.LadoCompletionCheck, bool, error)
}

// SelfAnalysts reads whether LADO's self-watch analysis loop starts an
// analysis session now: the project's self-watch is analyzing that incident in
// that attempt and has no session for it yet (#170).
type SelfAnalysts interface {
	SelfAnalysisGranted(ctx context.Context, project domain.ProjectID, id domain.LadoSelfIncidentID, attempt int) (bool, error)
}

// Gate implements ports.WorkGate. Every read error refuses the work.
type Gate struct {
	settings   Settings
	sessions   Sessions
	grants     Grants
	policies   Policies
	executions Executions
	plans      PlanWorkers
	gardens    Gardens
	// completions decides completion judges (#122); nil starts none.
	completions Completions
	// automations and projects decide automation sessions (automation.go,
	// issue #135).
	automations Automations
	projects    Projects
	// ceilings reads the rules' permission ceiling a worker automation
	// session runs with (#164).
	ceilings Ceilings
	// humanInput audits the refusals of a person's input to a worker that
	// did not come from the desktop app (human_input.go, #143); nil keeps
	// that input unchecked.
	humanInput HumanInputAudit
	// selfAnalysts decides self-watch analysis sessions (#170); nil starts
	// none. The daemon installs it after both services exist, so it is read
	// under selfMu.
	selfMu       sync.RWMutex
	selfAnalysts SelfAnalysts
}

var _ ports.WorkGate = (*Gate)(nil)

// New returns a gate over LADO's settings, AO's sessions, the dispatch
// grants and rule snapshots of LADO's queue, and LADO's executions.
func New(settings Settings, sessions Sessions, grants Grants, policies Policies, executions Executions) *Gate {
	return &Gate{settings: settings, sessions: sessions, grants: grants, policies: policies, executions: executions}
}

// SetPlanWorkers installs the reads of plan worker requests. The daemon calls
// it with New; without it no plan worker starts.
func (g *Gate) SetPlanWorkers(plans PlanWorkers) {
	g.plans = plans
}

// SetGardens installs the reads of knowledge gardener runs. The daemon calls
// it with New; without it no gardener starts.
func (g *Gate) SetGardens(gardens Gardens) {
	g.gardens = gardens
}

// SetCompletions installs the reads of completion checks. The daemon calls it
// with New; without it no completion judge starts.
func (g *Gate) SetCompletions(completions Completions) {
	g.completions = completions
}

// SetSelfAnalysts installs the reads of self-watch analyses (#170). The
// daemon calls it once the self-watch service exists, which may be after the
// gate is in use; without it no analysis session starts.
func (g *Gate) SetSelfAnalysts(a SelfAnalysts) {
	g.selfMu.Lock()
	defer g.selfMu.Unlock()
	g.selfAnalysts = a
}

// selfAnalystReads is the installed SelfAnalysts, nil when none is.
func (g *Gate) selfAnalystReads() SelfAnalysts {
	g.selfMu.RLock()
	defer g.selfMu.RUnlock()
	return g.selfAnalysts
}

// AuthorizeSpawn refuses every new worker in a LADO project but the one
// LADO's dispatcher starts for the queue entry it holds, the plan workers
// LADO starts and the read-only automation workers AuthorizeAutomation
// admits; orchestrators still start there, but not from an automation, and no
// session there starts a subagent (subagent.go, #214). In every
// project, and outside them, a LADO client request id needs LADO's grant: the
// dispatcher takes the session that holds one for its queue entry's worker,
// and a plan worker's, a knowledge gardener's, a completion judge's, a part
// reviewer's or a self-watch analyst's id is granted only while LADO starts
// that session.
func (g *Gate) AuthorizeSpawn(ctx context.Context, cfg ports.SpawnConfig) error {
	if reviewer, granted, err := g.partReviewerGranted(ctx, cfg); err != nil {
		return err
	} else if reviewer {
		if !granted {
			return partReviewerRequired(cfg)
		}
		return nil
	}
	if judge, granted, err := g.judgeGranted(ctx, cfg); err != nil {
		return err
	} else if judge {
		if !granted {
			return apierr.Conflict("LADO_JUDGE_REQUIRED",
				"Client request ids that start with lado:judge/ are LADO's: only its completion judge loop starts sessions with them.",
				map[string]any{"projectId": string(cfg.ProjectID), "clientRequestId": cfg.ClientRequestID})
		}
		return nil
	}
	if gardener, granted, err := g.gardenerGranted(ctx, cfg); err != nil {
		return err
	} else if gardener {
		if !granted {
			return apierr.Conflict("LADO_GARDENER_REQUIRED",
				"Client request ids that start with lado:garden/ are LADO's: only its knowledge gardener loop starts sessions with them.",
				map[string]any{"projectId": string(cfg.ProjectID), "clientRequestId": cfg.ClientRequestID})
		}
		return nil
	}
	if analyst, granted, err := g.selfAnalystGranted(ctx, cfg); err != nil {
		return err
	} else if analyst {
		if !granted {
			return apierr.Conflict("LADO_SELF_ANALYST_REQUIRED",
				"Client request ids that start with lado:selfwatch/ are LADO's: only its self-watch analysis loop starts sessions with them.",
				map[string]any{"projectId": string(cfg.ProjectID), "clientRequestId": cfg.ClientRequestID})
		}
		return nil
	}
	if planWorker, granted, err := g.planWorkerGranted(ctx, cfg); err != nil {
		return err
	} else if planWorker {
		if !granted {
			return apierr.Conflict("LADO_PLAN_WORKER_REQUIRED",
				"Client request ids that start with lado:plan/ are LADO's: only its plan loop starts plan workers with them.",
				map[string]any{"projectId": string(cfg.ProjectID), "clientRequestId": cfg.ClientRequestID})
		}
		return nil
	}
	granted, err := g.granted(ctx, cfg)
	if err != nil {
		return err
	}
	if _, dispatch := domain.ParseLadoRunClientRequestID(cfg.ClientRequestID); dispatch && !granted {
		return apierr.Conflict("LADO_TASK_REQUIRED",
			"Client request ids that start with lado: are LADO's: only its dispatcher starts sessions with them.",
			map[string]any{"projectId": string(cfg.ProjectID), "clientRequestId": cfg.ClientRequestID})
	}
	if cfg.Kind == domain.KindSubagent {
		return g.authorizeSubagent(ctx, cfg)
	}
	if cfg.ProjectID == "" {
		return nil
	}
	on, err := g.ladoMode(ctx, cfg.ProjectID)
	if err != nil || !on {
		return err
	}
	switch {
	case cfg.AutomationRunID != nil:
		return g.authorizeAutomation(ctx, cfg)
	case cfg.Kind == domain.KindOrchestrator, granted:
		return nil
	}
	return apierr.Conflict("LADO_TASK_REQUIRED",
		"This project is in LADO mode: workers start only from approved tasks. Create a task instead.",
		map[string]any{"projectId": string(cfg.ProjectID)})
}

// AuthorizeSend refuses messages from other sessions and from automation to a
// worker of a LADO project. People, AO's report relay and AO's own nudges still
// reach it, a person's only from the desktop app (#143, human_input.go), and
// messages to orchestrators are never refused.
func (g *Gate) AuthorizeSend(ctx context.Context, target domain.SessionID, origin ports.SendOrigin) error {
	switch origin {
	case ports.SendOriginHuman, ports.SendOriginCoordination, ports.SendOriginDaemon:
		return g.authorizeHumanInput(ctx, target, origin, domain.LadoHumanInputMessage)
	}
	rec, found, err := g.sessions.GetSession(ctx, target)
	if err != nil {
		return errors.Errorf("LADO gate: read session %s: %w", target, err)
	}
	if !found || rec.ProjectID == "" || rec.Kind == domain.KindOrchestrator {
		return nil
	}
	on, err := g.ladoMode(ctx, rec.ProjectID)
	if err != nil || !on {
		return err
	}
	return apierr.Conflict("LADO_SEND_REFUSED",
		"This project is in LADO mode: only a person or AO itself can message its workers.",
		map[string]any{"sessionId": string(target), "origin": string(origin)})
}

// granted reports whether the spawn is the dispatcher's: its client request id
// names a queue entry and an attempt, a lease holds the entry for that
// attempt right now (or, for a parts run worker, the entry's spawn request is
// that id right now), and the entry is of the spawn's project and has the
// spawn's dispatch hash.
func (g *Gate) granted(ctx context.Context, cfg ports.SpawnConfig) (bool, error) {
	run, ok := domain.ParseLadoRunClientRequestID(cfg.ClientRequestID)
	if !ok {
		return false, nil
	}
	var grant domain.LadoDispatchGrant
	var err error
	if run.Role == domain.LadoRoleSingle {
		grant, err = g.grants.LadoDispatchGrant(ctx, run.Entry, run.Attempt, time.Now())
	} else {
		grant, err = g.grants.LadoPartSpawnGrant(ctx, cfg.ClientRequestID, time.Now())
	}
	if err != nil {
		return false, errors.Errorf("LADO gate: %w", err)
	}
	return grant.Active && grant.ProjectID == cfg.ProjectID && grant.Hash == cfg.ClientRequestHash, nil
}

// planWorkerGranted reports whether the spawn is a plan worker's, and whether
// LADO starts it now: its hash fits its client request id, it is a worker of
// the project of an open plan worker request, and the request is starting
// that attempt of its designer, or that attempt of a critic whose session is
// not recorded yet.
func (g *Gate) planWorkerGranted(ctx context.Context, cfg ports.SpawnConfig) (bool, bool, error) {
	id, role, attempt, ok := domain.ParseLadoPlanWorkerClientRequestID(cfg.ClientRequestID)
	if !ok {
		return false, false, nil
	}
	if g.plans == nil || cfg.Kind != domain.KindWorker || cfg.ClientRequestHash != domain.LadoPlanWorkerHash(cfg.ClientRequestID) {
		return true, false, nil
	}
	req, found, err := g.plans.LadoPlanRequest(ctx, id)
	if err != nil {
		return true, false, errors.Errorf("LADO gate: read plan request %s: %w", id, err)
	}
	if !found || !req.Open() {
		return true, false, nil
	}
	task, found, err := g.executions.LadoTask(ctx, req.TaskID)
	if err != nil {
		return true, false, errors.Errorf("LADO gate: read task %s: %w", req.TaskID, err)
	}
	if !found || task.ProjectID != cfg.ProjectID {
		return true, false, nil
	}
	if role == domain.LadoPlanRoleDesigner {
		return true, req.WorkerStartedAt.IsZero() && req.WorkerAttempts == attempt, nil
	}
	critique, found, err := g.plans.LadoPlanCritique(ctx, id, attempt)
	if err != nil {
		return true, false, errors.Errorf("LADO gate: read plan critique %s/%d: %w", id, attempt, err)
	}
	return true, found && critique.State == domain.LadoCritiqueRunning && critique.SessionID == "", nil
}

// gardenerGranted reports whether the spawn is a knowledge gardener's, and
// whether LADO starts it now: its hash fits its client request id, it is a
// worker of the project its id names, and that project's active gardener run
// is starting that attempt. Any other id under lado:garden/ counts as a
// gardener's and is never granted.
func (g *Gate) gardenerGranted(ctx context.Context, cfg ports.SpawnConfig) (bool, bool, error) {
	project, run, attempt, ok := domain.ParseLadoGardenerClientRequestID(cfg.ClientRequestID)
	if !ok {
		return strings.HasPrefix(cfg.ClientRequestID, ladoGardenerPrefix), false, nil
	}
	if g.gardens == nil || cfg.Kind != domain.KindWorker || project != cfg.ProjectID ||
		cfg.ClientRequestHash != domain.LadoGardenerHash(cfg.ClientRequestID) {
		return true, false, nil
	}
	granted, err := g.gardens.GardenSpawnGranted(ctx, string(project), run, attempt)
	if err != nil {
		return true, false, errors.Errorf("LADO gate: read gardener run %s/%s: %w", project, run, err)
	}
	return true, granted, nil
}

// ladoGardenerPrefix starts every knowledge gardener's client request id.
const ladoGardenerPrefix = "lado:garden/"

// selfAnalystGranted reports whether the spawn is a self-watch analyst's, and
// whether LADO starts it now: its hash fits its client request id, it is a
// worker of the project its id names, and that project's self-watch is
// starting that attempt of the incident (#170). Any other id under
// lado:selfwatch/ counts as an analyst's and is never granted.
func (g *Gate) selfAnalystGranted(ctx context.Context, cfg ports.SpawnConfig) (bool, bool, error) {
	project, id, attempt, ok := domain.ParseLadoSelfAnalystClientRequestID(cfg.ClientRequestID)
	if !ok {
		return strings.HasPrefix(cfg.ClientRequestID, ladoSelfAnalystPrefix), false, nil
	}
	analysts := g.selfAnalystReads()
	if analysts == nil || cfg.Kind != domain.KindWorker || project != cfg.ProjectID ||
		cfg.ClientRequestHash != domain.LadoSelfAnalystHash(cfg.ClientRequestID) {
		return true, false, nil
	}
	granted, err := analysts.SelfAnalysisGranted(ctx, project, id, attempt)
	if err != nil {
		return true, false, errors.Errorf("LADO gate: read self-watch incident %s/%s: %w", project, id, err)
	}
	return true, granted, nil
}

// ladoSelfAnalystPrefix starts every self-watch analyst's client request id.
const ladoSelfAnalystPrefix = "lado:selfwatch/"

// judgeGranted reports whether the spawn is a completion judge's, and whether
// LADO starts it now: its hash fits its client request id, it is a worker of
// the project of the check's task, and the check is judging that very
// attempt, whose session is not recorded yet. Any other id under lado:judge/
// counts as a judge's and is never granted.
func (g *Gate) judgeGranted(ctx context.Context, cfg ports.SpawnConfig) (bool, bool, error) {
	check, attempt, ok := domain.ParseLadoJudgeClientRequestID(cfg.ClientRequestID)
	if !ok {
		return strings.HasPrefix(cfg.ClientRequestID, ladoJudgePrefix), false, nil
	}
	if g.completions == nil || cfg.Kind != domain.KindWorker || cfg.ProjectID == "" ||
		cfg.ClientRequestHash != domain.LadoCompletionJudgeHash(cfg.ClientRequestID) {
		return true, false, nil
	}
	c, found, err := g.completions.LadoCompletionCheck(ctx, check)
	if err != nil {
		return true, false, errors.Errorf("LADO gate: read completion check %s: %w", check, err)
	}
	if !found || c.State != domain.LadoCompletionJudging || c.Attempts != attempt || c.JudgeSessionID != "" {
		return true, false, nil
	}
	task, found, err := g.executions.LadoTask(ctx, c.TaskID)
	if err != nil {
		return true, false, errors.Errorf("LADO gate: read task %s: %w", c.TaskID, err)
	}
	return true, found && task.ProjectID == cfg.ProjectID, nil
}

// ladoJudgePrefix starts every completion judge's client request id.
const ladoJudgePrefix = "lado:judge/"

// ReadOnlySession reports whether a session must run read-only: a plan
// worker, a knowledge gardener, a completion judge (#122), a part reviewer
// (#106), a self-watch analyst (#170) or a read-only automation session
// (#135), not
// a worker automation session (#164). The
// Chat service then asks the provider for a read-only sandbox, which Codex
// enforces. A session that cannot be read is not one.
func (g *Gate) ReadOnlySession(ctx context.Context, target domain.SessionID) bool {
	rec, found, err := g.sessions.GetSession(ctx, target)
	if err != nil || !found {
		return false
	}
	if domain.IsLadoReadOnlyClientRequestID(rec.ClientRequestID) {
		return true
	}
	automation, err := g.readOnlyAutomation(ctx, rec)
	return err == nil && automation
}

// ClampTurnSettings lowers the approval of an execution's next turns to its
// ceiling when it asks for more. An empty approval keeps the conversation's
// starting mode, which is the snapshot's own.
func (g *Gate) ClampTurnSettings(ctx context.Context, target domain.SessionID, s ports.ChatTurnSettings) (ports.ChatTurnSettings, error) {
	policy, execution, err := g.execution(ctx, target)
	if err != nil {
		return ports.ChatTurnSettings{}, err
	}
	if execution && s.Approval != "" && aboveCeiling(s.Approval, policy.Ceiling) {
		s.Approval = policy.Ceiling
	}
	return s, nil
}

// AuthorizeConfigMode refuses a config option that would switch an execution
// to an approval mode above its ceiling.
func (g *Gate) AuthorizeConfigMode(ctx context.Context, target domain.SessionID, mode domain.PermissionMode) error {
	policy, execution, err := g.execution(ctx, target)
	if err != nil || !execution || !aboveCeiling(mode, policy.Ceiling) {
		return err
	}
	return apierr.Conflict("LADO_APPROVAL_ABOVE_CEILING",
		"This session runs an approved LADO task: its approval mode cannot go above the task's permission ceiling.",
		map[string]any{"sessionId": string(target), "mode": string(mode), "ceiling": string(policy.Ceiling)})
}

// AuthorizeExecutionChange refuses an agent switch or an interface transition
// of an execution.
func (g *Gate) AuthorizeExecutionChange(ctx context.Context, target domain.SessionID) error {
	_, execution, err := g.execution(ctx, target)
	if err != nil || !execution {
		return err
	}
	return apierr.Conflict("LADO_EXECUTION_FIXED",
		"This session runs an approved LADO task: its agent and interface stay as approved.",
		map[string]any{"sessionId": string(target)})
}

// AuthorizeRestore refuses to restore or resume an execution LADO stopped for
// good: one that ran past its maximum run time, or whose task was cancelled.
// Other executions, and sessions that are not executions, restore as AO
// restores them.
func (g *Gate) AuthorizeRestore(ctx context.Context, target domain.SessionID) error {
	exec, ok, err := g.executions.LadoExecution(ctx, target)
	if err != nil {
		return errors.Errorf("LADO gate: read execution %s: %w", target, err)
	}
	if !ok {
		return nil
	}
	reason := ""
	if !exec.TimedOutAt.IsZero() {
		reason = domain.LadoFailedTimedOut
	} else {
		task, found, err := g.executions.LadoTask(ctx, exec.TaskID)
		if err != nil {
			return errors.Errorf("LADO gate: read task %s: %w", exec.TaskID, err)
		}
		if found && !task.CancelledAt.IsZero() {
			reason = "task_cancelled"
		}
	}
	if reason == "" {
		return nil
	}
	return apierr.Conflict("LADO_EXECUTION_FIXED",
		"This session ran an approved LADO task that LADO stopped, past its maximum run time or for a cancelled task: it cannot be restored.",
		map[string]any{"sessionId": string(target), "reason": reason})
}

// execution reads whether target is an execution, a session started for a
// queue entry, and what it keeps from the entry's rule snapshot. The session's
// client request id finds the entry, so this holds from the spawn on, before
// the dispatcher links the execution. A plan worker, a knowledge gardener, a
// completion judge, a part reviewer (#106) and a self-watch analyst (#170)
// count as one with the rules' permission ceiling (#171), a read-only
// automation session with the ceiling auto, and a worker automation session
// (#164) with the rules' permission ceiling.
func (g *Gate) execution(ctx context.Context, target domain.SessionID) (domain.LadoEntryPolicy, bool, error) {
	rec, found, err := g.sessions.GetSession(ctx, target)
	if err != nil {
		return domain.LadoEntryPolicy{}, false, errors.Errorf("LADO gate: read session %s: %w", target, err)
	}
	if !found {
		return domain.LadoEntryPolicy{}, false, nil
	}
	if domain.IsLadoReadOnlyClientRequestID(rec.ClientRequestID) {
		// A plan worker or a gardener runs in the rules' ceiling at most
		// (#171) and keeps its agent and interface, as an execution does.
		// Chat's read-only start, not the mode, keeps it read-only. Without
		// the ceiling it gets the lowest one, so it never runs above any.
		ceiling, err := g.ruleCeiling(ctx)
		if err != nil {
			ceiling = domain.LadoCeilingModes[0]
		}
		return domain.LadoEntryPolicy{Ceiling: ceiling}, true, nil
	}
	if access, automation, err := g.AutomationSessionAccess(ctx, rec); err != nil {
		return domain.LadoEntryPolicy{}, false, errors.Errorf("LADO gate: session %s: %w", target, err)
	} else if automation && access == domain.LadoAutomationWorker {
		// Issue #164: a worker automation session runs like an execution
		// worker whose plan names no ceiling.
		ceiling, err := g.ruleCeiling(ctx)
		if err != nil {
			return domain.LadoEntryPolicy{}, false, errors.Errorf("LADO gate: session %s: %w", target, err)
		}
		return domain.LadoEntryPolicy{Ceiling: ceiling}, true, nil
	} else if automation {
		// Issue #135: a read-only automation session runs like a plan worker.
		return domain.LadoEntryPolicy{Ceiling: domain.PermissionModeAuto}, true, nil
	}
	policy, execution, err := g.policies.LadoEntryPolicyByClientRequest(ctx, rec.ClientRequestID)
	if err != nil {
		return domain.LadoEntryPolicy{}, false, errors.Errorf("LADO gate: session %s: %w", target, err)
	}
	if execution && domain.LadoPermissionRank(policy.Ceiling) == 0 {
		// Dispatch blocks a snapshot without a ceiling; refuse rather than
		// guess one.
		return domain.LadoEntryPolicy{}, false, errors.Errorf("LADO gate: session %s: rule snapshot has no permission ceiling", target)
	}
	return policy, execution, nil
}

// aboveCeiling reports whether mode allows an execution more than its
// ceiling. A mode that ranks below every ceiling, such as default, counts as
// above: with it each agent decides what it allows, and Codex runs it as
// bypass.
func aboveCeiling(mode, ceiling domain.PermissionMode) bool {
	rank := domain.LadoPermissionRank(mode)
	return rank == 0 || rank > domain.LadoPermissionRank(ceiling)
}

func (g *Gate) ladoMode(ctx context.Context, projectID domain.ProjectID) (bool, error) {
	settings, err := g.settings.LadoProjectSettings(ctx, projectID)
	if err != nil {
		return false, errors.Errorf("LADO gate: %w", err)
	}
	return settings.LadoMode, nil
}
