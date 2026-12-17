package ladoselfwatch

import (
	"context"
	"slices"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// The API methods of self-watch (controllers.LadoSelfWatchService). They
// return the domain's errors, which the controller maps (an invalid input
// 400, another project's self-watch 409, an unknown incident 404), apierr
// 404 PROJECT_NOT_FOUND for an unknown project, and wrapped errors for the
// rest, which the controller writes as 500 LADO_SELF_WATCH_FAILED.

// View is a project's self-watch settings (the defaults before it saved
// any), its LADO mode, the other project that has self-watch on, what
// self-watch did in the last 24 hours and the project's incidents.
func (s *Service) View(ctx context.Context, project domain.ProjectID) (domain.LadoSelfWatchView, error) {
	if err := s.svcProject(ctx, project); err != nil {
		return domain.LadoSelfWatchView{}, err
	}
	return s.apiView(ctx, project)
}

func (s *Service) apiView(ctx context.Context, project domain.ProjectID) (domain.LadoSelfWatchView, error) {
	settings, err := s.apiSettings(ctx, project)
	if err != nil {
		return domain.LadoSelfWatchView{}, err
	}
	mode, err := s.deps.Store.LadoProjectSettings(ctx, project)
	if err != nil {
		return domain.LadoSelfWatchView{}, errors.Errorf("lado self-watch: read the LADO mode: %w", err)
	}
	view := domain.LadoSelfWatchView{Settings: settings, LadoMode: mode.LadoMode}
	enabled, ok, err := s.deps.Store.EnabledLadoSelfWatch(ctx)
	if err != nil {
		return domain.LadoSelfWatchView{}, errors.Errorf("lado self-watch: read the enabled project: %w", err)
	}
	if ok && enabled.ProjectID != project {
		view.TakenBy = enabled.ProjectID
	}
	since := s.svcNow().Add(-svcDay)
	if view.Today.Issues, err = s.deps.Store.CountLadoSelfIssuesSince(ctx, project, since); err != nil {
		return domain.LadoSelfWatchView{}, errors.Errorf("lado self-watch: count the day's issues: %w", err)
	}
	if view.Today.Plans, err = s.deps.Store.CountLadoSelfAutoPlansSince(ctx, project, since); err != nil {
		return domain.LadoSelfWatchView{}, errors.Errorf("lado self-watch: count the day's plans: %w", err)
	}
	if view.Today.Analyses, err = s.deps.Store.CountLadoSelfAnalysesSince(ctx, project, since); err != nil {
		return domain.LadoSelfWatchView{}, errors.Errorf("lado self-watch: count the day's analyses: %w", err)
	}
	incidents, err := s.deps.Store.ListLadoSelfIncidents(ctx, project, svcViewIncidents)
	if err != nil {
		return domain.LadoSelfWatchView{}, errors.Errorf("lado self-watch: list the incidents: %w", err)
	}
	if incidents == nil {
		incidents = []domain.LadoSelfIncident{}
	}
	view.Incidents = incidents
	return view, nil
}

// apiSettings reads a project's settings, or the defaults of one that never
// saved any.
func (s *Service) apiSettings(ctx context.Context, project domain.ProjectID) (domain.LadoSelfWatchSettings, error) {
	settings, ok, err := s.deps.Store.LadoSelfWatchSettings(ctx, project)
	if err != nil {
		return domain.LadoSelfWatchSettings{}, errors.Errorf("lado self-watch: read the settings: %w", err)
	}
	if !ok {
		return domain.DefaultLadoSelfWatchSettings(project), nil
	}
	settings.ProjectID = project
	return settings, nil
}

// UpdateSettings validates and saves a project's settings, kicks the
// collector so it reads them now, and returns the new view. Turning
// self-watch on while another project has it fails with
// domain.ErrLadoSelfWatchTaken.
func (s *Service) UpdateSettings(ctx context.Context, project domain.ProjectID, in domain.LadoSelfWatchInput) (domain.LadoSelfWatchView, error) {
	if err := s.svcProject(ctx, project); err != nil {
		return domain.LadoSelfWatchView{}, err
	}
	if err := domain.ValidateLadoSelfWatchInput(in); err != nil {
		return domain.LadoSelfWatchView{}, err
	}
	repository, err := s.apiRepository(ctx, project, in)
	if err != nil {
		return domain.LadoSelfWatchView{}, err
	}
	current, err := s.apiSettings(ctx, project)
	if err != nil {
		return domain.LadoSelfWatchView{}, err
	}
	next := current
	next.ProjectID = project
	next.Enabled = in.Enabled
	next.Sources = slices.Clone(in.Sources)
	if next.Sources == nil {
		next.Sources = []domain.LadoSelfWatchSource{}
	}
	next.Repository = repository
	next.ErrorMinCount = in.ErrorMinCount
	next.WarnMinCount = in.WarnMinCount
	next.DailyIssueCap = in.DailyIssueCap
	next.AutoPlan = in.AutoPlan
	next.AutoPlanDailyCap = in.AutoPlanDailyCap
	next.AnalysisDailyCap = in.AnalysisDailyCap
	next.AnalysisTimeoutMinutes = in.AnalysisTimeoutMinutes
	next.RedactTerms = slices.Clone(in.RedactTerms)
	if next.RedactTerms == nil {
		next.RedactTerms = []string{}
	}
	next.UpdatedAt = s.svcNow()
	if err := s.deps.Store.PutLadoSelfWatchSettings(ctx, next); err != nil {
		if errors.Is(err, domain.ErrLadoSelfWatchTaken) {
			return domain.LadoSelfWatchView{}, err
		}
		return domain.LadoSelfWatchView{}, errors.Errorf("lado self-watch: save the settings: %w", err)
	}
	if s.deps.Collector != nil {
		s.deps.Collector.Kick()
	}
	return s.apiView(ctx, project)
}

// apiRepository checks the settings' issue repository against the project's
// repositories (the list the settings screen offers) and returns it in its
// canonical form. A repository the project does not have is refused, and so
// is none in a project with two or more repositories while self-watch is
// on: the issue could not be created. Both checks are skipped when the list
// cannot be read for a reason other than an internal error (an archived
// project, an origin LADO does not support): creating the issue checks the
// repository again.
func (s *Service) apiRepository(ctx context.Context, project domain.ProjectID, in domain.LadoSelfWatchInput) (string, error) {
	if s.deps.Repos == nil {
		return in.Repository, nil
	}
	repos, err := s.deps.Repos.Repositories(ctx, project)
	if err != nil {
		var ae *apierr.Error
		if errors.As(err, &ae) && ae.Kind != apierr.KindInternal {
			return in.Repository, nil
		}
		return "", errors.Errorf("lado self-watch: list the project's repositories: %w", err)
	}
	if in.Repository == "" {
		if in.Enabled && len(repos) >= 2 {
			return "", &domain.LadoSelfWatchInvalidError{Field: "repository", Message: "이슈를 올릴 저장소를 고르세요"}
		}
		return "", nil
	}
	if want, err := domain.ParseLadoRepoRef(in.Repository); err == nil {
		for _, repo := range repos {
			if domain.LadoSameRepo(repo.Repo, want) {
				return domain.LadoRepoRef(repo.Repo), nil
			}
		}
	}
	return "", &domain.LadoSelfWatchInvalidError{Field: "repository", Message: "이 프로젝트의 저장소가 아닙니다"}
}

// SetIgnored ignores an incident of the project or takes it back. An
// ignored incident is only counted: it is not analyzed and makes no issue.
func (s *Service) SetIgnored(ctx context.Context, project domain.ProjectID, id domain.LadoSelfIncidentID, ignored bool) (domain.LadoSelfIncident, error) {
	if err := s.svcProject(ctx, project); err != nil {
		return domain.LadoSelfIncident{}, err
	}
	inc, err := s.deps.Store.SetLadoSelfIncidentIgnored(ctx, project, id, ignored, s.svcNow())
	if err != nil {
		if errors.Is(err, domain.ErrLadoSelfIncidentNotFound) {
			return domain.LadoSelfIncident{}, err
		}
		return domain.LadoSelfIncident{}, errors.Errorf("lado self-watch: save the ignore mark: %w", err)
	}
	return inc, nil
}

// svcProject checks that AO has the project (archived ones too), or fails with
// PROJECT_NOT_FOUND: the settings rows have no foreign key to projects, so a
// mistyped or deleted id would otherwise read the defaults and save settings
// that belong to no project.
func (s *Service) svcProject(ctx context.Context, project domain.ProjectID) error {
	records, err := s.deps.Store.ListProjects(ctx)
	if err != nil {
		return errors.Errorf("lado self-watch: list the projects: %w", err)
	}
	for _, p := range records {
		if domain.ProjectID(p.ID) == project {
			return nil
		}
	}
	return apierr.NotFound("PROJECT_NOT_FOUND", "Unknown project")
}
