package ladoverify

// LADO #136: commit_messages leaves the upstream's commits out of a sync PR.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func (s *verifyStore) LadoUpstreamSync(_ context.Context, project domain.ProjectID) (domain.LadoUpstreamSync, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.upstreamErr != nil {
		return domain.LadoUpstreamSync{}, s.upstreamErr
	}
	if setting, ok := s.upstreams[project]; ok {
		return setting, nil
	}
	return domain.DefaultLadoUpstreamSync(project), nil
}

// setUpstream stores project p1's upstream: remote's main at url.
func (s *verifyStore) setUpstream(remote, url, branch string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	setting := domain.DefaultLadoUpstreamSync("p1")
	setting.Remote, setting.RemoteURL, setting.Branch = remote, url, branch
	s.upstreams = map[domain.ProjectID]domain.LadoUpstreamSync{"p1": setting}
}

// upstreamCount is how many English commits the upstream has after the fork
// started.
const upstreamCount = 30

// upstreamRepo is a fork (origin, read in dir) of an upstream repository
// (upBare) that has upstreamCount English commits the fork lacks; dir has it
// as the remote upstream. The loop's fixture reads it with real git.
type upstreamRepo struct {
	*testRepo
	f      *approveFixture
	upBare string
	// upstreamCommits are the upstream's commits after the fork started.
	upstreamCommits []string
}

func newUpstreamRepo(t *testing.T) *upstreamRepo {
	t.Helper()
	r := &upstreamRepo{testRepo: newTestRepo(t, t0.Add(-time.Hour))}
	r.upBare = filepath.Join(r.root, "up.git")
	r.git(t0, r.root, "clone", "-q", "--bare", r.origin, r.upBare)
	upWork := filepath.Join(r.root, "upwork")
	r.git(t0, r.root, "clone", "-q", r.upBare, upWork)
	r.configure(upWork)
	for i := range upstreamCount {
		r.write(upWork, fmt.Sprintf("up/feature%d.txt", i), "feature\n")
		at := t0.Add(-30*time.Minute + time.Duration(i)*time.Second)
		r.upstreamCommits = append(r.upstreamCommits, r.commit(at, upWork, fmt.Sprintf("Add the upstream feature number %d to the server", i)))
	}
	r.git(t0, upWork, "push", "-q", "origin", "HEAD:refs/heads/main")
	r.git(t0, r.dir, "remote", "add", "upstream", r.upBare)
	r.git(t0, r.dir, "fetch", "-q", "upstream", "+refs/heads/main:refs/remotes/upstream/main")

	r.f = newApproveFixture(t, func(d *Deps) { d.Git = ExecGit{} })
	r.f.reads.setProject(domain.ProjectRecord{ID: "p1", Path: r.dir}, nil)
	r.f.store.setUpstream("upstream", r.upBare, "main")
	return r
}

// syncBranch is a worker's sync PR on its own branch: a fork commit with
// forkSubject, a merge of the upstream with mergeSubject, a merge of the
// fork's moved base with git's English subject, and a Korean fork commit.
type syncBranch struct {
	work                                  string
	fork, upstreamMerge, baseMerge, fork2 string
	head                                  string
}

func (r *upstreamRepo) syncBranch(branch, forkSubject, mergeSubject string) syncBranch {
	r.t.Helper()
	b := syncBranch{work: r.worktree(t0.Add(time.Minute), branch)}
	r.write(b.work, "fork.txt", "fork\n")
	b.fork = r.commit(t0.Add(2*time.Minute), b.work, forkSubject)
	r.git(t0.Add(3*time.Minute), b.work, "merge", "-q", "--no-ff", "--no-verify", "-m", mergeSubject, "refs/remotes/upstream/main")
	b.upstreamMerge = r.git(t0, b.work, "rev-parse", "HEAD")
	// The fork's base moves; the worker merges it with git's subject.
	r.write(r.upstream, "other.md", "other\n")
	r.commit(t0.Add(4*time.Minute), r.upstream, "docs: 안내를 더한다")
	r.publish(t0.Add(4 * time.Minute))
	r.git(t0, r.dir, "fetch", "-q", "origin", "+refs/heads/main:refs/remotes/origin/main")
	r.git(t0.Add(5*time.Minute), b.work, "merge", "-q", "--no-ff", "--no-verify", "--no-edit", "refs/remotes/origin/main")
	b.baseMerge = r.git(t0, b.work, "rev-parse", "HEAD")
	r.write(b.work, "fork2.txt", "fork\n")
	b.fork2 = r.commit(t0.Add(6*time.Minute), b.work, "fix: 동기화 뒤 설정을 맞춘다")
	b.head = b.fork2
	return b
}

// verify computes the head's record as the loop does and returns its
// commit_messages item with its details.
func (r *upstreamRepo) verify(key string, b syncBranch) (domain.LadoVerifyItem, domain.LadoCommitMessagesDetails) {
	r.t.Helper()
	exec := r.f.add(key, b.head)
	r.f.reads.mu.Lock()
	session := r.f.reads.sessions[exec.SessionID]
	session.Metadata.WorkspacePath = b.work
	r.f.reads.sessions[exec.SessionID] = session
	r.f.reads.mu.Unlock()
	return commitMessagesOf(r.t, r.f.verifyFixture, exec, verifyOptions{loopFetch: true})
}

// commitMessagesOf computes exec's record with opts and returns its
// commit_messages item with its details.
func commitMessagesOf(t *testing.T, f *verifyFixture, exec domain.LadoExecution, opts verifyOptions) (domain.LadoVerifyItem, domain.LadoCommitMessagesDetails) {
	t.Helper()
	record, err := f.svc.verifyHead(f.ctx, exec, opts)
	if err != nil {
		t.Fatalf("verifyHead = %v", err)
	}
	item := verifyItemOf(t, record, domain.LadoVerifyCommitMessages)
	var details domain.LadoCommitMessagesDetails
	if err := json.Unmarshal(item.Details, &details); err != nil {
		t.Fatalf("commit_messages details %s: %v", item.Details, err)
	}
	return item, details
}

func commitSHAs(details domain.LadoCommitMessagesDetails) []string {
	shas := make([]string, len(details.Commits))
	for i, commit := range details.Commits {
		shas[i] = commit.SHA
	}
	return shas
}

// A sync PR with dozens of English upstream commits and Korean fork commits
// passes: the upstream's commits are left out and counted, the merge of the
// upstream is judged by its subject, and the worker's merge of the base is
// not judged.
func TestUpstreamCommitsLeftOutOfCommitMessages(t *testing.T) {
	r := newUpstreamRepo(t)
	b := r.syncBranch("lado/sync", "feat: 포크 기능을 더한다", "merge: upstream 을 받아들인다")
	item, details := r.verify("1", b)
	if item.Outcome != domain.LadoVerifyPass {
		t.Fatalf("commit_messages = %s %q, want pass; details %s", item.Outcome, item.Code, item.Details)
	}
	pinned := r.git(t0, r.dir, "rev-parse", "refs/remotes/upstream/main")
	want := domain.LadoCommitUpstream{Sync: true, Ref: "refs/remotes/upstream/main", SHA: pinned, Excluded: upstreamCount}
	if details.Upstream == nil || *details.Upstream != want {
		t.Fatalf("upstream = %+v, want %+v", details.Upstream, want)
	}
	if got := commitSHAs(details); !slices.Equal(got, []string{b.fork, b.upstreamMerge, b.fork2}) {
		t.Fatalf("judged commits = %q, want the fork's two and the upstream merge", got)
	}
	for _, commit := range details.Commits {
		if commit.Merge != (commit.SHA == b.upstreamMerge) {
			t.Errorf("commit %s merge = %v", shortCommit(commit.SHA), commit.Merge)
		}
		if slices.Contains(r.upstreamCommits, commit.SHA) || commit.SHA == b.baseMerge {
			t.Errorf("commit %s was judged", shortCommit(commit.SHA))
		}
	}
	if !bytes.Contains(item.Details, []byte(`"upstream":{"sync":true,`)) {
		t.Errorf("details %s do not start upstream with sync", item.Details)
	}
}

// A fork commit in English still fails, and so does an English subject of
// the upstream merge.
func TestUpstreamForkAndMergeSubjectsAreStillJudged(t *testing.T) {
	r := newUpstreamRepo(t)
	b := r.syncBranch("lado/fork-en", "Add the fork feature to the server", "merge: upstream 을 받아들인다")
	item, details := r.verify("1", b)
	if item.Outcome != domain.LadoVerifyFail || item.Code != domain.LadoCodeCommitMessagesFailed {
		t.Fatalf("English fork commit: commit_messages = %s %q, want fail", item.Outcome, item.Code)
	}
	if details.Upstream == nil || !details.Upstream.Sync || details.Upstream.Excluded != upstreamCount {
		t.Errorf("English fork commit: upstream = %+v", details.Upstream)
	}

	r2 := newUpstreamRepo(t)
	b2 := r2.syncBranch("lado/merge-en", "feat: 포크 기능을 더한다", "Merge the upstream main branch into the fork")
	item, details = r2.verify("2", b2)
	if item.Outcome != domain.LadoVerifyFail || item.Code != domain.LadoCodeCommitMessagesFailed {
		t.Fatalf("English merge subject: commit_messages = %s %q, want fail", item.Outcome, item.Code)
	}
	i := slices.IndexFunc(details.Commits, func(c domain.LadoVerifyCommit) bool { return c.SHA == b2.upstreamMerge })
	if i < 0 || !details.Commits[i].Merge || details.Commits[i].Result != MessageNotKorean {
		t.Fatalf("English merge subject: commits = %+v, want the merge not_korean", details.Commits)
	}
}

// Without the setting, with a remote whose URL is not the pinned one, or
// with a ref git does not have, every commit is judged as before; the PR
// with merge commits says why nothing was left out.
func TestUpstreamOffOrChangedJudgesEveryCommit(t *testing.T) {
	r := newUpstreamRepo(t)
	b := r.syncBranch("lado/sync", "feat: 포크 기능을 더한다", "merge: upstream 을 받아들인다")
	for _, c := range []struct {
		name, key, remote, url, branch string
		want                           *domain.LadoCommitUpstream
	}{
		{name: "off", key: "1"},
		{name: "url changed", key: "2", remote: "upstream", url: "https://example.com/other/app.git", branch: "main",
			want: &domain.LadoCommitUpstream{Ref: "refs/remotes/upstream/main", Error: domain.LadoUpstreamErrorRemoteChanged}},
		{name: "remote gone", key: "3", remote: "gone", url: r.upBare, branch: "main",
			want: &domain.LadoCommitUpstream{Ref: "refs/remotes/gone/main", Error: domain.LadoUpstreamErrorRemoteChanged}},
		{name: "ref missing", key: "4", remote: "upstream", url: r.upBare + "/", branch: "release",
			want: &domain.LadoCommitUpstream{Ref: "refs/remotes/upstream/release", Error: domain.LadoUpstreamErrorRefMissing}},
	} {
		if c.remote == "" {
			r.f.store.mu.Lock()
			r.f.store.upstreams = nil
			r.f.store.mu.Unlock()
		} else {
			r.f.store.setUpstream(c.remote, c.url, c.branch)
		}
		item, details := r.verify(c.key, b)
		if item.Outcome != domain.LadoVerifyFail || item.Code != domain.LadoCodeCommitMessagesFailed {
			t.Errorf("%s: commit_messages = %s %q, want fail", c.name, item.Outcome, item.Code)
		}
		if len(details.Commits) != upstreamCount+2 {
			t.Errorf("%s: %d commits judged, want every non-merge commit (%d)", c.name, len(details.Commits), upstreamCount+2)
		}
		switch {
		case c.want == nil && details.Upstream != nil:
			t.Errorf("%s: upstream = %+v, want none", c.name, details.Upstream)
		case c.want != nil && (details.Upstream == nil || *details.Upstream != *c.want):
			t.Errorf("%s: upstream = %+v, want %+v", c.name, details.Upstream, c.want)
		}
	}
}

// A PR without a merge commit keeps its commit_messages details byte for
// byte whatever the upstream setting says.
func TestUpstreamDetailsUnchangedWithoutMergeCommits(t *testing.T) {
	r := newUpstreamRepo(t)
	work := r.worktree(t0.Add(time.Minute), "lado/plain")
	r.write(work, "a.txt", "a\n")
	r.commit(t0.Add(2*time.Minute), work, "feat: 기능을 더한다")
	r.write(work, "b.txt", "b\n")
	head := r.commit(t0.Add(3*time.Minute), work, "fix: 오류를 고친다\n\n본문도 한국어로 적는다.")
	b := syncBranch{work: work, head: head}
	var want []byte
	for i, set := range []func(){
		func() { r.f.store.mu.Lock(); r.f.store.upstreams = nil; r.f.store.mu.Unlock() },
		func() { r.f.store.setUpstream("upstream", r.upBare, "main") },
		func() { r.f.store.setUpstream("upstream", "https://example.com/other/app.git", "main") },
		func() { r.f.store.setUpstream("upstream", r.upBare, "release") },
	} {
		set()
		item, details := r.verify(fmt.Sprint(i+1), b)
		if details.Upstream != nil || len(details.Commits) != 2 {
			t.Fatalf("setting %d: details %s, want two commits without upstream", i, item.Details)
		}
		if want == nil {
			want = item.Details
			continue
		}
		if !bytes.Equal(item.Details, want) {
			t.Fatalf("setting %d: details\n%s\nwant\n%s", i, item.Details, want)
		}
	}
}

// The integration approval and its dry run fetch the upstream ref every
// time, as the base branch; the loop at most every baseFetchEvery. The
// commit the item judged against is the one the details name.
func TestUpstreamApprovalForceFetchesAndPinsTheRef(t *testing.T) {
	f := newApproveFixture(t)
	dir := t.TempDir()
	f.reads.setProject(domain.ProjectRecord{ID: "p1", Path: dir}, nil)
	f.store.setUpstream("upstream", "https://github.com/up/demo.git", "main")
	f.git.setRemote("upstream", "https://github.com/up/demo")

	head, pinned, side := strings.Repeat("c1", 20), strings.Repeat("d1", 20), strings.Repeat("f1", 20)
	merge := Commit{SHA: strings.Repeat("e1", 20), Parents: []string{verifyKoreanCommit.SHA, side}, Message: "merge: upstream 을 받아들인다"}
	english := []Commit{
		{SHA: strings.Repeat("a1", 20), Message: "Add the upstream server feature"},
		{SHA: strings.Repeat("a2", 20), Message: "Fix the upstream client crash"},
	}
	f.git.setRef("refs/remotes/upstream/main", pinned)
	f.git.setBranch(head, append([]Commit{verifyKoreanCommit}, english...), nil)
	f.git.setExcluding(head, pinned, []Commit{verifyKoreanCommit, merge})
	f.git.setAncestor(side, pinned)
	exec := f.add("1", head)

	f.tick()
	f.tick()
	if n := f.git.fetchCount("upstream", "main"); n != 1 {
		t.Fatalf("loop fetches of the upstream = %d, want 1", n)
	}
	for range 2 {
		_, _ = f.svc.ApproveIntegration(f.ctx, ApproveInput{SessionID: exec.SessionID, PRURL: exec.PR.URL, HeadSHA: head, DryRun: true})
	}
	if n := f.git.fetchCount("upstream", "main"); n != 3 {
		t.Fatalf("fetches of the upstream after two dry runs = %d, want 3", n)
	}
	if !slices.Contains(f.git.opsOf(dir), "rev-list ^"+pinned) {
		t.Fatalf("ops %q do not list the commits without the pinned upstream commit", f.git.opsOf(dir))
	}
	item := verifyItemOf(t, f.record(exec.SessionID, head), domain.LadoVerifyCommitMessages)
	var details domain.LadoCommitMessagesDetails
	if err := json.Unmarshal(item.Details, &details); err != nil {
		t.Fatal(err)
	}
	want := domain.LadoCommitUpstream{Sync: true, Ref: "refs/remotes/upstream/main", SHA: pinned, Excluded: 2}
	if item.Outcome != domain.LadoVerifyPass || details.Upstream == nil || *details.Upstream != want {
		t.Fatalf("commit_messages = %s, upstream %+v, want pass with %+v", item.Outcome, details.Upstream, want)
	}
	if got := commitSHAs(details); !slices.Equal(got, []string{verifyKoreanCommit.SHA, merge.SHA}) {
		t.Fatalf("judged commits = %q", got)
	}
	record := f.record(exec.SessionID, head)
	if synced, err := record.UpstreamSync(); err != nil || !synced {
		t.Fatalf("UpstreamSync = (%v, %v), want true", synced, err)
	}
}

// A workspace child repository reads no upstream setting; a failed read of
// the setting makes the item wait.
func TestUpstreamWorkspaceChildAndFailedRead(t *testing.T) {
	store := &verifyStore{}
	git := &verifyGit{}
	svc := New(Deps{Store: store, Git: git, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	cfg := domain.DefaultLadoCommitLocaleConfig()
	store.setUpstream("upstream", "https://github.com/up/demo.git", "main")
	store.upstreamErr = fmt.Errorf("database is locked")

	child := headInputs{dir: t.TempDir(), prefix: "app", task: domain.LadoTask{ProjectID: "p1"}, validators: validatorSet{commitLocale: &cfg}}
	svc.resolveUpstream(context.Background(), &child, true, true)
	if child.upstream.on || len(git.askedDirs()) != 0 {
		t.Fatalf("workspace child: upstream = %+v, git asked %q", child.upstream, git.askedDirs())
	}

	single := headInputs{dir: t.TempDir(), head: strings.Repeat("c1", 20), task: domain.LadoTask{ProjectID: "p1"}, validators: validatorSet{commitLocale: &cfg}}
	svc.resolveUpstream(context.Background(), &single, true, true)
	if _, err := svc.commitMessagesItem(context.Background(), single, branchFacts{base: verifyBase, commits: []Commit{verifyKoreanCommit}}); err == nil {
		t.Fatal("a failed read of the upstream setting computed the item")
	}
}
