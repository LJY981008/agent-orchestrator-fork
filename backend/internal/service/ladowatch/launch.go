package ladowatch

// The account a new LADO worker starts on (issue #161): the provider's
// default account, or, while it is at its limit and the usage limit account
// move is on, another registered account with room for the worker's model.

import (
	"context"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

const (
	// launchPickFor is how long a pick, or the lack of one, is used again for
	// the same harness and model.
	launchPickFor = time.Minute
	// launchPickRounds bounds the picks one launch makes: a remembered
	// account found at its limit is dropped and picked again.
	launchPickRounds = 3
)

// launchPickTimeout bounds one pick: it reads every candidate's limits from
// the provider. Tests shorten it.
var launchPickTimeout = 20 * time.Second

// launchKey is what a pick is remembered by.
type launchKey struct {
	harness domain.AgentHarness
	model   string
}

// launchPick is one pick of launchKey: done is closed once accountID ("" is
// none) and at are set.
type launchPick struct {
	done      chan struct{}
	at        time.Time
	accountID string
}

// LaunchAccount returns the account a new session of harness and model
// starts on at now. While the default account (the computer's own login
// without one) has no live limit, the session starts on it: AccountID is ""
// and nothing else is read. While it has one, Limit is that limit, and with
// the account move on (Deps.Handoff and Deps.LaunchTargets) the session starts
// on the account LaunchTargets picks; it waits (Limited) when the move is off,
// none has room, or the pick fails. The dispatcher and the plan workers hold
// new workers while it is Limited (plan step 15).
func (s *Service) LaunchAccount(ctx context.Context, harness domain.AgentHarness, model string, now time.Time) (domain.LadoLaunchAccount, error) {
	l, ok, err := s.launchLimit(ctx, harness, now)
	if err != nil || !ok {
		return domain.LadoLaunchAccount{}, err
	}
	held := domain.LadoLaunchAccount{Limit: l, Limited: true}
	if !s.handoffOn(ctx) {
		return held, nil
	}
	id := s.launchTarget(ctx, harness, model, now)
	if id == "" {
		return held, nil
	}
	return domain.LadoLaunchAccount{AccountID: id, Limit: l}, nil
}

// handoffOn reports whether a new worker may start on another account.
func (s *Service) handoffOn(ctx context.Context) bool {
	return s.deps.Handoff != nil && s.deps.LaunchTargets != nil && s.deps.Handoff.AccountHandoffEnabled(ctx)
}

// launchTarget returns the account to start harness and model on, "" for
// none. A pick, or the lack of one, is used again for launchPickFor; of
// launches asking at once only one picks and the rest wait for it. A
// remembered account found at its LADO limit is dropped and picked again.
func (s *Service) launchTarget(ctx context.Context, harness domain.AgentHarness, model string, now time.Time) string {
	key := launchKey{harness: harness, model: model}
	for range launchPickRounds {
		s.mu.Lock()
		p := s.picks[key]
		if p == nil || pickDone(p) && !now.Before(p.at.Add(launchPickFor)) {
			p = &launchPick{done: make(chan struct{})}
			s.picks[key] = p
			s.mu.Unlock()
			s.pick(ctx, key, p, now)
		} else {
			s.mu.Unlock()
		}
		select {
		case <-p.done:
		case <-ctx.Done():
			return ""
		}
		s.mu.Lock()
		id, kept := p.accountID, s.picks[key] == p
		s.mu.Unlock()
		if !kept {
			// The pick was dropped: the caller's context ended during it.
			continue
		}
		if id == "" {
			return ""
		}
		accountKey, ok := domain.LadoAccountKey(harness, id)
		if !ok {
			return ""
		}
		if _, limited, err := s.limitHolds(ctx, accountKey, now); err != nil {
			s.deps.Log.Warn("LADO could not read the limit of the account it picked", "account", accountKey, "err", err)
			return ""
		} else if !limited {
			return id
		}
		s.deps.Log.Info("LADO dropped a picked account at its limit", "account", accountKey, "model", model)
		s.mu.Lock()
		if s.picks[key] == p {
			delete(s.picks, key)
		}
		s.mu.Unlock()
	}
	return ""
}

func pickDone(p *launchPick) bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// pick runs one pick of key into p, without holding s.mu, and closes p.done.
// A failed pick is remembered as none, so a provider that cannot answer is
// asked at most once a launchPickFor; one the caller's context cut short is
// not remembered.
func (s *Service) pick(ctx context.Context, key launchKey, p *launchPick, now time.Time) {
	id, err := s.pickAccount(ctx, key, now)
	s.mu.Lock()
	p.accountID, p.at = id, now
	if err != nil && ctx.Err() != nil && s.picks[key] == p {
		delete(s.picks, key)
	}
	s.mu.Unlock()
	close(p.done)
	switch {
	case err != nil:
		s.deps.Log.Warn("LADO could not pick another account for new workers; they wait", "harness", key.harness, "model", key.model, "err", err)
	case id == "":
		s.deps.Log.Info("LADO found no other account with room for new workers; they wait", "harness", key.harness, "model", key.model)
	default:
		s.deps.Log.Info("LADO picked another account for new workers", "harness", key.harness, "model", key.model, "account", id)
	}
}

// pickAccount asks LaunchTargets for an account, within launchPickTimeout,
// leaving out every account whose LADO limit holds: the provider's meters may
// not show a limit LADO just saw.
func (s *Service) pickAccount(ctx context.Context, key launchKey, now time.Time) (string, error) {
	exclude, err := s.limitedAccounts(ctx, key.harness, now)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, launchPickTimeout)
	defer cancel()
	id, err := s.deps.LaunchTargets.LaunchTarget(ctx, key.harness, key.model, exclude)
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		return "", errors.Errorf("pick an account for %s %s: %w", key.harness, key.model, err)
	}
	return id, nil
}

// limitedAccounts lists the IDs of harness's provider's accounts whose LADO
// limit holds at now. A limit whose key now runs on another login is released
// first (accountChanged) and left out.
func (s *Service) limitedAccounts(ctx context.Context, harness domain.AgentHarness, now time.Time) ([]string, error) {
	p, ok := domain.AgentAccountProviderFor(harness)
	if !ok {
		return nil, nil
	}
	limits, err := s.deps.Store.ListLadoAccountLimits(ctx)
	if err != nil {
		return nil, errors.Errorf("list the LADO account limits: %w", err)
	}
	var out []string
	for _, l := range limits {
		provider, id, ok := domain.ParseLadoAccountKey(l.AccountKey)
		if !ok || provider != p || !l.Active(now) || s.accountChanged(ctx, l, now) {
			continue
		}
		out = append(out, id)
	}
	return out, nil
}
