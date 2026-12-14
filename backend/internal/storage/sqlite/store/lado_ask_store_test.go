package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var ladoAskAt = time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)

type ladoAskFixture struct {
	s   *sqlite.Store
	raw *sql.DB
	seq int64
}

func newLadoAskFixture(t *testing.T) *ladoAskFixture {
	t.Helper()
	s, raw := openLadoAuditStore(t)
	seedProject(t, s, "ask")
	seedProject(t, s, "other")
	return &ladoAskFixture{s: s, raw: raw}
}

func (f *ladoAskFixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := f.raw.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

// session creates a chat worker session of project with client request id
// clientID and its session conversation.
func (f *ladoAskFixture) session(t *testing.T, project, clientID string) (domain.SessionID, string) {
	t.Helper()
	ctx := context.Background()
	rec := sampleRecord(project)
	rec.Mode = domain.SessionModeChat
	session, err := f.s.CreateSession(ctx, rec)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	f.exec(t, `UPDATE sessions SET client_request_id = ? WHERE id = ?`, clientID, session.ID)
	conversation, err := f.s.CreateConversation(ctx, "conversation-"+string(session.ID), domain.ConversationScopeSession,
		domain.ProjectID(project), session.ID, ladoAskAt)
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	return session.ID, conversation.ID
}

func (f *ladoAskFixture) report(t *testing.T, id string, session domain.SessionID, project, state, note string, at time.Time) {
	t.Helper()
	var deadline any
	if state == "done" {
		deadline = at.Add(time.Hour)
	}
	f.exec(t, `INSERT INTO reports (id, session_id, project_id, state, note, created_at, available_at, settlement_deadline)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, session, project, state, note, at, at, deadline)
}

func (f *ladoAskFixture) activity(t *testing.T, id, conversation, kind, status string, at time.Time) {
	t.Helper()
	f.seq++
	f.exec(t, `INSERT INTO conversation_activities (id, conversation_id, sequence, revision, kind, status, summary, detail_json,
		request_id, created_at, updated_at) VALUES (?, ?, ?, 1, ?, ?, ?, ?, ?, ?, ?)`,
		id, conversation, f.seq, kind, status, "summary "+id, `{"decisions":["allow","deny"]}`, "req-"+id, at, at)
}

func (f *ladoAskFixture) message(t *testing.T, id, conversation, role, origin string, authored bool, at time.Time) {
	t.Helper()
	f.seq++
	f.exec(t, `INSERT INTO conversation_messages (id, conversation_id, sequence, revision, role, origin, text, created_at, updated_at,
		authored_by_user) VALUES (?, ?, ?, 1, ?, ?, ?, ?, ?, ?)`,
		id, conversation, f.seq, role, origin, "text "+id, at, at, authored)
}

func (f *ladoAskFixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := f.raw.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func ladoAskAnswerFixture(id string, outcome domain.LadoAskOutcome, at time.Time) domain.LadoAskAnswer {
	a := domain.LadoAskAnswer{
		ID: domain.LadoAskAnswerIDPrefix + id, ProjectID: "ask", SessionID: "s-1", AskKey: domain.LadoNeedsInputAskKey("q " + id),
		Kind: domain.LadoAskNeedsInput, Outcome: outcome, TaskID: "lado-task-1", Issue: 129, Question: "q " + id,
		CreatedAt: at,
	}
	if outcome == domain.LadoAskAnswered {
		a.Answer = "a " + id
	}
	return a
}

func ladoAskAudit(outcome domain.LadoAskOutcome, at time.Time) domain.LadoAuditEvent {
	return domain.LadoAuditEvent{
		At: at, Actor: "developer", Action: domain.LadoAskAuditAction(outcome), SubjectKind: "lado_ask", SubjectID: "s-1",
		Payload: json.RawMessage(`{"issue":129}`),
	}
}

// A record is written with its audit event in one transaction: when the
// event cannot be written, neither is the record. A record Validate refuses
// is refused before anything is written.
func TestLadoAskAnswersWithAuditInOneTransaction(t *testing.T) {
	f := newLadoAskFixture(t)
	ctx := context.Background()

	answered := ladoAskAnswerFixture("1", domain.LadoAskAnswered, ladoAskAt)
	if err := f.s.AddLadoAskAnswer(ctx, answered, ladoAskAudit(domain.LadoAskAnswered, ladoAskAt)); err != nil {
		t.Fatalf("AddLadoAskAnswer answered: %v", err)
	}
	resolved := ladoAskAnswerFixture("2", domain.LadoAskResolved, ladoAskAt.Add(time.Minute))
	if err := f.s.AddLadoAskAnswer(ctx, resolved, ladoAskAudit(domain.LadoAskResolved, ladoAskAt.Add(time.Minute))); err != nil {
		t.Fatalf("AddLadoAskAnswer resolved: %v", err)
	}
	other := ladoAskAnswerFixture("3", domain.LadoAskAnswered, ladoAskAt.Add(2*time.Minute))
	other.ProjectID, other.SessionID = "other", "s-2"
	if err := f.s.AddLadoAskAnswer(ctx, other, ladoAskAudit(domain.LadoAskAnswered, ladoAskAt.Add(2*time.Minute))); err != nil {
		t.Fatalf("AddLadoAskAnswer other: %v", err)
	}
	for action, want := range map[string]int{"lado.ask.answered": 2, "lado.ask.resolved": 1} {
		if got := f.count(t, `SELECT COUNT(*) FROM lado_audit_events WHERE action = ?`, action); got != want {
			t.Errorf("audit events %s = %d, want %d", action, got, want)
		}
	}

	broken := ladoAskAnswerFixture("4", domain.LadoAskAnswered, ladoAskAt.Add(3*time.Minute))
	if err := f.s.AddLadoAskAnswer(ctx, broken, domain.LadoAuditEvent{Action: domain.LadoAskAuditAnswered}); err == nil {
		t.Fatal("an audit event without a time was accepted")
	}
	invalid := ladoAskAnswerFixture("5", domain.LadoAskResolved, ladoAskAt.Add(3*time.Minute))
	invalid.Answer = "sent anyway"
	if err := f.s.AddLadoAskAnswer(ctx, invalid, ladoAskAudit(domain.LadoAskResolved, ladoAskAt)); !errors.Is(err, domain.ErrLadoAskInvalid) {
		t.Fatalf("a resolved record with an answer: err = %v, want ErrLadoAskInvalid", err)
	}
	if got := f.count(t, `SELECT COUNT(*) FROM lado_ask_answers`); got != 3 {
		t.Fatalf("%d records, want 3: a failed audit or a refused record left a row", got)
	}
	if got := f.count(t, `SELECT COUNT(*) FROM lado_audit_events`); got != 3 {
		t.Fatalf("%d audit events, want 3", got)
	}

	byProject, err := f.s.LadoAskAnswersByProject(ctx, "ask", ladoAskAt, 50)
	if err != nil || len(byProject) != 2 || byProject[0].ID != resolved.ID || byProject[1].ID != answered.ID {
		t.Fatalf("LadoAskAnswersByProject = %+v, %v; want resolved then answered", byProject, err)
	}
	if byProject[1] != answered {
		t.Errorf("read back %+v\nwant %+v", byProject[1], answered)
	}
	if got, err := f.s.LadoAskAnswersByProject(ctx, "ask", ladoAskAt.Add(30*time.Second), 50); err != nil || len(got) != 1 {
		t.Errorf("records since a later time = %d, %v; want 1", len(got), err)
	}
	if got, err := f.s.LadoAskAnswersByProject(ctx, "ask", ladoAskAt, 1); err != nil || len(got) != 1 || got[0].ID != resolved.ID {
		t.Errorf("records with limit 1 = %+v, %v", got, err)
	}
	bySession, err := f.s.LadoAskAnswersBySession(ctx, "s-1")
	if err != nil || len(bySession) != 2 || bySession[0].ID != answered.ID || bySession[1].ID != resolved.ID {
		t.Fatalf("LadoAskAnswersBySession = %+v, %v; want answered then resolved", bySession, err)
	}
}

// The Ask reads keep only the project's Ask workers: not a session without a
// LADO client request id, not a gardener, plan or resolve worker, and not
// another project's worker.
func TestLadoAskReadsKeepOnlyAskWorkers(t *testing.T) {
	f := newLadoAskFixture(t)
	ctx := context.Background()
	entry := domain.LadoQueueEntryID("lado-queue-1")
	worker, workerChat := f.session(t, "ask", domain.LadoClientRequestID(entry, 1))
	part, _ := f.session(t, "ask", domain.LadoRunClientRequestID(domain.LadoRunRequest{
		Entry: entry, Role: domain.LadoRolePart, Part: "store", Attempt: 1}))
	excluded := map[string]string{
		"human":    "",
		"gardener": domain.LadoGardenerClientRequestID("ask", "run1", 1),
		"plan":     domain.LadoPlanWorkerClientRequestID("lado-plan-1", domain.LadoPlanRoleDesigner, 1),
		"resolve":  domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRoleMerge, Attempt: 1}),
	}
	excludedChats := map[string]string{}
	for name, id := range excluded {
		session, chat := f.session(t, "ask", id)
		excludedChats[name] = chat
		f.report(t, "rep-"+name, session, "ask", "needs_input", "question of "+name, ladoAskAt)
		f.activity(t, "act-"+name, chat, "approval", "pending", ladoAskAt)
	}
	otherWorker, otherChat := f.session(t, "other", domain.LadoClientRequestID("lado-queue-2", 1))
	f.report(t, "rep-other", otherWorker, "other", "needs_input", "other project", ladoAskAt)
	f.activity(t, "act-other", otherChat, "approval", "pending", ladoAskAt)

	f.report(t, "rep-old", worker, "ask", "needs_input", "too old", ladoAskAt.Add(-8*24*time.Hour))
	f.report(t, "rep-1", worker, "ask", "needs_input", "which base?", ladoAskAt)
	f.report(t, "rep-2", part, "ask", "checkpoint", "half way", ladoAskAt.Add(time.Minute))
	f.report(t, "rep-3", worker, "ask", "done", "finished", ladoAskAt.Add(2*time.Minute))
	f.report(t, "rep-4", part, "ask", "stuck", "blocked", ladoAskAt.Add(3*time.Minute))
	f.exec(t, `INSERT INTO reports (id, session_id, project_id, message, created_at, available_at) VALUES (?, ?, 'ask', 'plain', ?, ?)`,
		"rep-message", worker, ladoAskAt, ladoAskAt)

	since := ladoAskAt.Add(-domain.LadoAskWindow)
	sessions, err := f.s.LadoAskSessions(ctx, "ask", since)
	if err != nil {
		t.Fatalf("LadoAskSessions: %v", err)
	}
	var ids []domain.SessionID
	for _, session := range sessions {
		ids = append(ids, session.ID)
		if session.ProjectID != "ask" || session.Harness != domain.HarnessClaudeCode || session.ClientRequestID == "" ||
			session.IsTerminated || session.Activity != domain.ActivityActive || session.UpdatedAt.IsZero() {
			t.Errorf("session read back as %+v", session)
		}
	}
	if !slices.Equal(ids, []domain.SessionID{worker, part}) {
		t.Fatalf("LadoAskSessions = %v, want %v", ids, []domain.SessionID{worker, part})
	}

	reports, err := f.s.LadoAskReports(ctx, "ask", since)
	if err != nil {
		t.Fatalf("LadoAskReports: %v", err)
	}
	var reportIDs []string
	for _, r := range reports {
		reportIDs = append(reportIDs, r.ID)
	}
	if !slices.Equal(reportIDs, []string{"rep-1", "rep-2", "rep-3", "rep-4"}) {
		t.Fatalf("LadoAskReports = %v, want rep-1 to rep-4", reportIDs)
	}
	if r := reports[0]; r.SessionID != worker || r.ProjectID != "ask" || r.State != domain.ReportNeedsInput ||
		r.Note != "which base?" || !r.CreatedAt.Equal(ladoAskAt) {
		t.Errorf("report read back as %+v", r)
	}

	f.activity(t, "act-1", workerChat, "approval", "pending", ladoAskAt)
	f.activity(t, "act-2", workerChat, "user_input", "pending", ladoAskAt.Add(time.Minute))
	f.activity(t, "act-done", workerChat, "approval", "completed", ladoAskAt)
	f.activity(t, "act-cmd", workerChat, "command", "pending", ladoAskAt)
	pending, err := f.s.LadoAskPendingActivities(ctx, "ask")
	if err != nil {
		t.Fatalf("LadoAskPendingActivities: %v", err)
	}
	var activityIDs []string
	for _, p := range pending {
		activityIDs = append(activityIDs, p.Activity.ID)
		if p.SessionID != worker {
			t.Errorf("activity %s belongs to %s, want %s", p.Activity.ID, p.SessionID, worker)
		}
	}
	if !slices.Equal(activityIDs, []string{"act-1", "act-2"}) {
		t.Fatalf("LadoAskPendingActivities = %v, want act-1 and act-2", activityIDs)
	}
	if a := pending[0].Activity; a.ConversationID != workerChat || a.Kind != domain.ActivityKind("approval") ||
		a.Status != domain.ActivityStatus("pending") || a.RequestID != "req-act-1" || a.Summary != "summary act-1" ||
		string(a.Detail) != `{"decisions":["allow","deny"]}` {
		t.Errorf("activity read back as %+v", a)
	}
}

// A terminated worker stays in LadoAskSessions only while it changed within
// the window.
func TestLadoAskSessionsKeepRecentlyEndedWorkers(t *testing.T) {
	f := newLadoAskFixture(t)
	ctx := context.Background()
	recent, _ := f.session(t, "ask", domain.LadoClientRequestID("lado-queue-1", 1))
	old, _ := f.session(t, "ask", domain.LadoClientRequestID("lado-queue-2", 1))
	f.exec(t, `UPDATE sessions SET is_terminated = 1, updated_at = ? WHERE id = ?`, ladoAskAt, recent)
	f.exec(t, `UPDATE sessions SET is_terminated = 1, updated_at = ? WHERE id = ?`, ladoAskAt.Add(-8*24*time.Hour), old)
	sessions, err := f.s.LadoAskSessions(ctx, "ask", ladoAskAt.Add(-domain.LadoAskWindow))
	if err != nil || len(sessions) != 1 || sessions[0].ID != recent || !sessions[0].IsTerminated {
		t.Fatalf("LadoAskSessions = %+v, %v; want only the recently ended worker", sessions, err)
	}
}

// LatestLadoAskUserMessageAt reads only user messages from a human or sent in
// the developer's name; LadoAskRelaysDelivered reads only delivered relays.
func TestLadoAskUserMessagesAndRelays(t *testing.T) {
	f := newLadoAskFixture(t)
	ctx := context.Background()
	worker, chat := f.session(t, "ask", domain.LadoClientRequestID("lado-queue-1", 1))
	if _, ok, err := f.s.LatestLadoAskUserMessageAt(ctx, worker); ok || err != nil {
		t.Fatalf("no messages = (%v, %v), want none", ok, err)
	}
	f.message(t, "m-human", chat, "user", "human", false, ladoAskAt)
	f.message(t, "m-authored", chat, "user", "automation", true, ladoAskAt.Add(time.Minute))
	f.message(t, "m-daemon", chat, "user", "daemon", false, ladoAskAt.Add(2*time.Minute))
	f.message(t, "m-assistant", chat, "assistant", "provider", false, ladoAskAt.Add(3*time.Minute))
	at, ok, err := f.s.LatestLadoAskUserMessageAt(ctx, worker)
	if err != nil || !ok || !at.Equal(ladoAskAt.Add(time.Minute)) {
		t.Fatalf("LatestLadoAskUserMessageAt = (%v, %v, %v), want the authored_by_user message's time", at, ok, err)
	}

	// The answers the Ask list sent itself are no developer message: they
	// would close the worker's other questions.
	for i, head := range domain.LadoAskAnswerHeads() {
		f.seq++
		f.exec(t, `INSERT INTO conversation_messages (id, conversation_id, sequence, revision, role, origin, text, created_at, updated_at,
			authored_by_user) VALUES (?, ?, ?, 1, 'user', 'automation', ?, ?, ?, 1)`,
			fmt.Sprintf("m-ask-%d", i), chat, f.seq, head+"\n\nquestion", ladoAskAt.Add(4*time.Minute), ladoAskAt.Add(4*time.Minute))
	}
	if at, ok, err := f.s.LatestLadoAskUserMessageAt(ctx, worker); err != nil || !ok || !at.Equal(ladoAskAt.Add(time.Minute)) {
		t.Fatalf("LatestLadoAskUserMessageAt after Ask answers = (%v, %v, %v), want the earlier developer message's time", at, ok, err)
	}

	// The relays are written straight into the table: the raw connection
	// does not enforce lado_relays' foreign key to lado_tasks.
	relay := func(id, project, state string, delivered any) {
		f.exec(t, `INSERT INTO lado_relays (id, task_id, project_id, orchestrator_session_id, worker_session_id, instruction,
			evidence, evidence_message_id, evidence_at, state, created_at, delivered_at)
			VALUES (?, 'lado-task-1', ?, 'orchestrator-1', ?, 'go on', 'go on', 'msg-1', ?, ?, ?, ?)`,
			id, project, worker, ladoAskAt, state, ladoAskAt, delivered)
	}
	relay("lado-relay-1", "ask", "delivered", ladoAskAt.Add(5*time.Minute))
	relay("lado-relay-2", "ask", "sending", nil)
	relay("lado-relay-3", "ask", "failed", nil)
	relay("lado-relay-4", "other", "delivered", ladoAskAt.Add(5*time.Minute))
	relays, err := f.s.LadoAskRelaysDelivered(ctx, "ask", ladoAskAt)
	if err != nil || len(relays) != 1 || relays[0].SessionID != worker || !relays[0].DeliveredAt.Equal(ladoAskAt.Add(5*time.Minute)) {
		t.Fatalf("LadoAskRelaysDelivered = %+v, %v; want the delivered relay", relays, err)
	}
	if got, err := f.s.LadoAskRelaysDelivered(ctx, "ask", ladoAskAt.Add(6*time.Minute)); err != nil || len(got) != 0 {
		t.Errorf("relays since after the delivery = %+v, %v", got, err)
	}
	if got, err := f.s.LadoAskRelaysDelivered(ctx, "other", ladoAskAt); err != nil || len(got) != 1 {
		t.Errorf("relays of the other project = %+v, %v; want only its own", got, err)
	}
}
