package domain

// LadoClaudeAccountDialogEnv turns off the question Claude Code 2.1.339 and
// later asks when a conversation started by another account or organization
// is resumed (Exit / Change login / Copy and continue). No person answers it
// in a session AO starts, so it would hold the session (issue #120).
const LadoClaudeAccountDialogEnv = "CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG"

// LadoClaudeFixedLaunchEnv returns the values every start of harness gets,
// whatever the project or its LADO settings: the account dialog switch for
// Claude Code, nil for any other harness. A fresh map each call, so a caller
// may keep it.
func LadoClaudeFixedLaunchEnv(harness AgentHarness) map[string]string {
	if harness != HarnessClaudeCode {
		return nil
	}
	return map[string]string{LadoClaudeAccountDialogEnv: "1"}
}
