package sessionmanager

// LADO fork: the launch environment of a read-only automation session of a
// project in LADO mode (issue #135, docs/LJY-PRD/TDD.md §6). Its marks select
// the automation's rules in AO's hook command and the Chat driver's tool
// lists; they go on with setProtectedEnv, so no project or user environment
// overrides them.

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// ladoAutomationLauncher is the worker gate's side of a read-only automation
// launch (ladogate.Gate.LaunchReadOnlyAutomation): the allowances to hand the
// session, and whether it is one, or an error when it cannot tell. The gate
// records the launch in the same call, so the environment and the record
// carry the same allowances.
type ladoAutomationLauncher interface {
	LaunchReadOnlyAutomation(ctx context.Context, id domain.SessionID) ([]domain.LadoAutomationAllowance, bool, error)
}

// markLadoAutomationEnv marks the launch environment of a read-only
// automation session: domain.LadoPlanWorkerEnv for the hook's read-only path,
// domain.LadoReadOnlyAutomationEnv for the automation's rules on it, the
// session's artifact folder, the only place it writes files, and its extra
// allowances as JSON ("[]" for none). A gardener mark it inherited goes. Any
// other session loses the automation marks, so none passes from a base
// environment. Without a gate it does nothing. When the gate cannot tell
// whether the session is a read-only automation it returns the error, and
// the caller fails the launch: a LADO mode automation never starts unmarked.
func (m *Manager) markLadoAutomationEnv(ctx context.Context, rec domain.SessionRecord, env map[string]string) error {
	if env == nil || m.workGate == nil {
		return nil
	}
	launcher, ok := m.workGate.(ladoAutomationLauncher)
	if !ok {
		return nil
	}
	allowances, readOnly, err := launcher.LaunchReadOnlyAutomation(ctx, rec.ID)
	if err != nil {
		return errors.Errorf("LADO read-only automation check: %w", err)
	}
	if !readOnly {
		for _, key := range []string{domain.LadoReadOnlyAutomationEnv, domain.LadoAutomationArtifactDirEnv, domain.LadoAutomationAllowancesEnv} {
			deleteProtectedEnv(env, key, envKeysCaseInsensitive)
		}
		return nil
	}
	setProtectedEnv(env, domain.LadoPlanWorkerEnv, "1", envKeysCaseInsensitive)
	setProtectedEnv(env, domain.LadoReadOnlyAutomationEnv, "1", envKeysCaseInsensitive)
	setProtectedEnv(env, domain.LadoAutomationArtifactDirEnv, m.artifactDir(rec.ID), envKeysCaseInsensitive)
	setProtectedEnv(env, domain.LadoAutomationAllowancesEnv, domain.LadoAutomationAllowancesJSON(allowances), envKeysCaseInsensitive)
	deleteProtectedEnv(env, domain.LadoKnowledgeGardenerEnv, envKeysCaseInsensitive)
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
