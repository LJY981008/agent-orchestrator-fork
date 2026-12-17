package store_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

// startLadoPartReviewRun starts parts run "lado-queue-1" of task
// "lado-task-1" in project "mer" with parts a and b, as the dispatcher does.
func startLadoPartReviewRun(t *testing.T, s *sqlite.Store, now time.Time) domain.LadoQueueEntryID {
	t.Helper()
	ctx := context.Background()
	seedProject(t, s, "mer")
	mustLadoMode(t, s, "mer", true)
	id := mustQueuedLadoTask(t, s, "1", "mer", ladoQueueAt)
	entry := mustClaimLadoQueue(t, s, now, 1, ladoTokens("t"), id)[0]
	base := strings.Repeat("a", 40)
	run := domain.LadoPartRun{
		QueueEntryID: id, TaskID: "lado-task-1", ProjectID: "mer", PlanRevisionID: "lado-plan-1", RepoDir: "/repo",
		Branch: "lado/task-1/integration", BaseSHA: base, HeadSHA: base, StartedAt: now,
	}
	parts := []domain.LadoTaskPart{
		{PartID: "a", Title: "A", Phase: 1, Steps: []int{1}},
		{PartID: "b", Title: "B", Position: 1, Phase: 1, Steps: []int{2}},
	}
	if err := s.StartLadoPartRun(ctx, entry.LeaseToken, run, parts, ladoPartsEvent("parts.started")); err != nil {
		t.Fatalf("StartLadoPartRun: %v", err)
	}
	return id
}

func ladoPartReviewRow(id domain.LadoPartReviewID, entry domain.LadoQueueEntryID, part string, round, attempt int, done time.Time) domain.LadoPartReview {
	return domain.LadoPartReview{
		ID: id, QueueEntryID: entry, TaskID: "lado-task-1", PartID: part, Round: round, Attempt: attempt,
		State: domain.LadoPartReviewStarting, PartSessionID: "part-worker",
		Ranges:         []domain.LadoPartReviewRange{{BaseSHA: strings.Repeat("a", 40), HeadSHA: strings.Repeat("c", 40)}},
		SpawnRequest:   domain.LadoPartReviewerClientRequestID(id),
		SpawnExpiresAt: done.Add(2 * time.Minute),
		Harness:        "claude-code", Model: "sonnet", Effort: "medium",
		PartDoneAt: done, StartedAt: done, UpdatedAt: done,
	}
}

func countLadoAuditActions(t *testing.T, raw *sql.DB, action string) int {
	t.Helper()
	var n int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM lado_audit_events WHERE action = ?`, action).Scan(&n); err != nil {
		t.Fatalf("count audit events %s: %v", action, err)
	}
	return n
}

// A part review row in the store: it is created with its audit event, a
// starting row grants its spawn only under its own client request id and
// before it expires, linking makes it running once, every move leaves only
// the states it names, a verdict records the submit time, a hand-off keeps
// the findings, and the fix request is recorded once.
func TestLadoPartReviewsInTheStore(t *testing.T) {
	s, raw := openLadoQueueStore(t)
	ctx := context.Background()
	now := ladoQueueAt.Add(time.Hour)
	entry := startLadoPartReviewRun(t, s, now)

	r1 := ladoPartReviewRow("lado-part-review-1", entry, "a", 1, 1, now)
	ev := domain.LadoAuditEvent{At: now, Actor: "lado", Action: "part_review.started", SubjectKind: "queue_entry", SubjectID: string(entry)}
	if err := s.CreateLadoPartReview(ctx, r1, &ev); err != nil {
		t.Fatalf("CreateLadoPartReview: %v", err)
	}
	if got := countLadoAuditActions(t, raw, "part_review.started"); got != 1 {
		t.Fatalf("part_review.started events = %d, want 1", got)
	}
	if err := s.CreateLadoPartReview(ctx, r1, nil); err == nil {
		t.Fatal("a second row with the same id was written")
	}
	same := ladoPartReviewRow("lado-part-review-dup", entry, "a", 1, 1, now)
	if err := s.CreateLadoPartReview(ctx, same, nil); err == nil {
		t.Fatal("a second row of the same part, round and attempt was written")
	}
	for name, change := range map[string]func(*domain.LadoPartReview){
		"no id":                    func(r *domain.LadoPartReview) { r.ID = "" },
		"round 0":                  func(r *domain.LadoPartReview) { r.Round = 0 },
		"attempt 0":                func(r *domain.LadoPartReview) { r.Attempt = 0 },
		"an unknown state":         func(r *domain.LadoPartReview) { r.State = "done" },
		"no done time":             func(r *domain.LadoPartReview) { r.PartDoneAt = time.Time{} },
		"starting without request": func(r *domain.LadoPartReview) { r.SpawnRequest = "" },
		"starting without expiry":  func(r *domain.LadoPartReview) { r.SpawnExpiresAt = time.Time{} },
		"another request form":     func(r *domain.LadoPartReview) { r.SpawnRequest = "lado:lado-queue-1/a/1" },
		"running without reviewer": func(r *domain.LadoPartReview) { r.State, r.SpawnRequest = domain.LadoPartReviewRunning, "" },
		"a part the run lacks":     func(r *domain.LadoPartReview) { r.PartID = "z" },
		"findings too long": func(r *domain.LadoPartReview) {
			r.Findings = strings.Repeat("x", domain.LadoPartReviewFindingsMaxBytes+1)
		},
	} {
		bad := ladoPartReviewRow("lado-part-review-bad", entry, "b", 1, 1, now)
		change(&bad)
		if err := s.CreateLadoPartReview(ctx, bad, nil); err == nil {
			t.Errorf("%s was written", name)
		}
	}

	request := domain.LadoPartReviewerClientRequestID(r1.ID)
	for _, tc := range []struct {
		name, id string
		at       time.Time
		active   bool
	}{
		{"its request", request, now, true},
		{"after it expires", request, now.Add(2 * time.Minute), false},
		{"an unknown review", domain.LadoPartReviewerClientRequestID("lado-part-review-x"), now, false},
		{"a part worker's id", "lado:lado-queue-1/a/1", now, false},
		{"a malformed id", "lado:part-review/a/b", now, false},
	} {
		grant, err := s.LadoPartReviewSpawnGrant(ctx, tc.id, tc.at)
		if err != nil || grant.Active != tc.active {
			t.Fatalf("grant of %s = %+v, %v; want active %v", tc.name, grant, err, tc.active)
		}
		if tc.active && (grant.ProjectID != "mer" || grant.Hash != domain.LadoPartReviewerHash(request)) {
			t.Fatalf("grant of %s = %+v; want project mer and the part reviewer hash", tc.name, grant)
		}
		if !tc.active && grant != (domain.LadoPartReviewGrant{}) {
			t.Fatalf("inactive grant of %s = %+v, want the zero grant", tc.name, grant)
		}
	}

	// A verdict before the reviewer runs moves nothing.
	if ok, err := s.SetLadoPartReviewState(ctx, r1.ID, []domain.LadoPartReviewState{domain.LadoPartReviewRunning}, domain.LadoPartReviewApproved, "", "", now); ok || err != nil {
		t.Fatalf("approve a starting row = %v, %v; want nothing written", ok, err)
	}
	linked := now.Add(time.Minute)
	if ok, err := s.LinkLadoPartReviewSession(ctx, r1.ID, "reviewer-1", linked); !ok || err != nil {
		t.Fatalf("LinkLadoPartReviewSession = %v, %v", ok, err)
	}
	if ok, err := s.LinkLadoPartReviewSession(ctx, r1.ID, "reviewer-2", linked); ok || err != nil {
		t.Fatalf("linking a running row = %v, %v; want nothing written", ok, err)
	}
	if grant, _ := s.LadoPartReviewSpawnGrant(ctx, request, now); grant.Active {
		t.Fatal("a running row still grants its spawn")
	}
	got, ok, err := s.LadoPartReview(ctx, r1.ID)
	if err != nil || !ok || got.State != domain.LadoPartReviewRunning || got.ReviewerSessionID != "reviewer-1" ||
		got.SpawnRequest != "" || !got.StartedAt.Equal(now) || !got.UpdatedAt.Equal(linked) {
		t.Fatalf("linked row = %+v, %v, %v", got, ok, err)
	}
	if len(got.Ranges) != 1 || got.Ranges[0].HeadSHA != strings.Repeat("c", 40) || got.Harness != "claude-code" ||
		got.Model != "sonnet" || got.Effort != "medium" || got.PartSessionID != "part-worker" || !got.PartDoneAt.Equal(now) {
		t.Fatalf("linked row = %+v; want the created fields", got)
	}

	if ok, err := s.MarkLadoPartReviewFixRequested(ctx, r1.ID, linked); ok || err != nil {
		t.Fatalf("fix request on a running row = %v, %v; want nothing written", ok, err)
	}
	submitted := now.Add(5 * time.Minute)
	running := []domain.LadoPartReviewState{domain.LadoPartReviewRunning}
	if ok, err := s.SetLadoPartReviewState(ctx, r1.ID, running, domain.LadoPartReviewChanges, "- [P1] a.go:1 fix", "", submitted); !ok || err != nil {
		t.Fatalf("changes_requested = %v, %v", ok, err)
	}
	if ok, err := s.SetLadoPartReviewState(ctx, r1.ID, running, domain.LadoPartReviewApproved, "", "", submitted); ok || err != nil {
		t.Fatalf("a second verdict = %v, %v; want nothing written", ok, err)
	}
	fix := submitted.Add(time.Second)
	if ok, err := s.MarkLadoPartReviewFixRequested(ctx, r1.ID, fix); !ok || err != nil {
		t.Fatalf("MarkLadoPartReviewFixRequested = %v, %v", ok, err)
	}
	if ok, err := s.MarkLadoPartReviewFixRequested(ctx, r1.ID, fix.Add(time.Minute)); ok || err != nil {
		t.Fatalf("a second fix request = %v, %v; want nothing written", ok, err)
	}
	handed := fix.Add(time.Hour)
	changes := []domain.LadoPartReviewState{domain.LadoPartReviewChanges}
	if ok, err := s.SetLadoPartReviewState(ctx, r1.ID, changes, domain.LadoPartReviewHandedOff, "", "worker ended", handed); !ok || err != nil {
		t.Fatalf("handed_off = %v, %v", ok, err)
	}
	got, _, _ = s.LadoPartReview(ctx, r1.ID)
	if got.State != domain.LadoPartReviewHandedOff || got.Findings != "- [P1] a.go:1 fix" || got.Error != "worker ended" ||
		!got.SubmittedAt.Equal(submitted) || !got.FixRequestedAt.Equal(fix) || !got.UpdatedAt.Equal(handed) {
		t.Fatalf("handed off row = %+v; want the findings, submit and fix times kept", got)
	}
	if !got.State.Settled() || got.State.Approved() {
		t.Fatalf("handed off row is settled %v, approved %v", got.State.Settled(), got.State.Approved())
	}

	// A starting row that fails before it runs stops asking for its spawn.
	r2 := ladoPartReviewRow("lado-part-review-2", entry, "b", 1, 1, now)
	if err := s.CreateLadoPartReview(ctx, r2, nil); err != nil {
		t.Fatal(err)
	}
	starting := []domain.LadoPartReviewState{domain.LadoPartReviewStarting}
	if ok, err := s.SetLadoPartReviewState(ctx, r2.ID, starting, domain.LadoPartReviewCancelled, "", "spawn failed", now.Add(time.Minute)); !ok || err != nil {
		t.Fatalf("cancel a starting row = %v, %v", ok, err)
	}
	if grant, _ := s.LadoPartReviewSpawnGrant(ctx, domain.LadoPartReviewerClientRequestID(r2.ID), now); grant.Active {
		t.Fatal("a cancelled row still grants its spawn")
	}
	r3 := ladoPartReviewRow("lado-part-review-3", entry, "b", 1, 2, now.Add(2*time.Minute))
	if err := s.CreateLadoPartReview(ctx, r3, nil); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.LinkLadoPartReviewSession(ctx, r3.ID, "reviewer-3", now.Add(3*time.Minute)); !ok {
		t.Fatal("link r3")
	}
	approvedAt := now.Add(10 * time.Minute)
	if ok, err := s.SetLadoPartReviewState(ctx, r3.ID, running, domain.LadoPartReviewApproved, "", "", approvedAt); !ok || err != nil {
		t.Fatalf("approve = %v, %v", ok, err)
	}
	r4 := ladoPartReviewRow("lado-part-review-4", entry, "a", 2, 1, handed)
	if err := s.CreateLadoPartReview(ctx, r4, nil); err != nil {
		t.Fatal(err)
	}

	for name, call := range map[string]func() (bool, error){
		"to starting": func() (bool, error) {
			return s.SetLadoPartReviewState(ctx, r4.ID, starting, domain.LadoPartReviewStarting, "", "", now)
		},
		"to running": func() (bool, error) {
			return s.SetLadoPartReviewState(ctx, r4.ID, starting, domain.LadoPartReviewRunning, "", "", now)
		},
		"to an unknown state": func() (bool, error) {
			return s.SetLadoPartReviewState(ctx, r4.ID, starting, "done", "", "", now)
		},
		"from no state": func() (bool, error) {
			return s.SetLadoPartReviewState(ctx, r4.ID, nil, domain.LadoPartReviewFailed, "", "", now)
		},
		"without a time": func() (bool, error) {
			return s.SetLadoPartReviewState(ctx, r4.ID, starting, domain.LadoPartReviewFailed, "", "", time.Time{})
		},
		"link without a session": func() (bool, error) { return s.LinkLadoPartReviewSession(ctx, r4.ID, "", now) },
	} {
		if ok, err := call(); ok || err == nil {
			t.Errorf("%s = %v, %v; want an error", name, ok, err)
		}
	}

	list, err := s.LadoPartReviews(ctx, entry)
	if err != nil || len(list) != 4 {
		t.Fatalf("LadoPartReviews = %+v, %v", list, err)
	}
	var order []string
	for _, r := range list {
		order = append(order, string(r.ID))
	}
	if strings.Join(order, ",") != "lado-part-review-1,lado-part-review-4,lado-part-review-2,lado-part-review-3" {
		t.Fatalf("order = %v; want by part, round and attempt", order)
	}
	if list[3].State != domain.LadoPartReviewApproved || !list[3].SubmittedAt.Equal(approvedAt) {
		t.Fatalf("approved row = %+v", list[3])
	}
	if other, err := s.LadoPartReviews(ctx, "lado-queue-9"); err != nil || len(other) != 0 {
		t.Fatalf("reviews of another entry = %+v, %v", other, err)
	}
	if _, ok, err := s.LadoPartReview(ctx, "lado-part-review-x"); ok || err != nil {
		t.Fatalf("unknown review = %v, %v", ok, err)
	}
}

// The newest report of a session comes with its time; a session without
// one reads none. Execution review rounds record when LADO first saw their
// verdict, once.
func TestLadoPartReviewReportsAndVerdictSeen(t *testing.T) {
	s, _ := openLadoQueueStore(t)
	ctx := context.Background()
	seedProject(t, s, "mer")
	mustLadoMode(t, s, "mer", true)
	session := mustLadoSession(t, s, "mer", false)

	if _, _, _, ok, err := s.LatestSessionReportAt(ctx, session.ID); ok || err != nil {
		t.Fatalf("report of a session without one = %v, %v", ok, err)
	}
	early, late := ladoQueueAt.Add(time.Minute), ladoQueueAt.Add(time.Hour)
	for _, rec := range []domain.ReportRecord{
		{ID: "r-late", SessionID: session.ID, ProjectID: "mer", State: domain.ReportDone, Note: "fixed", CreatedAt: late, AvailableAt: late, SettlementDeadline: late.Add(time.Hour), DeliveryState: domain.ReportPending, RepeatCount: 1},
		{ID: "r-early", SessionID: session.ID, ProjectID: "mer", State: domain.ReportCheckpoint, Note: "half", CreatedAt: early, AvailableAt: early, DeliveryState: domain.ReportPending, RepeatCount: 1},
	} {
		if _, err := s.CreateReport(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}
	state, note, at, ok, err := s.LatestSessionReportAt(ctx, session.ID)
	if err != nil || !ok || state != domain.ReportDone || note != "fixed" || !at.Equal(late) {
		t.Fatalf("LatestSessionReportAt = %s, %q, %s, %v, %v; want the late done report", state, note, at, ok, err)
	}

	exec := mustLadoExecution(t, s, "2", ladoQueueAt.Add(time.Hour), false)
	if err := s.AddLadoExecutionReview(ctx, domain.LadoExecutionReview{ReviewRunID: "run-1", ExecutionSessionID: exec.SessionID, HeadSHA: "h", Round: 1, CreatedAt: late}); err != nil {
		t.Fatal(err)
	}
	reviews, _ := s.ListLadoExecutionReviews(ctx, exec.SessionID)
	if len(reviews) != 1 || !reviews[0].VerdictSeenAt.IsZero() {
		t.Fatalf("reviews = %+v; want the verdict unseen", reviews)
	}
	seen := late.Add(20 * time.Minute)
	if err := s.MarkLadoExecutionReviewVerdictSeen(ctx, "run-1", seen); err != nil {
		t.Fatalf("MarkLadoExecutionReviewVerdictSeen: %v", err)
	}
	if err := s.MarkLadoExecutionReviewVerdictSeen(ctx, "run-1", seen.Add(time.Hour)); err != nil {
		t.Fatalf("marking again: %v", err)
	}
	reviews, _ = s.ListLadoExecutionReviews(ctx, exec.SessionID)
	if len(reviews) != 1 || !reviews[0].VerdictSeenAt.Equal(seen) {
		t.Fatalf("reviews = %+v; want the first time kept", reviews)
	}
	if err := s.MarkLadoExecutionReviewVerdictSeen(ctx, "run-x", seen); err == nil {
		t.Fatal("an unknown run was marked")
	}
	if err := s.MarkLadoExecutionReviewVerdictSeen(ctx, "run-1", time.Time{}); err == nil {
		t.Fatal("a mark without a time was accepted")
	}
}
