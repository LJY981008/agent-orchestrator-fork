package store

// LADO fork: approval bundles and the waits of approvals (issue #141,
// docs/LJY-PRD/TDD.md §5.2 and §5.3).

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// InsertLadoApprovalBundle stores a proposal with its items as proposed, and
// supersedes the open proposals of the same orchestrator session, naming
// the new one in their superseded_by. It appends proposed and, for each
// proposal it superseded, the event superseded returns, in the same
// transaction, and returns the ids it superseded.
func (s *Store) InsertLadoApprovalBundle(ctx context.Context, b domain.LadoApprovalBundle, proposed domain.LadoAuditEvent,
	superseded func(old domain.LadoApprovalBundleID) domain.LadoAuditEvent) ([]domain.LadoApprovalBundleID, error) {
	if b.ID == "" || b.ProjectID == "" || b.OrchestratorSessionID == "" || b.CreatedAt.IsZero() {
		return nil, errors.New("insert LADO approval bundle: an id, a project, a session and a time are required")
	}
	if err := domain.ValidateLadoApprovalBundleItems(b.Items); err != nil {
		return nil, errors.Errorf("insert LADO approval bundle: %w", err)
	}
	after, err := json.Marshal(nonNilTaskIDs(b.After))
	if err != nil {
		return nil, errors.Errorf("insert LADO approval bundle: %w", err)
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return nil, err
	}
	defer s.writeMu.Unlock()
	var replaced []domain.LadoApprovalBundleID
	err = s.inTx(ctx, "insert LADO approval bundle", func(q *gen.Queries) error {
		open, err := q.ListOpenLadoApprovalBundleIDsBySession(ctx, string(b.OrchestratorSessionID))
		if err != nil {
			return err
		}
		if err := q.InsertLadoApprovalBundle(ctx, gen.InsertLadoApprovalBundleParams{
			ID:                    string(b.ID),
			ProjectID:             string(b.ProjectID),
			OrchestratorSessionID: string(b.OrchestratorSessionID),
			Note:                  b.Note,
			AfterTaskIds:          string(after),
			CreatedAt:             b.CreatedAt.UTC(),
		}); err != nil {
			return err
		}
		for _, item := range b.Items {
			if err := q.InsertLadoApprovalBundleItem(ctx, gen.InsertLadoApprovalBundleItemParams{
				BundleID:       string(b.ID),
				Position:       int64(item.Position),
				TaskID:         string(item.TaskID),
				RevisionID:     string(item.RevisionID),
				RevisionSha256: item.RevisionSHA256,
				Stage:          int64(item.Stage),
			}); err != nil {
				return err
			}
		}
		if _, err := appendLadoAuditEventTx(ctx, q, proposed); err != nil {
			return err
		}
		for _, id := range open {
			n, err := q.SupersedeLadoApprovalBundle(ctx, gen.SupersedeLadoApprovalBundleParams{
				SupersededBy: string(b.ID),
				DecidedAt:    ladoNullTime(b.CreatedAt),
				ID:           id,
			})
			if err != nil {
				return err
			}
			if n == 0 {
				continue
			}
			replaced = append(replaced, domain.LadoApprovalBundleID(id))
			if superseded != nil {
				if _, err := appendLadoAuditEventTx(ctx, q, superseded(domain.LadoApprovalBundleID(id))); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return replaced, nil
}

// LadoApprovalBundle returns one bundle with its items and how many earlier
// proposals it superseded.
func (s *Store) LadoApprovalBundle(ctx context.Context, id domain.LadoApprovalBundleID) (domain.LadoApprovalBundle, bool, error) {
	row, err := s.qr.GetLadoApprovalBundle(ctx, string(id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LadoApprovalBundle{}, false, nil
	}
	if err != nil {
		return domain.LadoApprovalBundle{}, false, errors.Errorf("read LADO approval bundle: %w", err)
	}
	b, err := s.ladoApprovalBundle(ctx, s.qr, row)
	if err != nil {
		return domain.LadoApprovalBundle{}, false, err
	}
	return b, true, nil
}

// ListLadoApprovalBundles returns an orchestrator session's open proposals
// and the ones approved or dismissed since decidedSince, newest first, with
// their items. Superseded proposals are left out: the proposal that replaced
// them counts them.
func (s *Store) ListLadoApprovalBundles(ctx context.Context, sessionID domain.SessionID, decidedSince time.Time) ([]domain.LadoApprovalBundle, error) {
	rows, err := s.qr.ListLadoApprovalBundlesBySession(ctx, gen.ListLadoApprovalBundlesBySessionParams{
		SessionID:    string(sessionID),
		DecidedSince: ladoNullTime(decidedSince),
	})
	if err != nil {
		return nil, errors.Errorf("list LADO approval bundles: %w", err)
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

// DismissLadoApprovalBundle closes an open proposal without approving any of
// it and appends event with it. It reports false, writing nothing, when the
// bundle is not a proposal any more.
func (s *Store) DismissLadoApprovalBundle(ctx context.Context, id domain.LadoApprovalBundleID, at time.Time, event domain.LadoAuditEvent) (bool, error) {
	if err := s.writeMu.LockContext(ctx); err != nil {
		return false, err
	}
	defer s.writeMu.Unlock()
	dismissed := false
	err := s.inTx(ctx, "dismiss LADO approval bundle", func(q *gen.Queries) error {
		n, err := q.DismissLadoApprovalBundle(ctx, gen.DismissLadoApprovalBundleParams{DecidedAt: ladoNullTime(at), ID: string(id)})
		if err != nil || n == 0 {
			return err
		}
		dismissed = true
		_, err = appendLadoAuditEventTx(ctx, q, event)
		return err
	})
	if err != nil {
		return false, err
	}
	return dismissed, nil
}

// LadoPlanApprovalWaits returns the tasks an approval waits for, in the
// order the bundle gave them; none for an approval made without a bundle.
func (s *Store) LadoPlanApprovalWaits(ctx context.Context, approvalID domain.LadoPlanApprovalID) ([]domain.LadoTaskID, error) {
	rows, err := s.qr.ListLadoPlanApprovalWaits(ctx, string(approvalID))
	if err != nil {
		return nil, errors.Errorf("read LADO approval waits: %w", err)
	}
	return ladoTaskIDs(rows), nil
}

// LadoValidApprovalWaits returns the tasks the valid approval of a task
// waits for: its newest approval, while that covers its latest revision. A
// task without one waits for nothing.
func (s *Store) LadoValidApprovalWaits(ctx context.Context, taskID domain.LadoTaskID) ([]domain.LadoTaskID, error) {
	rows, err := s.qr.ListLadoValidApprovalWaits(ctx, string(taskID))
	if err != nil {
		return nil, errors.Errorf("read LADO approval waits: %w", err)
	}
	return ladoTaskIDs(rows), nil
}

// ApproveLadoPlanBundle approves the items the developer kept of a proposal
// with one presence proof, in one transaction (decision 6 of the #141 plan).
// It checks the bundle is still proposed (domain.ErrLadoBundleNotProposed)
// and, again, that no approval's waits lead back to a task it approves
// through the valid approvals of other tasks (domain.ErrLadoBundleWaitCycle).
// Each approval is written as ApproveLadoPlan writes one, the first with the
// proof's nonce and the others with LadoDerivedPresenceNonce, with its waits
// and its item's approval id; then the bundle becomes approved with the
// proof's nonce and event is appended. When any part fails, nothing is kept.
func (s *Store) ApproveLadoPlanBundle(ctx context.Context, bundleID domain.LadoApprovalBundleID, approvals []domain.LadoBundleItemApproval,
	proof domain.LadoPresenceProof, at time.Time, event domain.LadoAuditEvent) error {
	if len(approvals) == 0 {
		return errors.New("approve LADO approval bundle: an approval is required")
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	err := s.inTx(ctx, "approve LADO approval bundle", func(q *gen.Queries) error {
		row, err := q.GetLadoApprovalBundle(ctx, string(bundleID))
		if errors.Is(err, sql.ErrNoRows) || (err == nil && row.State != string(domain.LadoApprovalBundleProposed)) {
			return domain.ErrLadoBundleNotProposed
		}
		if err != nil {
			return err
		}
		if err := checkLadoBundleWaitCycleTx(ctx, q, approvals); err != nil {
			return err
		}
		for i, a := range approvals {
			itemProof := proof
			itemProof.Nonce = LadoDerivedPresenceNonce(proof.Nonce, i)
			snapshot, entry := a.Snapshot, a.Entry
			stored, _, err := approveLadoPlanTx(ctx, q, a.Approval, itemProof, a.Event, &snapshot, &entry)
			if err != nil {
				return err
			}
			for pos, task := range a.Waits {
				if err := q.InsertLadoPlanApprovalWait(ctx, gen.InsertLadoPlanApprovalWaitParams{
					ApprovalID: string(stored.ID),
					WaitTaskID: string(task),
					Position:   int64(pos),
				}); err != nil {
					return err
				}
			}
			n, err := q.SetLadoApprovalBundleItemApproval(ctx, gen.SetLadoApprovalBundleItemApprovalParams{
				ApprovalID: ladoNullString(string(stored.ID)),
				BundleID:   string(bundleID),
				Position:   int64(a.Position),
			})
			if err != nil {
				return err
			}
			if n == 0 {
				return errors.Errorf("bundle %s has no item at position %d", bundleID, a.Position)
			}
		}
		n, err := q.ApproveLadoApprovalBundleRow(ctx, gen.ApproveLadoApprovalBundleRowParams{
			DecidedAt:  ladoNullTime(at),
			ProofNonce: proof.Nonce,
			ID:         string(bundleID),
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return domain.ErrLadoBundleNotProposed
		}
		_, err = appendLadoAuditEventTx(ctx, q, event)
		return err
	})
	return unwrapLadoSentinel(err)
}

// checkLadoBundleWaitCycleTx refuses approvals whose waits lead back to the
// task an approval is for: a task of approvals waits for what its new
// approval says, any other task for what its valid approval says.
func checkLadoBundleWaitCycleTx(ctx context.Context, q *gen.Queries, approvals []domain.LadoBundleItemApproval) error {
	fresh := make(map[domain.LadoTaskID][]domain.LadoTaskID, len(approvals))
	for _, a := range approvals {
		fresh[a.Approval.TaskID] = a.Waits
	}
	waitsOf := func(task domain.LadoTaskID) ([]domain.LadoTaskID, error) {
		if waits, ok := fresh[task]; ok {
			return waits, nil
		}
		rows, err := q.ListLadoValidApprovalWaits(ctx, string(task))
		return ladoTaskIDs(rows), err
	}
	for _, a := range approvals {
		path, err := domain.LadoBundleWaitReaches(a.Waits, map[domain.LadoTaskID]bool{a.Approval.TaskID: true}, waitsOf)
		if err != nil {
			return err
		}
		if path != nil {
			return errors.Errorf("%w: %s waits for %v", domain.ErrLadoBundleWaitCycle, a.Approval.TaskID, path)
		}
	}
	return nil
}

// ladoApprovalBundle reads a bundle row's items and superseded count.
func (s *Store) ladoApprovalBundle(ctx context.Context, q *gen.Queries, row gen.LadoApprovalBundle) (domain.LadoApprovalBundle, error) {
	b := domain.LadoApprovalBundle{
		ID:                    domain.LadoApprovalBundleID(row.ID),
		ProjectID:             domain.ProjectID(row.ProjectID),
		OrchestratorSessionID: domain.SessionID(row.OrchestratorSessionID),
		Note:                  row.Note,
		State:                 domain.LadoApprovalBundleState(row.State),
		SupersededBy:          domain.LadoApprovalBundleID(row.SupersededBy),
		CreatedAt:             row.CreatedAt.UTC(),
		ProofNonce:            row.ProofNonce,
	}
	if row.DecidedAt.Valid {
		b.DecidedAt = row.DecidedAt.Time.UTC()
	}
	var after []string
	if err := json.Unmarshal([]byte(row.AfterTaskIds), &after); err != nil {
		return domain.LadoApprovalBundle{}, errors.Errorf("read LADO approval bundle %s: %w", row.ID, err)
	}
	b.After = ladoTaskIDs(after)
	items, err := q.ListLadoApprovalBundleItems(ctx, row.ID)
	if err != nil {
		return domain.LadoApprovalBundle{}, errors.Errorf("read LADO approval bundle items: %w", err)
	}
	b.Items = make([]domain.LadoApprovalBundleItem, 0, len(items))
	for _, item := range items {
		b.Items = append(b.Items, domain.LadoApprovalBundleItem{
			BundleID:       domain.LadoApprovalBundleID(item.BundleID),
			Position:       int(item.Position),
			TaskID:         domain.LadoTaskID(item.TaskID),
			RevisionID:     domain.LadoPlanRevisionID(item.RevisionID),
			RevisionSHA256: item.RevisionSha256,
			Stage:          int(item.Stage),
			ApprovalID:     domain.LadoPlanApprovalID(item.ApprovalID.String),
		})
	}
	n, err := q.CountLadoApprovalBundlesSupersededBy(ctx, row.ID)
	if err != nil {
		return domain.LadoApprovalBundle{}, errors.Errorf("count superseded LADO approval bundles: %w", err)
	}
	b.SupersededCount = int(n)
	return b, nil
}

func ladoTaskIDs(rows []string) []domain.LadoTaskID {
	out := make([]domain.LadoTaskID, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.LadoTaskID(row))
	}
	return out
}

func nonNilTaskIDs(ids []domain.LadoTaskID) []domain.LadoTaskID {
	if ids == nil {
		return []domain.LadoTaskID{}
	}
	return ids
}
