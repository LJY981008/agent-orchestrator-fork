package claudeacp

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	acpdriver "github.com/aoagents/agent-orchestrator/backend/internal/adapters/chatdriver/acp"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// A plan worker's session gets the read-only tool lists next to AO's
// standing instructions; any other session's meta stays as it was.
func TestClaudeSessionMetaGivesPlanWorkersTheirToolLists(t *testing.T) {
	cfg := acpdriver.LaunchConfig{SystemPrompt: "Plan only.", Env: map[string]string{domain.LadoPlanWorkerEnv: "1"}}
	meta := claudeSessionMeta(cfg)
	options, _ := meta["claudeCode"].(map[string]any)["options"].(map[string]any)
	allowed, _ := options["allowedTools"].([]string)
	disallowed, _ := options["disallowedTools"].([]string)
	if !slices.Contains(allowed, "Read") || !slices.Contains(allowed, "Bash(git log:*)") || slices.Contains(allowed, "Edit") {
		t.Fatalf("allowed = %v", allowed)
	}
	for _, tool := range []string{"Edit", "Write", "NotebookEdit", "Bash(git commit:*)", "Bash(git push:*)", "Bash(gh pr create:*)", "Bash(gh pr merge:*)"} {
		if !slices.Contains(disallowed, tool) {
			t.Fatalf("disallowed = %v, want %s", disallowed, tool)
		}
	}
	// upstream appends its task-tracking note after the standing instructions.
	if prompt, _ := meta["systemPrompt"].(map[string]any); !strings.HasPrefix(fmt.Sprint(prompt["append"]), "Plan only.") {
		t.Fatalf("system prompt = %v", meta["systemPrompt"])
	}
	if meta := claudeSessionMeta(acpdriver.LaunchConfig{Env: map[string]string{domain.LadoPlanWorkerEnv: "1"}}); meta["claudeCode"] == nil {
		t.Fatal("a plan worker without standing instructions got no tool lists")
	}
	other := claudeSessionMeta(acpdriver.LaunchConfig{SystemPrompt: "Work.", Env: map[string]string{}})
	otherOptions, _ := other["claudeCode"].(map[string]any)["options"].(map[string]any)
	// Only upstream's own allowance; LADO sessions lose it (#214).
	if got, _ := otherOptions["allowedTools"].([]string); !slices.Equal(got, []string{ladoSubagentStartTool}) || other["systemPrompt"] == nil {
		t.Fatalf("another session's meta = %v", other)
	}
	if raw, _ := meta["claudeCode"].(map[string]any)["emitRawSDKMessages"]; raw == nil {
		t.Fatal("the plan worker's tool lists replaced upstream's claudeCode settings")
	}
}

// A read-only automation's session gets the automation's tool lists, which
// leave writing to the hook's path check, with each tool its extra
// allowances name allowed; command and HTTP GET items and items the domain
// refuses add nothing.
func TestClaudeSessionMetaGivesReadOnlyAutomationsTheirToolLists(t *testing.T) {
	allowances := `[{"kind":"tool","value":"mcp__claude-in-chrome__read_page"},` +
		`{"kind":"command","value":"psql -X -h db.internal -U readonly app"},` +
		`{"kind":"http_get","value":"https://api.example.com/v1/"},` +
		`{"kind":"tool","value":"NotebookEdit"},{"kind":"tool","value":"mcp__ao__session_spawn"}]`
	lists := func(env map[string]string) (allowed, disallowed []string) {
		meta := claudeSessionMeta(acpdriver.LaunchConfig{SystemPrompt: "Check.", Env: env})
		options, _ := meta["claudeCode"].(map[string]any)["options"].(map[string]any)
		allowed, _ = options["allowedTools"].([]string)
		disallowed, _ = options["disallowedTools"].([]string)
		return allowed, disallowed
	}
	allowed, disallowed := lists(map[string]string{
		domain.LadoPlanWorkerEnv:           "1",
		domain.LadoReadOnlyAutomationEnv:   "1",
		domain.LadoAutomationAllowancesEnv: allowances,
	})
	if !slices.Contains(allowed, "mcp__claude-in-chrome__read_page") || slices.Contains(disallowed, "mcp__claude-in-chrome__read_page") {
		t.Fatalf("the tool allowance: allowed %v, disallowed %v", allowed, disallowed)
	}
	if !slices.Contains(allowed, "Read") || !slices.Contains(allowed, "Bash(git log:*)") {
		t.Fatalf("allowed = %v", allowed)
	}
	for _, tool := range []string{"NotebookEdit", "mcp__ao__session_spawn", "Write", "Edit", "Bash"} {
		if slices.Contains(allowed, tool) {
			t.Fatalf("allowed = %v holds %s", allowed, tool)
		}
	}
	for _, tool := range []string{"NotebookEdit", "Bash(git commit:*)", "Bash(git push:*)", "Bash(gh pr create:*)"} {
		if !slices.Contains(disallowed, tool) {
			t.Fatalf("disallowed = %v, want %s", disallowed, tool)
		}
	}
	// Writing is left to the hook, which admits only the artifact folder.
	for _, tool := range []string{"Write", "Edit", "MultiEdit"} {
		if slices.Contains(disallowed, tool) {
			t.Fatalf("disallowed = %v refuses %s outright", disallowed, tool)
		}
	}
	if len(allowed) != len(domain.LadoReadOnlyAutomationAllowedTools)+1 {
		t.Fatalf("allowed = %v: a command or http_get item became a tool", allowed)
	}

	// Without allowances, or with a broken value, only the fixed lists.
	for _, env := range []string{"[]", "", "{"} {
		allowed, disallowed := lists(map[string]string{domain.LadoPlanWorkerEnv: "1", domain.LadoReadOnlyAutomationEnv: "1", domain.LadoAutomationAllowancesEnv: env})
		if !slices.Equal(allowed, domain.LadoReadOnlyAutomationAllowedTools) || !slices.Equal(disallowed, domain.LadoReadOnlyAutomationDisallowedTools) {
			t.Fatalf("allowances %q: allowed %v, disallowed %v", env, allowed, disallowed)
		}
	}
	// The domain's lists are not changed by a session's allowances.
	if slices.Contains(domain.LadoReadOnlyAutomationAllowedTools, "mcp__claude-in-chrome__read_page") {
		t.Fatal("a session's allowance changed the domain's list")
	}
	// The automation's mark alone selects its lists as well.
	allowed, _ = lists(map[string]string{domain.LadoReadOnlyAutomationEnv: "1"})
	if !slices.Equal(allowed, domain.LadoReadOnlyAutomationAllowedTools) {
		t.Fatalf("automation mark alone: allowed %v", allowed)
	}
	// A plan worker keeps its own lists.
	allowed, disallowed = lists(map[string]string{domain.LadoPlanWorkerEnv: "1", domain.LadoAutomationAllowancesEnv: allowances})
	if !slices.Equal(allowed, domain.LadoPlanWorkerAllowedTools) || !slices.Equal(disallowed, domain.LadoPlanWorkerDisallowedTools) {
		t.Fatalf("plan worker: allowed %v, disallowed %v", allowed, disallowed)
	}
}

// Issue #164: a worker automation session keeps AO's allowed tools and gets
// the worker automation's refused tools; read-only marks win over it.
func TestClaudeSessionMetaGivesWorkerAutomationsRefusedTools(t *testing.T) {
	cfg := acpdriver.LaunchConfig{SystemPrompt: "Check.", Env: map[string]string{domain.LadoWorkerAutomationEnv: "1"}}
	meta := claudeSessionMeta(cfg)
	options, _ := meta["claudeCode"].(map[string]any)["options"].(map[string]any)
	if _, ok := options["allowedTools"]; ok {
		t.Fatalf("a worker automation got allowedTools %v", options["allowedTools"])
	}
	disallowed, _ := options["disallowedTools"].([]string)
	if !slices.Equal(disallowed, domain.LadoWorkerAutomationDisallowedTools) {
		t.Fatalf("disallowed = %v, want %v", disallowed, domain.LadoWorkerAutomationDisallowedTools)
	}
	if prompt, _ := meta["systemPrompt"].(map[string]any); !strings.HasPrefix(fmt.Sprint(prompt["append"]), "Check.") {
		t.Fatalf("system prompt = %v", meta["systemPrompt"])
	}
	// An existing list is kept, the worker automation's added once.
	merged := withLadoPlanWorkerTools(cfg, map[string]any{"claudeCode": map[string]any{"options": map[string]any{
		"disallowedTools": []string{"mcp__*", "Bash(git push:*)"},
	}}})
	got, _ := merged["claudeCode"].(map[string]any)["options"].(map[string]any)["disallowedTools"].([]string)
	if len(got) != len(domain.LadoWorkerAutomationDisallowedTools)+1 || got[0] != "mcp__*" {
		t.Fatalf("merged disallowed = %v", got)
	}
	// A read-only mark wins: the read-only lists.
	both := claudeSessionMeta(acpdriver.LaunchConfig{Env: map[string]string{
		domain.LadoWorkerAutomationEnv: "1", domain.LadoPlanWorkerEnv: "1", domain.LadoReadOnlyAutomationEnv: "1",
	}})
	bothOptions, _ := both["claudeCode"].(map[string]any)["options"].(map[string]any)
	if allowed, _ := bothOptions["allowedTools"].([]string); !slices.Contains(allowed, "Read") {
		t.Fatalf("read-only lists not used: %v", bothOptions)
	}
}

// Issue #187: a LADO worker's session has the deferred tools it never uses
// refused, merged with the read-only lists, a worker automation's and any
// the meta names; a session without the mark keeps its meta.
func TestClaudeSessionMetaTrimsLadoWorkerTools(t *testing.T) {
	disallowedOf := func(meta map[string]any) []string {
		t.Helper()
		options, _ := meta["claudeCode"].(map[string]any)["options"].(map[string]any)
		got, _ := options["disallowedTools"].([]string)
		return got
	}
	wantAll := func(what string, got []string, want ...[]string) {
		t.Helper()
		for _, list := range want {
			for _, tool := range list {
				if !slices.Contains(got, tool) {
					t.Fatalf("%s: disallowed = %v, want %s", what, got, tool)
				}
			}
		}
		seen := map[string]bool{}
		for _, tool := range got {
			if seen[tool] {
				t.Fatalf("%s: %s refused twice in %v", what, tool, got)
			}
			seen[tool] = true
		}
	}

	execution := claudeSessionMeta(acpdriver.LaunchConfig{SystemPrompt: "Work.", Env: map[string]string{domain.LadoSessionEnv: "1"}})
	wantAll("execution", disallowedOf(execution), domain.LadoWorkerTrimmedTools)
	options, _ := execution["claudeCode"].(map[string]any)["options"].(map[string]any)
	if _, ok := options["allowedTools"]; ok {
		t.Fatalf("an execution worker got allowedTools %v", options["allowedTools"])
	}
	if slices.Contains(disallowedOf(execution), "Monitor") || slices.Contains(disallowedOf(execution), "TaskCreate") {
		t.Fatalf("an execution worker lost a tool it uses: %v", disallowedOf(execution))
	}

	plan := claudeSessionMeta(acpdriver.LaunchConfig{Env: map[string]string{domain.LadoSessionEnv: "1", domain.LadoPlanWorkerEnv: "1"}})
	wantAll("plan worker", disallowedOf(plan), domain.LadoPlanWorkerDisallowedTools, domain.LadoWorkerTrimmedTools)
	if allowed, _ := plan["claudeCode"].(map[string]any)["options"].(map[string]any)["allowedTools"].([]string); !slices.Contains(allowed, "Read") {
		t.Fatalf("a plan worker lost its allowed tools: %v", allowed)
	}

	merged := withLadoPlanWorkerTools(acpdriver.LaunchConfig{Env: map[string]string{domain.LadoSessionEnv: "1", domain.LadoWorkerAutomationEnv: "1"}},
		map[string]any{"claudeCode": map[string]any{"options": map[string]any{"disallowedTools": []string{"mcp__*", "CronCreate"}}}})
	got := disallowedOf(merged)
	wantAll("merged", got, []string{"mcp__*"}, domain.LadoWorkerAutomationDisallowedTools, domain.LadoWorkerTrimmedTools)
	if got[0] != "mcp__*" || got[1] != "CronCreate" {
		t.Fatalf("merged disallowed = %v, want the meta's first", got)
	}

	other := claudeSessionMeta(acpdriver.LaunchConfig{SystemPrompt: "Work.", Env: map[string]string{domain.LadoSessionEnv: "0"}})
	if got := disallowedOf(other); len(got) != 0 {
		t.Fatalf("a session without the mark has disallowed %v", got)
	}
}
