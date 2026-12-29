package sessionmanager

// LADO fork: the worker gate's hook points in the session manager
// (docs/LJY-PRD/TDD.md §6), the LADO section of a session's standing
// instructions (§5.1, §6.4), and the branch a worker starts from, which LADO's
// dispatcher checks and records (§5.3).

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// SetWorkGate installs LADO's worker gate. The daemon calls it before anything
// can spawn or send; a nil gate keeps upstream behavior.
func (m *Manager) SetWorkGate(gate ports.WorkGate) {
	m.workGate = gate
}

// LadoWorkGate returns the installed worker gate, nil when none is. The
// daemon hands it to the automation scheduler (issue #135).
func (m *Manager) LadoWorkGate() ports.WorkGate {
	return m.workGate
}

// LadoPromptSection returns LADO's section of a session's standing
// instructions, with empty Text when LADO adds none: an orchestrator's in a
// project in LADO mode, the rules text of a worker LADO dispatched, and the
// instructions LADO manages for a Codex session. ReplacesOrchestratorRole
// says the section defines a LADO project's orchestrator role, so AO's
// default orchestrator role and delegation rules are left out
// (lado_prompt.go). harness is the agent the instructions are for, "" when
// the session's row names it. An error fails the spawn or restore rather
// than starting the session without its section.
type LadoPromptSection func(ctx context.Context, kind domain.SessionKind, projectID domain.ProjectID, sessionID domain.SessionID, harness domain.AgentHarness) (domain.LadoStandingSection, error)

// SetLadoPrompt installs LADO's section. The daemon calls it before any
// session starts or restores; nil keeps upstream behavior.
func (m *Manager) SetLadoPrompt(section LadoPromptSection) {
	m.ladoPrompt = section
}

// ladoPromptSection is the LADO section for a session of a project; the
// source decides by kind and harness. Spawn, restore, resume and agent
// switches all build the system prompt through here, so a rebuilt worker
// keeps its section. harness is the agent a spawn or an agent switch builds
// for, or "" where the session's row names it, which the source reads only
// when its section depends on it.
func (m *Manager) ladoPromptSection(ctx context.Context, kind domain.SessionKind, projectID domain.ProjectID, sessionID domain.SessionID) (domain.LadoStandingSection, error) {
	if m.ladoPrompt == nil || projectID == "" {
		return domain.LadoStandingSection{}, nil
	}
	harness, _ := ctx.Value(ladoPromptHarnessKey{}).(domain.AgentHarness)
	section, err := m.ladoPrompt(ctx, kind, projectID, sessionID, harness)
	if err != nil {
		return section, err
	}
	m.syncLadoRecheck(sessionID, section.Recheck)
	return section, nil
}

// ladoRecheckRename replaces the recheck file; a test swaps it to fail.
var ladoRecheckRename = os.Rename

// ladoRecheckRenameRetry is the wait before the one retry of a failed rename.
var ladoRecheckRenameRetry = 50 * time.Millisecond

// syncLadoRecheck keeps the session's recheck file (#121,
// domain.LadoRecheckPath) in step with the section's Recheck: a block is
// written to a temporary file in the same folder and renamed over the file,
// so the compact hook never reads a cut file; an empty block removes the
// file. Every failure is only logged: the old file, if any, stays and the
// spawn or restore goes on.
func (m *Manager) syncLadoRecheck(sessionID domain.SessionID, block string) {
	path := domain.LadoRecheckPath(m.dataDir, sessionID)
	if path == "" {
		return
	}
	if block == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			m.logger.Warn("LADO recheck: old block not removed", "session", sessionID, "error", errors.Errorf("remove %s: %w", path, err))
		}
		return
	}
	if err := writeLadoRecheck(path, block); err != nil {
		m.logger.Warn("LADO recheck: block not written; any older block stays", "session", sessionID, "error", err)
	}
}

// writeLadoRecheck writes block to path through a temporary file and a
// rename. A rename that fails, as it can on Windows while the hook holds the
// file open, is tried once more after a short wait; then the temporary file
// is removed.
func writeLadoRecheck(path, block string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return errors.Errorf("create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, "."+domain.LadoRecheckFileName+".*.tmp")
	if err != nil {
		return errors.Errorf("create temporary recheck file: %w", err)
	}
	tmpPath := tmp.Name()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil && runtime.GOOS != "windows" {
		_ = tmp.Close()
		return errors.Errorf("chmod %s: %w", tmpPath, err)
	}
	if _, err := tmp.WriteString(block); err != nil {
		_ = tmp.Close()
		return errors.Errorf("write %s: %w", tmpPath, err)
	}
	if err := tmp.Close(); err != nil {
		return errors.Errorf("close %s: %w", tmpPath, err)
	}
	if err := ladoRecheckRename(tmpPath, path); err != nil {
		time.Sleep(ladoRecheckRenameRetry)
		if err := ladoRecheckRename(tmpPath, path); err != nil {
			return errors.Errorf("replace %s: %w", path, err)
		}
	}
	keep = true
	return nil
}

// ladoPromptHarnessKey carries the agent a system prompt is built for where
// the session's row does not name it yet: a spawn, whose row from a task
// preparation gets its harness only after the prompt is built, and an agent
// switch's target. A context value keeps each of those upstream calls to one
// changed line.
type ladoPromptHarnessKey struct{}

func withLadoPromptHarness(ctx context.Context, harness domain.AgentHarness) context.Context {
	return context.WithValue(ctx, ladoPromptHarnessKey{}, harness)
}

// ResolveDefaultBranch resolves the branch a repository's worktrees start
// from, given the branch its project configures ("" for the repository's own
// default), the way a spawn resolves it. A workspace that cannot resolve
// branches reports ports.ErrWorkspaceDefaultBranchUnresolved.
func (m *Manager) ResolveDefaultBranch(ctx context.Context, repoPath, configuredBranch string) (ports.WorkspaceDefaultBranch, error) {
	refresher, ok := m.workspace.(ports.WorkspaceDefaultBranchRefresher)
	if !ok {
		return ports.WorkspaceDefaultBranch{}, ports.ErrWorkspaceDefaultBranchUnresolved
	}
	return refresher.ResolveDefaultBranch(ctx, repoPath, configuredBranch)
}

// ladoMadeSpawn reports a session LADO starts (#251): it runs with the agent,
// model and mode LADO resolved, so Settings' saved model and permission
// defaults (#11664, #11698) never reach it.
func ladoMadeSpawn(cfg ports.SpawnConfig) bool {
	return domain.IsLadoWorkerClientRequestID(cfg.ClientRequestID)
}

// ladoRefusesEarlyTaskAgent reports an agent the new-task page would start
// ahead of its send (#11816) that the gate refuses as a spawn of the
// preparation's project: in a LADO project the send is refused, so no agent
// starts there before it. A stop (nil cfg) always runs.
func (m *Manager) ladoRefusesEarlyTaskAgent(ctx context.Context, prep *taskPreparation, cfg *ports.SpawnConfig) bool {
	if cfg == nil || m.workGate == nil {
		return false
	}
	spawn := *cfg
	spawn.ProjectID = domain.ProjectID(prep.project.ID)
	if err := m.workGate.AuthorizeSpawn(ctx, spawn); err != nil {
		m.logger.Info("LADO gate: no early agent for a prepared task", "session", prep.record.ID, "reason", err)
		return true
	}
	return false
}

func (m *Manager) authorizeLadoSpawn(ctx context.Context, cfg ports.SpawnConfig) error {
	if m.workGate == nil {
		return nil
	}
	return m.workGate.AuthorizeSpawn(ctx, cfg)
}

// authorizeLadoExecutionChange asks the gate before an agent switch or an
// interface transition of a session.
func (m *Manager) authorizeLadoExecutionChange(ctx context.Context, id domain.SessionID) error {
	if m.workGate == nil {
		return nil
	}
	return m.workGate.AuthorizeExecutionChange(ctx, id)
}

// authorizeLadoProviderSwitch asks the gate before a provider switch of rec
// (provider_switch_tui.go, chat_cold_switch.go): a switch to another agent or
// another model is an execution change, and a switch that only changes the
// approval mode must stay under an execution's ceiling. An account move on
// the same agent and model (StartAccountTransition, upstream's usage-limit
// handoff) is no provider switch and is not asked about, nor is an effort
// change.
func (m *Manager) authorizeLadoProviderSwitch(ctx context.Context, rec domain.SessionRecord, request domain.ProviderSwitchRequest) error {
	if m.workGate == nil {
		return nil
	}
	if rec.Harness != request.TargetHarness || (request.Model != "" && !strings.EqualFold(request.Model, rec.Metadata.Model)) {
		return m.workGate.AuthorizeExecutionChange(ctx, rec.ID)
	}
	if request.PermissionMode != "" && ports.NormalizePermissionMode(request.PermissionMode) != ports.NormalizePermissionMode(rec.Metadata.Permissions) {
		return m.workGate.AuthorizeConfigMode(ctx, rec.ID, ports.NormalizePermissionMode(request.PermissionMode))
	}
	return nil
}

// authorizeLadoRestore asks the gate before a person restores or resumes a
// session.
func (m *Manager) authorizeLadoRestore(ctx context.Context, id domain.SessionID) error {
	if m.workGate == nil {
		return nil
	}
	return m.workGate.AuthorizeRestore(ctx, id)
}

// authorizeLadoTransfer asks the gate before a session is prepared to move to
// another computer (transfer.go): before the move is marked and before the
// agent stops.
func (m *Manager) authorizeLadoTransfer(ctx context.Context, id domain.SessionID) error {
	if m.workGate == nil {
		return nil
	}
	return m.workGate.AuthorizeTransfer(ctx, id)
}

// authorizeLadoRestoreModel asks the gate before a restore relaunches rec on
// another model (RestoreWithSettings, upstream #9403): that is an execution
// change, like a provider switch to another model. A pick that keeps the
// model, names none, or changes only the effort is not asked about.
func (m *Manager) authorizeLadoRestoreModel(ctx context.Context, rec domain.SessionRecord, model string) error {
	if model == "" || strings.EqualFold(model, rec.Metadata.Model) {
		return nil
	}
	return m.authorizeLadoExecutionChange(ctx, rec.ID)
}

func (m *Manager) authorizeLadoSend(ctx context.Context, id domain.SessionID, message string, options ports.MessageDeliveryOptions) error {
	if m.workGate == nil {
		return nil
	}
	return m.workGate.AuthorizeSend(ctx, id, ladoSendOrigin(message, options))
}

// ladoSendOrigin reads who sent a message from its delivery facts. A named
// sender session wins over every other fact, so a message from another session
// cannot pass as a person's or as a report relay. `ao send` names its session
// whenever it runs inside one (cli/send.go).
func ladoSendOrigin(message string, options ports.MessageDeliveryOptions) ports.SendOrigin {
	switch {
	case options.SenderSessionID != "":
		return ports.SendOriginSession
	case options.AuthoredByUser:
		return ports.SendOriginHuman
	}
	if _, ok := domain.CoordinationDeliveryID(message); ok {
		return ports.SendOriginCoordination
	}
	return ports.SendOriginDaemon
}
