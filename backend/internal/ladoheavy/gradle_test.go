package ladoheavy

import (
	"path/filepath"
	"testing"
)

func TestLadoHeavyGradleSessionDir(t *testing.T) {
	for _, session := range []string{"agent-orchestrator-fork-804", "a/b", "..", "x-41", "세션"} {
		dir := GradleSessionDir("/data", session)
		if filepath.Dir(dir) != GradleDir("/data") {
			t.Fatalf("GradleSessionDir(%q) = %q leaves %q", session, dir, GradleDir("/data"))
		}
		got, ok := GradleSession(filepath.Base(dir))
		if !ok || got != session {
			t.Fatalf("GradleSession(%q) = %q, %v; want %q", filepath.Base(dir), got, ok, session)
		}
	}
	for _, name := range []string{"", ".", "..", "x-zz", "x-4", "x-6162", "x-4A", "a b"} {
		if got, ok := GradleSession(name); ok {
			t.Errorf("GradleSession(%q) = %q, true; want false", name, got)
		}
	}
}
