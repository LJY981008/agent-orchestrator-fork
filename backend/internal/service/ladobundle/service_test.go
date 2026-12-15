package ladobundle

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/store"
)

const (
	project      domain.ProjectID = "demo"
	orchestrator domain.SessionID = "demo-orchestrator-1"
)

var t0 = time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)

// testStore is AO's store with the fixture's sessions.
type testStore struct {
	*store.Store
	sessions map[domain.SessionID]domain.SessionRecord
}

func (s testStore) GetSession(_ context.Context, id domain.SessionID) (domain.SessionRecord, bool, error) {
	rec, ok := s.sessions[id]
	return rec, ok, nil
}

// fakeTasks stands in for ladotask: a task may be approved while its latest
// revision exists and it is not in blocked; ApprovePlans records its call.
type fakeTasks struct {
	db       *store.Store
	blocked  map[domain.LadoTaskID]error
	changed  map[domain.LadoTaskID]bool
	approved [][]ladotask.BundleApprovalItem
	reads    int
}

func (f *fakeTasks) ApprovePlans(_ context.Context, bundle domain.LadoApprovalBundleID, p domain.ProjectID, items []ladotask.BundleApprovalItem, _ domain.LadoPresenceProof) ([]ladotask.BundleApproval, error) {
	if p != project {
		return nil, fmt.Errorf("project %s", p)
	}
	f.approved = append(f.approved, items)
	out := make([]ladotask.BundleApproval, 0, len(items))
	for _, item := range items {
		out = append(out, ladotask.BundleApproval{RevisionID: item.RevisionID, WaitsFor: item.WaitsFor})
	}
	return out, nil
}

func (f *fakeTasks) Approvability(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, error) {
	task, ok, err := f.db.LadoTask(ctx, id)
	if err != nil || !ok {
		return domain.LadoTask{}, fmt.Errorf("no task %s", id)
	}
	if err := f.blocked[id]; err != nil {
		return task, err
	}
	if task.Plan.Latest.ID == "" {
		return task, apierr.Conflict("LADO_PLAN_NOT_FOUND", "no plan", nil)
	}
	return task, nil
}

func (f *fakeTasks) PlanFacts(context.Context, domain.LadoPlanRevisionID) (domain.LadoPlanRisk, int, error) {
	return domain.LadoPlanRiskHigh, 2, nil
}

func (f *fakeTasks) IssueCheck(_ context.Context, task domain.LadoTask) (ladotask.IssueCheck, error) {
	f.reads++
	if f.changed[task.ID] {
		return ladotask.IssueCheck{SHA256: strings.Repeat("e", 64)}, nil
	}
	return ladotask.IssueCheck{SHA256: task.Plan.ExpectedIssueSHA256()}, nil
}

type fixture struct {
	db    *store.Store
	tasks *fakeTasks
	svc   *Service
	now   time.Time
	ids   map[string]domain.LadoTaskID
	revs  map[string]domain.LadoPlanRevision
}

// newFixture makes tasks A, B and D (issues #101, #102, #104) with a pinned
// revision each, and C (#103) without one.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	db := sqlitetest.MustOpen(t)
	if err := db.UpsertProject(ctx, domain.ProjectRecord{ID: string(project), Path: "/work/demo", RegisteredAt: t0}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SetLadoMode(ctx, project, true, t0); err != nil {
		t.Fatal(err)
	}
	f := &fixture{db: db, now: t0, ids: map[string]domain.LadoTaskID{}, revs: map[string]domain.LadoPlanRevision{}}
	for i, name := range []string{"A", "B", "C", "D"} {
		id := domain.LadoTaskID("lado-task-" + name)
		task := domain.LadoTask{
			ID: id, ProjectID: project, Repo: domain.TrackerRepo{Provider: domain.TrackerProviderGitHub, Native: "acme/demo"},
			IssueRef: domain.IssueID(fmt.Sprintf("github:acme/demo#%d", 101+i)), Agent: "claude-code", CreatedAt: t0, UpdatedAt: t0,
			Issue: domain.LadoObservedIssue{Title: "Task " + name, State: domain.IssueOpen, ObservedAt: t0},
		}
		if _, err := db.CreateLadoTask(ctx, task); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		f.ids[name] = id
		if name == "C" {
			continue
		}
		req, err := db.CreateLadoPlanRequest(ctx, domain.LadoPlanRequest{
			ID: domain.LadoPlanRequestID("req-" + name), TaskID: id, SessionID: orchestrator, IssueSnapshotSHA256: strings.Repeat("1", 64), RequestedAt: t0,
		})
		if err != nil {
			t.Fatal(err)
		}
		rev, _, err := db.PinLadoPlanRevision(ctx, domain.LadoPlanRevision{
			ID: domain.LadoPlanRevisionID("rev-" + name), TaskID: id, RequestID: req.ID, SessionID: orchestrator,
			Path: domain.LadoPlanPath(id), ArtifactVersion: 1, Source: "agent", SHA256: strings.Repeat(strconv.Itoa(i+2), 64),
			BaseRef: "main", BaseSHA: strings.Repeat("c", 40), IssueSnapshotSHA256: strings.Repeat("1", 64), CreatedAt: t0,
		})
		if err != nil {
			t.Fatal(err)
		}
		f.revs[name] = rev
	}
	f.tasks = &fakeTasks{db: db, blocked: map[domain.LadoTaskID]error{}, changed: map[domain.LadoTaskID]bool{}}
	n := 0
	sessions := map[domain.SessionID]domain.SessionRecord{
		orchestrator:           {ID: orchestrator, ProjectID: project, Kind: domain.KindOrchestrator, Mode: domain.SessionModeChat},
		"demo-orchestrator-2":  {ID: "demo-orchestrator-2", ProjectID: project, Kind: domain.KindOrchestrator, Mode: domain.SessionModeTUI},
		"demo-orchestrator-3":  {ID: "demo-orchestrator-3", ProjectID: project, Kind: domain.KindOrchestrator, Mode: domain.SessionModeChat, IsTerminated: true},
		"demo-worker-1":        {ID: "demo-worker-1", ProjectID: project, Kind: domain.KindWorker, Mode: domain.SessionModeChat},
		"other-orchestrator-1": {ID: "other-orchestrator-1", ProjectID: "other", Kind: domain.KindOrchestrator, Mode: domain.SessionModeChat},
	}
	f.svc = New(Deps{
		Store: testStore{Store: db, sessions: sessions}, Tasks: f.tasks,
		Clock: func() time.Time { return f.now },
		NewID: func() string { n++; return strconv.Itoa(n) },
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return f
}

func apiCode(err error) string {
	var apiErr *apierr.Error
	if errors.As(err, &apiErr) {
		return apiErr.Code
	}
	return ""
}

// 제안만으로는 승인·큐 항목이 생기지 않는다.
func TestProposeApprovesNothing(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	view, err := f.svc.Propose(ctx, ProposeInput{SessionID: orchestrator, Stages: [][]string{{"#101", "102"}, {"lado-task-D"}}, Note: "1차 뒤 2차"})
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	b := view.Bundle
	if b.State != domain.LadoApprovalBundleProposed || b.ProjectID != project || b.Note != "1차 뒤 2차" || len(view.Items) != 3 {
		t.Fatalf("bundle = %+v", view)
	}
	for i, want := range []struct {
		name  string
		stage int
	}{{"A", 1}, {"B", 1}, {"D", 2}} {
		item := view.Items[i]
		if item.Item.TaskID != f.ids[want.name] || item.Item.RevisionID != f.revs[want.name].ID || item.Item.Stage != want.stage ||
			item.Item.RevisionSHA256 != f.revs[want.name].SHA256 || !item.Current || !item.Approvable || item.RevisionNumber != 1 ||
			item.Risk != domain.LadoPlanRiskHigh || item.Parts != 2 || item.Title != "Task "+want.name {
			t.Errorf("item %d = %+v", i, item)
		}
	}
	for _, id := range f.ids {
		approvals, err := f.db.ListLadoPlanApprovals(ctx, id)
		if err != nil || len(approvals) != 0 {
			t.Fatalf("approvals of %s = %v, %v; want none", id, approvals, err)
		}
	}
	if queue, err := f.db.ListLadoQueue(ctx, nil); err != nil || len(queue) != 0 {
		t.Fatalf("queue = %v, %v; want empty", queue, err)
	}
	if len(f.tasks.approved) != 0 {
		t.Fatal("proposing called ApprovePlans")
	}

	// A new proposal of the session replaces the open one.
	f.now = f.now.Add(time.Minute)
	again, err := f.svc.Propose(ctx, ProposeInput{SessionID: orchestrator, Stages: [][]string{{"#101"}}})
	if err != nil {
		t.Fatalf("Propose again: %v", err)
	}
	if again.Bundle.SupersededCount != 1 {
		t.Fatalf("superseded count = %d, want 1", again.Bundle.SupersededCount)
	}
	old, err := f.svc.Get(ctx, b.ID)
	if err != nil || old.Bundle.State != domain.LadoApprovalBundleSuperseded || old.Bundle.SupersededBy != again.Bundle.ID || old.Items[0].Approvable {
		t.Fatalf("old bundle = %+v, %v", old.Bundle, err)
	}
	list, err := f.svc.List(ctx, orchestrator)
	if err != nil || len(list) != 1 || list[0].Bundle.ID != again.Bundle.ID {
		t.Fatalf("list = %+v, %v", list, err)
	}
}

func TestProposeChecksTheSessionAndTheTasks(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	stages := [][]string{{"#101"}}
	for name, tc := range map[string]struct {
		in   ProposeInput
		code string
	}{
		"terminal orchestrator": {ProposeInput{SessionID: "demo-orchestrator-2", Stages: stages}, domain.LadoBundleTerminalOrchestrator},
		"ended orchestrator":    {ProposeInput{SessionID: "demo-orchestrator-3", Stages: stages}, domain.LadoBundleNotOrchestrator},
		"worker":                {ProposeInput{SessionID: "demo-worker-1", Stages: stages}, domain.LadoBundleNotOrchestrator},
		"unknown session":       {ProposeInput{SessionID: "nope", Stages: stages}, domain.LadoBundleNotOrchestrator},
		"no stage":              {ProposeInput{SessionID: orchestrator}, domain.LadoBundleEmpty},
		"empty stage":           {ProposeInput{SessionID: orchestrator, Stages: [][]string{{"#101"}, {}}}, domain.LadoBundleStageInvalid},
		"unknown task":          {ProposeInput{SessionID: orchestrator, Stages: [][]string{{"#999"}}}, domain.LadoBundleTaskNotFound},
		"bad ref":               {ProposeInput{SessionID: orchestrator, Stages: [][]string{{"login"}}}, domain.LadoBundleInvalid},
		"twice":                 {ProposeInput{SessionID: orchestrator, Stages: [][]string{{"#101"}, {"#101"}}}, domain.LadoBundleDuplicateTask},
		"no plan":               {ProposeInput{SessionID: orchestrator, Stages: [][]string{{"#103"}}}, domain.LadoBundleTaskNotApprovable},
		"after in the bundle":   {ProposeInput{SessionID: orchestrator, Stages: stages, After: []string{"#101"}}, domain.LadoBundleInvalid},
		"long note":             {ProposeInput{SessionID: orchestrator, Stages: stages, Note: strings.Repeat("가", domain.LadoApprovalBundleMaxNoteRunes+1)}, domain.LadoBundleNoteTooLong},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := f.svc.Propose(ctx, tc.in); apiCode(err) != tc.code {
				t.Fatalf("Propose = %v, want %s", err, tc.code)
			}
		})
	}
	// A project not in LADO mode.
	if _, err := f.db.SetLadoMode(ctx, project, false, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Propose(ctx, ProposeInput{SessionID: orchestrator, Stages: stages}); apiCode(err) != domain.LadoBundleNotLadoProject {
		t.Fatalf("Propose in a project without LADO mode = %v", err)
	}
	if list, _ := f.svc.List(ctx, orchestrator); len(list) != 0 {
		t.Fatalf("refused proposals were kept: %+v", list)
	}
}

func choice(rev domain.LadoPlanRevision, stage int) Choice {
	return Choice{RevisionID: rev.ID, SHA256: rev.SHA256, PolicySHA256: strings.Repeat("a", 64), Stage: stage}
}

// 1단계 #A 를 선택에서 빼고 2단계 #D 만 승인하면 #D 의 대기에 #A 가 남는다.
// dropWaits 에 #A 를 넣었을 때만 대기가 비어 있다.
func TestApproveKeepsTheWaitsOfItemsLeftOut(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	view, err := f.svc.Propose(ctx, ProposeInput{SessionID: orchestrator, Stages: [][]string{{"#101"}, {"#104"}}, After: []string{"#102"}})
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	if _, _, err := f.svc.Approve(ctx, ApproveInput{BundleID: view.Bundle.ID, Items: []Choice{choice(f.revs["D"], 2)}}); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	got := f.tasks.approved[0]
	if len(got) != 1 || got[0].RevisionID != f.revs["D"].ID || got[0].Position != 1 || got[0].Stage != 2 ||
		!slices.Equal(got[0].WaitsFor, []domain.LadoTaskID{f.ids["B"], f.ids["A"]}) {
		t.Fatalf("approved = %+v, want D waiting for the after task B and the left-out A", got)
	}

	// Only releasing both waits empties them.
	f2 := newFixture(t)
	view, _ = f2.svc.Propose(ctx, ProposeInput{SessionID: orchestrator, Stages: [][]string{{"#101"}, {"#104"}}})
	if _, _, err := f2.svc.Approve(ctx, ApproveInput{BundleID: view.Bundle.ID, Items: []Choice{choice(f2.revs["D"], 2)}, DropWaits: []domain.LadoTaskID{f2.ids["A"]}}); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if waits := f2.tasks.approved[0][0].WaitsFor; len(waits) != 0 {
		t.Fatalf("waits after releasing A = %v, want none", waits)
	}
}

func TestApproveRefusesWhatTheBundleDoesNotName(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	view, err := f.svc.Propose(ctx, ProposeInput{SessionID: orchestrator, Stages: [][]string{{"#101"}, {"#104"}}})
	if err != nil {
		t.Fatal(err)
	}
	id := view.Bundle.ID
	for name, tc := range map[string]struct {
		in   ApproveInput
		code string
	}{
		"another revision": {ApproveInput{BundleID: id, Items: []Choice{choice(f.revs["B"], 1)}}, domain.LadoBundleItemUnknown},
		"an item twice":    {ApproveInput{BundleID: id, Items: []Choice{choice(f.revs["A"], 1), choice(f.revs["A"], 1)}}, domain.LadoBundleItemUnknown},
		"stage zero":       {ApproveInput{BundleID: id, Items: []Choice{choice(f.revs["A"], 0)}}, domain.LadoBundleStageInvalid},
		"an unknown wait":  {ApproveInput{BundleID: id, Items: []Choice{choice(f.revs["D"], 2)}, DropWaits: []domain.LadoTaskID{f.ids["B"]}}, domain.LadoBundleWaitUnknown},
		"nothing":          {ApproveInput{BundleID: id}, domain.LadoBundleEmpty},
		"unknown bundle":   {ApproveInput{BundleID: "nope", Items: []Choice{choice(f.revs["A"], 1)}}, domain.LadoBundleNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := f.svc.Approve(ctx, tc.in); apiCode(err) != tc.code {
				t.Fatalf("Approve = %v, want %s", err, tc.code)
			}
		})
	}
	if len(f.tasks.approved) != 0 {
		t.Fatalf("a refused approval reached ApprovePlans: %+v", f.tasks.approved)
	}

	dismissed, err := f.svc.Dismiss(ctx, id)
	if err != nil || dismissed.Bundle.State != domain.LadoApprovalBundleDismissed {
		t.Fatalf("Dismiss = %+v, %v", dismissed.Bundle, err)
	}
	if _, _, err := f.svc.Approve(ctx, ApproveInput{BundleID: id, Items: []Choice{choice(f.revs["A"], 1)}}); apiCode(err) != domain.LadoBundleNotProposed {
		t.Fatalf("approving a dismissed bundle = %v", err)
	}
	if _, err := f.svc.Dismiss(ctx, id); apiCode(err) != domain.LadoBundleNotProposed {
		t.Fatalf("dismissing again = %v", err)
	}
}

func TestViewShowsChangedIssuesAndItemsThatCannotBeApproved(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.tasks.changed[f.ids["A"]] = true
	view, err := f.svc.Propose(ctx, ProposeInput{SessionID: orchestrator, Stages: [][]string{{"#101", "#102"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !view.Items[0].IssueChanged || view.Items[1].IssueChanged {
		t.Fatalf("issue changed = %v, %v; want A only", view.Items[0].IssueChanged, view.Items[1].IssueChanged)
	}
	// B becomes queued elsewhere: not approvable, still current.
	f.tasks.blocked[f.ids["B"]] = apierr.Conflict("LADO_TASK_ALREADY_QUEUED", "queued", nil)
	reads := f.tasks.reads
	got, err := f.svc.Get(ctx, view.Bundle.ID)
	if err != nil || got.Items[1].Approvable || !got.Items[1].Current {
		t.Fatalf("B = %+v, %v", got.Items[1], err)
	}
	if f.tasks.reads != reads {
		t.Fatalf("the card read the tracker again within a minute: %d reads, want %d", f.tasks.reads, reads)
	}
}
