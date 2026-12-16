package store

// LADO fork: project setup items and repository harness splits (issue #119,
// domain.LadoSetupRepoSplit). A split is recorded pending_merge with its
// entries, presence proof and audit event; it is activated, abandoned or
// reverted by compare-and-set on its state, and every step that creates or
// ends items commits them with the state change and its audit event.

import (
	"context"
	"database/sql"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// CreateLadoSetupRepoSplit records an approved split pending_merge with the
// entries it moves (each pending, numbered by Position), the presence proof
// that approved it and its audit event in one transaction. A project with a
// split pending_merge or reverting is refused with
// domain.ErrLadoSetupRepoSplitPending, a proof whose nonce was used before
// with domain.ErrLadoPresenceReplayed, and a split or entry that cannot be
// stored with domain.ErrLadoSetupRepoSplitInvalid. When any part fails,
// nothing is kept.
func (s *Store) CreateLadoSetupRepoSplit(ctx context.Context, split domain.LadoSetupRepoSplit, entries []domain.LadoSetupRepoSplitEntry, event domain.LadoAuditEvent, proof *domain.LadoPresenceProof) error {
	if err := checkNewLadoSetupRepoSplit(split, entries); err != nil {
		return errors.Errorf("record LADO setup repository split: %w", err)
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	err := s.inTx(ctx, "record LADO setup repository split", func(q *gen.Queries) error {
		splits, err := q.ListLadoSetupRepoSplitsForProject(ctx, string(split.ProjectID))
		if err != nil {
			return err
		}
		for _, other := range splits {
			if domain.LadoSetupRepoSplitState(other.State).Open() {
				return domain.ErrLadoSetupRepoSplitPending
			}
		}
		if err := insertLadoPresenceProofIfAny(ctx, q, proof); err != nil {
			return err
		}
		err = q.InsertLadoSetupRepoSplit(ctx, gen.InsertLadoSetupRepoSplitParams{
			ID:         string(split.ID),
			ProjectID:  string(split.ProjectID),
			BaseRef:    split.BaseRef,
			BaseCommit: split.BaseCommit,
			PlanSha256: split.PlanSHA256,
			ProofNonce: split.ProofNonce,
			Os:         split.OS,
			Actor:      split.Actor,
			CreatedAt:  split.CreatedAt.UTC(),
			UpdatedAt:  split.CreatedAt.UTC(),
		})
		if isSQLiteUnique(err) {
			return domain.ErrLadoSetupRepoSplitPending
		}
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := q.InsertLadoSetupRepoSplitEntry(ctx, gen.InsertLadoSetupRepoSplitEntryParams{
				SplitID:           string(split.ID),
				Position:          int64(e.Position),
				Target:            string(e.Target),
				Tool:              string(e.Tool),
				Kind:              string(e.Kind),
				Name:              e.Name,
				RepoPath:          e.RepoPath,
				RepoKey:           e.Key,
				OriginalSha256:    e.OriginalSHA256,
				ContentKind:       string(e.ContentKind),
				ContentSha256:     e.ContentSHA256,
				SizeBytes:         e.Size,
				Executable:        boolInt(e.Executable),
				InstructionTarget: string(e.InstructionTarget),
				ConnectorKey:      e.ConnectorKey,
			}); err != nil {
				return err
			}
		}
		_, err = appendLadoAuditEventTx(ctx, q, event)
		return err
	})
	return unwrapLadoSetupSentinel(err)
}

// checkNewLadoSetupRepoSplit checks a split about to be recorded: valid,
// pending_merge without a task or an end, with at least one entry, each
// valid, pending and at its own position.
func checkNewLadoSetupRepoSplit(split domain.LadoSetupRepoSplit, entries []domain.LadoSetupRepoSplitEntry) error {
	if err := split.Validate(); err != nil {
		return err
	}
	if split.State != domain.LadoSetupRepoSplitPendingMerge || split.TaskID != "" || split.RevertTaskID != "" ||
		!split.ActivatedAt.IsZero() || !split.RevertRequestedAt.IsZero() || !split.EndedAt.IsZero() {
		return errors.Errorf("%w: a new split is pending_merge without a task or later times", domain.ErrLadoSetupRepoSplitInvalid)
	}
	if len(entries) == 0 {
		return errors.Errorf("%w: a split moves at least one entry", domain.ErrLadoSetupRepoSplitInvalid)
	}
	positions := make(map[int]bool, len(entries))
	for _, e := range entries {
		if err := e.Validate(); err != nil {
			return err
		}
		if e.SplitID != "" && e.SplitID != split.ID {
			return errors.Errorf("%w: entry %d names split %s", domain.ErrLadoSetupRepoSplitInvalid, e.Position, e.SplitID)
		}
		if e.State != domain.LadoSetupRepoSplitEntryPending || e.ItemID != "" || e.ConnectorID != "" ||
			e.RulesBeforeSHA256 != "" || e.RulesAfterSHA256 != "" {
			return errors.Errorf("%w: entry %d of a new split is pending and created nothing", domain.ErrLadoSetupRepoSplitInvalid, e.Position)
		}
		if positions[e.Position] {
			return errors.Errorf("%w: position %d is used twice", domain.ErrLadoSetupRepoSplitInvalid, e.Position)
		}
		positions[e.Position] = true
	}
	return nil
}

// LadoSetupRepoSplit returns one split with its entries in position order.
func (s *Store) LadoSetupRepoSplit(ctx context.Context, id domain.LadoSetupRepoSplitID) (domain.LadoSetupRepoSplit, []domain.LadoSetupRepoSplitEntry, bool, error) {
	row, err := s.qr.GetLadoSetupRepoSplit(ctx, string(id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LadoSetupRepoSplit{}, nil, false, nil
	}
	if err != nil {
		return domain.LadoSetupRepoSplit{}, nil, false, errors.Errorf("read LADO setup repository split: %w", err)
	}
	entries, err := s.LadoSetupRepoSplitEntries(ctx, id)
	if err != nil {
		return domain.LadoSetupRepoSplit{}, nil, false, err
	}
	return ladoSetupRepoSplitFromGen(row), entries, true, nil
}

// LadoSetupRepoSplitEntries returns a split's entries in position order.
func (s *Store) LadoSetupRepoSplitEntries(ctx context.Context, id domain.LadoSetupRepoSplitID) ([]domain.LadoSetupRepoSplitEntry, error) {
	rows, err := s.qr.ListLadoSetupRepoSplitEntries(ctx, string(id))
	if err != nil {
		return nil, errors.Errorf("list LADO setup repository split entries: %w", err)
	}
	entries := make([]domain.LadoSetupRepoSplitEntry, 0, len(rows))
	for _, row := range rows {
		entries = append(entries, ladoSetupRepoSplitEntryFromGen(row))
	}
	return entries, nil
}

// ListLadoSetupRepoSplits returns a project's splits, newest first.
func (s *Store) ListLadoSetupRepoSplits(ctx context.Context, projectID domain.ProjectID) ([]domain.LadoSetupRepoSplit, error) {
	rows, err := s.qr.ListLadoSetupRepoSplitsForProject(ctx, string(projectID))
	if err != nil {
		return nil, errors.Errorf("list LADO setup repository splits: %w", err)
	}
	return ladoSetupRepoSplitsFromGen(rows), nil
}

// ListOpenLadoSetupRepoSplits returns every split pending_merge or reverting,
// oldest first: the ones the split loop drives.
func (s *Store) ListOpenLadoSetupRepoSplits(ctx context.Context) ([]domain.LadoSetupRepoSplit, error) {
	rows, err := s.qr.ListOpenLadoSetupRepoSplits(ctx)
	if err != nil {
		return nil, errors.Errorf("list open LADO setup repository splits: %w", err)
	}
	return ladoSetupRepoSplitsFromGen(rows), nil
}

// SetLadoSetupRepoSplitTask records a split's cleanup task. It is recorded
// once, while the split is pending_merge; otherwise the error is
// domain.ErrLadoSetupRepoSplitState.
func (s *Store) SetLadoSetupRepoSplitTask(ctx context.Context, id domain.LadoSetupRepoSplitID, taskID domain.LadoTaskID, at time.Time) error {
	if taskID == "" {
		return errors.New("set LADO setup repository split task: task id is required")
	}
	return s.updateLadoSetupRepoSplit(ctx, func(q *gen.Queries) (int64, error) {
		return q.SetLadoSetupRepoSplitTask(ctx, gen.SetLadoSetupRepoSplitTaskParams{TaskID: string(taskID), UpdatedAt: at.UTC(), ID: string(id)})
	})
}

// SetLadoSetupRepoSplitRevertTask records the task of a split's revert. It
// is recorded once per revert, while the split is reverting; otherwise the
// error is domain.ErrLadoSetupRepoSplitState.
func (s *Store) SetLadoSetupRepoSplitRevertTask(ctx context.Context, id domain.LadoSetupRepoSplitID, taskID domain.LadoTaskID, at time.Time) error {
	if taskID == "" {
		return errors.New("set LADO setup repository split revert task: task id is required")
	}
	return s.updateLadoSetupRepoSplit(ctx, func(q *gen.Queries) (int64, error) {
		return q.SetLadoSetupRepoSplitRevertTask(ctx, gen.SetLadoSetupRepoSplitRevertTaskParams{RevertTaskID: string(taskID), UpdatedAt: at.UTC(), ID: string(id)})
	})
}

// SetLadoSetupRepoSplitError records the last error of the loop that drives
// a split, empty once a step succeeds. The same error again writes nothing,
// and a split that does not exist is no error.
func (s *Store) SetLadoSetupRepoSplitError(ctx context.Context, id domain.LadoSetupRepoSplitID, message string, at time.Time) error {
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	if _, err := s.qw.SetLadoSetupRepoSplitError(ctx, gen.SetLadoSetupRepoSplitErrorParams{Error: message, UpdatedAt: at.UTC(), ID: string(id)}); err != nil {
		return errors.Errorf("set LADO setup repository split error: %w", err)
	}
	return nil
}

// SetLadoSetupRepoSplitEntryConnector records the connector a pending
// connector entry created, as soon as it exists, so a retry reuses it. Any
// other entry is refused with domain.ErrLadoSetupRepoSplitState.
func (s *Store) SetLadoSetupRepoSplitEntryConnector(ctx context.Context, id domain.LadoSetupRepoSplitID, position int, connectorID string) error {
	if connectorID == "" {
		return errors.New("set LADO setup repository split connector: connector id is required")
	}
	return s.updateLadoSetupRepoSplit(ctx, func(q *gen.Queries) (int64, error) {
		return q.SetLadoSetupRepoSplitEntryConnector(ctx, gen.SetLadoSetupRepoSplitEntryConnectorParams{
			ConnectorID: connectorID, SplitID: string(id), Position: int64(position),
		})
	})
}

// SkipLadoSetupRepoSplitEntry ends a pending connector entry that failed its
// check at activation as skipped for reason, together with its audit event.
// Any other entry is refused with domain.ErrLadoSetupRepoSplitState.
func (s *Store) SkipLadoSetupRepoSplitEntry(ctx context.Context, id domain.LadoSetupRepoSplitID, position int, reason domain.LadoSetupRepoSplitReason, event domain.LadoAuditEvent) error {
	if !reason.Valid() {
		return errors.Errorf("skip LADO setup repository split entry: %w: unknown reason %q", domain.ErrLadoSetupRepoSplitInvalid, reason)
	}
	return s.updateLadoSetupRepoSplitAudited(ctx, "skip LADO setup repository split entry", event, func(q *gen.Queries) error {
		return requireOneRow(q.SkipLadoSetupRepoSplitEntry(ctx, gen.SkipLadoSetupRepoSplitEntryParams{
			SkipReason: string(reason), SplitID: string(id), Position: int64(position),
		}))
	})
}

// ActivateLadoSetupRepoSplit activates a pending_merge split at at in one
// transaction: it stores items, the project items the split creates, each
// with its version as version 1, marks entries active (each names its
// position, an item entry the item it created, an instruction entry the
// rules' hashes around its block), and appends the audit event. Every
// pending entry of the split is either in entries or was skipped before; a
// connector entry needs its connector id recorded. Each item belongs to the
// split's project and is created by exactly one item entry. A split that is
// not pending_merge is refused with domain.ErrLadoSetupRepoSplitState, an
// item a live item of the project holds with domain.ErrLadoSetupItemExists.
func (s *Store) ActivateLadoSetupRepoSplit(ctx context.Context, id domain.LadoSetupRepoSplitID, at time.Time, items []domain.LadoSetupItemWithVersion, entries []domain.LadoSetupRepoSplitEntry, event domain.LadoAuditEvent) error {
	if at.IsZero() {
		return errors.New("activate LADO setup repository split: time is required")
	}
	return s.updateLadoSetupRepoSplitAudited(ctx, "activate LADO setup repository split", event, func(q *gen.Queries) error {
		row, err := q.GetLadoSetupRepoSplit(ctx, string(id))
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrLadoSetupRepoSplitState
		}
		if err != nil {
			return err
		}
		stored, err := q.ListLadoSetupRepoSplitEntries(ctx, string(id))
		if err != nil {
			return err
		}
		if err := checkLadoSetupRepoSplitActivation(ladoSetupRepoSplitFromGen(row), stored, items, entries); err != nil {
			return err
		}
		if err := requireOneRow(q.ActivateLadoSetupRepoSplit(ctx, gen.ActivateLadoSetupRepoSplitParams{
			ActivatedAt: ladoNullTime(at), UpdatedAt: at.UTC(), ID: string(id),
		})); err != nil {
			return err
		}
		for _, it := range items {
			if err := insertLadoSetupItemTx(ctx, q, it.Item); err != nil {
				return err
			}
			v := it.Version
			v.ItemID, v.Version = it.Item.ID, 1
			if err := insertLadoSetupItemVersionTx(ctx, q, v); err != nil {
				return err
			}
		}
		for _, e := range entries {
			if err := requireOneRow(q.ActivateLadoSetupRepoSplitEntry(ctx, gen.ActivateLadoSetupRepoSplitEntryParams{
				ItemID:            sql.NullString{String: string(e.ItemID), Valid: e.ItemID != ""},
				RulesBeforeSha256: e.RulesBeforeSHA256,
				RulesAfterSha256:  e.RulesAfterSHA256,
				SplitID:           string(id),
				Position:          int64(e.Position),
			})); err != nil {
				return err
			}
		}
		return nil
	})
}

// checkLadoSetupRepoSplitActivation checks an activation against the stored
// split and entries before anything is written.
func checkLadoSetupRepoSplitActivation(split domain.LadoSetupRepoSplit, stored []gen.LadoSetupRepoSplitEntry, items []domain.LadoSetupItemWithVersion, entries []domain.LadoSetupRepoSplitEntry) error {
	if split.State != domain.LadoSetupRepoSplitPendingMerge {
		return domain.ErrLadoSetupRepoSplitState
	}
	byPosition := make(map[int]domain.LadoSetupRepoSplitEntry, len(stored))
	for _, row := range stored {
		e := ladoSetupRepoSplitEntryFromGen(row)
		byPosition[e.Position] = e
	}
	itemsByID := make(map[domain.LadoSetupItemID]domain.LadoSetupItem, len(items))
	for _, it := range items {
		if it.Item.ProjectID != split.ProjectID {
			return errors.Errorf("%w: item %s belongs to project %q, the split to %s", domain.ErrLadoSetupRepoSplitInvalid, it.Item.ID, it.Item.ProjectID, split.ProjectID)
		}
		if _, ok := itemsByID[it.Item.ID]; ok {
			return errors.Errorf("%w: item %s is listed twice", domain.ErrLadoSetupRepoSplitInvalid, it.Item.ID)
		}
		itemsByID[it.Item.ID] = it.Item
	}
	activated := make(map[int]bool, len(entries))
	used := make(map[domain.LadoSetupItemID]bool, len(items))
	for _, e := range entries {
		have, ok := byPosition[e.Position]
		if !ok || have.State != domain.LadoSetupRepoSplitEntryPending || activated[e.Position] {
			return errors.Errorf("%w: entry %d is not a pending entry of the split", domain.ErrLadoSetupRepoSplitState, e.Position)
		}
		activated[e.Position] = true
		switch have.Target {
		case domain.LadoSetupRepoSplitTargetConnector:
			if have.ConnectorID == "" {
				return errors.Errorf("%w: connector entry %d has no connector recorded", domain.ErrLadoSetupRepoSplitState, e.Position)
			}
			if e.ItemID != "" {
				return errors.Errorf("%w: connector entry %d names an item", domain.ErrLadoSetupRepoSplitInvalid, e.Position)
			}
		case domain.LadoSetupRepoSplitTargetItem:
			item, ok := itemsByID[e.ItemID]
			if !ok || used[e.ItemID] {
				return errors.Errorf("%w: item entry %d names item %q, which the activation does not create once", domain.ErrLadoSetupRepoSplitInvalid, e.Position, e.ItemID)
			}
			if item.Tool != have.Tool || item.Kind != have.Kind || item.Name != have.Name {
				return errors.Errorf("%w: entry %d is %s %s %q, its item %s %s %q", domain.ErrLadoSetupRepoSplitInvalid, e.Position,
					have.Tool, have.Kind, have.Name, item.Tool, item.Kind, item.Name)
			}
			used[e.ItemID] = true
		default:
			if e.ItemID != "" {
				return errors.Errorf("%w: %s entry %d names an item", domain.ErrLadoSetupRepoSplitInvalid, have.Target, e.Position)
			}
		}
		instructions := have.Target == domain.LadoSetupRepoSplitTargetInstructions
		if !instructions && (e.RulesBeforeSHA256 != "" || e.RulesAfterSHA256 != "") {
			return errors.Errorf("%w: %s entry %d has instruction hashes", domain.ErrLadoSetupRepoSplitInvalid, have.Target, e.Position)
		}
		if instructions && (!ladoValidSum(e.RulesBeforeSHA256) || !ladoValidSum(e.RulesAfterSHA256)) {
			return errors.Errorf("%w: instruction entry %d needs the rules' hashes", domain.ErrLadoSetupRepoSplitInvalid, e.Position)
		}
	}
	if len(used) != len(items) {
		return errors.Errorf("%w: the activation creates items no entry names", domain.ErrLadoSetupRepoSplitInvalid)
	}
	for position, e := range byPosition {
		if e.State == domain.LadoSetupRepoSplitEntryPending && !activated[position] {
			return errors.Errorf("%w: entry %d is neither activated nor skipped", domain.ErrLadoSetupRepoSplitInvalid, position)
		}
	}
	return nil
}

func ladoValidSum(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// AbandonLadoSetupRepoSplit ends a pending_merge split as abandoned for
// reason at at, together with its audit event. Nothing was created, so
// nothing else changes. task_missing and discarded need a split without a
// cleanup task. Any other split is refused with
// domain.ErrLadoSetupRepoSplitState.
func (s *Store) AbandonLadoSetupRepoSplit(ctx context.Context, id domain.LadoSetupRepoSplitID, reason domain.LadoSetupRepoSplitAbandonReason, at time.Time, event domain.LadoAuditEvent) error {
	if !reason.Valid() {
		return errors.Errorf("abandon LADO setup repository split: %w: unknown reason %q", domain.ErrLadoSetupRepoSplitInvalid, reason)
	}
	if at.IsZero() {
		return errors.New("abandon LADO setup repository split: time is required")
	}
	return s.updateLadoSetupRepoSplitAudited(ctx, "abandon LADO setup repository split", event, func(q *gen.Queries) error {
		if reason.NeedsNoTask() {
			return requireOneRow(q.AbandonTasklessLadoSetupRepoSplit(ctx, gen.AbandonTasklessLadoSetupRepoSplitParams{
				AbandonReason: string(reason), EndedAt: ladoNullTime(at), UpdatedAt: at.UTC(), ID: string(id),
			}))
		}
		return requireOneRow(q.AbandonLadoSetupRepoSplit(ctx, gen.AbandonLadoSetupRepoSplitParams{
			AbandonReason: string(reason), EndedAt: ladoNullTime(at), UpdatedAt: at.UTC(), ID: string(id),
		}))
	})
}

// BeginLadoSetupRepoSplitRevert moves an active split to reverting at at,
// clearing the task of an earlier revert, with the presence proof that
// allowed it and its audit event, in one transaction. The moved setup stays
// delivered until the revert completes. A split that is not active is
// refused with domain.ErrLadoSetupRepoSplitState, a project with another
// split pending_merge or reverting with domain.ErrLadoSetupRepoSplitPending,
// and a proof whose nonce was used before with domain.ErrLadoPresenceReplayed.
func (s *Store) BeginLadoSetupRepoSplitRevert(ctx context.Context, id domain.LadoSetupRepoSplitID, at time.Time, event domain.LadoAuditEvent, proof *domain.LadoPresenceProof) error {
	if at.IsZero() {
		return errors.New("begin LADO setup repository split revert: time is required")
	}
	return s.updateLadoSetupRepoSplitAudited(ctx, "begin LADO setup repository split revert", event, func(q *gen.Queries) error {
		if err := insertLadoPresenceProofIfAny(ctx, q, proof); err != nil {
			return err
		}
		n, err := q.BeginLadoSetupRepoSplitRevert(ctx, gen.BeginLadoSetupRepoSplitRevertParams{
			RevertRequestedAt: ladoNullTime(at), UpdatedAt: at.UTC(), ID: string(id),
		})
		if isSQLiteUnique(err) {
			return domain.ErrLadoSetupRepoSplitPending
		}
		return requireOneRow(n, err)
	})
}

// CancelLadoSetupRepoSplitRevert moves a reverting split back to active at
// at, when its revert task was cancelled, together with its audit event. A
// split that is not reverting is refused with
// domain.ErrLadoSetupRepoSplitState.
func (s *Store) CancelLadoSetupRepoSplitRevert(ctx context.Context, id domain.LadoSetupRepoSplitID, at time.Time, event domain.LadoAuditEvent) error {
	return s.updateLadoSetupRepoSplitAudited(ctx, "cancel LADO setup repository split revert", event, func(q *gen.Queries) error {
		return requireOneRow(q.CancelLadoSetupRepoSplitRevert(ctx, gen.CancelLadoSetupRepoSplitRevertParams{UpdatedAt: at.UTC(), ID: string(id)}))
	})
}

// CompleteLadoSetupRepoSplitRevert ends a reverting split as reverted at at
// in one transaction: the live items its entries created are deleted (their
// versions stay), its active entries become reverted, and the audit event is
// appended. Skipped entries stay skipped. A split that is not reverting is
// refused with domain.ErrLadoSetupRepoSplitState.
func (s *Store) CompleteLadoSetupRepoSplitRevert(ctx context.Context, id domain.LadoSetupRepoSplitID, at time.Time, event domain.LadoAuditEvent) error {
	if at.IsZero() {
		return errors.New("complete LADO setup repository split revert: time is required")
	}
	return s.updateLadoSetupRepoSplitAudited(ctx, "complete LADO setup repository split revert", event, func(q *gen.Queries) error {
		if err := requireOneRow(q.CompleteLadoSetupRepoSplitRevert(ctx, gen.CompleteLadoSetupRepoSplitRevertParams{
			EndedAt: ladoNullTime(at), UpdatedAt: at.UTC(), ID: string(id),
		})); err != nil {
			return err
		}
		if _, err := q.SoftDeleteLadoSetupItemsOfRepoSplit(ctx, gen.SoftDeleteLadoSetupItemsOfRepoSplitParams{
			DeletedAt: ladoNullTime(at), SplitID: string(id),
		}); err != nil {
			return err
		}
		_, err := q.RevertLadoSetupRepoSplitEntries(ctx, string(id))
		return err
	})
}

// updateLadoSetupRepoSplit runs one compare-and-set update; no changed row
// is domain.ErrLadoSetupRepoSplitState.
func (s *Store) updateLadoSetupRepoSplit(ctx context.Context, update func(*gen.Queries) (int64, error)) error {
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	if err := requireOneRow(update(s.qw)); err != nil {
		if errors.Is(err, domain.ErrLadoSetupRepoSplitState) {
			return domain.ErrLadoSetupRepoSplitState
		}
		return errors.Errorf("update LADO setup repository split: %w", err)
	}
	return nil
}

// updateLadoSetupRepoSplitAudited runs fn and appends event in one
// transaction.
func (s *Store) updateLadoSetupRepoSplitAudited(ctx context.Context, what string, event domain.LadoAuditEvent, fn func(*gen.Queries) error) error {
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	err := s.inTx(ctx, what, func(q *gen.Queries) error {
		if err := fn(q); err != nil {
			return err
		}
		_, err := appendLadoAuditEventTx(ctx, q, event)
		return err
	})
	return unwrapLadoSetupSentinel(err)
}

// requireOneRow turns an update that changed no row into
// domain.ErrLadoSetupRepoSplitState.
func requireOneRow(n int64, err error) error {
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrLadoSetupRepoSplitState
	}
	return nil
}

// checkLadoSetupProjectBindingTx refuses a binding of a project item outside
// its project with domain.ErrLadoSetupProjectItemScope. A Task binding is in
// the project of the task it names.
func checkLadoSetupProjectBindingTx(ctx context.Context, q *gen.Queries, b domain.LadoSetupBinding) error {
	row, err := q.GetLadoSetupItem(ctx, string(b.ItemID))
	if err != nil {
		return err
	}
	item := ladoSetupItemFromGen(row)
	if item.ProjectID == "" {
		return nil
	}
	var taskProject domain.ProjectID
	if b.Scope == domain.LadoScopeTask {
		task, err := q.GetLadoTask(ctx, b.ScopeID)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return err
		default:
			taskProject = domain.ProjectID(task.ProjectID)
		}
	}
	return item.ValidateBinding(b, taskProject)
}

// unwrapLadoSetupSentinel returns the setup sentinel err wraps, so callers
// compare it directly, as unwrapLadoSentinel does for the other LADO ones.
func unwrapLadoSetupSentinel(err error) error {
	for _, sentinel := range []error{domain.ErrLadoSetupRepoSplitPending, domain.ErrLadoSetupRepoSplitState} {
		if errors.Is(err, sentinel) && !errors.Is(err, domain.ErrLadoSetupRepoSplitInvalid) {
			return sentinel
		}
	}
	return unwrapLadoSentinel(err)
}

func ladoSetupRepoSplitsFromGen(rows []gen.LadoSetupRepoSplit) []domain.LadoSetupRepoSplit {
	splits := make([]domain.LadoSetupRepoSplit, 0, len(rows))
	for _, row := range rows {
		splits = append(splits, ladoSetupRepoSplitFromGen(row))
	}
	return splits
}

func ladoSetupRepoSplitFromGen(row gen.LadoSetupRepoSplit) domain.LadoSetupRepoSplit {
	return domain.LadoSetupRepoSplit{
		ID:                domain.LadoSetupRepoSplitID(row.ID),
		ProjectID:         domain.ProjectID(row.ProjectID),
		State:             domain.LadoSetupRepoSplitState(row.State),
		AbandonReason:     domain.LadoSetupRepoSplitAbandonReason(row.AbandonReason),
		TaskID:            domain.LadoTaskID(row.TaskID),
		RevertTaskID:      domain.LadoTaskID(row.RevertTaskID),
		BaseRef:           row.BaseRef,
		BaseCommit:        row.BaseCommit,
		PlanSHA256:        row.PlanSha256,
		ProofNonce:        row.ProofNonce,
		OS:                row.Os,
		Actor:             row.Actor,
		Error:             row.Error,
		CreatedAt:         row.CreatedAt.UTC(),
		ActivatedAt:       ladoTimeFromNull(row.ActivatedAt),
		RevertRequestedAt: ladoTimeFromNull(row.RevertRequestedAt),
		EndedAt:           ladoTimeFromNull(row.EndedAt),
		UpdatedAt:         row.UpdatedAt.UTC(),
	}
}

func ladoSetupRepoSplitEntryFromGen(row gen.LadoSetupRepoSplitEntry) domain.LadoSetupRepoSplitEntry {
	return domain.LadoSetupRepoSplitEntry{
		SplitID:           domain.LadoSetupRepoSplitID(row.SplitID),
		Position:          int(row.Position),
		Target:            domain.LadoSetupRepoSplitTarget(row.Target),
		Tool:              domain.LadoSetupTool(row.Tool),
		Kind:              domain.LadoSetupKind(row.Kind),
		Name:              row.Name,
		RepoPath:          row.RepoPath,
		Key:               row.RepoKey,
		OriginalSHA256:    row.OriginalSha256,
		ContentKind:       domain.LadoSetupContentKind(row.ContentKind),
		ContentSHA256:     row.ContentSha256,
		Size:              row.SizeBytes,
		Executable:        row.Executable == 1,
		InstructionTarget: domain.LadoSetupInstructionTarget(row.InstructionTarget),
		ConnectorKey:      row.ConnectorKey,
		State:             domain.LadoSetupRepoSplitEntryState(row.EntryState),
		SkipReason:        domain.LadoSetupRepoSplitReason(row.SkipReason),
		ItemID:            domain.LadoSetupItemID(row.ItemID.String),
		ConnectorID:       row.ConnectorID,
		RulesBeforeSHA256: row.RulesBeforeSha256,
		RulesAfterSHA256:  row.RulesAfterSha256,
	}
}
