package store

// LADO fork: a project's upstream sync setting, its last check and its sync
// task (issue #136, domain.LadoUpstreamSync). The three are written apart:
// saving the settings leaves the check and the task, a check leaves the task,
// so a check that only notified does not forget the open sync task.

import (
	"context"
	"database/sql"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// ladoUpstreamMaxErrorRunes caps the stored reason of a failed check.
const ladoUpstreamMaxErrorRunes = 1000

// LadoUpstreamSync returns a project's upstream sync setting, or
// domain.DefaultLadoUpstreamSync while none is stored.
func (s *Store) LadoUpstreamSync(ctx context.Context, project domain.ProjectID) (domain.LadoUpstreamSync, error) {
	row, err := s.qr.GetLadoUpstreamSync(ctx, string(project))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.DefaultLadoUpstreamSync(project), nil
	}
	if err != nil {
		return domain.LadoUpstreamSync{}, errors.Errorf("read LADO upstream sync: %w", err)
	}
	return ladoUpstreamSyncFromGen(row), nil
}

// ListCheckedLadoUpstreamSyncs returns the settings with an upstream and the
// periodic check turned on, by project id. Whether a check is due, and
// whether the project is in LADO mode, is the caller's.
func (s *Store) ListCheckedLadoUpstreamSyncs(ctx context.Context) ([]domain.LadoUpstreamSync, error) {
	rows, err := s.qr.ListCheckedLadoUpstreamSyncs(ctx)
	if err != nil {
		return nil, errors.Errorf("list LADO upstream syncs: %w", err)
	}
	out := make([]domain.LadoUpstreamSync, 0, len(rows))
	for _, row := range rows {
		out = append(out, ladoUpstreamSyncFromGen(row))
	}
	return out, nil
}

// SetLadoUpstreamSync stores the settings of settings.ProjectID, with the
// audit event (domain.LadoAuditUpstreamSyncChanged), in one transaction, and
// returns the setting as stored; it takes the event's time. Only the
// settings change: the sync task and the last check stay. Settings
// domain.ValidateLadoUpstreamSync refuses, or a remote without its URL, are
// refused with its error. Without a remote the URL is not kept.
func (s *Store) SetLadoUpstreamSync(ctx context.Context, settings domain.LadoUpstreamSync, audit domain.LadoAuditEvent) (domain.LadoUpstreamSync, error) {
	if settings.Remote == "" {
		settings.RemoteURL = ""
	}
	if err := domain.ValidateLadoUpstreamSync(settings); err != nil {
		return domain.LadoUpstreamSync{}, err
	}
	if settings.Remote != "" && settings.RemoteURL == "" {
		return domain.LadoUpstreamSync{}, &domain.LadoUpstreamSyncInvalidError{Field: "remoteUrl", Message: "a remote needs its URL"}
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return domain.LadoUpstreamSync{}, err
	}
	defer s.writeMu.Unlock()
	var stored domain.LadoUpstreamSync
	err := s.inTx(ctx, "set LADO upstream sync", func(q *gen.Queries) error {
		if err := q.UpsertLadoUpstreamSync(ctx, gen.UpsertLadoUpstreamSyncParams{
			ProjectID:        string(settings.ProjectID),
			Remote:           settings.Remote,
			RemoteURL:        settings.RemoteURL,
			Branch:           settings.Branch,
			CheckEnabled:     boolInt(settings.CheckEnabled),
			IntervalDays:     int64(settings.IntervalDays),
			CommitThreshold:  int64(settings.CommitThreshold),
			OverlapThreshold: int64(settings.OverlapThreshold),
			UpdatedAt:        audit.At.UTC(),
		}); err != nil {
			return err
		}
		row, err := q.GetLadoUpstreamSync(ctx, string(settings.ProjectID))
		if err != nil {
			return err
		}
		stored = ladoUpstreamSyncFromGen(row)
		_, err = appendLadoAuditEventTx(ctx, q, audit)
		return err
	})
	if err != nil {
		return domain.LadoUpstreamSync{}, err
	}
	return stored, nil
}

// RecordLadoUpstreamCheck stores a check's result as the project's last
// check. The sync task stays whatever the check found. A project without
// stored settings is domain.ErrLadoUpstreamSyncNotFound; an unknown outcome
// is refused. The error text is cut to 1000 characters.
func (s *Store) RecordLadoUpstreamCheck(ctx context.Context, project domain.ProjectID, check domain.LadoUpstreamCheck) error {
	if !check.Outcome.Valid() {
		return errors.Errorf("record LADO upstream check: unknown outcome %q", check.Outcome)
	}
	if check.At.IsZero() || check.NewCommits < 0 || check.OverlapFiles < 0 {
		return errors.Errorf("record LADO upstream check: no time or a negative count")
	}
	reason := check.Error
	if utf8.RuneCountInString(reason) > ladoUpstreamMaxErrorRunes {
		reason = string([]rune(reason)[:ladoUpstreamMaxErrorRunes])
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	n, err := s.qw.RecordLadoUpstreamCheck(ctx, gen.RecordLadoUpstreamCheckParams{
		At:           ladoNullTime(check.At),
		UpstreamSha:  check.UpstreamSHA,
		BaseSha:      check.BaseSHA,
		NewCommits:   int64(check.NewCommits),
		OverlapFiles: int64(check.OverlapFiles),
		Outcome:      string(check.Outcome),
		Error:        reason,
		ProjectID:    string(project),
	})
	if err != nil {
		return errors.Errorf("record LADO upstream check: %w", err)
	}
	if n == 0 {
		return domain.ErrLadoUpstreamSyncNotFound
	}
	return nil
}

// SetLadoUpstreamSyncTask stores the sync task a check created and its issue;
// the issue ref may be empty while the tracker did not confirm the issue. A
// project without stored settings is domain.ErrLadoUpstreamSyncNotFound.
func (s *Store) SetLadoUpstreamSyncTask(ctx context.Context, project domain.ProjectID, taskID domain.LadoTaskID, issueRef domain.IssueID) error {
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	n, err := s.qw.SetLadoUpstreamSyncTask(ctx, gen.SetLadoUpstreamSyncTaskParams{
		TaskID: string(taskID), IssueRef: string(issueRef), ProjectID: string(project),
	})
	if err != nil {
		return errors.Errorf("record LADO upstream sync task: %w", err)
	}
	if n == 0 {
		return domain.ErrLadoUpstreamSyncNotFound
	}
	return nil
}

func ladoUpstreamSyncFromGen(row gen.LadoUpstreamSync) domain.LadoUpstreamSync {
	settings := domain.LadoUpstreamSync{
		ProjectID:        domain.ProjectID(row.ProjectID),
		Remote:           row.Remote,
		RemoteURL:        row.RemoteURL,
		Branch:           row.Branch,
		CheckEnabled:     row.CheckEnabled != 0,
		IntervalDays:     int(row.IntervalDays),
		CommitThreshold:  int(row.CommitThreshold),
		OverlapThreshold: int(row.OverlapThreshold),
		SyncTaskID:       domain.LadoTaskID(row.SyncTaskID),
		SyncIssueRef:     domain.IssueID(row.SyncIssueRef),
		UpdatedAt:        row.UpdatedAt.UTC(),
	}
	if row.LastCheckAt.Valid {
		settings.LastCheck = &domain.LadoUpstreamCheck{
			At:           row.LastCheckAt.Time.UTC(),
			UpstreamSHA:  row.LastCheckUpstreamSha,
			BaseSHA:      row.LastCheckBaseSha,
			NewCommits:   int(row.LastCheckNewCommits),
			OverlapFiles: int(row.LastCheckOverlapFiles),
			Outcome:      domain.LadoUpstreamCheckOutcome(row.LastCheckOutcome),
			Error:        row.LastCheckError,
		}
	}
	return settings
}
