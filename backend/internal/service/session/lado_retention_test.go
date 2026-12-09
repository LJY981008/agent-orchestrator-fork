package session

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// Retention passes over every session LADO started, however long ago it was
// archived, and still deletes the others; a session it cannot read is left for
// the next pass and reported.
func TestDeleteExpiredKeepsLadoWorkerSessions(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	old := now.AddDate(0, 0, -400)
	store := &expiringStore{fakeStore: newFakeStore(), archived: []domain.ArchivedSession{
		{ID: "mer-exec", ArchivedAt: old},
		{ID: "mer-part", ArchivedAt: old},
		{ID: "mer-plan", ArchivedAt: old},
		{ID: "mer-garden", ArchivedAt: old},
		{ID: "mer-user", ArchivedAt: old},
		{ID: "mer-gone", ArchivedAt: old},
	}}
	for id, request := range map[domain.SessionID]string{
		"mer-exec":   domain.LadoClientRequestID("entry-1", 1),
		"mer-part":   "lado:entry-1/api/1",
		"mer-plan":   "lado:plan/request-1/designer/1",
		"mer-garden": "lado:garden/mer/run-1/1",
		"mer-user":   "manual-task-1",
	} {
		store.sessions[id] = domain.SessionRecord{ID: id, ClientRequestID: request, IsTerminated: true}
	}
	mgr := &deletingCommander{fakeCommander: &fakeCommander{}}
	svc := NewWithDeps(Deps{Manager: mgr, Store: store})
	svc.clock = func() time.Time { return now }

	if err := svc.DeleteExpired(ctx, 30); err != nil {
		t.Fatalf("DeleteExpired: %v", err)
	}
	// A session the store no longer has goes to the delete as before.
	if want := []domain.SessionID{"mer-user", "mer-gone"}; !slices.Equal(mgr.deleted, want) {
		t.Fatalf("deleted = %v, want only %v", mgr.deleted, want)
	}

	mgr.deleted = nil
	store.getSessionErr = errors.New("database is locked")
	err := svc.DeleteExpired(ctx, 30)
	if err == nil || !strings.Contains(err.Error(), "database is locked") || len(mgr.deleted) != 0 {
		t.Fatalf("unreadable sessions: deleted=%v err=%v, want none deleted and the error", mgr.deleted, err)
	}
}
