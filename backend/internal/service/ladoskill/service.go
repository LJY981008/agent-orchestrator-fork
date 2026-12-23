// Package ladoskill checks whether LADO workers read the skills their plan
// named and collects the skill notes they report (LADO fork, issue #236).
//
// The read check: once a minute (ScanSkillUse, called from the watch loop)
// it reads on, from the stored offset, the transcripts of the sessions of
// every task that is not merged, for the skills the approved plan names for
// the steps each session does (domain.LadoPlanSkills) and the skills the
// session reported reading beyond the plan. A session of a task that merged
// or closed, or whose session ended, is read once more and then left. The
// reads are stored with the scan's offset (store/lado_skill_store.go), so a
// read stays even when the skill or the transcript goes later. SkillUse
// shows them for every session of one plan approval.
//
// The notes: the skills section of a session's evidence file
// (ladoverify.SkillReports) is stored as the session's waiting notes. Once the
// session's PR merges they open, and the project's skill upkeep card lists
// them; a closed PR or a cancelled task drops them. The developer dismisses
// one or creates one upkeep task (ladotask.CreateFromSkillUpkeep) for the
// open ones, which assigns them; the upkeep task's merge finishes them and its
// cancellation opens them again.
//
// A workspace project (#239) has the skills of its root folder and of each
// registered child (ladosetup.SkillList). A name is read for, shown and
// stored as the repository it resolves to (repo.go); a note waits for its
// own repository's PR, and each repository gets its own upkeep task. A
// project without a skill list (known=false), such as a scratch project, has
// none of this.
package ladoskill

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// Store is what the service reads and writes (*sqlite.Store).
type Store interface {
	ListLadoTasksToObserve(ctx context.Context) ([]domain.LadoTask, error)
	LadoTask(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error)
	LadoExecution(ctx context.Context, session domain.SessionID) (domain.LadoExecution, bool, error)
	LadoExecutionsForEntry(ctx context.Context, entry domain.LadoQueueEntryID) ([]domain.LadoExecution, error)
	ListLadoSessionTranscriptSources(ctx context.Context, session domain.SessionID) ([]domain.LadoTranscriptSource, error)
	ListProjects(ctx context.Context) ([]domain.ProjectRecord, error)
	ListWorkspaceRepos(ctx context.Context, projectID string) ([]domain.WorkspaceRepoRecord, error)

	LadoSkillScans(ctx context.Context, session domain.SessionID) ([]domain.LadoSkillScan, error)
	SaveLadoSkillScan(ctx context.Context, scan domain.LadoSkillScan, reads []domain.LadoSkillReadRecord) error
	LadoSkillReads(ctx context.Context, session domain.SessionID) ([]domain.LadoSkillReadRecord, error)
	ReplaceLadoSkillNotes(ctx context.Context, session domain.SessionID, notes []domain.LadoSkillNote) error
	LadoSkillNotes(ctx context.Context, project domain.ProjectID) ([]domain.LadoSkillNote, error)
	LadoSkillNotesOfSession(ctx context.Context, session domain.SessionID) ([]domain.LadoSkillNote, error)
	MoveLadoSkillNotes(ctx context.Context, ids []domain.LadoSkillNoteID, from, to domain.LadoSkillNoteState,
		assignedTask domain.LadoTaskID) (int, error)
}

// Plans reads the plan a revision pinned.
type Plans interface {
	SkillPlan(ctx context.Context, id domain.LadoPlanRevisionID) (domain.LadoPlan, error)
}

// References lists the skills of a project with the repositories they were
// read from; known is false for a project that has no list, such as a
// scratch project (ladosetup.Service).
type References interface {
	SkillList(ctx context.Context, projectID domain.ProjectID) (list domain.LadoSkillList, known bool, err error)
}

// Upkeep creates the skill upkeep issue and its task (ladotask.Service).
type Upkeep interface {
	CreateFromSkillUpkeep(ctx context.Context, in ladotask.SkillUpkeepInput) (domain.LadoTask, error)
}

// Language is the developer's response language, which the upkeep issue is
// written in.
type Language interface {
	ResponseLanguage(ctx context.Context) domain.LadoResponseLanguage
}

// Deps are the service's collaborators. Store, Plans and References are
// required; Upkeep only for CreateSkillUpkeep. Language nil writes Korean;
// Clock and Log default to the wall clock and slog's default logger.
type Deps struct {
	Store      Store
	Plans      Plans
	References References
	Upkeep     Upkeep
	Language   Language
	Clock      func() time.Time
	Log        *slog.Logger
}

// maxPlans bounds the parsed plans the service keeps; a plan revision never
// changes, so it is kept until the cache is full and then cleared.
const maxPlans = 256

// Service checks skill reads and collects skill notes.
type Service struct {
	deps Deps

	mu sync.Mutex
	// plans holds the parsed plans by revision.
	plans map[domain.LadoPlanRevisionID]domain.LadoPlan
	// finished are the tasks that merged or closed and whose sessions this
	// daemon read the last time.
	finished map[domain.LadoTaskID]bool
	// upkeep serialises the upkeep requests of a project.
	upkeep map[domain.ProjectID]*sync.Mutex
}

// New builds the service.
func New(deps Deps) *Service {
	if deps.Clock == nil {
		deps.Clock = time.Now
	}
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	return &Service{
		deps:     deps,
		plans:    map[domain.LadoPlanRevisionID]domain.LadoPlan{},
		finished: map[domain.LadoTaskID]bool{},
		upkeep:   map[domain.ProjectID]*sync.Mutex{},
	}
}

// plan returns the revision's parsed plan.
func (s *Service) plan(ctx context.Context, id domain.LadoPlanRevisionID) (domain.LadoPlan, error) {
	s.mu.Lock()
	plan, ok := s.plans[id]
	s.mu.Unlock()
	if ok {
		return plan, nil
	}
	plan, err := s.deps.Plans.SkillPlan(ctx, id)
	if err != nil {
		return domain.LadoPlan{}, err
	}
	s.mu.Lock()
	if len(s.plans) >= maxPlans {
		s.plans = map[domain.LadoPlanRevisionID]domain.LadoPlan{}
	}
	s.plans[id] = plan
	s.mu.Unlock()
	return plan, nil
}

// projectLock is the lock of a project's upkeep requests.
func (s *Service) projectLock(project domain.ProjectID) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, ok := s.upkeep[project]
	if !ok {
		lock = &sync.Mutex{}
		s.upkeep[project] = lock
	}
	return lock
}

// sessionSkills is the names a session's transcript is read for: the plan's
// skills for its steps, then the extra skills it reported, each once.
func sessionSkills(plan domain.LadoPlan, exec domain.LadoExecution, notes []domain.LadoSkillNote) (named, extra []string) {
	named = domain.LadoPlanSkills(plan, exec.Role, exec.PartID)
	for _, note := range notes {
		if note.Kind != domain.LadoSkillNoteExtra || containsName(named, note.Skill) || containsName(extra, note.Skill) {
			continue
		}
		extra = append(extra, note.Skill)
	}
	return named, extra
}

func containsName(names []string, name string) bool {
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}

// taskFinished reports whether a task's run is over: its PR merged or it
// closed without one. Its sessions are read once more and then left.
func taskFinished(task domain.LadoTask) bool {
	switch task.State() {
	case domain.LadoTaskCompleted, domain.LadoTaskClosedUnmerged, domain.LadoTaskCancelled:
		return true
	}
	return false
}
