package claudeacp

// LADO fork (#196): a LADO execution worker's routine requests — its own ao
// commands, reads, builds, tests and lints in its worktree, writes to its
// artifact folder and the ao MCP tools it reports with — are allowed once
// without asking the developer. ladoroutine decides; this file reads Claude's
// ACP permission request into its Input and answers.
//
// The hook runs after the read-only policy and acp.Config.PermissionPolicy
// (acp client.RequestPermission). Claude Code's own hooks (rule ceiling, push
// and issue guards, plan worker checks) deny before a request ever reaches
// ACP, so the auto-approval never comes ahead of them.

import (
	"context"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"

	acpdriver "github.com/aoagents/agent-orchestrator/backend/internal/adapters/chatdriver/acp"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladoroutine"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// ladoProjectIDEnv is the session's project id in its launch environment
// (session_manager.EnvProjectID).
const ladoProjectIDEnv = "AO_PROJECT_ID"

// ladoRoutinePermissionHook is the SessionPermissionHook of a launch: nil,
// so every request goes to the developer as before, unless the launch is a
// LADO execution worker whose AO_LADO_ROUTINE value turns the auto-approval
// on (ladoroutine.ForLaunch). A plan worker or read-only automation never
// gets one, even if its environment carries the worker marks.
func ladoRoutinePermissionHook(cfg acpdriver.LaunchConfig) acpdriver.SessionPermissionHook {
	if cfg.ReadOnly || cfg.Env[domain.LadoPlanWorkerEnv] == "1" || cfg.Env[domain.LadoReadOnlyAutomationEnv] == "1" {
		return nil
	}
	launch, ok := ladoroutine.ForLaunch(cfg.Env)
	if !ok {
		return nil
	}
	worktree := cfg.WorkspacePath
	record := domain.LadoAutoApproval{
		ProjectID: domain.ProjectID(strings.TrimSpace(cfg.Env[ladoProjectIDEnv])),
		SessionID: cfg.SessionID,
		Harness:   domain.HarnessClaudeCode,
		Cwd:       worktree,
	}
	return func(_ ports.PermissionMode, params acpsdk.RequestPermissionRequest) (acpsdk.PermissionOptionId, bool, acpdriver.PermissionNote) {
		in, subject, reason := ladoRoutineInput(params.ToolCall)
		if reason != "" {
			return "", false, acpdriver.PermissionNote{Reason: reason}
		}
		in.Worktree = worktree
		decision := launch.Decide(in)
		if !decision.Allow {
			return "", false, acpdriver.PermissionNote{Reason: decision.Reason, Category: string(decision.Category)}
		}
		// Allow once only: an "always" answer would let Claude Code allow
		// later commands without asking AO at all.
		id, ok := permissionOption(params.Options, acpsdk.PermissionOptionKindAllowOnce)
		if !ok {
			return "", false, acpdriver.PermissionNote{
				Reason:   "요청에 '이번만 허용' 선택지가 없어 자동으로 답할 수 없음",
				Category: string(decision.Category),
			}
		}
		a := record
		a.Category = decision.Category
		a.Command = subject
		ladoroutine.Record(context.Background(), a)
		return id, true, acpdriver.PermissionNote{}
	}
}

// ladoRoutineInput reads Claude's tool call into a ladoroutine Input and the
// text the auto-approval record keeps. A call it cannot read returns the
// reason to ask instead.
func ladoRoutineInput(tool acpsdk.ToolCallUpdate) (ladoroutine.Input, string, string) {
	name := ladoClaudeToolName(tool)
	input, _ := tool.RawInput.(map[string]any)
	switch name {
	case ladoroutine.ToolBash:
		command, _ := input["command"].(string)
		if strings.TrimSpace(command) == "" {
			return ladoroutine.Input{}, "", "실행할 명령을 읽지 못함"
		}
		return ladoroutine.Input{Tool: ladoroutine.ToolBash, Command: command}, command, ""
	case ladoroutine.ToolWrite, ladoroutine.ToolEdit, ladoroutine.ToolMultiEdit:
		path, _ := input["file_path"].(string)
		if strings.TrimSpace(path) == "" {
			return ladoroutine.Input{}, "", "쓸 파일 경로를 읽지 못함"
		}
		return ladoroutine.Input{Tool: name, Path: path}, name + " " + path, ""
	case "":
		// An empty Tool would read as a command; a call whose tool is unknown
		// asks.
		return ladoroutine.Input{}, "", "요청한 도구를 알 수 없음"
	}
	return ladoroutine.Input{Tool: name}, name, ""
}

// ladoClaudeToolName is the Claude Code tool a permission request is for:
// the adapter's _meta.claudeCode.toolName, or Bash for an execute call
// without it, since Bash is the only tool Claude's ACP adapter reports as
// one.
func ladoClaudeToolName(tool acpsdk.ToolCallUpdate) string {
	if claude, _ := tool.Meta["claudeCode"].(map[string]any); claude != nil {
		if name, _ := claude["toolName"].(string); strings.TrimSpace(name) != "" {
			return strings.TrimSpace(name)
		}
	}
	if tool.Kind != nil && *tool.Kind == acpsdk.ToolKindExecute {
		return ladoroutine.ToolBash
	}
	return ""
}
