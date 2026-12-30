package ladoheavy

import (
	"encoding/hex"
	"path/filepath"
	"strings"
)

// GradleDir is the folder that holds each execution worker's own Gradle
// daemon registry (#264).
func GradleDir(dataDir string) string {
	return filepath.Join(dataDir, "lado", "gradle")
}

// GradleSessionDir is the Gradle daemon registry of one session.
func GradleSessionDir(dataDir, session string) string {
	return filepath.Join(GradleDir(dataDir), sessionFile(session))
}

// GradleSession reads a folder name under GradleDir back to its session id.
// It reports false for a name GradleSessionDir does not make.
func GradleSession(name string) (string, bool) {
	session := name
	if hexed, ok := strings.CutPrefix(name, "x-"); ok {
		raw, err := hex.DecodeString(hexed)
		if err != nil {
			return "", false
		}
		session = string(raw)
	}
	if session == "" || sessionFile(session) != name {
		return "", false
	}
	return session, true
}
