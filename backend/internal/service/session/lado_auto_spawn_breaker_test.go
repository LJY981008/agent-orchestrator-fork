package session

import (
	"context"
	"fmt"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// LADO fork (#135): a LADO mode refusal of an automation is policy, so it
// never pauses automatic starts and hides its own reason behind the pause.
func TestLadoAutomationRefusalDoesNotPauseAutomaticStarts(t *testing.T) {
	svc, _, fc, attempts := newBreakerService(t)
	fc.spawnErr = fmt.Errorf("spawn: %w", apierr.Conflict(domain.LadoAutomationRefusedCode,
		"This project is in LADO mode: an automation that changes code cannot start here.",
		map[string]any{"projectId": "mer", "reason": domain.LadoAutomationRefusedWrites}))
	runID := domain.AutomationRunID("run-1")
	scheduled := ports.SpawnConfig{ProjectID: "mer", Kind: domain.KindWorker, AutomationRunID: &runID, AutomationID: "automation-1"}
	for i := 0; i < autoSpawnFailureLimit+1; i++ {
		_, _, _, err := svc.Spawn(context.Background(), scheduled)
		if code := spawnCode(err); code != domain.LadoAutomationRefusedCode {
			t.Fatalf("scheduled start %d = %v (%s), want %s and no pause", i+1, err, code, domain.LadoAutomationRefusedCode)
		}
	}
	if *attempts != autoSpawnFailureLimit+1 {
		t.Fatalf("attempts = %d, want every start tried", *attempts)
	}
	if pauses := svc.AutoSpawnPauses(context.Background(), domain.ProjectRecord{ID: "mer", Config: domain.ProjectConfig{AgentConfig: domain.AgentConfig{Model: "old-model"}}}); len(pauses) != 0 {
		t.Fatalf("pauses = %+v, want none", pauses)
	}
}

// Tracker intake refused for want of a LADO task still counts, as before.
func TestLadoTaskRequiredStillPausesTrackerIntake(t *testing.T) {
	svc, _, fc, attempts := newBreakerService(t)
	fc.spawnErr = fmt.Errorf("spawn: %w", apierr.Conflict("LADO_TASK_REQUIRED",
		"This project is in LADO mode: workers start only from approved tasks. Create a task instead.",
		map[string]any{"projectId": "mer"}))
	for i := 0; i < autoSpawnFailureLimit; i++ {
		if _, _, _, err := svc.Spawn(context.Background(), intakeStart); spawnCode(err) != "LADO_TASK_REQUIRED" {
			t.Fatalf("intake start %d = %v, want LADO_TASK_REQUIRED", i+1, err)
		}
	}
	if _, _, _, err := svc.Spawn(context.Background(), intakeStart); spawnCode(err) != "AUTO_SPAWN_PAUSED" || *attempts != autoSpawnFailureLimit {
		t.Fatalf("fourth intake start = %v after %d attempts, want AUTO_SPAWN_PAUSED", err, *attempts)
	}
}

// The LADO dispatcher's start carries no parent, creator or automation run, so
// its failures never pause the queue's next attempts (#251).
func TestLadoDispatcherStartsNeverPause(t *testing.T) {
	svc, _, fc, attempts := newBreakerService(t)
	fc.spawnErr = fmt.Errorf("spawn: %w", apierr.Conflict("CHAT_AGENT_TOO_OLD", "Claude Code is too old for Chat.", nil))
	dispatch := ports.SpawnConfig{ProjectID: "mer", Kind: domain.KindWorker, RequestedMode: domain.SessionModeChat,
		ClientRequestID: domain.LadoClientRequestID("entry-1", 1), ClientRequestHash: "hash"}
	for i := 0; i < autoSpawnFailureLimit+1; i++ {
		if _, _, _, err := svc.Spawn(context.Background(), dispatch); spawnCode(err) == "AUTO_SPAWN_PAUSED" {
			t.Fatalf("dispatcher start %d paused: %v", i+1, err)
		}
	}
	if *attempts != autoSpawnFailureLimit+1 {
		t.Fatalf("attempts = %d, want every dispatcher start tried", *attempts)
	}
	if pauses := svc.AutoSpawnPauses(context.Background(), domain.ProjectRecord{ID: "mer", Config: domain.ProjectConfig{AgentConfig: domain.AgentConfig{Model: "old-model"}}}); len(pauses) != 0 {
		t.Fatalf("pauses = %+v, want none", pauses)
	}
}
