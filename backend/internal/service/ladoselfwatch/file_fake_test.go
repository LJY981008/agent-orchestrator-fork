package ladoselfwatch

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladogate"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// The service is what the controller, the analysis loop and the gate take.
var (
	_ controllers.LadoSelfWatchService = (*Service)(nil)
	_ ladotask.SelfAnalyses            = (*Service)(nil)
	_ ladogate.SelfAnalysts            = (*Service)(nil)
	_ Kicker                           = (*Collector)(nil)
)

// The test world: the self-watch project and another project whose names,
// folders and remotes must not leave in an issue.
const (
	fileSelfProject  domain.ProjectID = "lado-self"
	fileOtherProject domain.ProjectID = "secret-proj"
	fileSelfRepo                      = "github:example-owner/lado-fork"
	fileSelfPath                      = "/srv/example/lado-self"
	fileOtherPath                     = "/srv/example/secret-proj"
	fileOtherOrigin                   = "ssh://git@git.internal.example.test:2222/acme-team/billing.git"
	fileSession      domain.SessionID = "analyst-1"
)

// fileFakeStore is an in-memory FileStore with the contract's transitions.
type fileFakeStore struct {
	mu        sync.Mutex
	settings  map[domain.ProjectID]domain.LadoSelfWatchSettings
	incidents map[domain.LadoSelfIncidentID]*domain.LadoSelfIncident
	tasks     map[domain.LadoTaskID]domain.LadoTask
	projects  []domain.ProjectRecord
	modeOff   map[domain.ProjectID]bool
	begins    []time.Time

	// extraIssues and extraPlans are counted on top of the incidents'.
	extraIssues int
	extraPlans  int
	linkErr     error
	putErr      error
	calls       []string
}

func fileNewFakeStore() *fileFakeStore {
	return &fileFakeStore{
		settings:  map[domain.ProjectID]domain.LadoSelfWatchSettings{},
		incidents: map[domain.LadoSelfIncidentID]*domain.LadoSelfIncident{},
		tasks:     map[domain.LadoTaskID]domain.LadoTask{},
		modeOff:   map[domain.ProjectID]bool{},
	}
}

func (f *fileFakeStore) call(name string) { f.calls = append(f.calls, name) }

func (f *fileFakeStore) callCount(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == name {
			n++
		}
	}
	return n
}

func (f *fileFakeStore) LadoSelfWatchSettings(_ context.Context, project domain.ProjectID) (domain.LadoSelfWatchSettings, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.settings[project]
	return s, ok, nil
}

func (f *fileFakeStore) EnabledLadoSelfWatch(context.Context) (domain.LadoSelfWatchSettings, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.settings {
		if s.Enabled {
			return s, true, nil
		}
	}
	return domain.LadoSelfWatchSettings{}, false, nil
}

func (f *fileFakeStore) PutLadoSelfWatchSettings(_ context.Context, s domain.LadoSelfWatchSettings) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("put")
	if f.putErr != nil {
		return f.putErr
	}
	for project, other := range f.settings {
		if project != s.ProjectID && other.Enabled && s.Enabled {
			return errors.Errorf("put: %w", domain.ErrLadoSelfWatchTaken)
		}
	}
	if old, ok := f.settings[s.ProjectID]; ok {
		s.Cursors = old.Cursors
	}
	f.settings[s.ProjectID] = s
	return nil
}

func (f *fileFakeStore) LadoSelfIncident(_ context.Context, id domain.LadoSelfIncidentID) (domain.LadoSelfIncident, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	inc, ok := f.incidents[id]
	if !ok {
		return domain.LadoSelfIncident{}, false, nil
	}
	return fileCopyIncident(*inc), true, nil
}

func fileCopyIncident(inc domain.LadoSelfIncident) domain.LadoSelfIncident {
	inc.Samples = slices.Clone(inc.Samples)
	inc.DuplicateCandidates = slices.Clone(inc.DuplicateCandidates)
	inc.AffectedSessions = slices.Clone(inc.AffectedSessions)
	inc.AffectedTasks = slices.Clone(inc.AffectedTasks)
	return inc
}

func (f *fileFakeStore) sortedIncidents(keep func(*domain.LadoSelfIncident) bool) []domain.LadoSelfIncident {
	var out []domain.LadoSelfIncident
	for _, inc := range f.incidents {
		if keep(inc) {
			out = append(out, fileCopyIncident(*inc))
		}
	}
	slices.SortFunc(out, func(a, b domain.LadoSelfIncident) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

func (f *fileFakeStore) ListLadoSelfIncidents(_ context.Context, project domain.ProjectID, _ int) ([]domain.LadoSelfIncident, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sortedIncidents(func(inc *domain.LadoSelfIncident) bool { return inc.ProjectID == project }), nil
}

func (f *fileFakeStore) ListLadoSelfIncidentsByState(_ context.Context, project domain.ProjectID, states []domain.LadoSelfIncidentState) ([]domain.LadoSelfIncident, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sortedIncidents(func(inc *domain.LadoSelfIncident) bool {
		return inc.ProjectID == project && slices.Contains(states, inc.State)
	}), nil
}

// move changes an incident when its state is one of from.
func (f *fileFakeStore) move(id domain.LadoSelfIncidentID, name string, from []domain.LadoSelfIncidentState, change func(*domain.LadoSelfIncident) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call(name)
	inc, ok := f.incidents[id]
	if !ok {
		return errors.Errorf("%s: %w", name, domain.ErrLadoSelfIncidentNotFound)
	}
	if from != nil && !slices.Contains(from, inc.State) {
		return errors.Errorf("%s from %s: %w", name, inc.State, domain.ErrLadoSelfIncidentChanged)
	}
	return change(inc)
}

func (f *fileFakeStore) QueueLadoSelfIncident(_ context.Context, id domain.LadoSelfIncidentID, _ time.Time) error {
	return f.move(id, "queue", []domain.LadoSelfIncidentState{domain.LadoSelfIncidentCollecting, domain.LadoSelfIncidentHeld}, func(inc *domain.LadoSelfIncident) error {
		inc.State, inc.Held = domain.LadoSelfIncidentQueued, ""
		return nil
	})
}

func (f *fileFakeStore) HoldLadoSelfIncident(_ context.Context, id domain.LadoSelfIncidentID, held domain.LadoSelfHold, at time.Time) error {
	return f.move(id, "hold", []domain.LadoSelfIncidentState{domain.LadoSelfIncidentCollecting, domain.LadoSelfIncidentQueued, domain.LadoSelfIncidentAnalyzed}, func(inc *domain.LadoSelfIncident) error {
		inc.State, inc.Held, inc.HeldAt = domain.LadoSelfIncidentHeld, held, at
		return nil
	})
}

func (f *fileFakeStore) BeginLadoSelfAnalysis(_ context.Context, id domain.LadoSelfIncidentID, at time.Time) (int, error) {
	var attempt int
	err := f.move(id, "begin", []domain.LadoSelfIncidentState{domain.LadoSelfIncidentQueued}, func(inc *domain.LadoSelfIncident) error {
		inc.State = domain.LadoSelfIncidentAnalyzing
		inc.AnalysisAttempts++
		inc.AnalysisSessionID = ""
		inc.DuplicateCandidates = nil
		inc.AnalysisStartedAt = at
		attempt = inc.AnalysisAttempts
		f.begins = append(f.begins, at)
		return nil
	})
	return attempt, err
}

func (f *fileFakeStore) SetLadoSelfAnalysisSession(_ context.Context, id domain.LadoSelfIncidentID, attempt int, session domain.SessionID) error {
	return f.move(id, "session", []domain.LadoSelfIncidentState{domain.LadoSelfIncidentAnalyzing}, func(inc *domain.LadoSelfIncident) error {
		if inc.AnalysisAttempts != attempt {
			return domain.ErrLadoSelfIncidentChanged
		}
		inc.AnalysisSessionID = session
		return nil
	})
}

func (f *fileFakeStore) SetLadoSelfDuplicateCandidates(_ context.Context, id domain.LadoSelfIncidentID, attempt int, refs []domain.IssueID) error {
	return f.move(id, "candidates", []domain.LadoSelfIncidentState{domain.LadoSelfIncidentAnalyzing}, func(inc *domain.LadoSelfIncident) error {
		if inc.AnalysisAttempts != attempt {
			return domain.ErrLadoSelfIncidentChanged
		}
		inc.DuplicateCandidates = slices.Clone(refs)
		return nil
	})
}

func (f *fileFakeStore) FinishLadoSelfAnalysis(_ context.Context, id domain.LadoSelfIncidentID, session domain.SessionID, r domain.LadoSelfAnalysisReport, at time.Time) error {
	return f.move(id, "finish", []domain.LadoSelfIncidentState{domain.LadoSelfIncidentAnalyzing}, func(inc *domain.LadoSelfIncident) error {
		if inc.AnalysisSessionID != session {
			return domain.ErrLadoSelfIncidentChanged
		}
		inc.State = domain.LadoSelfIncidentAnalyzed
		inc.Analysis, inc.DuplicateOf, inc.UpstreamCandidate = r.Body, r.DuplicateOf, r.UpstreamCandidate
		inc.AnalysisFailure = ""
		inc.AnalysisFinishedAt = at
		return nil
	})
}

func (f *fileFakeStore) FailLadoSelfAnalysis(_ context.Context, id domain.LadoSelfIncidentID, failure string, at time.Time) error {
	return f.move(id, "fail", []domain.LadoSelfIncidentState{domain.LadoSelfIncidentAnalyzing}, func(inc *domain.LadoSelfIncident) error {
		inc.AnalysisFailure = failure
		inc.AnalysisSessionID = ""
		inc.AnalysisFinishedAt = at
		if inc.AnalysisAttempts < domain.LadoSelfAnalysisMaxAttempts {
			inc.State = domain.LadoSelfIncidentQueued
		} else {
			inc.State = domain.LadoSelfIncidentAnalyzed
		}
		return nil
	})
}

func (f *fileFakeStore) LinkLadoSelfIncidentIssue(_ context.Context, id domain.LadoSelfIncidentID, task domain.LadoTaskID, issueRef domain.IssueID, at time.Time) error {
	return f.move(id, "link_issue", nil, func(inc *domain.LadoSelfIncident) error {
		if f.linkErr != nil {
			return f.linkErr
		}
		switch {
		case inc.State == domain.LadoSelfIncidentAnalyzed || inc.State == domain.LadoSelfIncidentHeld:
			inc.State, inc.Held = domain.LadoSelfIncidentFiled, ""
			inc.TaskID, inc.IssueRef, inc.IssueCreatedAt = task, issueRef, at
		case inc.State == domain.LadoSelfIncidentFiled && inc.IssueRef == "" && inc.TaskID == task:
			inc.IssueRef = issueRef
		default:
			return domain.ErrLadoSelfIncidentChanged
		}
		return nil
	})
}

func (f *fileFakeStore) LinkLadoSelfIncidentDuplicate(_ context.Context, id domain.LadoSelfIncidentID, task domain.LadoTaskID, _ time.Time) error {
	return f.move(id, "link_duplicate", []domain.LadoSelfIncidentState{domain.LadoSelfIncidentAnalyzed, domain.LadoSelfIncidentHeld}, func(inc *domain.LadoSelfIncident) error {
		inc.State, inc.Held, inc.LinkedTaskID = domain.LadoSelfIncidentLinked, "", task
		return nil
	})
}

func (f *fileFakeStore) SetLadoSelfAutoPlan(_ context.Context, id domain.LadoSelfIncidentID, requestedAt time.Time, held domain.LadoLogAutoPlanHold) error {
	return f.move(id, "auto_plan", nil, func(inc *domain.LadoSelfIncident) error {
		inc.AutoPlanRequestedAt, inc.AutoPlanHeld = requestedAt, held
		return nil
	})
}

func (f *fileFakeStore) SetLadoSelfIncidentIgnored(_ context.Context, project domain.ProjectID, id domain.LadoSelfIncidentID, ignored bool, at time.Time) (domain.LadoSelfIncident, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	inc, ok := f.incidents[id]
	if !ok || inc.ProjectID != project {
		return domain.LadoSelfIncident{}, errors.Errorf("ignore: %w", domain.ErrLadoSelfIncidentNotFound)
	}
	inc.Ignored = ignored
	inc.IgnoredAt = at
	return fileCopyIncident(*inc), nil
}

func (f *fileFakeStore) CountLadoSelfIssuesSince(_ context.Context, project domain.ProjectID, since time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := f.extraIssues
	for _, inc := range f.incidents {
		if inc.ProjectID == project && !inc.IssueCreatedAt.IsZero() && !inc.IssueCreatedAt.Before(since) {
			n++
		}
	}
	return n, nil
}

func (f *fileFakeStore) CountLadoSelfAutoPlansSince(_ context.Context, project domain.ProjectID, since time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := f.extraPlans
	for _, inc := range f.incidents {
		if inc.ProjectID == project && !inc.AutoPlanRequestedAt.IsZero() && !inc.AutoPlanRequestedAt.Before(since) {
			n++
		}
	}
	return n, nil
}

func (f *fileFakeStore) CountLadoSelfAnalysesSince(_ context.Context, _ domain.ProjectID, since time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, at := range f.begins {
		if !at.Before(since) {
			n++
		}
	}
	return n, nil
}

func (f *fileFakeStore) LadoTask(_ context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.tasks[id]
	return t, ok, nil
}

func (f *fileFakeStore) ListLadoTasks(_ context.Context, project domain.ProjectID, includeCancelled bool) ([]domain.LadoTask, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoTask
	for _, t := range f.tasks {
		if t.ProjectID == project && (includeCancelled || t.CancelledAt.IsZero()) {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b domain.LadoTask) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

func (f *fileFakeStore) ListProjects(context.Context) ([]domain.ProjectRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.projects), nil
}

func (f *fileFakeStore) LadoProjectSettings(_ context.Context, project domain.ProjectID) (domain.LadoProjectSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return domain.LadoProjectSettings{LadoMode: !f.modeOff[project]}, nil
}

// put stores an incident.
func (f *fileFakeStore) put(inc domain.LadoSelfIncident) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.incidents[inc.ID] = &inc
}

func (f *fileFakeStore) incident(t *testing.T, id domain.LadoSelfIncidentID) domain.LadoSelfIncident {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	inc, ok := f.incidents[id]
	if !ok {
		t.Fatalf("no incident %d", id)
	}
	return fileCopyIncident(*inc)
}

func (f *fileFakeStore) putTask(task domain.LadoTask) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tasks[task.ID] = task
}

func (f *fileFakeStore) setSettings(change func(*domain.LadoSelfWatchSettings)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.settings[fileSelfProject]
	change(&s)
	f.settings[fileSelfProject] = s
}

// setIncident changes a stored incident.
func (f *fileFakeStore) setIncident(id domain.LadoSelfIncidentID, change func(*domain.LadoSelfIncident)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f.incidents[id])
}

// fileFakeTasks creates tasks in the fake store and lists importable issues.
type fileFakeTasks struct {
	mu      sync.Mutex
	store   *fileFakeStore
	creates []domain.LadoSelfIssueInput
	// create is nil to create a task with an issue ref.
	create      func(n int, in domain.LadoSelfIssueInput) (domain.LadoTask, error)
	importable  []ladotask.ImportableIssue
	failures    []ladotask.RepoFailure
	importErr   error
	importCalls int
}

func (f *fileFakeTasks) CreateFromSelfWatch(_ context.Context, in domain.LadoSelfIssueInput) (domain.LadoTask, error) {
	f.mu.Lock()
	f.creates = append(f.creates, in)
	n := len(f.creates)
	create := f.create
	f.mu.Unlock()
	if create == nil {
		create = fileCreateWithRef
	}
	task, err := create(n, in)
	if task.ID != "" {
		f.store.putTask(task)
	}
	return task, err
}

func fileCreateWithRef(n int, in domain.LadoSelfIssueInput) (domain.LadoTask, error) {
	return domain.LadoTask{
		ID:        domain.LadoTaskID(fmt.Sprintf("self-task-%d", n)),
		ProjectID: in.ProjectID,
		IssueRef:  domain.IssueID(fmt.Sprintf("github:example-owner/lado-fork#%d", 100+n)),
		Issue:     domain.LadoObservedIssue{Title: in.Title, State: domain.IssueOpen},
	}, nil
}

func (f *fileFakeTasks) ImportableIssues(context.Context, domain.ProjectID) ([]ladotask.ImportableIssue, []ladotask.RepoFailure, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.importCalls++
	return slices.Clone(f.importable), slices.Clone(f.failures), f.importErr
}

func (f *fileFakeTasks) createCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.creates)
}

func (f *fileFakeTasks) lastCreate(t *testing.T) domain.LadoSelfIssueInput {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.creates) == 0 {
		t.Fatal("no issue was created")
	}
	return f.creates[len(f.creates)-1]
}

// fileFakePlans records plan requests.
type fileFakePlans struct {
	mu       sync.Mutex
	requests []ladotask.PlanRequestInput
	err      error
}

func (f *fileFakePlans) RequestPlan(_ context.Context, in ladotask.PlanRequestInput) (domain.LadoPlanRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, in)
	return domain.LadoPlanRequest{}, f.err
}

func (f *fileFakePlans) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

// fileFakeNotices is an outbox that drops a key it already has.
type fileFakeNotices struct {
	mu      sync.Mutex
	notices []domain.LadoOrchestratorNotice
}

func (n *fileFakeNotices) AddLadoOrchestratorNotice(_ context.Context, notice domain.LadoOrchestratorNotice) (bool, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, have := range n.notices {
		if have.Key == notice.Key {
			return false, nil
		}
	}
	n.notices = append(n.notices, notice)
	return true, nil
}

func (n *fileFakeNotices) keys() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	var keys []string
	for _, notice := range n.notices {
		keys = append(keys, notice.Key)
	}
	return keys
}

// fileFakeProjects lists workspace repositories.
type fileFakeProjects map[string][]domain.WorkspaceRepoRecord

func (p fileFakeProjects) ListWorkspaceRepos(_ context.Context, projectID string) ([]domain.WorkspaceRepoRecord, error) {
	return p[projectID], nil
}

// fileFakeRepos lists the project's repositories.
type fileFakeRepos struct {
	repos []ladotask.ProjectRepo
	err   error
}

func (r *fileFakeRepos) Repositories(context.Context, domain.ProjectID) ([]ladotask.ProjectRepo, error) {
	return slices.Clone(r.repos), r.err
}

// fileFakeKicker counts kicks.
type fileFakeKicker struct {
	mu    sync.Mutex
	kicks int
}

func (k *fileFakeKicker) Kick() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.kicks++
}

// fileHarness is a Service over the fakes.
type fileHarness struct {
	svc     *Service
	store   *fileFakeStore
	tasks   *fileFakeTasks
	plans   *fileFakePlans
	notices *fileFakeNotices
	repos   *fileFakeRepos
	kicker  *fileFakeKicker
	now     time.Time
}

func fileNewHarness(t *testing.T) *fileHarness {
	t.Helper()
	store := fileNewFakeStore()
	store.projects = []domain.ProjectRecord{
		{ID: string(fileSelfProject), Path: fileSelfPath, RepoOriginURL: "https://github.com/example-owner/lado-fork.git", DisplayName: "LADO fork"},
		{ID: string(fileOtherProject), Path: fileOtherPath, RepoOriginURL: fileOtherOrigin, DisplayName: "Billing Portal"},
	}
	settings := domain.DefaultLadoSelfWatchSettings(fileSelfProject)
	settings.Enabled = true
	settings.Repository = fileSelfRepo
	settings.AutoPlan = true
	settings.RedactTerms = []string{"Acme Corp"}
	store.settings[fileSelfProject] = settings
	h := &fileHarness{
		store:   store,
		tasks:   &fileFakeTasks{store: store},
		plans:   &fileFakePlans{},
		notices: &fileFakeNotices{},
		repos: &fileFakeRepos{repos: []ladotask.ProjectRepo{
			{Name: "lado-fork", Repo: domain.TrackerRepo{Provider: domain.TrackerProviderGitHub, Native: "example-owner/lado-fork"}},
		}},
		kicker: &fileFakeKicker{},
		now:    time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC),
	}
	h.svc = New(Deps{
		Store:     store,
		Tasks:     h.tasks,
		Plans:     h.plans,
		Notices:   h.notices,
		Projects:  fileFakeProjects{},
		Repos:     h.repos,
		Collector: h.kicker,
		Clock:     func() time.Time { return h.now },
	})
	return h
}

// analyzing stores incident id of the self project analyzed by fileSession
// in its first attempt, with candidates.
func (h *fileHarness) analyzing(id domain.LadoSelfIncidentID, candidates ...domain.IssueID) {
	h.store.put(domain.LadoSelfIncident{
		ID:                  id,
		ProjectID:           fileSelfProject,
		Source:              domain.LadoSelfSourceDaemonLog,
		Level:               domain.LadoSelfLevelError,
		Kind:                "chat: send failed",
		Location:            "service/chat",
		Samples:             []string{"level=ERROR msg=\"chat: send failed\" err=\"context deadline exceeded\""},
		Count:               7,
		CycleCount:          4,
		FirstSeenAt:         h.now.Add(-time.Hour),
		LastSeenAt:          h.now.Add(-time.Minute),
		AffectedSessions:    []domain.SessionID{"s-1", "s-2"},
		AffectedTasks:       []domain.LadoTaskID{"t-1"},
		State:               domain.LadoSelfIncidentAnalyzing,
		AnalysisAttempts:    1,
		AnalysisSessionID:   fileSession,
		DuplicateCandidates: candidates,
	})
}

// fileReport is an analysis report of incident id.
func fileReport(id domain.LadoSelfIncidentID, duplicateOf string, upstream bool) string {
	if duplicateOf == "" {
		duplicateOf = "none"
	}
	return fmt.Sprintf("---\nincident: %d\nduplicate_of: %s\nupstream_candidate: %t\n---\n"+
		"## 원인 후보\n1. 전송 시간 초과를 다시 시도하지 않는다 — 근거: `backend/internal/service/chat/send.go:42`\n"+
		"## 영향\n대화가 멈춘다\n## 확인 방법\n시간 초과를 재현한다\n", int64(id), duplicateOf, upstream)
}
