// Package ladolanguage reads the language LADO's sessions answer the
// developer in (issue #116, docs/LJY-PRD/TDD.md §9).
//
// The desktop app's main process keeps both settings it needs in the state
// folder, the parent of AO's running.json (~/.ao on the desktop):
//
//   - <state>/lado/desktop.json, key "responseLanguage": the developer's
//     choice, "" or absent to follow the app's language.
//   - <state>/ui-settings.json, key "locale": the app's language.
//
// The daemon only reads them. A file that is missing or broken, or a value
// LADO does not know, falls through to the next one, ending at
// domain.LadoResponseLanguageDefault: the language is a display rule and
// never stops a session from starting.
package ladolanguage

import (
	"context"
	"encoding/json"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// The desktop settings file and the app's UI settings file, relative to the
// state folder (frontend/src/main/lado-desktop.ts, ui-settings.ts).
const (
	desktopDir     = "lado"
	desktopFile    = "desktop.json"
	uiSettingsFile = "ui-settings.json"
)

// File resolves the response language from the state folder's files. It
// reads them on every call, so a change in the app reaches the next session
// whose instructions LADO builds, without restarting the daemon.
type File struct {
	// StateDir is the folder that holds ui-settings.json and lado/; ""
	// reads no file and answers the default.
	StateDir string
	// Log records, at Debug, a file LADO could not read; nil uses
	// slog.Default.
	Log *slog.Logger
}

// ResponseLanguage is the developer's choice when it names a known
// language, else the app's language when it does, else the default.
func (f File) ResponseLanguage(ctx context.Context) domain.LadoResponseLanguage {
	if f.StateDir == "" {
		return domain.LadoResponseLanguageDefault
	}
	var desktop struct {
		ResponseLanguage string `json:"responseLanguage"`
	}
	var ui struct {
		Locale string `json:"locale"`
	}
	f.read(ctx, filepath.Join(f.StateDir, desktopDir, desktopFile), &desktop)
	f.read(ctx, filepath.Join(f.StateDir, uiSettingsFile), &ui)
	return domain.ResolveLadoResponseLanguage(desktop.ResponseLanguage, ui.Locale)
}

// read decodes path into v, leaving v as it is when the file is missing or
// is not a JSON object with the field's type.
func (f File) read(ctx context.Context, path string, v any) {
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			f.log().DebugContext(ctx, "lado response language: cannot read a settings file", "path", path, "error", err)
		}
		return
	}
	if err := json.Unmarshal(data, v); err != nil {
		f.log().DebugContext(ctx, "lado response language: a settings file is not valid", "path", path, "error", err)
	}
}

func (f File) log() *slog.Logger {
	if f.Log == nil {
		return slog.Default()
	}
	return f.Log
}
