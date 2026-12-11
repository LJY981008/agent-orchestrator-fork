package webhook

// LADO fork: LADO notices reach the webhook as lado_notice events (#140).

import (
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func TestSendsALadoNoticeAsItsOwnType(t *testing.T) {
	r, srv := newReceiver(t)
	d, _ := start(t, &Config{URL: srv.URL + "/hook", Key: "k1"})
	at := time.Date(2026, 12, 11, 9, 0, 0, 0, time.FixedZone("KST", 9*3600))
	d.LadoNotice(domain.LadoOrchestratorNotice{ID: 42, ProjectID: "demo", Key: "started:demo-1", Text: "LADO: #27 실행을 시작했습니다.", OccurredAt: at, CreatedAt: at})
	hits := r.wait(t, 1)
	got := hits[0]
	if got.auth != "Bearer k1" {
		t.Fatalf("auth = %q", got.auth)
	}
	b := got.body
	if b.Type != "lado_notice" || b.ID != "lado-notice-42" || b.Title != "LADO: #27 실행을 시작했습니다." || b.ProjectID != "demo" || b.HostID != "host-1" {
		t.Fatalf("body = %+v", b)
	}
	if b.SessionID != "" || b.Body != "" || !b.CreatedAt.Equal(at) {
		t.Fatalf("body = %+v; want no session, no body, created %v", b, at)
	}
}
