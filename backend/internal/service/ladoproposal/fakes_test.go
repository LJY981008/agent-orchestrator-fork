package ladoproposal

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// fakeStore keeps everything in memory, as the sqlite store would.
type fakeStore struct {
	mu        sync.Mutex
	settings  *domain.LadoRuleProposalSettings
	proposals []domain.LadoRuleProposal
	runs      []domain.LadoRuleProposalRun
	hits      map[domain.LadoRuleID]domain.LadoRuleHit
	materials map[domain.ProjectID]domain.LadoRuleMaterials
	messages  map[domain.ProjectID][]domain.LadoRuleConversationMessage
	audits    []domain.LadoAuditEvent
	nextID    int
	// insertErr, when set, may refuse an insert before the store checks it.
	insertErr func(p domain.LadoRuleProposal) error
	// transitionErr, when set, may refuse a transition before the store
	// checks it, as a write that failed would.
	transitionErr func(t domain.LadoRuleProposalTransition) error
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		hits:      map[domain.LadoRuleID]domain.LadoRuleHit{},
		materials: map[domain.ProjectID]domain.LadoRuleMaterials{},
		messages:  map[domain.ProjectID][]domain.LadoRuleConversationMessage{},
	}
}

func (f *fakeStore) id(prefix string) string {
	f.nextID++
	return fmt.Sprintf("%s-%d", prefix, f.nextID)
}

func (f *fakeStore) LadoRuleProposalSettings(context.Context) (domain.LadoRuleProposalSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.settings == nil {
		return domain.DefaultLadoRuleProposalSettings(), nil
	}
	return *f.settings, nil
}

func (f *fakeStore) SetLadoRuleProposalSettings(_ context.Context, settings domain.LadoRuleProposalSettings, _ time.Time) (domain.LadoRuleProposalSettings, error) {
	if err := settings.Validate(); err != nil {
		return domain.LadoRuleProposalSettings{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if settings.EnabledAt == nil && f.settings != nil {
		settings.EnabledAt = f.settings.EnabledAt
	}
	f.settings = &settings
	return settings, nil
}

func (f *fakeStore) InsertLadoRuleProposal(_ context.Context, p domain.LadoRuleProposal, audit domain.LadoAuditEvent) (domain.LadoRuleProposal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.insertErr != nil {
		if err := f.insertErr(p); err != nil {
			return domain.LadoRuleProposal{}, err
		}
	}
	if p.ID == "" {
		p.ID = domain.LadoRuleProposalID(f.id("prop"))
	}
	if p.State == "" {
		p.State = domain.LadoRuleProposalPending
	}
	if p.Enforcement == "" && p.Kind != domain.LadoRuleProposalIssue {
		p.Enforcement = domain.LadoEnforcementPrompt
	}
	if p.CreatedAt.IsZero() {
		p.CreatedAt = audit.At
	}
	if err := p.Validate(); err != nil {
		return domain.LadoRuleProposal{}, err
	}
	if p.HoldsKey() {
		for _, have := range f.proposals {
			if have.ProjectID == p.ProjectID && have.Key == p.Key && have.HoldsKey() {
				return domain.LadoRuleProposal{}, fmt.Errorf("%w: %s", domain.ErrLadoRuleProposalDuplicateKey, p.Key)
			}
		}
	}
	f.proposals = append(f.proposals, p)
	audit.Action, audit.SubjectKind, audit.SubjectID = domain.LadoAuditRuleProposalCreated, domain.LadoAuditSubjectRuleProposal, string(p.ID)
	f.audits = append(f.audits, audit)
	return p, nil
}

func (f *fakeStore) LadoRuleProposal(_ context.Context, id domain.LadoRuleProposalID) (domain.LadoRuleProposal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.proposals {
		if p.ID == id {
			return p, nil
		}
	}
	return domain.LadoRuleProposal{}, fmt.Errorf("%w: %s", domain.ErrLadoRuleProposalNotFound, id)
}

func (f *fakeStore) ListLadoRuleProposals(_ context.Context, filter domain.LadoRuleProposalFilter) ([]domain.LadoRuleProposal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoRuleProposal
	for i := len(f.proposals) - 1; i >= 0; i-- {
		p := f.proposals[i]
		if (filter.State == "" || p.State == filter.State) && (filter.ProjectID == "" || p.ProjectID == filter.ProjectID) {
			out = append(out, p)
		}
	}
	// The store's limit, so a check that misses old proposals fails here too.
	if limit := filter.Limit; !filter.All {
		if limit <= 0 || limit > domain.LadoRuleProposalListMax {
			limit = domain.LadoRuleProposalListMax
		}
		out = out[:min(limit, len(out))]
	}
	return out, nil
}

func (f *fakeStore) TransitionLadoRuleProposal(_ context.Context, t domain.LadoRuleProposalTransition) (domain.LadoRuleProposal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.transitionErr != nil {
		if err := f.transitionErr(t); err != nil {
			return domain.LadoRuleProposal{}, err
		}
	}
	for i, p := range f.proposals {
		if p.ID != t.ID {
			continue
		}
		if p.State != domain.LadoRuleProposalPending {
			return domain.LadoRuleProposal{}, fmt.Errorf("%w: %s is %s", domain.ErrLadoRuleProposalDecided, t.ID, p.State)
		}
		at := t.At
		p.State, p.DecidedAt, p.DecidedActor, p.DecisionReason, p.RuleID = t.To, &at, t.Actor, t.Reason, t.RuleID
		f.proposals[i] = p
		f.audits = append(f.audits, domain.LadoAuditEvent{At: t.At, Actor: t.Actor, Action: "rule_proposal." + string(t.To),
			SubjectKind: domain.LadoAuditSubjectRuleProposal, SubjectID: string(t.ID), Payload: t.Payload})
		return p, nil
	}
	return domain.LadoRuleProposal{}, fmt.Errorf("%w: %s", domain.ErrLadoRuleProposalNotFound, t.ID)
}

func (f *fakeStore) StartLadoRuleProposalRun(_ context.Context, run domain.LadoRuleProposalRun) (domain.LadoRuleProposalRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if run.ID == "" {
		run.ID = domain.LadoRuleProposalRunID(f.id("run"))
	}
	run.State = domain.LadoRuleRunRunning
	run.Refuted = []domain.LadoRuleRefutedCandidate{}
	f.runs = append(f.runs, run)
	return run, nil
}

func (f *fakeStore) FinishLadoRuleProposalRun(_ context.Context, run domain.LadoRuleProposalRun) (domain.LadoRuleProposalRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, have := range f.runs {
		if have.ID != run.ID {
			continue
		}
		if have.State != domain.LadoRuleRunRunning {
			return domain.LadoRuleProposalRun{}, fmt.Errorf("run %s is not running", run.ID)
		}
		if run.Refuted == nil {
			run.Refuted = []domain.LadoRuleRefutedCandidate{}
		}
		f.runs[i] = run
		return run, nil
	}
	return domain.LadoRuleProposalRun{}, fmt.Errorf("run %s not found", run.ID)
}

func (f *fakeStore) LadoRuleProposalRun(_ context.Context, id domain.LadoRuleProposalRunID) (domain.LadoRuleProposalRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, run := range f.runs {
		if run.ID == id {
			return run, nil
		}
	}
	return domain.LadoRuleProposalRun{}, fmt.Errorf("run %s not found", id)
}

func (f *fakeStore) ListLadoRuleProposalRuns(_ context.Context, projectID domain.ProjectID, limit int) ([]domain.LadoRuleProposalRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoRuleProposalRun
	for i := len(f.runs) - 1; i >= 0; i-- {
		if projectID == "" || f.runs[i].ProjectID == projectID {
			out = append(out, f.runs[i])
		}
		if limit > 0 && len(out) == limit {
			break
		}
	}
	return out, nil
}

func (f *fakeStore) LastJudgedLadoRuleProposalRun(_ context.Context, projectID domain.ProjectID) (domain.LadoRuleProposalRun, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.runs) - 1; i >= 0; i-- {
		run := f.runs[i]
		if run.ProjectID == projectID && run.State.Judged() && run.SignalsSHA256 != "" {
			return run, true, nil
		}
	}
	return domain.LadoRuleProposalRun{}, false, nil
}

func (f *fakeStore) RunningLadoRuleProposalRun(context.Context) (domain.LadoRuleProposalRun, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.runs) - 1; i >= 0; i-- {
		if f.runs[i].State == domain.LadoRuleRunRunning {
			return f.runs[i], true, nil
		}
	}
	return domain.LadoRuleProposalRun{}, false, nil
}

func (f *fakeStore) CountLadoRuleProposalRunsSince(_ context.Context, since time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, run := range f.runs {
		if !run.StartedAt.Before(since) && run.Calls > 0 {
			n++
		}
	}
	return n, nil
}

func (f *fakeStore) FailInterruptedLadoRuleProposalRuns(_ context.Context, at time.Time) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var n int64
	for i, run := range f.runs {
		if run.State == domain.LadoRuleRunRunning {
			run.State, run.Reason, run.FinishedAt = domain.LadoRuleRunFailed, domain.LadoRuleRunReasonInterrupted, &at
			f.runs[i] = run
			n++
		}
	}
	return n, nil
}

func (f *fakeStore) RecordLadoRuleProposalHits(_ context.Context, rules []domain.LadoRuleID, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := slices.Clone(rules)
	slices.Sort(ids)
	for _, id := range slices.Compact(ids) {
		hit := f.hits[id]
		hit.RuleID, hit.HitCount = id, hit.HitCount+1
		if at.After(hit.LastHitAt) {
			hit.LastHitAt = at
		}
		f.hits[id] = hit
	}
	return nil
}

func (f *fakeStore) LadoRuleProposalHits(context.Context) (map[domain.LadoRuleID]domain.LadoRuleHit, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[domain.LadoRuleID]domain.LadoRuleHit, len(f.hits))
	for id, hit := range f.hits {
		out[id] = hit
	}
	return out, nil
}

func (f *fakeStore) LadoRuleProposalMaterials(_ context.Context, projectID domain.ProjectID, _ time.Time) (domain.LadoRuleMaterials, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.materials[projectID], nil
}

func (f *fakeStore) ListLadoRuleConversationMessages(_ context.Context, projectID domain.ProjectID, since time.Time) ([]domain.LadoRuleConversationMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoRuleConversationMessage
	for _, m := range f.messages[projectID] {
		if !m.CreatedAt.Before(since) {
			out = append(out, m)
		}
	}
	slices.SortStableFunc(out, func(a, b domain.LadoRuleConversationMessage) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, nil
}

// index finds a proposal; the caller holds the lock.
func (f *fakeStore) index(id domain.LadoRuleProposalID) int {
	return slices.IndexFunc(f.proposals, func(p domain.LadoRuleProposal) bool { return p.ID == id })
}

func (f *fakeStore) DecideLadoRuleProposalFiling(_ context.Context, d domain.LadoRuleProposalFilingDecision) (bool, error) {
	if !d.From.Valid() || !d.To.Valid() || !domain.ValidLadoRuleFilingState(d.FromFiling) || !domain.ValidLadoRuleFilingState(d.Filing) ||
		(d.To == domain.LadoRuleProposalPending && d.Filing != domain.LadoRuleFilingNone) || d.At.IsZero() || d.Actor == "" {
		return false, fmt.Errorf("decide filing: bad decision %+v", d)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.index(d.ID)
	if i < 0 {
		return false, nil
	}
	p := f.proposals[i]
	if p.Kind != domain.LadoRuleProposalIssue || p.State != d.From || p.FilingState != d.FromFiling {
		return false, nil
	}
	p.State, p.FilingState = d.To, d.Filing
	p.DecidedAt, p.DecidedActor, p.DecisionReason = nil, "", ""
	action := domain.LadoAuditRuleProposalReopened
	if d.To != domain.LadoRuleProposalPending {
		at := d.At
		p.DecidedAt, p.DecidedActor, p.DecisionReason = &at, d.Actor, d.Reason
		action = "rule_proposal." + string(d.To)
	}
	f.proposals[i] = p
	f.audits = append(f.audits, domain.LadoAuditEvent{At: d.At, Actor: d.Actor, Action: action,
		SubjectKind: domain.LadoAuditSubjectRuleProposal, SubjectID: string(d.ID)})
	return true, nil
}

func (f *fakeStore) SetLadoRuleProposalFiling(_ context.Context, id domain.LadoRuleProposalID, from, to string, task domain.LadoTaskID, issueRef string) (bool, error) {
	if !domain.ValidLadoRuleFilingState(from) || !domain.ValidLadoRuleFilingState(to) || to == domain.LadoRuleFilingNone {
		return false, fmt.Errorf("set filing: bad filing state %q or %q", from, to)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.index(id)
	if i < 0 {
		return false, nil
	}
	p := f.proposals[i]
	if p.Kind != domain.LadoRuleProposalIssue || p.State != domain.LadoRuleProposalApproved || p.FilingState != from {
		return false, nil
	}
	p.FilingState, p.TaskID, p.IssueRef = to, task, issueRef
	f.proposals[i] = p
	return true, nil
}

func (f *fakeStore) SetLadoRuleProposalPlan(_ context.Context, id domain.LadoRuleProposalID, requestedAt time.Time, attempts int, planError string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.index(id)
	if i < 0 {
		return fmt.Errorf("%w: %s", domain.ErrLadoRuleProposalNotFound, id)
	}
	p := f.proposals[i]
	p.PlanRequestedAt = nil
	if !requestedAt.IsZero() {
		p.PlanRequestedAt = &requestedAt
	}
	p.PlanAttempts, p.PlanError = attempts, planError
	f.proposals[i] = p
	return nil
}

func (f *fakeStore) InterruptLadoRuleProposalFilings(context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for i, p := range f.proposals {
		if p.Kind == domain.LadoRuleProposalIssue && p.State == domain.LadoRuleProposalApproved && p.FilingState == domain.LadoRuleFilingFiling {
			f.proposals[i].FilingState = domain.LadoRuleFilingInterrupted
			n++
		}
	}
	return n, nil
}

func (f *fakeStore) CloseLadoRuleProposalIssue(_ context.Context, id domain.LadoRuleProposalID, at time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.index(id)
	if i < 0 {
		return false, nil
	}
	p := f.proposals[i]
	if p.Kind != domain.LadoRuleProposalIssue || p.State != domain.LadoRuleProposalApproved || p.ClosedAt != nil {
		return false, nil
	}
	p.ClosedAt = &at
	f.proposals[i] = p
	f.audits = append(f.audits, domain.LadoAuditEvent{At: at, Actor: "lado", Action: domain.LadoAuditRuleProposalClosed,
		SubjectKind: domain.LadoAuditSubjectRuleProposal, SubjectID: string(id)})
	return true, nil
}

func (f *fakeStore) ReplaceLadoRuleProposal(ctx context.Context, oldID domain.LadoRuleProposalID, reason string, next *domain.LadoRuleProposal, audit domain.LadoAuditEvent) (domain.LadoRuleProposal, error) {
	switch reason {
	case domain.LadoRuleSupersededReplaced, domain.LadoRuleSupersededRefuted, domain.LadoRuleSupersededRejudgeUnanswered:
	default:
		return domain.LadoRuleProposal{}, fmt.Errorf("%w: unknown superseded reason %q", domain.ErrLadoRuleProposalInvalid, reason)
	}
	f.mu.Lock()
	i := f.index(oldID)
	if i < 0 {
		f.mu.Unlock()
		return domain.LadoRuleProposal{}, fmt.Errorf("%w: %s", domain.ErrLadoRuleProposalNotFound, oldID)
	}
	old := f.proposals[i]
	if old.State != domain.LadoRuleProposalPending {
		f.mu.Unlock()
		return domain.LadoRuleProposal{}, fmt.Errorf("%w: %s is %s", domain.ErrLadoRuleProposalDecided, oldID, old.State)
	}
	closed := old
	at := audit.At
	closed.State, closed.DecidedAt, closed.DecidedActor, closed.DecisionReason = domain.LadoRuleProposalSuperseded, &at, "lado", reason
	f.proposals[i] = closed
	audits := len(f.audits)
	f.audits = append(f.audits, domain.LadoAuditEvent{At: at, Actor: "lado", Action: domain.LadoAuditRuleProposalSuperseded,
		SubjectKind: domain.LadoAuditSubjectRuleProposal, SubjectID: string(oldID), Payload: audit.Payload})
	f.mu.Unlock()
	if next == nil {
		return closed, nil
	}
	stored, err := f.InsertLadoRuleProposal(ctx, *next, audit)
	if err != nil {
		f.mu.Lock()
		f.proposals[i], f.audits = old, f.audits[:audits]
		f.mu.Unlock()
		return domain.LadoRuleProposal{}, err
	}
	return stored, nil
}

func (f *fakeStore) CountLadoRuleRejudgeAttempt(_ context.Context, ids []domain.LadoRuleProposalID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, p := range f.proposals {
		if p.State == domain.LadoRuleProposalPending && slices.Contains(ids, p.ID) {
			f.proposals[i].RejudgeAttempts++
		}
	}
	return nil
}

// fakeNotices keeps the orchestrator's notices in memory, once per key.
type fakeNotices struct {
	mu      sync.Mutex
	notices []domain.LadoOrchestratorNotice
}

func (f *fakeNotices) AddLadoOrchestratorNotice(_ context.Context, n domain.LadoOrchestratorNotice) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, have := range f.notices {
		if have.Key == n.Key {
			return false, nil
		}
	}
	if n.CreatedAt.IsZero() {
		n.CreatedAt = n.OccurredAt
	}
	n.ID = int64(len(f.notices) + 1)
	f.notices = append(f.notices, n)
	return true, nil
}

func (f *fakeNotices) ListLadoOrchestratorNotices(_ context.Context, projectID domain.ProjectID) ([]domain.LadoOrchestratorNotice, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoOrchestratorNotice
	for _, n := range f.notices {
		if n.ProjectID == projectID {
			out = append(out, n)
		}
	}
	return out, nil
}

// fakeTasks files issues and asks for plans in memory, as the task service
// would.
type fakeTasks struct {
	mu      sync.Mutex
	tasks   map[domain.LadoTaskID]domain.LadoTask
	creates []domain.LadoRuleIssueInput
	plans   []ladotask.PlanRequestInput
	// createErr and planErr, when set, may refuse a create or a plan request.
	createErr func(in domain.LadoRuleIssueInput) error
	planErr   func(in ladotask.PlanRequestInput) error
}

func newFakeTasks() *fakeTasks {
	return &fakeTasks{tasks: map[domain.LadoTaskID]domain.LadoTask{}}
}

func (f *fakeTasks) CreateFromRuleProposal(_ context.Context, in domain.LadoRuleIssueInput) (domain.LadoTask, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.creates = append(f.creates, in)
	if f.createErr != nil {
		if err := f.createErr(in); err != nil {
			return domain.LadoTask{}, err
		}
	}
	n := len(f.tasks) + 1
	task := domain.LadoTask{
		ID:        domain.LadoTaskID(fmt.Sprintf("task-%d", n)),
		ProjectID: in.ProjectID,
		IssueRef:  domain.IssueID(fmt.Sprintf("github:acme/app#%d", n)),
	}
	f.tasks[task.ID] = task
	return task, nil
}

func (f *fakeTasks) RequestPlan(_ context.Context, in ladotask.PlanRequestInput) (domain.LadoPlanRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.plans = append(f.plans, in)
	if f.planErr != nil {
		if err := f.planErr(in); err != nil {
			return domain.LadoPlanRequest{}, err
		}
	}
	return domain.LadoPlanRequest{ID: domain.LadoPlanRequestID(fmt.Sprintf("plan-%d", len(f.plans))), TaskID: in.TaskID}, nil
}

func (f *fakeTasks) Get(_ context.Context, id domain.LadoTaskID) (domain.LadoTask, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	task, ok := f.tasks[id]
	if !ok {
		return domain.LadoTask{}, apierr.NotFound("LADO_TASK_NOT_FOUND", "Unknown task")
	}
	return task, nil
}

// stored returns the proposals in the order they were stored.
func (f *fakeStore) stored() []domain.LadoRuleProposal {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.proposals)
}

// fakeRules keeps rules in memory, as the rule service would.
type fakeRules struct {
	mu        sync.Mutex
	rules     []domain.LadoRule
	versions  map[domain.LadoRuleID][]domain.LadoRuleVersion
	proposals map[domain.LadoRuleID]string
	creates   []ladopolicy.CreateInput
	updates   []ladopolicy.UpdateInput
	// projects are the LADO projects a global change reaches; a project
	// change reaches its project. Each reached project has one task.
	projects []domain.ProjectID
	// createErr, when set, may refuse a new rule after the check for an
	// existing RuleID, as the real service's content and scope checks do.
	createErr func(in ladopolicy.CreateInput) error
}

func newFakeRules(rules ...domain.LadoRule) *fakeRules {
	return &fakeRules{rules: rules, versions: map[domain.LadoRuleID][]domain.LadoRuleVersion{}, proposals: map[domain.LadoRuleID]string{}}
}

// impact is what a change in the scope reaches.
func (f *fakeRules) impact(scope domain.LadoRuleScope, scopeID string) ladopolicy.Impact {
	projects := f.projects
	if scope != domain.LadoScopeGlobal {
		projects = []domain.ProjectID{domain.ProjectID(scopeID)}
	}
	impact := ladopolicy.Impact{Projects: []ladopolicy.ImpactProject{}, Tasks: []ladopolicy.ImpactTask{}}
	for _, p := range projects {
		impact.Projects = append(impact.Projects, ladopolicy.ImpactProject{ID: p, Name: "name of " + string(p)})
		impact.Tasks = append(impact.Tasks, ladopolicy.ImpactTask{ID: domain.LadoTaskID("task-of-" + p), ProjectID: p, Title: "title"})
	}
	return impact
}

// get returns a rule as it is now.
func (f *fakeRules) get(id domain.LadoRuleID) (domain.LadoRule, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, rule := range f.rules {
		if rule.ID == id {
			return rule, true
		}
	}
	return domain.LadoRule{}, false
}

// put replaces a rule, as a change outside the proposals would.
func (f *fakeRules) put(rule domain.LadoRule) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.rules {
		if f.rules[i].ID == rule.ID {
			f.rules[i] = rule
			return
		}
	}
	f.rules = append(f.rules, rule)
}

func (f *fakeRules) List(_ context.Context, includeArchived bool) ([]ladopolicy.RuleView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []ladopolicy.RuleView
	for _, rule := range f.rules {
		if includeArchived || rule.ArchivedAt.IsZero() {
			out = append(out, ladopolicy.RuleView{Rule: rule})
		}
	}
	return out, nil
}

func (f *fakeRules) Rule(_ context.Context, id domain.LadoRuleID) (ladopolicy.RuleView, []domain.LadoRuleVersion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, rule := range f.rules {
		if rule.ID == id {
			versions := f.versions[id]
			if versions == nil {
				versions = []domain.LadoRuleVersion{rule.Version}
			}
			return ladopolicy.RuleView{Rule: rule}, versions, nil
		}
	}
	return ladopolicy.RuleView{}, nil, fmt.Errorf("rule %s not found", id)
}

func (f *fakeRules) Create(_ context.Context, in ladopolicy.CreateInput) (ladopolicy.ChangeResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.creates = append(f.creates, in)
	for _, rule := range f.rules {
		if in.RuleID != "" && rule.ID == in.RuleID {
			return ladopolicy.ChangeResult{Rule: ladopolicy.RuleView{Rule: rule}, Applied: !in.DryRun}, nil
		}
	}
	if f.createErr != nil {
		if err := f.createErr(in); err != nil {
			return ladopolicy.ChangeResult{}, err
		}
	}
	rule := domain.LadoRule{
		ID:     in.RuleID,
		Global: domain.LadoBindingOff,
		Version: domain.LadoRuleVersion{Number: 1, Content: domain.LadoRuleContent{
			Name: in.Name, Category: in.Category, Instruction: in.Instruction,
			Enforcement: []domain.LadoEnforcement{domain.LadoEnforcementPrompt},
		}},
	}
	if rule.ID == "" {
		rule.ID = domain.LadoRuleID(fmt.Sprintf("lado-rule-%d", len(f.rules)+1))
	}
	if in.Scope == domain.LadoScopeGlobal {
		if in.On {
			rule.Global = domain.LadoBindingOn
		}
	} else {
		rule.Overrides = []domain.LadoRuleBinding{{RuleID: rule.ID, Scope: in.Scope, ScopeID: in.ScopeID, State: domain.LadoBindingForceOn}}
	}
	impact := f.impact(in.Scope, in.ScopeID)
	if in.DryRun {
		return ladopolicy.ChangeResult{Rule: ladopolicy.RuleView{Rule: rule}, Impact: impact}, nil
	}
	f.rules = append(f.rules, rule)
	f.proposals[rule.ID] = in.ProposalID
	return ladopolicy.ChangeResult{Rule: ladopolicy.RuleView{Rule: rule}, Impact: impact, Applied: true}, nil
}

func (f *fakeRules) Update(_ context.Context, id domain.LadoRuleID, in ladopolicy.UpdateInput) (ladopolicy.ChangeResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updates = append(f.updates, in)
	for i, rule := range f.rules {
		if rule.ID != id {
			continue
		}
		if in.BaseVersion != rule.Version.Number {
			return ladopolicy.ChangeResult{}, fmt.Errorf("rule %s changed", id)
		}
		if in.Archived != nil && *in.Archived {
			rule.ArchivedAt = time.Unix(1, 0).UTC()
		}
		impact := f.impact(domain.LadoScopeGlobal, "")
		if in.DryRun {
			return ladopolicy.ChangeResult{Rule: ladopolicy.RuleView{Rule: rule}, Impact: impact}, nil
		}
		f.rules[i] = rule
		f.proposals[id] = in.ProposalID
		return ladopolicy.ChangeResult{Rule: ladopolicy.RuleView{Rule: rule}, Impact: impact, Applied: true}, nil
	}
	return ladopolicy.ChangeResult{}, fmt.Errorf("rule %s not found", id)
}

func (f *fakeRules) LastProposalID(_ context.Context, id domain.LadoRuleID) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.proposals[id], nil
}

// fakeRunner answers each call with reply, and records the prompts.
type fakeRunner struct {
	mu      sync.Mutex
	prompts []string
	systems []string
	models  []string
	reply   func(call int, prompt string) (string, error)
}

func (f *fakeRunner) RunLadoBackgroundTask(_ context.Context, _ domain.AgentHarness, model string, _ domain.ProjectID, systemPrompt, prompt string) (string, error) {
	f.mu.Lock()
	f.prompts = append(f.prompts, prompt)
	f.systems = append(f.systems, systemPrompt)
	f.models = append(f.models, model)
	call := len(f.prompts)
	reply := f.reply
	f.mu.Unlock()
	if reply == nil {
		return "", fmt.Errorf("no reply scripted for call %d", call)
	}
	return reply(call, prompt)
}

func (f *fakeRunner) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.prompts)
}

func (f *fakeRunner) prompt(call int) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.prompts[call-1]
}

// fakeAgents gives every stage one agent.
type fakeAgents struct {
	harness domain.AgentHarness
	model   string
}

func (f fakeAgents) StageAgent(context.Context, domain.ProjectID, domain.LadoStage) (domain.AgentHarness, ports.AgentConfig, error) {
	return f.harness, ports.AgentConfig{Model: f.model}, nil
}

// fixture is a Service over fakes, at a fixed time.
type fixture struct {
	svc     *Service
	store   *fakeStore
	rules   *fakeRules
	runner  *fakeRunner
	notices *fakeNotices
	tasks   *fakeTasks
	now     time.Time
}

func newFixture(t *testing.T, rules ...domain.LadoRule) *fixture {
	t.Helper()
	f := &fixture{
		store:   newFakeStore(),
		rules:   newFakeRules(rules...),
		runner:  &fakeRunner{},
		notices: &fakeNotices{},
		tasks:   newFakeTasks(),
		now:     time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC),
	}
	f.svc = New(Deps{
		Store:   f.store,
		Rules:   f.rules,
		Runner:  f.runner,
		Agent:   fakeAgents{harness: domain.HarnessClaudeCode, model: "plan-model"},
		Notices: f.notices,
		Tasks:   f.tasks,
		Projects: func(context.Context) ([]domain.ProjectID, error) {
			return []domain.ProjectID{testProject}, nil
		},
		Clock: func() time.Time { return f.now },
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return f
}

const testProject domain.ProjectID = "proj-1"

// Material builders.

func prURL(n int) string { return fmt.Sprintf("https://github.com/acme/app/pull/%d", n) }

func materialPR(n int, task domain.LadoTaskID) domain.LadoRuleMaterialPR {
	return domain.LadoRuleMaterialPR{PRURL: prURL(n), TaskID: task, ProjectID: testProject,
		LastVerifiedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
}

func inlineComment(pr int, task domain.LadoTaskID, id, file, body string) domain.LadoRuleMaterialComment {
	return domain.LadoRuleMaterialComment{PRURL: prURL(pr), TaskID: task, CommentID: id, ThreadID: "thread-" + id,
		Author: "reviewer", File: file, Line: 10, Body: body, URL: prURL(pr) + "#discussion_" + id,
		CreatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
}

func commandFailure(t *testing.T, pr int, task domain.LadoTaskID, command string) domain.LadoRuleMaterialFailure {
	t.Helper()
	exit := 1
	item, err := domain.NewLadoVerifyItem(domain.LadoVerifyCommands, domain.LadoVerifyFail, domain.LadoCodeCommandsFailed,
		domain.LadoCommandsDetails{Runs: []domain.LadoVerifyCommandRun{
			{Name: "build", Status: string(domain.LadoCheckRunPassed)},
			{Name: command, Status: string(domain.LadoCheckRunFailed), ExitCode: &exit},
		}})
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.LadoVerification{PRURL: prURL(pr), HeadSHA: "abc", Items: []domain.LadoVerifyItem{item}}.Content()
	if err != nil {
		t.Fatal(err)
	}
	return domain.LadoRuleMaterialFailure{PRURL: prURL(pr), TaskID: task, HeadSHA: "abc", Content: content,
		ComputedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
}

func reviewKey(pr int, id string) string { return domain.LadoRuleReviewSignalKey(prURL(pr), id) }

func verifyKey(pr int, command string) string {
	return domain.LadoRuleVerifySignalKey(prURL(pr), domain.LadoVerifyCommands, command)
}

// Reply builders.

func draftReply(t *testing.T, candidates ...domain.LadoRuleCandidate) string {
	t.Helper()
	data, err := json.Marshal(draftOutput{Candidates: candidates, Hits: []draftHit{}})
	if err != nil {
		t.Fatal(err)
	}
	return "Here are the drafts.\n```json\n" + string(data) + "\n```\n"
}

func verdictsReply(t *testing.T, verdicts ...critiqueVerdict) string {
	t.Helper()
	data, err := json.Marshal(critiqueOutput{Verdicts: verdicts})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// holdAll answers every critique with hold for each key the prompt holds.
func holdAll(t *testing.T, keys ...string) func(string) string {
	return func(string) string {
		var verdicts []critiqueVerdict
		for _, key := range keys {
			verdicts = append(verdicts, critiqueVerdict{Key: key, Verdict: domain.LadoRuleVerdictHold, Reason: "holds"})
		}
		return verdictsReply(t, verdicts...)
	}
}

// script answers the draft call with draft and each critique call with
// critique(prompt).
func script(draft string, critique func(prompt string) string) func(int, string) (string, error) {
	return func(call int, prompt string) (string, error) {
		if call == 1 {
			return draft, nil
		}
		return critique(prompt), nil
	}
}

func lensOf(prompt string) domain.LadoRuleCritiqueLens {
	for _, lens := range domain.LadoRuleCritiqueLenses() {
		if strings.Contains(prompt, "(lens: "+string(lens)+")") {
			return lens
		}
	}
	return ""
}
