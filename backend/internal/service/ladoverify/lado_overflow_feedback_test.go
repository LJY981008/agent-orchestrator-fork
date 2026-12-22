package ladoverify

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/attachmentstore"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// Pull request feedback too long to send inline is written into the worker's
// worktree. In a repository that does not ignore .ao, that file must not keep
// the verification waiting as worktree_dirty.
func TestOverflowedFeedbackKeepsTheWorktreeClean(t *testing.T) {
	ctx := context.Background()
	r := newTestRepo(t, t0)
	wt := r.worktree(t0, "lado/feedback")
	head := r.git(t0, wt, "rev-parse", "HEAD")

	items := []string{"New review comment on PR #1\n" + strings.Repeat("a", attachmentstore.AgentTextLimit)}
	store := attachmentstore.New(t.TempDir())
	if _, err := store.FitAgentText(ctx, "s1", wt, items[0], items, attachmentstore.AgentTextLimit); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(wt, filepath.FromSlash(attachmentstore.WorkspaceDir))
	if _, err := os.Stat(filepath.Join(dir, attachmentstore.OverflowName(items[0]))); err != nil {
		t.Fatalf("the feedback file is missing: %v", err)
	}
	if state := WorktreeCheck(ctx, ExecGit{}, wt, head, nil); state.Code != "" {
		t.Fatalf("worktree with the feedback file = %+v, want ready", state)
	}

	// The rule is what keeps it clean: without it the same file is dirty.
	if err := os.Remove(filepath.Join(dir, ".gitignore")); err != nil {
		t.Fatal(err)
	}
	if state := WorktreeCheck(ctx, ExecGit{}, wt, head, nil); state.Code != domain.LadoCodeWorktreeDirty {
		t.Fatalf("worktree without the rule = %+v, want worktree_dirty", state)
	}
}
