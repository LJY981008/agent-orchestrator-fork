package automation

// LADO fork (issue #135): the scheduler asks LADO's gate before it launches an
// automation run, so a run LADO mode refuses fails at once with its reason
// instead of going back to pending every poll, and a later run continues only
// a session LADO started read-only with the automation's current allowances.
// Without a gate (no LADO wiring) the scheduler runs as upstream's.

import (
	"context"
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
func (s *Service) ladoPreflight(ctx context.Context, store schedulerStore, run domain.AutomationRun, cfg ports.SpawnConfig, now time.Time) (bool, error) {
	if s.ladoGate == nil {
		return false, nil
	}
	err := s.ladoGate.AuthorizeAutomation(ctx, cfg)
	if err == nil {
		return false, nil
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
