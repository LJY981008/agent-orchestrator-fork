package domain

import (
	"path/filepath"
	"strings"
)

// LadoRecheckFileName is the file in a session's prompt folder that holds
// LADO's recheck block (#121, LadoStandingSection.Recheck). The session
// manager writes it when it builds the session's standing instructions; the
// Claude Code SessionStart hook reads it when the source is "compact".
const LadoRecheckFileName = "lado-recheck.md"

// LadoRecheckMaxBytes is the largest recheck file the hook sends. A larger
// file is not sent at all rather than cut, so a block never arrives half.
const LadoRecheckMaxBytes = 16 << 10

// LadoRecheckPath is where a session's recheck block lives:
// <dataDir>/prompts/<id>/lado-recheck.md, the folder of the session's
// system prompt (session_manager systemPromptDir). An empty dataDir gives ""
// (no file).
func LadoRecheckPath(dataDir string, id SessionID) string {
	if strings.TrimSpace(dataDir) == "" || id == "" {
		return ""
	}
	return filepath.Join(dataDir, "prompts", string(id), LadoRecheckFileName)
}
