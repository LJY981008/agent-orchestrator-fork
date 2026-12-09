package ladoqueue

// The git writes of a parts run (docs/LJY-PRD/TDD.md §5.4). LADO writes only
// branches under refs/heads/lado/<task>/ and commits it merges there. It
// merges without a worktree or a checkout: git merge-tree computes the merged
// tree in the object store and git commit-tree makes the merge commit, so no
// branch is ever checked out by LADO and no hook of the repository runs. The
// base branch and every other branch stay as they are.

import (
	"context"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	aoprocess "github.com/aoagents/agent-orchestrator/backend/internal/process"
)

// partGitTimeout bounds one git call of a parts run; a merge of a large tree
// takes longer than a read.
const partGitTimeout = 2 * time.Minute

// ladoRefPrefix is the only ref namespace LADO writes.
const ladoRefPrefix = "refs/heads/lado/"

// ladoMergeAuthor is who LADO's merge commits name.
const (
	ladoMergeName  = "LADO"
	ladoMergeEmail = "lado@localhost"
)

// errMergeConflict means the part's branch does not merge into the
// integration branch without a conflict.
var errMergeConflict = errors.New("the merge has conflicts")

// PartGit writes the branches of parts runs.
type PartGit interface {
	// CreateBranch makes branch name point at sha. A branch that already
	// points there is fine; one that points elsewhere is an error.
	CreateBranch(ctx context.Context, dir, name, sha string) error
	// MoveBranch moves branch name from old to new, only while it still
	// points at old.
	MoveBranch(ctx context.Context, dir, name, newSHA, oldSHA string) error
	// Merge makes a merge commit of tip into head with message, without
	// moving any branch, and returns it; errMergeConflict when the two
	// conflict.
	Merge(ctx context.Context, dir, head, tip, message string) (string, error)
	// IsAncestor reports whether ancestor is an ancestor of, or the same
	// commit as, descendant.
	IsAncestor(ctx context.Context, dir, ancestor, descendant string) (bool, error)
	// Parents returns the parents of a commit, first parent first.
	Parents(ctx context.Context, dir, sha string) ([]string, error)
	// BranchSHA returns the commit a branch points at, "" when it does not
	// exist.
	BranchSHA(ctx context.Context, dir, name string) (string, error)
}

// execPartGit runs the system git with every prompt off.
type execPartGit struct{}

func ladoRef(name string) (string, error) {
	ref := "refs/heads/" + name
	if !strings.HasPrefix(ref, ladoRefPrefix) || strings.Contains(name, "..") || strings.ContainsAny(name, " ~^:?*[\\") {
		return "", errors.Errorf("LADO writes only branches under lado/, not %q", name)
	}
	return ref, nil
}

func (execPartGit) BranchSHA(ctx context.Context, dir, name string) (string, error) {
	ref, err := ladoRef(name)
	if err != nil {
		return "", err
	}
	out, err := runPartGit(ctx, dir, nil, "for-each-ref", "--format=%(objectname)", "--end-of-options", ref)
	if err != nil {
		return "", errors.Errorf("read branch %s: %w", name, err)
	}
	return out, nil
}

func (g execPartGit) CreateBranch(ctx context.Context, dir, name, sha string) error {
	ref, err := ladoRef(name)
	if err != nil {
		return err
	}
	if !commitID.MatchString(sha) {
		return errors.Errorf("create branch %s: %q is not a commit id", name, sha)
	}
	current, err := g.BranchSHA(ctx, dir, name)
	if err != nil {
		return err
	}
	switch current {
	case sha:
		return nil
	case "":
	default:
		return errors.Errorf("branch %s already points at %s, not %s", name, current, sha)
	}
	// The empty old value creates the ref only while it does not exist.
	if _, err := runPartGit(ctx, dir, nil, "update-ref", "-m", "LADO: start "+name, "--end-of-options", ref, sha, ""); err != nil {
		return errors.Errorf("create branch %s: %w", name, err)
	}
	return nil
}

func (execPartGit) MoveBranch(ctx context.Context, dir, name, newSHA, oldSHA string) error {
	ref, err := ladoRef(name)
	if err != nil {
		return err
	}
	if !commitID.MatchString(newSHA) || !commitID.MatchString(oldSHA) {
		return errors.Errorf("move branch %s: not commit ids", name)
	}
	if _, err := runPartGit(ctx, dir, nil, "update-ref", "-m", "LADO: integrate", "--end-of-options", ref, newSHA, oldSHA); err != nil {
		return errors.Errorf("move branch %s from %s to %s: %w", name, oldSHA, newSHA, err)
	}
	return nil
}

func (execPartGit) Merge(ctx context.Context, dir, head, tip, message string) (string, error) {
	if !commitID.MatchString(head) || !commitID.MatchString(tip) {
		return "", errors.New("merge: not commit ids")
	}
	tree, err := runPartGit(ctx, dir, nil, "merge-tree", "--write-tree", "--no-messages", "--name-only", "--end-of-options", head, tip)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", errMergeConflict
	}
	if err != nil {
		return "", errors.Errorf("merge %s into %s: %w", tip, head, err)
	}
	tree, _, _ = strings.Cut(tree, "\n")
	if !commitID.MatchString(tree) {
		return "", errors.Errorf("merge %s into %s: git gave no tree", tip, head)
	}
	return commitMerge(ctx, dir, tree, head, tip, message)
}

// commitMerge makes the merge commit of tip into head with tree, as LADO.
func commitMerge(ctx context.Context, dir, tree, head, tip, message string) (string, error) {
	env := []string{
		"GIT_AUTHOR_NAME=" + ladoMergeName, "GIT_AUTHOR_EMAIL=" + ladoMergeEmail,
		"GIT_COMMITTER_NAME=" + ladoMergeName, "GIT_COMMITTER_EMAIL=" + ladoMergeEmail,
	}
	sha, err := runPartGit(ctx, dir, env, "-c", "commit.gpgsign=false", "commit-tree", tree, "-p", head, "-p", tip, "-m", message)
	if err != nil {
		return "", errors.Errorf("commit the merge of %s into %s: %w", tip, head, err)
	}
	if !commitID.MatchString(sha) {
		return "", errors.Errorf("commit the merge of %s into %s: git gave no commit", tip, head)
	}
	return sha, nil
}

func (execPartGit) IsAncestor(ctx context.Context, dir, ancestor, descendant string) (bool, error) {
	if !commitID.MatchString(ancestor) || !commitID.MatchString(descendant) {
		return false, errors.New("is-ancestor: not commit ids")
	}
	_, err := runPartGit(ctx, dir, nil, "merge-base", "--is-ancestor", "--end-of-options", ancestor, descendant)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	if err != nil {
		return false, errors.Errorf("is %s an ancestor of %s: %w", ancestor, descendant, err)
	}
	return true, nil
}

func (execPartGit) Parents(ctx context.Context, dir, sha string) ([]string, error) {
	if !commitID.MatchString(sha) {
		return nil, errors.New("parents: not a commit id")
	}
	out, err := runPartGit(ctx, dir, nil, "rev-list", "--parents", "-n", "1", "--end-of-options", sha, "--")
	if err != nil {
		return nil, errors.Errorf("read the parents of %s: %w", sha, err)
	}
	fields := strings.Fields(out)
	if len(fields) == 0 {
		return nil, errors.Errorf("read the parents of %s: no output", sha)
	}
	return fields[1:], nil
}

// runPartGit runs git in dir with prompts off and env added, and returns its
// output without the trailing line break.
func runPartGit(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, partGitTimeout)
	defer cancel()
	cmd := aoprocess.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=Never"), env...)
	out, err := cmd.Output()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", errors.Errorf("git %s gave no answer within %s", args[0], partGitTimeout)
	}
	if err != nil {
		return strings.TrimSpace(string(out)), err
	}
	return strings.TrimSpace(string(out)), nil
}

// generatedMerger is a PartGit that also merges when the only conflicts are
// in generated files (#128, docs/LJY-PRD/TDD.md §5.4). Part workers do not
// commit generated files and the integration worker makes them again, so a
// conflict there needs no merge worker. It is optional: a PartGit without it
// merges with Merge alone.
type generatedMerger interface {
	// MergeKeepingGenerated merges tip into head as Merge does. When the
	// merge conflicts only in files globs name, it keeps head's side of
	// those files and returns them too; errMergeConflict when a file outside
	// globs conflicts.
	MergeKeepingGenerated(ctx context.Context, dir, head, tip, message string, globs []string) (string, []string, error)
}

var _ generatedMerger = execPartGit{}

// MergeKeepingGenerated computes the merge with git merge-tree. When it
// conflicts in generated files alone, it reads the conflicted tree into an
// index of its own in the OS temporary folder, puts head's version of each
// conflicted file in it (or leaves the file out when head has none) and
// commits the tree of that index. No worktree, checkout or hook is involved,
// and the repository's own index stays as it is.
func (g execPartGit) MergeKeepingGenerated(ctx context.Context, dir, head, tip, message string, globs []string) (string, []string, error) {
	if !commitID.MatchString(head) || !commitID.MatchString(tip) {
		return "", nil, errors.New("merge: not commit ids")
	}
	out, err := runPartGit(ctx, dir, nil, "merge-tree", "--write-tree", "--no-messages", "--name-only", "-z", "--end-of-options", head, tip)
	var exit *exec.ExitError
	conflicted := errors.As(err, &exit) && exit.ExitCode() == 1
	if err != nil && !conflicted {
		return "", nil, errors.Errorf("merge %s into %s: %w", tip, head, err)
	}
	// -z ends the tree and each conflicted file with a NUL.
	fields := strings.Split(out, "\x00")
	tree := strings.TrimSpace(fields[0])
	if !commitID.MatchString(tree) {
		return "", nil, errors.Errorf("merge %s into %s: git gave no tree", tip, head)
	}
	if !conflicted {
		sha, err := commitMerge(ctx, dir, tree, head, tip, message)
		return sha, nil, err
	}
	var files []string
	for _, name := range fields[1:] {
		if name = strings.TrimSpace(name); name != "" && !slices.Contains(files, name) {
			files = append(files, name)
		}
	}
	if len(files) == 0 {
		return "", nil, errMergeConflict
	}
	for _, name := range files {
		if !ladoGeneratedPath(name, globs) {
			return "", nil, errMergeConflict
		}
	}
	tree, err = keepHeadSide(ctx, dir, tree, head, files)
	if err != nil {
		return "", nil, errors.Errorf("merge %s into %s keeping generated files: %w", tip, head, err)
	}
	sha, err := commitMerge(ctx, dir, tree, head, tip, message)
	if err != nil {
		return "", nil, err
	}
	slices.Sort(files)
	return sha, files, nil
}

// keepHeadSide returns tree with each of files as head has it, left out when
// head has none, written through a temporary index that it removes.
func keepHeadSide(ctx context.Context, dir, tree, head string, files []string) (string, error) {
	tmp, err := os.MkdirTemp("", "lado-merge-")
	if err != nil {
		return "", errors.Errorf("make a temporary index: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	index := []string{"GIT_INDEX_FILE=" + filepath.Join(tmp, "index")}
	if _, err := runPartGit(ctx, dir, index, "read-tree", "--end-of-options", tree); err != nil {
		return "", errors.Errorf("read the merged tree: %w", err)
	}
	for _, name := range files {
		entry, err := runPartGit(ctx, dir, nil, "ls-tree", "-z", "--full-tree", "--end-of-options", head, "--", name)
		if err != nil {
			return "", errors.Errorf("read %s at %s: %w", name, head, err)
		}
		// "<mode> <type> <object>\t<path>"; empty when head has no such file.
		meta, _, found := strings.Cut(strings.TrimSuffix(entry, "\x00"), "\t")
		if !found {
			if _, err := runPartGit(ctx, dir, index, "update-index", "--force-remove", "--", name); err != nil {
				return "", errors.Errorf("leave out %s: %w", name, err)
			}
			continue
		}
		parts := strings.Fields(meta)
		if len(parts) != 3 || parts[1] != "blob" || !commitID.MatchString(parts[2]) {
			return "", errors.Errorf("%s at %s is not a file", name, head)
		}
		if _, err := runPartGit(ctx, dir, index, "update-index", "--add", "--cacheinfo", parts[0]+","+parts[2]+","+name); err != nil {
			return "", errors.Errorf("keep %s as %s has it: %w", name, head, err)
		}
	}
	out, err := runPartGit(ctx, dir, index, "write-tree")
	if err != nil {
		return "", errors.Errorf("write the tree: %w", err)
	}
	if !commitID.MatchString(out) {
		return "", errors.New("git gave no tree")
	}
	return out, nil
}

// ladoGeneratedPath reports whether a glob names file, by the rule LADO's
// overlap globs follow (domain.LadoPathsOverlap): "dir/**" names what lies
// under dir, another glob what it matches, without case.
func ladoGeneratedPath(file string, globs []string) bool {
	lower := strings.ToLower(file)
	for _, glob := range globs {
		g := strings.ToLower(strings.TrimSpace(glob))
		if g == "" {
			continue
		}
		if base, ok := strings.CutSuffix(g, "/**"); ok && !strings.ContainsAny(base, "*?[") {
			if strings.HasPrefix(lower, base+"/") {
				return true
			}
			continue
		}
		if g == lower {
			return true
		}
		if ok, err := path.Match(g, lower); err == nil && ok {
			return true
		}
	}
	return false
}

// generatedGlobsIn returns the generated-file globs as they name files of the
// repository at relative inside the project's folder (#64): each glob as it
// is, and a glob under that folder also without it.
func generatedGlobsIn(globs []string, relative string) []string {
	relative = strings.Trim(relative, "/")
	out := slices.Clone(globs)
	if relative == "" {
		return out
	}
	for _, glob := range globs {
		if inner, ok := strings.CutPrefix(glob, relative+"/"); ok && inner != "" && !slices.Contains(out, inner) {
			out = append(out, inner)
		}
	}
	return out
}
