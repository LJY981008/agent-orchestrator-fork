// Package ladomergeverdict reads whether LADO executions can merge now
// (#267): the rule is domain.LadoMergeVerdictOf, and the pre-merge SQL left
// on approved heads is asked the way the merge gate asks it
// (ladoverify dbChangesPending).
package ladomergeverdict

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// Store reads the executions of sessions and the stored records of heads,
// each in one read.
type Store interface {
	LadoExecutionsForSessions(ctx context.Context, ids []domain.SessionID) ([]domain.LadoProjectExecution, error)
	LadoVerificationsForHeads(ctx context.Context, sessions []domain.SessionID, heads []string) ([]domain.LadoVerification, error)
}

// DBChanges is the database change service (ladodbchange) as the merge gate
// asks it.
type DBChanges interface {
	PendingPreMerge(ctx context.Context, project domain.ProjectID, details domain.LadoDBChangesDetails) ([]domain.LadoDBChangeFileRef, error)
}

// Service reads merge verdicts.
type Service struct {
	store Store
	db    DBChanges
}

// New returns a Service; a nil db treats no SQL as left, as the merge gate
// does without the service.
func New(store Store, db DBChanges) *Service {
	return &Service{store: store, db: db}
}

type headKey struct {
	session domain.SessionID
	head    string
}

// Verdicts returns the verdict of each given session whose execution has an
// open PR. Sessions without an execution or an open PR have none. An error
// means nothing could be read; a head whose SQL could not be checked makes
// only its execution unready (merge_state_unreadable).
func (s *Service) Verdicts(ctx context.Context, ids []domain.SessionID) (map[domain.SessionID]domain.LadoMergeVerdict, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	executions, err := s.store.LadoExecutionsForSessions(ctx, ids)
	if err != nil {
		return nil, err
	}
	var open []domain.LadoProjectExecution
	var sessions []domain.SessionID
	var heads []string
	for _, item := range executions {
		if !item.Execution.HasOpenPR() {
			continue
		}
		open = append(open, item)
		if s.db == nil {
			continue
		}
		for _, pr := range item.Execution.MergeApprovedHeads() {
			sessions = append(sessions, item.Execution.SessionID)
			heads = append(heads, pr.HeadSHA)
		}
	}
	if len(open) == 0 {
		return nil, nil
	}
	records := map[headKey]domain.LadoVerification{}
	if len(heads) > 0 {
		found, err := s.store.LadoVerificationsForHeads(ctx, sessions, heads)
		if err != nil {
			return nil, err
		}
		for _, record := range found {
			records[headKey{record.ExecutionSessionID, record.HeadSHA}] = record
		}
	}
	verdicts := make(map[domain.SessionID]domain.LadoMergeVerdict, len(open))
	for _, item := range open {
		exec := item.Execution
		pending, err := s.dbPending(ctx, item.ProjectID, exec, records)
		if err != nil {
			verdicts[exec.SessionID] = domain.LadoMergeVerdict{State: domain.LadoTaskIntegrating, Reason: domain.LadoMergeStateUnreadable}
			continue
		}
		verdicts[exec.SessionID] = domain.LadoMergeVerdictOf(exec, pending)
	}
	return verdicts, nil
}

// dbPending reports whether an approved head of exec still has pre-merge SQL
// to apply.
func (s *Service) dbPending(ctx context.Context, project domain.ProjectID, exec domain.LadoExecution, records map[headKey]domain.LadoVerification) (bool, error) {
	if s.db == nil {
		return false, nil
	}
	for _, pr := range exec.MergeApprovedHeads() {
		record, ok := records[headKey{exec.SessionID, pr.HeadSHA}]
		if !ok {
			continue
		}
		details, has, err := record.DBChanges()
		if err != nil {
			return false, errors.Errorf("read the db changes of %s: %w", pr.HeadSHA, err)
		}
		if !has || len(details.PreMerge()) == 0 {
			continue
		}
		files, err := s.db.PendingPreMerge(ctx, project, details)
		if err != nil {
			return false, err
		}
		if len(files) > 0 {
			return true, nil
		}
	}
	return false, nil
}
