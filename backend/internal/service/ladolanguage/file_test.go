package ladolanguage

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// writeSettings writes the app's UI settings and LADO's desktop settings in
// dir; a "-" body leaves the file out.
func writeSettings(t *testing.T, dir, ui, desktop string) {
	t.Helper()
	if ui != "-" {
		writeFile(t, filepath.Join(dir, "ui-settings.json"), ui)
	}
	if desktop != "-" {
		writeFile(t, filepath.Join(dir, "lado", "desktop.json"), desktop)
	}
}

func TestResponseLanguageResolvesTheFiles(t *testing.T) {
	for _, tc := range []struct {
		name    string
		ui      string
		desktop string
		want    domain.LadoResponseLanguage
	}{
		{"no files", "-", "-", domain.LadoResponseLanguageKorean},
		{"app locale only", `{"locale":"ja"}`, "-", domain.LadoResponseLanguageJapanese},
		{"choice wins over the locale", `{"locale":"ja"}`, `{"keepRunning":true,"responseLanguage":"en"}`, domain.LadoResponseLanguageEnglish},
		{"choice without a locale", "-", `{"responseLanguage":"pt-BR"}`, domain.LadoResponseLanguagePortuguese},
		{"empty choice follows the locale", `{"locale":"de"}`, `{"responseLanguage":""}`, domain.LadoResponseLanguageGerman},
		{"no choice key follows the locale", `{"locale":"zh-CN"}`, `{"keepRunning":false}`, domain.LadoResponseLanguageChinese},
		{"unknown choice follows the locale", `{"locale":"fr"}`, `{"responseLanguage":"xx"}`, domain.LadoResponseLanguageFrench},
		{"broken desktop file follows the locale", `{"locale":"es"}`, `{"responseLanguage":`, domain.LadoResponseLanguageSpanish},
		{"wrong type follows the locale", `{"locale":"es"}`, `{"responseLanguage":7}`, domain.LadoResponseLanguageSpanish},
		{"unknown locale is the default", `{"locale":"xx"}`, "-", domain.LadoResponseLanguageKorean},
		{"broken ui file is the default", `not json`, `{"responseLanguage":""}`, domain.LadoResponseLanguageKorean},
		{"broken ui file keeps the choice", `not json`, `{"responseLanguage":"en"}`, domain.LadoResponseLanguageEnglish},
		{"json that is not an object", `["ja"]`, `"en"`, domain.LadoResponseLanguageKorean},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeSettings(t, dir, tc.ui, tc.desktop)
			if got := (File{StateDir: dir}).ResponseLanguage(context.Background()); got != tc.want {
				t.Fatalf("ResponseLanguage = %q, want %q", got, tc.want)
			}
		})
	}
}

// Without a state folder LADO reads no file, not even one in the current
// directory, and answers the default.
func TestResponseLanguageWithoutStateDir(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, `{"locale":"en"}`, `{"responseLanguage":"en"}`)
	t.Chdir(dir)
	if got := (File{}).ResponseLanguage(context.Background()); got != domain.LadoResponseLanguageKorean {
		t.Fatalf("ResponseLanguage without a state folder = %q, want ko", got)
	}
}

// Every call reads the files again, so a change in the app reaches the next
// session without a daemon restart.
func TestResponseLanguageReadsEveryCall(t *testing.T) {
	dir := t.TempDir()
	f := File{StateDir: dir}
	writeSettings(t, dir, `{"locale":"ko"}`, `{"responseLanguage":"ja"}`)
	if got := f.ResponseLanguage(context.Background()); got != domain.LadoResponseLanguageJapanese {
		t.Fatalf("first call = %q, want ja", got)
	}
	writeSettings(t, dir, "-", `{"responseLanguage":"en"}`)
	if got := f.ResponseLanguage(context.Background()); got != domain.LadoResponseLanguageEnglish {
		t.Fatalf("second call = %q, want en", got)
	}
	writeSettings(t, dir, "-", `{"responseLanguage":""}`)
	if got := f.ResponseLanguage(context.Background()); got != domain.LadoResponseLanguageKorean {
		t.Fatalf("third call = %q, want ko from the app locale", got)
	}
}

// A file LADO cannot parse is logged at Debug and never as an error; a file
// that is missing is not logged at all.
func TestResponseLanguageLogsBrokenFilesAtDebug(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, "-", `{broken`)
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	if got := (File{StateDir: dir, Log: log}).ResponseLanguage(context.Background()); got != domain.LadoResponseLanguageKorean {
		t.Fatalf("ResponseLanguage = %q, want ko", got)
	}
	out := buf.String()
	if !strings.Contains(out, "level=DEBUG") || !strings.Contains(out, "desktop.json") || strings.Contains(out, "ui-settings.json") || strings.Contains(out, "level=ERROR") || strings.Contains(out, "level=WARN") {
		t.Fatalf("log = %q, want one Debug line for desktop.json", out)
	}
}
