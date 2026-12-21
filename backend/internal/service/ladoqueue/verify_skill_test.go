package ladoqueue

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// TreePaths lists, of the paths asked for, those a commit's tree holds, in
// the order asked; an empty or dash-led revision runs no git.
func TestExecGitTreePaths(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	gitIn := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	gitIn("init", "-q")
	for _, path := range []string{".codex/skills/verify/SKILL.md", ".agents/skills/verify/SKILL.md", "README.md"} {
		full := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn("add", ".")
	gitIn("commit", "-q", "-m", "init")
	head := gitIn("rev-parse", "HEAD")

	held, err := execGit{}.TreePaths(context.Background(), dir, head, domain.LadoVerifySkillPaths())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{".agents/skills/verify/SKILL.md", ".codex/skills/verify/SKILL.md"}; !slices.Equal(held, want) {
		t.Fatalf("held = %v, want %v", held, want)
	}
	if held, err := (execGit{}).TreePaths(context.Background(), dir, head, []string{".claude/skills/verify/SKILL.md"}); err != nil || len(held) != 0 {
		t.Fatalf("held = %v, %v, want none", held, err)
	}
	// No git runs for these: the folder is no repository, so git would fail
	// with another message.
	missing := filepath.Join(dir, "missing")
	for _, rev := range []string{"", "-p", "--output=x"} {
		_, err := execGit{}.TreePaths(context.Background(), missing, rev, domain.LadoVerifySkillPaths())
		if err == nil || !strings.Contains(err.Error(), "not a revision") {
			t.Fatalf("TreePaths(%q) = %v, want it refused without git", rev, err)
		}
	}
}

// The worker's verify paragraph names the skill, says there is none, or
// asks it to look, and every prompt's evidence form has the run section.
func TestVerifySkillParagraph(t *testing.T) {
	recording := []string{
		"Write every attachment first and the evidence file last.",
		"it does not hold the integration",
		"End the note of `ao report --done` with `verify: <status> — <the result in one line>`.",
	}
	run := []string{
		"run it once on the last head before you open or update the pull request",
		"invoke the verify skill (Claude Code 2.1.286 and later also runs it on its own before a commit)",
		"read that SKILL.md and follow it",
		"in `lado/verify/` in your session artifact directory and register each with `ao artifact add <path>`",
		"Artifacts tab",
	}
	statuses := []string{"`status: done` when you launched the app", "`status: not_applicable` with a `reason` when you changed only documents or tests", "`status: none` otherwise"}
	noSkill := "ot write a verify skill unless the plan asks for one."
	// Every case points at the worker's own browser (#189) and keeps its
	// screenshots under lado/verify/.
	browser := "To open and check pages, use `ao lado browser`, your session's own isolated browser: " +
		"save each screenshot with `--filename` set to an absolute path under `lado/verify/` in your session artifact directory, " +
		"then register it with `ao artifact add <path>`."
	recording = append(recording, browser)

	found := verifySkillParagraph(verifySkills{known: true, paths: []string{".claude/skills/verify/SKILL.md"}})
	wantAll(t, "found", found, append(append([]string{
		"The commit you start from keeps a verify skill at `.claude/skills/verify/SKILL.md`, which says how to launch the app",
		"In the evidence file's `run:` section write `status: done`, the skill's path, the steps you took, the result and the paths of the attachments",
	}, run...), recording...), []string{"keeps no verify skill", "If the worktree", noSkill})

	two := verifySkillParagraph(verifySkills{known: true, paths: []string{"web/.claude/skills/verify/SKILL.md", "services/app/.agents/skills/verify/SKILL.md"}})
	wantAll(t, "two", two, []string{"keeps verify skills at `web/.claude/skills/verify/SKILL.md` and `services/app/.agents/skills/verify/SKILL.md`"}, nil)

	none := verifySkillParagraph(verifySkills{known: true})
	wantAll(t, "none", none, append(append([]string{
		"The commit you start from keeps no verify skill (none of `.claude/skills/verify/SKILL.md`, `.agents/skills/verify/SKILL.md` and `.codex/skills/verify/SKILL.md`).",
		noSkill,
	}, statuses...), recording...), []string{"Put the screenshots and logs it makes", "If the worktree"})

	unknown := verifySkillParagraph(verifySkills{})
	wantAll(t, "unknown", unknown, append(append(append([]string{
		"If the worktree of a repository you change holds one of `.claude/skills/verify/SKILL.md`, `.agents/skills/verify/SKILL.md` and `.codex/skills/verify/SKILL.md`, the project's verify skill, run it once",
		noSkill,
	}, run...), statuses...), recording...), []string{"The commit you start from keeps"})

	// A role whose browser is off (#193) loses that sentence and nothing else.
	for name, skills := range map[string]verifySkills{
		"found":   {known: true, paths: []string{".claude/skills/verify/SKILL.md"}},
		"none":    {known: true},
		"unknown": {},
	} {
		with := verifySkillParagraph(skills)
		skills.browserOff = true
		if got, want := verifySkillParagraph(skills), strings.Replace(with, browser+" ", "", 1); got != want || got == with {
			t.Errorf("%s with the browser off = %q, want %q", name, got, want)
		}
	}

	task, in := testTask(), mrRunInput(mrPlanText)
	run1 := domain.LadoPartRun{Branch: "lado/abc/integration", HeadSHA: testDispatchSHA}
	part := domain.LadoTaskPart{PartID: "a", Title: "A", Steps: []int{1}}
	for name, prompt := range map[string]string{
		"worker":      workerPrompt(task, in, "main", false, nil, verifySkills{known: true}),
		"integration": integrationPrompt(task, in, nil, run1, []domain.LadoTaskPart{part}, nil, nil, verifySkills{}, nil),
	} {
		if !strings.Contains(prompt, browser) {
			t.Errorf("%s prompt's Verification paragraph lacks the browser sentence:\n%s", name, prompt)
		}
		if !strings.Contains(prompt, "\nrun:\n  status: done              # done | none | not_applicable\n") ||
			!strings.Contains(prompt, "    - lado/verify/<file>") || !strings.Contains(prompt, "  reason: <why you ran nothing") {
			t.Errorf("%s prompt's evidence form lacks the run section:\n%s", name, prompt)
		}
	}
}

// A single worker of a repository is told the verify skill its dispatch's
// base commit holds, or that it holds none; when git cannot tell, the base
// is unknown or the project is a workspace, it is asked to look.
func TestDispatchNamesTheVerifySkillOfTheBase(t *testing.T) {
	skill := ".agents/skills/verify/SKILL.md"
	conditional := "If the worktree of a repository you change holds one of"
	workspacePlan := "---\ntask: task-1\nissue: github:acme/app#12\nbase_ref: main\nrepos: [web, services/app]\n---\n\n# Plan\n"
	workspace := func(f *fixture) {
		f.projects.project = domain.ProjectRecord{
			ID: "proj-1", Path: "/work/suite", Kind: domain.ProjectKindWorkspace,
			Config: domain.ProjectConfig{DefaultBranch: "develop"},
		}
		f.projects.repos = []domain.WorkspaceRepoRecord{
			{ProjectID: "proj-1", Name: "web", RelativePath: "web", RepoOriginURL: "https://github.com/acme/web.git", DefaultBranch: "trunk"},
			{ProjectID: "proj-1", Name: "app", RelativePath: "services/app", RepoOriginURL: "https://github.com/acme/app.git", DefaultBranch: "main"},
		}
	}
	cases := []struct {
		name   string
		setup  func(f *fixture)
		want   string
		absent string
		trees  []string
	}{
		{"a skill", func(f *fixture) {
			f.git.files = map[string][]string{testDispatchSHA: {"README.md", skill}}
		}, "The commit you start from keeps a verify skill at `" + skill + "`", conditional, []string{testDispatchSHA}},
		{"no skill", func(*fixture) {}, "The commit you start from keeps no verify skill", conditional, []string{testDispatchSHA}},
		{"git fails", func(f *fixture) {
			f.git.files = map[string][]string{testDispatchSHA: {skill}}
			f.git.treeErr = errors.New("ls-tree failed")
		}, conditional, "The commit you start from keeps", []string{testDispatchSHA}},
		{"no dispatch SHA", func(f *fixture) {
			f.git.revErr = errors.New("no such ref")
			f.git.sha = ""
		}, conditional, "The commit you start from keeps", nil},
		{"a workspace", func(f *fixture) {
			workspace(f)
			f.git.files = map[string][]string{testDispatchSHA: {skill}}
		}, conditional, "The commit you start from keeps", nil},
		{"a workspace plan with repos", func(f *fixture) {
			workspace(f)
			f.tasks.input.PlanText = workspacePlan
			f.git.files = map[string][]string{testDispatchSHA: {skill}}
		}, conditional, "The commit you start from keeps", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			c.setup(f)
			f.store.add(testEntry("entry-1", t0.Add(-10*time.Minute)))

			f.tick(t, t0)

			spawned := f.sessions.spawned()
			if len(spawned) != 1 {
				t.Fatalf("spawned %v, want the worker", spawnIDs(spawned))
			}
			wantAll(t, c.name, spawned[0].Prompt, []string{c.want, "\nrun:\n"}, []string{c.absent})
			f.git.mu.Lock()
			trees := slices.Clone(f.git.trees)
			f.git.mu.Unlock()
			if !slices.Equal(trees, c.trees) {
				t.Fatalf("read the trees of %v, want %v", trees, c.trees)
			}
		})
	}
}

// The integration worker is told each repository's verify skill at its
// base commit, under its folder in a workspace; a repository whose base is
// unknown or whose tree git cannot read leaves it asked to look.
func TestIntegrationVerifySkills(t *testing.T) {
	skill := ".claude/skills/verify/SKILL.md"
	f := newFixture(t)
	f.git.files = map[string][]string{
		"aaaa": {skill},
		"bbbb": {"README.md"},
		"cccc": {".codex/skills/verify/SKILL.md"},
	}
	ctx := context.Background()
	single := []domain.LadoPartRunRepo{{Dir: "/work/app", BaseSHA: "aaaa"}}
	if got := f.svc.integrationVerifySkills(ctx, single); !got.known || !slices.Equal(got.paths, []string{skill}) {
		t.Fatalf("single = %+v, want the skill", got)
	}
	repos := []domain.LadoPartRunRepo{
		{Relative: "web", Dir: "/work/suite/web", BaseSHA: "aaaa"},
		{Relative: "docs", Dir: "/work/suite/docs", BaseSHA: "bbbb"},
		{Relative: "services/app/", Dir: "/work/suite/services/app", BaseSHA: "cccc"},
	}
	got := f.svc.integrationVerifySkills(ctx, repos)
	want := []string{"web/" + skill, "services/app/.codex/skills/verify/SKILL.md"}
	if !got.known || !slices.Equal(got.paths, want) {
		t.Fatalf("workspace = %+v, want %v", got, want)
	}
	if got := f.svc.integrationVerifySkills(ctx, []domain.LadoPartRunRepo{{Dir: "/work/suite/docs", BaseSHA: "bbbb"}}); !got.known || len(got.paths) != 0 {
		t.Fatalf("no skill = %+v, want known and none", got)
	}

	task, in := testTask(), mrRunInput(mrMultiRepoPlanText)
	run := domain.LadoPartRun{Branch: "lado/abc/integration", HeadSHA: testDispatchSHA}
	part := domain.LadoTaskPart{PartID: "a", Title: "A", Steps: []int{1}}
	prompt := integrationPrompt(task, in, nil, run, []domain.LadoTaskPart{part}, repos, nil, got, nil)
	wantAll(t, "workspace integration", prompt, []string{
		"keeps verify skills at `web/.claude/skills/verify/SKILL.md` and `services/app/.codex/skills/verify/SKILL.md`",
	}, []string{"If the worktree"})

	f.git.mu.Lock()
	f.git.trees = nil
	f.git.mu.Unlock()
	unknownBase := []domain.LadoPartRunRepo{repos[0], {Relative: "docs", Dir: "/work/suite/docs"}}
	if got := f.svc.integrationVerifySkills(ctx, unknownBase); got.known {
		t.Fatalf("an unknown base = %+v, want unknown", got)
	}
	if trees := f.git.trees; !slices.Equal(trees, []string{"aaaa"}) {
		t.Fatalf("read the trees of %v, want only the known base", trees)
	}
	if got := f.svc.integrationVerifySkills(ctx, nil); got.known {
		t.Fatalf("no repositories = %+v, want unknown", got)
	}
	f.git.treeErr = errors.New("ls-tree failed")
	if got := f.svc.integrationVerifySkills(ctx, single); got.known {
		t.Fatalf("a git failure = %+v, want unknown", got)
	}
}

// failingSettingsStore is a store whose project settings cannot be read.
type failingSettingsStore struct{ Store }

func (failingSettingsStore) LadoProjectSettings(context.Context, domain.ProjectID) (domain.LadoProjectSettings, error) {
	return domain.LadoProjectSettings{}, errors.New("database is locked")
}

// #193: a single worker's prompt points at the browser unless its project
// turned it off for that role; the other roles do not matter to it.
func TestDispatchLeavesTheBrowserOutWhereItIsOff(t *testing.T) {
	for _, c := range []struct {
		name  string
		roles domain.LadoBrowserRoles
		want  bool
	}{
		{"the default", domain.LadoBrowserRoles{}, true},
		{"single off", domain.NewLadoBrowserRoles(false, true, true), false},
		{"only single on", domain.NewLadoBrowserRoles(true, false, false), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.store.browserRoles = c.roles
			f.store.add(testEntry("entry-1", t0.Add(-10*time.Minute)))
			f.tick(t, t0)
			spawned := f.sessions.spawned()
			if len(spawned) != 1 {
				t.Fatalf("spawned %v, want the worker", spawnIDs(spawned))
			}
			if got := strings.Contains(spawned[0].Prompt, "ao lado browser"); got != c.want {
				t.Fatalf("the prompt points at the browser = %v, want %v:\n%s", got, c.want, spawned[0].Prompt)
			}
			wantAll(t, c.name, spawned[0].Prompt, []string{"The commit you start from keeps no verify skill", "\nrun:\n"}, nil)
		})
	}
}

// Settings LADO cannot read count as off for every role, and are logged.
func TestVerifyBrowserOffFailsClosed(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	for _, role := range []string{domain.LadoRoleSingle, domain.LadoRoleIntegration} {
		if f.svc.verifyBrowserOff(ctx, "proj-1", role) {
			t.Errorf("%s: off by default, want on", role)
		}
	}
	f.store.browserRoles = domain.NewLadoBrowserRoles(true, true, false)
	if f.svc.verifyBrowserOff(ctx, "proj-1", domain.LadoRoleSingle) || !f.svc.verifyBrowserOff(ctx, "proj-1", domain.LadoRoleIntegration) {
		t.Error("the roles do not follow their own setting")
	}
	f.store.browserRoles = domain.LadoBrowserRoles{}
	f.svc.deps.Store = failingSettingsStore{f.svc.deps.Store}
	for _, role := range []string{domain.LadoRoleSingle, domain.LadoRoleIntegration} {
		if !f.svc.verifyBrowserOff(ctx, "proj-1", role) {
			t.Errorf("%s: on although the settings cannot be read", role)
		}
	}
	if logs := f.logs.String(); strings.Count(logs, "level=WARN") != 2 || !strings.Contains(logs, "browser roles") {
		t.Errorf("logs = %s, want a warning for each read", logs)
	}
}
