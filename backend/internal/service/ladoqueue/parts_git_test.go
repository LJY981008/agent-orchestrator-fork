package ladoqueue

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// LADO writes only branches under lado/: a branch elsewhere is refused, a
// move from a commit the branch no longer points at fails, and a merge that
// conflicts makes no commit and moves nothing.
func TestPartGitWritesOnlyItsOwnBranches(t *testing.T) {
	ctx := context.Background()
	repo, main := newPartsRepo(t)
	g := execPartGit{}
	for _, name := range []string{"main", "feature", "lado", "lado/../main", "x/lado/y"} {
		if err := g.CreateBranch(ctx, repo, name, main); err == nil {
			t.Fatalf("CreateBranch(%q) was allowed", name)
		}
	}
	if err := g.MoveBranch(ctx, repo, "main", main, main); err == nil {
		t.Fatal("MoveBranch moved main")
	}
	if err := g.CreateBranch(ctx, repo, "lado/t/integration", main); err != nil {
		t.Fatalf("CreateBranch: %v", err)
	}
	if err := g.CreateBranch(ctx, repo, "lado/t/integration", main); err != nil {
		t.Fatalf("CreateBranch again at the same commit: %v", err)
	}
	one := commitOn(t, repo, "lado/t/integration", map[string]string{"shared.txt": "one\n"})
	two := commitOn(t, repo, "feature", map[string]string{"shared.txt": "two\n"}, main)
	if err := g.CreateBranch(ctx, repo, "lado/t/integration", main); err == nil {
		t.Fatal("CreateBranch moved an existing branch")
	}
	if err := g.MoveBranch(ctx, repo, "lado/t/integration", two, main); err == nil {
		t.Fatal("MoveBranch moved a branch that no longer points at the old commit")
	}
	if _, err := g.Merge(ctx, repo, one, two, "chore(lado): 병합"); !errors.Is(err, errMergeConflict) {
		t.Fatalf("Merge of a conflict = %v, want errMergeConflict", err)
	}
	if got, _ := g.BranchSHA(ctx, repo, "lado/t/integration"); got != one {
		t.Fatalf("integration branch = %s after a conflict, want %s", got, one)
	}
	clean := commitOn(t, repo, "lado/t/other", map[string]string{"other.txt": "x\n"}, main)
	merged, err := g.Merge(ctx, repo, one, clean, "chore(lado): 병합")
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if parents, _ := g.Parents(ctx, repo, merged); len(parents) != 2 || parents[0] != one || parents[1] != clean {
		t.Fatalf("merge parents = %v", parents)
	}
	if ok, _ := g.IsAncestor(ctx, repo, clean, merged); !ok {
		t.Fatal("the part is not in the merge")
	}
	if got, _ := g.BranchSHA(ctx, repo, "lado/t/integration"); got != one {
		t.Fatal("Merge moved a branch")
	}
}

// generatedGlobs are the generated files the merge tests name.
var generatedGlobs = []string{"gen/**", "api/schema.ts"}

// A merge whose only conflicts are generated files keeps the head's side of
// them, takes the tip's other changes, leaves a generated file head deleted
// out, and removes its temporary index; the repository's own index and
// checkout stay as they were and no branch moves.
func TestMergeKeepingGeneratedKeepsTheIntegrationSide(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	repo, main := newPartsRepo(t)
	base := commitOn(t, repo, "lado/t/base", map[string]string{"gen/q.go": "base\n", "gen/old.go": "old\n", "api/schema.ts": "base\n"}, main)
	head := commitOn(t, repo, "lado/t/integration", map[string]string{"gen/q.go": "head\n", "api/schema.ts": "head\n", "svc/a.go": "a\n"}, base)
	// head also deletes gen/old.go, which the tip changes.
	head = removeOn(t, repo, "lado/t/integration", head, "gen/old.go")
	tip := commitOn(t, repo, "lado/t/b", map[string]string{"gen/q.go": "tip\n", "gen/old.go": "tip\n", "api/schema.ts": "tip\n", "web/b.tsx": "b\n"}, base)
	g := execPartGit{}
	merged, kept, err := g.MergeKeepingGenerated(ctx, repo, head, tip, "chore(lado): 병합", generatedGlobs)
	if err != nil {
		t.Fatalf("MergeKeepingGenerated: %v", err)
	}
	if want := []string{"api/schema.ts", "gen/old.go", "gen/q.go"}; !slices.Equal(kept, want) {
		t.Fatalf("kept %v, want %v", kept, want)
	}
	if parents, _ := g.Parents(ctx, repo, merged); len(parents) != 2 || parents[0] != head || parents[1] != tip {
		t.Fatalf("merge parents = %v, want head then tip", parents)
	}
	for file, want := range map[string]string{"gen/q.go": "head", "api/schema.ts": "head", "svc/a.go": "a", "web/b.tsx": "b"} {
		if got := fileAt(t, repo, merged, file); got != want {
			t.Fatalf("%s in the merge = %q, want %q", file, got, want)
		}
	}
	if files := gitIn(t, repo, nil, "ls-tree", "-r", "--name-only", merged, "gen"); strings.Contains(files, "gen/old.go") {
		t.Fatalf("gen/old.go, which head deleted, is in the merge: %s", files)
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Fatalf("the temporary index was left behind: %v", left)
	}
	if status := gitIn(t, repo, nil, "status", "--porcelain"); status != "" {
		t.Fatalf("the repository's checkout changed: %s", status)
	}
	if got := gitIn(t, repo, nil, "rev-parse", "refs/heads/main"); got != main {
		t.Fatalf("main moved to %s", got)
	}
	if got, _ := g.BranchSHA(ctx, repo, "lado/t/integration"); got != head {
		t.Fatal("MergeKeepingGenerated moved a branch")
	}
}

// removeOn commits branch at parent without file and returns the commit.
func removeOn(t *testing.T, dir, branch, parent, file string) string {
	t.Helper()
	index := []string{"GIT_INDEX_FILE=" + filepath.Join(t.TempDir(), "index")}
	gitIn(t, dir, index, "read-tree", parent)
	gitIn(t, dir, index, "update-index", "--force-remove", file)
	tree := gitIn(t, dir, index, "write-tree")
	commit := gitIn(t, dir, nil, "commit-tree", tree, "-p", parent, "-m", "chore: 지운다")
	gitIn(t, dir, nil, "update-ref", "refs/heads/"+branch, commit)
	return commit
}

// A conflict in a file outside the generated globs, even beside generated
// ones, is errMergeConflict and makes no commit; a merge without a conflict
// keeps nothing; with no globs, a generated conflict is a conflict too.
func TestMergeKeepingGeneratedLeavesOtherConflicts(t *testing.T) {
	ctx := context.Background()
	t.Setenv("TMPDIR", t.TempDir())
	repo, main := newPartsRepo(t)
	g := execPartGit{}
	head := commitOn(t, repo, "lado/t/integration", map[string]string{"gen/q.go": "head\n", "shared.txt": "head\n"}, main)
	tip := commitOn(t, repo, "lado/t/b", map[string]string{"gen/q.go": "tip\n", "shared.txt": "tip\n"}, main)
	if _, _, err := g.MergeKeepingGenerated(ctx, repo, head, tip, "chore(lado): 병합", generatedGlobs); !errors.Is(err, errMergeConflict) {
		t.Fatalf("a conflict in shared.txt = %v, want errMergeConflict", err)
	}
	onlyGen := commitOn(t, repo, "lado/t/c", map[string]string{"gen/q.go": "c\n"}, main)
	if _, _, err := g.MergeKeepingGenerated(ctx, repo, head, onlyGen, "chore(lado): 병합", nil); !errors.Is(err, errMergeConflict) {
		t.Fatalf("a generated conflict with no globs = %v, want errMergeConflict", err)
	}
	clean := commitOn(t, repo, "lado/t/d", map[string]string{"web/d.tsx": "d\n"}, main)
	merged, kept, err := g.MergeKeepingGenerated(ctx, repo, head, clean, "chore(lado): 병합", generatedGlobs)
	if err != nil || len(kept) != 0 {
		t.Fatalf("a clean merge = %v, kept %v", err, kept)
	}
	if fileAt(t, repo, merged, "web/d.tsx") != "d" || fileAt(t, repo, merged, "gen/q.go") != "head" {
		t.Fatal("the clean merge lost a side")
	}
	if got, _ := g.BranchSHA(ctx, repo, "lado/t/integration"); got != head {
		t.Fatal("a merge moved the integration branch")
	}
}

// The generated globs name files as LADO's overlap globs do, and a glob under
// a workspace repository's folder names that repository's files too.
func TestGeneratedGlobsNameFiles(t *testing.T) {
	globs := []string{"backend/internal/storage/sqlite/gen/**", "frontend/src/api/schema.ts", "docs/*.md"}
	for file, want := range map[string]bool{
		"backend/internal/storage/sqlite/gen/models.go":    true,
		"backend/internal/storage/sqlite/gen/sub/q.sql.go": true,
		"backend/internal/storage/sqlite/gen.go":           false,
		"frontend/src/api/schema.ts":                       true,
		"Frontend/src/API/schema.ts":                       true,
		"frontend/src/api/schema.tsx":                      false,
		"docs/a.md":                                        true,
		"docs/x/a.md":                                      false,
		"backend/internal/storage/sqlite/migrations/x.sql": false,
	} {
		if got := ladoGeneratedPath(file, globs); got != want {
			t.Errorf("ladoGeneratedPath(%q) = %v, want %v", file, got, want)
		}
	}
	got := generatedGlobsIn([]string{"back/gen/**", "api/schema.ts"}, "/back/")
	if want := []string{"back/gen/**", "api/schema.ts", "gen/**"}; !slices.Equal(got, want) {
		t.Fatalf("generatedGlobsIn = %v, want %v", got, want)
	}
}
