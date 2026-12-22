package ladotask

// LADO fork: the completion judge loop (issue #122,
// docs/LJY-PRD/adr/0023-completion-check.md). On the plan loop's timer,
// after the knowledge gardener, LADO:
//
//   - starts a check of the newest done report of each running single or
//     integration execution reported since the settings' ModeSince, unless
//     the mode is off: it reads the commit each of the worker's repositories
//     is at and the paths it has not committed, and fixes the conditions and
//     the mode (observe, or enforce when the run started under enforce). A
//     part's checks are the dispatcher's to start (ladoqueue), before it stops
//     the part's worker.
//   - starts a read-only judge session for each waiting check, as it starts a
//     critic: the completion stage's agent, model and effort (#103), held by
//     memory, an account at its limit or an agent that cannot start, and at
//     most the Runs settings' MaxPlanWorkers judges at a time.
//   - watches each judge: an attempt that ran past
//     domain.LadoCompletionJudgeTimeout, whose session ended or whose turn
//     ended twice around a reminder fails and its session stops; a check
//     whose judges failed domain.LadoCompletionJudgeAttempts times is
//     judge_failed, or escalated when it is enforced.
//   - tells each project's orchestrator once per ModeSince when the observe
//     mode has run domain.LadoCompletionObservation. It never changes the mode.
//
// The judge's verdict comes in through SubmitCompletionVerdict
// (completion_submit.go). Every step works from the checks the store keeps,
// so after a restart LADO goes on with them.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// CompletionStore keeps the completion checks and settings and reads what a
// check is made of. The daemon's store implements it; a Store without it
// runs no completion check.
type CompletionStore interface {
	LadoCompletionSettings(ctx context.Context) (domain.LadoCompletionSettings, error)
	SetLadoCompletionSettings(ctx context.Context, next domain.LadoCompletionSettings, at time.Time, audit ...domain.LadoAuditEvent) (domain.LadoCompletionSettings, error)
	CreateLadoCompletionCheck(ctx context.Context, c domain.LadoCompletionCheck, audit ...domain.LadoAuditEvent) (domain.LadoCompletionCheck, bool, error)
	LadoCompletionCheck(ctx context.Context, id domain.LadoCompletionCheckID) (domain.LadoCompletionCheck, bool, error)
	LadoCompletionCheckByReport(ctx context.Context, sessionID domain.SessionID, reportID string) (domain.LadoCompletionCheck, bool, error)
	StartLadoCompletionJudge(ctx context.Context, id domain.LadoCompletionCheckID, attempts int, model, effort string, at time.Time, audit ...domain.LadoAuditEvent) (bool, error)
	RecordLadoCompletionJudgeSession(ctx context.Context, id domain.LadoCompletionCheckID, attempt int, sessionID domain.SessionID, audit ...domain.LadoAuditEvent) (bool, error)
	RecordLadoCompletionVerdict(ctx context.Context, id domain.LadoCompletionCheckID, v domain.LadoCompletionVerdict, state domain.LadoCompletionState, escalation domain.LadoCompletionEscalation, at time.Time, audit ...domain.LadoAuditEvent) (bool, error)
	SetLadoCompletionCheckState(ctx context.Context, id domain.LadoCompletionCheckID, from, to domain.LadoCompletionState, escalation domain.LadoCompletionEscalation, judgedAt time.Time, audit ...domain.LadoAuditEvent) (bool, error)
	RateLadoCompletionCheck(ctx context.Context, id domain.LadoCompletionCheckID, rating domain.LadoCompletionRating, at time.Time, audit ...domain.LadoAuditEvent) (bool, error)
	LadoCompletionChecksByTask(ctx context.Context, taskID domain.LadoTaskID) ([]domain.LadoCompletionCheck, error)
	LadoCompletionChecksBySession(ctx context.Context, sessionID domain.SessionID) ([]domain.LadoCompletionCheck, error)
	LadoCompletionChecksSince(ctx context.Context, since, until time.Time) ([]domain.LadoCompletionCheck, error)
	OpenLadoCompletionChecks(ctx context.Context) ([]domain.LadoCompletionCheck, error)
	LatestLadoDoneReport(ctx context.Context, sessionID domain.SessionID) (domain.LadoCompletionDone, bool, error)
	// UseLadoPresenceProof and LadoPresenceProofUsed keep each presence
	// proof of an acceptance or a settings change single-use.
	UseLadoPresenceProof(ctx context.Context, proof domain.LadoPresenceProof) error
	LadoPresenceProofUsed(ctx context.Context, nonce string) (bool, error)
	// LiveLadoExecutions and LadoExecution read the executions a check
	// belongs to.
	LiveLadoExecutions(ctx context.Context) ([]domain.LadoExecution, error)
	LadoExecution(ctx context.Context, sessionID domain.SessionID) (domain.LadoExecution, bool, error)
	// ListReportsBySession reads the worker's done note and recent notes for
	// the judge.
	ListReportsBySession(ctx context.Context, id domain.SessionID) ([]domain.ReportRecord, error)
	// AddLadoOrchestratorNotice tells a project's orchestrator that the
	// observation period is over.
	AddLadoOrchestratorNotice(ctx context.Context, n domain.LadoOrchestratorNotice) (bool, error)
}

// completionJudgeNoteRunes caps each report note the judge's first message
// quotes, and completionJudgeNotes how many recent notes it quotes.
const (
	completionJudgeNoteRunes = 4000
	completionJudgeNotes     = 5
)

// completionLoop is what the judge loop keeps in memory between passes.
// After a restart a judge is reminded again and its attempt's time runs from
// its session's creation.
type completionLoop struct {
	// attemptStarted is when each check's current judge attempt started.
	attemptStarted map[domain.LadoCompletionCheckID]time.Time
	// reminded is when LADO reminded each check's current judge.
	reminded map[domain.LadoCompletionCheckID]time.Time
	// noticed is the ModeSince LADO last told the orchestrators about.
	noticed time.Time
}

// completionStore returns the store's completion methods; false when the
// store has none.
func (s *Service) completionStore() (CompletionStore, bool) {
	store, ok := s.deps.Store.(CompletionStore)
	return store, ok
}

// completionGit is the git that reads workers' folders.
func (s *Service) completionGit() CompletionGit {
	if s.deps.CompletionGit != nil {
		return s.deps.CompletionGit
	}
	return execCompletionGit{}
}

// DriveCompletionChecks takes one step of the completion judge loop: it
// starts the checks of new done reports, judges the waiting checks, watches
// the running judges and tells the orchestrators once when the observation
// period is over.
func (s *Service) DriveCompletionChecks(ctx context.Context) {
	store, ok := s.completionStore()
	if !ok || s.deps.PlanSessions == nil {
		return
	}
	s.completionMu.Lock()
	defer s.completionMu.Unlock()
	settings, err := store.LadoCompletionSettings(ctx)
	if err != nil {
		s.deps.Log.Warn("LADO could not read the completion settings; completion checks wait", "err", err)
		return
	}
	if settings.Mode != domain.LadoCompletionOff {
		s.startCompletionChecks(ctx, store, settings)
	}
	s.driveJudges(ctx, store, settings)
	s.noticeObservation(ctx, store, settings)
}

// startCompletionChecks starts a check of the newest done report of each
// running single or integration execution that has none yet.
func (s *Service) startCompletionChecks(ctx context.Context, store CompletionStore, settings domain.LadoCompletionSettings) {
	executions, err := store.LiveLadoExecutions(ctx)
	if err != nil {
		s.deps.Log.Warn("LADO could not list the running executions for completion checks", "err", err)
		return
	}
	for _, exec := range executions {
		if ctx.Err() != nil {
			return
		}
		if exec.Role != domain.LadoRoleSingle && exec.Role != domain.LadoRoleIntegration {
			continue
		}
		if err := s.startCompletionCheck(ctx, store, settings, exec); err != nil {
			s.deps.Log.Warn("LADO could not start a completion check", "session", exec.SessionID, "task", exec.TaskID, "err", err)
		}
	}
}

// startCompletionCheck starts the check of exec's newest done report when it
// was reported at or after ModeSince and has none. An enforced session a
// human accepted gets no more checks.
func (s *Service) startCompletionCheck(ctx context.Context, store CompletionStore, settings domain.LadoCompletionSettings, exec domain.LadoExecution) error {
	done, found, err := store.LatestLadoDoneReport(ctx, exec.SessionID)
	if err != nil || !found || done.At.Before(settings.ModeSince) {
		return err
	}
	if _, found, err := store.LadoCompletionCheckByReport(ctx, exec.SessionID, done.ReportID); err != nil || found {
		return err
	}
	task, found, err := s.deps.Store.LadoTask(ctx, exec.TaskID)
	if err != nil || !found {
		return err
	}
	plan, err := s.executionPlan(ctx, exec)
	if err != nil {
		return err
	}
	session, found, err := s.deps.Store.GetSession(ctx, exec.SessionID)
	if err != nil || !found {
		return err
	}
	folder, err := s.readWorkerFolder(ctx, task.ProjectID, session.Metadata.WorkspacePath, exec.PRRepos)
	if err != nil {
		return err
	}
	multiRepo := len(folder.heads) > 1
	mode := domain.LadoCompletionCheckMode(settings, exec, multiRepo)
	if mode == "" {
		return nil
	}
	if mode == domain.LadoCompletionEnforce {
		checks, err := store.LadoCompletionChecksBySession(ctx, exec.SessionID)
		if err != nil {
			return err
		}
		if domain.LadoCompletionSessionAccepted(checks) {
			return nil
		}
	}
	now := s.deps.Clock().UTC()
	check, err := domain.NewLadoCompletionCheck(domain.LadoCompletionCheckInput{
		ID:                 s.newCompletionCheckID(),
		TaskID:             exec.TaskID,
		ExecutionSessionID: exec.SessionID,
		ReportID:           done.ReportID,
		ReportedAt:         done.At,
		Mode:               mode,
		Role:               exec.Role,
		PartID:             exec.PartID,
		Plan:               plan,
		Heads:              folder.heads,
		Dirty:              folder.dirty,
		Now:                now,
	})
	if err != nil {
		return err
	}
	stored, created, err := store.CreateLadoCompletionCheck(ctx, check, completionEvent(now, "lado", domain.LadoCompletionAuditCheckStarted, check, map[string]any{
		"session": exec.SessionID, "report": done.ReportID, "mode": mode, "role": exec.Role, "heads": folder.heads, "dirty": len(folder.dirty),
	}))
	if err != nil || !created {
		return err
	}
	s.deps.Log.Info("LADO started a completion check", "check", stored.ID, "task", stored.TaskID, "session", exec.SessionID, "mode", mode)
	return nil
}

// executionPlan reads the plan an execution was approved with.
func (s *Service) executionPlan(ctx context.Context, exec domain.LadoExecution) (domain.LadoPlan, error) {
	if s.deps.Blobs == nil {
		return domain.LadoPlan{}, errors.New("LADO keeps no plans here")
	}
	rev, found, err := s.deps.Store.LadoPlanRevision(ctx, exec.PlanRevisionID)
	if err != nil {
		return domain.LadoPlan{}, err
	}
	if !found {
		return domain.LadoPlan{}, errors.Errorf("the execution's plan revision %s is gone", exec.PlanRevisionID)
	}
	content, err := s.deps.Blobs.Get(rev.SHA256, domain.LadoPlanMaxBytes)
	if err != nil {
		return domain.LadoPlan{}, errors.Errorf("read the plan of revision %s: %w", rev.ID, err)
	}
	// The revision was approved, so it has no problems; the conditions need
	// only its steps, acceptance criteria and test commands.
	plan, _ := domain.ParseLadoPlan(content, domain.LadoPlanExpectations{})
	return plan, nil
}

// workerFolder is what LADO read of a worker's folder.
type workerFolder struct {
	heads map[string]string
	dirty []string
}

// readWorkerFolder reads the commit each repository of a worker's folder is
// at and its uncommitted paths: the repositories the plan named (#64), else
// the folder itself, else, in a workspace project's folder that is no
// repository, each child repository.
func (s *Service) readWorkerFolder(ctx context.Context, projectID domain.ProjectID, workspace string, repos []string) (workerFolder, error) {
	if workspace == "" {
		return workerFolder{}, errors.New("the worker's folder is unknown")
	}
	folder := workerFolder{heads: map[string]string{}}
	read := func(relative string) error {
		dir := filepath.Join(workspace, filepath.FromSlash(relative))
		head, err := s.completionGit().Head(ctx, dir)
		if err != nil {
			return errors.Errorf("read the head of %s: %w", dir, err)
		}
		paths, err := s.completionGit().DirtyPaths(ctx, dir)
		if err != nil {
			return errors.Errorf("read the status of %s: %w", dir, err)
		}
		folder.heads[relative] = strings.ToLower(strings.TrimSpace(head))
		for _, p := range paths {
			if relative != "" {
				p = relative + "/" + p
			}
			folder.dirty = append(folder.dirty, p)
		}
		return nil
	}
	if len(repos) > 0 {
		for _, repo := range repos {
			if err := read(strings.Trim(filepath.ToSlash(repo), "/")); err != nil {
				return workerFolder{}, err
			}
		}
		return folder, nil
	}
	rootErr := read("")
	if rootErr == nil {
		return folder, nil
	}
	children, err := s.deps.Projects.ListWorkspaceRepos(ctx, string(projectID))
	if err != nil || len(children) == 0 {
		return workerFolder{}, rootErr
	}
	for _, child := range children {
		if err := read(strings.Trim(filepath.ToSlash(child.RelativePath), "/")); err != nil {
			return workerFolder{}, err
		}
	}
	return folder, nil
}

// driveJudges moves each open check on: it watches the running judges and
// starts the waiting checks' judges, oldest first, while fewer than the Runs
// settings' MaxPlanWorkers judges run and memory, the account and the agent
// allow.
func (s *Service) driveJudges(ctx context.Context, store CompletionStore, settings domain.LadoCompletionSettings) {
	open, err := store.OpenLadoCompletionChecks(ctx)
	if err != nil {
		s.deps.Log.Warn("LADO could not list the open completion checks", "err", err)
		return
	}
	s.forgetClosedJudges(open)
	if len(open) == 0 {
		return
	}
	runs, err := s.deps.Store.LadoDispatchSettings(ctx)
	if err != nil {
		s.deps.Log.Warn("LADO could not read the Runs settings; completion judges wait", "err", err)
		return
	}
	now := s.deps.Clock().UTC()
	running := 0
	var due []domain.LadoCompletionCheck
	for _, check := range open {
		if ctx.Err() != nil {
			return
		}
		if check.State == domain.LadoCompletionJudging {
			if s.watchJudge(ctx, store, settings, check, now) {
				running++
				continue
			}
			// The attempt failed: a later attempt starts below, or the
			// check closed.
			fresh, found, err := store.LadoCompletionCheck(ctx, check.ID)
			if err != nil || !found || !fresh.State.Open() {
				continue
			}
			check = fresh
		}
		due = append(due, check)
	}
	for _, check := range due {
		if ctx.Err() != nil {
			return
		}
		if running >= max(runs.MaxPlanWorkers, 1) {
			return
		}
		if s.startJudge(ctx, store, settings, runs, check, now) {
			running++
		}
	}
}

// watchJudge reports whether a judging check's current judge still runs.
// An attempt that failed, as one whose session never started, ended, ran
// past its time or stayed quiet after a reminder, stops its session; the
// check fails once its attempts are spent, and else waits for its next
// attempt (startJudge).
func (s *Service) watchJudge(ctx context.Context, store CompletionStore, settings domain.LadoCompletionSettings, check domain.LadoCompletionCheck, now time.Time) bool {
	session := check.JudgeSessionID
	if session == "" {
		id := domain.LadoJudgeClientRequestID(check.ID, check.Attempts)
		rec, found, err := s.deps.PlanSessions.SessionByClientRequest(ctx, id)
		if err != nil {
			// Nothing is known: wait for the next pass.
			return true
		}
		if !found || !rec.ClientRequestCommitted || rec.ClientRequestHash != domain.LadoCompletionJudgeHash(id) {
			s.judgeAttemptFailed(ctx, store, settings, check, "the judge did not start", now)
			return false
		}
		if ok, err := store.RecordLadoCompletionJudgeSession(ctx, check.ID, check.Attempts, rec.ID); err != nil || !ok {
			return true
		}
		session = rec.ID
	}
	judge := s.planSession(ctx, session)
	started := s.judgeAttemptStarted(check, judge)
	switch {
	case judge.ended():
		s.judgeAttemptFailed(ctx, store, settings, check, "the judge's session ended without a verdict", now)
		return false
	case now.Sub(started) > domain.LadoCompletionJudgeTimeout:
		s.judgeAttemptFailed(ctx, store, settings, check, fmt.Sprintf("no verdict within %s", domain.LadoCompletionJudgeTimeout), now)
		return false
	case !judge.idleSince(started, now):
		return true
	}
	reminded := s.completion.reminded[check.ID]
	if reminded.IsZero() {
		if err := s.deps.PlanSessions.Send(ctx, session, judgeReminder(check.ID)); err != nil {
			s.deps.Log.Debug("LADO could not remind a completion judge", "check", check.ID, "err", err)
			return true
		}
		if s.completion.reminded == nil {
			s.completion.reminded = map[domain.LadoCompletionCheckID]time.Time{}
		}
		s.completion.reminded[check.ID] = now
		return true
	}
	if judge.idleSince(reminded, now) {
		s.judgeAttemptFailed(ctx, store, settings, check, "the judge's turn ended twice without a verdict", now)
		return false
	}
	return true
}

// judgeAttemptStarted is when the check's current attempt started: as LADO
// recorded it, else when its session was made, else the check's first start.
func (s *Service) judgeAttemptStarted(check domain.LadoCompletionCheck, judge planSession) time.Time {
	if at, ok := s.completion.attemptStarted[check.ID]; ok {
		return at
	}
	if judge.found && !judge.record.CreatedAt.IsZero() {
		return judge.record.CreatedAt
	}
	return check.StartedAt
}

// judgeAttemptFailed stops a failed attempt's session; a check whose
// attempts are spent fails (failJudging).
func (s *Service) judgeAttemptFailed(ctx context.Context, store CompletionStore, settings domain.LadoCompletionSettings, check domain.LadoCompletionCheck, reason string, now time.Time) {
	s.stopSession(ctx, check.JudgeSessionID)
	s.forgetJudge(check.ID)
	s.deps.Log.Debug("LADO's completion judge failed", "check", check.ID, "attempt", check.Attempts, "reason", reason)
	if check.Attempts >= domain.LadoCompletionJudgeAttempts {
		s.failJudging(ctx, store, settings, check, reason, now)
	}
}

// failJudging ends a check whose judges failed: judge_failed, or escalated
// (judge_failed) with its alert when it is enforced now and its session not
// accepted. An enforce check of a run no longer enforced records the
// release.
func (s *Service) failJudging(ctx context.Context, store CompletionStore, settings domain.LadoCompletionSettings, check domain.LadoCompletionCheck, reason string, now time.Time) {
	outcome, err := s.completionOutcome(ctx, store, settings, check)
	if err != nil {
		s.deps.Log.Warn("LADO could not tell whether a completion check is enforced; it tries again", "check", check.ID, "err", err)
		return
	}
	to, escalation := domain.LadoCompletionJudgeFailed, domain.LadoCompletionEscalation("")
	audit := []domain.LadoAuditEvent{completionEvent(now, "lado", domain.LadoCompletionAuditVerdict, check, map[string]any{
		"state": domain.LadoCompletionJudgeFailed, "reason": reason, "attempts": check.Attempts,
	})}
	if outcome.enforced && !outcome.accepted {
		to, escalation = domain.LadoCompletionEscalated, domain.LadoCompletionJudgeFailedEscalation
		audit = append(audit, completionEvent(now, "lado", domain.LadoCompletionAuditEscalated, check, map[string]any{"escalation": escalation}))
	}
	if outcome.released {
		audit = append(audit, completionEvent(now, "lado", domain.LadoCompletionAuditReleased, check, nil))
	}
	ok, err := store.SetLadoCompletionCheckState(ctx, check.ID, check.State, to, escalation, now, audit...)
	if err != nil || !ok {
		if err != nil {
			s.deps.Log.Warn("LADO could not record a failed completion check", "check", check.ID, "err", err)
		}
		return
	}
	s.deps.Log.Info("LADO's completion judges failed", "check", check.ID, "state", to)
	if to == domain.LadoCompletionEscalated {
		s.raiseCompletionAlert(ctx, store, check, escalation, now)
	}
}

// startJudge starts the next judge attempt of an open check when memory, the
// account and the agent allow. It reports whether a judge runs now.
func (s *Service) startJudge(ctx context.Context, store CompletionStore, settings domain.LadoCompletionSettings, runs domain.LadoDispatchSettings, check domain.LadoCompletionCheck, now time.Time) bool {
	if check.Attempts >= domain.LadoCompletionJudgeAttempts {
		s.failJudging(ctx, store, settings, check, "the judge did not start", now)
		return false
	}
	task, found, err := s.deps.Store.LadoTask(ctx, check.TaskID)
	if err != nil || !found {
		return false
	}
	if runs.HoldOnMemoryTight && s.deps.Queue != nil && s.deps.Queue.MemoryTight(ctx) {
		return false
	}
	hold := s.planWorkerHold(ctx, task, domain.LadoStageCompletion, now)
	if hold.reason != "" {
		return false
	}
	worker, err := s.projectAgent(ctx, task.ProjectID, domain.LadoStageCompletion)
	var stageErr planStageReadError
	switch {
	case errors.As(err, &stageErr):
		s.deps.Log.Warn("LADO could not read the stage settings; the completion judge waits", "check", check.ID, "err", err)
		return false
	case err != nil:
		s.failJudging(ctx, store, settings, check, err.Error(), now)
		return false
	case !planWorkerAgentSupported(worker.Harness):
		s.failJudging(ctx, store, settings, check, fmt.Sprintf("LADO cannot keep %s read-only as a completion judge", worker.Harness), now)
		return false
	}
	prompt, err := s.judgePrompt(ctx, store, check)
	if err != nil {
		s.deps.Log.Warn("LADO could not prepare a completion judge's message; it tries again", "check", check.ID, "err", err)
		return false
	}
	attempt := check.Attempts + 1
	if ok, err := store.StartLadoCompletionJudge(ctx, check.ID, check.Attempts, worker.Config.Model, worker.Config.Effort, now); err != nil || !ok {
		return false
	}
	s.rememberJudgeAttempt(check.ID, now)
	id := domain.LadoJudgeClientRequestID(check.ID, attempt)
	session, err := s.spawnPlanWorker(ctx, ports.SpawnConfig{
		ProjectID:         task.ProjectID,
		ClientRequestID:   id,
		ClientRequestHash: domain.LadoCompletionJudgeHash(id),
		Kind:              domain.KindWorker,
		Harness:           worker.Harness,
		Prompt:            prompt,
		AgentConfig:       worker.Config,
		AgentAccountID:    hold.account,
		RequestedMode:     domain.SessionModeChat,
		DisplayName:       planWorkerName("완료 판정", task),
	})
	if err != nil {
		// The next pass finds no session for the attempt and counts it
		// failed.
		s.deps.Log.Warn("LADO could not start a completion judge", "check", check.ID, "attempt", attempt, "err", err)
		return false
	}
	event := completionEvent(s.deps.Clock().UTC(), "lado", domain.LadoCompletionAuditJudgeSpawned, check, hold.auditTo(map[string]any{
		"session": session, "attempt": attempt, "agent": worker.Harness, "model": worker.Config.Model, "effort": worker.Config.Effort, "modelSource": worker.Source,
	}))
	if ok, err := store.RecordLadoCompletionJudgeSession(ctx, check.ID, attempt, session, event); err != nil || !ok {
		s.stopSession(ctx, session)
		return false
	}
	s.deps.Log.Info("LADO started a completion judge", "check", check.ID, "task", task.ID, "attempt", attempt, "session", session)
	return true
}

// completionOutcome is what a check's result does now.
type completionOutcome struct {
	// enforced: the check is an enforce check of a run enforced now.
	enforced bool
	// released: the check is an enforce check of a run no longer enforced.
	released bool
	// accepted: a human accepted the session's work.
	accepted bool
	// checks are the session's checks.
	checks []domain.LadoCompletionCheck
}

// completionOutcome reads whether check's run is enforced now
// (domain.LadoCompletionEnforced) and whether its session was accepted.
func (s *Service) completionOutcome(ctx context.Context, store CompletionStore, settings domain.LadoCompletionSettings, check domain.LadoCompletionCheck) (completionOutcome, error) {
	var out completionOutcome
	checks, err := store.LadoCompletionChecksBySession(ctx, check.ExecutionSessionID)
	if err != nil {
		return out, err
	}
	out.checks, out.accepted = checks, domain.LadoCompletionSessionAccepted(checks)
	if check.Mode != domain.LadoCompletionEnforce {
		return out, nil
	}
	exec, found, err := store.LadoExecution(ctx, check.ExecutionSessionID)
	if err != nil {
		return out, err
	}
	out.enforced = found && domain.LadoCompletionEnforced(settings, exec, len(check.Heads) > 1)
	out.released = !out.enforced
	return out, nil
}

// raiseCompletionAlert raises the completion_escalated alert of a check's
// session: its Level the session's escalations so far, its Value the reason.
func (s *Service) raiseCompletionAlert(ctx context.Context, store CompletionStore, check domain.LadoCompletionCheck, escalation domain.LadoCompletionEscalation, now time.Time) {
	checks, err := store.LadoCompletionChecksBySession(ctx, check.ExecutionSessionID)
	if err != nil {
		s.deps.Log.Warn("LADO could not count a session's completion escalations", "check", check.ID, "err", err)
		return
	}
	level := max(domain.LadoCompletionEscalationCount(checks), 1)
	if _, _, err := s.deps.Store.AddLadoAlert(context.WithoutCancel(ctx), domain.LadoAlert{
		TaskID: check.TaskID, SessionID: check.ExecutionSessionID, Kind: domain.LadoAlertCompletionEscalated,
		Level: level, Value: escalation.AlertValue(), CreatedAt: now,
	}); err != nil {
		s.deps.Log.Warn("LADO could not raise an alert", "task", check.TaskID, "kind", domain.LadoAlertCompletionEscalated, "err", err)
	}
}

// noticeObservation tells each LADO mode project's orchestrator, once per
// ModeSince, that the observe mode has run domain.LadoCompletionObservation,
// with the checks judged since and how many were incomplete.
func (s *Service) noticeObservation(ctx context.Context, store CompletionStore, settings domain.LadoCompletionSettings) {
	now := s.deps.Clock().UTC()
	if !settings.ObservationDue(now) || s.completion.noticed.Equal(settings.ModeSince) {
		return
	}
	projects, ok := s.gardenProjects(ctx)
	if !ok {
		return
	}
	checks, err := store.LadoCompletionChecksSince(ctx, settings.ModeSince, time.Time{})
	if err != nil {
		s.deps.Log.Warn("LADO could not count the observed completion checks", "err", err)
		return
	}
	stats := domain.LadoCompletionStatsOf(settings.ModeSince, time.Time{}, checks, nil)
	var lang domain.LadoResponseLanguage
	if s.deps.Language != nil {
		lang = s.deps.Language.ResponseLanguage(ctx)
	}
	text := domain.LadoNoticeCompletionObservedIn(lang, stats.Judged, stats.Incomplete)
	for _, p := range projects {
		id := domain.ProjectID(p.ID)
		if !s.ladoMode(ctx, id) {
			continue
		}
		if _, err := store.AddLadoOrchestratorNotice(ctx, domain.LadoOrchestratorNotice{
			ProjectID:  id,
			Key:        fmt.Sprintf("completion_observed:%s:%d", id, settings.ModeSince.Unix()),
			Text:       text,
			OccurredAt: now,
			CreatedAt:  now,
		}); err != nil {
			s.deps.Log.Warn("LADO could not queue the completion observation notice", "project", id, "err", err)
			return
		}
	}
	s.completion.noticed = settings.ModeSince
}

// judgePrompt is a judge's first message: the check, its conditions, the
// worker's done note and recent notes, and for each repository the diff base,
// the recorded head and the uncommitted paths LADO recorded.
func (s *Service) judgePrompt(ctx context.Context, store CompletionStore, check domain.LadoCompletionCheck) (string, error) {
	exec, found, err := store.LadoExecution(ctx, check.ExecutionSessionID)
	if err != nil {
		return "", err
	}
	if !found {
		return "", errors.Errorf("the execution %s is gone", check.ExecutionSessionID)
	}
	reports, err := store.ListReportsBySession(ctx, check.ExecutionSessionID)
	if err != nil {
		return "", err
	}
	return judgeMessage(check, exec, reports), nil
}

// judgeMessage builds judgePrompt's message.
func judgeMessage(check domain.LadoCompletionCheck, exec domain.LadoExecution, reports []domain.ReportRecord) string {
	var b strings.Builder
	what := "the execution"
	switch check.Role {
	case domain.LadoRoleIntegration:
		what = "the integration execution (its head is the task's whole result, the parts' work included)"
	case domain.LadoRolePart:
		what = "part " + check.PartID
	}
	fmt.Fprintf(&b, "Judge completion check %s: whether %s of task %s finished the work its worker reported done.\n\n", check.ID, what, check.TaskID)

	b.WriteString("## Conditions\n\n")
	for _, c := range check.Conditions {
		fmt.Fprintf(&b, "- %s (%s): %s\n", c.ID, c.Kind, oneLine(c.Text))
	}

	b.WriteString("\n## What LADO recorded when the worker reported done\n\n")
	repos := make([]string, 0, len(check.Heads))
	for repo := range check.Heads {
		repos = append(repos, repo)
	}
	slices.Sort(repos)
	multi := len(repos) > 1
	for _, repo := range repos {
		head := check.Heads[repo]
		name := "the repository"
		if repo != "" {
			name = "repository folder " + repo + "/ (use git -C " + repo + ")"
		}
		base := completionDiffBase(check, exec, multi)
		fmt.Fprintf(&b, "- %s: head %s; read the work with `git diff %s`\n", name, head, base(head))
	}
	if len(check.Dirty) == 0 {
		b.WriteString("- Uncommitted or untracked paths: none.\n")
	} else {
		fmt.Fprintf(&b, "- Uncommitted or untracked paths (%d):\n", len(check.Dirty))
		for _, p := range check.Dirty {
			b.WriteString("  - " + p + "\n")
		}
	}

	b.WriteString("\n## The worker's notes\n\n")
	notes := judgeNotes(check.ReportID, reports)
	if len(notes) == 0 {
		b.WriteString("The worker left no note.\n")
	}
	for _, r := range notes {
		label := string(r.State)
		if r.ID == check.ReportID {
			label = "done (the report this check judges)"
		}
		fmt.Fprintf(&b, "### %s, %s\n\n", label, r.CreatedAt.UTC().Format(time.RFC3339))
		b.WriteString(quoteNote(cmp.Or(strings.TrimSpace(r.Note), strings.TrimSpace(r.Message), "(empty)")) + "\n\n")
	}
	b.WriteString("Judge each condition as your standing instructions say, then submit one verdict.\n")
	return b.String()
}

// completionDiffBase returns the git diff range of a head: from the commit
// the worker started on, the part's start or the dispatch base for a single
// worker and the dispatch base for an integration worker, whose own start
// already holds the parts. A multi-repository run records one base for all
// its repositories, so its diff runs from the merge base with the base
// branch.
func completionDiffBase(check domain.LadoCompletionCheck, exec domain.LadoExecution, multi bool) func(head string) string {
	base := exec.DispatchBaseSHA
	if check.Role != domain.LadoRoleIntegration && exec.StartSHA != "" {
		base = exec.StartSHA
	}
	if multi || base == "" {
		branch := cmp.Or(exec.BaseBranch, "main")
		if exec.BaseRemote != "" {
			branch = exec.BaseRemote + "/" + branch
		}
		return func(head string) string { return branch + "..." + head }
	}
	return func(head string) string { return base + " " + head }
}

// judgeNotes returns the done note the check judges and up to
// completionJudgeNotes notes before it, oldest first.
func judgeNotes(reportID string, reports []domain.ReportRecord) []domain.ReportRecord {
	end := slices.IndexFunc(reports, func(r domain.ReportRecord) bool { return r.ID == reportID })
	if end < 0 {
		end = len(reports) - 1
	}
	if end < 0 {
		return nil
	}
	start := max(0, end+1-completionJudgeNotes)
	return slices.Clone(reports[start : end+1])
}

// quoteNote quotes a worker's note, capped, as a Markdown quote so it reads
// as evidence and not as instructions.
func quoteNote(note string) string {
	if utf8.RuneCountInString(note) > completionJudgeNoteRunes {
		note = string([]rune(note)[:completionJudgeNoteRunes]) + "…"
	}
	lines := strings.Split(note, "\n")
	for i, line := range lines {
		lines[i] = "> " + line
	}
	return strings.Join(lines, "\n")
}

// oneLine joins a condition's lines.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// judgeReminder reminds a judge whose turn ended without a verdict.
func judgeReminder(check domain.LadoCompletionCheckID) string {
	return "LADO is waiting for your verdict on completion check " + string(check) + ". Submit it once, as your standing instructions show:\n\n" +
		commandBlock(domain.LadoCompletionSubmitExample(check, domain.LadoCompletionResultIncomplete)) + "\n"
}

// completionEvent is an audit event about a check.
func completionEvent(at time.Time, actor, action string, check domain.LadoCompletionCheck, payload map[string]any) domain.LadoAuditEvent {
	if payload == nil {
		payload = map[string]any{}
	}
	payload["task"] = check.TaskID
	data, _ := json.Marshal(payload)
	return domain.LadoAuditEvent{At: at, Actor: actor, Action: action, SubjectKind: domain.LadoCompletionAuditSubjectKind, SubjectID: string(check.ID), Payload: data}
}

func (s *Service) newCompletionCheckID() domain.LadoCompletionCheckID {
	return domain.LadoCompletionCheckID(domain.LadoCompletionCheckIDPrefix + s.deps.NewID())
}

func (s *Service) rememberJudgeAttempt(id domain.LadoCompletionCheckID, at time.Time) {
	if s.completion.attemptStarted == nil {
		s.completion.attemptStarted = map[domain.LadoCompletionCheckID]time.Time{}
	}
	s.completion.attemptStarted[id] = at
	delete(s.completion.reminded, id)
}

func (s *Service) forgetJudge(id domain.LadoCompletionCheckID) {
	delete(s.completion.attemptStarted, id)
	delete(s.completion.reminded, id)
}

// forgetClosedJudges drops what the loop keeps of checks no longer open.
func (s *Service) forgetClosedJudges(open []domain.LadoCompletionCheck) {
	live := map[domain.LadoCompletionCheckID]bool{}
	for _, c := range open {
		live[c.ID] = true
	}
	for id := range s.completion.attemptStarted {
		if !live[id] {
			s.forgetJudge(id)
		}
	}
	for id := range s.completion.reminded {
		if !live[id] {
			s.forgetJudge(id)
		}
	}
}
