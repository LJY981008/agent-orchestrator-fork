package domain

// LADO fork (#187): what a LADO worker's first call carries. A worker LADO
// starts gets only the harness LADO adopted and manages, not the person's own
// ~/.claude (auto memory, plugins, skills, claude.ai connectors), and loses
// the deferred tools and AO prompt sections its role does not use
// (docs/LJY-PRD/TDD.md §9, HARNESS.md §9).

// LadoWorkerContextRole is how much of the worker's context a LADO worker
// keeps: a read-only one (plan designer and critic, gardener, completion
// judge, part reviewer, self-watch analyst) drops the PR, push and container
// sections an execution worker still needs.
type LadoWorkerContextRole string

// Worker context roles.
const (
	LadoWorkerContextReadOnly  LadoWorkerContextRole = "readonly"
	LadoWorkerContextExecution LadoWorkerContextRole = "execution"
)

// LadoSessionEnv marks the launch environment of a LADO worker, so layers
// that see only the environment (the Chat driver) can tell it.
const LadoSessionEnv = "AO_LADO_SESSION"

// Claude Code launch variables a LADO worker gets (names checked against the
// Claude 2.1.348 binary).
const (
	// ladoClaudeDisableAutoMemoryEnv keeps Claude Code from loading and
	// writing the project's auto memory (MEMORY.md).
	ladoClaudeDisableAutoMemoryEnv = "CLAUDE_CODE_DISABLE_AUTO_MEMORY"
	// ladoClaudeAIMCPServersEnv turns off the claude.ai connectors of the
	// signed-in account.
	ladoClaudeAIMCPServersEnv = "ENABLE_CLAUDEAI_MCP_SERVERS"
)

// LadoWorkerContextRoleOf tells the context role of the session a client
// request id names: readonly for every id IsLadoReadOnlyClientRequestID
// takes, execution for any other LADO worker, and ok false for a session LADO
// did not start.
func LadoWorkerContextRoleOf(clientRequestID string) (LadoWorkerContextRole, bool) {
	if !IsLadoWorkerClientRequestID(clientRequestID) {
		return "", false
	}
	if IsLadoReadOnlyClientRequestID(clientRequestID) {
		return LadoWorkerContextReadOnly, true
	}
	return LadoWorkerContextExecution, true
}

// LadoWorkerContextLaunchEnv returns the launch values every LADO worker
// gets: no auto memory, no claude.ai connectors, and the LADO session mark. A
// fresh map each call, so a caller may keep it.
func LadoWorkerContextLaunchEnv() map[string]string {
	return map[string]string{
		ladoClaudeDisableAutoMemoryEnv: "1",
		ladoClaudeAIMCPServersEnv:      "false",
		LadoSessionEnv:                 "1",
	}
}

// LadoWorkerTrimmedTools are the deferred tools a LADO worker never uses:
// scheduling and remote triggers, cross-project sends, notifications,
// worktree switches, design sync, and AO's chat renders. Monitor, the Task
// tools and SendMessage stay. A name a Claude Code version lacks does no
// harm.
var LadoWorkerTrimmedTools = []string{
	"CronCreate",
	"CronDelete",
	"CronList",
	"RemoteTrigger",
	"SendToProject",
	"SendToProjectContext",
	"PushNotification",
	"ScheduleWakeup",
	"EnterWorktree",
	"ExitWorktree",
	"DesignSync",
	"mcp__ao__html_preview",
	"mcp__ao__html_render",
	"mcp__ao__media_post",
}

// LadoWorkerHomeDroppedSettingKeys are the settings a LADO worker's home
// leaves out of the base settings.json and settings.local.json: the person's
// plugins and marketplaces, hooks and output style. A key LADO manages as an
// adopted setting comes back with its managed value. model, permissions, env
// and the login keys stay. AO's and LADO's own hooks live in the workspace's
// .claude/settings.local.json, so the home's hooks key is not theirs.
var LadoWorkerHomeDroppedSettingKeys = []string{
	"enabledPlugins",
	"extraKnownMarketplaces",
	"hooks",
	"outputStyle",
}

// LadoWorkerAutoMemorySetting is the settings key a LADO worker's home sets
// to false, beside the launch variable, so auto memory stays off for a
// Claude Code that reads only one of them.
const LadoWorkerAutoMemorySetting = "autoMemoryEnabled"
