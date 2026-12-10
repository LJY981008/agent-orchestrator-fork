package domain

import (
	"maps"
	"testing"
)

func TestLadoClaudeFixedLaunchEnv(t *testing.T) {
	got := LadoClaudeFixedLaunchEnv(HarnessClaudeCode)
	want := map[string]string{"CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG": "1"}
	if !maps.Equal(got, want) {
		t.Fatalf("claude-code = %v, want %v", got, want)
	}
	// Each call is its own map: a caller that changes one does not change the next.
	got[LadoClaudeAccountDialogEnv] = "0"
	if again := LadoClaudeFixedLaunchEnv(HarnessClaudeCode); again[LadoClaudeAccountDialogEnv] != "1" {
		t.Fatalf("second call = %v, want a fresh map", again)
	}
	for _, harness := range []AgentHarness{HarnessCodex, AgentHarness(""), AgentHarness("opencode")} {
		if got := LadoClaudeFixedLaunchEnv(harness); got != nil {
			t.Fatalf("%q = %v, want nil", harness, got)
		}
	}
}
