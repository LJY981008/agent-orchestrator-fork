package ladologwatch

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// fakeLanguage answers one response language.
type fakeLanguage domain.LadoResponseLanguage

func (l fakeLanguage) ResponseLanguage(context.Context) domain.LadoResponseLanguage {
	return domain.LadoResponseLanguage(l)
}

// requireEnglish fails unless line keeps the Korean prefix and has no Hangul
// after it.
func requireEnglish(t *testing.T, line string) {
	t.Helper()
	body, ok := strings.CutPrefix(line, domain.LadoNoticePrefix)
	if !ok {
		t.Fatalf("notice %q lost the prefix %q", line, domain.LadoNoticePrefix)
	}
	for _, r := range body {
		if unicode.Is(unicode.Hangul, r) {
			t.Fatalf("notice body %q is not English", body)
		}
	}
}

// With an English response language the incident, recurrence and burst
// notices are English after the Korean prefix.
func TestIncidentNoticesFollowTheResponseLanguage(t *testing.T) {
	en := domain.LadoResponseLanguageEnglish
	t.Run("incident and recurrence", func(t *testing.T) {
		fx := newIncidentFixture(t)
		fx.h.deps.Language = fakeLanguage(en)
		fx.newIssue("fp-a")
		task, _, _ := fx.store.LadoTask(context.Background(), "lado-task-1")
		task.Issue.State = domain.IssueDone
		fx.store.setTask(task)
		fx.handle("fp-a", "prod1/api-1")
		fx.advance(incidentSaveInterval)
		fx.advance(incidentWindow)
		texts := fx.notices.texts()
		if len(texts) != 2 {
			t.Fatalf("notices = %q", texts)
		}
		if want := "LADO 알림: server error detected — #41 (java.lang.IllegalStateException, seen 1x, "; !strings.HasPrefix(texts[0], want) {
			t.Fatalf("notice = %q, want it to start %q", texts[0], want)
		}
		if want := "LADO 알림: server error detected — #42 (java.lang.IllegalStateException, previously #41, "; !strings.HasPrefix(texts[1], want) {
			t.Fatalf("notice = %q, want it to start %q", texts[1], want)
		}
		for _, text := range texts {
			requireEnglish(t, text)
		}
	})
	t.Run("burst", func(t *testing.T) {
		fx := newIncidentFixture(t)
		fx.h.deps.Language = fakeLanguage(en)
		fx.settings.HourlyIssueCap = 1
		fx.newIssue("fp-0")
		fx.newIssue("fp-1")
		texts := fx.notices.texts()
		want := domain.LadoNoticeLogBurstIn(en, 1)
		if len(texts) != 2 || texts[1] != want {
			t.Fatalf("notices = %q, want the burst %q last", texts, want)
		}
		for _, text := range texts {
			requireEnglish(t, text)
		}
	})
}

// Without a language source the incident notice stays Korean, word for
// word.
func TestIncidentNoticeWithoutALanguageStaysKorean(t *testing.T) {
	fx := newIncidentFixture(t)
	fx.newIssue("fp-a")
	texts := fx.notices.texts()
	if len(texts) != 1 || !strings.HasPrefix(texts[0], "LADO 알림: 서버 오류 감지 — #41 (java.lang.IllegalStateException, 1회, ") {
		t.Fatalf("notices = %q", texts)
	}
}

// With an English response language the source down notice is English
// after the Korean prefix.
func TestServiceSourceDownNoticeFollowsTheResponseLanguage(t *testing.T) {
	fx := newServiceFixture(t)
	fx.svc.deps.Language = fakeLanguage(domain.LadoResponseLanguageEnglish)
	const prod = "tcp://192.0.2.31:2375"
	fx.addProject("demo", true)
	settings := serviceSettings("demo", serviceTestSource("prod", prod, serviceTarget("t1", "grp")))
	settings.DisconnectAlertMinutes = 10
	fx.store.put(settings)
	src := fx.source(prod)
	src.setInstances(Instance{ID: strings.Repeat("d", 64), Name: "grp-api-1", Service: "grp/api", TargetID: "t1"})
	src.setDiscoverErr(errors.New("dial tcp: connection refused"))
	fx.start(t)

	serviceWait(t, "the disconnection to be recorded", func() bool {
		for _, c := range fx.store.downCalls() {
			if !c.downSince.IsZero() && c.notified.IsZero() {
				return true
			}
		}
		return false
	})
	fx.advance(11 * time.Minute)
	serviceWait(t, "the source down notice", func() bool { return len(fx.notices.list()) == 1 })
	n := fx.notices.list()[0]
	if want := "LADO 알림: log source disconnected — prod, 11 min"; n.Text != want {
		t.Fatalf("notice text = %q, want %q", n.Text, want)
	}
	requireEnglish(t, n.Text)
}
