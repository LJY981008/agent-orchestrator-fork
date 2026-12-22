package ladotask

// Holding a new plan worker (issue #42, plan step 15). A designer or critic
// started on an account at its usage limit stops at once, and one started
// while its agent's executable is missing fails its spawn and spends one of
// the request's two starts. So before either starts, LADO asks whether the
// account a new session would run on is at its limit, and then checks the
// agent. A designer waits with the request's waiting reason
// (LadoWaitingAccountLimited or LadoWaitingAgentUnavailable) and starts on a
// later pass; a critic is not started, nor its review recorded, until then.
// The knowledge gardener (garden.go, #113) waits the same way through
// launchHold, without a task and so without the task's alert.
//
// The account is checked with the model the worker's stage runs (#161):
// while "move to another account at the usage limit" is on and another
// registered account of the provider has room for that model, the worker
// starts on that account at once instead of waiting, and its start event
// names both accounts (planHold.auditTo).

import (
	"context"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// AccountLimits tells which account a new session of an agent and model
// starts on, or that it waits for its default account's usage limit.
// *ladowatch.Service implements it.
type AccountLimits interface {
	LaunchAccount(ctx context.Context, harness domain.AgentHarness, model string, now time.Time) (domain.LadoLaunchAccount, error)
}

// Preflight checks that an agent can start a session now. *agent.Service
// implements it.
type Preflight interface {
	PreflightLaunch(ctx context.Context, harness domain.AgentHarness) error
}

// planHold is why a new read-only session waits, reason "" when it may
// start, and the account it starts on then: account "" is the default
// account. accountKey and limitedAccount are the keys of the account it
// starts on and of the default account at its limit, set only with account.
type planHold struct {
	reason                              string
	account, accountKey, limitedAccount string
}

// auditTo adds the accounts of a start on another account to its audit
// payload, and returns the payload; a start on the default account adds
// nothing.
func (h planHold) auditTo(payload map[string]any) map[string]any {
	if h.account != "" {
		payload["account"], payload["limitedAccount"] = h.accountKey, h.limitedAccount
	}
	return payload
}

// stageHold is launchHold for a new session of a project's stage, checked
// with the stage's agent and model, and that agent. An agent LADO cannot
// resolve or keep read-only holds nothing: the start reads it again and
// fails or waits on that.
func (s *Service) stageHold(ctx context.Context, project domain.ProjectID, stage domain.LadoStage, now time.Time) (planHold, domain.AgentHarness, error) {
	if s.deps.AccountLimits == nil && s.deps.Preflight == nil {
		return planHold{}, "", nil
	}
	// Only a missing agent or stage settings leave the harness empty; a
	// worker whose mode could not be read still names its agent and model.
	worker, _ := s.projectAgent(ctx, project, stage)
	if worker.Harness == "" || !planWorkerAgentSupported(worker.Harness) {
		return planHold{}, worker.Harness, nil
	}
	hold, cause := s.launchHold(ctx, worker.Harness, worker.Config.Model, now)
	return hold, worker.Harness, cause
}

// planWorkerHold returns why a new plan worker of task's stage waits at now,
// reason "" when it may start, and the account it starts on. A limit that
// cannot be read holds nothing. An agent that cannot start raises the task's
// alert, once.
func (s *Service) planWorkerHold(ctx context.Context, task domain.LadoTask, stage domain.LadoStage, now time.Time) planHold {
	hold, harness, cause := s.stageHold(ctx, task.ProjectID, stage, now)
	switch {
	case cause != nil && hold.reason == "":
		s.deps.Log.Warn("LADO could not read the usage limits of a plan worker's account", "task", task.ID, "agent", harness, "err", cause)
	case hold.reason == domain.LadoWaitingAgentUnavailable:
		s.deps.Log.Warn("LADO holds a plan worker: its agent cannot start", "task", task.ID, "agent", harness, "err", cause)
		if _, _, err := s.deps.Store.AddLadoAlert(context.WithoutCancel(ctx), domain.LadoAlert{
			TaskID: task.ID, Kind: domain.LadoAlertAgentUnavailable, Level: domain.LadoAlertLevelCrossed, CreatedAt: now,
		}); err != nil {
			s.deps.Log.Warn("LADO could not raise an alert", "task", task.ID, "kind", domain.LadoAlertAgentUnavailable, "err", err)
		}
	}
	if hold.reason == "" && hold.account != "" {
		s.deps.Log.Info("LADO starts a plan worker on another account: its default account is at its limit", "task", task.ID,
			"stage", stage, "agent", harness, "account", hold.accountKey, "limitedAccount", hold.limitedAccount)
	}
	return hold
}

// launchHold returns why a new read-only session of harness and model waits
// at now, reason "" when it may start: its account is at its usage limit
// with no other account to start on (LadoWaitingAccountLimited) or its agent
// cannot start (LadoWaitingAgentUnavailable). A hold that may start names
// the account the session starts on. cause is the preflight's error with
// the latter, or the limit read's error when the session may start: a limit
// that cannot be read holds nothing. It raises no alert; the caller decides.
func (s *Service) launchHold(ctx context.Context, harness domain.AgentHarness, model string, now time.Time) (planHold, error) {
	var readErr error
	var hold planHold
	if s.deps.AccountLimits != nil {
		a, err := s.deps.AccountLimits.LaunchAccount(ctx, harness, model, now)
		switch {
		case err != nil:
			readErr = err
		case a.Limited:
			return planHold{reason: domain.LadoWaitingAccountLimited}, nil
		case a.Moved():
			key, _ := domain.LadoAccountKey(harness, a.AccountID)
			hold = planHold{account: a.AccountID, accountKey: key, limitedAccount: a.Limit.AccountKey}
		}
	}
	if s.deps.Preflight == nil {
		return hold, readErr
	}
	if err := s.deps.Preflight.PreflightLaunch(ctx, harness); err != nil {
		if ctx.Err() != nil {
			// A pass cut short holds nothing.
			return hold, readErr
		}
		return planHold{reason: domain.LadoWaitingAgentUnavailable}, err
	}
	return hold, readErr
}
