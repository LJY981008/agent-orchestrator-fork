package ladoverify

import (
	"context"
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/ladoblob"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	const session = domain.SessionID("app-7")
	recorded := []byte("---\nhead: 1111111\ncriteria: []\n---\n")
	// AO's copy no longer matches the sha256 AO recorded for it.
	artifacts := &evidenceArtifacts{
		versions: []domain.SessionArtifactVersion{{SessionID: session, Path: domain.LadoEvidencePath, Version: 1,
			SHA256: evidenceSHA(recorded), Size: int64(len(recorded))}},
		content: map[int64][]byte{1: []byte("---\nhead: 2222222\ncriteria: []\n---\n")},
	}
	_, _, err := PinEvidence(context.Background(), artifacts, ladoblob.New(t.TempDir()), session)
	errorstest.RequireOriginStack(t, err, "service/ladoverify")
	errorstest.RequireStackless(t, ErrEvidenceHashMismatch)
	errorstest.RequireStackless(t, ErrRefNotFound)
	if !errors.Is(err, ErrEvidenceHashMismatch) {
		t.Fatalf("lost the evidence sentinel: %v", err)
	}
}
