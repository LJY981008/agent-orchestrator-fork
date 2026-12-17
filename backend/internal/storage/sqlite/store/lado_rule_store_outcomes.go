package store

// LADO fork: rule outcomes (issue #124, docs/LJY-PRD/HARNESS.md §6). The
// verification loop records what a rule's validator failed or asked to
// confirm on a PR head, as observe or enforce, and removes the row when the
// head's verdict passes. The loop recomputes a head every 15 seconds, so a
// write that changes nothing touches no row and publishes no change.

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// UpsertLadoRuleOutcome records o for its rule, execution, PR, head and item.
// A new row takes o.CreatedAt (or o.UpdatedAt, or now). An existing row
// changes only when its outcome, code or summary differs, and then only
// those and updated_at: created_at, the operation, the rule version and
// fix_requested stay. It reports whether a row was added or changed.
func (s *Store) UpsertLadoRuleOutcome(ctx context.Context, o domain.LadoRuleOutcome) (bool, error) {
	switch {
	case o.RuleID == "" || o.RuleVersionID == "" || o.TaskID == "" || o.ExecutionSessionID == "" || o.HeadSHA == "" || o.ItemKind == "":
		return false, errors.New("upsert LADO rule outcome: a rule, a rule version, a task, an execution, a head and an item are required")
	case !domain.ValidLadoRuleOperation(o.Operation):
		return false, errors.Errorf("upsert LADO rule outcome: operation %q is neither observe nor enforce", o.Operation)
	case o.Outcome != domain.LadoVerifyFail && o.Outcome != domain.LadoVerifyConfirm:
		return false, errors.Errorf("upsert LADO rule outcome: outcome %q is neither fail nor confirm", o.Outcome)
	}
	at := o.UpdatedAt
	if at.IsZero() {
		at = o.CreatedAt
	}
	if at.IsZero() {
		at = time.Now()
	}
	created := o.CreatedAt
	if created.IsZero() {
		created = at
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return false, err
	}
	defer s.writeMu.Unlock()
	n, err := s.qw.UpsertLadoRuleOutcome(ctx, gen.UpsertLadoRuleOutcomeParams{
		ID:                 "lado-routcome-" + uuid.NewString(),
		RuleID:             string(o.RuleID),
		RuleVersionID:      string(o.RuleVersionID),
		Operation:          string(o.Operation),
		TaskID:             string(o.TaskID),
		ExecutionSessionID: o.ExecutionSessionID,
		PRURL:              o.PRURL,
		HeadSha:            o.HeadSHA,
		ItemKind:           string(o.ItemKind),
		Outcome:            string(o.Outcome),
		Code:               o.Code,
		Summary:            o.Summary,
		CreatedAt:          created.UTC(),
		UpdatedAt:          at.UTC(),
	})
	if err != nil {
		return false, errors.Errorf("upsert LADO rule outcome: %w", err)
	}
	return n > 0, nil
}

// MarkLadoRuleOutcomeFixRequested records that LADO asked the worker to fix
// the item on the head. It only ever sets the mark, publishes no change, and
// does nothing when the head has no row.
func (s *Store) MarkLadoRuleOutcomeFixRequested(ctx context.Context, ruleID domain.LadoRuleID, executionSessionID, prURL, headSHA string, kind domain.LadoVerifyKind) error {
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	if err := s.qw.MarkLadoRuleOutcomeFixRequested(ctx, gen.MarkLadoRuleOutcomeFixRequestedParams{
		RuleID:             string(ruleID),
		ExecutionSessionID: executionSessionID,
		PRURL:              prURL,
		HeadSha:            headSHA,
		ItemKind:           string(kind),
	}); err != nil {
		return errors.Errorf("mark LADO rule outcome fix requested: %w", err)
	}
	return nil
}

// DeleteLadoRuleOutcome removes the row of the rule, execution, PR, head and
// item, as when the head's verdict passes. It reports whether there was one.
func (s *Store) DeleteLadoRuleOutcome(ctx context.Context, ruleID domain.LadoRuleID, executionSessionID, prURL, headSHA string, kind domain.LadoVerifyKind) (bool, error) {
	if err := s.writeMu.LockContext(ctx); err != nil {
		return false, err
	}
	defer s.writeMu.Unlock()
	n, err := s.qw.DeleteLadoRuleOutcome(ctx, gen.DeleteLadoRuleOutcomeParams{
		RuleID:             string(ruleID),
		ExecutionSessionID: executionSessionID,
		PRURL:              prURL,
		HeadSha:            headSHA,
		ItemKind:           string(kind),
	})
	if err != nil {
		return false, errors.Errorf("delete LADO rule outcome: %w", err)
	}
	return n > 0, nil
}

// CountLadoRuleEnforceFailHeads counts the heads of the execution's PR, other
// than exceptHead, on which the rule failed as enforce after LADO asked the
// worker to fix it: what domain.LadoRuleBlockLimit compares against.
func (s *Store) CountLadoRuleEnforceFailHeads(ctx context.Context, ruleID domain.LadoRuleID, executionSessionID, prURL, exceptHead string) (int, error) {
	n, err := s.qr.CountLadoRuleEnforceFailHeads(ctx, gen.CountLadoRuleEnforceFailHeadsParams{
		RuleID:             string(ruleID),
		ExecutionSessionID: executionSessionID,
		PRURL:              prURL,
		ExceptHead:         exceptHead,
	})
	if err != nil {
		return 0, errors.Errorf("count LADO rule enforce fail heads: %w", err)
	}
	return int(n), nil
}

// LadoRuleObservationCounts returns the observe counts of each rule in one
// query: the distinct (execution, PR) pairs and the distinct heads. Every
// requested rule has an entry, zero without observations; no rule reads
// nothing.
func (s *Store) LadoRuleObservationCounts(ctx context.Context, ruleIDs []domain.LadoRuleID) (map[domain.LadoRuleID]domain.LadoRuleObservationCounts, error) {
	counts := make(map[domain.LadoRuleID]domain.LadoRuleObservationCounts, len(ruleIDs))
	if len(ruleIDs) == 0 {
		return counts, nil
	}
	ids := make([]string, 0, len(ruleIDs))
	for _, id := range ruleIDs {
		counts[id] = domain.LadoRuleObservationCounts{}
		ids = append(ids, string(id))
	}
	rows, err := s.qr.CountLadoRuleObservations(ctx, ids)
	if err != nil {
		return nil, errors.Errorf("count LADO rule observations: %w", err)
	}
	for _, row := range rows {
		counts[domain.LadoRuleID(row.RuleID)] = domain.LadoRuleObservationCounts{Runs: int(row.Runs), Heads: int(row.Heads)}
	}
	return counts, nil
}

// ListLadoRuleObservations returns up to limit observe outcomes of the rule,
// newest first, each with the number of its rule version. A limit below 1
// reads nothing.
func (s *Store) ListLadoRuleObservations(ctx context.Context, ruleID domain.LadoRuleID, limit int) ([]domain.LadoRuleOutcome, error) {
	if limit < 1 {
		return []domain.LadoRuleOutcome{}, nil
	}
	rows, err := s.qr.ListLadoRuleObservations(ctx, gen.ListLadoRuleObservationsParams{RuleID: string(ruleID), RowLimit: int64(limit)})
	if err != nil {
		return nil, errors.Errorf("list LADO rule observations: %w", err)
	}
	outcomes := make([]domain.LadoRuleOutcome, 0, len(rows))
	for _, row := range rows {
		outcomes = append(outcomes, domain.LadoRuleOutcome{
			RuleID:             domain.LadoRuleID(row.RuleID),
			RuleVersionID:      domain.LadoRuleVersionID(row.RuleVersionID),
			RuleVersion:        int(row.RuleVersion),
			Operation:          domain.LadoRuleOperation(row.Operation),
			TaskID:             domain.LadoTaskID(row.TaskID),
			ExecutionSessionID: row.ExecutionSessionID,
			PRURL:              row.PRURL,
			HeadSHA:            row.HeadSha,
			ItemKind:           domain.LadoVerifyKind(row.ItemKind),
			Outcome:            domain.LadoVerifyOutcome(row.Outcome),
			Code:               row.Code,
			Summary:            row.Summary,
			FixRequested:       row.FixRequested == 1,
			CreatedAt:          row.CreatedAt.UTC(),
			UpdatedAt:          row.UpdatedAt.UTC(),
		})
	}
	return outcomes, nil
}
