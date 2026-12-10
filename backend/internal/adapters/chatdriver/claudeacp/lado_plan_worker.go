package claudeacp

// LADO fork: a LADO plan worker's Claude Code session runs with the read-only
// tool lists of an AO reviewer (docs/LJY-PRD/TDD.md §5.1). The session
// manager marks its environment (domain.LadoPlanWorkerEnv), and the lists go
// to claude-agent-acp in the session's _meta.claudeCode.options, which it
// passes to the Claude Agent SDK. AO's hook command decides each tool call
// as well, so a prompt never waits for a person. A read-only automation
// session of a project in LADO mode (#135) carries the plan worker's mark too
// and gets its own lists.

import (
	"slices"

	acpdriver "github.com/aoagents/agent-orchestrator/backend/internal/adapters/chatdriver/acp"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// withLadoPlanWorkerTools adds a plan worker's tool lists to meta; any other
// session's meta comes back as it is.
func withLadoPlanWorkerTools(cfg acpdriver.LaunchConfig, meta map[string]any) map[string]any {
	if cfg.Env[domain.LadoPlanWorkerEnv] != "1" && cfg.Env[domain.LadoReadOnlyAutomationEnv] != "1" {
		return meta
	}
	if meta == nil {
		meta = map[string]any{}
	}
	claudeCode, _ := meta["claudeCode"].(map[string]any)
	if claudeCode == nil {
		claudeCode = map[string]any{}
		meta["claudeCode"] = claudeCode
	}
	options, _ := claudeCode["options"].(map[string]any)
	if options == nil {
		options = map[string]any{}
		claudeCode["options"] = options
	}
	allowed, disallowed := ladoPlanWorkerToolLists(cfg)
	options["allowedTools"] = allowed
	options["disallowedTools"] = disallowed
	return meta
}

// ladoPlanWorkerToolLists are a marked session's tool lists. A read-only
// automation (#135, domain.LadoReadOnlyAutomationEnv) gets the automation's
// lists, which leave Write, Edit and MultiEdit to the hook's path check, and
// each tool its extra allowances name, checked again with
// domain.ParseLadoAutomationAllowancesEnv, is allowed and taken off the
// disallowed list. Command and HTTP GET allowances stay with the hook, which
// allows each matching Bash call before any permission prompt.
func ladoPlanWorkerToolLists(cfg acpdriver.LaunchConfig) (allowed, disallowed []string) {
	if cfg.Env[domain.LadoReadOnlyAutomationEnv] != "1" {
		return append([]string(nil), domain.LadoPlanWorkerAllowedTools...), append([]string(nil), domain.LadoPlanWorkerDisallowedTools...)
	}
	allowed = append([]string(nil), domain.LadoReadOnlyAutomationAllowedTools...)
	disallowed = append([]string(nil), domain.LadoReadOnlyAutomationDisallowedTools...)
	for _, item := range domain.ParseLadoAutomationAllowancesEnv(cfg.Env[domain.LadoAutomationAllowancesEnv]) {
		if item.Kind != domain.LadoAllowanceTool {
			continue
		}
		if !slices.Contains(allowed, item.Value) {
			allowed = append(allowed, item.Value)
		}
		disallowed = slices.DeleteFunc(disallowed, func(tool string) bool { return tool == item.Value })
	}
	return allowed, disallowed
}
