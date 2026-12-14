package ladoask

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// realFixture is the service on a real database.
type realFixture struct {
	*Service
	store     *sqlite.Store
	raw       *sql.DB
	messenger *fakeMessenger
	chat      *fakeChat
	now       time.Time
	seq       int64
}

func newRealFixture(t *testing.T) *realFixture {
	t.Helper()
	dir := t.TempDir()
	store := sqlitetest.MustOpenAt(t, dir)
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: string(project), Path: "/tmp/demo", RegisteredAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetLadoMode(ctx, project, true, now); err != nil {
		t.Fatal(err)
	}
	f := &realFixture{store: store, raw: raw, messenger: &fakeMessenger{}, chat: &fakeChat{}, now: now}
	f.Service = New(Deps{
		Store: store, Messenger: f.messenger, Chat: f.chat,
		Now: func() time.Time { return f.now },
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return f
}

func (f *realFixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := f.raw.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

// worker creates a chat worker session with client request id crid and its
// conversation.
func (f *realFixture) worker(t *testing.T, crid string) (domain.SessionID, string) {
	t.Helper()
	ctx := context.Background()
	at := f.now.Add(-time.Hour)
	session, err := f.store.CreateSession(ctx, domain.SessionRecord{
		ProjectID: project, Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, Mode: domain.SessionModeChat,
		Activity:  domain.Activity{State: domain.ActivityActive, LastActivityAt: at},
		Metadata:  domain.SessionMetadata{Branch: "feat/x", WorkspacePath: "/ws"},
		CreatedAt: at, UpdatedAt: at,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE sessions SET client_request_id = ? WHERE id = ?`, crid, session.ID)
	conversation, err := f.store.CreateConversation(ctx, "conversation-"+string(session.ID), domain.ConversationScopeSession, project, session.ID, at)
	if err != nil {
		t.Fatal(err)
	}
	return session.ID, conversation.ID
}

func (f *realFixture) report(t *testing.T, id string, session domain.SessionID, state domain.ReportState, text string, at time.Time) {
	t.Helper()
	f.exec(t, `INSERT INTO reports (id, session_id, project_id, state, note, created_at, available_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, session, project, state, text, at, at)
}

func (f *realFixture) approval(t *testing.T, id, conversation string, at time.Time) {
	t.Helper()
	f.seq++
	f.exec(t, `INSERT INTO conversation_activities (id, conversation_id, sequence, revision, kind, status, summary, detail_json,
		request_id, created_at, updated_at) VALUES (?, ?, ?, 1, 'approval', 'pending', 'Run npm test?', ?, ?, ?, ?)`,
		id, conversation, f.seq, `{"decisions":[{"id":"accept","label":"Allow once"}]}`, "req-"+id, at, at)
}

func (f *realFixture) message(t *testing.T, id, conversation string, at time.Time) {
	t.Helper()
	f.seq++
	f.exec(t, `INSERT INTO conversation_messages (id, conversation_id, sequence, revision, role, origin, text, created_at, updated_at,
		authored_by_user) VALUES (?, ?, ?, 1, 'user', 'daemon', 'hi', ?, ?, 1)`, id, conversation, f.seq, at, at)
}

func TestRealStoreAnswerAndClose(t *testing.T) {
	f := newRealFixture(t)
	ctx := context.Background()
	w1, conv1 := f.worker(t, execID)
	w2, conv2 := f.worker(t, partID)
	plan, _ := f.worker(t, planner)
	f.report(t, "r1", w1, domain.ReportNeedsInput, note, f.now.Add(-30*time.Minute))
	f.report(t, "r2", w1, domain.ReportNeedsInput, note+" ", f.now.Add(-20*time.Minute))
	f.report(t, "r3", plan, domain.ReportNeedsInput, note, f.now.Add(-20*time.Minute))
	f.report(t, "r4", w2, domain.ReportNeedsInput, "other question", f.now.Add(-20*time.Minute))
	f.approval(t, "a1", conv1, f.now.Add(-10*time.Minute))

	v, err := f.List(ctx, project)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Workers) != 2 || len(v.Open) != 3 {
		t.Fatalf("view = %+v", v)
	}
	if a := v.Open[0]; a.SessionID != w1 || a.RepeatCount != 2 || a.Question != note+" " {
		t.Fatalf("first ask = %+v", a)
	}

	// The developer writes to w2 in the chat: its question closes.
	f.message(t, "m1", conv2, f.now.Add(-time.Minute))
	// The needs_input question of w1 is answered in the Ask list.
	v, err = f.Answer(ctx, AnswerInput{ProjectID: project, SessionID: w1, Key: domain.LadoNeedsInputAskKey(note), Text: "Postgres"})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Open) != 1 || v.Open[0].Kind != domain.LadoAskChatApproval {
		t.Fatalf("open = %+v", v.Open)
	}
	if len(f.messenger.sent) != 1 || f.messenger.sent[0].session != w1 || !f.messenger.sent[0].options.AuthoredByUser {
		t.Fatalf("sent = %+v", f.messenger.sent)
	}
	v, err = f.Answer(ctx, AnswerInput{ProjectID: project, SessionID: w1, Key: v.Open[0].Key, DecisionID: "accept"})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.chat.calls) != 1 || f.chat.calls[0].requestID != "req-a1" || len(v.Open) != 0 {
		t.Fatalf("calls %+v, open %+v", f.chat.calls, v.Open)
	}
	if len(v.Resolved) != 3 {
		t.Fatalf("resolved = %+v", v.Resolved)
	}
	var byMessage, answered int
	for _, c := range v.Resolved {
		switch {
		case c.By == domain.LadoAskClosedByChatMessage && c.SessionID == w2:
			byMessage++
		case c.Outcome == domain.LadoAskAnswered && c.SessionID == w1:
			answered++
		}
	}
	if byMessage != 1 || answered != 2 {
		t.Fatalf("resolved = %+v", v.Resolved)
	}
	var audits int
	if err := f.raw.QueryRow(`SELECT COUNT(*) FROM lado_audit_events WHERE action = ?`, domain.LadoAskAuditAnswered).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 2 {
		t.Fatalf("audits = %d", audits)
	}
	counts, err := f.Counts(ctx)
	if err != nil || len(counts) != 1 || counts[0].Open != 0 {
		t.Fatalf("counts = %+v, %v", counts, err)
	}
	line, ok := f.ReportBrief(ctx, domain.ReportRecord{SessionID: w1, ProjectID: project, State: domain.ReportNeedsInput, Note: note})
	if !ok || line != domain.LadoNoticeAskIn(domain.LadoResponseLanguageKorean, 0) {
		t.Fatalf("brief = %q, %v", line, ok)
	}
}

// An answer the Ask list sent is a developer message in the worker's chat, but
// it answers only its own question: the worker's other open question neither
// closes as "answered in the chat" nor starts counting its repeats again.
func TestRealStoreAskAnswerKeepsOtherQuestionsOpen(t *testing.T) {
	f := newRealFixture(t)
	ctx := context.Background()
	w1, conv1 := f.worker(t, execID)
	f.messenger.onSend = func(id domain.SessionID, message string) {
		if id != w1 {
			t.Fatalf("sent to %s, want %s", id, w1)
		}
		f.seq++
		f.exec(t, `INSERT INTO conversation_messages (id, conversation_id, sequence, revision, role, origin, text, created_at, updated_at,
			authored_by_user) VALUES (?, ?, ?, 1, 'user', 'automation', ?, ?, ?, 1)`,
			"m-ask", conv1, f.seq, message, f.now, f.now)
	}
	const other = "Which port should the service listen on?"
	f.report(t, "r1", w1, domain.ReportNeedsInput, note, f.now.Add(-30*time.Minute))
	f.report(t, "r2", w1, domain.ReportNeedsInput, other, f.now.Add(-20*time.Minute))

	v, err := f.Answer(ctx, AnswerInput{ProjectID: project, SessionID: w1, Key: domain.LadoNeedsInputAskKey(note), Text: "Postgres"})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.messenger.sent) != 1 {
		t.Fatalf("sent = %+v", f.messenger.sent)
	}
	if len(v.Open) != 1 || v.Open[0].Key != domain.LadoNeedsInputAskKey(other) || v.Open[0].RepeatCount != 1 {
		t.Fatalf("open = %+v", v.Open)
	}
	if len(v.Resolved) != 1 || v.Resolved[0].Outcome != domain.LadoAskAnswered || v.Resolved[0].Key != domain.LadoNeedsInputAskKey(note) {
		t.Fatalf("resolved = %+v", v.Resolved)
	}

	// The worker asks the other question again after the answer: both asks count.
	f.now = f.now.Add(time.Minute)
	f.report(t, "r3", w1, domain.ReportNeedsInput, other, f.now)
	v, err = f.List(ctx, project)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Open) != 1 || v.Open[0].RepeatCount != 2 || len(v.Resolved) != 1 {
		t.Fatalf("view = open %+v, resolved %+v", v.Open, v.Resolved)
	}
}
