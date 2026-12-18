package ladoask

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var _ Store = (*sqlite.Store)(nil)

const note = "Which database should the migration target?\nPostgres or SQLite?"

var (
	execID  = domain.LadoClientRequestID(entry, 1)
	partID  = domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRolePart, Part: "store", Attempt: 1})
	resolve = domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRoleMerge, Attempt: 1})
	garden  = domain.LadoGardenerClientRequestID("demo", "run1", 1)
	planner = domain.LadoPlanWorkerClientRequestID("lado-plan-1", domain.LadoPlanRoleDesigner, 1)
)

func requireCode(t *testing.T, err error, code string) *apierr.Error {
	t.Helper()
	var typed *apierr.Error
	if !errors.As(err, &typed) || typed.Code != code {
		t.Fatalf("err = %v, want code %s", err, code)
	}
	return typed
}

func TestListNeedsInputIsOneOpenAskWithTheNote(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(time.Minute))

	v := f.list(t)
	if !v.LadoMode || len(v.Workers) != 1 || len(v.Open) != 1 || len(v.Gone) != 0 {
		t.Fatalf("view = %+v", v)
	}
	a := v.Open[0]
	if a.Question != note || a.Kind != domain.LadoAskNeedsInput || a.Key != domain.LadoNeedsInputAskKey(note) || a.RepeatCount != 1 {
		t.Fatalf("ask = %+v", a)
	}
	if a.TaskID != taskID || a.Issue != 129 || a.ProjectID != project || a.SessionID != "w1" {
		t.Fatalf("ask task = %+v", a)
	}
	if w := v.Workers[0]; w.TaskID != taskID || w.Issue != 129 || !w.Live || w.DisplayName != "worker w1" {
		t.Fatalf("worker = %+v", w)
	}
}

func TestListGroupsRepeatsPerSession(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	f.store.addWorker("w2", project, partID)
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(time.Minute))
	f.store.report("w1", domain.ReportNeedsInput, "  Which database should the migration   target?  Postgres or\tSQLite? ", t0.Add(2*time.Minute))
	f.store.report("w2", domain.ReportNeedsInput, note, t0.Add(3*time.Minute))

	v := f.list(t)
	if len(v.Open) != 2 {
		t.Fatalf("open = %+v", v.Open)
	}
	first, second := v.Open[0], v.Open[1]
	if first.SessionID != "w1" || first.RepeatCount != 2 || !first.FirstAskedAt.Equal(t0.Add(time.Minute)) || !first.LastAskedAt.Equal(t0.Add(2*time.Minute)) {
		t.Fatalf("w1 ask = %+v", first)
	}
	if !strings.HasPrefix(first.Question, "  Which") {
		t.Fatalf("question is not the latest note as written: %q", first.Question)
	}
	if second.SessionID != "w2" || second.RepeatCount != 1 || second.Key != first.Key {
		t.Fatalf("w2 ask = %+v", second)
	}
}

func TestListLeavesOutOtherSessions(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("garden", project, garden)
	f.store.addWorker("plan", project, planner)
	f.store.addWorker("resolve", project, resolve)
	f.store.addWorker("human", project, "")
	for _, id := range []domain.SessionID{"garden", "plan", "resolve", "human"} {
		f.store.report(id, domain.ReportNeedsInput, note, t0.Add(time.Minute))
	}
	v := f.list(t)
	if len(v.Open) != 0 || len(v.Gone) != 0 || len(v.Workers) != 0 {
		t.Fatalf("view = %+v", v)
	}
}

func TestListOfAProjectWithoutLadoModeIsEmpty(t *testing.T) {
	f := newFixture(t)
	f.store.lado[project] = false
	f.store.addWorker("w1", project, execID)
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(time.Minute))
	v := f.list(t)
	if v.LadoMode || len(v.Open) != 0 || len(v.Workers) != 0 || v.Open == nil || v.Resolved == nil {
		t.Fatalf("view = %+v", v)
	}
}

func TestListClosesAfterAProgressReport(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(time.Minute))
	f.store.report("w1", domain.ReportCheckpoint, "went on", t0.Add(2*time.Minute))
	if v := f.list(t); len(v.Open) != 0 {
		t.Fatalf("open after checkpoint = %+v", v.Open)
	}
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(3*time.Minute))
	v := f.list(t)
	if len(v.Open) != 1 || v.Open[0].RepeatCount != 1 {
		t.Fatalf("open after asking again = %+v", v.Open)
	}
}

func TestListKeepsTheQuestionOpenAfterAStuckReport(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(time.Minute))
	f.store.report("w1", domain.ReportStuck, "ao pr resolve-comments failed: permission denied", t0.Add(2*time.Minute))
	v := f.list(t)
	if len(v.Open) != 1 || v.Open[0].Question != note || v.Open[0].RepeatCount != 1 || !v.Open[0].LastAskedAt.Equal(t0.Add(time.Minute)) {
		t.Fatalf("open after stuck = %+v", v.Open)
	}
	// A stuck report alone is no question.
	f.store.addWorker("w2", project, partID)
	f.store.report("w2", domain.ReportStuck, "gh is not logged in", t0.Add(2*time.Minute))
	if v := f.list(t); len(v.Open) != 1 || v.Open[0].SessionID != "w1" {
		t.Fatalf("open with a stuck worker = %+v", v.Open)
	}
	// Asking again after the stuck report counts both asks.
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(3*time.Minute))
	if v := f.list(t); len(v.Open) != 1 || v.Open[0].RepeatCount != 2 {
		t.Fatalf("open after asking again = %+v", v.Open)
	}
	f.store.report("w1", domain.ReportCheckpoint, "went on", t0.Add(4*time.Minute))
	if v := f.list(t); len(v.Open) != 0 {
		t.Fatalf("open after checkpoint = %+v", v.Open)
	}
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(5*time.Minute))
	f.store.report("w1", domain.ReportStuck, "still stuck", t0.Add(6*time.Minute))
	f.store.report("w1", domain.ReportDone, "done", t0.Add(7*time.Minute))
	if v := f.list(t); len(v.Open) != 0 {
		t.Fatalf("open after done = %+v", v.Open)
	}
}

func TestListClosesAfterARecordAndReopensOnTheSameQuestion(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(time.Minute))
	key := domain.LadoNeedsInputAskKey(note)
	if _, err := f.Resolve(context.Background(), project, "w1", key); err != nil {
		t.Fatal(err)
	}
	v := f.list(t)
	if len(v.Open) != 0 || len(v.Resolved) != 1 || v.Resolved[0].Outcome != domain.LadoAskResolved {
		t.Fatalf("view after resolve = %+v", v)
	}
	f.store.report("w1", domain.ReportNeedsInput, note, f.now.Add(time.Minute))
	v = f.list(t)
	if len(v.Open) != 1 || v.Open[0].Key != key || v.Open[0].RepeatCount != 1 {
		t.Fatalf("open after asking again = %+v", v.Open)
	}
}

func TestListClosesOnALaterRelay(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(time.Minute))
	f.store.relays = append(f.store.relays,
		fakeRelay{project: project, session: "w1", at: t0},                      // before: no answer
		fakeRelay{project: project, session: "w2", at: t0.Add(2 * time.Minute)}, // another worker
	)
	if v := f.list(t); len(v.Open) != 1 {
		t.Fatalf("open = %+v", v.Open)
	}
	f.store.relays = append(f.store.relays, fakeRelay{project: project, session: "w1", at: t0.Add(2 * time.Minute)})
	v := f.list(t)
	if len(v.Open) != 0 || len(v.Resolved) != 1 {
		t.Fatalf("view = %+v", v)
	}
	r := v.Resolved[0]
	if r.By != domain.LadoAskClosedByRelay || !r.At.Equal(t0.Add(2*time.Minute)) || r.Question != note || r.Issue != 129 || r.Outcome != "" {
		t.Fatalf("closed = %+v", r)
	}
	// Asked again after the relay, only the new asks count.
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(3*time.Minute))
	v = f.list(t)
	if len(v.Open) != 1 || v.Open[0].RepeatCount != 1 || !v.Open[0].FirstAskedAt.Equal(t0.Add(3*time.Minute)) {
		t.Fatalf("open after asking again = %+v", v.Open)
	}
}

func TestListClosesOnALaterDeveloperMessage(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(time.Minute))
	f.store.messages["w1"] = t0.Add(30 * time.Second)
	if v := f.list(t); len(v.Open) != 1 {
		t.Fatalf("open = %+v", v.Open)
	}
	f.store.messages["w1"] = t0.Add(5 * time.Minute)
	v := f.list(t)
	if len(v.Open) != 0 || len(v.Resolved) != 1 || v.Resolved[0].By != domain.LadoAskClosedByChatMessage {
		t.Fatalf("view = %+v", v)
	}
}

func TestGoneAskCountsUntilResolved(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.store.addWorker("w1", project, execID)
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(time.Minute))
	f.store.endWorker("w1", t0.Add(2*time.Minute))

	v := f.list(t)
	if len(v.Open) != 0 || len(v.Gone) != 1 || !v.Gone[0].Gone || v.Workers[0].Live {
		t.Fatalf("view = %+v", v)
	}
	counts, err := f.Counts(ctx)
	if err != nil || len(counts) != 1 || counts[0] != (ProjectCount{ProjectID: project, Open: 1}) {
		t.Fatalf("counts = %+v, %v", counts, err)
	}
	key := v.Gone[0].Key
	_, err = f.Answer(ctx, AnswerInput{ProjectID: project, SessionID: "w1", Key: key, Text: "Postgres"})
	gone := requireCode(t, err, domain.LadoAskWorkerGone)
	if gone.Kind != apierr.KindConflict || gone.Details["taskId"] != string(taskID) || gone.Details["issue"] != 129 {
		t.Fatalf("gone = %+v", gone)
	}
	if len(f.messenger.sent) != 0 || len(f.store.answers) != 0 {
		t.Fatalf("sent %v, recorded %v", f.messenger.sent, f.store.answers)
	}
	after, err := f.Resolve(ctx, project, "w1", key)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Gone) != 0 || len(f.messenger.sent) != 0 {
		t.Fatalf("after resolve = %+v", after)
	}
	if len(f.store.answers) != 1 || f.store.answers[0].Outcome != domain.LadoAskResolved || f.store.answers[0].Answer != "" {
		t.Fatalf("records = %+v", f.store.answers)
	}
	if f.store.audits[0].Action != domain.LadoAskAuditResolved {
		t.Fatalf("audit = %+v", f.store.audits[0])
	}
	counts, err = f.Counts(ctx)
	if err != nil || counts[0].Open != 0 {
		t.Fatalf("counts after resolve = %+v, %v", counts, err)
	}
}

func TestAnswerNeedsInputSendsAsTheDeveloper(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.store.addWorker("w1", project, execID)
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(time.Minute))
	key := domain.LadoNeedsInputAskKey(note)

	v, err := f.Answer(ctx, AnswerInput{ProjectID: project, SessionID: "w1", Key: key, Text: "  Use Postgres.  "})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.messenger.sent) != 1 {
		t.Fatalf("sent = %+v", f.messenger.sent)
	}
	got := f.messenger.sent[0]
	if got.session != "w1" || !got.options.AuthoredByUser || got.options.SenderSessionID != "" || got.options.SenderName != "" {
		t.Fatalf("delivery = %+v", got)
	}
	if !strings.Contains(got.message, "Use Postgres.") || !strings.Contains(got.message, "> Which database should the migration target?") {
		t.Fatalf("message = %q", got.message)
	}
	if len(v.Open) != 0 || len(v.Resolved) != 1 || v.Resolved[0].Answer != "Use Postgres." {
		t.Fatalf("view = %+v", v)
	}
	rec := f.store.answers[0]
	if rec.Outcome != domain.LadoAskAnswered || rec.AskKey != key || rec.Question != note || rec.Issue != 129 || rec.TaskID != taskID || !strings.HasPrefix(rec.ID, domain.LadoAskAnswerIDPrefix) {
		t.Fatalf("record = %+v", rec)
	}
	if ev := f.store.audits[0]; ev.Action != domain.LadoAskAuditAnswered || ev.Actor != "developer" || ev.SubjectKind != "lado_ask" {
		t.Fatalf("audit = %+v", ev)
	}
	_, err = f.Answer(ctx, AnswerInput{ProjectID: project, SessionID: "w1", Key: key, Text: "again"})
	if typed := requireCode(t, err, domain.LadoAskNotOpen); typed.Kind != apierr.KindNotFound {
		t.Fatalf("kind = %v", typed.Kind)
	}
	if len(f.messenger.sent) != 1 {
		t.Fatalf("second answer was sent")
	}
}

func TestAnswerInEnglish(t *testing.T) {
	f := newFixture(t)
	f.deps.Language = fixedLanguage(domain.LadoResponseLanguageEnglish)
	f.store.addWorker("w1", project, execID)
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(time.Minute))
	if _, err := f.Answer(context.Background(), AnswerInput{ProjectID: project, SessionID: "w1", Key: domain.LadoNeedsInputAskKey(note), Text: "Postgres"}); err != nil {
		t.Fatal(err)
	}
	if msg := f.messenger.sent[0].message; !strings.Contains(msg, "Answer:") {
		t.Fatalf("message = %q", msg)
	}
}

func TestAnswerDeliveryFailureKeepsTheAskOpen(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(time.Minute))
	cause := errors.New("tmux gone")
	f.messenger.err = cause
	_, err := f.Answer(context.Background(), AnswerInput{ProjectID: project, SessionID: "w1", Key: domain.LadoNeedsInputAskKey(note), Text: "Postgres"})
	typed := requireCode(t, err, domain.LadoAskDeliveryFailed)
	if !errors.Is(err, cause) || !strings.Contains(typed.Message, "tmux gone") {
		t.Fatalf("err = %v", err)
	}
	if len(f.store.answers) != 0 || len(f.store.audits) != 0 {
		t.Fatalf("recorded %+v", f.store.answers)
	}
	if v := f.list(t); len(v.Open) != 1 {
		t.Fatalf("open = %+v", v.Open)
	}
}

func TestAnswerRefusesBadInput(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.store.addWorker("w1", project, execID)
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(time.Minute))
	key := domain.LadoNeedsInputAskKey(note)
	for name, in := range map[string]AnswerInput{
		"empty":    {ProjectID: project, SessionID: "w1", Key: key, Text: "  "},
		"too long": {ProjectID: project, SessionID: "w1", Key: key, Text: strings.Repeat("가", AnswerTextMaxRunes+1)},
		"no key":   {ProjectID: project, SessionID: "w1", Text: "x"},
	} {
		if _, err := f.Answer(ctx, in); err == nil {
			t.Fatalf("%s: no error", name)
		} else if typed := requireCode(t, err, domain.LadoAskInvalid); typed.Kind != apierr.KindInvalid {
			t.Fatalf("%s: kind %v", name, typed.Kind)
		}
	}
	if _, err := f.Answer(ctx, AnswerInput{ProjectID: project, SessionID: "w1", Key: key, Text: strings.Repeat("가", AnswerTextMaxRunes)}); err != nil {
		t.Fatalf("longest answer: %v", err)
	}
	if _, err := f.Answer(ctx, AnswerInput{ProjectID: project, SessionID: "w1", Key: "ni:0000000000000000", Text: "x"}); err == nil {
		t.Fatal("unknown key answered")
	} else {
		requireCode(t, err, domain.LadoAskNotOpen)
	}
}

func approval(session domain.SessionID, requestID string) domain.LadoAskPendingActivity {
	return domain.LadoAskPendingActivity{SessionID: session, Activity: domain.ConversationActivity{
		ID: "act-" + requestID, Kind: domain.ActivityKindApproval, Status: domain.ActivityStatusPending,
		Summary: "Run npm test?", RequestID: requestID, CreatedAt: t0.Add(time.Minute), UpdatedAt: t0.Add(time.Minute),
		Detail: []byte(`{"command":"npm test","decisions":[{"id":"accept","label":"Allow once","kind":"allow_once"},{"id":"reject","label":"Reject"}]}`),
	}}
}

func TestChatApprovalAsk(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.store.addWorker("w1", project, execID)
	f.store.addWorker("plan", project, planner)
	f.store.pending = append(f.store.pending, approval("w1", "req-1"), approval("plan", "req-2"))

	v := f.list(t)
	if len(v.Open) != 1 {
		t.Fatalf("open = %+v", v.Open)
	}
	a := v.Open[0]
	if a.Kind != domain.LadoAskChatApproval || a.Key != "chat:req-1" || a.RequestID != "req-1" || a.Activity == nil || a.Activity.ID != "act-req-1" || a.Question != "명령 실행: npm\n\nnpm test" {
		t.Fatalf("ask = %+v", a)
	}
	_, err := f.Answer(ctx, AnswerInput{ProjectID: project, SessionID: "w1", Key: a.Key, DecisionID: "acceptForSession"})
	requireCode(t, err, domain.LadoAskInvalid)
	_, err = f.Resolve(ctx, project, "w1", a.Key)
	requireCode(t, err, domain.LadoAskInvalid)
	if len(f.chat.calls) != 0 || len(f.store.answers) != 0 {
		t.Fatalf("calls %+v, records %+v", f.chat.calls, f.store.answers)
	}

	v, err = f.Answer(ctx, AnswerInput{ProjectID: project, SessionID: "w1", Key: a.Key, DecisionID: "accept"})
	if err != nil {
		t.Fatal(err)
	}
	if c := f.chat.calls; len(c) != 1 || c[0].input || c[0].session != "w1" || c[0].requestID != "req-1" || c[0].decision.ID != "accept" {
		t.Fatalf("calls = %+v", f.chat.calls)
	}
	// The activity still reads pending for a moment; the record hides it.
	if len(v.Open) != 0 {
		t.Fatalf("open after answer = %+v", v.Open)
	}
	if rec := f.store.answers[0]; rec.Kind != domain.LadoAskChatApproval || rec.Answer != "Allow once (accept)" {
		t.Fatalf("record = %+v", rec)
	}
}

// bashApproval is a Claude Bash approval whose worker wrote its purpose.
func bashApproval(session domain.SessionID, requestID string) domain.LadoAskPendingActivity {
	p := approval(session, requestID)
	p.Activity.Summary = `curl -s "https://ci.example.com/jobs/7/log" | grep -n FAIL`
	p.Activity.Detail = []byte(`{"protocol":"acp","toolKind":"execute","toolName":"Bash",` +
		`"input":{"command":"curl -s \"https://ci.example.com/jobs/7/log\" | grep -n FAIL","description":"실패한 작업 로그 확인"},` +
		`"decisions":[{"id":"accept","label":"Allow once","kind":"allow_once"},{"id":"reject","label":"Reject"}]}`)
	return p
}

func TestChatApprovalAskLeadsWithThePurpose(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	f.store.pending = append(f.store.pending, bashApproval("w1", "req-1"))

	v := f.list(t)
	if len(v.Open) != 1 {
		t.Fatalf("open = %+v", v.Open)
	}
	command := `curl -s "https://ci.example.com/jobs/7/log" | grep -n FAIL`
	want := "실패한 작업 로그 확인\n\n" + command
	if a := v.Open[0]; a.Question != want || a.Activity == nil || a.Activity.Summary != command {
		t.Fatalf("ask = %+v", a)
	}

	v, err := f.Answer(context.Background(), AnswerInput{ProjectID: project, SessionID: "w1", Key: "chat:req-1", DecisionID: "accept"})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.store.answers) != 1 || f.store.answers[0].Question != want {
		t.Fatalf("records = %+v", f.store.answers)
	}
	if len(v.Resolved) != 1 || v.Resolved[0].Question != want {
		t.Fatalf("resolved = %+v", v.Resolved)
	}
}

func TestChatApprovalAskInEnglishDerivesAHeadline(t *testing.T) {
	f := newFixture(t)
	f.deps.Language = fixedLanguage(domain.LadoResponseLanguageEnglish)
	f.store.addWorker("w1", project, execID)
	p := bashApproval("w1", "req-1")
	p.Activity.Detail = []byte(`{"toolName":"Bash","input":{"command":"go test ./..."}}`)
	f.store.pending = append(f.store.pending, p)
	if v := f.list(t); len(v.Open) != 1 || v.Open[0].Question != "Run: go\n\ngo test ./..." {
		t.Fatalf("open = %+v", v.Open)
	}
}

func TestChatApprovalAskWithoutAHeadlineKeepsTheSummary(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	for i, detail := range []string{
		`{"method":"item/fileChange/requestApproval","itemId":"i1"}`,
		`{"method":"item/permissions/requestApproval"}`,
		``,
	} {
		p := approval("w1", fmt.Sprintf("req-%d", i))
		p.Activity.Summary = "Approval required"
		p.Activity.Detail = []byte(detail)
		f.store.pending = append(f.store.pending, p)
	}
	v := f.list(t)
	if len(v.Open) != 3 {
		t.Fatalf("open = %+v", v.Open)
	}
	for _, a := range v.Open {
		if a.Question != "Approval required" {
			t.Fatalf("ask = %+v", a)
		}
	}
}

func TestChatInputAsk(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.store.addWorker("w1", project, execID)
	f.store.pending = append(f.store.pending, domain.LadoAskPendingActivity{SessionID: "w1", Activity: domain.ConversationActivity{
		ID: "act-1", Kind: domain.ActivityKindUserInput, Status: domain.ActivityStatusPending,
		Summary: "Pick a region", RequestID: "in-1", CreatedAt: t0.Add(time.Minute),
	}})
	v := f.list(t)
	if len(v.Open) != 1 || v.Open[0].Kind != domain.LadoAskChatInput {
		t.Fatalf("open = %+v", v.Open)
	}
	key := v.Open[0].Key
	for _, in := range []AnswerInput{
		{ProjectID: project, SessionID: "w1", Key: key, Action: "maybe"},
		{ProjectID: project, SessionID: "w1", Key: key, Action: "decline", Content: map[string]any{"region": "x"}},
	} {
		_, err := f.Answer(ctx, in)
		requireCode(t, err, domain.LadoAskInvalid)
	}
	if _, err := f.Answer(ctx, AnswerInput{ProjectID: project, SessionID: "w1", Key: key, Action: "accept", Content: map[string]any{"region": "eu"}}); err != nil {
		t.Fatal(err)
	}
	if len(f.chat.calls) != 1 || !f.chat.calls[0].input || f.chat.calls[0].requestID != "in-1" || f.chat.calls[0].response.Content["region"] != "eu" {
		t.Fatalf("calls = %+v", f.chat.calls)
	}
	if rec := f.store.answers[0]; rec.Answer != `accept {"region":"eu"}` {
		t.Fatalf("record = %+v", rec)
	}
}

func TestChatAskOfAnEndedWorkerCanBeResolved(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	f.store.pending = append(f.store.pending, approval("w1", "req-1"))
	f.store.endWorker("w1", t0.Add(2*time.Minute))
	v := f.list(t)
	if len(v.Gone) != 1 {
		t.Fatalf("view = %+v", v)
	}
	after, err := f.Resolve(context.Background(), project, "w1", v.Gone[0].Key)
	if err != nil || len(after.Gone) != 0 {
		t.Fatalf("after = %+v, %v", after, err)
	}
}

func TestCountsSkipsProjectsWithoutLadoMode(t *testing.T) {
	f := newFixture(t)
	f.store.lado[otherPrj] = true
	f.store.addWorker("w1", project, execID)
	f.store.addWorker("w2", otherPrj, execID)
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(time.Minute))
	f.store.report("w1", domain.ReportNeedsInput, "another question", t0.Add(2*time.Minute))
	f.store.report("w2", domain.ReportNeedsInput, note, t0.Add(time.Minute))
	counts, err := f.Counts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(counts) != 2 || counts[0].Open != 2 || counts[1] != (ProjectCount{ProjectID: otherPrj, Open: 1}) {
		t.Fatalf("counts = %+v", counts)
	}
}

func TestListFindsTheTaskOfAPartWorkerByItsEntry(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, partID)
	delete(f.store.execs, "w1")
	f.store.runs[entry] = domain.LadoPartRun{QueueEntryID: entry, TaskID: taskID, ProjectID: project}
	f.store.addWorker("w2", project, domain.LadoClientRequestID("lado-queue-unknown", 1))
	delete(f.store.execs, "w2")
	v := f.list(t)
	if v.Workers[0].TaskID != taskID || v.Workers[0].Issue != 129 {
		t.Fatalf("part worker = %+v", v.Workers[0])
	}
	if v.Workers[1].TaskID != "" || v.Workers[1].Issue != 0 {
		t.Fatalf("unplaced worker = %+v", v.Workers[1])
	}
}

func TestListReportsStoreErrors(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(time.Minute))
	for _, name := range []string{"settings", "sessions", "message"} {
		f.store.fail = name
		if _, err := f.List(context.Background(), project); !errors.Is(err, errStore) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
}

func TestReportBrief(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.store.lado[otherPrj] = false
	f.store.addWorker("w1", project, execID)
	f.store.addWorker("resolve", project, resolve)
	f.store.addWorker("off", otherPrj, execID)
	f.store.addWorker("human", project, "")
	needs := func(id domain.SessionID, p domain.ProjectID) domain.ReportRecord {
		return domain.ReportRecord{SessionID: id, ProjectID: p, State: domain.ReportNeedsInput, Note: note}
	}
	line, ok := f.ReportBrief(ctx, needs("w1", project))
	if !ok || !strings.HasPrefix(line, domain.LadoNoticePrefix) || !strings.Contains(line, "#129") || strings.Contains(line, "Postgres") {
		t.Fatalf("brief = %q, %v", line, ok)
	}
	if line != domain.LadoNoticeAskIn(domain.LadoResponseLanguageKorean, 129) {
		t.Fatalf("brief = %q", line)
	}
	checkpoint := needs("w1", project)
	checkpoint.State = domain.ReportCheckpoint
	for name, r := range map[string]domain.ReportRecord{
		"checkpoint": checkpoint,
		"resolve":    needs("resolve", project),
		"not LADO":   needs("off", otherPrj),
		"human":      needs("human", project),
		"unknown":    needs("nobody", project),
	} {
		if line, ok := f.ReportBrief(ctx, r); ok || line != "" {
			t.Fatalf("%s: brief = %q", name, line)
		}
	}
	for _, name := range []string{"session", "settings"} {
		f.store.fail = name
		if _, ok := f.ReportBrief(ctx, needs("w1", project)); ok {
			t.Fatalf("%s failing: briefed", name)
		}
	}
}

func TestAnswersToOneQuestionDoNotRace(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(time.Minute))
	key := domain.LadoNeedsInputAskKey(note)
	errs := make(chan error, 8)
	for range 8 {
		go func() {
			_, err := f.Answer(context.Background(), AnswerInput{ProjectID: project, SessionID: "w1", Key: key, Text: "Postgres"})
			errs <- err
		}()
	}
	ok := 0
	for range 8 {
		if err := <-errs; err == nil {
			ok++
		} else {
			requireCode(t, err, domain.LadoAskNotOpen)
		}
	}
	if ok != 1 || len(f.messenger.sent) != 1 || len(f.store.answers) != 1 {
		t.Fatalf("ok %d, sent %d, records %d", ok, len(f.messenger.sent), len(f.store.answers))
	}
}

func TestLockGivesUpWhenTheContextEnds(t *testing.T) {
	var l keyLocks
	l.held = map[string]*keyLock{}
	unlock, err := l.lock(context.Background(), "w1", "k")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := l.lock(ctx, "w1", "k"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	unlock()
	if len(l.held) != 0 {
		t.Fatalf("held = %v", l.held)
	}
}
