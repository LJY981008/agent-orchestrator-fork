package session

import (
	"context"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

type readinessCommander struct {
	fakeCommander
	revision uint64
}

func (c *readinessCommander) StatusRecoveryRevision() uint64                     { return c.revision }
func (c *readinessCommander) SessionStatusReadiness(domain.SessionRecord) string { return "ready" }

type recoveryDuringReadStore struct {
	*fakeStore
	onRead func()
}

func (s *recoveryDuringReadStore) ListPRFactsForSessions(ctx context.Context, ids []domain.SessionID) (map[domain.SessionID][]domain.PRFacts, error) {
	if s.onRead != nil {
		s.onRead()
		s.onRead = nil
	}
	return s.fakeStore.ListPRFactsForSessions(ctx, ids)
}
func (s *recoveryDuringReadStore) GetSession(ctx context.Context, id domain.SessionID) (domain.SessionRecord, bool, error) {
	rec, found, err := s.fakeStore.GetSession(ctx, id)
	if s.onRead != nil {
		s.onRead()
		s.onRead = nil
	}
	return rec, found, err
}

func TestRecoveryCannotPublishPreRecoverySnapshotAsReady(t *testing.T) {
	for _, operation := range []string{"list", "get"} {
		t.Run(operation, func(t *testing.T) {
			manager := &readinessCommander{}
			st := &recoveryDuringReadStore{fakeStore: newFakeStore(), onRead: func() { manager.revision++ }}
			st.sessions["s1"] = domain.SessionRecord{ID: "s1", ProjectID: "p1"}
			svc := NewWithDeps(Deps{Manager: manager, Store: st})
			read := func() domain.Session {
				t.Helper()
				if operation == "get" {
					session, err := svc.Get(context.Background(), "s1")
					if err != nil {
						t.Fatal(err)
					}
					return session
				}
				sessions, err := svc.List(context.Background(), ListFilter{})
				if err != nil {
					t.Fatal(err)
				}
				if len(sessions) != 1 {
					t.Fatalf("sessions = %d", len(sessions))
				}
				return sessions[0]
			}
			if got := read().StatusReadiness; got != "checking" {
				t.Fatalf("racing snapshot = %s", got)
			}
			if got := read().StatusReadiness; got != "ready" {
				t.Fatalf("fresh snapshot = %s", got)
			}
		})
	}
}

type unavailableCommander struct {
	fakeCommander
	revision  uint64
	readiness string
	retryAt   time.Time
}

func (c *unavailableCommander) StatusRecoveryRevision() uint64 { return c.revision }
func (c *unavailableCommander) SessionStatusReadiness(domain.SessionRecord) string {
	return c.readiness
}
func (c *unavailableCommander) SessionStatusRecoveryDetail(domain.SessionRecord) (string, *time.Time) {
	return domain.StatusReadinessReasonTimeout, &c.retryAt
}

func TestStatusReadinessDetailIsPublishedOnlyWithItsSnapshot(t *testing.T) {
	for _, operation := range []string{"list", "get"} {
		t.Run(operation, func(t *testing.T) {
			manager := &unavailableCommander{readiness: "unavailable", retryAt: time.Unix(100, 0).UTC()}
			st := &recoveryDuringReadStore{fakeStore: newFakeStore()}
			st.sessions["s1"] = domain.SessionRecord{ID: "s1", ProjectID: "p1"}
			svc := NewWithDeps(Deps{Manager: manager, Store: st})
			read := func() domain.Session {
				t.Helper()
				if operation == "get" {
					session, err := svc.Get(context.Background(), "s1")
					if err != nil {
						t.Fatal(err)
					}
					return session
				}
				sessions, err := svc.List(context.Background(), ListFilter{})
				if err != nil || len(sessions) != 1 {
					t.Fatalf("sessions = %d, err = %v", len(sessions), err)
				}
				return sessions[0]
			}

			got := read()
			if got.StatusReadiness != "unavailable" || got.StatusReadinessReason != "timeout" ||
				got.StatusReadinessRetryAt == nil || !got.StatusReadinessRetryAt.Equal(manager.retryAt) {
				t.Fatalf("unavailable = %q %q %v", got.StatusReadiness, got.StatusReadinessReason, got.StatusReadinessRetryAt)
			}
			st.onRead = func() { manager.revision++ }
			got = read()
			if got.StatusReadiness != "checking" || got.StatusReadinessReason != "" || got.StatusReadinessRetryAt != nil {
				t.Fatalf("racing snapshot = %q %q %v", got.StatusReadiness, got.StatusReadinessReason, got.StatusReadinessRetryAt)
			}
			manager.readiness = "ready"
			got = read()
			if got.StatusReadiness != "ready" || got.StatusReadinessReason != "" || got.StatusReadinessRetryAt != nil {
				t.Fatalf("ready = %q %q %v", got.StatusReadiness, got.StatusReadinessReason, got.StatusReadinessRetryAt)
			}
		})
	}
}
