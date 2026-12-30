package ladonotify

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

var t0 = time.Date(2026, 10, 28, 9, 0, 0, 0, time.UTC)

// fakeStore is the outbox and the facts, in memory.
type fakeStore struct {
	mu        sync.Mutex
	adds      int
	since     time.Time
	notices   []domain.LadoOrchestratorNotice
	requests  []domain.LadoPlanRequestNoticeFact
	revisions []domain.LadoPlanRevisionNoticeFact
	tasks     map[domain.ProjectID][]domain.LadoTask
	alerts    []domain.LadoAlert
	// alertsSince is the time the last alert read started from.
	alertsSince time.Time
	automations []domain.LadoAutomationFailureNoticeFact
	// automationsSince is the time the last automation failure read
	// started from.
	automationsSince time.Time
}

func (f *fakeStore) LadoNoticeSince(context.Context) (time.Time, error) { return f.since, nil }

func (f *fakeStore) AddLadoOrchestratorNotice(_ context.Context, n domain.LadoOrchestratorNotice) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.adds++
	for _, have := range f.notices {
		if have.Key == n.Key {
			return false, nil
		}
	}
	n.ID = int64(len(f.notices) + 1)
	f.notices = append(f.notices, n)
	return true, nil
}

func (f *fakeStore) ListWaitingLadoOrchestratorNotices(context.Context) ([]domain.LadoOrchestratorNotice, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoOrchestratorNotice
	for _, n := range f.notices {
		if n.SentAt.IsZero() && n.DroppedAt.IsZero() {
			out = append(out, n)
		}
	}
	return out, nil
}

func (f *fakeStore) mark(ids []int64, edit func(*domain.LadoOrchestratorNotice)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.notices {
		if slices.Contains(ids, f.notices[i].ID) {
			edit(&f.notices[i])
		}
	}
}

func (f *fakeStore) MarkLadoOrchestratorNoticesSent(_ context.Context, ids []int64, to domain.SessionID, at time.Time) error {
	f.mark(ids, func(n *domain.LadoOrchestratorNotice) { n.SentAt, n.SentTo = at, to })
	return nil
}

func (f *fakeStore) DropLadoOrchestratorNotices(_ context.Context, ids []int64, at time.Time) error {
	f.mark(ids, func(n *domain.LadoOrchestratorNotice) { n.DroppedAt = at })
	return nil
}

func (f *fakeStore) ListLadoPlanRequestNoticeFacts(context.Context, time.Time) ([]domain.LadoPlanRequestNoticeFact, error) {
	return f.requests, nil
}

func (f *fakeStore) ListLadoPlanRevisionNoticeFacts(context.Context, time.Time) ([]domain.LadoPlanRevisionNoticeFact, error) {
	return f.revisions, nil
}

func (f *fakeStore) ListLadoProjectsWithRunsSince(context.Context, time.Time) ([]domain.ProjectID, error) {
	var out []domain.ProjectID
	for id := range f.tasks {
		out = append(out, id)
	}
	slices.Sort(out)
	return out, nil
}

func (f *fakeStore) ListLadoTasks(_ context.Context, id domain.ProjectID, _ bool) ([]domain.LadoTask, error) {
	return f.tasks[id], nil
}

func (f *fakeStore) ListLadoAlertsSince(_ context.Context, since time.Time) ([]domain.LadoAlert, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.alertsSince = since
	var out []domain.LadoAlert
	for _, a := range f.alerts {
		if !a.CreatedAt.Before(since) {
			out = append(out, a)
		}
	}
	return out, nil
}

func (f *fakeStore) ListLadoAutomationFailureNoticeFacts(_ context.Context, since time.Time) ([]domain.LadoAutomationFailureNoticeFact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.automationsSince = since
	var out []domain.LadoAutomationFailureNoticeFact
	for _, a := range f.automations {
		if !a.FinishedAt.Before(since) {
			out = append(out, a)
		}
	}
	return out, nil
}

func (f *fakeStore) texts(sent bool) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, n := range f.notices {
		if !n.SentAt.IsZero() == sent && n.DroppedAt.IsZero() {
			out = append(out, n.Text)
		}
	}
	return out
}

// fakeOrchestrators is one project's orchestrator, or none.
type fakeOrchestrators struct {
	mu       sync.Mutex
	live     bool
	activity domain.ActivityState
	sent     []string
	asked    int
}

func (f *fakeOrchestrators) Orchestrator(context.Context, domain.ProjectID) (domain.SessionID, domain.ActivityState, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked++
	return "demo-orchestrator-1", f.activity, f.live, nil
}

func (f *fakeOrchestrators) Send(_ context.Context, _ domain.SessionID, message string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, message)
	return nil
}

type fixture struct {
	store *fakeStore
	orch  *fakeOrchestrators
	svc   *Service
	now   time.Time
}

func newFixture() *fixture {
	f := &fixture{store: &fakeStore{since: t0, tasks: map[domain.ProjectID][]domain.LadoTask{}}, orch: &fakeOrchestrators{live: true, activity: domain.ActivityIdle}, now: t0.Add(time.Hour)}
	f.svc = New(Deps{Store: f.store, Orchestrators: f.orch, Clock: func() time.Time { return f.now }, Local: time.UTC, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	return f
}

func (f *fixture) tick(t *testing.T) {
	t.Helper()
	if err := f.svc.Tick(context.Background()); err != nil {
		t.Fatalf("Tick: %v", err)
	}
}

// Each kind of event gives one line, once, and none tells of an event from
// before notices started, of a request to an orchestrator, or of a request
// a newer one replaced.
func TestTickQueuesOneLinePerEvent(t *testing.T) {
	f := newFixture()
	ref := domain.IssueID("github:acme/demo#27")
	f.store.requests = []domain.LadoPlanRequestNoticeFact{
		{ID: "r-1", ProjectID: "demo", IssueRef: ref, Kind: domain.LadoPlanRequestWorker, RequestedAt: t0.Add(time.Minute)},
		{ID: "r-2", ProjectID: "demo", IssueRef: ref, Kind: domain.LadoPlanRequestWorker, RequestedAt: t0.Add(2 * time.Minute), FailedAt: t0.Add(3 * time.Minute), FailureCode: domain.LadoPlanWorkerTimedOut},
		{ID: "r-3", ProjectID: "demo", IssueRef: ref, Kind: domain.LadoPlanRequestWorker, RequestedAt: t0.Add(-time.Hour), FailedAt: t0.Add(4 * time.Minute), FailureCode: domain.LadoPlanRequestReplaced},
		{ID: "r-4", ProjectID: "demo", IssueRef: ref, Kind: domain.LadoPlanRequestOrchestrator, RequestedAt: t0.Add(5 * time.Minute)},
	}
	f.store.revisions = []domain.LadoPlanRevisionNoticeFact{{TaskID: "lado-task-1", ProjectID: "demo", IssueRef: ref, Number: 2, CreatedAt: t0.Add(6 * time.Minute)}}
	f.store.tasks["demo"] = []domain.LadoTask{
		{ID: "lado-task-1", ProjectID: "demo", IssueRef: ref, Execution: domain.LadoExecution{
			SessionID: "demo-9", StartedAt: t0.Add(7 * time.Minute), PR: domain.LadoExecutionPR{URL: "https://github.com/acme/demo/pull/41", Merged: true},
		}},
		{ID: "lado-task-2", ProjectID: "demo", IssueRef: "github:acme/demo#28", Execution: domain.LadoExecution{
			SessionID: "demo-10", StartedAt: t0.Add(8 * time.Minute), SessionTerminated: true,
		}},
		{ID: "lado-task-3", ProjectID: "demo", IssueRef: "github:acme/demo#29", Queue: domain.LadoQueueEntry{ID: "q-1", FailedAt: t0.Add(9 * time.Minute)}},
		{ID: "lado-task-4", ProjectID: "demo", IssueRef: "github:acme/demo#30", Execution: domain.LadoExecution{SessionID: "demo-old", StartedAt: t0.Add(-time.Hour)}},
	}
	f.orch.live = false
	f.tick(t)
	adds := f.store.adds
	// The next tick reads the same facts and writes nothing.
	f.tick(t)
	if f.store.adds != adds {
		t.Fatalf("the second tick wrote %d notices again", f.store.adds-adds)
	}
	got := f.store.texts(false)
	want := []string{
		"LADO 알림: #27 계획 요청 접수 — 계획 워커가 씁니다",
		"LADO 알림: #27 계획 요청 접수 — 계획 워커가 씁니다",
		"LADO 알림: #27 계획 실패: 시간 초과",
		"LADO 알림: #27 계획 리비전 2 — 칸반에서 확인",
		"LADO 알림: #27 실행 시작",
		"LADO 알림: #27 PR #41 열림",
		"LADO 알림: #27 완료",
		"LADO 알림: #28 실행 시작",
		"LADO 알림: #28 실행 실패: PR 없이 끝남",
		"LADO 알림: #29 실행 실패: 워커를 띄우지 못함",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("notices =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Without a live orchestrator nothing goes, and none is started.
	f.now = f.now.Add(quietFor)
	f.tick(t)
	if f.orch.asked != 1 || len(f.orch.sent) != 0 || len(f.store.texts(false)) != len(want) {
		t.Fatalf("asked %d, sent %d; want the orchestrator looked up once and the notices kept", f.orch.asked, len(f.orch.sent))
	}
}

// Notices wait while the orchestrator works and go together, in one message
// of their lines only, once it is idle and no new one came for a while.
func TestNoticesWaitForAnIdleOrchestratorAndGoTogether(t *testing.T) {
	f := newFixture()
	ref := domain.IssueID("github:acme/demo#27")
	f.store.requests = []domain.LadoPlanRequestNoticeFact{{ID: "r-1", ProjectID: "demo", IssueRef: ref, Kind: domain.LadoPlanRequestWorker, RequestedAt: t0.Add(time.Minute)}}
	f.store.revisions = []domain.LadoPlanRevisionNoticeFact{{TaskID: "lado-task-1", ProjectID: "demo", IssueRef: ref, Number: 1, CreatedAt: t0.Add(2 * time.Minute)}}
	f.orch.activity = domain.ActivityActive
	f.tick(t)
	f.now = f.now.Add(time.Minute)
	f.tick(t)
	if len(f.orch.sent) != 0 {
		t.Fatalf("sent %q while the orchestrator works", f.orch.sent)
	}
	f.orch.activity = domain.ActivityIdle
	f.tick(t)
	if len(f.orch.sent) != 1 || f.orch.sent[0] != "LADO 알림: #27 계획 요청 접수 — 계획 워커가 씁니다\nLADO 알림: #27 계획 리비전 1 — 칸반에서 확인" {
		t.Fatalf("sent = %q", f.orch.sent)
	}
	if len(f.store.texts(true)) != 2 {
		t.Fatal("the sent notices are not marked")
	}
	f.tick(t)
	if len(f.orch.sent) != 1 {
		t.Fatal("notices went twice")
	}

	// A fresh notice waits for a quiet moment, so a burst goes together.
	f.store.revisions = append(f.store.revisions, domain.LadoPlanRevisionNoticeFact{TaskID: "lado-task-1", ProjectID: "demo", IssueRef: ref, Number: 2, CreatedAt: f.now})
	f.tick(t)
	if len(f.orch.sent) != 1 {
		t.Fatal("a fresh notice went at once")
	}
	f.now = f.now.Add(quietFor)
	f.tick(t)
	if len(f.orch.sent) != 2 || f.orch.sent[1] != "LADO 알림: #27 계획 리비전 2 — 칸반에서 확인" {
		t.Fatalf("sent = %q", f.orch.sent)
	}
}

// Without an orchestrator, notices wait a day at most, and only the newest
// twenty of a project.
func TestNoticesNobodyTakesAreDropped(t *testing.T) {
	f := newFixture()
	f.orch.live = false
	for i := range 25 {
		f.store.requests = append(f.store.requests, domain.LadoPlanRequestNoticeFact{
			ID: domain.LadoPlanRequestID("r-" + string(rune('a'+i))), ProjectID: "demo", IssueRef: domain.IssueID("github:acme/demo#" + string(rune('1'+i%9))),
			Kind: domain.LadoPlanRequestWorker, RequestedAt: t0.Add(time.Duration(i) * time.Minute),
		})
	}
	f.tick(t)
	if waiting := f.store.texts(false); len(waiting) != domain.LadoNoticeMaxPending {
		t.Fatalf("%d notices wait, want %d", len(waiting), domain.LadoNoticeMaxPending)
	}
	f.now = f.now.Add(domain.LadoNoticeKeep + time.Minute)
	f.tick(t)
	if waiting := f.store.texts(false); len(waiting) != 0 {
		t.Fatalf("%d notices still wait after a day", len(waiting))
	}
	f.orch.live = true
	f.tick(t)
	if len(f.orch.sent) != 0 {
		t.Fatalf("dropped notices were sent: %q", f.orch.sent)
	}
}

// Each new watch alert row becomes one notice of its one line, once; a
// notice for it is never queued again, and an alert older than a day is not
// read.
func TestTickMovesWatchAlertsToTheOutboxOnce(t *testing.T) {
	f := newFixture()
	f.orch.live = false
	f.now = t0.Add(48 * time.Hour)
	ref := domain.IssueID("github:acme/demo#42")
	f.store.alerts = []domain.LadoAlert{
		{ID: 1, TaskID: "lado-task-1", ProjectID: "demo", IssueRef: ref, Kind: domain.LadoAlertTaskCost, Level: 1, Value: 120_00, Threshold: 100_00, CreatedAt: f.now.Add(-time.Minute)},
		{ID: 2, TaskID: "lado-task-1", SessionID: "demo-7", ProjectID: "demo", IssueRef: ref, Kind: domain.LadoAlertSessionCompactions, Level: 1, Value: 3, Threshold: 3, CreatedAt: f.now.Add(-time.Minute)},
		{ID: 3, TaskID: "lado-task-1", ProjectID: "demo", IssueRef: ref, Kind: domain.LadoAlertTaskCost, Level: 1, CreatedAt: f.now.Add(-30 * time.Hour)},
	}
	f.tick(t)
	if want := f.now.Add(-domain.LadoNoticeKeep); !f.store.alertsSince.Equal(want) {
		t.Fatalf("alerts read from %v, want %v", f.store.alertsSince, want)
	}
	adds := f.store.adds
	f.tick(t)
	if f.store.adds != adds {
		t.Fatalf("the second tick queued %d alert notices again", f.store.adds-adds)
	}
	got := f.store.texts(false)
	want := []string{
		"LADO 알림: #42 작업 비용 추정 $120.00, 기준 $100.00 넘음",
		"LADO 알림: #42 세션 demo-7 compact 3번(기준 3번) — 파트를 다시 쪼갤지 확인하세요",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("notices =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, n := range f.store.notices {
		if n.ProjectID != "demo" || !strings.HasPrefix(n.Key, "alert:") {
			t.Fatalf("notice %+v, want project demo and an alert key", n)
		}
	}
}

// A failed automation run of a project in LADO mode becomes one line to its
// orchestrator, with the automation's name and the run's reason, once; a
// failure older than a day is not read (#135).
func TestTickTellsFailedAutomationRunsOnce(t *testing.T) {
	f := newFixture()
	f.now = t0.Add(48 * time.Hour)
	f.store.automations = []domain.LadoAutomationFailureNoticeFact{
		{RunID: "automation-run-1", AutomationID: "automation-1", AutomationName: "아침 점검", ProjectID: "demo",
			ErrorMessage: "LADO_AUTOMATION_REFUSED (writes): This project is in LADO mode.", FinishedAt: f.now.Add(-time.Minute)},
		{RunID: "automation-run-0", AutomationID: "automation-1", AutomationName: "아침 점검", ProjectID: "demo",
			ErrorMessage: "old", FinishedAt: f.now.Add(-30 * time.Hour)},
	}
	f.tick(t)
	if want := f.now.Add(-domain.LadoNoticeKeep); !f.store.automationsSince.Equal(want) {
		t.Fatalf("automation failures read from %v, want %v", f.store.automationsSince, want)
	}
	adds := f.store.adds
	f.tick(t)
	if f.store.adds != adds {
		t.Fatalf("the second tick queued %d automation notices again", f.store.adds-adds)
	}
	if len(f.store.notices) != 1 {
		t.Fatalf("notices = %+v, want one", f.store.notices)
	}
	n := f.store.notices[0]
	want := domain.LadoNoticeAutomationFailedIn(domain.LadoResponseLanguageKorean, "아침 점검", "LADO_AUTOMATION_REFUSED (writes): This project is in LADO mode.")
	if n.ProjectID != "demo" || n.Key != "automation_failed:automation-run-1" || n.Text != want {
		t.Fatalf("notice = %+v, want %q to demo", n, want)
	}
	if !strings.Contains(n.Text, "아침 점검") || !strings.Contains(n.Text, "writes") {
		t.Fatalf("notice text %q, want the name and the reason", n.Text)
	}
	f.now = f.now.Add(quietFor)
	f.tick(t)
	if got := f.orch.sent; len(got) != 1 || got[0] != want {
		t.Fatalf("sent = %q, want the line to the orchestrator", got)
	}
}

// An automation without a name is told by its id.
func TestAutomationFailureNoticeNamesUnnamedAutomationByID(t *testing.T) {
	f := newFixture()
	f.orch.live = false
	f.store.automations = []domain.LadoAutomationFailureNoticeFact{
		{RunID: "automation-run-1", AutomationID: "automation-9", ProjectID: "demo", ErrorMessage: "boom", FinishedAt: f.now.Add(-time.Minute)},
	}
	f.tick(t)
	if got := f.store.texts(false); len(got) != 1 || !strings.Contains(got[0], "automation-9") {
		t.Fatalf("notices = %q, want the automation id", got)
	}
}

// fakeWebhook records the notices given to the webhook.
type fakeWebhook struct {
	mu  sync.Mutex
	got []domain.LadoOrchestratorNotice
}

func (w *fakeWebhook) LadoNotice(n domain.LadoOrchestratorNotice) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.got = append(w.got, n)
}

func (w *fakeWebhook) ids() []int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := []int64{}
	for _, n := range w.got {
		out = append(out, n.ID)
	}
	return out
}

func (f *fixture) withWebhook() *fakeWebhook {
	hook := &fakeWebhook{}
	f.svc.deps.Webhook = hook
	return hook
}

func (f *fixture) queue(t *testing.T, n domain.LadoOrchestratorNotice) {
	t.Helper()
	if added, err := f.store.AddLadoOrchestratorNotice(context.Background(), n); err != nil || !added {
		t.Fatalf("queue %s = %v, %v", n.Key, added, err)
	}
}

// A new notice goes to the webhook once, though it waits for a busy
// orchestrator over several ticks, and still goes to the orchestrator.
func TestNoticesGoToTheWebhookOnce(t *testing.T) {
	f := newFixture()
	hook := f.withWebhook()
	f.orch.activity = domain.ActivityActive
	f.tick(t)
	ref := domain.IssueID("github:acme/demo#27")
	f.store.requests = []domain.LadoPlanRequestNoticeFact{{ID: "r-1", ProjectID: "demo", IssueRef: ref, Kind: domain.LadoPlanRequestWorker, RequestedAt: t0.Add(time.Minute)}}
	f.tick(t)
	f.now = f.now.Add(time.Minute)
	f.tick(t)
	if got := hook.ids(); !slices.Equal(got, []int64{1}) {
		t.Fatalf("webhook got %v, want notice 1 once", got)
	}
	if n := hook.got[0]; n.ProjectID != "demo" || n.Text != "LADO 알림: #27 계획 요청 접수 — 계획 워커가 씁니다" {
		t.Fatalf("webhook notice = %+v", n)
	}
	f.orch.activity = domain.ActivityIdle
	f.tick(t)
	if len(f.orch.sent) != 1 || len(hook.ids()) != 1 {
		t.Fatalf("orchestrator got %q, webhook %v", f.orch.sent, hook.ids())
	}
}

// The notices waiting when the process starts, and those its first tick
// queues, never go to the webhook: a restart sends nothing again. The next
// new notice goes.
func TestNoticesFromBeforeTheStartDoNotGoToTheWebhook(t *testing.T) {
	f := newFixture()
	hook := f.withWebhook()
	f.orch.live = false
	f.queue(t, domain.LadoOrchestratorNotice{ProjectID: "demo", Key: "old-1", Text: "old 1", OccurredAt: t0, CreatedAt: f.now})
	f.queue(t, domain.LadoOrchestratorNotice{ProjectID: "demo", Key: "old-2", Text: "old 2", OccurredAt: t0, CreatedAt: f.now})
	ref := domain.IssueID("github:acme/demo#27")
	f.store.requests = []domain.LadoPlanRequestNoticeFact{{ID: "r-1", ProjectID: "demo", IssueRef: ref, Kind: domain.LadoPlanRequestWorker, RequestedAt: t0.Add(time.Minute)}}
	f.tick(t)
	f.tick(t)
	if got := hook.ids(); len(got) != 0 {
		t.Fatalf("webhook got %v from before the start", got)
	}
	f.queue(t, domain.LadoOrchestratorNotice{ProjectID: "demo", Key: "new", Text: "new", OccurredAt: f.now, CreatedAt: f.now})
	f.tick(t)
	if got := hook.ids(); !slices.Equal(got, []int64{4}) {
		t.Fatalf("webhook got %v, want only the new notice 4", got)
	}
}

// Notices other services queued straight into the outbox go to the webhook
// in id order, even one without CreatedAt that send drops on the same tick.
func TestNoticesOtherServicesQueuedGoToTheWebhook(t *testing.T) {
	f := newFixture()
	hook := f.withWebhook()
	f.tick(t)
	f.queue(t, domain.LadoOrchestratorNotice{ProjectID: "demo", Key: "incident:7", Text: "LADO 알림: 운영 로그 사건", OccurredAt: f.now})
	f.queue(t, domain.LadoOrchestratorNotice{ProjectID: "demo", Key: "alert:3", Text: "LADO 알림: 사용 한도", OccurredAt: f.now.Add(-time.Minute), CreatedAt: f.now.Add(-time.Minute)})
	f.queue(t, domain.LadoOrchestratorNotice{ProjectID: "other", Key: "dbchange:1", Text: "LADO 알림: DB 변경", OccurredAt: f.now, CreatedAt: f.now})
	f.tick(t)
	f.tick(t)
	if got := hook.ids(); !slices.Equal(got, []int64{1, 2, 3}) {
		t.Fatalf("webhook got %v, want 1, 2, 3 once each", got)
	}
	if hook.got[0].Text != "LADO 알림: 운영 로그 사건" || hook.got[2].ProjectID != "other" {
		t.Fatalf("webhook notices = %+v", hook.got)
	}
}

// Without a webhook the notices go to the orchestrator as before.
func TestWithoutAWebhookNoticesStillGoToTheOrchestrator(t *testing.T) {
	f := newFixture()
	ref := domain.IssueID("github:acme/demo#27")
	f.store.requests = []domain.LadoPlanRequestNoticeFact{{ID: "r-1", ProjectID: "demo", IssueRef: ref, Kind: domain.LadoPlanRequestWorker, RequestedAt: t0.Add(time.Minute)}}
	f.tick(t)
	f.now = f.now.Add(quietFor)
	f.tick(t)
	if len(f.orch.sent) != 1 || f.orch.sent[0] != "LADO 알림: #27 계획 요청 접수 — 계획 워커가 씁니다" {
		t.Fatalf("sent = %q", f.orch.sent)
	}
	if len(f.store.texts(true)) != 1 {
		t.Fatal("the sent notice is not marked")
	}
}

// fakeWaiting is each project's waiting facts, in memory.
type fakeWaiting struct {
	mu    sync.Mutex
	facts map[domain.ProjectID]WaitingFacts
	reads int
}

func (w *fakeWaiting) WaitingFacts(_ context.Context, id domain.ProjectID) (WaitingFacts, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.reads++
	return w.facts[id], nil
}

func (w *fakeWaiting) Projects(context.Context) ([]domain.ProjectID, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]domain.ProjectID, 0, len(w.facts))
	for id := range w.facts {
		out = append(out, id)
	}
	slices.Sort(out)
	return out, nil
}

func (w *fakeWaiting) set(id domain.ProjectID, facts WaitingFacts) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.facts[id] = facts
}

func (f *fixture) withWaiting(facts WaitingFacts) *fakeWaiting {
	w := &fakeWaiting{facts: map[domain.ProjectID]WaitingFacts{"demo": facts}}
	f.svc.deps.Waiting = w
	return w
}

func (f *fixture) noticesWithPrefix(prefix string) []domain.LadoOrchestratorNotice {
	f.store.mu.Lock()
	defer f.store.mu.Unlock()
	var out []domain.LadoOrchestratorNotice
	for _, n := range f.store.notices {
		if strings.HasPrefix(n.Key, prefix) {
			out = append(out, n)
		}
	}
	return out
}

// A project's waiting results are told at most once an ISO week, counted
// at most once an hour, and not before it has a live orchestrator: a notice
// made earlier would be dropped unseen.
func TestWaitingResultsAreToldOnceAWeekToALiveOrchestrator(t *testing.T) {
	f := newFixture()
	f.orch.live = false
	w := f.withWaiting(WaitingFacts{RuleProposals: 14, RetireProposals: 1, SkillProposals: 2})
	f.tick(t)
	if got := f.noticesWithPrefix("waiting:"); len(got) != 0 || w.reads != 0 {
		t.Fatalf("without an orchestrator: notices %+v, reads %d", got, w.reads)
	}
	f.orch.live = true
	f.now = f.now.Add(time.Minute)
	f.tick(t)
	got := f.noticesWithPrefix("waiting:")
	if len(got) != 1 || got[0].Key != "waiting:demo:2026-W44" || got[0].ProjectID != "demo" {
		t.Fatalf("notices = %+v, want one for demo in 2026-W44", got)
	}
	want := "LADO 알림: 승인 대기 — 규칙 제안 14개, 규칙 폐기 1개, 스킬 제안 2개. 설정 › 규칙 또는 프로젝트 설정 › LADO에서 승인하거나 거절"
	if got[0].Text != want {
		t.Fatalf("text = %q, want %q", got[0].Text, want)
	}
	f.now = f.now.Add(10 * time.Minute)
	f.tick(t)
	if w.reads != 1 {
		t.Fatalf("read %d times within an hour, want once", w.reads)
	}
	for range 5 {
		f.now = f.now.Add(waitingCountEvery)
		f.tick(t)
	}
	if w.reads != 6 || len(f.noticesWithPrefix("waiting:")) != 1 {
		t.Fatalf("reads %d, notices %d; want hourly reads and one notice in the week", w.reads, len(f.noticesWithPrefix("waiting:")))
	}
	f.now = f.now.Add(7 * 24 * time.Hour)
	f.tick(t)
	if got := f.noticesWithPrefix("waiting:"); len(got) != 2 || got[1].Key != "waiting:demo:2026-W45" {
		t.Fatalf("notices = %+v, want a second one in 2026-W45", got)
	}
	w.set("demo", WaitingFacts{})
	f.now = f.now.Add(7 * 24 * time.Hour)
	f.tick(t)
	if got := f.noticesWithPrefix("waiting:"); len(got) != 2 {
		t.Fatalf("notices = %+v, want none when nothing waits", got)
	}
}

// The week of the waiting notice starts at Monday 0:00 of the PC's time
// zone, not of UTC, also across a new year, and the notice keeps a UTC stamp.
func TestWaitingWeekFollowsThePCTimeZone(t *testing.T) {
	seoul := time.FixedZone("KST", 9*60*60)
	for name, tc := range map[string]struct {
		sunday, monday time.Time
		before, after  string
	}{
		"within a year": {time.Date(2026, 11, 1, 23, 59, 0, 0, seoul), time.Date(2026, 11, 2, 0, 0, 0, 0, seoul), "2026-W44", "2026-W45"},
		"across a year": {time.Date(2027, 1, 3, 23, 59, 0, 0, seoul), time.Date(2027, 1, 4, 0, 0, 0, 0, seoul), "2026-W53", "2027-W01"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture()
			f.svc.deps.Local = seoul
			f.withWaiting(WaitingFacts{RuleProposals: 1})
			f.now = tc.sunday.UTC()
			f.tick(t)
			f.now = tc.monday.UTC()
			f.svc.counted = map[domain.ProjectID]time.Time{}
			f.tick(t)
			got := f.noticesWithPrefix("waiting:")
			if len(got) != 2 || got[0].Key != "waiting:demo:"+tc.before || got[1].Key != "waiting:demo:"+tc.after {
				t.Fatalf("notices = %+v, want %s then %s", got, tc.before, tc.after)
			}
			if got[1].CreatedAt.Location() != time.UTC || !got[1].CreatedAt.Equal(tc.monday) {
				t.Fatalf("created at %v, want %v in UTC", got[1].CreatedAt, tc.monday)
			}
		})
	}
}

// A feature that is off is told of its material only when the amount
// reaches 5 and each time it doubles, once per step.
func TestMaterialIsToldWhenItDoubles(t *testing.T) {
	f := newFixture()
	w := f.withWaiting(WaitingFacts{Material: map[string]int{"skill_proposals": 4, "self_watch": 0}})
	var keys []string
	for _, count := range []int{4, 5, 9, 10, 19, 12, 20, 41} {
		w.set("demo", WaitingFacts{Material: map[string]int{"skill_proposals": count}})
		f.tick(t)
		f.now = f.now.Add(waitingCountEvery)
	}
	for _, n := range f.noticesWithPrefix("material:") {
		keys = append(keys, n.Key)
	}
	want := []string{"material:demo:skill_proposals:5", "material:demo:skill_proposals:10", "material:demo:skill_proposals:20", "material:demo:skill_proposals:40"}
	if !slices.Equal(keys, want) {
		t.Fatalf("keys = %q, want %q", keys, want)
	}
	first := f.noticesWithPrefix("material:")[0].Text
	if first != "LADO 알림: 꺼진 스킬 제안에 재료가 쌓임 — 열린 스킬 노트 5개. 켜려면 프로젝트 설정 › LADO › 스킬 제안" {
		t.Fatalf("text = %q", first)
	}
	if got := f.noticesWithPrefix("waiting:"); len(got) != 0 {
		t.Fatalf("waiting notices = %+v, want none", got)
	}
}

func TestMaterialStep(t *testing.T) {
	for count, want := range map[int]int{-1: 0, 0: 0, 4: 0, 5: 5, 9: 5, 10: 10, 39: 20, 40: 40, 81: 80} {
		if got := materialStep(count); got != want {
			t.Errorf("materialStep(%d) = %d, want %d", count, got, want)
		}
	}
}
