package ladoproposal

import (
	"context"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

const (
	// loopFirstTick is how long after Start the loop first looks.
	loopFirstTick = time.Minute
	// loopEvery is how often the loop looks after that.
	loopEvery = 10 * time.Minute
	// runsListMax is how many runs Runs returns.
	runsListMax = 50
)

var (
	// errStopped: the service stopped, so no run starts.
	errStopped = errors.New("the rule proposal service stopped")
	// errRunBusy: a run holds the daemon's one run slot without being known.
	errRunBusy = errors.New("another rule proposal run is starting")
)

// Settings returns the settings, the defaults when none are stored.
func (s *Service) Settings(ctx context.Context) (domain.LadoRuleProposalSettings, error) {
	settings, err := s.deps.Store.LadoRuleProposalSettings(ctx)
	if err != nil {
		return domain.LadoRuleProposalSettings{}, errors.Errorf("read the rule proposal settings: %w", err)
	}
	return settings, nil
}

// SetSettings validates and stores the settings. EnabledAt is not the
// caller's: it is kept, and set to now the first time the runs are turned
// on. Turning them on wakes the loop.
func (s *Service) SetSettings(ctx context.Context, settings domain.LadoRuleProposalSettings) (domain.LadoRuleProposalSettings, error) {
	if err := settings.Validate(); err != nil {
		return domain.LadoRuleProposalSettings{}, err
	}
	current, err := s.Settings(ctx)
	if err != nil {
		return domain.LadoRuleProposalSettings{}, err
	}
	now := s.now()
	settings.EnabledAt = current.EnabledAt
	if settings.Enabled && settings.EnabledAt == nil {
		settings.EnabledAt = &now
	}
	saved, err := s.deps.Store.SetLadoRuleProposalSettings(ctx, settings, now)
	if err != nil {
		return domain.LadoRuleProposalSettings{}, errors.Errorf("store the rule proposal settings: %w", err)
	}
	if saved.Enabled && !current.Enabled {
		s.Kick()
	}
	return saved, nil
}

// Runs returns a project's latest runs, newest first; an empty project
// returns every project's.
func (s *Service) Runs(ctx context.Context, projectID domain.ProjectID) ([]domain.LadoRuleProposalRun, error) {
	runs, err := s.deps.Store.ListLadoRuleProposalRuns(ctx, projectID, runsListMax)
	if err != nil {
		return nil, errors.Errorf("list the rule proposal runs: %w", err)
	}
	return runs, nil
}

// RequestRun starts a run of the project by hand and returns it running;
// the run goes on in the background. It works whether the scheduled runs
// are on or not, and it judges the signals even when they are the last
// judged run's. While a run is running it returns that run instead, of
// whichever project. It refuses with ErrLadoRuleProposalLimit once the runs
// of the last 24 hours that called the agent reach maxRunsPerDay.
func (s *Service) RequestRun(ctx context.Context, projectID domain.ProjectID) (domain.LadoRuleProposalRun, error) {
	run, started, runCtx, err := s.begin(ctx, projectID, domain.LadoRuleRunManual)
	if err != nil || !started {
		return run, err
	}
	go func() {
		defer s.wg.Done()
		s.finish(runCtx, run)
	}()
	return run, nil
}

// Kick wakes the loop for a look now. It never blocks.
func (s *Service) Kick() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Start ends as interrupted the runs a stopped daemon left running, marks
// as interrupted the issue proposals it left filing, which the developer
// retries or rejects, and starts the loop, which looks every ten minutes: it
// follows the approved issue proposals (follow), closes the retire
// proposals whose target changed and, while the runs are on, makes the
// retire proposals that are due and runs each LADO mode project whose last
// run is intervalHours old, one at a time. A second Start does nothing.
func (s *Service) Start(ctx context.Context) {
	s.start.Do(func() {
		if n, err := s.deps.Store.FailInterruptedLadoRuleProposalRuns(ctx, s.now()); err != nil {
			s.deps.Log.Warn("lado rule proposals: end the interrupted runs", "err", err)
		} else if n > 0 {
			s.deps.Log.Info("lado rule proposals: ended the interrupted runs", "runs", n)
		}
		if n, err := s.deps.Store.InterruptLadoRuleProposalFilings(ctx); err != nil {
			s.deps.Log.Warn("lado rule proposals: interrupt the unfinished filings", "err", err)
		} else if n > 0 {
			s.deps.Log.Info("lado rule proposals: interrupted the unfinished filings", "proposals", n)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed {
			return
		}
		s.ctx = ctx
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.loop(ctx)
		}()
	})
}

// Wait returns when the loop and every run ended, after the context of Start
// ended. No run starts afterwards.
func (s *Service) Wait() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *Service) loop(ctx context.Context) {
	timer := time.NewTimer(s.firstTick)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-s.kick:
		}
		s.tick(ctx)
		timer.Reset(s.every)
	}
}

// tick is one look of the loop.
func (s *Service) tick(ctx context.Context) {
	s.follow(ctx)
	if _, err := s.settleRetires(ctx); err != nil && ctx.Err() == nil {
		s.deps.Log.Warn("lado rule proposals: close the changed retire proposals", "err", err)
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.deps.Log.Warn("lado rule proposals: read the settings", "err", err)
		}
		return
	}
	if !settings.Enabled {
		return
	}
	if _, err := s.proposeRetires(ctx, settings); err != nil && ctx.Err() == nil {
		s.deps.Log.Warn("lado rule proposals: make the retire proposals", "err", err)
	}
	if s.deps.Projects == nil {
		return
	}
	projects, err := s.deps.Projects(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.deps.Log.Warn("lado rule proposals: list the LADO projects", "err", err)
		}
		return
	}
	for _, projectID := range projects {
		if ctx.Err() != nil {
			return
		}
		due, err := s.due(ctx, projectID, settings)
		if err != nil {
			s.deps.Log.Warn("lado rule proposals: read the last run", "project", projectID, "err", err)
			continue
		}
		if !due {
			continue
		}
		run, started, _, err := s.begin(ctx, projectID, domain.LadoRuleRunSchedule)
		switch {
		case errors.Is(err, domain.ErrLadoRuleProposalLimit):
			return
		case err != nil:
			if ctx.Err() == nil {
				s.deps.Log.Warn("lado rule proposals: start a run", "project", projectID, "err", err)
			}
			return
		case !started:
			// A run by hand is running; the next look goes on.
			return
		}
		s.finish(ctx, run)
		s.wg.Done()
	}
}

// due reports whether a project's last run, of any trigger and state,
// started intervalHours ago or more, or the project has none.
func (s *Service) due(ctx context.Context, projectID domain.ProjectID, settings domain.LadoRuleProposalSettings) (bool, error) {
	runs, err := s.deps.Store.ListLadoRuleProposalRuns(ctx, projectID, 1)
	if err != nil {
		return false, errors.Errorf("list the runs of %s: %w", projectID, err)
	}
	if len(runs) == 0 {
		return true, nil
	}
	interval := time.Duration(settings.IntervalHours) * time.Hour
	return !s.now().Before(runs[0].StartedAt.Add(interval)), nil
}

// begin takes the daemon's one run slot and stores a running run of the
// project. When a run holds the slot it returns that run, not started. It
// refuses with ErrLadoRuleProposalLimit once the runs of the last 24 hours
// that called the agent reach maxRunsPerDay. A started run holds the slot
// and one count of wg until finish and wg.Done; it runs under the context it
// returns, Start's, so a request's end does not stop it.
func (s *Service) begin(ctx context.Context, projectID domain.ProjectID, trigger domain.LadoRuleProposalRunTrigger) (domain.LadoRuleProposalRun, bool, context.Context, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return domain.LadoRuleProposalRun{}, false, nil, errStopped
	}
	if s.active != nil {
		return *s.active, false, nil, nil
	}
	if !s.runMu.TryLock() {
		// RunOnce holds the slot without telling begin its run.
		run, ok, err := s.deps.Store.RunningLadoRuleProposalRun(ctx)
		switch {
		case err != nil:
			return domain.LadoRuleProposalRun{}, false, nil, errors.Errorf("read the running rule proposal run: %w", err)
		case !ok:
			return domain.LadoRuleProposalRun{}, false, nil, errRunBusy
		}
		return run, false, nil, nil
	}
	run, err := s.beginLocked(ctx, projectID, trigger)
	if err != nil {
		s.runMu.Unlock()
		return domain.LadoRuleProposalRun{}, false, nil, err
	}
	s.active = &run
	s.wg.Add(1)
	runCtx := s.ctx
	if runCtx == nil {
		runCtx = context.WithoutCancel(ctx)
	}
	return run, true, runCtx, nil
}

// beginLocked checks the daily limit and stores the running run; the caller
// holds the slot.
func (s *Service) beginLocked(ctx context.Context, projectID domain.ProjectID, trigger domain.LadoRuleProposalRunTrigger) (domain.LadoRuleProposalRun, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return domain.LadoRuleProposalRun{}, err
	}
	n, err := s.deps.Store.CountLadoRuleProposalRunsSince(ctx, s.now().Add(-24*time.Hour))
	if err != nil {
		return domain.LadoRuleProposalRun{}, errors.Errorf("count the rule proposal runs: %w", err)
	}
	if n >= settings.MaxRunsPerDay {
		return domain.LadoRuleProposalRun{}, errors.Errorf("%w: %d runs in 24 hours", domain.ErrLadoRuleProposalLimit, n)
	}
	return s.startRun(ctx, projectID, trigger)
}

// finish does a run begin started and frees the slot.
func (s *Service) finish(ctx context.Context, run domain.LadoRuleProposalRun) domain.LadoRuleProposalRun {
	ended, err := s.executeRun(ctx, run)
	if err != nil {
		s.deps.Log.Warn("lado rule proposals: finish the run", "run", run.ID, "err", err)
	}
	s.mu.Lock()
	s.active = nil
	s.runMu.Unlock()
	s.mu.Unlock()
	return ended
}
