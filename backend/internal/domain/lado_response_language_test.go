package domain_test

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func TestLadoResponseLanguageValidAndName(t *testing.T) {
	langs := domain.LadoResponseLanguages()
	want := []string{"en", "zh-CN", "ja", "ko", "es", "fr", "de", "pt-BR", "ru", "tr"}
	if len(langs) != len(want) {
		t.Fatalf("languages = %v, want %v", langs, want)
	}
	names := map[string]bool{}
	for i, l := range langs {
		if string(l) != want[i] {
			t.Fatalf("language %d = %q, want %q", i, l, want[i])
		}
		if !l.Valid() {
			t.Fatalf("%q is not valid", l)
		}
		name := l.Name()
		if name == "" || names[name] {
			t.Fatalf("%q has the name %q, empty or taken", l, name)
		}
		names[name] = true
	}
	if domain.LadoResponseLanguageKorean.Name() != "Korean (한국어)" || domain.LadoResponseLanguageEnglish.Name() != "English" {
		t.Fatalf("names = %q, %q", domain.LadoResponseLanguageKorean.Name(), domain.LadoResponseLanguageEnglish.Name())
	}
	for _, bad := range []domain.LadoResponseLanguage{"", "EN", "zh", "pt", "kr", " ko"} {
		if bad.Valid() {
			t.Fatalf("%q is valid", bad)
		}
		if bad.Name() != domain.LadoResponseLanguageDefault.Name() {
			t.Fatalf("%q is named %q, want the default's name", bad, bad.Name())
		}
	}
	if domain.LadoResponseLanguageDefault != domain.LadoResponseLanguageKorean {
		t.Fatalf("default = %q, want ko", domain.LadoResponseLanguageDefault)
	}
}

func TestResolveLadoResponseLanguage(t *testing.T) {
	for _, tc := range []struct {
		name, choice, appLocale string
		want                    domain.LadoResponseLanguage
	}{
		{"choice wins", "en", "ja", "en"},
		{"choice wins over no locale", "pt-BR", "", "pt-BR"},
		{"choice trimmed", " de\n", "ko", "de"},
		{"empty choice follows the app", "", "ja", "ja"},
		{"unknown choice follows the app", "klingon", "zh-CN", "zh-CN"},
		{"case matters", "EN", "fr", "fr"},
		{"unknown both is ko", "xx", "yy", "ko"},
		{"nothing is ko", "", "", "ko"},
		{"unknown locale is ko", "", "en-US", "ko"},
		{"app locale korean", "", "ko", "ko"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := domain.ResolveLadoResponseLanguage(tc.choice, tc.appLocale); got != tc.want {
				t.Fatalf("Resolve(%q, %q) = %q, want %q", tc.choice, tc.appLocale, got, tc.want)
			}
		})
	}
	for _, l := range domain.LadoResponseLanguages() {
		if got := domain.ResolveLadoResponseLanguage(string(l), "ko"); got != l {
			t.Fatalf("Resolve(%q) = %q", l, got)
		}
		if got := domain.ResolveLadoResponseLanguage("", string(l)); got != l {
			t.Fatalf("Resolve(\"\", %q) = %q", l, got)
		}
	}
}

// ladoNoticeNonKorean are the response languages other than Korean, which
// all take the English notice wording.
var ladoNoticeNonKorean = []domain.LadoResponseLanguage{
	domain.LadoResponseLanguageEnglish,
	domain.LadoResponseLanguageChinese,
	domain.LadoResponseLanguageJapanese,
	domain.LadoResponseLanguageSpanish,
	domain.LadoResponseLanguageFrench,
	domain.LadoResponseLanguageGerman,
	domain.LadoResponseLanguagePortuguese,
	domain.LadoResponseLanguageRussian,
	domain.LadoResponseLanguageTurkish,
}

// checkLadoNoticeEnglish fails unless line is one notice that keeps the
// Korean prefix and has no Hangul after it.
func checkLadoNoticeEnglish(t *testing.T, line string) {
	t.Helper()
	checkLadoNoticeShape(t, line)
	body := strings.TrimPrefix(line, domain.LadoNoticePrefix)
	for _, r := range body {
		if unicode.Is(unicode.Hangul, r) {
			t.Errorf("English notice %q has Korean in its body", line)
			return
		}
	}
}

// checkLadoNoticeShape fails unless line starts with the prefix and fits one
// notice.
func checkLadoNoticeShape(t *testing.T, line string) {
	t.Helper()
	if !strings.HasPrefix(line, domain.LadoNoticePrefix) {
		t.Errorf("notice %q does not start with %q", line, domain.LadoNoticePrefix)
	}
	if utf8.RuneCountInString(line) > domain.LadoNoticeMaxRunes || strings.Contains(line, "\n") {
		t.Errorf("notice %q is longer than one notice", line)
	}
}
