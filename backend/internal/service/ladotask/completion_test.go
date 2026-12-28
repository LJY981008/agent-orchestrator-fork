package ladotask

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/caller"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// fakeCompletionGit is a worker's folder: the head and the uncommitted paths
// of each directory.
type fakeCompletionGit struct {
	mu    sync.Mutex
	heads map[string]string
	dirty map[string][]string
	reads int
}

func (g *fakeCompletionGit) Head(_ context.Context, dir string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.reads++
	head, ok := g.heads[dir]
	if !ok {
		return "", errors.Errorf("%s is no repository", dir)
	}
	return head, nil
}

func (g *fakeCompletionGit) DirtyPaths(_ context.Context, dir string) ([]string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.dirty[dir]), nil
}

func (g *fakeCompletionGit) set(dir, head string, dirty ...string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.heads[dir], g.dirty[dir] = head, dirty
}

// completionFixture runs one approved single execution whose worker's folder
// is workspace.
type completionFixture struct {
	*planFixture
	git       *fakeCompletionGit
	workspace string
	worker    domain.SessionID
	reports   int
}

func sha(c byte) string { return strings.Repeat(string(c), 40) }

// newCompletionFixture sets the completion mode at modeAt, then approves the
// fixture's task and runs its worker from the fixture's now. Each of link
// changes the execution before it is linked.
func newCompletionFixture(t *testing.T, mode domain.LadoCompletionMode, modeAt time.Time, link ...func(*domain.LadoExecution)) *completionFixture {
	t.Helper()
	pf := newPlanFixture(t)
	ctx := context.Background()
	if _, err := pf.store.SetLadoMode(ctx, "demo", true, pf.now); err != nil {
		t.Fatalf("SetLadoMode: %v", err)
	}
	cf := &completionFixture{planFixture: pf, git: &fakeCompletionGit{heads: map[string]string{}, dirty: map[string][]string{}}, workspace: t.TempDir()}
	pf.svc.deps.CompletionGit = cf.git
	cf.setMode(t, mode, modeAt)
	rev := pf.planned(t)
	if _, err := pf.svc.ApprovePlan(ctx, rev.ID, rev.SHA256, policyA, pf.proof(rev.ID)); err != nil {
		t.Fatalf("ApprovePlan: %v", err)
	}
	entry := pf.claim(t)
	session, err := pf.store.CreateSession(ctx, domain.SessionRecord{
		ProjectID: "demo", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode,
		ClientRequestID: domain.LadoClientRequestID(entry.ID, entry.AttemptCount), ClientRequestHash: strings.Repeat("e", 64),
		Metadata:  domain.SessionMetadata{WorkspacePath: cf.workspace},
		CreatedAt: pf.now, UpdatedAt: pf.now,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	exec := domain.LadoExecution{
		SessionID: session.ID, StartedAt: pf.now, DispatchBaseSHA: sha('b'), BaseBranch: "main", BaseRemote: "origin",
	}
	for _, change := range link {
		change(&exec)
	}
	if err := pf.store.LinkLadoExecution(ctx, entry.ID, entry.LeaseToken, exec); err != nil {
		t.Fatalf("LinkLadoExecution: %v", err)
	}
	cf.worker = session.ID
	// The worker takes the daemon's messages.
	pf.sessions.mu.Lock()
	pf.sessions.records[session.ID] = domain.SessionRecord{ID: session.ID, ProjectID: "demo", Kind: domain.KindWorker, Activity: domain.Activity{State: domain.ActivityActive}}
	pf.sessions.mu.Unlock()
	cf.git.set(cf.workspace, sha('1'))
	return cf
}

// setMode stores the completion mode with ModeSince at at.
func (cf *completionFixture) setMode(t *testing.T, mode domain.LadoCompletionMode, at time.Time) {
	t.Helper()
	ctx := context.Background()
	other := domain.LadoCompletionOff
	if mode == domain.LadoCompletionOff {
		other = domain.LadoCompletionObserve
	}
	current, err := cf.store.LadoCompletionSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range []domain.LadoCompletionMode{other, mode} {
		next := current
		next.Mode = m
		if _, err := cf.store.SetLadoCompletionSettings(ctx, next, at.Add(time.Duration(i-1)*time.Second+time.Second)); err != nil {
			t.Fatalf("SetLadoCompletionSettings: %v", err)
		}
	}
}

// done has the worker report done now.
func (cf *completionFixture) done(t *testing.T, note string) string {
	t.Helper()
	cf.reports++
	id := fmt.Sprintf("report-%d", cf.reports)
	if _, err := cf.store.CreateReport(context.Background(), domain.ReportRecord{
		ID: id, SessionID: cf.worker, ProjectID: "demo", State: domain.ReportDone, Note: note,
		CreatedAt: cf.now, AvailableAt: cf.now, SettlementDeadline: cf.now.Add(time.Hour), RepeatCount: 1, DeliveryState: domain.ReportPending,
	}); err != nil {
		t.Fatalf("CreateReport: %v", err)
	}
	return id
}

// drive runs one pass of the judge loop a minute later.
func (cf *completionFixture) drive(t *testing.T) {
	t.Helper()
	cf.now = cf.now.Add(time.Minute)
	cf.svc.DriveCompletionChecks(context.Background())
}

func (cf *completionFixture) checks(t *testing.T) []domain.LadoCompletionCheck {
	t.Helper()
	checks, err := cf.svc.CompletionChecks(context.Background(), cf.task.ID)
	if err != nil {
		t.Fatalf("CompletionChecks: %v", err)
	}
	return checks
}

func (cf *completionFixture) last(t *testing.T) domain.LadoCompletionCheck {
	t.Helper()
	checks := cf.checks(t)
	if len(checks) == 0 {
		t.Fatal("no completion check")
	}
	return checks[len(checks)-1]
}

// judged starts the newest check's judge and returns the check.
func (cf *completionFixture) judged(t *testing.T) domain.LadoCompletionCheck {
	t.Helper()
	cf.drive(t)
	check := cf.last(t)
	if check.State != domain.LadoCompletionJudging || check.JudgeSessionID == "" {
		t.Fatalf("check = %+v, want a judge running", check)
	}
	return check
}

func verdictJSON(result domain.LadoCompletionResult, missing ...string) string {
	v := map[string]any{"result": result, "summary": "The head adds the route.", "missing": []map[string]string{}}
	var list []map[string]string
	for _, id := range missing {
		list = append(list, map[string]string{"id": id, "reason": id + " is not in the diff"})
	}
	if list != nil {
		v["missing"] = list
	}
	data, _ := json.Marshal(v)
	return string(data)
}

// submit has the check's judge submit a verdict.
func (cf *completionFixture) submit(t *testing.T, check domain.LadoCompletionCheck, result domain.LadoCompletionResult, missing ...string) domain.LadoCompletionCheck {
	t.Helper()
	got, err := cf.svc.SubmitCompletionVerdict(context.Background(), check.ID, check.JudgeSessionID, verdictJSON(result, missing...))
	if err != nil {
		t.Fatalf("SubmitCompletionVerdict: %v", err)
	}
	return got
}

func (cf *completionFixture) auditActions(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := cf.raw.QueryRow(`SELECT COUNT(*) FROM lado_audit_events WHERE action = ?`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (cf *completionFixture) alerts(t *testing.T) []string {
	t.Helper()
	rows, err := cf.raw.Query(`SELECT level || ':' || value FROM lado_alerts WHERE kind = ? ORDER BY id`, string(domain.LadoAlertCompletionEscalated))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func (cf *completionFixture) stopped(id domain.SessionID) bool {
	return slices.Contains(cf.sessions.stops(), id)
}

// An observe check records the head and the uncommitted paths the worker had
// when it reported done, starts a read-only judge on the completion stage
// with the conditions, the recorded facts and the done note, and records the
// verdict only: the worker hears nothing and nothing escalates. The judge
// stops once LADO takes its verdict.
func TestCompletionObserveRecordsOnly(t *testing.T) {
	cf := newCompletionFixture(t, domain.LadoCompletionObserve, taskEpoch.Add(-time.Hour))
	cf.git.set(cf.workspace, sha('1'), "notes.txt", "backend/x.go")
	cf.drive(t)
	if len(cf.checks(t)) != 0 {
		t.Fatal("a check started before the worker reported done")
	}
	report := cf.done(t, "S1: route in backend/login.go. T1: go test ./... passed.")
	cf.drive(t)
	check := cf.last(t)
	if check.Mode != domain.LadoCompletionObserve || check.ReportID != report || check.Heads[""] != sha('1') ||
		!slices.Equal(check.Dirty, []string{"backend/x.go", "notes.txt"}) {
		t.Fatalf("check = %+v, want the observe check of the done report with the recorded head and paths", check)
	}
	var ids []string
	for _, c := range check.Conditions {
		ids = append(ids, c.ID)
	}
	if !slices.Equal(ids, []string{"W1", "S1", "A1", "T1"}) {
		t.Fatalf("conditions = %v", ids)
	}
	if check.State != domain.LadoCompletionJudging || check.Attempts != 1 || check.JudgeSessionID == "" {
		t.Fatalf("check = %+v, want its first judge started in the same pass", check)
	}
	spawns := cf.sessions.spawns()
	spawn := spawns[len(spawns)-1]
	wantID := domain.LadoJudgeClientRequestID(check.ID, 1)
	if spawn.ClientRequestID != wantID || spawn.ClientRequestHash != domain.LadoCompletionJudgeHash(wantID) ||
		spawn.Kind != domain.KindWorker || spawn.RequestedMode != domain.SessionModeChat || spawn.ProjectID != "demo" {
		t.Fatalf("judge spawn = %+v", spawn)
	}
	for _, want := range []string{string(check.ID), "S1 (step): Add the login route", "W1 (commit)", sha('1'), "git diff " + sha('b') + " " + sha('1'),
		"  - backend/x.go", "> S1: route in backend/login.go", "done (the report this check judges)"} {
		if !strings.Contains(spawn.Prompt, want) {
			t.Fatalf("judge prompt lacks %q:\n%s", want, spawn.Prompt)
		}
	}
	// A second pass starts no second check or judge.
	cf.drive(t)
	if n := len(cf.checks(t)); n != 1 || len(cf.sessions.spawns()) != len(spawns) {
		t.Fatalf("checks = %d, spawns = %d, want one of each", n, len(cf.sessions.spawns()))
	}

	got := cf.submit(t, check, domain.LadoCompletionResultIncomplete, "S1")
	if got.State != domain.LadoCompletionIncomplete || got.Result != domain.LadoCompletionResultIncomplete || !slices.Equal(got.MissingIDs(), []string{"S1"}) {
		t.Fatalf("check = %+v, want the incomplete verdict recorded", got)
	}
	if msgs := cf.sessions.messages(cf.worker); len(msgs) != 0 {
		t.Fatalf("the worker heard %q, want nothing in observe", msgs)
	}
	if !cf.stopped(check.JudgeSessionID) {
		t.Fatal("the judge still runs after its verdict")
	}
	if alerts := cf.alerts(t); len(alerts) != 0 || cf.auditActions(t, domain.LadoCompletionAuditFeedbackSent) != 0 {
		t.Fatalf("alerts = %v, want none in observe", alerts)
	}
	if cf.auditActions(t, domain.LadoCompletionAuditCheckStarted) != 1 || cf.auditActions(t, domain.LadoCompletionAuditJudgeSpawned) != 1 || cf.auditActions(t, domain.LadoCompletionAuditVerdict) != 1 {
		t.Fatal("want check_started, judge_spawned and verdict audited once")
	}
}

// A run that started before the switch to enforce stays observe: its check
// records only. A done before ModeSince is never judged.
func TestCompletionRunBeforeEnforceStaysObserve(t *testing.T) {
	cf := newCompletionFixture(t, domain.LadoCompletionObserve, taskEpoch.Add(-time.Hour))
	cf.done(t, "early")
	cf.setMode(t, domain.LadoCompletionEnforce, cf.now.Add(time.Minute))
	cf.drive(t)
	if n := len(cf.checks(t)); n != 0 {
		t.Fatalf("checks = %d, want none of a done reported before ModeSince", n)
	}
	cf.now = cf.now.Add(5 * time.Minute)
	cf.done(t, "after the switch")
	check := cf.judged(t)
	if check.Mode != domain.LadoCompletionObserve {
		t.Fatalf("mode = %s, want observe for a run started before enforce", check.Mode)
	}
	cf.submit(t, check, domain.LadoCompletionResultIncomplete, "S1")
	if msgs := cf.sessions.messages(cf.worker); len(msgs) != 0 {
		t.Fatalf("the worker heard %q", msgs)
	}
}

// Off starts no check.
func TestCompletionOffStartsNothing(t *testing.T) {
	cf := newCompletionFixture(t, domain.LadoCompletionOff, taskEpoch.Add(-time.Hour))
	cf.done(t, "done")
	cf.drive(t)
	if n := len(cf.checks(t)); n != 0 || len(cf.sessions.spawns()) != 0 {
		t.Fatalf("checks = %d, want none while off", n)
	}
}

// Enforced, an incomplete verdict goes back to the worker from the daemon
// with the missing conditions; the third verdict in a row with the same
// missing conditions escalates (same_reason) with its alert. A new done after
// the escalation is judged again, and a complete verdict passes.
func TestCompletionEnforceFeedbackEscalationAndFix(t *testing.T) {
	cf := newCompletionFixture(t, domain.LadoCompletionEnforce, taskEpoch.Add(-time.Hour))
	for round := 1; round <= 3; round++ {
		cf.now = cf.now.Add(time.Minute)
		cf.done(t, fmt.Sprintf("round %d", round))
		check := cf.judged(t)
		if check.Mode != domain.LadoCompletionEnforce {
			t.Fatalf("mode = %s, want enforce", check.Mode)
		}
		got := cf.submit(t, check, domain.LadoCompletionResultIncomplete, "S1")
		msgs := cf.sessions.messages(cf.worker)
		if round < 3 {
			if got.State != domain.LadoCompletionIncomplete || len(msgs) != round {
				t.Fatalf("round %d: state %s, %d messages; want incomplete and a message", round, got.State, len(msgs))
			}
			last := msgs[len(msgs)-1]
			if !strings.Contains(last, "- S1: Add the login route") || !strings.Contains(last, "S1 is not in the diff") || !strings.Contains(last, "ao report --done") {
				t.Fatalf("feedback = %q", last)
			}
			continue
		}
		if got.State != domain.LadoCompletionEscalated || got.Escalation != domain.LadoCompletionSameReason || len(msgs) != 2 {
			t.Fatalf("round 3: %+v with %d messages, want escalated same_reason and no third message", got, len(msgs))
		}
	}
	if alerts := cf.alerts(t); !slices.Equal(alerts, []string{fmt.Sprintf("1:%d", domain.LadoCompletionSameReason.AlertValue())}) {
		t.Fatalf("alerts = %v", alerts)
	}
	if cf.auditActions(t, domain.LadoCompletionAuditFeedbackSent) != 2 || cf.auditActions(t, domain.LadoCompletionAuditEscalated) != 1 {
		t.Fatal("want two feedbacks and one escalation audited")
	}

	// The worker fixes it and reports done again: judged afresh, complete.
	cf.git.set(cf.workspace, sha('2'))
	cf.now = cf.now.Add(time.Minute)
	cf.done(t, "S1 fixed")
	check := cf.judged(t)
	if check.Heads[""] != sha('2') {
		t.Fatalf("heads = %v, want the new head", check.Heads)
	}
	if got := cf.submit(t, check, domain.LadoCompletionResultComplete); got.State != domain.LadoCompletionComplete {
		t.Fatalf("state = %s, want complete", got.State)
	}
	gate := domain.LadoCompletionGateOf(cf.checks(t), domain.LadoCompletionDone{ReportID: check.ReportID}, true, nil)
	if gate.Outcome != domain.LadoCompletionGatePass {
		t.Fatalf("gate = %+v, want a pass", gate)
	}
}

// The window's MaxChecks-th verdict escalates as max_checks when the missing
// conditions differ.
func TestCompletionEnforceMaxChecks(t *testing.T) {
	cf := newCompletionFixture(t, domain.LadoCompletionEnforce, taskEpoch.Add(-time.Hour))
	settings, _ := cf.store.LadoCompletionSettings(context.Background())
	settings.MaxChecks = 2
	if _, err := cf.store.SetLadoCompletionSettings(context.Background(), settings, cf.now); err != nil {
		t.Fatal(err)
	}
	cf.done(t, "one")
	cf.submit(t, cf.judged(t), domain.LadoCompletionResultIncomplete, "S1")
	cf.now = cf.now.Add(time.Minute)
	cf.done(t, "two")
	got := cf.submit(t, cf.judged(t), domain.LadoCompletionResultIncomplete, "A1")
	if got.State != domain.LadoCompletionEscalated || got.Escalation != domain.LadoCompletionMaxChecksReached {
		t.Fatalf("check = %+v, want escalated max_checks", got)
	}
	if len(cf.sessions.messages(cf.worker)) != 1 || len(cf.alerts(t)) != 1 {
		t.Fatal("want one feedback and one alert")
	}
}

// A judge whose session ends fails its attempt and a second judge starts;
// one that runs past its time fails the second. An enforced check then
// escalates as judge_failed with its alert; the judges are stopped.
func TestCompletionJudgeFailedEscalates(t *testing.T) {
	cf := newCompletionFixture(t, domain.LadoCompletionEnforce, taskEpoch.Add(-time.Hour))
	cf.done(t, "done")
	first := cf.judged(t)
	cf.sessions.end(first.JudgeSessionID)
	cf.drive(t)
	second := cf.last(t)
	if second.Attempts != 2 || second.JudgeSessionID == first.JudgeSessionID || second.JudgeSessionID == "" {
		t.Fatalf("check = %+v, want a second judge", second)
	}
	cf.now = cf.now.Add(domain.LadoCompletionJudgeTimeout + time.Minute)
	cf.drive(t)
	got := cf.last(t)
	if got.State != domain.LadoCompletionEscalated || got.Escalation != domain.LadoCompletionJudgeFailedEscalation || got.JudgedAt.IsZero() {
		t.Fatalf("check = %+v, want escalated judge_failed", got)
	}
	if !cf.stopped(second.JudgeSessionID) || len(cf.alerts(t)) != 1 {
		t.Fatal("want the second judge stopped and one alert")
	}
	if n := len(cf.sessions.spawns()); n != 2 {
		t.Fatalf("spawns = %d, want two judges", n)
	}
}

// In observe, judges that fail leave the check judge_failed, without an alert.
// A judge that failed to spawn counts as a failed attempt. A quiet judge is
// reminded once and fails when its turn ends again.
func TestCompletionObserveJudgeFailed(t *testing.T) {
	cf := newCompletionFixture(t, domain.LadoCompletionObserve, taskEpoch.Add(-time.Hour))
	cf.sessions.spawnErrs = []error{errors.New("no slot")}
	cf.done(t, "done")
	cf.drive(t)
	if check := cf.last(t); check.State != domain.LadoCompletionJudging || check.JudgeSessionID != "" || check.Attempts != 1 {
		t.Fatalf("check = %+v, want the first attempt without a session", check)
	}
	cf.drive(t)
	judge := cf.last(t)
	if judge.Attempts != 2 || judge.JudgeSessionID == "" {
		t.Fatalf("check = %+v, want the second judge", judge)
	}
	cf.sessions.idle(judge.JudgeSessionID, cf.now.Add(time.Second))
	cf.now = cf.now.Add(planIdleGrace)
	cf.drive(t)
	if msgs := cf.sessions.messages(judge.JudgeSessionID); len(msgs) != 1 || !strings.Contains(msgs[0], "ao lado completion submit --check "+string(judge.ID)) {
		t.Fatalf("judge messages = %q, want one reminder", msgs)
	}
	cf.sessions.idle(judge.JudgeSessionID, cf.now.Add(time.Second))
	cf.now = cf.now.Add(planIdleGrace)
	cf.drive(t)
	got := cf.last(t)
	if got.State != domain.LadoCompletionJudgeFailed || got.Escalation != "" || len(cf.alerts(t)) != 0 || !cf.stopped(judge.JudgeSessionID) {
		t.Fatalf("check = %+v, alerts %v; want judge_failed without an alert and the judge stopped", got, cf.alerts(t))
	}
}

// Only the check's judge submits; a verdict LADO cannot read is refused and
// the judge may send it again.
func TestCompletionSubmitRefusals(t *testing.T) {
	cf := newCompletionFixture(t, domain.LadoCompletionEnforce, taskEpoch.Add(-time.Hour))
	cf.done(t, "done")
	check := cf.judged(t)
	ctx := context.Background()
	if _, err := cf.svc.SubmitCompletionVerdict(ctx, check.ID, cf.worker, verdictJSON(domain.LadoCompletionResultComplete)); apiCode(err) != CodeCompletionSubmitRefused {
		t.Fatalf("a worker's verdict = %v, want refused", err)
	}
	if _, err := cf.svc.SubmitCompletionVerdict(ctx, "lado-completion-nope", check.JudgeSessionID, "{}"); apiCode(err) != CodeCompletionCheckNotFound {
		t.Fatalf("an unknown check = %v", err)
	}
	if _, err := cf.svc.SubmitCompletionVerdict(ctx, check.ID, check.JudgeSessionID, verdictJSON(domain.LadoCompletionResultIncomplete, "S9")); apiCode(err) != CodeCompletionVerdictInvalid {
		t.Fatalf("an unknown condition = %v, want invalid", err)
	}
	if cf.stopped(check.JudgeSessionID) {
		t.Fatal("an invalid verdict stopped the judge")
	}
	cf.submit(t, check, domain.LadoCompletionResultComplete)
	if _, err := cf.svc.SubmitCompletionVerdict(ctx, check.ID, check.JudgeSessionID, verdictJSON(domain.LadoCompletionResultComplete)); apiCode(err) != CodeCompletionSubmitRefused {
		t.Fatalf("a second verdict = %v, want refused", err)
	}
}

// presenceFor returns a presence check that proves action on subject, or
// fails for anything else.
func (cf *completionFixture) presenceFor(t *testing.T) PresenceCheck {
	return func(action, subject string) (domain.LadoPresenceProof, error) {
		cf.nonces++
		return domain.LadoPresenceProof{
			Nonce: fmt.Sprintf("nonce-c%02d-AAAAAAAAAAAAAAAA", cf.nonces), Action: action, SubjectID: subject,
			ExpiresAt: cf.now.Add(time.Minute), UsedAt: cf.now,
		}, nil
	}
}

// Accepting needs presence; an accepted session gets no more checks and its
// gate passes. A proof is used once.
func TestCompletionAcceptNeedsPresence(t *testing.T) {
	cf := newCompletionFixture(t, domain.LadoCompletionEnforce, taskEpoch.Add(-time.Hour))
	ctx := context.Background()
	cf.done(t, "done")
	check := cf.judged(t)
	if _, err := cf.svc.AcceptCompletionCheck(ctx, check.ID, cf.presenceFor(t)); apiCode(err) != CodeCompletionAcceptRefused {
		t.Fatalf("accepting a judging check = %v, want refused", err)
	}
	cf.submit(t, check, domain.LadoCompletionResultIncomplete, "S1")
	if _, err := cf.svc.AcceptCompletionCheck(ctx, check.ID, nil); apiCode(err) != CodeCompletionPresenceRequired {
		t.Fatalf("accepting without presence = %v, want LADO_PRESENCE_REQUIRED", err)
	}
	fixed := domain.LadoPresenceProof{Nonce: "nonce-fixed-AAAAAAAAAAAAAAAA", Action: domain.LadoPresenceCompletionAccept, SubjectID: string(check.ID), ExpiresAt: cf.now.Add(time.Minute), UsedAt: cf.now}
	replay := func(string, string) (domain.LadoPresenceProof, error) { return fixed, nil }
	got, err := cf.svc.AcceptCompletionCheck(ctx, check.ID, replay)
	if err != nil || got.State != domain.LadoCompletionAccepted {
		t.Fatalf("AcceptCompletionCheck = %+v, %v; want accepted", got, err)
	}
	if cf.auditActions(t, domain.LadoCompletionAuditAccepted) != 1 {
		t.Fatal("want the acceptance audited")
	}
	// A proof for another check proves nothing here.
	wrong := func(string, string) (domain.LadoPresenceProof, error) {
		return domain.LadoPresenceProof{Nonce: "nonce-wrong-AAAAAAAAAAAAAAAA", Action: domain.LadoPresenceCompletionAccept, SubjectID: "other", UsedAt: cf.now}, nil
	}
	cf.now = cf.now.Add(time.Minute)
	cf.done(t, "again")
	cf.drive(t)
	if n := len(cf.checks(t)); n != 1 {
		t.Fatalf("checks = %d, want no check after the acceptance", n)
	}
	gate := domain.LadoCompletionGateOf(cf.checks(t), domain.LadoCompletionDone{ReportID: "report-2"}, true, nil)
	if gate.Outcome != domain.LadoCompletionGatePass || !gate.Accepted {
		t.Fatalf("gate = %+v, want the accepted pass", gate)
	}
	// Settings: a proof used before is refused, so is one of other settings.
	next := domain.LadoCompletionSettings{Mode: domain.LadoCompletionObserve, MaxChecks: 5}
	if _, err := cf.svc.SetCompletionSettings(ctx, next, replay); apiCode(err) != CodeCompletionPresenceRequired {
		t.Fatalf("a proof of another action = %v", err)
	}
	if _, err := cf.svc.SetCompletionSettings(ctx, next, wrong); apiCode(err) != CodeCompletionPresenceRequired {
		t.Fatalf("a proof of another subject = %v", err)
	}
}

// Every settings change needs presence on the new settings; the mode's
// change moves ModeSince; bad settings are refused; the same settings need
// nothing.
func TestCompletionSettingsNeedPresence(t *testing.T) {
	cf := newCompletionFixture(t, domain.LadoCompletionObserve, taskEpoch.Add(-time.Hour))
	ctx := context.Background()
	before, _ := cf.svc.CompletionSettings(ctx)
	next := domain.LadoCompletionSettings{Mode: domain.LadoCompletionEnforce, Parts: true, MaxChecks: 3}
	if _, err := cf.svc.SetCompletionSettings(ctx, next, nil); apiCode(err) != CodeCompletionPresenceRequired {
		t.Fatalf("without presence = %v", err)
	}
	if _, err := cf.svc.SetCompletionSettings(ctx, domain.LadoCompletionSettings{Mode: "loud", MaxChecks: 3}, cf.presenceFor(t)); apiCode(err) != CodeCompletionSettingsInvalid {
		t.Fatalf("an unknown mode = %v", err)
	}
	if _, err := cf.svc.SetCompletionSettings(ctx, domain.LadoCompletionSettings{Mode: domain.LadoCompletionObserve, MaxChecks: 11}, cf.presenceFor(t)); apiCode(err) != CodeCompletionSettingsInvalid {
		t.Fatalf("maxChecks 11 = %v", err)
	}
	var subject string
	presence := func(action, s string) (domain.LadoPresenceProof, error) {
		subject = s
		return cf.presenceFor(t)(action, s)
	}
	got, err := cf.svc.SetCompletionSettings(ctx, next, presence)
	if err != nil || got.Mode != domain.LadoCompletionEnforce || !got.Parts || got.MaxChecks != 3 || !got.ModeSince.Equal(cf.now) || got.ModeSince.Equal(before.ModeSince) {
		t.Fatalf("SetCompletionSettings = %+v, %v", got, err)
	}
	if subject != domain.LadoCompletionSettingsSubject(next) || cf.auditActions(t, domain.LadoCompletionAuditSettingsChanged) != 1 {
		t.Fatalf("subject = %q, want the new settings' and one audit", subject)
	}
	if _, err := cf.svc.SetCompletionSettings(ctx, next, nil); err != nil {
		t.Fatalf("the same settings = %v, want no change and no proof", err)
	}
}

// A run whose mode is lowered while its enforce check is judged is
// released: the verdict is recorded only, with the release audited.
func TestCompletionLoweredModeReleases(t *testing.T) {
	cf := newCompletionFixture(t, domain.LadoCompletionEnforce, taskEpoch.Add(-time.Hour))
	cf.done(t, "done")
	check := cf.judged(t)
	cf.setMode(t, domain.LadoCompletionObserve, cf.now)
	got := cf.submit(t, check, domain.LadoCompletionResultIncomplete, "S1")
	if got.State != domain.LadoCompletionIncomplete || len(cf.sessions.messages(cf.worker)) != 0 {
		t.Fatalf("check = %+v, want recorded only", got)
	}
	if cf.auditActions(t, domain.LadoCompletionAuditReleased) != 1 {
		t.Fatal("want the release audited once")
	}
	gate := domain.LadoCompletionGateOf(cf.checks(t), domain.LadoCompletionDone{ReportID: got.ReportID}, false, nil)
	if gate.Outcome != domain.LadoCompletionGatePass || !gate.Released {
		t.Fatalf("gate = %+v, want released", gate)
	}
}

// A rating needs a judged check and no agent behind the request.
func TestCompletionRating(t *testing.T) {
	cf := newCompletionFixture(t, domain.LadoCompletionObserve, taskEpoch.Add(-time.Hour))
	ctx := context.Background()
	cf.done(t, "done")
	check := cf.judged(t)
	if _, err := cf.svc.RateCompletionCheck(ctx, check.ID, domain.LadoCompletionAgree); apiCode(err) != CodeCompletionRatingRefused {
		t.Fatalf("rating an unjudged check = %v", err)
	}
	cf.submit(t, check, domain.LadoCompletionResultIncomplete, "S1")
	if _, err := cf.svc.RateCompletionCheck(caller.With(ctx, string(cf.worker)), check.ID, domain.LadoCompletionAgree); apiCode(err) != CodeCompletionRatingRefused {
		t.Fatalf("an agent's rating = %v, want refused", err)
	}
	if _, err := cf.svc.RateCompletionCheck(ctx, check.ID, "maybe"); apiCode(err) != CodeCompletionRatingInvalid {
		t.Fatalf("an unknown rating = %v", err)
	}
	got, err := cf.svc.RateCompletionCheck(ctx, check.ID, domain.LadoCompletionAgree)
	if err != nil || got.Rating != domain.LadoCompletionAgree {
		t.Fatalf("RateCompletionCheck = %+v, %v", got, err)
	}
}

// After LadoCompletionObservation in observe, each LADO mode project's
// orchestrator hears once, with the counts; the mode stays.
func TestCompletionObservationNoticeOnce(t *testing.T) {
	cf := newCompletionFixture(t, domain.LadoCompletionObserve, taskEpoch.Add(-time.Hour))
	cf.done(t, "done")
	cf.submit(t, cf.judged(t), domain.LadoCompletionResultIncomplete, "S1")
	cf.drive(t)
	if n := cf.count(t, "lado_orchestrator_notices WHERE notice_key LIKE 'completion_observed:%'"); n != 0 {
		t.Fatalf("notices = %d before the period ended", n)
	}
	cf.now = taskEpoch.Add(domain.LadoCompletionObservation)
	cf.drive(t)
	cf.drive(t)
	// A restart forgets the loop's memory; the key keeps it once.
	cf.svc.completion = completionLoop{}
	cf.drive(t)
	var n int
	var text string
	if err := cf.raw.QueryRow(`SELECT COUNT(*), MAX(text) FROM lado_orchestrator_notices WHERE notice_key LIKE 'completion_observed:%'`).Scan(&n, &text); err != nil {
		t.Fatal(err)
	}
	if n != 1 || !strings.Contains(text, "판정 1건, incomplete 1건") || !strings.Contains(text, "Settings › Runs") {
		t.Fatalf("notices = %d (%q), want one with the counts", n, text)
	}
	if settings, _ := cf.svc.CompletionSettings(context.Background()); settings.Mode != domain.LadoCompletionObserve {
		t.Fatalf("mode = %s, want observe still", settings.Mode)
	}
}

// A workspace folder that is no repository is read child by child, and the
// plan's repos list names the repositories when it has one.
func TestCompletionReadsWorkspaceRepositories(t *testing.T) {
	cf := newCompletionFixture(t, domain.LadoCompletionObserve, taskEpoch.Add(-time.Hour))
	ctx := context.Background()
	back, front := filepath.Join(cf.workspace, "back"), filepath.Join(cf.workspace, "front")
	cf.git.set(back, sha('3'), "x.go")
	cf.git.set(front, sha('4'))
	folder, err := cf.svc.readWorkerFolder(ctx, "demo", cf.workspace, []string{"back", "front/"})
	if err != nil {
		t.Fatalf("readWorkerFolder: %v", err)
	}
	if folder.heads["back"] != sha('3') || folder.heads["front"] != sha('4') || !slices.Equal(folder.dirty, []string{"back/x.go"}) {
		t.Fatalf("folder = %+v", folder)
	}
	if _, err := cf.svc.readWorkerFolder(ctx, "demo", "", nil); err == nil {
		t.Fatal("an unknown folder read")
	}
}

// A single worker that guessed back from its paths (GuessedPRRepo, #245)
// and has no PRRepos is judged on every repository of its workspace folder:
// the check records front's head and its uncommitted change too. The guess
// does not narrow what completion reads.
func TestCompletionReadsEveryRepositoryWithAGuess(t *testing.T) {
	cf := newCompletionFixture(t, domain.LadoCompletionObserve, taskEpoch.Add(-time.Hour), func(e *domain.LadoExecution) {
		e.GuessedPRRepo = "back"
	})
	ctx := context.Background()
	for _, child := range []domain.WorkspaceRepoRecord{
		{Name: "back", RelativePath: "back", RepoOriginURL: "git@github.com:acme/back.git", RegisteredAt: taskEpoch},
		{Name: "front", RelativePath: "front", RepoOriginURL: "git@github.com:acme/front.git", RegisteredAt: taskEpoch},
	} {
		if err := cf.store.AddWorkspaceRepo(ctx, "demo", child); err != nil {
			t.Fatalf("AddWorkspaceRepo %s: %v", child.Name, err)
		}
	}
	exec, found, err := cf.store.LadoExecution(ctx, cf.worker)
	if err != nil || !found || exec.GuessedPRRepo != "back" || len(exec.PRRepos) != 0 {
		t.Fatalf("execution = %+v (%v, %v), want the guess back alone", exec, found, err)
	}
	// The worker's folder is no repository; its children are.
	cf.git.mu.Lock()
	delete(cf.git.heads, cf.workspace)
	cf.git.mu.Unlock()
	cf.git.set(filepath.Join(cf.workspace, "back"), sha('3'))
	cf.git.set(filepath.Join(cf.workspace, "front"), sha('4'), "src/y.go")

	cf.done(t, "S1: done.")
	cf.drive(t)
	check := cf.last(t)
	if check.Heads["back"] != sha('3') || check.Heads["front"] != sha('4') || !slices.Equal(check.Dirty, []string{"front/src/y.go"}) {
		t.Fatalf("check heads %v, dirty %v; want back and front read with front's change", check.Heads, check.Dirty)
	}
}
