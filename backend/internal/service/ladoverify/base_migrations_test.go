package ladoverify

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// The repository paths of #128's tests: this repository's LADO track, its
// main (timestamp) track and that track's ledger, and two generated files.
const (
	migLadoTrack = "backend/internal/storage/sqlite/migrations_lado"
	migMainTrack = "backend/internal/storage/sqlite/migrations"
	migLedger    = "backend/internal/storage/sqlite/migrate_burned_versions_test.go"
	migOpenAPI   = "backend/internal/httpd/apispec/openapi.yaml"
	migSchema    = "frontend/src/api/schema.ts"
)

// migrationRepo is a testRepo whose origin main holds LADO migrations up to
// 0022, a timestamp track with its ledger and the generated API files, with
// work, the worker's worktree on lado/work.
type migrationRepo struct {
	*testRepo
	work string
}

func newMigrationRepo(t *testing.T) *migrationRepo {
	t.Helper()
	r := newTestRepo(t, t0.Add(-2*time.Hour))
	r.write(r.upstream, migLadoTrack+"/0021_lado_a.sql", "-- a\n")
	r.write(r.upstream, migLadoTrack+"/0022_lado_b.sql", "-- b\n")
	r.write(r.upstream, migMainTrack+"/0001_init.sql", "-- init\n")
	r.write(r.upstream, migMainTrack+"/20261208081618535_drop.sql", "-- drop\n")
	r.write(r.upstream, migLedger, "package sqlite\n\nvar shippedMigrations = []int64{\n\t20261208081618535,\n}\n")
	r.write(r.upstream, migOpenAPI, "openapi: 3.1.0\npaths: {}\n")
	r.write(r.upstream, migSchema, "export interface paths {}\n")
	r.commit(t0.Add(-90*time.Minute), r.upstream, "Add migrations")
	r.publish(t0.Add(-90 * time.Minute))
	r.git(t0.Add(-80*time.Minute), r.dir, "fetch", "-q", "origin")
	return &migrationRepo{testRepo: r, work: r.worktree(t0.Add(time.Minute), "lado/work")}
}

// head commits files to the worker's branch and returns the head.
func (r *migrationRepo) head(files map[string]string) string {
	r.t.Helper()
	for path, content := range files {
		r.write(r.work, path, content)
	}
	return r.commit(t0.Add(2*time.Minute), r.work, "feat: 작업을 더한다")
}

// merge lets another PR change files on origin's main, fetches it into the
// developer's clone and returns the remote tip.
func (r *migrationRepo) merge(files map[string]string) string {
	r.t.Helper()
	for path, content := range files {
		r.write(r.upstream, path, content)
	}
	r.commit(t0.Add(3*time.Minute), r.upstream, "Merge another PR")
	return r.fetchTip()
}

func (r *migrationRepo) fetchTip() string {
	r.t.Helper()
	r.publish(t0.Add(4 * time.Minute))
	r.git(t0.Add(4*time.Minute), r.dir, "fetch", "-q", "origin")
	return r.git(t0, r.dir, "rev-parse", "refs/remotes/origin/main")
}

// squashHead merges the head into origin's main as the host's squash merge
// does.
func (r *migrationRepo) squashHead() {
	r.t.Helper()
	r.git(t0.Add(3*time.Minute), r.upstream, "fetch", "-q", r.dir, "lado/work")
	r.git(t0.Add(3*time.Minute), r.upstream, "merge", "-q", "--squash", "FETCH_HEAD")
	r.commit(t0.Add(3*time.Minute), r.upstream, "feat: 작업을 더한다 (#9)")
}

func (r *migrationRepo) input(head string, affected []string, ignore []string) BaseInput {
	return BaseInput{Dir: r.dir, Branch: "main", Remote: "origin", HeadSHA: head, StartedAt: t0, Affected: affected, Ignore: ignore}
}

func evaluateMigrationBase(t *testing.T, in BaseInput) domain.LadoVerifyItem {
	t.Helper()
	item, err := EvaluateBase(context.Background(), ExecGit{}, in)
	if err != nil {
		t.Fatalf("EvaluateBase = %v", err)
	}
	return item
}

func expectBase(t *testing.T, got domain.LadoVerifyItem, outcome domain.LadoVerifyOutcome, code string, details domain.LadoBaseBranchDetails) {
	t.Helper()
	want, err := domain.NewLadoVerifyItem(domain.LadoVerifyBaseBranch, outcome, code, details)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("base_branch = %s %q %s\nwant %s %q %s", got.Outcome, got.Code, got.Details, want.Outcome, want.Code, want.Details)
	}
}

// #128: two tasks change the generated API files, and one merges first. The
// other's head does not overlap on them, even in a project that set its own
// ignore globs without them.
func TestBaseOverlapLeavesOutGeneratedFiles(t *testing.T) {
	r := newMigrationRepo(t)
	head := r.head(map[string]string{
		migOpenAPI:            "openapi: 3.1.0\npaths:\n  /head: {}\n",
		migSchema:             "export interface paths { \"/head\": {} }\n",
		"backend/api/head.go": "package api\n",
	})
	tip := r.merge(map[string]string{
		migOpenAPI: "openapi: 3.1.0\npaths:\n  /other: {}\n",
		migSchema:  "export interface paths { \"/other\": {} }\n",
	})
	affected := []string{"backend/api/**", migOpenAPI, migSchema}
	advanced := domain.LadoBaseBranchDetails{Branch: "main", Remote: "origin", Advanced: true, AdvancedTip: tip}
	for name, settings := range map[string]domain.LadoProjectSettings{
		"default ignore globs": {},
		"the project's own":    {OverlapIgnore: []string{"*.lock"}},
		"no ignore globs":      {OverlapIgnore: []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			item := evaluateMigrationBase(t, r.input(head, affected, settings.OverlapGlobs()))
			expectBase(t, item, domain.LadoVerifyConfirm, domain.LadoCodeBaseAdvanced, advanced)
		})
	}
	// The project's own globs alone, as before #128, let them overlap.
	item := evaluateMigrationBase(t, r.input(head, affected, []string{"*.lock"}))
	expectBase(t, item, domain.LadoVerifyFail, domain.LadoCodeBaseOverlap, domain.LadoBaseBranchDetails{
		Branch: "main", Remote: "origin", Advanced: true, AdvancedTip: tip,
		Overlap: []string{migOpenAPI, migSchema}, OverlapCount: 2,
	})
}

// #128: on a sequential track, a number the base took at or above the
// head's new one fails as base_overlap with the head's file; a lower one,
// a timestamp track and the head's own or the same content do not.
func TestBaseMigrationNumberClash(t *testing.T) {
	affected := []string{migLadoTrack + "/*.sql", "backend/internal/service/**"}
	ignore := domain.LadoProjectSettings{}.OverlapGlobs()
	headFile := migLadoTrack + "/0023_lado_head.sql"
	headFiles := map[string]string{headFile: "-- head\n", "backend/internal/service/head.go": "package service\n"}
	clash := func(tip string, tipMax int64, overlap ...string) domain.LadoBaseBranchDetails {
		return domain.LadoBaseBranchDetails{
			Branch: "main", Remote: "origin", Advanced: true, AdvancedTip: tip, Overlap: overlap, OverlapCount: len(overlap),
			MigrationClashes: []domain.LadoMigrationClash{{Track: migLadoTrack, HeadFiles: []string{headFile}, TipMax: tipMax}},
		}
	}
	advanced := func(tip string) domain.LadoBaseBranchDetails {
		return domain.LadoBaseBranchDetails{Branch: "main", Remote: "origin", Advanced: true, AdvancedTip: tip}
	}

	t.Run("the same number", func(t *testing.T) {
		r := newMigrationRepo(t)
		head := r.head(headFiles)
		tip := r.merge(map[string]string{migLadoTrack + "/0023_lado_other.sql": "-- other\n"})
		item := evaluateMigrationBase(t, r.input(head, affected, ignore))
		expectBase(t, item, domain.LadoVerifyFail, domain.LadoCodeBaseOverlap, clash(tip, 23, headFile))
	})

	t.Run("a higher number", func(t *testing.T) {
		r := newMigrationRepo(t)
		head := r.head(headFiles)
		tip := r.merge(map[string]string{migLadoTrack + "/0024_lado_other.sql": "-- other\n"})
		item := evaluateMigrationBase(t, r.input(head, affected, ignore))
		expectBase(t, item, domain.LadoVerifyFail, domain.LadoCodeBaseOverlap, clash(tip, 24, headFile))
	})

	t.Run("only a lower number", func(t *testing.T) {
		r := newMigrationRepo(t)
		head := r.head(map[string]string{migLadoTrack + "/0024_lado_head.sql": "-- head\n"})
		tip := r.merge(map[string]string{migLadoTrack + "/0023_lado_other.sql": "-- other\n"})
		item := evaluateMigrationBase(t, r.input(head, affected, ignore))
		expectBase(t, item, domain.LadoVerifyConfirm, domain.LadoCodeBaseAdvanced, advanced(tip))
	})

	t.Run("the head changed the same file", func(t *testing.T) {
		r := newMigrationRepo(t)
		head := r.head(headFiles)
		tip := r.merge(map[string]string{headFile: "-- other\n"})
		item := evaluateMigrationBase(t, r.input(head, affected, ignore))
		expectBase(t, item, domain.LadoVerifyFail, domain.LadoCodeBaseOverlap, clash(tip, 23, headFile))
	})

	t.Run("an older file the base changed", func(t *testing.T) {
		// Not an addition: a change to a file the plan names overlaps as
		// before.
		r := newMigrationRepo(t)
		head := r.head(map[string]string{migLadoTrack + "/0024_lado_head.sql": "-- head\n"})
		tip := r.merge(map[string]string{migLadoTrack + "/0022_lado_b.sql": "-- b changed\n"})
		item := evaluateMigrationBase(t, r.input(head, affected, ignore))
		expectBase(t, item, domain.LadoVerifyFail, domain.LadoCodeBaseOverlap, domain.LadoBaseBranchDetails{
			Branch: "main", Remote: "origin", Advanced: true, AdvancedTip: tip,
			Overlap: []string{migLadoTrack + "/0022_lado_b.sql"}, OverlapCount: 1,
		})
	})

	t.Run("timestamp files and ledger lines on both sides", func(t *testing.T) {
		r := newMigrationRepo(t)
		head := r.head(map[string]string{
			migMainTrack + "/20261209010000000_head.sql": "-- head\n",
			migLedger: "package sqlite\n\nvar shippedMigrations = []int64{\n\t20261208081618535,\n\t20261209010000000,\n}\n",
		})
		tip := r.merge(map[string]string{
			migMainTrack + "/20261209020000000_other.sql": "-- other\n",
			migLedger: "package sqlite\n\nvar shippedMigrations = []int64{\n\t20261208081618535,\n\t20261209020000000,\n}\n",
		})
		in := r.input(head, []string{migMainTrack + "/*.sql", migLedger}, ignore)
		item := evaluateMigrationBase(t, in)
		expectBase(t, item, domain.LadoVerifyConfirm, domain.LadoCodeBaseAdvanced, advanced(tip))
	})

	t.Run("the PR's own squash merge", func(t *testing.T) {
		r := newMigrationRepo(t)
		head := r.head(headFiles)
		r.squashHead()
		tip := r.fetchTip()
		item := evaluateMigrationBase(t, r.input(head, affected, ignore))
		expectBase(t, item, domain.LadoVerifyConfirm, domain.LadoCodeBaseAdvanced, advanced(tip))
		// A higher number after it does not clash with the merged file.
		tip = r.merge(map[string]string{migLadoTrack + "/0024_lado_other.sql": "-- other\n"})
		item = evaluateMigrationBase(t, r.input(head, affected, ignore))
		expectBase(t, item, domain.LadoVerifyConfirm, domain.LadoCodeBaseAdvanced, advanced(tip))
	})

	t.Run("another PR's same file", func(t *testing.T) {
		r := newMigrationRepo(t)
		head := r.head(headFiles)
		tip := r.merge(map[string]string{headFile: "-- head\n"})
		item := evaluateMigrationBase(t, r.input(head, affected, ignore))
		expectBase(t, item, domain.LadoVerifyConfirm, domain.LadoCodeBaseAdvanced, advanced(tip))
	})

	t.Run("a workspace repository", func(t *testing.T) {
		r := newMigrationRepo(t)
		head := r.head(headFiles)
		tip := r.merge(map[string]string{migLadoTrack + "/0023_lado_other.sql": "-- other\n"})
		in := r.input(head, []string{"back/" + migLadoTrack + "/*.sql"}, ignore)
		in.Prefix = "back"
		item := evaluateMigrationBase(t, in)
		// The track stays relative to the repository, as reservations
		// keep it; the files are from the project root, as Overlap is.
		expectBase(t, item, domain.LadoVerifyFail, domain.LadoCodeBaseOverlap, domain.LadoBaseBranchDetails{
			Branch: "main", Remote: "origin", Advanced: true, AdvancedTip: tip,
			Overlap: []string{"back/" + headFile}, OverlapCount: 1,
			MigrationClashes: []domain.LadoMigrationClash{{Track: migLadoTrack, HeadFiles: []string{"back/" + headFile}, TipMax: 23}},
		})
	})
}

// #128: the git reads the clash check takes.
func TestExecGitAddedPathsAndListFiles(t *testing.T) {
	r := newMigrationRepo(t)
	base := r.git(t0, r.dir, "rev-parse", "refs/remotes/origin/main")
	r.git(t0.Add(2*time.Minute), r.work, "mv", migLadoTrack+"/0022_lado_b.sql", migLadoTrack+"/0023_lado_b.sql")
	head := r.head(map[string]string{migLadoTrack + "/0024_lado_new.sql": "-- new\n", "README.md": "# app, changed\n"})
	ctx := context.Background()
	added, err := ExecGit{}.AddedPaths(ctx, r.dir, base, head)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{migLadoTrack + "/0023_lado_b.sql", migLadoTrack + "/0024_lado_new.sql"}; !reflect.DeepEqual(added, want) {
		t.Errorf("AddedPaths = %q, want %q", added, want)
	}
	files, err := ExecGit{}.ListFiles(ctx, r.dir, head, migLadoTrack+"/")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{migLadoTrack + "/0021_lado_a.sql", migLadoTrack + "/0023_lado_b.sql", migLadoTrack + "/0024_lado_new.sql"}
	if !reflect.DeepEqual(files, want) {
		t.Errorf("ListFiles = %q, want %q", files, want)
	}
	if _, err := (ExecGit{}).ListFiles(ctx, r.dir, "main", migLadoTrack); err == nil {
		t.Error("ListFiles took a ref that is not a commit id")
	}
}
