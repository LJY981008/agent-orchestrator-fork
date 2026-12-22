package automation

// LADO fork (issue #135): the scheduler asks LADO's gate before it launches an
// automation run, so a run LADO mode refuses fails at once with its reason
// instead of going back to pending every poll, and a later run continues only
// a session LADO started with the automation's current access and allowances.
// A worker automation (#164) spawns with the rules' permission ceiling, and a
// LADO mode automation session that reported done, stuck or needs_input and
// stopped closes its run with the report and is ended. Without a gate (no
// LADO wiring) the scheduler runs as upstream's.

import (
	"context"
	"slices"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// LadoGate is the part of LADO's gate (service/ladogate) the scheduler uses.
type LadoGate interface {
	// AuthorizeAutomation tells whether LADO mode lets this automation run
	// start a session: nil, an apierr with domain.LadoAutomationRefusedCode
	// when LADO refuses it, or another error when it could not decide.
	AuthorizeAutomation(context.Context, ports.SpawnConfig) error
	// ContinuableAutomationSession reports whether a later run may continue
	// the session: always outside LADO mode, and in it only a read-only
	// automation session launched with the automation's current allowances.
	ContinuableAutomationSession(context.Context, domain.SessionID) bool
	// AutomationPermissions is the permission mode a spawn runs with: the
	// rules' permission ceiling for a worker automation of a project in
	// LADO mode, false for every other spawn; an error when it could not
	// decide.
	AutomationPermissions(context.Context, ports.SpawnConfig) (domain.PermissionMode, bool, error)
	// AutomationRunReport is the done, stuck or needs_input report a LADO
	// mode automation session made during the run, which closes it.
	AutomationRunReport(context.Context, domain.AutomationRun, domain.SessionRecord) (domain.LadoAutomationRunReport, bool, error)
	// RecordAutomationRunReport keeps the report a run was closed with.
	RecordAutomationRunReport(context.Context, domain.LadoAutomationRunReport) error
}

// SetLadoGate installs LADO's gate. The daemon calls it before the scheduler
// starts; nil leaves the scheduler as upstream's.
func (s *Service) SetLadoGate(g LadoGate) {
	s.ladoGate = g
}

// ladoRefusal reports an error LADO mode's gate refused an automation with.
// The run fails instead of being retried.
func ladoRefusal(err error) bool {
	var apiErr *apierr.Error
	return errors.As(err, &apiErr) && apiErr.Code == domain.LadoAutomationRefusedCode
}

// ladoContinuable reports whether LADO lets a later run continue the session;
// true without a gate.
func (s *Service) ladoContinuable(ctx context.Context, id domain.SessionID) bool {
	return s.ladoGate == nil || s.ladoGate.ContinuableAutomationSession(ctx, id)
}

// ladoPreflight asks the gate about a run before the scheduler continues a
// session or spawns one, with the config the spawn would use. It reports
// whether it settled the run: a refusal fails the run with its reason, so
// neither a continued session nor a new one gets the prompt; a gate that
// could not decide hands the run back like any transient launch error.
//
// A worker automation's spawn (#164) gets the rules' permission ceiling in
// cfg.AgentConfig.Permissions; a ceiling that cannot be read hands the run
// back like any transient launch error.
func (s *Service) ladoPreflight(ctx context.Context, store schedulerStore, run domain.AutomationRun, cfg *ports.SpawnConfig, now time.Time) (bool, error) {
	if s.ladoGate == nil {
		return false, nil
	}
	err := s.ladoGate.AuthorizeAutomation(ctx, *cfg)
	if err == nil {
		mode, ok, permErr := s.ladoGate.AutomationPermissions(ctx, *cfg)
		if permErr == nil {
			if ok {
				cfg.AgentConfig.Permissions = mode
			}
			return false, nil
		}
		err = permErr
	}
	// A Run now ends on its first launch error, as in dispatch.
	if ladoRefusal(err) || (run.Manual && ctx.Err() == nil) {
		_, markErr := store.FailAutomationRun(context.WithoutCancel(ctx), run.ID, ladoRunError(err), now)
		return true, errors.Join(err, markErr)
	}
	_, releaseErr := store.ReleaseAutomationRun(context.WithoutCancel(ctx), run.ID, runError(err), now)
	return true, errors.Join(err, releaseErr)
}

// ladoRunError is a refused run's error message: the code and the reason
// first, so the automation screen and LADO's notice show why, then the gate's
// message. Other errors read as runError does.
func ladoRunError(err error) string {
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Code != domain.LadoAutomationRefusedCode {
		return runError(err)
	}
	reason, _ := apiErr.Details["reason"].(string)
	if reason == "" {
		return runError(errors.Errorf("%s: %w", apiErr.Code, err))
	}
	return runError(errors.Errorf("%s (%s): %w", apiErr.Code, reason, err))
}

// ladoSettleStates are the activities of a session that stopped working: a
// report is final only then. needs_input leaves a Claude Code session
// waiting_input, which counts as stopped too.
var ladoSettleStates = []domain.ActivityState{
	domain.ActivityIdle, domain.ActivityWaitingInput, domain.ActivityBlocked, domain.ActivityExited,
}

// ladoSettleReported closes a LADO mode automation run whose session
// reported done, stuck or needs_input during the run and stopped (#164),
// before upstream's completion check, which keeps a run whose worker
// reported stuck or needs_input open until the next occurrence fails it. It
// keeps the report with the run, records the outcome (done completes the run,
// stuck and needs_input fail it with the state and the note), ends the
// session unless the automation continues it, and closes the run, in
// upstream's order for an orchestrator, so a pass cut short is finished by
// the next. It reports whether it took the run, with any problem on problems;
// without a gate, for a session still working or with no such report it
// takes none and upstream decides.
func (s *Service) ladoSettleReported(ctx context.Context, store schedulerStore, run domain.AutomationRun, session domain.SessionRecord, now time.Time, problems *[]error) bool {
	if s.ladoGate == nil || session.IsTerminated || !slices.Contains(ladoSettleStates, session.Activity.State) {
		return false
	}
	report, ok, err := s.ladoGate.AutomationRunReport(ctx, run, session)
	if err != nil {
		*problems = append(*problems, err)
		return false
	}
	if !ok {
		return false
	}
	report.SettledAt = now
	if err := s.ladoGate.RecordAutomationRunReport(ctx, report); err != nil {
		*problems = append(*problems, errors.Errorf("record the report of automation run %s: %w", run.ID, err))
		return true
	}
	failure := ""
	if report.State != domain.ReportDone {
		failure = domain.LadoAutomationReportedFailure(report.State, report.Note)
	}
	if recorded, err := store.RecordAutomationRunOutcome(ctx, run.ID, failure, now); err != nil || !recorded {
		if err != nil {
			*problems = append(*problems, err)
		}
		return true
	}
	definition, _, err := s.store.GetAutomation(ctx, run.AutomationID)
	if err != nil {
		*problems = append(*problems, err)
		return true
	}
	keep, err := s.continuable(ctx, definition, session)
	if err != nil {
		*problems = append(*problems, err)
		return true
	}
	if !keep && s.spawner != nil {
		if _, err := s.spawner.RequestAutomationKill(ctx, session.ID, definition.OwnerID); err != nil {
			*problems = append(*problems, errors.Errorf("close reported automation session %s: %w", session.ID, err))
			return true
		}
	}
	if failure == "" {
		_, err = store.CompleteAutomationRun(ctx, run.ID, now)
	} else {
		_, err = store.FailAutomationRun(ctx, run.ID, failure, now)
	}
	if err != nil {
		*problems = append(*problems, err)
	}
	return true
}
