package sessionmanager

// LADO fork: the launch environment of an automation session of a project in
// LADO mode, read-only (issue #135) or worker (issue #164,
// docs/LJY-PRD/TDD.md §6). Its marks select
// the automation's rules in AO's hook command and the Chat driver's tool
// lists; they go on with setProtectedEnv, so no project or user environment
// overrides them.

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// ladoAutomationLauncher is the worker gate's side of an automation launch
// (ladogate.Gate.LaunchLadoAutomation): the access the session starts with,
// the allowances to hand a read-only one, and whether it is an automation
// session of a project in LADO mode, or an error when it cannot tell. The gate
// records the launch in the same call, so the environment and the record
// carry the same access and allowances.
type ladoAutomationLauncher interface {
	LaunchLadoAutomation(ctx context.Context, id domain.SessionID) (domain.LadoAutomationAccess, []domain.LadoAutomationAllowance, bool, error)
}

// ladoAutomationEnvKeys are the marks of an automation session, read-only
// (#135) or worker (#164).
var ladoAutomationEnvKeys = []string{
	domain.LadoReadOnlyAutomationEnv, domain.LadoAutomationArtifactDirEnv, domain.LadoAutomationAllowancesEnv, domain.LadoWorkerAutomationEnv,
}

// markLadoAutomationEnv marks the launch environment of an automation session
// of a project in LADO mode. A read-only one gets domain.LadoPlanWorkerEnv for
// the hook's read-only path, domain.LadoReadOnlyAutomationEnv for the
// automation's rules on it, the session's artifact folder, the only place it
// writes files, and its extra allowances as JSON ("[]" for none). A worker one
// (#164) gets domain.LadoWorkerAutomationEnv alone, for the hook's guard
// against exporting code and moving other sessions, and loses every read-only
// mark. Either loses a gardener mark and a self-watch analyst mark (#170) it
// inherited. Any other session loses
// the automation marks, so none passes from a base environment. Without a
// gate it does nothing. When the gate cannot tell whether the session is an
// automation session it returns the error, and the caller fails the launch: a
// LADO mode automation never starts unmarked.
func (m *Manager) markLadoAutomationEnv(ctx context.Context, rec domain.SessionRecord, env map[string]string) error {
	if env == nil || m.workGate == nil {
		return nil
	}
	launcher, ok := m.workGate.(ladoAutomationLauncher)
	if !ok {
		return nil
	}
	access, allowances, automation, err := launcher.LaunchLadoAutomation(ctx, rec.ID)
	if err != nil {
		return errors.Errorf("LADO automation check: %w", err)
	}
	if !automation {
		for _, key := range ladoAutomationEnvKeys {
			deleteProtectedEnv(env, key, envKeysCaseInsensitive)
		}
		return nil
	}
	deleteProtectedEnv(env, domain.LadoKnowledgeGardenerEnv, envKeysCaseInsensitive)
	deleteProtectedEnv(env, domain.LadoSelfAnalystEnv, envKeysCaseInsensitive) // #170: no analyst's report command
	if access == domain.LadoAutomationWorker {
		for _, key := range []string{
			domain.LadoPlanWorkerEnv, domain.LadoReadOnlyAutomationEnv, domain.LadoAutomationArtifactDirEnv, domain.LadoAutomationAllowancesEnv,
		} {
			deleteProtectedEnv(env, key, envKeysCaseInsensitive)
		}
		setProtectedEnv(env, domain.LadoWorkerAutomationEnv, "1", envKeysCaseInsensitive)
		return nil
	}
	deleteProtectedEnv(env, domain.LadoWorkerAutomationEnv, envKeysCaseInsensitive)
	setProtectedEnv(env, domain.LadoPlanWorkerEnv, "1", envKeysCaseInsensitive)
	setProtectedEnv(env, domain.LadoReadOnlyAutomationEnv, "1", envKeysCaseInsensitive)
	setProtectedEnv(env, domain.LadoAutomationArtifactDirEnv, m.artifactDir(rec.ID), envKeysCaseInsensitive)
	setProtectedEnv(env, domain.LadoAutomationAllowancesEnv, domain.LadoAutomationAllowancesJSON(allowances), envKeysCaseInsensitive)
	return nil
}

// markLadoAutomationEnvFor reads the session's record and marks its launch
// environment (markLadoAutomationEnv). A record that cannot be read still
// asks the gate, which reads the session itself.
func (m *Manager) markLadoAutomationEnvFor(ctx context.Context, id domain.SessionID, env map[string]string) error {
	if env == nil || m.workGate == nil {
		return nil
	}
	rec, err := m.getRecord(ctx, id)
	if err != nil {
		rec = domain.SessionRecord{ID: id}
	}
	return m.markLadoAutomationEnv(ctx, rec, env)
}
