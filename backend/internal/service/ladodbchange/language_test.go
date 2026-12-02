package ladodbchange

import (
	"context"
	"errors"
	"os"
	"slices"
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

// noticeTexts lists the orchestrator notices' texts.
func (f *jobFixture) noticeTexts() []string {
	f.store.mu.Lock()
	defer f.store.mu.Unlock()
	var out []string
	for _, n := range f.store.notices {
		out = append(out, n.Text)
	}
	return out
}

// requireEnglish fails unless every line keeps the Korean prefix and has no
// Hangul after it.
func requireEnglish(t *testing.T, lines []string) {
	t.Helper()
	if len(lines) == 0 {
		t.Fatal("no notices")
	}
	for _, line := range lines {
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
}

// With an English response language every orchestrator notice of a database
// change is English after the Korean prefix.
func TestDBChangeNoticesFollowTheResponseLanguage(t *testing.T) {
	en := domain.LadoResponseLanguageEnglish
	english := func(f *jobFixture) { f.s.deps.Language = fakeLanguage(en) }

	t.Run("failed", func(t *testing.T) {
		f := newJobFixture(t, defaultHeadFiles())
		english(f)
		if err := os.WriteFile(f.flagPath, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		f.s.IntegrationApproved(context.Background(), f.exec, []domain.LadoIntegrationApproval{f.approval})
		f.tick()
		got := f.noticeTexts()
		if want := []string{domain.LadoNoticeDBChangeFailedIn(en, 0, "db/004_boom.sql")}; !slices.Equal(got, want) {
			t.Fatalf("notices = %q, want %q", got, want)
		}
		requireEnglish(t, got)
	})

	t.Run("preflight", func(t *testing.T) {
		f := newJobFixture(t, defaultHeadFiles())
		english(f)
		f.merger.readiness = domain.LadoMergeReadiness{Blockers: []string{domain.MergeBlockerChangesRequested}}
		f.s.IntegrationApproved(context.Background(), f.exec, []domain.LadoIntegrationApproval{f.approval})
		f.tick()
		got := f.noticeTexts()
		if len(got) != 1 || !strings.Contains(got[0], domain.MergeBlockerChangesRequested) || !strings.Contains(got[0], "No SQL was applied") {
			t.Fatalf("notices = %q", got)
		}
		requireEnglish(t, got)
	})

	t.Run("merge failed", func(t *testing.T) {
		f := newJobFixture(t, defaultHeadFiles())
		english(f)
		refused := errors.New("refused")
		f.merger.mergeErrs = []error{refused, refused}
		f.s.IntegrationApproved(context.Background(), f.exec, []domain.LadoIntegrationApproval{f.approval})
		f.tick()
		f.advance(mergeRetryFor + time.Second)
		f.tick()
		got := f.noticeTexts()
		if want := []string{domain.LadoNoticeDBChangeMergeFailedIn(en, 0)}; !slices.Equal(got, want) {
			t.Fatalf("notices = %q, want %q", got, want)
		}
		requireEnglish(t, got)
	})

	t.Run("merged outside", func(t *testing.T) {
		f := newJobFixture(t, defaultHeadFiles())
		english(f)
		if err := f.s.Settled(context.Background(), f.merged(), f.record(), nil); err != nil {
			t.Fatal(err)
		}
		got := f.noticeTexts()
		want := []string{domain.LadoNoticeDBChangeMergedOutsideIn(en, 0, 2), domain.LadoNoticeDBChangeAfterDeployIn(en, 0, 1)}
		if !slices.Equal(got, want) {
			t.Fatalf("notices = %q, want %q", got, want)
		}
		requireEnglish(t, got)
	})

	t.Run("unknown", func(t *testing.T) {
		f := newJobFixture(t, defaultHeadFiles())
		english(f)
		exec := f.merged()
		f.store.readErr = errors.New("database locked")
		_ = f.s.Settled(context.Background(), exec, f.record(), nil)
		f.advance(time.Hour + time.Minute)
		if err := f.s.Settled(context.Background(), exec, f.record(), nil); err != nil {
			t.Fatalf("Settled = %v after an hour", err)
		}
		got := f.noticeTexts()
		if want := []string{domain.LadoNoticeDBChangeUnknownIn(en, 0)}; !slices.Equal(got, want) {
			t.Fatalf("notices = %q, want %q", got, want)
		}
		requireEnglish(t, got)
	})
}

// Without a language source the notices stay Korean, word for word.
func TestDBChangeNoticesWithoutALanguageStayKorean(t *testing.T) {
	f := newJobFixture(t, defaultHeadFiles())
	if err := f.s.Settled(context.Background(), f.merged(), f.record(), nil); err != nil {
		t.Fatal(err)
	}
	ko := domain.LadoResponseLanguageKorean
	want := []string{domain.LadoNoticeDBChangeMergedOutsideIn(ko, 0, 2), domain.LadoNoticeDBChangeAfterDeployIn(ko, 0, 1)}
	got := f.noticeTexts()
	if !slices.Equal(got, want) || !strings.Contains(got[0], "2개") {
		t.Fatalf("notices = %q, want %q", got, want)
	}
}
