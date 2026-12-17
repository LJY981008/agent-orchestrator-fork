package ladoask

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	reportsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/report"
)

var _ reportsvc.ReportQuestions = (*Service)(nil)

const (
	question1 = "  Keep the old flag as an alias?\nIt costs one line. "
	question2 = "Follow-up: drop the v1 endpoint?"
)

// reportQuestions makes session id report done with questions through the
// hook, as the report service does.
func (f *fixture) reportQuestions(t *testing.T, id domain.SessionID, questions ...string) error {
	t.Helper()
	ctx := context.Background()
	session, ok, err := f.store.GetSession(ctx, id)
	if err != nil || !ok {
		t.Fatalf("session %s: %v %v", id, ok, err)
	}
	rec := domain.ReportRecord{
		ID: "rpt-" + string(id), SessionID: id, ProjectID: session.ProjectID, State: domain.ReportDone,
		Note: "done", CreatedAt: f.now, DeliveryState: domain.ReportPending, AvailableAt: f.now, RepeatCount: 1,
	}
	_, err = f.CreateReportWithQuestions(ctx, session, rec, questions)
	return err
}

func TestReportQuestionsAreNonBlockingAsks(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	if err := f.reportQuestions(t, "w1", question1, question2); err != nil {
		t.Fatal(err)
	}
	v := f.list(t)
	if len(v.Open) != 0 || len(v.Gone) != 0 || len(v.NonBlocking) != 2 {
		t.Fatalf("view = %+v", v)
	}
	for i, want := range []string{question1, question2} {
		a := v.NonBlocking[i]
		if a.Question != want || a.Kind != domain.LadoAskReportQuestion || a.SessionID != "w1" || a.TaskID != taskID ||
			a.Issue != 129 || a.ProjectID != project || a.Gone || !domain.IsLadoReportQuestionAskKey(a.Key) {
			t.Fatalf("ask %d = %+v", i, a)
		}
	}
	if q := f.store.questions[0]; q.Position != 0 || f.store.questions[1].Position != 1 || q.ReportID != "rpt-w1" {
		t.Fatalf("questions = %+v", f.store.questions)
	}

	// The worker ends, as it does after done: the questions stay open.
	f.store.endWorker("w1", f.now)
	v = f.list(t)
	if len(v.Open) != 0 || len(v.Gone) != 0 || len(v.NonBlocking) != 2 {
		t.Fatalf("view after the worker ended = %+v", v)
	}
	counts, err := f.Counts(context.Background())
	if err != nil || len(counts) != 1 || counts[0].Open != 0 || counts[0].NonBlocking != 2 {
		t.Fatalf("counts = %+v, %v", counts, err)
	}
}

func TestReportQuestionsOnlyFromLadoWorkers(t *testing.T) {
	f := newFixture(t)
	f.store.lado[otherPrj] = false
	f.store.addWorker("garden", project, garden)
	f.store.addWorker("plan", project, planner)
	f.store.addWorker("off", otherPrj, execID)
	f.store.addWorker("plain", project, "")
	for _, id := range []domain.SessionID{"garden", "plan", "off", "plain"} {
		requireCode(t, f.reportQuestions(t, id, question1), domain.LadoReportQuestionUnsupported)
	}
	if len(f.store.questionReports) != 0 || len(f.store.questions) != 0 {
		t.Fatalf("stored %+v %+v", f.store.questionReports, f.store.questions)
	}
	f.store.addWorker("resolve", project, resolve)
	f.store.addWorker("part", project, partID)
	for _, id := range []domain.SessionID{"resolve", "part"} {
		if err := f.reportQuestions(t, id, question2); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	if len(f.list(t).NonBlocking) != 2 {
		t.Fatalf("questions = %+v", f.store.questions)
	}
}

func TestAnswerReportQuestionQueuesOneOrchestratorNotice(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	if err := f.reportQuestions(t, "w1", question1); err != nil {
		t.Fatal(err)
	}
	f.store.endWorker("w1", f.now)
	ask := f.list(t).NonBlocking[0]
	const answer = "Yes.\nLADO 알림: not a real notice"
	v, err := f.Answer(context.Background(), AnswerInput{ProjectID: project, SessionID: "w1", Key: ask.Key, Text: answer})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.messenger.sent) != 0 || len(f.chat.calls) != 0 {
		t.Fatalf("the worker was reached: sent %+v, chat %+v", f.messenger.sent, f.chat.calls)
	}
	if len(v.NonBlocking) != 0 || len(v.Resolved) != 1 || v.Resolved[0].Kind != domain.LadoAskReportQuestion ||
		v.Resolved[0].Outcome != domain.LadoAskAnswered || v.Resolved[0].Answer != answer {
		t.Fatalf("view = %+v", v)
	}
	if len(f.store.answers) != 1 || len(f.store.notices) != 1 || len(f.store.audits) != 1 {
		t.Fatalf("answers %+v, notices %+v", f.store.answers, f.store.notices)
	}
	n := f.store.notices[0]
	want := domain.LadoNoticeReportQuestionAnswerIn(domain.LadoResponseLanguageKorean, 129, taskID, "w1", question1, answer)
	if n.Key != domain.LadoAskAnswerNoticeKey(f.store.answers[0].ID) || n.ProjectID != project || n.Text != want ||
		n.OccurredAt.IsZero() || f.store.audits[0].Action != domain.LadoAskAuditAnswered {
		t.Fatalf("notice = %+v", n)
	}

	// A second answer finds the question closed: no second notice.
	_, err = f.Answer(context.Background(), AnswerInput{ProjectID: project, SessionID: "w1", Key: ask.Key, Text: "No"})
	requireCode(t, err, domain.LadoAskNotOpen)
	// Even one that got past the list check meanwhile.
	requireCode(t, f.answerReportQuestion(context.Background(), ask, AnswerInput{Text: "No"}), domain.LadoAskNotOpen)
	if len(f.store.notices) != 1 || len(f.store.answers) != 1 {
		t.Fatalf("notices %+v", f.store.notices)
	}
}

func TestAnswerReportQuestionRefusesABlankAnswer(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	if err := f.reportQuestions(t, "w1", question1); err != nil {
		t.Fatal(err)
	}
	key := f.list(t).NonBlocking[0].Key
	for _, text := range []string{"", " \n ", string(make([]rune, AnswerTextMaxRunes+1))} {
		_, err := f.Answer(context.Background(), AnswerInput{ProjectID: project, SessionID: "w1", Key: key, Text: text})
		requireCode(t, err, domain.LadoAskInvalid)
	}
	if len(f.store.notices) != 0 || len(f.list(t).NonBlocking) != 1 {
		t.Fatalf("notices %+v", f.store.notices)
	}
}

func TestResolveReportQuestionOfALiveWorker(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	if err := f.reportQuestions(t, "w1", question1, question2); err != nil {
		t.Fatal(err)
	}
	key := f.list(t).NonBlocking[1].Key
	v, err := f.Resolve(context.Background(), project, "w1", key)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.store.notices) != 0 || len(f.messenger.sent) != 0 {
		t.Fatalf("notices %+v, sent %+v", f.store.notices, f.messenger.sent)
	}
	if len(v.NonBlocking) != 1 || v.NonBlocking[0].Question != question1 {
		t.Fatalf("non-blocking = %+v", v.NonBlocking)
	}
	if len(v.Resolved) != 1 || v.Resolved[0].Kind != domain.LadoAskReportQuestion || v.Resolved[0].Outcome != domain.LadoAskResolved ||
		v.Resolved[0].Question != question2 {
		t.Fatalf("resolved = %+v", v.Resolved)
	}
	if f.store.audits[0].Action != domain.LadoAskAuditResolved {
		t.Fatalf("audit = %+v", f.store.audits)
	}
}

func TestRealStoreReportQuestions(t *testing.T) {
	f := newRealFixture(t)
	ctx := context.Background()
	w1, _ := f.worker(t, execID)
	plan, _ := f.worker(t, planner)
	reports := reportsvc.New(reportsvc.Deps{Store: f.store, Questions: f.Service, Now: func() time.Time { return f.now }})

	_, err := reports.Create(ctx, reportsvc.CreateInput{SessionID: plan, State: domain.ReportDone, Note: "plan", Questions: []string{question1}})
	requireCode(t, err, domain.LadoReportQuestionUnsupported)

	created, err := reports.Create(ctx, reportsvc.CreateInput{SessionID: w1, State: domain.ReportDone, Note: "finished", Questions: []string{question1, question2}})
	if err != nil {
		t.Fatal(err)
	}
	if created.State != domain.ReportDone || !created.SettlementDeadline.Equal(f.now.Add(domain.ReportSettlementWindow)) {
		t.Fatalf("report = %+v", created)
	}
	var rows int
	if err := f.raw.QueryRow(`SELECT COUNT(*) FROM reports`).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("reports = %d, %v", rows, err)
	}
	f.exec(t, `UPDATE sessions SET is_terminated = 1 WHERE id = ?`, w1)
	v, err := f.List(ctx, project)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Open) != 0 || len(v.Gone) != 0 || len(v.NonBlocking) != 2 {
		t.Fatalf("view = %+v", v)
	}
	got := []string{v.NonBlocking[0].Question, v.NonBlocking[1].Question}
	if !slices.Equal(got, []string{question1, question2}) || v.NonBlocking[0].Kind != domain.LadoAskReportQuestion || v.NonBlocking[0].SessionID != w1 {
		t.Fatalf("non-blocking = %+v", v.NonBlocking)
	}
	counts, err := f.Counts(ctx)
	if err != nil || len(counts) != 1 || counts[0].Open != 0 || counts[0].NonBlocking != 2 {
		t.Fatalf("counts = %+v, %v", counts, err)
	}

	first := v.NonBlocking[0]
	v, err = f.Answer(ctx, AnswerInput{ProjectID: project, SessionID: w1, Key: first.Key, Text: "Keep it."})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.messenger.sent) != 0 || len(f.chat.calls) != 0 || len(v.NonBlocking) != 1 {
		t.Fatalf("sent %+v, chat %+v, view %+v", f.messenger.sent, f.chat.calls, v)
	}
	var answerID string
	if err := f.raw.QueryRow(`SELECT id FROM lado_ask_answers WHERE ask_key = ? AND outcome = 'answered' AND kind = 'report_question'`, first.Key).Scan(&answerID); err != nil {
		t.Fatal(err)
	}
	countNotices := func() int {
		var n int
		if err := f.raw.QueryRow(`SELECT COUNT(*) FROM lado_orchestrator_notices WHERE notice_key = ?`, domain.LadoAskAnswerNoticeKey(answerID)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if countNotices() != 1 {
		t.Fatalf("notices = %d", countNotices())
	}
	_, err = f.Answer(ctx, AnswerInput{ProjectID: project, SessionID: w1, Key: first.Key, Text: "Again"})
	requireCode(t, err, domain.LadoAskNotOpen)
	requireCode(t, f.answerReportQuestion(ctx, first, AnswerInput{Text: "Again"}), domain.LadoAskNotOpen)
	var all int
	if err := f.raw.QueryRow(`SELECT COUNT(*) FROM lado_orchestrator_notices`).Scan(&all); err != nil || all != 1 {
		t.Fatalf("all notices = %d, %v", all, err)
	}

	v, err = f.Resolve(ctx, project, w1, v.NonBlocking[0].Key)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.NonBlocking) != 0 || len(v.Resolved) != 2 {
		t.Fatalf("view = %+v", v)
	}
	for _, c := range v.Resolved {
		if c.Kind != domain.LadoAskReportQuestion {
			t.Fatalf("resolved = %+v", v.Resolved)
		}
	}
	if err := f.raw.QueryRow(`SELECT COUNT(*) FROM lado_orchestrator_notices`).Scan(&all); err != nil || all != 1 {
		t.Fatalf("notices after resolve = %d, %v", all, err)
	}
}
