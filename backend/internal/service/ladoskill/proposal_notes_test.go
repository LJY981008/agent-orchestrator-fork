package ladoskill_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoskill"
)

// countingCreate is a create callback that returns task and err and counts
// its calls.
type countingCreate struct {
	calls int
	task  domain.LadoTask
	err   error
}

func (c *countingCreate) create(context.Context) (domain.LadoTask, error) {
	c.calls++
	return c.task, c.err
}

// openIDs are the ids of the card's open notes, oldest first.
func (f *fixture) openIDs() []domain.LadoSkillNoteID {
	f.t.Helper()
	var ids []domain.LadoSkillNoteID
	for _, n := range f.card().Open {
		ids = append(ids, n.ID)
	}
	return ids
}

// The proposal's notes go to its task; the project's other open notes stay
// open, the upkeep card shows the task, and the upkeep button and a second
// proposal are refused while it holds them. Its cancellation opens them
// again, like an upkeep task's.
func TestCreateFromNotesAssignsTheNotes(t *testing.T) {
	f := newFixture(t)
	src := f.addTask("src")
	a := f.addExec(src, "a", domain.LadoRoleSingle, "")
	f.openNotes(a.SessionID, src.ID, "verify", "one", "two", "three")
	ids := f.openIDs()

	task := domain.LadoTask{ID: domain.LadoTaskID(f.id("proposal")), ProjectID: f.project}
	f.store.tasks[task.ID] = task
	c := &countingCreate{task: task}
	got, err := f.svc.CreateFromNotes(f.ctx, f.project, []domain.LadoSkillNoteID{ids[0], ids[1], ids[0]}, c.create)
	if err != nil || got.ID != task.ID || c.calls != 1 {
		t.Fatalf("CreateFromNotes = %+v, %v; calls = %d", got, err, c.calls)
	}
	view := f.card()
	if view.UpkeepTaskID != task.ID || len(view.Open) != 1 || view.Open[0].ID != ids[2] {
		t.Fatalf("card = %+v, want the third note open and the task holding two", view)
	}
	if _, err := f.svc.CreateSkillUpkeep(f.ctx, f.project, ""); !errors.Is(err, domain.ErrLadoSkillUpkeepOpen) {
		t.Fatalf("upkeep while the proposal's task holds notes: %v", err)
	}
	again := &countingCreate{task: task}
	if _, err := f.svc.CreateFromNotes(f.ctx, f.project, []domain.LadoSkillNoteID{ids[2]}, again.create); !errors.Is(err, domain.ErrLadoSkillUpkeepOpen) || again.calls != 0 {
		t.Fatalf("second proposal: %v, calls = %d; want ErrLadoSkillUpkeepOpen and no create", err, again.calls)
	}

	f.setTask(task.ID, func(t *domain.LadoTask) { t.CancelledAt = now })
	f.scan()
	if view := f.card(); len(view.Open) != 3 || view.UpkeepTaskID != "" {
		t.Fatalf("card after the cancellation = %+v", view)
	}
}

// No create runs for no notes, for a note that is not open, for another
// project's note, or while an upkeep task holds notes.
func TestCreateFromNotesRefusesWithoutCreating(t *testing.T) {
	f := newFixture(t)
	src := f.addTask("src")
	a := f.addExec(src, "a", domain.LadoRoleSingle, "")
	f.openNotes(a.SessionID, src.ID, "verify", "one", "two")
	ids := f.openIDs()
	c := &countingCreate{task: domain.LadoTask{ID: domain.LadoTaskID(f.id("never"))}}

	if _, err := f.svc.CreateFromNotes(f.ctx, f.project, nil, c.create); err == nil {
		t.Fatal("no notes: no error")
	}
	if err := f.svc.DismissSkillNote(f.ctx, f.project, ids[1]); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateFromNotes(f.ctx, f.project, ids, c.create); !errors.Is(err, ladoskill.ErrNotesChanged) {
		t.Fatalf("a dismissed note: %v, want ErrNotesChanged", err)
	}
	if _, err := f.svc.CreateFromNotes(f.ctx, f.project, []domain.LadoSkillNoteID{ids[0] + 100000}, c.create); !errors.Is(err, ladoskill.ErrNotesChanged) {
		t.Fatalf("an unknown note: %v, want ErrNotesChanged", err)
	}
	if _, err := f.svc.CreateFromNotes(f.ctx, "another-project", []domain.LadoSkillNoteID{ids[0]}, c.create); !errors.Is(err, ladoskill.ErrNotesChanged) {
		t.Fatalf("another project's note: %v, want ErrNotesChanged", err)
	}

	upkeep := domain.LadoTask{ID: domain.LadoTaskID(f.id("upkeep")), ProjectID: f.project}
	f.store.tasks[upkeep.ID] = upkeep
	f.upkeep.task = upkeep
	f.openNotes(f.addExec(src, "b", domain.LadoRoleSingle, "").SessionID, src.ID, "design", "x")
	if _, err := f.svc.CreateSkillUpkeep(f.ctx, f.project, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateFromNotes(f.ctx, f.project, []domain.LadoSkillNoteID{ids[0]}, c.create); !errors.Is(err, domain.ErrLadoSkillUpkeepOpen) {
		t.Fatalf("an open upkeep task: %v, want ErrLadoSkillUpkeepOpen", err)
	}
	if c.calls != 0 {
		t.Fatalf("create ran %d times", c.calls)
	}
}

// A pending task that comes back with the error still takes the notes, so a
// retry finds them assigned; a failure without a task leaves them open.
func TestCreateFromNotesPendingTaskTakesTheNotes(t *testing.T) {
	f := newFixture(t)
	src := f.addTask("src")
	a := f.addExec(src, "a", domain.LadoRoleSingle, "")
	f.openNotes(a.SessionID, src.ID, "verify", "one")
	ids := f.openIDs()

	failed := &countingCreate{err: errors.New("tracker refused")}
	if _, err := f.svc.CreateFromNotes(f.ctx, f.project, ids, failed.create); err == nil || err.Error() != "tracker refused" {
		t.Fatalf("failure without a task: %v", err)
	}
	if view := f.card(); len(view.Open) != 1 {
		t.Fatalf("card after the failure = %+v, want the note open", view)
	}
	noTask := &countingCreate{}
	if _, err := f.svc.CreateFromNotes(f.ctx, f.project, ids, noTask.create); err == nil {
		t.Fatal("no task and no error: no error")
	}

	pending := domain.LadoTask{ID: domain.LadoTaskID(f.id("pending")), ProjectID: f.project}
	f.store.tasks[pending.ID] = pending
	unconfirmed := errors.New("LADO_ISSUE_CREATE_UNCONFIRMED")
	c := &countingCreate{task: pending, err: unconfirmed}
	got, err := f.svc.CreateFromNotes(f.ctx, f.project, ids, c.create)
	if !errors.Is(err, unconfirmed) || got.ID != pending.ID {
		t.Fatalf("pending task = %+v, %v; want the task with its error", got, err)
	}
	if view := f.card(); view.UpkeepTaskID != pending.ID || len(view.Open) != 0 {
		t.Fatalf("card = %+v, want the note on the pending task", view)
	}
}

// The proposal and the upkeep button take the same project lock: an upkeep
// request made while a proposal's create runs waits for it and then finds
// the notes assigned.
func TestCreateFromNotesHoldsTheUpkeepLock(t *testing.T) {
	f := newFixture(t)
	src := f.addTask("src")
	a := f.addExec(src, "a", domain.LadoRoleSingle, "")
	f.openNotes(a.SessionID, src.ID, "verify", "one")
	ids := f.openIDs()
	task := domain.LadoTask{ID: domain.LadoTaskID(f.id("proposal")), ProjectID: f.project}
	f.store.tasks[task.ID] = task
	f.upkeep.task = domain.LadoTask{ID: domain.LadoTaskID(f.id("upkeep")), ProjectID: f.project}

	entered, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := f.svc.CreateFromNotes(f.ctx, f.project, ids, func(context.Context) (domain.LadoTask, error) {
			close(entered)
			<-release
			return task, nil
		})
		done <- err
	}()
	<-entered
	upkeepErr := make(chan error, 1)
	go func() {
		_, err := f.svc.CreateSkillUpkeep(f.ctx, f.project, "")
		upkeepErr <- err
	}()
	select {
	case err := <-upkeepErr:
		t.Fatalf("the upkeep request did not wait for the proposal: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := <-upkeepErr; !errors.Is(err, domain.ErrLadoSkillUpkeepOpen) {
		t.Fatalf("upkeep after the proposal: %v, want ErrLadoSkillUpkeepOpen", err)
	}
	if len(f.upkeep.inputs) != 0 {
		t.Fatalf("the upkeep task was created: %+v", f.upkeep.inputs)
	}
}
