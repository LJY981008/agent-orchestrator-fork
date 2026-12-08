package daemon

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	usagesvc "github.com/aoagents/agent-orchestrator/backend/internal/service/usage"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// seedLadoUsageSession gives project p a Claude Code session whose transcript
// AO read into two usage events, one priced at 50 nanodollars.
func seedLadoUsageSession(t *testing.T, store *sqlite.Store, at time.Time) domain.SessionID {
	t.Helper()
	ctx := context.Background()
	if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: "p", Path: t.TempDir(), RegisteredAt: at}); err != nil {
		t.Fatal(err)
	}
	session, err := store.CreateSession(ctx, domain.SessionRecord{
		ProjectID: "p", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, Mode: domain.SessionModeChat,
		CreatedAt: at, UpdatedAt: at,
	})
	if err != nil {
		t.Fatal(err)
	}
	binding, err := store.UpsertUsageBinding(ctx, domain.UsageBindingRecord{
		SessionID: session.ID, Harness: session.Harness, NativeRootID: "root", InitialModelID: "claude-x",
		State: domain.UsageBindingActive, UpdatedAt: at,
	})
	if err != nil {
		t.Fatal(err)
	}
	source, err := store.InsertUsageSource(ctx, domain.UsageSourceRecord{
		BindingID: binding.ID, Kind: domain.UsageSourceClaudeMain, NativeSessionID: "root",
		ArtifactPath: "/tmp/claude/transcript.jsonl", State: domain.UsageSourcePending, UpdatedAt: at,
	})
	if err != nil {
		t.Fatal(err)
	}
	event := func(key string, input, cached, output int64, cost *int64) domain.ModelUsageEvent {
		uncached := input - cached
		e := domain.ModelUsageEvent{
			ProviderID: domain.UsageProviderAnthropic, ModelID: "claude-x", MeasurementKind: domain.UsageMeasurementNativeReported,
			Tokens:            domain.UsageTokenMetrics{InputTokens: &input, CachedInputTokens: &cached, UncachedInputTokens: &uncached, OutputTokens: &output},
			ProviderUsageJSON: `{"input_tokens":1,"cache_creation_input_tokens":0}`,
			SourceEventKey:    key,
		}
		if cost != nil {
			e.BillingProviderID, e.BillingProviderSource = "anthropic", domain.UsageBillingProviderObserved
			e.Costs = domain.UsageEventCosts{EstimatedCostNanos: cost, PricingVersion: "v1"}
		}
		return e
	}
	cost := int64(50)
	if err := store.ApplyUsageChunk(ctx, source.ID, 0, source.UpdatedAt, domain.SourceCursorState{
		ByteOffset: 10, State: domain.UsageSourceActive, ParserStateJSON: `{}`, UpdatedAt: at,
	}, []domain.ModelUsageEvent{event("one", 100, 40, 7, &cost), event("two", 30, 10, 5, nil)}); err != nil {
		t.Fatal(err)
	}
	return session.ID
}

// countingCompact counts the reads of upstream's compact usage list.
type countingCompact struct {
	ladoCompactUsageLister
	mu    sync.Mutex
	reads int
}

func (c *countingCompact) ListCompact(ctx context.Context, project domain.ProjectID) ([]domain.CompactSessionUsage, error) {
	c.mu.Lock()
	c.reads++
	c.mu.Unlock()
	return c.ladoCompactUsageLister.ListCompact(ctx, project)
}

// TestLadoSessionUsageReadsTokensAndAOsCost: after upstream #8097 a LADO task's
// session usage (#42) still reads the session's tokens and AO's estimate, an
// unknown session is not found, and the sessions of one read share one read
// of the project's compact list.
func TestLadoSessionUsageReadsTokensAndAOsCost(t *testing.T) {
	ctx := context.Background()
	store := sqlitetest.MustOpen(t)
	at := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	id := seedLadoUsageSession(t, store, at)
	compact := &countingCompact{ladoCompactUsageLister: usagesvc.NewSummaryReader(store)}
	reader := newLadoSessionUsageReader(store, compact)
	now := at
	reader.now = func() time.Time { return now }

	got, err := reader.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	totals := got.Totals
	if got.SessionID != id || *totals.InputTokens != 130 || *totals.CachedInputTokens != 50 || *totals.OutputTokens != 12 {
		t.Fatalf("usage = %+v, want 130 in, 50 cached, 12 out", got)
	}
	if totals.EstimatedCost == nil || totals.EstimatedCost.TotalNanos != 50 || totals.ProcessedTokens == nil || *totals.ProcessedTokens != 142 {
		t.Fatalf("cost = %+v, processed %v; want AO's estimate of 50 and 142 processed", totals.EstimatedCost, totals.ProcessedTokens)
	}

	var apiErr *apierr.Error
	if _, err := reader.Get(ctx, "p-404"); !errors.As(err, &apiErr) || apiErr.Kind != apierr.KindNotFound {
		t.Fatalf("an unknown session = %v, want not found", err)
	}

	if _, err := reader.Get(ctx, id); err != nil || compact.reads != 1 {
		t.Fatalf("a second read within the ttl = %v, %d list reads; want the cached list", err, compact.reads)
	}
	now = now.Add(ladoCompactUsageTTL)
	if _, err := reader.Get(ctx, id); err != nil || compact.reads != 2 {
		t.Fatalf("a read after the ttl = %v, %d list reads; want a fresh list", err, compact.reads)
	}
}

// TestLadoSessionUsageWithoutEvents: a session AO read no usage for used
// nothing and has no estimate.
func TestLadoSessionUsageWithoutEvents(t *testing.T) {
	ctx := context.Background()
	store := sqlitetest.MustOpen(t)
	at := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: "p", Path: t.TempDir(), RegisteredAt: at}); err != nil {
		t.Fatal(err)
	}
	session, err := store.CreateSession(ctx, domain.SessionRecord{
		ProjectID: "p", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, Mode: domain.SessionModeChat, CreatedAt: at, UpdatedAt: at,
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := newLadoSessionUsageReader(store, usagesvc.NewSummaryReader(store)).Get(ctx, session.ID)
	if err != nil || *got.Totals.InputTokens != 0 || got.Totals.EstimatedCost != nil || got.Incomplete {
		t.Fatalf("usage = %+v, %v; want nothing used", got, err)
	}
}
