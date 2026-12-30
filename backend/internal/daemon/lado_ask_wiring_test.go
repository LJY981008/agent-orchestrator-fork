package daemon

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoask"
	reportsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/report"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// ladoAskSent is one message the fake session manager was asked to deliver.
type ladoAskSent struct {
	session domain.SessionID
	message string
	options ports.MessageDeliveryOptions
}

// fakeLadoAskSessionManager stands in for the session manager: it sends
// with and without options.
type fakeLadoAskSessionManager struct {
	sent []ladoAskSent
}

func (m *fakeLadoAskSessionManager) Send(_ context.Context, id domain.SessionID, message string, _ *ports.SpawnAttachment) error {
	m.sent = append(m.sent, ladoAskSent{session: id, message: message})
	return nil
}

func (m *fakeLadoAskSessionManager) SendWithOptions(_ context.Context, id domain.SessionID, message string, _ *ports.SpawnAttachment, options ports.MessageDeliveryOptions) error {
	m.sent = append(m.sent, ladoAskSent{session: id, message: message, options: options})
	return nil
}

// plainLadoAskSender sends without options only.
type plainLadoAskSender struct{}

func (plainLadoAskSender) Send(context.Context, domain.SessionID, string, *ports.SpawnAttachment) error {
	return nil
}

// ladoAskFixture is a real database with a LADO mode project and a project
// without LADO mode.
type ladoAskFixture struct {
	store *sqlite.Store
	raw   *sql.DB
	now   time.Time
}

func newLadoAskFixture(t *testing.T) *ladoAskFixture {
	t.Helper()
	dir := t.TempDir()
	store := sqlitetest.MustOpenAt(t, dir)
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	f := &ladoAskFixture{store: store, raw: raw, now: time.Now().UTC().Truncate(time.Second)}
	ctx := context.Background()
	for _, p := range []domain.ProjectID{"lado-proj", "plain-proj"} {
		if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: string(p), Path: "/tmp/" + string(p), RegisteredAt: f.now}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.SetLadoMode(ctx, "lado-proj", true, f.now); err != nil {
		t.Fatal(err)
	}
	return f
}

// session creates a live chat session; crid is its client request id, empty
// for one a person opened.
func (f *ladoAskFixture) session(t *testing.T, project domain.ProjectID, kind domain.SessionKind, crid string) domain.SessionID {
	t.Helper()
	at := f.now.Add(-time.Hour)
	rec, err := f.store.CreateSession(context.Background(), domain.SessionRecord{
		ProjectID: project, Kind: kind, Harness: domain.HarnessClaudeCode, Mode: domain.SessionModeChat,
		Activity:  domain.Activity{State: domain.ActivityIdle, LastActivityAt: at},
		Metadata:  domain.SessionMetadata{Branch: "feat/x", WorkspacePath: "/ws"},
		CreatedAt: at, UpdatedAt: at,
	})
	if err != nil {
		t.Fatal(err)
	}
	if crid != "" {
		if _, err := f.raw.Exec(`UPDATE sessions SET client_request_id = ? WHERE id = ?`, crid, rec.ID); err != nil {
			t.Fatal(err)
		}
	}
	return rec.ID
}

func (f *ladoAskFixture) report(t *testing.T, id string, project domain.ProjectID, session domain.SessionID, state domain.ReportState, note string) {
	t.Helper()
	at := f.now.Add(-10 * time.Minute)
	if _, err := f.raw.Exec(`INSERT INTO reports (id, session_id, project_id, state, note, created_at, available_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, session, project, state, note, at, at); err != nil {
		t.Fatal(err)
	}
}

// TestLadoAskBriefWiring: through the Brief hook the daemon wires, only the
// needs-input report of an execution worker in a LADO mode project reaches
// the orchestrator as the one-line notice; the others keep their notes.
func TestLadoAskBriefWiring(t *testing.T) {
	ctx := context.Background()
	f := newLadoAskFixture(t)
	entry := domain.LadoQueueEntryID("lado-entry-1")
	execCRID := domain.LadoClientRequestID(entry, 1)
	resolveCRID := domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRoleMerge, Attempt: 1})

	orchestrator := f.session(t, "lado-proj", domain.KindOrchestrator, "")
	exec := f.session(t, "lado-proj", domain.KindWorker, execCRID)
	human := f.session(t, "lado-proj", domain.KindWorker, "")
	resolve := f.session(t, "lado-proj", domain.KindWorker, resolveCRID)
	plainOrchestrator := f.session(t, "plain-proj", domain.KindOrchestrator, "")
	plainExec := f.session(t, "plain-proj", domain.KindWorker, domain.LadoClientRequestID("lado-entry-2", 1))

	const (
		asked      = "Which port should the dev server use? ASKED-EXEC"
		checkpoint = "Halfway through the store. CHECKPOINT-EXEC"
		humanNote  = "Should I keep the old flag? ASKED-HUMAN"
		resolveQ   = "The conflict needs a person. ASKED-RESOLVE"
		plainNote  = "Which branch? ASKED-PLAIN"
	)
	f.report(t, "r-exec", "lado-proj", exec, domain.ReportNeedsInput, asked)
	f.report(t, "r-check", "lado-proj", exec, domain.ReportCheckpoint, checkpoint)
	f.report(t, "r-human", "lado-proj", human, domain.ReportNeedsInput, humanNote)
	f.report(t, "r-resolve", "lado-proj", resolve, domain.ReportNeedsInput, resolveQ)
	f.report(t, "r-plain", "plain-proj", plainExec, domain.ReportNeedsInput, plainNote)

	ask := wireLadoAsk(f.store, &fakeLadoAskSessionManager{}, nil, ladoResponseLanguage(config.Config{}, slog.New(slog.DiscardHandler)), slog.New(slog.DiscardHandler))
	coordinator := reportsvc.NewCoordinator(reportsvc.CoordinatorDeps{Store: f.store, Brief: ask.ReportBrief})

	batch, err := coordinator.PreparePiggyback(ctx, orchestrator)
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Reports) != 4 {
		t.Fatalf("reports = %+v", batch.Reports)
	}
	body := batch.Render()
	notice := domain.LadoNoticeAskIn(domain.LadoResponseLanguageKorean, 0)
	if !strings.HasPrefix(notice, domain.LadoNoticePrefix) || !strings.Contains(body, notice) {
		t.Fatalf("body has no notice %q:\n%s", notice, body)
	}
	if strings.Contains(body, "ASKED-EXEC") {
		t.Fatalf("the execution worker's question reached the orchestrator:\n%s", body)
	}
	for _, kept := range []string{checkpoint, humanNote, resolveQ} {
		if !strings.Contains(body, kept) {
			t.Fatalf("body lost %q:\n%s", kept, body)
		}
	}
	for _, r := range batch.Reports {
		if r.ID == "r-exec" && r.Note != notice {
			t.Fatalf("exec report note = %q", r.Note)
		}
	}
	// The stored note stays the worker's, for the Ask tab.
	var stored string
	if err := f.raw.QueryRow(`SELECT note FROM reports WHERE id = 'r-exec'`).Scan(&stored); err != nil || stored != asked {
		t.Fatalf("stored note = %q, %v", stored, err)
	}

	plain, err := coordinator.PreparePiggyback(ctx, plainOrchestrator)
	if err != nil {
		t.Fatal(err)
	}
	if len(plain.Reports) != 1 || !strings.Contains(plain.Render(), plainNote) || strings.Contains(plain.Render(), domain.LadoNoticePrefix) {
		t.Fatalf("plain project batch:\n%s", plain.Render())
	}
}

// TestLadoAskAnswerWiring: an answer goes to the worker through the session
// manager as a message the developer wrote, with no sender session; a sender
// that cannot deliver with options fails the answer and keeps the question.
func TestLadoAskAnswerWiring(t *testing.T) {
	ctx := context.Background()
	f := newLadoAskFixture(t)
	exec := f.session(t, "lado-proj", domain.KindWorker, domain.LadoClientRequestID("lado-entry-1", 1))
	const asked = "Which port should the dev server use?"
	f.report(t, "r-exec", "lado-proj", exec, domain.ReportNeedsInput, asked)
	key := domain.LadoNeedsInputAskKey(asked)
	language := ladoResponseLanguage(config.Config{}, slog.New(slog.DiscardHandler))

	plain := wireLadoAsk(f.store, plainLadoAskSender{}, nil, language, slog.New(slog.DiscardHandler))
	_, err := plain.Answer(ctx, ladoAskAnswerInput(exec, key))
	var typed *apierr.Error
	if !errors.As(err, &typed) || typed.Code != domain.LadoAskDeliveryFailed {
		t.Fatalf("answer without options = %v", err)
	}

	manager := &fakeLadoAskSessionManager{}
	ask := wireLadoAsk(f.store, manager, nil, language, slog.New(slog.DiscardHandler))
	view, err := ask.Answer(ctx, ladoAskAnswerInput(exec, key))
	if err != nil {
		t.Fatal(err)
	}
	if len(manager.sent) != 1 {
		t.Fatalf("sent = %+v", manager.sent)
	}
	sent := manager.sent[0]
	if sent.session != exec || !sent.options.AuthoredByUser || sent.options.SenderSessionID != "" || sent.options.SenderName != "" ||
		!strings.Contains(sent.message, "Port 3002.") || !strings.Contains(sent.message, asked) {
		t.Fatalf("sent = %+v", sent)
	}
	if len(view.Open) != 0 || len(view.Resolved) != 1 || view.Resolved[0].Outcome != domain.LadoAskAnswered {
		t.Fatalf("view = %+v", view)
	}
}

func ladoAskAnswerInput(session domain.SessionID, key string) ladoask.AnswerInput {
	return ladoask.AnswerInput{ProjectID: "lado-proj", SessionID: session, Key: key, Text: "Port 3002."}
}

// TestLadoAskReportQuestionWiring: a done report with questions, through the
// report service wired with the Ask list as its question hook, is a done
// report and puts the questions in the Ask list apart from the open ones; an
// answer is not sent to the worker but queued as the orchestrator's notice.
// A worker of a project without LADO mode cannot attach questions.
func TestLadoAskReportQuestionWiring(t *testing.T) {
	ctx := context.Background()
	f := newLadoAskFixture(t)
	exec := f.session(t, "lado-proj", domain.KindWorker, domain.LadoClientRequestID("lado-entry-1", 1))
	plainExec := f.session(t, "plain-proj", domain.KindWorker, domain.LadoClientRequestID("lado-entry-2", 1))
	manager := &fakeLadoAskSessionManager{}
	ask := wireLadoAsk(f.store, manager, nil, ladoResponseLanguage(config.Config{}, slog.New(slog.DiscardHandler)), slog.New(slog.DiscardHandler))
	reports := reportsvc.New(reportsvc.Deps{Store: f.store, Questions: ask})

	const question = "Keep the old flag as an alias?"
	created, err := reports.Create(ctx, reportsvc.CreateInput{SessionID: exec, State: domain.ReportDone, Note: "finished", Questions: []string{question}})
	if err != nil {
		t.Fatal(err)
	}
	if created.State != domain.ReportDone || created.SettlementDeadline.IsZero() {
		t.Fatalf("report = %+v", created)
	}
	_, err = reports.Create(ctx, reportsvc.CreateInput{SessionID: plainExec, State: domain.ReportDone, Note: "finished", Questions: []string{question}})
	var typed *apierr.Error
	if !errors.As(err, &typed) || typed.Code != domain.LadoReportQuestionUnsupported {
		t.Fatalf("plain project = %v", err)
	}

	view, err := ask.List(ctx, "lado-proj")
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Open) != 0 || len(view.NonBlocking) != 1 || view.NonBlocking[0].Question != question || view.NonBlocking[0].SessionID != exec {
		t.Fatalf("view = %+v", view)
	}
	view, err = ask.Answer(ctx, ladoask.AnswerInput{ProjectID: "lado-proj", SessionID: exec, Key: view.NonBlocking[0].Key, Text: "Yes, for one release."})
	if err != nil {
		t.Fatal(err)
	}
	if len(manager.sent) != 0 || len(view.NonBlocking) != 0 {
		t.Fatalf("sent %+v, view %+v", manager.sent, view)
	}
	var text string
	if err := f.raw.QueryRow(`SELECT text FROM lado_orchestrator_notices WHERE notice_key LIKE 'lado-ask-answer:%'`).Scan(&text); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(text, domain.LadoNoticePrefix) || !strings.Contains(text, "> "+question) || !strings.Contains(text, "> Yes, for one release.") {
		t.Fatalf("notice = %q", text)
	}
}

// TestLadoAskQuestionCheckWiring (#192): through the CheckNote hook the
// daemon wires, the needs-input report of an execution worker in a LADO mode
// project must be one question, or it is refused and not stored; a worker of
// a project without LADO mode is not checked.
func TestLadoAskQuestionCheckWiring(t *testing.T) {
	ctx := context.Background()
	f := newLadoAskFixture(t)
	exec := f.session(t, "lado-proj", domain.KindWorker, domain.LadoClientRequestID("lado-entry-1", 1))
	plainExec := f.session(t, "plain-proj", domain.KindWorker, domain.LadoClientRequestID("lado-entry-2", 1))
	ask := wireLadoAsk(f.store, &fakeLadoAskSessionManager{}, nil, ladoResponseLanguage(config.Config{}, slog.New(slog.DiscardHandler)), slog.New(slog.DiscardHandler))
	reports := reportsvc.New(reportsvc.Deps{Store: f.store, Questions: ask, CheckNote: ask.CheckReport})

	const statement = "Tests pass. (A) merge (B) wait"
	_, err := reports.Create(ctx, reportsvc.CreateInput{SessionID: exec, State: domain.ReportNeedsInput, Note: statement})
	var typed *apierr.Error
	if !errors.As(err, &typed) || typed.Code != domain.LadoAskQuestionFormatCode || typed.Kind != apierr.KindInvalid ||
		!strings.Contains(typed.Message, "ao report --stuck") {
		t.Fatalf("statement = %v", err)
	}
	if _, err := reports.Create(ctx, reportsvc.CreateInput{SessionID: exec, State: domain.ReportNeedsInput, Note: "Merge now?\nOptions: merge / wait\nRecommendation: merge"}); err != nil {
		t.Fatal(err)
	}
	if _, err := reports.Create(ctx, reportsvc.CreateInput{SessionID: plainExec, State: domain.ReportNeedsInput, Note: statement}); err != nil {
		t.Fatalf("plain project = %v", err)
	}
	notes := map[domain.SessionID][]string{}
	rows, err := f.raw.Query(`SELECT session_id, note FROM reports`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id domain.SessionID
		var n string
		if err := rows.Scan(&id, &n); err != nil {
			t.Fatal(err)
		}
		notes[id] = append(notes[id], n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(notes) != 2 || !slices.Equal(notes[exec], []string{"Merge now?\nOptions: merge / wait\nRecommendation: merge"}) || !slices.Equal(notes[plainExec], []string{statement}) {
		t.Fatalf("stored notes = %q", notes)
	}

	// The daemon passes the hook to the report service it builds.
	src, err := os.ReadFile("daemon.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "CheckNote: ladoAsk.CheckReport") {
		t.Fatal("daemon.go does not wire ladoAsk.CheckReport into the report service")
	}
}
