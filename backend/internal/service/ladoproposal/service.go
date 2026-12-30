// Package ladoproposal makes rule change proposals (issue #125, HAR-006 in
// docs/LJY-PRD/HARNESS.md §8). A run reads what LADO holds for one project
// (the first comment of each human review thread on the PRs it verified,
// their failed verification items, the plan change notes and the knowledge
// pitfalls, and the developer's corrections in chat), asks the plan stage's
// agent in one background call to turn each failure into a case and pick the
// strongest means that stops it, and lets four critiques, one call each, try
// to refute every draft. Only a draft that cites repeated evidence and that
// all four critiques hold becomes a pending proposal: a worker rule when the
// means is an instruction for workers, an issue draft otherwise (issue #278).
// Nothing changes until the developer approves one.
//
// The code, not the agent, decides what repeats: ValidateLadoRuleCandidate
// counts the tasks of each kind of evidence, and a run whose signals cannot
// repeat calls no agent at all.
package ladoproposal

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// Store is what the service needs from the database. *store.Store
// implements it.
type Store interface {
	LadoRuleProposalSettings(ctx context.Context) (domain.LadoRuleProposalSettings, error)
	SetLadoRuleProposalSettings(ctx context.Context, settings domain.LadoRuleProposalSettings, at time.Time) (domain.LadoRuleProposalSettings, error)

	InsertLadoRuleProposal(ctx context.Context, p domain.LadoRuleProposal, audit domain.LadoAuditEvent) (domain.LadoRuleProposal, error)
	LadoRuleProposal(ctx context.Context, id domain.LadoRuleProposalID) (domain.LadoRuleProposal, error)
	ListLadoRuleProposals(ctx context.Context, filter domain.LadoRuleProposalFilter) ([]domain.LadoRuleProposal, error)
	TransitionLadoRuleProposal(ctx context.Context, t domain.LadoRuleProposalTransition) (domain.LadoRuleProposal, error)

	StartLadoRuleProposalRun(ctx context.Context, run domain.LadoRuleProposalRun) (domain.LadoRuleProposalRun, error)
	FinishLadoRuleProposalRun(ctx context.Context, run domain.LadoRuleProposalRun) (domain.LadoRuleProposalRun, error)
	LadoRuleProposalRun(ctx context.Context, id domain.LadoRuleProposalRunID) (domain.LadoRuleProposalRun, error)
	ListLadoRuleProposalRuns(ctx context.Context, projectID domain.ProjectID, limit int) ([]domain.LadoRuleProposalRun, error)
	LastJudgedLadoRuleProposalRun(ctx context.Context, projectID domain.ProjectID) (domain.LadoRuleProposalRun, bool, error)
	RunningLadoRuleProposalRun(ctx context.Context) (domain.LadoRuleProposalRun, bool, error)
	CountLadoRuleProposalRunsSince(ctx context.Context, since time.Time) (int, error)
	FailInterruptedLadoRuleProposalRuns(ctx context.Context, at time.Time) (int64, error)

	RecordLadoRuleProposalHits(ctx context.Context, rules []domain.LadoRuleID, at time.Time) error
	LadoRuleProposalHits(ctx context.Context) (map[domain.LadoRuleID]domain.LadoRuleHit, error)

	LadoRuleProposalMaterials(ctx context.Context, projectID domain.ProjectID, since time.Time) (domain.LadoRuleMaterials, error)
	ListLadoRuleConversationMessages(ctx context.Context, projectID domain.ProjectID, since time.Time) ([]domain.LadoRuleConversationMessage, error)

	DecideLadoRuleProposalFiling(ctx context.Context, d domain.LadoRuleProposalFilingDecision) (bool, error)
	SetLadoRuleProposalFiling(ctx context.Context, id domain.LadoRuleProposalID, from, to string, task domain.LadoTaskID, issueRef string) (bool, error)
	SetLadoRuleProposalPlan(ctx context.Context, id domain.LadoRuleProposalID, requestedAt time.Time, attempts int, planError string) error
	InterruptLadoRuleProposalFilings(ctx context.Context) (int, error)
	CloseLadoRuleProposalIssue(ctx context.Context, id domain.LadoRuleProposalID, at time.Time) (bool, error)
	ReplaceLadoRuleProposal(ctx context.Context, oldID domain.LadoRuleProposalID, reason string, next *domain.LadoRuleProposal, audit domain.LadoAuditEvent) (domain.LadoRuleProposal, error)
	CountLadoRuleRejudgeAttempt(ctx context.Context, ids []domain.LadoRuleProposalID) error
}

// Notices queues the orchestrator's notices. *store.Store implements it.
type Notices interface {
	AddLadoOrchestratorNotice(ctx context.Context, n domain.LadoOrchestratorNotice) (bool, error)
	ListLadoOrchestratorNotices(ctx context.Context, projectID domain.ProjectID) ([]domain.LadoOrchestratorNotice, error)
}

// Tasks files an approved issue proposal's issue, asks for its plan and
// reads its task. *ladotask.Service implements it.
type Tasks interface {
	CreateFromRuleProposal(ctx context.Context, in domain.LadoRuleIssueInput) (domain.LadoTask, error)
	RequestPlan(ctx context.Context, in ladotask.PlanRequestInput) (domain.LadoPlanRequest, error)
	Get(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, error)
}

// Rules is what the service needs from the rule service. *ladopolicy.Service
// implements it. An approval creates or archives a rule only through it.
type Rules interface {
	List(ctx context.Context, includeArchived bool) ([]ladopolicy.RuleView, error)
	Rule(ctx context.Context, id domain.LadoRuleID) (ladopolicy.RuleView, []domain.LadoRuleVersion, error)
	Create(ctx context.Context, in ladopolicy.CreateInput) (ladopolicy.ChangeResult, error)
	Update(ctx context.Context, id domain.LadoRuleID, in ladopolicy.UpdateInput) (ladopolicy.ChangeResult, error)
	LastProposalID(ctx context.Context, id domain.LadoRuleID) (string, error)
}

// Runner makes one short-lived model call without a session.
// *sessionmanager.Manager implements it.
type Runner interface {
	RunLadoBackgroundTask(ctx context.Context, harness domain.AgentHarness, model string, projectID domain.ProjectID, systemPrompt, prompt string) (string, error)
}

// StageAgents tells the agent a project's stage runs with. *ladotask.Service
// implements it; a run uses the plan stage's.
type StageAgents interface {
	StageAgent(ctx context.Context, projectID domain.ProjectID, stage domain.LadoStage) (domain.AgentHarness, ports.AgentConfig, error)
}

// Deps wires a Service.
type Deps struct {
	Store  Store
	Rules  Rules
	Runner Runner
	Agent  StageAgents
	// Notices and Tasks are nil when the daemon has none; a run then queues
	// no notice and an issue proposal files no issue.
	Notices Notices
	Tasks   Tasks
	// Projects lists the LADO mode projects the scheduled runs go over.
	Projects func(ctx context.Context) ([]domain.ProjectID, error)
	// Pitfalls returns the titles of a project's knowledge pitfalls, which a
	// draft reads as context only; nil gives none.
	Pitfalls func(ctx context.Context, projectID domain.ProjectID) ([]string, error)
	// Language is the response language the rule texts are written in; nil
	// gives Korean.
	Language func(ctx context.Context) domain.LadoResponseLanguage
	// Clock stamps runs and proposals; nil uses time.Now.
	Clock func() time.Time
	Log   *slog.Logger
}

// Service makes, lists and decides rule change proposals.
type Service struct {
	deps Deps
	// callTimeout bounds each agent call; a test makes it short.
	callTimeout time.Duration
	// firstTick and every pace the loop; a test makes them short.
	firstTick, every time.Duration

	// runMu keeps one run at a time in the daemon.
	runMu sync.Mutex
	// decideMu keeps one decision at a time, so an approval and a rejection
	// of one proposal, or an approval and the loop's stale check, never
	// overlap.
	decideMu sync.Mutex

	// mu guards the loop's state below.
	mu sync.Mutex
	// ctx is the context of Start; a run asked for by hand runs under it.
	ctx context.Context
	// closed is set by Wait: no run starts afterwards.
	closed bool
	// active is the run a request started that is still running.
	active *domain.LadoRuleProposalRun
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
	return &Service{
		deps:        deps,
		callTimeout: domain.LadoRuleProposalCallTimeout,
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
	if lang := s.deps.Language(ctx); lang.Valid() {
		return lang
	}
	return domain.LadoResponseLanguageDefault
}
