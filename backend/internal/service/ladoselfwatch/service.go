package ladoselfwatch

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// The service's rhythm and bounds.
const (
	// svcEvery is how often the service files the incidents a cap, a failed
	// create or the LADO mode held after their analysis, and copies the issue
	// refs of the tasks that waited for one.
	svcEvery = 60 * time.Second
	// svcDay is the window of the daily caps.
	svcDay = 24 * time.Hour
	// svcViewIncidents is how many filed and linked incidents the view lists
	// beside all the others.
	svcViewIncidents = 50
)

// Kicker makes the collector read the settings again: *Collector. It is the
// only link between the two halves of the package.
type Kicker interface {
	Kick()
}

// FileStore is what the service reads and writes: the sqlite store.
type FileStore interface {
	LadoSelfWatchSettings(ctx context.Context, project domain.ProjectID) (domain.LadoSelfWatchSettings, bool, error)
	EnabledLadoSelfWatch(ctx context.Context) (domain.LadoSelfWatchSettings, bool, error)
	// PutLadoSelfWatchSettings keeps the cursors; it fails with
	// domain.ErrLadoSelfWatchTaken when another project has self-watch on.
	PutLadoSelfWatchSettings(ctx context.Context, s domain.LadoSelfWatchSettings) error

	LadoSelfIncident(ctx context.Context, id domain.LadoSelfIncidentID) (domain.LadoSelfIncident, bool, error)
	ListLadoSelfIncidents(ctx context.Context, project domain.ProjectID, otherLimit int) ([]domain.LadoSelfIncident, error)
	ListLadoSelfIncidentsByState(ctx context.Context, project domain.ProjectID, states []domain.LadoSelfIncidentState) ([]domain.LadoSelfIncident, error)
	QueueLadoSelfIncident(ctx context.Context, id domain.LadoSelfIncidentID, at time.Time) error
	HoldLadoSelfIncident(ctx context.Context, id domain.LadoSelfIncidentID, held domain.LadoSelfHold, at time.Time) error
	BeginLadoSelfAnalysis(ctx context.Context, id domain.LadoSelfIncidentID, at time.Time) (int, error)
	SetLadoSelfAnalysisSession(ctx context.Context, id domain.LadoSelfIncidentID, attempt int, session domain.SessionID) error
	SetLadoSelfDuplicateCandidates(ctx context.Context, id domain.LadoSelfIncidentID, attempt int, refs []domain.IssueID) error
	FinishLadoSelfAnalysis(ctx context.Context, id domain.LadoSelfIncidentID, session domain.SessionID, r domain.LadoSelfAnalysisReport, at time.Time) error
	FailLadoSelfAnalysis(ctx context.Context, id domain.LadoSelfIncidentID, failure string, at time.Time) error
	LinkLadoSelfIncidentIssue(ctx context.Context, id domain.LadoSelfIncidentID, task domain.LadoTaskID, issueRef domain.IssueID, at time.Time) error
	LinkLadoSelfIncidentDuplicate(ctx context.Context, id domain.LadoSelfIncidentID, task domain.LadoTaskID, at time.Time) error
	SetLadoSelfAutoPlan(ctx context.Context, id domain.LadoSelfIncidentID, requestedAt time.Time, held domain.LadoLogAutoPlanHold) error
	SetLadoSelfIncidentIgnored(ctx context.Context, project domain.ProjectID, id domain.LadoSelfIncidentID, ignored bool, at time.Time) (domain.LadoSelfIncident, error)
	CountLadoSelfIssuesSince(ctx context.Context, project domain.ProjectID, since time.Time) (int, error)
	CountLadoSelfAutoPlansSince(ctx context.Context, project domain.ProjectID, since time.Time) (int, error)
	CountLadoSelfAnalysesSince(ctx context.Context, project domain.ProjectID, since time.Time) (int, error)

	LadoTask(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error)
	ListLadoTasks(ctx context.Context, projectID domain.ProjectID, includeCancelled bool) ([]domain.LadoTask, error)
	ListProjects(ctx context.Context) ([]domain.ProjectRecord, error)
	LadoProjectSettings(ctx context.Context, project domain.ProjectID) (domain.LadoProjectSettings, error)
}

// SelfTasks creates the task of a filed incident and lists the open issues
// without a card: *ladotask.Service.
type SelfTasks interface {
	// CreateFromSelfWatch may return a pending task, without an issue ref,
	// together with an error.
	CreateFromSelfWatch(ctx context.Context, in domain.LadoSelfIssueInput) (domain.LadoTask, error)
	ImportableIssues(ctx context.Context, project domain.ProjectID) ([]ladotask.ImportableIssue, []ladotask.RepoFailure, error)
}

// Plans requests the plan of a filed incident's task: *ladotask.Service.
type Plans interface {
	RequestPlan(ctx context.Context, in ladotask.PlanRequestInput) (domain.LadoPlanRequest, error)
}

// Repos lists a project's repositories, the ones the settings may name:
// *ladotask.Service.
type Repos interface {
	Repositories(ctx context.Context, project domain.ProjectID) ([]ladotask.ProjectRepo, error)
}

// FileNotices queues a notice for the self-watch project's orchestrator: the
// store's outbox, which drops a key it already has.
type FileNotices interface {
	AddLadoOrchestratorNotice(ctx context.Context, n domain.LadoOrchestratorNotice) (bool, error)
}

// FileProjects lists a workspace project's repositories, so their remotes
// are hidden in the issues too: the store.
type FileProjects interface {
	ListWorkspaceRepos(ctx context.Context, projectID string) ([]domain.WorkspaceRepoRecord, error)
}

// FileLanguage reads the developer's response language (issue #116).
type FileLanguage interface {
	ResponseLanguage(ctx context.Context) domain.LadoResponseLanguage
}

// Deps wires a Service.
type Deps struct {
	Store FileStore
	Tasks SelfTasks
	Plans Plans
	// Notices is nil for no notices.
	Notices FileNotices
	// Projects is nil to hide the projects' own remotes only.
	Projects FileProjects
	// Repos is nil to take any repository the settings name.
	Repos Repos
	// Language is read each time a notice is made; nil writes Korean.
	Language FileLanguage
	// Collector is kicked after the settings are saved; nil for none.
	Collector Kicker
	// Clock is nil for time.Now.
	Clock func() time.Time
	Log   *slog.Logger
}

// Service is the file half of self-watch (see the package documentation):
// the settings and the view, the analysis sessions' queue and prompts, their
// reports, and the issues, links and plan requests that follow.
type Service struct {
	deps  Deps
	log   *slog.Logger
	every time.Duration

	// fileMu makes one filing at a time, so a report and the loop never
	// create two issues for one incident.
	fileMu sync.Mutex

	mu sync.Mutex
	// candidates are the duplicate candidates of the last prompt of each
	// incident; BeginSelfAnalysis records them on the attempt it starts.
	candidates map[domain.LadoSelfIncidentID][]domain.IssueID
	// unlinked are created tasks whose link to their incident could not be
	// written; the loop writes it before it would create another.
	unlinked map[domain.LadoSelfIncidentID]domain.LadoTask
}

// New makes a Service. Start runs its loop.
func New(deps Deps) *Service {
	if deps.Clock == nil {
		deps.Clock = time.Now
	}
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	return &Service{
		deps:       deps,
		log:        deps.Log.With(SelfLogAttr),
		every:      svcEvery,
		candidates: map[domain.LadoSelfIncidentID][]domain.IssueID{},
		unlinked:   map[domain.LadoSelfIncidentID]domain.LadoTask{},
	}
}

// Start runs the service's loop until ctx ends: every 60 seconds it files
// the incidents held after their analysis and copies the issue refs of the
// tasks that waited for one. The channel closes once it has stopped.
func (s *Service) Start(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(s.every)
		defer t.Stop()
		for {
			s.svcTick(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	return done
}

// svcTick is one pass of the loop. It does nothing while self-watch or the
// LADO mode is off: the held incidents wait.
func (s *Service) svcTick(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	settings, ok, err := s.deps.Store.EnabledLadoSelfWatch(ctx)
	if err != nil {
		s.svcWarn(ctx, "lado self-watch: read the settings", err)
		return
	}
	if !ok || !s.svcModeOn(ctx, settings.ProjectID) {
		return
	}
	incidents, err := s.deps.Store.ListLadoSelfIncidentsByState(ctx, settings.ProjectID, []domain.LadoSelfIncidentState{
		domain.LadoSelfIncidentAnalyzed, domain.LadoSelfIncidentHeld, domain.LadoSelfIncidentFiled,
	})
	if err != nil {
		s.svcWarn(ctx, "lado self-watch: list the incidents to file", err)
		return
	}
	slices.SortFunc(incidents, func(a, b domain.LadoSelfIncident) int { return cmp.Compare(a.ID, b.ID) })
	for _, inc := range incidents {
		if ctx.Err() != nil {
			return
		}
		switch {
		case inc.State == domain.LadoSelfIncidentFiled:
			if inc.TaskID != "" && inc.IssueRef == "" {
				s.fileCopyIssueRef(ctx, settings, inc)
			}
		case inc.TaskID != "":
			// A task exists: never a second one.
		case inc.State == domain.LadoSelfIncidentAnalyzed:
			s.fileSettle(ctx, inc.ID)
		case svcRefile(inc):
			s.fileSettle(ctx, inc.ID)
		}
	}
}

// svcRefile reports whether the loop files a held incident: one held after
// its analysis (a report or a last failure), not ignored, without a task.
func svcRefile(inc domain.LadoSelfIncident) bool {
	return inc.State == domain.LadoSelfIncidentHeld && !inc.Ignored && inc.TaskID == "" &&
		(inc.Analysis != "" || inc.AnalysisFailure != "")
}

// svcModeOn reports whether the project's LADO mode is on; a failed read
// counts as off and is logged.
func (s *Service) svcModeOn(ctx context.Context, project domain.ProjectID) bool {
	mode, err := s.deps.Store.LadoProjectSettings(ctx, project)
	if err != nil {
		s.svcWarn(ctx, "lado self-watch: read the project's LADO mode", err, "project", project)
		return false
	}
	return mode.LadoMode
}

func (s *Service) svcNow() time.Time { return s.deps.Clock().UTC() }

// svcLanguage is the developer's response language; Korean without one.
func (s *Service) svcLanguage(ctx context.Context) domain.LadoResponseLanguage {
	if s.deps.Language == nil {
		return domain.LadoResponseLanguageKorean
	}
	return s.deps.Language.ResponseLanguage(ctx)
}

// svcNotice queues a notice; the outbox keeps one per key.
func (s *Service) svcNotice(ctx context.Context, n domain.LadoOrchestratorNotice) {
	if s.deps.Notices == nil {
		return
	}
	if _, err := s.deps.Notices.AddLadoOrchestratorNotice(ctx, n); err != nil {
		s.svcWarn(ctx, "lado self-watch: queue a notice", err, "key", n.Key)
	}
}

// svcIncident reads an incident, or fails with
// domain.ErrLadoSelfIncidentNotFound.
func (s *Service) svcIncident(ctx context.Context, id domain.LadoSelfIncidentID) (domain.LadoSelfIncident, error) {
	inc, ok, err := s.deps.Store.LadoSelfIncident(ctx, id)
	if err != nil {
		return domain.LadoSelfIncident{}, errors.Errorf("lado self-watch: read incident %d: %w", int64(id), err)
	}
	if !ok {
		return domain.LadoSelfIncident{}, errors.Errorf("lado self-watch: incident %d: %w", int64(id), domain.ErrLadoSelfIncidentNotFound)
	}
	return inc, nil
}

// svcWarn logs a failure, unless ctx ended.
func (s *Service) svcWarn(ctx context.Context, msg string, err error, args ...any) {
	if ctx.Err() != nil {
		return
	}
	s.log.Warn(msg, append(args, "err", err)...)
}
