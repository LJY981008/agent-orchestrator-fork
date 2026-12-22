package domain

import (
	"slices"
	"strings"
	"testing"
)

func TestLadoStepSkills(t *testing.T) {
	for _, tc := range []struct {
		step string
		want []string
	}{
		{"Add the route", nil},
		{"[통합] PR 을 연다. (스킬: verify, pr-description)", []string{"verify", "pr-description"}},
		{"Run it (스킬: `/verify`, `bug-triage`)", []string{"verify", "bug-triage"}},
		{"Twice (스킬: a, b) and again (스킬: b, c)", []string{"a", "b", "c"}},
		{"None (스킬: 없음)", nil},
		{"None (스킬: none, -)", nil},
		{"Spaced (스킬 : a ; b)", []string{"a", "b"}},
		{"With agents (스킬: a, b; 에이전트: reviewer)", []string{"a", "b"}},
		{"Agents only (에이전트: reviewer) (스킬: a)", []string{"a"}},
		{"Unclosed (스킬: a, b", []string{"a", "b"}},
		{"Not a list (스킬들: a)", nil},
		{"Empty (스킬:)", nil},
		{"Too long (스킬: " + strings.Repeat("x", ladoSkillNameMax+1) + ")", nil},
	} {
		if got := LadoStepSkills(tc.step); !slices.Equal(got, tc.want) {
			t.Errorf("LadoStepSkills(%q) = %q, want %q", tc.step, got, tc.want)
		}
	}
}

func skillsPlan() LadoPlan {
	return LadoPlan{
		Steps: []string{
			"[core] store (스킬: store-rules)",
			"[core] api (스킬: api-rules, store-rules)",
			"[ui] screen (스킬: design)",
			"[통합] docs (스킬: verify, pr-description)",
		},
		Parts: []LadoPlanPart{
			{ID: "core", Steps: []int{1, 2}},
			{ID: "ui", Steps: []int{3, 9}},
		},
	}
}

func TestLadoPlanSkillsByRole(t *testing.T) {
	plan := skillsPlan()
	for _, tc := range []struct {
		role, part string
		want       []string
	}{
		{LadoRoleSingle, "", []string{"store-rules", "api-rules", "design", "verify", "pr-description"}},
		{LadoRolePart, "core", []string{"store-rules", "api-rules"}},
		// A step number out of range is skipped.
		{LadoRolePart, "ui", []string{"design"}},
		{LadoRolePart, "missing", nil},
		{LadoRoleIntegration, "", []string{"verify", "pr-description"}},
		{LadoRoleMerge, "core", nil},
		{"other", "", nil},
	} {
		if got := LadoPlanSkills(plan, tc.role, tc.part); !slices.Equal(got, tc.want) {
			t.Errorf("LadoPlanSkills(%q, %q) = %q, want %q", tc.role, tc.part, got, tc.want)
		}
	}
	// Without parts the integration worker has no steps of its own.
	plan.Parts = nil
	if got := LadoPlanSkills(plan, LadoRoleIntegration, ""); got != nil {
		t.Fatalf("integration skills without parts = %q", got)
	}
}

func TestLadoFindAndUnknownSkills(t *testing.T) {
	refs := []LadoSkillRef{
		{Name: "verify", Path: ".agents/skills/verify/SKILL.md"},
		{Name: "verify", Path: ".claude/skills/verify/SKILL.md"},
		{Name: "Design System", Path: ".claude/skills/design/SKILL.md"},
		{Name: "pr-description", Path: ".agents/skills/pr-description/SKILL.md"},
	}
	if got := LadoFindSkills("verify", refs); len(got) != 2 {
		t.Fatalf("LadoFindSkills(verify) = %+v, want both copies", got)
	}
	// A folder name finds a skill whose front matter names it otherwise, and
	// so does its own name.
	if got := LadoFindSkills("design", refs); len(got) != 1 || got[0].Path != ".claude/skills/design/SKILL.md" {
		t.Fatalf("LadoFindSkills(design) = %+v", got)
	}
	if got := LadoFindSkills("Design System", refs); len(got) != 1 {
		t.Fatalf("LadoFindSkills(Design System) = %+v", got)
	}
	if got := LadoFindSkills("Verify", refs); got != nil {
		t.Fatalf("LadoFindSkills(Verify) = %+v, want an exact match only", got)
	}
	if got := LadoUnknownSkills(skillsPlan(), refs); !slices.Equal(got, []string{"store-rules", "api-rules"}) {
		t.Fatalf("LadoUnknownSkills = %q", got)
	}
	if got := LadoUnknownSkills(skillsPlan(), nil); len(got) != 5 {
		t.Fatalf("LadoUnknownSkills without skills = %q, want every name", got)
	}
}
