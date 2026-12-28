package persistenthost

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/ladopriority"
)

// applyLadoLowPriority lowers a LADO worker's host before it starts the
// provider, so the agent and everything it runs inherit the lower priority
// (#248). The host's stderr is discarded, so what happened goes to the
// session's adapter.log. A host without the mark is left as it is.
func applyLadoLowPriority(ctx context.Context, cfg Config) {
	note := ladopriority.ApplyFromEnv(ctx)
	if note == "" {
		return
	}
	dir, err := hostDir(cfg.DataDir, cfg.SessionID)
	if err != nil || os.MkdirAll(dir, 0o700) != nil {
		return
	}
	log := openAdapterLog(dir, adapterLogMaxBytes)
	defer func() { _ = log.Close() }()
	_, _ = fmt.Fprintf(log, "%s chat-host: %s\n", time.Now().UTC().Format(time.RFC3339), note)
}
