package ladoqueue

// Closing the workers that reported done (docs/LJY-PRD/TDD.md §5.3, #216).
// LADO stops a part, merge or resolve worker once it has no more use for it,
// and the task goes on whether or not the stop worked. A worker that did not
// stop keeps its worker slot, so every pass ends by closing the ones left:
// which they are comes from the store, so a restarted daemon closes them too,
// and only the pace, the attempts and what was logged are kept in memory.

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"regexp"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
)

const (
	// stopReportedDone is the reason in the execution.stopped audit event of
	// a worker left running after it reported done.
	stopReportedDone = "reported_done"
	// finishedRetryFirst and finishedRetryMax are the waits between two
	// closes of one worker. The second close comes on the next pass; from
	// then on the wait starts at the first and doubles up to the second.
	finishedRetryFirst = 30 * time.Second
	finishedRetryMax   = 10 * time.Minute
	// finishedPassBudget is how long one pass may spend closing before it
	// leaves the other workers to the next. A close cannot be cut short: AO
	// ignores its caller's cancellation while it stops a session.
	finishedPassBudget = 30 * time.Second
	// finishedAlertFailures is how many closes of one worker fail before
	// LADO tells a person, once. It goes on closing.
	finishedAlertFailures = 10
)

// FinishedStore reads the workers that reported done and still run.
type FinishedStore interface {
	LadoFinishedWorkers(ctx context.Context) ([]domain.LadoFinishedWorker, error)
	LadoFinishedWorker(ctx context.Context, sessionID domain.SessionID) (domain.LadoFinishedWorker, bool, error)
	GetSession(ctx context.Context, id domain.SessionID) (domain.SessionRecord, bool, error)
}

// finishedClose is what the dispatcher keeps of a worker it could not close.
type finishedClose struct {
	// failures counts the closes that failed, stage and cause are the last
	// one's.
	failures     int
	stage, cause string
	// tick is the pass that last tried, nextAt when the next close is due.
	tick   uint64
	nextAt time.Time
	// alerted is set once a person was told.
	alerted bool
}

// nextTick starts a pass.
func (s *Service) nextTick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tick++
}

// finishedRecord returns what LADO keeps of a worker it could not close;
// false while no close of it failed.
func (s *Service) finishedRecord(session domain.SessionID) (finishedClose, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.finished[session]
	return rec, ok
}

// forgetFinished drops the failed closes of a worker that ended or that LADO
// uses again.
func (s *Service) forgetFinished(session domain.SessionID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.finished, session)
}

// keepFinished drops the failed closes of every worker but the given ones.
func (s *Service) keepFinished(left []domain.LadoFinishedWorker) {
	live := make(map[domain.SessionID]bool, len(left))
	for _, w := range left {
		live[w.SessionID] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for session := range s.finished {
		if !live[session] {
			delete(s.finished, session)
		}
	}
}

// finishedDue reports whether the pass may close the worker now: it did not
// try already, and the wait since the last try is over.
func (s *Service) finishedDue(session domain.SessionID, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.finished[session]
	return !ok || (rec.tick != s.tick && !now.Before(rec.nextAt))
}

// stopFinished stops a part or merge worker that reported done, so that it
// frees its worker slot and adds nothing after its branch was read. A stop
// that failed is logged, not returned: the branch is read now either way, and
// stopLeftFinished stops the worker on a later pass.
func (s *Service) stopFinished(ctx context.Context, task domain.LadoTaskID, session domain.SessionID) {
	s.closeFinished(ctx, task, session)
}

// stopLeftFinished closes the workers that reported done and still run
// although LADO no longer uses them: those whose stop failed, now or before
// the daemon restarted, and those whose agent had already exited. It returns
// the reads and writes that failed, joined; a close that failed is not one of
// them. A pass that closed a worker asks for the next one, which uses the
// freed slot.
func (s *Service) stopLeftFinished(ctx context.Context) error {
	started := s.deps.Clock()
	left, err := s.deps.Store.LadoFinishedWorkers(ctx)
	if err != nil {
		return errors.Errorf("list the workers left after they reported done: %w", err)
	}
	s.keepFinished(left)
	var problems []error
	closed := false
	for _, w := range left {
		now := s.deps.Clock()
		if ctx.Err() != nil || now.Sub(started) >= finishedPassBudget {
			break
		}
		_, closing := s.finishedRecord(w.SessionID)
		if !w.MayClose(closing) || !s.finishedDue(w.SessionID, now) {
			continue
		}
		wanted, err := s.finishedWanted(ctx, w.SessionID, closing)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		if wanted || !s.closeFinished(ctx, w.TaskID, w.SessionID) {
			continue
		}
		closed = true
		if err := s.auditFinished(ctx, w); err != nil {
			problems = append(problems, err)
		}
	}
	if closed {
		s.Wake()
	}
	return errors.Join(problems...)
}

// finishedWanted reads a worker again right before it is closed, because the
// closes before it may have taken long, and reports whether it must stay:
// someone took it up meanwhile, or its task no longer wants it, which
// stopUnwanted handles.
func (s *Service) finishedWanted(ctx context.Context, session domain.SessionID, closing bool) (bool, error) {
	w, ok, err := s.deps.Store.LadoFinishedWorker(ctx, session)
	if err != nil {
		return true, err
	}
	if !ok || !w.MayClose(closing) {
		return true, nil
	}
	task, ok, err := s.deps.Store.LadoTask(ctx, w.TaskID)
	if err != nil {
		return true, errors.Errorf("worker %s: read task %s: %w", session, w.TaskID, err)
	}
	return !ok || unwanted(task, w.PlanApprovalID) != "", nil
}

// auditFinished records that a pass closed a worker left running.
func (s *Service) auditFinished(ctx context.Context, w domain.LadoFinishedWorker) error {
	payload, err := json.Marshal(map[string]any{"task": w.TaskID, "session": w.SessionID, "reason": stopReportedDone})
	if err != nil {
		return err
	}
	if _, err := s.deps.Store.AppendLadoAuditEvent(context.WithoutCancel(ctx), domain.LadoAuditEvent{
		At:          s.deps.Clock().UTC(),
		Actor:       "lado",
		Action:      "execution.stopped",
		SubjectKind: "execution",
		SubjectID:   string(w.SessionID),
		Payload:     payload,
	}); err != nil {
		return errors.Errorf("execution %s: audit the stop: %w", w.SessionID, err)
	}
	return nil
}

// closeFinished closes a worker once and reports whether it ended. It logs a
// failure only when its stage or cause is not the last one's, so a close that
// keeps failing the same way is one line, and the close that ends it one more
// with how many it took.
func (s *Service) closeFinished(ctx context.Context, task domain.LadoTaskID, session domain.SessionID) bool {
	result, err := s.deps.Sessions.RequestKill(ctx, session)
	last, _ := s.finishedRecord(session)
	if err == nil {
		s.forgetFinished(session)
		if last.failures > 0 {
			s.deps.Log.Info("LADO closed a worker that reported done", "task", task, "session", session, "attempts", last.failures+1)
		}
		return true
	}
	stage, cause := finishedStage(result), finishedCause(err)
	// AO records the end of a session before it cleans up after it, and
	// something else may end the session meanwhile, so the close of an ended
	// session may still fail. Nothing is left to close.
	if s.sessionEnded(ctx, session) {
		s.forgetFinished(session)
		s.deps.Log.Info("a worker that reported done ended, though its close failed", "task", task, "session", session,
			"stage", stage, "cause", cause, "attempts", last.failures+1)
		return true
	}
	next := finishedClose{failures: last.failures + 1, stage: stage, cause: cause, alerted: last.alerted}
	now := s.deps.Clock()
	next.nextAt = now.Add(finishedRetryAfter(next.failures))
	if next.stage != last.stage || next.cause != last.cause {
		s.deps.Log.Warn("LADO could not stop a worker that reported done", "task", task, "session", session,
			"stage", stage, "cause", cause, "attempts", next.failures)
	}
	if next.failures >= finishedAlertFailures && !next.alerted {
		next.alerted = s.raiseFinishedAlert(ctx, task, session, next.failures, now)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next.tick = s.tick
	s.finished[session] = next
	return false
}

// raiseFinishedAlert tells a person of a worker LADO keeps failing to close,
// once for the session. It reports whether the alert is stored.
func (s *Service) raiseFinishedAlert(ctx context.Context, task domain.LadoTaskID, session domain.SessionID, failures int, now time.Time) bool {
	if _, _, err := s.deps.Store.AddLadoAlert(context.WithoutCancel(ctx), domain.LadoAlert{
		TaskID: task, SessionID: session, Kind: domain.LadoAlertCloseFailed,
		Level: domain.LadoAlertLevelCrossed, Value: int64(failures), CreatedAt: now.UTC(),
	}); err != nil {
		s.deps.Log.Warn("LADO could not raise an alert", "task", task, "kind", domain.LadoAlertCloseFailed, "err", err)
		return false
	}
	return true
}

// sessionEnded reports whether AO no longer runs a session: it is terminated
// or gone. A session that cannot be read counts as running.
func (s *Service) sessionEnded(ctx context.Context, session domain.SessionID) bool {
	rec, found, err := s.deps.Store.GetSession(context.WithoutCancel(ctx), session)
	return err == nil && (!found || rec.IsTerminated)
}

// finishedRetryAfter is the wait after the given number of failed closes.
func finishedRetryAfter(failures int) time.Duration {
	if failures <= 1 {
		return 0
	}
	wait := finishedRetryFirst
	for n := 2; n < failures && wait < finishedRetryMax; n++ {
		wait *= 2
	}
	return min(wait, finishedRetryMax)
}

// finishedStage names the step a close failed at, for the log.
func finishedStage(result sessionmanager.KillResult) string {
	if result.FailedStage == "" {
		return "unknown"
	}
	return string(result.FailedStage)
}

// errorCode matches AO's error codes, which are constants in its code.
var errorCode = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

// finishedCause names why a close failed, for the log: AO's error code, or
// one of a few fixed names. It never holds the error's text, not even an AO
// error's message, because that can be a raw error's with a command line, a
// URL or an environment in it.
func finishedCause(err error) string {
	var apiErr *apierr.Error
	if errors.As(err, &apiErr) && errorCode.MatchString(apiErr.Code) {
		return apiErr.Code
	}
	var exit *exec.ExitError
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, fs.ErrPermission):
		return "permission_denied"
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, exec.ErrNotFound):
		return "not_found"
	case errors.As(err, &exit):
		return "command_failed"
	}
	return "unknown"
}
