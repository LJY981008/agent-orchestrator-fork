// Package ladoask is LADO's Ask list (issue #129): the questions LADO's
// workers ask the developer, gathered per project for the app's Ask tab.
//
// No Ask row is stored. At each read the service works the open questions
// out of the reports, the conversation activities and messages and the
// relays of the last domain.LadoAskWindow: a worker's needs_input reports
// after its last progress report (checkpoint, done or a report without a
// state; a stuck report is a system problem for the orchestrator and leaves
// the questions open, #192), grouped by domain.LadoNeedsInputAskKey, and the
// pending approval and input requests of its chat. A chat approval's
// question starts with its headline (domain.LadoApprovalQuestion, #192). A question closes when the Ask list answers or resolves it
// (lado_ask_answers), or when a delivered relay or a developer chat message
// reaches the worker after it. A question of a worker that ended is Gone: it
// can no longer be answered, only moved to resolved.
//
// The workers are those domain.IsLadoAskWorkerClientRequestID accepts, in
// projects with LADO mode on; ReportBrief applies the same test, so every
// needs_input report the orchestrator gets as a one-line notice is a
// question the Ask tab shows.
package ladoask

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// resolvedRecordsLimit is how many of a project's answer and resolve records
// the Resolved section carries.
const resolvedRecordsLimit = 50

// Store reads what the open questions are worked out from and keeps the
// Ask list's records (*store.Store).
type Store interface {
	LadoProjectSettings(ctx context.Context, projectID domain.ProjectID) (domain.LadoProjectSettings, error)
	ListLadoModeProjectIDs(ctx context.Context) ([]domain.ProjectID, error)
	GetSession(ctx context.Context, id domain.SessionID) (domain.SessionRecord, bool, error)

	LadoExecution(ctx context.Context, sessionID domain.SessionID) (domain.LadoExecution, bool, error)
	LadoPartRun(ctx context.Context, entryID domain.LadoQueueEntryID) (domain.LadoPartRun, bool, error)
	LadoExecutionsForEntry(ctx context.Context, entryID domain.LadoQueueEntryID) ([]domain.LadoExecution, error)
	LadoTask(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error)

	LadoAskSessions(ctx context.Context, project domain.ProjectID, since time.Time) ([]domain.LadoAskSession, error)
	LadoAskReports(ctx context.Context, project domain.ProjectID, since time.Time) ([]domain.ReportRecord, error)
	LadoAskPendingActivities(ctx context.Context, project domain.ProjectID) ([]domain.LadoAskPendingActivity, error)
	LadoAskRelaysDelivered(ctx context.Context, project domain.ProjectID, since time.Time) ([]domain.LadoAskRelayDelivery, error)
	LatestLadoAskUserMessageAt(ctx context.Context, session domain.SessionID) (time.Time, bool, error)
	LadoAskAnswersByProject(ctx context.Context, project domain.ProjectID, since time.Time, limit int) ([]domain.LadoAskAnswer, error)
	LadoAskAnswersBySession(ctx context.Context, session domain.SessionID) ([]domain.LadoAskAnswer, error)
	AddLadoAskAnswer(ctx context.Context, answer domain.LadoAskAnswer, audit domain.LadoAuditEvent) error

	// Report questions (#191).
	CreateReportWithLadoQuestions(ctx context.Context, rec domain.ReportRecord, questions []domain.LadoReportQuestion) (domain.ReportRecord, []domain.LadoReportQuestion, error)
	ListOpenLadoReportQuestions(ctx context.Context, project domain.ProjectID) ([]domain.LadoReportQuestion, error)
	AddLadoAskAnswerWithNotice(ctx context.Context, answer domain.LadoAskAnswer, audit domain.LadoAuditEvent, notice domain.LadoOrchestratorNotice) error
}

// Messenger sends a needs_input answer to the worker as a message the
// developer wrote (the session manager's SendWithOptions with
// AuthoredByUser, the LADO gate's human path).
type Messenger interface {
	SendWithOptions(ctx context.Context, id domain.SessionID, message string, attachment *ports.SpawnAttachment, options ports.MessageDeliveryOptions) error
}

// Chat answers a worker chat's pending requests (*chat.Service).
type Chat interface {
	Resolve(ctx context.Context, id domain.SessionID, requestID string, decision ports.ChatDecision) error
	ResolveInput(ctx context.Context, id domain.SessionID, requestID string, response ports.ChatInputResponse) error
}

// Language reads the developer's response language.
type Language interface {
	ResponseLanguage(ctx context.Context) domain.LadoResponseLanguage
}

// Deps wires a Service.
type Deps struct {
	Store     Store
	Messenger Messenger
	// Chat answers chat requests; nil fails their answers as not delivered.
	Chat Chat
	// Language picks the words of the notice and the answer; nil is Korean.
	Language Language
	// Now stamps records; nil uses time.Now.
	Now func() time.Time
	// NewID names a record; nil uses a random UUID.
	NewID func() string
	Log   *slog.Logger
}

// Service works out and answers the Ask list.
type Service struct {
	deps  Deps
	locks keyLocks
}

// New returns a Service.
func New(deps Deps) *Service {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.NewID == nil {
		deps.NewID = uuid.NewString
	}
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	return &Service{deps: deps, locks: keyLocks{held: map[string]*keyLock{}}}
}

// Worker is one LADO worker of a project's Ask list.
type Worker struct {
	SessionID    domain.SessionID
	DisplayName  string
	Harness      domain.AgentHarness
	Activity     domain.ActivityState
	IsTerminated bool
	// Live is false once the session ended or its agent exited; its open
	// questions are then Gone.
	Live      bool
	CreatedAt time.Time
	UpdatedAt time.Time
	// TaskID and Issue are the worker's task, empty and 0 when LADO cannot
	// tell.
	TaskID domain.LadoTaskID
	Issue  int
}

// Closed is a question the Resolved section shows: a record of the Ask list
// (Outcome set) or a question answered some other way (By set).
type Closed struct {
	SessionID domain.SessionID
	Key       string
	Kind      domain.LadoAskKind
	TaskID    domain.LadoTaskID
	Issue     int
	Question  string
	// Outcome and Answer are a record's; Outcome is empty when By is set.
	Outcome domain.LadoAskOutcome
	Answer  string
	// By is how a question closed outside the Ask list; empty for a record.
	By domain.LadoAskClosedBy
	At time.Time
}

// View is a project's Ask list.
type View struct {
	ProjectID domain.ProjectID
	// LadoMode is false for a project without LADO mode; such a view is
	// empty.
	LadoMode bool
	// Workers are the project's Ask workers, oldest first.
	Workers []Worker
	// Open are the questions the developer can answer, Gone those of
	// workers that ended; both oldest first.
	Open []domain.LadoAsk
	Gone []domain.LadoAsk
	// NonBlocking are the questions workers added to their done reports
	// (#191), oldest first: they wait for an answer while the work goes on,
	// and are never Gone.
	NonBlocking []domain.LadoAsk
	// Resolved are the recent records and the questions answered some other
	// way within the window, newest first.
	Resolved []Closed
}

// ProjectCount is the number of open questions, Gone ones included, of a
// LADO mode project, and apart from them its non-blocking questions.
type ProjectCount struct {
	ProjectID   domain.ProjectID
	Open        int
	NonBlocking int
}

// List works out a project's Ask list.
func (s *Service) List(ctx context.Context, project domain.ProjectID) (View, error) {
	return s.view(ctx, project, s.now())
}

// Counts returns the number of open questions of each LADO mode project,
// Gone ones included until the developer moves them to resolved.
func (s *Service) Counts(ctx context.Context) ([]ProjectCount, error) {
	projects, err := s.deps.Store.ListLadoModeProjectIDs(ctx)
	if err != nil {
		return nil, errors.Errorf("list LADO mode projects: %w", err)
	}
	now := s.now()
	counts := make([]ProjectCount, 0, len(projects))
	for _, project := range projects {
		v, err := s.view(ctx, project, now)
		if err != nil {
			return nil, err
		}
		counts = append(counts, ProjectCount{ProjectID: project, Open: len(v.Open) + len(v.Gone), NonBlocking: len(v.NonBlocking)})
	}
	return counts, nil
}

// ReportBrief is the report coordinator's Brief hook: a needs_input report
// of an Ask worker in a LADO mode project reaches the orchestrator as
// domain.LadoNoticeAskIn instead of its note, which the Ask tab shows. Any
// other report, and any report a store read fails on, keeps its note, so no
// question is lost. It only reads the store.
func (s *Service) ReportBrief(ctx context.Context, report domain.ReportRecord) (string, bool) {
	if report.State != domain.ReportNeedsInput {
		return "", false
	}
	session, ok, err := s.deps.Store.GetSession(ctx, report.SessionID)
	if err != nil {
		s.deps.Log.Warn("LADO ask: read the session of a report", "session", report.SessionID, "err", err)
		return "", false
	}
	if !ok || session.Kind != domain.KindWorker || !domain.IsLadoAskWorkerClientRequestID(session.ClientRequestID) {
		return "", false
	}
	project := report.ProjectID
	if project == "" {
		project = session.ProjectID
	}
	settings, err := s.deps.Store.LadoProjectSettings(ctx, project)
	if err != nil {
		s.deps.Log.Warn("LADO ask: read the project settings of a report", "project", project, "err", err)
		return "", false
	}
	if !settings.LadoMode {
		return "", false
	}
	tasks := taskCache{}
	_, issue, err := s.taskOf(ctx, tasks, session.ID, session.ClientRequestID)
	if err != nil {
		s.deps.Log.Warn("LADO ask: read the task of a report", "session", report.SessionID, "err", err)
		return "", false
	}
	return domain.LadoNoticeAskIn(s.language(ctx), issue), true
}

func (s *Service) now() time.Time { return s.deps.Now().UTC() }

// language is the response language the notice and the answers use.
func (s *Service) language(ctx context.Context) domain.LadoResponseLanguage {
	if s.deps.Language == nil {
		return domain.LadoResponseLanguageKorean
	}
	return s.deps.Language.ResponseLanguage(ctx)
}

// view works out a project's Ask list at now.
func (s *Service) view(ctx context.Context, project domain.ProjectID, now time.Time) (View, error) {
	v := View{ProjectID: project, Workers: []Worker{}, Open: []domain.LadoAsk{}, Gone: []domain.LadoAsk{},
		NonBlocking: []domain.LadoAsk{}, Resolved: []Closed{}}
	settings, err := s.deps.Store.LadoProjectSettings(ctx, project)
	if err != nil {
		return View{}, errors.Errorf("read the LADO settings of project %s: %w", project, err)
	}
	if !settings.LadoMode {
		return v, nil
	}
	v.LadoMode = true
	since := now.Add(-domain.LadoAskWindow)
	b, err := s.load(ctx, project, since)
	if err != nil {
		return View{}, err
	}
	v.Workers = b.workerList()
	var elsewhere []Closed
	for _, w := range v.Workers {
		asks, closed, err := s.needsInputAsks(ctx, project, w, b)
		if err != nil {
			return View{}, err
		}
		elsewhere = append(elsewhere, closed...)
		for _, a := range asks {
			v.add(a)
		}
	}
	for _, p := range b.pending {
		w, ok := b.workers[p.SessionID]
		if !ok {
			continue
		}
		a, ok, err := s.chatAsk(ctx, project, w, p.Activity, b)
		if err != nil {
			return View{}, err
		}
		if ok {
			v.add(a)
		}
	}
	sortAsks(v.Open)
	sortAsks(v.Gone)
	if v.NonBlocking, err = s.reportQuestionAsks(ctx, project); err != nil {
		return View{}, err
	}
	records, err := s.deps.Store.LadoAskAnswersByProject(ctx, project, since, resolvedRecordsLimit)
	if err != nil {
		return View{}, errors.Errorf("list the LADO ask records of project %s: %w", project, err)
	}
	for _, r := range records {
		v.Resolved = append(v.Resolved, Closed{
			SessionID: r.SessionID, Key: r.AskKey, Kind: r.Kind, TaskID: r.TaskID, Issue: r.Issue,
			Question: r.Question, Outcome: r.Outcome, Answer: r.Answer, At: r.CreatedAt,
		})
	}
	v.Resolved = append(v.Resolved, elsewhere...)
	slices.SortStableFunc(v.Resolved, func(a, b Closed) int { return b.At.Compare(a.At) })
	return v, nil
}

// add files an ask under Open or Gone.
func (v *View) add(a domain.LadoAsk) {
	if a.Gone {
		v.Gone = append(v.Gone, a)
		return
	}
	v.Open = append(v.Open, a)
}

func sortAsks(asks []domain.LadoAsk) {
	slices.SortStableFunc(asks, func(a, b domain.LadoAsk) int {
		if c := a.FirstAskedAt.Compare(b.FirstAskedAt); c != 0 {
			return c
		}
		if c := strings.Compare(string(a.SessionID), string(b.SessionID)); c != 0 {
			return c
		}
		return strings.Compare(a.Key, b.Key)
	})
}

// basis is what one view is worked out from.
type basis struct {
	order   []domain.SessionID
	workers map[domain.SessionID]Worker
	reports map[domain.SessionID][]domain.ReportRecord
	pending []domain.LadoAskPendingActivity
	relays  map[domain.SessionID][]time.Time
	// answers are each session's records, read once a session needs them.
	answers map[domain.SessionID][]domain.LadoAskAnswer
	// lang is the response language, read once an approval needs it.
	lang domain.LadoResponseLanguage
}

// basisLanguage reads the response language once per view.
func (s *Service) basisLanguage(ctx context.Context, b *basis) domain.LadoResponseLanguage {
	if b.lang == "" {
		b.lang = s.language(ctx)
	}
	return b.lang
}

func (b *basis) workerList() []Worker {
	out := make([]Worker, 0, len(b.order))
	for _, id := range b.order {
		out = append(out, b.workers[id])
	}
	return out
}

// load reads a project's workers, reports, pending requests and relays.
func (s *Service) load(ctx context.Context, project domain.ProjectID, since time.Time) (*basis, error) {
	sessions, err := s.deps.Store.LadoAskSessions(ctx, project, since)
	if err != nil {
		return nil, errors.Errorf("list the LADO ask workers of project %s: %w", project, err)
	}
	b := &basis{
		workers: map[domain.SessionID]Worker{},
		reports: map[domain.SessionID][]domain.ReportRecord{},
		relays:  map[domain.SessionID][]time.Time{},
		answers: map[domain.SessionID][]domain.LadoAskAnswer{},
	}
	tasks := taskCache{}
	for _, sess := range sessions {
		if !domain.IsLadoAskWorkerClientRequestID(sess.ClientRequestID) {
			continue
		}
		task, issue, err := s.taskOf(ctx, tasks, sess.ID, sess.ClientRequestID)
		if err != nil {
			return nil, err
		}
		b.order = append(b.order, sess.ID)
		b.workers[sess.ID] = Worker{
			SessionID: sess.ID, DisplayName: sess.DisplayName, Harness: sess.Harness,
			Activity: sess.Activity, IsTerminated: sess.IsTerminated,
			Live:      domain.LadoSessionStateLive(sess.IsTerminated, sess.Activity),
			CreatedAt: sess.CreatedAt, UpdatedAt: sess.UpdatedAt, TaskID: task, Issue: issue,
		}
	}
	reports, err := s.deps.Store.LadoAskReports(ctx, project, since)
	if err != nil {
		return nil, errors.Errorf("list the LADO ask reports of project %s: %w", project, err)
	}
	for _, r := range reports {
		if _, ok := b.workers[r.SessionID]; ok {
			b.reports[r.SessionID] = append(b.reports[r.SessionID], r)
		}
	}
	if b.pending, err = s.deps.Store.LadoAskPendingActivities(ctx, project); err != nil {
		return nil, errors.Errorf("list the LADO ask requests of project %s: %w", project, err)
	}
	relays, err := s.deps.Store.LadoAskRelaysDelivered(ctx, project, since)
	if err != nil {
		return nil, errors.Errorf("list the LADO ask relays of project %s: %w", project, err)
	}
	for _, r := range relays {
		b.relays[r.SessionID] = append(b.relays[r.SessionID], r.DeliveredAt)
	}
	return b, nil
}

// sessionAnswers returns a session's records, reading them once.
func (s *Service) sessionAnswers(ctx context.Context, b *basis, session domain.SessionID) ([]domain.LadoAskAnswer, error) {
	if answers, ok := b.answers[session]; ok {
		return answers, nil
	}
	answers, err := s.deps.Store.LadoAskAnswersBySession(ctx, session)
	if err != nil {
		return nil, errors.Errorf("list the LADO ask records of session %s: %w", session, err)
	}
	if answers == nil {
		answers = []domain.LadoAskAnswer{}
	}
	b.answers[session] = answers
	return answers, nil
}

// lastRecordAt is when the newest record of a question was made, zero
// without one.
func lastRecordAt(answers []domain.LadoAskAnswer, key string) time.Time {
	var at time.Time
	for _, a := range answers {
		if a.AskKey == key && a.CreatedAt.After(at) {
			at = a.CreatedAt
		}
	}
	return at
}

// needsInputAsks works out a worker's open needs_input questions and those
// answered some other way.
func (s *Service) needsInputAsks(ctx context.Context, project domain.ProjectID, w Worker, b *basis) ([]domain.LadoAsk, []Closed, error) {
	reports := b.reports[w.SessionID]
	// Only the needs_input reports after the last progress report count. A
	// stuck report is neither: it goes to the orchestrator and the questions
	// before it stay open (#192).
	start := 0
	for i, r := range reports {
		if r.State != domain.ReportNeedsInput && r.State != domain.ReportStuck {
			start = i + 1
		}
	}
	var keys []string
	groups := map[string][]domain.ReportRecord{}
	for _, r := range reports[start:] {
		if r.State != domain.ReportNeedsInput {
			continue
		}
		key := domain.LadoNeedsInputAskKey(r.Note)
		if _, ok := groups[key]; !ok {
			keys = append(keys, key)
		}
		groups[key] = append(groups[key], r)
	}
	if len(keys) == 0 {
		return nil, nil, nil
	}
	answers, err := s.sessionAnswers(ctx, b, w.SessionID)
	if err != nil {
		return nil, nil, err
	}
	message := s.lazyMessageAt(ctx, w.SessionID)
	var asks []domain.LadoAsk
	var closed []Closed
	for _, key := range keys {
		kept := after(groups[key], lastRecordAt(answers, key))
		if len(kept) == 0 {
			continue
		}
		last := kept[len(kept)-1]
		// A relay or a developer message after the question answered it.
		by, at, answered, err := answeredElsewhere(b.relays[w.SessionID], message, last.CreatedAt)
		if err != nil {
			return nil, nil, err
		}
		if answered {
			closed = append(closed, Closed{
				SessionID: w.SessionID, Key: key, Kind: domain.LadoAskNeedsInput,
				TaskID: w.TaskID, Issue: w.Issue, Question: last.Note, By: by, At: at,
			})
			continue
		}
		// One before it answered the asks before it: count from there.
		cut, err := answeredBefore(b.relays[w.SessionID], message, last.CreatedAt)
		if err != nil {
			return nil, nil, err
		}
		kept = after(kept, cut)
		repeats := 0
		for _, r := range kept {
			repeats += int(max(r.RepeatCount, 1))
		}
		asks = append(asks, domain.LadoAsk{
			Key: key, Kind: domain.LadoAskNeedsInput, ProjectID: project, SessionID: w.SessionID,
			TaskID: w.TaskID, Issue: w.Issue, Question: last.Note, RepeatCount: repeats,
			FirstAskedAt: kept[0].CreatedAt, LastAskedAt: last.CreatedAt, Gone: !w.Live,
		})
	}
	return asks, closed, nil
}

// after keeps the reports made after cut.
func after(reports []domain.ReportRecord, cut time.Time) []domain.ReportRecord {
	if cut.IsZero() {
		return reports
	}
	out := make([]domain.ReportRecord, 0, len(reports))
	for _, r := range reports {
		if r.CreatedAt.After(cut) {
			out = append(out, r)
		}
	}
	return out
}

// messageAt reads a session's latest developer message once.
type messageAt func() (time.Time, bool, error)

func (s *Service) lazyMessageAt(ctx context.Context, session domain.SessionID) messageAt {
	var (
		once sync.Once
		at   time.Time
		ok   bool
		err  error
	)
	return func() (time.Time, bool, error) {
		once.Do(func() {
			at, ok, err = s.deps.Store.LatestLadoAskUserMessageAt(ctx, session)
			if err != nil {
				err = errors.Errorf("read the latest developer message of session %s: %w", session, err)
			}
		})
		return at, ok, err
	}
}

// answeredElsewhere reports the first relay after asked, or else the
// latest developer message when it is after asked; of both, the earlier.
func answeredElsewhere(relays []time.Time, message messageAt, asked time.Time) (domain.LadoAskClosedBy, time.Time, bool, error) {
	var by domain.LadoAskClosedBy
	var at time.Time
	for _, r := range relays {
		if r.After(asked) && (at.IsZero() || r.Before(at)) {
			by, at = domain.LadoAskClosedByRelay, r
		}
	}
	m, ok, err := message()
	if err != nil {
		return "", time.Time{}, false, err
	}
	if ok && m.After(asked) && (at.IsZero() || m.Before(at)) {
		by, at = domain.LadoAskClosedByChatMessage, m
	}
	return by, at, by != "", nil
}

// answeredBefore is the latest relay or developer message before asked,
// zero without one.
func answeredBefore(relays []time.Time, message messageAt, asked time.Time) (time.Time, error) {
	var cut time.Time
	for _, r := range relays {
		if r.Before(asked) && r.After(cut) {
			cut = r
		}
	}
	m, ok, err := message()
	if err != nil {
		return time.Time{}, err
	}
	if ok && m.Before(asked) && m.After(cut) {
		cut = m
	}
	return cut, nil
}

// chatAsk is the Ask of a pending chat request, false when it has no
// request id or the Ask list already answered or resolved it (the request
// may still read pending for a moment).
func (s *Service) chatAsk(ctx context.Context, project domain.ProjectID, w Worker, a domain.ConversationActivity, b *basis) (domain.LadoAsk, bool, error) {
	var kind domain.LadoAskKind
	switch a.Kind {
	case domain.ActivityKindApproval:
		kind = domain.LadoAskChatApproval
	case domain.ActivityKindUserInput:
		kind = domain.LadoAskChatInput
	default:
		return domain.LadoAsk{}, false, nil
	}
	if a.RequestID == "" {
		return domain.LadoAsk{}, false, nil
	}
	key := domain.LadoChatAskKey(a.RequestID)
	answers, err := s.sessionAnswers(ctx, b, w.SessionID)
	if err != nil {
		return domain.LadoAsk{}, false, err
	}
	if !lastRecordAt(answers, key).IsZero() {
		return domain.LadoAsk{}, false, nil
	}
	// An approval's question leads with what the worker said it is for (or a
	// line made from its tool and target), then the original command; the
	// records keep it as it is (#192).
	question := a.Summary
	if kind == domain.LadoAskChatApproval {
		question = domain.LadoApprovalQuestion(s.basisLanguage(ctx, b), a.Summary, a.Detail)
	}
	activity := a
	return domain.LadoAsk{
		Key: key, Kind: kind, ProjectID: project, SessionID: w.SessionID,
		TaskID: w.TaskID, Issue: w.Issue, Question: question, RepeatCount: 1,
		FirstAskedAt: a.CreatedAt, LastAskedAt: a.CreatedAt, RequestID: a.RequestID,
		Activity: &activity, Gone: !w.Live,
	}, true, nil
}

// taskCache keeps the issue of each task a view looked up.
type taskCache map[domain.LadoTaskID]int

// taskOf finds a worker's task and its issue: the execution's task, or the
// task of the queue entry its client request id names. A worker LADO cannot
// place has "" and 0.
func (s *Service) taskOf(ctx context.Context, tasks taskCache, session domain.SessionID, clientRequestID string) (domain.LadoTaskID, int, error) {
	exec, ok, err := s.deps.Store.LadoExecution(ctx, session)
	if err != nil {
		return "", 0, errors.Errorf("read the LADO execution of session %s: %w", session, err)
	}
	task := exec.TaskID
	if !ok || task == "" {
		task, err = s.entryTask(ctx, clientRequestID)
		if err != nil {
			return "", 0, err
		}
	}
	if task == "" {
		return "", 0, nil
	}
	if issue, ok := tasks[task]; ok {
		return task, issue, nil
	}
	t, ok, err := s.deps.Store.LadoTask(ctx, task)
	if err != nil {
		return "", 0, errors.Errorf("read LADO task %s: %w", task, err)
	}
	issue := 0
	if ok {
		issue = issueNumber(t.IssueRef)
	}
	tasks[task] = issue
	return task, issue, nil
}

// entryTask is the task of the queue entry a client request id names.
func (s *Service) entryTask(ctx context.Context, clientRequestID string) (domain.LadoTaskID, error) {
	req, ok := domain.ParseLadoRunClientRequestID(clientRequestID)
	if !ok {
		return "", nil
	}
	run, ok, err := s.deps.Store.LadoPartRun(ctx, req.Entry)
	if err != nil {
		return "", errors.Errorf("read the parts run of entry %s: %w", req.Entry, err)
	}
	if ok && run.TaskID != "" {
		return run.TaskID, nil
	}
	execs, err := s.deps.Store.LadoExecutionsForEntry(ctx, req.Entry)
	if err != nil {
		return "", errors.Errorf("list the executions of entry %s: %w", req.Entry, err)
	}
	for _, e := range execs {
		if e.TaskID != "" {
			return e.TaskID, nil
		}
	}
	return "", nil
}

// issueNumber is the issue number of a canonical issue id, 0 without one.
func issueNumber(ref domain.IssueID) int {
	id, err := domain.ParseLadoIssueRef(ref)
	if err != nil {
		return 0
	}
	return domain.LadoIssueNumber(id)
}
