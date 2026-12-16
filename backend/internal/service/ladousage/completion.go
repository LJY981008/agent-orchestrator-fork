package ladousage

// LADO fork: what the completion judges cost (#122). A judge is a read-only
// AO session the judge loop starts for a check; AO's usage collection prices
// it as any session. A task's usage lists its judges under the role judge,
// after its executions, and CompletionStats adds up the checks of a period
// with their judges' cost for the observation stats. The judge is a usage
// role only: the timings and lado_session_metrics never see it.

import (
	"context"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// CompletionStore reads the completion checks (*store.Store). A Store
// without it lists no judge and has no stats.
type CompletionStore interface {
	LadoCompletionChecksByTask(ctx context.Context, taskID domain.LadoTaskID) ([]domain.LadoCompletionCheck, error)
	LadoCompletionChecksSince(ctx context.Context, since, until time.Time) ([]domain.LadoCompletionCheck, error)
}

// judgeSessions are the judge sessions of a task's checks, each attempt's in
// the order the checks started, with the part of a part's check and the
// queue entry of the execution it judged. A list that cannot be read is
// logged and adds none: the judges are a part of the usage, not its base.
func (s *Service) judgeSessions(ctx context.Context, facts domain.LadoTaskTimingFacts) []taskSession {
	cs, ok := s.deps.Store.(CompletionStore)
	if !ok {
		return nil
	}
	checks, err := cs.LadoCompletionChecksByTask(ctx, facts.TaskID)
	if err != nil {
		s.deps.Log.Warn("LADO could not list a task's completion checks for its usage", "task", facts.TaskID, "err", err)
		return nil
	}
	queue := make(map[domain.SessionID]domain.LadoQueueEntryID, len(facts.Executions))
	for _, e := range facts.Executions {
		queue[e.SessionID] = e.QueueEntryID
	}
	var out []taskSession
	for _, c := range checks {
		for i, id := range c.JudgeSessions {
			out = append(out, taskSession{id: id, role: domain.LadoSessionJudge, part: c.PartID, queue: queue[c.ExecutionSessionID], attempt: i + 1})
		}
	}
	return out
}

// CompletionStats are the observation stats of the completion checks started
// since then: how many were judged and how, how the developer rated them,
// how long the judges took, and what their sessions cost by AO's estimate.
// A check whose judges AO priced none of has no known cost.
func (s *Service) CompletionStats(ctx context.Context, since time.Time) (domain.LadoCompletionStats, error) {
	cs, ok := s.deps.Store.(CompletionStore)
	if !ok {
		return domain.LadoCompletionStatsOf(since, time.Time{}, nil, nil), nil
	}
	checks, err := cs.LadoCompletionChecksSince(ctx, since, time.Time{})
	if err != nil {
		s.deps.Log.Warn("LADO could not list the completion checks for their stats", "since", since, "err", err)
		return domain.LadoCompletionStats{}, apierr.Internal("LADO_USAGE_LOAD_FAILED", "Failed to load the completion stats")
	}
	costs := make(map[domain.LadoCompletionCheckID]int64, len(checks))
	for _, c := range checks {
		cost, priced, err := s.judgesCost(ctx, c)
		if err != nil {
			s.deps.Log.Warn("LADO could not read a completion judge's usage", "check", c.ID, "err", err)
			return domain.LadoCompletionStats{}, apierr.Internal("LADO_USAGE_LOAD_FAILED", "Failed to load the completion stats")
		}
		if priced {
			costs[c.ID] = cost
		}
	}
	return domain.LadoCompletionStatsOf(since, time.Time{}, checks, costs), nil
}

// judgesCost adds up the estimated cost of a check's judge sessions; priced
// says AO priced at least one. A session AO no longer has adds nothing.
func (s *Service) judgesCost(ctx context.Context, c domain.LadoCompletionCheck) (int64, bool, error) {
	var total int64
	priced := false
	for _, id := range c.JudgeSessions {
		summary, err := s.deps.Usage.Get(ctx, id)
		var apiErr *apierr.Error
		if errors.As(err, &apiErr) && apiErr.Kind == apierr.KindNotFound {
			continue
		}
		if err != nil {
			return 0, false, err
		}
		if summary.Totals.EstimatedCost != nil {
			total += summary.Totals.EstimatedCost.TotalNanos
			priced = true
		}
	}
	return total, priced, nil
}
