package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func countLadoConnectorAudit(t *testing.T, raw *sql.DB) int {
	t.Helper()
	var n int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM lado_audit_events WHERE action = 'lado.connector.slack_send_approved'`).Scan(&n); err != nil {
		t.Fatalf("count audit events: %v", err)
	}
	return n
}

func ladoConnectorEvent(at time.Time) domain.LadoAuditEvent {
	return domain.LadoAuditEvent{
		At: at, Actor: "human", Action: "lado.connector.slack_send_approved",
		SubjectKind: "connector", SubjectID: "conn-1",
		Payload: json.RawMessage(`{"draftId":"d1","channel":"C1","sha256":"ab","chars":5}`),
	}
}

func TestRecordLadoConnectorChangeStoresProofAndAuditTogether(t *testing.T) {
	ctx := context.Background()
	s, raw := openLadoAuditStore(t)
	at := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	proof := &domain.LadoPresenceProof{
		Nonce: "connector-nonce-0001", Action: domain.LadoPresenceSlackSend, SubjectID: "d1:ab",
		ExpiresAt: at.Add(time.Minute), UsedAt: at,
	}
	if err := s.RecordLadoConnectorChange(ctx, proof, ladoConnectorEvent(at)); err != nil {
		t.Fatalf("RecordLadoConnectorChange: %v", err)
	}
	used, err := s.LadoPresenceProofUsed(ctx, proof.Nonce)
	if err != nil || !used {
		t.Fatalf("proof used = %v, %v; want stored", used, err)
	}
	if n := countLadoConnectorAudit(t, raw); n != 1 {
		t.Fatalf("audit events = %d, want 1", n)
	}

	// The same nonce again is a replay: nothing more is written.
	err = s.RecordLadoConnectorChange(ctx, proof, ladoConnectorEvent(at.Add(time.Second)))
	if !errors.Is(err, domain.ErrLadoPresenceReplayed) {
		t.Fatalf("replayed proof = %v, want ErrLadoPresenceReplayed", err)
	}
	if n := countLadoConnectorAudit(t, raw); n != 1 {
		t.Fatalf("audit events after replay = %d, want still 1", n)
	}
}
