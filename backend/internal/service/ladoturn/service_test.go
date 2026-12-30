package ladoturn_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoask"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoturn"
)

var turnNow = time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)

type fakeStore struct {
	projects []domain.ProjectID
	records  map[domain.ProjectID]domain.ProjectRecord
	parts    map[domain.LadoQueueEntryID][]domain.LadoTaskPart
	bundles  map[domain.ProjectID][]domain.LadoApprovalBundle
	verified map[domain.SessionID]time.Time
	dbTimes  map[domain.ProjectID]map[domain.SessionID]time.Time
}

func (f *fakeStore) ListLadoModeProjectIDs(context.Context) ([]domain.ProjectID, error) {
	return f.projects, nil
}

func (f *fakeStore) LadoProjectSettings(_ context.Context, id domain.ProjectID) (domain.LadoProjectSettings, error) {
	return domain.LadoProjectSettings{ProjectID: id, LadoMode: slices.Contains(f.projects, id)}, nil
}

func (f *fakeStore) GetProject(_ context.Context, id string) (domain.ProjectRecord, bool, error) {
	record, ok := f.records[domain.ProjectID(id)]
	return record, ok, nil
}

func (f *fakeStore) LadoTaskPartsForEntries(_ context.Context, ids []domain.LadoQueueEntryID) (map[domain.LadoQueueEntryID][]domain.LadoTaskPart, error) {
	out := map[domain.LadoQueueEntryID][]domain.LadoTaskPart{}
	for _, id := range ids {
		out[id] = f.parts[id]
	}
	return out, nil
}

func (f *fakeStore) ListOpenLadoApprovalBundlesByProject(_ context.Context, id domain.ProjectID) ([]domain.LadoApprovalBundle, error) {
	return f.bundles[id], nil
}

func (f *fakeStore) LadoVerifiedAt(_ context.Context, ids []domain.SessionID) (map[domain.SessionID]time.Time, error) {
	out := map[domain.SessionID]time.Time{}
	for _, id := range ids {
		if at, ok := f.verified[id]; ok {
			out[id] = at
		}
	}
	return out, nil
}

func (f *fakeStore) LadoOpenDBChangeRunTimes(_ context.Context, id domain.ProjectID) (map[domain.SessionID]time.Time, error) {
	return f.dbTimes[id], nil
}

func (f *fakeStore) RecordLadoMyTurnHandled(context.Context, domain.LadoMyTurnHandled, time.Time) (bool, error) {
	return true, nil
}

type fakeTasks map[domain.ProjectID][]domain.LadoTask

func (f fakeTasks) List(_ context.Context, id domain.ProjectID, _ bool) ([]domain.LadoTask, error) {
	tasks, ok := f[id]
	if !ok {
		return nil, errors.New("tasks unreadable")
	}
	return tasks, nil
}

type fakeAsks map[domain.ProjectID]ladoask.View

func (f fakeAsks) List(_ context.Context, id domain.ProjectID) (ladoask.View, error) {
	return f[id], nil
}

type fakeDB map[domain.ProjectID][]domain.LadoDBChangeSummary

func (f fakeDB) ProjectDBChanges(_ context.Context, id domain.ProjectID) ([]domain.LadoDBChangeSummary, error) {
	return f[id], nil
}

type fakeMerge map[domain.SessionID]domain.LadoMergeVerdict

func (f fakeMerge) Verdicts(_ context.Context, ids []domain.SessionID) (map[domain.SessionID]domain.LadoMergeVerdict, error) {
	out := map[domain.SessionID]domain.LadoMergeVerdict{}
	for _, id := range ids {
		if v, ok := f[id]; ok {
			out[id] = v
		}
	}
	return out, nil
}

func plannedTask(id domain.LadoTaskID, project domain.ProjectID, rev domain.LadoPlanRevisionID, created time.Time) domain.LadoTask {
	return domain.LadoTask{
		ID: id, ProjectID: project, IssueRef: "github:acme/demo#12", Issue: domain.LadoObservedIssue{Title: "title " + string(id)},
		UpdatedAt: turnNow.Add(-time.Minute),
		Plan:      domain.LadoTaskPlan{Latest: domain.LadoPlanRevision{ID: rev, CreatedAt: created}},
	}
}

func entryTask(id domain.LadoTaskID, project domain.ProjectID, updated time.Time, set func(*domain.LadoQueueEntry)) domain.LadoTask {
	approval := domain.LadoPlanApprovalID("approval-" + string(id))
	rev := domain.LadoPlanRevisionID("rev-" + string(id))
	task := domain.LadoTask{
		ID: id, ProjectID: project, IssueRef: "github:acme/demo#7", Issue: domain.LadoObservedIssue{Title: "title " + string(id)},
		UpdatedAt: updated,
		Plan: domain.LadoTaskPlan{
			Latest:   domain.LadoPlanRevision{ID: rev, SHA256: "plan"},
			Approval: domain.LadoPlanApproval{ID: approval, RevisionID: rev, SHA256: "plan"},
		},
		Queue: domain.LadoQueueEntry{ID: domain.LadoQueueEntryID("entry-" + string(id)), PlanApprovalID: approval},
	}
	set(&task.Queue)
	return task
}

func execTask(id domain.LadoTaskID, project domain.ProjectID, updated time.Time, set func(*domain.LadoExecution)) domain.LadoTask {
	session := domain.SessionID("worker-" + string(id))
	task := entryTask(id, project, updated, func(e *domain.LadoQueueEntry) { e.DispatchedSessionID = session })
	task.Execution = domain.LadoExecution{
		SessionID: session, TaskID: id, PlanApprovalID: task.Plan.Approval.ID, SessionActivity: domain.ActivityActive,
	}
	set(&task.Execution)
	return task
}

func openPR(e *domain.LadoExecution) {
	e.PR = domain.LadoExecutionPR{URL: "https://example.test/pr/" + string(e.SessionID), HeadSHA: "head-1"}
}

func verified(outcome domain.LadoVerifyOutcome, reason string) func(*domain.LadoExecution) {
	return func(e *domain.LadoExecution) {
		openPR(e)
		e.Verification = domain.LadoExecutionVerification{HeadSHA: "head-1", Outcome: outcome, Reason: reason}
	}
}

func approvedHead(e *domain.LadoExecution) {
	openPR(e)
	e.Integration.HeadApproved = true
}

func ask(project domain.ProjectID, session domain.SessionID, task domain.LadoTaskID, kind domain.LadoAskKind, key string, at time.Time) domain.LadoAsk {
	return domain.LadoAsk{Key: key, Kind: kind, ProjectID: project, SessionID: session, TaskID: task, Issue: 7, Question: "q", FirstAskedAt: at}
}

func TestMyTurnListsDeveloperDecisionsAcrossProjects(t *testing.T) {
	h := func(n int) time.Time { return turnNow.Add(-time.Duration(n) * time.Hour) }
	alpha := []domain.LadoTask{
		plannedTask("a-plan", "alpha", "rev-a-plan", h(5)),
		execTask("a-integration", "alpha", h(1), verified(domain.LadoVerifyPass, "")),
		execTask("a-running", "alpha", h(9), func(*domain.LadoExecution) {}),
		execTask("a-ci", "alpha", h(9), verified(domain.LadoVerifyWait, domain.LadoCodeChecksPending)),
		execTask("a-review", "alpha", h(9), verified(domain.LadoVerifyWait, domain.LadoCodeReviewPending)),
		entryTask("a-other", "alpha", h(9), func(e *domain.LadoQueueEntry) {
			e.WaitingReason, e.WaitingDetail = domain.LadoWaitingPathsOverlap, "#3"
		}),
		entryTask("a-limit", "alpha", h(9), func(e *domain.LadoQueueEntry) { e.WaitingReason = domain.LadoWaitingAccountLimited }),
		entryTask("a-queued", "alpha", h(9), func(*domain.LadoQueueEntry) {}),
		execTask("a-asking", "alpha", h(9), func(*domain.LadoExecution) {}),
		execTask("a-db", "alpha", h(9), approvedHead),
	}
	beta := []domain.LadoTask{
		plannedTask("b-bundled", "beta", "rev-b-bundled", h(8)),
		execTask("b-merge", "beta", h(2), approvedHead),
		execTask("b-approval", "beta", h(9), func(*domain.LadoExecution) {}),
	}
	store := &fakeStore{
		projects: []domain.ProjectID{"alpha", "beta", "gamma"},
		records: map[domain.ProjectID]domain.ProjectRecord{
			"alpha": {ID: "alpha", DisplayName: "Alpha"}, "beta": {ID: "beta", DisplayName: "Beta"}, "gamma": {ID: "gamma", DisplayName: "Gamma"},
		},
		bundles: map[domain.ProjectID][]domain.LadoApprovalBundle{"beta": {{
			ID: "bundle-1", ProjectID: "beta", OrchestratorSessionID: "orch-beta", Note: "two plans", CreatedAt: h(7),
			Items: []domain.LadoApprovalBundleItem{{TaskID: "b-bundled", RevisionID: "rev-b-bundled"}},
		}}},
		verified: map[domain.SessionID]time.Time{"worker-a-integration": h(4)},
		dbTimes:  map[domain.ProjectID]map[domain.SessionID]time.Time{"alpha": {"worker-a-db": h(6)}},
	}
	tasks := fakeTasks{"alpha": alpha, "beta": beta}
	asks := fakeAsks{
		"alpha": {LadoMode: true, Open: []domain.LadoAsk{ask("alpha", "worker-a-asking", "a-asking", domain.LadoAskNeedsInput, "ni:1", h(3))}},
		"beta": {LadoMode: true,
			Open:        []domain.LadoAsk{ask("beta", "worker-b-approval", "b-approval", domain.LadoAskChatApproval, "chat:1", h(10))},
			NonBlocking: []domain.LadoAsk{ask("beta", "worker-b-merge", "b-merge", domain.LadoAskReportQuestion, "rq:1", h(20))}},
	}
	db := fakeDB{"alpha": {{TaskID: "a-db", SessionID: "worker-a-db", State: domain.LadoDBChangeBoardMergedUnapplied}}}
	merge := fakeMerge{"worker-b-merge": {Ready: true, State: domain.LadoTaskIntegrating}, "worker-a-db": {State: domain.LadoTaskIntegrating}}
	svc := ladoturn.New(ladoturn.Deps{
		Store: store, Tasks: tasks, Asks: asks, DBChanges: db, Merge: merge,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return turnNow },
	})

	got, err := svc.MyTurn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, item := range got.Items {
		ids = append(ids, item.ID())
	}
	want := []string{
		"ask:beta:chat:1",
		"plan_bundle:beta:bundle-1",
		"db_change:alpha:worker-a-db",
		"plan_approval:alpha:rev-a-plan",
		"integration_approval:alpha:worker-a-integration",
		"ask:alpha:ni:1",
		"merge:beta:worker-b-merge",
		"ask:beta:rq:1",
	}
	if !slices.Equal(ids, want) {
		t.Fatalf("items = %v\nwant    %v", ids, want)
	}
	if len(got.FailedProjects) != 1 || got.FailedProjects[0] != (ladoturn.Project{ID: "gamma", Name: "Gamma"}) {
		t.Fatalf("failed projects = %+v, want gamma", got.FailedProjects)
	}
	if last := got.Items[len(got.Items)-1]; last.Blocking || last.Ask == nil || last.Ask.Key != "rq:1" {
		t.Fatalf("non-blocking question = %+v, want last and not blocking", last)
	}
	if bundle := got.Items[1]; bundle.BundleID != "bundle-1" || bundle.OrchestratorSessionID != "orch-beta" || bundle.Turn.Unblock != domain.LadoUnblockApprovePlan {
		t.Fatalf("bundle row = %+v", bundle)
	}

	listed := map[domain.ProjectID]map[domain.LadoTaskID]domain.LadoTaskTurn{}
	for project, ts := range tasks {
		turns, err := svc.TaskTurns(context.Background(), project, ts)
		if err != nil {
			t.Fatal(err)
		}
		listed[project] = turns
	}
	waits := map[string]time.Time{
		"db_change:alpha:worker-a-db":                     h(6),
		"plan_approval:alpha:rev-a-plan":                  h(5),
		"integration_approval:alpha:worker-a-integration": h(4),
		"merge:beta:worker-b-merge":                       h(1).Add(-time.Hour),
	}
	for _, item := range got.Items {
		if item.Kind == domain.LadoMyTurnAsk || item.Kind == domain.LadoMyTurnPlanBundle {
			continue
		}
		if item.Turn != listed[item.ProjectID][item.TaskID] || item.Turn.Owner != domain.LadoTurnDeveloper {
			t.Fatalf("%s turn = %+v, task list turn %+v", item.ID(), item.Turn, listed[item.ProjectID][item.TaskID])
		}
		if !item.WaitingSince.Equal(waits[item.ID()]) {
			t.Fatalf("%s waiting since %s, want %s", item.ID(), item.WaitingSince, waits[item.ID()])
		}
	}
	for id, owner := range map[domain.LadoTaskID]domain.LadoTurnOwner{
		"a-running": domain.LadoTurnWorker, "a-ci": domain.LadoTurnCI, "a-review": domain.LadoTurnReview,
		"a-other": domain.LadoTurnOtherTask, "a-limit": domain.LadoTurnAccountLimit, "a-queued": domain.LadoTurnLADO,
	} {
		if got := listed["alpha"][id].Owner; got != owner {
			t.Fatalf("%s owner = %q, want %q", id, got, owner)
		}
	}
	if turn := listed["alpha"]["a-asking"]; turn.Reason != domain.LadoTurnAskOpen || turn.Owner != domain.LadoTurnDeveloper {
		t.Fatalf("asking task turn = %+v, want the developer's ask_open", turn)
	}
}
