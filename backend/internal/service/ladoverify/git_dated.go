package ladoverify

// LADO fork (#126, docs/LJY-PRD/TDD.md §5.11): the git reads the review
// metrics need after a merge, the first-parent commits of a base with their
// committer times. They are not part of Git, so that the Git fakes of the
// tests need not have them (as dirtyPather): CommitsAfterMerge fails without
// them.

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// datedCommitter reads commits with their committer times (ExecGit).
type datedCommitter interface {
	// DatedCommits returns the first-parent commits from from (excluded) to
	// to, oldest first. from and to are commit ids.
	DatedCommits(ctx context.Context, dir, from, to string) ([]domain.LadoDatedCommit, error)
	// CommitTime returns the committer time of the commit sha.
	CommitTime(ctx context.Context, dir, sha string) (time.Time, error)
}

var _ datedCommitter = ExecGit{}

// DatedCommits runs git log --first-parent from..to. Only the first parents
// are read: a merge commit stands for the commits it took in, as for an
// upstream sync whose commits reach the base by a second parent. Each record
// ends with NUL and its fields are split by 0x1f, so the message keeps its
// line breaks and no header line comes before it.
func (ExecGit) DatedCommits(ctx context.Context, dir, from, to string) ([]domain.LadoDatedCommit, error) {
	if !commitID.MatchString(from) || !commitID.MatchString(to) {
		return nil, errors.Errorf("read the commits from %q to %q: not commit ids", from, to)
	}
	out, err := runGit(ctx, dir, gitTimeout, "log", "--no-show-signature", "--first-parent", "--reverse", "-z",
		"--format=%H%x1f%ct%x1f%B", "--end-of-options", from+".."+to, "--")
	if err != nil {
		return nil, errors.Errorf("read the commits from %s to %s in %s: %w", from, to, dir, err)
	}
	return parseDatedCommits(out)
}

// CommitTime runs git show -s --format=%ct on sha.
func (ExecGit) CommitTime(ctx context.Context, dir, sha string) (time.Time, error) {
	if !commitID.MatchString(sha) {
		return time.Time{}, errors.Errorf("read the time of commit %q: not a commit id", sha)
	}
	out, err := runGit(ctx, dir, gitTimeout, "show", "--no-show-signature", "-s", "--format=%ct", "--end-of-options", sha, "--")
	if err != nil {
		return time.Time{}, errors.Errorf("read the time of commit %s in %s: %w", sha, dir, err)
	}
	return parseCommitTime(strings.TrimSpace(string(out)))
}

// parseDatedCommits reads git log -z --format=%H%x1f%ct%x1f%B: records that
// end with NUL, each the commit id, the committer time in Unix seconds and
// the message, split by 0x1f. The message loses its trailing line breaks.
func parseDatedCommits(out []byte) ([]domain.LadoDatedCommit, error) {
	var commits []domain.LadoDatedCommit
	for record := range bytes.SplitSeq(out, []byte{0}) {
		record = bytes.TrimLeft(record, "\n")
		if len(record) == 0 {
			continue
		}
		fields := strings.SplitN(string(record), "\x1f", 3)
		if len(fields) != 3 || !commitID.MatchString(fields[0]) {
			return nil, errors.Errorf("git log printed a commit LADO cannot read: %q", datedFirstLine(string(record)))
		}
		at, err := parseCommitTime(fields[1])
		if err != nil {
			return nil, err
		}
		commits = append(commits, domain.LadoDatedCommit{SHA: fields[0], Time: at, Message: strings.TrimRight(fields[2], "\n")})
	}
	return commits, nil
}

// parseCommitTime reads a committer time in Unix seconds.
func parseCommitTime(text string) (time.Time, error) {
	seconds, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return time.Time{}, errors.Errorf("git printed no commit time: %q", text)
	}
	return time.Unix(seconds, 0).UTC(), nil
}

// datedFirstLine is the first line of text.
func datedFirstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return line
}
