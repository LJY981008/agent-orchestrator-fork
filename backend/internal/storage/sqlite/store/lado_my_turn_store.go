package store

// LADO fork: what the "my turn" list reads beyond the task list, and the
// handled records of its decisions (issue #280).

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// LadoTaskPartsForEntries returns the parts of each queue entry's run, in the
// plan's order, in one read.
func (s *Store) LadoTaskPartsForEntries(ctx context.Context, entryIDs []domain.LadoQueueEntryID) (map[domain.LadoQueueEntryID][]domain.LadoTaskPart, error) {
	out := map[domain.LadoQueueEntryID][]domain.LadoTaskPart{}
	if len(entryIDs) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(entryIDs))
	for _, id := range entryIDs {
		ids = append(ids, string(id))
	}
	rows, err := s.qr.ListLadoTaskPartsForEntries(ctx, ids)
	if err != nil {
		return nil, errors.Errorf("list LADO task parts: %w", err)
	}
	for _, row := range rows {
		part := ladoTaskPartFromGen(row)
		out[part.QueueEntryID] = append(out[part.QueueEntryID], part)
	}
	return out, nil
}

// ListOpenLadoApprovalBundlesByProject returns a project's proposed bundles,
// oldest first, with their items.
func (s *Store) ListOpenLadoApprovalBundlesByProject(ctx context.Context, projectID domain.ProjectID) ([]domain.LadoApprovalBundle, error) {
	rows, err := s.qr.ListOpenLadoApprovalBundlesByProject(ctx, string(projectID))
	if err != nil {
		return nil, errors.Errorf("list open LADO approval bundles: %w", err)
	}
	out := make([]domain.LadoApprovalBundle, 0, len(rows))
	for _, row := range rows {
		b, err := s.ladoApprovalBundle(ctx, s.qr, row)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

// LadoVerifiedAt returns when each execution's head first passed
// verification; one that never did is missing.
func (s *Store) LadoVerifiedAt(ctx context.Context, sessions []domain.SessionID) (map[domain.SessionID]time.Time, error) {
	out := map[domain.SessionID]time.Time{}
	if len(sessions) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(sessions))
	for _, id := range sessions {
		ids = append(ids, string(id))
	}
	rows, err := s.qr.ListLadoVerifiedAtForSessions(ctx, ids)
	if err != nil {
		return nil, errors.Errorf("list LADO verification times: %w", err)
	}
	for _, row := range rows {
		if row.VerifiedAt.Valid {
			out[domain.SessionID(row.SessionID)] = row.VerifiedAt.Time
		}
	}
	return out, nil
}

// LadoOpenDBChangeRunTimes returns, for each execution of a project with a DB
// change run not done, when its oldest such run was created.
func (s *Store) LadoOpenDBChangeRunTimes(ctx context.Context, projectID domain.ProjectID) (map[domain.SessionID]time.Time, error) {
	rows, err := s.qr.ListLadoOpenDBChangeRunTimes(ctx, string(projectID))
	if err != nil {
		return nil, errors.Errorf("list LADO DB change run times: %w", err)
	}
	out := map[domain.SessionID]time.Time{}
	for _, row := range rows {
		id := domain.SessionID(row.ExecutionSessionID)
		if _, seen := out[id]; !seen {
			out[id] = row.CreatedAt
		}
	}
	return out, nil
}

// RecordLadoMyTurnHandled finds the decision records in.Ref names in
// in.ProjectID and appends a my_turn.handled event for each one that has
// none yet, in one transaction. It reports false, writing nothing, when
// there is no such record.
func (s *Store) RecordLadoMyTurnHandled(ctx context.Context, in domain.LadoMyTurnHandled, at time.Time) (bool, error) {
	subjectKind, ok := domain.LadoMyTurnSubjectKind(in.Kind)
	if !ok {
		return false, errors.Errorf("record LADO my turn handled: kind %q has no decision record", in.Kind)
	}
	payload, err := json.Marshal(map[string]string{"projectId": string(in.ProjectID)})
	if err != nil {
		return false, errors.Errorf("record LADO my turn handled: %w", err)
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return false, err
	}
	defer s.writeMu.Unlock()
	found := false
	err = s.inTx(ctx, "record LADO my turn handled", func(q *gen.Queries) error {
		ids, err := ladoMyTurnDecisionIDs(ctx, q, in)
		if err != nil {
			return err
		}
		found = len(ids) > 0
		for _, id := range ids {
			n, err := q.CountLadoMyTurnHandled(ctx, gen.CountLadoMyTurnHandledParams{SubjectKind: subjectKind, SubjectID: id})
			if err != nil {
				return errors.Errorf("read handled records: %w", err)
			}
			if n > 0 {
				continue
			}
			if _, err := appendLadoAuditEventTx(ctx, q, domain.LadoAuditEvent{
				At: at, Actor: "api", Action: domain.LadoAuditMyTurnHandled,
				SubjectKind: subjectKind, SubjectID: id, Payload: payload,
			}); err != nil {
				return errors.Errorf("append handled record: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return found, nil
}

func ladoMyTurnDecisionIDs(ctx context.Context, q *gen.Queries, in domain.LadoMyTurnHandled) ([]string, error) {
	project := string(in.ProjectID)
	var id string
	var err error
	switch in.Kind {
	case domain.LadoMyTurnPlanBundle:
		ids, err := q.ListLadoMyTurnBundleApprovals(ctx, gen.ListLadoMyTurnBundleApprovalsParams{BundleID: in.Ref, ProjectID: project})
		if err != nil {
			return nil, errors.Errorf("read bundle approvals: %w", err)
		}
		return ids, nil
	case domain.LadoMyTurnPlanApproval:
		id, err = q.GetLadoMyTurnPlanApproval(ctx, gen.GetLadoMyTurnPlanApprovalParams{RevisionID: in.Ref, ProjectID: project})
	case domain.LadoMyTurnIntegrationApproval:
		id, err = q.GetLadoMyTurnIntegrationApproval(ctx, gen.GetLadoMyTurnIntegrationApprovalParams{SessionID: in.Ref, ProjectID: project})
	case domain.LadoMyTurnAsk:
		id, err = q.GetLadoMyTurnAskAnswer(ctx, gen.GetLadoMyTurnAskAnswerParams{ProjectID: project, SessionID: string(in.SessionID), AskKey: in.Ref})
	case domain.LadoMyTurnDBChange:
		id, err = q.GetLadoMyTurnDBChangeRun(ctx, gen.GetLadoMyTurnDBChangeRunParams{ProjectID: project, SessionID: in.Ref})
	default:
		return nil, errors.Errorf("kind %q has no decision record", in.Kind)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Errorf("read decision record: %w", err)
	}
	return []string{id}, nil
}
