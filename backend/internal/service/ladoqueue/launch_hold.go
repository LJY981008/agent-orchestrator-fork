package ladoqueue

// Holding a new worker (issue #42, plan step 15 and decision 4). A worker
// started on an account at its usage limit stops at once and spends an
// attempt; one started while the agent's executable is missing fails its
// spawn and burns its client request id. So before it starts a single, part,
// merge or integration worker, the dispatcher asks whether the account a new
// session would run on is at its limit, and then checks the agent itself.
// Either holds the worker without spending an attempt: the queue entry or
// the part waits with LadoWaitingAccountLimited, checked again every minute
// until the limit lifts, or with LadoWaitingAgentUnavailable for a minute. The integration worker has no
// waiting reason of its own; it waits as one does for a worker slot.

import (
	"context"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// AccountLimits tells which account a new worker of an agent and model starts
// on, and whether it waits because that account is at its usage limit
// (issue #161: with the account move on, another account with room).
// *ladowatch.Service implements it.
type AccountLimits interface {
	LaunchAccount(ctx context.Context, harness domain.AgentHarness, model string, now time.Time) (domain.LadoLaunchAccount, error)
}

// Preflight checks that an agent can start a session now; an agent whose
// executable is missing or does not run fails. *agent.Service implements it.
type Preflight interface {
	PreflightLaunch(ctx context.Context, harness domain.AgentHarness) error
}

// launchHold is why a new worker waits, if it does, and the account it starts
// on when it does not.
type launchHold struct {
	// reason is LadoWaitingAccountLimited, LadoWaitingAgentUnavailable,
	// another waiting reason for a part reviewer (reviewHold), or "" when the
	// worker may start; detail is the reset time or the agent.
	reason string
	detail string
	until  time.Time
	// account is the agent account the worker starts on, "" for the
	// provider's default one (ports.SpawnConfig.AgentAccountID). While it is
	// another, accountKey is its LADO key and limitedAccount the key of the
	// default account at its limit (#161).
	account        string
	accountKey     string
	limitedAccount string
}

// auditTo adds the account a worker started on, and the default account at
// its limit, to its start's audit payload, when the worker started on another
// account than the default one (#161). A start on the default account audits
// as before.
func (h launchHold) auditTo(payload map[string]any) map[string]any {
	if h.account != "" {
		payload["account"], payload["limitedAccount"] = h.accountKey, h.limitedAccount
	}
	return payload
}

// launchKey is what an account check is cached by: each model has its own
// room on an account.
type launchKey struct {
	harness domain.AgentHarness
	model   string
}

// launchHolds caches one pass's holds, so a pass asks once: the account by
// agent and model, the agent's own check by agent. A nil cache caches
// nothing.
type launchHolds struct {
	accounts map[launchKey]launchHold
	agents   map[domain.AgentHarness]launchHold
}

func newLaunchHolds() *launchHolds {
	return &launchHolds{accounts: map[launchKey]launchHold{}, agents: map[domain.AgentHarness]launchHold{}}
}

// launchHold tells whether a new worker of task with harness and model waits
// at now, and the account it starts on. A limit that cannot be read holds
// nothing; an agent that fails its check raises the task's alert, once. A
// check stopped by the pass's end holds nothing either: the caller hands the
// work back.
func (s *Service) launchHold(ctx context.Context, task domain.LadoTaskID, harness domain.AgentHarness, model string, now time.Time, cache *launchHolds) launchHold {
	key := launchKey{harness: harness, model: model}
	var hold launchHold
	var ok bool
	if cache != nil {
		hold, ok = cache.accounts[key]
	}
	if !ok {
		hold = s.checkAccount(ctx, task, harness, model, now)
		if cache != nil && ctx.Err() == nil {
			cache.accounts[key] = hold
		}
	}
	if hold.reason != "" {
		return hold
	}
	var agent launchHold
	if cache != nil {
		agent, ok = cache.agents[harness]
	}
	if !ok {
		agent = s.checkAgent(ctx, task, harness, now)
		if cache != nil && ctx.Err() == nil {
			cache.agents[harness] = agent
		}
	}
	if agent.reason == "" {
		return hold
	}
	if agent.reason == domain.LadoWaitingAgentUnavailable {
		if _, _, err := s.deps.Store.AddLadoAlert(context.WithoutCancel(ctx), domain.LadoAlert{
			TaskID: task, Kind: domain.LadoAlertAgentUnavailable, Level: domain.LadoAlertLevelCrossed, CreatedAt: now,
		}); err != nil {
			s.deps.Log.Warn("LADO could not raise an alert", "task", task, "kind", domain.LadoAlertAgentUnavailable, "err", err)
		}
	}
	return agent
}

// checkAccount reads the account a new worker of harness and model starts on.
func (s *Service) checkAccount(ctx context.Context, task domain.LadoTaskID, harness domain.AgentHarness, model string, now time.Time) launchHold {
	if s.deps.AccountLimits == nil {
		return launchHold{}
	}
	a, err := s.deps.AccountLimits.LaunchAccount(ctx, harness, model, now)
	switch {
	case err != nil:
		s.deps.Log.Warn("LADO could not read the usage limits of a new worker's account", "task", task, "agent", harness, "err", err)
		return launchHold{}
	case a.Limited:
		// The limit may lift before its reset (a turn that completed on the
		// account, another default account, another account with room), so
		// the entry checks again soon; the reset is only the detail.
		until := now.Add(recheckAfter)
		if a.Limit.ResetAt.Before(until) {
			until = a.Limit.ResetAt
		}
		return launchHold{reason: domain.LadoWaitingAccountLimited, detail: a.Limit.ResetAt.UTC().Format(time.RFC3339), until: until}
	case a.Moved():
		key, _ := domain.LadoAccountKey(harness, a.AccountID)
		s.deps.Log.Info("LADO starts a new worker on another account: its default account is at its limit", "task", task,
			"agent", harness, "model", model, "account", key, "limitedAccount", a.Limit.AccountKey)
		return launchHold{account: a.AccountID, accountKey: key, limitedAccount: a.Limit.AccountKey}
	}
	return launchHold{}
}

// checkAgent checks that harness can start a session now.
func (s *Service) checkAgent(ctx context.Context, task domain.LadoTaskID, harness domain.AgentHarness, now time.Time) launchHold {
	if s.deps.Preflight == nil {
		return launchHold{}
	}
	if err := s.deps.Preflight.PreflightLaunch(ctx, harness); err != nil {
		if ctx.Err() != nil {
			return launchHold{}
		}
		s.deps.Log.Warn("LADO holds a new worker: its agent cannot start", "task", task, "agent", harness, "err", err)
		return launchHold{reason: domain.LadoWaitingAgentUnavailable, detail: string(harness), until: now.Add(recheckAfter)}
	}
	return launchHold{}
}
