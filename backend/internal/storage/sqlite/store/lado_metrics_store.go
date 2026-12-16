package store

// LADO fork: the facts of a project's review, verification and parallel
// efficiency metrics (issue #126, docs/LJY-PRD/TDD.md §5.13). Every read here
// is of records LADO and AO already keep (and of the fail rows of
// lado_verify_item_fails); service/ladometrics derives the metrics from them
// at request time.

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/timestamps"
)

// ListLadoMetricsExecutions returns at most limit top-level executions (an
// empty role or integration) of the project's tasks started at or after
// since, newest first, with their task, plan revision and settlement.
func (s *Store) ListLadoMetricsExecutions(ctx context.Context, project domain.ProjectID, since time.Time, limit int) ([]domain.LadoMetricsExecution, error) {
	rows, err := s.qr.ListLadoMetricsExecutions(ctx, gen.ListLadoMetricsExecutionsParams{
		ProjectID: string(project), Since: since.UTC(), MaxRows: int64(limit),
	})
	if err != nil {
		return nil, errors.Errorf("list the LADO metrics executions: %w", err)
	}
	executions := make([]domain.LadoMetricsExecution, len(rows))
	for i, row := range rows {
		executions[i] = domain.LadoMetricsExecution{
			SessionID:       domain.SessionID(row.SessionID),
			TaskID:          domain.LadoTaskID(row.TaskID),
			QueueEntryID:    domain.LadoQueueEntryID(row.QueueEntryID),
			Role:            row.Role,
			RevisionID:      domain.LadoPlanRevisionID(row.RevisionID),
			IssueRef:        domain.IssueID(row.IssueRef),
			IssueRepo:       row.IssueRepo,
			TaskCancelledAt: ladoTimeFromNull(row.CancelledAt),
			StartedAt:       row.StartedAt.UTC(),
			BaseRemote:      row.BaseRemote,
			BaseBranch:      row.BaseBranch,
			SettledAt:       ladoTimeFromNull(row.SettledAt),
			SettledPRURL:    row.SettledPRURL,
			SettledPRState:  row.SettledPRState,
		}
	}
	return executions, nil
}

// ListLadoTaskPlanRevisions returns the queue entries of the given tasks with
// the plan revision each approved, by task in the order they were queued.
func (s *Store) ListLadoTaskPlanRevisions(ctx context.Context, tasks []domain.LadoTaskID) ([]domain.LadoMetricsTaskRevision, error) {
	if len(tasks) == 0 {
		return nil, nil
	}
	rows, err := s.qr.ListLadoTaskPlanRevisions(ctx, ladoMetricsIDs(tasks))
	if err != nil {
		return nil, errors.Errorf("list the LADO task plan revisions: %w", err)
	}
	revisions := make([]domain.LadoMetricsTaskRevision, len(rows))
	for i, row := range rows {
		revisions[i] = domain.LadoMetricsTaskRevision{
			TaskID:     domain.LadoTaskID(row.TaskID),
			EntryID:    domain.LadoQueueEntryID(row.ID),
			RevisionID: domain.LadoPlanRevisionID(row.RevisionID),
			EnqueuedAt: row.EnqueuedAt.UTC(),
		}
	}
	return revisions, nil
}

// ListLadoMetricsPRs returns the PRs of the given executions: their tracked
// PRs that were not replaced, in merge order, and for an execution that
// tracks none its session's newest PR. A replaced tracked PR is left out.
func (s *Store) ListLadoMetricsPRs(ctx context.Context, sessions []domain.SessionID) ([]domain.LadoMetricsPR, error) {
	if len(sessions) == 0 {
		return nil, nil
	}
	ids := ladoMetricsIDs(sessions)
	rows, err := s.qr.ListLadoMetricsPRs(ctx, gen.ListLadoMetricsPRsParams{TrackedSessionIds: ids, SessionIds: ids})
	if err != nil {
		return nil, errors.Errorf("list the LADO metrics PRs: %w", err)
	}
	prs := make([]domain.LadoMetricsPR, len(rows))
	for i, row := range rows {
		prs[i] = domain.LadoMetricsPR{
			SessionID:      domain.SessionID(row.SessionID),
			URL:            row.URL,
			Number:         int(row.Number),
			Title:          row.Title,
			State:          row.PRState,
			MergeCommitSHA: row.MergeCommitSha,
			MergedAt:       ladoTimeFromNull(row.MergedAtProvider),
			TargetBranch:   row.TargetBranch,
			Provider:       row.Provider,
			Host:           row.Host,
			Repo:           row.Repo,
			Tracked:        row.Tracked != 0,
			Position:       int(row.Position),
			SettledPRState: row.SettledPRState,
		}
	}
	return prs, nil
}

// ListLadoVerificationsForExecutions returns the last verification record of
// each head of the given executions with its items, by execution in the
// order they were computed. FirstSeenAt is the first command run on the
// head, else its first recorded fail, else the computation time.
func (s *Store) ListLadoVerificationsForExecutions(ctx context.Context, sessions []domain.SessionID) ([]domain.LadoMetricsVerification, error) {
	if len(sessions) == 0 {
		return nil, nil
	}
	rows, err := s.qr.ListLadoVerificationsForExecutions(ctx, ladoMetricsIDs(sessions))
	if err != nil {
		return nil, errors.Errorf("list the LADO verifications of executions: %w", err)
	}
	records := make([]domain.LadoMetricsVerification, len(rows))
	for i, row := range rows {
		// The content is the record's canonical JSON, as GetLadoVerification
		// decodes it.
		var content struct {
			Items []domain.LadoVerifyItem `json:"items"`
		}
		if err := json.Unmarshal([]byte(row.ContentJson), &content); err != nil {
			return nil, errors.Errorf("decode the LADO verification of %s at %s: %w", row.ExecutionSessionID, row.HeadSha, err)
		}
		firstSeen := row.ComputedAt.UTC()
		for _, text := range []string{row.FirstCheckAt, row.FirstFailAt} {
			at, err := ladoMetricsTextTime(text)
			if err != nil {
				return nil, errors.Errorf("read when LADO first saw %s: %w", row.HeadSha, err)
			}
			if !at.IsZero() {
				firstSeen = at
				break
			}
		}
		records[i] = domain.LadoMetricsVerification{
			SessionID:   domain.SessionID(row.ExecutionSessionID),
			HeadSHA:     row.HeadSha,
			PRURL:       row.PRURL,
			Outcome:     domain.LadoVerifyOutcome(row.Outcome),
			Items:       content.Items,
			ComputedAt:  row.ComputedAt.UTC(),
			FirstSeenAt: firstSeen,
		}
	}
	return records, nil
}

// ListReviewRunsForSessions returns the AO review runs of the given
// sessions, by session and oldest first.
func (s *Store) ListReviewRunsForSessions(ctx context.Context, sessions []domain.SessionID) ([]domain.LadoMetricsReviewRun, error) {
	if len(sessions) == 0 {
		return nil, nil
	}
	rows, err := s.qr.ListReviewRunsForSessions(ctx, sessions)
	if err != nil {
		return nil, errors.Errorf("list the review runs of sessions: %w", err)
	}
	runs := make([]domain.LadoMetricsReviewRun, len(rows))
	for i, row := range rows {
		runs[i] = domain.LadoMetricsReviewRun{
			ID:             row.ID,
			SessionID:      row.SessionID,
			PRURL:          row.PRURL,
			TargetSHA:      row.TargetSha,
			Status:         row.Status,
			Verdict:        row.Verdict,
			GithubReviewID: row.GithubReviewID,
			CreatedAt:      row.CreatedAt.UTC(),
		}
	}
	return runs, nil
}

// ListLadoRelaysForTasks returns the delivered orchestrator relays of the
// given tasks, by task in the order they were delivered.
func (s *Store) ListLadoRelaysForTasks(ctx context.Context, tasks []domain.LadoTaskID) ([]domain.LadoMetricsRelay, error) {
	if len(tasks) == 0 {
		return nil, nil
	}
	rows, err := s.qr.ListLadoRelaysForTasks(ctx, ladoMetricsIDs(tasks))
	if err != nil {
		return nil, errors.Errorf("list the LADO relays of tasks: %w", err)
	}
	relays := make([]domain.LadoMetricsRelay, len(rows))
	for i, row := range rows {
		relays[i] = domain.LadoMetricsRelay{
			ID:              row.ID,
			TaskID:          domain.LadoTaskID(row.TaskID),
			WorkerSessionID: domain.SessionID(row.WorkerSessionID),
			WorkerRole:      row.WorkerRole,
			PartID:          row.PartID,
			CreatedAt:       row.CreatedAt.UTC(),
			DeliveredAt:     ladoTimeFromNull(row.DeliveredAt),
		}
	}
	return relays, nil
}

// ListLadoIntegrationAuditEvents returns the integration.approved and
// integration.revoked audit events of the given executions in the order
// they happened. Unlike the approval rows, which a renewal of a
// sibling_revoked approval overwrites, the events keep every approval and
// revocation.
func (s *Store) ListLadoIntegrationAuditEvents(ctx context.Context, sessions []domain.SessionID) ([]domain.LadoMetricsAuditEvent, error) {
	if len(sessions) == 0 {
		return nil, nil
	}
	rows, err := s.qr.ListLadoIntegrationAuditEvents(ctx, ladoMetricsIDs(sessions))
	if err != nil {
		return nil, errors.Errorf("list the LADO integration audit events: %w", err)
	}
	events := make([]domain.LadoMetricsAuditEvent, len(rows))
	for i, row := range rows {
		events[i] = domain.LadoMetricsAuditEvent{
			ID:        row.ID,
			SessionID: domain.SessionID(row.SubjectID),
			Action:    row.Action,
			At:        row.At.UTC(),
			Payload:   json.RawMessage(row.PayloadJson),
		}
	}
	return events, nil
}

// ListLadoPRReviewComments returns the comments AO keeps for the given PRs,
// by PR and oldest first.
func (s *Store) ListLadoPRReviewComments(ctx context.Context, prURLs []string) ([]domain.LadoMetricsPRComment, error) {
	if len(prURLs) == 0 {
		return nil, nil
	}
	rows, err := s.qr.ListLadoPRReviewComments(ctx, prURLs)
	if err != nil {
		return nil, errors.Errorf("list the PR comments of the LADO metrics: %w", err)
	}
	comments := make([]domain.LadoMetricsPRComment, len(rows))
	for i, row := range rows {
		comments[i] = domain.LadoMetricsPRComment{
			PRURL:     row.PRURL,
			CommentID: row.CommentID,
			ThreadID:  row.ThreadID,
			ReviewID:  row.ReviewID,
			Author:    row.Author,
			Body:      row.Body,
			IsBot:     row.IsBot != 0,
			CreatedAt: row.CreatedAt.UTC(),
		}
	}
	return comments, nil
}

// ListLadoMetricsPartRuns returns at most limit parts runs of the project's
// tasks whose parts started at or after since, newest first, each with its
// parts in their order.
func (s *Store) ListLadoMetricsPartRuns(ctx context.Context, project domain.ProjectID, since time.Time, limit int) ([]domain.LadoMetricsPartRun, error) {
	rows, err := s.qr.ListLadoMetricsPartRuns(ctx, gen.ListLadoMetricsPartRunsParams{
		ProjectID: string(project), Since: sql.NullTime{Time: since.UTC(), Valid: true}, MaxRows: int64(limit),
	})
	if err != nil {
		return nil, errors.Errorf("list the LADO metrics parts runs: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	runs := make([]domain.LadoMetricsPartRun, len(rows))
	index := make(map[string]int, len(rows))
	entries := make([]string, len(rows))
	for i, row := range rows {
		runs[i] = domain.LadoMetricsPartRun{
			QueueEntryID:   domain.LadoQueueEntryID(row.ID),
			TaskID:         domain.LadoTaskID(row.TaskID),
			PartsStartedAt: ladoTimeFromNull(row.PartsStartedAt),
		}
		index[row.ID] = i
		entries[i] = row.ID
	}
	parts, err := s.qr.ListLadoMetricsTaskParts(ctx, entries)
	if err != nil {
		return nil, errors.Errorf("list the parts of the LADO metrics parts runs: %w", err)
	}
	for _, part := range parts {
		i, ok := index[part.QueueEntryID]
		if !ok {
			continue
		}
		runs[i].Parts = append(runs[i].Parts, domain.LadoMetricsPart{
			PartID:    part.PartID,
			Phase:     int(part.Phase),
			State:     part.State,
			SessionID: domain.SessionID(part.SessionID),
			UpdatedAt: part.UpdatedAt.UTC(),
		})
	}
	return runs, nil
}

// ListLadoMetricsWorkers returns at most limit executions of any role of the
// project's tasks started at or after since, newest first, with the times
// the parallel efficiency reads.
func (s *Store) ListLadoMetricsWorkers(ctx context.Context, project domain.ProjectID, since time.Time, limit int) ([]domain.LadoMetricsWorker, error) {
	rows, err := s.qr.ListLadoMetricsWorkers(ctx, gen.ListLadoMetricsWorkersParams{
		ProjectID: string(project), Since: since.UTC(), MaxRows: int64(limit),
	})
	if err != nil {
		return nil, errors.Errorf("list the LADO metrics workers: %w", err)
	}
	workers := make([]domain.LadoMetricsWorker, len(rows))
	for i, row := range rows {
		firstDone, err := ladoMetricsTextTime(row.FirstDoneAt)
		if err != nil {
			return nil, errors.Errorf("read the first done report of %s: %w", row.SessionID, err)
		}
		firstApproved, err := ladoMetricsTextTime(row.FirstApprovedAt)
		if err != nil {
			return nil, errors.Errorf("read the first integration approval of %s: %w", row.SessionID, err)
		}
		workers[i] = domain.LadoMetricsWorker{
			SessionID:         domain.SessionID(row.SessionID),
			TaskID:            domain.LadoTaskID(row.TaskID),
			QueueEntryID:      domain.LadoQueueEntryID(row.QueueEntryID),
			Role:              row.Role,
			PartID:            row.PartID,
			StartedAt:         row.StartedAt.UTC(),
			SettledAt:         ladoTimeFromNull(row.SettledAt),
			SettledState:      row.SettledPRState,
			SessionFound:      row.SessionFound != 0,
			SessionTerminated: row.SessionTerminated != 0,
			SessionCreatedAt:  ladoTimeFromNull(row.SessionCreatedAt),
			FirstSignalAt:     ladoTimeFromNull(row.FirstSignalAt),
			FirstDoneAt:       firstDone,
			PRSeenAt:          ladoTimeFromNull(row.PRSeenAt),
			PRSeenEstimated:   row.PRSeenEstimated != 0,
			VerifiedAt:        ladoTimeFromNull(row.VerifiedAt),
			VerifiedEstimated: row.VerifiedEstimated != 0,
			FirstApprovedAt:   firstApproved,
			LastActivityAt:    ladoTimeFromNull(row.LastActivityAt),
		}
	}
	return workers, nil
}

// ListLadoPartAuditEvents returns the parts.started, part.dispatched,
// part.merged and integration.dispatched audit events of the given parts
// runs in the order they happened, each with the part it names.
func (s *Store) ListLadoPartAuditEvents(ctx context.Context, entries []domain.LadoQueueEntryID) ([]domain.LadoMetricsPartEvent, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	rows, err := s.qr.ListLadoPartAuditEvents(ctx, ladoMetricsIDs(entries))
	if err != nil {
		return nil, errors.Errorf("list the LADO part audit events: %w", err)
	}
	events := make([]domain.LadoMetricsPartEvent, len(rows))
	for i, row := range rows {
		events[i] = domain.LadoMetricsPartEvent{
			QueueEntryID: domain.LadoQueueEntryID(row.SubjectID),
			At:           row.At.UTC(),
			Action:       row.Action,
			Part:         row.Part,
		}
	}
	return events, nil
}

// LadoMetricsOverlap counts the project's integration approvals revoked at
// or after since by reason, and what waits for an overlap now: open queue
// entries waiting for another task's files and parts of parts runs in
// progress waiting for a sibling part's files.
func (s *Store) LadoMetricsOverlap(ctx context.Context, project domain.ProjectID, since time.Time) (domain.LadoMetricsOverlap, error) {
	rows, err := s.qr.CountLadoRevokedIntegrationsByReason(ctx, gen.CountLadoRevokedIntegrationsByReasonParams{
		ProjectID: string(project), Since: since.UTC(),
	})
	if err != nil {
		return domain.LadoMetricsOverlap{}, errors.Errorf("count the revoked LADO integration approvals: %w", err)
	}
	overlap := domain.LadoMetricsOverlap{RevokedByReason: make(map[string]int, len(rows))}
	for _, row := range rows {
		overlap.RevokedByReason[row.Reason] = int(row.Revoked)
	}
	tasks, err := s.qr.CountLadoQueueEntriesWaitingForOverlap(ctx, string(project))
	if err != nil {
		return domain.LadoMetricsOverlap{}, errors.Errorf("count the LADO tasks waiting for an overlap: %w", err)
	}
	parts, err := s.qr.CountLadoTaskPartsWaitingForOverlap(ctx, string(project))
	if err != nil {
		return domain.LadoMetricsOverlap{}, errors.Errorf("count the LADO parts waiting for an overlap: %w", err)
	}
	overlap.WaitingTasksNow = int(tasks)
	overlap.WaitingPartsNow = int(parts)
	return overlap, nil
}

// ladoMetricsIDs turns typed ids into the strings a sqlc slice takes.
func ladoMetricsIDs[T ~string](ids []T) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}
	return out
}

// ladoMetricsTextTime parses a time a query computed and returned as text;
// empty is no time.
func ladoMetricsTextTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	at, ok := timestamps.ParseLegacy(value)
	if !ok {
		return time.Time{}, errors.Errorf("unreadable time %q", value)
	}
	return at.UTC(), nil
}
