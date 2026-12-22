package daemon

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladowatch"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// pickingAccounts is an accounts service that also picks the account a new
// worker starts on (issue #161).
type pickingAccounts struct {
	onlySessionAccounts
	id    string
	asked int
}

func (a *pickingAccounts) LaunchTarget(context.Context, domain.AgentHarness, string, []string) (string, error) {
	a.asked++
	return a.id, nil
}

// handoffSetting stands for the settings service's usage limit account move.
type handoffSetting bool

func (h handoffSetting) AccountHandoffEnabled(context.Context) bool { return bool(h) }

// The worker watch the dispatcher and the plan workers ask gets the move
// setting and the accounts service's pick through wireLadoWork: with both
// and the setting on, a new worker whose default account is at its limit
// starts on the picked account; without either it waits (issue #161).
func TestWireLadoWorkGivesTheWatchTheAccountMove(t *testing.T) {
	ctx := context.Background()
	useLadoStoredTokens(t, nil)
	now := time.Now().UTC().Truncate(time.Second)
	key, _ := domain.LadoAccountKey(domain.HarnessClaudeCode, "")

	cases := []struct {
		name     string
		accounts ladowatch.Accounts
		handoff  ladowatch.Handoff
		moved    bool
	}{
		{"setting on and a pick", &pickingAccounts{id: "acct-2"}, handoffSetting(true), true},
		{"setting off", &pickingAccounts{id: "acct-2"}, handoffSetting(false), false},
		{"no setting wired", &pickingAccounts{id: "acct-2"}, nil, false},
		{"accounts that cannot pick", onlySessionAccounts{}, handoffSetting(true), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := sqlitetest.MustOpen(t)
			if err := store.RecordLadoAccountLimit(ctx, domain.LadoAccountLimit{AccountKey: key, ResetAt: now.Add(time.Hour), DetectedAt: now, UpdatedAt: now}); err != nil {
				t.Fatalf("record the limit: %v", err)
			}
			deps := ladoWorkDeps{accounts: tc.accounts, handoff: tc.handoff}
			cfg := config.Config{DataDir: t.TempDir(), StateDir: t.TempDir()}
			work := wireLadoWork(ctx, cfg, store, &recordingProjectCloner{}, deps, slog.New(slog.DiscardHandler))

			got, err := work.watch.watch.LaunchAccount(ctx, domain.HarnessClaudeCode, "opus", now)
			if err != nil {
				t.Fatalf("LaunchAccount: %v", err)
			}
			if got.Limit.AccountKey != key {
				t.Fatalf("limit = %+v, want the device login's", got.Limit)
			}
			if tc.moved {
				if got.AccountID != "acct-2" || got.Limited {
					t.Fatalf("launch = %+v, want a start on acct-2", got)
				}
				return
			}
			if got.AccountID != "" || !got.Limited {
				t.Fatalf("launch = %+v, want a wait", got)
			}
			if picker, ok := tc.accounts.(*pickingAccounts); ok && picker.asked != 0 {
				t.Fatalf("LaunchTarget asked %d times with the move off", picker.asked)
			}
		})
	}
}

// The accounts service picks the start account only when it can (issue
// #161); one that cannot leaves the watch holding the worker.
func TestLadoWatchLaunchTargetsComeFromTheAccounts(t *testing.T) {
	if got := ladoWatchLaunchTargets(nil); got != nil {
		t.Fatalf("launch targets without accounts = %v, want nil", got)
	}
	if got := ladoWatchLaunchTargets(onlySessionAccounts{}); got != nil {
		t.Fatalf("launch targets of accounts that cannot pick = %v, want nil", got)
	}
	if got := ladoWatchLaunchTargets(&pickingAccounts{}); got == nil {
		t.Fatal("launch targets of accounts that pick = nil")
	}
}

// daemon.go hands the settings service's move setting to LADO's work
// (issue #161); without the line new workers wait out every limit even with
// the setting on, and nothing else fails.
func TestDaemonGivesLadoTheAccountMoveSetting(t *testing.T) {
	src, err := os.ReadFile("daemon.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"accounts: agentAccountSvc", "handoff: settingsSvc"} {
		if !strings.Contains(string(src), line) {
			t.Errorf("daemon.go lost %q in wireLadoWork's deps: new workers would wait out every usage limit", line)
		}
	}
}
