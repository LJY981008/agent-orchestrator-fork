package ladoask

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

var t0 = time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)

const (
	project  = domain.ProjectID("demo")
	entry    = domain.LadoQueueEntryID("lado-queue-1")
	taskID   = domain.LadoTaskID("lado-task-1")
	taskRef  = domain.IssueID("github:acme/demo#129")
	otherPrj = domain.ProjectID("other")
)

var errStore = errors.New("store down")

// fakeStore keeps the Ask list's sources in memory. Unlike the real store it
// does not cut the sessions to Ask workers, so the service's own test is
// checked too.
type fakeStore struct {
	mu       sync.Mutex
	lado     map[domain.ProjectID]bool
	sessions []domain.LadoAskSession
	execs    map[domain.SessionID]domain.LadoExecution
	runs     map[domain.LadoQueueEntryID]domain.LadoPartRun
	tasks    map[domain.LadoTaskID]domain.LadoTask
	reports  []domain.ReportRecord
	pending  []domain.LadoAskPendingActivity
	relays   []fakeRelay
	messages map[domain.SessionID]time.Time
	answers  []domain.LadoAskAnswer
	audits   []domain.LadoAuditEvent
	// questions and notices are the report questions (#191) and the
	// orchestrator notices their answers queued; questionReports the
	// reports stored with them.
	questions       []domain.LadoReportQuestion
	questionReports []domain.ReportRecord
	notices         []domain.LadoOrchestratorNotice
	// fail names the read that fails with errStore.
	fail string
}

type fakeRelay struct {
	project domain.ProjectID
	session domain.SessionID
	at      time.Time
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		lado:     map[domain.ProjectID]bool{project: true},
		execs:    map[domain.SessionID]domain.LadoExecution{},
		runs:     map[domain.LadoQueueEntryID]domain.LadoPartRun{},
		tasks:    map[domain.LadoTaskID]domain.LadoTask{taskID: {ID: taskID, ProjectID: project, IssueRef: taskRef}},
		messages: map[domain.SessionID]time.Time{},
	}
}

func (f *fakeStore) failing(name string) error {
	if f.fail == name {
		return errStore
	}
	return nil
}

// addWorker adds a live worker session of project with client request id
// crid and, for an execution id, its execution of taskID.
func (f *fakeStore) addWorker(id domain.SessionID, p domain.ProjectID, crid string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessions = append(f.sessions, domain.LadoAskSession{
		ID: id, ProjectID: p, DisplayName: "worker " + string(id), Harness: domain.HarnessClaudeCode,
		ClientRequestID: crid, Activity: domain.ActivityActive, CreatedAt: t0, UpdatedAt: t0,
	})
	f.execs[id] = domain.LadoExecution{SessionID: id, TaskID: taskID, QueueEntryID: entry}
}

func (f *fakeStore) endWorker(id domain.SessionID, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.sessions {
		if f.sessions[i].ID == id {
			f.sessions[i].IsTerminated = true
			f.sessions[i].UpdatedAt = at
		}
	}
}

func (f *fakeStore) report(id domain.SessionID, state domain.ReportState, note string, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := project
	for _, s := range f.sessions {
		if s.ID == id {
			p = s.ProjectID
		}
	}
	f.reports = append(f.reports, domain.ReportRecord{
		ID: fmt.Sprintf("report-%d", len(f.reports)+1), SessionID: id, ProjectID: p,
		State: state, Note: note, CreatedAt: at, RepeatCount: 1,
	})
}

func (f *fakeStore) LadoProjectSettings(_ context.Context, p domain.ProjectID) (domain.LadoProjectSettings, error) {
	if err := f.failing("settings"); err != nil {
		return domain.LadoProjectSettings{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return domain.LadoProjectSettings{ProjectID: p, LadoMode: f.lado[p]}, nil
}

func (f *fakeStore) ListLadoModeProjectIDs(context.Context) ([]domain.ProjectID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.ProjectID
	for _, p := range []domain.ProjectID{project, otherPrj} {
		if f.lado[p] {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeStore) GetSession(_ context.Context, id domain.SessionID) (domain.SessionRecord, bool, error) {
	if err := f.failing("session"); err != nil {
		return domain.SessionRecord{}, false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.sessions {
		if s.ID == id {
			rec := domain.SessionRecord{ID: s.ID, ProjectID: s.ProjectID, Kind: domain.KindWorker, ClientRequestID: s.ClientRequestID, IsTerminated: s.IsTerminated}
			rec.Activity.State = s.Activity
			return rec, true, nil
		}
	}
	return domain.SessionRecord{}, false, nil
}

func (f *fakeStore) LadoExecution(_ context.Context, id domain.SessionID) (domain.LadoExecution, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.execs[id]
	return e, ok, nil
}

func (f *fakeStore) LadoPartRun(_ context.Context, id domain.LadoQueueEntryID) (domain.LadoPartRun, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.runs[id]
	return r, ok, nil
}

func (f *fakeStore) LadoExecutionsForEntry(_ context.Context, id domain.LadoQueueEntryID) ([]domain.LadoExecution, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoExecution
	for _, e := range f.execs {
		if e.QueueEntryID == id {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *fakeStore) LadoTask(_ context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.tasks[id]
	return t, ok, nil
}

func (f *fakeStore) LadoAskSessions(_ context.Context, p domain.ProjectID, since time.Time) ([]domain.LadoAskSession, error) {
	if err := f.failing("sessions"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoAskSession
	for _, s := range f.sessions {
		if s.ProjectID == p && (!s.IsTerminated || !s.UpdatedAt.Before(since)) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeStore) LadoAskReports(_ context.Context, p domain.ProjectID, since time.Time) ([]domain.ReportRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.ReportRecord
	for _, r := range f.reports {
		if r.ProjectID == p && !r.CreatedAt.Before(since) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeStore) LadoAskPendingActivities(_ context.Context, p domain.ProjectID) ([]domain.LadoAskPendingActivity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoAskPendingActivity
	for _, a := range f.pending {
		for _, s := range f.sessions {
			if s.ID == a.SessionID && s.ProjectID == p && a.Activity.Status == domain.ActivityStatusPending {
				out = append(out, a)
			}
		}
	}
	return out, nil
}

func (f *fakeStore) LadoAskRelaysDelivered(_ context.Context, p domain.ProjectID, since time.Time) ([]domain.LadoAskRelayDelivery, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoAskRelayDelivery
	for _, r := range f.relays {
		if r.project == p && !r.at.Before(since) {
			out = append(out, domain.LadoAskRelayDelivery{SessionID: r.session, DeliveredAt: r.at})
		}
	}
	return out, nil
}

func (f *fakeStore) LatestLadoAskUserMessageAt(_ context.Context, id domain.SessionID) (time.Time, bool, error) {
	if err := f.failing("message"); err != nil {
		return time.Time{}, false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	at, ok := f.messages[id]
	return at, ok, nil
}

func (f *fakeStore) LadoAskAnswersByProject(_ context.Context, p domain.ProjectID, since time.Time, limit int) ([]domain.LadoAskAnswer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoAskAnswer
	for i := len(f.answers) - 1; i >= 0 && len(out) < limit; i-- {
		if a := f.answers[i]; a.ProjectID == p && !a.CreatedAt.Before(since) {
			out = append(out, a)
		}
	}
	return out, nil
}

func (f *fakeStore) LadoAskAnswersBySession(_ context.Context, id domain.SessionID) ([]domain.LadoAskAnswer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoAskAnswer
	for _, a := range f.answers {
		if a.SessionID == id {
			out = append(out, a)
		}
	}
	return out, nil
}

func (f *fakeStore) AddLadoAskAnswer(_ context.Context, a domain.LadoAskAnswer, ev domain.LadoAuditEvent) error {
	if err := a.Validate(); err != nil {
		return err
	}
	if err := f.failing("add"); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers = append(f.answers, a)
	f.audits = append(f.audits, ev)
	return nil
}

func (f *fakeStore) CreateReportWithLadoQuestions(_ context.Context, rec domain.ReportRecord, questions []domain.LadoReportQuestion) (domain.ReportRecord, []domain.LadoReportQuestion, error) {
	if err := f.failing("questions"); err != nil {
		return domain.ReportRecord{}, nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var added []domain.LadoReportQuestion
	for _, q := range questions {
		q.ReportID = rec.ID
		if err := q.Validate(); err != nil {
			return domain.ReportRecord{}, nil, err
		}
		added = append(added, q)
	}
	f.questionReports = append(f.questionReports, rec)
	f.questions = append(f.questions, added...)
	return rec, added, nil
}

func (f *fakeStore) ListOpenLadoReportQuestions(_ context.Context, p domain.ProjectID) ([]domain.LadoReportQuestion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoReportQuestion
	for _, q := range f.questions {
		if q.ProjectID == p && !f.recordedLocked(q.SessionID, domain.LadoReportQuestionAskKey(q.ID)) {
			out = append(out, q)
		}
	}
	return out, nil
}

func (f *fakeStore) recordedLocked(session domain.SessionID, key string) bool {
	for _, a := range f.answers {
		if a.SessionID == session && a.AskKey == key {
			return true
		}
	}
	return false
}

func (f *fakeStore) AddLadoAskAnswerWithNotice(_ context.Context, a domain.LadoAskAnswer, ev domain.LadoAuditEvent, n domain.LadoOrchestratorNotice) error {
	if err := a.Validate(); err != nil {
		return err
	}
	if err := f.failing("add"); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.recordedLocked(a.SessionID, a.AskKey) {
		return domain.ErrLadoReportQuestionClosed
	}
	f.answers = append(f.answers, a)
	f.audits = append(f.audits, ev)
	f.notices = append(f.notices, n)
	return nil
}

type sent struct {
	session domain.SessionID
	message string
	options ports.MessageDeliveryOptions
}

type fakeMessenger struct {
	mu   sync.Mutex
	sent []sent
	err  error
	// onSend, when set, records a sent message where the session's chat
	// keeps it (the real-database tests store it as a developer message).
	onSend func(id domain.SessionID, message string)
}

func (m *fakeMessenger) SendWithOptions(_ context.Context, id domain.SessionID, message string, _ *ports.SpawnAttachment, options ports.MessageDeliveryOptions) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	m.sent = append(m.sent, sent{session: id, message: message, options: options})
	if m.onSend != nil {
		m.onSend(id, message)
	}
	return nil
}

type chatCall struct {
	session   domain.SessionID
	requestID string
	decision  ports.ChatDecision
	response  ports.ChatInputResponse
	input     bool
}

type fakeChat struct {
	mu    sync.Mutex
	calls []chatCall
	err   error
}

func (c *fakeChat) Resolve(_ context.Context, id domain.SessionID, requestID string, decision ports.ChatDecision) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	c.calls = append(c.calls, chatCall{session: id, requestID: requestID, decision: decision})
	return nil
}

func (c *fakeChat) ResolveInput(_ context.Context, id domain.SessionID, requestID string, response ports.ChatInputResponse) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	c.calls = append(c.calls, chatCall{session: id, requestID: requestID, response: response, input: true})
	return nil
}

type fixedLanguage domain.LadoResponseLanguage

func (l fixedLanguage) ResponseLanguage(context.Context) domain.LadoResponseLanguage {
	return domain.LadoResponseLanguage(l)
}

// fixture is a service on fakes with a settable clock.
type fixture struct {
	*Service
	store     *fakeStore
	messenger *fakeMessenger
	chat      *fakeChat
	now       time.Time
	ids       int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{store: newFakeStore(), messenger: &fakeMessenger{}, chat: &fakeChat{}, now: t0.Add(time.Hour)}
	f.Service = New(Deps{
		Store: f.store, Messenger: f.messenger, Chat: f.chat,
		Language: fixedLanguage(domain.LadoResponseLanguageKorean),
		Now:      func() time.Time { return f.now },
		NewID: func() string {
			f.ids++
			return fmt.Sprintf("id-%d", f.ids)
		},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return f
}

func (f *fixture) list(t *testing.T) View {
	t.Helper()
	v, err := f.List(context.Background(), project)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
