package ladoselfwatch

import (
	"context"
	"slices"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// apiInput is a valid settings input of the self project.
func apiInput(repository string) domain.LadoSelfWatchInput {
	d := domain.DefaultLadoSelfWatchSettings(fileSelfProject)
	return domain.LadoSelfWatchInput{
		Enabled:                true,
		Sources:                d.Sources,
		Repository:             repository,
		ErrorMinCount:          d.ErrorMinCount,
		WarnMinCount:           d.WarnMinCount,
		DailyIssueCap:          d.DailyIssueCap,
		AutoPlan:               true,
		AutoPlanDailyCap:       d.AutoPlanDailyCap,
		AnalysisDailyCap:       d.AnalysisDailyCap,
		AnalysisTimeoutMinutes: d.AnalysisTimeoutMinutes,
		RedactTerms:            []string{"Acme Corp"},
	}
}

func apiRequireProjectNotFound(t *testing.T, err error) {
	t.Helper()
	var ae *apierr.Error
	if !errors.As(err, &ae) || ae.Kind != apierr.KindNotFound || ae.Code != "PROJECT_NOT_FOUND" {
		t.Fatalf("err = %v, want PROJECT_NOT_FOUND", err)
	}
}

func TestAPIViewOfAProjectWithoutSettingsShowsTheDefaults(t *testing.T) {
	h := fileNewHarness(t)
	h.store.modeOff[fileOtherProject] = true
	h.store.extraIssues = 2
	view, err := h.svc.View(context.Background(), fileOtherProject)
	if err != nil {
		t.Fatalf("View: %v", err)
	}
	want := domain.DefaultLadoSelfWatchSettings(fileOtherProject)
	if view.Settings.Enabled || view.Settings.DailyIssueCap != want.DailyIssueCap || !slices.Equal(view.Settings.Sources, want.Sources) {
		t.Fatalf("settings = %+v, want the defaults", view.Settings)
	}
	if view.LadoMode || view.TakenBy != fileSelfProject || view.Today.Issues != 2 {
		t.Fatalf("view = %+v", view)
	}
	if view.Incidents == nil || len(view.Incidents) != 0 {
		t.Fatalf("incidents = %#v, want an empty list", view.Incidents)
	}

	self, err := h.svc.View(context.Background(), fileSelfProject)
	if err != nil {
		t.Fatalf("View: %v", err)
	}
	if !self.LadoMode || self.TakenBy != "" || !self.Settings.Enabled {
		t.Fatalf("self view = %+v", self)
	}
}

func TestAPIViewOfAnUnknownProjectIsNotFound(t *testing.T) {
	h := fileNewHarness(t)
	_, err := h.svc.View(context.Background(), "nope")
	apiRequireProjectNotFound(t, err)
	_, err = h.svc.UpdateSettings(context.Background(), "nope", apiInput(""))
	apiRequireProjectNotFound(t, err)
	_, err = h.svc.SetIgnored(context.Background(), "nope", 1, true)
	apiRequireProjectNotFound(t, err)
	if h.store.callCount("put") != 0 {
		t.Fatal("settings of an unknown project were saved")
	}
}

func TestAPIUpdateSettingsSavesTheCanonicalRepositoryAndKicks(t *testing.T) {
	h := fileNewHarness(t)
	view, err := h.svc.UpdateSettings(context.Background(), fileSelfProject, apiInput("github:Example-Owner/Lado-Fork"))
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if view.Settings.Repository != fileSelfRepo {
		t.Fatalf("repository = %q, want %q", view.Settings.Repository, fileSelfRepo)
	}
	if !view.Settings.UpdatedAt.Equal(h.now) || !slices.Equal(view.Settings.RedactTerms, []string{"Acme Corp"}) {
		t.Fatalf("settings = %+v", view.Settings)
	}
	if h.kicker.kicks != 1 {
		t.Fatalf("kicks = %d, want 1", h.kicker.kicks)
	}

	// No repository in a project with one: the issue goes to the origin.
	in := apiInput("")
	in.Sources, in.RedactTerms = nil, nil
	view, err = h.svc.UpdateSettings(context.Background(), fileSelfProject, in)
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if view.Settings.Repository != "" || view.Settings.Sources == nil || view.Settings.RedactTerms == nil {
		t.Fatalf("settings = %+v", view.Settings)
	}
}

func TestAPIUpdateSettingsRefusesARepositoryOutsideTheProject(t *testing.T) {
	h := fileNewHarness(t)
	_, err := h.svc.UpdateSettings(context.Background(), fileSelfProject, apiInput("github:example-owner/other"))
	fileRequireInvalid(t, err, "repository")

	h.repos.repos = append(h.repos.repos, ladotask.ProjectRepo{Name: "docs", Repo: domain.TrackerRepo{Provider: domain.TrackerProviderGitHub, Native: "example-owner/docs"}})
	_, err = h.svc.UpdateSettings(context.Background(), fileSelfProject, apiInput(""))
	fileRequireInvalid(t, err, "repository")
	// Off, no repository is needed.
	in := apiInput("")
	in.Enabled = false
	if _, err := h.svc.UpdateSettings(context.Background(), fileSelfProject, in); err != nil {
		t.Fatalf("UpdateSettings off: %v", err)
	}
	if h.store.callCount("put") != 1 || h.kicker.kicks != 1 {
		t.Fatalf("puts = %d, kicks = %d, want 1 each", h.store.callCount("put"), h.kicker.kicks)
	}
}

func TestAPIUpdateSettingsSkipsTheRepositoryCheckWhenTheListIsUnavailable(t *testing.T) {
	h := fileNewHarness(t)
	h.repos.err = apierr.Conflict("PROJECT_ARCHIVED", "archived", nil)
	view, err := h.svc.UpdateSettings(context.Background(), fileSelfProject, apiInput("github:example-owner/other"))
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if view.Settings.Repository != "github:example-owner/other" {
		t.Fatalf("repository = %q", view.Settings.Repository)
	}

	h.repos.err = errors.New("disk on fire")
	_, err = h.svc.UpdateSettings(context.Background(), fileSelfProject, apiInput(fileSelfRepo))
	var invalid *domain.LadoSelfWatchInvalidError
	if err == nil || errors.As(err, &invalid) {
		t.Fatalf("err = %v, want an internal failure", err)
	}
}

func TestAPIUpdateSettingsValidatesTheInput(t *testing.T) {
	h := fileNewHarness(t)
	in := apiInput(fileSelfRepo)
	in.DailyIssueCap = 0
	_, err := h.svc.UpdateSettings(context.Background(), fileSelfProject, in)
	fileRequireInvalid(t, err, "dailyIssueCap")
	if h.store.callCount("put") != 0 || h.kicker.kicks != 0 {
		t.Fatal("an invalid input was saved")
	}
}

func TestAPIUpdateSettingsWhileAnotherProjectHasSelfWatchIsTaken(t *testing.T) {
	h := fileNewHarness(t)
	in := apiInput("")
	_, err := h.svc.UpdateSettings(context.Background(), fileOtherProject, in)
	if !errors.Is(err, domain.ErrLadoSelfWatchTaken) {
		t.Fatalf("err = %v, want ErrLadoSelfWatchTaken", err)
	}
	if h.kicker.kicks != 0 {
		t.Fatal("kicked after a refused save")
	}

	h.store.putErr = errors.New("database is locked")
	_, err = h.svc.UpdateSettings(context.Background(), fileSelfProject, apiInput(fileSelfRepo))
	if err == nil || errors.Is(err, domain.ErrLadoSelfWatchTaken) {
		t.Fatalf("err = %v, want a save failure", err)
	}
}

func TestAPISetIgnoredMarksTheProjectsIncident(t *testing.T) {
	h := fileNewHarness(t)
	h.store.put(analysisQueued(1, fileSelfProject))
	inc, err := h.svc.SetIgnored(context.Background(), fileSelfProject, 1, true)
	if err != nil {
		t.Fatalf("SetIgnored: %v", err)
	}
	if !inc.Ignored || !inc.IgnoredAt.Equal(h.now) {
		t.Fatalf("incident = %+v", inc)
	}
	if inc, err = h.svc.SetIgnored(context.Background(), fileSelfProject, 1, false); err != nil || inc.Ignored {
		t.Fatalf("SetIgnored false = %+v, %v", inc, err)
	}
	// Another project's incident is not found through this one.
	if _, err := h.svc.SetIgnored(context.Background(), fileOtherProject, 1, true); !errors.Is(err, domain.ErrLadoSelfIncidentNotFound) {
		t.Fatalf("err = %v, want ErrLadoSelfIncidentNotFound", err)
	}
}
