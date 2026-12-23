package domain

import (
	"slices"
	"testing"
)

// workspaceSkills is a workspace with children back, front, services and
// services/app: verify is in back and front, deploy only in services/app,
// lint in the root folder, and back has both tools' copies of verify.
func workspaceSkills() LadoSkillList {
	return LadoSkillList{
		Workspace: true,
		Repos:     []string{"back", "front", "services", "services/app"},
		Refs: []LadoSkillRef{
			{Name: "lint", Path: ".claude/skills/lint/SKILL.md", Repo: LadoSkillRepoRoot, Untracked: true},
			{Name: "verify", Path: "back/.agents/skills/verify/SKILL.md", Repo: "back"},
			{Name: "verify", Path: "back/.claude/skills/verify/SKILL.md", Repo: "back"},
			{Name: "verify", Path: "front/.claude/skills/verify/SKILL.md", Repo: "front"},
			{Name: "pr", Path: "front/.claude/skills/pr/SKILL.md", Repo: "front"},
			{Name: "verify", Path: "services/app/.claude/skills/verify/SKILL.md", Repo: "services/app"},
			{Name: "deploy", Path: "services/app/.claude/skills/deploy/SKILL.md", Repo: "services/app"},
		},
	}
}

func matchPaths(m LadoSkillMatch) []string {
	var out []string
	for _, ref := range m.Refs {
		out = append(out, ref.Path)
	}
	return out
}

func TestLadoResolveSkill(t *testing.T) {
	list := workspaceSkills()
	for _, tc := range []struct {
		name      string
		paths     []string
		ambiguous bool
	}{
		// A name one repository has, both of its copies, is not ambiguous.
		{name: "pr", paths: []string{"front/.claude/skills/pr/SKILL.md"}},
		{name: "deploy", paths: []string{"services/app/.claude/skills/deploy/SKILL.md"}},
		{name: "back/verify", paths: []string{"back/.agents/skills/verify/SKILL.md", "back/.claude/skills/verify/SKILL.md"}},
		// The longest folder is the repository, not services.
		{name: "services/app/verify", paths: []string{"services/app/.claude/skills/verify/SKILL.md"}},
		{name: "./lint", paths: []string{".claude/skills/lint/SKILL.md"}},
		{name: "lint", paths: []string{".claude/skills/lint/SKILL.md"}},
		{name: "verify", ambiguous: true, paths: []string{
			"back/.agents/skills/verify/SKILL.md", "back/.claude/skills/verify/SKILL.md",
			"front/.claude/skills/verify/SKILL.md", "services/app/.claude/skills/verify/SKILL.md",
		}},
		// A prefix narrows to one repository: none there.
		{name: "front/deploy"},
		{name: "./verify"},
		{name: "missing"},
	} {
		got := LadoResolveSkill(tc.name, list)
		if !slices.Equal(matchPaths(got), tc.paths) || got.Ambiguous != tc.ambiguous || got.Unsure {
			t.Errorf("LadoResolveSkill(%q) = %+v, want paths %v ambiguous %v", tc.name, got, tc.paths, tc.ambiguous)
		}
	}
}

// A name no skill has is unsure when a repository it may be in could not
// be read: any repository for a bare name, its own for a prefixed one.
func TestLadoResolveSkillUnsure(t *testing.T) {
	list := workspaceSkills()
	list.Unread = []string{"front"}
	for _, tc := range []struct {
		name   string
		unsure bool
	}{
		{name: "missing", unsure: true},
		{name: "front/missing", unsure: true},
		{name: "back/missing", unsure: false},
		{name: "./missing", unsure: false},
		// A found name is never unsure.
		{name: "deploy", unsure: false},
	} {
		if got := LadoResolveSkill(tc.name, list); got.Unsure != tc.unsure {
			t.Errorf("LadoResolveSkill(%q).Unsure = %v, want %v", tc.name, got.Unsure, tc.unsure)
		}
	}
	list.Unread = []string{LadoSkillRepoRoot}
	if got := LadoResolveSkill("./missing", list); !got.Unsure {
		t.Errorf("a missing root skill with the root unread is not unsure: %+v", got)
	}
}

// A single repository project reads no prefix and matches as
// LadoFindSkills does.
func TestLadoResolveSkillSingleRepository(t *testing.T) {
	refs := []LadoSkillRef{
		{Name: "verify", Path: ".claude/skills/verify/SKILL.md"},
		{Name: "verify", Path: ".agents/skills/verify/SKILL.md"},
	}
	list := LadoSkillList{Refs: refs, Repos: []string{"back"}}
	got := LadoResolveSkill("verify", list)
	if len(got.Refs) != 2 || got.Ambiguous || got.Unsure {
		t.Fatalf("verify = %+v", got)
	}
	if got := LadoResolveSkill("./verify", list); len(got.Refs) != 0 {
		t.Fatalf("./verify matched %+v in a single repository project", got)
	}
}

func TestLadoCheckSkillNames(t *testing.T) {
	plan := LadoPlan{Steps: []string{
		"a (스킬: verify, back/verify)",
		"b (스킬: pr, missing, front/gone)",
		"c (스킬: lint, verify)",
	}}
	list := workspaceSkills()
	unknown, ambiguous := LadoCheckSkillNames(plan, list)
	if !slices.Equal(unknown, []string{"missing", "front/gone"}) || !slices.Equal(ambiguous, []string{"verify"}) {
		t.Fatalf("unknown %v, ambiguous %v", unknown, ambiguous)
	}
	list.Unread = []string{"front"}
	unknown, ambiguous = LadoCheckSkillNames(plan, list)
	if len(unknown) != 0 || !slices.Equal(ambiguous, []string{"verify"}) {
		t.Fatalf("with front unread: unknown %v, ambiguous %v", unknown, ambiguous)
	}
	// A single repository project gives what LadoUnknownSkills gives.
	single := LadoSkillList{Refs: []LadoSkillRef{{Name: "verify", Path: ".claude/skills/verify/SKILL.md"}}}
	unknown, ambiguous = LadoCheckSkillNames(plan, single)
	if want := LadoUnknownSkills(plan, single.Refs); !slices.Equal(unknown, want) || ambiguous != nil {
		t.Fatalf("single: unknown %v (want %v), ambiguous %v", unknown, want, ambiguous)
	}
}

func TestLadoSkillDisplayName(t *testing.T) {
	for repo, want := range map[string]string{"": "verify", LadoSkillRepoRoot: "./verify", "back": "back/verify", "services/app": "services/app/verify"} {
		if got := LadoSkillDisplayName(repo, "verify"); got != want {
			t.Errorf("LadoSkillDisplayName(%q) = %q, want %q", repo, got, want)
		}
	}
}

func TestLadoPathRepo(t *testing.T) {
	repos := []string{"back", "services", "services/app"}
	for _, tc := range []struct {
		path, repo, rest string
		ok               bool
	}{
		{path: "back/.claude/skills/verify/SKILL.md", repo: "back", rest: ".claude/skills/verify/SKILL.md", ok: true},
		{path: "./back/CLAUDE.md", repo: "back", rest: "CLAUDE.md", ok: true},
		{path: "services/app/x.go", repo: "services/app", rest: "x.go", ok: true},
		{path: "services/lib/x.go", repo: "services", rest: "lib/x.go", ok: true},
		{path: "back", repo: "back", rest: "", ok: true},
		{path: "backend/x.go", rest: "backend/x.go"},
		{path: "Back/x.go", rest: "Back/x.go"},
		{path: ".claude/skills/lint/SKILL.md", rest: ".claude/skills/lint/SKILL.md"},
	} {
		repo, rest, ok := LadoPathRepo(tc.path, repos)
		if repo != tc.repo || rest != tc.rest || ok != tc.ok {
			t.Errorf("LadoPathRepo(%q) = %q, %q, %v, want %q, %q, %v", tc.path, repo, rest, ok, tc.repo, tc.rest, tc.ok)
		}
	}
}

func TestLadoPartRepos(t *testing.T) {
	repos := []string{"back", "front", "services", "services/app"}
	for _, tc := range []struct {
		paths []string
		want  []string
	}{
		{paths: []string{"back/**", "back/internal/*.go"}, want: []string{"back"}},
		{paths: []string{"front/src/**", "back/x.go"}, want: []string{"back", "front"}},
		{paths: []string{"services/app/**"}, want: []string{"services/app"}},
		{paths: []string{"services/*/x.go"}, want: []string{"services"}},
		{paths: []string{"**", "back*/x", "Back/x"}},
		{},
	} {
		if got := LadoPartRepos(LadoPlanPart{AffectedPaths: tc.paths}, repos); !slices.Equal(got, tc.want) {
			t.Errorf("LadoPartRepos(%v) = %v, want %v", tc.paths, got, tc.want)
		}
	}
}
