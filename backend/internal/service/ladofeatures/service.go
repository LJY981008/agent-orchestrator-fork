// Package ladofeatures reads, for one project, every LADO feature: whether it
// is on, how many of its results wait for the developer, how much material
// piled up while it is off and where the app changes it (issue #278). It only
// reads, and it holds counts only, never a conversation or a draft's text.
package ladofeatures

import (
	"context"
	"log/slog"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoproposal"
)

// State is whether a feature is on.
type State string

// The states; unknown is a feature LADO could not read.
const (
	StateOn      State = "on"
	StateOff     State = "off"
	StateUnknown State = "unknown"
)

// Scope is whether a feature's setting is the project's or every project's.
type Scope string

// The scopes; global is one setting for every project.
const (
	ScopeProject Scope = "project"
	ScopeGlobal  Scope = "global"
)

// selfWatchMaterialWindow is how far back a self-watch that is off counts
// automation failures.
const selfWatchMaterialWindow = 7 * 24 * time.Hour

// Feature is one LADO feature of a project.
type Feature struct {
	ID      string
	Purpose string
	State   State
	Scope   Scope
	// Mode is "observe" or "enforce" for a feature that has modes and is on;
	// "" otherwise.
	Mode string
	// Waiting counts the feature's results waiting for the developer.
	Waiting int
	// Retire counts the rule retirement proposals among Waiting.
	Retire int
	// Material counts the material piled up while the feature is off.
	Material int
	// Settings is where the app changes the feature.
	Settings string
	// Error says, in short, what could not be read when State is unknown.
	Error string
}

// Status is a project's LADO features. A project without LADO mode has none.
type Status struct {
	ProjectID domain.ProjectID
	LadoMode  bool
	Features  []Feature
	ReadAt    time.Time
}

// Store holds the store's read methods the features need.
type Store interface {
	GetProject(ctx context.Context, id string) (domain.ProjectRecord, bool, error)
	LadoProjectSettings(ctx context.Context, projectID domain.ProjectID) (domain.LadoProjectSettings, error)
	ListLadoModeProjectIDs(ctx context.Context) ([]domain.ProjectID, error)
	LadoRuleProposalSettings(ctx context.Context) (domain.LadoRuleProposalSettings, error)
	ListLadoRuleProposals(ctx context.Context, filter domain.LadoRuleProposalFilter) ([]domain.LadoRuleProposal, error)
	LadoRuleProposalMaterials(ctx context.Context, projectID domain.ProjectID, since time.Time) (domain.LadoRuleMaterials, error)
	LadoSkillProposalSettings(ctx context.Context, project domain.ProjectID) (domain.LadoSkillProposalSettings, bool, error)
	ListLadoSkillProposals(ctx context.Context, project domain.ProjectID) ([]domain.LadoSkillProposal, error)
	LadoSkillNotes(ctx context.Context, project domain.ProjectID) ([]domain.LadoSkillNote, error)
	LadoSelfWatchSettings(ctx context.Context, project domain.ProjectID) (domain.LadoSelfWatchSettings, bool, error)
	ListLadoAutomationFailureNoticeFacts(ctx context.Context, since time.Time) ([]domain.LadoAutomationFailureNoticeFact, error)
	LadoLogWatchSettings(ctx context.Context, project domain.ProjectID) (domain.LadoLogWatchSettings, bool, error)
	LadoDBChangeSettings(ctx context.Context, project domain.ProjectID) ([]domain.LadoDBChangeSettings, error)
	ListLadoDBChangeRunsForProject(ctx context.Context, project domain.ProjectID) ([]domain.LadoDBChangeRun, error)
	LadoUpstreamSync(ctx context.Context, project domain.ProjectID) (domain.LadoUpstreamSync, error)
	LadoCompletionSettings(ctx context.Context) (domain.LadoCompletionSettings, error)
	LadoCompletionChecksSince(ctx context.Context, since, until time.Time) ([]domain.LadoCompletionCheck, error)
	ListLadoTasks(ctx context.Context, projectID domain.ProjectID, includeCancelled bool) ([]domain.LadoTask, error)
	ListAutomations(ctx context.Context, filter domain.AutomationFilter) (domain.AutomationPage, error)
}

// Garden reads a project's knowledge gardener settings
// (*ladoknowledge.Service).
type Garden interface {
	GardenSettings(ctx context.Context, projectID domain.ProjectID) (domain.LadoKnowledgeGardenSettings, error)
}

// Asks counts a project's open Ask questions.
type Asks interface {
	OpenAsks(ctx context.Context, projectID domain.ProjectID) (int, error)
}

// Deps are the service's readers. A nil Garden or Asks makes that feature
// unknown; a nil Now is time.Now; a nil Log discards the read failures.
type Deps struct {
	Store  Store
	Garden Garden
	Asks   Asks
	Now    func() time.Time
	Log    *slog.Logger
}

// Service reads the LADO features of a project.
type Service struct {
	deps Deps
}

// New builds the service.
func New(deps Deps) *Service {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &Service{deps: deps}
}

type reading struct {
	project  domain.ProjectID
	settings domain.LadoProjectSettings
	now      time.Time
}

type definition struct {
	id, purpose, settings, failure string
	scope                          Scope
	read                           func(s *Service, ctx context.Context, r reading, f *Feature) error
}

const projectLado = "Project settings › LADO › "

var definitions = []definition{
	{id: "rule_proposals", scope: ScopeGlobal, read: (*Service).ruleProposals,
		purpose:  "Proposes rules from review comments and verification failures that repeat across tasks",
		settings: "Settings › Rules › Rule proposal runs", failure: "could not read the rule proposals"},
	{id: "skill_proposals", scope: ScopeProject, read: (*Service).skillProposals,
		purpose:  "Proposes making or fixing the project's skills from its merged tasks and skill notes",
		settings: projectLado + "Skill proposals", failure: "could not read the skill proposals"},
	{id: "skill_upkeep", scope: ScopeProject, read: (*Service).skillUpkeep,
		purpose:  "Collects the skill notes workers report for an upkeep task the developer starts",
		settings: projectLado + "Skill upkeep", failure: "could not read the skill notes"},
	{id: "knowledge_garden", scope: ScopeProject, read: (*Service).knowledgeGarden,
		purpose:  "Tidies the project's knowledge notes on its own",
		settings: projectLado + "Project knowledge › Automatic tidying", failure: "could not read the gardener settings"},
	{id: "self_watch", scope: ScopeProject, read: (*Service).selfWatch,
		purpose:  "Groups LADO's own failures into incidents and files them as issues",
		settings: projectLado + "LADO self-watch", failure: "could not read the self-watch settings"},
	{id: "log_watch", scope: ScopeProject, read: (*Service).logWatch,
		purpose:  "Watches production Docker logs and files their errors as issues",
		settings: projectLado + "Production log watch", failure: "could not read the log watch settings"},
	{id: "db_changes", scope: ScopeProject, read: (*Service).dbChanges,
		purpose:  "Ties a PR's production database SQL to its integration approval",
		settings: projectLado + "Production database changes", failure: "could not read the database change settings"},
	{id: "upstream_sync", scope: ScopeProject, read: (*Service).upstreamSync,
		purpose:  "Checks the upstream for new commits and opens a sync task",
		settings: projectLado + "Upstream sync", failure: "could not read the upstream sync setting"},
	{id: "completion_check", scope: ScopeGlobal, read: (*Service).completionCheck,
		purpose:  "Judges whether an execution finished its plan before LADO accepts it",
		settings: "Settings › Runs › Completion check", failure: "could not read the completion checks"},
	{id: "part_review", scope: ScopeProject, read: (*Service).partReview,
		purpose:  "Reviews each part's work before the parts are integrated, when the plan asks for it",
		settings: "The plan's review.required", failure: "could not read the part review"},
	{id: "automations", scope: ScopeProject, read: (*Service).automations,
		purpose:  "Runs the project's scheduled and called automations",
		settings: "Automations", failure: "could not read the automations"},
	{id: "asks", scope: ScopeProject, read: (*Service).asks,
		purpose:  "Collects the workers' questions for the developer in the Ask list",
		settings: "Session inspector › Ask", failure: "could not read the Ask list"},
	{id: "browser", scope: ScopeProject, read: (*Service).browser,
		purpose:  "Gives execution workers an isolated headless browser",
		settings: projectLado + "Worker browser", failure: "could not read the worker browser setting"},
	{id: "orchestrator_auto_clear", scope: ScopeProject, read: (*Service).orchestratorAutoClear,
		purpose:  "Clears an idle orchestrator chat with a large context",
		settings: projectLado + "Orchestrator auto clear", failure: "could not read the auto clear setting"},
}

// Features reads the project's LADO features, in a fixed order. A feature it
// cannot read is unknown with a short error; an unknown project is 404
// PROJECT_NOT_FOUND.
func (s *Service) Features(ctx context.Context, projectID domain.ProjectID) (Status, error) {
	if _, ok, err := s.deps.Store.GetProject(ctx, string(projectID)); err != nil {
		return Status{}, errors.Errorf("lado features: read the project: %w", err)
	} else if !ok {
		return Status{}, apierr.NotFound("PROJECT_NOT_FOUND", "Unknown project")
	}
	settings, err := s.deps.Store.LadoProjectSettings(ctx, projectID)
	if err != nil {
		return Status{}, errors.Errorf("lado features: read the project settings: %w", err)
	}
	now := s.deps.Now()
	status := Status{ProjectID: projectID, LadoMode: settings.LadoMode, Features: []Feature{}, ReadAt: now}
	if !settings.LadoMode {
		return status, nil
	}
	r := reading{project: projectID, settings: settings, now: now}
	for _, d := range definitions {
		f := Feature{ID: d.id, Purpose: d.purpose, Scope: d.scope, Settings: d.settings}
		if err := d.read(s, ctx, r, &f); err != nil {
			if s.deps.Log != nil {
				s.deps.Log.Warn("LADO feature read failed", "project", string(projectID), "feature", d.id, "error", err)
			}
			f = Feature{ID: d.id, Purpose: d.purpose, Scope: d.scope, Settings: d.settings, State: StateUnknown, Error: d.failure}
		}
		status.Features = append(status.Features, f)
	}
	return status, nil
}

func onOff(on bool) State {
	if on {
		return StateOn
	}
	return StateOff
}

func (s *Service) ruleProposals(ctx context.Context, r reading, f *Feature) error {
	settings, err := s.deps.Store.LadoRuleProposalSettings(ctx)
	if err != nil {
		return err
	}
	pending, err := s.deps.Store.ListLadoRuleProposals(ctx, domain.LadoRuleProposalFilter{State: domain.LadoRuleProposalPending, All: true})
	if err != nil {
		return err
	}
	for _, p := range pending {
		switch {
		case p.Kind == domain.LadoRuleProposalRetire && (p.ProjectID == "" || p.ProjectID == r.project):
			f.Retire++
		case p.Kind != domain.LadoRuleProposalRetire && p.ProjectID == r.project:
			f.Waiting++
		}
	}
	f.Waiting += f.Retire
	f.State = onOff(settings.Enabled)
	if settings.Enabled {
		return nil
	}
	materials, err := s.deps.Store.LadoRuleProposalMaterials(ctx, r.project, r.now.Add(-time.Duration(settings.WindowDays)*24*time.Hour))
	if err != nil {
		return err
	}
	proposals, err := s.deps.Store.ListLadoRuleProposals(ctx, domain.LadoRuleProposalFilter{ProjectID: r.project, All: true})
	if err != nil {
		return err
	}
	f.Material = ladoproposal.RepeatingSignals(materials, proposals)
	return nil
}

func (s *Service) openSkillNotes(ctx context.Context, project domain.ProjectID) (int, error) {
	notes, err := s.deps.Store.LadoSkillNotes(ctx, project)
	if err != nil {
		return 0, err
	}
	open := 0
	for _, n := range notes {
		if n.State == domain.LadoSkillNoteOpen {
			open++
		}
	}
	return open, nil
}

func (s *Service) skillProposals(ctx context.Context, r reading, f *Feature) error {
	settings, _, err := s.deps.Store.LadoSkillProposalSettings(ctx, r.project)
	if err != nil {
		return err
	}
	proposals, err := s.deps.Store.ListLadoSkillProposals(ctx, r.project)
	if err != nil {
		return err
	}
	for _, p := range proposals {
		if p.State == domain.LadoSkillProposalPending {
			f.Waiting++
		}
	}
	f.State = onOff(settings.Enabled)
	if !settings.Enabled {
		f.Material, err = s.openSkillNotes(ctx, r.project)
	}
	return err
}

func (s *Service) skillUpkeep(ctx context.Context, r reading, f *Feature) error {
	open, err := s.openSkillNotes(ctx, r.project)
	if err != nil {
		return err
	}
	f.State, f.Waiting = StateOn, open
	return nil
}

func (s *Service) knowledgeGarden(ctx context.Context, r reading, f *Feature) error {
	if s.deps.Garden == nil {
		return errors.New("no gardener reader")
	}
	settings, err := s.deps.Garden.GardenSettings(ctx, r.project)
	if err != nil {
		return err
	}
	f.State = onOff(settings.Enabled)
	return nil
}

func (s *Service) selfWatch(ctx context.Context, r reading, f *Feature) error {
	settings, _, err := s.deps.Store.LadoSelfWatchSettings(ctx, r.project)
	if err != nil {
		return err
	}
	f.State = onOff(settings.Enabled)
	if settings.Enabled {
		return nil
	}
	projects, err := s.deps.Store.ListLadoModeProjectIDs(ctx)
	if err != nil {
		return err
	}
	for _, p := range projects {
		other, _, err := s.deps.Store.LadoSelfWatchSettings(ctx, p)
		if err != nil {
			return err
		}
		if other.Enabled {
			return nil
		}
	}
	facts, err := s.deps.Store.ListLadoAutomationFailureNoticeFacts(ctx, r.now.Add(-selfWatchMaterialWindow))
	if err != nil {
		return err
	}
	for _, fact := range facts {
		if fact.ProjectID == r.project {
			f.Material++
		}
	}
	return nil
}

func (s *Service) logWatch(ctx context.Context, r reading, f *Feature) error {
	settings, _, err := s.deps.Store.LadoLogWatchSettings(ctx, r.project)
	if err != nil {
		return err
	}
	f.State = onOff(settings.Enabled)
	return nil
}

func (s *Service) dbChanges(ctx context.Context, r reading, f *Feature) error {
	repos, err := s.deps.Store.LadoDBChangeSettings(ctx, r.project)
	if err != nil {
		return err
	}
	runs, err := s.deps.Store.ListLadoDBChangeRunsForProject(ctx, r.project)
	if err != nil {
		return err
	}
	on := false
	for _, repo := range repos {
		on = on || repo.Enabled
	}
	for _, run := range runs {
		if run.State == domain.LadoDBChangeRunAwaitingHuman {
			f.Waiting++
		}
	}
	f.State = onOff(on)
	return nil
}

func (s *Service) upstreamSync(ctx context.Context, r reading, f *Feature) error {
	sync, err := s.deps.Store.LadoUpstreamSync(ctx, r.project)
	if err != nil {
		return err
	}
	f.State = onOff(sync.Remote != "" && sync.CheckEnabled)
	return nil
}

func (s *Service) completionCheck(ctx context.Context, r reading, f *Feature) error {
	settings, err := s.deps.Store.LadoCompletionSettings(ctx)
	if err != nil {
		return err
	}
	tasks, err := s.deps.Store.ListLadoTasks(ctx, r.project, true)
	if err != nil {
		return err
	}
	checks, err := s.deps.Store.LadoCompletionChecksSince(ctx, settings.ModeSince, time.Time{})
	if err != nil {
		return err
	}
	ours := make(map[domain.LadoTaskID]bool, len(tasks))
	for _, t := range tasks {
		ours[t.ID] = true
	}
	mine := make([]domain.LadoCompletionCheck, 0, len(checks))
	for _, c := range checks {
		if ours[c.TaskID] {
			mine = append(mine, c)
		}
	}
	f.Waiting = domain.LadoCompletionStatsOf(settings.ModeSince, time.Time{}, mine, nil).IncompleteUnrated
	f.State = onOff(settings.Mode != domain.LadoCompletionOff)
	if f.State == StateOn {
		f.Mode = string(settings.Mode)
	}
	return nil
}

func (s *Service) partReview(_ context.Context, _ reading, f *Feature) error {
	f.State = StateOn
	return nil
}

func (s *Service) automations(ctx context.Context, r reading, f *Feature) error {
	project, enabled := r.project, true
	page, err := s.deps.Store.ListAutomations(ctx, domain.AutomationFilter{ProjectID: &project, Enabled: &enabled, Limit: 1})
	if err != nil {
		return err
	}
	f.State = onOff(page.Total > 0)
	return nil
}

func (s *Service) asks(ctx context.Context, r reading, f *Feature) error {
	if s.deps.Asks == nil {
		return errors.New("no Ask reader")
	}
	open, err := s.deps.Asks.OpenAsks(ctx, r.project)
	if err != nil {
		return err
	}
	f.State, f.Waiting = StateOn, open
	return nil
}

func (s *Service) browser(_ context.Context, r reading, f *Feature) error {
	roles := r.settings.BrowserRoles
	f.State = onOff(!roles.SingleOff || !roles.PartOff || !roles.IntegrationOff)
	return nil
}

func (s *Service) orchestratorAutoClear(_ context.Context, r reading, f *Feature) error {
	f.State = onOff(r.settings.OrchestratorAutoClear.Enabled)
	return nil
}
