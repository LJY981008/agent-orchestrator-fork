package ladowatch

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/store"
)

// The real store reads the completion checks the watch asks about.
var _ CompletionStore = (*store.Store)(nil)

// completionWatchStore is the fake store with one completion check of the
// worker's done.
type completionWatchStore struct {
	*fakeStore
	settings domain.LadoCompletionSettings
	check    domain.LadoCompletionCheck
}

func (c *completionWatchStore) LadoCompletionSettings(context.Context) (domain.LadoCompletionSettings, error) {
	return c.settings, nil
}

func (c *completionWatchStore) LadoCompletionChecksBySession(_ context.Context, id domain.SessionID) ([]domain.LadoCompletionCheck, error) {
	if id != c.check.ExecutionSessionID {
		return nil, nil
	}
	return []domain.LadoCompletionCheck{c.check}, nil
}

func (c *completionWatchStore) LatestLadoDoneReport(_ context.Context, id domain.SessionID) (domain.LadoCompletionDone, bool, error) {
	if id != worker1 {
		return domain.LadoCompletionDone{}, false, nil
	}
	return domain.LadoCompletionDone{ReportID: "report-1", At: t0}, true, nil
}

// A done that an enforce check sent back as incomplete no longer answers:
// the worker that went quiet after it is nudged. An observe check, an
// escalated one, a run started before enforce and a part while parts are
// not judged keep the done answering.
func TestCompletionIncompleteDoneIsNudgedWhenEnforced(t *testing.T) {
	stall := domain.LadoWatchDefaults().Stall()
	enforce := domain.LadoCompletionSettings{Mode: domain.LadoCompletionEnforce, Parts: true, MaxChecks: 5, ModeSince: t0.Add(-time.Hour)}
	for name, tc := range map[string]struct {
		change func(*completionWatchStore)
		nudged bool
	}{
		"enforce incomplete":      {func(*completionWatchStore) {}, true},
		"observe incomplete":      {func(c *completionWatchStore) { c.check.Mode = domain.LadoCompletionObserve }, false},
		"enforce escalated":       {func(c *completionWatchStore) { c.check.State = domain.LadoCompletionEscalated }, false},
		"enforce complete":        {func(c *completionWatchStore) { c.check.State = domain.LadoCompletionComplete }, false},
		"an older done's check":   {func(c *completionWatchStore) { c.check.ReportID = "report-0" }, false},
		"the mode lowered":        {func(c *completionWatchStore) { c.settings.Mode = domain.LadoCompletionObserve }, false},
		"enforce after the start": {func(c *completionWatchStore) { c.settings.ModeSince = t0.Add(time.Hour) }, false},
		"parts not judged":        {func(c *completionWatchStore) { c.settings.Parts = false }, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.store.execs[0].StartedAt = t0
			f.store.reports[worker1] = domain.ReportDone
			cs := &completionWatchStore{fakeStore: f.store, settings: enforce, check: domain.LadoCompletionCheck{
				ID: "lado-completion-1", ExecutionSessionID: worker1, ReportID: "report-1", Mode: domain.LadoCompletionEnforce,
				State: domain.LadoCompletionIncomplete, CreatedAt: t0,
			}}
			tc.change(cs)
			f.svc = New(Deps{
				Store: cs, Sessions: f.sessions, Conversations: f.convs, Moves: f.moves, Messenger: f.msgs, CompactCounter: f.counter,
				Accounts: fakeAccounts{ids: map[domain.SessionID]string{}},
				Clock:    func() time.Time { return f.now },
				Local:    seoul(t),
				Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
			})
			f.tick(t0.Add(stall + time.Hour))
			if nudged := len(f.msgs.texts()) == 1; nudged != tc.nudged {
				t.Fatalf("sent %v, want nudged %v", f.msgs.texts(), tc.nudged)
			}
		})
	}
}
