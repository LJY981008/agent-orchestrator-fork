// Package ladoskillproposal proposes skills to make or fix for one project
// (LADO fork, issue #237, a follow-up of #236). A run reads what LADO already
// holds for the project: the merged tasks with the folders their approved
// plans changed, the open skill notes workers reported (#236) and the
// knowledge notes with the files they rely on. The code, not a model, groups
// them (signals.go): merged tasks by the folders they changed, knowledge
// notes and candidate notes to those folder groups, candidate notes by the
// name they propose, and update notes by their skill. Only a group above the
// project's thresholds goes to the plan stage's agent, in one draft call and
// one critique call without tools (run.go); what both keep becomes a pending
// proposal. Nothing changes in the repository until the developer approves
// one: then the task service files an issue and LADO requests its plan
// (decide.go, follow.go). In a workspace project the signals are grouped by
// the child repository they lie in and a proposal is filed in its
// repository's tracker (repos.go, #239).
//
// The runs are off by default and capped: a scheduled run calls no agent
// when no group reaches the thresholds or when the signals are the last
// judged run's, a run makes at most two calls, and the runs that called the
// agent are at most maxRunsPerDay a day (loop.go).
package ladoskillproposal

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoknowledge"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// Store is what the service reads and writes (*sqlite.Store).
type Store interface {
	LadoSkillProposalSettings(ctx context.Context, project domain.ProjectID) (domain.LadoSkillProposalSettings, bool, error)
	PutLadoSkillProposalSettings(ctx context.Context, settings domain.LadoSkillProposalSettings) error
	// CreateLadoSkillProposal stores a pending proposal with the id the
	// service gave it; false when the target already has a pending one.
	CreateLadoSkillProposal(ctx context.Context, proposal domain.LadoSkillProposal) (bool, error)
	LadoSkillProposal(ctx context.Context, id domain.LadoSkillProposalID) (domain.LadoSkillProposal, bool, error)
	ListLadoSkillProposals(ctx context.Context, project domain.ProjectID) ([]domain.LadoSkillProposal, error)
	ListLadoSkillProposalsToFollow(ctx context.Context) ([]domain.LadoSkillProposal, error)
	DecideLadoSkillProposal(ctx context.Context, decision domain.LadoSkillProposalDecision) (bool, error)
	SetLadoSkillProposalFiling(ctx context.Context, id domain.LadoSkillProposalID, from, to domain.LadoSkillProposalFilingState, task domain.LadoTaskID, issueRef string) (bool, error)
	SetLadoSkillProposalPlan(ctx context.Context, id domain.LadoSkillProposalID, requestedAt time.Time, attempts int, planError string) error
	InterruptLadoSkillProposalFilings(ctx context.Context) (int, error)
	CreateLadoSkillProposalRun(ctx context.Context, run domain.LadoSkillProposalRun) error
	FinishLadoSkillProposalRun(ctx context.Context, run domain.LadoSkillProposalRun) error
	FailInterruptedLadoSkillProposalRuns(ctx context.Context, at time.Time) (int, error)
	ListLadoSkillProposalRuns(ctx context.Context, project domain.ProjectID, limit int) ([]domain.LadoSkillProposalRun, error)
	CountLadoSkillProposalRunsSince(ctx context.Context, project domain.ProjectID, since time.Time) (int, error)
	LastJudgedLadoSkillProposalRun(ctx context.Context, project domain.ProjectID) (domain.LadoSkillProposalRun, bool, error)

	ListLadoModeProjectIDs(ctx context.Context) ([]domain.ProjectID, error)
	ListLadoMetricsExecutions(ctx context.Context, project domain.ProjectID, since time.Time, limit int) ([]domain.LadoMetricsExecution, error)
	ListLadoMetricsPRs(ctx context.Context, sessions []domain.SessionID) ([]domain.LadoMetricsPR, error)
	LadoSkillNotes(ctx context.Context, project domain.ProjectID) ([]domain.LadoSkillNote, error)
	LadoTask(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error)
	ListLadoPlanRequests(ctx context.Context, taskID domain.LadoTaskID) ([]domain.LadoPlanRequest, error)
	AddLadoOrchestratorNotice(ctx context.Context, n domain.LadoOrchestratorNotice) (bool, error)
	// ListWorkspaceRepos lists a workspace project's child repositories
	// with their origins.
	ListWorkspaceRepos(ctx context.Context, projectID string) ([]domain.WorkspaceRepoRecord, error)
}

// Runner makes one short-lived model call without a session or tools
// (*sessionmanager.Manager).
type Runner interface {
	RunLadoBackgroundTask(ctx context.Context, harness domain.AgentHarness, model string, projectID domain.ProjectID, systemPrompt, prompt string) (string, error)
}

// Agent tells the agent a project's stage runs with (*ladotask.Service); a
// run uses the plan stage's.
type Agent interface {
	StageAgent(ctx context.Context, projectID domain.ProjectID, stage domain.LadoStage) (domain.AgentHarness, ports.AgentConfig, error)
}

// Plans reads the plan a revision pinned (the daemon's ladoSkillPlans).
type Plans interface {
	SkillPlan(ctx context.Context, id domain.LadoPlanRevisionID) (domain.LadoPlan, error)
}

// Skills lists a project's skills and references with the repositories
// they were read from (*ladosetup.Service). known is false for a project LADO
// cannot list them for: a scratch, an archived or an unknown project.
type Skills interface {
	SkillList(ctx context.Context, projectID domain.ProjectID) (list domain.LadoSkillList, known bool, err error)
	ReferenceList(ctx context.Context, projectID domain.ProjectID) (list domain.LadoReferenceList, known bool, err error)
}

// Knowledge lists a project's knowledge notes with their sources
// (*ladoknowledge.Service).
type Knowledge interface {
	SourceNotes(ctx context.Context, project domain.ProjectID) ([]ladoknowledge.SourceNote, error)
}

// Notes creates a task for skill notes and assigns them to it under the
// upkeep lock (*ladoskill.Service).
type Notes interface {
	CreateFromNotes(ctx context.Context, project domain.ProjectID, ids []domain.LadoSkillNoteID, create func(context.Context) (domain.LadoTask, error)) (domain.LadoTask, error)
}

// Tasks files the proposal's issue and requests its plan (*ladotask.Service).
type Tasks interface {
	CreateFromSkillProposal(ctx context.Context, in ladotask.SkillProposalInput) (domain.LadoTask, error)
	RequestPlan(ctx context.Context, in ladotask.PlanRequestInput) (domain.LadoPlanRequest, error)
}

// Language is the developer's response language, which the proposals and
// their issues are written in.
type Language interface {
	ResponseLanguage(ctx context.Context) domain.LadoResponseLanguage
}

// Deps are the service's collaborators. Every one but Language, Clock, Log
// and NewID is required: Language nil writes Korean, Clock and Log default to
// the wall clock and slog's default logger, NewID to uuid.NewString.
type Deps struct {
	Store     Store
	Runner    Runner
	Agent     Agent
	Plans     Plans
	Skills    Skills
	Knowledge Knowledge
	Notes     Notes
	Tasks     Tasks
	Language  Language
	Clock     func() time.Time
	Log       *slog.Logger
	NewID     func() string
}

// Service runs, lists and decides a project's skill proposals.
type Service struct {
	deps Deps
	// callTimeout bounds each agent call; a test makes it short.
	callTimeout time.Duration
	// firstTick and every pace the loop; a test makes them short.
	firstTick, every time.Duration

	// decideMu keeps one decision, stale check or plan follow-up at a time,
	// so an approval and the loop never act on one proposal together.
	decideMu sync.Mutex

	// mu guards the loop's state below.
	mu sync.Mutex
	// ctx is the context of Start; a run asked for by hand runs under it.
	ctx context.Context
	// closed is set by Wait: no run starts afterwards.
	closed bool
	// active is the run that holds the daemon's one run slot.
	active *domain.LadoSkillProposalRun
	start  sync.Once
	wg     sync.WaitGroup
	// kick wakes the loop for a tick now.
	kick chan struct{}
}

// New returns a Service.
func New(deps Deps) *Service {
	if deps.Clock == nil {
		deps.Clock = time.Now
	}
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	if deps.NewID == nil {
		deps.NewID = uuid.NewString
	}
	return &Service{
		deps:        deps,
		callTimeout: callTimeout,
		firstTick:   loopFirstTick,
		every:       loopEvery,
		kick:        make(chan struct{}, 1),
	}
}

func (s *Service) now() time.Time { return s.deps.Clock().UTC() }

func (s *Service) language(ctx context.Context) domain.LadoResponseLanguage {
	if s.deps.Language == nil {
		return domain.LadoResponseLanguageDefault
	}
	if lang := s.deps.Language.ResponseLanguage(ctx); lang.Valid() {
		return lang
	}
	return domain.LadoResponseLanguageDefault
}

// settings returns the project's settings, the defaults (off) when none are
// stored.
func (s *Service) settings(ctx context.Context, project domain.ProjectID) (domain.LadoSkillProposalSettings, error) {
	settings, ok, err := s.deps.Store.LadoSkillProposalSettings(ctx, project)
	if err != nil {
		return domain.LadoSkillProposalSettings{}, errors.Errorf("read the skill proposal settings of %s: %w", project, err)
	}
	if !ok {
		return domain.DefaultLadoSkillProposalSettings(project), nil
	}
	settings.ProjectID = project
	return settings, nil
}

// skillSet is what a run knows of a project's skills.
type skillSet struct {
	// Names are a single repository project's skills by their lower-case
	// name; nil in a workspace.
	Names map[string]string
	// Repos is set in a workspace project.
	Repos *repoSkills
}

// exists reports whether a new skill of repo would take an existing
// skill's name: in a single repository any of its skills, in a workspace a
// skill of repo or of the root folder.
func (k skillSet) exists(repo, name string) bool {
	if k.Repos != nil {
		return k.Repos.exists(repo, name)
	}
	_, ok := k.Names[foldName(name)]
	return ok
}

// skillList returns the project's skills, or
// ErrLadoSkillProposalUnsupported when LADO cannot list them. For a
// workspace it also reads which child repositories a skill may be proposed
// for (repoSkills.Proposable).
func (s *Service) skillList(ctx context.Context, project domain.ProjectID) (skillSet, error) {
	list, known, err := s.deps.Skills.SkillList(ctx, project)
	if err != nil {
		return skillSet{}, errors.Errorf("list the skills of %s: %w", project, err)
	}
	if !known {
		return skillSet{}, domain.ErrLadoSkillProposalUnsupported
	}
	if !list.Workspace {
		names := make(map[string]string, len(list.Refs))
		for _, ref := range list.Refs {
			if ref.Name != "" {
				names[foldName(ref.Name)] = ref.Name
			}
		}
		return skillSet{Names: names}, nil
	}
	children, err := s.deps.Store.ListWorkspaceRepos(ctx, string(project))
	if err != nil {
		return skillSet{}, errors.Errorf("list the repositories of %s: %w", project, err)
	}
	return skillSet{Repos: newRepoSkills(list, children)}, nil
}

// View returns what the project's skill proposal card shows: whether LADO
// can propose skills for it, its settings, the pending proposals first and
// then the latest decided, and its latest runs.
func (s *Service) View(ctx context.Context, project domain.ProjectID) (domain.LadoSkillProposalsView, error) {
	view := domain.LadoSkillProposalsView{Supported: true}
	if _, err := s.skillList(ctx, project); err != nil {
		if !errors.Is(err, domain.ErrLadoSkillProposalUnsupported) {
			return domain.LadoSkillProposalsView{}, err
		}
		view.Supported = false
	}
	settings, err := s.settings(ctx, project)
	if err != nil {
		return domain.LadoSkillProposalsView{}, err
	}
	view.Settings = settings
	proposals, err := s.deps.Store.ListLadoSkillProposals(ctx, project)
	if err != nil {
		return domain.LadoSkillProposalsView{}, errors.Errorf("list the skill proposals of %s: %w", project, err)
	}
	view.Proposals = viewOrder(proposals)
	runs, err := s.deps.Store.ListLadoSkillProposalRuns(ctx, project, domain.LadoSkillProposalViewRuns)
	if err != nil {
		return domain.LadoSkillProposalsView{}, errors.Errorf("list the skill proposal runs of %s: %w", project, err)
	}
	if runs == nil {
		runs = []domain.LadoSkillProposalRun{}
	}
	view.Runs = runs
	return view, nil
}

// viewOrder puts the pending proposals first, newest first, then the decided
// ones by their decision, newest first, and keeps at most
// LadoSkillProposalViewProposals.
func viewOrder(proposals []domain.LadoSkillProposal) []domain.LadoSkillProposal {
	out := slices.Clone(proposals)
	slices.SortStableFunc(out, func(a, b domain.LadoSkillProposal) int {
		ap, bp := a.State == domain.LadoSkillProposalPending, b.State == domain.LadoSkillProposalPending
		switch {
		case ap && !bp:
			return -1
		case bp && !ap:
			return 1
		case ap:
			return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(a.ID, b.ID))
		}
		return cmp.Or(b.DecidedAt.Compare(a.DecidedAt), b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	if len(out) > domain.LadoSkillProposalViewProposals {
		out = out[:domain.LadoSkillProposalViewProposals]
	}
	if out == nil {
		out = []domain.LadoSkillProposal{}
	}
	return out
}

// SetSettings validates and stores a project's settings, stamped now.
// Turning the scheduled runs on wakes the loop.
func (s *Service) SetSettings(ctx context.Context, settings domain.LadoSkillProposalSettings) (domain.LadoSkillProposalSettings, error) {
	if err := settings.Validate(); err != nil {
		return domain.LadoSkillProposalSettings{}, err
	}
	current, err := s.settings(ctx, settings.ProjectID)
	if err != nil {
		return domain.LadoSkillProposalSettings{}, err
	}
	settings.UpdatedAt = s.now()
	if err := s.deps.Store.PutLadoSkillProposalSettings(ctx, settings); err != nil {
		return domain.LadoSkillProposalSettings{}, errors.Errorf("store the skill proposal settings of %s: %w", settings.ProjectID, err)
	}
	if settings.Enabled && !current.Enabled {
		s.Kick()
	}
	return settings, nil
}
