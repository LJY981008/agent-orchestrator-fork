package ladoqueue

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// migrationsMain is the main track of the repository's migrations, numbered
// by time since the upstream sync, with older NNNN files left in it.
const migrationsMain = "backend/internal/storage/sqlite/migrations"

// migrationsRepo makes a repository whose local main holds the LADO track up
// to localMax, and whose origin/main, when remoteMax is above it, holds it up
// to remoteMax; both hold the main track's files. It returns the repository.
func migrationsRepo(t *testing.T, localMax, remoteMax int) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, nil, "init", "-q", "-b", "main")
	gitIn(t, dir, nil, "commit", "-q", "--allow-empty", "-m", "init")
	files := map[string]string{
		migrationsMain + "/0001_old.sql":              "-- old\n",
		migrationsMain + "/20261201000000000_new.sql": "-- new\n",
		"backend/internal/service/svc.go":             "package service\n",
	}
	for n := 1; n <= localMax; n++ {
		files[fmt.Sprintf("%s/%04d_m%d.sql", migrationsLado, n, n)] = "-- lado\n"
	}
	local := commitOn(t, dir, "main", files)
	if remoteMax > localMax {
		more := map[string]string{}
		for n := localMax + 1; n <= remoteMax; n++ {
			more[fmt.Sprintf("%s/%04d_m%d.sql", migrationsLado, n, n)] = "-- lado\n"
		}
		remote := commitOn(t, dir, "upstream", more, local)
		gitIn(t, dir, nil, "update-ref", "refs/remotes/origin/main", remote)
		gitIn(t, dir, nil, "update-ref", "-d", "refs/heads/upstream")
	}
	return dir
}

// newMigrationsFixture is the store fixture over the real repository at dir,
// whose task-1 runs plan and whose worker starts from origin/main. Two tasks
// may run at once, and the overlap wait is off, as for a new project (#101).
func newMigrationsFixture(t *testing.T, dir, plan string) *storeFixture {
	t.Helper()
	sf := newStoreFixture(t, nil)
	sf.svc = sf.dispatcher(sf.db, execGit{})
	sf.tasks.input.PlanText = plan
	sf.projects.project.Path = dir
	sf.branches.resolved = ports.WorkspaceDefaultBranch{Remote: "origin", Branch: "main", BaseRef: "refs/remotes/origin/main"}
	if err := sf.db.SetLadoProjectMaxConcurrent(context.Background(), "proj-1", 2, domain.LadoAuditEvent{
		At: t0, Actor: "test", Action: "project.cap_changed", SubjectKind: "project", SubjectID: "proj-1",
	}); err != nil {
		t.Fatalf("raise the project's cap: %v", err)
	}
	return sf
}

// reservations are the open reservations of the task.
func (sf *storeFixture) reservations(t *testing.T, task domain.LadoTaskID) []domain.LadoMigrationReservation {
	t.Helper()
	got, err := sf.db.ListLadoMigrationReservations(context.Background(), "proj-1", task)
	if err != nil {
		t.Fatalf("list the reservations of %s: %v", task, err)
	}
	return got
}

// promptOf returns the prompt of the worker spawned for the entry's first
// attempt.
func (sf *storeFixture) promptOf(t *testing.T, entry domain.LadoQueueEntryID) string {
	t.Helper()
	id := domain.LadoClientRequestID(entry, 1)
	for _, cfg := range sf.sessions.spawned() {
		if cfg.ClientRequestID == id {
			return cfg.Prompt
		}
	}
	t.Fatalf("no worker was spawned for %s", entry)
	return ""
}

func requireReserved(t *testing.T, got []domain.LadoMigrationReservation, track string, number int64) {
	t.Helper()
	if len(got) != 1 || got[0].Repo != "" || got[0].Track != track || got[0].Number != number || got[0].Width != 4 || !got[0].Open() {
		t.Fatalf("reservations = %+v, want %s %04d", got, track, number)
	}
}

// #128: the project's local main stands still at 0007 while origin/main has
// 0022. Two tasks that add to the LADO track, dispatched one after the other
// with the overlap wait off, hold 0023 and 0024, and each worker's prompt
// names its own number. The main track, numbered by time, gets none.
func TestDispatchReservesMigrationNumbersAboveTheRemoteBase(t *testing.T) {
	dir := migrationsRepo(t, 7, 22)
	plan := pathsPlan(migrationsLado+"/*.sql", migrationsMain+"/*.sql", "backend/internal/service/**")
	sf := newMigrationsFixture(t, dir, plan)

	sf.tick(t, t0)
	second := sf.queueTask(t, "7", "proj-1")
	sf.tick(t, t0.Add(time.Minute))

	requireReserved(t, sf.reservations(t, "task-1"), migrationsLado, 23)
	requireReserved(t, sf.reservations(t, "task-7"), migrationsLado, 24)
	first := sf.promptOf(t, storeEntry)
	wantAll(t, "task-1", first, []string{"- `" + migrationsLado + "/`: `0023_<name>.sql`"}, []string{"0024_", "0008_", migrationsMain + "/`"})
	wantAll(t, "task-7", sf.promptOf(t, second), []string{"- `" + migrationsLado + "/`: `0024_<name>.sql`"}, []string{"0023_"})

	// The worker's next attempt of the same task keeps its number.
	if _, err := sf.db.EnsureLadoMigrations(context.Background(), "task-1",
		[]domain.LadoMigrationRequest{{Track: migrationsLado, Floor: 22, Width: 4}}, t0.Add(2*time.Minute)); err != nil {
		t.Fatalf("ensure again: %v", err)
	}
	requireReserved(t, sf.reservations(t, "task-1"), migrationsLado, 23)
}

// The parts of a run hear the number the dispatch reserved: their pass reads
// the task's input again, which reads the store's reservations.
func TestPartWorkersHearTheReservedMigrationNumber(t *testing.T) {
	dir := migrationsRepo(t, 7, 22)
	plan := strings.NewReplacer(`"svc/**"`, `"`+migrationsLado+`/*.sql"`).Replace(partsPlanText)
	sf := newMigrationsFixture(t, dir, plan)
	sf.tasks.migrations = func(task domain.LadoTaskID) []domain.LadoMigrationReservation { return sf.reservations(t, task) }

	sf.tick(t, t0)

	requireReserved(t, sf.reservations(t, "task-1"), migrationsLado, 23)
	spawned := sf.sessions.spawned()
	if len(spawned) != 2 {
		t.Fatalf("spawned %v, want parts a and b", spawnIDs(spawned))
	}
	for _, cfg := range spawned {
		wantAll(t, cfg.ClientRequestID, cfg.Prompt, []string{"`0023_<name>.sql`", "Only the part whose steps add the migration writes it."}, nil)
	}
}

// What gets no reservation and still starts its worker: a plan that names
// only the main track, numbered by time; one that names no track (a wide
// glob does not); a repository without origin/main, which LADO reads at its
// local main; and one with neither, which it cannot read at all.
func TestDispatchReservesOnlyOnASequentialTrackItCanRead(t *testing.T) {
	for _, c := range []struct {
		name string
		dir  func(t *testing.T) string
		plan string
		want int64
	}{
		{"a timestamp track", func(t *testing.T) string { return migrationsRepo(t, 7, 22) }, pathsPlan(migrationsMain + "/*.sql"), 0},
		{"no track", func(t *testing.T) string { return migrationsRepo(t, 7, 22) }, pathsPlan("backend/**", "backend/internal/storage/sqlite/**"), 0},
		{"no remote ref", func(t *testing.T) string { return migrationsRepo(t, 7, 0) }, pathsPlan(migrationsLado + "/*.sql"), 8},
		{"no base", func(t *testing.T) string { return t.TempDir() }, pathsPlan(migrationsLado + "/*.sql"), 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			sf := newMigrationsFixture(t, c.dir(t), c.plan)

			sf.tick(t, t0)

			prompt := sf.promptOf(t, storeEntry)
			got := sf.reservations(t, "task-1")
			if c.want == 0 {
				if len(got) != 0 {
					t.Fatalf("reservations = %+v, want none", got)
				}
				wantAll(t, c.name, prompt, nil, []string{"## Migration numbers LADO reserved"})
				return
			}
			requireReserved(t, got, migrationsLado, c.want)
			wantAll(t, c.name, prompt, []string{fmt.Sprintf("`%04d_<name>.sql`", c.want)}, nil)
		})
	}
}

// A reservation LADO could not save, or a track it could not list, starts no
// worker: the entry waits to try again without spending its attempt, and
// the next pass starts the worker with the number.
func TestDispatchRetriesWhenTheReservationFails(t *testing.T) {
	var lado []string
	for n := 1; n <= 22; n++ {
		lado = append(lado, fmt.Sprintf("%s/%04d_m%d.sql", migrationsLado, n, n))
	}
	for _, c := range []struct {
		name  string
		fail  func(f *fixture)
		clear func(f *fixture)
	}{
		{"the write", func(f *fixture) { f.store.ensureErr = errors.New("database is locked") }, func(f *fixture) { f.store.ensureErr = nil }},
		{"the listing", func(f *fixture) { f.git.listErr = errors.New("git gave no answer") }, func(f *fixture) { f.git.listErr = nil }},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.tasks.input.PlanText = pathsPlan(migrationsLado + "/*.sql")
			f.git.files = map[string][]string{testDispatchSHA: lado}
			f.store.add(testEntry("entry-1", t0.Add(-10*time.Minute)))
			c.fail(f)

			f.tick(t, t0)

			if got := f.sessions.spawned(); len(got) != 0 {
				t.Fatalf("spawned %v, want no worker without the reservation", spawnIDs(got))
			}
			if e := f.store.entry("entry-1"); e.WaitingReason != domain.LadoWaitingRetry || e.AttemptCount != 0 {
				t.Fatalf("entry = %+v, want it waiting to try again", e)
			}

			c.clear(f)
			f.tick(t, t0.Add(2*time.Minute))

			spawned := f.sessions.spawned()
			if len(spawned) != 1 {
				t.Fatalf("spawned %v, want the worker", spawnIDs(spawned))
			}
			wantAll(t, c.name, spawned[0].Prompt, []string{"`0023_<name>.sql`"}, nil)
			calls := f.store.ensureCalls()
			want := []domain.LadoMigrationRequest{{Track: migrationsLado, Floor: 22, Width: 4}}
			if len(calls) == 0 || !slices.Equal(calls[len(calls)-1], want) {
				t.Fatalf("ensure calls = %+v, want the last to ask %+v", calls, want)
			}
		})
	}
}

// A plan that names no migration folder reads no file list and writes no
// reservation; a task that held one before its plan dropped the track gives
// it up.
func TestDispatchReadsNoTrackOfAPlanWithoutOne(t *testing.T) {
	f := newFixture(t)
	f.tasks.input.PlanText = pathsPlan("backend/**")
	f.store.add(testEntry("entry-1", t0.Add(-10*time.Minute)))

	f.tick(t, t0)

	if f.git.lists != 0 || len(f.store.ensureCalls()) != 0 {
		t.Fatalf("listed %d times and ensured %v, want neither", f.git.lists, f.store.ensureCalls())
	}

	g := newFixture(t)
	g.tasks.input.PlanText = pathsPlan("backend/**")
	g.tasks.input.Migrations = []domain.LadoMigrationReservation{{Track: migrationsLado, Number: 23, Width: 4}}
	g.store.add(testEntry("entry-1", t0.Add(-10*time.Minute)))

	g.tick(t, t0)

	if calls := g.store.ensureCalls(); len(calls) != 1 || len(calls[0]) != 0 {
		t.Fatalf("ensure calls = %+v, want one that asks for no track", calls)
	}
}

// A repository LADO cannot read keeps the number the task held there.
func TestDispatchKeepsTheNumberOfARepositoryItCannotRead(t *testing.T) {
	f := newFixture(t)
	f.tasks.input.PlanText = pathsPlan(migrationsLado + "/*.sql")
	f.tasks.input.Migrations = []domain.LadoMigrationReservation{{Track: migrationsLado, Number: 23, Width: 4}}
	f.git.revErr = errors.New("not a git repository")
	f.git.sha = ""
	f.store.add(testEntry("entry-1", t0.Add(-10*time.Minute)))

	f.tick(t, t0)

	want := []domain.LadoMigrationRequest{{Track: migrationsLado, Floor: 22, Width: 4}}
	if calls := f.store.ensureCalls(); len(calls) != 1 || !slices.Equal(calls[0], want) {
		t.Fatalf("ensure calls = %+v, want one that keeps 0023", calls)
	}
	if spawned := f.sessions.spawned(); len(spawned) != 1 || !strings.Contains(spawned[0].Prompt, "`0023_<name>.sql`") {
		t.Fatalf("spawned %v, want the worker with 0023", spawnIDs(spawned))
	}
}

// In a workspace each child repository the plan's paths lie in gets its own
// reservations, read from its own base, with tracks named relative to it.
func TestDispatchReservesMigrationNumbersPerWorkspaceRepository(t *testing.T) {
	f := newFixture(t)
	f.projects.project = domain.ProjectRecord{
		ID: "proj-1", Path: "/work/suite", Kind: domain.ProjectKindWorkspace,
		Config: domain.ProjectConfig{DefaultBranch: "develop"},
	}
	f.projects.repos = []domain.WorkspaceRepoRecord{
		{ProjectID: "proj-1", Name: "web", RelativePath: "web", RepoOriginURL: "https://github.com/acme/web.git", DefaultBranch: "trunk"},
		{ProjectID: "proj-1", Name: "app", RelativePath: "services/app", RepoOriginURL: "https://github.com/acme/app.git", DefaultBranch: "main"},
		{ProjectID: "proj-1", Name: "docs", RelativePath: "docs", RepoOriginURL: "https://github.com/acme/docs.git", DefaultBranch: "main"},
	}
	f.tasks.input.PlanText = pathsPlan("services/app/db/migrations/*.sql", "web/migrations/*.sql", "web/src/**", "docs/**")
	// The fake names one commit everywhere, so every child lists these.
	f.git.files = map[string][]string{testDispatchSHA: {"db/migrations/001_a.sql", "db/migrations/002_b.sql", "migrations/0005_x.sql"}}
	f.store.add(testEntry("entry-1", t0.Add(-10*time.Minute)))

	f.tick(t, t0)

	want := []domain.LadoMigrationRequest{
		{Repo: "web", Track: "migrations", Floor: 5, Width: 4},
		{Repo: "services/app", Track: "db/migrations", Floor: 2, Width: 3},
	}
	if calls := f.store.ensureCalls(); len(calls) != 1 || !slices.Equal(calls[0], want) {
		t.Fatalf("ensure calls = %+v, want %+v", calls, want)
	}
	spawned := f.sessions.spawned()
	if len(spawned) != 1 {
		t.Fatalf("spawned %v, want the worker", spawnIDs(spawned))
	}
	wantAll(t, "workspace", spawned[0].Prompt, []string{"- `web/migrations/`: `0006_<name>.sql`", "- `services/app/db/migrations/`: `003_<name>.sql`"}, []string{"`docs/"})
}
