package domain_test

import (
	"slices"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// #128: a project that set its own overlap ignore globs, without the
// generated files, still has them left out of overlap.
func TestLadoOverlapGlobsKeepGeneratedFiles(t *testing.T) {
	custom := domain.LadoProjectSettings{OverlapIgnore: []string{"docs/**"}}
	globs := custom.OverlapGlobs()
	for _, want := range []string{
		"docs/**",
		"backend/internal/storage/sqlite/gen/**",
		"backend/internal/httpd/apispec/openapi.yaml",
		"frontend/src/api/schema.ts",
		"frontend/src/main/tray-catalog.generated.ts",
	} {
		if !slices.Contains(globs, want) {
			t.Fatalf("OverlapGlobs() = %v, missing %q", globs, want)
		}
	}
	if slices.Contains(globs, "DESIGN.md") {
		t.Fatalf("OverlapGlobs() = %v kept a default the project replaced", globs)
	}
	if !slices.Equal(custom.OverlapIgnore, []string{"docs/**"}) {
		t.Fatalf("OverlapGlobs changed the project's globs: %v", custom.OverlapIgnore)
	}

	// The generated globs keep a regenerated file out of overlap whatever
	// the project ignores.
	plan := []string{"backend/internal/httpd/apispec/openapi.yaml", "frontend/src/api/schema.ts"}
	if a, b, ok := domain.LadoPathsOverlap(plan, plan, globs); ok {
		t.Fatalf("generated files overlap: %q and %q", a, b)
	}
	if _, _, ok := domain.LadoPathsOverlap(plan, plan, custom.OverlapIgnoreOrDefault()); !ok {
		t.Fatal("the project's own globs alone should not cover the generated files")
	}

	// Defaults: each glob once, and the default list itself stays as it was.
	defaults := domain.LadoProjectSettings{}.OverlapGlobs()
	for _, glob := range defaults {
		if count := len(slices.DeleteFunc(slices.Clone(defaults), func(g string) bool { return g != glob })); count != 1 {
			t.Fatalf("OverlapGlobs() lists %q %d times", glob, count)
		}
	}
	before := slices.Clone(domain.LadoDefaultOverlapIgnore)
	_ = append(domain.LadoProjectSettings{}.OverlapGlobs(), "x/**")
	if !slices.Equal(before, domain.LadoDefaultOverlapIgnore) {
		t.Fatal("OverlapGlobs changed LadoDefaultOverlapIgnore")
	}
}

// The main migration track's ledger only grows by a line per migration and
// is left out of overlap by default.
func TestLadoDefaultOverlapIgnoreHasMigrationLedger(t *testing.T) {
	ledger := "backend/internal/storage/sqlite/migrate_burned_versions_test.go"
	if !slices.Contains(domain.LadoDefaultOverlapIgnore, ledger) {
		t.Fatalf("LadoDefaultOverlapIgnore = %v, missing %s", domain.LadoDefaultOverlapIgnore, ledger)
	}
	if _, _, ok := domain.LadoPathsOverlap([]string{ledger}, []string{ledger}, domain.LadoDefaultOverlapIgnore); ok {
		t.Fatal("the ledger still overlaps")
	}
}

func TestLadoGeneratedFilesFor(t *testing.T) {
	entries := domain.LadoProjectSettings{}.GeneratedFiles()
	if len(entries) != 3 {
		t.Fatalf("GeneratedFiles() = %v, want the 3 default entries", entries)
	}
	commands := func(got []domain.LadoGeneratedFiles) []string {
		var out []string
		for _, entry := range got {
			out = append(out, entry.Command)
		}
		return out
	}
	cases := []struct {
		name string
		plan []string
		want []string
	}{
		{"store", []string{"backend/internal/storage/sqlite/queries/x.sql", "backend/internal/storage/sqlite/gen/**"}, []string{"npm run sqlc"}},
		{"wide backend glob", []string{"backend/internal/storage/sqlite/**"}, []string{"npm run sqlc"}},
		{"api", []string{"backend/internal/httpd/controllers/x.go", "frontend/src/api/schema.ts"}, []string{"npm run api"}},
		{"tray", []string{"frontend/src/main/**"}, []string{"node frontend/scripts/sync-tray-catalog.mjs"}},
		{"everything", []string{"backend/**", "frontend/**"}, []string{"npm run sqlc", "npm run api", "node frontend/scripts/sync-tray-catalog.mjs"}},
		{"another project", []string{"src/**", "migrations/*.sql", "package.json"}, nil},
		{"no paths", nil, nil},
	}
	for _, tc := range cases {
		if got := commands(domain.LadoGeneratedFilesFor(entries, tc.plan)); !slices.Equal(got, tc.want) {
			t.Fatalf("%s: LadoGeneratedFilesFor(%v) = %v, want %v", tc.name, tc.plan, got, tc.want)
		}
	}

	// The result is a copy: changing it leaves the defaults as they were.
	got := domain.LadoGeneratedFilesFor(entries, []string{"frontend/src/api/schema.ts"})
	got[0].Paths[0] = "changed"
	if domain.LadoDefaultGeneratedFiles[1].Paths[0] != "backend/internal/httpd/apispec/openapi.yaml" {
		t.Fatal("LadoGeneratedFilesFor shares its paths with the defaults")
	}
	if globs := domain.LadoGeneratedGlobs(entries); len(globs) != 4 || globs[0] != "backend/internal/storage/sqlite/gen/**" {
		t.Fatalf("LadoGeneratedGlobs = %v", globs)
	}
}
