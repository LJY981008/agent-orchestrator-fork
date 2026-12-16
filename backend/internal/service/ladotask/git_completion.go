package ladotask

// LADO fork (#122): what the completion judge loop reads of a worker's
// folder when it starts a check, before anything can change or remove it:
// the commit each repository is at and the paths git lists as uncommitted or
// untracked, by the rule ladoverify's WorktreeCheck uses (git status
// --porcelain with every untracked file, so .husky/_ shows as it does there).

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoverify"
)

// CompletionGit reads a worker's folder for a completion check.
type CompletionGit interface {
	// Head returns the commit HEAD names in the repository at dir.
	Head(ctx context.Context, dir string) (string, error)
	// DirtyPaths lists the uncommitted and untracked paths of the work tree
	// at dir, relative to its root.
	DirtyPaths(ctx context.Context, dir string) ([]string, error)
}

// execCompletionGit reads with the system git, as ladoverify does.
type execCompletionGit struct{ git ladoverify.ExecGit }

func (g execCompletionGit) Head(ctx context.Context, dir string) (string, error) {
	return g.git.RevParse(ctx, dir, "HEAD")
}

func (g execCompletionGit) DirtyPaths(ctx context.Context, dir string) ([]string, error) {
	return g.git.DirtyPaths(ctx, dir)
}
