package store_test

// LADO fork: the notice outbox fills a notice's missing CreatedAt (#140).

import (
	"context"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// A service that queues a notice without CreatedAt (the log watch's
// incidents) gets its OccurredAt, so ladonotify does not read it as a day old
// and drop it; with neither set the notice is stamped now.
func TestLadoNoticeWithoutCreatedAtTakesItsOccurredAt(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	occurred := ladoPlanAt.Add(7 * time.Minute)
	if added, err := s.AddLadoOrchestratorNotice(ctx, domain.LadoOrchestratorNotice{ProjectID: "mer", Key: "incident:1", Text: "LADO 알림: 사건", OccurredAt: occurred}); err != nil || !added {
		t.Fatalf("add = %v, %v", added, err)
	}
	before := time.Now().UTC().Add(-time.Second)
	if added, err := s.AddLadoOrchestratorNotice(ctx, domain.LadoOrchestratorNotice{ProjectID: "mer", Key: "bare", Text: "LADO 알림: 시각 없음"}); err != nil || !added {
		t.Fatalf("add bare = %v, %v", added, err)
	}
	waiting, err := s.ListWaitingLadoOrchestratorNotices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]domain.LadoOrchestratorNotice{}
	for _, n := range waiting {
		byKey[n.Key] = n
	}
	if got := byKey["incident:1"]; !got.CreatedAt.Equal(got.OccurredAt) || !got.CreatedAt.Equal(occurred) {
		t.Fatalf("incident notice CreatedAt = %v, OccurredAt = %v; want both %v", got.CreatedAt, got.OccurredAt, occurred)
	}
	if got := byKey["bare"]; got.CreatedAt.Before(before) {
		t.Fatalf("bare notice CreatedAt = %v; want about now", got.CreatedAt)
	}
}
