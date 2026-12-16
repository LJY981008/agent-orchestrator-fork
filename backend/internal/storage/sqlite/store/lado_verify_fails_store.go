package store

// LADO fork: the fails of verification items per PR head (issue #126,
// docs/LJY-PRD/TDD.md §5.13). The verification loop opens a row when an item
// fails on a head and clears it when the item later passes, needs a
// confirmation or turns to info on the same head; the review metrics read
// the rows to tell a fail a new head fixed from one the same head cleared.

import (
	"context"
	"database/sql"
	"time"

	"github.com/google/uuid"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// OpenLadoVerifyItemFail stores f as an open fail of its execution, head and
// kind, unless those already have an open fail: then the open row keeps its
// first fail time, code and PR, and the result is false. An empty f.ID gets a
// new id.
func (s *Store) OpenLadoVerifyItemFail(ctx context.Context, f domain.LadoVerifyItemFail) (bool, error) {
	if err := f.ValidateOpen(); err != nil {
		return false, errors.Errorf("open LADO verify item fail: %w", err)
	}
	if f.ID == "" {
		f.ID = "lado-vfail-" + uuid.NewString()
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return false, err
	}
	defer s.writeMu.Unlock()
	n, err := s.qw.OpenLadoVerifyItemFail(ctx, gen.OpenLadoVerifyItemFailParams{
		ID:                 f.ID,
		ExecutionSessionID: string(f.ExecutionSessionID),
		PRURL:              f.PRURL,
		HeadSha:            f.HeadSHA,
		Kind:               string(f.Kind),
		Code:               f.Code,
		FailedAt:           f.FailedAt.UTC(),
	})
	if err != nil {
		return false, errors.Errorf("open LADO verify item fail: %w", err)
	}
	return n > 0, nil
}

// ClearLadoVerifyItemFail clears the open fail of the execution, head and
// kind at at with outcome, one of pass, confirm and info. It reports whether
// there was an open fail; the fails of other heads and the cleared ones stay
// as they are.
func (s *Store) ClearLadoVerifyItemFail(ctx context.Context, session domain.SessionID, head string, kind domain.LadoVerifyKind,
	outcome domain.LadoVerifyOutcome, at time.Time) (bool, error) {
	switch {
	case session == "" || head == "" || kind == "" || at.IsZero():
		return false, errors.New("clear LADO verify item fail: an execution, a head, a kind and a time are required")
	case !domain.LadoVerifyFailClears(outcome):
		return false, errors.Errorf("clear LADO verify item fail: a %q outcome does not clear a fail", outcome)
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return false, err
	}
	defer s.writeMu.Unlock()
	n, err := s.qw.ClearLadoVerifyItemFail(ctx, gen.ClearLadoVerifyItemFailParams{
		ClearedAt:          ladoNullTime(at),
		ClearedOutcome:     string(outcome),
		ExecutionSessionID: string(session),
		HeadSha:            head,
		Kind:               string(kind),
	})
	if err != nil {
		return false, errors.Errorf("clear LADO verify item fail: %w", err)
	}
	return n > 0, nil
}

// ListLadoVerifyItemFails returns the fails of the given executions, by
// execution and in the order they opened. No executions read nothing.
func (s *Store) ListLadoVerifyItemFails(ctx context.Context, sessions []domain.SessionID) ([]domain.LadoVerifyItemFail, error) {
	if len(sessions) == 0 {
		return nil, nil
	}
	ids := make([]string, len(sessions))
	for i, session := range sessions {
		ids[i] = string(session)
	}
	rows, err := s.qr.ListLadoVerifyItemFails(ctx, ids)
	if err != nil {
		return nil, errors.Errorf("list LADO verify item fails: %w", err)
	}
	fails := make([]domain.LadoVerifyItemFail, len(rows))
	for i, row := range rows {
		fails[i] = ladoVerifyItemFailFromRow(row)
	}
	return fails, nil
}

// FirstLadoVerifyItemFailAt returns the first fail time recorded for the
// executions of the project's tasks, nil when there is none: the review
// metrics have same-head records only from then on.
func (s *Store) FirstLadoVerifyItemFailAt(ctx context.Context, project domain.ProjectID) (*time.Time, error) {
	at, err := s.qr.FirstLadoVerifyItemFailAt(ctx, string(project))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Errorf("read the first LADO verify item fail of %s: %w", project, err)
	}
	at = at.UTC()
	return &at, nil
}

func ladoVerifyItemFailFromRow(row gen.LadoVerifyItemFail) domain.LadoVerifyItemFail {
	f := domain.LadoVerifyItemFail{
		ID:                 row.ID,
		ExecutionSessionID: domain.SessionID(row.ExecutionSessionID),
		PRURL:              row.PRURL,
		HeadSHA:            row.HeadSha,
		Kind:               domain.LadoVerifyKind(row.Kind),
		Code:               row.Code,
		FailedAt:           row.FailedAt.UTC(),
		ClearedOutcome:     domain.LadoVerifyOutcome(row.ClearedOutcome),
	}
	if row.ClearedAt.Valid {
		cleared := row.ClearedAt.Time.UTC()
		f.ClearedAt = &cleared
	}
	return f
}
