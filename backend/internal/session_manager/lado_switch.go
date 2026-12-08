package sessionmanager

// LADO fork: LADO's launch values for the target of a live Chat provider
// switch. Upstream's live switch (service/chat provider_switch.go) starts the
// target on a copy of the source's launch, but LADO's parts of a launch depend
// on the agent: the standing instructions LADO manages for a Codex session,
// the MCP servers LADO manages for a Codex Chat session, and the Claude Code
// config home and launch values. The Chat service asks for them here before
// the source stops (service/chat lado_gate.go).

import (
	"context"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// LadoChatSwitchTarget rebuilds the LADO parts of cfg, a copy of the source's
// launch whose Harness names the target, for the target. Without LADO's
// hooks installed it returns cfg as it is.
func (m *Manager) LadoChatSwitchTarget(ctx context.Context, id domain.SessionID, cfg ports.ChatControllerStart) (ports.ChatControllerStart, error) {
	if m.ladoPrompt == nil && m.ladoChatMCP == nil && m.ladoSetupHome == nil && m.ladoClaudeChrome == nil && m.ladoLaunchValues == nil {
		return cfg, nil
	}
	rec, err := m.getRecord(ctx, id)
	if err != nil {
		return cfg, errors.Errorf("LADO switch target %s: %w", id, err)
	}
	target := cfg.Harness
	if m.ladoPrompt != nil && rec.ProjectID != "" {
		project, err := m.loadProject(ctx, rec.ProjectID)
		if err != nil {
			return cfg, errors.Errorf("LADO switch target %s: %w", id, err)
		}
		launch, err := m.launchSourceFor(ctx, rec, project)
		if err != nil {
			return cfg, errors.Errorf("LADO switch target %s: %w", id, err)
		}
		if cfg.SystemPrompt, err = m.launchSystemPrompt(withLadoPromptHarness(ctx, target), rec, launch, true); err != nil {
			return cfg, errors.Errorf("LADO switch target %s: system prompt: %w", id, err)
		}
	}
	if m.ladoChatMCP != nil {
		// The source's list may carry the servers LADO manages for Codex; the
		// target gets AO's and, for Codex, LADO's again.
		managed, err := m.ladoChatMCP(ctx, rec)
		if err != nil {
			return cfg, errors.Errorf("LADO switch target %s: %w", id, err)
		}
		names := make(map[string]bool, len(managed))
		for _, server := range managed {
			names[server.Name] = !strings.EqualFold(server.Name, "ao")
		}
		servers := make([]ports.ChatMCPServerConfig, 0, len(cfg.MCPServers))
		for _, server := range cfg.MCPServers {
			if !names[server.Name] {
				servers = append(servers, server)
			}
		}
		if cfg.MCPServers, err = m.withLadoChatServers(ctx, rec, target, servers); err != nil {
			return cfg, errors.Errorf("LADO switch target %s: %w", id, err)
		}
	}
	agent, ok := m.agents.Agent(target)
	if !ok {
		return cfg, nil
	}
	if prepare := cfg.PrepareControllerEnv; prepare != nil {
		cfg.PrepareControllerEnv = func(launchCtx context.Context, expected domain.SessionControllerOwner) (map[string]string, error) {
			env, err := prepare(launchCtx, expected)
			if err != nil {
				return nil, err
			}
			if err := m.applyLadoSetupHome(launchCtx, agent, id, env); err != nil {
				return nil, err
			}
			return env, nil
		}
	} else if err := m.applyLadoSetupHome(ctx, agent, id, cfg.Env); err != nil {
		return cfg, err
	}
	return cfg, nil
}
