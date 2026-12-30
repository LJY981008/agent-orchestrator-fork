// Package ladoturn works out whose turn each LADO task is and the "my turn"
// list: every decision the developer owes across the LADO mode projects
// (issue #280). It derives both at read time from facts other services
// already keep and stores nothing but the handled records of the list.
package ladoturn

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoask"
)

// Tasks lists a project's tasks with every fact their state needs.
type Tasks interface {
	List(ctx context.Context, projectID domain.ProjectID, includeCancelled bool) ([]domain.LadoTask, error)
}

// Asks works out a project's Ask list.
type Asks interface {
	List(ctx context.Context, project domain.ProjectID) (ladoask.View, error)
}

// DBChanges summarises a project's database changes per pull request.
type DBChanges interface {
	ProjectDBChanges(ctx context.Context, projectID domain.ProjectID) ([]domain.LadoDBChangeSummary, error)
}

// MergeVerdicts reads whether the executions with an open PR can merge now.
type MergeVerdicts interface {
	Verdicts(ctx context.Context, ids []domain.SessionID) (map[domain.SessionID]domain.LadoMergeVerdict, error)
}

// Store is what the service reads and writes in SQLite.
type Store interface {
	ListLadoModeProjectIDs(ctx context.Context) ([]domain.ProjectID, error)
	LadoProjectSettings(ctx context.Context, projectID domain.ProjectID) (domain.LadoProjectSettings, error)
	GetProject(ctx context.Context, id string) (domain.ProjectRecord, bool, error)
	LadoTaskPartsForEntries(ctx context.Context, entryIDs []domain.LadoQueueEntryID) (map[domain.LadoQueueEntryID][]domain.LadoTaskPart, error)
	ListOpenLadoApprovalBundlesByProject(ctx context.Context, projectID domain.ProjectID) ([]domain.LadoApprovalBundle, error)
	LadoVerifiedAt(ctx context.Context, sessions []domain.SessionID) (map[domain.SessionID]time.Time, error)
	LadoOpenDBChangeRunTimes(ctx context.Context, projectID domain.ProjectID) (map[domain.SessionID]time.Time, error)
	RecordLadoMyTurnHandled(ctx context.Context, in domain.LadoMyTurnHandled, at time.Time) (bool, error)
}

// Deps wires the service. Merge and DBChanges may be nil: turns then read
// the merge verdict from the execution alone and no database change.
type Deps struct {
	Store     Store
	Tasks     Tasks
	Asks      Asks
	DBChanges DBChanges
	Merge     MergeVerdicts
	Log       *slog.Logger
	Now       func() time.Time
}

// Service works out turns and the "my turn" list.
type Service struct {
	deps Deps
}

// New returns a Service.
func New(deps Deps) *Service {
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &Service{deps: deps}
}

// Item is one row of the "my turn" list. Ref names what the row decides: a
// plan revision, a bundle, an execution session, an ask key or a task.
type Item struct {
	Kind                  domain.LadoMyTurnKind
	Ref                   string
	ProjectID             domain.ProjectID
	ProjectName           string
	TaskID                domain.LadoTaskID
	SessionID             domain.SessionID
	Issue                 int
	Title                 string
	Turn                  domain.LadoTaskTurn
	WaitingSince          time.Time
	Blocking              bool
	Ask                   *domain.LadoAsk
	AskGone               bool
	BundleID              domain.LadoApprovalBundleID
	OrchestratorSessionID domain.SessionID
}

// ID tells rows apart: <kind>:<projectId>:<ref>.
func (i Item) ID() string {
	return fmt.Sprintf("%s:%s:%s", i.Kind, i.ProjectID, i.Ref)
}

// Project names a project.
type Project struct {
	ID   domain.ProjectID
	Name string
}

// MyTurn is the "my turn" list and the projects that could not be read.
type MyTurn struct {
	Items          []Item
	FailedProjects []Project
}

type projectFacts struct {
	now       time.Time
	asks      ladoask.View
	askOpen   map[domain.LadoTaskID]bool
	dbChanges map[domain.LadoTaskID]domain.LadoDBChangeSummary
	parts     map[domain.LadoQueueEntryID][]domain.LadoTaskPart
	merge     map[domain.SessionID]domain.LadoMergeVerdict
	mergeErr  bool
}

// TaskTurns returns the turn of each of a project's tasks that has one.
func (s *Service) TaskTurns(ctx context.Context, project domain.ProjectID, tasks []domain.LadoTask) (map[domain.LadoTaskID]domain.LadoTaskTurn, error) {
	facts, err := s.facts(ctx, project, tasks)
	if err != nil {
		return nil, err
	}
	return s.turns(tasks, facts), nil
}

func (s *Service) turns(tasks []domain.LadoTask, facts projectFacts) map[domain.LadoTaskID]domain.LadoTaskTurn {
	out := make(map[domain.LadoTaskID]domain.LadoTaskTurn, len(tasks))
	for _, task := range tasks {
		in := domain.LadoTurnFacts{
			Task:     task,
			Now:      facts.now,
			AskOpen:  facts.askOpen[task.ID],
			DBChange: facts.dbChanges[task.ID].State,
			Parts:    facts.parts[task.Queue.ID],
		}
		if e, ok := task.CurrentExecution(); ok {
			if verdict, ok := facts.merge[e.SessionID]; ok {
				in.Merge = &verdict
			} else if facts.mergeErr && task.StateAt(facts.now) == domain.LadoTaskIntegrating {
				unreadable := domain.LadoMergeUnreadable()
				in.Merge = &unreadable
			}
		}
		if turn, ok := domain.LadoTaskTurnOf(in); ok {
			out[task.ID] = turn
		}
	}
	return out
}

func (s *Service) facts(ctx context.Context, project domain.ProjectID, tasks []domain.LadoTask) (projectFacts, error) {
	facts := projectFacts{now: s.deps.Now(), askOpen: map[domain.LadoTaskID]bool{}, dbChanges: map[domain.LadoTaskID]domain.LadoDBChangeSummary{}}
	if s.deps.Asks != nil {
		view, err := s.deps.Asks.List(ctx, project)
		if err != nil {
			return projectFacts{}, errors.Errorf("read the Ask list: %w", err)
		}
		facts.asks = view
		for _, ask := range view.Open {
			if ask.TaskID != "" {
				facts.askOpen[ask.TaskID] = true
			}
		}
	}
	if s.deps.DBChanges != nil {
		summaries, err := s.deps.DBChanges.ProjectDBChanges(ctx, project)
		if err != nil {
			return projectFacts{}, errors.Errorf("read the database changes: %w", err)
		}
		for _, summary := range summaries {
			if old, ok := facts.dbChanges[summary.TaskID]; !ok || dbChangeRank(summary.State) < dbChangeRank(old.State) {
				facts.dbChanges[summary.TaskID] = summary
			}
		}
	}
	var entries []domain.LadoQueueEntryID
	var integrating []domain.SessionID
	for _, task := range tasks {
		if !task.Queue.PartsStartedAt.IsZero() {
			entries = append(entries, task.Queue.ID)
		}
		if e, ok := task.CurrentExecution(); ok && task.StateAt(facts.now) == domain.LadoTaskIntegrating {
			integrating = append(integrating, e.SessionID)
		}
	}
	parts, err := s.deps.Store.LadoTaskPartsForEntries(ctx, entries)
	if err != nil {
		return projectFacts{}, err
	}
	facts.parts = parts
	if s.deps.Merge != nil && len(integrating) > 0 {
		verdicts, err := s.deps.Merge.Verdicts(ctx, integrating)
		if err != nil {
			s.deps.Log.Warn("LADO turn: read the merge verdicts", "project", project, "err", err)
			facts.mergeErr = true
		}
		facts.merge = verdicts
	}
	return facts, nil
}

// dbChangeRank puts the board states a developer acts on before those LADO
// works on, so a task with several pull requests shows what waits for the
// developer.
func dbChangeRank(state domain.LadoDBChangeBoardState) int {
	switch state {
	case domain.LadoDBChangeBoardMergedUnapplied, domain.LadoDBChangeBoardAfterDeployPending,
		domain.LadoDBChangeBoardApplyFailed, domain.LadoDBChangeBoardMergeFailed, domain.LadoDBChangeBoardPreflightBlocked:
		return 0
	}
	return 1
}

// MyTurn lists every decision the developer owes in the LADO mode projects:
// blocking rows first, the longest waiting first within them. A project that
// cannot be read is left out and named in FailedProjects.
func (s *Service) MyTurn(ctx context.Context) (MyTurn, error) {
	projects, err := s.deps.Store.ListLadoModeProjectIDs(ctx)
	if err != nil {
		return MyTurn{}, errors.Errorf("list LADO mode projects: %w", err)
	}
	out := MyTurn{Items: []Item{}, FailedProjects: []Project{}}
	for _, id := range projects {
		record, found, err := s.deps.Store.GetProject(ctx, string(id))
		if err != nil {
			s.deps.Log.Warn("LADO my turn: read a project", "project", id, "err", err)
			out.FailedProjects = append(out.FailedProjects, Project{ID: id, Name: string(id)})
			continue
		}
		if !found || !record.ArchivedAt.IsZero() {
			continue
		}
		project := Project{ID: id, Name: cmp.Or(record.DisplayName, string(id))}
		items, err := s.projectItems(ctx, project)
		if err != nil {
			s.deps.Log.Warn("LADO my turn: read a project's turns", "project", id, "err", err)
			out.FailedProjects = append(out.FailedProjects, project)
			continue
		}
		out.Items = append(out.Items, items...)
	}
	slices.SortStableFunc(out.Items, func(a, b Item) int {
		if a.Blocking != b.Blocking {
			if a.Blocking {
				return -1
			}
			return 1
		}
		if c := a.WaitingSince.Compare(b.WaitingSince); c != 0 {
			return c
		}
		return cmp.Compare(a.ID(), b.ID())
	})
	return out, nil
}

func (s *Service) projectItems(ctx context.Context, project Project) ([]Item, error) {
	tasks, err := s.deps.Tasks.List(ctx, project.ID, false)
	if err != nil {
		return nil, errors.Errorf("list tasks: %w", err)
	}
	facts, err := s.facts(ctx, project.ID, tasks)
	if err != nil {
		return nil, err
	}
	bundles, err := s.deps.Store.ListOpenLadoApprovalBundlesByProject(ctx, project.ID)
	if err != nil {
		return nil, err
	}
	dbTimes, err := s.deps.Store.LadoOpenDBChangeRunTimes(ctx, project.ID)
	if err != nil {
		return nil, err
	}
	turns := s.turns(tasks, facts)
	byID := make(map[domain.LadoTaskID]domain.LadoTask, len(tasks))
	var pending []domain.SessionID
	for _, task := range tasks {
		byID[task.ID] = task
		if turn, ok := turns[task.ID]; ok && turn.Unblock == domain.LadoUnblockApproveIntegration {
			if e, ok := task.CurrentExecution(); ok {
				pending = append(pending, e.SessionID)
			}
		}
	}
	verified, err := s.deps.Store.LadoVerifiedAt(ctx, pending)
	if err != nil {
		return nil, err
	}

	var items []Item
	bundled := map[domain.LadoTaskID]bool{}
	for _, b := range bundles {
		for _, item := range b.Items {
			bundled[item.TaskID] = true
		}
		items = append(items, Item{
			Kind: domain.LadoMyTurnPlanBundle, Ref: string(b.ID), ProjectID: project.ID, ProjectName: project.Name,
			Title: b.Note, Turn: domain.LadoTaskTurn{Owner: domain.LadoTurnDeveloper, Reason: string(domain.LadoTaskPlanned), Unblock: domain.LadoUnblockApprovePlan},
			WaitingSince: b.CreatedAt, Blocking: true, BundleID: b.ID, OrchestratorSessionID: b.OrchestratorSessionID,
		})
	}
	askTurn := domain.LadoTaskTurn{Owner: domain.LadoTurnDeveloper, Reason: domain.LadoTurnAskOpen, Unblock: domain.LadoUnblockAnswer}
	addAsks := func(asks []domain.LadoAsk, blocking, gone bool) {
		for i := range asks {
			ask := asks[i]
			items = append(items, Item{
				Kind: domain.LadoMyTurnAsk, Ref: ask.Key, ProjectID: project.ID, ProjectName: project.Name,
				TaskID: ask.TaskID, SessionID: ask.SessionID, Issue: ask.Issue, Title: byID[ask.TaskID].Issue.Title,
				Turn: askTurn, WaitingSince: ask.FirstAskedAt, Blocking: blocking, Ask: &ask, AskGone: gone,
			})
		}
	}
	addAsks(facts.asks.Open, true, false)
	addAsks(facts.asks.Gone, true, true)
	addAsks(facts.asks.NonBlocking, false, false)

	for _, task := range tasks {
		turn, ok := turns[task.ID]
		if !ok || turn.Owner != domain.LadoTurnDeveloper || turn.Reason == domain.LadoTurnAskOpen {
			continue
		}
		item := Item{
			Kind: domain.LadoMyTurnAttention, Ref: string(task.ID), ProjectID: project.ID, ProjectName: project.Name,
			TaskID: task.ID, Issue: issueNumber(task.IssueRef), Title: task.Issue.Title, Turn: turn,
			WaitingSince: task.UpdatedAt, Blocking: true,
		}
		execution, hasExecution := task.CurrentExecution()
		db := facts.dbChanges[task.ID]
		switch {
		case db.State != "" && turn.Reason == string(db.State):
			session := cmp.Or(db.SessionID, execution.SessionID)
			item.Kind, item.Ref, item.SessionID = domain.LadoMyTurnDBChange, string(session), session
			if at, ok := dbTimes[session]; ok {
				item.WaitingSince = at
			}
		case turn.Unblock == domain.LadoUnblockApprovePlan && task.Plan.Latest.ID != "":
			if bundled[task.ID] {
				continue
			}
			item.Kind, item.Ref = domain.LadoMyTurnPlanApproval, string(task.Plan.Latest.ID)
			item.WaitingSince = task.Plan.Latest.CreatedAt
		case turn.Unblock == domain.LadoUnblockApproveIntegration && hasExecution:
			item.Kind, item.Ref, item.SessionID = domain.LadoMyTurnIntegrationApproval, string(execution.SessionID), execution.SessionID
			if at, ok := verified[execution.SessionID]; ok {
				item.WaitingSince = at
			}
		case turn.Unblock == domain.LadoUnblockMerge && hasExecution:
			item.Kind, item.Ref, item.SessionID = domain.LadoMyTurnMergeRow, string(execution.SessionID), execution.SessionID
		default:
			if hasExecution {
				item.SessionID = execution.SessionID
			}
		}
		items = append(items, item)
	}
	return items, nil
}

func issueNumber(ref domain.IssueID) int {
	id, err := domain.ParseLadoIssueRef(ref)
	if err != nil {
		return 0
	}
	return domain.LadoIssueNumber(id)
}

// HandledInput is a handled record the app sends after a decision it made
// from the list.
type HandledInput struct {
	ProjectID domain.ProjectID
	Kind      domain.LadoMyTurnKind
	Ref       string
	SessionID domain.SessionID
}

// maxHandledRef caps ref and sessionId.
const maxHandledRef = 200

// Handled records that the developer made the decision in.Ref names from the
// list. It refuses a kind without a decision record, a project without LADO
// mode and an empty or long ref or session with 400, a decision it cannot
// find in the project with 404, writing nothing either way. A decision
// already recorded is not recorded again.
func (s *Service) Handled(ctx context.Context, in HandledInput) error {
	if _, ok := domain.LadoMyTurnSubjectKind(in.Kind); !ok {
		return apierr.Invalid(domain.LadoMyTurnInvalid, "kind must be plan_approval, plan_bundle, integration_approval, ask or db_change.", nil)
	}
	if in.ProjectID == "" {
		return apierr.Invalid(domain.LadoMyTurnInvalid, "projectId is required.", nil)
	}
	if in.Ref == "" || len(in.Ref) > maxHandledRef {
		return apierr.Invalid(domain.LadoMyTurnInvalid, "ref is required and holds at most 200 bytes.", nil)
	}
	if len(in.SessionID) > maxHandledRef || (in.Kind == domain.LadoMyTurnAsk && in.SessionID == "") {
		return apierr.Invalid(domain.LadoMyTurnInvalid, "sessionId is required for an ask and holds at most 200 bytes.", nil)
	}
	settings, err := s.deps.Store.LadoProjectSettings(ctx, in.ProjectID)
	if err != nil {
		return errors.Errorf("read the project settings: %w", err)
	}
	if !settings.LadoMode {
		return apierr.Invalid(domain.LadoMyTurnInvalid, "The project does not have LADO mode on.", nil)
	}
	found, err := s.deps.Store.RecordLadoMyTurnHandled(ctx, domain.LadoMyTurnHandled{
		ProjectID: in.ProjectID, Kind: in.Kind, Ref: in.Ref, SessionID: in.SessionID,
	}, s.deps.Now())
	if err != nil {
		return err
	}
	if !found {
		return apierr.NotFound(domain.LadoMyTurnNotFound, "No such decision in the project.")
	}
	return nil
}
