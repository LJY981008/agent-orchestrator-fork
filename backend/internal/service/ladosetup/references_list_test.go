package ladosetup

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// workspaceProjects lists fixed projects and the child repositories of the
// workspace ones.
type workspaceProjects struct {
	projects fakeProjects
	repos    map[string][]domain.WorkspaceRepoRecord
}

func (w workspaceProjects) ListProjects(ctx context.Context) ([]domain.ProjectRecord, error) {
	return w.projects.ListProjects(ctx)
}

func (w workspaceProjects) ListWorkspaceRepos(_ context.Context, id string) ([]domain.WorkspaceRepoRecord, error) {
	return w.repos[id], nil
}

// skillPaths are the paths of a skill list, with their repository and
// whether they are untracked, as "<repo>|<path>|<untracked>".
func skillPaths(list domain.LadoSkillList) []string {
	var out []string
	for _, ref := range list.Refs {
		out = append(out, ref.Repo+"|"+ref.Path+"|"+strconv.FormatBool(ref.Untracked))
	}
	return out
}

// A single repository project lists its tracked references with no
// repository, and its skills are those references' skills; scratch, archived
// and unknown projects are not known.
func TestReferenceListSingleRepository(t *testing.T) {
	h := newFakeHome(t)
	app := filepath.Join(h.root, "work", "app")
	referenceRepo(t, h, app, map[string]string{
		".claude/skills/verify/SKILL.md":      "---\nname: verify\ndescription: Check it.\n---\n",
		".agents/skills/verify/SKILL.md":      "---\nname: verify\n---\n",
		".claude/agents/sync-job-debugger.md": "---\nname: sync-job-debugger\n---\n",
		"CLAUDE.md":                           "rules\n",
		"AGENTS.md":                           "rules\n",
	}, nil, map[string]string{".claude/skills/draft/SKILL.md": "---\nname: draft\n---\n"})
	deps := h.deps()
	deps.Projects = fakeProjects{
		{ID: "app", Path: app, Config: domain.ProjectConfig{AgentRulesFile: "AGENTS.md"}},
		{ID: "scratch", Path: app, Kind: domain.ProjectKindScratch},
		{ID: "archived", Path: app, ArchivedAt: time.Unix(1, 0)},
	}
	svc := New(deps)
	ctx := context.Background()
	list, known, err := svc.ReferenceList(ctx, "app")
	if err != nil || !known || list.Workspace || list.Repos != nil || list.Unread != nil {
		t.Fatalf("ReferenceList = %+v, %v, %v", list, known, err)
	}
	var paths []string
	for _, ref := range list.Refs {
		if ref.Repo != "" || ref.Untracked {
			t.Fatalf("ref %+v names a repository or is untracked", ref)
		}
		paths = append(paths, ref.Path)
	}
	// AGENTS.md is the agent rules file AO already puts into instructions.
	want := []string{".agents/skills/verify/SKILL.md", ".claude/agents/sync-job-debugger.md", ".claude/skills/verify/SKILL.md", "CLAUDE.md"}
	if !slices.Equal(paths, want) {
		t.Fatalf("paths = %v, want %v", paths, want)
	}
	skills, known, err := svc.SkillList(ctx, "app")
	wantSkills := []domain.LadoSkillRef{
		{Name: "verify", Path: ".agents/skills/verify/SKILL.md"},
		{Name: "verify", Path: ".claude/skills/verify/SKILL.md"},
	}
	if err != nil || !known || !slices.Equal(skills.Refs, wantSkills) || skills.Workspace {
		t.Fatalf("SkillList = %+v, %v, %v, want %+v", skills, known, err, wantSkills)
	}
	for _, id := range []domain.ProjectID{"scratch", "archived", "unknown", ""} {
		if list, known, err := svc.ReferenceList(ctx, id); err != nil || known || list.Refs != nil {
			t.Fatalf("project %q: %+v, %v, %v, want not known", id, list, known, err)
		}
		if list, known, err := svc.SkillList(ctx, id); err != nil || known || list.Refs != nil {
			t.Fatalf("skills of %q: %+v, %v, %v, want not known", id, list, known, err)
		}
	}
	if _, known, err := New(h.deps()).ReferenceList(ctx, "app"); err != nil || known {
		t.Fatalf("without projects: known %v, err %v", known, err)
	}
}

// A single repository whose git fails is an error, as before.
func TestReferenceListSingleRepositoryGitFails(t *testing.T) {
	h := newFakeHome(t)
	broken := h.mkdir(filepath.Join(h.root, "work", "broken"))
	h.write(filepath.Join(broken, ".git"), "gitdir: "+filepath.Join(h.root, "missing")+"\n")
	deps := h.deps()
	deps.Projects = fakeProjects{{ID: "broken", Path: broken}}
	if _, known, err := New(deps).ReferenceList(context.Background(), "broken"); err == nil || known {
		t.Fatalf("known %v, err %v, want an error", known, err)
	}
}

// Children back and front both have verify: two skills with their
// repository and a path from the workspace's root. A root folder that is no
// git repository is not unread: its skills come untracked.
func TestSkillListWorkspaceKeepsRepositoriesApart(t *testing.T) {
	h := newFakeHome(t)
	root := h.mkdir(filepath.Join(h.root, "work", "ws"))
	referenceRepo(t, h, filepath.Join(root, "back"), map[string]string{
		".claude/skills/verify/SKILL.md": "---\nname: verify\n---\n",
		"CLAUDE.md":                      "back rules\n",
	}, nil, nil)
	referenceRepo(t, h, filepath.Join(root, "front"), map[string]string{
		".claude/skills/verify/SKILL.md": "---\nname: verify\n---\n",
	}, nil, nil)
	h.write(filepath.Join(root, ".claude", "skills", "lint", "SKILL.md"), "---\nname: lint\n---\n")
	h.write(filepath.Join(root, ".agents", "skills", "lint", "SKILL.md"), "---\nname: lint\n---\n")
	h.write(filepath.Join(root, ".claude", "agents", "helper.md"), "---\nname: helper\n---\n")
	h.write(filepath.Join(root, ".claude", "skills", "nofile", "README.md"), "no skill\n")
	deps := h.deps()
	deps.Projects = workspaceProjects{
		projects: fakeProjects{{ID: "ws", Path: root, Kind: domain.ProjectKindWorkspace}},
		repos: map[string][]domain.WorkspaceRepoRecord{"ws": {
			{RelativePath: "front"}, {RelativePath: "back"},
		}},
	}
	svc := New(deps)
	list, known, err := svc.SkillList(context.Background(), "ws")
	if err != nil || !known || !list.Workspace || len(list.Unread) != 0 || !slices.Equal(list.Repos, []string{"back", "front"}) {
		t.Fatalf("SkillList = %+v, %v, %v", list, known, err)
	}
	want := []string{
		".|.agents/skills/lint/SKILL.md|true",
		".|.claude/skills/lint/SKILL.md|true",
		"back|back/.claude/skills/verify/SKILL.md|false",
		"front|front/.claude/skills/verify/SKILL.md|false",
	}
	if got := skillPaths(list); !slices.Equal(got, want) {
		t.Fatalf("skills = %v, want %v", got, want)
	}
	refs, _, err := svc.ReferenceList(context.Background(), "ws")
	if err != nil {
		t.Fatal(err)
	}
	agent, ok := referenceAt(refs.Refs, ".claude/agents/helper.md")
	if !ok || agent.Repo != domain.LadoSkillRepoRoot || !agent.Untracked || agent.Kind != domain.LadoSetupKindAgent {
		t.Fatalf("the root's agent = %+v, %v", agent, ok)
	}
	rules, ok := referenceAt(refs.Refs, "back/CLAUDE.md")
	if !ok || rules.Repo != "back" || rules.Name != "back/CLAUDE.md" || rules.Untracked {
		t.Fatalf("back's CLAUDE.md = %+v, %v", rules, ok)
	}
}

// A child whose folder is missing, that needs git init or has no .git of
// its own is the only one unread; the others are listed.
func TestReferenceListWorkspaceUnreadChildren(t *testing.T) {
	h := newFakeHome(t)
	root := h.mkdir(filepath.Join(h.root, "work", "ws"))
	referenceRepo(t, h, filepath.Join(root, "back"), map[string]string{".claude/skills/verify/SKILL.md": "---\nname: verify\n---\n"}, nil, nil)
	h.write(filepath.Join(root, "fresh", ".claude", "skills", "x", "SKILL.md"), "---\nname: x\n---\n")
	h.write(filepath.Join(root, "plain", ".claude", "skills", "y", "SKILL.md"), "---\nname: y\n---\n")
	deps := h.deps()
	deps.Projects = workspaceProjects{
		projects: fakeProjects{{ID: "ws", Path: root, Kind: domain.ProjectKindWorkspace}},
		repos: map[string][]domain.WorkspaceRepoRecord{"ws": {
			{RelativePath: "back"},
			{RelativePath: "gone"},
			{RelativePath: "fresh", GitStatus: domain.GitStatusNeedsInit},
			{RelativePath: "plain"},
			{RelativePath: "../outside"},
		}},
	}
	list, known, err := New(deps).SkillList(context.Background(), "ws")
	if err != nil || !known {
		t.Fatalf("SkillList: %v, %v", known, err)
	}
	if !slices.Equal(list.Unread, []string{"fresh", "gone", "plain"}) || !slices.Equal(list.Repos, []string{"back", "fresh", "gone", "plain"}) {
		t.Fatalf("unread %v, repos %v", list.Unread, list.Repos)
	}
	if got := skillPaths(list); !slices.Equal(got, []string{"back|back/.claude/skills/verify/SKILL.md|false"}) {
		t.Fatalf("skills = %v", got)
	}
}

// A root that is a git repository lists what it tracks with repository "."
// and what only its folders have as untracked; its files inside a child's
// folder and its agent rules file are left out. A root whose git fails is
// unread.
func TestReferenceListWorkspaceRootRepository(t *testing.T) {
	h := newFakeHome(t)
	root := filepath.Join(h.root, "work", "ws")
	referenceRepo(t, h, root, map[string]string{
		".claude/skills/release/SKILL.md": "---\nname: release\n---\n",
		"AGENTS.md":                       "rules\n",
		"CLAUDE.md":                       "root rules\n",
		"back/CLAUDE.md":                  "tracked by the root\n",
	}, nil, map[string]string{".claude/skills/draft/SKILL.md": "---\nname: draft\n---\n"})
	referenceRepo(t, h, filepath.Join(h.root, "elsewhere", "back"), map[string]string{".claude/skills/verify/SKILL.md": "---\nname: verify\n---\n"}, nil, nil)
	deps := h.deps()
	projects := workspaceProjects{
		projects: fakeProjects{{ID: "ws", Path: root, Kind: domain.ProjectKindWorkspace, Config: domain.ProjectConfig{AgentRulesFile: "AGENTS.md"}}},
		repos: map[string][]domain.WorkspaceRepoRecord{"ws": {
			{RelativePath: "back", SourcePath: filepath.Join(h.root, "elsewhere", "back")},
		}},
	}
	deps.Projects = projects
	refs, known, err := New(deps).ReferenceList(context.Background(), "ws")
	if err != nil || !known || len(refs.Unread) != 0 {
		t.Fatalf("ReferenceList = %+v, %v, %v", refs, known, err)
	}
	var got []string
	for _, ref := range refs.Refs {
		got = append(got, ref.Repo+"|"+ref.Path+"|"+strconv.FormatBool(ref.Untracked))
	}
	want := []string{
		".|.claude/skills/draft/SKILL.md|true",
		".|.claude/skills/release/SKILL.md|false",
		".|CLAUDE.md|false",
		"back|back/.claude/skills/verify/SKILL.md|false",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("refs = %v, want %v", got, want)
	}

	broken := h.mkdir(filepath.Join(h.root, "work", "broken"))
	h.write(filepath.Join(broken, ".git"), "gitdir: "+filepath.Join(h.root, "missing")+"\n")
	h.write(filepath.Join(broken, ".claude", "skills", "lint", "SKILL.md"), "---\nname: lint\n---\n")
	projects.projects = append(projects.projects, domain.ProjectRecord{ID: "broken", Path: broken, Kind: domain.ProjectKindWorkspace})
	projects.repos["broken"] = []domain.WorkspaceRepoRecord{{RelativePath: "back", SourcePath: filepath.Join(h.root, "elsewhere", "back")}}
	deps.Projects = projects
	list, known, err := New(deps).SkillList(context.Background(), "broken")
	if err != nil || !known || !slices.Equal(list.Unread, []string{domain.LadoSkillRepoRoot}) {
		t.Fatalf("a root whose git fails: %+v, %v, %v", list, known, err)
	}
	if got := skillPaths(list); !slices.Equal(got, []string{"back|back/.claude/skills/verify/SKILL.md|false"}) {
		t.Fatalf("skills with the root unread = %v", got)
	}
}

// Eight children whose git hangs end within the one time limit for the
// whole list, all of them unread, four at a time.
func TestReferenceListWorkspaceTimeLimit(t *testing.T) {
	h := newFakeHome(t)
	root := h.mkdir(filepath.Join(h.root, "work", "ws"))
	var repos []domain.WorkspaceRepoRecord
	var want []string
	for i := range 8 {
		rel := "repo" + strconv.Itoa(i)
		h.write(filepath.Join(root, rel, ".git"), "gitdir: nowhere\n")
		repos = append(repos, domain.WorkspaceRepoRecord{RelativePath: rel})
		want = append(want, rel)
	}
	deps := h.deps()
	deps.Projects = workspaceProjects{
		projects: fakeProjects{{ID: "ws", Path: root, Kind: domain.ProjectKindWorkspace}},
		repos:    map[string][]domain.WorkspaceRepoRecord{"ws": repos},
	}
	deps.ReferenceLimits = ReferenceLimits{Timeout: 50 * time.Millisecond}
	svc := New(deps)
	var mu sync.Mutex
	running, most := 0, 0
	svc.listTracked = func(ctx context.Context, _ string, _ time.Duration) ([]string, error) {
		mu.Lock()
		running++
		most = max(most, running)
		mu.Unlock()
		<-ctx.Done()
		mu.Lock()
		running--
		mu.Unlock()
		return nil, errors.New("git gave no answer")
	}
	start := time.Now()
	list, known, err := svc.SkillList(context.Background(), "ws")
	took := time.Since(start)
	if err != nil || !known || !slices.Equal(list.Unread, want) || len(list.Refs) != 0 {
		t.Fatalf("SkillList = %+v, %v, %v", list, known, err)
	}
	if took > time.Second {
		t.Fatalf("the list took %s, want about one 50ms limit", took)
	}
	if most > referenceListParallel {
		t.Fatalf("%d repositories were read at a time, want at most %d", most, referenceListParallel)
	}
}

// A repository read is kept for a minute, one that could not be read for ten
// seconds.
func TestReferenceListKeepsEachRepository(t *testing.T) {
	h := newFakeHome(t)
	root := h.mkdir(filepath.Join(h.root, "work", "ws"))
	h.write(filepath.Join(root, "back", ".git"), "gitdir: nowhere\n")
	h.write(filepath.Join(root, "front", ".git"), "gitdir: nowhere\n")
	deps := h.deps()
	now := scanAt
	deps.Clock = func() time.Time { return now }
	deps.Projects = workspaceProjects{
		projects: fakeProjects{{ID: "ws", Path: root, Kind: domain.ProjectKindWorkspace}},
		repos:    map[string][]domain.WorkspaceRepoRecord{"ws": {{RelativePath: "back"}, {RelativePath: "front"}}},
	}
	svc := New(deps)
	var mu sync.Mutex
	calls := map[string]int{}
	frontFails := true
	svc.listTracked = func(_ context.Context, dir string, _ time.Duration) ([]string, error) {
		mu.Lock()
		defer mu.Unlock()
		name := filepath.Base(dir)
		calls[name]++
		if name == "front" && frontFails {
			return nil, errors.New("git failed")
		}
		return []string{".claude/skills/" + name + "/SKILL.md"}, nil
	}
	ctx := context.Background()
	read := func() domain.LadoSkillList {
		t.Helper()
		list, known, err := svc.SkillList(ctx, "ws")
		if err != nil || !known {
			t.Fatalf("SkillList: %v, %v", known, err)
		}
		return list
	}
	if list := read(); !slices.Equal(list.Unread, []string{"front"}) || len(list.Refs) != 1 {
		t.Fatalf("first read: %+v", list)
	}
	frontFails = false
	now = now.Add(5 * time.Second)
	if list := read(); !slices.Equal(list.Unread, []string{"front"}) || calls["back"] != 1 || calls["front"] != 1 {
		t.Fatalf("within ten seconds: %+v, calls %v", list, calls)
	}
	now = now.Add(6 * time.Second)
	if list := read(); len(list.Unread) != 0 || len(list.Refs) != 2 || calls["back"] != 1 || calls["front"] != 2 {
		t.Fatalf("after ten seconds: %+v, calls %v", list, calls)
	}
	now = now.Add(60 * time.Second)
	read()
	if calls["back"] != 2 || calls["front"] != 3 {
		t.Fatalf("after a minute: calls %v", calls)
	}
}
