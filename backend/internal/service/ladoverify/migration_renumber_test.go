package ladoverify

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// verifyMigrations is what verifyStore keeps of the tasks' migration
// reservations (#128), by the store's rules, and the project's overlap
// ignore globs (nil: the defaults).
type verifyMigrations struct {
	overlapIgnore []string
	reservations  []domain.LadoMigrationReservation
	renumbers     []domain.LadoMigrationRequest
	renumberErr   error
}

// reserve gives the task an open reservation.
func (s *verifyStore) reserve(r domain.LadoMigrationReservation) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.ID = "reservation-" + string(r.TaskID) + "-" + r.Track
	s.migrations.reservations = append(s.migrations.reservations, r)
}

func (s *verifyStore) setOverlapIgnore(globs []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.migrations.overlapIgnore = globs
}

func (s *verifyStore) failRenumber(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.migrations.renumberErr = err
}

func (s *verifyStore) renumberCalls() []domain.LadoMigrationRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.migrations.renumbers)
}

// openReservations returns the task's open reservations.
func (s *verifyStore) openReservations(task domain.LadoTaskID) []domain.LadoMigrationReservation {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []domain.LadoMigrationReservation
	for _, r := range s.migrations.reservations {
		if r.TaskID == task && r.Open() {
			out = append(out, r)
		}
	}
	return out
}

// RenumberLadoMigration keeps the task's open reservation on the track when
// it is above the floor, else releases it and takes the next number above
// the floor and the other open ones of the track.
func (s *verifyStore) RenumberLadoMigration(_ context.Context, task domain.LadoTaskID, req domain.LadoMigrationRequest, at time.Time) (domain.LadoMigrationReservation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.migrations.renumbers = append(s.migrations.renumbers, req)
	if err := s.migrations.renumberErr; err != nil {
		return domain.LadoMigrationReservation{}, err
	}
	next := req.Floor
	for i, r := range s.migrations.reservations {
		if !r.Open() || r.Repo != req.Repo || r.Track != req.Track {
			continue
		}
		if r.TaskID == task {
			if r.Number > req.Floor {
				return r, nil
			}
			released := at
			s.migrations.reservations[i].ReleasedAt, s.migrations.reservations[i].ReleasedReason = &released, domain.LadoMigrationRenumbered
			continue
		}
		next = max(next, r.Number)
	}
	r := domain.LadoMigrationReservation{
		ID: "reservation-" + string(task) + "-" + req.Track + "-renumbered", ProjectID: "p1", TaskID: task,
		Repo: req.Repo, Track: req.Track, Number: next + 1, Width: req.Width, ReservedAt: at,
	}
	s.migrations.reservations = append(s.migrations.reservations, r)
	return r, nil
}

func (s *verifyStore) ListLadoMigrationReservations(_ context.Context, _ domain.ProjectID, task domain.LadoTaskID) ([]domain.LadoMigrationReservation, error) {
	return s.openReservations(task), nil
}

const (
	clashTrack     = "backend/internal/storage/sqlite/migrations_lado"
	clashHeadFile  = clashTrack + "/0023_lado_head.sql"
	clashOtherFile = clashTrack + "/0023_lado_other.sql"
)

// clashFixture is an execution whose head adds clashHeadFile, reserved as
// 0023 at dispatch, while another PR merged clashOtherFile into origin's
// main.
func clashFixture(t *testing.T) (*approveFixture, domain.LadoExecution) {
	t.Helper()
	f := newApproveFixture(t)
	exec := f.add("1", verifyHead1)
	f.reads.updatePlan(exec.PlanRevisionID, func(plan *domain.LadoPlan) {
		plan.AffectedPaths = []string{"src/**", clashTrack + "/*.sql"}
	})
	f.store.reserve(domain.LadoMigrationReservation{ProjectID: "p1", TaskID: exec.TaskID, Track: clashTrack, Number: 23, Width: 4, ReservedAt: t0})
	f.git.moveBase(verifyTip, []string{clashOtherFile}, verifyHead1)
	f.git.setBranch(verifyHead1, nil, []string{clashHeadFile, "src/login.go"})
	f.git.setAdded(verifyTip, []string{clashOtherFile}, []string{clashTrack + "/0021_a.sql", clashTrack + "/0022_b.sql", clashOtherFile})
	f.git.setAdded(verifyHead1, []string{clashHeadFile}, nil)
	f.git.setBetween(verifyTip, verifyHead1, []string{clashOtherFile, clashHeadFile, "src/login.go"})
	return f, exec
}

// requireReserved checks that the task holds number on the clash track and
// nothing else.
func requireReserved(t *testing.T, f *approveFixture, task domain.LadoTaskID, number int64) {
	t.Helper()
	open := f.store.openReservations(task)
	if len(open) != 1 || open[0].Track != clashTrack || open[0].Number != number || open[0].Repo != "" {
		t.Fatalf("open reservations = %+v, want %d on %s", open, number, clashTrack)
	}
}

// #128: a number the base took at or above the head's fails base_branch as
// base_overlap; LADO reserves the task a new number before it stores the
// record, and the worker's fix request names it, the same on a resend.
func TestMigrationClashRenumbersAndTellsTheWorker(t *testing.T) {
	f, exec := clashFixture(t)
	// The first request cannot be sent: the next pass sends it.
	f.sender.failNext(exec.SessionID, 1)
	f.tick()

	item, details := baseDetailsOf(t, f.record(exec.SessionID, verifyHead1))
	if item.Outcome != domain.LadoVerifyFail || item.Code != domain.LadoCodeBaseOverlap {
		t.Fatalf("base_branch = %s %q, want fail base_overlap", item.Outcome, item.Code)
	}
	if !slices.Equal(details.Overlap, []string{clashHeadFile}) || details.OverlapCount != 1 {
		t.Errorf("overlap = %q (%d), want the head's migration", details.Overlap, details.OverlapCount)
	}
	wantClash := []domain.LadoMigrationClash{{Track: clashTrack, HeadFiles: []string{clashHeadFile}, TipMax: 23}}
	if !reflect.DeepEqual(details.MigrationClashes, wantClash) {
		t.Errorf("clashes = %+v, want %+v", details.MigrationClashes, wantClash)
	}
	requireReserved(t, f, exec.TaskID, 24)
	if calls := f.store.renumberCalls(); len(calls) != 1 || calls[0] != (domain.LadoMigrationRequest{Track: clashTrack, Floor: 23, Width: 4}) {
		t.Errorf("renumbers = %+v", calls)
	}
	if messages := f.sender.to(exec.SessionID); len(messages) != 0 {
		t.Fatalf("messages = %q, want none while the session takes none", messages)
	}

	f.tick()
	requireReserved(t, f, exec.TaskID, 24)
	messages := f.sender.to(exec.SessionID)
	if len(messages) != 1 {
		t.Fatalf("messages = %d, want one", len(messages))
	}
	for _, part := range []string{
		"the base_branch item failed",
		"The base took migration number 23 on " + clashTrack,
		"LADO reserved 0024 for this task: move your migration to `" + clashTrack + "/0024_lado_head.sql`",
		"fix the tests that use the old number. Use no other number.",
		"\n\n" + clashHeadFile,
	} {
		if !strings.Contains(messages[0], part) {
			t.Errorf("fix request lacks %q:\n%s", part, messages[0])
		}
	}
	if strings.Contains(messages[0], "generated files") {
		t.Errorf("fix request names generated files the plan does not:\n%s", messages[0])
	}

	// Another pass keeps the number and tells nothing again.
	f.tick()
	requireReserved(t, f, exec.TaskID, 24)
	if n := len(f.sender.to(exec.SessionID)); n != 1 {
		t.Errorf("messages after another pass = %d, want 1", n)
	}

	// A second head still on the old number gets the same new one.
	f.push(exec, verifyHead2)
	f.heads.set(exec.PR.URL, verifyHead2)
	f.git.setRef(verifyHead2, verifyHead2)
	f.git.setBranch(verifyHead2, nil, []string{clashHeadFile, "src/login.go"})
	f.git.setAdded(verifyHead2, []string{clashHeadFile}, nil)
	f.git.setBetween(verifyTip, verifyHead2, []string{clashOtherFile, clashHeadFile, "src/login.go"})
	f.tick()
	requireReserved(t, f, exec.TaskID, 24)
	messages = f.sender.to(exec.SessionID)
	if len(messages) != 2 || !strings.Contains(messages[1], "/0024_lado_head.sql`") {
		t.Fatalf("messages = %q, want a second request with 0024", messages)
	}
}

// #128: while the new number is not reserved, the fix request waits.
func TestMigrationClashWaitsForTheNewNumber(t *testing.T) {
	f, exec := clashFixture(t)
	f.store.failRenumber(errors.New("database is locked"))
	f.tick()
	if _, details := baseDetailsOf(t, f.record(exec.SessionID, verifyHead1)); len(details.MigrationClashes) != 1 {
		t.Fatalf("clashes = %+v, want one", details.MigrationClashes)
	}
	requireReserved(t, f, exec.TaskID, 23)
	if messages := f.sender.to(exec.SessionID); len(messages) != 0 {
		t.Fatalf("messages = %q, want none before the new number", messages)
	}
	if record := f.record(exec.SessionID, verifyHead1); slices.Contains(record.Notified, string(domain.LadoVerifyBaseBranch)) {
		t.Fatalf("notified = %q, want base_branch left for a later pass", record.Notified)
	}

	f.store.failRenumber(nil)
	f.tick()
	requireReserved(t, f, exec.TaskID, 24)
	if messages := f.sender.to(exec.SessionID); len(messages) != 1 || !strings.Contains(messages[0], "LADO reserved 0024") {
		t.Fatalf("messages = %q, want one with 0024", messages)
	}
}

// #128: an execution whose session ended still takes the new number, which
// its resolve worker reads from the task's reservations.
func TestMigrationClashRenumbersAnEndedSession(t *testing.T) {
	f, exec := clashFixture(t)
	f.store.update(exec.SessionID, func(e *domain.LadoExecution) { e.SessionTerminated = true })
	f.tick()
	if item, _ := baseDetailsOf(t, f.record(exec.SessionID, verifyHead1)); item.Code != domain.LadoCodeBaseOverlap {
		t.Fatalf("base_branch code = %q, want base_overlap", item.Code)
	}
	requireReserved(t, f, exec.TaskID, 24)
	if messages := f.sender.to(exec.SessionID); len(messages) != 0 {
		t.Fatalf("messages = %q, want none to an ended session", messages)
	}
}

// #128: generated files never overlap, even when the project set its own
// ignore globs without them; a fix request for another overlap tells how to
// take in those the plan names.
func TestBaseOverlapGeneratedFilesInTheLoop(t *testing.T) {
	const openapi = "backend/internal/httpd/apispec/openapi.yaml"
	setup := func(t *testing.T, onBase []string) (*approveFixture, domain.LadoExecution) {
		t.Helper()
		f := newApproveFixture(t)
		f.store.setOverlapIgnore([]string{"*.lock"})
		exec := f.add("1", verifyHead1)
		f.reads.updatePlan(exec.PlanRevisionID, func(plan *domain.LadoPlan) {
			plan.AffectedPaths = []string{"src/**", openapi}
		})
		f.git.moveBase(verifyTip, onBase, verifyHead1)
		f.git.setBranch(verifyHead1, nil, []string{openapi, "src/login.go"})
		return f, exec
	}

	t.Run("only generated files", func(t *testing.T) {
		f, exec := setup(t, []string{openapi})
		f.tick()
		item, _ := baseDetailsOf(t, f.record(exec.SessionID, verifyHead1))
		if item.Outcome != domain.LadoVerifyConfirm || item.Code != domain.LadoCodeBaseAdvanced {
			t.Fatalf("base_branch = %s %q, want confirm base_advanced", item.Outcome, item.Code)
		}
		if messages := f.sender.to(exec.SessionID); len(messages) != 0 {
			t.Fatalf("messages = %q, want none", messages)
		}
	})

	t.Run("another file too", func(t *testing.T) {
		f, exec := setup(t, []string{openapi, "src/login.go"})
		f.tick()
		item, details := baseDetailsOf(t, f.record(exec.SessionID, verifyHead1))
		if item.Code != domain.LadoCodeBaseOverlap || !slices.Equal(details.Overlap, []string{"src/login.go"}) {
			t.Fatalf("base_branch = %q with %q, want base_overlap on src/login.go", item.Code, details.Overlap)
		}
		messages := f.sender.to(exec.SessionID)
		if len(messages) != 1 {
			t.Fatalf("messages = %d, want one", len(messages))
		}
		for _, part := range []string{
			"Do not merge generated files by hand: take the base's version, run the command that writes them, and commit the result.",
			"- " + openapi + ", frontend/src/api/schema.ts: `npm run api`",
		} {
			if !strings.Contains(messages[0], part) {
				t.Errorf("fix request lacks %q:\n%s", part, messages[0])
			}
		}
		if strings.Contains(messages[0], "migration") {
			t.Errorf("fix request names a migration:\n%s", messages[0])
		}
	})
}
