package sessionmanager

import (
	"errors"
	"slices"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// A move the LADO gate refuses leaves the session as it was (#214): no pending
// move, no stopped agent and no folder.
func TestPrepareTransferAsksTheLadoGateFirst(t *testing.T) {
	m, store, _, rt := newMoveManager(t)
	refused := errors.New("LADO keeps it")
	gate := &recordingWorkGate{transferErr: refused}
	m.SetWorkGate(gate)
	if _, err := m.PrepareTransfer(ctx, "mer-1", "trlado001", toB, true); !errors.Is(err, refused) {
		t.Fatalf("PrepareTransfer = %v, want the gate's refusal", err)
	}
	if !slices.Equal(gate.transfers, []domain.SessionID{"mer-1"}) {
		t.Fatalf("gate asked about %v, want mer-1 once", gate.transfers)
	}
	if len(store.moves) != 0 || len(rt.destroyedIDs) != 0 || transferLeft(t, m, "trlado001") {
		t.Fatalf("a refused move left moves %v, stopped %v", store.moves, rt.destroyedIDs)
	}

	gate.transferErr = nil
	if _, err := m.PrepareTransfer(ctx, "mer-1", "trlado001", toB, true); err != nil {
		t.Fatalf("PrepareTransfer after the gate allowed it = %v", err)
	}
	if store.moves["mer-1"].TransferID != "trlado001" {
		t.Fatalf("moves = %v, want the pending move", store.moves)
	}
}
