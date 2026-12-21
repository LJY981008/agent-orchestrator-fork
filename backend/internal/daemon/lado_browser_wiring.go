package daemon

// LADO fork: the isolated browser of execution workers (issue #189). At start
// the daemon writes the built-in lado-browser skill under the data folder,
// which the Standing section of a single, part or integration worker points
// at. A loop then sweeps <DataDir>/lado/browser once right away and every ten
// minutes: it closes and removes the browser folders of sessions that ended,
// and keeps any folder a process still uses. The session manager reads which
// of a project's roles the browser is on for (issue #193) from the project's
// LADO settings at every start.

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	aoprocess "github.com/aoagents/agent-orchestrator/backend/internal/process"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladobrowser"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

// ladoBrowserSweepInterval is how often the sweep runs after the first one.
const ladoBrowserSweepInterval = 10 * time.Minute

// The store lists AO's sessions for the sweep.
var _ ladobrowser.Sessions = (*sqlite.Store)(nil)

// ladoBrowserSessions is the session manager's browser role hook. Test
// doubles of the session manager need not have it.
type ladoBrowserSessions interface {
	SetLadoBrowserSettings(sessionmanager.LadoBrowserSettings)
}

// wireLadoBrowserSettings installs settings as the source of the browser
// roles (issue #193) when sessions is the session manager.
func wireLadoBrowserSettings(sessions any, settings sessionmanager.LadoBrowserSettings) {
	if hook, ok := sessions.(ladoBrowserSessions); ok {
		hook.SetLadoBrowserSettings(settings)
	}
}

// startLadoBrowser installs the lado-browser skill and starts the sweep loop.
// The returned channel closes once ctx ends and a sweep in progress has
// finished, so the daemon can wait for it before it closes the store.
func startLadoBrowser(ctx context.Context, cfg config.Config, store ladobrowser.Sessions, log *slog.Logger) <-chan struct{} {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if err := ladobrowser.InstallSkill(cfg.DataDir); err != nil {
		log.Warn("LADO cannot write the lado-browser skill", "err", err)
	}
	sweeper := &ladobrowser.Sweeper{
		DataDir:  cfg.DataDir,
		Sessions: store,
		Run:      runLadoBrowserNode,
		Alive:    ladobrowser.DefaultAlive,
		Environ:  os.Environ(),
		Log:      log,
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		runLadoBrowserSweep(ctx, sweeper, log)
		ticker := time.NewTicker(ladoBrowserSweepInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runLadoBrowserSweep(ctx, sweeper, log)
			}
		}
	}()
	return done
}

// runLadoBrowserSweep is one pass of the sweep loop.
func runLadoBrowserSweep(ctx context.Context, sweeper *ladobrowser.Sweeper, log *slog.Logger) {
	if ctx.Err() != nil {
		return
	}
	res, err := sweeper.Sweep(ctx)
	if err != nil && ctx.Err() == nil {
		log.Warn("LADO browser sweep failed", "err", err)
	}
	if len(res.Removed) > 0 {
		log.Info("LADO browser sweep removed ended sessions' folders", "removed", len(res.Removed), "kept", len(res.Kept))
	}
}

// runLadoBrowserNode runs node with args in dir with env, the whole
// environment, for the sweep's close-all. Without node it fails, and the
// sweep only logs that.
func runLadoBrowserNode(ctx context.Context, dir string, env []string, args ...string) error {
	node, err := exec.LookPath("node")
	if err != nil {
		return errors.Errorf("find node: %w", err)
	}
	cmd := aoprocess.CommandContext(ctx, node, args...) //nolint:gosec // node with the Playwright CLI script LADO installed, no shell.
	cmd.Dir = dir
	cmd.Env = env
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return errors.Errorf("run the Playwright CLI: %w: %s", err, strings.TrimSpace(ladoBrowserTail(out.String(), 400)))
	}
	return nil
}

// ladoBrowserTail is the last n bytes of s.
func ladoBrowserTail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}
