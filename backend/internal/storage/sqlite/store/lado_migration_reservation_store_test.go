package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

const (
	ladoTrackLado = "backend/internal/storage/sqlite/migrations_lado"
	ladoTrackMain = "backend/internal/storage/sqlite/migrations"
)

var ladoMigrationAt = time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)

func ladoMigrationTask(t *testing.T, s *sqlite.Store, id string, project domain.ProjectID) domain.LadoTaskID {
	t.Helper()
	task := importedLadoTask(id, domain.IssueID("github:acme/demo#"+id))
	task.ProjectID = project
	return mustCreateLadoTask(t, s, task).ID
}

func ladoMigrationRequest(track string, floor int64) domain.LadoMigrationRequest {
	return domain.LadoMigrationRequest{Track: track, Floor: floor, Width: 4}
}

func mustEnsureLadoMigrations(t *testing.T, s *sqlite.Store, task domain.LadoTaskID, at time.Time, requests ...domain.LadoMigrationRequest) []domain.LadoMigrationReservation {
	t.Helper()
	got, err := s.EnsureLadoMigrations(context.Background(), task, requests, at)
	if err != nil {
		t.Fatalf("EnsureLadoMigrations %s: %v", task, err)
	}
	return got
}

// ladoAuditCount counts the migration.reserved audit events.
func ladoAuditCount(t *testing.T, raw *sql.DB) int64 {
	t.Helper()
	var n int64
	if err := raw.QueryRow(`SELECT COUNT(*) FROM lado_audit_events WHERE action = ?`, domain.LadoAuditMigrationReserved).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// ladoReleasedReasons lists the task's released reservations as
// "<track>|<number>|<reason>", in the order they were reserved.
func ladoReleasedReasons(t *testing.T, raw *sql.DB, task domain.LadoTaskID) []string {
	t.Helper()
	rows, err := raw.Query(`SELECT track, number, released_reason FROM lado_migration_reservations
		WHERE task_id = ? AND released_at IS NOT NULL ORDER BY reserved_at, rowid`, string(task))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var track, reason string
		var number int64
		if err := rows.Scan(&track, &number, &reason); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%s|%d|%s", track, number, reason))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func ladoReservationNumbers(rs []domain.LadoMigrationReservation) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, fmt.Sprintf("%s|%s|%s", r.Repo, r.Track, r.Prefix()))
	}
	return out
}

// Two tasks that ask for the same track at once get different numbers, both
// above the floor.
func TestEnsureLadoMigrationsKeepsParallelTasksApart(t *testing.T) {
	s := newTestStore(t)
	tasks := []domain.LadoTaskID{ladoMigrationTask(t, s, "1", "mer"), ladoMigrationTask(t, s, "2", "mer")}

	got := make([][]domain.LadoMigrationReservation, len(tasks))
	errs := make([]error, len(tasks))
	var wg sync.WaitGroup
	for i, task := range tasks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i], errs[i] = s.EnsureLadoMigrations(context.Background(), task,
				[]domain.LadoMigrationRequest{ladoMigrationRequest(ladoTrackLado, 22)}, ladoMigrationAt)
		}()
	}
	wg.Wait()
	var numbers []int64
	for i := range tasks {
		if errs[i] != nil {
			t.Fatalf("task %s: %v", tasks[i], errs[i])
		}
		if len(got[i]) != 1 {
			t.Fatalf("task %s holds %d reservations, want 1", tasks[i], len(got[i]))
		}
		r := got[i][0]
		if r.TaskID != tasks[i] || r.ProjectID != "mer" || r.Track != ladoTrackLado || r.Width != 4 || !r.Open() ||
			!r.ReservedAt.Equal(ladoMigrationAt) || r.ID == "" {
			t.Fatalf("task %s reservation = %+v", tasks[i], r)
		}
		numbers = append(numbers, r.Number)
	}
	slices.Sort(numbers)
	if !slices.Equal(numbers, []int64{23, 24}) {
		t.Fatalf("numbers = %v, want 23 and 24", numbers)
	}

	open, err := s.ListLadoMigrationReservations(context.Background(), "mer", "")
	if err != nil || len(open) != 2 {
		t.Fatalf("project's open reservations = %v, err %v; want both", open, err)
	}
}

// Asking again with the same floor keeps the number and writes no audit
// event; a floor that reached the number takes the next free one above both
// the floor and the other tasks' numbers.
func TestEnsureLadoMigrationsIsIdempotentAndFollowsTheFloor(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	a := ladoMigrationTask(t, s, "1", "mer")
	b := ladoMigrationTask(t, s, "2", "mer")

	first := mustEnsureLadoMigrations(t, s, a, ladoMigrationAt, ladoMigrationRequest(ladoTrackLado, 22))
	if len(first) != 1 || first[0].Prefix() != "0023_" || first[0].FileName("lado_x") != "0023_lado_x.sql" {
		t.Fatalf("first reservation = %+v, want 0023", first)
	}
	events := ladoAuditCount(t, raw)
	again := mustEnsureLadoMigrations(t, s, a, ladoMigrationAt.Add(time.Minute), ladoMigrationRequest(ladoTrackLado, 22))
	if len(again) != 1 || again[0].ID != first[0].ID || again[0].Number != 23 || !again[0].ReservedAt.Equal(ladoMigrationAt) {
		t.Fatalf("second call = %+v, want the first reservation", again)
	}
	if got := ladoAuditCount(t, raw); got != events {
		t.Fatalf("audit events after an unchanged call = %d, want %d", got, events)
	}

	if got := mustEnsureLadoMigrations(t, s, b, ladoMigrationAt, ladoMigrationRequest(ladoTrackLado, 22)); got[0].Number != 24 {
		t.Fatalf("task b = %+v, want 0024", got)
	}
	// The base now has 0023 (someone else's): a's number is taken and it
	// moves past b's 0024.
	moved := mustEnsureLadoMigrations(t, s, a, ladoMigrationAt.Add(time.Hour), ladoMigrationRequest(ladoTrackLado, 23))
	if len(moved) != 1 || moved[0].Number != 25 || moved[0].ID == first[0].ID || !moved[0].ReservedAt.Equal(ladoMigrationAt.Add(time.Hour)) {
		t.Fatalf("after the floor reached 0023 = %+v, want a new 0025", moved)
	}
	if got := ladoAuditCount(t, raw); got != events+2 {
		t.Fatalf("audit events = %d, want %d (b's and a's new numbers)", got, events+2)
	}
	if got, want := ladoReleasedReasons(t, raw, a), []string{ladoTrackLado + "|23|renumbered"}; !slices.Equal(got, want) {
		t.Fatalf("task a's released reservations = %v, want %v", got, want)
	}
	// A floor far above every open number wins.
	if got := mustEnsureLadoMigrations(t, s, b, ladoMigrationAt, ladoMigrationRequest(ladoTrackLado, 40)); got[0].Number != 41 {
		t.Fatalf("floor 40 = %+v, want 0041", got)
	}
	open, err := s.ListLadoMigrationReservations(context.Background(), "mer", "")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ladoReservationNumbers(open), []string{"|" + ladoTrackLado + "|0025_", "|" + ladoTrackLado + "|0041_"}; !slices.Equal(got, want) {
		t.Fatalf("open reservations = %v, want %v", got, want)
	}
}

// A track the requests leave out is released (superseded) and its number is
// free again; repositories, tracks and projects number apart.
func TestEnsureLadoMigrationsSupersedesDroppedTracks(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	ctx := context.Background()
	a := ladoMigrationTask(t, s, "1", "mer")
	b := ladoMigrationTask(t, s, "2", "mer")
	other := ladoMigrationTask(t, s, "3", "other")

	got := mustEnsureLadoMigrations(t, s, a, ladoMigrationAt,
		ladoMigrationRequest(ladoTrackLado, 22),
		domain.LadoMigrationRequest{Repo: "back", Track: "migrations", Floor: 7, Width: 3},
		ladoMigrationRequest("db/migrations", 0))
	if want := []string{"|" + ladoTrackLado + "|0023_", "|db/migrations|0001_", "back|migrations|008_"}; !slices.Equal(ladoReservationNumbers(got), want) {
		t.Fatalf("reservations = %v, want %v", ladoReservationNumbers(got), want)
	}
	if got := mustEnsureLadoMigrations(t, s, other, ladoMigrationAt, ladoMigrationRequest(ladoTrackLado, 22)); got[0].Number != 23 {
		t.Fatalf("another project = %+v, want its own 0023", got)
	}

	kept := mustEnsureLadoMigrations(t, s, a, ladoMigrationAt.Add(time.Minute), ladoMigrationRequest(ladoTrackLado, 22))
	if len(kept) != 1 || kept[0].ID != got[0].ID {
		t.Fatalf("after dropping two tracks = %+v, want only the first reservation", kept)
	}
	if got := mustEnsureLadoMigrations(t, s, b, ladoMigrationAt, domain.LadoMigrationRequest{Repo: "back", Track: "migrations", Floor: 7, Width: 3}); got[0].Number != 8 {
		t.Fatalf("released number taken again = %+v, want 008", got)
	}
	none := mustEnsureLadoMigrations(t, s, a, ladoMigrationAt.Add(2*time.Minute))
	if len(none) != 0 {
		t.Fatalf("no requests left %+v open", none)
	}
	if got, want := ladoReleasedReasons(t, raw, a), []string{ladoTrackLado + "|23|superseded", "migrations|8|superseded", "db/migrations|1|superseded"}; !slices.Equal(got, want) {
		t.Fatalf("task a's released reservations = %v, want %v", got, want)
	}
	if open, err := s.ListLadoMigrationReservations(ctx, "", a); err != nil || len(open) != 0 {
		t.Fatalf("task a's open reservations = %+v, err %v; want none", open, err)
	}
	if open, err := s.ListLadoMigrationReservations(ctx, "mer", b); err != nil || len(open) != 1 || open[0].TaskID != b {
		t.Fatalf("task b's open reservations = %+v, err %v; want one", open, err)
	}
	if open, err := s.ListLadoMigrationReservations(ctx, "other", b); err != nil || len(open) != 0 {
		t.Fatalf("task b's reservations in another project = %+v, err %v; want none", open, err)
	}
}

// RenumberLadoMigration moves one track and leaves the task's other tracks
// alone; it reserves on a track the task did not hold yet.
func TestRenumberLadoMigrationTouchesOneTrack(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	ctx := context.Background()
	a := ladoMigrationTask(t, s, "1", "mer")
	b := ladoMigrationTask(t, s, "2", "mer")
	first := mustEnsureLadoMigrations(t, s, a, ladoMigrationAt,
		ladoMigrationRequest(ladoTrackLado, 22), domain.LadoMigrationRequest{Repo: "back", Track: "migrations", Floor: 7, Width: 3})
	mustEnsureLadoMigrations(t, s, b, ladoMigrationAt, ladoMigrationRequest(ladoTrackLado, 22))

	// The base took 0023 and 0024: a must move past both.
	moved, err := s.RenumberLadoMigration(ctx, a, ladoMigrationRequest(ladoTrackLado, 24), ladoMigrationAt.Add(time.Hour))
	if err != nil {
		t.Fatalf("RenumberLadoMigration: %v", err)
	}
	if moved.Number != 25 || moved.Track != ladoTrackLado || moved.TaskID != a || !moved.Open() {
		t.Fatalf("renumbered = %+v, want 0025", moved)
	}
	open, err := s.ListLadoMigrationReservations(ctx, "", a)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"|" + ladoTrackLado + "|0025_", "back|migrations|008_"}; !slices.Equal(ladoReservationNumbers(open), want) {
		t.Fatalf("task a's reservations = %v, want %v", ladoReservationNumbers(open), want)
	}
	if open[1].ID != first[1].ID {
		t.Fatalf("the other track's reservation changed: %+v, was %+v", open[1], first[1])
	}
	if got, want := ladoReleasedReasons(t, raw, a), []string{ladoTrackLado + "|23|renumbered"}; !slices.Equal(got, want) {
		t.Fatalf("task a's released reservations = %v, want %v", got, want)
	}

	// Once more with the same floor: the same number, no audit event.
	events := ladoAuditCount(t, raw)
	again, err := s.RenumberLadoMigration(ctx, a, ladoMigrationRequest(ladoTrackLado, 24), ladoMigrationAt.Add(2*time.Hour))
	if err != nil || again.ID != moved.ID {
		t.Fatalf("second renumber = %+v, err %v; want %+v", again, err, moved)
	}
	if got := ladoAuditCount(t, raw); got != events {
		t.Fatalf("audit events after an unchanged renumber = %d, want %d", got, events)
	}

	fresh, err := s.RenumberLadoMigration(ctx, b, domain.LadoMigrationRequest{Repo: "back", Track: "migrations", Floor: 8, Width: 3}, ladoMigrationAt)
	if err != nil || fresh.Number != 9 || fresh.Prefix() != "009_" {
		t.Fatalf("renumber on a new track = %+v, err %v; want 009", fresh, err)
	}
	if open, err := s.ListLadoMigrationReservations(ctx, "", b); err != nil || len(open) != 2 {
		t.Fatalf("task b's reservations = %+v, err %v; want both tracks", open, err)
	}
}

// Cancelling a task releases its reservations, frees the numbers, and the
// cancelled task cannot reserve again.
func TestCancelLadoTaskReleasesMigrationReservations(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	ctx := context.Background()
	a := ladoMigrationTask(t, s, "1", "mer")
	b := ladoMigrationTask(t, s, "2", "mer")
	mustEnsureLadoMigrations(t, s, a, ladoMigrationAt, ladoMigrationRequest(ladoTrackLado, 22), ladoMigrationRequest(ladoTrackMain, 0))

	if _, ok, err := s.CancelLadoTask(ctx, a, ladoMigrationAt.Add(time.Hour)); err != nil || !ok {
		t.Fatalf("CancelLadoTask = ok %v, err %v", ok, err)
	}
	if open, err := s.ListLadoMigrationReservations(ctx, "", a); err != nil || len(open) != 0 {
		t.Fatalf("cancelled task's open reservations = %+v, err %v; want none", open, err)
	}
	if got, want := ladoReleasedReasons(t, raw, a), []string{ladoTrackLado + "|23|cancelled", ladoTrackMain + "|1|cancelled"}; !slices.Equal(got, want) {
		t.Fatalf("task a's released reservations = %v, want %v", got, want)
	}
	if got := mustEnsureLadoMigrations(t, s, b, ladoMigrationAt, ladoMigrationRequest(ladoTrackLado, 22)); got[0].Number != 23 {
		t.Fatalf("number after the cancellation = %+v, want 0023 again", got)
	}
	if _, err := s.EnsureLadoMigrations(ctx, a, []domain.LadoMigrationRequest{ladoMigrationRequest(ladoTrackLado, 22)}, ladoMigrationAt); err == nil {
		t.Fatal("a cancelled task reserved a number")
	}
	if _, err := s.RenumberLadoMigration(ctx, a, ladoMigrationRequest(ladoTrackLado, 22), ladoMigrationAt); err == nil {
		t.Fatal("a cancelled task renumbered")
	}
}

// Bad requests and unknown tasks change nothing.
func TestEnsureLadoMigrationsRejectsBadRequests(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	ctx := context.Background()
	a := ladoMigrationTask(t, s, "1", "mer")
	events := ladoAuditCount(t, raw)
	for name, call := range map[string]func() error{
		"no time": func() error {
			_, err := s.EnsureLadoMigrations(ctx, a, []domain.LadoMigrationRequest{ladoMigrationRequest(ladoTrackLado, 22)}, time.Time{})
			return err
		},
		"no track": func() error {
			_, err := s.EnsureLadoMigrations(ctx, a, []domain.LadoMigrationRequest{ladoMigrationRequest("", 22)}, ladoMigrationAt)
			return err
		},
		"no width": func() error {
			_, err := s.EnsureLadoMigrations(ctx, a, []domain.LadoMigrationRequest{{Track: ladoTrackLado, Floor: 22}}, ladoMigrationAt)
			return err
		},
		"a negative floor": func() error {
			_, err := s.RenumberLadoMigration(ctx, a, ladoMigrationRequest(ladoTrackLado, -1), ladoMigrationAt)
			return err
		},
		"a track twice": func() error {
			_, err := s.EnsureLadoMigrations(ctx, a, []domain.LadoMigrationRequest{
				ladoMigrationRequest(ladoTrackLado, 22), ladoMigrationRequest(ladoTrackLado, 30),
			}, ladoMigrationAt)
			return err
		},
		"an unknown task": func() error {
			_, err := s.EnsureLadoMigrations(ctx, "lado-task-none", []domain.LadoMigrationRequest{ladoMigrationRequest(ladoTrackLado, 22)}, ladoMigrationAt)
			return err
		},
		"a list without scope": func() error {
			_, err := s.ListLadoMigrationReservations(ctx, "", "")
			return err
		},
	} {
		if err := call(); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if open, err := s.ListLadoMigrationReservations(ctx, "mer", ""); err != nil || len(open) != 0 {
		t.Fatalf("open reservations after bad requests = %+v, err %v; want none", open, err)
	}
	if got := ladoAuditCount(t, raw); got != events {
		t.Fatalf("audit events after bad requests = %d, want %d", got, events)
	}
}
