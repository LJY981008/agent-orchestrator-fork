package store_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

// mustWriteLadoMergedPR writes PR #number of session in acme/<repo> merged
// at at with merge commit sha, as AO's SCM observer does.
func mustWriteLadoMergedPR(t *testing.T, s *sqlite.Store, session domain.SessionID, repo string, number int, head, sha string, at time.Time) string {
	t.Helper()
	url := fmt.Sprintf("https://github.com/acme/%s/pull/%d", repo, number)
	if err := s.WriteSCMObservation(context.Background(), domain.PullRequest{
		URL: url, SessionID: session, Number: number, Merged: true, HeadSHA: head, SourceBranch: fmt.Sprintf("%s-%d", repo, number),
		TargetBranch: "main", Title: fmt.Sprintf("feat(x): change %d (#116)", number), MergeCommitSHA: sha,
		Provider: "github", Repo: "acme/" + repo, MergedAtProvider: at, UpdatedAt: at,
	}, nil, nil, nil, nil, ports.ReviewWritePreserve); err != nil {
		t.Fatalf("write merged PR %s#%d: %v", repo, number, err)
	}
	return url
}

func ladoMetricsURLs(prs []domain.LadoMetricsPR) []string {
	var urls []string
	for _, pr := range prs {
		urls = append(urls, string(pr.SessionID)+" "+pr.URL)
	}
	return urls
}

// The metrics read a project's top-level executions newest first within the
// window and the limit, with their task and plan revision; the queue entries
// of their tasks; and their PRs: the session's newest PR for an execution
// that tracks none, and only the tracked PRs that were not replaced.
func TestLadoMetricsExecutionsAndPRs(t *testing.T) {
	s, _ := openLadoMultiRepoStore(t)
	ctx := context.Background()
	at := ladoVerifyAt
	first := mustLadoExecution(t, s, "1", at, false)
	second := mustLadoExecution(t, s, "2", at.Add(time.Hour), false)

	executions, err := s.ListLadoMetricsExecutions(ctx, "mer", at.Add(-time.Minute), 10)
	if err != nil || len(executions) != 2 {
		t.Fatalf("executions = %+v (%v), want two", executions, err)
	}
	got := executions[1]
	if executions[0].SessionID != second.SessionID || got.SessionID != first.SessionID || got.TaskID != "lado-task-1" ||
		got.QueueEntryID != "lado-queue-1" || got.RevisionID != "lado-plan-1" || got.IssueRef != "github:acme/demo#1" ||
		got.Role != "" || !got.StartedAt.Equal(at) || !got.SettledAt.IsZero() || !got.TaskCancelledAt.IsZero() {
		t.Fatalf("executions = %+v, want the second then the first with its task and revision", executions)
	}
	for _, tc := range []struct {
		name    string
		project domain.ProjectID
		since   time.Time
		limit   int
		want    []domain.SessionID
	}{
		{"window", "mer", at.Add(30 * time.Minute), 10, []domain.SessionID{second.SessionID}},
		{"limit", "mer", at.Add(-time.Minute), 1, []domain.SessionID{second.SessionID}},
		{"other project", "other", at.Add(-time.Minute), 10, nil},
	} {
		rows, err := s.ListLadoMetricsExecutions(ctx, tc.project, tc.since, tc.limit)
		var ids []domain.SessionID
		for _, row := range rows {
			ids = append(ids, row.SessionID)
		}
		if err != nil || !slices.Equal(ids, tc.want) {
			t.Fatalf("%s: executions = %v (%v), want %v", tc.name, ids, err, tc.want)
		}
	}

	revisions, err := s.ListLadoTaskPlanRevisions(ctx, []domain.LadoTaskID{"lado-task-1", "lado-task-2"})
	if err != nil || len(revisions) != 2 || revisions[0].TaskID != "lado-task-1" || revisions[0].EntryID != "lado-queue-1" ||
		revisions[0].RevisionID != "lado-plan-1" || revisions[1].RevisionID != "lado-plan-2" || revisions[0].EnqueuedAt.IsZero() {
		t.Fatalf("revisions = %+v (%v)", revisions, err)
	}

	// The first execution tracks no PR: its session's newest PR counts.
	mustWriteLadoRepoPR(t, s, first.SessionID, "demo", 1, domain.PRStateClosed, ladoHead('1'), domain.MergeMergeable, at)
	newest := mustWriteLadoMergedPR(t, s, first.SessionID, "demo", 2, ladoHead('2'), ladoHead('9'), at.Add(time.Minute))
	// The second tracks back and front; front #4 closed and #5 replaced it.
	back := mustWriteLadoRepoPR(t, s, second.SessionID, "back", 3, domain.PRStateOpen, ladoHead('3'), domain.MergeMergeable, at)
	mustTrackLadoPR(t, s, second.SessionID, back, "back", 0, true)
	closed := mustWriteLadoRepoPR(t, s, second.SessionID, "front", 4, domain.PRStateOpen, ladoHead('4'), domain.MergeMergeable, at)
	mustTrackLadoPR(t, s, second.SessionID, closed, "front", 1, true)
	replacing := mustWriteLadoRepoPR(t, s, second.SessionID, "front", 5, domain.PRStateOpen, ladoHead('5'), domain.MergeMergeable, at.Add(time.Minute))
	mustWriteLadoRepoPR(t, s, second.SessionID, "front", 4, domain.PRStateClosed, ladoHead('4'), domain.MergeMergeable, at.Add(2*time.Minute))
	if ok, err := s.ReplaceLadoExecutionPR(ctx, second.SessionID, closed, replacing, at.Add(3*time.Minute), nil); err != nil || !ok {
		t.Fatalf("ReplaceLadoExecutionPR = (%v, %v)", ok, err)
	}

	prs, err := s.ListLadoMetricsPRs(ctx, []domain.SessionID{first.SessionID, second.SessionID})
	if err != nil {
		t.Fatalf("ListLadoMetricsPRs: %v", err)
	}
	want := []string{string(first.SessionID) + " " + newest, string(second.SessionID) + " " + back, string(second.SessionID) + " " + replacing}
	if wantOrder := ladoMetricsOrder(want); !slices.Equal(ladoMetricsURLs(prs), wantOrder) {
		t.Fatalf("PRs = %v, want %v (the replaced PR left out)", ladoMetricsURLs(prs), wantOrder)
	}
	for _, pr := range prs {
		switch pr.URL {
		case newest:
			if pr.Tracked || pr.State != domain.PRStateMerged || pr.MergeCommitSHA != ladoHead('9') || !pr.MergedAt.Equal(at.Add(time.Minute)) ||
				pr.Number != 2 || pr.Title != "feat(x): change 2 (#116)" || pr.TargetBranch != "main" || pr.Repo != "acme/demo" || pr.Provider != "github" {
				t.Fatalf("newest untracked PR = %+v", pr)
			}
		case back:
			if !pr.Tracked || pr.Position != 0 || pr.State != domain.PRStateOpen || !pr.MergedAt.IsZero() {
				t.Fatalf("tracked back PR = %+v", pr)
			}
		case replacing:
			if !pr.Tracked || pr.Position != 1 {
				t.Fatalf("replacing front PR = %+v", pr)
			}
		}
	}
	if prs, err := s.ListLadoMetricsPRs(ctx, nil); err != nil || prs != nil {
		t.Fatalf("PRs of no executions = (%v, %v)", prs, err)
	}
}

// ladoMetricsOrder sorts "<session> <url>" lines by session, as the PRs
// query does, keeping each session's lines in their given order.
func ladoMetricsOrder(lines []string) []string {
	out := slices.Clone(lines)
	slices.SortStableFunc(out, func(x, y string) int {
		return strings.Compare(strings.SplitN(x, " ", 2)[0], strings.SplitN(y, " ", 2)[0])
	})
	return out
}

// A head's first-seen time is its first command run, else its first
// recorded fail, else the record's computation time; the items decode.
func TestListLadoVerificationsForExecutionsFirstSeen(t *testing.T) {
	s := openLadoVerifyStore(t)
	ctx := context.Background()
	at := ladoVerifyAt
	exec := mustLadoExecution(t, s, "1", at, false)
	other := mustLadoExecution(t, s, "2", at, false)
	const prURL = "https://github.com/acme/demo/pull/1"
	h1, h2, h3 := ladoHead('1'), ladoHead('2'), ladoHead('3')
	failed := mustLadoVerifyItem(t, domain.LadoVerifyCommands, domain.LadoVerifyFail, "command_failed", nil)
	mustUpsertLadoVerification(t, s, ladoVerification(t, exec.SessionID, prURL, h1, at.Add(10*time.Minute), failed))
	mustUpsertLadoVerification(t, s, ladoVerification(t, exec.SessionID, prURL, h2, at.Add(20*time.Minute)))
	mustUpsertLadoVerification(t, s, ladoVerification(t, exec.SessionID, prURL, h3, at.Add(30*time.Minute)))
	mustUpsertLadoVerification(t, s, ladoVerification(t, other.SessionID, prURL, h1, at.Add(40*time.Minute)))
	for i, started := range []time.Time{at.Add(3 * time.Minute), at.Add(2 * time.Minute)} {
		if err := s.StartLadoCheckRun(ctx, domain.LadoCheckRun{
			ID: fmt.Sprintf("run-%d", i), ExecutionSessionID: exec.SessionID, HeadSHA: h1, Name: "test", Command: "make test", StartedAt: started,
		}); err != nil {
			t.Fatalf("StartLadoCheckRun: %v", err)
		}
	}
	// h1 also has a later fail: the command run comes first.
	for _, head := range []string{h1, h2} {
		if _, err := s.OpenLadoVerifyItemFail(ctx, domain.LadoVerifyItemFail{
			ExecutionSessionID: exec.SessionID, PRURL: prURL, HeadSHA: head, Kind: domain.LadoVerifyPaths, Code: "outside_plan", FailedAt: at.Add(15 * time.Minute),
		}); err != nil {
			t.Fatalf("OpenLadoVerifyItemFail: %v", err)
		}
	}

	records, err := s.ListLadoVerificationsForExecutions(ctx, []domain.SessionID{exec.SessionID})
	if err != nil || len(records) != 3 {
		t.Fatalf("records = %+v (%v), want three", records, err)
	}
	for i, want := range []struct {
		head      string
		computed  time.Time
		firstSeen time.Time
		outcome   domain.LadoVerifyOutcome
	}{
		{h1, at.Add(10 * time.Minute), at.Add(2 * time.Minute), domain.LadoVerifyFail},
		{h2, at.Add(20 * time.Minute), at.Add(15 * time.Minute), domain.LadoVerifyPass},
		{h3, at.Add(30 * time.Minute), at.Add(30 * time.Minute), domain.LadoVerifyPass},
	} {
		got := records[i]
		if got.SessionID != exec.SessionID || got.HeadSHA != want.head || got.PRURL != prURL || !got.ComputedAt.Equal(want.computed) ||
			!got.FirstSeenAt.Equal(want.firstSeen) || got.Outcome != want.outcome || len(got.Items) != len(domain.LadoVerifyKinds()) {
			t.Fatalf("record %d = %+v, want head %s computed %s first seen %s %s", i, got, want.head, want.computed, want.firstSeen, want.outcome)
		}
	}
	if records[0].Items[0].Kind == "" {
		t.Fatalf("items did not decode: %+v", records[0].Items)
	}
}

// Review runs, delivered relays and PR comments are read for the given
// sessions, tasks and PRs only. Integration approvals and revocations are
// read from the audit events: renewing a sibling_revoked approval rewrites
// the approval row's times, but the events keep one revocation per reason
// and the first approval time; the workers' first approval and the
// revocations by reason come from them too.
func TestLadoMetricsReviewsRelaysCommentsAndIntegrationEvents(t *testing.T) {
	s, _ := openLadoMultiRepoStore(t)
	ctx := context.Background()
	at := ladoVerifyAt
	exec := mustLadoExecution(t, s, "1", at, false)
	stranger := mustLadoSession(t, s, "mer", false)

	const reviewedPR = "https://github.com/acme/back/pull/1"
	for _, session := range []domain.SessionID{exec.SessionID, stranger.ID} {
		if err := s.UpsertReview(ctx, domain.Review{
			ID: "rev-" + string(session), SessionID: session, ProjectID: "mer", Harness: "claude-code", PRURL: reviewedPR, CreatedAt: at, UpdatedAt: at,
		}); err != nil {
			t.Fatalf("UpsertReview: %v", err)
		}
	}
	for _, run := range []domain.ReviewRun{
		{ID: "run-b", SessionID: exec.SessionID, TargetSHA: ladoHead('2'), Status: domain.ReviewRunCompleted, Verdict: domain.VerdictApproved, CreatedAt: at.Add(2 * time.Hour)},
		{ID: "run-a", SessionID: exec.SessionID, TargetSHA: ladoHead('1'), Status: domain.ReviewRunCompleted, Verdict: domain.VerdictChangesRequested, GithubReviewID: "4242", CreatedAt: at.Add(time.Hour)},
		{ID: "run-c", SessionID: exec.SessionID, TargetSHA: ladoHead('3'), Status: domain.ReviewRunCancelled, CreatedAt: at.Add(3 * time.Hour)},
		{ID: "run-x", SessionID: stranger.ID, TargetSHA: ladoHead('1'), Status: domain.ReviewRunCompleted, Verdict: domain.VerdictApproved, CreatedAt: at},
	} {
		run.ReviewID, run.Harness, run.PRURL = "rev-"+string(run.SessionID), "claude-code", reviewedPR
		if err := s.InsertReviewRun(ctx, run); err != nil {
			t.Fatalf("InsertReviewRun %s: %v", run.ID, err)
		}
	}
	runs, err := s.ListReviewRunsForSessions(ctx, []domain.SessionID{exec.SessionID})
	if err != nil || len(runs) != 3 || runs[0].ID != "run-a" || runs[0].Verdict != domain.VerdictChangesRequested || runs[0].GithubReviewID != "4242" ||
		runs[0].TargetSHA != ladoHead('1') || runs[0].PRURL != reviewedPR || !runs[0].CreatedAt.Equal(at.Add(time.Hour)) ||
		runs[1].ID != "run-b" || runs[2].Verdict != "" || runs[2].Status != domain.ReviewRunCancelled {
		t.Fatalf("review runs = %+v (%v)", runs, err)
	}

	for i, id := range []domain.LadoRelayID{"lado-relay-1", "lado-relay-2"} {
		if err := s.InsertLadoRelay(ctx, ladoRelayFixture(id, exec.TaskID, exec.SessionID, at.Add(time.Duration(i)*time.Minute))); err != nil {
			t.Fatalf("InsertLadoRelay %s: %v", id, err)
		}
	}
	if ok, err := s.MarkLadoRelayDelivered(ctx, "lado-relay-2", at.Add(5*time.Minute)); err != nil || !ok {
		t.Fatalf("MarkLadoRelayDelivered = (%v, %v)", ok, err)
	}
	relays, err := s.ListLadoRelaysForTasks(ctx, []domain.LadoTaskID{exec.TaskID})
	if err != nil || len(relays) != 1 || relays[0].ID != "lado-relay-2" || relays[0].WorkerSessionID != exec.SessionID ||
		!relays[0].DeliveredAt.Equal(at.Add(5*time.Minute)) || relays[0].TaskID != exec.TaskID {
		t.Fatalf("relays = %+v (%v), want the delivered one", relays, err)
	}

	back := mustWriteLadoRepoPR(t, s, exec.SessionID, "back", 1, domain.PRStateOpen, ladoHead('a'), domain.MergeMergeable, at)
	front := mustWriteLadoRepoPR(t, s, exec.SessionID, "front", 2, domain.PRStateOpen, ladoHead('b'), domain.MergeMergeable, at)
	if err := s.WriteSCMObservation(ctx, domain.PullRequest{
		URL: back, SessionID: exec.SessionID, Number: 1, HeadSHA: ladoHead('a'), SourceBranch: "back-1", TargetBranch: "main",
		Title: "Change 1", Mergeability: domain.MergeMergeable, UpdatedAt: at.Add(time.Minute),
	}, nil, nil, nil, []domain.PullRequestComment{
		{ID: "c1", ThreadID: "t1", ReviewID: "4242", Author: "ao-reviewer", File: "a.go", Line: 3, Body: "**[P1]** a bug", IsBot: true, CreatedAt: at.Add(time.Hour)},
		{ID: "c2", ThreadID: "t1", Author: "worker", File: "a.go", Line: 3, Body: "fixed", CreatedAt: at.Add(2 * time.Hour)},
	}, ports.ReviewWriteMerge); err != nil {
		t.Fatalf("write comments: %v", err)
	}
	comments, err := s.ListLadoPRReviewComments(ctx, []string{back, front})
	if err != nil || len(comments) != 2 || comments[0].CommentID != "c1" || comments[0].ReviewID != "4242" || comments[0].ThreadID != "t1" ||
		comments[0].Body != "**[P1]** a bug" || comments[0].Author != "ao-reviewer" || !comments[0].IsBot || comments[0].PRURL != back ||
		comments[1].CommentID != "c2" || comments[1].ReviewID != "" || comments[1].IsBot {
		t.Fatalf("comments = %+v (%v)", comments, err)
	}

	// Approve both PRs, revoke back for a base overlap and front as its
	// sibling, then approve a new back head and renew front.
	mustTrackLadoPR(t, s, exec.SessionID, back, "back", 0, true)
	mustTrackLadoPR(t, s, exec.SessionID, front, "front", 1, true)
	backRecord := ladoVerification(t, exec.SessionID, back, ladoHead('a'), at)
	frontRecord := ladoVerification(t, exec.SessionID, front, ladoHead('b'), at)
	mustUpsertLadoVerification(t, s, backRecord)
	mustUpsertLadoVerification(t, s, frontRecord)
	firstApprovals := []domain.LadoIntegrationApproval{
		ladoIntegrationApproval(t, "approval-back", backRecord, domain.LadoIntegrationStatusPosted, at.Add(time.Minute)),
		ladoIntegrationApproval(t, "approval-front", frontRecord, domain.LadoIntegrationStatusPosted, at.Add(time.Minute)),
	}
	if err := s.ApproveLadoIntegrations(ctx, firstApprovals, ladoIntegrationProof("nonce-1", firstApprovals[0]), ladoIntegrationEvent(firstApprovals[0])); err != nil {
		t.Fatalf("approve: %v", err)
	}
	for _, revoke := range []struct{ id, url, reason string }{
		{"approval-back", back, domain.LadoCodeBaseOverlap}, {"approval-front", front, domain.LadoIntegrationSiblingRevoked},
	} {
		payload, _ := json.Marshal(map[string]string{"pr": revoke.url, "reason": revoke.reason})
		event := domain.LadoAuditEvent{At: at.Add(time.Hour), Actor: "lado", Action: domain.LadoAuditIntegrationRevoked, SubjectKind: "execution", SubjectID: string(exec.SessionID), Payload: payload}
		if ok, err := s.RevokeLadoIntegrationApproval(ctx, revoke.id, revoke.reason, at.Add(time.Hour), event); err != nil || !ok {
			t.Fatalf("revoke %s = (%v, %v)", revoke.id, ok, err)
		}
	}
	mustWriteLadoRepoPR(t, s, exec.SessionID, "back", 1, domain.PRStateOpen, ladoHead('c'), domain.MergeMergeable, at.Add(time.Hour))
	newBackRecord := ladoVerification(t, exec.SessionID, back, ladoHead('c'), at.Add(time.Hour))
	mustUpsertLadoVerification(t, s, newBackRecord)
	again := []domain.LadoIntegrationApproval{
		ladoIntegrationApproval(t, "approval-back-3", newBackRecord, domain.LadoIntegrationStatusPending, at.Add(3*time.Hour)),
		ladoIntegrationApproval(t, "approval-front-3", frontRecord, domain.LadoIntegrationStatusPending, at.Add(3*time.Hour)),
	}
	if err := s.ApproveLadoIntegrations(ctx, again, ladoIntegrationProof("nonce-3", again[0]), ladoIntegrationEvent(again[0])); err != nil {
		t.Fatalf("approve again: %v", err)
	}
	// The renewal rewrote the front approval row's times.
	if renewed, _ := ladoApprovalOf(t, s, exec.SessionID, front, ladoHead('b')); renewed.Revoked() || !renewed.ApprovedAt.Equal(at.Add(3*time.Hour)) {
		t.Fatalf("renewed front approval = %+v", renewed)
	}

	events, err := s.ListLadoIntegrationAuditEvents(ctx, []domain.SessionID{exec.SessionID, stranger.ID})
	if err != nil {
		t.Fatalf("ListLadoIntegrationAuditEvents: %v", err)
	}
	var actions []string
	siblingRevocations := 0
	for _, ev := range events {
		if ev.SessionID != exec.SessionID {
			t.Fatalf("event of another execution: %+v", ev)
		}
		actions = append(actions, ev.Action)
		var payload struct {
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(ev.Payload, &payload)
		if ev.Action == domain.LadoAuditIntegrationRevoked && payload.Reason == domain.LadoIntegrationSiblingRevoked {
			siblingRevocations++
		}
	}
	wantActions := []string{"integration.approved", domain.LadoAuditIntegrationRevoked, domain.LadoAuditIntegrationRevoked, "integration.approved"}
	if !slices.Equal(actions, wantActions) || siblingRevocations != 1 || !events[0].At.Equal(at.Add(time.Minute)) || !events[3].At.Equal(at.Add(3*time.Hour)) {
		t.Fatalf("integration events = %+v, want %v with one sibling revocation", events, wantActions)
	}

	workers, err := s.ListLadoMetricsWorkers(ctx, "mer", at.Add(-time.Minute), 10)
	if err != nil || len(workers) != 1 || !workers[0].FirstApprovedAt.Equal(at.Add(time.Minute)) {
		t.Fatalf("workers = %+v (%v), want the first approval at %s", workers, err, at.Add(time.Minute))
	}
	overlap, err := s.LadoMetricsOverlap(ctx, "mer", at)
	if err != nil || overlap.RevokedByReason[domain.LadoCodeBaseOverlap] != 1 || overlap.RevokedByReason[domain.LadoIntegrationSiblingRevoked] != 1 ||
		len(overlap.RevokedByReason) != 2 {
		t.Fatalf("overlap = %+v (%v), want one revocation of each reason", overlap, err)
	}
	if later, err := s.LadoMetricsOverlap(ctx, "mer", at.Add(2*time.Hour)); err != nil || len(later.RevokedByReason) != 0 {
		t.Fatalf("overlap after the revocations = %+v (%v), want none", later, err)
	}
}

// The parallel efficiency facts: a parts run with its parts in order, the
// part audit events with the part each names, a part worker's first done
// report, session times and last activity, and the tasks and parts that
// wait for an overlap now.
func TestLadoMetricsParallelFacts(t *testing.T) {
	s, raw := openLadoMultiRepoStore(t)
	ctx := context.Background()
	now := ladoQueueAt.Add(time.Hour)
	id := mustQueuedLadoTask(t, s, "p", "mer", ladoQueueAt)
	waiting := mustQueuedLadoTask(t, s, "w", "mer", ladoQueueAt.Add(time.Minute))
	entry := mustClaimLadoQueue(t, s, now, 1, ladoTokens("t"), id)[0]
	base, merged := strings.Repeat("a", 40), strings.Repeat("b", 40)
	run := domain.LadoPartRun{
		QueueEntryID: id, TaskID: "lado-task-p", ProjectID: "mer", PlanRevisionID: "lado-plan-p", RepoDir: "/repo",
		Branch: "lado/task-p/integration", BaseSHA: base, HeadSHA: base, StartedAt: now,
	}
	parts := []domain.LadoTaskPart{
		{PartID: "a", Title: "A", Phase: 1, Steps: []int{1}, AffectedPaths: []string{"svc/**"}},
		{PartID: "b", Title: "B", Position: 1, Phase: 2, Steps: []int{2}, AffectedPaths: []string{"svc/**"}, WaitingReason: domain.LadoWaitingPartOverlap},
	}
	partEvent := func(action, part string, at time.Time) domain.LadoAuditEvent {
		payload := map[string]any{"task": "lado-task-p"}
		if part != "" {
			payload["part"] = part
		}
		data, _ := json.Marshal(payload)
		return domain.LadoAuditEvent{At: at, Actor: "lado", Action: action, SubjectKind: "queue_entry", SubjectID: string(id), Payload: data}
	}
	if err := s.StartLadoPartRun(ctx, entry.LeaseToken, run, parts, partEvent("parts.started", "", now)); err != nil {
		t.Fatalf("StartLadoPartRun: %v", err)
	}
	request := "lado:lado-queue-p/a/1"
	if ok, err := s.SetLadoPartSpawnRequest(ctx, id, request, now.Add(2*time.Minute)); !ok || err != nil {
		t.Fatalf("SetLadoPartSpawnRequest = %v, %v", ok, err)
	}
	session := mustLadoSession(t, s, "mer", false)
	stored, err := s.LadoTaskParts(ctx, id)
	if err != nil {
		t.Fatalf("LadoTaskParts: %v", err)
	}
	partA := stored[0]
	partA.State, partA.Attempts, partA.SessionID, partA.Branch, partA.StartSHA = domain.LadoPartRunning, 1, session.ID, "lado/task-p/a", base
	exec := domain.LadoExecution{SessionID: session.ID, QueueEntryID: id, Attempt: 1, Role: domain.LadoRolePart, PartID: "a", Branch: "lado/task-p/a", StartSHA: base, StartedAt: now.Add(time.Minute)}
	if err := s.LinkLadoPartExecution(ctx, request, exec, &partA, domain.LadoPartWaiting); err != nil {
		t.Fatalf("LinkLadoPartExecution: %v", err)
	}
	if _, err := s.AppendLadoAuditEvent(ctx, partEvent("part.dispatched", "a", now.Add(time.Minute))); err != nil {
		t.Fatalf("append part.dispatched: %v", err)
	}
	for _, report := range []struct {
		state domain.ReportState
		at    time.Time
	}{{domain.ReportCheckpoint, now.Add(5 * time.Minute)}, {domain.ReportDone, now.Add(20 * time.Minute)}, {domain.ReportDone, now.Add(10 * time.Minute)}} {
		rec := domain.ReportRecord{
			ID: fmt.Sprintf("report-%s-%d", report.state, report.at.Unix()), SessionID: session.ID, ProjectID: "mer", State: report.state, Note: "n",
			CreatedAt: report.at, AvailableAt: report.at, DeliveryState: domain.ReportPending, RepeatCount: 1,
		}
		if report.state == domain.ReportDone {
			rec.SettlementDeadline = report.at.Add(time.Hour)
		}
		if _, err := s.CreateReport(ctx, rec); err != nil {
			t.Fatalf("CreateReport: %v", err)
		}
	}
	if err := s.UpsertLadoSessionMetrics(ctx, domain.LadoSessionMetrics{
		SessionID: session.ID, TaskID: "lado-task-p", Role: domain.LadoSessionPart,
		FirstActivityAt: now.Add(2 * time.Minute), LastActivityAt: now.Add(25 * time.Minute), UpdatedAt: now.Add(25 * time.Minute),
	}); err != nil {
		t.Fatalf("UpsertLadoSessionMetrics: %v", err)
	}
	partA.State, partA.MergedSHA = domain.LadoPartMerged, merged
	if ok, err := s.MergeLadoTaskPart(ctx, partA, domain.LadoPartRunning, base, partEvent("part.merged", "a", now.Add(30*time.Minute))); !ok || err != nil {
		t.Fatalf("MergeLadoTaskPart = %v, %v", ok, err)
	}
	// Events the parallel efficiency does not read, and another run's.
	for _, ev := range []domain.LadoAuditEvent{partEvent("part.failed", "b", now.Add(31*time.Minute)), func() domain.LadoAuditEvent {
		ev := partEvent("part.merged", "z", now.Add(32*time.Minute))
		ev.SubjectID = string(waiting)
		return ev
	}()} {
		if _, err := s.AppendLadoAuditEvent(ctx, ev); err != nil {
			t.Fatalf("append %s: %v", ev.Action, err)
		}
	}

	runs, err := s.ListLadoMetricsPartRuns(ctx, "mer", now.Add(-time.Minute), 10)
	if err != nil || len(runs) != 1 || runs[0].QueueEntryID != id || runs[0].TaskID != "lado-task-p" || !runs[0].PartsStartedAt.Equal(now) ||
		len(runs[0].Parts) != 2 {
		t.Fatalf("parts runs = %+v (%v)", runs, err)
	}
	if a, b := runs[0].Parts[0], runs[0].Parts[1]; a.PartID != "a" || a.Phase != 1 || a.State != string(domain.LadoPartMerged) || a.SessionID != session.ID ||
		a.UpdatedAt.IsZero() || b.PartID != "b" || b.Phase != 2 || b.SessionID != "" {
		t.Fatalf("parts = %+v", runs[0].Parts)
	}
	if later, err := s.ListLadoMetricsPartRuns(ctx, "mer", now.Add(time.Minute), 10); err != nil || len(later) != 0 {
		t.Fatalf("parts runs after the window = %+v (%v), want none", later, err)
	}

	events, err := s.ListLadoPartAuditEvents(ctx, []domain.LadoQueueEntryID{id})
	if err != nil {
		t.Fatalf("ListLadoPartAuditEvents: %v", err)
	}
	var got []string
	for _, ev := range events {
		if ev.QueueEntryID != id {
			t.Fatalf("event of another run: %+v", ev)
		}
		got = append(got, ev.Action+":"+ev.Part)
	}
	if want := []string{"parts.started:", "part.dispatched:a", "part.merged:a"}; !slices.Equal(got, want) ||
		!events[2].At.Equal(now.Add(30*time.Minute)) {
		t.Fatalf("part events = %v (%+v), want %v", got, events, want)
	}

	workers, err := s.ListLadoMetricsWorkers(ctx, "mer", now.Add(-time.Minute), 10)
	if err != nil || len(workers) != 1 {
		t.Fatalf("workers = %+v (%v), want the part worker", workers, err)
	}
	w := workers[0]
	if w.SessionID != session.ID || w.Role != domain.LadoRolePart || w.PartID != "a" || w.QueueEntryID != id || !w.StartedAt.Equal(now.Add(time.Minute)) ||
		!w.FirstDoneAt.Equal(now.Add(10*time.Minute)) || !w.SessionFound || w.SessionTerminated || w.SessionCreatedAt.IsZero() ||
		!w.LastActivityAt.Equal(now.Add(25*time.Minute)) || !w.FirstApprovedAt.IsZero() || !w.PRSeenAt.IsZero() || !w.SettledAt.IsZero() {
		t.Fatalf("part worker = %+v", w)
	}

	if _, err := raw.Exec(`UPDATE lado_queue_entries SET waiting_reason = ? WHERE id = ?`, domain.LadoWaitingPathsOverlap, string(waiting)); err != nil {
		t.Fatalf("mark the entry waiting: %v", err)
	}
	overlap, err := s.LadoMetricsOverlap(ctx, "mer", now)
	if err != nil || overlap.WaitingTasksNow != 1 || overlap.WaitingPartsNow != 1 || len(overlap.RevokedByReason) != 0 {
		t.Fatalf("overlap = %+v (%v), want one waiting task and one waiting part", overlap, err)
	}
	if overlap, err := s.LadoMetricsOverlap(ctx, "other", now); err != nil || overlap.WaitingTasksNow != 0 || overlap.WaitingPartsNow != 0 {
		t.Fatalf("overlap of another project = %+v (%v)", overlap, err)
	}
}
