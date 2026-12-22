package ladoskillproposal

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
)

// errStopped: the service stopped, so no run starts.
var errStopped = errors.New("the skill proposal service stopped")

// RequestRun starts a run of the project by hand and returns it running;
// the run goes on in the background. It works whether the scheduled runs are
// on or not, and it judges the signals even when they are the last judged
// run's. While a run is running it returns that run instead, of whichever
// project. It refuses with ErrLadoSkillProposalUnsupported for a project
// whose skills LADO cannot list, and with ErrLadoSkillProposalDailyLimit once
// the runs of the last 24 hours that called the agent reach maxRunsPerDay.
func (s *Service) RequestRun(ctx context.Context, project domain.ProjectID) (domain.LadoSkillProposalRun, error) {
	run, started, runCtx, err := s.begin(ctx, project, domain.LadoSkillProposalRunManual)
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

// Start ends as failed the runs a stopped daemon left running, marks
// interrupted the approvals it left filing an issue, and starts the loop. The
// loop looks every ten minutes: it follows up the approved proposals' plan
// requests, closes the pending proposals whose notes changed and runs each
// LADO mode project whose scheduled runs are on and whose last run is
// intervalHours old, one at a time. A second Start does nothing.
func (s *Service) Start(ctx context.Context) {
	s.start.Do(func() {
		if n, err := s.deps.Store.FailInterruptedLadoSkillProposalRuns(ctx, s.now()); err != nil {
			s.deps.Log.Warn("lado skill proposals: end the interrupted runs", "err", err)
		} else if n > 0 {
			s.deps.Log.Info("lado skill proposals: ended the interrupted runs", "runs", n)
		}
		if n, err := s.deps.Store.InterruptLadoSkillProposalFilings(ctx); err != nil {
			s.deps.Log.Warn("lado skill proposals: mark the interrupted approvals", "err", err)
		} else if n > 0 {
			s.deps.Log.Info("lado skill proposals: marked the interrupted approvals", "proposals", n)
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

// tick is one look of the loop. The plan follow-up and the stale check run
// whether a project's scheduled runs are on or not: they finish or close what
// the developer already decided or was shown.
func (s *Service) tick(ctx context.Context) {
	s.follow(ctx)
	projects, err := s.deps.Store.ListLadoModeProjectIDs(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.deps.Log.Warn("lado skill proposals: list the LADO projects", "err", err)
		}
		return
	}
	for _, project := range projects {
		if ctx.Err() != nil {
			return
		}
		if err := s.settleStale(ctx, project); err != nil && ctx.Err() == nil {
			s.deps.Log.Warn("lado skill proposals: close the changed proposals", "project", project, "err", err)
		}
		settings, err := s.settings(ctx, project)
		if err != nil {
			s.deps.Log.Warn("lado skill proposals: read the settings", "project", project, "err", err)
			continue
		}
		if !settings.Enabled {
			continue
		}
		due, err := s.due(ctx, project, settings)
		if err != nil {
			s.deps.Log.Warn("lado skill proposals: read the last run", "project", project, "err", err)
			continue
		}
		if !due {
			continue
		}
		run, started, _, err := s.begin(ctx, project, domain.LadoSkillProposalRunSchedule)
		switch {
		case errors.Is(err, domain.ErrLadoSkillProposalDailyLimit), errors.Is(err, domain.ErrLadoSkillProposalUnsupported):
			continue
		case err != nil:
			if ctx.Err() == nil {
				s.deps.Log.Warn("lado skill proposals: start a run", "project", project, "err", err)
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
func (s *Service) due(ctx context.Context, project domain.ProjectID, settings domain.LadoSkillProposalSettings) (bool, error) {
	runs, err := s.deps.Store.ListLadoSkillProposalRuns(ctx, project, 1)
	if err != nil {
		return false, errors.Errorf("list the skill proposal runs of %s: %w", project, err)
	}
	if len(runs) == 0 {
		return true, nil
	}
	interval := time.Duration(settings.IntervalHours) * time.Hour
	return !s.now().Before(runs[0].StartedAt.Add(interval)), nil
}

// begin takes the daemon's one run slot and stores a running run of the
// project. When a run holds the slot it returns that run, not started. A
// started run holds the slot and one count of wg until finish and wg.Done;
// it runs under the context it returns, Start's, so a request's end does
// not stop it.
func (s *Service) begin(ctx context.Context, project domain.ProjectID, trigger domain.LadoSkillProposalRunTrigger) (domain.LadoSkillProposalRun, bool, context.Context, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return domain.LadoSkillProposalRun{}, false, nil, errStopped
	}
	if s.active != nil {
		return *s.active, false, nil, nil
	}
	run, err := s.beginLocked(ctx, project, trigger)
	if err != nil {
		return domain.LadoSkillProposalRun{}, false, nil, err
	}
	s.active = &run
	s.wg.Add(1)
	runCtx := s.ctx
	if runCtx == nil {
		runCtx = context.WithoutCancel(ctx)
	}
	return run, true, runCtx, nil
}

// beginLocked checks that LADO can list the project's skills and the daily
// limit, and stores the running run; the caller holds mu.
func (s *Service) beginLocked(ctx context.Context, project domain.ProjectID, trigger domain.LadoSkillProposalRunTrigger) (domain.LadoSkillProposalRun, error) {
	if _, err := s.skillList(ctx, project); err != nil {
		return domain.LadoSkillProposalRun{}, err
	}
	settings, err := s.settings(ctx, project)
	if err != nil {
		return domain.LadoSkillProposalRun{}, err
	}
	n, err := s.deps.Store.CountLadoSkillProposalRunsSince(ctx, project, s.now().Add(-24*time.Hour))
	if err != nil {
		return domain.LadoSkillProposalRun{}, errors.Errorf("count the skill proposal runs of %s: %w", project, err)
	}
	if n >= settings.MaxRunsPerDay {
		return domain.LadoSkillProposalRun{}, errors.Errorf("%w: %d runs in 24 hours", domain.ErrLadoSkillProposalDailyLimit, n)
	}
	return s.startRun(ctx, project, trigger)
}

// finish does a run begin started and frees the slot.
func (s *Service) finish(ctx context.Context, run domain.LadoSkillProposalRun) domain.LadoSkillProposalRun {
	ended, err := s.executeRun(ctx, run)
	if err != nil {
		s.deps.Log.Warn("lado skill proposals: finish the run", "run", run.ID, "err", err)
	}
	s.mu.Lock()
	s.active = nil
	s.mu.Unlock()
	return ended
}
