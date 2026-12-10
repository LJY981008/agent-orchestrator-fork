package sessionmanager

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// LADO #137 tests with real git: which non-repository folders of a workspace
// project reach a session workspace.

// newLadoAssetsGitWorkspace makes a workspace project whose root repository
// commits gitignore and holds the ready child repository api. Its only repo
// row is api, as upstream registers a new workspace.
func newLadoAssetsGitWorkspace(t *testing.T, gitignore string) (*Manager, *fakeStore, string) {
	t.Helper()
	m, st, _, root := newGitTaskPreparationManager(t)
	child := newManagerGitRepo(t)
	childPath := filepath.Join(root, "api")
	if err := os.Rename(child, childPath); err != nil {
		t.Fatal(err)
	}
	runManagerGit(t, childPath, "remote", "add", "origin", childPath)
	runManagerGit(t, childPath, "fetch", "origin", "main")
	runManagerGit(t, childPath, "remote", "set-head", "origin", "main")
	ladoAssetsWrite(t, root, ".gitignore", gitignore)
	runManagerGit(t, root, "add", ".gitignore")
	runManagerGit(t, root, "commit", "-m", "ignore workspace children")
	project := st.projects["mer"]
	project.Kind = domain.ProjectKindWorkspace
	st.projects["mer"] = project
	st.workspaceRepo["mer"] = []domain.WorkspaceRepoRecord{
		{Name: "api", RelativePath: "api", GitStatus: domain.GitStatusReady},
	}
	return m, st, root
}

func ladoAssetsWrite(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ladoAssetsSpawn starts a worker session and returns its workspace path.
func ladoAssetsSpawn(t *testing.T, m *Manager) string {
	t.Helper()
	rec, _, _, err := m.Spawn(ctx, ports.SpawnConfig{ProjectID: "mer", Kind: domain.KindWorker})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}
	if rec.Metadata.WorkspacePath == "" {
		t.Fatal("spawned session has no workspace path")
	}
	return rec.Metadata.WorkspacePath
}

func ladoAssetsPresent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("%s missing from the session workspace: %v", path, err)
	}
}

func ladoAssetsAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s is in the session workspace (err %v), want absent", path, err)
	}
}

func TestLadoWorkspaceAssetsNewWorkspaceCopiesIgnoredFolder(t *testing.T) {
	m, _, root := newLadoAssetsGitWorkspace(t, "api/\nlocal-assets/\n")
	ladoAssetsWrite(t, root, "local-assets/note.txt", "local only\n")

	workspace := ladoAssetsSpawn(t, m)
	got, err := os.ReadFile(filepath.Join(workspace, "local-assets", "note.txt"))
	if err != nil {
		t.Fatalf("expected the ignored folder's file in the session workspace: %v", err)
	}
	if string(got) != "local only\n" {
		t.Fatalf("note.txt = %q", got)
	}
}

func TestLadoWorkspaceAssetsNewWorkspaceSkipsFolderRootDoesNotIgnore(t *testing.T) {
	m, _, root := newLadoAssetsGitWorkspace(t, "api/\nlocal-assets/\n")
	ladoAssetsWrite(t, root, "local-assets/note.txt", "local only\n")
	ladoAssetsWrite(t, root, "scratch/todo.txt", "not ignored\n")

	workspace := ladoAssetsSpawn(t, m)
	ladoAssetsPresent(t, filepath.Join(workspace, "local-assets", "note.txt"))
	ladoAssetsAbsent(t, filepath.Join(workspace, "scratch"))
}

func TestLadoWorkspaceAssetsAbsoluteLinkPolicy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creates symbolic links")
	}
	target := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(target, []byte("outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		assets *domain.WorkspaceAssetsConfig
		keep   bool
	}{
		{name: "skip by default"},
		{name: "keep", assets: &domain.WorkspaceAssetsConfig{AbsoluteLinks: domain.WorkspaceAssetLinksKeep}, keep: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, st, root := newLadoAssetsGitWorkspace(t, "api/\nlocal-assets/\n")
			project := st.projects["mer"]
			project.Config.WorkspaceAssets = tc.assets
			st.projects["mer"] = project
			ladoAssetsWrite(t, root, "local-assets/note.txt", "local only\n")
			if err := os.Symlink(target, filepath.Join(root, "local-assets", "outside")); err != nil {
				t.Fatal(err)
			}

			workspace := ladoAssetsSpawn(t, m)
			ladoAssetsPresent(t, filepath.Join(workspace, "local-assets", "note.txt"))
			link := filepath.Join(workspace, "local-assets", "outside")
			if !tc.keep {
				ladoAssetsAbsent(t, link)
				return
			}
			got, err := os.Readlink(link)
			if err != nil {
				t.Fatalf("kept link: %v", err)
			}
			if got != target {
				t.Fatalf("kept link points to %q, want %q", got, target)
			}
		})
	}
}

func TestLadoWorkspaceAssetsExistingWorkspaceCopiesOnlyRegisteredFolders(t *testing.T) {
	m, st, root := newLadoAssetsGitWorkspace(t, "api/\ndata/\n")
	// docs is a registered plain folder the root does not ignore; data is a
	// new folder the root ignores.
	ladoAssetsWrite(t, root, "docs/guide.md", "guide\n")
	ladoAssetsWrite(t, root, "data/raw.csv", "1,2\n")
	st.workspaceRepo["mer"] = append(st.workspaceRepo["mer"],
		domain.WorkspaceRepoRecord{Name: "docs", RelativePath: "docs", GitStatus: domain.GitStatusNeedsInit})

	workspace := ladoAssetsSpawn(t, m)
	ladoAssetsPresent(t, filepath.Join(workspace, "docs", "guide.md"))
	ladoAssetsAbsent(t, filepath.Join(workspace, "data"))
}

func TestLadoWorkspaceAssetsSymlinkedFolderStaysALink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks setting creates symbolic links")
	}
	m, st, root := newLadoAssetsGitWorkspace(t, "api/\nshared/\n")
	project := st.projects["mer"]
	project.Config.Symlinks = []string{"shared"}
	st.projects["mer"] = project
	ladoAssetsWrite(t, root, "shared/cache.txt", "shared\n")

	workspace := ladoAssetsSpawn(t, m)
	info, err := os.Lstat(filepath.Join(workspace, "shared"))
	if err != nil {
		t.Fatalf("shared missing from the session workspace: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("shared mode = %v, want a link, not a copy", info.Mode())
	}
}

func TestLadoWorkspaceAssetsSkipsBuildOutputFolder(t *testing.T) {
	m, _, root := newLadoAssetsGitWorkspace(t, "api/\ntarget/\nlocal-assets/\n")
	ladoAssetsWrite(t, root, "target/app.jar", "jar\n")
	ladoAssetsWrite(t, root, "local-assets/note.txt", "local only\n")

	workspace := ladoAssetsSpawn(t, m)
	ladoAssetsPresent(t, filepath.Join(workspace, "local-assets", "note.txt"))
	ladoAssetsAbsent(t, filepath.Join(workspace, "target"))
}

func TestLadoWorkspaceAssetsFolderSessionBranchDoesNotIgnoreIsLogged(t *testing.T) {
	m, _, root := newLadoAssetsGitWorkspace(t, "api/\n")
	// The canonical root ignores fresh/ only in its uncommitted .gitignore, so
	// the session branch does not ignore it.
	ladoAssetsWrite(t, root, ".gitignore", "api/\nfresh/\n")
	ladoAssetsWrite(t, root, "fresh/a.txt", "a\n")
	var buf bytes.Buffer
	m.logger = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))

	workspace := ladoAssetsSpawn(t, m)
	ladoAssetsAbsent(t, filepath.Join(workspace, "fresh"))
	out := buf.String()
	for _, want := range []string{"skipped workspace asset folders", "fresh"} {
		if !strings.Contains(out, want) {
			t.Fatalf("log %q lacks %q", out, want)
		}
	}
}
