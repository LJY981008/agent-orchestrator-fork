package cli

// LADO fork (#121): right after Claude Code summarizes a session's context
// (SessionStart with source "compact"), the hook hands the session LADO's
// recheck block again: response language, plan scope, protected paths and
// the role's limits. The session manager writes the block to the session's
// prompt folder when it builds the standing instructions
// (session_manager/lado_gate.go); the hook only reads that file, so the
// block goes out even when the daemon is busy or down.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// emitLadoCompactRecheck writes one SessionStart hookSpecificOutput holding
// the session's recheck block when a Claude Code session starts again after
// a compact. It writes nothing for any other agent, event or source, when
// the file is missing, empty or over domain.LadoRecheckMaxBytes. A failure
// is only reported: the hook still exits 0.
func (c *commandContext) emitLadoCompactRecheck(agent, event, sessionID string, payload []byte) {
	if domain.AgentHarness(agent) != domain.HarnessClaudeCode || event != "session-start" || !ladoCompactSource(payload) {
		return
	}
	path := domain.LadoRecheckPath(strings.TrimSpace(os.Getenv("AO_DATA_DIR")), domain.SessionID(sessionID))
	if path == "" {
		return
	}
	block, err := readLadoRecheck(path)
	if err != nil {
		c.reportHookFailure(agent, event, sessionID, err)
		return
	}
	if strings.TrimSpace(block) == "" {
		return
	}
	var out sessionStartHookOutput
	out.HookSpecificOutput.HookEventName = "SessionStart"
	out.HookSpecificOutput.AdditionalContext = block
	if err := json.NewEncoder(c.deps.Out).Encode(out); err != nil {
		c.reportHookFailure(agent, event, sessionID, fmt.Errorf("write LADO recheck: %w", err))
	}
}

// ladoCompactSource reports whether a SessionStart payload says the session
// starts again after a compact.
func ladoCompactSource(payload []byte) bool {
	var p struct {
		Source string `json:"source"`
	}
	if len(payload) == 0 || json.Unmarshal(payload, &p) != nil {
		return false
	}
	return p.Source == "compact"
}

// readLadoRecheck reads the recheck file: "" with no error when it does not
// exist, an error when it cannot be read or is over the limit.
func readLadoRecheck(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // path is rooted in AO's data dir; the session id is bounded by sessionIDPattern.
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read LADO recheck: %w", err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, domain.LadoRecheckMaxBytes+1))
	if err != nil {
		return "", fmt.Errorf("read LADO recheck: %w", err)
	}
	if len(data) > domain.LadoRecheckMaxBytes {
		return "", fmt.Errorf("LADO recheck is over %d bytes; not sent", domain.LadoRecheckMaxBytes)
	}
	return string(data), nil
}
