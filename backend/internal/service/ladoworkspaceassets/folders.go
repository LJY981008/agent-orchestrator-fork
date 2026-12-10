// Package ladoworkspaceassets decides which non-repository folders of a
// workspace project are copied into every session workspace (LADO #22, #137).
//
// A workspace that registered plain folders before upstream #8701 (needs_init
// rows without a .git) keeps copying exactly those rows. A workspace without
// such rows, which is every workspace registered since, copies the top-level
// non-repository folders its root repository ignores, the same "ignored only"
// rule upstream's .worktreeinclude uses. Session start and the settings API
// both call Folders, so the screen lists what a session really gets.
package ladoworkspaceassets

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	aoprocess "github.com/aoagents/agent-orchestrator/backend/internal/process"
)

// Source tells where a folder in the copy list came from.
type Source string

// Values of Folder.Source.
const (
	// SourceRegistered is a folder the workspace registered as a needs_init
	// row before upstream #8701.
	SourceRegistered Source = "registered"
	// SourceIgnored is a top-level folder the root repository ignores, found
	// in a workspace without registered folders.
	SourceIgnored Source = "ignored"
)

// DiscoveredFolderSkips are folder names never discovered as assets: the
// build output names AO's root initialization ignores
// (workspaceRootIgnoreDenylist) and other common build or tool output. They
// apply to discovered folders only; registered rows keep their old behavior,
// and DefaultWorkspaceAssetExcludes is not changed. A project that wants such
// a folder in its sessions lists it in symlinks.
var DiscoveredFolderSkips = []string{
	"dist",
	"build",
	"target",
	"out",
	"coverage",
	"tmp",
	"temp",
	".gradle",
	".idea",
}

// FolderInput is what Folders needs to know about a workspace project.
type FolderInput struct {
	// Root is the canonical workspace root (the project path).
	Root string
	// Repos are the project's workspace repo rows.
	Repos []domain.WorkspaceRepoRecord
	// Exclude are the resolved workspaceAssets exclude patterns.
	Exclude []string
	// Symlinks is the project's symlinks setting; a folder it names is linked
	// into the session, not copied.
	Symlinks []string
}

// Folder is one folder of the copy list.
type Folder struct {
	// RelativePath is the folder relative to the workspace root, with
	// forward slashes.
	RelativePath string
	// SourcePath is the folder's absolute path in the canonical workspace.
	SourcePath string
	Source     Source
	// RequireIgnored asks the copy to check that the session root ignores the
	// folder too and to skip it otherwise.
	RequireIgnored bool
	// Excluded is true when the workspaceAssets exclude list leaves the whole
	// folder out of the copy.
	Excluded bool
}

// Folders returns the folders copied into a session workspace of the
// workspace at in.Root, sorted by path.
//
// When the workspace has registered folders (needs_init rows whose folder
// has no .git), only those are returned and git is not run. Otherwise it
// returns the top-level folders of the root that are not symbolic links, not
// .git, .ao or a repository, not the first path segment of a repo row or of
// a symlinks entry, not named in DiscoveredFolderSkips, and ignored by the
// root repository.
//
// An unreadable root yields the registered folders and no error. A failing
// git yields the registered folders and the error, so a caller can go on.
func Folders(ctx context.Context, in FolderInput) ([]Folder, error) {
	registered := registeredFolders(in)
	if len(registered) > 0 {
		return finish(registered, in.Exclude), nil
	}
	// An unreadable root has nothing to discover.
	candidates := discoveryCandidates(in)
	if len(candidates) == 0 {
		return finish(registered, in.Exclude), nil
	}
	ignored, err := rootIgnores(ctx, in.Root, candidates)
	if err != nil {
		return finish(registered, in.Exclude), err
	}
	folders := make([]Folder, 0, len(ignored))
	for _, name := range candidates {
		if !ignored[name] {
			continue
		}
		folders = append(folders, Folder{
			RelativePath:   name,
			SourcePath:     filepath.Join(in.Root, name),
			Source:         SourceIgnored,
			RequireIgnored: true,
		})
	}
	return finish(folders, in.Exclude), nil
}

// registeredFolders are the needs_init rows whose folder holds no .git, as
// the copy has listed them since #22.
func registeredFolders(in FolderInput) []Folder {
	var out []Folder
	for _, repo := range in.Repos {
		if repo.GitStatus != domain.GitStatusNeedsInit {
			continue
		}
		repoPath := filepath.Join(in.Root, filepath.FromSlash(repo.RelativePath))
		if _, err := os.Stat(filepath.Join(repoPath, ".git")); err == nil {
			continue
		}
		out = append(out, Folder{
			RelativePath: filepath.ToSlash(repo.RelativePath),
			SourcePath:   repoPath,
			Source:       SourceRegistered,
		})
	}
	return out
}

// discoveryCandidates are the top-level folder names that could be
// discovered, before asking git whether the root ignores them. An unreadable
// root has none.
func discoveryCandidates(in FolderInput) []string {
	entries, err := os.ReadDir(in.Root)
	if err != nil {
		return nil
	}
	skip := map[string]bool{".git": true, ".ao": true, domain.RootWorkspaceRepoName: true}
	for _, name := range DiscoveredFolderSkips {
		skip[name] = true
	}
	for _, repo := range in.Repos {
		if seg := firstSegment(repo.RelativePath); seg != "" {
			skip[seg] = true
		}
	}
	for _, link := range in.Symlinks {
		if seg := firstSegment(strings.TrimRight(strings.TrimSpace(link), `/\`)); seg != "" {
			skip[seg] = true
		}
	}
	var out []string
	for _, entry := range entries {
		name := entry.Name()
		if skip[name] || entry.Type()&os.ModeSymlink != 0 || !entry.IsDir() {
			continue
		}
		if _, err := os.Lstat(filepath.Join(in.Root, name, ".git")); err == nil {
			continue
		}
		out = append(out, name)
	}
	return out
}

// firstSegment is the first path segment of rel (either separator), skipping
// empty and "." segments.
func firstSegment(rel string) string {
	for _, seg := range strings.Split(strings.ReplaceAll(rel, `\`, "/"), "/") {
		if seg != "" && seg != "." {
			return seg
		}
	}
	return ""
}

// rootIgnores asks the repository at root which of the top-level folder
// names it ignores, in one `git check-ignore` run.
func rootIgnores(ctx context.Context, root string, names []string) (map[string]bool, error) {
	var stdin bytes.Buffer
	for _, name := range names {
		stdin.WriteString(name)
		stdin.WriteString("/\x00")
	}
	cmd := aoprocess.CommandContext(ctx, "git", "-C", root, "check-ignore", "-z", "--stdin")
	cmd.Stdin = &stdin
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		// check-ignore exits 1 when none of the paths is ignored.
		return map[string]bool{}, nil
	}
	if err != nil {
		if exit != nil {
			return nil, errors.Errorf("workspace assets: git check-ignore in %s: %w: %s", root, err, strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, errors.Errorf("workspace assets: git check-ignore in %s: %w", root, err)
	}
	ignored := map[string]bool{}
	for _, path := range strings.Split(string(out), "\x00") {
		if name := strings.TrimRight(path, "/"); name != "" {
			ignored[name] = true
		}
	}
	return ignored, nil
}

// finish marks excluded folders and sorts the list by path. It never returns
// nil, so a caller can serialize the result as an array.
func finish(folders []Folder, exclude []string) []Folder {
	if folders == nil {
		folders = []Folder{}
	}
	for i := range folders {
		folders[i].Excluded = domain.WorkspaceAssetExcluded(folders[i].RelativePath, exclude)
	}
	sort.SliceStable(folders, func(i, j int) bool {
		return folders[i].RelativePath < folders[j].RelativePath
	})
	return folders
}
