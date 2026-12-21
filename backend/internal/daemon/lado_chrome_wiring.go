package daemon

// LADO fork: Claude in Chrome (docs/LJY-PRD/TDD.md). The setting lives in
// <DataDir>/lado/claude-chrome.json; the session manager asks it for the
// CLAUDE_CODE_ENABLE_CFC value of every Claude Code controller it starts.

import (
	"context"
	"log/slog"

	claudecodeagent "github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladochrome"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladosetup"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

// ladoChromeSessions is the session manager's Claude in Chrome hook. Test
// doubles of the session manager need not have it.
type ladoChromeSessions interface {
	SetLadoClaudeChrome(sessionmanager.LadoClaudeChrome)
}

// wireLadoClaudeChrome builds the Claude in Chrome service and, when sessions
// is the session manager, installs it as the launch value source before
// anything spawns or restores.
func wireLadoClaudeChrome(cfg config.Config, store *sqlite.Store, sessions any, log *slog.Logger) *ladochrome.Service {
	chrome := ladochrome.New(ladochrome.Options{
		DataDir: cfg.DataDir, Store: store, Log: log,
		// The native host diagnosis (#185) names the session homes it finds.
		HomesRoot: ladosetup.HomesRoot(cfg.StateDir),
	})
	if hook, ok := sessions.(ladoChromeSessions); ok {
		hook.SetLadoClaudeChrome(chrome)
	}
	return chrome
}

// ladoClaudeInChromeMode is the app-wide Claude in Chrome choice in the LADO
// fork: always Claude's own setting. AO's choice (/settings/claude-in-chrome)
// would be a second one next to LADO's per kind of session, and a saved value
// would restart every open Claude chat, so the app hides it and nothing reads
// what an API client saves.
func ladoClaudeInChromeMode(context.Context) domain.ClaudeInChromeMode {
	return domain.ClaudeInChromeFollow
}

// claudeInChromeEnabled reports whether a Claude launched in workDir with env
// gets Claude in Chrome under mode, for the settings status.
func claudeInChromeEnabled(mode domain.ClaudeInChromeMode, env map[string]string, workDir string) bool {
	claudecodeagent.New().ApplyClaudeInChrome(env, mode)
	return claudecodeagent.ClaudeInChromeEnabled(env, workDir)
}
