package ladowatch

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// fakeLanguage is a response language the test can change.
type fakeLanguage struct {
	mu   sync.Mutex
	lang domain.LadoResponseLanguage
}

func (l *fakeLanguage) ResponseLanguage(context.Context) domain.LadoResponseLanguage {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lang
}

func (l *fakeLanguage) set(lang domain.LadoResponseLanguage) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lang = lang
}

// With an English response language the account limit and release notices
// are English after the Korean prefix; the language is read when each is
// made.
func TestAccountNoticesFollowTheResponseLanguage(t *testing.T) {
	f := newFixture(t)
	lang := &fakeLanguage{lang: domain.LadoResponseLanguageEnglish}
	f.svc.deps.Language = lang
	f.store.ladoProjects = []domain.ProjectID{proj1, proj2}
	f.store.waiting = 3
	f.limitAt(t0, sessionLimit)
	f.tick(t0.Add(time.Minute))
	limited := "LADO 알림: Claude account limit — new workers wait, resets at 20:20"
	if got := f.store.noticeTexts(); !slices.Equal(got, []string{"proj-1 " + limited, "proj-2 " + limited}) {
		t.Fatalf("notices = %q", got)
	}

	// The language is read when each notice is made: the English notices
	// already queued keep their words, and the release is Korean.
	lang.set(domain.LadoResponseLanguageKorean)
	if _, _, err := f.svc.ReleaseAccountLimit(context.Background(), deviceKey, "switched"); err != nil {
		t.Fatalf("release: %v", err)
	}
	released := "LADO 알림: Claude 계정 한도 해제(수동 해제) — 계정 한도 대기 3건 다시 확인"
	got := f.store.noticeTexts()
	if !slices.Equal(got[:2], []string{"proj-1 " + limited, "proj-2 " + limited}) || !slices.Equal(got[2:], []string{"proj-1 " + released, "proj-2 " + released}) {
		t.Fatalf("notices = %q", got)
	}
}

// An English release notice keeps the Korean prefix.
func TestAccountReleaseNoticeInEnglish(t *testing.T) {
	f := newFixture(t)
	f.svc.deps.Language = &fakeLanguage{lang: domain.LadoResponseLanguageEnglish}
	f.store.ladoProjects = []domain.ProjectID{proj1}
	f.store.waiting = 3
	f.limitAt(t0, sessionLimit)
	f.tick(t0.Add(time.Minute))
	if _, _, err := f.svc.ReleaseAccountLimit(context.Background(), deviceKey, "switched"); err != nil {
		t.Fatalf("release: %v", err)
	}
	released := "proj-1 LADO 알림: Claude account limit released (released by hand) — rechecking 3 account-limited wait(s)"
	if got := f.store.noticeTexts(); len(got) != 2 || got[1] != released {
		t.Fatalf("notices = %q", got)
	}
}

// Without a language source the notices stay Korean, word for word.
func TestAccountNoticesWithoutALanguageStayKorean(t *testing.T) {
	f := newFixture(t)
	f.store.ladoProjects = []domain.ProjectID{proj1}
	f.limitAt(t0, sessionLimit)
	f.tick(t0.Add(time.Minute))
	if got := f.store.noticeTexts(); !slices.Equal(got, []string{"proj-1 LADO 알림: Claude 계정 한도 — 새 워커 대기, 20:20 리셋"}) {
		t.Fatalf("notices = %q", got)
	}
}
