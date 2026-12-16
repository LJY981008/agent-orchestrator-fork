package ladopolicy

// Change impact (docs/LJY-PRD/HARNESS.md §14): before LADO makes a rule or a
// local setup change, and instead of making it on a dry run, it compares what
// the rules and the setup give each LADO project and each approved task now
// with what they would give after the change.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// Impact is what a rule or a local setup change reaches.
type Impact struct {
	// Projects are the LADO projects whose rules change.
	Projects []ImpactProject
	// Tasks are the tasks whose approval matches the rules now and would
	// need a new one after the change.
	Tasks []ImpactTask
}

// ImpactProject is a LADO project a change reaches.
type ImpactProject struct {
	ID   domain.ProjectID
	Name string
}

// ImpactTask is an approved task a change would send back to review.
type ImpactTask struct {
	ID        domain.LadoTaskID
	ProjectID domain.ProjectID
	// Title is the issue's title as LADO last read it.
	Title    string
	IssueRef domain.IssueID
}

func noImpact() Impact {
	return Impact{Projects: []ImpactProject{}, Tasks: []ImpactTask{}}
}

// impact compares the rules before and after a rule change for every LADO
// project that is not archived, and for every live task of those projects
// whose valid approval is not dispatched yet and whose snapshot is what the
// rules give it now: a queued, dispatching, blocked or failed task, or one
// that needs review for another reason than the rules. A task whose rules
// changed already, whose issue closed, or whose approval's worker runs or ran
// (its execution keeps the snapshot) has nothing to lose. A task whose pinned
// plan or local setup cannot be read is left out and logged, so one missing
// pin does not stop rule changes. A non-nil memo reuses what an earlier
// dry run of the same request read under the same rules (issue #173).
func (s *Service) impact(ctx context.Context, before, after []domain.LadoRule, memo *ImpactMemo) (Impact, error) {
	// The local setup stays as it is. Its conflict checks read the ceiling,
	// but a rule change that moves the ceiling changes the snapshot anyway.
	return s.impactOf(ctx, before, func(_ context.Context, in Input) (Input, error) {
		in.Rules = after
		return in, nil
	}, memo)
}

// impactOf is impact for any change: after returns an input of the rules as
// the change would leave it. It reads what the rules give each project and
// each task that may lose its approval now, the base, from memo when it holds
// the base of these rules, then applies after to each of them.
func (s *Service) impactOf(ctx context.Context, rules []domain.LadoRule, after func(context.Context, Input) (Input, error), memo *ImpactMemo) (Impact, error) {
	base, err := memo.baseOf(ctx, s, rules)
	if err != nil {
		return Impact{}, err
	}
	return s.apply(ctx, base, after)
}

// impactBase is what the rules give now to what a change may reach: every
// LADO project that is not archived, and every live task of those projects
// whose approval the rules give its snapshot and which still waits for its
// worker. A change applied to it never writes to it, so one base serves many
// changes: after takes each input by value.
type impactBase struct {
	projects []baseProject
	tasks    []baseTask
}

// baseProject is a project's input under the rules now and its hash.
type baseProject struct {
	project ImpactProject
	in      Input
	sha256  string
}

// baseTask is a task that a change may send back to review: its input under
// the rules now, which give its approved snapshot.
type baseTask struct {
	task ImpactTask
	in   Input
	// revision is the approved plan revision, and snapshot the hash of the
	// approval's snapshot.
	revision domain.LadoPlanRevisionID
	snapshot string
}

// impactBase reads the base of rules.
//
// A task is left out before its input is read, which reads its pinned plan
// and its local setup, when mayAwaitDispatch says no: most live tasks ran or
// are running, and reading theirs made a rule proposal list take a minute
// (issue #173). That changes no impact: a task is reached only when its
// computed hash does not show RulesChanged and awaitsDispatch holds. The
// task's state reads Plan.PolicySHA256 only through RulesChanged, which is
// false for an empty hash, so the state of a task whose computed hash does
// not show RulesChanged is the state of its copy with the hash empty. A task
// whose copy does not await dispatch would therefore be left out after its
// input too. TestDispatchFilterIgnoresPolicyHash guards that the state reads
// the hash nowhere else. The check after the input stays as it was.
func (s *Service) impactBase(ctx context.Context, rules []domain.LadoRule) (impactBase, error) {
	var base impactBase
	ids, err := s.deps.Store.ListLadoModeProjectIDs(ctx)
	if err != nil {
		return impactBase{}, s.loadFailed(err)
	}
	projects := make(map[domain.ProjectID]projectScope, len(ids))
	for _, id := range ids {
		project, ok, err := s.deps.Projects.GetProject(ctx, string(id))
		if err != nil {
			return impactBase{}, s.loadFailed(err)
		}
		if !ok || !project.ArchivedAt.IsZero() {
			continue
		}
		scope, err := s.scopeOf(ctx, project)
		if err != nil {
			return impactBase{}, err
		}
		projects[id] = scope
		in, err := s.projectInput(ctx, rules, scope)
		if err != nil {
			return impactBase{}, err
		}
		base.projects = append(base.projects, baseProject{
			project: ImpactProject{ID: id, Name: projectName(project)},
			in:      in,
			sha256:  Resolve(in).SHA256,
		})
	}
	if len(projects) == 0 {
		return base, nil
	}
	tasks, err := s.deps.Store.ListLiveLadoTasks(ctx)
	if err != nil {
		return impactBase{}, s.loadFailed(err)
	}
	for _, task := range tasks {
		scope, ok := projects[task.ProjectID]
		if !ok || !task.Plan.ApprovalValid() || !mayAwaitDispatch(task) {
			continue
		}
		in, err := s.taskInput(ctx, rules, task, scope, task.Plan.Latest)
		if err != nil {
			s.warnOnce(ctx, "impact-input:"+string(task.ID)+":"+string(task.Plan.Latest.ID), err,
				"LADO left a task out of a change's impact: its pinned plan or local setup is unreadable", "task", task.ID, "err", err)
			continue
		}
		task.Plan.PolicySHA256 = Resolve(in).SHA256
		if task.Plan.RulesChanged() || !awaitsDispatch(task) {
			continue
		}
		base.tasks = append(base.tasks, baseTask{
			task:     ImpactTask{ID: task.ID, ProjectID: task.ProjectID, Title: task.Issue.Title, IssueRef: task.IssueRef},
			in:       in,
			revision: task.Plan.Latest.ID,
			snapshot: task.Plan.Snapshot.SHA256,
		})
	}
	return base, nil
}

// apply compares each input of base with what after makes of it. A project
// whose input after cannot make fails the impact; a task's is left out and
// logged.
func (s *Service) apply(ctx context.Context, base impactBase, after func(context.Context, Input) (Input, error)) (Impact, error) {
	impact := noImpact()
	for _, p := range base.projects {
		changed, err := after(ctx, p.in)
		if err != nil {
			return Impact{}, err
		}
		if Resolve(changed).SHA256 != p.sha256 {
			impact.Projects = append(impact.Projects, p.project)
		}
	}
	for _, t := range base.tasks {
		changed, err := after(ctx, t.in)
		if err != nil {
			s.warnOnce(ctx, "impact-after:"+string(t.task.ID)+":"+string(t.revision), err,
				"LADO left a task out of a change's impact: its local setup after the change is unreadable", "task", t.task.ID, "err", err)
			continue
		}
		if Resolve(changed).SHA256 == t.snapshot {
			continue
		}
		impact.Tasks = append(impact.Tasks, t.task)
	}
	return impact, nil
}

// ImpactMemo keeps the base of a change's impact for the dry runs of one
// request, such as the rule proposal list's two per proposal, so they read
// the projects and the tasks once. It holds the base of one set of rules: a
// dry run under other rules, as after a change made meanwhile, reads a new
// base. The rule service takes it for dry runs only; a change it makes reads
// the base afresh. A memo is for one Service and one request, which may use
// it from several goroutines; it keeps no error.
type ImpactMemo struct {
	mu   sync.Mutex
	svc  *Service
	key  string
	base *impactBase
}

// NewImpactMemo returns an empty memo.
func NewImpactMemo() *ImpactMemo {
	return &ImpactMemo{}
}

// baseOf returns the base of rules, which a nil memo, or one that cannot
// tell rules apart, reads every time.
func (m *ImpactMemo) baseOf(ctx context.Context, s *Service, rules []domain.LadoRule) (impactBase, error) {
	if m == nil {
		return s.impactBase(ctx, rules)
	}
	data, err := json.Marshal(rules)
	if err != nil {
		return s.impactBase(ctx, rules)
	}
	sum := sha256.Sum256(data)
	key := hex.EncodeToString(sum[:])
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.base != nil && m.svc == s && m.key == key {
		return *m.base, nil
	}
	base, err := s.impactBase(ctx, rules)
	if err != nil {
		return impactBase{}, err
	}
	m.svc, m.key, m.base = s, key, &base
	return base, nil
}

// mayAwaitDispatch is awaitsDispatch before the task's rules are resolved:
// it judges the task's copy without a policy hash, so it needs no input. A
// task it rejects is not in any impact (see impactBase).
func mayAwaitDispatch(task domain.LadoTask) bool {
	task.Plan.PolicySHA256 = ""
	return awaitsDispatch(task)
}

// warnOnce logs msg at Warn the first time for key in the service's life and
// at Debug after it, so a task whose pinned plan stays missing does not warn
// on every request. A failure of a cancelled or timed-out request, which says
// nothing of the task, logs at Debug and leaves the Warn for a real one.
func (s *Service) warnOnce(ctx context.Context, key string, err error, msg string, args ...any) {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		s.deps.Log.Debug(msg, args...)
		return
	}
	s.mu.Lock()
	first := !s.warned[key]
	s.warned[key] = true
	s.mu.Unlock()
	if first {
		s.deps.Log.Warn(msg, args...)
		return
	}
	s.deps.Log.Debug(msg, args...)
}

// awaitsDispatch reports whether the task's valid approval still waits for
// its worker: the task is not running, verified, integrated, done or closed,
// and no execution of this approval exists, such as one that failed.
func awaitsDispatch(task domain.LadoTask) bool {
	switch task.State() {
	case domain.LadoTaskQueued, domain.LadoTaskDispatching, domain.LadoTaskBlocked, domain.LadoTaskFailed, domain.LadoTaskReviewRequired:
	default:
		return false
	}
	return task.Execution.SessionID == "" || task.Execution.PlanApprovalID != task.Plan.Approval.ID
}
