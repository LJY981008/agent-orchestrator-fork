package ladosetup

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// fakeConnectorCheck stands in for the connector rules: sse and remote
// http:// servers are refused, the key "taken" is held by another project,
// and ${VAR} values without a default need values.
func fakeConnectorCheck(name string, def json.RawMessage) (string, domain.LadoSetupRepoSplitReason) {
	var d struct {
		Type string            `json:"type"`
		URL  string            `json:"url"`
		Env  map[string]string `json:"env"`
	}
	_ = json.Unmarshal(def, &d)
	key := name
	if name == "My Docs" {
		key = "my-docs"
	}
	for _, v := range d.Env {
		if v == "${TOKEN}" {
			return key, domain.LadoSetupRepoSplitReasonNeedsConnectorValues
		}
	}
	switch {
	case d.Type == "sse", len(d.URL) > 7 && d.URL[:7] == "http://":
		return key, domain.LadoSetupRepoSplitReasonConnectorUnsupported
	case name == "taken":
		return key, domain.LadoSetupRepoSplitReasonConnectorKeyTaken
	}
	return key, ""
}

func classifyFixture() splitInput {
	settings := `{
  "model": "opus",
  "effortLevel": "high",
  "apiKeyHelper": "/bin/key",
  "permissions": {"allow": ["Bash(npm test)"]},
  "env": {"FOO": "bar"},
  "hooks": {"PostToolUse": [{"matcher": "Edit", "hooks": [{"type": "command", "command": "npx prettier --write \"$FILE\""}]}]},
  "statusLine": {"type": "command", "command": "\"$CLAUDE_PROJECT_DIR\"/.claude/statusline.sh"},
  "somethingElse": true
}`
	mcp := `{"mcpServers": {
  "docs": {"command": "npx", "args": ["-y", "docs-mcp"]},
  "My Docs": {"command": "npx", "args": ["my-docs"]},
  "secret": {"command": "run", "env": {"API_TOKEN": "abcdefghijkl"}},
  "needs": {"command": "run", "env": {"API_TOKEN": "${TOKEN}"}},
  "stream": {"type": "sse", "url": "https://example.com/sse"},
  "plain": {"type": "http", "url": "http://example.com/mcp"},
  "taken": {"command": "run"},
  "local": {"command": "./bin/server"}
}}`
	file := func(p, data string) repoFile { return repoFile{Path: p, Mode: "100644", Data: []byte(data)} }
	return splitInput{
		TopDirs:    []string{".claude", "backend", "docs", "frontend"},
		RulesFiles: []string{"AGENTS.md"},
		Managed:    map[string]bool{splitItemKey(domain.LadoSetupToolClaudeCode, domain.LadoSetupKindAgent, "planner.md"): true},
		Connector:  fakeConnectorCheck,
		Files: []repoFile{
			file("CLAUDE.md", "# Rules\nwork in small steps\n"),
			file("AGENTS.md", "# Codex rules\n"),
			file("backend/CLAUDE.md", "backend notes\n"),
			file(".claude/settings.json", settings),
			file(".mcp.json", mcp),
			file(".claude/agents/reviewer.md", "Review the change.\n"),
			file(".claude/agents/code-reviewer.md", "Review code.\n"),
			file(".claude/agents/planner.md", "Plan.\n"),
			file(".claude/agents/payments.md", "Knows payments.\n"),
			file(".claude/agents/explainer.md", "See backend/api and frontend/src for the layout.\n"),
			file(".claude/commands/commit.md", "Commit the work.\n"),
			file(".claude/commands/lint.md", "Run !`./scripts/lint.sh`\n"),
			file(".claude/skills/workflow/SKILL.md", "---\nname: workflow\n---\nsteps\n"),
			{Path: ".claude/skills/workflow/run.sh", Mode: "100755", Data: []byte("echo hi\n")},
			file(".claude/skills/domain/SKILL.md", "Read docs/ and backend/ first.\n"),
			file(".claude/skills/mystery/SKILL.md", "something\n"),
			{Path: ".claude/skills/linked/SKILL.md", Mode: "120000"},
			file(".codex/config.toml", "model = \"x\"\n"),
			file(".agents/skills/tool/SKILL.md", "codex skill\n"),
		},
	}
}

func TestClassifyRepoSplit(t *testing.T) {
	entries := classifyRepoSplit(classifyFixture())
	type want struct {
		target   domain.LadoSetupRepoSplitTarget
		proposal domain.LadoSetupRepoSplitProposal
		reason   domain.LadoSetupRepoSplitReason
		movable  bool
	}
	item, instr, conn := domain.LadoSetupRepoSplitTargetItem, domain.LadoSetupRepoSplitTargetInstructions, domain.LadoSetupRepoSplitTargetConnector
	move, keep, decide := domain.LadoSetupRepoSplitMove, domain.LadoSetupRepoSplitKeep, domain.LadoSetupRepoSplitDecide
	cases := map[string]want{
		"CLAUDE.md#":                          {instr, decide, domain.LadoSetupRepoSplitReasonRootInstructions, true},
		"AGENTS.md#":                          {instr, keep, domain.LadoSetupRepoSplitReasonAORulesFile, false},
		"backend/CLAUDE.md#":                  {instr, keep, domain.LadoSetupRepoSplitReasonNestedInstructions, true},
		".claude/settings.json#model":         {item, move, domain.LadoSetupRepoSplitReasonSessionSetting, true},
		".claude/settings.json#effortLevel":   {item, move, domain.LadoSetupRepoSplitReasonSessionSetting, true},
		".claude/settings.json#apiKeyHelper":  {item, keep, domain.LadoSetupRepoSplitReasonLoginKey, false},
		".claude/settings.json#permissions":   {item, decide, domain.LadoSetupRepoSplitReasonMergedSetting, true},
		".claude/settings.json#env":           {item, decide, domain.LadoSetupRepoSplitReasonMergedSetting, true},
		".claude/settings.json#hooks":         {item, keep, domain.LadoSetupRepoSplitReasonFormatterHook, true},
		".claude/settings.json#statusLine":    {item, keep, domain.LadoSetupRepoSplitReasonRepoRelativePath, false},
		".claude/settings.json#somethingElse": {item, decide, domain.LadoSetupRepoSplitReasonOtherSetting, true},
		".mcp.json#docs":                      {conn, move, domain.LadoSetupRepoSplitReasonConnector, true},
		".mcp.json#My Docs":                   {conn, move, domain.LadoSetupRepoSplitReasonConnector, true},
		".mcp.json#secret":                    {conn, keep, domain.LadoSetupRepoSplitReasonLiteralCredentials, false},
		".mcp.json#needs":                     {conn, keep, domain.LadoSetupRepoSplitReasonNeedsConnectorValues, false},
		".mcp.json#stream":                    {conn, keep, domain.LadoSetupRepoSplitReasonConnectorUnsupported, false},
		".mcp.json#plain":                     {conn, keep, domain.LadoSetupRepoSplitReasonConnectorUnsupported, false},
		".mcp.json#taken":                     {conn, keep, domain.LadoSetupRepoSplitReasonConnectorKeyTaken, false},
		".mcp.json#local":                     {conn, keep, domain.LadoSetupRepoSplitReasonRepoRelativePath, false},
		".claude/agents/reviewer.md#":         {item, move, domain.LadoSetupRepoSplitReasonRoleAgent, true},
		".claude/agents/code-reviewer.md#":    {item, move, domain.LadoSetupRepoSplitReasonRoleAgent, true},
		".claude/agents/planner.md#":          {item, keep, domain.LadoSetupRepoSplitReasonAlreadyManaged, false},
		".claude/agents/payments.md#":         {item, decide, domain.LadoSetupRepoSplitReasonUnknownName, true},
		".claude/agents/explainer.md#":        {item, keep, domain.LadoSetupRepoSplitReasonRepoKnowledge, true},
		".claude/commands/commit.md#":         {item, move, domain.LadoSetupRepoSplitReasonHarnessSkill, true},
		".claude/commands/lint.md#":           {item, keep, domain.LadoSetupRepoSplitReasonRepoRelativePath, false},
		".claude/skills/workflow#":            {item, move, domain.LadoSetupRepoSplitReasonHarnessSkill, true},
		".claude/skills/domain#":              {item, keep, domain.LadoSetupRepoSplitReasonRepoKnowledge, true},
		".claude/skills/mystery#":             {item, decide, domain.LadoSetupRepoSplitReasonUnknownName, true},
		".claude/skills/linked#":              {item, keep, domain.LadoSetupRepoSplitReasonSymlink, false},
		".codex/config.toml#":                 {item, keep, domain.LadoSetupRepoSplitReasonNoTUIPath, false},
		".agents/skills/tool#":                {item, keep, domain.LadoSetupRepoSplitReasonNoTUIPath, false},
	}
	seen := map[string]bool{}
	for _, e := range entries {
		id := e.RepoPath + "#" + e.Key
		w, ok := cases[id]
		if !ok {
			t.Errorf("unexpected entry %s", id)
			continue
		}
		seen[id] = true
		if e.Target != w.target || e.Proposal != w.proposal || e.Reason != w.reason || e.Movable != w.movable {
			t.Errorf("%s = %s %s %s movable=%v, want %+v", id, e.Target, e.Proposal, e.Reason, e.Movable, w)
		}
		if e.Kind == "" {
			t.Errorf("%s has no kind", id)
		}
		if len(e.SHA256) != 64 {
			t.Errorf("%s has sha256 %q", id, e.SHA256)
		}
		if e.Target == conn && e.ConnectorKey == "" {
			t.Errorf("%s has no connector key", id)
		}
	}
	for id := range cases {
		if !seen[id] {
			t.Errorf("missing entry %s", id)
		}
	}
	for _, e := range entries {
		switch e.RepoPath + "#" + e.Key {
		case ".mcp.json#My Docs":
			if e.ConnectorKey != "my-docs" || !slices.Contains(e.Warnings, domain.LadoSetupRepoSplitWarnConnectorKeyRenamed) {
				t.Errorf("renamed server: key %q warnings %v", e.ConnectorKey, e.Warnings)
			}
		case "CLAUDE.md#":
			if !slices.Contains(e.Warnings, domain.LadoSetupRepoSplitWarnInstructionsAllHarnesses) {
				t.Errorf("root instructions warnings %v", e.Warnings)
			}
		case ".claude/skills/workflow#":
			if e.content.kind != domain.LadoSetupContentTree || len(e.content.blobs) != 3 {
				t.Errorf("skill content %+v", e.content)
			}
		}
	}
}

func TestClassifyHooks(t *testing.T) {
	c := classifier{in: splitInput{TopDirs: []string{"scripts"}}}
	hooks := func(cmds ...string) []byte {
		var list []map[string]string
		for _, cmd := range cmds {
			list = append(list, map[string]string{"type": "command", "command": cmd})
		}
		data, _ := json.Marshal(map[string]any{"PostToolUse": []any{map[string]any{"hooks": list}}})
		return data
	}
	cases := []struct {
		cmds   []string
		reason domain.LadoSetupRepoSplitReason
	}{
		{[]string{"gofmt -w $FILE", "npx eslint --fix"}, domain.LadoSetupRepoSplitReasonFormatterHook},
		{[]string{"gofmt -w $FILE", "notify-send done"}, domain.LadoSetupRepoSplitReasonMixedHook},
		{[]string{"notify-send done"}, domain.LadoSetupRepoSplitReasonWorkflowHook},
		{[]string{"$CLAUDE_PROJECT_DIR/hook.sh"}, domain.LadoSetupRepoSplitReasonRepoRelativePath},
		{[]string{"bash scripts/check.sh"}, domain.LadoSetupRepoSplitReasonRepoRelativePath},
		{[]string{"./x.sh"}, domain.LadoSetupRepoSplitReasonRepoRelativePath},
		{[]string{"/usr/local/bin/x.sh ~/y"}, domain.LadoSetupRepoSplitReasonWorkflowHook},
	}
	for _, tc := range cases {
		if _, reason := c.settingRule("hooks", hooks(tc.cmds...)); reason != tc.reason {
			t.Errorf("%v = %s, want %s", tc.cmds, reason, tc.reason)
		}
	}
}

func TestSplitSecretDetection(t *testing.T) {
	secret := []string{
		`{"API_TOKEN":"abc123xyz"}`,
		`{"allow":["Bash(curl -H 'Authorization: Bearer abcdefghijklmnop')"]}`,
		`{"X":"ghp_abcdefghijklmnopqrstuvwxyz0123"}`,
	}
	for _, s := range secret {
		if !jsonHasLiteralSecret([]byte(s)) {
			t.Errorf("%s: not seen as a secret", s)
		}
	}
	plain := []string{`{"API_TOKEN":"${API_TOKEN}"}`, `{"NODE_ENV":"production"}`, `{"allow":["Bash(npm test)"]}`}
	for _, s := range plain {
		if jsonHasLiteralSecret([]byte(s)) {
			t.Errorf("%s: seen as a secret", s)
		}
	}
	servers := map[string]bool{
		`{"url":"https://user:pw@example.com/mcp"}`:                                                   true,
		`{"url":"https://example.com/mcp?token=abc"}`:                                                 true,
		`{"command":"x","args":["--token","abc"]}`:                                                    true,
		`{"command":"x","args":["--token","${T}"]}`:                                                   false,
		`{"type":"http","url":"https://e.com","headers":{"Authorization":"${A}"}}`:                    false,
		`{"type":"http","url":"https://e.com","headers":{"Authorization":"Bearer abcdefghijklmnop"}}`: true,
		`{"command":"x","env":{"NODE_ENV":"production"}}`:                                             false,
	}
	for s, want := range servers {
		if got := serverHasLiteralSecret([]byte(s)); got != want {
			t.Errorf("%s = %v, want %v", s, got, want)
		}
	}
}
