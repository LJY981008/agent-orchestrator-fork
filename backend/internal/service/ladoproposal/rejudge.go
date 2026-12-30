package ladoproposal

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// maxRejudge bounds the proposals one run judges again.
const maxRejudge = 20

// rejudgeQueue is the project's proposals to judge again, oldest first, at
// most maxRejudge.
func rejudgeQueue(proposals []domain.LadoRuleProposal) []domain.LadoRuleProposal {
	var out []domain.LadoRuleProposal
	for _, p := range proposals {
		if p.NeedsRejudge() {
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(a, b domain.LadoRuleProposal) int { return a.CreatedAt.Compare(b.CreatedAt) })
	if len(out) > maxRejudge {
		out = out[:maxRejudge]
	}
	return out
}

// fitRejudge keeps the longest prefix of the queue whose prompt form fits
// in budget, and at least one, with its size.
func fitRejudge(queue []domain.LadoRuleProposal, budget int) ([]domain.LadoRuleProposal, int, error) {
	used := 0
	for i, p := range queue {
		data, err := json.Marshal(newPromptRejudge(p))
		if err != nil {
			return nil, 0, errors.Errorf("encode the proposal %s: %w", p.ID, err)
		}
		size := len(data) + 1
		if used+size > budget && i > 0 {
			return queue[:i], used, nil
		}
		used += size
	}
	return queue, used, nil
}

// settleRejudge ends each proposal the run judged again. Its candidate that
// every lens held replaces it; a candidate that failed, or a dismissal,
// closes it as refuted. Without an answer its attempt is counted, and the
// second run without one closes it as rejudge_unanswered, which returns its
// signals to later runs. It returns the names of the proposals it stored.
func (s *Service) settleRejudge(ctx context.Context, run *domain.LadoRuleProposalRun, judged []domain.LadoRuleProposal, candidates []*candidate, answered map[domain.LadoRuleProposalID]bool) ([]string, error) {
	held := map[domain.LadoRuleProposalID]*candidate{}
	for _, c := range candidates {
		if c.candidate.Rejudges != "" && !c.refuted {
			held[c.candidate.Rejudges] = c
		}
	}
	var (
		names      []string
		unanswered []domain.LadoRuleProposalID
	)
	for _, old := range judged {
		if c, ok := held[old.ID]; ok {
			next := s.newProposal(run, c)
			err := s.replace(ctx, old.ID, domain.LadoRuleSupersededReplaced, &next)
			if err == nil {
				names = append(names, c.candidate.Name)
				run.Proposed++
				continue
			}
			if !errors.Is(err, domain.ErrLadoRuleProposalDuplicateKey) {
				return names, err
			}
			run.Refuted = append(run.Refuted, domain.LadoRuleRefutedCandidate{
				Key: c.candidate.Key, Name: c.candidate.Name, Reason: domain.LadoRuleRefusedDuplicateKey,
			})
			if err := s.replace(ctx, old.ID, domain.LadoRuleSupersededRefuted, nil); err != nil {
				return names, err
			}
			continue
		}
		var reason string
		switch {
		case answered[old.ID]:
			reason = domain.LadoRuleSupersededRefuted
		case old.RejudgeAttempts >= 1:
			reason = domain.LadoRuleSupersededRejudgeUnanswered
		default:
			unanswered = append(unanswered, old.ID)
			continue
		}
		if err := s.replace(ctx, old.ID, reason, nil); err != nil {
			return names, err
		}
	}
	if len(unanswered) > 0 {
		if err := s.deps.Store.CountLadoRuleRejudgeAttempt(ctx, unanswered); err != nil {
			return names, errors.Errorf("count the rejudge attempts: %w", err)
		}
	}
	return names, nil
}

// replace closes a proposal judged again as superseded for reason, storing
// next in its place when there is one. A proposal the developer decided
// meanwhile is left as it is.
func (s *Service) replace(ctx context.Context, oldID domain.LadoRuleProposalID, reason string, next *domain.LadoRuleProposal) error {
	_, err := s.deps.Store.ReplaceLadoRuleProposal(ctx, oldID, reason, next, domain.LadoAuditEvent{At: s.now(), Actor: actorLADO})
	switch {
	case err == nil:
		return nil
	case errors.Is(err, domain.ErrLadoRuleProposalDecided), errors.Is(err, domain.ErrLadoRuleProposalNotFound):
		s.deps.Log.Info("lado rule proposal run: the proposal to judge again is gone", "proposal", oldID, "err", err)
		return nil
	case errors.Is(err, domain.ErrLadoRuleProposalDuplicateKey):
		return err
	}
	return errors.Errorf("supersede the rule proposal %s: %w", oldID, err)
}
