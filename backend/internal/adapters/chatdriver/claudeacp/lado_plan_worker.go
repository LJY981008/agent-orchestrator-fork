package claudeacp

// LADO fork: a LADO plan worker's Claude Code session runs with the read-only
// tool lists of an AO reviewer (docs/LJY-PRD/TDD.md §5.1). The session
// manager marks its environment (domain.LadoPlanWorkerEnv), and the lists go
// to claude-agent-acp in the session's _meta.claudeCode.options, which it
// passes to the Claude Agent SDK. AO's hook command decides each tool call
// as well, so a prompt never waits for a person. A read-only automation
// session of a project in LADO mode (#135) carries the plan worker's mark too
// and gets its own lists. A worker automation session (#164) keeps its
// allowed tools as AO gives them and gets only a list of refused tools, a
// second line behind the hook's guard. Every LADO worker (#187) has the
// deferred tools it never uses refused, so their names leave its first
// context.

import (
	"slices"

	acpdriver "github.com/aoagents/agent-orchestrator/backend/internal/adapters/chatdriver/acp"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// withLadoPlanWorkerTools adds a plan worker's tool lists to meta, and a LADO
// worker's (domain.LadoSessionEnv, issue #187) the deferred tools it never
// uses as refused ones; any other session's meta comes back as it is.
func withLadoPlanWorkerTools(cfg acpdriver.LaunchConfig, meta map[string]any) map[string]any {
	readOnly := cfg.Env[domain.LadoPlanWorkerEnv] == "1" || cfg.Env[domain.LadoReadOnlyAutomationEnv] == "1"
	workerAutomation := cfg.Env[domain.LadoWorkerAutomationEnv] == "1"
	ladoWorker := cfg.Env[domain.LadoSessionEnv] == "1"
	if !readOnly && !workerAutomation && !ladoWorker {
		return meta
	}
	meta, options := ladoClaudeCodeOptions(meta)
	var disallowed []string
	if readOnly {
		var allowed []string
		allowed, disallowed = ladoPlanWorkerToolLists(cfg)
		options["allowedTools"] = allowed
	} else {
		// Issue #214: LADO refuses AO's subagents, so its sessions do not get
		// the agent tool that starts them pre-approved.
		withoutAllowedTool(options, ladoSubagentStartTool)
		// Issue #164: a worker automation keeps AO's allowed tools and gets
		// its refused tools on top of any the meta already names. A LADO
		// worker does the same with its trimmed tools.
		existing, _ := options["disallowedTools"].([]string)
		disallowed = append([]string(nil), existing...)
		if workerAutomation {
			disallowed = withTools(disallowed, domain.LadoWorkerAutomationDisallowedTools)
		}
	}
	if ladoWorker {
		disallowed = withTools(disallowed, domain.LadoWorkerTrimmedTools)
	}
	options["disallowedTools"] = disallowed
	return meta
}

// ladoSubagentStartTool is the tool upstream allows every working session.
const ladoSubagentStartTool = "mcp__ao__subagent_start"

// withoutAllowedTool takes tool out of options' allowed tools, and the list
// with it once it is empty.
func withoutAllowedTool(options map[string]any, tool string) {
	allowed, _ := options["allowedTools"].([]string)
	if !slices.Contains(allowed, tool) {
		return
	}
	kept := slices.DeleteFunc(slices.Clone(allowed), func(name string) bool { return name == tool })
	if len(kept) == 0 {
		delete(options, "allowedTools")
		return
	}
	options["allowedTools"] = kept
}

// withTools adds each of tools that list lacks, in order.
func withTools(list, tools []string) []string {
	for _, tool := range tools {
		if !slices.Contains(list, tool) {
			list = append(list, tool)
		}
	}
	return list
}

// ladoClaudeCodeOptions returns meta, made when it is nil, and its
// claudeCode.options, making each level it lacks.
func ladoClaudeCodeOptions(meta map[string]any) (map[string]any, map[string]any) {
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
	return meta, options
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
