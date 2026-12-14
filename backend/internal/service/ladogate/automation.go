package ladogate

// LADO fork: AO automations in projects in LADO mode (issue #135,
// docs/LJY-PRD/TDD.md §6). Such a project starts an automation only as a
// Claude Code worker whose access is read_only or worker (#164), never writes.
// A read-only session runs like a plan worker: read-only, with the permission
// ceiling auto, its agent and interface fixed. A worker session runs like an
// execution worker: the rules' permission ceiling, its agent and interface
// fixed, with a hook that refuses exporting code and moving other sessions.
// Each launch is recorded with its access and the sha256 of the extra
// allowances it was given, and a later run continues only a session with such
// a record for the current access (and, read-only, the current allowances).
// A run whose session reported done, stuck or needs_input is closed by the
// scheduler with the report (AutomationRunReport).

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
	// LadoAutomationSessionReport is the newest report the session made at
	// or after since.
	LadoAutomationSessionReport(ctx context.Context, sessionID domain.SessionID, since time.Time) (domain.LadoAutomationRunReport, bool, error)
	// RecordLadoAutomationRunReport keeps the first report a run is closed
	// with.
	RecordLadoAutomationRunReport(ctx context.Context, report domain.LadoAutomationRunReport) (bool, error)
}

// Ceilings reads the LADO rules' permission ceiling (ladopolicy.Service.Ceiling),
// which a worker automation session runs with (#164).
type Ceilings interface {
	Ceiling(ctx context.Context) (domain.PermissionMode, error)
}

// SetCeilings installs the read of the rules' permission ceiling. The daemon
// calls it once the rules service exists; without it no worker automation
// starts (the gate cannot tell its ceiling).
func (g *Gate) SetCeilings(ceilings Ceilings) {
	g.ceilings = ceilings
}

// ruleCeiling is the rules' permission ceiling; an error when it cannot be
// read or names no mode LADO ranks.
func (g *Gate) ruleCeiling(ctx context.Context) (domain.PermissionMode, error) {
	if g.ceilings == nil {
		return "", errors.New("LADO gate: the rules' permission ceiling is not wired")
	}
	ceiling, err := g.ceilings.Ceiling(ctx)
	if err != nil {
		return "", errors.Errorf("LADO gate: read the rules' permission ceiling: %w", err)
	}
	if domain.LadoPermissionRank(ceiling) == 0 {
		return "", errors.Errorf("LADO gate: the rules' permission ceiling %q is no mode LADO ranks", ceiling)
	}
	return ceiling, nil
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
// mode only a worker of a named automation whose access is read_only or
// worker, on Claude Code, starts; every other is refused with LADO_AUTOMATION_REFUSED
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
			"This project is in LADO mode: an automation runs only on Claude Code, whose hook enforces LADO's rules for it.")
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

// AutomationSessionAccess reports whether rec is an automation session of a
// project in LADO mode (domain.IsLadoAutomationWorker) and the access it runs
// with: the access its launch was recorded with. The launch record is written
// where the launch environment gets its marks, so only a session launched
// with the worker mark reads worker. A session without a record (one started
// before LADO mode was on, or whose read-only launch was not recorded) reads
// read_only, whatever the automation's access is now: it never got the
// worker guard (issue #164 review). Only read_only and worker come back; any
// other stored access reads read_only, the narrower one. The gate's
// permission decisions (execution) ask this.
func (g *Gate) AutomationSessionAccess(ctx context.Context, rec domain.SessionRecord) (domain.LadoAutomationAccess, bool, error) {
	on, err := g.automationSessionInLadoMode(ctx, rec)
	if err != nil || !on {
		return "", false, err
	}
	if g.automations == nil {
		return domain.LadoAutomationReadOnly, true, nil
	}
	launch, found, err := g.automations.LadoAutomationLaunch(ctx, rec.ID)
	if err != nil {
		return "", false, errors.Errorf("LADO gate: read the launch of session %s: %w", rec.ID, err)
	}
	if !found {
		return domain.LadoAutomationReadOnly, true, nil
	}
	return sessionAccess(launch.Access), true, nil
}

// AutomationLaunchAccess reports whether rec is an automation session of a
// project in LADO mode and the access its next launch records
// (LaunchLadoAutomation): the automation's current access. It is for what is
// decided right before a launch, from the session record that exists by
// then: the standing instructions and a Chat start's read-only mode. The
// gate's permission decisions read the launch record instead
// (AutomationSessionAccess), so a session that was never launched with the
// worker mark never gets the worker ceiling.
func (g *Gate) AutomationLaunchAccess(ctx context.Context, rec domain.SessionRecord) (domain.LadoAutomationAccess, bool, error) {
	on, err := g.automationSessionInLadoMode(ctx, rec)
	if err != nil || !on {
		return "", false, err
	}
	if g.automations == nil {
		return domain.LadoAutomationReadOnly, true, nil
	}
	run, found, err := g.automations.GetAutomationRun(ctx, *rec.AutomationRunID)
	if err != nil {
		return "", false, errors.Errorf("LADO gate: read automation run %s: %w", *rec.AutomationRunID, err)
	}
	if !found {
		return domain.LadoAutomationReadOnly, true, nil
	}
	access, err := g.automations.LadoAutomationAccess(ctx, run.AutomationID)
	if err != nil {
		return "", false, errors.Errorf("LADO gate: read the access of automation %s: %w", run.AutomationID, err)
	}
	return sessionAccess(access.Access), true, nil
}

// automationSessionInLadoMode reports whether rec is an automation session
// of a project in LADO mode.
func (g *Gate) automationSessionInLadoMode(ctx context.Context, rec domain.SessionRecord) (bool, error) {
	if !domain.IsLadoAutomationWorker(rec) {
		return false, nil
	}
	return g.ladoMode(ctx, rec.ProjectID)
}

// sessionAccess is the access a session runs with for a stored access:
// worker stays worker, everything else is read_only.
func sessionAccess(access domain.LadoAutomationAccess) domain.LadoAutomationAccess {
	if access == domain.LadoAutomationWorker {
		return domain.LadoAutomationWorker
	}
	return domain.LadoAutomationReadOnly
}

// readOnlyAutomation reports whether rec is a read-only automation session.
// It is asked right before a launch (a Chat start's read-only mode), so it
// reads the access that launch records.
func (g *Gate) readOnlyAutomation(ctx context.Context, rec domain.SessionRecord) (bool, error) {
	access, ok, err := g.AutomationLaunchAccess(ctx, rec)
	return ok && access == domain.LadoAutomationReadOnly, err
}

// ReadOnlyAutomation reports whether a session is a read-only automation
// session; a worker automation session is not. A session that cannot be read
// is not one.
func (g *Gate) ReadOnlyAutomation(ctx context.Context, target domain.SessionID) bool {
	rec, found, err := g.sessions.GetSession(ctx, target)
	if err != nil || !found {
		return false
	}
	ok, err := g.readOnlyAutomation(ctx, rec)
	return err == nil && ok
}

// LaunchLadoAutomation is asked as a session's launch environment is built.
// For an automation session of a project in LADO mode it returns the access
// the session starts with (read_only or worker), the automation's current
// extra allowances for a read-only one, and true, and records the launch with
// both, so the environment and the record always agree. When the session or
// its project's LADO mode cannot be read it cannot tell, and returns an
// error: the launch then fails rather than start a LADO mode automation
// without its marks. For a read-only session, a run or access that cannot be
// read means no allowances, and a launch that cannot be recorded is only
// logged (a later run then does not continue the session). A worker session
// needs its access read and its launch recorded, else the error fails the
// launch: an unrecorded worker session would be taken for a read-only one.
func (g *Gate) LaunchLadoAutomation(ctx context.Context, target domain.SessionID) (domain.LadoAutomationAccess, []domain.LadoAutomationAllowance, bool, error) {
	rec, found, err := g.sessions.GetSession(ctx, target)
	if err != nil {
		return "", nil, false, errors.Errorf("LADO gate: read session %s: %w", target, err)
	}
	if !found || !domain.IsLadoAutomationWorker(rec) {
		return "", nil, false, nil
	}
	on, err := g.ladoMode(ctx, rec.ProjectID)
	if err != nil {
		return "", nil, false, errors.Errorf("LADO gate: session %s: %w", target, err)
	}
	if !on {
		return "", nil, false, nil
	}
	if g.automations == nil {
		return domain.LadoAutomationReadOnly, nil, true, nil
	}
	log := slog.Default()
	run, found, err := g.automations.GetAutomationRun(ctx, *rec.AutomationRunID)
	if err != nil || !found {
		log.Warn("LADO gate: automation of an automation session not found; it runs read-only with no extra allowances and no launch record",
			"session", target, "run", *rec.AutomationRunID, "error", err)
		return domain.LadoAutomationReadOnly, nil, true, nil
	}
	access, err := g.automations.LadoAutomationAccess(ctx, run.AutomationID)
	if err != nil {
		log.Warn("LADO gate: access of an automation not read; it runs read-only with no extra allowances", "session", target, "automation", run.AutomationID, "error", err)
		access = domain.LadoAutomationAccessRecord{Access: domain.LadoAutomationReadOnly}
	}
	launch := domain.LadoAutomationLaunch{
		SessionID:    target,
		AutomationID: run.AutomationID,
		Access:       sessionAccess(access.Access),
		LaunchedAt:   time.Now().UTC(),
	}
	if launch.Access == domain.LadoAutomationWorker {
		launch.AllowancesSHA256 = domain.LadoAutomationAllowancesSHA256(nil)
		if err := g.automations.RecordLadoAutomationLaunch(ctx, launch); err != nil {
			return "", nil, false, errors.Errorf("LADO gate: record the launch of worker automation session %s: %w", target, err)
		}
		return domain.LadoAutomationWorker, nil, true, nil
	}
	launch.AllowancesSHA256 = domain.LadoAutomationAllowancesSHA256(access.Allowances)
	if err := g.automations.RecordLadoAutomationLaunch(ctx, launch); err != nil {
		log.Warn("LADO gate: launch of a read-only automation not recorded; later runs start a new session", "session", target, "error", err)
	}
	return domain.LadoAutomationReadOnly, access.Allowances, true, nil
}

// ContinuableAutomationSession reports whether an automation's next run may
// continue its session. Outside LADO mode it may. In LADO mode only an
// automation session LADO recorded the launch of with the automation's
// current access is continued, and a read-only one only with the current
// allowances; a session started before LADO mode was on, one whose launch was
// not recorded, and one started before the access or the allowances changed
// are not, and the run starts a new session through the gate. Every read
// error says no.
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
	if sessionAccess(launch.Access) != access.Access {
		return false
	}
	if launch.Access == domain.LadoAutomationWorker {
		return true
	}
	return launch.AllowancesSHA256 == domain.LadoAutomationAllowancesSHA256(access.Allowances)
}

// AutomationPermissions is the permission mode a spawn of this automation
// runs with: the rules' permission ceiling for a worker automation of a
// project in LADO mode (#164), and false for every other spawn, which keeps
// AO's own choice. A ceiling that cannot be read is an error, and the run is
// not spawned.
func (g *Gate) AutomationPermissions(ctx context.Context, cfg ports.SpawnConfig) (domain.PermissionMode, bool, error) {
	if cfg.ProjectID == "" || cfg.AutomationID == "" || g.automations == nil {
		return "", false, nil
	}
	if cfg.Kind != "" && cfg.Kind != domain.KindWorker {
		return "", false, nil
	}
	on, err := g.ladoMode(ctx, cfg.ProjectID)
	if err != nil {
		return "", false, automationCheckFailed(cfg, err)
	}
	if !on {
		return "", false, nil
	}
	access, err := g.automations.LadoAutomationAccess(ctx, cfg.AutomationID)
	if err != nil {
		return "", false, automationCheckFailed(cfg, err)
	}
	if access.Access != domain.LadoAutomationWorker {
		return "", false, nil
	}
	ceiling, err := g.ruleCeiling(ctx)
	if err != nil {
		return "", false, automationCheckFailed(cfg, err)
	}
	return ceiling, true, nil
}

// AutomationRunReport returns the report that closes run, whose session is
// session: the newest report the session made during the run, when it is
// done, stuck or needs_input (domain.LadoAutomationReportClosesRun), and the
// session is an automation session of a project in LADO mode. "During the
// run" is since the session was created for a session the run started, and
// since the run started for a session it continued. A checkpoint, no report
// or another session is false.
func (g *Gate) AutomationRunReport(ctx context.Context, run domain.AutomationRun, session domain.SessionRecord) (domain.LadoAutomationRunReport, bool, error) {
	if g.automations == nil || !domain.IsLadoAutomationWorker(session) {
		return domain.LadoAutomationRunReport{}, false, nil
	}
	on, err := g.ladoMode(ctx, session.ProjectID)
	if err != nil || !on {
		return domain.LadoAutomationRunReport{}, false, err
	}
	since := session.CreatedAt
	if *session.AutomationRunID != run.ID && run.StartedAt != nil {
		since = *run.StartedAt
	}
	report, found, err := g.automations.LadoAutomationSessionReport(ctx, session.ID, since)
	if err != nil {
		return domain.LadoAutomationRunReport{}, false, errors.Errorf("LADO gate: read the report of session %s: %w", session.ID, err)
	}
	if !found || !domain.LadoAutomationReportClosesRun(report.State) {
		return domain.LadoAutomationRunReport{}, false, nil
	}
	report.RunID = run.ID
	report.AutomationID = run.AutomationID
	report.SessionID = session.ID
	return report, true, nil
}

// RecordAutomationRunReport keeps the report a run was closed with; the
// first record of a run wins.
func (g *Gate) RecordAutomationRunReport(ctx context.Context, report domain.LadoAutomationRunReport) error {
	if g.automations == nil {
		return errors.New("LADO gate: automations are not wired")
	}
	_, err := g.automations.RecordLadoAutomationRunReport(ctx, report)
	return err
}
