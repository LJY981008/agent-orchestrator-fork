package ladogate

// LADO fork: AO automations in projects in LADO mode (issue #135,
// docs/LJY-PRD/TDD.md §6). Such a project starts an automation only as a
// read-only Claude Code worker, whose access the developer left read_only.
// The session then runs like a plan worker: read-only, with the permission
// ceiling auto, its agent and interface fixed. Its launch is recorded with
// the sha256 of the extra allowances it was given, and a later run continues
// only a session with such a record for the current allowances.

import (
	"context"
	"log/slog"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// Automations reads an automation's LADO access and extra allowances, the
// automation behind a run, and the launches of read-only automation sessions,
// and records them.
type Automations interface {
	GetAutomationRun(ctx context.Context, id domain.AutomationRunID) (domain.AutomationRun, bool, error)
	LadoAutomationAccess(ctx context.Context, id domain.AutomationID) (domain.LadoAutomationAccessRecord, error)
	RecordLadoAutomationLaunch(ctx context.Context, launch domain.LadoAutomationLaunch) error
	LadoAutomationLaunch(ctx context.Context, sessionID domain.SessionID) (domain.LadoAutomationLaunch, bool, error)
}

// Projects reads AO's projects, for the worker harness a spawn falls back on.
type Projects interface {
	GetProject(ctx context.Context, id string) (domain.ProjectRecord, bool, error)
}

// SetAutomations installs the reads of automations' LADO access and the
// launch records. The daemon calls it with New; without it no automation
// starts in a project in LADO mode.
func (g *Gate) SetAutomations(automations Automations) {
	g.automations = automations
}

// SetProjects installs the reads of AO's projects. The daemon calls it with
// New; without it no automation starts in a project in LADO mode.
func (g *Gate) SetProjects(projects Projects) {
	g.projects = projects
}

// AuthorizeAutomation decides whether an automation run may start its
// session, before the scheduler spawns it (it also answers inside the spawn,
// through AuthorizeSpawn). Outside LADO mode every automation starts. In LADO
// mode only a worker of a named automation whose access is read_only, on
// Claude Code, starts; every other is refused with LADO_AUTOMATION_REFUSED
// and details.reason. A spawn naming no harness, whose project names no
// worker harness either, is let through: AO's session service fills the
// role's harness, and the spawn's own AuthorizeSpawn decides with it. A
// failed read is LADO_AUTOMATION_CHECK_FAILED, not a refusal.
func (g *Gate) AuthorizeAutomation(ctx context.Context, cfg ports.SpawnConfig) error {
	if cfg.ProjectID == "" {
		return nil
	}
	on, err := g.ladoMode(ctx, cfg.ProjectID)
	if err != nil {
		return automationCheckFailed(cfg, err)
	}
	if !on {
		return nil
	}
	return g.authorizeAutomation(ctx, cfg)
}

// authorizeAutomation is AuthorizeAutomation's decision for a project in LADO
// mode.
func (g *Gate) authorizeAutomation(ctx context.Context, cfg ports.SpawnConfig) error {
	// An empty kind starts a worker, as AO spawns it.
	if cfg.Kind != "" && cfg.Kind != domain.KindWorker {
		return automationRefused(cfg, domain.LadoAutomationRefusedOrchestrator,
			"This project is in LADO mode: an automation cannot start an orchestrator in it, only a read-only worker.")
	}
	if cfg.AutomationID == "" || g.automations == nil || g.projects == nil {
		return automationRefused(cfg, domain.LadoAutomationRefusedUnknown,
			"This project is in LADO mode: LADO cannot tell which automation starts this session, so it does not start.")
	}
	access, err := g.automations.LadoAutomationAccess(ctx, cfg.AutomationID)
	if err != nil {
		return automationCheckFailed(cfg, err)
	}
	if access.Access == domain.LadoAutomationWrites {
		return automationRefused(cfg, domain.LadoAutomationRefusedWrites,
			"This project is in LADO mode: an automation that changes code cannot start in it. Make the automation read-only, or do the work as a LADO task.")
	}
	harness := cfg.Harness
	if harness == "" {
		project, found, err := g.projects.GetProject(ctx, string(cfg.ProjectID))
		if err != nil {
			return automationCheckFailed(cfg, err)
		}
		if found {
			harness = project.Config.Worker.Harness
		}
	}
	if harness != "" && harness != domain.HarnessClaudeCode {
		return automationRefused(cfg, domain.LadoAutomationRefusedHarness,
			"This project is in LADO mode: a read-only automation runs only on Claude Code, whose hook keeps it read-only.")
	}
	return nil
}

func automationRefused(cfg ports.SpawnConfig, reason, message string) error {
	return apierr.Conflict(domain.LadoAutomationRefusedCode, message, map[string]any{
		"projectId":    string(cfg.ProjectID),
		"automationId": string(cfg.AutomationID),
		"reason":       reason,
	})
}

// automationCheckFailed is the error of an automation check that could not
// read what it decides on. It is no policy decision: the scheduler puts the
// run back to pending and tries again.
func automationCheckFailed(cfg ports.SpawnConfig, cause error) error {
	return apierr.InternalCause("LADO_AUTOMATION_CHECK_FAILED",
		"LADO could not check whether this automation may start; it is tried again.",
		errors.Errorf("LADO gate: automation %s of project %s: %w", cfg.AutomationID, cfg.ProjectID, cause))
}

// readOnlyAutomation reports whether rec is a read-only automation session: a
// worker an automation run started, with no LADO client request id, in a
// project in LADO mode.
func (g *Gate) readOnlyAutomation(ctx context.Context, rec domain.SessionRecord) (bool, error) {
	if !domain.IsLadoAutomationWorker(rec) {
		return false, nil
	}
	return g.ladoMode(ctx, rec.ProjectID)
}

// ReadOnlyAutomation reports whether a session is a read-only automation
// session. A session that cannot be read is not one.
func (g *Gate) ReadOnlyAutomation(ctx context.Context, target domain.SessionID) bool {
	rec, found, err := g.sessions.GetSession(ctx, target)
	if err != nil || !found {
		return false
	}
	ok, err := g.readOnlyAutomation(ctx, rec)
	return err == nil && ok
}

// LaunchReadOnlyAutomation is asked as a session's launch environment is
// built. For a read-only automation session it returns the automation's
// current extra allowances and true, and records the launch with their
// sha256, so the environment and the record always agree. When the session
// or its project's LADO mode cannot be read it cannot tell, and returns an
// error: the launch then fails rather than start a LADO mode automation
// without its read-only marks. Allowances that cannot be read are none (the
// session is still marked read-only). A launch that cannot be recorded is
// only logged: with no record, a later run does not continue the session.
func (g *Gate) LaunchReadOnlyAutomation(ctx context.Context, target domain.SessionID) ([]domain.LadoAutomationAllowance, bool, error) {
	rec, found, err := g.sessions.GetSession(ctx, target)
	if err != nil {
		return nil, false, errors.Errorf("LADO gate: read session %s: %w", target, err)
	}
	if !found {
		return nil, false, nil
	}
	ok, err := g.readOnlyAutomation(ctx, rec)
	if err != nil {
		return nil, false, errors.Errorf("LADO gate: session %s: %w", target, err)
	}
	if !ok {
		return nil, false, nil
	}
	if g.automations == nil {
		return nil, true, nil
	}
	log := slog.Default()
	run, found, err := g.automations.GetAutomationRun(ctx, *rec.AutomationRunID)
	if err != nil || !found {
		log.Warn("LADO gate: automation of a read-only session not found; it gets no extra allowances and no launch record",
			"session", target, "run", *rec.AutomationRunID, "error", err)
		return nil, true, nil
	}
	access, err := g.automations.LadoAutomationAccess(ctx, run.AutomationID)
	if err != nil {
		log.Warn("LADO gate: allowances of a read-only automation not read; it gets none", "session", target, "automation", run.AutomationID, "error", err)
		access.Allowances = nil
	}
	launch := domain.LadoAutomationLaunch{
		SessionID:        target,
		AutomationID:     run.AutomationID,
		AllowancesSHA256: domain.LadoAutomationAllowancesSHA256(access.Allowances),
		LaunchedAt:       time.Now().UTC(),
	}
	if err := g.automations.RecordLadoAutomationLaunch(ctx, launch); err != nil {
		log.Warn("LADO gate: launch of a read-only automation not recorded; later runs start a new session", "session", target, "error", err)
	}
	return access.Allowances, true, nil
}

// ContinuableAutomationSession reports whether an automation's next run may
// continue its session. Outside LADO mode it may. In LADO mode only a
// read-only automation session LADO recorded the launch of, with the
// automation's current allowances, is continued; a session started before
// LADO mode was on, one whose launch was not recorded, and one started before
// the allowances changed are not, and the run starts a new session through
// the gate. Every read error says no.
func (g *Gate) ContinuableAutomationSession(ctx context.Context, target domain.SessionID) bool {
	rec, found, err := g.sessions.GetSession(ctx, target)
	if err != nil || !found {
		return false
	}
	if rec.ProjectID == "" {
		return true
	}
	on, err := g.ladoMode(ctx, rec.ProjectID)
	if err != nil {
		return false
	}
	if !on {
		return true
	}
	if !domain.IsLadoAutomationWorker(rec) || g.automations == nil {
		return false
	}
	launch, found, err := g.automations.LadoAutomationLaunch(ctx, target)
	if err != nil || !found {
		return false
	}
	access, err := g.automations.LadoAutomationAccess(ctx, launch.AutomationID)
	if err != nil {
		return false
	}
	return launch.AllowancesSHA256 == domain.LadoAutomationAllowancesSHA256(access.Allowances)
}
