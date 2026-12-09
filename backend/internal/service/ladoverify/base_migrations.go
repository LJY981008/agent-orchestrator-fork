package ladoverify

// LADO fork (#128): migration number clashes on the base_branch item. On a
// sequential track (domain.LadoMigrationTrackKind) goose refuses a number
// twice and a number lower than one a database already applied, so a base
// that took, since the head's merge base, a number at least the smallest one
// the head adds breaks the daemon once both merge. That fails as
// base_overlap, with the head's files on the track in the overlap: the
// approval is revoked and a worker takes in the base as for any overlap,
// moving its file to the number LADO reserves anew (record.go).
//
// Only files whose content the tip and the head do not share count, on
// either side: after the PR's own squash merge, or another PR's merge of the
// same file, nothing clashes (#75). A timestamp track follows the
// repository's own rules and its CI.

import (
	"context"
	"slices"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// migrationInput is what migrationClashes reads: the base_branch input, the
// merge base, the remote tip and the head, the paths the head changed since
// the merge base and the migration files the tip added since it (both
// relative to the repository), and the paths the tip and the head differ
// in, read once when asked.
type migrationInput struct {
	in              BaseInput
	base, tip, head string
	onHead          []string
	baseAdded       []string
	differ          func() ([]string, error)
}

// isMigrationFile reports whether p is a numbered file of a migration track.
func isMigrationFile(p string) bool {
	_, ok := domain.LadoMigrationFile(p)
	return ok
}

// addedMigrations returns the migration files to added since from, relative
// to the repository. changed are the paths that differ between them: without
// a migration file among them git is not asked.
func addedMigrations(ctx context.Context, git Git, dir, from, to string, changed []string) ([]string, error) {
	if !slices.ContainsFunc(changed, isMigrationFile) {
		return nil, nil
	}
	added, err := git.AddedPaths(ctx, dir, from, to)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(added, func(p string) bool { return !isMigrationFile(p) }), nil
}

// migrationClashes returns the clashes of the head's new migration files, in
// the order of their tracks. A track's TipMax is the largest number the tip
// has on it, which the task's next reservation must exceed; Track is the
// folder relative to the repository, as reservations keep it, and HeadFiles
// are relative to the project root, as Overlap is.
func migrationClashes(ctx context.Context, git Git, m migrationInput) ([]domain.LadoMigrationClash, error) {
	headAdded, err := addedMigrations(ctx, git, m.in.Dir, m.base, m.head, m.onHead)
	if err != nil || len(headAdded) == 0 || len(m.baseAdded) == 0 {
		return nil, err
	}
	differ, err := m.differ()
	if err != nil {
		return nil, err
	}
	headNew := map[string][]string{}
	headMin := map[string]int64{}
	var tracks []string
	for _, p := range headAdded {
		info, _ := domain.LadoMigrationFile(p)
		if !slices.Contains(differ, p) {
			continue
		}
		if _, seen := headNew[info.Track]; !seen {
			tracks = append(tracks, info.Track)
			headMin[info.Track] = info.Number
		}
		headNew[info.Track] = append(headNew[info.Track], p)
		headMin[info.Track] = min(headMin[info.Track], info.Number)
	}
	tipTop := map[string]int64{}
	for _, p := range m.baseAdded {
		info, _ := domain.LadoMigrationFile(p)
		if !slices.Contains(differ, p) {
			continue
		}
		if top, seen := tipTop[info.Track]; !seen || info.Number > top {
			tipTop[info.Track] = info.Number
		}
	}
	slices.Sort(tracks)
	var clashes []domain.LadoMigrationClash
	for _, track := range tracks {
		top, ok := tipTop[track]
		if !ok || top < headMin[track] {
			continue
		}
		listed, err := git.ListFiles(ctx, m.in.Dir, m.tip, track)
		if err != nil {
			return nil, err
		}
		onTrack := slices.DeleteFunc(listed, func(p string) bool {
			info, ok := domain.LadoMigrationFile(p)
			return !ok || info.Track != track
		})
		if domain.LadoMigrationTrackKind(onTrack) != domain.LadoMigrationSequential {
			continue
		}
		tipMax := top
		for _, p := range onTrack {
			info, _ := domain.LadoMigrationFile(p)
			tipMax = max(tipMax, info.Number)
		}
		files := PrefixPaths(m.in.Prefix, headNew[track])
		slices.Sort(files)
		clashes = append(clashes, domain.LadoMigrationClash{Track: track, HeadFiles: files, TipMax: tipMax})
	}
	return clashes, nil
}
