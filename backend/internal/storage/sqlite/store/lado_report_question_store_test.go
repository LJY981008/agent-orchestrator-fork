package store_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func ladoReportQuestionsFixture(session domain.SessionID, at time.Time, ids []string, texts ...string) []domain.LadoReportQuestion {
	out := make([]domain.LadoReportQuestion, len(texts))
	for i, text := range texts {
		out[i] = domain.LadoReportQuestion{
			ID: domain.LadoReportQuestionIDPrefix + ids[i], ProjectID: "ask", SessionID: session,
			TaskID: "lado-task-1", Issue: 191, Position: i, Question: text, CreatedAt: at,
		}
	}
	return out
}

func ladoReportQuestionDone(id string, session domain.SessionID, at time.Time) domain.ReportRecord {
	return domain.ReportRecord{
		ID: id, SessionID: session, ProjectID: "ask", State: domain.ReportDone, Note: "done " + id,
		Outputs:   []domain.ReportOutput{{Kind: domain.ReportOutputPRCreated, Reference: "https://github.com/o/r/pull/1"}},
		CreatedAt: at, DeliveryState: domain.ReportPending, AvailableAt: at,
		SettlementDeadline: at.Add(time.Hour), RepeatCount: 1,
	}
}

// A report written with its questions reads back the same as the same report
// written by CreateReport, and its questions are in the same transaction in
// their order. When a question cannot be written, the report is not either.
// A question the session already has open with the same text is not added
// again; once it has a record, the same text opens a new question.
func TestCreateReportWithLadoQuestions(t *testing.T) {
	f := newLadoAskFixture(t)
	ctx := context.Background()
	session, _ := f.session(t, "ask", "lado:lado-queue-1/1")

	plain := ladoReportQuestionDone("rpt_plain", session, ladoAskAt)
	if _, err := f.s.CreateReport(ctx, plain); err != nil {
		t.Fatal(err)
	}
	withQuestions := ladoReportQuestionDone("rpt_q", session, ladoAskAt)
	questions := ladoReportQuestionsFixture(session, ladoAskAt, []string{"1", "2"}, "후속 이슈로 올릴까요?\n  둘째 줄 ", "second")
	created, added, err := f.s.CreateReportWithLadoQuestions(ctx, withQuestions, questions)
	if err != nil {
		t.Fatalf("CreateReportWithLadoQuestions: %v", err)
	}
	if len(added) != 2 || created.ID != "rpt_q" {
		t.Fatalf("created %+v, added %d", created, len(added))
	}
	want, _, err := f.s.GetReport(ctx, "rpt_plain")
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := f.s.GetReport(ctx, "rpt_q")
	if err != nil || !ok {
		t.Fatalf("GetReport: ok=%v err=%v", ok, err)
	}
	got.ID, want.ID = "", ""
	got.Note, want.Note = "", ""
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("report with questions = %+v\nwant the plain report %+v", got, want)
	}
	open, err := f.s.ListOpenLadoReportQuestions(ctx, "ask")
	if err != nil || len(open) != 2 {
		t.Fatalf("open questions = %+v, %v", open, err)
	}
	for i, q := range open {
		if q.ReportID != "rpt_q" || q.Position != i || q.Question != questions[i].Question || q.SessionID != session || q.TaskID != "lado-task-1" || q.Issue != 191 {
			t.Errorf("question %d = %+v", i, q)
		}
	}
	if other, err := f.s.ListOpenLadoReportQuestions(ctx, "other"); err != nil || len(other) != 0 {
		t.Errorf("other project questions = %+v, %v", other, err)
	}

	// The same text again while it is open: the report is written, the
	// question is not added again.
	again := ladoReportQuestionsFixture(session, ladoAskAt.Add(time.Minute), []string{"3", "4"}, "second", "third")
	_, added, err = f.s.CreateReportWithLadoQuestions(ctx, ladoReportQuestionDone("rpt_again", session, ladoAskAt.Add(time.Minute)), again)
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != 1 || added[0].Question != "third" {
		t.Fatalf("added = %+v, want only third", added)
	}
	if got := f.count(t, `SELECT COUNT(*) FROM lado_report_questions WHERE question = 'second'`); got != 1 {
		t.Errorf("%d rows of the same open question, want 1", got)
	}

	// A failing question insert (a second row with an existing id) leaves no
	// report behind.
	broken := ladoReportQuestionsFixture(session, ladoAskAt, []string{"1"}, "new text")
	if _, _, err := f.s.CreateReportWithLadoQuestions(ctx, ladoReportQuestionDone("rpt_broken", session, ladoAskAt), broken); err == nil {
		t.Fatal("a question with an existing id was accepted")
	}
	if _, ok, err := f.s.GetReport(ctx, "rpt_broken"); err != nil || ok {
		t.Fatalf("the report of a failed question insert exists: ok=%v err=%v", ok, err)
	}
	invalid := ladoReportQuestionsFixture(session, ladoAskAt, []string{"9"}, " ")
	if _, _, err := f.s.CreateReportWithLadoQuestions(ctx, ladoReportQuestionDone("rpt_invalid", session, ladoAskAt), invalid); err == nil {
		t.Fatal("an empty question was accepted")
	}

	// Once the question has a record, the same text opens a new question.
	answer := domain.LadoAskAnswer{
		ID: domain.LadoAskAnswerIDPrefix + "rq-1", ProjectID: "ask", SessionID: session,
		AskKey: domain.LadoReportQuestionAskKey(open[1].ID), Kind: domain.LadoAskReportQuestion,
		Outcome: domain.LadoAskResolved, Question: "second", CreatedAt: ladoAskAt.Add(2 * time.Minute),
	}
	if err := f.s.AddLadoAskAnswer(ctx, answer, ladoAskAudit(domain.LadoAskResolved, ladoAskAt.Add(2*time.Minute))); err != nil {
		t.Fatal(err)
	}
	_, added, err = f.s.CreateReportWithLadoQuestions(ctx, ladoReportQuestionDone("rpt_third", session, ladoAskAt.Add(3*time.Minute)),
		ladoReportQuestionsFixture(session, ladoAskAt.Add(3*time.Minute), []string{"5"}, "second"))
	if err != nil || len(added) != 1 {
		t.Fatalf("a closed question's text again: added %d, %v", len(added), err)
	}
	open, err = f.s.ListOpenLadoReportQuestions(ctx, "ask")
	if err != nil || len(open) != 3 || open[0].ID != questions[0].ID || open[1].Question != "third" || open[2].ID != domain.LadoReportQuestionIDPrefix+"5" {
		t.Fatalf("open questions after the record = %+v, %v", open, err)
	}
}

// An answer to a report question goes with its audit event and its notice in
// one transaction; a second record of the same question is refused and
// writes nothing.
func TestAddLadoAskAnswerWithNotice(t *testing.T) {
	f := newLadoAskFixture(t)
	ctx := context.Background()
	answer := domain.LadoAskAnswer{
		ID: domain.LadoAskAnswerIDPrefix + "1", ProjectID: "ask", SessionID: "s-1",
		AskKey: domain.LadoReportQuestionAskKey(domain.LadoReportQuestionIDPrefix + "1"), Kind: domain.LadoAskReportQuestion,
		Outcome: domain.LadoAskAnswered, TaskID: "lado-task-1", Issue: 191, Question: "q", Answer: "a", CreatedAt: ladoAskAt,
	}
	notice := domain.LadoOrchestratorNotice{ProjectID: "ask", Key: domain.LadoAskAnswerNoticeKey(answer.ID), Text: "LADO 알림: x\n질문:\n> q"}
	if err := f.s.AddLadoAskAnswerWithNotice(ctx, answer, ladoAskAudit(domain.LadoAskAnswered, ladoAskAt), notice); err != nil {
		t.Fatalf("AddLadoAskAnswerWithNotice: %v", err)
	}
	second := answer
	second.ID = domain.LadoAskAnswerIDPrefix + "2"
	secondNotice := notice
	secondNotice.Key = domain.LadoAskAnswerNoticeKey(second.ID)
	if err := f.s.AddLadoAskAnswerWithNotice(ctx, second, ladoAskAudit(domain.LadoAskAnswered, ladoAskAt), secondNotice); err == nil {
		t.Fatal("a second answer was accepted")
	}
	broken := answer
	broken.ID = domain.LadoAskAnswerIDPrefix + "3"
	broken.AskKey = domain.LadoReportQuestionAskKey(domain.LadoReportQuestionIDPrefix + "3")
	if err := f.s.AddLadoAskAnswerWithNotice(ctx, broken, domain.LadoAuditEvent{Action: domain.LadoAskAuditAnswered}, notice); err == nil {
		t.Fatal("an audit event without a time was accepted")
	}
	if got := f.count(t, `SELECT COUNT(*) FROM lado_ask_answers`); got != 1 {
		t.Errorf("%d records, want 1", got)
	}
	if got := f.count(t, `SELECT COUNT(*) FROM lado_audit_events`); got != 1 {
		t.Errorf("%d audit events, want 1", got)
	}
	notices, err := f.s.ListLadoOrchestratorNotices(ctx, "ask")
	if err != nil || len(notices) != 1 || notices[0].Key != "lado-ask-answer:"+answer.ID || notices[0].Text != notice.Text || notices[0].OccurredAt.IsZero() {
		t.Fatalf("notices = %+v, %v", notices, err)
	}
}
