package claudecode

import (
	"os"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/hooksjson"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// ladoGuardEnvs are the launch marks whose sessions `ao hooks` guards on
// PreToolUse and PermissionRequest (internal/cli lado_*_guard.go).
var ladoGuardEnvs = []string{
	domain.LadoPlanWorkerEnv,
	domain.LadoWorkerEnv,
	domain.LadoReadOnlyAutomationEnv,
	domain.LadoWorkerAutomationEnv,
	domain.LadoOrchestratorEnv,
}

// ladoChatHooks is the Chat session's hook manager. LADO fork (#251): upstream
// #12045 left the matcherless PreToolUse, PermissionRequest and SessionStart
// hooks out of Chat sessions, but the LADO guards and the compact recheck
// (#121) answer them. A session launched with a guard mark gets the first two
// back, and one with a recheck file gets SessionStart. Any other Chat session
// keeps upstream's set.
func ladoChatHooks(cfg ports.WorkspaceHookConfig) hooksjson.Manager {
	guarded := ladoGuardedLaunch(cfg.Env)
	recheck := ladoRecheckPending(cfg)
	if !guarded && !recheck {
		return claudeChatHooks
	}
	managed := make([]hooksjson.HookSpec, 0, len(claudeChatManagedHooks))
	for _, spec := range claudeChatManagedHooks {
		switch spec.Event {
		case "PreToolUse", "PermissionRequest":
			if guarded {
				spec = claudeManagedHook(spec.Event)
			}
		case "SessionStart":
			if recheck {
				spec = claudeManagedHook(spec.Event)
			}
		}
		managed = append(managed, spec)
	}
	manager := claudeChatHooks
	manager.Managed = managed
	return manager
}

func ladoGuardedLaunch(env map[string]string) bool {
	for key, value := range env {
		for _, mark := range ladoGuardEnvs {
			if strings.EqualFold(key, mark) && strings.TrimSpace(value) == "1" {
				return true
			}
		}
	}
	return false
}

func ladoRecheckPending(cfg ports.WorkspaceHookConfig) bool {
	if strings.TrimSpace(cfg.DataDir) == "" || strings.TrimSpace(cfg.SessionID) == "" {
		return false
	}
	_, err := os.Stat(domain.LadoRecheckPath(cfg.DataDir, domain.SessionID(cfg.SessionID)))
	return err == nil
}

func claudeManagedHook(event string) hooksjson.HookSpec {
	for _, spec := range claudeManagedHooks {
		if spec.Event == event {
			return spec
		}
	}
	return hooksjson.HookSpec{Event: event}
}
