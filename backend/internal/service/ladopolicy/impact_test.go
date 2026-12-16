package ladopolicy

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// countingBlobs counts the reads of each pinned plan; onGet, when set, runs
// before each read.
type countingBlobs struct {
	*fakeBlobs
	mu    sync.Mutex
	gets  map[string]int
	onGet func(sum string)
}

func (b *countingBlobs) Get(sum string, limit int64) ([]byte, error) {
	b.mu.Lock()
	b.gets[sum]++
	onGet := b.onGet
	b.mu.Unlock()
	if onGet != nil {
		onGet(sum)
	}
	return b.fakeBlobs.Get(sum, limit)
}

func (b *countingBlobs) count(sum string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.gets[sum]
}

func (b *countingBlobs) reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.gets = map[string]int{}
}

// countingSetup resolves no local setup, as the fixture's approvals do
// without a SetupSource, and counts the reads of each task; a project's
// reads count under "".
type countingSetup struct {
	mu    sync.Mutex
	reads map[domain.LadoTaskID]int
}

func (c *countingSetup) EffectiveSetup(_ context.Context, in SetupScope) (SetupResolution, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reads[in.TaskID]++
	return SetupResolution{}, nil
}

func (c *countingSetup) count(id domain.LadoTaskID) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reads[id]
}

func (c *countingSetup) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reads = map[domain.LadoTaskID]int{}
}

// liveCountingStore counts the reads of the live tasks.
type liveCountingStore struct {
	Store
	mu    sync.Mutex
	lives int
}

func (c *liveCountingStore) ListLiveLadoTasks(ctx context.Context) ([]domain.LadoTask, error) {
	c.mu.Lock()
	c.lives++
	c.mu.Unlock()
	return c.Store.ListLiveLadoTasks(ctx)
}

func (c *liveCountingStore) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lives
}

// logRecord is one log line with its task or revision attribute.
type logRecord struct {
	level   slog.Level
	msg     string
	subject string
}

// logRecorder keeps every log line, Debug ones too.
type logRecorder struct {
	mu      *sync.Mutex
	records *[]logRecord
}

func newLogRecorder() logRecorder {
	return logRecorder{mu: &sync.Mutex{}, records: &[]logRecord{}}
}

func (r logRecorder) Enabled(context.Context, slog.Level) bool { return true }

func (r logRecorder) Handle(_ context.Context, rec slog.Record) error {
	line := logRecord{level: rec.Level, msg: rec.Message}
	rec.Attrs(func(a slog.Attr) bool {
		if a.Key == "task" || a.Key == "revision" {
			line.subject = a.Value.String()
		}
		return true
	})
	r.mu.Lock()
	*r.records = append(*r.records, line)
	r.mu.Unlock()
	return nil
}

func (r logRecorder) WithAttrs([]slog.Attr) slog.Handler { return r }
func (r logRecorder) WithGroup(string) slog.Handler      { return r }

// count is the lines at level whose message starts with prefix and whose
// subject is subject.
func (r logRecorder) count(level slog.Level, prefix, subject string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, line := range *r.records {
		if line.level == level && strings.HasPrefix(line.msg, prefix) && line.subject == subject {
			n++
		}
	}
	return n
}

// about is every line about subject.
func (r logRecorder) about(subject string) []logRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []logRecord
	for _, line := range *r.records {
		if line.subject == subject {
			out = append(out, line)
		}
	}
	return out
}

const leftOut = "LADO left a task out of a change's impact"

// impactScenario is a demo project whose live tasks are mostly finished,
// as a long-used LADO has them: closed issues, a running and a completed
// worker, and a few tasks whose approval waits for its worker.
type impactScenario struct {
	fx   *serviceFixture
	rule domain.LadoRule
	// waiting are the tasks a change reaches, in the order the store lists
	// them; unreadable waits too, but its pinned plan is gone.
	waiting    []domain.LadoTaskID
	unreadable domain.LadoTask
	// finished are the tasks no change reaches.
	finished []domain.LadoTask
	// byState is one task of each state the scenario has.
	byState map[domain.LadoTaskState]domain.LadoTask
}

// newImpactScenario approves closed+11 tasks of demo under a user rule that
// is on: closed of them with the issue closed after the approval, and every
// tenth of those with its pinned plan deleted.
func newImpactScenario(t *testing.T, closed int) *impactScenario {
	t.Helper()
	fx := newServiceFixture(t)
	ctx := context.Background()
	sc := &impactScenario{fx: fx, rule: fx.userRule(t, true), byState: map[domain.LadoTaskState]domain.LadoTask{}}
	// Leases and executions are judged against the wall clock.
	now := time.Now().UTC()
	tokens := 0
	approveAndClaim := func(t *testing.T) (domain.LadoTask, string) {
		t.Helper()
		task, rev := fx.plan(t, fx.task(t, "claude-code"), domain.PermissionModeAuto)
		task, _ = fx.approve(t, task, rev)
		claimed, err := fx.store.ClaimLadoQueueEntries(ctx, now, now.Add(time.Hour), 1, nil, func() string {
			tokens++
			return fmt.Sprintf("token-%d", tokens)
		})
		if err != nil || len(claimed) != 1 || claimed[0].ID != queueEntryOf(rev) {
			t.Fatalf("ClaimLadoQueueEntries = %+v, %v; want %s", claimed, err, queueEntryOf(rev))
		}
		return task, claimed[0].LeaseToken
	}
	run := func(t *testing.T, task domain.LadoTask, token string) domain.SessionID {
		t.Helper()
		session, err := fx.store.CreateSession(ctx, domain.SessionRecord{
			ProjectID: "demo", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		if err := fx.store.LinkLadoExecution(ctx, task.Queue.ID, token, domain.LadoExecution{SessionID: session.ID, StartedAt: now}); err != nil {
			t.Fatalf("LinkLadoExecution: %v", err)
		}
		return session.ID
	}
	mark := func(t *testing.T, what string, ok bool, err error) {
		t.Helper()
		if err != nil || !ok {
			t.Fatalf("%s = %v, %v", what, ok, err)
		}
	}
	unpin := func(task domain.LadoTask) {
		fx.blobs.mu.Lock()
		delete(fx.blobs.data, task.Plan.Latest.SHA256)
		fx.blobs.mu.Unlock()
	}

	dispatching, _ := approveAndClaim(t)
	failed, token := approveAndClaim(t)
	ok, err := fx.store.FailLadoQueueEntry(ctx, failed.Queue.ID, token, "spawn failed", now)
	mark(t, "FailLadoQueueEntry", ok, err)
	blocked, token := approveAndClaim(t)
	ok, err = fx.store.MarkLadoQueueEntryBlocked(ctx, blocked.Queue.ID, token, domain.LadoBlockedBaseRefMismatch)
	mark(t, "MarkLadoQueueEntryBlocked", ok, err)
	edited, token := approveAndClaim(t)
	ok, err = fx.store.MarkLadoQueueEntryReviewRequired(ctx, edited.Queue.ID, token, domain.LadoReviewIssueEdited)
	mark(t, "MarkLadoQueueEntryReviewRequired", ok, err)
	running, token := approveAndClaim(t)
	run(t, running, token)
	unpin(running)
	completed, token := approveAndClaim(t)
	if err := fx.store.WritePR(ctx, domain.PullRequest{
		URL: "https://github.com/acme/demo/pull/7", SessionID: run(t, completed, token), Number: 7, Merged: true, UpdatedAt: now,
	}, nil, nil); err != nil {
		t.Fatalf("WritePR: %v", err)
	}
	sc.finished = append(sc.finished, running, completed)
	for i := range closed {
		task := fx.approvedTask(t, "claude-code")
		issue := task.Issue
		issue.State = domain.IssueDone
		if err := fx.store.ObserveLadoTaskIssue(ctx, task.ID, issue, fx.now); err != nil {
			t.Fatalf("ObserveLadoTaskIssue: %v", err)
		}
		if i%10 == 0 {
			unpin(task)
		}
		sc.finished = append(sc.finished, task)
	}
	queued := []domain.LadoTask{fx.approvedTask(t, "claude-code"), fx.approvedTask(t, "claude-code"), fx.approvedTask(t, "claude-code")}
	sc.unreadable = fx.approvedTask(t, "claude-code")
	unpin(sc.unreadable)

	for _, task := range []domain.LadoTask{dispatching, failed, blocked, edited, queued[0], queued[1], queued[2]} {
		sc.waiting = append(sc.waiting, task.ID)
	}
	// The store lists a project's tasks of one time by id.
	slices.Sort(sc.waiting)
	wantStates := map[domain.LadoTaskState]domain.LadoTask{
		domain.LadoTaskDispatching: dispatching, domain.LadoTaskFailed: failed, domain.LadoTaskBlocked: blocked,
		domain.LadoTaskReviewRequired: edited, domain.LadoTaskRunning: running, domain.LadoTaskCompleted: completed,
		domain.LadoTaskQueued: queued[0], domain.LadoTaskClosedUnmerged: sc.finished[2],
	}
	for want, task := range wantStates {
		got := fx.reload(t, task.ID)
		if got.State() != want {
			t.Fatalf("%s state = %q (%s), want %q", task.ID, got.State(), got.StateReason(), want)
		}
		sc.byState[want] = got
	}
	for i, task := range sc.finished {
		sc.finished[i] = fx.reload(t, task.ID)
		if got := sc.finished[i].State(); i >= 2 && got != domain.LadoTaskClosedUnmerged {
			t.Fatalf("%s state = %q, want closed_unmerged", task.ID, got)
		}
	}
	return sc
}

// measured is a new Service on the scenario's store, with no ceiling read
// yet, that counts what it reads and keeps what it logs.
type measured struct {
	svc   *Service
	blobs *countingBlobs
	setup *countingSetup
	store *liveCountingStore
	log   logRecorder
}

func (sc *impactScenario) measured() *measured {
	m := &measured{
		blobs: &countingBlobs{fakeBlobs: sc.fx.blobs, gets: map[string]int{}},
		setup: &countingSetup{reads: map[domain.LadoTaskID]int{}},
		store: &liveCountingStore{Store: sc.fx.store},
		log:   newLogRecorder(),
	}
	ids := 1000
	m.svc = New(Deps{
		Store:    m.store,
		Projects: sc.fx.store,
		Blobs:    m.blobs,
		AOBuild:  sc.fx.svc.deps.AOBuild,
		Setup:    m.setup,
		Clock:    func() time.Time { return sc.fx.now },
		NewID: func() string {
			ids++
			return fmt.Sprint(ids)
		},
		Log: slog.New(m.log),
	})
	return m
}

// readNothingFinished fails when m read a finished task's pinned plan or
// local setup.
func (sc *impactScenario) readNothingFinished(t *testing.T, m *measured, what string) {
	t.Helper()
	for _, task := range sc.finished {
		if n, s := m.blobs.count(task.Plan.Latest.SHA256), m.setup.count(task.ID); n != 0 || s != 0 {
			t.Fatalf("%s read the finished task %s (%s): pinned plan %d times, local setup %d times, want none",
				what, task.ID, task.State(), n, s)
		}
	}
}

func impactIDs(impact Impact) []domain.LadoTaskID {
	ids := []domain.LadoTaskID{}
	for _, task := range impact.Tasks {
		ids = append(ids, task.ID)
	}
	return ids
}

// proposalInputs are 2n dry runs of new rules, as the rule proposal list
// makes for n add proposals: each in demo and at Global.
func proposalInputs(n int, memo *ImpactMemo) []CreateInput {
	var ins []CreateInput
	for i := range n {
		for _, scope := range []domain.LadoRuleScope{domain.LadoScopeProject, domain.LadoScopeGlobal} {
			in := CreateInput{
				Name: fmt.Sprintf("Proposal %d", i), Category: "git", Instruction: fmt.Sprintf("Do thing %d.", i),
				Scope: scope, On: true, DryRun: true, ImpactMemo: memo,
			}
			if scope == domain.LadoScopeProject {
				in.ScopeID = "demo"
			}
			ins = append(ins, in)
		}
	}
	return ins
}

// The rule proposal list's dry runs read only the tasks whose approval waits
// for its worker, and with one memo read them and the live tasks once, with
// the same impact as without it (issue #173).
func TestImpactReadsOnlyWaitingTasks(t *testing.T) {
	sc := newImpactScenario(t, 300)
	ctx := context.Background()
	m := sc.measured()
	const n = 5
	memo := NewImpactMemo()
	ins := proposalInputs(n, memo)

	start := time.Now()
	var got []Impact
	for _, in := range ins {
		result, err := m.svc.Create(ctx, in)
		if err != nil || result.Applied {
			t.Fatalf("Create dry run = (%+v, %v)", result, err)
		}
		got = append(got, result.Impact)
	}
	t.Logf("%d dry runs over %d live tasks with one memo took %v", len(ins), len(sc.finished)+len(sc.waiting)+1, time.Since(start))

	sc.readNothingFinished(t, m, "the dry runs")
	if lives := m.store.count(); lives != 1 {
		t.Fatalf("%d dry runs with one memo listed the live tasks %d times, want once", len(ins), lives)
	}
	for _, id := range sc.waiting {
		if reads := m.setup.count(id); reads != 1 {
			t.Fatalf("the dry runs read the local setup of waiting task %s %d times, want once", id, reads)
		}
	}
	if reads := m.setup.count(sc.unreadable.ID); reads != 0 {
		t.Fatalf("the dry runs read the local setup of %s, whose pinned plan is gone, %d times", sc.unreadable.ID, reads)
	}
	for i, impact := range got {
		if ids := impactIDs(impact); !slices.Equal(ids, sc.waiting) {
			t.Fatalf("dry run %d (%s) reached tasks %v, want the waiting ones %v", i, ins[i].Scope, ids, sc.waiting)
		}
	}

	// Without the memo, each dry run reads afresh to the same impact.
	start = time.Now()
	for i, in := range proposalInputs(n, nil) {
		result, err := m.svc.Create(ctx, in)
		if err != nil {
			t.Fatalf("Create dry run without a memo: %v", err)
		}
		if !reflect.DeepEqual(result.Impact, got[i]) {
			t.Fatalf("dry run %d without a memo = %+v, want %+v as with it", i, result.Impact, got[i])
		}
	}
	t.Logf("%d dry runs without a memo took %v", len(ins), time.Since(start))
	if lives := m.store.count(); lives != 1+len(ins) {
		t.Fatalf("dry runs without a memo listed the live tasks %d times in all, want %d", lives, 1+len(ins))
	}
	sc.readNothingFinished(t, m, "the dry runs without a memo")

	// A rule edit's dry run and a setup change's impact read no finished
	// task either.
	m.blobs.reset()
	m.setup.reset()
	instruction := "Run every test before each commit."
	edit, err := m.svc.Update(ctx, sc.rule.ID, UpdateInput{BaseVersion: sc.rule.Version.Number, Instruction: &instruction, DryRun: true})
	if err != nil {
		t.Fatalf("Update dry run: %v", err)
	}
	if ids := impactIDs(edit.Impact); !slices.Equal(ids, sc.waiting) {
		t.Fatalf("the rule edit reached tasks %v, want %v", ids, sc.waiting)
	}
	sc.readNothingFinished(t, m, "the rule edit's dry run")
	if _, err := m.svc.ImpactOfSetupChange(ctx, SetupChange{}); err != nil {
		t.Fatalf("ImpactOfSetupChange: %v", err)
	}
	sc.readNothingFinished(t, m, "the setup change's impact")
}

// A task whose pinned plan stays missing warns once over many requests; a
// cancelled request does not take that warning, and a finished task logs
// nothing.
func TestImpactWarnsOncePerTask(t *testing.T) {
	sc := newImpactScenario(t, 20)
	m := sc.measured()
	unreadable := string(sc.unreadable.ID)
	revision := string(sc.unreadable.Plan.Latest.ID)

	// The request is cancelled as it reads the missing plan.
	cancelled, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.blobs.mu.Lock()
	m.blobs.onGet = func(sum string) {
		if sum == sc.unreadable.Plan.Latest.SHA256 {
			cancel()
		}
	}
	m.blobs.mu.Unlock()
	if _, err := m.svc.ImpactOfSetupChange(cancelled, SetupChange{}); err != nil {
		t.Fatalf("ImpactOfSetupChange: %v", err)
	}
	if warns := m.log.count(slog.LevelWarn, leftOut, unreadable); warns != 0 {
		t.Fatalf("a cancelled request warned %d times of %s", warns, unreadable)
	}
	if debugs := m.log.count(slog.LevelDebug, leftOut, unreadable); debugs != 1 {
		t.Fatalf("a cancelled request logged %d debug lines of %s, want one", debugs, unreadable)
	}
	m.blobs.mu.Lock()
	m.blobs.onGet = nil
	m.blobs.mu.Unlock()

	// Two lists, each with its own memo.
	for range 2 {
		for _, in := range proposalInputs(2, NewImpactMemo()) {
			if _, err := m.svc.Create(context.Background(), in); err != nil {
				t.Fatalf("Create dry run: %v", err)
			}
		}
	}
	if warns := m.log.count(slog.LevelWarn, leftOut, unreadable); warns != 1 {
		t.Fatalf("two lists warned %d times of %s, want once", warns, unreadable)
	}
	if debugs := m.log.count(slog.LevelDebug, leftOut, unreadable); debugs != 2 {
		t.Fatalf("two lists logged %d debug lines of %s after the cancelled one, want one more", debugs, unreadable)
	}
	if warns := m.log.count(slog.LevelWarn, "LADO could not read a pinned plan", revision); warns != 1 {
		t.Fatalf("the pinned plan of %s warned %d times, want once", revision, warns)
	}
	for _, task := range sc.finished {
		if lines := m.log.about(string(task.ID)); len(lines) != 0 {
			t.Fatalf("the finished task %s logged %+v, want nothing", task.ID, lines)
		}
		if lines := m.log.about(string(task.Plan.Latest.ID)); len(lines) != 0 {
			t.Fatalf("the finished task's revision %s logged %+v, want nothing", task.Plan.Latest.ID, lines)
		}
	}
}

// The impact leaves a task out before reading its input when its copy
// without a policy hash does not await dispatch. That holds only while the
// task's state reads the hash through RulesChanged alone: for a task whose
// hash is its snapshot's, as the rules give it when they did not change, the
// state and the filter must not tell the hash and none apart.
func TestDispatchFilterIgnoresPolicyHash(t *testing.T) {
	sc := newImpactScenario(t, 1)
	for _, state := range []domain.LadoTaskState{
		domain.LadoTaskQueued, domain.LadoTaskDispatching, domain.LadoTaskFailed, domain.LadoTaskBlocked,
		domain.LadoTaskReviewRequired, domain.LadoTaskRunning, domain.LadoTaskCompleted, domain.LadoTaskClosedUnmerged,
	} {
		task, ok := sc.byState[state]
		if !ok || task.Plan.Snapshot.SHA256 == "" {
			t.Fatalf("the scenario has no approved %s task", state)
		}
		hashed, bare := task, task
		hashed.Plan.PolicySHA256 = task.Plan.Snapshot.SHA256
		bare.Plan.PolicySHA256 = ""
		if hashed.State() != bare.State() || hashed.StateReason() != bare.StateReason() {
			t.Fatalf("%s: with the hash %s (%s), without %s (%s), want the same", state,
				hashed.State(), hashed.StateReason(), bare.State(), bare.StateReason())
		}
		if awaitsDispatch(hashed) != mayAwaitDispatch(task) || mayAwaitDispatch(hashed) != mayAwaitDispatch(bare) {
			t.Fatalf("%s: awaitsDispatch with the hash %v, the filter %v, want the same", state, awaitsDispatch(hashed), mayAwaitDispatch(task))
		}
	}
}
