package ladotask

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// approveAs makes task the fixture's task, pins a plan naming paths for it
// and approves it.
func (pf *planFixture) approveAs(t *testing.T, task domain.LadoTask, paths ...string) domain.LadoPlanRevision {
	t.Helper()
	pf.task = task
	rev := pf.pinLegacy(t, pf.workerPlan("issue", "", paths...))
	if !rev.Valid() {
		t.Fatalf("revision of %s = %+v, want a valid plan", task.ID, rev)
	}
	if _, err := pf.svc.ApprovePlan(context.Background(), rev.ID, rev.SHA256, policyA, pf.proof(rev.ID)); err != nil {
		t.Fatalf("ApprovePlan %s: %v", task.ID, err)
	}
	return rev
}

func (pf *planFixture) newTask(t *testing.T, text string) domain.LadoTask {
	t.Helper()
	task, err := pf.svc.Create(context.Background(), CreateInput{ProjectID: "demo", Text: text})
	if err != nil {
		t.Fatalf("Create %q: %v", text, err)
	}
	return task
}

// A critic's first message lists the project's approved, unfinished tasks:
// an open pull request when the task has one, its approved plan as a file in
// the request folder when it has none, and its migration reservations. It
// asks for name clashes as P1 and keeps a shared sequential track a
// reference (#128).
func TestCriticMessageListsTheProjectsOpenTasks(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()
	const track = "backend/internal/storage/sqlite/migrations_lado"

	// A runs and has an open pull request, and holds a number.
	running := pf.task
	pf.approveAs(t, running, track+"/*.sql")
	session := pf.run(t, pf.claim(t))
	prURL := pf.writeHeadPR(t, session, 41, strings.Repeat("a", 40), false)
	if _, err := pf.store.EnsureLadoMigrations(ctx, running.ID, []domain.LadoMigrationRequest{{Track: track, Floor: 22, Width: 4}}, pf.now); err != nil {
		t.Fatalf("EnsureLadoMigrations: %v", err)
	}
	// B is approved and waits in the queue: no pull request yet.
	queued := pf.newTask(t, "Add the audit table")
	queuedRev := pf.approveAs(t, queued, "backend/internal/storage/**")
	// C has a plan nobody approved, D was approved and cancelled.
	planned := pf.newTask(t, "Add the export button")
	pf.task = planned
	pf.pinLegacy(t, pf.workerPlan("issue", "", "frontend/**"))
	cancelled := pf.newTask(t, "Drop the old table")
	pf.approveAs(t, cancelled, "backend/**")
	if _, err := pf.svc.Cancel(ctx, cancelled.ID); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	// X is the task under review; its own approval is not an open task.
	own := pf.newTask(t, "Add the login table")
	pf.approveAs(t, own, "backend/**")

	req := domain.LadoPlanRequest{ID: "req-critic"}
	draft := []byte(pf.workerPlan("issue", "", track+"/*.sql"))
	message := pf.svc.criticMessage(ctx, pf.latestOf(t, own.ID), req, draft)

	planPath := filepath.ToSlash(filepath.Join(pf.dataDir, "lado", "plan-requests", string(req.ID), "open-plans", string(queued.ID)+".md"))
	for _, want := range []string{
		"## Open tasks of this project",
		"table, index, column or trigger", "`gh pr diff <url>`", "as a P1 finding",
		"Do not report that another task adds a migration to the same sequential track",
		"for reference only",
		"- " + string(running.IssueRef) + ": ",
		"  - Open pull request: " + prURL,
		"  - Reserved migration number: 0023_ on `" + track + "`",
		"- " + string(queued.IssueRef) + ": ",
		"  - Approved plan: " + planPath,
	} {
		if !strings.Contains(message, want) {
			t.Fatalf("critic message lacks %q:\n%s", want, message)
		}
	}
	for _, unwanted := range []string{string(planned.ID), string(cancelled.ID), "task " + string(own.ID)} {
		if strings.Contains(message, unwanted) {
			t.Fatalf("critic message lists %q:\n%s", unwanted, message)
		}
	}
	// The running task's section names no plan file: its pull request
	// shows the change.
	runningAt := strings.Index(message, "- "+string(running.IssueRef)+": ")
	queuedAt := strings.Index(message, "- "+string(queued.IssueRef)+": ")
	if queuedAt > runningAt || strings.Contains(message[runningAt:], "open-plans/"+string(running.ID)) {
		t.Fatalf("newest task first, and no plan file for a task with a pull request:\n%s", message)
	}
	// The plan file is the approved plan, byte for byte.
	pinned, err := pf.blobs.Get(queuedRev.SHA256, domain.LadoPlanMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.FromSlash(planPath)); err != nil || string(got) != string(pinned) {
		t.Fatalf("open plan file = %q, %v; want the approved plan", got, err)
	}
	// The section comes after the sizing check and before the draft; the
	// permission mode check (#171) comes before the sizing check.
	mode := strings.Index(message, "## Permission mode")
	sizing, open, draftAt := strings.Index(message, "## Part sizing"), strings.Index(message, "## Open tasks"), strings.Index(message, "## Draft")
	if mode < 0 || mode > sizing || sizing < 0 || sizing > open || open > draftAt {
		t.Fatalf("sections out of order (mode %d, sizing %d, open tasks %d, draft %d):\n%s", mode, sizing, open, draftAt, message)
	}
	if !strings.Contains(message[mode:sizing], "accept-edits or auto and the prose does not say why") ||
		!strings.Contains(message[mode:sizing], "minor finding") {
		t.Fatalf("the permission mode section lacks its check:\n%s", message[mode:sizing])
	}
}

// A project with no other open task says so, and more than ten open tasks
// list the newest ten.
func TestCriticMessageOpenTasksEmptyAndCapped(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()
	req := domain.LadoPlanRequest{ID: "req-critic"}
	draft := []byte(pf.workerPlan("issue", "", "backend/**"))
	if message := pf.svc.criticMessage(ctx, pf.latest(t), req, draft); !strings.Contains(message, "No other task of this project is approved and unfinished.") {
		t.Fatalf("critic message without open tasks:\n%s", message)
	}

	var tasks []domain.LadoTask
	for i := range criticOpenTasksLimit + 2 {
		task := pf.task
		if i > 0 {
			task = pf.newTask(t, "Task "+string(rune('A'+i)))
		}
		pf.approveAs(t, task, "backend/**")
		pf.now = pf.now.Add(time.Minute)
		tasks = append(tasks, task)
	}
	own := pf.newTask(t, "The task under review")
	message := pf.svc.criticMessage(ctx, pf.latestOf(t, own.ID), req, draft)
	if got := strings.Count(message, "\n- github:"); got != criticOpenTasksLimit {
		t.Fatalf("critic message lists %d tasks, want %d:\n%s", got, criticOpenTasksLimit, message)
	}
	if !strings.Contains(message, "2 older open tasks are not listed.") {
		t.Fatalf("critic message does not count the tasks it left out:\n%s", message)
	}
	for _, oldest := range tasks[:2] {
		if strings.Contains(message, "task "+string(oldest.ID)+",") {
			t.Fatalf("critic message lists the oldest task %s:\n%s", oldest.ID, message)
		}
	}
}

func (pf *planFixture) latestOf(t *testing.T, id domain.LadoTaskID) domain.LadoTask {
	t.Helper()
	task, ok, err := pf.store.LadoTask(context.Background(), id)
	if err != nil || !ok {
		t.Fatalf("read task %s: %v, %v", id, ok, err)
	}
	return task
}
