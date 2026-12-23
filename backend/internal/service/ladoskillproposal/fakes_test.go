package ladoskillproposal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoknowledge"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoskill"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// The services the daemon passes satisfy the package's small interfaces.
var (
	_ Knowledge = (*ladoknowledge.Service)(nil)
	_ Notes     = (*ladoskill.Service)(nil)
	_ Tasks     = (*ladotask.Service)(nil)
	_ Agent     = (*ladotask.Service)(nil)
)

const testProject domain.ProjectID = "proj"

// queueFolder is the folder the merged tasks of the tests change.
const queueFolder = "backend/internal/service/ladoqueue"

var testStart = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// fakeClock is a clock a test moves.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// fakeStore keeps everything in memory with the store's compare-and-swap
// rules.
type fakeStore struct {
	mu           sync.Mutex
	settings     map[domain.ProjectID]domain.LadoSkillProposalSettings
	proposals    []domain.LadoSkillProposal
	runs         []domain.LadoSkillProposalRun
	projects     []domain.ProjectID
	execs        []domain.LadoMetricsExecution
	prs          []domain.LadoMetricsPR
	notes        []domain.LadoSkillNote
	tasks        map[domain.LadoTaskID]domain.LadoTask
	planRequests map[domain.LadoTaskID][]domain.LadoPlanRequest
	notices      []domain.LadoOrchestratorNotice
	// execLimit is the limit the last ListLadoMetricsExecutions asked for.
	execLimit int
	// children are a workspace project's child repositories.
	children []domain.WorkspaceRepoRecord
}

func (s *fakeStore) ListWorkspaceRepos(context.Context, string) ([]domain.WorkspaceRepoRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.children), nil
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		settings:     map[domain.ProjectID]domain.LadoSkillProposalSettings{},
		projects:     []domain.ProjectID{testProject},
		tasks:        map[domain.LadoTaskID]domain.LadoTask{},
		planRequests: map[domain.LadoTaskID][]domain.LadoPlanRequest{},
	}
}

func cloneProposal(p domain.LadoSkillProposal) domain.LadoSkillProposal {
	p.Outline = slices.Clone(p.Outline)
	p.Folders = slices.Clone(p.Folders)
	p.OtherRepos = slices.Clone(p.OtherRepos)
	p.Evidence = slices.Clone(p.Evidence)
	p.Signals = slices.Clone(p.Signals)
	return p
}

func (f *fakeStore) LadoSkillProposalSettings(_ context.Context, project domain.ProjectID) (domain.LadoSkillProposalSettings, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.settings[project]
	return s, ok, nil
}

func (f *fakeStore) PutLadoSkillProposalSettings(_ context.Context, s domain.LadoSkillProposalSettings) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.settings[s.ProjectID] = s
	return nil
}

func (f *fakeStore) CreateLadoSkillProposal(_ context.Context, p domain.LadoSkillProposal) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, q := range f.proposals {
		if q.ID == p.ID {
			return false, fmt.Errorf("duplicate id %s", p.ID)
		}
		if q.ProjectID == p.ProjectID && q.TargetKey == p.TargetKey && q.State == domain.LadoSkillProposalPending {
			return false, nil
		}
	}
	f.proposals = append(f.proposals, cloneProposal(p))
	return true, nil
}

func (f *fakeStore) LadoSkillProposal(_ context.Context, id domain.LadoSkillProposalID) (domain.LadoSkillProposal, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.proposals {
		if p.ID == id {
			return cloneProposal(p), true, nil
		}
	}
	return domain.LadoSkillProposal{}, false, nil
}

func (f *fakeStore) ListLadoSkillProposals(_ context.Context, project domain.ProjectID) ([]domain.LadoSkillProposal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoSkillProposal
	for _, p := range f.proposals {
		if p.ProjectID == project {
			out = append(out, cloneProposal(p))
		}
	}
	return out, nil
}

func (f *fakeStore) ListLadoSkillProposalsToFollow(context.Context) ([]domain.LadoSkillProposal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoSkillProposal
	for _, p := range f.proposals {
		if p.State != domain.LadoSkillProposalApproved || !p.PlanRequestedAt.IsZero() || p.PlanAttempts >= domain.LadoSkillProposalPlanAttemptsMax {
			continue
		}
		if p.FilingState == domain.LadoSkillProposalFiled || p.FilingState == domain.LadoSkillProposalUnconfirmed {
			out = append(out, cloneProposal(p))
		}
	}
	return out, nil
}

func (f *fakeStore) find(id domain.LadoSkillProposalID) *domain.LadoSkillProposal {
	for i := range f.proposals {
		if f.proposals[i].ID == id {
			return &f.proposals[i]
		}
	}
	return nil
}

func (f *fakeStore) DecideLadoSkillProposal(_ context.Context, d domain.LadoSkillProposalDecision) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.find(d.ID)
	if p == nil || p.State != d.From || p.FilingState != d.FromFiling {
		return false, nil
	}
	p.State, p.FilingState, p.DecidedBy, p.DecidedAt, p.RejectReason = d.To, d.Filing, d.Actor, d.At, d.Reason
	return true, nil
}

func (f *fakeStore) SetLadoSkillProposalFiling(_ context.Context, id domain.LadoSkillProposalID, from, to domain.LadoSkillProposalFilingState, task domain.LadoTaskID, issueRef string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.find(id)
	if p == nil || p.State != domain.LadoSkillProposalApproved || p.FilingState != from {
		return false, nil
	}
	p.FilingState, p.TaskID, p.IssueRef = to, task, issueRef
	return true, nil
}

func (f *fakeStore) SetLadoSkillProposalPlan(_ context.Context, id domain.LadoSkillProposalID, at time.Time, attempts int, planError string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p := f.find(id); p != nil {
		p.PlanRequestedAt, p.PlanAttempts, p.PlanError = at, attempts, planError
	}
	return nil
}

func (f *fakeStore) InterruptLadoSkillProposalFilings(context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for i := range f.proposals {
		if f.proposals[i].State == domain.LadoSkillProposalApproved && f.proposals[i].FilingState == domain.LadoSkillProposalFiling {
			f.proposals[i].FilingState = domain.LadoSkillProposalInterrupted
			n++
		}
	}
	return n, nil
}

func (f *fakeStore) CreateLadoSkillProposalRun(_ context.Context, run domain.LadoSkillProposalRun) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs = append(f.runs, run)
	return nil
}

func (f *fakeStore) FinishLadoSkillProposalRun(_ context.Context, run domain.LadoSkillProposalRun) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.runs {
		if f.runs[i].ID == run.ID {
			f.runs[i] = run
			return nil
		}
	}
	return fmt.Errorf("no run %s", run.ID)
}

func (f *fakeStore) FailInterruptedLadoSkillProposalRuns(_ context.Context, at time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for i := range f.runs {
		if f.runs[i].State == domain.LadoSkillProposalRunRunning {
			f.runs[i].State, f.runs[i].Reason, f.runs[i].FinishedAt = domain.LadoSkillProposalRunFailed, domain.LadoSkillProposalReasonInterrupted, at
			n++
		}
	}
	return n, nil
}

// newestRuns are the project's runs, newest first.
func (f *fakeStore) newestRuns(project domain.ProjectID) []domain.LadoSkillProposalRun {
	var out []domain.LadoSkillProposalRun
	for _, r := range f.runs {
		if r.ProjectID == project {
			out = append(out, r)
		}
	}
	slices.Reverse(out)
	slices.SortStableFunc(out, func(a, b domain.LadoSkillProposalRun) int { return b.StartedAt.Compare(a.StartedAt) })
	return out
}

func (f *fakeStore) ListLadoSkillProposalRuns(_ context.Context, project domain.ProjectID, limit int) ([]domain.LadoSkillProposalRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.newestRuns(project)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeStore) CountLadoSkillProposalRunsSince(_ context.Context, project domain.ProjectID, since time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.newestRuns(project) {
		if r.Calls > 0 && !r.StartedAt.Before(since) {
			n++
		}
	}
	return n, nil
}

func (f *fakeStore) LastJudgedLadoSkillProposalRun(_ context.Context, project domain.ProjectID) (domain.LadoSkillProposalRun, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.newestRuns(project) {
		if r.State.Judged() && r.Calls > 0 {
			return r, true, nil
		}
	}
	return domain.LadoSkillProposalRun{}, false, nil
}

func (f *fakeStore) ListLadoModeProjectIDs(context.Context) ([]domain.ProjectID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.projects), nil
}

// ListLadoMetricsExecutions returns the executions started since, newest
// first, as the store does.
func (f *fakeStore) ListLadoMetricsExecutions(_ context.Context, _ domain.ProjectID, since time.Time, limit int) ([]domain.LadoMetricsExecution, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.execLimit = limit
	var out []domain.LadoMetricsExecution
	for _, e := range f.execs {
		if !e.StartedAt.Before(since) {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b domain.LadoMetricsExecution) int { return b.StartedAt.Compare(a.StartedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeStore) ListLadoMetricsPRs(_ context.Context, sessions []domain.SessionID) ([]domain.LadoMetricsPR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoMetricsPR
	for _, pr := range f.prs {
		if slices.Contains(sessions, pr.SessionID) {
			out = append(out, pr)
		}
	}
	return out, nil
}

func (f *fakeStore) LadoSkillNotes(_ context.Context, project domain.ProjectID) ([]domain.LadoSkillNote, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoSkillNote
	for _, n := range f.notes {
		if n.ProjectID == project {
			out = append(out, n)
		}
	}
	return out, nil
}

func (f *fakeStore) LadoTask(_ context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.tasks[id]
	return t, ok, nil
}

func (f *fakeStore) ListLadoPlanRequests(_ context.Context, id domain.LadoTaskID) ([]domain.LadoPlanRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.planRequests[id]), nil
}

func (f *fakeStore) AddLadoOrchestratorNotice(_ context.Context, n domain.LadoOrchestratorNotice) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range f.notices {
		if m.Key == n.Key {
			return false, nil
		}
	}
	f.notices = append(f.notices, n)
	return true, nil
}

// Test helpers on the store.

func (f *fakeStore) proposal(t *testing.T, id domain.LadoSkillProposalID) domain.LadoSkillProposal {
	t.Helper()
	p, ok, _ := f.LadoSkillProposal(context.Background(), id)
	if !ok {
		t.Fatalf("no proposal %s", id)
	}
	return p
}

func (f *fakeStore) allProposals() []domain.LadoSkillProposal {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]domain.LadoSkillProposal, 0, len(f.proposals))
	for _, p := range f.proposals {
		out = append(out, cloneProposal(p))
	}
	return out
}

func (f *fakeStore) allRuns() []domain.LadoSkillProposalRun {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.runs)
}

func (f *fakeStore) noticeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.notices)
}

func (f *fakeStore) putTask(t domain.LadoTask) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tasks[t.ID] = t
}

func (f *fakeStore) removeTask(id domain.LadoTaskID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.tasks, id)
}

func (f *fakeStore) setNoteState(id domain.LadoSkillNoteID, state domain.LadoSkillNoteState, task domain.LadoTaskID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.notes {
		if f.notes[i].ID == id {
			f.notes[i].State, f.notes[i].AssignedTaskID = state, task
		}
	}
}

func (f *fakeStore) note(id domain.LadoSkillNoteID) domain.LadoSkillNote {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, n := range f.notes {
		if n.ID == id {
			return n
		}
	}
	return domain.LadoSkillNote{}
}

func (f *fakeStore) insertProposal(p domain.LadoSkillProposal) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.proposals = append(f.proposals, cloneProposal(p))
}

// fakeRunner answers the agent calls with a reply function and counts them.
type fakeRunner struct {
	mu      sync.Mutex
	prompts []string
	reply   func(n int, prompt string) (string, error)
}

func (r *fakeRunner) RunLadoBackgroundTask(_ context.Context, harness domain.AgentHarness, _ string, _ domain.ProjectID, system, prompt string) (string, error) {
	r.mu.Lock()
	r.prompts = append(r.prompts, prompt)
	n := len(r.prompts)
	reply := r.reply
	r.mu.Unlock()
	if system != systemPrompt {
		return "", errors.New("unexpected system prompt")
	}
	if harness != domain.HarnessClaudeCode && harness != domain.HarnessCodex {
		return "", errors.New("unexpected harness")
	}
	if reply == nil {
		return "", errors.New("no reply scripted")
	}
	return reply(n, prompt)
}

func (r *fakeRunner) calls() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.prompts)
}

func (r *fakeRunner) prompt(i int) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.prompts[i]
}

// draftThen answers the first call of each run pair with draft and the
// second with critique.
func draftThen(draft, critique string) func(int, string) (string, error) {
	return func(_ int, prompt string) (string, error) {
		if strings.HasPrefix(prompt, "TASK: judge whether each GROUP") {
			return draft, nil
		}
		return critique, nil
	}
}

type fakeAgent struct{ harness domain.AgentHarness }

func (a *fakeAgent) StageAgent(context.Context, domain.ProjectID, domain.LadoStage) (domain.AgentHarness, ports.AgentConfig, error) {
	return a.harness, ports.AgentConfig{Model: "test-model"}, nil
}

type fakePlans struct {
	mu    sync.Mutex
	plans map[domain.LadoPlanRevisionID]domain.LadoPlan
	read  map[domain.LadoPlanRevisionID]int
}

func (p *fakePlans) SkillPlan(_ context.Context, id domain.LadoPlanRevisionID) (domain.LadoPlan, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.read == nil {
		p.read = map[domain.LadoPlanRevisionID]int{}
	}
	p.read[id]++
	plan, ok := p.plans[id]
	if !ok {
		return domain.LadoPlan{}, errors.New("no such plan")
	}
	return plan, nil
}

type fakeSkills struct {
	mu    sync.Mutex
	known bool
	// names are a single repository project's skills.
	names []string
	// workspace makes the project a workspace of the child folders repos,
	// LADO having failed to read unread, with the skills wsSkills
	// ("<repo>/<name>", "./<name>" for the root folder).
	workspace bool
	repos     []string
	unread    []string
	wsSkills  []string
}

func (s *fakeSkills) ReferenceList(context.Context, domain.ProjectID) (domain.LadoReferenceList, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.known {
		return domain.LadoReferenceList{}, false, nil
	}
	if !s.workspace {
		refs := make([]domain.LadoProjectReference, 0, len(s.names))
		for _, n := range s.names {
			refs = append(refs, domain.LadoProjectReference{
				Kind: domain.LadoSetupKindSkill, Name: n, Path: ".claude/skills/" + n + "/SKILL.md", Description: "about " + n,
			})
		}
		return domain.LadoReferenceList{Refs: refs}, true, nil
	}
	list := domain.LadoReferenceList{Workspace: true, Repos: slices.Clone(s.repos), Unread: slices.Clone(s.unread)}
	for _, full := range s.wsSkills {
		i := strings.LastIndex(full, "/")
		repo, name := full[:i], full[i+1:]
		dir := repo + "/"
		if repo == domain.LadoSkillRepoRoot {
			dir = ""
		}
		list.Refs = append(list.Refs, domain.LadoProjectReference{
			Kind: domain.LadoSetupKindSkill, Name: name, Path: dir + ".claude/skills/" + name + "/SKILL.md",
			Repo: repo, Description: "about " + name,
		})
	}
	return list, true, nil
}

func (s *fakeSkills) SkillList(ctx context.Context, project domain.ProjectID) (domain.LadoSkillList, bool, error) {
	refs, known, err := s.ReferenceList(ctx, project)
	if err != nil || !known {
		return domain.LadoSkillList{}, known, err
	}
	list := domain.LadoSkillList{Refs: []domain.LadoSkillRef{}, Workspace: refs.Workspace, Repos: refs.Repos, Unread: refs.Unread}
	for _, ref := range refs.Refs {
		list.Refs = append(list.Refs, domain.LadoSkillRef{Name: ref.Name, Path: ref.Path, Repo: ref.Repo})
	}
	return list, true, nil
}

type fakeKnowledge struct {
	mu    sync.Mutex
	notes []ladoknowledge.SourceNote
}

func (k *fakeKnowledge) SourceNotes(context.Context, domain.ProjectID) ([]ladoknowledge.SourceNote, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.notes), nil
}

func (k *fakeKnowledge) add(notes ...ladoknowledge.SourceNote) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.notes = append(k.notes, notes...)
}

// fakeNotes follows ladoskill.CreateFromNotes's rules on the fake store.
type fakeNotes struct {
	store      *fakeStore
	upkeepOpen bool
	calls      int
}

func (n *fakeNotes) CreateFromNotes(ctx context.Context, project domain.ProjectID, ids []domain.LadoSkillNoteID, create func(context.Context) (domain.LadoTask, error)) (domain.LadoTask, error) {
	n.calls++
	if len(ids) == 0 {
		return domain.LadoTask{}, errors.New("no notes")
	}
	if n.upkeepOpen {
		return domain.LadoTask{}, domain.ErrLadoSkillUpkeepOpen
	}
	repo := n.store.note(ids[0]).Repo
	for _, id := range ids {
		// As ladoskill does, the notes of one task are one repository's.
		if note := n.store.note(id); note.ProjectID != project || note.State != domain.LadoSkillNoteOpen || note.Repo != repo {
			return domain.LadoTask{}, ladoskill.ErrNotesChanged
		}
	}
	task, err := create(ctx)
	if task.ID != "" {
		for _, id := range ids {
			n.store.setNoteState(id, domain.LadoSkillNoteAssigned, task.ID)
		}
	}
	return task, err
}

// fakeTasks files issues as a tracker would: each one a task with its issue,
// or, with unconfirmed set, a task without one and an error.
type fakeTasks struct {
	store       *fakeStore
	mu          sync.Mutex
	creates     []ladotask.SkillProposalInput
	plans       []domain.LadoTaskID
	unconfirmed bool
	refuse      error
	planErr     error
	// onCreate runs inside a create, before it returns.
	onCreate func()
}

func (t *fakeTasks) CreateFromSkillProposal(_ context.Context, in ladotask.SkillProposalInput) (domain.LadoTask, error) {
	t.mu.Lock()
	t.creates = append(t.creates, in)
	n := len(t.creates)
	onCreate := t.onCreate
	t.mu.Unlock()
	if onCreate != nil {
		onCreate()
	}
	if t.refuse != nil {
		return domain.LadoTask{}, t.refuse
	}
	task := domain.LadoTask{ID: domain.LadoTaskID("filed-" + strconv.Itoa(n)), ProjectID: in.ProjectID}
	if t.unconfirmed {
		t.store.putTask(task)
		return task, errors.New("the tracker did not confirm the issue")
	}
	task.IssueRef = domain.IssueID("github:acme/demo#" + strconv.Itoa(100+n))
	t.store.putTask(task)
	return task, nil
}

func (t *fakeTasks) RequestPlan(_ context.Context, in ladotask.PlanRequestInput) (domain.LadoPlanRequest, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.plans = append(t.plans, in.TaskID)
	if t.planErr != nil {
		return domain.LadoPlanRequest{}, t.planErr
	}
	return domain.LadoPlanRequest{TaskID: in.TaskID}, nil
}

func (t *fakeTasks) createCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.creates)
}

func (t *fakeTasks) planCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.plans)
}

// harness is a service on fakes.
type harness struct {
	svc       *Service
	store     *fakeStore
	runner    *fakeRunner
	agent     *fakeAgent
	plans     *fakePlans
	skills    *fakeSkills
	knowledge *fakeKnowledge
	notes     *fakeNotes
	tasks     *fakeTasks
	clock     *fakeClock
	ids       int
	idMu      sync.Mutex
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	store := newFakeStore()
	h := &harness{
		store:     store,
		runner:    &fakeRunner{},
		agent:     &fakeAgent{harness: domain.HarnessClaudeCode},
		plans:     &fakePlans{plans: map[domain.LadoPlanRevisionID]domain.LadoPlan{}},
		skills:    &fakeSkills{known: true, names: []string{"queue-parts", "Review-Loop"}},
		knowledge: &fakeKnowledge{},
		notes:     &fakeNotes{store: store},
		tasks:     &fakeTasks{store: store},
		clock:     &fakeClock{now: testStart},
	}
	h.svc = h.newService()
	return h
}

// newService is a service on the harness's fakes, as a restarted daemon
// makes.
func (h *harness) newService() *Service {
	return New(Deps{
		Store:     h.store,
		Runner:    h.runner,
		Agent:     h.agent,
		Plans:     h.plans,
		Skills:    h.skills,
		Knowledge: h.knowledge,
		Notes:     h.notes,
		Tasks:     h.tasks,
		Clock:     h.clock.Now,
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		NewID: func() string {
			h.idMu.Lock()
			defer h.idMu.Unlock()
			h.ids++
			return "id-" + strconv.Itoa(h.ids)
		},
	})
}

// enable stores the project's settings on, with change applied to the
// defaults.
func (h *harness) enable(change func(*domain.LadoSkillProposalSettings)) {
	s := domain.DefaultLadoSkillProposalSettings(testProject)
	s.Enabled = true
	if change != nil {
		change(&s)
	}
	h.store.settings[testProject] = s
}

// addMerged adds a merged task that changed paths, started ago before now.
func (h *harness) addMerged(id string, ago time.Duration, paths ...string) {
	rev := domain.LadoPlanRevisionID("rev-" + id)
	session := domain.SessionID("sess-" + id)
	h.plans.mu.Lock()
	h.plans.plans[rev] = domain.LadoPlan{AffectedPaths: paths}
	h.plans.mu.Unlock()
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	h.store.execs = append(h.store.execs, domain.LadoMetricsExecution{
		SessionID: session, TaskID: domain.LadoTaskID(id), RevisionID: rev,
		StartedAt: h.clock.Now().Add(-ago), SettledPRState: string(domain.PRStateMerged),
	})
	h.store.prs = append(h.store.prs, domain.LadoMetricsPR{SessionID: session, Title: "work on " + id, State: domain.PRStateMerged})
}

// addQueueTasks adds n merged tasks named prefix1.. that changed the queue
// folder.
func (h *harness) addQueueTasks(prefix string, n int) {
	for i := 1; i <= n; i++ {
		h.addMerged(prefix+strconv.Itoa(i), time.Duration(i)*time.Hour, queueFolder+"/**")
	}
}

// addQueueKnowledge adds n knowledge notes named prefix1.. relying on files
// of the queue folder.
func (h *harness) addQueueKnowledge(prefix string, n int) {
	for i := 1; i <= n; i++ {
		h.knowledge.add(ladoknowledge.SourceNote{
			Slug: prefix + strconv.Itoa(i), Title: "queue note " + strconv.Itoa(i),
			Sources: []string{queueFolder + "/file" + strconv.Itoa(i) + ".go"},
		})
	}
}

// addNote adds an open skill note reported by task.
func (h *harness) addNote(id int64, kind domain.LadoSkillNoteKind, skill string, task string) domain.LadoSkillNoteID {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	h.store.notes = append(h.store.notes, domain.LadoSkillNote{
		ID: domain.LadoSkillNoteID(id), ProjectID: testProject, TaskID: domain.LadoTaskID(task),
		SessionID: domain.SessionID("sess-" + task), Kind: kind, Skill: skill,
		Wrong: "says the queue has one lane", Right: "it has two",
		State: domain.LadoSkillNoteOpen, CreatedAt: h.clock.Now().Add(-time.Duration(id) * time.Minute),
	})
	return domain.LadoSkillNoteID(id)
}

// runNow runs the project by hand and waits for the run to end.
func (h *harness) runNow(t *testing.T) domain.LadoSkillProposalRun {
	t.Helper()
	run, err := h.svc.RequestRun(context.Background(), testProject)
	if err != nil {
		t.Fatalf("RequestRun: %v", err)
	}
	h.svc.wg.Wait()
	return h.runByID(t, run.ID)
}

func (h *harness) runByID(t *testing.T, id domain.LadoSkillProposalRunID) domain.LadoSkillProposalRun {
	t.Helper()
	for _, r := range h.store.allRuns() {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("no run %s", id)
	return domain.LadoSkillProposalRun{}
}

// lastRun is the newest run stored.
func (h *harness) lastRun(t *testing.T) domain.LadoSkillProposalRun {
	t.Helper()
	runs := h.store.allRuns()
	if len(runs) == 0 {
		t.Fatal("no run stored")
	}
	return runs[len(runs)-1]
}

// pendingNoteProposal stores a pending update proposal resting on the notes.
func (h *harness) pendingNoteProposal(id string, notes ...domain.LadoSkillNoteID) domain.LadoSkillProposal {
	p := domain.LadoSkillProposal{
		ID: domain.LadoSkillProposalID(id), ProjectID: testProject, RunID: "run-x",
		Kind: domain.LadoSkillProposalUpdate, State: domain.LadoSkillProposalPending,
		TargetKey: domain.LadoSkillProposalTargetUpdate + "queue-parts", Skill: "queue-parts",
		Title: "Fix queue-parts", Feature: "queue", Reason: "the notes say it is wrong",
		Outline: []string{"lanes"}, CreatedAt: h.clock.Now(),
	}
	for _, n := range notes {
		p.Signals = append(p.Signals, domain.LadoSkillSignal{Kind: domain.LadoSkillSignalNote, Ref: noteRef(n)})
	}
	p.Evidence = slices.Clone(p.Signals)
	h.store.insertProposal(p)
	return p
}
