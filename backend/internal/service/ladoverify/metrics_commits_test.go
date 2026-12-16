package ladoverify

import (
	"errors"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// TestCommitsAfterMerge with real git: PR #5 merged into main as a merge
// commit, then a fix on main, then a side branch with its own fix merged by
// a merge commit (#6). After #5's merge the first parents are the fix and
// #6's merge commit; the side branch's commit, reached by a second parent,
// is not read. The base is read as last fetched, with its tip's time.
func TestCommitsAfterMerge(t *testing.T) {
	r := newTestRepo(t, t0.Add(-time.Hour))
	at := func(minutes int) time.Time { return t0.Add(time.Duration(minutes) * time.Minute) }
	up := r.upstream
	r.git(at(1), up, "checkout", "-q", "-b", "work")
	r.commit(at(1), up, "feat(x): 로그인을 더한다")
	r.git(at(2), up, "checkout", "-q", "main")
	r.git(at(2), up, "merge", "-q", "--no-ff", "-m", "Merge pull request #5 from acme/work", "work")
	merge := r.git(at(2), up, "rev-parse", "HEAD")
	fix := r.commit(at(3), up, "fix(x): 로그인 오류를 고친다 (#5)")
	r.git(at(4), up, "checkout", "-q", "-b", "side")
	side := r.commit(at(4), up, "fix(x): 옆 가지에서 고친다 (#5)")
	r.git(at(5), up, "checkout", "-q", "main")
	r.git(at(5), up, "merge", "-q", "--no-ff", "-m", "Merge pull request #6 from acme/side\n\nfix(x): 옆 가지에서 고친다 (#5)", "side")
	tip := r.git(at(5), up, "rev-parse", "HEAD")
	r.publish(at(5))
	r.git(at(6), r.dir, "fetch", "-q", "origin")
	// A commit of the developer's clone that is not on the base.
	r.git(at(7), r.dir, "checkout", "-q", "-b", "local")
	local := r.commit(at(7), r.dir, "fix(x): 아직 올리지 않았다")

	f := newVerifyFixture(t, func(d *Deps) { d.Git = ExecGit{} })
	f.reads.setProject(domain.ProjectRecord{ID: "p1", Path: r.dir}, nil)
	exec := f.addExecution("5", merge)

	got, err := f.svc.CommitsAfterMerge(f.ctx, exec.SessionID, exec.PR.URL, merge, "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.BaseRef != "origin/main" || got.TipSHA != tip || !got.TipAt.Equal(at(5)) {
		t.Errorf("base = %s at %s (%s), want origin/main at %s (%s)", got.BaseRef, got.TipSHA, got.TipAt, tip, at(5))
	}
	if len(got.Commits) != 2 {
		t.Fatalf("commits = %+v, want the fix and #6's merge commit", got.Commits)
	}
	if c := got.Commits[0]; c.SHA != fix || !c.Time.Equal(at(3)) || c.Message != "fix(x): 로그인 오류를 고친다 (#5)" {
		t.Errorf("first commit = %+v, want the fix at %s", c, at(3))
	}
	if c := got.Commits[1]; c.SHA != tip || !c.Time.Equal(at(5)) || c.Message != "Merge pull request #6 from acme/side\n\nfix(x): 옆 가지에서 고친다 (#5)" {
		t.Errorf("second commit = %+v, want #6's merge commit", c)
	}
	for _, c := range got.Commits {
		if c.SHA == side {
			t.Errorf("the side branch's commit %s was read", side)
		}
	}

	// A merge that is the tip has no commit after it, and the tip's time.
	got, err = f.svc.CommitsAfterMerge(f.ctx, exec.SessionID, exec.PR.URL, tip, "main")
	if err != nil || len(got.Commits) != 0 || got.TipSHA != tip || !got.TipAt.Equal(at(5)) {
		t.Errorf("after the tip = %+v, %v; want no commit and the tip's time", got, err)
	}
	if _, err := f.svc.CommitsAfterMerge(f.ctx, exec.SessionID, exec.PR.URL, local, "main"); err == nil {
		t.Error("a commit that is not on the base read without an error")
	}
	if _, err := f.svc.CommitsAfterMerge(f.ctx, exec.SessionID, exec.PR.URL, merge, "release"); !errors.Is(err, ErrRefNotFound) {
		t.Errorf("a base without a ref = %v, want ErrRefNotFound", err)
	}
	if _, err := f.svc.CommitsAfterMerge(f.ctx, exec.SessionID, exec.PR.URL, "main", "main"); err == nil {
		t.Error("a ref read as a merge commit id")
	}
	if _, err := f.svc.CommitsAfterMerge(f.ctx, "lado-none", "", merge, "main"); err == nil {
		t.Error("an unknown execution read without an error")
	}
}

// TestCommitsAfterMergeNeedsDatedGit: a git that cannot read dated commits
// fails rather than read nothing.
func TestCommitsAfterMergeNeedsDatedGit(t *testing.T) {
	f := newVerifyFixture(t)
	exec := f.addExecution("1", verifyHead1)
	if _, err := f.svc.CommitsAfterMerge(f.ctx, exec.SessionID, exec.PR.URL, verifyHead1, "main"); err == nil {
		t.Error("CommitsAfterMerge read with a git fake that cannot read dated commits")
	}
}
