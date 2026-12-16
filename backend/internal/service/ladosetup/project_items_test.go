package ladosetup

import (
	"slices"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func scopedItem(id domain.LadoSetupItemID, project domain.ProjectID, tool domain.LadoSetupTool, kind domain.LadoSetupKind, name string) domain.LadoSetupItemWithVersion {
	return domain.LadoSetupItemWithVersion{Item: domain.LadoSetupItem{ID: id, Tool: tool, Kind: kind, Name: name, ProjectID: project}}
}

// TestScopeItems is issue #119 decision 3: a project's items reach only it,
// where they take the place of the global items of their name but for the
// merged settings keys, of which both stay.
func TestScopeItems(t *testing.T) {
	claude, codex := domain.LadoSetupToolClaudeCode, domain.LadoSetupToolCodex
	items := []domain.LadoSetupItemWithVersion{
		scopedItem("g-agent", "", claude, domain.LadoSetupKindAgent, "reviewer.md"),
		scopedItem("demo-agent", "demo", claude, domain.LadoSetupKindAgent, "reviewer.md"),
		scopedItem("g-hooks", "", claude, domain.LadoSetupKindSetting, "hooks"),
		scopedItem("demo-hooks", "demo", claude, domain.LadoSetupKindSetting, "hooks"),
		scopedItem("g-model", "", claude, domain.LadoSetupKindSetting, "model"),
		scopedItem("demo-model", "demo", claude, domain.LadoSetupKindSetting, "model"),
		scopedItem("other-model", "other", claude, domain.LadoSetupKindSetting, "model"),
		scopedItem("other-skill", "other", claude, domain.LadoSetupKindSkill, "plan"),
		// A Codex item of the same name as a project one stays: the name
		// is per tool and kind.
		scopedItem("g-codex", "", codex, domain.LadoSetupKindAgent, "reviewer.md"),
	}
	ids := func(list []domain.LadoSetupItemWithVersion) []domain.LadoSetupItemID {
		out := []domain.LadoSetupItemID{}
		for _, iv := range list {
			out = append(out, iv.Item.ID)
		}
		return out
	}
	for _, c := range []struct {
		project domain.ProjectID
		want    []domain.LadoSetupItemID
	}{
		{"demo", []domain.LadoSetupItemID{"demo-agent", "g-hooks", "demo-hooks", "demo-model", "g-codex"}},
		{"other", []domain.LadoSetupItemID{"g-agent", "g-hooks", "other-model", "other-skill", "g-codex"}},
		{"none", []domain.LadoSetupItemID{"g-agent", "g-hooks", "g-model", "g-codex"}},
		{"", []domain.LadoSetupItemID{"g-agent", "g-hooks", "g-model", "g-codex"}},
	} {
		before := slices.Clone(items)
		if got := ids(scopeItems(items, c.project)); !slices.Equal(got, c.want) {
			t.Errorf("scopeItems(%q) = %v, want %v", c.project, got, c.want)
		}
		if !slices.EqualFunc(items, before, func(a, b domain.LadoSetupItemWithVersion) bool { return a.Item.ID == b.Item.ID }) {
			t.Fatalf("scopeItems changed its input")
		}
	}
}

// TestMergeSettingValue is how a project's value of a merged settings key
// joins what a home has: arrays joined without repeats, objects key by key
// with arrays joined and the project winning otherwise.
func TestMergeSettingValue(t *testing.T) {
	for _, c := range []struct {
		name, base, project, want string
	}{
		{
			name:    "hooks merge event by event without repeats",
			base:    `{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"check"}]}],"Stop":[{"hooks":[{"type":"command","command":"bell"}]}]}`,
			project: `{"PreToolUse":[{"hooks":[{"command":"check","type":"command"}],"matcher":"Bash"},{"matcher":"Edit","hooks":[{"type":"command","command":"fmt"}]}],"PostToolUse":[{"hooks":[{"type":"command","command":"lint"}]}]}`,
			want:    `{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"check"}]},{"matcher":"Edit","hooks":[{"type":"command","command":"fmt"}]}],"Stop":[{"hooks":[{"type":"command","command":"bell"}]}],"PostToolUse":[{"hooks":[{"type":"command","command":"lint"}]}]}`,
		},
		{
			name:    "permissions join their lists and the project's mode wins",
			base:    `{"allow":["Bash(ls)"],"defaultMode":"default"}`,
			project: `{"allow":["Bash(make:*)","Bash(ls)"],"deny":["Bash(rm:*)"],"defaultMode":"acceptEdits"}`,
			want:    `{"allow":["Bash(ls)","Bash(make:*)"],"defaultMode":"acceptEdits","deny":["Bash(rm:*)"]}`,
		},
		{
			name:    "env: the project's value of a variable wins",
			base:    `{"DEBUG":"1","ANTHROPIC_API_KEY":"sk-test"}`,
			project: `{"DEBUG":"2","PROJECT":"x"}`,
			want:    `{"DEBUG":"2","ANTHROPIC_API_KEY":"sk-test","PROJECT":"x"}`,
		},
		{
			name:    "a marketplace is the project's as a whole",
			base:    `{"team":{"source":{"source":"github","repo":"a/b"}}}`,
			project: `{"team":{"source":{"source":"git","url":"https://x"}}}`,
			want:    `{"team":{"source":{"source":"git","url":"https://x"}}}`,
		},
		{name: "two arrays join", base: `[1,2]`, project: `[2,3]`, want: `[1,2,3]`},
		{name: "no base value", base: ``, project: `{"a":true}`, want: `{"a":true}`},
		{name: "a base value of another type", base: `"x"`, project: `{"a":true}`, want: `{"a":true}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := mergeSettingValue([]byte(c.base), []byte(c.project))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.want {
				t.Fatalf("got %s\nwant %s", got, c.want)
			}
		})
	}
	if _, err := mergeSettingValue([]byte(`{}`), []byte(`{`)); err == nil {
		t.Fatal("a project value that is no JSON merged")
	}
}
