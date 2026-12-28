package sessionmanager

// LADO fork: the marks on a LADO execution worker's launch (issue #44,
// domain.LadoWorkerEnv). With them AO's hook command refuses the worker's
// pushes to a base branch and its merges before they run. An execution
// worker's launch carries its routine settings too (issue #196,
// domain.LadoRoutineEnv), which the Chat drivers read with
// ladoroutine.ForLaunch to answer its routine commands themselves. It also
// carries its plan's test commands (issue #257, domain.LadoHeavyEnv), which
// tell the hook command that the worker's heavy builds and tests wait for a
// machine-wide turn (`ao lado heavy`).

import (
	"context"
	"encoding/json"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladoroutine"
)

// LadoRoutineSettingsSource returns a project's routine settings (issue #196):
// the stored ones, or the zero value (the list on, no extra commands) when the
// project has none. An error leaves the worker without automatic approval.
type LadoRoutineSettingsSource func(ctx context.Context, projectID domain.ProjectID) (domain.LadoRoutineSettings, error)

// SetLadoRoutineSettings installs the source of the routine settings an
// execution worker launches with. The daemon calls it before anything can
// spawn; nil keeps every launch without AO_LADO_ROUTINE.
func (m *Manager) SetLadoRoutineSettings(src LadoRoutineSettingsSource) {
	m.ladoRoutineEnv = src
}

// SetLadoOwnerKey installs this installation's key (issue #249), which an
// execution worker's AO_LADO_OWNER mark carries with its session id
// (domain.LadoOwnerMark). The daemon calls it before anything can spawn; an
// empty key leaves every launch unmarked, so nothing a worker starts is ever
// ended for it.
func (m *Manager) SetLadoOwnerKey(key string) {
	m.ladoOwnerKey = key
}

// LadoHeavySource returns the test commands of the plan an execution worker
// runs (issue #257): the plan's test_commands, or nil when the run has no plan
// or the plan lists none. An error still marks the worker, with no commands.
type LadoHeavySource func(ctx context.Context, rec domain.SessionRecord) ([]string, error)

// SetLadoHeavy installs the source of an execution worker's plan test
// commands. The daemon calls it before anything can spawn; nil leaves
// AO_LADO_HEAVY off every launch, so no worker's command waits for a turn.
func (m *Manager) SetLadoHeavy(src LadoHeavySource) {
	m.ladoHeavy = src
}

// applyLadoWorkerEnv marks env when rec is a LADO execution worker (single,
// part, merge or integration) and lists its project's base branches.
// Another session's environment loses both marks, so a project's own
// environment cannot set them. A failed project lookup still marks the
// worker: the hook then guards main, master and the remote's default branch.
// The worker's routine settings go on too (applyLadoRoutineEnv), and every
// other session loses them. So does its owner mark (issue #249,
// domain.LadoOwnerEnv), which only an execution worker's launch carries, and
// only while the daemon has an installation key.
func (m *Manager) applyLadoWorkerEnv(ctx context.Context, rec domain.SessionRecord, env map[string]string) {
	if env == nil {
		return
	}
	if !domain.IsLadoRunClientRequestID(rec.ClientRequestID) {
		deleteProtectedEnv(env, domain.LadoWorkerEnv, envKeysCaseInsensitive)
		deleteProtectedEnv(env, domain.LadoBaseBranchesEnv, envKeysCaseInsensitive)
		deleteProtectedEnv(env, domain.LadoRoutineEnv, envKeysCaseInsensitive)
		deleteProtectedEnv(env, domain.LadoOwnerEnv, envKeysCaseInsensitive)
		return
	}
	setProtectedEnv(env, domain.LadoWorkerEnv, "1", envKeysCaseInsensitive)
	deleteProtectedEnv(env, domain.LadoOwnerEnv, envKeysCaseInsensitive)
	if mark := domain.LadoOwnerMark(m.ladoOwnerKey, rec.ID); mark != "" {
		setProtectedEnv(env, domain.LadoOwnerEnv, mark, envKeysCaseInsensitive)
	}
	deleteProtectedEnv(env, domain.LadoBaseBranchesEnv, envKeysCaseInsensitive)
	if branches := domain.JoinLadoBaseBranches(m.ladoBaseBranches(ctx, rec)); branches != "" {
		setProtectedEnv(env, domain.LadoBaseBranchesEnv, branches, envKeysCaseInsensitive)
	}
	m.applyLadoRoutineEnv(ctx, rec, env)
	m.applyLadoHeavyEnv(ctx, rec, env)
}

// applyLadoHeavyEnv sets an execution worker's AO_LADO_HEAVY to its plan's
// test commands as a JSON array of strings (issue #257). Both turn marks are
// removed first, so neither a project's environment nor an earlier turn can
// set them: AO_LADO_HEAVY_TURN belongs only to a command `ao lado heavy`
// starts. Without a source the mark stays off. A plan that cannot be read
// marks the worker with no commands (`[]`): the rule table still finds its
// heavy builds. An array above domain.LadoHeavyEnvMaxBytes becomes `[]` too,
// so an outsized plan cannot crowd the launch's environment.
func (m *Manager) applyLadoHeavyEnv(ctx context.Context, rec domain.SessionRecord, env map[string]string) {
	if env == nil {
		return
	}
	clearLadoHeavyEnv(env)
	if m.ladoHeavy == nil || !domain.IsLadoRunClientRequestID(rec.ClientRequestID) {
		return
	}
	setProtectedEnv(env, domain.LadoHeavyEnv, m.ladoHeavyValue(ctx, rec), envKeysCaseInsensitive)
}

// clearLadoHeavyEnv removes both turn marks from env. applyLadoSetupHome
// calls it before every return, for every agent, so a launch that never
// reaches applyLadoWorkerEnv cannot keep a project's marks either.
func clearLadoHeavyEnv(env map[string]string) {
	if env == nil {
		return
	}
	deleteProtectedEnv(env, domain.LadoHeavyEnv, envKeysCaseInsensitive)
	deleteProtectedEnv(env, domain.LadoHeavyTurnEnv, envKeysCaseInsensitive)
}

// ladoHeavyValue encodes rec's plan test commands for domain.LadoHeavyEnv.
func (m *Manager) ladoHeavyValue(ctx context.Context, rec domain.SessionRecord) string {
	commands, err := m.ladoHeavy(ctx, rec)
	if err != nil {
		m.logger.Warn("LADO could not read a worker's plan test commands; only the rule table decides which of its commands wait for a turn",
			"sessionID", rec.ID, "projectID", rec.ProjectID, "err", err)
		return "[]"
	}
	if commands == nil {
		commands = []string{}
	}
	value, err := json.Marshal(commands)
	if err != nil {
		return "[]"
	}
	if len(value) > domain.LadoHeavyEnvMaxBytes {
		m.logger.Warn("LADO left a worker's plan test commands out of its launch: they are too long; only the rule table decides which of its commands wait for a turn",
			"sessionID", rec.ID, "projectID", rec.ProjectID, "bytes", len(value), "maxBytes", domain.LadoHeavyEnvMaxBytes)
		return "[]"
	}
	return string(value)
}

// applyLadoRoutineEnv sets an execution worker's AO_LADO_ROUTINE from its
// project's routine settings and its artifact folder
// (ladoroutine.EncodeLaunch). The variable is removed first, so a project's
// or the daemon's environment can never set it: it stays off when rec is no
// execution worker, when no settings source is installed, when the settings
// cannot be read and when the project turned the list off. Each start reads
// the settings as they are then, so a change reaches a running worker at its
// next start or resume.
func (m *Manager) applyLadoRoutineEnv(ctx context.Context, rec domain.SessionRecord, env map[string]string) {
	if env == nil {
		return
	}
	deleteProtectedEnv(env, domain.LadoRoutineEnv, envKeysCaseInsensitive)
	if m.ladoRoutineEnv == nil || !domain.IsLadoRunClientRequestID(rec.ClientRequestID) {
		return
	}
	settings, err := m.ladoRoutineEnv(ctx, rec.ProjectID)
	if err != nil {
		m.logger.Warn("LADO could not read a project's routine settings; its worker asks before every command",
			"sessionID", rec.ID, "projectID", rec.ProjectID, "err", err)
		return
	}
	if value := ladoroutine.EncodeLaunch(settings, m.artifactDir(rec.ID)); value != "" {
		setProtectedEnv(env, domain.LadoRoutineEnv, value, envKeysCaseInsensitive)
	}
}

// ladoBaseBranches returns the branches LADO's dispatcher starts a worker of
// rec's project from (ladoqueue workerBase): the project's default branch
// setting unless it is auto, and for a workspace project each registered
// child repository's default branch.
func (m *Manager) ladoBaseBranches(ctx context.Context, rec domain.SessionRecord) []string {
	if m.store == nil || rec.ProjectID == "" {
		return nil
	}
	project, ok, err := m.store.GetProject(ctx, string(rec.ProjectID))
	if err != nil || !ok {
		if err != nil {
			m.logger.Warn("LADO could not read a worker's project; its push guard keeps only main, master and the remote's default branch",
				"sessionID", rec.ID, "projectID", rec.ProjectID, "err", err)
		}
		return nil
	}
	branches := []string{project.Config.WorktreeBaseBranch()}
	if project.Kind.WithDefault() != domain.ProjectKindWorkspace {
		return branches
	}
	repos, err := m.store.ListWorkspaceRepos(ctx, project.ID)
	if err != nil {
		m.logger.Warn("LADO could not list a workspace's repositories; its push guard keeps the project's branch only",
			"sessionID", rec.ID, "projectID", rec.ProjectID, "err", err)
		return branches
	}
	for _, repo := range repos {
		branches = append(branches, repo.DefaultBranch)
	}
	return branches
}

// applyLadoBrowserEnv marks env with domain.LadoBrowserEnv when rec's role may
// open the isolated browser (domain.LadoBrowserEnabledFor, issue #189): a
// single, part or integration worker, unless its project turned the browser
// off for that role (issue #193). Every other session loses the mark, so a
// project's or the daemon's own environment cannot hand it on. On Codex the
// mark goes on whatever the session's permission mode, which may change
// between turns; `ao lado browser` itself refuses inside a sandbox.
func (m *Manager) applyLadoBrowserEnv(ctx context.Context, rec domain.SessionRecord, env map[string]string) {
	if env == nil {
		return
	}
	if !m.ladoBrowserOn(ctx, rec) {
		deleteProtectedEnv(env, domain.LadoBrowserEnv, envKeysCaseInsensitive)
		return
	}
	setProtectedEnv(env, domain.LadoBrowserEnv, "1", envKeysCaseInsensitive)
}

// ladoBrowserOn reports whether the browser is on for rec's role in its
// project. Without a settings source the project turned nothing off; settings
// LADO cannot read leave the browser off, so a store error never opens it in
// a project that turned it off.
func (m *Manager) ladoBrowserOn(ctx context.Context, rec domain.SessionRecord) bool {
	if !domain.LadoBrowserEnabledFor(rec.ClientRequestID) {
		return false
	}
	if m.ladoBrowserSettings == nil {
		return true
	}
	settings, err := m.ladoBrowserSettings.LadoProjectSettings(ctx, rec.ProjectID)
	if err != nil {
		m.logger.Warn("LADO could not read a project's browser roles; the session starts without the browser",
			"sessionID", rec.ID, "projectID", rec.ProjectID, "err", err)
		return false
	}
	return domain.LadoBrowserEnabledWith(rec.ClientRequestID, settings.BrowserRoles)
}
