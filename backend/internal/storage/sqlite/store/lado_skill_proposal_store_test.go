package store_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var ladoSkillProposalAt = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func ladoSkillProposalFixture(id, project, target string) domain.LadoSkillProposal {
	return domain.LadoSkillProposal{
		ID:        domain.LadoSkillProposalID(id),
		ProjectID: domain.ProjectID(project),
		RunID:     "run-1",
		Kind:      domain.LadoSkillProposalUpdate,
		TargetKey: target,
		Skill:     strings.TrimPrefix(target, "update:"),
		Title:     "Fix " + target,
		Feature:   "verify",
		Reason:    "three workers found the wrong port",
		Outline:   []string{"the port is 5173"},
		Evidence:  []domain.LadoSkillSignal{{Kind: domain.LadoSkillSignalNote, Ref: "12", Title: "wrong port"}},
		Signals: []domain.LadoSkillSignal{
			{Kind: domain.LadoSkillSignalNote, Ref: "12", Title: "wrong port"},
			{Kind: domain.LadoSkillSignalTask, Ref: "task-1"},
		},
		CreatedAt: ladoSkillProposalAt,
	}
}

func mustCreateLadoSkillProposal(t *testing.T, s *sqlite.Store, p domain.LadoSkillProposal) {
	t.Helper()
	ok, err := s.CreateLadoSkillProposal(context.Background(), p)
	if err != nil || !ok {
		t.Fatalf("CreateLadoSkillProposal %s = %v, %v; want created", p.ID, ok, err)
	}
}

func mustLadoSkillProposal(t *testing.T, s *sqlite.Store, id domain.LadoSkillProposalID) domain.LadoSkillProposal {
	t.Helper()
	p, ok, err := s.LadoSkillProposal(context.Background(), id)
	if err != nil || !ok {
		t.Fatalf("LadoSkillProposal %s = %v, %v", id, ok, err)
	}
	return p
}

// approveLadoSkillProposal moves a pending proposal to approved and filing,
// as the first step of an approval does.
func approveLadoSkillProposal(t *testing.T, s *sqlite.Store, id domain.LadoSkillProposalID, at time.Time) {
	t.Helper()
	moved, err := s.DecideLadoSkillProposal(context.Background(), domain.LadoSkillProposalDecision{
		ID: id, From: domain.LadoSkillProposalPending, To: domain.LadoSkillProposalApproved,
		Filing: domain.LadoSkillProposalFiling, Actor: "developer", At: at,
	})
	if err != nil || !moved {
		t.Fatalf("approve %s = %v, %v", id, moved, err)
	}
}

func ladoSkillProposalIDs(list []domain.LadoSkillProposal) []domain.LadoSkillProposalID {
	ids := make([]domain.LadoSkillProposalID, 0, len(list))
	for _, p := range list {
		ids = append(ids, p.ID)
	}
	return ids
}

func TestLadoSkillProposalSettings(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	got, ok, err := s.LadoSkillProposalSettings(ctx, "mer")
	if err != nil || ok {
		t.Fatalf("settings before save = ok %v, %v; want not saved", ok, err)
	}
	if got != domain.DefaultLadoSkillProposalSettings("mer") || got.Enabled {
		t.Fatalf("settings before save = %+v, want the defaults, off", got)
	}
	want := domain.LadoSkillProposalSettings{
		ProjectID: "mer", Enabled: true, WindowDays: 60, MinTasks: 5, MinReports: 2, MinNotes: 1,
		MaxProposals: 3, IntervalHours: 12, MaxRunsPerDay: 4, MaxInputKiB: 128,
		UpdatedAt: time.Date(2026, 12, 2, 1, 2, 3, 0, time.FixedZone("KST", 9*3600)),
	}
	if err := s.PutLadoSkillProposalSettings(ctx, want); err != nil {
		t.Fatalf("PutLadoSkillProposalSettings: %v", err)
	}
	got, ok, err = s.LadoSkillProposalSettings(ctx, "mer")
	if err != nil || !ok {
		t.Fatalf("settings after save = ok %v, %v", ok, err)
	}
	if !got.UpdatedAt.Equal(want.UpdatedAt) || got.UpdatedAt.Location() != time.UTC {
		t.Fatalf("UpdatedAt = %v, want %v in UTC", got.UpdatedAt, want.UpdatedAt)
	}
	got.UpdatedAt, want.UpdatedAt = time.Time{}, time.Time{}
	if got != want {
		t.Fatalf("settings after save = %+v, want %+v", got, want)
	}
	// A second save replaces the row; another project keeps its defaults.
	want.Enabled, want.MaxRunsPerDay = false, 1
	if err := s.PutLadoSkillProposalSettings(ctx, want); err != nil {
		t.Fatalf("second save: %v", err)
	}
	got, _, _ = s.LadoSkillProposalSettings(ctx, "mer")
	if got.Enabled || got.MaxRunsPerDay != 1 || got.UpdatedAt.IsZero() {
		t.Fatalf("settings after second save = %+v, want off, one run a day and a saved time", got)
	}
	if _, ok, _ := s.LadoSkillProposalSettings(ctx, "other"); ok {
		t.Fatal("another project has settings it never saved")
	}
	bad := want
	bad.MaxRunsPerDay = 7
	if err := s.PutLadoSkillProposalSettings(ctx, bad); !errors.Is(err, domain.ErrLadoSkillProposalSettings) {
		t.Fatalf("save with seven runs a day: %v, want ErrLadoSkillProposalSettings", err)
	}
	got, _, _ = s.LadoSkillProposalSettings(ctx, "mer")
	if got.MaxRunsPerDay != 1 {
		t.Fatalf("a refused save changed the settings: %+v", got)
	}
}

func TestLadoSkillProposalCreateAndRead(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	want := ladoSkillProposalFixture("sp-1", "mer", "update:verify")
	mustCreateLadoSkillProposal(t, s, want)
	got := mustLadoSkillProposal(t, s, "sp-1")
	want.State = domain.LadoSkillProposalPending
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("read back:\n got %+v\nwant %+v", got, want)
	}
	if _, ok, err := s.LadoSkillProposal(ctx, "sp-9"); ok || err != nil {
		t.Fatalf("missing proposal = ok %v, %v; want not found and no error", ok, err)
	}
	// Empty lists are stored as [] and read as nil.
	bare := ladoSkillProposalFixture("sp-2", "mer", "create:docs")
	bare.Kind, bare.Outline, bare.Evidence, bare.Signals = domain.LadoSkillProposalCreate, nil, nil, []domain.LadoSkillSignal{}
	mustCreateLadoSkillProposal(t, s, bare)
	got = mustLadoSkillProposal(t, s, "sp-2")
	if got.Outline != nil || got.Folders != nil || got.Evidence != nil || got.Signals != nil || got.TaskID != "" {
		t.Fatalf("bare proposal = %+v, want nil lists and no task", got)
	}
	for name, p := range map[string]domain.LadoSkillProposal{
		"no id":      func() domain.LadoSkillProposal { p := want; p.ID = ""; return p }(),
		"no project": func() domain.LadoSkillProposal { p := want; p.ID, p.ProjectID = "x1", ""; return p }(),
		"bad kind":   func() domain.LadoSkillProposal { p := want; p.ID, p.Kind = "x2", "delete"; return p }(),
		"no target":  func() domain.LadoSkillProposal { p := want; p.ID, p.TargetKey = "x3", ""; return p }(),
		"no time":    func() domain.LadoSkillProposal { p := want; p.ID, p.CreatedAt = "x4", time.Time{}; return p }(),
		"approved": func() domain.LadoSkillProposal {
			p := want
			p.ID, p.State = "x5", domain.LadoSkillProposalApproved
			return p
		}(),
		"with task": func() domain.LadoSkillProposal { p := want; p.ID, p.TaskID = "x6", "task-1"; return p }(),
		"filing": func() domain.LadoSkillProposal {
			p := want
			p.ID, p.FilingState = "x7", domain.LadoSkillProposalFiling
			return p
		}(),
	} {
		if ok, err := s.CreateLadoSkillProposal(ctx, p); err == nil || ok {
			t.Errorf("create with %s = %v, %v; want refused", name, ok, err)
		}
	}
	list, err := s.ListLadoSkillProposals(ctx, "mer")
	if err != nil || len(list) != 2 {
		t.Fatalf("list after refused creates = %v, %v; want the two proposals", ladoSkillProposalIDs(list), err)
	}
}

// A project holds a target with one pending proposal only; once it is
// decided, a new proposal can take the target again.
func TestLadoSkillProposalPendingTargetOnce(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustCreateLadoSkillProposal(t, s, ladoSkillProposalFixture("sp-1", "mer", "update:verify"))
	ok, err := s.CreateLadoSkillProposal(ctx, ladoSkillProposalFixture("sp-2", "mer", "update:verify"))
	if err != nil || ok {
		t.Fatalf("second pending proposal for the target = %v, %v; want false", ok, err)
	}
	if _, found, _ := s.LadoSkillProposal(ctx, "sp-2"); found {
		t.Fatal("the refused proposal was stored")
	}
	// Another project and another target are free.
	mustCreateLadoSkillProposal(t, s, ladoSkillProposalFixture("sp-3", "other", "update:verify"))
	mustCreateLadoSkillProposal(t, s, ladoSkillProposalFixture("sp-4", "mer", "update:run"))
	moved, err := s.DecideLadoSkillProposal(ctx, domain.LadoSkillProposalDecision{
		ID: "sp-1", From: domain.LadoSkillProposalPending, To: domain.LadoSkillProposalRejected,
		Actor: "developer", Reason: "not now", At: ladoSkillProposalAt.Add(time.Hour),
	})
	if err != nil || !moved {
		t.Fatalf("reject = %v, %v", moved, err)
	}
	mustCreateLadoSkillProposal(t, s, ladoSkillProposalFixture("sp-5", "mer", "update:verify"))
}

// Every decision is a compare-and-swap on the state and the filing state.
func TestLadoSkillProposalDecideCAS(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustCreateLadoSkillProposal(t, s, ladoSkillProposalFixture("sp-1", "mer", "update:verify"))
	decidedAt := time.Date(2026, 12, 3, 10, 0, 0, 0, time.FixedZone("KST", 9*3600))
	// A wrong From or FromFiling, or a missing proposal, moves nothing.
	for name, d := range map[string]domain.LadoSkillProposalDecision{
		"from approved": {ID: "sp-1", From: domain.LadoSkillProposalApproved, To: domain.LadoSkillProposalRejected, Actor: "a", At: decidedAt},
		"from filing": {ID: "sp-1", From: domain.LadoSkillProposalPending, FromFiling: domain.LadoSkillProposalFiling,
			To: domain.LadoSkillProposalRejected, Actor: "a", At: decidedAt},
		"missing": {ID: "sp-9", From: domain.LadoSkillProposalPending, To: domain.LadoSkillProposalRejected, Actor: "a", At: decidedAt},
	} {
		if moved, err := s.DecideLadoSkillProposal(ctx, d); err != nil || moved {
			t.Errorf("decide %s = %v, %v; want false and no error", name, moved, err)
		}
	}
	if p := mustLadoSkillProposal(t, s, "sp-1"); p.State != domain.LadoSkillProposalPending || !p.DecidedAt.IsZero() {
		t.Fatalf("after refused decisions = %+v, want pending", p)
	}
	// Decisions the store refuses before it looks at the row.
	for name, d := range map[string]domain.LadoSkillProposalDecision{
		"no time":         {ID: "sp-1", From: domain.LadoSkillProposalPending, To: domain.LadoSkillProposalRejected, Actor: "a"},
		"no actor":        {ID: "sp-1", From: domain.LadoSkillProposalPending, To: domain.LadoSkillProposalRejected, At: decidedAt},
		"unknown state":   {ID: "sp-1", From: domain.LadoSkillProposalPending, To: "closed", Actor: "a", At: decidedAt},
		"pending, filing": {ID: "sp-1", From: domain.LadoSkillProposalApproved, To: domain.LadoSkillProposalPending, Filing: domain.LadoSkillProposalFiling},
		"long reason": {ID: "sp-1", From: domain.LadoSkillProposalPending, To: domain.LadoSkillProposalRejected, Actor: "a", At: decidedAt,
			Reason: strings.Repeat("가", domain.LadoSkillProposalRejectReasonMax+1)},
	} {
		if moved, err := s.DecideLadoSkillProposal(ctx, d); err == nil || moved {
			t.Errorf("decide %s = %v, %v; want an error", name, moved, err)
		}
	}
	// Approve: pending -> approved, filing.
	approveLadoSkillProposal(t, s, "sp-1", decidedAt)
	p := mustLadoSkillProposal(t, s, "sp-1")
	if p.State != domain.LadoSkillProposalApproved || p.FilingState != domain.LadoSkillProposalFiling ||
		!p.DecidedAt.Equal(decidedAt) || p.DecidedAt.Location() != time.UTC || p.DecidedBy != "developer" {
		t.Fatalf("approved = %+v", p)
	}
	// A second approval of the same pending proposal loses.
	if moved, err := s.DecideLadoSkillProposal(ctx, domain.LadoSkillProposalDecision{
		ID: "sp-1", From: domain.LadoSkillProposalPending, To: domain.LadoSkillProposalApproved,
		Filing: domain.LadoSkillProposalFiling, Actor: "developer", At: decidedAt,
	}); err != nil || moved {
		t.Fatalf("second approval = %v, %v; want false", moved, err)
	}
	// The approval failed before its task existed: back to pending, with the
	// decision cleared.
	moved, err := s.DecideLadoSkillProposal(ctx, domain.LadoSkillProposalDecision{
		ID: "sp-1", From: domain.LadoSkillProposalApproved, FromFiling: domain.LadoSkillProposalFiling,
		To: domain.LadoSkillProposalPending,
	})
	if err != nil || !moved {
		t.Fatalf("back to pending = %v, %v", moved, err)
	}
	p = mustLadoSkillProposal(t, s, "sp-1")
	if p.State != domain.LadoSkillProposalPending || p.FilingState != "" || !p.DecidedAt.IsZero() || p.DecidedBy != "" {
		t.Fatalf("back to pending = %+v, want pending with no decision", p)
	}
	// Reject keeps the reason.
	moved, err = s.DecideLadoSkillProposal(ctx, domain.LadoSkillProposalDecision{
		ID: "sp-1", From: domain.LadoSkillProposalPending, To: domain.LadoSkillProposalRejected,
		Actor: "developer", Reason: "the skill is fine", At: decidedAt,
	})
	if err != nil || !moved {
		t.Fatalf("reject = %v, %v", moved, err)
	}
	p = mustLadoSkillProposal(t, s, "sp-1")
	if p.State != domain.LadoSkillProposalRejected || p.RejectReason != "the skill is fine" || p.FilingState != "" {
		t.Fatalf("rejected = %+v", p)
	}
	// Stale closes a pending proposal too.
	mustCreateLadoSkillProposal(t, s, ladoSkillProposalFixture("sp-2", "mer", "update:verify"))
	if moved, err := s.DecideLadoSkillProposal(ctx, domain.LadoSkillProposalDecision{
		ID: "sp-2", From: domain.LadoSkillProposalPending, To: domain.LadoSkillProposalStale, Actor: "lado", At: decidedAt,
	}); err != nil || !moved {
		t.Fatalf("stale = %v, %v", moved, err)
	}
}

// An interrupted approval is retried (interrupted -> filing) or rejected,
// and a deleted task leaves the proposal without one.
func TestLadoSkillProposalInterruptedApproval(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustCreateLadoSkillProposal(t, s, ladoSkillProposalFixture("sp-1", "mer", "update:verify"))
	mustCreateLadoSkillProposal(t, s, ladoSkillProposalFixture("sp-2", "mer", "update:run"))
	mustCreateLadoSkillProposal(t, s, ladoSkillProposalFixture("sp-3", "mer", "update:docs"))
	approveLadoSkillProposal(t, s, "sp-1", ladoSkillProposalAt)
	approveLadoSkillProposal(t, s, "sp-2", ladoSkillProposalAt)
	// sp-3 stays pending and is not filing, so the restart leaves it.
	n, err := s.InterruptLadoSkillProposalFilings(ctx)
	if err != nil || n != 2 {
		t.Fatalf("InterruptLadoSkillProposalFilings = %d, %v; want 2", n, err)
	}
	for _, id := range []domain.LadoSkillProposalID{"sp-1", "sp-2"} {
		if p := mustLadoSkillProposal(t, s, id); p.FilingState != domain.LadoSkillProposalInterrupted || p.State != domain.LadoSkillProposalApproved {
			t.Fatalf("%s after restart = %+v, want approved and interrupted", id, p)
		}
	}
	if p := mustLadoSkillProposal(t, s, "sp-3"); p.State != domain.LadoSkillProposalPending || p.FilingState != "" {
		t.Fatalf("pending proposal after restart = %+v", p)
	}
	if n, err := s.InterruptLadoSkillProposalFilings(ctx); err != nil || n != 0 {
		t.Fatalf("second InterruptLadoSkillProposalFilings = %d, %v; want 0", n, err)
	}
	// Retry: interrupted -> filing, once.
	if moved, err := s.SetLadoSkillProposalFiling(ctx, "sp-1", domain.LadoSkillProposalInterrupted, domain.LadoSkillProposalFiling, "", ""); err != nil || !moved {
		t.Fatalf("retry = %v, %v", moved, err)
	}
	if moved, err := s.SetLadoSkillProposalFiling(ctx, "sp-1", domain.LadoSkillProposalInterrupted, domain.LadoSkillProposalFiling, "", ""); err != nil || moved {
		t.Fatalf("second retry = %v, %v; want false", moved, err)
	}
	// Reject closes the other one.
	if moved, err := s.DecideLadoSkillProposal(ctx, domain.LadoSkillProposalDecision{
		ID: "sp-2", From: domain.LadoSkillProposalApproved, FromFiling: domain.LadoSkillProposalInterrupted,
		To: domain.LadoSkillProposalRejected, Filing: domain.LadoSkillProposalInterrupted,
		Actor: "developer", Reason: "the issue exists", At: ladoSkillProposalAt.Add(time.Hour),
	}); err != nil || !moved {
		t.Fatalf("reject interrupted = %v, %v", moved, err)
	}
	if p := mustLadoSkillProposal(t, s, "sp-2"); p.State != domain.LadoSkillProposalRejected || p.RejectReason != "the issue exists" {
		t.Fatalf("rejected interrupted = %+v", p)
	}
	// Filing only moves approved proposals, and never to the empty state.
	if moved, err := s.SetLadoSkillProposalFiling(ctx, "sp-3", "", domain.LadoSkillProposalFiling, "", ""); err != nil || moved {
		t.Fatalf("filing a pending proposal = %v, %v; want false", moved, err)
	}
	if moved, err := s.SetLadoSkillProposalFiling(ctx, "sp-1", domain.LadoSkillProposalFiling, "", "", ""); err == nil || moved {
		t.Fatalf("filing to none = %v, %v; want an error", moved, err)
	}
	if moved, err := s.SetLadoSkillProposalFiling(ctx, "sp-9", domain.LadoSkillProposalFiling, domain.LadoSkillProposalFiled, "", ""); err != nil || moved {
		t.Fatalf("filing a missing proposal = %v, %v; want false", moved, err)
	}
}

// An empty TaskID is NULL in the table; a task id survives the round trip,
// and a deleted task reads as an empty one while the proposal stays to
// follow.
func TestLadoSkillProposalTaskNullAndDeletedTask(t *testing.T) {
	ctx := context.Background()
	s, raw := openLadoQueueStore(t)
	mustCreateLadoTask(t, s, pendingLadoTask("task-1"))
	mustCreateLadoSkillProposal(t, s, ladoSkillProposalFixture("sp-1", "mer", "update:verify"))
	approveLadoSkillProposal(t, s, "sp-1", ladoSkillProposalAt)
	var null bool
	if err := raw.QueryRow(`SELECT task_id IS NULL FROM lado_skill_proposals WHERE id = 'sp-1'`).Scan(&null); err != nil || !null {
		t.Fatalf("task_id of a proposal with no task: NULL %v (%v), want NULL", null, err)
	}
	// The tracker did not confirm the issue: unconfirmed with the task.
	if moved, err := s.SetLadoSkillProposalFiling(ctx, "sp-1", domain.LadoSkillProposalFiling, domain.LadoSkillProposalUnconfirmed, "task-1", ""); err != nil || !moved {
		t.Fatalf("unconfirmed = %v, %v", moved, err)
	}
	p := mustLadoSkillProposal(t, s, "sp-1")
	if p.TaskID != "task-1" || p.FilingState != domain.LadoSkillProposalUnconfirmed || p.IssueRef != "" {
		t.Fatalf("unconfirmed = %+v", p)
	}
	follow, err := s.ListLadoSkillProposalsToFollow(ctx)
	if err != nil || !reflect.DeepEqual(ladoSkillProposalIDs(follow), []domain.LadoSkillProposalID{"sp-1"}) {
		t.Fatalf("to follow = %v, %v; want sp-1", ladoSkillProposalIDs(follow), err)
	}
	// The task's own recovery deletes it: the proposal keeps no task and is
	// still to follow, so the loop sees it and moves it to interrupted.
	if err := s.DeletePendingLadoTask(ctx, "task-1"); err != nil {
		t.Fatalf("DeletePendingLadoTask: %v", err)
	}
	p = mustLadoSkillProposal(t, s, "sp-1")
	if p.TaskID != "" || p.FilingState != domain.LadoSkillProposalUnconfirmed || p.State != domain.LadoSkillProposalApproved {
		t.Fatalf("after the task was deleted = %+v, want approved, unconfirmed, no task", p)
	}
	follow, err = s.ListLadoSkillProposalsToFollow(ctx)
	if err != nil || len(follow) != 1 || follow[0].TaskID != "" {
		t.Fatalf("to follow after the task was deleted = %+v, %v", follow, err)
	}
	if moved, err := s.SetLadoSkillProposalFiling(ctx, "sp-1", domain.LadoSkillProposalUnconfirmed, domain.LadoSkillProposalInterrupted, "", ""); err != nil || !moved {
		t.Fatalf("interrupted after delete = %v, %v", moved, err)
	}
	// Writing an empty task over one clears it to NULL as well.
	mustCreateLadoTask(t, s, pendingLadoTask("task-2"))
	if moved, err := s.SetLadoSkillProposalFiling(ctx, "sp-1", domain.LadoSkillProposalInterrupted, domain.LadoSkillProposalFiled, "task-2", "github:acme/demo#7"); err != nil || !moved {
		t.Fatalf("filed = %v, %v", moved, err)
	}
	if p := mustLadoSkillProposal(t, s, "sp-1"); p.TaskID != "task-2" || p.IssueRef != "github:acme/demo#7" {
		t.Fatalf("filed = %+v", p)
	}
	if moved, err := s.SetLadoSkillProposalFiling(ctx, "sp-1", domain.LadoSkillProposalFiled, domain.LadoSkillProposalInterrupted, "", ""); err != nil || !moved {
		t.Fatalf("clear task = %v, %v", moved, err)
	}
	if err := raw.QueryRow(`SELECT task_id IS NULL FROM lado_skill_proposals WHERE id = 'sp-1'`).Scan(&null); err != nil || !null {
		t.Fatalf("task_id after an empty task was written: NULL %v (%v), want NULL", null, err)
	}
	// A task id that names no task breaks the foreign key and moves nothing.
	if moved, err := s.SetLadoSkillProposalFiling(ctx, "sp-1", domain.LadoSkillProposalInterrupted, domain.LadoSkillProposalFiled, "task-9", ""); err == nil || moved {
		t.Fatalf("filed with a missing task = %v, %v; want an error", moved, err)
	}
}

// The proposals to follow are approved, filed or unconfirmed, with no plan
// requested and fewer than six attempts, from every project, oldest first.
func TestLadoSkillProposalsToFollowAndPlan(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	for i, id := range []string{"sp-1", "sp-2", "sp-3", "sp-4", "sp-5", "sp-6"} {
		p := ladoSkillProposalFixture(id, "mer", "update:skill-"+id)
		if id == "sp-6" {
			p.ProjectID = "other"
		}
		p.CreatedAt = ladoSkillProposalAt.Add(time.Duration(i) * time.Minute)
		mustCreateLadoSkillProposal(t, s, p)
	}
	for _, id := range []domain.LadoSkillProposalID{"sp-1", "sp-2", "sp-3", "sp-4", "sp-6"} {
		approveLadoSkillProposal(t, s, id, ladoSkillProposalAt)
	}
	filing := map[domain.LadoSkillProposalID]domain.LadoSkillProposalFilingState{
		"sp-1": domain.LadoSkillProposalFiled,
		"sp-2": domain.LadoSkillProposalUnconfirmed,
		// sp-3 stays filing, the approval in progress.
		"sp-4": domain.LadoSkillProposalFiled,
		"sp-6": domain.LadoSkillProposalFiled,
	}
	for id, to := range filing {
		if moved, err := s.SetLadoSkillProposalFiling(ctx, id, domain.LadoSkillProposalFiling, to, "", ""); err != nil || !moved {
			t.Fatalf("filing %s = %v, %v", id, moved, err)
		}
	}
	// sp-5 stays pending. sp-4 used up its attempts.
	if err := s.SetLadoSkillProposalPlan(ctx, "sp-4", time.Time{}, domain.LadoSkillProposalPlanAttemptsMax, "tracker down"); err != nil {
		t.Fatalf("SetLadoSkillProposalPlan sp-4: %v", err)
	}
	follow, err := s.ListLadoSkillProposalsToFollow(ctx)
	want := []domain.LadoSkillProposalID{"sp-1", "sp-2", "sp-6"}
	if err != nil || !reflect.DeepEqual(ladoSkillProposalIDs(follow), want) {
		t.Fatalf("to follow = %v, %v; want %v", ladoSkillProposalIDs(follow), err, want)
	}
	p := mustLadoSkillProposal(t, s, "sp-4")
	if p.PlanAttempts != domain.LadoSkillProposalPlanAttemptsMax || p.PlanError != "tracker down" || !p.PlanRequestedAt.IsZero() {
		t.Fatalf("sp-4 plan = %+v", p)
	}
	// One failed attempt keeps sp-1 to follow; the request takes it out.
	if err := s.SetLadoSkillProposalPlan(ctx, "sp-1", time.Time{}, 1, "busy"); err != nil {
		t.Fatalf("failed attempt: %v", err)
	}
	if follow, _ := s.ListLadoSkillProposalsToFollow(ctx); len(follow) != 3 {
		t.Fatalf("to follow after one failed attempt = %v", ladoSkillProposalIDs(follow))
	}
	requested := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	if err := s.SetLadoSkillProposalPlan(ctx, "sp-1", requested, 2, ""); err != nil {
		t.Fatalf("plan requested: %v", err)
	}
	p = mustLadoSkillProposal(t, s, "sp-1")
	if !p.PlanRequestedAt.Equal(requested) || p.PlanAttempts != 2 || p.PlanError != "" {
		t.Fatalf("sp-1 plan = %+v", p)
	}
	follow, _ = s.ListLadoSkillProposalsToFollow(ctx)
	if want := []domain.LadoSkillProposalID{"sp-2", "sp-6"}; !reflect.DeepEqual(ladoSkillProposalIDs(follow), want) {
		t.Fatalf("to follow after the request = %v, want %v", ladoSkillProposalIDs(follow), want)
	}
	if err := s.SetLadoSkillProposalPlan(ctx, "sp-9", requested, 1, ""); !errors.Is(err, domain.ErrLadoSkillProposalNotFound) {
		t.Fatalf("plan of a missing proposal: %v, want ErrLadoSkillProposalNotFound", err)
	}
	if err := s.SetLadoSkillProposalPlan(ctx, "sp-2", requested, -1, ""); err == nil {
		t.Fatal("negative attempts were saved")
	}
}

// The list shows pending proposals first, then the latest decided.
func TestListLadoSkillProposalsOrder(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	for i, id := range []string{"sp-1", "sp-2", "sp-3", "sp-4"} {
		p := ladoSkillProposalFixture(id, "mer", "update:skill-"+id)
		p.CreatedAt = ladoSkillProposalAt.Add(time.Duration(i) * time.Minute)
		mustCreateLadoSkillProposal(t, s, p)
	}
	mustCreateLadoSkillProposal(t, s, ladoSkillProposalFixture("sp-9", "other", "update:verify"))
	// sp-1 decided last, sp-3 first; sp-2 and sp-4 stay pending.
	approveLadoSkillProposal(t, s, "sp-3", ladoSkillProposalAt.Add(time.Hour))
	if moved, err := s.DecideLadoSkillProposal(ctx, domain.LadoSkillProposalDecision{
		ID: "sp-1", From: domain.LadoSkillProposalPending, To: domain.LadoSkillProposalRejected,
		Actor: "developer", At: ladoSkillProposalAt.Add(2 * time.Hour),
	}); err != nil || !moved {
		t.Fatalf("reject sp-1 = %v, %v", moved, err)
	}
	list, err := s.ListLadoSkillProposals(ctx, "mer")
	want := []domain.LadoSkillProposalID{"sp-4", "sp-2", "sp-1", "sp-3"}
	if err != nil || !reflect.DeepEqual(ladoSkillProposalIDs(list), want) {
		t.Fatalf("list = %v, %v; want %v", ladoSkillProposalIDs(list), err, want)
	}
	if list, err := s.ListLadoSkillProposals(ctx, "none"); err != nil || len(list) != 0 {
		t.Fatalf("list of a project with none = %v, %v", ladoSkillProposalIDs(list), err)
	}
}

func ladoSkillProposalRunFixture(id, project string, started time.Time) domain.LadoSkillProposalRun {
	return domain.LadoSkillProposalRun{
		ID:        domain.LadoSkillProposalRunID(id),
		ProjectID: domain.ProjectID(project),
		Trigger:   domain.LadoSkillProposalRunSchedule,
		StartedAt: started,
	}
}

func TestLadoSkillProposalRuns(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	started := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	if err := s.CreateLadoSkillProposalRun(ctx, ladoSkillProposalRunFixture("run-1", "mer", started)); err != nil {
		t.Fatalf("CreateLadoSkillProposalRun: %v", err)
	}
	runs, err := s.ListLadoSkillProposalRuns(ctx, "mer", 0)
	if err != nil || len(runs) != 1 || runs[0].State != domain.LadoSkillProposalRunRunning || !runs[0].FinishedAt.IsZero() {
		t.Fatalf("runs after create = %+v, %v; want one running", runs, err)
	}
	finished := domain.LadoSkillProposalRun{
		ID: "run-1", ProjectID: "mer", Trigger: domain.LadoSkillProposalRunSchedule,
		State: domain.LadoSkillProposalRunDone, SignalsSHA256: strings.Repeat("a", 64), Truncated: true,
		Groups: 3, Calls: 2, Proposed: 1, StartedAt: started, FinishedAt: started.Add(time.Minute),
	}
	if err := s.FinishLadoSkillProposalRun(ctx, finished); err != nil {
		t.Fatalf("FinishLadoSkillProposalRun: %v", err)
	}
	runs, _ = s.ListLadoSkillProposalRuns(ctx, "mer", 0)
	if len(runs) != 1 || !reflect.DeepEqual(runs[0], finished) {
		t.Fatalf("finished run = %+v, want %+v", runs, finished)
	}
	// A finished run does not finish again, and a missing one is refused.
	again := finished
	again.State, again.Reason = domain.LadoSkillProposalRunFailed, "late"
	if err := s.FinishLadoSkillProposalRun(ctx, again); err == nil {
		t.Fatal("a finished run finished again")
	}
	missing := finished
	missing.ID = "run-9"
	if err := s.FinishLadoSkillProposalRun(ctx, missing); err == nil {
		t.Fatal("a missing run finished")
	}
	if runs, _ := s.ListLadoSkillProposalRuns(ctx, "mer", 0); !reflect.DeepEqual(runs[0], finished) {
		t.Fatalf("a refused finish changed the run: %+v", runs[0])
	}
	for name, run := range map[string]domain.LadoSkillProposalRun{
		"finish as running": func() domain.LadoSkillProposalRun {
			r := finished
			r.State = domain.LadoSkillProposalRunRunning
			return r
		}(),
		"finish with no time": func() domain.LadoSkillProposalRun {
			r := finished
			r.FinishedAt = time.Time{}
			return r
		}(),
		"a short hash": func() domain.LadoSkillProposalRun { r := finished; r.SignalsSHA256 = "abc"; return r }(),
		"negative calls": func() domain.LadoSkillProposalRun {
			r := finished
			r.Calls = -1
			return r
		}(),
	} {
		if err := s.FinishLadoSkillProposalRun(ctx, run); err == nil {
			t.Errorf("finish with %s was accepted", name)
		}
	}
	for name, run := range map[string]domain.LadoSkillProposalRun{
		"no id":      ladoSkillProposalRunFixture("", "mer", started),
		"no project": ladoSkillProposalRunFixture("run-x", "", started),
		"no time":    ladoSkillProposalRunFixture("run-x", "mer", time.Time{}),
		"an unknown trigger": func() domain.LadoSkillProposalRun {
			r := ladoSkillProposalRunFixture("run-x", "mer", started)
			r.Trigger = "merge"
			return r
		}(),
		"running with a finish": func() domain.LadoSkillProposalRun {
			r := ladoSkillProposalRunFixture("run-x", "mer", started)
			r.FinishedAt = started
			return r
		}(),
		"done with no finish": func() domain.LadoSkillProposalRun {
			r := ladoSkillProposalRunFixture("run-x", "mer", started)
			r.State = domain.LadoSkillProposalRunDone
			return r
		}(),
	} {
		if err := s.CreateLadoSkillProposalRun(ctx, run); err == nil {
			t.Errorf("create with %s was accepted", name)
		}
	}
	// A finished run can be stored as one, as a run that never called the
	// agent is.
	below := ladoSkillProposalRunFixture("run-2", "mer", started.Add(time.Hour))
	below.State, below.Reason, below.FinishedAt = domain.LadoSkillProposalRunNothingToDo, domain.LadoSkillProposalReasonBelowThreshold, started.Add(time.Hour)
	below.Trigger = domain.LadoSkillProposalRunManual
	if err := s.CreateLadoSkillProposalRun(ctx, below); err != nil {
		t.Fatalf("create a finished run: %v", err)
	}
	runs, _ = s.ListLadoSkillProposalRuns(ctx, "mer", 0)
	if got := []domain.LadoSkillProposalRunID{runs[0].ID, runs[1].ID}; !reflect.DeepEqual(got, []domain.LadoSkillProposalRunID{"run-2", "run-1"}) || runs[0] != below {
		t.Fatalf("runs = %+v, want run-2 then run-1", runs)
	}
}

// The runs a restart finds running end as failed and interrupted.
func TestFailInterruptedLadoSkillProposalRuns(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	started := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	for _, run := range []domain.LadoSkillProposalRun{
		ladoSkillProposalRunFixture("run-1", "mer", started),
		ladoSkillProposalRunFixture("run-2", "other", started),
	} {
		if err := s.CreateLadoSkillProposalRun(ctx, run); err != nil {
			t.Fatalf("create %s: %v", run.ID, err)
		}
	}
	done := ladoSkillProposalRunFixture("run-3", "mer", started.Add(-time.Hour))
	done.State, done.Calls, done.FinishedAt = domain.LadoSkillProposalRunDone, 1, started.Add(-time.Minute)
	if err := s.CreateLadoSkillProposalRun(ctx, done); err != nil {
		t.Fatalf("create done run: %v", err)
	}
	if _, err := s.FailInterruptedLadoSkillProposalRuns(ctx, time.Time{}); err == nil {
		t.Fatal("failing runs with no time was accepted")
	}
	at := started.Add(2 * time.Hour)
	n, err := s.FailInterruptedLadoSkillProposalRuns(ctx, at)
	if err != nil || n != 2 {
		t.Fatalf("FailInterruptedLadoSkillProposalRuns = %d, %v; want 2", n, err)
	}
	for _, project := range []domain.ProjectID{"mer", "other"} {
		runs, _ := s.ListLadoSkillProposalRuns(ctx, project, 0)
		r := runs[0]
		if r.State != domain.LadoSkillProposalRunFailed || r.Reason != domain.LadoSkillProposalReasonInterrupted || !r.FinishedAt.Equal(at) {
			t.Fatalf("%s run after restart = %+v, want failed and interrupted at %v", project, r, at)
		}
	}
	runs, _ := s.ListLadoSkillProposalRuns(ctx, "mer", 0)
	if runs[1] != done {
		t.Fatalf("the done run changed: %+v", runs[1])
	}
	if n, err := s.FailInterruptedLadoSkillProposalRuns(ctx, at); err != nil || n != 0 {
		t.Fatalf("second FailInterruptedLadoSkillProposalRuns = %d, %v; want 0", n, err)
	}
}

// The daily count takes the project's runs since a time that called the
// agent; the last judged run is the last done or nothing_to_do run that did.
func TestLadoSkillProposalRunCountAndLastJudged(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	day := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	if _, ok, err := s.LastJudgedLadoSkillProposalRun(ctx, "mer"); ok || err != nil {
		t.Fatalf("last judged with no runs = ok %v, %v", ok, err)
	}
	finishedRun := func(id, project string, started time.Time, state domain.LadoSkillProposalRunState, calls int) domain.LadoSkillProposalRun {
		r := ladoSkillProposalRunFixture(id, project, started)
		r.State, r.Calls, r.FinishedAt = state, calls, started.Add(time.Minute)
		r.SignalsSHA256 = strings.Repeat(id[len(id)-1:], 64)
		return r
	}
	for _, r := range []domain.LadoSkillProposalRun{
		finishedRun("run-1", "mer", day.Add(-time.Hour), domain.LadoSkillProposalRunDone, 1),          // before the day
		finishedRun("run-2", "mer", day, domain.LadoSkillProposalRunNothingToDo, 1),                   // at the start of the day
		finishedRun("run-3", "mer", day.Add(time.Hour), domain.LadoSkillProposalRunNothingToDo, 0),    // no call
		finishedRun("run-4", "mer", day.Add(2*time.Hour), domain.LadoSkillProposalRunFailed, 2),       // failed after calling
		finishedRun("run-5", "other", day.Add(3*time.Hour), domain.LadoSkillProposalRunDone, 2),       // another project
		finishedRun("run-6", "mer", day.Add(-2*time.Hour), domain.LadoSkillProposalRunNothingToDo, 0), // no call, earlier
	} {
		if err := s.CreateLadoSkillProposalRun(ctx, r); err != nil {
			t.Fatalf("create %s: %v", r.ID, err)
		}
	}
	running := ladoSkillProposalRunFixture("run-7", "mer", day.Add(4*time.Hour))
	running.Calls = 1
	if err := s.CreateLadoSkillProposalRun(ctx, running); err != nil {
		t.Fatalf("create running run: %v", err)
	}
	// run-2, run-4 and run-7 called the agent on the day.
	if n, err := s.CountLadoSkillProposalRunsSince(ctx, "mer", day); err != nil || n != 3 {
		t.Fatalf("runs since the day = %d, %v; want 3", n, err)
	}
	// The same time in another zone counts the same runs.
	if n, err := s.CountLadoSkillProposalRunsSince(ctx, "mer", day.In(time.FixedZone("KST", 9*3600))); err != nil || n != 3 {
		t.Fatalf("runs since the day in KST = %d, %v; want 3", n, err)
	}
	if n, err := s.CountLadoSkillProposalRunsSince(ctx, "mer", day.Add(time.Second)); err != nil || n != 2 {
		t.Fatalf("runs since just after the day began = %d, %v; want 2", n, err)
	}
	if n, err := s.CountLadoSkillProposalRunsSince(ctx, "none", day); err != nil || n != 0 {
		t.Fatalf("runs of a project with none = %d, %v", n, err)
	}
	last, ok, err := s.LastJudgedLadoSkillProposalRun(ctx, "mer")
	if err != nil || !ok || last.ID != "run-2" || last.SignalsSHA256 != strings.Repeat("2", 64) {
		t.Fatalf("last judged = %+v, %v, %v; want run-2", last, ok, err)
	}
	if last, ok, _ := s.LastJudgedLadoSkillProposalRun(ctx, "other"); !ok || last.ID != "run-5" {
		t.Fatalf("last judged of other = %+v, %v; want run-5", last, ok)
	}
	// The limit cuts the newest first.
	runs, err := s.ListLadoSkillProposalRuns(ctx, "mer", 2)
	if err != nil || len(runs) != 2 || runs[0].ID != "run-7" || runs[1].ID != "run-4" {
		t.Fatalf("two newest runs = %+v, %v; want run-7, run-4", runs, err)
	}
	for i := 0; i < domain.LadoSkillProposalViewRuns+2; i++ {
		r := finishedRun("run-x"+string(rune('a'+i)), "mer", day.Add(time.Duration(10+i)*time.Hour), domain.LadoSkillProposalRunNothingToDo, 0)
		if err := s.CreateLadoSkillProposalRun(ctx, r); err != nil {
			t.Fatalf("create %s: %v", r.ID, err)
		}
	}
	if runs, _ := s.ListLadoSkillProposalRuns(ctx, "mer", 0); len(runs) != domain.LadoSkillProposalViewRuns {
		t.Fatalf("default limit = %d runs, want %d", len(runs), domain.LadoSkillProposalViewRuns)
	}
}
