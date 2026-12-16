package ladometrics

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

var _ Store = (*sqlite.Store)(nil)

// sqliteFixture is a real database filled the way LADO and AO fill it, with
// no lado_verify_item_fails rows: rows of LADO's own tables go in through a
// second connection without foreign keys, rows AO's code writes (sessions,
// PRs and comments, reviews, verifications, audit events) through the store.
type sqliteFixture struct {
	t     *testing.T
	ctx   context.Context
	store *sqlite.Store
	raw   *sql.DB
}

var sqliteBase = time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)

// on is sqliteBase plus days and minutes.
func on(days, minutes int) time.Time {
	return sqliteBase.Add(time.Duration(days)*24*time.Hour + time.Duration(minutes)*time.Minute)
}

func head(c byte) string { return strings.Repeat(string(c), 40) }

func openSQLiteFixture(t *testing.T) *sqliteFixture {
	t.Helper()
	dir := t.TempDir()
	store := sqlitetest.MustOpenAt(t, dir)
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	f := &sqliteFixture{t: t, ctx: context.Background(), store: store, raw: raw}
	if err := store.UpsertProject(f.ctx, domain.ProjectRecord{ID: "proj", Path: filepath.Join(dir, "proj"), RegisteredAt: sqliteBase}); err != nil {
		t.Fatal(err)
	}
	return f
}

// nullable is nil for a zero time.
func nullable(at time.Time) any {
	if at.IsZero() {
		return nil
	}
	return at
}

func (f *sqliteFixture) exec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.raw.Exec(query, args...); err != nil {
		f.t.Fatalf("%s: %v", strings.Fields(query)[0:3], err)
	}
}

// session creates a worker session made at created whose first signal came
// a minute later; ended sessions are terminated.
func (f *sqliteFixture) session(created time.Time, ended bool) domain.SessionID {
	f.t.Helper()
	rec, err := f.store.CreateSession(f.ctx, domain.SessionRecord{
		ProjectID: "proj", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode,
		Activity:  domain.Activity{State: domain.ActivityActive, LastActivityAt: created},
		CreatedAt: created, UpdatedAt: created,
	})
	if err != nil {
		f.t.Fatalf("CreateSession: %v", err)
	}
	f.exec(`UPDATE sessions SET first_signal_at = ?, is_terminated = ? WHERE id = ?`, created.Add(time.Minute), ended, string(rec.ID))
	return rec.ID
}

// task queues task id with one entry; partsStarted marks a parts run.
func (f *sqliteFixture) task(id, entry string, partsStarted time.Time) {
	f.exec(`INSERT INTO lado_tasks (id, project_id, issue_repo, issue_ref, created_at, updated_at) VALUES (?, 'proj', 'acme/app', ?, ?, ?)`,
		id, "github:acme/app#"+strings.TrimPrefix(id, "task-"), sqliteBase, sqliteBase)
	f.entry(id, entry, partsStarted, "")
}

func (f *sqliteFixture) entry(task, entry string, partsStarted time.Time, waiting string) {
	f.exec(`INSERT INTO lado_plan_approvals (id, revision_id, task_id, sha256, proof_nonce, approved_at) VALUES (?, ?, ?, ?, ?, ?)`,
		"approval-"+entry, "rev-"+task, task, head('0')+strings.Repeat("0", 24), "nonce-"+entry, sqliteBase)
	f.exec(`INSERT INTO lado_queue_entries (id, task_id, project_id, plan_approval_id, policy_snapshot_id, enqueued_at, parts_started_at, waiting_reason)
		VALUES (?, ?, 'proj', ?, 'policy', ?, ?, ?)`, entry, task, "approval-"+entry, sqliteBase, nullable(partsStarted), waiting)
	if !partsStarted.IsZero() {
		f.exec(`INSERT INTO lado_part_runs (queue_entry_id, task_id, project_id, plan_revision_id, repo_dir, branch, base_sha, head_sha, started_at)
			VALUES (?, ?, 'proj', ?, '/repo', 'lado/x', ?, ?, ?)`, entry, task, "rev-"+task, head('0'), head('0'), partsStarted)
	}
}

type sqliteExecution struct {
	session      domain.SessionID
	task, entry  string
	role, part   string
	started      time.Time
	settled      time.Time
	settledPR    string
	settledState string
}

func (f *sqliteFixture) execution(e sqliteExecution) {
	f.exec(`INSERT INTO lado_executions (session_id, task_id, queue_entry_id, plan_revision_id, plan_approval_id, policy_snapshot_id, attempt,
			started_at, base_branch, base_remote, settled_at, settled_pr_url, settled_pr_state, role, part_id)
		VALUES (?, ?, ?, ?, ?, 'policy', 1, ?, 'main', 'origin', ?, ?, ?, ?, ?)`,
		string(e.session), e.task, e.entry, "rev-"+e.task, "approval-"+e.entry, e.started, nullable(e.settled), e.settledPR, e.settledState, e.role, e.part)
}

func (f *sqliteFixture) part(entry, task, id string, position, phase int, state domain.LadoPartState, session domain.SessionID, updated time.Time, waiting string) {
	f.exec(`INSERT INTO lado_task_parts (queue_entry_id, part_id, task_id, position, phase, state, session_id, updated_at, waiting_reason)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, entry, id, task, position, phase, string(state), string(session), updated, waiting)
}

func (f *sqliteFixture) report(session domain.SessionID, state domain.ReportState, at time.Time) {
	var deadline any
	if state == domain.ReportDone {
		deadline = at.Add(time.Hour)
	}
	f.exec(`INSERT INTO reports (id, session_id, project_id, state, note, created_at, available_at, settlement_deadline) VALUES (?, ?, 'proj', ?, 'n', ?, ?, ?)`,
		string(session)+"-"+string(state)+at.Format("150405"), string(session), string(state), at, at, deadline)
}

func (f *sqliteFixture) audit(kind, subject, action string, at time.Time, payload map[string]any) {
	f.t.Helper()
	data, _ := json.Marshal(payload)
	if _, err := f.store.AppendLadoAuditEvent(f.ctx, domain.LadoAuditEvent{
		At: at, Actor: "lado", Action: action, SubjectKind: kind, SubjectID: subject, Payload: data,
	}); err != nil {
		f.t.Fatalf("AppendLadoAuditEvent %s: %v", action, err)
	}
}

// pr writes PR #number of session in acme/app as AO's SCM observer does.
func (f *sqliteFixture) pr(session domain.SessionID, number int, state domain.PRState, headSHA, mergeSHA string, at time.Time, comments ...domain.PullRequestComment) string {
	f.t.Helper()
	url := "https://github.com/acme/app/pull/" + string(rune('0'+number))
	pr := domain.PullRequest{
		URL: url, SessionID: session, Number: number, Merged: state == domain.PRStateMerged, Closed: state == domain.PRStateClosed,
		HeadSHA: headSHA, SourceBranch: "b" + string(rune('0'+number)), TargetBranch: "main", Title: "feat(x): change",
		MergeCommitSHA: mergeSHA, Provider: "github", Repo: "acme/app", UpdatedAt: at,
	}
	if state == domain.PRStateMerged {
		pr.MergedAtProvider = at
	}
	if err := f.store.WriteSCMObservation(f.ctx, pr, nil, nil, nil, comments, ports.ReviewWriteMerge); err != nil {
		f.t.Fatalf("write PR %d: %v", number, err)
	}
	return url
}

// verification upserts the record of session's head on prURL at at: every
// item passes (evidence is info) but the given failing ones.
func (f *sqliteFixture) verification(session domain.SessionID, prURL, headSHA string, at time.Time, fails map[domain.LadoVerifyKind]string) {
	f.t.Helper()
	v := domain.LadoVerification{ExecutionSessionID: session, HeadSHA: headSHA, PRURL: prURL, ComputedAt: at}
	for _, kind := range domain.LadoVerifyKinds() {
		outcome, code := domain.LadoVerifyPass, ""
		if kind == domain.LadoVerifyEvidence {
			outcome = domain.LadoVerifyInfo
		}
		if failCode, ok := fails[kind]; ok {
			outcome, code = domain.LadoVerifyFail, failCode
		}
		item, err := domain.NewLadoVerifyItem(kind, outcome, code, nil)
		if err != nil {
			f.t.Fatalf("NewLadoVerifyItem %s: %v", kind, err)
		}
		v.Items = append(v.Items, item)
	}
	if _, err := f.store.UpsertLadoVerification(f.ctx, v); err != nil {
		f.t.Fatalf("UpsertLadoVerification %s: %v", headSHA, err)
	}
}

func (f *sqliteFixture) reviewRun(session domain.SessionID, prURL, id, target string, status domain.ReviewRunStatus, verdict domain.ReviewVerdict, githubID string, at time.Time) {
	f.t.Helper()
	review := "review-" + string(session)
	if err := f.store.UpsertReview(f.ctx, domain.Review{
		ID: review, SessionID: session, ProjectID: "proj", Harness: "claude-code", PRURL: prURL, CreatedAt: sqliteBase, UpdatedAt: sqliteBase,
	}); err != nil {
		f.t.Fatalf("UpsertReview: %v", err)
	}
	if err := f.store.InsertReviewRun(f.ctx, domain.ReviewRun{
		ID: id, ReviewID: review, SessionID: session, Harness: "claude-code", PRURL: prURL, TargetSHA: target,
		Status: status, Verdict: verdict, GithubReviewID: githubID, CreatedAt: at,
	}); err != nil {
		f.t.Fatalf("InsertReviewRun %s: %v", id, err)
	}
}

// ProjectMetrics computes all five groups from the records LADO and AO keep,
// before any fail row exists: sameHeadSince is null, a worker's reply on the
// PR is not a review comment, and a replaced tracked PR is neither merged,
// rejected nor abandoned.
func TestProjectMetricsOnSQLite(t *testing.T) {
	f := openSQLiteFixture(t)
	now := on(10, 0)

	// Task a: one execution; the review asked for changes on h1 (commands and
	// a base overlap failing), h2 fixed both, the review approved, the
	// developer relayed once, and the PR merged clean.
	f.task("task-a", "entry-a", time.Time{})
	sa := f.session(on(0, 0), true)
	urlA := f.pr(sa, 1, domain.PRStateMerged, head('2'), head('m'), on(0, 300),
		domain.PullRequestComment{ID: "c1", ThreadID: "t1", ReviewID: "777", Author: "ao-reviewer", File: "a.go", Line: 1, Body: "**[P1]** a bug", IsBot: true, CreatedAt: on(0, 120)},
		domain.PullRequestComment{ID: "c2", ThreadID: "t1", Author: "worker", File: "a.go", Line: 1, Body: "[P0] fixed it", CreatedAt: on(0, 150)},
		domain.PullRequestComment{ID: "c3", ThreadID: "t2", ReviewID: "777", Author: "ao-reviewer", File: "b.go", Line: 2, Body: "[P0] a crash", IsBot: true, CreatedAt: on(0, 120)},
	)
	f.execution(sqliteExecution{session: sa, task: "task-a", entry: "entry-a", started: on(0, 0), settled: on(0, 300), settledPR: urlA, settledState: "merged"})
	f.verification(sa, urlA, head('1'), on(0, 60), map[domain.LadoVerifyKind]string{
		domain.LadoVerifyCommands: "command_failed", domain.LadoVerifyBaseBranch: domain.LadoCodeBaseOverlap,
	})
	f.verification(sa, urlA, head('2'), on(0, 180), nil)
	f.exec(`INSERT INTO lado_check_runs (id, execution_session_id, head_sha, name, command, status, started_at) VALUES ('run-h2', ?, ?, 'test', 'make test', 'passed', ?)`,
		string(sa), head('2'), on(0, 150))
	f.reviewRun(sa, urlA, "run-1", head('1'), domain.ReviewRunCompleted, domain.VerdictChangesRequested, "777", on(0, 120))
	f.reviewRun(sa, urlA, "run-2", head('2'), domain.ReviewRunCompleted, domain.VerdictApproved, "778", on(0, 240))
	f.reviewRun(sa, urlA, "run-3", head('2'), domain.ReviewRunCancelled, "", "", on(0, 245))
	f.exec(`INSERT INTO lado_relays (id, task_id, project_id, orchestrator_session_id, worker_session_id, instruction, evidence, evidence_message_id, evidence_at, state, created_at, delivered_at)
		VALUES ('relay-a', 'task-a', 'proj', 'orch', ?, 'fix it', 'said so', 'm1', ?, 'delivered', ?, ?)`, string(sa), on(0, 80), on(0, 85), on(0, 90))
	f.audit("execution", string(sa), domain.LadoAuditIntegrationRevoked, on(0, 255), map[string]any{"pr": urlA, "reason": domain.LadoCodeBaseOverlap})
	f.audit("execution", string(sa), "integration.approved", on(0, 270), map[string]any{"pr": urlA})
	// The approval row a renewal rewrote; the metrics read the events.
	f.exec(`INSERT INTO lado_integration_approvals (id, execution_session_id, pr_url, head_sha, verification_sha256, proof_nonce, actor, approved_at, status_state)
		VALUES ('approval-a', ?, ?, ?, ?, 'nonce-approval-a', 'human', ?, 'posted')`, string(sa), urlA, head('2'), head('0')+strings.Repeat("0", 24), on(0, 290))

	// Task b: tracked PR #2 closed and was replaced by #3, which merged and
	// got a fix. #2's failing paths are not a block of the execution.
	f.task("task-b", "entry-b", time.Time{})
	sb := f.session(on(1, 0), false)
	f.execution(sqliteExecution{session: sb, task: "task-b", entry: "entry-b", started: on(1, 0)})
	urlB2 := f.pr(sb, 2, domain.PRStateClosed, head('3'), "", on(1, 60))
	urlB3 := f.pr(sb, 3, domain.PRStateMerged, head('4'), head('n'), on(1, 120))
	for _, row := range []struct {
		url      string
		position int
		replaced time.Time
	}{{urlB2, 0, on(1, 61)}, {urlB3, 0, time.Time{}}} {
		f.exec(`INSERT INTO lado_execution_prs (execution_session_id, pr_url, repo_key, position, tracked_at, replaced_at) VALUES (?, ?, 'app', ?, ?, ?)`,
			string(sb), row.url, row.position, on(1, 0), nullable(row.replaced))
	}
	f.verification(sb, urlB2, head('3'), on(1, 30), map[domain.LadoVerifyKind]string{domain.LadoVerifyPaths: "outside_plan"})
	f.verification(sb, urlB3, head('4'), on(1, 100), nil)

	// Task c: a parts run of three parts in two phases (work 90 minutes,
	// wall 60, approved 120 minutes after the parts started), then its
	// integration execution with its timings and PR.
	f.task("task-c", "entry-c", on(2, 0))
	sca, scb, scc := f.session(on(2, 0), true), f.session(on(2, 0), true), f.session(on(2, 30), true)
	for _, w := range []sqliteExecution{
		{session: sca, part: "a", started: on(2, 0)}, {session: scb, part: "b", started: on(2, 0)}, {session: scc, part: "c", started: on(2, 30)},
	} {
		w.task, w.entry, w.role = "task-c", "entry-c", domain.LadoRolePart
		f.execution(w)
	}
	f.part("entry-c", "task-c", "a", 0, 1, domain.LadoPartMerged, sca, on(2, 99), "")
	f.part("entry-c", "task-c", "b", 1, 1, domain.LadoPartMerged, scb, on(2, 40), "")
	f.part("entry-c", "task-c", "c", 2, 2, domain.LadoPartMerged, scc, on(2, 99), "")
	f.report(sca, domain.ReportCheckpoint, on(2, 10))
	f.report(sca, domain.ReportDone, on(2, 30))
	f.report(sca, domain.ReportDone, on(2, 45))
	f.report(scb, domain.ReportDone, on(2, 30))
	f.report(scc, domain.ReportDone, on(2, 60))
	f.audit("queue_entry", "entry-c", "parts.started", on(2, 0), map[string]any{"task": "task-c"})
	for _, ev := range []struct {
		action, part string
		minute       int
	}{{"part.dispatched", "a", 0}, {"part.dispatched", "b", 0}, {"part.merged", "a", 35}, {"part.dispatched", "c", 30}, {"part.merged", "c", 60}} {
		f.audit("queue_entry", "entry-c", ev.action, on(2, ev.minute), map[string]any{"task": "task-c", "part": ev.part})
	}
	sci := f.session(on(2, 61), false)
	f.execution(sqliteExecution{session: sci, task: "task-c", entry: "entry-c", role: domain.LadoRoleIntegration, started: on(2, 61)})
	urlC := f.pr(sci, 4, domain.PRStateOpen, head('5'), "", on(2, 70))
	f.exec(`INSERT INTO lado_execution_timings (session_id, pr_url, pr_seen_at, verified_at) VALUES (?, ?, ?, ?)`, string(sci), urlC, on(2, 70), on(2, 100))
	f.exec(`INSERT INTO lado_session_metrics (session_id, task_id, role, last_activity_at, updated_at) VALUES (?, 'task-c', 'integration', ?, ?)`,
		string(sci), on(2, 130), on(2, 130))
	f.audit("execution", string(sci), "integration.approved", on(2, 120), map[string]any{"prs": []map[string]string{{"pr": urlC}}})
	// A resolve worker of the integration PR: no worker of the parallel
	// efficiency.
	sr := f.session(on(2, 125), true)
	f.execution(sqliteExecution{session: sr, task: "task-c", entry: "entry-c", role: domain.LadoRoleMerge, started: on(2, 125), settled: on(9, 0)})

	// Task d: a parts run whose part waits for a sibling's files; task w
	// waits for another task's files.
	f.task("task-d", "entry-d", on(3, 0))
	f.part("entry-d", "task-d", "x", 0, 1, domain.LadoPartWaiting, "", on(3, 0), domain.LadoWaitingPartOverlap)
	f.task("task-w", "entry-w", time.Time{})
	f.exec(`UPDATE lado_queue_entries SET waiting_reason = ? WHERE id = 'entry-w'`, domain.LadoWaitingPathsOverlap)

	commits := &fakeCommits{byMerge: map[string]domain.LadoMergedCommits{
		head('m'): {BaseRef: "origin/main", TipSHA: head('t'), TipAt: now},
		head('n'): {BaseRef: "origin/main", TipSHA: head('t'), TipAt: now, Commits: []domain.LadoDatedCommit{
			{SHA: head('f'), Time: on(1, 180), Message: "fix(x): the change (#3)"},
		}},
	}}
	svc := New(Deps{Store: f.store, Commits: commits, Log: quietLog(), Now: func() time.Time { return now }})
	got, err := svc.ProjectMetrics(f.ctx, "proj", 30)
	if err != nil {
		t.Fatalf("ProjectMetrics: %v", err)
	}

	if got.Truncated || got.SameHeadSince != nil {
		t.Fatalf("truncated %v, sameHeadSince %v; want false and null", got.Truncated, got.SameHeadSince)
	}
	merged := got.Merged
	if merged.Total != 2 || merged.Clean != 1 || merged.FollowedByFix != 1 || merged.Reverted != 0 || merged.Unknown != 0 ||
		len(merged.Bases) != 1 || merged.Bases[0].Ref != "origin/main" || len(merged.Items) != 1 || merged.Items[0].PRURL != urlB3 {
		t.Fatalf("merged = %+v, want #1 clean and #3 fixed (the replaced #2 left out)", merged)
	}
	if want := (BeforeIntegration{Executions: 3, Approved: 2, Merged: 2, Relayed: 1}); got.BeforeIntegration != want {
		t.Fatalf("before integration = %+v, want %+v (the replaced #2 is not rejected)", got.BeforeIntegration, want)
	}
	if want := (ReviewSummary{ChangesRequested: 1, FollowedByPush: 1, ApprovedAfter: 1, Comments: CommentSummary{P0: 1, P1: 1}}); got.Review != want {
		t.Fatalf("review = %+v, want %+v (the worker's reply left out)", got.Review, want)
	}
	for _, sum := range got.Verify {
		want := VerifyKindSummary{Kind: sum.Kind}
		if sum.Kind == domain.LadoVerifyCommands || sum.Kind == domain.LadoVerifyBaseBranch {
			want.Blocked, want.Fixed = 1, 1
		}
		if sum != want {
			t.Fatalf("verify %s = %+v, want %+v (the replaced #2's paths fail left out)", sum.Kind, sum, want)
		}
	}

	p := got.Parallel
	if p.PartRuns != 2 || p.CompleteRuns != 1 || p.MedianWall != 60*time.Minute || p.MedianWork != 90*time.Minute ||
		p.MedianMultiplier != 1.5 || p.MedianPartsShare != 0.5 || p.MedianOverallMultiplier != 1.25 || p.ByPhases[1].Runs != 1 || p.ByPhases[1].MedianParts != 3 {
		t.Fatalf("parallel runs = %+v", p)
	}
	if want := (SerialSpans{
		IntegrationToPR: Span{1, 9 * time.Minute}, PRToVerified: Span{1, 30 * time.Minute}, VerifiedToApproval: Span{1, 20 * time.Minute},
	}); p.Serial != want {
		t.Fatalf("serial = %+v, want %+v", p.Serial, want)
	}
	if want := (PerPartCost{SpawnToFirstSignal: Span{3, time.Minute}, DoneToMerged: Span{3, 5 * time.Minute}}); p.PerPart != want {
		t.Fatalf("per part = %+v, want %+v", p.PerPart, want)
	}
	if want := (OverlapSummary{ApprovalsRevoked: 1, BaseOverlapBlocks: 1, WaitingTasksNow: 1, WaitingPartsNow: 1}); p.Overlap != want {
		t.Fatalf("overlap = %+v, want %+v", p.Overlap, want)
	}
	// a [0, 5h], b [1d, now] (alive), the parts, the integration until its
	// last activity; the resolve worker left out.
	if p.Concurrency.Workers != 6 || p.Concurrency.PeakWorkers != 3 || p.Concurrency.UnknownEnd != 0 || p.Concurrency.AvgWorkers <= 1 {
		t.Fatalf("concurrency = %+v, want 6 workers, peak 3", p.Concurrency)
	}
}
