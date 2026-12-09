package ladoqueue

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// #128 step 15: a run whose session ended and whose PR's base took the
// migration number it holds. Verification renumbers the task's reservation
// on that track when it records the clash (ladoverify, before it stores the
// record, whether the session lives or not); the resolve worker LADO then
// starts for the PR (its merge conflicts and its record fails as
// base_overlap) reads the task's input again, which reads the store, and its
// prompt names the new number and tells it to move the file.
func TestAResolveWorkerHearsTheMigrationNumberVerificationRenumbered(t *testing.T) {
	rf := newResolveFixture(t)
	ctx := context.Background()
	// As ladotask.RunInput reads them: the task's open reservations now.
	rf.tasks.migrations = func(task domain.LadoTaskID) []domain.LadoMigrationReservation { return rf.reservations(t, task) }

	// The dispatch held 0023 on the LADO track above origin/main's 0022.
	if _, err := rf.db.EnsureLadoMigrations(ctx, "task-1",
		[]domain.LadoMigrationRequest{{Track: migrationsLado, Floor: 22, Width: 4}}, t0); err != nil {
		t.Fatalf("reserve 0023: %v", err)
	}
	requireReserved(t, rf.reservations(t, "task-1"), migrationsLado, 23)

	// Another PR merged 0023 into main. Verification records the clash and,
	// as ladoverify's renumberMigrations does, reserves the track again
	// above the tip's largest number, the run's session gone.
	rf.exitRun(t)
	headFile := migrationsLado + "/0023_reservations.sql"
	clash := domain.LadoBaseBranchDetails{
		Branch: "main", Remote: "origin", Advanced: true,
		Overlap: []string{headFile}, OverlapCount: 1,
		MigrationClashes: []domain.LadoMigrationClash{{Track: migrationsLado, HeadFiles: []string{headFile}, TipMax: 23}},
	}
	details, err := json.Marshal(clash)
	if err != nil {
		t.Fatalf("encode the clash: %v", err)
	}
	if _, err := rf.db.RenumberLadoMigration(ctx, "task-1",
		domain.LadoMigrationRequest{Track: migrationsLado, Floor: 23, Width: 4}, t0.Add(90*time.Second)); err != nil {
		t.Fatalf("renumber past 0023: %v", err)
	}
	requireReserved(t, rf.reservations(t, "task-1"), migrationsLado, 24)
	if _, err := rf.db.UpsertLadoVerification(ctx, domain.LadoVerification{
		ExecutionSessionID: rf.exec, HeadSHA: rf.head, PRURL: "https://github.com/acme/app/pull/7", ComputedAt: t0.Add(90 * time.Second),
		Items: []domain.LadoVerifyItem{{
			Kind: domain.LadoVerifyBaseBranch, Outcome: domain.LadoVerifyFail, Code: domain.LadoCodeBaseOverlap, Details: details,
		}},
	}); err != nil {
		t.Fatalf("record the base_overlap: %v", err)
	}

	rf.tick(t, t0.Add(2*time.Minute))

	spawns := rf.resolveSpawns()
	if len(spawns) != 1 {
		t.Fatalf("resolve workers = %d, want one", len(spawns))
	}
	prompt := spawns[0].Prompt
	for _, want := range []string{
		"## Migration numbers LADO reserved",
		"- `" + migrationsLado + "/`: `0024_<name>.sql`",
		"move it to the reserved number with `git mv`",
		"the task's own file takes the reserved number",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("the resolve prompt misses %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "`0023_<name>.sql`") {
		t.Fatalf("the resolve prompt still names the released 0023:\n%s", prompt)
	}
}
