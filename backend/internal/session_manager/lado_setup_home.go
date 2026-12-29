package sessionmanager

// LADO fork: the config home that carries LADO's managed setup into every
// Claude Code session AO launches (docs/LJY-PRD/HARNESS.md §9). A terminal
// launch gets it at the top of prepareWorkspace, before AO writes the
// workspace's trust into <CLAUDE_CONFIG_DIR>/.claude.json, so the trust lands
// in the home. A Chat controller gets it on the environment its
// PrepareControllerEnv returns, which the Chat drivers launch with in place
// of the base environment.

import (
	"context"
	"reflect"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// SetLadoSetupHome installs LADO's Claude Code config homes. The daemon calls
// it before anything can spawn; nil keeps upstream behavior.
func (m *Manager) SetLadoSetupHome(home ports.LadoSetupHome) {
	m.ladoSetupHome = home
}

// applyLadoSetupHome points a Claude Code launch environment at the session's
// LADO config home. It runs after augmentAgentRuntimeEnv, whose setup-token
// injection skips a launch that names CLAUDE_CONFIG_DIR. An error fails the
// launch rather than start the session without its managed setup. A LADO
// plan worker's environment is marked too (domain.LadoPlanWorkerEnv): AO's
// hook command then decides each of its tool calls, and the Chat driver passes
// its tool lists (docs/LJY-PRD/TDD.md §5.1). A knowledge gardener is a
// read-only session too and is marked the same way (markLadoReadOnlyEnv), and
// so is a read-only automation session, with its artifact folder and extra
// allowances (markLadoAutomationEnv, issue #135); a worker automation session
// gets its own mark instead (issue #164). An execution worker's is marked
// with its base branches (applyLadoWorkerEnv), so the hook command refuses
// its pushes to them. LADO's other launch values
// (applyLadoLaunchEnv) go on first, for the agent being started: during a
// switch to Claude Code the stored harness still names the old agent. They do
// not wait for a config home: a project in LADO mode gets its compact window
// whether or not LADO manages its Claude setup. A Codex start gets its launch
// values and a read-only session's mark here too, as it has no config home
// (applyLadoCodexSetup). Every Claude Code start that
// gets past the no-LADO-hooks return gets the account dialog switch
// (domain.LadoClaudeFixedLaunchEnv, issue #120) over the project's value.
// Every start, of any agent, first loses an inherited AO_LADO_ROUTINE (issue
// #196), before any return: only an execution worker's start sets it again,
// from its project's routine settings (applyLadoWorkerEnv). The same goes for
// an inherited AO_LADO_OWNER (issue #249): only an execution worker's start
// sets it again, with this installation's key. Every start of any agent, a
// Codex start included, also gets its CPU priority mark (issue #248) and an
// execution worker its CPU cap and build tool limits (issue #257) here.
func (m *Manager) applyLadoSetupHome(ctx context.Context, agent ports.Agent, id domain.SessionID, env map[string]string) error {
	if env == nil {
		return nil
	}
	deleteProtectedEnv(env, domain.LadoRoutineEnv, envKeysCaseInsensitive)
	deleteProtectedEnv(env, domain.LadoOwnerEnv, envKeysCaseInsensitive)
	m.applyLadoLowPriorityEnv(ctx, id, env)  // issue #248: before every return, for every agent
	m.applyLadoCPULimitEnv(ctx, id, env)     // issue #257: likewise
	m.applyLadoGradleDaemonEnv(ctx, id, env) // issue #264: after both marks
	clearLadoHeavyEnv(env)                   // issue #257: applyLadoWorkerEnv puts AO_LADO_HEAVY back on a worker
	if !m.isClaudeCodeAgent(agent) {
		if m.isAgentFor(agent, domain.HarnessCodex) {
			return m.applyLadoCodexSetup(ctx, id, env)
		}
		return nil
	}
	// Issues #135, #164: an automation session is marked whether or not
	// LADO manages the project's Claude setup, so before the return below. A
	// session the gate cannot tell about does not launch.
	if err := m.markLadoAutomationEnvFor(ctx, id, env); err != nil {
		return err
	}
	if m.ladoSetupHome == nil && m.ladoClaudeChrome == nil && m.ladoLaunchValues == nil && m.ladoRoutineEnv == nil && m.ladoBrowserSettings == nil && m.ladoOwnerKey == "" && m.ladoHeavy == nil {
		return nil
	}
	// Issue #120: before the record is read, so a start whose record cannot
	// be read still gets it.
	for key, value := range domain.LadoClaudeFixedLaunchEnv(domain.HarnessClaudeCode) {
		setProtectedEnv(env, key, value, envKeysCaseInsensitive)
	}
	rec, err := m.getRecord(ctx, id)
	if err != nil {
		if m.ladoSetupHome == nil {
			// Launch values alone never fail a launch.
			return nil
		}
		return errors.Errorf("LADO setup home: %w", err)
	}
	m.applyLadoLaunchEnv(ctx, rec, domain.HarnessClaudeCode, env)
	m.applyLadoWorkerEnv(ctx, rec, env)  // issue #44: base branch push guard
	m.applyLadoBrowserEnv(ctx, rec, env) // issues #189, #193: the isolated browser's role mark
	applyLadoWorkerContextEnv(env, rec)  // issue #187: a LADO worker's first context
	if m.ladoSetupHome == nil {
		return nil
	}
	markLadoReadOnlyEnv(rec, env)
	vars, err := m.ladoSetupHome.PrepareClaudeHome(ctx, ports.LadoSetupHomeInput{
		SessionID:       id,
		ProjectID:       rec.ProjectID,
		ClientRequestID: rec.ClientRequestID,
		Env:             env,
	})
	if err != nil {
		return err
	}
	for key, value := range vars {
		setProtectedEnv(env, key, value, envKeysCaseInsensitive)
	}
	return nil
}

// applyLadoCodexSetup is applyLadoSetupHome for a Codex start: LADO's launch
// values, an execution worker's mark and routine settings (#196, which
// ladoroutine.ForLaunch needs both of), and a read-only LADO session's mark
// (#171). A Codex plan worker,
// critic or gardener runs in the rules' ceiling, bypass-permissions included,
// so its launch environment carries the mark as a Claude Code one does, on
// top of the Chat base environment's (chatMCPServers). As on Claude Code, a
// record LADO cannot read fails the start while LADO manages setup homes,
// rather than start a read-only session unmarked; launch values alone never
// fail a launch.
func (m *Manager) applyLadoCodexSetup(ctx context.Context, id domain.SessionID, env map[string]string) error {
	if m.ladoSetupHome == nil && m.ladoLaunchValues == nil && m.ladoRoutineEnv == nil && m.ladoBrowserSettings == nil && m.ladoOwnerKey == "" && m.ladoHeavy == nil {
		return nil
	}
	rec, err := m.getRecord(ctx, id)
	if err != nil {
		if m.ladoSetupHome == nil {
			return nil
		}
		return errors.Errorf("LADO Codex launch: %w", err)
	}
	if m.ladoLaunchValues != nil {
		m.applyLadoLaunchEnv(ctx, rec, domain.HarnessCodex, env)
	}
	m.applyLadoWorkerEnv(ctx, rec, env) // issues #196, #249, #257: the routine settings, the owner mark and the plan's test commands
	markLadoReadOnlyEnv(rec, env)
	m.applyLadoBrowserEnv(ctx, rec, env) // issues #189, #193
	return nil
}

// isClaudeCodeAgent reports whether agent is the adapter AO resolves for
// Claude Code.
func (m *Manager) isClaudeCodeAgent(agent ports.Agent) bool {
	return m.isAgentFor(agent, domain.HarnessClaudeCode)
}

// sameAgent reports whether two adapters are the same one. == on interfaces
// panics for an adapter type that is not comparable.
func sameAgent(a, b ports.Agent) bool {
	t := reflect.TypeOf(a)
	return t == reflect.TypeOf(b) && t.Comparable() && a == b
}

// markLadoReadOnlyEnv marks the launch environment of a read-only LADO
// session (domain.IsLadoReadOnlyClientRequestID): a plan worker, a knowledge
// gardener, a completion judge, a part reviewer and a self-watch analyst all
// get domain.LadoPlanWorkerEnv, so the Chat driver passes the read-only tool
// lists and AO's hook command decides each tool call. A gardener gets
// domain.LadoKnowledgeGardenerEnv too, so the hook allows its knowledge
// commands (#113); a completion judge gets domain.LadoCompletionJudgeEnv, so
// the hook allows its verdict command only (#122); a part reviewer gets
// domain.LadoPartReviewerEnv, so the hook allows its submit command (#106);
// and a self-watch analyst gets domain.LadoSelfAnalystEnv, so the hook allows
// its report command only (#170). A read-only session loses a gardener mark
// it inherited, which would allow it more commands. Every session that is no
// judge loses an inherited judge mark, every one that is no part reviewer an
// inherited part reviewer mark and every one that is no analyst an inherited
// analyst mark, so no execution inherits a read-only hook path from a base
// environment; other sessions keep the rest as before.
func markLadoReadOnlyEnv(rec domain.SessionRecord, env map[string]string) {
	if env == nil {
		return
	}
	if !domain.IsLadoPartReviewerClientRequestID(rec.ClientRequestID) {
		deleteProtectedEnv(env, domain.LadoPartReviewerEnv, envKeysCaseInsensitive)
	}
	judge := domain.IsLadoJudgeClientRequestID(rec.ClientRequestID)
	if !judge {
		deleteProtectedEnv(env, domain.LadoCompletionJudgeEnv, envKeysCaseInsensitive)
	}
	analyst := domain.IsLadoSelfAnalystClientRequestID(rec.ClientRequestID)
	if !analyst {
		deleteProtectedEnv(env, domain.LadoSelfAnalystEnv, envKeysCaseInsensitive)
	}
	if !domain.IsLadoReadOnlyClientRequestID(rec.ClientRequestID) {
		return
	}
	setProtectedEnv(env, domain.LadoPlanWorkerEnv, "1", envKeysCaseInsensitive)
	if judge {
		setProtectedEnv(env, domain.LadoCompletionJudgeEnv, "1", envKeysCaseInsensitive)
	}
	if analyst {
		setProtectedEnv(env, domain.LadoSelfAnalystEnv, "1", envKeysCaseInsensitive)
	}
	if domain.IsLadoGardenerClientRequestID(rec.ClientRequestID) {
		setProtectedEnv(env, domain.LadoKnowledgeGardenerEnv, "1", envKeysCaseInsensitive)
	} else {
		deleteProtectedEnv(env, domain.LadoKnowledgeGardenerEnv, envKeysCaseInsensitive)
	}
	if domain.IsLadoPartReviewerClientRequestID(rec.ClientRequestID) {
		setProtectedEnv(env, domain.LadoPartReviewerEnv, "1", envKeysCaseInsensitive)
	}
}
