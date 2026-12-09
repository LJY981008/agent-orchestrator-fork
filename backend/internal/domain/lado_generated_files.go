package domain

import "slices"

// LadoGeneratedFiles is one entry of a project's generated files (#128):
// the globs of files a command writes, and that command, which a worker runs
// from the repository root. Part workers do not commit these files; the
// integration worker (the single worker in its last step) merges the latest
// base and runs the command once, so parallel work does not conflict on them.
type LadoGeneratedFiles struct {
	Paths   []string `json:"paths"`
	Command string   `json:"command"`
}

// LadoDefaultGeneratedFiles are this repository's generated files, which
// LADO uses until a project can set its own. frontend/src/renderer/
// routeTree.gen.ts is left out on purpose: only the renderer's vite build
// writes it (docs/LJY-PRD/TDD.md §1.3).
var LadoDefaultGeneratedFiles = []LadoGeneratedFiles{
	{Paths: []string{"backend/internal/storage/sqlite/gen/**"}, Command: "npm run sqlc"},
	{Paths: []string{"backend/internal/httpd/apispec/openapi.yaml", "frontend/src/api/schema.ts"}, Command: "npm run api"},
	{Paths: []string{"frontend/src/main/tray-catalog.generated.ts"}, Command: "node frontend/scripts/sync-tray-catalog.mjs"},
}

// GeneratedFiles returns the project's generated files. Projects cannot edit
// the list yet, so it is always LadoDefaultGeneratedFiles; a project whose
// plan names none of them gets no entry (LadoGeneratedFilesFor).
func (s LadoProjectSettings) GeneratedFiles() []LadoGeneratedFiles {
	return ladoCloneGeneratedFiles(LadoDefaultGeneratedFiles)
}

// OverlapGlobs returns the globs whose overlap does not count: the project's
// ignore globs (or the defaults) and every generated file's globs, which a
// project that set its own ignore globs keeps too. The result is a new slice.
func (s LadoProjectSettings) OverlapGlobs() []string {
	globs := slices.Clone(s.OverlapIgnoreOrDefault())
	for _, entry := range s.GeneratedFiles() {
		for _, glob := range entry.Paths {
			if !slices.Contains(globs, glob) {
				globs = append(globs, glob)
			}
		}
	}
	return globs
}

// LadoGeneratedFilesFor returns the entries with a glob that may name a file
// one of the plan's paths names (LadoGlobsOverlap), in their order: the
// generated files a worker of that plan may change and must regenerate.
func LadoGeneratedFilesFor(entries []LadoGeneratedFiles, planPaths []string) []LadoGeneratedFiles {
	var out []LadoGeneratedFiles
	for _, entry := range entries {
		if ladoGeneratedEntryTouched(entry, planPaths) {
			out = append(out, LadoGeneratedFiles{Paths: slices.Clone(entry.Paths), Command: entry.Command})
		}
	}
	return out
}

// LadoGeneratedGlobs returns every glob of the entries, each once.
func LadoGeneratedGlobs(entries []LadoGeneratedFiles) []string {
	var globs []string
	for _, entry := range entries {
		for _, glob := range entry.Paths {
			if !slices.Contains(globs, glob) {
				globs = append(globs, glob)
			}
		}
	}
	return globs
}

func ladoGeneratedEntryTouched(entry LadoGeneratedFiles, planPaths []string) bool {
	for _, glob := range entry.Paths {
		for _, planPath := range planPaths {
			if LadoGlobsOverlap(glob, planPath) {
				return true
			}
		}
	}
	return false
}

func ladoCloneGeneratedFiles(entries []LadoGeneratedFiles) []LadoGeneratedFiles {
	out := make([]LadoGeneratedFiles, len(entries))
	for i, entry := range entries {
		out[i] = LadoGeneratedFiles{Paths: slices.Clone(entry.Paths), Command: entry.Command}
	}
	return out
}
