package ladoupstream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

var (
	_ Store   = (*sqlite.Store)(nil)
	_ Notices = (*sqlite.Store)(nil)
	_ Tasks   = (*ladotask.Service)(nil)
)

var epoch = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// gitFixture is an upstream and a fork, both bare, with the fork's history
// starting from the upstream's, and the project: a clone of the fork with the
// upstream as the remote "upstream".
type gitFixture struct {
	t                        *testing.T
	up, fork, project        string
	upWork, forkWork         string
	upCommits, forkCommitsNo int
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func newGitFixture(t *testing.T) *gitFixture {
	t.Helper()
	root := t.TempDir()
	global := filepath.Join(root, "gitconfig")
	if err := os.WriteFile(global, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "LADO Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "lado@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "LADO Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "lado@example.com")

	g := &gitFixture{
		t: t, up: filepath.Join(root, "up.git"), fork: filepath.Join(root, "fork.git"),
		project: filepath.Join(root, "project"), upWork: filepath.Join(root, "up-work"), forkWork: filepath.Join(root, "fork-work"),
	}
	seed := filepath.Join(root, "seed")
	gitIn(t, root, "init", "-q", "-b", "main", seed)
	writeFile(t, seed, "shared.txt", "seed\n")
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-q", "-m", "seed")
	for _, bare := range []string{g.up, g.fork} {
		gitIn(t, root, "init", "-q", "--bare", "-b", "main", bare)
		gitIn(t, seed, "push", "-q", bare, "main")
	}
	gitIn(t, root, "clone", "-q", g.fork, g.project)
	gitIn(t, g.project, "remote", "add", "upstream", g.up)
	gitIn(t, root, "clone", "-q", g.up, g.upWork)
	gitIn(t, root, "clone", "-q", g.fork, g.forkWork)
	return g
}

func writeFile(t *testing.T, dir, name, text string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// upstreamCommits adds n upstream commits, each changing a file of its own,
// and one more change to each of files in the last.
func (g *gitFixture) upstreamCommits(n int, files ...string) {
	for i := range n {
		g.upCommits++
		writeFile(g.t, g.upWork, fmt.Sprintf("up/%d.txt", g.upCommits), "up\n")
		if i == n-1 {
			for _, f := range files {
				writeFile(g.t, g.upWork, f, fmt.Sprintf("upstream %d\n", g.upCommits))
			}
		}
		gitIn(g.t, g.upWork, "add", ".")
		gitIn(g.t, g.upWork, "commit", "-q", "-m", fmt.Sprintf("feat: upstream change %d", g.upCommits))
	}
	gitIn(g.t, g.upWork, "push", "-q", "origin", "main")
}

// forkCommit changes files on the fork's main.
func (g *gitFixture) forkCommit(files ...string) {
	g.forkCommitsNo++
	for _, f := range files {
		writeFile(g.t, g.forkWork, f, fmt.Sprintf("fork %d\n", g.forkCommitsNo))
	}
	gitIn(g.t, g.forkWork, "add", ".")
	gitIn(g.t, g.forkWork, "commit", "-q", "-m", "feat: 포크 변경")
	gitIn(g.t, g.forkWork, "push", "-q", "origin", "main")
}

// fakeTasks creates sync tasks without a tracker.
type fakeTasks struct {
	mu     sync.Mutex
	inputs []ladotask.UpstreamCreateInput
	tasks  map[domain.LadoTaskID]domain.LadoTask
	// createErr is returned with the created task, without its issue, as
	// ladotask does when it cannot confirm the issue; with noTask, alone.
	createErr error
	noTask    bool
}

func newFakeTasks() *fakeTasks {
	return &fakeTasks{tasks: map[domain.LadoTaskID]domain.LadoTask{}}
}

func (f *fakeTasks) CreateFromUpstreamSync(_ context.Context, in ladotask.UpstreamCreateInput) (domain.LadoTask, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inputs = append(f.inputs, in)
	n := len(f.inputs)
	if f.createErr != nil && f.noTask {
		return domain.LadoTask{}, f.createErr
	}
	task := domain.LadoTask{
		ID: domain.LadoTaskID(fmt.Sprintf("lado-task-%d", n)), ProjectID: in.ProjectID,
		IssueRef: domain.IssueID(fmt.Sprintf("github:acme/demo#%d", n)),
		Issue:    domain.LadoObservedIssue{State: domain.IssueOpen},
	}
	if f.createErr != nil {
		task.IssueRef = ""
		f.tasks[task.ID] = task
		return task, f.createErr
	}
	f.tasks[task.ID] = task
	return task, nil
}

func (f *fakeTasks) UpstreamSyncTask(_ context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	task, ok := f.tasks[id]
	return task, ok, nil
}

func (f *fakeTasks) creates() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.inputs)
}

// closeUnmerged closes the task's issue without a merge.
func (f *fakeTasks) closeUnmerged(id domain.LadoTaskID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	task := f.tasks[id]
	task.Issue.State = domain.IssueDone
	f.tasks[id] = task
}

type fixture struct {
	git   *gitFixture
	store *sqlite.Store
	tasks *fakeTasks
	svc   *Service
	mu    sync.Mutex
	now   time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	fx := &fixture{git: newGitFixture(t), store: sqlitetest.MustOpen(t), tasks: newFakeTasks(), now: epoch}
	if err := fx.store.UpsertProject(ctx, domain.ProjectRecord{ID: "demo", Path: fx.git.project, RepoOriginURL: fx.git.fork, RegisteredAt: epoch}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if _, err := fx.store.SetLadoMode(ctx, "demo", true, epoch); err != nil {
		t.Fatalf("turn on LADO mode: %v", err)
	}
	fx.svc = New(Deps{
		Store: fx.store, Tasks: fx.tasks, Notices: fx.store,
		Clock: fx.clock,
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return fx
}

func (fx *fixture) clock() time.Time {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	return fx.now
}

func (fx *fixture) advance(d time.Duration) {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	fx.now = fx.now.Add(d)
}

func settings(commitThreshold, overlapThreshold int) domain.LadoUpstreamSync {
	return domain.LadoUpstreamSync{
		Remote: "upstream", Branch: "main", CheckEnabled: true, IntervalDays: 7,
		CommitThreshold: commitThreshold, OverlapThreshold: overlapThreshold,
	}
}

func (fx *fixture) put(t *testing.T, s domain.LadoUpstreamSync) domain.LadoUpstreamSync {
	t.Helper()
	stored, err := fx.svc.Put(context.Background(), "demo", s)
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	return stored
}

func (fx *fixture) checkNow(t *testing.T) domain.LadoUpstreamSync {
	t.Helper()
	fx.advance(time.Minute)
	stored, err := fx.svc.CheckNow(context.Background(), "demo")
	if err != nil {
		t.Fatalf("CheckNow: %v", err)
	}
	if stored.LastCheck == nil {
		t.Fatalf("CheckNow recorded no check: %+v", stored)
	}
	return stored
}

func (fx *fixture) notices(t *testing.T) []domain.LadoOrchestratorNotice {
	t.Helper()
	notices, err := fx.store.ListLadoOrchestratorNotices(context.Background(), "demo")
	if err != nil {
		t.Fatalf("list notices: %v", err)
	}
	return notices
}

func apiError(err error) (string, any) {
	var apiErr *apierr.Error
	if errors.As(err, &apiErr) {
		return apiErr.Code, apiErr.Details["field"]
	}
	return "", nil
}

func TestPutRefusesWhatCannotBeAnUpstream(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()
	gitIn(t, fx.git.project, "remote", "add", "mirror", fx.git.fork+"/")

	for _, tc := range []struct {
		name  string
		edit  func(*domain.LadoUpstreamSync)
		field string
	}{
		{"unknown remote", func(s *domain.LadoUpstreamSync) { s.Remote = "nowhere" }, "remote"},
		{"the fork itself", func(s *domain.LadoUpstreamSync) { s.Remote = "origin" }, "remote"},
		{"the fork's URL", func(s *domain.LadoUpstreamSync) { s.Remote = "mirror" }, "remote"},
		{"bad remote name", func(s *domain.LadoUpstreamSync) { s.Remote = "-x" }, "remote"},
		{"bad branch", func(s *domain.LadoUpstreamSync) { s.Branch = "a..b" }, "branch"},
		{"interval too long", func(s *domain.LadoUpstreamSync) { s.IntervalDays = 31 }, "intervalDays"},
		{"interval zero", func(s *domain.LadoUpstreamSync) { s.IntervalDays = 0 }, "intervalDays"},
		{"commit threshold zero", func(s *domain.LadoUpstreamSync) { s.CommitThreshold = 0 }, "commitThreshold"},
		{"overlap threshold negative", func(s *domain.LadoUpstreamSync) { s.OverlapThreshold = -1 }, "overlapThreshold"},
		{"overlap threshold too big", func(s *domain.LadoUpstreamSync) { s.OverlapThreshold = 10001 }, "overlapThreshold"},
	} {
		in := settings(200, 0)
		tc.edit(&in)
		_, err := fx.svc.Put(ctx, "demo", in)
		if code, field := apiError(err); code != CodeInvalid || field != tc.field {
			t.Errorf("%s: err = %v (%s, %v), want %s field %s", tc.name, err, code, field, CodeInvalid, tc.field)
		}
	}
	if got, _ := fx.svc.Get(ctx, "demo"); got.Remote != "" || !got.UpdatedAt.IsZero() {
		t.Fatalf("a refused Put stored %+v", got)
	}

	// A workspace project cannot set an upstream.
	if err := fx.store.UpsertWorkspaceProject(ctx, domain.ProjectRecord{ID: "ws", Kind: domain.ProjectKindWorkspace, Path: t.TempDir(), RegisteredAt: epoch}, nil); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}
	if code, field := apiError(func() error { _, err := fx.svc.Put(ctx, "ws", settings(200, 0)); return err }()); code != CodeInvalid || field != "project" {
		t.Fatalf("workspace: %s %v, want %s field project", code, field, CodeInvalid)
	}

	// An unknown project is not found.
	if _, err := fx.svc.Put(ctx, "nope", settings(200, 0)); func() string { c, _ := apiError(err); return c }() != CodeNotFound {
		t.Fatalf("unknown project: %v, want %s", err, CodeNotFound)
	}
	if _, err := fx.svc.Get(ctx, "nope"); func() string { c, _ := apiError(err); return c }() != CodeNotFound {
		t.Fatalf("Get unknown project: %v, want %s", err, CodeNotFound)
	}
}

func TestPutStoresTheRemoteURLAndSkipsUnchanged(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()
	got, err := fx.svc.Get(ctx, "demo")
	if err != nil || got != domain.DefaultLadoUpstreamSync("demo") {
		t.Fatalf("Get before saving = %+v, %v; want the default", got, err)
	}

	stored := fx.put(t, settings(200, 0))
	if stored.RemoteURL != fx.git.up || !stored.UpdatedAt.Equal(epoch) || stored.Remote != "upstream" {
		t.Fatalf("stored = %+v, want the upstream URL kept", stored)
	}
	select {
	case <-fx.svc.kick:
	default:
		t.Fatal("Put did not kick the loop")
	}

	// The same settings are not written again.
	fx.advance(time.Hour)
	again := fx.put(t, settings(200, 0))
	if !again.UpdatedAt.Equal(epoch) {
		t.Fatalf("unchanged Put wrote: updatedAt %v", again.UpdatedAt)
	}
	select {
	case <-fx.svc.kick:
		t.Fatal("an unchanged Put kicked the loop")
	default:
	}

	// A changed one is, without the URL's credentials.
	gitIn(t, fx.git.project, "remote", "add", "tokened", "https://user:secret-token@example.com/origin-org/tool.git")
	in := settings(300, 5)
	in.Remote = "tokened"
	stored = fx.put(t, in)
	if stored.RemoteURL != "https://example.com/origin-org/tool.git" || stored.CommitThreshold != 300 || !stored.UpdatedAt.Equal(epoch.Add(time.Hour)) {
		t.Fatalf("stored = %+v, want the URL without credentials", stored)
	}

	// Turning it off drops the URL.
	stored = fx.put(t, domain.DefaultLadoUpstreamSync("demo"))
	if stored.Remote != "" || stored.RemoteURL != "" {
		t.Fatalf("off = %+v", stored)
	}
}

func TestCheckNowWithoutNewCommitsDoesNothing(t *testing.T) {
	fx := newFixture(t)
	fx.put(t, settings(1, 0))
	fx.git.forkCommit("fork-only.txt")
	got := fx.checkNow(t)
	check := got.LastCheck
	if check.Outcome != domain.LadoUpstreamUpToDate || check.NewCommits != 0 || check.OverlapFiles != 0 || check.Error != "" {
		t.Fatalf("check = %+v, want up_to_date", check)
	}
	if check.UpstreamSHA == "" || check.BaseSHA == "" || check.UpstreamSHA == check.BaseSHA {
		t.Fatalf("check = %+v, want both commits", check)
	}
	if n := fx.tasks.creates(); n != 0 {
		t.Fatalf("tasks created = %d, want 0", n)
	}
	if n := len(fx.notices(t)); n != 0 {
		t.Fatalf("notices = %d, want 0", n)
	}
}

func TestCheckNowUnderThresholdNotifiesOncePerUpstreamCommit(t *testing.T) {
	fx := newFixture(t)
	fx.put(t, settings(200, 0))
	fx.git.upstreamCommits(3)
	got := fx.checkNow(t)
	if got.LastCheck.Outcome != domain.LadoUpstreamNotified || got.LastCheck.NewCommits != 3 {
		t.Fatalf("check = %+v, want notified with 3 new commits", got.LastCheck)
	}
	notices := fx.notices(t)
	if len(notices) != 1 || notices[0].Key != NoticeKey("demo", got.LastCheck.UpstreamSHA) ||
		!strings.Contains(notices[0].Text, "upstream/main") || !strings.Contains(notices[0].Text, "3개") {
		t.Fatalf("notices = %+v, want one for the upstream commit", notices)
	}

	// The same upstream commit is not told twice.
	fx.checkNow(t)
	if n := len(fx.notices(t)); n != 1 {
		t.Fatalf("notices after the same check = %d, want 1", n)
	}
	// A new one is.
	fx.git.upstreamCommits(1)
	fx.checkNow(t)
	if n := len(fx.notices(t)); n != 2 {
		t.Fatalf("notices after a new upstream commit = %d, want 2", n)
	}
	if n := fx.tasks.creates(); n != 0 {
		t.Fatalf("tasks created = %d, want 0", n)
	}
}

func TestCheckNowCountsTheFilesBothSidesChanged(t *testing.T) {
	fx := newFixture(t)
	fx.put(t, settings(1000, 2))
	fx.git.upstreamCommits(2, "shared.txt", "docs/a.md")
	fx.git.forkCommit("shared.txt", "fork.txt")
	got := fx.checkNow(t)
	if got.LastCheck.OverlapFiles != 1 || got.LastCheck.Outcome != domain.LadoUpstreamNotified {
		t.Fatalf("check = %+v, want 1 overlapping file under the threshold", got.LastCheck)
	}

	fx.git.forkCommit("docs/a.md")
	got = fx.checkNow(t)
	if got.LastCheck.OverlapFiles != 2 || got.LastCheck.Outcome != domain.LadoUpstreamIssueCreated {
		t.Fatalf("check = %+v, want 2 overlapping files creating the issue", got.LastCheck)
	}
	in := fx.tasks.inputs[0]
	if strings.Join(in.Issue.OverlapFiles, ",") != "docs/a.md,shared.txt" || in.Issue.NewCommits != 2 ||
		in.Issue.UpstreamSHA != got.LastCheck.UpstreamSHA || in.Issue.BaseSHA != got.LastCheck.BaseSHA ||
		in.Issue.BaseRef != "origin/main" || in.Issue.MergeBase == "" || in.Issue.RemoteURL != fx.git.up ||
		in.ProjectID != "demo" || in.Language != domain.LadoResponseLanguageKorean {
		t.Fatalf("issue input = %+v", in)
	}
}

func TestCheckNowOverThresholdCreatesOneSyncTaskUntilItCloses(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()
	fx.put(t, settings(2, 0))
	fx.git.upstreamCommits(3)
	got := fx.checkNow(t)
	if got.LastCheck.Outcome != domain.LadoUpstreamIssueCreated || got.SyncTaskID != "lado-task-1" || got.SyncIssueRef != "github:acme/demo#1" {
		t.Fatalf("after the first check: %+v / %+v, want the task created and kept", got, got.LastCheck)
	}
	if n := fx.tasks.creates(); n != 1 {
		t.Fatalf("tasks created = %d, want 1", n)
	}
	if n := len(fx.notices(t)); n != 0 {
		t.Fatalf("notices = %d, want none when the issue was created", n)
	}

	// Over the threshold again while the task is open: one notice, no task.
	fx.git.upstreamCommits(1)
	got = fx.checkNow(t)
	if got.LastCheck.Outcome != domain.LadoUpstreamOpenTask || fx.tasks.creates() != 1 {
		t.Fatalf("open task: %+v, creates %d", got.LastCheck, fx.tasks.creates())
	}
	if notices := fx.notices(t); len(notices) != 1 || !strings.Contains(notices[0].Text, "github:acme/demo#1") {
		t.Fatalf("notices = %+v, want one naming the open task", notices)
	}

	// A check under the threshold only notifies and keeps the task.
	in := settings(1000, 0)
	fx.put(t, in)
	fx.git.upstreamCommits(1)
	got = fx.checkNow(t)
	if got.LastCheck.Outcome != domain.LadoUpstreamNotified || got.SyncTaskID != "lado-task-1" {
		t.Fatalf("under the threshold: %+v / %+v, want notified and the task kept", got.LastCheck, got)
	}
	fx.put(t, settings(2, 0))
	got = fx.checkNow(t)
	if got.LastCheck.Outcome != domain.LadoUpstreamOpenTask || fx.tasks.creates() != 1 {
		t.Fatalf("over the threshold again: %+v, creates %d; want the open task kept", got.LastCheck, fx.tasks.creates())
	}

	// Once the task is closed unmerged, the next check creates a new one.
	fx.tasks.closeUnmerged("lado-task-1")
	got = fx.checkNow(t)
	if got.LastCheck.Outcome != domain.LadoUpstreamIssueCreated || fx.tasks.creates() != 2 || got.SyncTaskID != "lado-task-2" {
		t.Fatalf("after closing: %+v / %+v, creates %d", got.LastCheck, got, fx.tasks.creates())
	}
	stored, err := fx.store.LadoUpstreamSync(ctx, "demo")
	if err != nil || stored.SyncTaskID != "lado-task-2" || stored.SyncIssueRef != "github:acme/demo#2" {
		t.Fatalf("stored = %+v, %v", stored, err)
	}
}

func TestCheckNowKeepsAnUnconfirmedTask(t *testing.T) {
	fx := newFixture(t)
	fx.put(t, settings(1, 0))
	fx.tasks.createErr = apierr.Unavailable("LADO_ISSUE_CREATE_UNCONFIRMED", "LADO could not confirm whether the issue was created")
	fx.git.upstreamCommits(1)
	got := fx.checkNow(t)
	if got.SyncTaskID != "lado-task-1" || got.SyncIssueRef != "" || got.LastCheck.Outcome != domain.LadoUpstreamIssueCreated ||
		!strings.Contains(got.LastCheck.Error, "could not confirm") {
		t.Fatalf("got %+v / %+v, want the pending task kept with the error", got, got.LastCheck)
	}

	// The next check does not create a second issue.
	fx.tasks.createErr = nil
	fx.git.upstreamCommits(1)
	got = fx.checkNow(t)
	if fx.tasks.creates() != 1 || got.LastCheck.Outcome != domain.LadoUpstreamOpenTask {
		t.Fatalf("recheck: creates %d, %+v; want none created", fx.tasks.creates(), got.LastCheck)
	}

	// Once LADO links the issue, the setting keeps it.
	fx.tasks.mu.Lock()
	task := fx.tasks.tasks["lado-task-1"]
	task.IssueRef = "github:acme/demo#7"
	fx.tasks.tasks["lado-task-1"] = task
	fx.tasks.mu.Unlock()
	fx.git.upstreamCommits(1)
	got = fx.checkNow(t)
	if got.SyncIssueRef != "github:acme/demo#7" || fx.tasks.creates() != 1 {
		t.Fatalf("after the link: %+v, creates %d", got, fx.tasks.creates())
	}
}

func TestCheckNowRecordsAFailedCreation(t *testing.T) {
	fx := newFixture(t)
	fx.put(t, settings(1, 0))
	fx.tasks.createErr = apierr.Conflict("LADO_MODE_OFF", "This project is not in LADO mode.", nil)
	fx.tasks.noTask = true
	fx.git.upstreamCommits(1)
	_, err := fx.svc.CheckNow(context.Background(), "demo")
	if code, _ := apiError(err); code != CodeFailed {
		t.Fatalf("err = %v, want %s", err, CodeFailed)
	}
	got, _ := fx.svc.Get(context.Background(), "demo")
	if got.LastCheck == nil || got.LastCheck.Outcome != domain.LadoUpstreamCheckError || got.SyncTaskID != "" ||
		!strings.Contains(got.LastCheck.Error, "LADO mode") {
		t.Fatalf("got %+v / %+v, want the failure recorded", got, got.LastCheck)
	}
}

func TestCheckNowFailsWhenTheRemoteURLChanged(t *testing.T) {
	fx := newFixture(t)
	fx.put(t, settings(200, 0))
	gitIn(t, fx.git.project, "remote", "set-url", "upstream", fx.git.forkWork)
	_, err := fx.svc.CheckNow(context.Background(), "demo")
	if code, _ := apiError(err); code != CodeFailed || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("err = %v, want %s about the changed URL", err, CodeFailed)
	}
	got, _ := fx.svc.Get(context.Background(), "demo")
	if got.LastCheck == nil || got.LastCheck.Outcome != domain.LadoUpstreamCheckError {
		t.Fatalf("last check = %+v, want error", got.LastCheck)
	}
	if fx.tasks.creates() != 0 || len(fx.notices(t)) != 0 {
		t.Fatal("a failed check created or told something")
	}
}

func TestCheckNowNeedsAnUpstream(t *testing.T) {
	fx := newFixture(t)
	_, err := fx.svc.CheckNow(context.Background(), "demo")
	if code, field := apiError(err); code != CodeInvalid || field != "remote" {
		t.Fatalf("err = %v, want %s field remote", err, CodeInvalid)
	}
}

func TestDue(t *testing.T) {
	on := settings(200, 0)
	on.IntervalDays = 2
	checked := func(at time.Time, outcome domain.LadoUpstreamCheckOutcome) domain.LadoUpstreamSync {
		s := on
		s.LastCheck = &domain.LadoUpstreamCheck{At: at, Outcome: outcome}
		return s
	}
	off := on
	off.CheckEnabled = false
	noRemote := on
	noRemote.Remote = ""
	for _, tc := range []struct {
		name string
		s    domain.LadoUpstreamSync
		want bool
	}{
		{"never checked", on, true},
		{"check off", off, false},
		{"no remote", noRemote, false},
		{"within the interval", checked(epoch.Add(-47*time.Hour), domain.LadoUpstreamNotified), false},
		{"interval passed", checked(epoch.Add(-48*time.Hour), domain.LadoUpstreamUpToDate), true},
		{"error, before the retry", checked(epoch.Add(-5*time.Hour), domain.LadoUpstreamCheckError), false},
		{"error, retry due", checked(epoch.Add(-6*time.Hour), domain.LadoUpstreamCheckError), true},
	} {
		if got := Due(tc.s, epoch, 6*time.Hour); got != tc.want {
			t.Errorf("%s: Due = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestLoopChecksDueLADOProjectsAndStops(t *testing.T) {
	fx := newFixture(t)
	ctx := context.Background()
	// "aaa" is listed before "demo" and is not in LADO mode: the loop passes
	// it by.
	if err := fx.store.UpsertProject(ctx, domain.ProjectRecord{ID: "aaa", Path: t.TempDir(), RepoOriginURL: "https://example.com/a/b.git", RegisteredAt: epoch}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	other := settings(1, 0)
	other.ProjectID, other.RemoteURL = "aaa", "https://example.com/up/b.git"
	if _, err := fx.store.SetLadoUpstreamSync(ctx, other, domain.LadoAuditEvent{
		At: epoch, Actor: "test", Action: domain.LadoAuditUpstreamSyncChanged, SubjectKind: "project", SubjectID: "aaa", Payload: []byte(`{}`),
	}); err != nil {
		t.Fatalf("seed settings: %v", err)
	}
	fx.put(t, settings(1, 0))
	fx.git.upstreamCommits(1)

	fx.svc.firstRun = time.Hour
	runCtx, cancel := context.WithCancel(ctx)
	fx.svc.Start(runCtx)
	fx.svc.Kick()
	deadline := time.Now().Add(30 * time.Second)
	var got domain.LadoUpstreamSync
	for {
		var err error
		if got, err = fx.store.LadoUpstreamSync(ctx, "demo"); err == nil && got.LastCheck != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the loop did not check the due project")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got.LastCheck.Outcome != domain.LadoUpstreamIssueCreated || fx.tasks.creates() != 1 {
		t.Fatalf("loop check = %+v, creates %d", got.LastCheck, fx.tasks.creates())
	}
	if aaa, _ := fx.store.LadoUpstreamSync(ctx, "aaa"); aaa.LastCheck != nil {
		t.Fatalf("the loop checked a project outside LADO mode: %+v", aaa.LastCheck)
	}

	// The check is not due again until its interval passes.
	fx.svc.Kick()
	time.Sleep(200 * time.Millisecond)
	if again, _ := fx.store.LadoUpstreamSync(ctx, "demo"); !again.LastCheck.At.Equal(got.LastCheck.At) {
		t.Fatalf("the loop checked again before the interval: %v", again.LastCheck.At)
	}

	cancel()
	done := make(chan struct{})
	go func() { fx.svc.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Wait did not return after the context ended")
	}
}
