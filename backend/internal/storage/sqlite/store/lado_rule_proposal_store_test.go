package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var ladoProposalAt = time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)

const (
	ladoRulePRA  = "https://github.com/acme/back/pull/1"
	ladoRulePRA2 = "https://github.com/acme/front/pull/1"
	ladoRulePRB  = "https://github.com/acme/back/pull/2"
	ladoRulePRX  = "https://github.com/acme/other/pull/9"
	ladoRuleOld  = "https://github.com/acme/back/pull/0"
)

type ladoRuleFixture struct {
	s       *sqlite.Store
	raw     *sql.DB
	session domain.SessionID
}

func newLadoRuleFixture(t *testing.T) *ladoRuleFixture {
	t.Helper()
	s, raw := openLadoAuditStore(t)
	seedProject(t, s, "rp")
	seedProject(t, s, "other")
	session, err := s.CreateSession(context.Background(), sampleRecord("rp"))
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	return &ladoRuleFixture{s: s, raw: raw, session: session.ID}
}

func (f *ladoRuleFixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := f.raw.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func (f *ladoRuleFixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := f.raw.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// task, execution and verification write the rows straight: the raw
// connection does not check foreign keys, so a test needs no plan chain.
func (f *ladoRuleFixture) task(t *testing.T, id, project string) {
	t.Helper()
	f.exec(t, `INSERT INTO lado_tasks (id, project_id, issue_repo, created_at, updated_at) VALUES (?, ?, 'github:acme/back', ?, ?)`,
		id, project, ladoProposalAt, ladoProposalAt)
}

func (f *ladoRuleFixture) execution(t *testing.T, session, task string) {
	t.Helper()
	f.exec(t, `INSERT INTO lado_executions (session_id, task_id, queue_entry_id, plan_revision_id, plan_approval_id, policy_snapshot_id, attempt, started_at)
		VALUES (?, ?, ?, 'rev', 'approval', 'snapshot', 1, ?)`, session, task, "entry-"+session, ladoProposalAt)
}

func (f *ladoRuleFixture) verification(t *testing.T, session, head, pr, outcome, content string, at time.Time) {
	t.Helper()
	f.exec(t, `INSERT INTO lado_verifications (execution_session_id, head_sha, pr_url, outcome, content_json, sha256, computed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, session, strings.Repeat(head, 40), pr, outcome, content, strings.Repeat("a", 64), at)
}

func (f *ladoRuleFixture) pr(t *testing.T, url string) {
	t.Helper()
	f.exec(t, `INSERT INTO pr (url, session_id, updated_at) VALUES (?, ?, ?)`, url, f.session, ladoProposalAt)
}

func (f *ladoRuleFixture) comment(t *testing.T, pr, id, thread, file, body string, bot bool, at time.Time) {
	t.Helper()
	f.exec(t, `INSERT INTO pr_comment (pr_url, comment_id, author, file, line, body, created_at, thread_id, url, is_bot)
		VALUES (?, ?, 'dev', ?, 4, ?, ?, ?, ?, ?)`, pr, id, file, body, at, thread, pr+"#"+id, bot)
}

func ladoRuleAddProposal(project, key string) domain.LadoRuleProposal {
	return domain.LadoRuleProposal{
		ProjectID: domain.ProjectID(project), Kind: domain.LadoRuleProposalAdd, Key: key,
		Scope: domain.LadoScopeProject, ScopeID: project, Name: "Wrap errors", Category: "errors",
		Instruction: "Wrap every returned error with context.",
		Evidence: []domain.LadoRuleEvidence{{Kind: domain.LadoRuleEvidenceReviewComment,
			SignalKey: domain.LadoRuleReviewSignalKey(ladoRulePRA, "c1"), TaskID: "task-a", PRURL: ladoRulePRA, File: "a.go", Excerpt: "wrap"}},
		Critiques: []domain.LadoRuleCritique{{Lens: domain.LadoRuleLensPrevents, Verdict: domain.LadoRuleVerdictHold, Reason: "yes"}},
		RunID:     "run-1",
		CreatedAt: ladoProposalAt,
	}
}

func TestLadoRuleProposalMaterialsPickThreadFirstComments(t *testing.T) {
	f := newLadoRuleFixture(t)
	ctx := context.Background()
	for _, task := range [][2]string{{"task-a", "rp"}, {"task-b", "rp"}, {"task-x", "other"}} {
		f.task(t, task[0], task[1])
	}
	f.execution(t, "exec-a", "task-a")
	f.execution(t, "exec-a2", "task-a")
	f.execution(t, "exec-b", "task-b")
	f.execution(t, "exec-x", "task-x")
	since := ladoProposalAt.Add(-30 * 24 * time.Hour)
	fail := `{"items":[{"kind":"commands","outcome":"fail","code":"command_failed"}]}`
	f.verification(t, "exec-a", "1", ladoRulePRA, "pass", `{}`, ladoProposalAt.Add(-2*time.Hour))
	f.verification(t, "exec-a", "2", ladoRulePRA, "fail", fail, ladoProposalAt.Add(-time.Hour))
	f.verification(t, "exec-a2", "3", ladoRulePRA2, "pass", `{}`, ladoProposalAt.Add(-3*time.Hour))
	f.verification(t, "exec-b", "4", ladoRulePRB, "fail", fail, ladoProposalAt)
	f.verification(t, "exec-b", "5", ladoRuleOld, "fail", fail, since.Add(-time.Hour))
	f.verification(t, "exec-x", "6", ladoRulePRX, "fail", fail, ladoProposalAt)
	for _, url := range []string{ladoRulePRA, ladoRulePRA2, ladoRulePRB, ladoRulePRX, ladoRuleOld} {
		f.pr(t, url)
	}
	t0 := ladoProposalAt.Add(-5 * time.Hour)
	// GitHub node ids: the reply's id sorts before the first comment's.
	f.comment(t, ladoRulePRA, "PRRC_kwDOzz9", "PRRT_1", "a.go", "wrap the error", false, t0)
	f.comment(t, ladoRulePRA, "PRRC_kwDOaa1", "PRRT_1", "a.go", "done", false, t0.Add(time.Minute))
	// The same time for both, as rows stored before the provider's time:
	// the row stored first is the first comment.
	f.comment(t, ladoRulePRA, "PRRC_kwDOyy2", "PRRT_2", "b.go", "check the length", false, t0)
	f.comment(t, ladoRulePRA, "PRRC_kwDOaa2", "PRRT_2", "b.go", "fixed", false, t0)
	// The provider's time wins over the row order: the reply was stored first.
	f.comment(t, ladoRulePRA2, "PRRC_reply3", "PRRT_3", "c.ts", "ok", false, t0.Add(time.Hour))
	f.comment(t, ladoRulePRA2, "PRRC_first3", "PRRT_3", "c.ts", "name the type", false, t0)
	// A bot's thread is left out with its human reply, and so is a bot's
	// comment without a thread.
	f.comment(t, ladoRulePRB, "PRRC_bot4", "PRRT_4", "a.go", "lint says", true, t0)
	f.comment(t, ladoRulePRB, "PRRC_human4", "PRRT_4", "a.go", "fixed", false, t0.Add(time.Minute))
	f.comment(t, ladoRulePRB, "IC_bot", "", "", "coverage dropped", true, t0)
	f.comment(t, ladoRulePRB, "IC_human", "", "", "please split this", false, t0)
	f.comment(t, ladoRulePRB, "PRRC_b5", "PRRT_5", "a.go", "wrap the error", false, t0)
	f.comment(t, ladoRuleOld, "PRRC_old", "PRRT_6", "a.go", "too old", false, t0)
	f.comment(t, ladoRulePRX, "PRRC_x", "PRRT_7", "a.go", "other project", false, t0)
	f.exec(t, `INSERT INTO lado_plan_requests (id, task_id, session_id, issue_snapshot_sha256, note, requested_at) VALUES
		('req-1', 'task-a', 's', ?, 'split the parts', ?),
		('req-2', 'task-a', 's', ?, '', ?),
		('req-3', 'task-b', 's', ?, 'too old', ?),
		('req-4', 'task-x', 's', ?, 'other project', ?)`,
		strings.Repeat("b", 64), ladoProposalAt, strings.Repeat("b", 64), ladoProposalAt,
		strings.Repeat("b", 64), since.Add(-time.Hour), strings.Repeat("b", 64), ladoProposalAt)

	m, err := f.s.LadoRuleProposalMaterials(ctx, "rp", since)
	if err != nil {
		t.Fatalf("materials: %v", err)
	}
	var prs []string
	for _, pr := range m.PRs {
		prs = append(prs, pr.PRURL+"@"+string(pr.TaskID))
	}
	if want := []string{ladoRulePRA2 + "@task-a", ladoRulePRA + "@task-a", ladoRulePRB + "@task-b"}; !slices.Equal(prs, want) {
		t.Fatalf("PRs = %v, want %v", prs, want)
	}
	if !m.PRs[1].LastVerifiedAt.Equal(ladoProposalAt.Add(-time.Hour)) {
		t.Errorf("PR A last verified %v, want its latest verification", m.PRs[1].LastVerifiedAt)
	}
	var comments []string
	for _, c := range m.Comments {
		comments = append(comments, c.CommentID+"@"+string(c.TaskID))
	}
	want := []string{"PRRC_first3@task-a", "PRRC_kwDOzz9@task-a", "PRRC_kwDOyy2@task-a", "IC_human@task-b", "PRRC_b5@task-b"}
	if !slices.Equal(comments, want) {
		t.Fatalf("comments = %v, want %v", comments, want)
	}
	if c := m.Comments[1]; c.File != "a.go" || c.Line != 4 || c.Body != "wrap the error" || c.URL != ladoRulePRA+"#PRRC_kwDOzz9" ||
		c.ThreadID != "PRRT_1" || !c.CreatedAt.Equal(t0) {
		t.Errorf("first comment = %+v", c)
	}
	var failures []string
	for _, fl := range m.Failures {
		failures = append(failures, fl.PRURL+"@"+string(fl.TaskID))
		if !json.Valid(fl.Content) || len(fl.HeadSHA) != 40 {
			t.Errorf("failure %+v", fl)
		}
	}
	if want := []string{ladoRulePRA + "@task-a", ladoRulePRB + "@task-b"}; !slices.Equal(failures, want) {
		t.Fatalf("failures = %v, want %v", failures, want)
	}
	if len(m.PlanNotes) != 1 || m.PlanNotes[0].Note != "split the parts" || m.PlanNotes[0].TaskID != "task-a" {
		t.Fatalf("plan notes = %+v", m.PlanNotes)
	}

	all, err := f.s.LadoRuleProposalMaterials(ctx, "rp", time.Time{})
	if err != nil || len(all.PRs) != 4 || len(all.PlanNotes) != 2 {
		t.Fatalf("materials without a window: %d PRs %d notes, %v", len(all.PRs), len(all.PlanNotes), err)
	}
	empty, err := f.s.LadoRuleProposalMaterials(ctx, "nothing", since)
	if err != nil || len(empty.PRs) != 0 || empty.Comments == nil || empty.Failures == nil {
		t.Fatalf("materials of a project without PRs = %+v, %v", empty, err)
	}
}

func TestLadoRuleProposalInsertAndTransition(t *testing.T) {
	f := newLadoRuleFixture(t)
	ctx := context.Background()

	p, err := f.s.InsertLadoRuleProposal(ctx, ladoRuleAddProposal("rp", "wrap-errors"), domain.LadoAuditEvent{})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if !strings.HasPrefix(string(p.ID), "lado-rprop-") || p.State != domain.LadoRuleProposalPending ||
		p.Enforcement != domain.LadoEnforcementPrompt || len(p.Evidence) != 1 || len(p.Critiques) != 1 ||
		p.RelatedRules == nil || p.DecidedAt != nil || !p.CreatedAt.Equal(ladoProposalAt) {
		t.Fatalf("stored proposal = %+v", p)
	}
	if got := f.count(t, `SELECT COUNT(*) FROM lado_audit_events WHERE action = ? AND subject_kind = 'rule_proposal' AND subject_id = ?
		AND actor = 'lado' AND json_extract(payload_json, '$.key') = 'wrap-errors'`, domain.LadoAuditRuleProposalCreated, p.ID); got != 1 {
		t.Fatalf("created audit events = %d", got)
	}

	_, err = f.s.InsertLadoRuleProposal(ctx, ladoRuleAddProposal("rp", "wrap-errors"), domain.LadoAuditEvent{})
	if !errors.Is(err, domain.ErrLadoRuleProposalDuplicateKey) {
		t.Fatalf("second pending key: err = %v, want ErrLadoRuleProposalDuplicateKey", err)
	}
	if got := f.count(t, `SELECT COUNT(*) FROM lado_audit_events WHERE action = ?`, domain.LadoAuditRuleProposalCreated); got != 1 {
		t.Fatalf("a refused insert left an audit event: %d", got)
	}
	if _, err := f.s.InsertLadoRuleProposal(ctx, ladoRuleAddProposal("other", "wrap-errors"), domain.LadoAuditEvent{}); err != nil {
		t.Fatalf("the same key in another project: %v", err)
	}
	bad := ladoRuleAddProposal("rp", "bad")
	bad.Scope = domain.LadoScopeTask
	if _, err := f.s.InsertLadoRuleProposal(ctx, bad, domain.LadoAuditEvent{}); !errors.Is(err, domain.ErrLadoRuleProposalInvalid) {
		t.Fatalf("task scope: err = %v", err)
	}

	got, err := f.s.LadoRuleProposal(ctx, p.ID)
	if err != nil || got.Key != "wrap-errors" || got.Evidence[0].File != "a.go" {
		t.Fatalf("read back = %+v, %v", got, err)
	}
	if _, err := f.s.LadoRuleProposal(ctx, "missing"); !errors.Is(err, domain.ErrLadoRuleProposalNotFound) {
		t.Fatalf("missing: err = %v", err)
	}

	rejected, err := f.s.TransitionLadoRuleProposal(ctx, domain.LadoRuleProposalTransition{
		ID: p.ID, To: domain.LadoRuleProposalRejected, Actor: "api", Reason: "too strict", At: ladoProposalAt.Add(time.Hour)})
	if err != nil || rejected.State != domain.LadoRuleProposalRejected || rejected.DecisionReason != "too strict" ||
		rejected.DecidedActor != "api" || rejected.DecidedAt == nil || !rejected.DecidedAt.Equal(ladoProposalAt.Add(time.Hour)) {
		t.Fatalf("reject = %+v, %v", rejected, err)
	}
	_, err = f.s.TransitionLadoRuleProposal(ctx, domain.LadoRuleProposalTransition{
		ID: p.ID, To: domain.LadoRuleProposalApproved, Actor: "api", At: ladoProposalAt.Add(2 * time.Hour)})
	if !errors.Is(err, domain.ErrLadoRuleProposalDecided) {
		t.Fatalf("approve a rejected proposal: err = %v, want ErrLadoRuleProposalDecided", err)
	}
	if got := f.count(t, `SELECT COUNT(*) FROM lado_audit_events WHERE action = ?`, domain.LadoAuditRuleProposalApproved); got != 0 {
		t.Fatalf("a refused transition left %d audit events", got)
	}
	if _, err := f.s.TransitionLadoRuleProposal(ctx, domain.LadoRuleProposalTransition{
		ID: "missing", To: domain.LadoRuleProposalRejected, Actor: "api", At: ladoProposalAt}); !errors.Is(err, domain.ErrLadoRuleProposalNotFound) {
		t.Fatalf("missing: err = %v", err)
	}
	if _, err := f.s.TransitionLadoRuleProposal(ctx, domain.LadoRuleProposalTransition{
		ID: p.ID, To: domain.LadoRuleProposalPending, Actor: "api", At: ladoProposalAt}); !errors.Is(err, domain.ErrLadoRuleProposalInvalid) {
		t.Fatalf("to pending: err = %v", err)
	}
	if _, err := f.s.TransitionLadoRuleProposal(ctx, domain.LadoRuleProposalTransition{
		ID: p.ID, To: domain.LadoRuleProposalRejected, Actor: "api", Reason: strings.Repeat("x", 501), At: ladoProposalAt}); !errors.Is(err, domain.ErrLadoRuleProposalInvalid) {
		t.Fatalf("long reason: err = %v", err)
	}
	// A rejected proposal still holds its key.
	if _, err := f.s.InsertLadoRuleProposal(ctx, ladoRuleAddProposal("rp", "wrap-errors"), domain.LadoAuditEvent{}); !errors.Is(err, domain.ErrLadoRuleProposalDuplicateKey) {
		t.Fatalf("key of a rejected proposal: err = %v", err)
	}

	// An approved one does not.
	q, err := f.s.InsertLadoRuleProposal(ctx, ladoRuleAddProposal("rp", "check-length"), domain.LadoAuditEvent{Actor: "lado-rules"})
	if err != nil {
		t.Fatal(err)
	}
	approved, err := f.s.TransitionLadoRuleProposal(ctx, domain.LadoRuleProposalTransition{
		ID: q.ID, To: domain.LadoRuleProposalApproved, Actor: "api", RuleID: domain.LadoRuleProposalRuleID(q.ID), At: ladoProposalAt.Add(time.Hour)})
	if err != nil || approved.RuleID != domain.LadoRuleProposalRuleID(q.ID) {
		t.Fatalf("approve = %+v, %v", approved, err)
	}
	if got := f.count(t, `SELECT COUNT(*) FROM lado_audit_events WHERE action = ? AND subject_id = ?
		AND json_extract(payload_json, '$.ruleId') = ?`, domain.LadoAuditRuleProposalApproved, q.ID, approved.RuleID); got != 1 {
		t.Fatalf("approved audit events = %d", got)
	}
	if _, err := f.s.InsertLadoRuleProposal(ctx, ladoRuleAddProposal("rp", "check-length"), domain.LadoAuditEvent{}); err != nil {
		t.Fatalf("key of an approved proposal: %v", err)
	}

	retire := domain.LadoRuleProposal{Kind: domain.LadoRuleProposalRetire, Key: domain.LadoRuleRetireKey("lado-rule-x", 2),
		Scope: domain.LadoScopeGlobal, Name: "Old rule", TargetRuleID: "lado-rule-x", TargetVersion: 2}
	r, err := f.s.InsertLadoRuleProposal(ctx, retire, domain.LadoAuditEvent{At: ladoProposalAt.Add(3 * time.Hour)})
	if err != nil || r.ProjectID != "" || !r.CreatedAt.Equal(ladoProposalAt.Add(3*time.Hour)) {
		t.Fatalf("retire = %+v, %v", r, err)
	}
	if _, err := f.s.TransitionLadoRuleProposal(ctx, domain.LadoRuleProposalTransition{
		ID: r.ID, To: domain.LadoRuleProposalStale, Actor: "lado", At: ladoProposalAt.Add(4 * time.Hour)}); err != nil {
		t.Fatalf("stale: %v", err)
	}

	list, err := f.s.ListLadoRuleProposals(ctx, domain.LadoRuleProposalFilter{})
	if err != nil || len(list) != 5 || list[0].ID != r.ID {
		t.Fatalf("list = %d (first %v), %v; want 5, newest first", len(list), list[0].ID, err)
	}
	pending, err := f.s.ListLadoRuleProposals(ctx, domain.LadoRuleProposalFilter{State: domain.LadoRuleProposalPending, ProjectID: "rp"})
	if err != nil || len(pending) != 1 || pending[0].Key != "check-length" {
		t.Fatalf("pending of rp = %+v, %v", pending, err)
	}
	limited, err := f.s.ListLadoRuleProposals(ctx, domain.LadoRuleProposalFilter{Limit: 2})
	if err != nil || len(limited) != 2 {
		t.Fatalf("limited = %d, %v", len(limited), err)
	}
}

func TestLadoRuleProposalSettingsInTheStore(t *testing.T) {
	f := newLadoRuleFixture(t)
	ctx := context.Background()
	got, err := f.s.LadoRuleProposalSettings(ctx)
	if err != nil || got != domain.DefaultLadoRuleProposalSettings() {
		t.Fatalf("defaults = %+v, %v", got, err)
	}
	on := domain.DefaultLadoRuleProposalSettings()
	on.Enabled, on.MaxCandidates = true, 5
	enabledAt := ladoProposalAt
	on.EnabledAt = &enabledAt
	if _, err := f.s.SetLadoRuleProposalSettings(ctx, on, ladoProposalAt); err != nil {
		t.Fatal(err)
	}
	off := on
	off.Enabled, off.EnabledAt = false, nil
	stored, err := f.s.SetLadoRuleProposalSettings(ctx, off, ladoProposalAt.Add(time.Hour))
	if err != nil || stored.Enabled || stored.EnabledAt == nil || !stored.EnabledAt.Equal(ladoProposalAt) {
		t.Fatalf("stored = %+v, %v; want enabledAt kept", stored, err)
	}
	got, err = f.s.LadoRuleProposalSettings(ctx)
	if err != nil || got.MaxCandidates != 5 || got.Enabled || got.EnabledAt == nil {
		t.Fatalf("read back = %+v, %v", got, err)
	}
	bad := on
	bad.WindowDays = 1
	if _, err := f.s.SetLadoRuleProposalSettings(ctx, bad, ladoProposalAt); !errors.Is(err, domain.ErrLadoRuleProposalSettingsInvalid) {
		t.Fatalf("out of range: err = %v", err)
	}
	// A field the stored JSON lacks reads as its default.
	f.exec(t, `UPDATE lado_rule_proposal_settings SET settings_json = '{"enabled":true}'`)
	if got, err := f.s.LadoRuleProposalSettings(ctx); err != nil || !got.Enabled || got.RetireAfterDays != 120 {
		t.Fatalf("partial JSON = %+v, %v", got, err)
	}
}

func TestLadoRuleProposalRunsInTheStore(t *testing.T) {
	f := newLadoRuleFixture(t)
	ctx := context.Background()
	start := func(project string, at time.Time) domain.LadoRuleProposalRun {
		t.Helper()
		run, err := f.s.StartLadoRuleProposalRun(ctx, domain.LadoRuleProposalRun{ProjectID: domain.ProjectID(project),
			Trigger: domain.LadoRuleRunSchedule, StartedAt: at})
		if err != nil || run.State != domain.LadoRuleRunRunning || run.FinishedAt != nil || run.Refuted == nil {
			t.Fatalf("start = %+v, %v", run, err)
		}
		return run
	}
	finish := func(run domain.LadoRuleProposalRun, state domain.LadoRuleProposalRunState, sha string, calls int, at time.Time) domain.LadoRuleProposalRun {
		t.Helper()
		run.State, run.SignalsSHA256, run.Calls, run.FinishedAt = state, sha, calls, &at
		run.Refuted = []domain.LadoRuleRefutedCandidate{{Key: "k", Name: "n", Lens: domain.LadoRuleLensCheckable, Reason: "same"}}
		stored, err := f.s.FinishLadoRuleProposalRun(ctx, run)
		if err != nil {
			t.Fatalf("finish: %v", err)
		}
		return stored
	}
	if _, ok, err := f.s.LastJudgedLadoRuleProposalRun(ctx, "rp"); ok || err != nil {
		t.Fatalf("last judged without runs = %v, %v", ok, err)
	}
	shaDone := domain.LadoRuleSignalsSHA256([]string{"a"})
	shaNothing := domain.LadoRuleSignalsSHA256([]string{"b"})
	done := finish(start("rp", ladoProposalAt), domain.LadoRuleRunDone, shaDone, 4, ladoProposalAt.Add(time.Minute))
	if len(done.Refuted) != 1 || done.Refuted[0].Lens != domain.LadoRuleLensCheckable || done.Calls != 4 {
		t.Fatalf("done = %+v", done)
	}
	nothing := finish(start("rp", ladoProposalAt.Add(time.Hour)), domain.LadoRuleRunNothingToDo, shaNothing, 0, ladoProposalAt.Add(time.Hour+time.Minute))
	finish(start("rp", ladoProposalAt.Add(2*time.Hour)), domain.LadoRuleRunFailed, domain.LadoRuleSignalsSHA256([]string{"c"}), 1,
		ladoProposalAt.Add(2*time.Hour+time.Minute))
	finish(start("other", ladoProposalAt.Add(3*time.Hour)), domain.LadoRuleRunDone, shaDone, 4, ladoProposalAt.Add(3*time.Hour+time.Minute))
	last, ok, err := f.s.LastJudgedLadoRuleProposalRun(ctx, "rp")
	if err != nil || !ok || last.ID != nothing.ID || last.SignalsSHA256 != shaNothing {
		t.Fatalf("last judged = %+v, %v, %v; want the nothing_to_do run, not the later failed one", last, ok, err)
	}

	if _, err := f.s.FinishLadoRuleProposalRun(ctx, done); err == nil {
		t.Fatal("a finished run finished again")
	}
	if _, err := f.s.FinishLadoRuleProposalRun(ctx, domain.LadoRuleProposalRun{ID: done.ID, State: domain.LadoRuleRunRunning}); err == nil {
		t.Fatal("a run finished as running")
	}

	if n, err := f.s.CountLadoRuleProposalRunsSince(ctx, ladoProposalAt); err != nil || n != 3 {
		t.Fatalf("runs since the first = %d, %v; want 3 that called the agent", n, err)
	}
	if n, err := f.s.CountLadoRuleProposalRunsSince(ctx, ladoProposalAt.Add(90*time.Minute)); err != nil || n != 2 {
		t.Fatalf("runs since 90 minutes later = %d, %v", n, err)
	}

	if _, ok, _ := f.s.RunningLadoRuleProposalRun(ctx); ok {
		t.Fatal("a run is running")
	}
	running := start("rp", ladoProposalAt.Add(4*time.Hour))
	if got, ok, err := f.s.RunningLadoRuleProposalRun(ctx); err != nil || !ok || got.ID != running.ID {
		t.Fatalf("running = %+v, %v, %v", got, ok, err)
	}
	if n, err := f.s.FailInterruptedLadoRuleProposalRuns(ctx, ladoProposalAt.Add(5*time.Hour)); err != nil || n != 1 {
		t.Fatalf("interrupted = %d, %v", n, err)
	}
	failed, err := f.s.LadoRuleProposalRun(ctx, running.ID)
	if err != nil || failed.State != domain.LadoRuleRunFailed || failed.Reason != domain.LadoRuleRunReasonInterrupted || failed.FinishedAt == nil {
		t.Fatalf("interrupted run = %+v, %v", failed, err)
	}
	if last, _, _ := f.s.LastJudgedLadoRuleProposalRun(ctx, "rp"); last.ID != nothing.ID {
		t.Fatalf("last judged after an interrupted run = %s", last.ID)
	}

	runs, err := f.s.ListLadoRuleProposalRuns(ctx, "rp", 0)
	if err != nil || len(runs) != 4 || runs[0].ID != running.ID {
		t.Fatalf("runs of rp = %d, %v; want 4, newest first", len(runs), err)
	}
	if all, err := f.s.ListLadoRuleProposalRuns(ctx, "", 2); err != nil || len(all) != 2 {
		t.Fatalf("all runs limited = %d, %v", len(all), err)
	}
	if _, err := f.s.StartLadoRuleProposalRun(ctx, domain.LadoRuleProposalRun{ProjectID: "rp", Trigger: "cron", StartedAt: ladoProposalAt}); err == nil {
		t.Fatal("an unknown trigger was accepted")
	}
}

func TestLadoRuleProposalHitsInTheStore(t *testing.T) {
	f := newLadoRuleFixture(t)
	ctx := context.Background()
	f.exec(t, `INSERT INTO lado_rules (id, builtin, protected, created_at) VALUES ('lado-rule-a', 0, 0, ?), ('lado-rule-b', 0, 0, ?)`, ladoProposalAt, ladoProposalAt)
	if err := f.s.RecordLadoRuleProposalHits(ctx, []domain.LadoRuleID{"lado-rule-a", "lado-rule-a", "missing", "lado-rule-b"}, ladoProposalAt); err != nil {
		t.Fatal(err)
	}
	if err := f.s.RecordLadoRuleProposalHits(ctx, []domain.LadoRuleID{"lado-rule-a"}, ladoProposalAt.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := f.s.RecordLadoRuleProposalHits(ctx, []domain.LadoRuleID{"lado-rule-b"}, ladoProposalAt.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	hits, err := f.s.LadoRuleProposalHits(ctx)
	if err != nil || len(hits) != 2 {
		t.Fatalf("hits = %+v, %v", hits, err)
	}
	if a := hits["lado-rule-a"]; a.HitCount != 2 || !a.LastHitAt.Equal(ladoProposalAt.Add(time.Hour)) {
		t.Errorf("rule a = %+v", a)
	}
	if b := hits["lado-rule-b"]; b.HitCount != 2 || !b.LastHitAt.Equal(ladoProposalAt) {
		t.Errorf("rule b = %+v, want the later time kept", b)
	}
	if err := f.s.RecordLadoRuleProposalHits(ctx, nil, time.Time{}); err != nil {
		t.Fatalf("no rules: %v", err)
	}
}

// TestLatestLadoAuditEventRuleProposal reads a subject's latest audit event,
// which ladopolicy.LastProposalID reads a rule's proposal from.
func TestLatestLadoAuditEventRuleProposal(t *testing.T) {
	ctx := context.Background()
	f := newLadoRuleFixture(t)
	if _, ok, err := f.s.LatestLadoAuditEvent(ctx, "rule", "lado-rule-x"); err != nil || ok {
		t.Fatalf("no event: ok=%v err=%v, want false and nil", ok, err)
	}
	for i, payload := range []string{`{"version":1}`, `{"version":1,"proposal":"p-1"}`} {
		ev := domain.LadoAuditEvent{At: ladoProposalAt.Add(time.Duration(i) * time.Minute), Actor: "api", Action: "rule.updated", SubjectKind: "rule", SubjectID: "lado-rule-x", Payload: json.RawMessage(payload)}
		if _, err := f.s.AppendLadoAuditEvent(ctx, ev); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	other := domain.LadoAuditEvent{At: ladoProposalAt.Add(time.Hour), Actor: "api", Action: "rule.updated", SubjectKind: "rule", SubjectID: "lado-rule-y", Payload: json.RawMessage(`{}`)}
	if _, err := f.s.AppendLadoAuditEvent(ctx, other); err != nil {
		t.Fatalf("append other: %v", err)
	}
	got, ok, err := f.s.LatestLadoAuditEvent(ctx, "rule", "lado-rule-x")
	if err != nil || !ok {
		t.Fatalf("latest: ok=%v err=%v", ok, err)
	}
	if !strings.Contains(string(got.Payload), `"proposal":"p-1"`) {
		t.Fatalf("latest payload = %s, want the second event's", got.Payload)
	}
}

// TestLadoRuleProposalMaterialsLeaveOutAOReviewer: AO's reviewer posts as the
// PR's author (is_bot 0), so its comments are told by their review run. A
// thread it started goes whole, the person's reply under it too, and so does
// its comment without a thread; a person's thread stays, as does a comment
// whose review id no AO review run has.
func TestLadoRuleProposalMaterialsLeaveOutAOReviewer(t *testing.T) {
	f := newLadoRuleFixture(t)
	ctx := context.Background()
	f.task(t, "task-a", "rp")
	f.execution(t, "exec-a", "task-a")
	f.verification(t, "exec-a", "1", ladoRulePRA, "pass", `{}`, ladoProposalAt)
	f.pr(t, ladoRulePRA)
	f.exec(t, `INSERT INTO review_run (id, review_id, session_id, harness, pr_url, created_at, github_review_id)
		VALUES ('run-1', 'review-1', ?, 'claude-code', ?, ?, 'PRR_ao')`, f.session, ladoRulePRA, ladoProposalAt)
	aoComment := func(id, thread, review string, at time.Time) {
		f.exec(t, `INSERT INTO pr_comment (pr_url, comment_id, author, file, line, body, created_at, thread_id, review_id, url, is_bot)
			VALUES (?, ?, 'author', 'a.go', 4, 'x', ?, ?, ?, ?, 0)`, ladoRulePRA, id, at, thread, review, ladoRulePRA+"#"+id)
	}
	t0 := ladoProposalAt.Add(-5 * time.Hour)
	aoComment("PRRC_ao1", "PRRT_ao", "PRR_ao", t0)
	aoComment("PRRC_human_reply", "PRRT_ao", "PRR_human", t0.Add(time.Minute))
	aoComment("IC_ao", "", "PRR_ao", t0)
	aoComment("PRRC_human2", "PRRT_h", "PRR_human", t0)
	aoComment("PRRC_ao_reply", "PRRT_h", "PRR_ao", t0.Add(time.Minute))

	m, err := f.s.LadoRuleProposalMaterials(ctx, "rp", time.Time{})
	if err != nil {
		t.Fatalf("materials: %v", err)
	}
	var ids []string
	for _, c := range m.Comments {
		ids = append(ids, c.CommentID)
	}
	if want := []string{"PRRC_human2"}; !slices.Equal(ids, want) {
		t.Fatalf("comments = %v, want only the person's thread %v", ids, want)
	}
}

// TestListLadoRuleProposalsAllPastTheLimit: the API's list stops at
// LadoRuleProposalListMax, newest first; All reads the older ones too, which
// the service's checks need.
func TestListLadoRuleProposalsAllPastTheLimit(t *testing.T) {
	f := newLadoRuleFixture(t)
	ctx := context.Background()
	n := domain.LadoRuleProposalListMax + 1
	for i := range n {
		p := ladoRuleAddProposal("rp", fmt.Sprintf("key-%03d", i))
		p.CreatedAt = ladoProposalAt.Add(time.Duration(i) * time.Minute)
		if _, err := f.s.InsertLadoRuleProposal(ctx, p, domain.LadoAuditEvent{}); err != nil {
			t.Fatalf("insert %d: %v", i, err)
		}
	}
	limited, err := f.s.ListLadoRuleProposals(ctx, domain.LadoRuleProposalFilter{ProjectID: "rp"})
	if err != nil || len(limited) != domain.LadoRuleProposalListMax || limited[0].Key != fmt.Sprintf("key-%03d", n-1) {
		t.Fatalf("limited list: %d proposals, %v", len(limited), err)
	}
	all, err := f.s.ListLadoRuleProposals(ctx, domain.LadoRuleProposalFilter{ProjectID: "rp", All: true})
	if err != nil || len(all) != n || all[n-1].Key != "key-000" {
		t.Fatalf("all: %d proposals, %v; want %d with the oldest last", len(all), err, n)
	}
}

func ladoRuleIssueProposal(project, key string) domain.LadoRuleProposal {
	p := ladoRuleAddProposal(project, key)
	p.Kind = domain.LadoRuleProposalIssue
	p.Instruction = ""
	p.Role = domain.LadoRuleRoleWorker
	p.Means = domain.LadoRuleMeansToolGate
	p.Case = domain.LadoRuleFailureCase{Asked: "answer in Korean", Did: "answered in English", Right: "answer in Korean"}
	p.Change = "check the language of the answer"
	p.Check = domain.LadoRuleCheck{Input: "the answer", Decides: "its language", Blocks: "English", Allows: "Korean"}
	p.RuledOut = []domain.LadoRuleRuledOut{{Means: domain.LadoRuleMeansInstruction, Why: "the instruction is there and failed"}}
	return p
}

// An approved issue proposal holds its key until closed_at; the filing moves
// are conditional, and a reopened one goes back to pending without a
// decision. A replacement closes the old proposal as superseded and may take
// its key in the same transaction.
func TestLadoRuleProposalIssueFilingAndReplace(t *testing.T) {
	f := newLadoRuleFixture(t)
	ctx := context.Background()
	f.task(t, "task-issue", "rp")

	issue, err := f.s.InsertLadoRuleProposal(ctx, ladoRuleIssueProposal("rp", "answer-language"), domain.LadoAuditEvent{})
	if err != nil {
		t.Fatalf("insert issue: %v", err)
	}
	if issue.Enforcement != "" || issue.Means != domain.LadoRuleMeansToolGate || issue.Case.Did != "answered in English" ||
		issue.Check.Blocks != "English" || len(issue.RuledOut) != 1 || issue.Role != domain.LadoRuleRoleWorker {
		t.Fatalf("stored issue = %+v", issue)
	}
	approve := domain.LadoRuleProposalFilingDecision{ID: issue.ID, From: domain.LadoRuleProposalPending,
		To: domain.LadoRuleProposalApproved, Filing: domain.LadoRuleFilingFiling, Actor: "human", At: ladoProposalAt}
	if ok, err := f.s.DecideLadoRuleProposalFiling(ctx, approve); err != nil || !ok {
		t.Fatalf("approve = %v, %v", ok, err)
	}
	if ok, err := f.s.DecideLadoRuleProposalFiling(ctx, approve); err != nil || ok {
		t.Fatalf("approve again = %v, %v; want no move", ok, err)
	}
	if _, err := f.s.InsertLadoRuleProposal(ctx, ladoRuleIssueProposal("rp", "answer-language"), domain.LadoAuditEvent{}); !errors.Is(err, domain.ErrLadoRuleProposalDuplicateKey) {
		t.Fatalf("the key of an open approved issue: err = %v", err)
	}
	if n, err := f.s.InterruptLadoRuleProposalFilings(ctx); err != nil || n != 1 {
		t.Fatalf("interrupt = %d, %v", n, err)
	}
	if ok, err := f.s.SetLadoRuleProposalFiling(ctx, issue.ID, domain.LadoRuleFilingFiling, domain.LadoRuleFilingFiled, "task-issue", "#9"); err != nil || ok {
		t.Fatalf("filed from filing after the interruption = %v, %v; want no move", ok, err)
	}
	if ok, err := f.s.SetLadoRuleProposalFiling(ctx, issue.ID, domain.LadoRuleFilingInterrupted, domain.LadoRuleFilingFiled, "task-issue", "#9"); err != nil || !ok {
		t.Fatalf("filed = %v, %v", ok, err)
	}
	if err := f.s.SetLadoRuleProposalPlan(ctx, issue.ID, ladoProposalAt.Add(time.Minute), 1, "busy"); err != nil {
		t.Fatalf("set plan: %v", err)
	}
	if err := f.s.SetLadoRuleProposalPlan(ctx, "missing", ladoProposalAt, 1, ""); !errors.Is(err, domain.ErrLadoRuleProposalNotFound) {
		t.Fatalf("set plan of a missing proposal: err = %v", err)
	}
	got, err := f.s.LadoRuleProposal(ctx, issue.ID)
	if err != nil || got.State != domain.LadoRuleProposalApproved || got.FilingState != domain.LadoRuleFilingFiled ||
		got.TaskID != "task-issue" || got.IssueRef != "#9" || got.PlanAttempts != 1 || got.PlanError != "busy" ||
		got.PlanRequestedAt == nil || !got.PlanRequestedAt.Equal(ladoProposalAt.Add(time.Minute)) || got.ClosedAt != nil {
		t.Fatalf("filed issue = %+v, %v", got, err)
	}
	closeAt := ladoProposalAt.Add(time.Hour)
	if ok, err := f.s.CloseLadoRuleProposalIssue(ctx, issue.ID, closeAt); err != nil || !ok {
		t.Fatalf("close = %v, %v", ok, err)
	}
	if ok, err := f.s.CloseLadoRuleProposalIssue(ctx, issue.ID, closeAt.Add(time.Hour)); err != nil || ok {
		t.Fatalf("close again = %v, %v; want no move", ok, err)
	}
	if got, _ := f.s.LadoRuleProposal(ctx, issue.ID); got.ClosedAt == nil || !got.ClosedAt.Equal(closeAt) {
		t.Fatalf("closed_at = %v, want %v", got.ClosedAt, closeAt)
	}
	again, err := f.s.InsertLadoRuleProposal(ctx, ladoRuleIssueProposal("rp", "answer-language"), domain.LadoAuditEvent{})
	if err != nil {
		t.Fatalf("the key after closing: %v", err)
	}
	reopen := domain.LadoRuleProposalFilingDecision{ID: again.ID, From: domain.LadoRuleProposalPending,
		To: domain.LadoRuleProposalApproved, Filing: domain.LadoRuleFilingFiling, Actor: "human", At: ladoProposalAt}
	if ok, err := f.s.DecideLadoRuleProposalFiling(ctx, reopen); err != nil || !ok {
		t.Fatalf("approve the second = %v, %v", ok, err)
	}
	reopen.From, reopen.FromFiling, reopen.To, reopen.Filing = domain.LadoRuleProposalApproved, domain.LadoRuleFilingFiling, domain.LadoRuleProposalPending, ""
	if ok, err := f.s.DecideLadoRuleProposalFiling(ctx, reopen); err != nil || !ok {
		t.Fatalf("reopen = %v, %v", ok, err)
	}
	if got, _ := f.s.LadoRuleProposal(ctx, again.ID); got.State != domain.LadoRuleProposalPending || got.DecidedAt != nil || got.FilingState != "" {
		t.Fatalf("reopened = %+v", got)
	}
	for action, want := range map[string]int{
		domain.LadoAuditRuleProposalApproved: 2, domain.LadoAuditRuleProposalReopened: 1, domain.LadoAuditRuleProposalClosed: 1,
	} {
		if got := f.count(t, `SELECT COUNT(*) FROM lado_audit_events WHERE action = ?`, action); got != want {
			t.Errorf("%s audit events = %d, want %d", action, got, want)
		}
	}

	old, err := f.s.InsertLadoRuleProposal(ctx, ladoRuleAddProposal("rp", "wrap-errors"), domain.LadoAuditEvent{})
	if err != nil {
		t.Fatalf("insert add: %v", err)
	}
	if err := f.s.CountLadoRuleRejudgeAttempt(ctx, []domain.LadoRuleProposalID{old.ID, issue.ID}); err != nil {
		t.Fatalf("count rejudge: %v", err)
	}
	if got, _ := f.s.LadoRuleProposal(ctx, old.ID); got.RejudgeAttempts != 1 {
		t.Fatalf("rejudge attempts = %d, want 1", got.RejudgeAttempts)
	}
	if got, _ := f.s.LadoRuleProposal(ctx, issue.ID); got.RejudgeAttempts != 0 {
		t.Fatalf("an approved proposal counted a rejudge attempt: %d", got.RejudgeAttempts)
	}
	next := ladoRuleIssueProposal("rp", "wrap-errors")
	at := domain.LadoAuditEvent{At: ladoProposalAt.Add(2 * time.Hour)}
	if _, err := f.s.ReplaceLadoRuleProposal(ctx, old.ID, "unknown", &next, at); !errors.Is(err, domain.ErrLadoRuleProposalInvalid) {
		t.Fatalf("an unknown reason: err = %v", err)
	}
	replaced, err := f.s.ReplaceLadoRuleProposal(ctx, old.ID, domain.LadoRuleSupersededReplaced, &next, at)
	if err != nil || replaced.Key != "wrap-errors" || replaced.Kind != domain.LadoRuleProposalIssue || replaced.ID == old.ID {
		t.Fatalf("replace = %+v, %v", replaced, err)
	}
	if got, _ := f.s.LadoRuleProposal(ctx, old.ID); got.State != domain.LadoRuleProposalSuperseded || got.DecisionReason != domain.LadoRuleSupersededReplaced || got.DecidedAt == nil {
		t.Fatalf("the old proposal = %+v", got)
	}
	if got := f.count(t, `SELECT COUNT(*) FROM lado_audit_events WHERE action = ? AND subject_id = ?
		AND json_extract(payload_json, '$.supersededBy') = ?`, domain.LadoAuditRuleProposalSuperseded, old.ID, replaced.ID); got != 1 {
		t.Errorf("superseded audit events = %d, want 1", got)
	}
	if _, err := f.s.ReplaceLadoRuleProposal(ctx, old.ID, domain.LadoRuleSupersededRefuted, nil, at); !errors.Is(err, domain.ErrLadoRuleProposalDecided) {
		t.Fatalf("replace a superseded proposal: err = %v", err)
	}
	dup := ladoRuleIssueProposal("rp", "wrap-errors")
	pending, err := f.s.InsertLadoRuleProposal(ctx, ladoRuleAddProposal("rp", "other-key"), domain.LadoAuditEvent{})
	if err != nil {
		t.Fatalf("insert another add: %v", err)
	}
	if _, err := f.s.ReplaceLadoRuleProposal(ctx, pending.ID, domain.LadoRuleSupersededReplaced, &dup, at); !errors.Is(err, domain.ErrLadoRuleProposalDuplicateKey) {
		t.Fatalf("a replacement with another proposal's key: err = %v", err)
	}
	if got, _ := f.s.LadoRuleProposal(ctx, pending.ID); got.State != domain.LadoRuleProposalPending {
		t.Fatalf("a refused replacement closed the old proposal: %+v", got)
	}
	closed, err := f.s.ReplaceLadoRuleProposal(ctx, pending.ID, domain.LadoRuleSupersededRejudgeUnanswered, nil, at)
	if err != nil || closed.ID != pending.ID || closed.State != domain.LadoRuleProposalSuperseded {
		t.Fatalf("close only = %+v, %v", closed, err)
	}
}

// The developer's messages are the user messages a human wrote in the
// project's chats, worker and orchestrator, since a time given in any zone,
// with the task of a LADO execution's chat.
func TestListLadoRuleConversationMessages(t *testing.T) {
	f := newLadoRuleFixture(t)
	ctx := context.Background()
	f.task(t, "task-a", "rp")
	f.execution(t, string(f.session), "task-a")
	worker, err := f.s.CreateConversation(ctx, "conversation-worker", domain.ConversationScopeSession, "rp", f.session, ladoProposalAt)
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	f.exec(t, `INSERT INTO conversations (id, scope, project_id, created_at, updated_at) VALUES ('conversation-orch', 'project', 'rp', ?, ?)`,
		ladoProposalAt, ladoProposalAt)
	f.exec(t, `INSERT INTO conversations (id, scope, project_id, created_at, updated_at) VALUES ('conversation-other', 'project', 'other', ?, ?)`,
		ladoProposalAt, ladoProposalAt)
	seq := 0
	message := func(id, conversation, role, origin, text, sender string, continuation int, at time.Time) {
		t.Helper()
		seq++
		f.exec(t, `INSERT INTO conversation_messages (id, conversation_id, sequence, revision, role, origin, text, created_at, updated_at,
			sender_session_id, continuation) VALUES (?, ?, ?, 1, ?, ?, ?, ?, ?, ?, ?)`,
			id, conversation, seq, role, origin, text, at, at, sender, continuation)
	}
	seoul := time.FixedZone("KST", 9*60*60)
	since := ladoProposalAt
	message("m-worker", worker.ID, "user", "human", "no, answer in Korean", "", 0, since.Add(time.Minute))
	message("m-orch", "conversation-orch", "user", "human", "that is wrong", "", 0, since.Add(2*time.Minute))
	message("m-old", worker.ID, "user", "human", "before", "", 0, since.Add(-time.Minute))
	message("m-assistant", worker.ID, "assistant", "provider", "reply", "", 0, since.Add(3*time.Minute))
	message("m-daemon", worker.ID, "user", "daemon", "nudge", "", 0, since.Add(3*time.Minute))
	message("m-sender", worker.ID, "user", "human", "relayed", "other-session", 0, since.Add(3*time.Minute))
	message("m-continuation", worker.ID, "user", "human", "go on", "", 1, since.Add(3*time.Minute))
	message("m-ask", worker.ID, "user", "human", domain.LadoAskAnswerHeads()[0]+"\n\nyes", "", 0, since.Add(3*time.Minute))
	message("m-other", "conversation-other", "user", "human", "elsewhere", "", 0, since.Add(3*time.Minute))
	got, err := f.s.ListLadoRuleConversationMessages(ctx, "rp", since.In(seoul))
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 2 || got[0].ID != "m-orch" || got[0].SessionID != "" || got[0].TaskID != "" ||
		got[1].ID != "m-worker" || got[1].SessionID != f.session || got[1].TaskID != "task-a" ||
		got[1].Text != "no, answer in Korean" || !got[1].CreatedAt.Equal(since.Add(time.Minute)) {
		t.Fatalf("messages = %+v", got)
	}
	rows, err := f.raw.Query(`EXPLAIN QUERY PLAN SELECT m.id, e.task_id FROM conversations AS c
		JOIN conversation_messages AS m ON m.conversation_id = c.id
		LEFT JOIN lado_executions AS e ON e.session_id = c.session_id
		WHERE c.project_id = 'rp' AND m.role = 'user' AND m.created_at >= ? ORDER BY m.created_at DESC, m.sequence DESC`, since)
	if err != nil {
		t.Fatalf("query plan: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatalf("query plan: %v", err)
		}
		if strings.HasPrefix(detail, "SCAN m") || strings.HasPrefix(detail, "SCAN e") {
			t.Errorf("the query reads every row: %s", detail)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("query plan: %v", err)
	}
}
