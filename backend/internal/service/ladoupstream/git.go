package ladoupstream

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	aoprocess "github.com/aoagents/agent-orchestrator/backend/internal/process"
)

const (
	// gitTimeout bounds a git command that reads the repository.
	gitTimeout = time.Minute
	// fetchTimeout bounds one fetch, which an upstream a few thousand commits
	// ahead can make long.
	fetchTimeout = 10 * time.Minute
	// maxGitErrorBytes caps the git text an error keeps.
	maxGitErrorBytes = 500
)

// Git is what a check reads of the project's repository.
type Git interface {
	// RemoteURL returns the URL of remote, as git remote get-url prints it.
	RemoteURL(ctx context.Context, dir, remote string) (string, error)
	// RemoteHead returns the branch refs/remotes/<remote>/HEAD points at,
	// such as "main", or "" when the ref is not there.
	RemoteHead(ctx context.Context, dir, remote string) (string, error)
	// Fetch updates refs/remotes/<remote>/<branch> from the remote's branch,
	// forced, so a ref someone moved by hand goes back to the remote's.
	Fetch(ctx context.Context, dir, remote, branch string) error
	// RevParse returns the commit ref names.
	RevParse(ctx context.Context, dir, ref string) (string, error)
	// MergeBase returns the best common ancestor of two commits.
	MergeBase(ctx context.Context, dir, a, b string) (string, error)
	// CountCommits returns how many commits from..to holds.
	CountCommits(ctx context.Context, dir, from, to string) (int, error)
	// ChangedFiles lists the paths from and to differ in, renames as a
	// deletion and an addition.
	ChangedFiles(ctx context.Context, dir, from, to string) ([]string, error)
}

// ExecGit runs the system git.
type ExecGit struct{}

var _ Git = ExecGit{}

// commitID matches a full SHA-1 or SHA-256 commit id.
var commitID = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// RemoteURL runs git remote get-url.
func (ExecGit) RemoteURL(ctx context.Context, dir, remote string) (string, error) {
	if !domain.LadoUpstreamRefName(remote) {
		return "", errors.Errorf("%q is not a git remote name", remote)
	}
	out, err := runGit(ctx, dir, gitTimeout, "remote", "get-url", "--", remote)
	if err != nil {
		return "", errors.Errorf("read the URL of remote %s: %w", remote, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// RemoteHead reads the symbolic ref refs/remotes/<remote>/HEAD.
func (ExecGit) RemoteHead(ctx context.Context, dir, remote string) (string, error) {
	if !domain.LadoUpstreamRefName(remote) {
		return "", errors.Errorf("%q is not a git remote name", remote)
	}
	prefix := "refs/remotes/" + remote + "/"
	out, err := runGit(ctx, dir, gitTimeout, "symbolic-ref", "--quiet", prefix+"HEAD")
	var gitErr *gitError
	if errors.As(err, &gitErr) && gitErr.code == 1 {
		return "", nil
	}
	if err != nil {
		return "", errors.Errorf("read %sHEAD: %w", prefix, err)
	}
	branch, ok := strings.CutPrefix(strings.TrimSpace(string(out)), prefix)
	if !ok || !domain.LadoUpstreamRefName(branch) {
		return "", nil
	}
	return branch, nil
}

// Fetch runs git fetch of the one branch into its remote-tracking ref, with
// tags and submodules left out.
func (ExecGit) Fetch(ctx context.Context, dir, remote, branch string) error {
	if !domain.LadoUpstreamRefName(remote) || !domain.LadoUpstreamRefName(branch) {
		return errors.Errorf("fetch %q from %q: not a branch and remote git can fetch", branch, remote)
	}
	refspec := "+refs/heads/" + branch + ":" + domain.LadoUpstreamRef(remote, branch)
	if _, err := runGit(ctx, dir, fetchTimeout, "fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--end-of-options", remote, refspec); err != nil {
		return errors.Errorf("fetch %s from %s: %w", branch, remote, err)
	}
	return nil
}

// RevParse runs git rev-parse --verify of ref as a commit.
func (ExecGit) RevParse(ctx context.Context, dir, ref string) (string, error) {
	out, err := runGit(ctx, dir, gitTimeout, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return "", errors.Errorf("%s names no commit: %w", ref, err)
	}
	return oneCommit(out, "rev-parse")
}

// MergeBase runs git merge-base.
func (ExecGit) MergeBase(ctx context.Context, dir, a, b string) (string, error) {
	if !commitID.MatchString(a) || !commitID.MatchString(b) {
		return "", errors.Errorf("find the merge base of %q and %q: not commit ids", a, b)
	}
	out, err := runGit(ctx, dir, gitTimeout, "merge-base", "--end-of-options", a, b)
	var gitErr *gitError
	switch {
	case errors.As(err, &gitErr) && gitErr.code == 1 && gitErr.line == "":
		return "", errors.Errorf("%s and %s share no commit", a, b)
	case err != nil:
		return "", errors.Errorf("find the merge base of %s and %s: %w", a, b, err)
	}
	return oneCommit(out, "merge-base")
}

// CountCommits runs git rev-list --count from..to.
func (ExecGit) CountCommits(ctx context.Context, dir, from, to string) (int, error) {
	if !commitID.MatchString(from) || !commitID.MatchString(to) {
		return 0, errors.Errorf("count the commits %q..%q: not commit ids", from, to)
	}
	out, err := runGit(ctx, dir, gitTimeout, "rev-list", "--count", "--end-of-options", from+".."+to)
	if err != nil {
		return 0, errors.Errorf("count the commits %s..%s: %w", from, to, err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, errors.Errorf("count the commits %s..%s: git printed %q", from, to, strings.TrimSpace(string(out)))
	}
	return n, nil
}

// ChangedFiles runs git diff --name-only --no-renames, NUL-separated so that
// no path is quoted.
func (ExecGit) ChangedFiles(ctx context.Context, dir, from, to string) ([]string, error) {
	if !commitID.MatchString(from) || !commitID.MatchString(to) {
		return nil, errors.Errorf("list the files %q..%q changed: not commit ids", from, to)
	}
	out, err := runGit(ctx, dir, gitTimeout, "diff", "--name-only", "--no-renames", "-z", "--end-of-options", from, to)
	if err != nil {
		return nil, errors.Errorf("list the files %s..%s changed: %w", from, to, err)
	}
	var files []string
	for path := range strings.SplitSeq(string(out), "\x00") {
		if path != "" {
			files = append(files, path)
		}
	}
	sort.Strings(files)
	return files, nil
}

func oneCommit(out []byte, command string) (string, error) {
	sha := strings.TrimSpace(string(out))
	if !commitID.MatchString(sha) {
		return "", errors.Errorf("git %s printed %q, not a commit id", command, sha)
	}
	return sha, nil
}

// gitError is a git command that exited with a failure.
type gitError struct {
	command string
	code    int
	line    string
}

func (e *gitError) Error() string {
	if e.line == "" {
		return "git " + e.command + " exited with " + strconv.Itoa(e.code)
	}
	return "git " + e.command + ": " + e.line
}

// runGit runs git in dir with every prompt off and returns what it printed.
// A command that exits with a failure returns a *gitError.
func runGit(ctx context.Context, dir string, timeout time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := aoprocess.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	aoprocess.ConfigureTreeCancellation(cmd)
	cmd.WaitDelay = time.Second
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

// failureLine is the line of git's stderr that says why it failed: the
// first fatal or error line, else the first line with text, without URL
// credentials and capped.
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

// redact cuts URL credentials from text and caps it.
func redact(text string) string {
	text = domain.LadoUpstreamRemoteURL(text)
	if len(text) > maxGitErrorBytes {
		cut := maxGitErrorBytes
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		text = text[:cut]
	}
	return text
}
