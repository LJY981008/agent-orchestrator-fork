package daemon

// LADO fork (issue #135): the automation scheduler asks LADO's worker gate
// before it launches a run and before it continues a session, so a run LADO
// mode refuses fails with its reason instead of going back to pending, and a
// later run continues only a session LADO started with the current access
// and allowances (docs/LJY-PRD/TDD.md §6). Issue #164: the gate also gives a
// worker automation the rules' permission ceiling and closes a run whose
// session reported.

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	automationsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/automation"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladogate"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var _ ladogate.Ceilings = ladoRuleCeilings{}

// ladoRuleCeilings reads the rules' permission ceiling from the store, the
// way ladopolicy.Service.Ceiling does, for the worker gate, which wireLado
// builds before the rules service exists (#164).
type ladoRuleCeilings struct {
	store *sqlite.Store
}

func (c ladoRuleCeilings) Ceiling(ctx context.Context) (domain.PermissionMode, error) {
	rules, err := c.store.ListLadoRules(ctx, true)
	if err != nil {
		return "", err
	}
	return ladopolicy.RulesCeiling(rules), nil
}

var _ automationsvc.LadoGate = (*ladogate.Gate)(nil)

// ladoWorkGateSource is the session manager's side: the worker gate wireLado
// installed on it.
type ladoWorkGateSource interface {
	LadoWorkGate() ports.WorkGate
}

// wireLadoAutomationGate hands the session manager's worker gate to the
// automation service. A manager without one, or a gate that is not LADO's,
// leaves the scheduler as upstream's.
func wireLadoAutomationGate(service *automationsvc.Service, manager any) {
	source, ok := manager.(ladoWorkGateSource)
	if !ok {
		return
	}
	if gate, ok := source.LadoWorkGate().(automationsvc.LadoGate); ok {
		service.SetLadoGate(gate)
	}
}
