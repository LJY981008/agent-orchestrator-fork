package daemon

// LADO fork: one session's usage for LADO's task usage (issue #42). Upstream
// deleted the per-session usage summary it read (upstream #8097); what is
// left is the dashboard's compact list, one row per session of a project with
// AO's cost estimate and whether AO knows it missed usage. The tokens come
// from LADO's own sum of the session's usage events, which the plan view
// reads too.

import (
	"context"
	"sync"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	usagesvc "github.com/aoagents/agent-orchestrator/backend/internal/service/usage"
)

// ladoCompactUsageTTL is how long one project's compact list is reused. A
// task's or a project's usage reads every session of it at once; they share
// one read of the list instead of each grouping the project's events again.
const ladoCompactUsageTTL = 10 * time.Second

// ladoSessionUsageStore is what the reader needs of the store.
type ladoSessionUsageStore interface {
	GetSession(ctx context.Context, id domain.SessionID) (domain.SessionRecord, bool, error)
	LadoSessionUsage(ctx context.Context, id domain.SessionID) (domain.LadoPlanSessionUsage, error)
}

// ladoCompactUsageLister is upstream's compact usage reader.
type ladoCompactUsageLister interface {
	ListCompact(ctx context.Context, projectID domain.ProjectID) ([]domain.CompactSessionUsage, error)
}

var _ ladoCompactUsageLister = (*usagesvc.SummaryReader)(nil)

// ladoCompactUsage is one project's compact list as read at.
type ladoCompactUsage struct {
	at       time.Time
	sessions map[domain.SessionID]domain.CompactSessionUsage
}

// ladoSessionUsageReader reads one session's usage totals.
type ladoSessionUsageReader struct {
	store   ladoSessionUsageStore
	compact ladoCompactUsageLister
	now     func() time.Time

	mu       sync.Mutex
	projects map[domain.ProjectID]ladoCompactUsage
}

func newLadoSessionUsageReader(store ladoSessionUsageStore, compact ladoCompactUsageLister) *ladoSessionUsageReader {
	return &ladoSessionUsageReader{store: store, compact: compact, now: time.Now, projects: map[domain.ProjectID]ladoCompactUsage{}}
}

// Get returns the session's tokens and AO's cost estimate. A session AO no
// longer has is a not-found API error, which LADO counts as usage missing.
func (r *ladoSessionUsageReader) Get(ctx context.Context, id domain.SessionID) (domain.SessionUsageSummary, error) {
	rec, ok, err := r.store.GetSession(ctx, id)
	if err != nil {
		return domain.SessionUsageSummary{}, err
	}
	if !ok {
		return domain.SessionUsageSummary{}, apierr.NotFound("SESSION_NOT_FOUND", "Unknown session")
	}
	tokens, err := r.store.LadoSessionUsage(ctx, id)
	if err != nil {
		return domain.SessionUsageSummary{}, err
	}
	compact, err := r.compactOf(ctx, rec.ProjectID)
	if err != nil {
		return domain.SessionUsageSummary{}, err
	}
	row := compact[id]
	input, cached, output := tokens.InputTokens, tokens.CacheReadTokens, tokens.OutputTokens
	return domain.SessionUsageSummary{
		SessionID:  id,
		Incomplete: row.Incomplete,
		Totals: domain.UsageMetricTotals{
			InputTokens:       &input,
			CachedInputTokens: &cached,
			OutputTokens:      &output,
			ProcessedTokens:   row.ProcessedTokens,
			EstimatedCost:     row.EstimatedCost,
		},
	}, nil
}

// compactOf returns the project's compact list by session, read again once
// it is older than ladoCompactUsageTTL.
func (r *ladoSessionUsageReader) compactOf(ctx context.Context, project domain.ProjectID) (map[domain.SessionID]domain.CompactSessionUsage, error) {
	now := r.now()
	r.mu.Lock()
	cached, ok := r.projects[project]
	r.mu.Unlock()
	if ok && now.Sub(cached.at) >= 0 && now.Sub(cached.at) < ladoCompactUsageTTL {
		return cached.sessions, nil
	}
	rows, err := r.compact.ListCompact(ctx, project)
	if err != nil {
		return nil, err
	}
	sessions := make(map[domain.SessionID]domain.CompactSessionUsage, len(rows))
	for _, row := range rows {
		sessions[row.SessionID] = row
	}
	r.mu.Lock()
	for key, old := range r.projects {
		if now.Sub(old.at) >= ladoCompactUsageTTL {
			delete(r.projects, key)
		}
	}
	r.projects[project] = ladoCompactUsage{at: now, sessions: sessions}
	r.mu.Unlock()
	return sessions, nil
}
