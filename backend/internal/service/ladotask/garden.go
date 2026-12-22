package ladotask

// The knowledge gardener's loop (issue #113,
// docs/LJY-PRD/adr/0015-knowledge-archive-and-gardener.md). On the plan
// loop's timer, after the plan workers, LADO asks each project in LADO mode
// whose knowledge folder is its own, every gardenDueInterval, whether its
// knowledge needs tidying (Gardens.GardenDue), requests a run when it does,
// and starts the run's read-only gardener session: one in the whole daemon
// at a time, held like a plan worker by memory, an account at its limit or
// an agent that cannot start, but without a task's alert. The session runs
// the plan workers' agent with the garden stage's model and effort (#103,
// #188), which inherit the plan stage's. LADO then watches it: a
// run that ran past gardenRunTimeout, whose session ended or whose turn
// ended twice around a reminder without a report fails, and the session of
// a run that ended stops. What a session changed before its run failed
// stays. Every step works from the runs the knowledge folder records, so
// after a restart LADO goes on with the runs it finds there. A trigger a run
// left unresolved is held (#188); once a minute LADO reads each project's
// holds and tells the project's orchestrator of each new one.

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoknowledge"
)

const (
	// gardenDueInterval is how often LADO asks one project whether its
	// knowledge needs tidying.
	gardenDueInterval = 30 * time.Minute
	// gardenAttempts is how often LADO tries to start a run's session.
	gardenAttempts = 2
	// gardenRunTimeout is how long a gardener session may run.
	gardenRunTimeout = 60 * time.Minute
	// gardenHoldInterval is how often LADO reads one project's holds.
	gardenHoldInterval = time.Minute
)

// Why a run waits for its session, beside the plan workers' reasons
// (domain.LadoPlanWaitingMemory, domain.LadoWaitingAccountLimited,
// domain.LadoWaitingAgentUnavailable). A project out of LADO mode does not
// wait: its run ends as GardenFailedModeOff.
const (
	// GardenWaitingBusy: another project's gardener runs; one runs at a time.
	GardenWaitingBusy = "gardener_busy"
)

// Failure codes of a gardener run the loop ends.
const (
	GardenFailedSpawn            = "spawn_failed"
	GardenFailedAgentUnsupported = "agent_unsupported"
	GardenFailedTimedOut         = "timed_out"
	GardenFailedEndedNoReport    = "ended_without_report"
	GardenFailedNoReport         = "no_report"
	// GardenFailedEmptyWorklist: the work list emptied between the request
	// and the start, so no session started. The run ends as nothing_to_do.
	GardenFailedEmptyWorklist = ladoknowledge.GardenFailureEmptyWorklist
	// GardenFailedModeOff: the project left LADO mode before the run's
	// session started.
	GardenFailedModeOff = "lado_mode_off"
)

// Gardens is the knowledge gardener's state the loop drives.
// *ladoknowledge.Service implements it.
type Gardens interface {
	GardenDue(ctx context.Context, projectID domain.ProjectID) (string, bool, error)
	RequestGardenRun(ctx context.Context, projectID domain.ProjectID, trigger string) (ladoknowledge.GardenRun, error)
	GardenWorklist(ctx context.Context, projectID domain.ProjectID) (string, error)
	BeginGardenAttempt(ctx context.Context, projectID domain.ProjectID, runID string) (int, error)
	SetGardenWaiting(ctx context.Context, projectID domain.ProjectID, runID, reason string) error
	StartGardenRun(ctx context.Context, projectID domain.ProjectID, runID string, sessionID domain.SessionID, agent ladoknowledge.GardenAgent) error
	FailGardenRun(ctx context.Context, projectID domain.ProjectID, runID, code, detail string) error
	ActiveGardenRuns(ctx context.Context) ([]ladoknowledge.ActiveGardenRun, error)
	Garden(ctx context.Context, projectID domain.ProjectID) (ladoknowledge.GardenView, error)
	GardenHolds(ctx context.Context, projectID domain.ProjectID) ([]ladoknowledge.GardenHold, error)
}

// gardenNotices is the daemon's store as the loop tells an orchestrator of
// a hold. With a Store that does not implement it, LADO tells no one.
type gardenNotices interface {
	AddLadoOrchestratorNotice(ctx context.Context, n domain.LadoOrchestratorNotice) (bool, error)
}

// GardenProjects lists the active projects the loop asks. The daemon's store,
// which Deps.Projects is, implements it; with Projects that does not, LADO
// requests no run itself and only drives the runs the owner requests.
type GardenProjects interface {
	ListProjects(ctx context.Context) ([]domain.ProjectRecord, error)
}

// gardenSession is a run's session the loop has seen, so it stops the
// session once the run ends.
type gardenSession struct {
	project domain.ProjectID
	session domain.SessionID
}

// gardenLoop is what the loop keeps in memory between passes. After a
// restart a session is reminded again and every project asked again.
type gardenLoop struct {
	// seeded: the first pass stopped the sessions of runs that ended while
	// the daemon was down.
	seeded bool
	// asked is when LADO last asked each project GardenDue.
	asked map[domain.ProjectID]time.Time
	// sessions are the sessions of the active runs, by run.
	sessions map[string]gardenSession
	// reminded is when LADO reminded each run's session to report.
	reminded map[string]time.Time
	// holdsRead is when LADO last read each project's holds.
	holdsRead map[domain.ProjectID]time.Time
	// noticed are the notice keys of the holds LADO told each project's
	// orchestrator of. After a restart the notice's key keeps a second
	// notice out.
	noticed map[domain.ProjectID]map[string]bool
}

// DriveKnowledgeGardens takes one step of the knowledge gardener: it stops
// the sessions of runs that ended, watches the running session, starts a
// requested run's session while none runs, and asks the projects not asked
// within gardenDueInterval whether they need a run while no run is active.
// Whatever the pass does, it ends telling the orchestrators of new holds.
func (s *Service) DriveKnowledgeGardens(ctx context.Context) {
	if s.deps.Gardens == nil || s.deps.PlanSessions == nil {
		return
	}
	s.gardenMu.Lock()
	defer s.gardenMu.Unlock()
	defer s.noticeGardenHolds(ctx)
	s.seedGardens(ctx)
	runs, err := s.deps.Gardens.ActiveGardenRuns(ctx)
	if err != nil {
		s.deps.Log.Warn("LADO could not read the knowledge gardener runs", "err", err)
		return
	}
	s.stopEndedGardeners(ctx, runs)
	if len(runs) == 0 {
		if !s.requestDueGarden(ctx) {
			return
		}
		if runs, err = s.deps.Gardens.ActiveGardenRuns(ctx); err != nil {
			s.deps.Log.Warn("LADO could not read the knowledge gardener runs", "err", err)
			return
		}
	}
	now := s.deps.Clock().UTC()
	running := 0
	for _, r := range runs {
		if ctx.Err() != nil {
			return
		}
		if r.Run.SessionID != "" && s.watchGardener(ctx, r, now) {
			running++
		}
	}
	waiting := slices.DeleteFunc(slices.Clone(runs), func(r ladoknowledge.ActiveGardenRun) bool { return r.Run.SessionID != "" })
	slices.SortStableFunc(waiting, func(a, b ladoknowledge.ActiveGardenRun) int { return a.Run.RequestedAt.Compare(b.Run.RequestedAt) })
	settings, err := s.deps.Store.LadoDispatchSettings(ctx)
	if err != nil {
		s.deps.Log.Warn("LADO could not read the Runs settings; the knowledge gardener waits", "err", err)
		return
	}
	for _, r := range waiting {
		if ctx.Err() != nil {
			return
		}
		if running > 0 {
			s.setGardenWaiting(ctx, r, GardenWaitingBusy)
			continue
		}
		if s.startGardener(ctx, r, settings, now) {
			running++
		}
	}
}

// seedGardens, once, stops the session of each project's latest run that
// ended while the daemon was down: the loop stops a run's session after the
// run ends, which it could not do then.
func (s *Service) seedGardens(ctx context.Context) {
	if s.garden.seeded {
		return
	}
	projects, ok := s.gardenProjects(ctx)
	if !ok {
		return
	}
	s.garden.seeded = true
	for _, p := range projects {
		view, err := s.deps.Gardens.Garden(ctx, domain.ProjectID(p.ID))
		if err != nil || len(view.Runs) == 0 || view.Runs[0].SessionID == "" {
			continue
		}
		s.stopSession(ctx, domain.SessionID(view.Runs[0].SessionID))
	}
}

// gardenProjects lists the active projects; ok is false when LADO cannot.
func (s *Service) gardenProjects(ctx context.Context) ([]domain.ProjectRecord, bool) {
	lister, ok := s.deps.Projects.(GardenProjects)
	if !ok {
		return nil, false
	}
	projects, err := lister.ListProjects(ctx)
	if err != nil {
		s.deps.Log.Warn("LADO could not list the projects for the knowledge gardener", "err", err)
		return nil, false
	}
	return projects, true
}

// ladoMode reports whether a project is in LADO mode. A setting LADO cannot
// read counts as off.
func (s *Service) ladoMode(ctx context.Context, projectID domain.ProjectID) bool {
	settings, err := s.deps.Store.LadoProjectSettings(ctx, projectID)
	return err == nil && settings.LadoMode
}

// requestDueGarden asks each project in LADO mode not asked within
// gardenDueInterval whether its knowledge needs tidying, and requests a run
// of the first that does. A run that has nothing to do ends at once and the
// next project is asked. It reports whether a run waits for its session.
func (s *Service) requestDueGarden(ctx context.Context) bool {
	projects, ok := s.gardenProjects(ctx)
	if !ok {
		return false
	}
	now := s.deps.Clock().UTC()
	if s.garden.asked == nil {
		s.garden.asked = map[domain.ProjectID]time.Time{}
	}
	for _, p := range projects {
		if ctx.Err() != nil {
			return false
		}
		id := domain.ProjectID(p.ID)
		if last, ok := s.garden.asked[id]; ok && now.Sub(last) < gardenDueInterval {
			continue
		}
		s.garden.asked[id] = now
		if !s.ladoMode(ctx, id) {
			continue
		}
		trigger, due, err := s.deps.Gardens.GardenDue(ctx, id)
		if err != nil {
			s.deps.Log.Warn("LADO could not tell whether a project's knowledge needs tidying", "project", id, "err", err)
			continue
		}
		if !due {
			continue
		}
		run, err := s.deps.Gardens.RequestGardenRun(ctx, id, trigger)
		if err != nil {
			s.deps.Log.Warn("LADO could not request a knowledge gardener run", "project", id, "trigger", trigger, "err", err)
			continue
		}
		if run.State == ladoknowledge.GardenStateNothingToDo {
			s.deps.Log.Info("LADO found nothing for the knowledge gardener to do", "project", id, "trigger", trigger)
			continue
		}
		s.deps.Log.Info("LADO requested a knowledge gardener run", "project", id, "run", run.ID, "trigger", trigger)
		return true
	}
	return false
}

// noticeGardenHolds reads the holds of each project not read within
// gardenHoldInterval, whether or not it is due or has a run, and tells the
// orchestrator of a project in LADO mode of each hold it was not told of:
// one notice per hold, keyed by the project, trigger and run. A notice LADO
// could not add is tried again on the next read.
func (s *Service) noticeGardenHolds(ctx context.Context) {
	notices, ok := s.deps.Store.(gardenNotices)
	if !ok || ctx.Err() != nil {
		return
	}
	projects, ok := s.gardenProjects(ctx)
	if !ok {
		return
	}
	now := s.deps.Clock().UTC()
	if s.garden.holdsRead == nil {
		s.garden.holdsRead = map[domain.ProjectID]time.Time{}
		s.garden.noticed = map[domain.ProjectID]map[string]bool{}
	}
	var lang domain.LadoResponseLanguage
	langRead := false
	for _, p := range projects {
		if ctx.Err() != nil {
			return
		}
		id := domain.ProjectID(p.ID)
		if last, ok := s.garden.holdsRead[id]; ok && now.Sub(last) < gardenHoldInterval {
			continue
		}
		s.garden.holdsRead[id] = now
		holds, err := s.deps.Gardens.GardenHolds(ctx, id)
		if err != nil {
			s.deps.Log.Debug("LADO could not read a project's knowledge gardener holds", "project", id, "err", err)
			continue
		}
		// Keep only the keys of the holds there are, so the memory stays as
		// small as the holds.
		told := map[string]bool{}
		var fresh []ladoknowledge.GardenHold
		for _, h := range holds {
			key := gardenHoldNoticeKey(id, h)
			if s.garden.noticed[id][key] {
				told[key] = true
				continue
			}
			fresh = append(fresh, h)
		}
		if len(fresh) > 0 && s.ladoMode(ctx, id) {
			if !langRead {
				if s.deps.Language != nil {
					lang = s.deps.Language.ResponseLanguage(ctx)
				}
				langRead = true
			}
			for _, h := range fresh {
				key := gardenHoldNoticeKey(id, h)
				if _, err := notices.AddLadoOrchestratorNotice(context.WithoutCancel(ctx), domain.LadoOrchestratorNotice{
					ProjectID: id, Key: key, Text: domain.LadoNoticeGardenHeldIn(lang, h.Trigger, h.Reason, h.Until),
					OccurredAt: h.Since, CreatedAt: now,
				}); err != nil {
					s.deps.Log.Warn("LADO could not tell the orchestrator of a knowledge gardener hold", "project", id, "key", key, "err", err)
					continue
				}
				told[key] = true
			}
		}
		if len(told) == 0 {
			delete(s.garden.noticed, id)
		} else {
			s.garden.noticed[id] = told
		}
	}
}

// gardenHoldNoticeKey is a hold's notice key.
func gardenHoldNoticeKey(project domain.ProjectID, h ladoknowledge.GardenHold) string {
	return fmt.Sprintf("garden_held:%s:%s:%s", project, h.Trigger, h.RunID)
}

// setGardenWaiting records why a run waits, when it changed.
func (s *Service) setGardenWaiting(ctx context.Context, r ladoknowledge.ActiveGardenRun, reason string) {
	if r.Run.WaitingReason == reason {
		return
	}
	if err := s.deps.Gardens.SetGardenWaiting(ctx, r.ProjectID, r.Run.ID, reason); err != nil {
		s.deps.Log.Warn("LADO could not record why a knowledge gardener run waits", "project", r.ProjectID, "run", r.Run.ID, "err", err)
	}
}

// startGardener starts a requested run's session when memory, the account
// and the agent allow, and records why it waits otherwise. A run of a project
// out of LADO mode ends as GardenFailedModeOff. A session
// AO started for the run's last attempt, before a restart or a lost reply,
// is the run's. It reports whether a session runs now.
func (s *Service) startGardener(ctx context.Context, r ladoknowledge.ActiveGardenRun, settings domain.LadoDispatchSettings, now time.Time) bool {
	project, run := r.ProjectID, r.Run
	if run.Attempts > 0 {
		id := domain.LadoGardenerClientRequestID(project, run.ID, run.Attempts)
		rec, found, err := s.deps.PlanSessions.SessionByClientRequest(ctx, id)
		if err == nil && found && rec.ClientRequestCommitted && rec.ClientRequestHash == domain.LadoGardenerHash(id) {
			worker, _ := s.projectAgent(ctx, project, domain.LadoStageGarden)
			return s.recordGardener(ctx, r, rec.ID, worker)
		}
	}
	switch mode, err := s.deps.Store.LadoProjectSettings(ctx, project); {
	case err != nil:
		s.deps.Log.Warn("LADO could not read the project's settings; the knowledge gardener tries again", "project", project, "run", run.ID, "err", err)
		return false
	case !mode.LadoMode:
		// Its gardener could write nothing, and a run that waited for the
		// mode would hold every other project's runs: end it.
		s.failGardener(ctx, project, run.ID, "", GardenFailedModeOff, "LADO mode is off for the project")
		return false
	}
	var hold planHold
	switch {
	case settings.HoldOnMemoryTight && s.deps.Queue != nil && s.deps.Queue.MemoryTight(ctx):
		hold.reason = domain.LadoPlanWaitingMemory
	default:
		hold = s.gardenerHold(ctx, project, now)
	}
	if waiting := hold.reason; waiting != "" {
		s.setGardenWaiting(ctx, r, waiting)
		return false
	}
	worker, err := s.projectAgent(ctx, project, domain.LadoStageGarden)
	var stageErr planStageReadError
	switch {
	case errors.As(err, &stageErr):
		s.deps.Log.Warn("LADO could not read the stage settings; the knowledge gardener waits", "project", project, "run", run.ID, "err", err)
		return false
	case err != nil:
		s.failGardener(ctx, project, run.ID, "", GardenFailedAgentUnsupported, err.Error())
		return false
	case !planWorkerAgentSupported(worker.Harness):
		s.failGardener(ctx, project, run.ID, "", GardenFailedAgentUnsupported, fmt.Sprintf("LADO cannot keep %s read-only as a knowledge gardener", worker.Harness))
		return false
	}
	if run.Attempts >= gardenAttempts {
		s.failGardener(ctx, project, run.ID, "", GardenFailedSpawn, "the knowledge gardener did not start")
		return false
	}
	worklist, err := s.deps.Gardens.GardenWorklist(ctx, project)
	if err != nil {
		s.deps.Log.Warn("LADO could not read the knowledge gardener's work list; it tries again", "project", project, "run", run.ID, "err", err)
		return false
	}
	if strings.TrimSpace(worklist) == "" {
		s.failGardener(ctx, project, run.ID, "", GardenFailedEmptyWorklist, "the work list was empty when the session would start")
		return false
	}
	attempt, err := s.deps.Gardens.BeginGardenAttempt(ctx, project, run.ID)
	if err != nil {
		s.deps.Log.Warn("LADO could not count a knowledge gardener start", "project", project, "run", run.ID, "err", err)
		return false
	}
	id := domain.LadoGardenerClientRequestID(project, run.ID, attempt)
	session, err := s.spawnPlanWorker(ctx, ports.SpawnConfig{
		ProjectID:         project,
		ClientRequestID:   id,
		ClientRequestHash: domain.LadoGardenerHash(id),
		Kind:              domain.KindWorker,
		Harness:           worker.Harness,
		Prompt:            gardenerPrompt(project, run, worklist),
		AgentConfig:       worker.Config,
		AgentAccountID:    hold.account,
		RequestedMode:     domain.SessionModeChat,
		DisplayName:       gardenerName(project),
	})
	if err != nil {
		s.deps.Log.Warn("LADO could not start a knowledge gardener", "project", project, "run", run.ID, "attempt", attempt, "err", err)
		if attempt >= gardenAttempts {
			s.failGardener(ctx, project, run.ID, "", GardenFailedSpawn, errorMessage(err))
		}
		return false
	}
	return s.recordGardener(ctx, r, session, worker)
}

// gardenerHold is planWorkerHold for a gardener of a project, checked with
// the garden stage's model: its account at its limit or its agent that
// cannot start holds it, with no task to alert. A gardener started on
// another account is only logged: its start has no audit event.
func (s *Service) gardenerHold(ctx context.Context, project domain.ProjectID, now time.Time) planHold {
	hold, harness, cause := s.stageHold(ctx, project, domain.LadoStageGarden, now)
	if cause != nil {
		s.deps.Log.Debug("LADO checked a knowledge gardener's account and agent", "project", project, "agent", harness, "waiting", hold.reason, "err", cause)
	}
	if hold.reason == "" && hold.account != "" {
		s.deps.Log.Info("LADO starts a knowledge gardener on another account: its default account is at its limit", "project", project,
			"agent", harness, "account", hold.accountKey, "limitedAccount", hold.limitedAccount)
	}
	return hold
}

// recordGardener records the session a run started; a run that moved on
// meanwhile stops it. It reports whether the session runs for the run.
func (s *Service) recordGardener(ctx context.Context, r ladoknowledge.ActiveGardenRun, session domain.SessionID, worker planWorker) bool {
	agent := ladoknowledge.GardenAgent{
		Harness: string(worker.Harness), Model: worker.Config.Model, Effort: worker.Config.Effort, ModelSource: string(worker.Source),
	}
	if err := s.deps.Gardens.StartGardenRun(ctx, r.ProjectID, r.Run.ID, session, agent); err != nil {
		s.deps.Log.Warn("LADO could not record a knowledge gardener's session; it stops it", "project", r.ProjectID, "run", r.Run.ID, "session", session, "err", err)
		s.stopSession(ctx, session)
		return false
	}
	s.rememberGardener(r.Run.ID, r.ProjectID, session)
	s.deps.Log.Info("LADO started a knowledge gardener", "project", r.ProjectID, "run", r.Run.ID, "session", session)
	return true
}

// watchGardener moves a running gardener on: it fails a run past
// gardenRunTimeout, one whose session ended, and one whose session's turn
// ended again after a reminder to report. It reports whether the run still
// runs.
func (s *Service) watchGardener(ctx context.Context, r ladoknowledge.ActiveGardenRun, now time.Time) bool {
	run := r.Run
	id := domain.SessionID(run.SessionID)
	s.rememberGardener(run.ID, r.ProjectID, id)
	session := s.planSession(ctx, id)
	started := cmp.Or(run.StartedAt, run.RequestedAt)
	switch {
	case now.Sub(started) > gardenRunTimeout:
		s.failGardener(ctx, r.ProjectID, run.ID, id, GardenFailedTimedOut, fmt.Sprintf("the knowledge gardener ran past %s", gardenRunTimeout))
		return false
	case session.ended():
		s.failGardener(ctx, r.ProjectID, run.ID, id, GardenFailedEndedNoReport, "the knowledge gardener's session ended without a report")
		return false
	case !session.idleSince(started, now):
		return true
	}
	reminded := s.garden.reminded[run.ID]
	if reminded.IsZero() {
		if err := s.deps.PlanSessions.Send(ctx, id, gardenerReminder()); err != nil {
			s.deps.Log.Debug("LADO could not remind a knowledge gardener", "project", r.ProjectID, "run", run.ID, "err", err)
			return true
		}
		if s.garden.reminded == nil {
			s.garden.reminded = map[string]time.Time{}
		}
		s.garden.reminded[run.ID] = now
		return true
	}
	if session.idleSince(reminded, now) {
		s.failGardener(ctx, r.ProjectID, run.ID, id, GardenFailedNoReport, "the knowledge gardener's turn ended twice without a report")
		return false
	}
	return true
}

// failGardener ends a run with code and stops its session. What the session
// changed stays.
func (s *Service) failGardener(ctx context.Context, project domain.ProjectID, runID string, session domain.SessionID, code, detail string) {
	if err := s.deps.Gardens.FailGardenRun(context.WithoutCancel(ctx), project, runID, code, detail); err != nil {
		s.deps.Log.Warn("LADO could not record a failed knowledge gardener run", "project", project, "run", runID, "err", err)
		return
	}
	s.deps.Log.Info("LADO ended a knowledge gardener run", "project", project, "run", runID, "code", code, "detail", detail)
	s.stopSession(ctx, session)
	s.forgetGardener(runID)
}

// stopEndedGardeners stops the sessions of the runs that ended since the
// last pass: a run the session reported on, or one ended elsewhere.
func (s *Service) stopEndedGardeners(ctx context.Context, active []ladoknowledge.ActiveGardenRun) {
	live := map[string]bool{}
	for _, r := range active {
		live[r.Run.ID] = true
	}
	for runID, g := range s.garden.sessions {
		if live[runID] {
			continue
		}
		s.stopSession(ctx, g.session)
		s.forgetGardener(runID)
	}
}

func (s *Service) rememberGardener(runID string, project domain.ProjectID, session domain.SessionID) {
	if s.garden.sessions == nil {
		s.garden.sessions = map[string]gardenSession{}
	}
	s.garden.sessions[runID] = gardenSession{project: project, session: session}
}

func (s *Service) forgetGardener(runID string) {
	delete(s.garden.sessions, runID)
	delete(s.garden.reminded, runID)
}

// gardenerName is a gardener's display name.
func gardenerName(project domain.ProjectID) string {
	name := "지식 정리 " + string(project)
	if utf8.RuneCountInString(name) > maxDisplayNameRunes {
		name = string([]rune(name)[:maxDisplayNameRunes])
	}
	return name
}

// gardenReportExample is the report command as the gardener runs it.
func gardenReportExample() string {
	return domain.LadoKnowledgeCommandExample(domain.LadoKnowledgeCommandGardenReport)
}

// gardenerPrompt is a gardener session's first message: the run, its cap
// and the work list.
func gardenerPrompt(project domain.ProjectID, run ladoknowledge.GardenRun, worklist string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are LADO's knowledge gardener for project %s, run %s (trigger: %s).\n\n", project, run.ID, run.Trigger)
	b.WriteString("Check the notes in the work list below against the code and tidy them as your standing instructions say: " +
		"confirm what still holds, fix what is wrong, merge what overlaps, archive what is out of date. " +
		"Change nothing you are not sure of.\n\n")
	fmt.Fprintf(&b, "This run may change at most %d notes. A merge counts the merged note and each note it archives. "+
		"When LADO answers LADO_KNOWLEDGE_GARDEN_LIMIT, stop changing notes and report.\n\n", run.MaxChanges)
	b.WriteString("## Work list\n\n")
	b.WriteString(strings.TrimSpace(worklist) + "\n\n")
	b.WriteString("## When you are done\n\n")
	b.WriteString("Submit your report once, as YAML, in this form:\n\n")
	b.WriteString(commandBlock(gardenReportExample()) + "\n")
	return b.String()
}

// gardenerReminder reminds a gardener whose turn ended without its report.
func gardenerReminder() string {
	return "LADO is waiting for your knowledge garden report. Submit it once, as YAML; if nothing needs changing, report only keep:\n\n" +
		commandBlock(gardenReportExample()) + "\n"
}
