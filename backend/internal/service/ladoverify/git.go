// Package ladoverify verifies the head of a LADO execution's pull request
// before the developer approves its integration (docs/LJY-PRD/TDD.md §8):
// each item of the verification record is computed from git, the tracker
// and LADO's own records.
//
// This file holds the git reads the items share. Every call runs the system
// git in one repository with every prompt off and a time limit, and its
// output is split at NUL or ASCII separator characters, so the line breaks
// of a commit message stay in the message.
package ladoverify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	aoprocess "github.com/aoagents/agent-orchestrator/backend/internal/process"
)

const (
	// gitTimeout bounds one git read.
	gitTimeout = 10 * time.Second
	// fetchTimeout bounds one fetch of a branch.
	fetchTimeout = 30 * time.Second
	// maxGitErrorBytes caps the line of git's stderr an error carries.
	maxGitErrorBytes = 512
)

// ErrRefNotFound is the error of a ref that names no commit in the
// repository.
var ErrRefNotFound = errors.New("the ref names no commit")

// Commit is one commit and its full message. Parents are its parents, first
// parent first; only CommitsExcluding reads them (LADO #136).
type Commit struct {
	SHA, Message string
	Parents      []string
}

// ReflogEntry is one entry of a ref's reflog: the commit the ref named after
// the update, the entry's selector with its time (as "main@{1793090100}"),
// the update's subject (as "commit: Fix the login"; empty for an update
// without a message) and the time.
type ReflogEntry struct {
	Commit, Selector, Subject string
	At                        time.Time
}

// Git reads a repository for verification. Commits and ChangedPaths take
// commit ids; the other reads take refs or commit ids.
type Git interface {
	// MergeBase returns the best common ancestor of a and b.
	MergeBase(ctx context.Context, dir, a, b string) (string, error)
	// Commits returns the commits to has that from does not, merges left
	// out, oldest first, each with its full message.
	Commits(ctx context.Context, dir, from, to string) ([]Commit, error)
	// CommitsExcluding returns the commits to has that neither from nor
	// exclude has, merges included, oldest first, each with its parents and
	// full message (LADO #136). The three are commit ids.
	CommitsExcluding(ctx context.Context, dir, from, to, exclude string) ([]Commit, error)
	// RemoteURL returns the URL git fetches remote from (LADO #136).
	RemoteURL(ctx context.Context, dir, remote string) (string, error)
	// ChangedPaths returns the paths that differ between from and to,
	// relative to the repository root, each once: both sides of a rename
	// or a copy.
	ChangedPaths(ctx context.Context, dir, from, to string) ([]string, error)
	// AddedPaths returns the paths to has that from does not, relative to
	// the repository root: renames count as an addition of the new path
	// (LADO #128).
	AddedPaths(ctx context.Context, dir, from, to string) ([]string, error)
	// ListFiles returns the files of the commit rev under the folder
	// prefix, relative to the repository root (LADO #128).
	ListFiles(ctx context.Context, dir, rev, prefix string) ([]string, error)
	// Reflog returns the reflog of ref, newest first; it is empty when git
	// keeps none for the ref.
	Reflog(ctx context.Context, dir, ref string) ([]ReflogEntry, error)
	// IsAncestor reports whether ancestor is descendant or one of its
	// ancestors.
	IsAncestor(ctx context.Context, dir, ancestor, descendant string) (bool, error)
	// RevParse returns the commit ref names, or ErrRefNotFound when it
	// names none.
	RevParse(ctx context.Context, dir, ref string) (string, error)
	// HasCommit reports whether the repository holds the commit sha.
	HasCommit(ctx context.Context, dir, sha string) (bool, error)
	// Status returns git status --porcelain of the work tree at dir: one
	// line per change, untracked files included, and nothing when it has
	// none.
	Status(ctx context.Context, dir string) (string, error)
	// Fetch updates refs/remotes/<remote>/<branch> from the remote's branch.
	Fetch(ctx context.Context, dir, remote, branch string) error
	// FetchPullHead brings the objects of a pull request's head from the
	// remote, by the ref the host keeps for it (PullHeadRef), without
	// writing any ref.
	FetchPullHead(ctx context.Context, dir, remote, ref string) error
}

// ExecGit runs the system git.
type ExecGit struct{}

var (
	_ Git         = ExecGit{}
	_ dirtyPather = ExecGit{}
)

// commitID matches a full SHA-1 or SHA-256 commit id.
var commitID = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// MergeBase runs git merge-base.
func (ExecGit) MergeBase(ctx context.Context, dir, a, b string) (string, error) {
	if a == "" || b == "" {
		return "", errors.Errorf("find the merge base of %q and %q: a revision is empty", a, b)
	}
	out, err := runGit(ctx, dir, gitTimeout, "merge-base", "--end-of-options", a, b)
	var gitErr *gitError
	switch {
	case errors.As(err, &gitErr) && gitErr.code == 1 && gitErr.line == "":
		return "", errors.Errorf("%s and %s share no commit in %s", a, b, dir)
	case err != nil:
		return "", errors.Errorf("find the merge base of %s and %s in %s: %w", a, b, dir, err)
	}
	return oneCommit(out, "merge-base")
}

// Commits runs git rev-list --no-merges --reverse with each full message.
func (ExecGit) Commits(ctx context.Context, dir, from, to string) ([]Commit, error) {
	if !commitID.MatchString(from) || !commitID.MatchString(to) {
		return nil, errors.Errorf("list the commits from %q to %q: not commit ids", from, to)
	}
	out, err := runGit(ctx, dir, gitTimeout, "rev-list", "--no-merges", "--reverse", "--format=%H%x00%B%x00", "--end-of-options", from+".."+to, "--")
	if err != nil {
		return nil, errors.Errorf("list the commits from %s to %s in %s: %w", from, to, dir, err)
	}
	commits, err := parseCommits(string(out))
	if err != nil {
		return nil, errors.Errorf("list the commits from %s to %s in %s: %w", from, to, dir, err)
	}
	return commits, nil
}

// parseCommits reads the records of rev-list --format=%H%x00%B%x00: each a
// "commit <sha>" header line, the sha, NUL, the full message and NUL. A
// commit message cannot hold NUL, while it may hold any other control
// character a worker writes into it (review of #31).
func parseCommits(out string) ([]Commit, error) {
	var commits []Commit
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i += 2 {
		head := strings.TrimLeft(fields[i], "\n")
		if head == "" && i == len(fields)-1 {
			break
		}
		sha := head[strings.LastIndexByte(head, '\n')+1:]
		if i+1 >= len(fields) || !commitID.MatchString(sha) {
			return nil, errors.New("git rev-list printed an unexpected record")
		}
		commits = append(commits, Commit{SHA: sha, Message: strings.TrimRight(fields[i+1], "\n")})
	}
	return commits, nil
}

// CommitsExcluding runs git rev-list --reverse with each commit's parents
// and full message on from..to ^exclude, merges included (LADO #136).
// ^exclude is --not exclude for one commit, which --end-of-options would
// read as a revision.
func (ExecGit) CommitsExcluding(ctx context.Context, dir, from, to, exclude string) ([]Commit, error) {
	if !commitID.MatchString(from) || !commitID.MatchString(to) || !commitID.MatchString(exclude) {
		return nil, errors.Errorf("list the commits from %q to %q without %q: not commit ids", from, to, exclude)
	}
	out, err := runGit(ctx, dir, gitTimeout, "rev-list", "--reverse", "--format=%H%x00%P%x00%B%x00",
		"--end-of-options", from+".."+to, "^"+exclude, "--")
	if err != nil {
		return nil, errors.Errorf("list the commits from %s to %s without %s in %s: %w", from, to, exclude, dir, err)
	}
	commits, err := parseCommitsWithParents(string(out))
	if err != nil {
		return nil, errors.Errorf("list the commits from %s to %s without %s in %s: %w", from, to, exclude, dir, err)
	}
	return commits, nil
}

// parseCommitsWithParents reads the records of rev-list
// --format=%H%x00%P%x00%B%x00: each a "commit <sha>" header line, the sha,
// NUL, the parents separated by spaces, NUL, the full message and NUL.
func parseCommitsWithParents(out string) ([]Commit, error) {
	var commits []Commit
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i += 3 {
		head := strings.TrimLeft(fields[i], "\n")
		if head == "" && i == len(fields)-1 {
			break
		}
		sha := head[strings.LastIndexByte(head, '\n')+1:]
		if i+2 >= len(fields) || !commitID.MatchString(sha) {
			return nil, errors.New("git rev-list printed an unexpected record")
		}
		parents := strings.Fields(fields[i+1])
		for _, parent := range parents {
			if !commitID.MatchString(parent) {
				return nil, errors.New("git rev-list printed an unexpected parent")
			}
		}
		commits = append(commits, Commit{SHA: sha, Parents: parents, Message: strings.TrimRight(fields[i+2], "\n")})
	}
	return commits, nil
}

// RemoteURL runs git remote get-url, which prints the URL git fetches the
// remote from, insteadOf rewrites applied (LADO #136).
func (ExecGit) RemoteURL(ctx context.Context, dir, remote string) (string, error) {
	if !refName(remote) {
		return "", errors.Errorf("read the URL of remote %q: not a remote name", remote)
	}
	out, err := runGit(ctx, dir, gitTimeout, "remote", "get-url", remote)
	if err != nil {
		return "", errors.Errorf("read the URL of remote %s in %s: %w", remote, dir, err)
	}
	url := strings.TrimSpace(string(out))
	if url == "" || strings.ContainsAny(url, "\n\r") {
		return "", errors.Errorf("read the URL of remote %s in %s: git printed no URL", remote, dir)
	}
	return url, nil
}

// ChangedPaths runs git diff-tree -r --name-status -M -z, which prints what
// git diff does with those options without the settings of the developer's
// git diff (colour, external tools).
func (ExecGit) ChangedPaths(ctx context.Context, dir, from, to string) ([]string, error) {
	if !commitID.MatchString(from) || !commitID.MatchString(to) {
		return nil, errors.Errorf("list the paths changed from %q to %q: not commit ids", from, to)
	}
	out, err := runGit(ctx, dir, gitTimeout, "diff-tree", "-r", "--no-commit-id", "--name-status", "-M", "-z", "--end-of-options", from, to, "--")
	if err != nil {
		return nil, errors.Errorf("list the paths changed from %s to %s in %s: %w", from, to, dir, err)
	}
	paths, err := parseNameStatus(string(out))
	if err != nil {
		return nil, errors.Errorf("list the paths changed from %s to %s in %s: %w", from, to, dir, err)
	}
	return paths, nil
}

// AddedPaths runs git diff-tree -r --name-only --diff-filter=A --no-renames
// -z, so a renamed file's new path counts as added (LADO #128).
func (ExecGit) AddedPaths(ctx context.Context, dir, from, to string) ([]string, error) {
	if !commitID.MatchString(from) || !commitID.MatchString(to) {
		return nil, errors.Errorf("list the paths added from %q to %q: not commit ids", from, to)
	}
	out, err := runGit(ctx, dir, gitTimeout, "diff-tree", "-r", "--no-commit-id", "--name-only", "--no-renames",
		"--diff-filter=A", "-z", "--end-of-options", from, to, "--")
	if err != nil {
		return nil, errors.Errorf("list the paths added from %s to %s in %s: %w", from, to, dir, err)
	}
	return splitPaths(out), nil
}

// ListFiles runs git ls-tree -r --full-tree --name-only -z on the commit,
// limited to the folder prefix (LADO #128).
func (ExecGit) ListFiles(ctx context.Context, dir, rev, prefix string) ([]string, error) {
	if !commitID.MatchString(rev) || prefix == "" {
		return nil, errors.Errorf("list the files of %q under %q: not a commit id and a folder", rev, prefix)
	}
	out, err := runGit(ctx, dir, gitTimeout, "ls-tree", "-r", "--full-tree", "--name-only", "-z",
		"--end-of-options", rev, "--", strings.TrimSuffix(prefix, "/"))
	if err != nil {
		return nil, errors.Errorf("list the files of %s under %s in %s: %w", rev, prefix, dir, err)
	}
	return splitPaths(out), nil
}

// splitPaths splits NUL-terminated paths, leaving out empty ones.
func splitPaths(out []byte) []string {
	var paths []string
	for _, path := range strings.Split(string(out), "\x00") {
		if path != "" {
			paths = append(paths, path)
		}
	}
	return paths
}

// parseNameStatus reads --name-status -z output: a status, then its path,
// or the two paths of a rename or a copy (R or C with a score). Each path
// is listed once, in the order git gives.
func parseNameStatus(out string) ([]string, error) {
	if out == "" {
		return nil, nil
	}
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	var paths []string
	seen := map[string]bool{}
	for i := 0; i < len(fields); i++ {
		status, n := fields[i], 1
		if strings.HasPrefix(status, "R") || strings.HasPrefix(status, "C") {
			n = 2
		}
		if status == "" || i+n >= len(fields) {
			return nil, errors.New("git diff-tree printed an unexpected status")
		}
		for _, path := range fields[i+1 : i+1+n] {
			if !seen[path] {
				seen[path] = true
				paths = append(paths, path)
			}
		}
		i += n
	}
	return paths, nil
}

// Reflog runs git reflog show with --date=unix, which puts each entry's
// time in its selector.
func (ExecGit) Reflog(ctx context.Context, dir, ref string) ([]ReflogEntry, error) {
	if ref == "" {
		return nil, errors.New("read a reflog: the ref is empty")
	}
	out, err := runGit(ctx, dir, gitTimeout, "reflog", "show", "--no-show-signature", "--date=unix",
		"--format=%H%x00%gd%x00%gs%x00", "--end-of-options", ref, "--")
	if err != nil {
		return nil, errors.Errorf("read the reflog of %s in %s: %w", ref, dir, err)
	}
	// NUL ends each field: a reflog subject, taken from a commit message,
	// may hold any other control character (review of #31).
	var entries []ReflogEntry
	fields := strings.Split(string(out), "\x00")
	for i := 0; i < len(fields); i += 3 {
		commit := strings.TrimLeft(fields[i], "\n")
		if commit == "" && i == len(fields)-1 {
			break
		}
		if i+2 >= len(fields) || !commitID.MatchString(commit) {
			return nil, errors.Errorf("read the reflog of %s in %s: git printed an unexpected entry", ref, dir)
		}
		at, err := reflogTime(fields[i+1])
		if err != nil {
			return nil, errors.Errorf("read the reflog of %s in %s: %w", ref, dir, err)
		}
		entries = append(entries, ReflogEntry{Commit: commit, Selector: fields[i+1], Subject: fields[i+2], At: at})
	}
	return entries, nil
}

// reflogTime reads the time of a reflog selector printed with --date=unix,
// as "main@{1793090100}".
func reflogTime(selector string) (time.Time, error) {
	open := strings.LastIndex(selector, "@{")
	if open < 0 || !strings.HasSuffix(selector, "}") {
		return time.Time{}, errors.Errorf("the reflog selector %q has no time", selector)
	}
	seconds, err := strconv.ParseInt(selector[open+2:len(selector)-1], 10, 64)
	if err != nil {
		return time.Time{}, errors.Errorf("the reflog selector %q has no time", selector)
	}
	return time.Unix(seconds, 0).UTC(), nil
}

// IsAncestor runs git merge-base --is-ancestor.
func (ExecGit) IsAncestor(ctx context.Context, dir, ancestor, descendant string) (bool, error) {
	if ancestor == "" || descendant == "" {
		return false, errors.Errorf("tell whether %q is an ancestor of %q: a revision is empty", ancestor, descendant)
	}
	_, err := runGit(ctx, dir, gitTimeout, "merge-base", "--is-ancestor", "--end-of-options", ancestor, descendant)
	var gitErr *gitError
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &gitErr) && gitErr.code == 1:
		return false, nil
	default:
		return false, errors.Errorf("tell whether %s is an ancestor of %s in %s: %w", ancestor, descendant, dir, err)
	}
}

// RevParse runs git rev-parse --verify --quiet on the commit of ref.
func (ExecGit) RevParse(ctx context.Context, dir, ref string) (string, error) {
	if ref == "" {
		return "", errors.New("read a ref: the ref is empty")
	}
	out, err := runGit(ctx, dir, gitTimeout, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	var gitErr *gitError
	switch {
	case errors.As(err, &gitErr) && gitErr.code == 1:
		// --quiet turns a ref that names no commit into a silent exit 1.
		return "", errors.Errorf("%s in %s: %w", ref, dir, ErrRefNotFound)
	case err != nil:
		return "", errors.Errorf("read %s in %s: %w", ref, dir, err)
	}
	return oneCommit(out, "rev-parse")
}

// HasCommit runs git rev-parse --verify --quiet on sha^{commit}.
func (g ExecGit) HasCommit(ctx context.Context, dir, sha string) (bool, error) {
	if !commitID.MatchString(sha) {
		return false, errors.Errorf("look for commit %q: not a commit id", sha)
	}
	_, err := g.RevParse(ctx, dir, sha)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, ErrRefNotFound):
		return false, nil
	default:
		return false, err
	}
}

// Status runs git status --porcelain, which lists the untracked files
// whatever status.showUntrackedFiles says, each file of an untracked folder
// on its own line. Each line ends with the sha256 of the file's content, so
// an edit of a file changed already, or a new file in a folder untracked
// already, changes the status too (V2 of #15, review of #31). A clean work
// tree has an empty status.
func (ExecGit) Status(ctx context.Context, dir string) (string, error) {
	out, err := runGit(ctx, dir, gitTimeout, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return "", errors.Errorf("read the status of %s: %w", dir, err)
	}
	var status strings.Builder
	entries := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		if len(entry) < 4 {
			continue
		}
		status.WriteString(entry)
		// A rename or a copy names its source in the next entry.
		if entry[0] == 'R' || entry[0] == 'C' {
			i++
			if i < len(entries) {
				status.WriteString(" <- " + entries[i])
			}
		}
		status.WriteString(" " + contentDigest(filepath.Join(dir, filepath.FromSlash(entry[3:]))) + "\n")
	}
	return status.String(), nil
}

// DirtyPaths lists the paths git status --porcelain lists for the work tree
// at dir, relative to its root and in git's order, untracked files of an
// untracked folder each on its own: a rename or a copy by its new name. The
// names are as git keeps them, spaces and arrows included, for -z quotes
// nothing (LADO #22).
func (ExecGit) DirtyPaths(ctx context.Context, dir string) ([]string, error) {
	out, err := runGit(ctx, dir, gitTimeout, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, errors.Errorf("read the status of %s: %w", dir, err)
	}
	var paths []string
	entries := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		if len(entry) < 4 {
			continue
		}
		paths = append(paths, entry[3:])
		// A rename or a copy names its source in the next entry.
		if entry[0] == 'R' || entry[0] == 'C' {
			i++
		}
	}
	return paths, nil
}

// contentDigest names what is at file: the sha256 of a regular file's
// bytes, a symbolic link's target, or that it is a folder (as a nested
// repository) or gone.
func contentDigest(file string) string {
	info, err := os.Lstat(file)
	switch {
	case err != nil:
		return "gone"
	case info.Mode()&fs.ModeSymlink != 0:
		target, err := os.Readlink(file)
		if err != nil {
			return "link"
		}
		return "link:" + target
	case info.IsDir():
		return "folder"
	case !info.Mode().IsRegular():
		return "special"
	}
	f, err := os.Open(file)
	if err != nil {
		return "unreadable"
	}
	defer func() { _ = f.Close() }()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return "unreadable"
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// Fetch runs git fetch of the one branch into its remote-tracking ref, with
// tags and submodules left out.
func (ExecGit) Fetch(ctx context.Context, dir, remote, branch string) error {
	if !refName(remote) || !refName(branch) {
		return errors.Errorf("fetch %q from %q: not a branch and remote git can fetch", branch, remote)
	}
	refspec := "+refs/heads/" + branch + ":refs/remotes/" + remote + "/" + branch
	if _, err := runGit(ctx, dir, fetchTimeout, "fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--end-of-options", remote, refspec); err != nil {
		return errors.Errorf("fetch %s from %s in %s: %w", branch, remote, dir, err)
	}
	return nil
}

// pullHeadRef matches the refs GitHub (refs/pull/<n>/head) and GitLab
// (refs/merge-requests/<iid>/head) keep for a pull request's head.
var pullHeadRef = regexp.MustCompile(`^refs/(pull|merge-requests)/[1-9]\d*/head$`)

// PullHeadRef is the ref the host of provider keeps for the head of pull
// request number: refs/pull/<n>/head on GitHub and refs/merge-requests/<iid>/head
// on GitLab. Another provider, or no number, has none.
func PullHeadRef(provider domain.TrackerProvider, number int) string {
	if number <= 0 {
		return ""
	}
	switch provider {
	case domain.TrackerProviderGitHub:
		return "refs/pull/" + strconv.Itoa(number) + "/head"
	case domain.TrackerProviderGitLab:
		return "refs/merge-requests/" + strconv.Itoa(number) + "/head"
	}
	return ""
}

// FetchPullHead runs git fetch of the pull request's head ref without a
// destination and without writing FETCH_HEAD, so no ref of the developer's
// repository changes: the head's commits arrive as objects the integration
// reads. Tags and submodules are left out.
func (ExecGit) FetchPullHead(ctx context.Context, dir, remote, ref string) error {
	if !refName(remote) || !pullHeadRef.MatchString(ref) {
		return errors.Errorf("fetch %q from %q: not a pull request head and remote git can fetch", ref, remote)
	}
	if _, err := runGit(ctx, dir, fetchTimeout, "fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head",
		"--end-of-options", remote, ref); err != nil {
		return errors.Errorf("fetch %s from %s in %s: %w", ref, remote, dir, err)
	}
	return nil
}

// refName reports whether name can stand in a refspec as a branch or a
// remote: none of the characters a refspec or a revision reads specially.
// git refuses the other names a ref cannot have.
func refName(name string) bool {
	if name == "" || strings.HasPrefix(name, "-") || strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") ||
		strings.Contains(name, "..") || strings.Contains(name, "//") || strings.Contains(name, "@{") {
		return false
	}
	for _, r := range name {
		if r <= ' ' || r == 0x7f || strings.ContainsRune(`:~^?*[\`, r) {
			return false
		}
	}
	return true
}

// oneCommit reads the commit id a command printed on its own line.
func oneCommit(out []byte, command string) (string, error) {
	sha := strings.TrimSpace(string(out))
	if !commitID.MatchString(sha) {
		return "", errors.Errorf("git %s printed no commit id", command)
	}
	return sha, nil
}

// gitError is a git command that exited with a failure: its exit code and
// the line of its stderr that says why.
type gitError struct {
	command string
	code    int
	line    string
}

func (e *gitError) Error() string {
	if e.line == "" {
		return fmt.Sprintf("git %s exited with %d", e.command, e.code)
	}
	return fmt.Sprintf("git %s: %s", e.command, e.line)
}

// runGit runs git in dir with every prompt off and returns what it printed.
// A command that exits with a failure returns a *gitError.
func runGit(ctx context.Context, dir string, timeout time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := aoprocess.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	aoprocess.ConfigureTreeCancellation(cmd)
	cmd.WaitDelay = time.Second
	// GIT_OPTIONAL_LOCKS=0 keeps status from refreshing the index of a work
	// tree an agent may be using.
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=Never", "GIT_OPTIONAL_LOCKS=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err == nil {
		return out, nil
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, errors.Errorf("git %s gave no answer within %s", args[0], timeout)
	}
	if ctx.Err() != nil {
		return nil, errors.Errorf("git %s: %w", args[0], ctx.Err())
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return nil, &gitError{command: args[0], code: exitErr.ExitCode(), line: failureLine(stderr.String())}
	}
	return nil, errors.Errorf("run git %s: %w", args[0], err)
}

// credentialInURL matches the user information of a URL, where a remote can
// carry a token.
var credentialInURL = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^/\s@]+@`)

// failureLine is the line of git's stderr that says why it failed: the
// first fatal or error line, else the first line with text. URL credentials
// are cut, and the line is capped.
func failureLine(stderr string) string {
	line := ""
	for candidate := range strings.SplitSeq(stderr, "\n") {
		candidate = strings.TrimSpace(candidate)
		if strings.HasPrefix(candidate, "fatal:") || strings.HasPrefix(candidate, "error:") {
			line = candidate
			break
		}
		if line == "" {
			line = candidate
		}
	}
	return redact(line)
}

// redact cuts URL credentials from text git printed and caps it.
func redact(text string) string {
	text = credentialInURL.ReplaceAllString(text, "$1")
	if len(text) > maxGitErrorBytes {
		cut := maxGitErrorBytes
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		text = text[:cut]
	}
	return text
}
