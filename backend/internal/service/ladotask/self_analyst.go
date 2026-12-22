package ladotask

// LADO fork: self-watch's analysis sessions (issue #170). On the plan loop's
// timer, after the knowledge gardener, LADO starts the read-only analysis
// session of the oldest queued self-watch incident: one in the whole daemon at
// a time, held like a gardener by memory, an account at its limit or an agent
// that cannot start. The session runs the plan stage's agent, model and
// effort, in the rules' permission ceiling. LADO then watches it like a
// gardener: an analysis that ran past the self-watch settings'
// analysisTimeoutMinutes, whose session ended or whose turn ended twice
// around a reminder without a report fails, and the session of an analysis
// that ended stops. Self-watch (service/ladoselfwatch) keeps the incidents
// and decides what a failure leads to; this loop only drives the sessions.
//
// Every log line of the loop carries domain.LadoSelfWatchLogKey, so
// self-watch does not make an incident of its own warnings.

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// SelfAnalyses is self-watch's analysis state the loop drives.
// *ladoselfwatch.Service implements it; the daemon installs it with
// SetSelfAnalyses after it builds both services.
type SelfAnalyses interface {
	// SelfAnalysisQueue reads the self-watch settings and the incidents that
	// wait for an analysis, oldest first, or have one running.
	SelfAnalysisQueue(ctx context.Context) (domain.LadoSelfAnalysisQueue, error)
	// BeginSelfAnalysis counts one start of an incident's analysis and
	// returns the attempt.
	BeginSelfAnalysis(ctx context.Context, id domain.LadoSelfIncidentID) (int, error)
	// StartSelfAnalysis records the session an attempt started.
	StartSelfAnalysis(ctx context.Context, id domain.LadoSelfIncidentID, attempt int, session domain.SessionID) error
	// FailSelfAnalysis ends an incident's analysis attempt with code.
	FailSelfAnalysis(ctx context.Context, id domain.LadoSelfIncidentID, code, detail string) error
	// SelfAnalysisPrompt is an analysis session's first message. It records
	// on the incident the duplicate candidates it lists.
	SelfAnalysisPrompt(ctx context.Context, id domain.LadoSelfIncidentID) (string, error)
}

// SetSelfAnalyses installs self-watch's analysis state. Self-watch is built
// from this service, so the daemon installs it afterwards; until then the
// loop does nothing.
func (s *Service) SetSelfAnalyses(a SelfAnalyses) {
	s.selfMu.Lock()
	defer s.selfMu.Unlock()
	s.selfAnalyses = a
}

// selfAnalystLoop is what the analysis loop keeps in memory between passes.
// After a restart a session is reminded again.
type selfAnalystLoop struct {
	// sessions are the sessions of the running analyses, by incident.
	sessions map[domain.LadoSelfIncidentID]domain.SessionID
	// reminded is when LADO reminded each running analysis to report.
	reminded map[domain.LadoSelfIncidentID]time.Time
}

// selfLog is the loop's logger: its lines carry the self-watch mark.
func (s *Service) selfLog() *slog.Logger {
	return s.deps.Log.With(slog.Bool(domain.LadoSelfWatchLogKey, true))
}

// DriveSelfAnalysts takes one step of self-watch's analysis: it stops the
// sessions of analyses that ended, watches the running session, and starts
// the first queued incident's session, in the order self-watch queued them,
// while none runs. With self-watch off
// it ends every analysis as disabled.
func (s *Service) DriveSelfAnalysts(ctx context.Context) {
	s.selfMu.Lock()
	defer s.selfMu.Unlock()
	analyses := s.selfAnalyses
	if analyses == nil || s.deps.PlanSessions == nil {
		return
	}
	log := s.selfLog()
	queue, err := analyses.SelfAnalysisQueue(ctx)
	if err != nil {
		log.Warn("LADO could not read the self-watch analyses", "err", err)
		return
	}
	s.stopEndedSelfAnalysts(ctx, log, queue.Running)
	if !queue.Settings.Enabled {
		for _, inc := range slices.Concat(queue.Running, queue.Queued) {
			if ctx.Err() != nil {
				return
			}
			s.failSelfAnalysis(ctx, log, analyses, inc.ID, inc.AnalysisSessionID, domain.LadoSelfAnalysisDisabled, "self-watch is off")
		}
		return
	}
	now := s.deps.Clock().UTC()
	running := 0
	for _, inc := range queue.Running {
		if ctx.Err() != nil {
			return
		}
		if inc.AnalysisSessionID != "" && s.watchSelfAnalyst(ctx, log, analyses, inc, queue.Settings, now) {
			running++
		}
	}
	if running > 0 || len(queue.Queued) == 0 {
		return
	}
	settings, err := s.deps.Store.LadoDispatchSettings(ctx)
	if err != nil {
		log.Warn("LADO could not read the Runs settings; the self-watch analysis waits", "err", err)
		return
	}
	for _, inc := range queue.Queued {
		if ctx.Err() != nil {
			return
		}
		started, next := s.startSelfAnalyst(ctx, log, analyses, inc, queue.Settings, settings, now)
		if started || !next {
			return
		}
	}
}

// startSelfAnalyst starts a queued incident's analysis session when memory,
// the account and the agent allow. A session AO started for the incident's
// last attempt, before a restart or a lost reply, and that still runs, is the
// analysis's. started reports whether a session runs now; next whether the
// loop may try the next incident, because this one ended without holding the
// others up.
func (s *Service) startSelfAnalyst(ctx context.Context, log *slog.Logger, analyses SelfAnalyses, inc domain.LadoSelfIncident, self domain.LadoSelfWatchSettings, settings domain.LadoDispatchSettings, now time.Time) (started, next bool) {
	project := cmp.Or(inc.ProjectID, self.ProjectID)
	if inc.AnalysisAttempts > 0 {
		id := domain.LadoSelfAnalystClientRequestID(project, inc.ID, inc.AnalysisAttempts)
		rec, found, err := s.deps.PlanSessions.SessionByClientRequest(ctx, id)
		if err == nil && found && rec.ClientRequestCommitted && rec.ClientRequestHash == domain.LadoSelfAnalystHash(id) &&
			rec.ID != inc.AnalysisSessionID && !s.planSession(ctx, rec.ID).ended() {
			return s.recordSelfAnalyst(ctx, log, analyses, inc, project, inc.AnalysisAttempts, rec.ID), false
		}
	}
	switch mode, err := s.deps.Store.LadoProjectSettings(ctx, project); {
	case err != nil:
		log.Warn("LADO could not read the project's settings; the self-watch analysis tries again", "project", project, "incident", inc.ID, "err", err)
		return false, false
	case !mode.LadoMode:
		// Its session could report nothing LADO keeps: end it.
		s.failSelfAnalysis(ctx, log, analyses, inc.ID, "", domain.LadoSelfAnalysisModeOff, "LADO mode is off for the project")
		return false, true
	}
	var hold planHold
	switch {
	case settings.HoldOnMemoryTight && s.deps.Queue != nil && s.deps.Queue.MemoryTight(ctx):
		hold.reason = domain.LadoPlanWaitingMemory
	default:
		hold = s.selfAnalystHold(ctx, log, project, now)
	}
	if waiting := hold.reason; waiting != "" {
		log.Debug("LADO holds a self-watch analysis", "project", project, "incident", inc.ID, "waiting", waiting)
		return false, false
	}
	worker, err := s.projectAgent(ctx, project, domain.LadoStagePlan)
	var stageErr planStageReadError
	switch {
	case errors.As(err, &stageErr):
		log.Warn("LADO could not read the stage settings; the self-watch analysis waits", "project", project, "incident", inc.ID, "err", err)
		return false, false
	case err != nil:
		s.failSelfAnalysis(ctx, log, analyses, inc.ID, "", domain.LadoSelfAnalysisAgentUnsupported, err.Error())
		return false, true
	case !planWorkerAgentSupported(worker.Harness):
		s.failSelfAnalysis(ctx, log, analyses, inc.ID, "", domain.LadoSelfAnalysisAgentUnsupported, fmt.Sprintf("LADO cannot keep %s read-only as a self-watch analyst", worker.Harness))
		return false, true
	}
	if inc.AnalysisAttempts >= domain.LadoSelfAnalysisMaxAttempts {
		s.failSelfAnalysis(ctx, log, analyses, inc.ID, "", domain.LadoSelfAnalysisSpawnFailed, "the self-watch analysis session did not start")
		return false, true
	}
	prompt, err := analyses.SelfAnalysisPrompt(ctx, inc.ID)
	if err != nil {
		log.Warn("LADO could not write the self-watch analysis prompt; it tries again", "project", project, "incident", inc.ID, "err", err)
		return false, false
	}
	attempt, err := analyses.BeginSelfAnalysis(ctx, inc.ID)
	if err != nil {
		log.Warn("LADO could not count a self-watch analysis start", "project", project, "incident", inc.ID, "err", err)
		return false, false
	}
	id := domain.LadoSelfAnalystClientRequestID(project, inc.ID, attempt)
	session, err := s.spawnPlanWorker(ctx, ports.SpawnConfig{
		ProjectID:         project,
		ClientRequestID:   id,
		ClientRequestHash: domain.LadoSelfAnalystHash(id),
		Kind:              domain.KindWorker,
		Harness:           worker.Harness,
		Prompt:            prompt,
		AgentConfig:       worker.Config,
		AgentAccountID:    hold.account,
		RequestedMode:     domain.SessionModeChat,
		DisplayName:       selfAnalystName(inc.ID),
	})
	if err != nil {
		log.Warn("LADO could not start a self-watch analysis session", "project", project, "incident", inc.ID, "attempt", attempt, "err", err)
		if attempt >= domain.LadoSelfAnalysisMaxAttempts {
			s.failSelfAnalysis(ctx, log, analyses, inc.ID, "", domain.LadoSelfAnalysisSpawnFailed, errorMessage(err))
		}
		return false, false
	}
	return s.recordSelfAnalyst(ctx, log, analyses, inc, project, attempt, session), false
}

// selfAnalystHold is gardenerHold for an analysis session, checked with the
// plan stage's model it runs: its account at its limit or its agent that
// cannot start holds it, with no task to alert. A session started on another
// account is only logged: its start has no audit event.
func (s *Service) selfAnalystHold(ctx context.Context, log *slog.Logger, project domain.ProjectID, now time.Time) planHold {
	hold, harness, cause := s.stageHold(ctx, project, domain.LadoStagePlan, now)
	if cause != nil {
		log.Debug("LADO checked a self-watch analysis's account and agent", "project", project, "agent", harness, "waiting", hold.reason, "err", cause)
	}
	if hold.reason == "" && hold.account != "" {
		log.Info("LADO starts a self-watch analysis on another account: its default account is at its limit", "project", project,
			"agent", harness, "account", hold.accountKey, "limitedAccount", hold.limitedAccount)
	}
	return hold
}

// recordSelfAnalyst records the session an attempt started; an incident that
// moved on meanwhile stops it. It reports whether the session runs for the
// incident.
func (s *Service) recordSelfAnalyst(ctx context.Context, log *slog.Logger, analyses SelfAnalyses, inc domain.LadoSelfIncident, project domain.ProjectID, attempt int, session domain.SessionID) bool {
	if err := analyses.StartSelfAnalysis(ctx, inc.ID, attempt, session); err != nil {
		log.Warn("LADO could not record a self-watch analysis session; it stops it", "project", project, "incident", inc.ID, "session", session, "err", err)
		s.stopSelfSession(ctx, log, session)
		return false
	}
	s.rememberSelfAnalyst(inc.ID, session)
	log.Info("LADO started a self-watch analysis", "project", project, "incident", inc.ID, "attempt", attempt, "session", session)
	return true
}

// watchSelfAnalyst moves a running analysis on: it fails one past the
// settings' timeout, one whose session ended, and one whose session's turn
// ended again after a reminder to report. It reports whether the analysis
// still runs.
func (s *Service) watchSelfAnalyst(ctx context.Context, log *slog.Logger, analyses SelfAnalyses, inc domain.LadoSelfIncident, self domain.LadoSelfWatchSettings, now time.Time) bool {
	id := inc.AnalysisSessionID
	s.rememberSelfAnalyst(inc.ID, id)
	session := s.planSession(ctx, id)
	started := cmp.Or(inc.AnalysisStartedAt, inc.UpdatedAt)
	timeout := self.AnalysisTimeout()
	switch {
	case now.Sub(started) > timeout:
		s.failSelfAnalysis(ctx, log, analyses, inc.ID, id, domain.LadoSelfAnalysisTimedOut, fmt.Sprintf("the self-watch analysis ran past %s", timeout))
		return false
	case session.ended():
		s.failSelfAnalysis(ctx, log, analyses, inc.ID, id, domain.LadoSelfAnalysisEndedWithoutReport, "the self-watch analysis session ended without a report")
		return false
	case !session.idleSince(started, now):
		return true
	}
	reminded := s.selfLoop.reminded[inc.ID]
	if reminded.IsZero() {
		if err := s.deps.PlanSessions.Send(ctx, id, selfAnalysisReminder(inc.ID)); err != nil {
			log.Debug("LADO could not remind a self-watch analysis session", "incident", inc.ID, "err", err)
			return true
		}
		if s.selfLoop.reminded == nil {
			s.selfLoop.reminded = map[domain.LadoSelfIncidentID]time.Time{}
		}
		s.selfLoop.reminded[inc.ID] = now
		return true
	}
	if session.idleSince(reminded, now) {
		s.failSelfAnalysis(ctx, log, analyses, inc.ID, id, domain.LadoSelfAnalysisNoReport, "the self-watch analysis session's turn ended twice without a report")
		return false
	}
	return true
}

// failSelfAnalysis ends an incident's analysis attempt with code and stops its
// session.
func (s *Service) failSelfAnalysis(ctx context.Context, log *slog.Logger, analyses SelfAnalyses, id domain.LadoSelfIncidentID, session domain.SessionID, code, detail string) {
	if err := analyses.FailSelfAnalysis(context.WithoutCancel(ctx), id, code, detail); err != nil {
		log.Warn("LADO could not record a failed self-watch analysis", "incident", id, "code", code, "err", err)
		return
	}
	log.Info("LADO ended a self-watch analysis", "incident", id, "code", code, "detail", detail)
	s.stopSelfSession(ctx, log, session)
	s.forgetSelfAnalyst(id)
}

// stopEndedSelfAnalysts stops the sessions of the analyses that ended since
// the last pass: one the session reported on, or one ended elsewhere.
func (s *Service) stopEndedSelfAnalysts(ctx context.Context, log *slog.Logger, running []domain.LadoSelfIncident) {
	live := map[domain.LadoSelfIncidentID]domain.SessionID{}
	for _, inc := range running {
		live[inc.ID] = inc.AnalysisSessionID
	}
	for id, session := range s.selfLoop.sessions {
		if current, ok := live[id]; ok && current == session {
			continue
		}
		s.stopSelfSession(ctx, log, session)
		s.forgetSelfAnalyst(id)
	}
}

// stopSelfSession is stopSession with the loop's logger.
func (s *Service) stopSelfSession(ctx context.Context, log *slog.Logger, id domain.SessionID) {
	if id == "" {
		return
	}
	if session := s.planSession(ctx, id); session.ended() {
		return
	}
	if err := s.deps.PlanSessions.Stop(context.WithoutCancel(ctx), id); err != nil {
		log.Warn("LADO could not stop a self-watch analysis session", "session", id, "err", err)
	}
}

func (s *Service) rememberSelfAnalyst(id domain.LadoSelfIncidentID, session domain.SessionID) {
	if s.selfLoop.sessions == nil {
		s.selfLoop.sessions = map[domain.LadoSelfIncidentID]domain.SessionID{}
	}
	if s.selfLoop.sessions[id] != session {
		delete(s.selfLoop.reminded, id)
	}
	s.selfLoop.sessions[id] = session
}

func (s *Service) forgetSelfAnalyst(id domain.LadoSelfIncidentID) {
	delete(s.selfLoop.sessions, id)
	delete(s.selfLoop.reminded, id)
}

// selfAnalystName is an analysis session's display name.
func selfAnalystName(id domain.LadoSelfIncidentID) string {
	name := "자가 개선 분석 #" + id.String()
	if utf8.RuneCountInString(name) > maxDisplayNameRunes {
		name = string([]rune(name)[:maxDisplayNameRunes])
	}
	return name
}

// selfAnalysisReminder reminds an analysis session whose turn ended without
// its report.
func selfAnalysisReminder(id domain.LadoSelfIncidentID) string {
	return "LADO is waiting for your self-watch analysis report on incident " + id.String() +
		". Submit it once, in this form:\n\n" + commandBlock(domain.LadoSelfReportCommandExample(id)) + "\n"
}
