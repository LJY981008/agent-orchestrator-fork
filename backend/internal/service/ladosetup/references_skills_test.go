package ladosetup

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// The skills of both tools are listed, each copy once, and nothing else the
// references list holds.
func TestPlanSkillRefsListsBothToolsSkills(t *testing.T) {
	h := newFakeHome(t)
	app := filepath.Join(h.root, "work", "app")
	referenceRepo(t, h, app, map[string]string{
		".claude/skills/verify/SKILL.md":      "---\nname: verify\n---\n",
		".agents/skills/verify/SKILL.md":      "---\nname: verify\n---\n",
		".agents/skills/pr/SKILL.md":          "---\nname: pr-description\n---\n",
		".claude/agents/sync-job-debugger.md": "---\nname: sync-job-debugger\n---\n",
		"CLAUDE.md":                           "rules\n",
	}, nil, nil)
	deps := h.deps()
	deps.Projects = fakeProjects{{ID: "app", Path: app}}
	refs, known, err := New(deps).PlanSkillRefs(context.Background(), "app")
	if err != nil || !known {
		t.Fatalf("PlanSkillRefs = %+v, %v, %v", refs, known, err)
	}
	want := []domain.LadoSkillRef{
		{Name: "pr-description", Path: ".agents/skills/pr/SKILL.md"},
		{Name: "verify", Path: ".agents/skills/verify/SKILL.md"},
		{Name: "verify", Path: ".claude/skills/verify/SKILL.md"},
	}
	if !slices.Equal(refs, want) {
		t.Fatalf("refs = %+v, want %+v", refs, want)
	}
}

// Workspace, scratch, archived and unknown projects are not known; a plain
// project without skills is known with an empty list; a folder git cannot
// read is an error.
func TestPlanSkillRefsKnownByProjectKind(t *testing.T) {
	h := newFakeHome(t)
	app := filepath.Join(h.root, "work", "app")
	referenceRepo(t, h, app, map[string]string{"CLAUDE.md": "rules\n"}, nil, nil)
	broken := h.mkdir(filepath.Join(h.root, "work", "broken"))
	h.write(filepath.Join(broken, ".git"), "gitdir: "+filepath.Join(h.root, "missing")+"\n")
	deps := h.deps()
	deps.Projects = fakeProjects{
		{ID: "app", Path: app},
		{ID: "scratch", Path: app, Kind: domain.ProjectKindScratch},
		{ID: "workspace", Path: app, Kind: domain.ProjectKindWorkspace},
		{ID: "archived", Path: app, ArchivedAt: time.Unix(1, 0)},
		{ID: "broken", Path: broken},
	}
	svc := New(deps)
	for _, id := range []domain.ProjectID{"scratch", "workspace", "archived", "unknown"} {
		if refs, known, err := svc.PlanSkillRefs(context.Background(), id); err != nil || known || refs != nil {
			t.Fatalf("project %s: %+v, %v, %v, want not known", id, refs, known, err)
		}
	}
	refs, known, err := svc.PlanSkillRefs(context.Background(), "app")
	if err != nil || !known || refs == nil || len(refs) != 0 {
		t.Fatalf("a project without skills: %#v, %v, %v, want known and an empty list", refs, known, err)
	}
	if _, known, err := svc.PlanSkillRefs(context.Background(), "broken"); err == nil || known {
		t.Fatalf("the broken project: known %v, err %v, want an error", known, err)
	}
	if refs, known, err := New(h.deps()).PlanSkillRefs(context.Background(), "app"); err != nil || known || refs != nil {
		t.Fatalf("without projects: %+v, %v, %v", refs, known, err)
	}
}

// A second call within a minute does not call git: it still answers once
// the repository is gone. After the minute LADO reads it again, and an error
// is not kept.
func TestPlanSkillRefsKeepsAListForAMinute(t *testing.T) {
	h := newFakeHome(t)
	app := filepath.Join(h.root, "work", "app")
	referenceRepo(t, h, app, map[string]string{".claude/skills/verify/SKILL.md": "---\nname: verify\n---\n"}, nil, nil)
	now := scanAt
	deps := h.deps()
	deps.Clock = func() time.Time { return now }
	deps.Projects = fakeProjects{{ID: "app", Path: app}}
	svc := New(deps)
	ctx := context.Background()
	first, known, err := svc.PlanSkillRefs(ctx, "app")
	if err != nil || !known || len(first) != 1 {
		t.Fatalf("first call: %+v, %v, %v", first, known, err)
	}
	// A caller changing its copy does not change the kept list.
	first[0].Name = "changed"
	if err := os.RemoveAll(filepath.Join(app, ".git")); err != nil {
		t.Fatal(err)
	}
	now = now.Add(59 * time.Second)
	second, known, err := svc.PlanSkillRefs(ctx, "app")
	if err != nil || !known || len(second) != 1 || second[0].Name != "verify" {
		t.Fatalf("second call within a minute: %+v, %v, %v, want the kept list", second, known, err)
	}
	now = now.Add(2 * time.Second)
	if refs, _, err := svc.PlanSkillRefs(ctx, "app"); err == nil {
		t.Fatalf("after a minute: %+v, want git's error", refs)
	}
	// The error was not kept: a repository that is back answers at once.
	referenceRepo(t, h, app, map[string]string{".agents/skills/plan/SKILL.md": "---\nname: plan\n---\n"}, nil, nil)
	if refs, known, err := svc.PlanSkillRefs(ctx, "app"); err != nil || !known || len(refs) != 1 || refs[0].Name != "plan" {
		t.Fatalf("after the error: %+v, %v, %v", refs, known, err)
	}
}

// A caller that gives up sooner than referencesGitTimeout gets an error,
// which is not kept.
func TestPlanSkillRefsStopsWithTheCallersContext(t *testing.T) {
	h := newFakeHome(t)
	app := filepath.Join(h.root, "work", "app")
	referenceRepo(t, h, app, map[string]string{".claude/skills/verify/SKILL.md": "---\nname: verify\n---\n"}, nil, nil)
	deps := h.deps()
	deps.Projects = fakeProjects{{ID: "app", Path: app}}
	svc := New(deps)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := svc.PlanSkillRefs(ctx, "app"); err == nil {
		t.Fatal("a cancelled call listed the skills")
	}
	if refs, known, err := svc.PlanSkillRefs(context.Background(), "app"); err != nil || !known || len(refs) != 1 {
		t.Fatalf("after a cancelled call: %+v, %v, %v", refs, known, err)
	}
}
