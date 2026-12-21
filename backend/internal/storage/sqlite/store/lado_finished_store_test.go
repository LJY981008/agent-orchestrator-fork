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

// ladoFinishedFixture is a parts run in project "mer" whose part a runs a
// chat worker with a conversation.
type ladoFinishedFixture struct {
	s      *sqlite.Store
	raw    *sql.DB
	now    time.Time
	worker domain.SessionID
	part   domain.LadoTaskPart
}

func newLadoFinishedFixture(t *testing.T) *ladoFinishedFixture {
	t.Helper()
	s, raw := openLadoQueueStore(t)
	ctx := context.Background()
	seedProject(t, s, "mer")
	mustLadoMode(t, s, "mer", true)
	f := &ladoFinishedFixture{s: s, raw: raw, now: ladoQueueAt.Add(time.Hour)}
	id := mustQueuedLadoTask(t, s, "1", "mer", ladoQueueAt)
	entry := mustClaimLadoQueue(t, s, f.now, 1, ladoTokens("t"), id)[0]
	base := strings.Repeat("a", 40)
	if err := s.StartLadoPartRun(ctx, entry.LeaseToken, domain.LadoPartRun{
		QueueEntryID: id, TaskID: "lado-task-1", ProjectID: "mer", PlanRevisionID: "lado-plan-1", RepoDir: "/repo",
		Branch: "lado/task-1/integration", BaseSHA: base, HeadSHA: base, StartedAt: f.now,
	}, []domain.LadoTaskPart{{PartID: "a", Title: "A", Phase: 1, Steps: []int{1}, AffectedPaths: []string{"svc/**"}}}, ladoPartsEvent("parts.started")); err != nil {
		t.Fatalf("StartLadoPartRun: %v", err)
	}
	f.worker = f.session(t, domain.KindWorker)
	stored, err := s.LadoTaskParts(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	f.part = stored[0]
	f.part.State, f.part.Attempts, f.part.SessionID, f.part.Branch, f.part.StartSHA = domain.LadoPartRunning, 1, f.worker, "lado/task-1/a", base
	f.link(t, "lado:lado-queue-1/a/1", domain.LadoExecution{
		SessionID: f.worker, QueueEntryID: id, Attempt: 1, Role: domain.LadoRolePart, PartID: "a", Branch: f.part.Branch, StartSHA: base, StartedAt: f.now,
	}, domain.LadoPartWaiting)
	return f
}

// session creates a chat session of kind in project "mer".
func (f *ladoFinishedFixture) session(t *testing.T, kind domain.SessionKind) domain.SessionID {
	t.Helper()
	rec := sampleRecord("mer")
	rec.Kind, rec.Mode, rec.Activity.State = kind, domain.SessionModeChat, domain.ActivityIdle
	got, err := f.s.CreateSession(context.Background(), rec)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	return got.ID
}

// link starts exec as f.part's worker, which was in oldState.
func (f *ladoFinishedFixture) link(t *testing.T, request string, exec domain.LadoExecution, oldState domain.LadoPartState) {
	t.Helper()
	ctx := context.Background()
	if ok, err := f.s.SetLadoPartSpawnRequest(ctx, exec.QueueEntryID, request, f.now.Add(2*time.Minute)); !ok || err != nil {
		t.Fatalf("SetLadoPartSpawnRequest = %v, %v", ok, err)
	}
	if err := f.s.LinkLadoPartExecution(ctx, request, exec, &f.part, oldState); err != nil {
		t.Fatalf("LinkLadoPartExecution: %v", err)
	}
}

func (f *ladoFinishedFixture) report(t *testing.T, id string, session domain.SessionID, state domain.ReportState, at time.Time) {
	t.Helper()
	r := domain.ReportRecord{
		ID: id, SessionID: session, ProjectID: "mer", State: state, Note: "note", CreatedAt: at, AvailableAt: at,
		RepeatCount: 1, DeliveryState: domain.ReportPending,
	}
	if state == domain.ReportDone {
		r.SettlementDeadline = at.Add(5 * time.Minute)
	}
	if _, err := f.s.CreateReport(context.Background(), r); err != nil {
		t.Fatalf("report %s: %v", id, err)
	}
}

// finished reads the session both ways and checks that they agree.
func (f *ladoFinishedFixture) finished(t *testing.T, session domain.SessionID) (domain.LadoFinishedWorker, bool) {
	t.Helper()
	ctx := context.Background()
	one, ok, err := f.s.LadoFinishedWorker(ctx, session)
	if err != nil {
		t.Fatalf("LadoFinishedWorker: %v", err)
	}
	all, err := f.s.LadoFinishedWorkers(ctx)
	if err != nil {
		t.Fatalf("LadoFinishedWorkers: %v", err)
	}
	listed := false
	for _, w := range all {
		if w.SessionID == session {
			listed = true
			if w != one {
				t.Fatalf("listed as %+v, read as %+v", w, one)
			}
		}
	}
	if listed != ok {
		t.Fatalf("session %s listed %v, read %v", session, listed, ok)
	}
	return one, ok
}

// What LADO sends a worker carries no sender and is not a person's, so it
// raises neither time; a person's message and one of the project's
// orchestrator do, and the candidate shows them as they are (#216).
func TestLadoFinishedWorkerShowsOnlyWhatPeopleAndOrchestratorsSent(t *testing.T) {
	f := newLadoFinishedFixture(t)
	ctx := context.Background()
	conversation, err := f.s.CreateConversation(ctx, "conv-1", domain.ConversationScopeSession, "mer", f.worker, f.now)
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	if err := f.s.ClaimChatControllerGeneration(ctx, f.worker, "gen-1"); err != nil {
		t.Fatal(err)
	}
	orchestrator := f.session(t, domain.KindOrchestrator)
	done := f.now.Add(10 * time.Minute)
	f.report(t, "r-1", f.worker, domain.ReportDone, done)

	send := func(id string, at time.Time, m domain.ConversationMessage) domain.LadoFinishedWorker {
		t.Helper()
		m.ID, m.ClientMessageID, m.Text, m.InteractionAt = "message-"+id, id, id, at
		if created, err := f.s.AppendUserMessage(ctx, conversation.ID, f.worker, "gen-1", m, "turn-"+id, at); err != nil || !created {
			t.Fatalf("append %s: created=%v err=%v", id, created, err)
		}
		w, ok := f.finished(t, f.worker)
		if !ok {
			t.Fatalf("the worker is no candidate after %s", id)
		}
		return w
	}
	w := send("lado", done.Add(time.Minute), domain.ConversationMessage{Origin: domain.MessageOriginAutomation})
	if !w.LatestUserPromptAt.IsZero() || !w.LatestInteractionAt.IsZero() {
		t.Fatalf("after LADO's message = %+v, want neither time", w)
	}
	byOrchestrator := done.Add(2 * time.Minute)
	w = send("orchestrator", byOrchestrator, domain.ConversationMessage{Origin: domain.MessageOriginAutomation, SenderSessionID: string(orchestrator)})
	if !w.LatestUserPromptAt.IsZero() || !w.LatestInteractionAt.Equal(byOrchestrator) {
		t.Fatalf("after the orchestrator's message = %+v, want its time at %s", w, byOrchestrator)
	}
	byPerson := done.Add(3 * time.Minute)
	w = send("person", byPerson, domain.ConversationMessage{Origin: domain.MessageOriginHuman, AuthoredByUser: true})
	if !w.LatestUserPromptAt.Equal(byPerson) {
		t.Fatalf("after a person's message = %+v, want its time at %s", w, byPerson)
	}
}

// A candidate is a live part or merge worker whose newest report is done, and
// it carries the first done report and where its part stands.
func TestLadoFinishedWorkersListsLiveWorkersThatReportedDone(t *testing.T) {
	f := newLadoFinishedFixture(t)
	ctx := context.Background()
	if _, ok := f.finished(t, f.worker); ok {
		t.Fatal("a worker without a report is a candidate")
	}
	first := f.now.Add(10 * time.Minute)
	f.report(t, "r-1", f.worker, domain.ReportDone, first)
	w, ok := f.finished(t, f.worker)
	want := domain.LadoFinishedWorker{
		SessionID: f.worker, TaskID: "lado-task-1", PlanApprovalID: "lado-approval-1", Role: domain.LadoRolePart, PartID: "a",
		PartState: domain.LadoPartRunning, PartSessionID: f.worker, FirstDoneAt: first, Activity: domain.ActivityIdle,
	}
	if !ok || w != want {
		t.Fatalf("candidate = %+v, %v; want %+v", w, ok, want)
	}

	f.report(t, "r-2", f.worker, domain.ReportNeedsInput, first.Add(time.Minute))
	if _, ok := f.finished(t, f.worker); ok {
		t.Fatal("a worker that asks for input is a candidate")
	}
	f.report(t, "r-3", f.worker, domain.ReportDone, first.Add(2*time.Minute))
	if w, ok = f.finished(t, f.worker); !ok || !w.FirstDoneAt.Equal(first) {
		t.Fatalf("candidate = %+v, %v; want the first done report at %s", w, ok, first)
	}
	if _, err := f.raw.Exec(`UPDATE sessions SET cleanup_generation = 2 WHERE id = ?`, string(f.worker)); err != nil {
		t.Fatal(err)
	}
	if w, _ = f.finished(t, f.worker); w.CleanupGeneration != 2 {
		t.Fatalf("candidate = %+v, want its cleanup generation", w)
	}

	// The part's merge worker, and a resolve worker, which has no part.
	merge := f.session(t, domain.KindWorker)
	old := f.part.State
	f.part.State, f.part.MergeSessionID, f.part.MergeBranch = domain.LadoPartConflict, merge, "lado/task-1/merge-a"
	f.link(t, "lado:lado-queue-1/merge-a/1", domain.LadoExecution{
		SessionID: merge, QueueEntryID: f.part.QueueEntryID, Attempt: 1, Role: domain.LadoRoleMerge, PartID: "a",
		Branch: f.part.MergeBranch, StartSHA: f.part.StartSHA, StartedAt: f.now.Add(time.Minute),
	}, old)
	f.report(t, "r-4", merge, domain.ReportDone, first.Add(3*time.Minute))
	if w, ok = f.finished(t, merge); !ok || w.Role != domain.LadoRoleMerge || w.PartState != domain.LadoPartConflict || w.PartMergeSessionID != merge || w.Resolve {
		t.Fatalf("merge worker = %+v, %v", w, ok)
	}

	rec, _, err := f.s.GetSession(ctx, f.worker)
	if err != nil {
		t.Fatal(err)
	}
	rec.IsTerminated = true
	if err := f.s.UpdateSession(ctx, rec); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.finished(t, f.worker); ok {
		t.Fatal("a terminated worker is a candidate")
	}
	if _, ok, err := f.s.LadoFinishedWorker(ctx, ""); ok || err != nil {
		t.Fatalf("the worker without an id = %v, %v; want none", ok, err)
	}
}

// A resolve worker shows its PR resolve while the resolve names it as its
// newest worker.
func TestLadoFinishedWorkerShowsItsResolve(t *testing.T) {
	s := openLadoVerifyStore(t)
	ctx := context.Background()
	at := ladoVerifyAt
	exec := mustLadoExecution(t, s, "1", at, true)
	mustWriteLadoMergeablePR(t, s, exec.SessionID, 7, domain.PRStateOpen, ladoHead('a'), domain.MergeConflicting, at)
	if _, err := s.UpsertLadoPRResolve(ctx, domain.LadoPRResolve{ExecutionSessionID: exec.SessionID, StartHeadSHA: ladoHead('a'), BaseTipSHA: ladoHead('e'), UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	request, ok, err := s.SetLadoResolveSpawnRequest(ctx, exec.SessionID, at, at.Add(2*time.Minute))
	if err != nil || !ok {
		t.Fatalf("SetLadoResolveSpawnRequest = %v, %v", ok, err)
	}
	worker := mustLadoSession(t, s, "mer", false)
	if err := s.LinkLadoResolveExecution(ctx, request, domain.LadoExecution{
		SessionID: worker.ID, QueueEntryID: exec.QueueEntryID, Attempt: 1, Role: domain.LadoRoleMerge, Branch: "lado/resolve", StartSHA: ladoHead('a'), StartedAt: at,
	}); err != nil {
		t.Fatalf("LinkLadoResolveExecution: %v", err)
	}
	f := &ladoFinishedFixture{s: s, now: at}
	f.report(t, "r-1", worker.ID, domain.ReportDone, at.Add(time.Minute))
	w, ok := f.finished(t, worker.ID)
	if !ok || w.PartID != "" || w.PartState != "" || !w.Resolve || w.ResolveState != domain.LadoResolveResolving || w.ResolveAttempts != 0 {
		t.Fatalf("resolve worker = %+v, %v", w, ok)
	}
	row := mustLadoPRResolve(t, s, exec.SessionID)
	row.State, row.Attempts, row.UpdatedAt = domain.LadoResolveNeedsHuman, 2, at.Add(2*time.Minute)
	if ok, err := s.UpsertLadoPRResolve(ctx, row); !ok || err != nil {
		t.Fatalf("write the resolve = %v, %v", ok, err)
	}
	if w, _ = f.finished(t, worker.ID); w.ResolveState != domain.LadoResolveNeedsHuman || w.ResolveAttempts != 2 {
		t.Fatalf("resolve worker = %+v, want the resolve left to a person", w)
	}
	// The execution's own worker opens the PR: it is no candidate.
	f.report(t, "r-2", exec.SessionID, domain.ReportDone, at.Add(time.Minute))
	if _, ok := f.finished(t, exec.SessionID); ok {
		t.Fatal("the PR's worker is a candidate")
	}
}
