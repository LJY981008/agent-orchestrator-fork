package ladoupstream

import (
	"context"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// Start runs the periodic check until ctx ends: every 30 minutes, and soon
// after Kick, it checks each project whose check is due (Due) while the
// project is in LADO mode, not archived and has one repository.
func (s *Service) Start(ctx context.Context) {
	s.start.Do(func() {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.loop(ctx)
		}()
	})
}

// Kick makes the loop look at the settings now, as after they were saved.
func (s *Service) Kick() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Wait returns when the loop ended, after the context of Start ended.
func (s *Service) Wait() {
	s.wg.Wait()
}

func (s *Service) loop(ctx context.Context) {
	timer := time.NewTimer(s.firstRun)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-s.kick:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		}
		s.pass(ctx)
		timer.Reset(s.every)
	}
}

// pass checks every project whose check is due.
func (s *Service) pass(ctx context.Context) {
	all, err := s.deps.Store.ListCheckedLadoUpstreamSyncs(ctx)
	if err != nil {
		s.deps.Log.Warn("LADO could not list the upstream syncs", "err", err)
		return
	}
	for _, settings := range all {
		if ctx.Err() != nil {
			return
		}
		if !Due(settings, s.now(), s.retryAfter) {
			continue
		}
		project, ok := s.eligible(ctx, settings.ProjectID)
		if !ok {
			continue
		}
		s.checkDue(ctx, project, settings.ProjectID)
	}
}

// checkDue checks a project under checkMu, reading its setting again there,
// so a check the developer ran meanwhile is not repeated.
func (s *Service) checkDue(ctx context.Context, project domain.ProjectRecord, projectID domain.ProjectID) {
	s.checkMu.Lock()
	defer s.checkMu.Unlock()
	settings, err := s.deps.Store.LadoUpstreamSync(ctx, projectID)
	if err != nil {
		s.deps.Log.Warn("LADO could not read the upstream sync settings", "project", projectID, "err", err)
		return
	}
	if !settings.Enabled() || !settings.CheckEnabled || !Due(settings, s.now(), s.retryAfter) {
		return
	}
	if _, err := s.check(ctx, project, settings); err != nil {
		s.deps.Log.Warn("LADO upstream check not recorded", "project", projectID, "err", err)
	}
}

// eligible returns the project when the periodic check may run on it: there,
// not archived, with one repository and in LADO mode.
func (s *Service) eligible(ctx context.Context, projectID domain.ProjectID) (domain.ProjectRecord, bool) {
	project, ok, err := s.deps.Store.GetProject(ctx, string(projectID))
	if err != nil || !ok || !project.ArchivedAt.IsZero() || project.Kind == domain.ProjectKindWorkspace {
		return domain.ProjectRecord{}, false
	}
	lado, err := s.deps.Store.LadoProjectSettings(ctx, projectID)
	if err != nil || !lado.LadoMode {
		return domain.ProjectRecord{}, false
	}
	return project, true
}

// Due reports whether a setting's periodic check is due at now: never
// checked, its interval passed since the last check, or retryAfter passed
// since a check that failed.
func Due(settings domain.LadoUpstreamSync, now time.Time, retryAfter time.Duration) bool {
	if !settings.Enabled() || !settings.CheckEnabled {
		return false
	}
	last := settings.LastCheck
	if last == nil || last.At.IsZero() {
		return true
	}
	wait := time.Duration(settings.IntervalDays) * 24 * time.Hour
	if last.Outcome == domain.LadoUpstreamCheckError && retryAfter < wait {
		wait = retryAfter
	}
	return !now.Before(last.At.Add(wait))
}
