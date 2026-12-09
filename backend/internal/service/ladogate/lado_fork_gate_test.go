package ladogate_test

// LADO fork: a session fork is a new worker (#138). sessionfork.ForkTurn
// always spawns it as domain.KindWorker under the person's own client request
// id, with no LADO grant, so a project in LADO mode refuses it like any other
// worker that does not come from an approved task (TDD §6). A project without
// LADO mode forks as upstream does.

import (
	"context"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// forkSpawnConfig is the spawn sessionfork.ForkTurn builds for a fork of
// source in project.
func forkSpawnConfig(project domain.ProjectID, source domain.SessionID, mode domain.SessionMode) ports.SpawnConfig {
	return ports.SpawnConfig{
		ProjectID:         project,
		ClientRequestID:   "6f0c2a4e-1d1b-4f7e-9b0a-3f5d2c1e8a77",
		ClientRequestHash: "fork-hash",
		Kind:              domain.KindWorker,
		Harness:           domain.HarnessClaudeCode,
		AgentConfig:       ports.AgentConfig{Model: "claude-opus-5-5", Effort: "high"},
		EffortOverride:    true,
		RequestedMode:     mode,
		DisplayName:       "fork of " + string(source),
		KeepDisplayName:   true,
		Async:             mode == domain.SessionModeChat,
		AgentAccountID:    "account-1",
		Fork: &ports.SpawnFork{
			SourceSessionID: source,
			StartPoint:      "abc123",
			SourceTitle:     "source",
		},
	}
}

func TestLadoForkGateRefusesForksInALadoProject(t *testing.T) {
	gate := newGate(ladoProject(), fakeSessions{})
	for _, mode := range []domain.SessionMode{domain.SessionModeChat, domain.SessionModeTUI} {
		t.Run(string(mode), func(t *testing.T) {
			// The source may be a LADO execution worker: the fork carries
			// none of its grant.
			cfg := forkSpawnConfig("lado", "lado-7", mode)
			requireRefusal(t, gate.AuthorizeSpawn(context.Background(), cfg), "LADO_TASK_REQUIRED")
		})
	}
}

func TestLadoForkGateAllowsForksOutsideLadoMode(t *testing.T) {
	gate := newGate(ladoProject(), fakeSessions{})
	for _, mode := range []domain.SessionMode{domain.SessionModeChat, domain.SessionModeTUI} {
		t.Run(string(mode), func(t *testing.T) {
			// A project whose LADO mode is off, an old LADO worker's included.
			cfg := forkSpawnConfig("plain", "plain-3", mode)
			if err := gate.AuthorizeSpawn(context.Background(), cfg); err != nil {
				t.Fatalf("AuthorizeSpawn = %v, want nil", err)
			}
		})
	}
}
