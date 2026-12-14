package ladoverify

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// TreePaths lists, in the order asked, the paths a commit's tree holds; a
// rev that names nothing fails, and an empty rev or one that starts with a
// dash is refused before git runs.
func TestExecGitTreePaths(t *testing.T) {
	r := newTestRepo(t, t0)
	skills := domain.LadoVerifySkillPaths()
	ctx := context.Background()
	git := ExecGit{}

	if held, err := git.TreePaths(ctx, r.upstream, "HEAD", skills); err != nil || len(held) != 0 {
		t.Fatalf("TreePaths of a tree without a skill = %v, %v; want none", held, err)
	}
	r.write(r.upstream, ".codex/skills/verify/SKILL.md", "# verify\n")
	r.write(r.upstream, ".claude/skills/verify/SKILL.md", "# verify\n")
	r.write(r.upstream, ".claude/skills/verify-more/SKILL.md", "# not it\n")
	head := r.commit(t0.Add(time.Minute), r.upstream, "Add the verify skills")
	held, err := git.TreePaths(ctx, r.upstream, head, skills)
	if want := []string{skills[0], skills[2]}; err != nil || !slices.Equal(held, want) {
		t.Fatalf("TreePaths = %v, %v; want %v in the order asked", held, err, want)
	}
	if held, err := git.TreePaths(ctx, r.upstream, "HEAD~1", skills); err != nil || len(held) != 0 {
		t.Fatalf("TreePaths of the commit before = %v, %v; want none", held, err)
	}
	if _, err := git.TreePaths(ctx, r.upstream, "refs/remotes/nowhere/main", skills); err == nil {
		t.Fatal("TreePaths of a ref that names nothing = nil error")
	}
	if held, err := git.TreePaths(ctx, r.upstream, head, nil); err != nil || held != nil {
		t.Fatalf("TreePaths of no paths = %v, %v; want nothing", held, err)
	}

	// No git runs for a rev that is empty or looks like an option.
	t.Setenv("PATH", "")
	for _, rev := range []string{"", "-", "--output=x"} {
		if _, err := git.TreePaths(ctx, r.upstream, rev, skills); err == nil || !strings.Contains(err.Error(), "not a revision") {
			t.Errorf("TreePaths(%q) = %v, want a refusal before git", rev, err)
		}
	}
}

// skillBranches resolves each repository folder to the base branch the test
// gives it, and remembers the folders asked.
type skillBranches struct {
	mu    sync.Mutex
	byDir map[string]ports.WorkspaceDefaultBranch
	dirs  []string
}

func (b *skillBranches) ResolveDefaultBranch(_ context.Context, dir, _ string) (ports.WorkspaceDefaultBranch, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.dirs = append(b.dirs, dir)
	return b.byDir[dir], nil
}

func (b *skillBranches) set(dir string, base ports.WorkspaceDefaultBranch) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.byDir[dir] = base
}

func newSkillService(reads *verifyReads, git Git, branches Branches) *Service {
	return New(Deps{Projects: reads, Git: git, Branches: branches, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
}

// ProjectVerifySkills reads each repository's base branch as the resolver
// names it: the canonical BaseRef, on whatever remote, else the remote and
// branch, origin when the remote is empty. It finds the skill once the base
// holds it, and gives the repository's LADO ref for a task.
func TestProjectVerifySkillsReadsTheBaseRef(t *testing.T) {
	r := newTestRepo(t, t0)
	reads := &verifyReads{}
	reads.setProject(domain.ProjectRecord{ID: "p1", Path: r.dir, RepoOriginURL: "https://github.com/acme/app.git"}, nil)
	branches := &skillBranches{byDir: map[string]ports.WorkspaceDefaultBranch{
		r.dir: {Remote: "origin", Branch: "main", BaseRef: "refs/remotes/origin/main"},
	}}
	svc := newSkillService(reads, ExecGit{}, branches)
	ctx := context.Background()

	got, err := svc.ProjectVerifySkills(ctx, "p1")
	if err != nil || len(got) != 1 || got[0] != (VerifySkillRead{Repo: "github:acme/app"}) {
		t.Fatalf("ProjectVerifySkills without a skill = %+v, %v; want acme/app with no path", got, err)
	}

	// The skill lands on a remote that is not origin: only that remote's
	// branch holds it.
	r.write(r.upstream, ".agents/skills/verify/SKILL.md", "# verify\n")
	r.commit(t0.Add(time.Minute), r.upstream, "Add the verify skill")
	r.git(t0, r.dir, "fetch", "-q", r.upstream, "+refs/heads/main:refs/remotes/up/main")
	if got, err := svc.ProjectVerifySkills(ctx, "p1"); err != nil || got[0].Path != "" || got[0].Err != nil {
		t.Fatalf("ProjectVerifySkills at origin = %+v, %v; want no path", got, err)
	}
	branches.set(r.dir, ports.WorkspaceDefaultBranch{Remote: "up", Branch: "main", BaseRef: "refs/remotes/up/main"})
	if got, err := svc.ProjectVerifySkills(ctx, "p1"); err != nil || got[0].Path != ".agents/skills/verify/SKILL.md" || got[0].Err != nil {
		t.Fatalf("ProjectVerifySkills at the up remote's BaseRef = %+v, %v; want the skill", got, err)
	}
	branches.set(r.dir, ports.WorkspaceDefaultBranch{Remote: "up", Branch: "main"})
	if got, err := svc.ProjectVerifySkills(ctx, "p1"); err != nil || got[0].Path != ".agents/skills/verify/SKILL.md" {
		t.Fatalf("ProjectVerifySkills at up/main without a BaseRef = %+v, %v; want the skill", got, err)
	}
	branches.set(r.dir, ports.WorkspaceDefaultBranch{Branch: "main"})
	if got, err := svc.ProjectVerifySkills(ctx, "p1"); err != nil || got[0].Path != "" || got[0].Err != nil {
		t.Fatalf("ProjectVerifySkills at origin/main without a remote = %+v, %v; want no path", got, err)
	}

	// Once origin holds it too, the base branch has it.
	r.publish(t0)
	r.git(t0, r.dir, "fetch", "-q", "origin")
	if got, err := svc.ProjectVerifySkills(ctx, "p1"); err != nil || got[0].Path != ".agents/skills/verify/SKILL.md" {
		t.Fatalf("ProjectVerifySkills after origin moved = %+v, %v; want the skill", got, err)
	}

	// A branch the resolver cannot name, a ref that names nothing and a git
	// that cannot list a tree are errors of the repository's read.
	branches.set(r.dir, ports.WorkspaceDefaultBranch{})
	if got, err := svc.ProjectVerifySkills(ctx, "p1"); err != nil || got[0].Err == nil || got[0].Path != "" || got[0].Repo != "github:acme/app" {
		t.Fatalf("ProjectVerifySkills with no branch = %+v, %v; want the repository with its error", got, err)
	}
	branches.set(r.dir, ports.WorkspaceDefaultBranch{BaseRef: "refs/remotes/gone/main"})
	if got, err := svc.ProjectVerifySkills(ctx, "p1"); err != nil || got[0].Err == nil {
		t.Fatalf("ProjectVerifySkills at a ref that names nothing = %+v, %v; want its error", got, err)
	}
	branches.set(r.dir, ports.WorkspaceDefaultBranch{Remote: "origin", Branch: "main", BaseRef: "refs/remotes/origin/main"})
	if got, err := newSkillService(reads, &verifyGit{}, branches).ProjectVerifySkills(ctx, "p1"); err != nil || got[0].Err == nil {
		t.Fatalf("ProjectVerifySkills with a git that cannot list = %+v, %v; want its error", got, err)
	}

	// Without a resolver the configured branch is read on origin.
	reads.setProject(domain.ProjectRecord{ID: "p1", Path: r.dir, RepoOriginURL: "https://github.com/acme/app.git",
		Config: domain.ProjectConfig{DefaultBranch: "main"}}, nil)
	if got, err := newSkillService(reads, ExecGit{}, nil).ProjectVerifySkills(ctx, "p1"); err != nil || got[0].Path != ".agents/skills/verify/SKILL.md" {
		t.Fatalf("ProjectVerifySkills without a resolver = %+v, %v; want the skill at origin/main", got, err)
	}
}

// In a workspace each repository with an origin is read in its own folder
// and named by it; one without an origin is left out.
func TestProjectVerifySkillsWorkspaceFolders(t *testing.T) {
	r := newTestRepo(t, t0)
	r.write(r.upstream, ".claude/skills/verify/SKILL.md", "# verify\n")
	r.commit(t0.Add(time.Minute), r.upstream, "Add the verify skill")
	r.publish(t0)
	r.git(t0, r.dir, "fetch", "-q", "origin")

	reads := &verifyReads{}
	reads.setProject(domain.ProjectRecord{ID: "ws", Path: r.root, Kind: domain.ProjectKindWorkspace}, []domain.WorkspaceRepoRecord{
		{ProjectID: "ws", Name: "docs", RelativePath: "docs"},
		{ProjectID: "ws", Name: "app", RelativePath: "app", RepoOriginURL: "https://github.com/acme/app.git"},
	})
	branches := &skillBranches{byDir: map[string]ports.WorkspaceDefaultBranch{
		filepath.Join(r.root, "app"): {Remote: "origin", Branch: "main", BaseRef: "refs/remotes/origin/main"},
	}}
	got, err := newSkillService(reads, ExecGit{}, branches).VerifySkills(context.Background(), "ws")
	want := VerifySkillRead{Repo: "github:acme/app", Folder: "app", Path: ".claude/skills/verify/SKILL.md"}
	if err != nil || len(got) != 1 || got[0] != want {
		t.Fatalf("VerifySkills of the workspace = %+v, %v; want %+v", got, err, want)
	}
	if !slices.Equal(branches.dirs, []string{filepath.Join(r.root, "app")}) {
		t.Fatalf("folders resolved = %v, want only app", branches.dirs)
	}
}

// A project without a repository LADO can make tasks in has an empty list;
// an unknown or archived project is PROJECT_NOT_FOUND.
func TestVerifySkillsEmptyAndUnknownProjects(t *testing.T) {
	reads := &verifyReads{}
	reads.setProject(domain.ProjectRecord{ID: "local", Path: t.TempDir()}, nil)
	reads.setProject(domain.ProjectRecord{ID: "old", Path: t.TempDir(), RepoOriginURL: "https://github.com/acme/old.git", ArchivedAt: t0}, nil)
	svc := newSkillService(reads, ExecGit{}, &skillBranches{byDir: map[string]ports.WorkspaceDefaultBranch{}})
	ctx := context.Background()

	got, err := svc.VerifySkills(ctx, "local")
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("VerifySkills of a project without an origin = %#v, %v; want an empty list", got, err)
	}
	for _, id := range []domain.ProjectID{"missing", "old"} {
		_, err := svc.VerifySkills(ctx, id)
		requireAPIError(t, err, apierr.KindNotFound, "PROJECT_NOT_FOUND")
	}
}
