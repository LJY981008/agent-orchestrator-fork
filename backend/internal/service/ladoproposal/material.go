package ladoproposal

import "github.com/aoagents/agent-orchestrator/backend/internal/domain"

// RepeatingSignals is how many review and verify signals a run of these
// materials would judge, leaving out those the proposals cite, or 0 when no
// kind of them comes from two tasks. It reads no conversation.
func RepeatingSignals(materials domain.LadoRuleMaterials, proposals []domain.LadoRuleProposal) int {
	work := withoutCited(collectSignals(materials), proposals)
	if !domain.LadoRuleSignalsRepeat(work) {
		return 0
	}
	return len(work)
}
