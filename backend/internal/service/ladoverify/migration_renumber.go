package ladoverify

// LADO fork (#128): when the base_branch item fails on a migration number
// clash (base_migrations.go), LADO reserves the task a new number on that
// track before it stores the record, whether the worker session lives or
// not: a live worker's fix request and a resolve worker's instructions
// (ladoqueue, which reads the task's reservations) then name the same new
// number. Only the clashing track of the PR's repository is renumbered; the
// task's other reservations stay. A failure is logged and tried again on the
// next pass, which computes the same clash.

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// overlapClashes returns the migration clashes of a base_branch item that
// fails as base_overlap, or none.
func overlapClashes(item domain.LadoVerifyItem) ([]domain.LadoMigrationClash, error) {
	if item.Kind != domain.LadoVerifyBaseBranch || item.Outcome != domain.LadoVerifyFail || item.Code != domain.LadoCodeBaseOverlap {
		return nil, nil
	}
	var details domain.LadoBaseBranchDetails
	if err := json.Unmarshal(item.Details, &details); err != nil {
		return nil, err
	}
	return details.MigrationClashes, nil
}

// renumberMigrations reserves the task a number above each clash's TipMax on
// its track in the PR's repository.
func (s *Service) renumberMigrations(ctx context.Context, in headInputs, items []domain.LadoVerifyItem) {
	for _, item := range items {
		clashes, err := overlapClashes(item)
		if err != nil {
			s.deps.Log.Warn("LADO could not read a migration number clash", "session", in.exec.SessionID, "head", in.head, "err", err)
			continue
		}
		for _, clash := range clashes {
			req := domain.LadoMigrationRequest{Repo: reservationRepo(in.prefix), Track: clash.Track, Floor: clash.TipMax, Width: clashWidth(clash)}
			r, err := s.deps.Store.RenumberLadoMigration(ctx, in.exec.TaskID, req, s.now())
			if err != nil {
				s.deps.Log.Warn("LADO could not reserve a new migration number; it tries again", "session", in.exec.SessionID,
					"task", in.exec.TaskID, "repo", in.prefix, "track", clash.Track, "err", err)
				continue
			}
			s.deps.Log.Info("LADO reserved a migration number past the base's", "session", in.exec.SessionID, "task", in.exec.TaskID,
				"repo", in.prefix, "track", clash.Track, "tipMax", clash.TipMax, "number", r.Number)
		}
	}
}

// clashWidth is how many digits the track's numbers have: those of the
// head's files, or of the base's largest number when it has more.
func clashWidth(clash domain.LadoMigrationClash) int {
	width := len(strconv.FormatInt(clash.TipMax, 10))
	for _, file := range clash.HeadFiles {
		if info, ok := domain.LadoMigrationFile(file); ok {
			width = max(width, info.Width)
		}
	}
	return width
}

// clashReservations returns the task's open reservations of the PR's
// repository that a base_branch fix request names. ready is false while a
// clash's track has no reservation above its TipMax, or the reservations
// cannot be read: the request waits for a later pass.
func (s *Service) clashReservations(ctx context.Context, in headInputs, item domain.LadoVerifyItem) ([]domain.LadoMigrationReservation, bool) {
	clashes, err := overlapClashes(item)
	if err != nil || len(clashes) == 0 {
		return nil, true
	}
	all, err := s.deps.Store.ListLadoMigrationReservations(ctx, in.task.ProjectID, in.exec.TaskID)
	if err != nil {
		s.deps.Log.Warn("LADO could not read the task's migration numbers; it tells the worker later", "session", in.exec.SessionID, "err", err)
		return nil, false
	}
	var kept []domain.LadoMigrationReservation
	for _, clash := range clashes {
		r, ok := reservationOn(all, reservationRepo(in.prefix), clash.Track)
		if !ok || r.Number <= clash.TipMax {
			s.deps.Log.Info("LADO waits for a new migration number before it tells the worker", "session", in.exec.SessionID,
				"track", clash.Track, "tipMax", clash.TipMax)
			return nil, false
		}
		kept = append(kept, r)
	}
	return kept, true
}

// reservationRepo is the repository a reservation names for the PR's
// repository folder: the folder without leading or trailing slashes, as the
// dispatcher reserves it (ladoqueue.reserveMigrations), "" for a project of
// one repository.
func reservationRepo(prefix string) string {
	return strings.Trim(prefix, "/")
}

// reservationOn returns the open reservation of the repository's track.
func reservationOn(reservations []domain.LadoMigrationReservation, repo, track string) (domain.LadoMigrationReservation, bool) {
	for _, r := range reservations {
		if r.Repo == repo && r.Track == track && r.Open() {
			return r, true
		}
	}
	return domain.LadoMigrationReservation{}, false
}

// clashNotes tells, for each clash, the number LADO reserved and where the
// head's file moves to.
func clashNotes(clashes []domain.LadoMigrationClash, reservations []domain.LadoMigrationReservation) string {
	var b strings.Builder
	for _, clash := range clashes {
		var r domain.LadoMigrationReservation
		found := false
		for _, candidate := range reservations {
			if candidate.Track == clash.Track {
				r, found = candidate, true
				break
			}
		}
		if !found || len(clash.HeadFiles) == 0 {
			continue
		}
		moved := movedMigration(clash.HeadFiles[0], r)
		fmt.Fprintf(&b, "\nThe base took migration number %d on %s, at or above the one your branch adds there. "+
			"LADO reserved %s for this task: move your migration to `%s`", clash.TipMax, clash.Track, strings.TrimSuffix(r.Prefix(), "_"), moved)
		if len(clash.HeadFiles) > 1 {
			b.WriteString(" (one file per track: put the others' changes into it)")
		}
		fmt.Fprintf(&b, ", and fix the tests that use the old number. Use no other number.\n")
	}
	return b.String()
}

// movedMigration returns the path file moves to with the reservation's
// number: the same folder and name after the number.
func movedMigration(file string, r domain.LadoMigrationReservation) string {
	dir, name := path.Split(file)
	if i := strings.IndexByte(name, '_'); i >= 0 {
		name = name[i+1:]
	}
	return dir + r.Prefix() + name
}

// overlapGenerated returns the project's generated files that the overlap or
// the plan names: generated files never count as an overlap, yet merging the
// base conflicts on them when both sides changed them.
func overlapGenerated(in headInputs, details domain.LadoBaseBranchDetails) []domain.LadoGeneratedFiles {
	paths := append(append([]string{}, details.Overlap...), in.plan.AffectedPaths...)
	return domain.LadoGeneratedFilesFor(in.generated, paths)
}

// generatedNote says how to take in the base's generated files.
func generatedNote(generated []domain.LadoGeneratedFiles) string {
	if len(generated) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nDo not merge generated files by hand: take the base's version, run the command that writes them, and commit the result.\n")
	for _, entry := range generated {
		fmt.Fprintf(&b, "- %s: `%s`\n", strings.Join(entry.Paths, ", "), entry.Command)
	}
	return b.String()
}
