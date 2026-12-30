package ladofeatures

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

var errBroken = errors.New("broken")

type fakeStore struct {
	projects      map[string]bool
	settings      domain.LadoProjectSettings
	ladoProjects  []domain.ProjectID
	ruleSettings  domain.LadoRuleProposalSettings
	rules         []domain.LadoRuleProposal
	materials     domain.LadoRuleMaterials
	skillSettings domain.LadoSkillProposalSettings
	skills        []domain.LadoSkillProposal
	notes         []domain.LadoSkillNote
	selfWatch     map[domain.ProjectID]bool
	failures      []domain.LadoAutomationFailureNoticeFact
	logWatch      bool
	dbRepos       []domain.LadoDBChangeSettings
	dbRuns        []domain.LadoDBChangeRun
	upstream      domain.LadoUpstreamSync
	completion    domain.LadoCompletionSettings
	checks        []domain.LadoCompletionCheck
	tasks         []domain.LadoTask
	automations   int64
	brokenDB      bool
}

func (f *fakeStore) GetProject(_ context.Context, id string) (domain.ProjectRecord, bool, error) {
	return domain.ProjectRecord{ID: id}, f.projects[id], nil
}

func (f *fakeStore) LadoProjectSettings(context.Context, domain.ProjectID) (domain.LadoProjectSettings, error) {
	return f.settings, nil
}

func (f *fakeStore) ListLadoModeProjectIDs(context.Context) ([]domain.ProjectID, error) {
	return f.ladoProjects, nil
}

func (f *fakeStore) LadoRuleProposalSettings(context.Context) (domain.LadoRuleProposalSettings, error) {
	return f.ruleSettings, nil
}

func (f *fakeStore) ListLadoRuleProposals(_ context.Context, filter domain.LadoRuleProposalFilter) ([]domain.LadoRuleProposal, error) {
	var out []domain.LadoRuleProposal
	for _, p := range f.rules {
		if (filter.State == "" || p.State == filter.State) && (filter.ProjectID == "" || p.ProjectID == filter.ProjectID) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeStore) LadoRuleProposalMaterials(context.Context, domain.ProjectID, time.Time) (domain.LadoRuleMaterials, error) {
	return f.materials, nil
}

func (f *fakeStore) LadoSkillProposalSettings(context.Context, domain.ProjectID) (domain.LadoSkillProposalSettings, bool, error) {
	return f.skillSettings, true, nil
}

func (f *fakeStore) ListLadoSkillProposals(context.Context, domain.ProjectID) ([]domain.LadoSkillProposal, error) {
	return f.skills, nil
}

func (f *fakeStore) LadoSkillNotes(context.Context, domain.ProjectID) ([]domain.LadoSkillNote, error) {
	return f.notes, nil
}

func (f *fakeStore) LadoSelfWatchSettings(_ context.Context, p domain.ProjectID) (domain.LadoSelfWatchSettings, bool, error) {
	return domain.LadoSelfWatchSettings{ProjectID: p, Enabled: f.selfWatch[p]}, f.selfWatch[p], nil
}

func (f *fakeStore) ListLadoAutomationFailureNoticeFacts(context.Context, time.Time) ([]domain.LadoAutomationFailureNoticeFact, error) {
	return f.failures, nil
}

func (f *fakeStore) LadoLogWatchSettings(context.Context, domain.ProjectID) (domain.LadoLogWatchSettings, bool, error) {
	return domain.LadoLogWatchSettings{Enabled: f.logWatch}, f.logWatch, nil
}

func (f *fakeStore) LadoDBChangeSettings(context.Context, domain.ProjectID) ([]domain.LadoDBChangeSettings, error) {
	if f.brokenDB {
		return nil, errBroken
	}
	return f.dbRepos, nil
}

func (f *fakeStore) ListLadoDBChangeRunsForProject(context.Context, domain.ProjectID) ([]domain.LadoDBChangeRun, error) {
	return f.dbRuns, nil
}

func (f *fakeStore) LadoUpstreamSync(context.Context, domain.ProjectID) (domain.LadoUpstreamSync, error) {
	return f.upstream, nil
}

func (f *fakeStore) LadoCompletionSettings(context.Context) (domain.LadoCompletionSettings, error) {
	return f.completion, nil
}

func (f *fakeStore) LadoCompletionChecksSince(context.Context, time.Time, time.Time) ([]domain.LadoCompletionCheck, error) {
	return f.checks, nil
}

func (f *fakeStore) ListLadoTasks(context.Context, domain.ProjectID, bool) ([]domain.LadoTask, error) {
	return f.tasks, nil
}

func (f *fakeStore) ListAutomations(context.Context, domain.AutomationFilter) (domain.AutomationPage, error) {
	return domain.AutomationPage{Total: f.automations}, nil
}

type fakeGarden bool

func (g fakeGarden) GardenSettings(context.Context, domain.ProjectID) (domain.LadoKnowledgeGardenSettings, error) {
	return domain.LadoKnowledgeGardenSettings{Enabled: bool(g)}, nil
}

type fakeAsks int

func (a fakeAsks) OpenAsks(context.Context, domain.ProjectID) (int, error) { return int(a), nil }

var readAt = time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)

func newFakeStore() *fakeStore {
	since := readAt.Add(-48 * time.Hour)
	return &fakeStore{
		projects:     map[string]bool{"p": true, "plain": true},
		settings:     domain.LadoProjectSettings{ProjectID: "p", LadoMode: true, OrchestratorAutoClear: domain.LadoOrchestratorAutoClear{Enabled: true}, BrowserRoles: domain.LadoBrowserRoles{SingleOff: true, PartOff: true, IntegrationOff: true}},
		ladoProjects: []domain.ProjectID{"p", "other"},
		ruleSettings: domain.LadoRuleProposalSettings{WindowDays: 30},
		rules: []domain.LadoRuleProposal{
			{ProjectID: "p", Kind: domain.LadoRuleProposalAdd, State: domain.LadoRuleProposalPending},
			{ProjectID: "other", Kind: domain.LadoRuleProposalAdd, State: domain.LadoRuleProposalPending},
			{Kind: domain.LadoRuleProposalRetire, State: domain.LadoRuleProposalPending},
			{ProjectID: "p", Kind: domain.LadoRuleProposalAdd, State: domain.LadoRuleProposalRejected},
		},
		materials: domain.LadoRuleMaterials{Comments: []domain.LadoRuleMaterialComment{
			{PRURL: "pr/1", TaskID: "t1", CommentID: "c1", File: "a.go", Body: "secret review text"},
			{PRURL: "pr/2", TaskID: "t2", CommentID: "c2", File: "b.go", Body: "secret review text"},
		}},
		skillSettings: domain.LadoSkillProposalSettings{Enabled: true},
		skills:        []domain.LadoSkillProposal{{State: domain.LadoSkillProposalPending}, {State: domain.LadoSkillProposalApproved}},
		notes:         []domain.LadoSkillNote{{State: domain.LadoSkillNoteOpen}, {State: domain.LadoSkillNoteOpen}, {State: domain.LadoSkillNoteDone}},
		selfWatch:     map[domain.ProjectID]bool{},
		failures:      []domain.LadoAutomationFailureNoticeFact{{ProjectID: "p"}, {ProjectID: "p"}, {ProjectID: "other"}},
		logWatch:      true,
		dbRepos:       []domain.LadoDBChangeSettings{{Repo: "a"}, {Repo: "b", Enabled: true}},
		dbRuns:        []domain.LadoDBChangeRun{{State: domain.LadoDBChangeRunAwaitingHuman}, {State: domain.LadoDBChangeRunApplied}},
		completion:    domain.LadoCompletionSettings{Mode: domain.LadoCompletionObserve, ModeSince: since},
		checks: []domain.LadoCompletionCheck{
			{TaskID: "t1", CreatedAt: since.Add(time.Hour), Result: domain.LadoCompletionResultIncomplete},
			{TaskID: "t1", CreatedAt: since.Add(time.Hour), Result: domain.LadoCompletionResultIncomplete, Rating: domain.LadoCompletionAgree},
			{TaskID: "elsewhere", CreatedAt: since.Add(time.Hour), Result: domain.LadoCompletionResultIncomplete},
		},
		tasks: []domain.LadoTask{{ID: "t1", ProjectID: "p"}},
	}
}

func newTestService(store Store, garden Garden, asks Asks) *Service {
	return New(Deps{Store: store, Garden: garden, Asks: asks, Now: func() time.Time { return readAt }})
}

func TestFeaturesReadsEveryFeature(t *testing.T) {
	status, err := newTestService(newFakeStore(), fakeGarden(true), fakeAsks(3)).Features(context.Background(), "p")
	if err != nil {
		t.Fatal(err)
	}
	if !status.LadoMode || status.ProjectID != "p" || !status.ReadAt.Equal(readAt) {
		t.Fatalf("status = %+v", status)
	}
	type want struct {
		state             State
		scope             Scope
		mode              string
		waiting, material int
	}
	wants := map[string]want{
		"rule_proposals":          {StateOff, ScopeGlobal, "", 2, 2},
		"skill_proposals":         {StateOn, ScopeProject, "", 1, 0},
		"skill_upkeep":            {StateOn, ScopeProject, "", 2, 0},
		"knowledge_garden":        {StateOn, ScopeProject, "", 0, 0},
		"self_watch":              {StateOff, ScopeProject, "", 0, 2},
		"log_watch":               {StateOn, ScopeProject, "", 0, 0},
		"db_changes":              {StateOn, ScopeProject, "", 1, 0},
		"upstream_sync":           {StateOff, ScopeProject, "", 0, 0},
		"completion_check":        {StateOn, ScopeGlobal, "observe", 1, 0},
		"part_review":             {StateOn, ScopeProject, "", 0, 0},
		"automations":             {StateOff, ScopeProject, "", 0, 0},
		"asks":                    {StateOn, ScopeProject, "", 3, 0},
		"browser":                 {StateOff, ScopeProject, "", 0, 0},
		"orchestrator_auto_clear": {StateOn, ScopeProject, "", 0, 0},
	}
	order := []string{"rule_proposals", "skill_proposals", "skill_upkeep", "knowledge_garden", "self_watch", "log_watch", "db_changes", "upstream_sync", "completion_check", "part_review", "automations", "asks", "browser", "orchestrator_auto_clear"}
	var ids []string
	for _, f := range status.Features {
		ids = append(ids, f.ID)
		w := wants[f.ID]
		got := want{f.State, f.Scope, f.Mode, f.Waiting, f.Material}
		if got != w || f.Purpose == "" || f.Settings == "" || f.Error != "" {
			t.Errorf("%s = %+v, want %+v", f.ID, f, w)
		}
		if f.ID == "rule_proposals" && f.Retire != 1 {
			t.Errorf("rule_proposals retire = %d, want 1", f.Retire)
		}
	}
	if !slices.Equal(ids, order) {
		t.Fatalf("feature ids = %v, want %v", ids, order)
	}
}

func TestFeaturesMaterialOnlyWhileOff(t *testing.T) {
	store := newFakeStore()
	store.ruleSettings.Enabled = true
	store.skillSettings.Enabled = false
	store.selfWatch["other"] = true
	status, err := newTestService(store, fakeGarden(true), fakeAsks(0)).Features(context.Background(), "p")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, f := range status.Features {
		got[f.ID] = f.Material
	}
	if got["rule_proposals"] != 0 || got["skill_proposals"] != 2 || got["self_watch"] != 0 {
		t.Fatalf("material = %v", got)
	}
}

func TestFeaturesUpstreamSyncNeedsThePeriodicCheck(t *testing.T) {
	for _, tc := range []struct {
		remote string
		check  bool
		want   State
	}{
		{remote: "", check: true, want: StateOff},
		{remote: "upstream", check: false, want: StateOff},
		{remote: "upstream", check: true, want: StateOn},
	} {
		store := newFakeStore()
		store.upstream = domain.LadoUpstreamSync{Remote: tc.remote, CheckEnabled: tc.check}
		status, err := newTestService(store, fakeGarden(true), fakeAsks(0)).Features(context.Background(), "p")
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range status.Features {
			if f.ID == "upstream_sync" && f.State != tc.want {
				t.Errorf("remote %q, check %v: upstream_sync = %s, want %s", tc.remote, tc.check, f.State, tc.want)
			}
		}
	}
}

func TestFeaturesUnreadableFeatureIsUnknownAlone(t *testing.T) {
	store := newFakeStore()
	store.brokenDB = true
	status, err := newTestService(store, fakeGarden(true), nil).Features(context.Background(), "p")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range status.Features {
		unknown := f.ID == "db_changes" || f.ID == "asks"
		if unknown != (f.State == StateUnknown) || unknown != (f.Error != "") {
			t.Errorf("%s = %+v", f.ID, f)
		}
		if unknown && (f.Waiting != 0 || f.Settings == "") {
			t.Errorf("%s = %+v, want no counts and its settings place", f.ID, f)
		}
	}
	if len(status.Features) != len(definitions) {
		t.Fatalf("features = %d, want %d", len(status.Features), len(definitions))
	}
}

func TestFeaturesWithoutLadoModeOrProject(t *testing.T) {
	store := newFakeStore()
	store.settings = domain.LadoProjectSettings{ProjectID: "plain"}
	status, err := newTestService(store, nil, nil).Features(context.Background(), "plain")
	if err != nil {
		t.Fatal(err)
	}
	if status.LadoMode || status.Features == nil || len(status.Features) != 0 {
		t.Fatalf("status = %+v, want LADO mode off and an empty list", status)
	}
	_, err = newTestService(store, nil, nil).Features(context.Background(), "missing")
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Kind != apierr.KindNotFound || apiErr.Code != "PROJECT_NOT_FOUND" {
		t.Fatalf("err = %v, want 404 PROJECT_NOT_FOUND", err)
	}
}

// projectSettingFeatures are the LadoProjectSettings fields a feature reads.
var projectSettingFeatures = map[string]string{
	"OrchestratorAutoClear": "orchestrator_auto_clear",
	"BrowserRoles":          "browser",
}

// projectSettingsNotFeatures are the LadoProjectSettings fields no feature
// reads, each with why.
var projectSettingsNotFeatures = map[string]string{
	"ProjectID":           "the key of the row",
	"LadoMode":            "LADO itself, the response's ladoMode",
	"MaxConcurrent":       "a run limit, not a feature",
	"CheckCommands":       "the verification's commands, part of every run",
	"CheckTimeoutMinutes": "the verification's time limit, part of every run",
	"OverlapWait":         "how the queue orders overlapping runs, part of every run",
	"OverlapIgnore":       "paths the overlap wait ignores, part of every run",
	"ReviewStart":         "when the AO review starts, part of every run",
	"UpdatedAt":           "the row's write time",
}

func TestProjectSettingsFieldsAreListed(t *testing.T) {
	ids := map[string]bool{}
	for _, d := range definitions {
		ids[d.id] = true
	}
	fields := reflect.TypeFor[domain.LadoProjectSettings]()
	names := map[string]bool{}
	for i := range fields.NumField() {
		name := fields.Field(i).Name
		names[name] = true
		feature, isFeature := projectSettingFeatures[name]
		reason, excluded := projectSettingsNotFeatures[name]
		switch {
		case isFeature && excluded:
			t.Errorf("LadoProjectSettings.%s is both a feature and excluded", name)
		case isFeature && !ids[feature]:
			t.Errorf("LadoProjectSettings.%s names feature %q, which the list lacks", name, feature)
		case excluded && reason == "":
			t.Errorf("LadoProjectSettings.%s is excluded without a reason", name)
		case !isFeature && !excluded:
			t.Errorf("LadoProjectSettings.%s is in neither the feature list nor the exclusions: add it to ladofeatures", name)
		}
	}
	for name := range projectSettingFeatures {
		if !names[name] {
			t.Errorf("projectSettingFeatures names %s, which LadoProjectSettings lacks", name)
		}
	}
	for name := range projectSettingsNotFeatures {
		if !names[name] {
			t.Errorf("projectSettingsNotFeatures names %s, which LadoProjectSettings lacks", name)
		}
	}
}
