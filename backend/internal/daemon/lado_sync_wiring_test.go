package daemon

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// These daemon.go lines build without an error when a merge with upstream
// drops them or brings them back, so the source itself is checked (#214).
func TestDaemonKeepsLadoSyncWiring(t *testing.T) {
	src, err := os.ReadFile("daemon.go")
	if err != nil {
		t.Fatal(err)
	}
	if line := "sessionSvc.SetLadoReadOnlySessions(ladoGate.ReadOnlySession)"; !strings.Contains(string(src), line) {
		t.Errorf("daemon.go lost %q: a read-only LADO session could claim pull requests", line)
	}
	for _, line := range []string{"sessionSvc.SetLadoMergeVerdicts(ladoMergeVerdicts)", "lcStack.LCM.SetLadoMergeVerdicts(ladoMergeVerdicts)", "cdcPipe.Broadcaster.Subscribe(ladoMergeNotices.Observe)"} {
		if !strings.Contains(string(src), line) {
			t.Errorf("daemon.go lost %q: a LADO session that cannot merge yet would look mergeable or be notified", line)
		}
	}
	// AO's app-wide Claude in Chrome choice, and the restarts it brings.
	for _, call := range []string{"RefreshClaudeInChrome(", "SetClaudeInChrome(", "SetClaudeInChromeObserver(", "settingsSvc.ClaudeInChromeMode"} {
		if strings.Contains(string(src), call) {
			t.Errorf("daemon.go calls %s: LADO sets Claude in Chrome per kind of session", call)
		}
	}
	if mode := ladoClaudeInChromeMode(context.Background()); mode != domain.ClaudeInChromeFollow {
		t.Errorf("ladoClaudeInChromeMode = %q, want Claude's own setting", mode)
	}
}
