package store

// LADO fork: migration numbers LADO sets aside for tasks (issue #128,
// domain.LadoMigrationReservation). The dispatcher holds a number on each
// sequential track a plan adds to before the worker starts
// (EnsureLadoMigrations); verification takes a new one on a single track when
// the base took the task's number in the meantime (RenumberLadoMigration).

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// EnsureLadoMigrations makes the task's open reservations match requests,
// which name every track the task adds to (one request per repository and
// track), and returns them, ordered by repository, track and number. It is
// idempotent: a track whose open reservation is above the request's floor
// keeps it; else that reservation is released as renumbered and the task
// takes max(floor, the largest other open number of the project's track) + 1.
// An open reservation on a track requests leave out is released as
// superseded. Any change is written with one migration.reserved audit event,
// in the same transaction; a call that changes nothing writes none. A
// cancelled or unknown task gets an error and nothing changes.
func (s *Store) EnsureLadoMigrations(ctx context.Context, taskID domain.LadoTaskID, requests []domain.LadoMigrationRequest, at time.Time) ([]domain.LadoMigrationReservation, error) {
	if err := validLadoMigrationRequests(at, requests...); err != nil {
		return nil, errors.Errorf("ensure LADO migrations: %w", err)
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return nil, err
	}
	defer s.writeMu.Unlock()
	var out []domain.LadoMigrationReservation
	err := s.inTx(ctx, "ensure LADO migrations", func(q *gen.Queries) error {
		projectID, err := ladoMigrationTaskProject(ctx, q, taskID)
		if err != nil {
			return err
		}
		open, err := q.ListOpenLadoMigrationReservationsForTask(ctx, string(taskID))
		if err != nil {
			return err
		}
		current := make(map[ladoMigrationKey]gen.LadoMigrationReservation, len(open))
		for _, row := range open {
			current[ladoMigrationKey{row.Repo, row.Track}] = row
		}
		var change ladoMigrationChange
		for _, req := range requests {
			key := ladoMigrationKey{req.Repo, req.Track}
			row, held := current[key]
			delete(current, key)
			if err := ensureLadoMigrationTx(ctx, q, projectID, taskID, req, row, held, at, &change); err != nil {
				return err
			}
		}
		for _, row := range open {
			if _, dropped := current[ladoMigrationKey{row.Repo, row.Track}]; !dropped {
				continue
			}
			if err := releaseLadoMigrationTx(ctx, q, row, domain.LadoMigrationSuperseded, at, &change); err != nil {
				return err
			}
		}
		if err := change.audit(ctx, q, taskID, at); err != nil {
			return err
		}
		rows, err := q.ListOpenLadoMigrationReservationsForTask(ctx, string(taskID))
		if err != nil {
			return err
		}
		out = ladoMigrationReservationsFromGen(rows)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RenumberLadoMigration applies EnsureLadoMigrations' rule to one track of
// one repository and leaves the task's other reservations alone: the open
// reservation stays if it is above req.Floor, else the task takes a new
// number above it (and above the project's other open numbers on the track).
// A task without a reservation on the track gets one. It returns the task's
// open reservation on the track.
func (s *Store) RenumberLadoMigration(ctx context.Context, taskID domain.LadoTaskID, req domain.LadoMigrationRequest, at time.Time) (domain.LadoMigrationReservation, error) {
	if err := validLadoMigrationRequests(at, req); err != nil {
		return domain.LadoMigrationReservation{}, errors.Errorf("renumber LADO migration: %w", err)
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return domain.LadoMigrationReservation{}, err
	}
	defer s.writeMu.Unlock()
	var out domain.LadoMigrationReservation
	err := s.inTx(ctx, "renumber LADO migration", func(q *gen.Queries) error {
		projectID, err := ladoMigrationTaskProject(ctx, q, taskID)
		if err != nil {
			return err
		}
		open, err := q.ListOpenLadoMigrationReservationsForTask(ctx, string(taskID))
		if err != nil {
			return err
		}
		var row gen.LadoMigrationReservation
		held := false
		for _, r := range open {
			if r.Repo == req.Repo && r.Track == req.Track {
				row, held = r, true
				break
			}
		}
		var change ladoMigrationChange
		if err := ensureLadoMigrationTx(ctx, q, projectID, taskID, req, row, held, at, &change); err != nil {
			return err
		}
		if err := change.audit(ctx, q, taskID, at); err != nil {
			return err
		}
		rows, err := q.ListOpenLadoMigrationReservationsForTask(ctx, string(taskID))
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.Repo == req.Repo && r.Track == req.Track {
				out = ladoMigrationReservationFromGen(r)
				return nil
			}
		}
		return errors.New("the reservation is missing after it was written")
	})
	if err != nil {
		return domain.LadoMigrationReservation{}, err
	}
	return out, nil
}

// ListLadoMigrationReservations returns open reservations, ordered by
// repository, track and number: the task's when taskID is set, else every
// open one of the project (for the plan critic). A project id with a task id
// keeps only the task's reservations in that project.
func (s *Store) ListLadoMigrationReservations(ctx context.Context, projectID domain.ProjectID, taskID domain.LadoTaskID) ([]domain.LadoMigrationReservation, error) {
	var (
		rows []gen.LadoMigrationReservation
		err  error
	)
	switch {
	case taskID != "":
		rows, err = s.qr.ListOpenLadoMigrationReservationsForTask(ctx, string(taskID))
	case projectID != "":
		rows, err = s.qr.ListOpenLadoMigrationReservationsForProject(ctx, string(projectID))
	default:
		return nil, errors.New("list LADO migration reservations: a project or a task is required")
	}
	if err != nil {
		return nil, errors.Errorf("list LADO migration reservations: %w", err)
	}
	out := ladoMigrationReservationsFromGen(rows)
	if taskID != "" && projectID != "" {
		kept := out[:0]
		for _, r := range out {
			if r.ProjectID == projectID {
				kept = append(kept, r)
			}
		}
		out = kept
	}
	return out, nil
}

// releaseLadoTaskMigrationsTx releases every open reservation of the task
// with reason; the caller holds writeMu inside a transaction.
func releaseLadoTaskMigrationsTx(ctx context.Context, q *gen.Queries, taskID domain.LadoTaskID, reason domain.LadoMigrationReleaseReason, at time.Time) error {
	_, err := q.ReleaseOpenLadoMigrationReservationsForTask(ctx, gen.ReleaseOpenLadoMigrationReservationsForTaskParams{
		ReleasedAt:     ladoNullTime(at),
		ReleasedReason: string(reason),
		TaskID:         string(taskID),
	})
	return err
}

type ladoMigrationKey struct {
	repo, track string
}

func validLadoMigrationRequests(at time.Time, requests ...domain.LadoMigrationRequest) error {
	if at.IsZero() {
		return errors.New("time is required")
	}
	seen := make(map[ladoMigrationKey]bool, len(requests))
	for _, req := range requests {
		key := ladoMigrationKey{req.Repo, req.Track}
		switch {
		case req.Track == "":
			return errors.New("a request names no track")
		case req.Floor < 0:
			return errors.Errorf("track %s: floor %d is negative", req.Track, req.Floor)
		case req.Width <= 0:
			return errors.Errorf("track %s: width %d is not positive", req.Track, req.Width)
		case seen[key]:
			return errors.Errorf("track %s of repository %q is requested twice", req.Track, req.Repo)
		}
		seen[key] = true
	}
	return nil
}

// ladoMigrationTaskProject returns the project of a task that may still hold
// reservations: known and not cancelled.
func ladoMigrationTaskProject(ctx context.Context, q *gen.Queries, taskID domain.LadoTaskID) (string, error) {
	task, err := q.GetLadoTask(ctx, string(taskID))
	if errors.Is(err, sql.ErrNoRows) {
		return "", errors.Errorf("LADO task %s does not exist", taskID)
	}
	if err != nil {
		return "", err
	}
	if task.CancelledAt.Valid {
		return "", errors.Errorf("LADO task %s is cancelled", taskID)
	}
	return task.ProjectID, nil
}

// ensureLadoMigrationTx keeps row (when held) if its number is above
// req.Floor, else releases it as renumbered and reserves the next free number
// of the project's track.
func ensureLadoMigrationTx(ctx context.Context, q *gen.Queries, projectID string, taskID domain.LadoTaskID, req domain.LadoMigrationRequest, row gen.LadoMigrationReservation, held bool, at time.Time, change *ladoMigrationChange) error {
	if held && row.Number > req.Floor {
		return nil
	}
	if held {
		if err := releaseLadoMigrationTx(ctx, q, row, domain.LadoMigrationRenumbered, at, change); err != nil {
			return err
		}
	}
	top, err := q.MaxOpenLadoMigrationNumber(ctx, gen.MaxOpenLadoMigrationNumberParams{
		ProjectID: projectID,
		Repo:      req.Repo,
		Track:     req.Track,
	})
	if err != nil {
		return err
	}
	number := max(req.Floor, top) + 1
	created, err := q.InsertLadoMigrationReservation(ctx, gen.InsertLadoMigrationReservationParams{
		ID:         "lado-migres-" + uuid.NewString(),
		ProjectID:  projectID,
		TaskID:     string(taskID),
		Repo:       req.Repo,
		Track:      req.Track,
		Number:     number,
		Width:      int64(req.Width),
		ReservedAt: at.UTC(),
	})
	if err != nil {
		return err
	}
	change.Reserved = append(change.Reserved, ladoMigrationAuditEntry{
		Repo: created.Repo, Track: created.Track, Number: created.Number, Width: created.Width, Floor: req.Floor,
	})
	return nil
}

func releaseLadoMigrationTx(ctx context.Context, q *gen.Queries, row gen.LadoMigrationReservation, reason domain.LadoMigrationReleaseReason, at time.Time, change *ladoMigrationChange) error {
	n, err := q.ReleaseLadoMigrationReservation(ctx, gen.ReleaseLadoMigrationReservationParams{
		ReleasedAt:     ladoNullTime(at),
		ReleasedReason: string(reason),
		ID:             row.ID,
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.Errorf("reservation %s was released in the meantime", row.ID)
	}
	change.Released = append(change.Released, ladoMigrationAuditEntry{
		Repo: row.Repo, Track: row.Track, Number: row.Number, Width: row.Width, Reason: string(reason),
	})
	return nil
}

// ladoMigrationChange is what one call changed, for the audit event.
type ladoMigrationChange struct {
	Task     domain.LadoTaskID         `json:"task"`
	Reserved []ladoMigrationAuditEntry `json:"reserved,omitempty"`
	Released []ladoMigrationAuditEntry `json:"released,omitempty"`
}

type ladoMigrationAuditEntry struct {
	Repo   string `json:"repo"`
	Track  string `json:"track"`
	Number int64  `json:"number"`
	Width  int64  `json:"width"`
	Floor  int64  `json:"floor,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// audit appends the migration.reserved event when the call changed anything.
func (c *ladoMigrationChange) audit(ctx context.Context, q *gen.Queries, taskID domain.LadoTaskID, at time.Time) error {
	if len(c.Reserved) == 0 && len(c.Released) == 0 {
		return nil
	}
	c.Task = taskID
	payload, err := json.Marshal(c)
	if err != nil {
		return errors.Errorf("encode the audit event: %w", err)
	}
	_, err = appendLadoAuditEventTx(ctx, q, domain.LadoAuditEvent{
		At:          at,
		Actor:       "lado",
		Action:      domain.LadoAuditMigrationReserved,
		SubjectKind: "task",
		SubjectID:   string(taskID),
		Payload:     payload,
	})
	return err
}

func ladoMigrationReservationsFromGen(rows []gen.LadoMigrationReservation) []domain.LadoMigrationReservation {
	out := make([]domain.LadoMigrationReservation, 0, len(rows))
	for _, row := range rows {
		out = append(out, ladoMigrationReservationFromGen(row))
	}
	return out
}

func ladoMigrationReservationFromGen(row gen.LadoMigrationReservation) domain.LadoMigrationReservation {
	return domain.LadoMigrationReservation{
		ID:             row.ID,
		ProjectID:      domain.ProjectID(row.ProjectID),
		TaskID:         domain.LadoTaskID(row.TaskID),
		Repo:           row.Repo,
		Track:          row.Track,
		Number:         row.Number,
		Width:          int(row.Width),
		ReservedAt:     row.ReservedAt,
		ReleasedAt:     nullTimePtr(row.ReleasedAt),
		ReleasedReason: domain.LadoMigrationReleaseReason(row.ReleasedReason),
	}
}
