package store_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladodecision"
)

// The decision reads return the records of the period: plan approvals with
// their bundle, integration approvals with the verify time, DB applies with
// the proof's use, the Ask records of questions answered in the period, and
// only my_turn.handled records, duplicates included. Run through the service
// they give the hand-counted metrics.
func TestLadoDecisionMetricsReads(t *testing.T) {
	s, raw := openLadoMultiRepoStore(t)
	ctx := context.Background()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := raw.Exec(query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	from, to := ladoPlanAt, ladoPlanAt.Add(6*time.Hour)
	at := func(d time.Duration) time.Time { return ladoPlanAt.Add(d) }

	revs := seedLadoBundleTasks(t, s, "A", "B", "C")
	seedProject(t, s, "ask")
	mustApproveLadoPlan(t, s, "lado-approval-c", revs["C"], "nonce-c", nil)
	execution := mustLadoExecution(t, s, "x", ladoVerifyAt, false)
	mustInsertLadoBundle(t, s, "bundle-1", "mer-orchestrator-1", ladoBundleAt, revs, []string{"A", "B"})
	if err := s.ApproveLadoPlanBundle(ctx, "bundle-1", []domain.LadoBundleItemApproval{
		ladoBundleApproval(0, revs["A"], "b1"), ladoBundleApproval(1, revs["B"], "b2"),
	}, ladoBundleProof("nonce-bundle", "bundle-1"), ladoBundleAt, ladoBundleEvent(domain.LadoBundleAuditApproved, "bundle-1")); err != nil {
		t.Fatalf("ApproveLadoPlanBundle: %v", err)
	}

	proof := func(nonce string, used time.Time) {
		exec(`INSERT INTO lado_presence_proofs (nonce, action, subject_id, expires_at, used_at) VALUES (?, 'test', 'subject', ?, ?)`, nonce, used, used)
	}
	proof("nonce-int", at(4*time.Hour))
	exec(`INSERT INTO lado_execution_timings (session_id, verified_at) VALUES (?, ?)`, execution.SessionID, at(3*time.Hour+30*time.Minute))
	exec(`INSERT INTO lado_integration_approvals (id, execution_session_id, pr_url, head_sha, verification_sha256, proof_nonce, actor,
		approved_at, status_state) VALUES ('int-1', ?, 'https://github.com/acme/demo/pull/1', ?, ?, 'nonce-int', 'human', ?, 'pending')`,
		execution.SessionID, strings.Repeat("a", 40), strings.Repeat("b", 64), at(4*time.Hour))
	proof("nonce-db", at(5*time.Hour))
	exec(`INSERT INTO lado_db_change_runs (id, project_id, pr_url, head_sha, kind, run_trigger, state, created_at, updated_at)
		VALUES ('dbrun-1', 'mer', 'https://github.com/acme/demo/pull/1', ?, 'after_deploy', 'after_merge', 'queued', ?, ?)`,
		strings.Repeat("a", 40), at(3*time.Hour), at(3*time.Hour))
	audit := func(action, kind, subject string, when time.Time, payload string) {
		t.Helper()
		if _, err := s.AppendLadoAuditEvent(ctx, domain.LadoAuditEvent{At: when, Actor: "api", Action: action, SubjectKind: kind,
			SubjectID: subject, Payload: json.RawMessage(payload)}); err != nil {
			t.Fatalf("AppendLadoAuditEvent %s: %v", action, err)
		}
	}
	audit("lado.db_change_requested", "execution", string(execution.SessionID), at(5*time.Hour), `{"run":"dbrun-1","proof":"nonce-db"}`)
	audit(domain.LadoAuditMyTurnHandled, "plan_approval", "lado-approval-c", at(5*time.Minute), `{"projectId":"mer"}`)
	audit(domain.LadoAuditMyTurnHandled, "plan_approval", "lado-approval-c", at(6*time.Minute), `{"projectId":"mer"}`)
	audit(domain.LadoAuditMyTurnHandled, "integration_approval", "int-1", from.Add(-2*time.Hour), `{"projectId":"mer"}`)
	audit("lado.other", "plan_approval", "lado-approval-x", at(time.Hour), `{}`)

	answer := func(id string, outcome domain.LadoAskOutcome, when time.Time) {
		t.Helper()
		a := ladoAskAnswerFixture(id, outcome, when)
		a.SessionID = execution.SessionID
		if err := s.AddLadoAskAnswer(ctx, a, ladoAskAudit(outcome, when)); err != nil {
			t.Fatalf("AddLadoAskAnswer %s: %v", id, err)
		}
	}
	answer("q1-resolved", domain.LadoAskResolved, from.Add(-30*time.Minute))
	answer("q2", domain.LadoAskAnswered, from.Add(-15*time.Minute))
	answer("q3", domain.LadoAskAnswered, to.Add(time.Hour))
	q1 := ladoAskAnswerFixture("q1-resolved", domain.LadoAskAnswered, at(30*time.Minute))
	q1.ID, q1.SessionID, q1.Answer = domain.LadoAskAnswerIDPrefix+"q1", execution.SessionID, "a q1"
	if err := s.AddLadoAskAnswer(ctx, q1, ladoAskAudit(domain.LadoAskAnswered, q1.CreatedAt)); err != nil {
		t.Fatalf("AddLadoAskAnswer q1: %v", err)
	}
	report := func(id, state, note string, when time.Time) {
		var deadline any
		if state == "done" {
			deadline = when.Add(time.Hour)
		}
		exec(`INSERT INTO reports (id, session_id, project_id, state, note, created_at, available_at, settlement_deadline)
			VALUES (?, ?, 'mer', ?, ?, ?, ?, ?)`, id, execution.SessionID, state, note, when, when, deadline)
	}
	report("r-early", "needs_input", "q q1-resolved", from.Add(-40*time.Minute))
	report("r-asked", "needs_input", "q   q1-resolved", at(10*time.Minute))
	report("r-done", "done", "q q1-resolved", at(11*time.Minute))
	report("r-late", "needs_input", "q q1-resolved", to.Add(time.Minute))
	exec(`INSERT INTO lado_report_questions (id, report_id, project_id, session_id, position, question, created_at)
		VALUES ('rq-1', 'r-asked', 'mer', ?, 0, 'which?', ?)`, execution.SessionID, at(time.Minute))

	conversation, err := s.CreateConversation(ctx, "conversation-decision", domain.ConversationScopeSession, "mer", execution.SessionID, from)
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	seq := 0
	activity := func(id, request string, when time.Time) {
		seq++
		exec(`INSERT INTO conversation_activities (id, conversation_id, sequence, revision, kind, status, summary, detail_json,
			request_id, created_at, updated_at) VALUES (?, ?, ?, 1, 'approval', 'pending', 'summary', '{}', ?, ?, ?)`,
			id, conversation.ID, seq, request, when, when)
	}
	activity("act-1", "req-1", at(20*time.Minute))
	activity("act-2", "req-2", at(21*time.Minute))
	message := func(id, role, origin string, authored bool, text string, when time.Time) {
		seq++
		exec(`INSERT INTO conversation_messages (id, conversation_id, sequence, revision, role, origin, text, created_at, updated_at,
			authored_by_user) VALUES (?, ?, ?, 1, ?, ?, ?, ?, ?, ?)`, id, conversation.ID, seq, role, origin, text, when, when, authored)
	}
	message("m-status", "user", "human", false, "진행 상황 어때?", at(time.Hour))
	message("m-authored", "user", "automation", true, "고마워", at(2*time.Hour))
	message("m-daemon", "user", "daemon", false, "진행 상황", at(2*time.Hour))
	message("m-assistant", "assistant", "provider", false, "진행 상황", at(2*time.Hour))
	message("m-ask", "user", "automation", true, domain.LadoAskAnswerHeads()[0]+"\n\n진행 상황", at(2*time.Hour))
	message("m-before", "user", "human", false, "진행 상황?", from.Add(-time.Minute))
	if _, err := s.SetLadoMode(ctx, "mer", true, from); err != nil {
		t.Fatalf("SetLadoMode: %v", err)
	}
	exec(`INSERT INTO conversations (id, scope, project_id, created_at, updated_at) VALUES ('conversation-not-lado', 'project', 'ask', ?, ?)`, from, from)
	exec(`INSERT INTO conversation_messages (id, conversation_id, sequence, revision, role, origin, text, created_at, updated_at,
		authored_by_user) VALUES ('m-not-lado', 'conversation-not-lado', 1, 1, 'user', 'human', '현황 어때?', ?, ?, 0)`, at(time.Hour), at(time.Hour))

	plans, err := s.ListLadoDecisionPlanApprovals(ctx, from, to)
	var planLines []string
	for _, p := range plans {
		planLines = append(planLines, p.ID+" "+p.BundleID+" "+string(p.ProjectID))
		if !p.RevisionCreatedAt.Equal(at(time.Minute)) {
			t.Fatalf("plan approval %s revision created at %v", p.ID, p.RevisionCreatedAt)
		}
	}
	if want := []string{"lado-approval-c  mer", "lado-approval-x  mer", "lado-approval-b1 bundle-1 mer", "lado-approval-b2 bundle-1 mer"}; err != nil || !slices.Equal(planLines, want) {
		t.Fatalf("plan approvals = %v (%v), want %v", planLines, err, want)
	}
	if got, err := s.ListLadoDecisionIntegrationApprovals(ctx, from, to); err != nil || len(got) != 1 || got[0].ID != "int-1" ||
		got[0].ProjectID != "mer" || !got[0].VerifiedAt.Equal(at(3*time.Hour+30*time.Minute)) {
		t.Fatalf("integration approvals = %+v (%v)", got, err)
	}
	if got, err := s.ListLadoDecisionDBChangeRequests(ctx, from, to); err != nil || len(got) != 1 || got[0].RunID != "dbrun-1" ||
		!got[0].UsedAt.Equal(at(5*time.Hour)) || !got[0].RunCreatedAt.Equal(at(3*time.Hour)) {
		t.Fatalf("DB change requests = %+v (%v)", got, err)
	}
	handled, err := s.ListLadoDecisionHandled(ctx, from)
	if want := []ladodecision.Handled{{SubjectKind: "plan_approval", SubjectID: "lado-approval-c"}, {SubjectKind: "plan_approval", SubjectID: "lado-approval-c"}}; err != nil || !slices.Equal(handled, want) {
		t.Fatalf("handled = %+v (%v), want the two duplicate records only", handled, err)
	}
	asks, err := s.ListLadoDecisionAskAnswers(ctx, from, to)
	if err != nil || len(asks) != 2 || asks[0].Outcome != domain.LadoAskResolved || asks[1].ID != domain.LadoAskAnswerIDPrefix+"q1" {
		t.Fatalf("ask answers = %+v (%v), want q1's earlier record then its answer", asks, err)
	}
	reports, err := s.ListLadoDecisionNeedsInputReports(ctx, []domain.SessionID{execution.SessionID}, to)
	if err != nil || len(reports) != 2 || !reports[1].CreatedAt.Equal(at(10*time.Minute)) {
		t.Fatalf("needs_input reports = %+v (%v)", reports, err)
	}
	if got, err := s.ListLadoDecisionChatRequests(ctx, []domain.SessionID{execution.SessionID}, []string{"req-1"}); err != nil ||
		len(got) != 1 || got[0].RequestID != "req-1" || got[0].SessionID != execution.SessionID {
		t.Fatalf("chat requests = %+v (%v)", got, err)
	}
	if got, err := s.ListLadoDecisionReportQuestions(ctx, []string{"rq-1", "rq-missing"}); err != nil || len(got) != 1 || !got[0].CreatedAt.Equal(at(time.Minute)) {
		t.Fatalf("report questions = %+v (%v)", got, err)
	}
	messages, err := s.ListLadoDecisionUserMessages(ctx, from, to)
	var texts []string
	for _, m := range messages {
		texts = append(texts, m.Text)
	}
	if want := []string{"진행 상황 어때?", "고마워"}; err != nil || !slices.Equal(texts, want) {
		t.Fatalf("user messages = %q (%v), want %q", texts, err, want)
	}

	m, err := ladodecision.New(ladodecision.Deps{Store: s, Location: time.UTC}).Metrics(ctx, ladodecision.Query{From: from, To: to})
	if err != nil {
		t.Fatalf("Metrics: %v", err)
	}
	if m.Decisions != (ladodecision.Decisions{Count: 6, PerDayMedian: 6, PerDayMax: 6}) {
		t.Fatalf("decisions = %+v, want the bundle as one of six", m.Decisions)
	}
	if m.ProjectSwitches != (ladodecision.ProjectSwitches{PerDayAverage: 2, OutsideMyTurnPerDayAverage: 2, ProjectsPerDayMedian: 2}) {
		t.Fatalf("switches = %+v", m.ProjectSwitches)
	}
	wantWaits := []ladodecision.Wait{
		{Kind: ladodecision.WaitPlanApproval, Count: 3, MedianSeconds: 3540, P90Seconds: 7140},
		{Kind: ladodecision.WaitIntegrationApproval, Count: 1, MedianSeconds: 1800, P90Seconds: 1800},
		{Kind: ladodecision.WaitAsk, Count: 1, MedianSeconds: 1200, P90Seconds: 1200},
		{Kind: ladodecision.WaitDBChange, Count: 1, MedianSeconds: 7200, P90Seconds: 7200},
	}
	if !slices.Equal(m.Waits, wantWaits) {
		t.Fatalf("waits = %+v, want %+v", m.Waits, wantWaits)
	}
	if m.StatusMessages != (ladodecision.StatusMessages{Count: 1, PerDayAverage: 1}) {
		t.Fatalf("status messages = %+v", m.StatusMessages)
	}
}
