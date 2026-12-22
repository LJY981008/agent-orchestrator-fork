package store

// LADO fork: part reviews (issue #106, docs/LJY-PRD/TDD.md §5.4). One row is
// one reviewer attempt of one round of one part. Every state change names
// the states it may leave, so a write from a stale read changes nothing and
// reports false.

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// CreateLadoPartReview writes a new part review row, with ev in the same
// transaction when it is not nil. A row without an update time takes its
// start time, else the part's done time.
func (s *Store) CreateLadoPartReview(ctx context.Context, r domain.LadoPartReview, ev *domain.LadoAuditEvent) error {
	if err := validLadoPartReview(r); err != nil {
		return errors.Errorf("create LADO part review: %w", err)
	}
	ranges := r.Ranges
	if ranges == nil {
		ranges = []domain.LadoPartReviewRange{}
	}
	rangesJSON, err := json.Marshal(ranges)
	if err != nil {
		return errors.Errorf("create LADO part review: encode ranges: %w", err)
	}
	updated := r.UpdatedAt
	if updated.IsZero() {
		updated = r.StartedAt
	}
	if updated.IsZero() {
		updated = r.PartDoneAt
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	return s.inTx(ctx, "create LADO part review", func(q *gen.Queries) error {
		if err := q.InsertLadoPartReview(ctx, gen.InsertLadoPartReviewParams{
			ID:                string(r.ID),
			QueueEntryID:      string(r.QueueEntryID),
			TaskID:            string(r.TaskID),
			PartID:            r.PartID,
			Round:             int64(r.Round),
			Attempt:           int64(r.Attempt),
			State:             string(r.State),
			PartSessionID:     string(r.PartSessionID),
			RangesJson:        string(rangesJSON),
			ReviewerSessionID: string(r.ReviewerSessionID),
			SpawnRequest:      r.SpawnRequest,
			SpawnExpiresAt:    ladoNullTime(r.SpawnExpiresAt),
			Harness:           string(r.Harness),
			Model:             r.Model,
			Effort:            r.Effort,
			Findings:          r.Findings,
			ErrorMessage:      r.Error,
			PartDoneAt:        r.PartDoneAt.UTC(),
			StartedAt:         ladoNullTime(r.StartedAt),
			SubmittedAt:       ladoNullTime(r.SubmittedAt),
			FixRequestedAt:    ladoNullTime(r.FixRequestedAt),
			UpdatedAt:         updated.UTC(),
		}); err != nil {
			return err
		}
		if ev == nil {
			return nil
		}
		_, err := appendLadoAuditEventTx(ctx, q, *ev)
		return err
	})
}

// validLadoPartReview checks what a new row needs: its keys, a round and an
// attempt from 1, a known state and the part's done time. A starting row
// names the part reviewer client request id of its spawn and when it
// expires; a running row names its reviewer.
func validLadoPartReview(r domain.LadoPartReview) error {
	switch {
	case r.ID == "":
		return errors.New("an id is required")
	case r.QueueEntryID == "" || r.TaskID == "" || r.PartID == "":
		return errors.New("a queue entry, a task and a part are required")
	case r.Round < 1 || r.Attempt < 1:
		return errors.Errorf("round %d and attempt %d must be at least 1", r.Round, r.Attempt)
	case !r.State.Valid():
		return errors.Errorf("unknown state %q", r.State)
	case r.PartDoneAt.IsZero():
		return errors.New("the part's done time is required")
	case r.State == domain.LadoPartReviewStarting &&
		(!domain.IsLadoPartReviewerClientRequestID(r.SpawnRequest) || r.SpawnExpiresAt.IsZero()):
		return errors.New("a starting row needs its spawn request and when it expires")
	case r.State != domain.LadoPartReviewStarting && r.SpawnRequest != "":
		return errors.New("only a starting row asks for a spawn")
	case r.State == domain.LadoPartReviewRunning && r.ReviewerSessionID == "":
		return errors.New("a running row needs its reviewer session")
	case len(r.Findings) > domain.LadoPartReviewFindingsMaxBytes:
		return errors.Errorf("findings exceed %d bytes", domain.LadoPartReviewFindingsMaxBytes)
	}
	return nil
}

// LinkLadoPartReviewSession records that the reviewer session of a starting
// row runs: the row becomes running and stops asking for a spawn. A start
// time the row has stays; a row without one takes at. It reports false when
// the row is not starting.
func (s *Store) LinkLadoPartReviewSession(ctx context.Context, id domain.LadoPartReviewID, session domain.SessionID, at time.Time) (bool, error) {
	if session == "" || at.IsZero() {
		return false, errors.New("link LADO part review session: a session and a time are required")
	}
	return s.writeLadoRow(ctx, "link LADO part review session", func(q *gen.Queries) (int64, error) {
		return q.LinkLadoPartReviewSession(ctx, gen.LinkLadoPartReviewSessionParams{
			ReviewerSessionID: string(session),
			At:                at.UTC(),
			ID:                string(id),
		})
	})
}

// SetLadoPartReviewState moves a row to state to when its state is one of
// from. Findings and errText replace the stored ones only when not empty,
// so a hand-off keeps the findings the reviewer submitted. A verdict,
// approved or changes_requested, records at as the submit time; every move
// records it as the update time. Starting and running are not targets: a
// row starts with CreateLadoPartReview and runs with
// LinkLadoPartReviewSession. It reports false when the row is in none of
// from.
func (s *Store) SetLadoPartReviewState(ctx context.Context, id domain.LadoPartReviewID, from []domain.LadoPartReviewState, to domain.LadoPartReviewState, findings, errText string, at time.Time) (bool, error) {
	switch {
	case !to.Valid() || to == domain.LadoPartReviewStarting || to == domain.LadoPartReviewRunning:
		return false, errors.Errorf("set LADO part review state: %q is no state to move to", to)
	case len(from) == 0:
		return false, errors.New("set LADO part review state: the states to leave are required")
	case at.IsZero():
		return false, errors.New("set LADO part review state: a time is required")
	case len(findings) > domain.LadoPartReviewFindingsMaxBytes:
		return false, errors.Errorf("set LADO part review state: findings exceed %d bytes", domain.LadoPartReviewFindingsMaxBytes)
	}
	states := make([]string, len(from))
	for i, state := range from {
		if !state.Valid() {
			return false, errors.Errorf("set LADO part review state: unknown state %q", state)
		}
		states[i] = string(state)
	}
	var submitted sql.NullTime
	if to == domain.LadoPartReviewApproved || to == domain.LadoPartReviewChanges {
		submitted = ladoNullTime(at)
	}
	return s.writeLadoRow(ctx, "set LADO part review state", func(q *gen.Queries) (int64, error) {
		return q.SetLadoPartReviewState(ctx, gen.SetLadoPartReviewStateParams{
			ToState:      string(to),
			Findings:     ladoNullString(findings),
			ErrorMessage: ladoNullString(errText),
			SubmittedAt:  submitted,
			UpdatedAt:    at.UTC(),
			ID:           string(id),
			FromStates:   states,
		})
	})
}

// MarkLadoPartReviewFixRequested records that the findings of a row that
// asks for changes went to the part worker. It reports false when the row
// does not ask for changes or was marked before.
func (s *Store) MarkLadoPartReviewFixRequested(ctx context.Context, id domain.LadoPartReviewID, at time.Time) (bool, error) {
	if at.IsZero() {
		return false, errors.New("mark LADO part review fix requested: a time is required")
	}
	return s.writeLadoRow(ctx, "mark LADO part review fix requested", func(q *gen.Queries) (int64, error) {
		return q.MarkLadoPartReviewFixRequested(ctx, gen.MarkLadoPartReviewFixRequestedParams{At: ladoNullTime(at), ID: string(id)})
	})
}

// LadoPartReview reads one part review row; false when there is none.
func (s *Store) LadoPartReview(ctx context.Context, id domain.LadoPartReviewID) (domain.LadoPartReview, bool, error) {
	row, err := s.qr.GetLadoPartReview(ctx, string(id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LadoPartReview{}, false, nil
	}
	if err != nil {
		return domain.LadoPartReview{}, false, errors.Errorf("read LADO part review %s: %w", id, err)
	}
	review, err := ladoPartReviewFromGen(row)
	if err != nil {
		return domain.LadoPartReview{}, false, err
	}
	return review, true, nil
}

// LadoPartReviews lists the part review rows of a parts run by part, round
// and attempt.
func (s *Store) LadoPartReviews(ctx context.Context, entry domain.LadoQueueEntryID) ([]domain.LadoPartReview, error) {
	rows, err := s.qr.ListLadoPartReviews(ctx, string(entry))
	if err != nil {
		return nil, errors.Errorf("list LADO part reviews of entry %s: %w", entry, err)
	}
	reviews := make([]domain.LadoPartReview, 0, len(rows))
	for _, row := range rows {
		review, err := ladoPartReviewFromGen(row)
		if err != nil {
			return nil, err
		}
		reviews = append(reviews, review)
	}
	return reviews, nil
}

// LadoPartReviewSpawnGrant reads whether a part reviewer spawn with
// clientRequestID may start: a starting row asks for it and has not expired
// at now. An active grant names the project of the row's task and the hash
// the spawn must carry; any other answer is the zero grant.
func (s *Store) LadoPartReviewSpawnGrant(ctx context.Context, clientRequestID string, now time.Time) (domain.LadoPartReviewGrant, error) {
	id, ok := domain.ParseLadoPartReviewerClientRequestID(clientRequestID)
	if !ok {
		return domain.LadoPartReviewGrant{}, nil
	}
	row, err := s.qr.GetLadoPartReviewSpawnGrant(ctx, gen.GetLadoPartReviewSpawnGrantParams{SpawnRequest: clientRequestID, ID: string(id)})
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LadoPartReviewGrant{}, nil
	}
	if err != nil {
		return domain.LadoPartReviewGrant{}, errors.Errorf("read LADO part review spawn grant: %w", err)
	}
	if domain.LadoPartReviewState(row.State) != domain.LadoPartReviewStarting ||
		!row.SpawnExpiresAt.Valid || !now.Before(row.SpawnExpiresAt.Time) {
		return domain.LadoPartReviewGrant{}, nil
	}
	return domain.LadoPartReviewGrant{
		Active:    true,
		ProjectID: domain.ProjectID(row.ProjectID),
		Hash:      domain.LadoPartReviewerHash(clientRequestID),
	}, nil
}

// LatestSessionReportAt returns the state, note and time of a session's
// newest AO report; false while it has none. A part worker asked to fix
// findings counts only a done report after the request (#106).
func (s *Store) LatestSessionReportAt(ctx context.Context, sessionID domain.SessionID) (domain.ReportState, string, time.Time, bool, error) {
	row, err := s.qr.LatestSessionReportAt(ctx, string(sessionID))
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", time.Time{}, false, nil
	}
	if err != nil {
		return "", "", time.Time{}, false, errors.Errorf("read the newest report of session %s: %w", sessionID, err)
	}
	return domain.ReportState(row.State), row.Note, row.CreatedAt.UTC(), true, nil
}

// MarkLadoExecutionReviewVerdictSeen records when LADO first read the
// verdict of a review run; a run marked before keeps its first time. An
// unknown run is an error.
func (s *Store) MarkLadoExecutionReviewVerdictSeen(ctx context.Context, reviewRunID string, at time.Time) error {
	const what = "mark LADO execution review verdict seen"
	if at.IsZero() {
		return errors.New(what + ": a time is required")
	}
	marked, err := s.writeLadoRow(ctx, what, func(q *gen.Queries) (int64, error) {
		return q.MarkLadoExecutionReviewVerdictSeen(ctx, gen.MarkLadoExecutionReviewVerdictSeenParams{VerdictSeenAt: ladoNullTime(at), ReviewRunID: reviewRunID})
	})
	if err != nil || marked {
		return err
	}
	// Nothing changed: the run was marked before, or there is no such run.
	_, err = s.qr.GetLadoExecutionReview(ctx, reviewRunID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return errors.Errorf("%s: no review run %s", what, reviewRunID)
	case err != nil:
		return errors.Errorf("%s: %w", what, err)
	}
	return nil
}

func ladoPartReviewFromGen(row gen.LadoPartReview) (domain.LadoPartReview, error) {
	ranges := []domain.LadoPartReviewRange{}
	if err := json.Unmarshal([]byte(row.RangesJson), &ranges); err != nil {
		return domain.LadoPartReview{}, errors.Errorf("decode the ranges of LADO part review %s: %w", row.ID, err)
	}
	return domain.LadoPartReview{
		ID:                domain.LadoPartReviewID(row.ID),
		QueueEntryID:      domain.LadoQueueEntryID(row.QueueEntryID),
		TaskID:            domain.LadoTaskID(row.TaskID),
		PartID:            row.PartID,
		Round:             int(row.Round),
		Attempt:           int(row.Attempt),
		State:             domain.LadoPartReviewState(row.State),
		PartSessionID:     domain.SessionID(row.PartSessionID),
		Ranges:            ranges,
		ReviewerSessionID: domain.SessionID(row.ReviewerSessionID),
		SpawnRequest:      row.SpawnRequest,
		SpawnExpiresAt:    ladoTimeFromNull(row.SpawnExpiresAt),
		Harness:           domain.AgentHarness(row.Harness),
		Model:             row.Model,
		Effort:            row.Effort,
		Findings:          row.Findings,
		Error:             row.ErrorMessage,
		PartDoneAt:        row.PartDoneAt.UTC(),
		StartedAt:         ladoTimeFromNull(row.StartedAt),
		SubmittedAt:       ladoTimeFromNull(row.SubmittedAt),
		FixRequestedAt:    ladoTimeFromNull(row.FixRequestedAt),
		UpdatedAt:         row.UpdatedAt.UTC(),
	}, nil
}
