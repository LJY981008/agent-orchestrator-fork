package daemon

// LADO fork (issue #135): the automation scheduler asks LADO's worker gate
// before it launches a run and before it continues a session, so a run LADO
// mode refuses fails with its reason instead of going back to pending, and a
// later run continues only a session LADO started read-only with the current
// allowances (docs/LJY-PRD/TDD.md §6).

import (
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	automationsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/automation"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladogate"
)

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
