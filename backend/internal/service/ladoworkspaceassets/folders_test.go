package ladoworkspaceassets

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	aoprocess "github.com/aoagents/agent-orchestrator/backend/internal/process"
)

// gitRoot makes a git repository with the given .gitignore and folders.
func gitRoot(t *testing.T, gitignore string, dirs ...string) string {
	t.Helper()
	root := t.TempDir()
	out, err := aoprocess.CommandContext(context.Background(), "git", "-C", root, "init", "-q").CombinedOutput()
	if err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	writeFile(t, filepath.Join(root, ".gitignore"), gitignore)
	for _, dir := range dirs {
		mkdir(t, filepath.Join(root, filepath.FromSlash(dir)))
	}
	return root
}

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	mkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func paths(folders []Folder) []string {
	out := make([]string, 0, len(folders))
	for _, f := range folders {
		out = append(out, f.RelativePath)
	}
	return out
}

func requirePaths(t *testing.T, folders []Folder, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if got := paths(folders); !reflect.DeepEqual(got, want) {
		t.Fatalf("folders = %v, want %v", got, want)
	}
}

func folders(t *testing.T, in FolderInput) []Folder {
	t.Helper()
	got, err := Folders(context.Background(), in)
	if err != nil {
		t.Fatalf("Folders: %v", err)
	}
	if got == nil {
		t.Fatal("Folders returned nil; want a non-nil list")
	}
	return got
}

func TestFoldersDiscoversOnlyIgnoredFolders(t *testing.T) {
	root := gitRoot(t, "/local-assets/\n", "local-assets", "scratch")
	writeFile(t, filepath.Join(root, "local-assets", "note.txt"), "note")

	got := folders(t, FolderInput{Root: root})

	want := []Folder{{
		RelativePath:   "local-assets",
		SourcePath:     filepath.Join(root, "local-assets"),
		Source:         SourceIgnored,
		RequireIgnored: true,
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("folders = %+v, want %+v", got, want)
	}
}

func TestFoldersAcceptsAnchoredAndUnanchoredPatterns(t *testing.T) {
	for _, pattern := range []string{"/notes/", "notes"} {
		t.Run(pattern, func(t *testing.T) {
			root := gitRoot(t, pattern+"\n", "notes", "other")
			requirePaths(t, folders(t, FolderInput{Root: root}), "notes")
		})
	}
}

func TestFoldersSkipsRepositoriesRepoRowsSymlinksAndBuildOutput(t *testing.T) {
	root := gitRoot(t, "*\n!.gitignore\n",
		"api", "services/api", "nested", "shared", "configs", "target", "build", "dist", "notes", ".ao", domain.RootWorkspaceRepoName)
	mkdir(t, filepath.Join(root, "api", ".git"))
	writeFile(t, filepath.Join(root, "nested", ".git"), "gitdir: elsewhere\n")
	writeFile(t, filepath.Join(root, "ignored.txt"), "a file, not a folder")
	if err := os.Symlink(filepath.Join(root, "notes"), filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	repos := []domain.WorkspaceRepoRecord{
		{Name: "api", RelativePath: "api", GitStatus: domain.GitStatusReady},
		{Name: "services-api", RelativePath: "services/api", GitStatus: domain.GitStatusReady},
	}

	got := folders(t, FolderInput{
		Root:     root,
		Repos:    repos,
		Symlinks: []string{" shared/ ", "configs/dev.toml"},
	})

	requirePaths(t, got, "notes")
}

func TestFoldersSkipsEveryBuiltInName(t *testing.T) {
	root := gitRoot(t, "*\n!.gitignore\n", append([]string{"keep"}, DiscoveredFolderSkips...)...)
	requirePaths(t, folders(t, FolderInput{Root: root}), "keep")
}

func TestFoldersMarksExcludedFolders(t *testing.T) {
	root := gitRoot(t, "/.venv/\n/notes/\n", ".venv", "notes")

	got := folders(t, FolderInput{Root: root, Exclude: domain.DefaultWorkspaceAssetExcludes})

	requirePaths(t, got, ".venv", "notes")
	if !got[0].Excluded || got[1].Excluded {
		t.Fatalf("excluded = [%v %v], want [true false]", got[0].Excluded, got[1].Excluded)
	}
}

func TestFoldersRegisteredRowsWinOverDiscovery(t *testing.T) {
	root := gitRoot(t, "/data/\n", "docs", "data", "ready", "inited")
	mkdir(t, filepath.Join(root, "inited", ".git"))
	repos := []domain.WorkspaceRepoRecord{
		{Name: "docs", RelativePath: "docs", GitStatus: domain.GitStatusNeedsInit},
		{Name: "inited", RelativePath: "inited", GitStatus: domain.GitStatusNeedsInit},
		{Name: "ready", RelativePath: "ready", GitStatus: domain.GitStatusReady},
	}
	// A registered workspace never runs git: an empty PATH would fail it.
	t.Setenv("PATH", "")

	got := folders(t, FolderInput{Root: root, Repos: repos, Exclude: []string{"docs"}})

	want := []Folder{{
		RelativePath: "docs",
		SourcePath:   filepath.Join(root, "docs"),
		Source:       SourceRegistered,
		Excluded:     true,
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("folders = %+v, want %+v", got, want)
	}
}

func TestFoldersRunsNoGitWithoutCandidates(t *testing.T) {
	// Not a repository, and no git on PATH: running git would fail.
	root := t.TempDir()
	mkdir(t, filepath.Join(root, "target"))
	mkdir(t, filepath.Join(root, "repo", ".git"))
	t.Setenv("PATH", "")

	requirePaths(t, folders(t, FolderInput{Root: root}))
}

func TestFoldersMissingRootIsEmpty(t *testing.T) {
	requirePaths(t, folders(t, FolderInput{Root: filepath.Join(t.TempDir(), "gone")}))
}

func TestFoldersReturnsGitFailure(t *testing.T) {
	// A folder to ask about, but the root is not a repository.
	root := t.TempDir()
	mkdir(t, filepath.Join(root, "notes"))

	got, err := Folders(context.Background(), FolderInput{Root: root})

	if err == nil {
		t.Fatal("Folders: want the git error")
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("folders = %#v, want an empty list", got)
	}
}
