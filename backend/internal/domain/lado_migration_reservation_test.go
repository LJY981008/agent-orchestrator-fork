package domain_test

import (
	"os"
	"path"
	"slices"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

const (
	ladoTrack = "backend/internal/storage/sqlite/migrations_lado"
	mainTrack = "backend/internal/storage/sqlite/migrations"
)

func TestLadoMigrationFile(t *testing.T) {
	cases := []struct {
		path string
		want domain.LadoMigrationFileInfo
		ok   bool
	}{
		{ladoTrack + "/0022_lado_chat_retention.sql", domain.LadoMigrationFileInfo{Track: ladoTrack, Number: 22, Width: 4}, true},
		{mainTrack + "/20261208081618535_drop_fork_turn_sequence_indexes.sql", domain.LadoMigrationFileInfo{Track: mainTrack, Number: 20261208081618535, Width: 17}, true},
		{"migrations/001_init.sql", domain.LadoMigrationFileInfo{Track: "migrations", Number: 1, Width: 3}, true},
		{"db/migrations-v2/12_x.sql", domain.LadoMigrationFileInfo{Track: "db/migrations-v2", Number: 12, Width: 2}, true},
		{ladoTrack + "/0022_lado_chat_retention.go", domain.LadoMigrationFileInfo{}, false},
		{ladoTrack + "/x_0022.sql", domain.LadoMigrationFileInfo{}, false},
		{ladoTrack + "/sub/0001_x.sql", domain.LadoMigrationFileInfo{}, false},
		{"backend/internal/storage/sqlite/queries/0001_x.sql", domain.LadoMigrationFileInfo{}, false},
		{"premigrations/0001_x.sql", domain.LadoMigrationFileInfo{}, false},
		{"migrations/99999999999999999999_x.sql", domain.LadoMigrationFileInfo{}, false},
	}
	for _, tc := range cases {
		got, ok := domain.LadoMigrationFile(tc.path)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("LadoMigrationFile(%q) = %+v, %v; want %+v, %v", tc.path, got, ok, tc.want, tc.ok)
		}
	}
}

// listTrack reads a track folder of this repository as a file list relative
// to the repository root.
func listTrack(t *testing.T, folder string) []string {
	t.Helper()
	entries, err := os.ReadDir(path.Join("..", "..", "..", folder))
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, entry := range entries {
		files = append(files, folder+"/"+entry.Name())
	}
	return files
}

// This repository: migrations_lado is a sequential track with four digits,
// migrations a timestamp track although its older files are NNNN.
func TestLadoMigrationTrackKindOfThisRepository(t *testing.T) {
	lado := listTrack(t, "backend/internal/storage/sqlite/migrations_lado")
	if got := domain.LadoMigrationTrackKind(lado); got != domain.LadoMigrationSequential {
		t.Fatalf("migrations_lado kind = %q", got)
	}
	main := listTrack(t, "backend/internal/storage/sqlite/migrations")
	if !slices.Contains(main, mainTrack+"/0001_init.sql") {
		t.Fatal("the main track lost its NNNN files; the case below no longer mixes them")
	}
	if got := domain.LadoMigrationTrackKind(main); got != domain.LadoMigrationTimestamp {
		t.Fatalf("migrations kind = %q", got)
	}

	tracks := domain.LadoMigrationTracks(append(slices.Clone(main), lado...))
	if len(tracks) != 2 || tracks[0].Folder != mainTrack || tracks[1].Folder != ladoTrack {
		t.Fatalf("tracks = %+v", tracks)
	}
	if tracks[1].Kind != domain.LadoMigrationSequential || tracks[1].Width != 4 || tracks[1].Max < 22 {
		t.Fatalf("migrations_lado track = %+v", tracks[1])
	}
	if tracks[0].Kind != domain.LadoMigrationTimestamp || tracks[0].Width != 17 {
		t.Fatalf("migrations track = %+v", tracks[0])
	}
}

func TestLadoMigrationTracks(t *testing.T) {
	files := []string{
		"README.md",
		ladoTrack + "/0002_b.sql",
		mainTrack + "/0001_init.sql",
		ladoTrack + "/0010_c.sql",
		ladoTrack + "/0001_a.sql",
		mainTrack + "/20261205130000000_x.sql",
		mainTrack + "/0216_y.sql",
	}
	got := domain.LadoMigrationTracks(files)
	want := []domain.LadoMigrationTrack{
		{Folder: mainTrack, Kind: domain.LadoMigrationTimestamp, Max: 20261205130000000, Width: 17},
		{Folder: ladoTrack, Kind: domain.LadoMigrationSequential, Max: 10, Width: 4},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("LadoMigrationTracks = %+v, want %+v", got, want)
	}
	if got := domain.LadoMigrationTrackKind([]string{"README.md"}); got != "" {
		t.Fatalf("kind of no migration files = %q, want empty", got)
	}
	if got := domain.LadoMigrationTracks(nil); len(got) != 0 {
		t.Fatalf("LadoMigrationTracks(nil) = %v", got)
	}
}

func TestLadoPlanMigrationTracks(t *testing.T) {
	folders := []string{mainTrack, ladoTrack}
	cases := []struct {
		name string
		plan []string
		want []string
	}{
		{"track glob", []string{ladoTrack + "/*.sql"}, []string{ladoTrack}},
		{"track folder", []string{ladoTrack}, []string{ladoTrack}},
		{"one file", []string{ladoTrack + "/0023_x.sql"}, []string{ladoTrack}},
		{"without case", []string{"Backend/internal/storage/sqlite/MIGRATIONS_LADO/*.sql"}, []string{ladoTrack}},
		{"both tracks", []string{mainTrack + "/*.sql", ladoTrack + "/**"}, []string{mainTrack, ladoTrack}},
		{"wide glob", []string{"backend/**", "backend/internal/storage/sqlite/**"}, nil},
		{"sibling", []string{"backend/internal/storage/sqlite/migrations_lado_x/*.sql", "backend/internal/storage/sqlite/migrate.go"}, nil},
		{"tests beside the track", []string{"backend/internal/storage/sqlite/lado_migrate_x_test.go"}, nil},
		{"no paths", nil, nil},
	}
	for _, tc := range cases {
		if got := domain.LadoPlanMigrationTracks(tc.plan, folders); !slices.Equal(got, tc.want) {
			t.Fatalf("%s: LadoPlanMigrationTracks(%v) = %v, want %v", tc.name, tc.plan, got, tc.want)
		}
	}
	// A folder without migration files is no track: it is not among the
	// folders LadoMigrationTracks finds, so the plan names none.
	newFolder := "db/migrations"
	folders = nil
	for _, track := range domain.LadoMigrationTracks([]string{newFolder + "/README.md"}) {
		folders = append(folders, track.Folder)
	}
	if got := domain.LadoPlanMigrationTracks([]string{newFolder + "/*.sql"}, folders); len(got) != 0 {
		t.Fatalf("a new empty folder is a track: %v", got)
	}
}

func TestLadoMigrationReservation(t *testing.T) {
	at := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	r := domain.LadoMigrationReservation{Track: ladoTrack, Number: 23, Width: 4, ReservedAt: at}
	if !r.Open() || r.Prefix() != "0023_" || r.FileName("lado_migration_reservations") != "0023_lado_migration_reservations.sql" {
		t.Fatalf("reservation = %+v, prefix %q", r, r.Prefix())
	}
	r.ReleasedAt, r.ReleasedReason = &at, domain.LadoMigrationRenumbered
	if r.Open() {
		t.Fatal("a released reservation is open")
	}
	wide := domain.LadoMigrationReservation{Number: 12345, Width: 4}
	if wide.Prefix() != "12345_" {
		t.Fatalf("prefix of a number wider than the track = %q", wide.Prefix())
	}
	for _, reason := range []domain.LadoMigrationReleaseReason{domain.LadoMigrationCancelled, domain.LadoMigrationSuperseded, domain.LadoMigrationRenumbered} {
		if !reason.Valid() {
			t.Fatalf("%q is not valid", reason)
		}
	}
	if domain.LadoMigrationCancelled != "cancelled" || domain.LadoMigrationSuperseded != "superseded" || domain.LadoMigrationRenumbered != "renumbered" {
		t.Fatal("the release reasons changed; the store keeps them")
	}
	if domain.LadoMigrationReleaseReason("merged").Valid() || domain.LadoMigrationReleaseReason("").Valid() {
		t.Fatal("an unknown reason is valid")
	}
}

// #128 added migrationClashes last to the base_branch details: empty, a
// record's content and hash stay as they were; set, it comes last with its
// head files as a list.
func TestLadoBaseBranchDetailsMigrationClashesKeepOldHashes(t *testing.T) {
	legacy := `{"branch":"main","remote":"origin","moved":[],"alreadyOnBase":false,"dispatchCommit":"","deleted":false}`
	for _, clashes := range [][]domain.LadoMigrationClash{nil, {}} {
		item, err := domain.NewLadoVerifyItem(domain.LadoVerifyBaseBranch, domain.LadoVerifyPass, domain.LadoCodeNoLocalBranch,
			domain.LadoBaseBranchDetails{Branch: "main", Remote: "origin", MigrationClashes: clashes})
		if err != nil || string(item.Details) != legacy {
			t.Fatalf("details = %s (%v), want %s", item.Details, err, legacy)
		}
	}
	const wantSHA = "13c8fd899ec18cbd14d62756d40f53903f73fa31b95f1112bb01e905b76f12d3"
	if got := ladoVerifySHA(t, fixedLadoVerification(t, fixedLadoVerifyDetails())); got != wantSHA {
		t.Fatalf("SHA256 of the fixed record = %s, want %s", got, wantSHA)
	}

	clashes := []domain.LadoMigrationClash{{Track: ladoTrack, TipMax: 23}}
	set, err := domain.NewLadoVerifyItem(domain.LadoVerifyBaseBranch, domain.LadoVerifyFail, domain.LadoCodeBaseOverlap,
		domain.LadoBaseBranchDetails{
			Branch: "main", Remote: "origin", Advanced: true, AdvancedTip: "abc",
			Overlap: []string{ladoTrack + "/0023_x.sql"}, OverlapCount: 1, MigrationClashes: clashes,
		})
	want := `{"branch":"main","remote":"origin","moved":[],"alreadyOnBase":false,"dispatchCommit":"","deleted":false,` +
		`"advanced":true,"advancedTip":"abc","overlap":["` + ladoTrack + `/0023_x.sql"],"overlapCount":1,` +
		`"migrationClashes":[{"track":"` + ladoTrack + `","headFiles":[],"tipMax":23}]}`
	if err != nil || string(set.Details) != want {
		t.Fatalf("details = %s (%v), want %s", set.Details, err, want)
	}
	if clashes[0].HeadFiles != nil {
		t.Fatal("NewLadoVerifyItem changed the caller's clashes")
	}
}
