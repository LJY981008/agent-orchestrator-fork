package chat

import (
	"sync"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

const (
	// ladoForkCleanupBaseDelay is the wait after a fork's second failed
	// provider deletion. The first failure retries at once, on the next call.
	ladoForkCleanupBaseDelay = 30 * time.Second
	// ladoForkCleanupMaxDelay bounds the wait, so a deletion that starts to
	// work again (a host back online) still settles within an hour.
	ladoForkCleanupMaxDelay = time.Hour
)

// ladoForkCleanupBackoff spaces out provider deletions of one fork that keep
// failing, so the 30-second cleanup tick does not send (and log) the same
// failed session/delete forever. It lives in memory only: a daemon restart
// starts every fork from its first attempt again. The zero value is ready.
type ladoForkCleanupBackoff struct {
	mu      sync.Mutex
	entries map[string]ladoForkCleanupEntry
}

type ladoForkCleanupEntry struct {
	failures int
	next     time.Time
}

// due reports whether fork id may be deleted at now.
func (b *ladoForkCleanupBackoff) due(id string, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	entry, ok := b.entries[id]
	return !ok || !now.Before(entry.next)
}

// failed records a failed deletion of fork id at now and returns the failure
// count and the earliest next attempt.
func (b *ladoForkCleanupBackoff) failed(id string, now time.Time) (int, time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.entries == nil {
		b.entries = make(map[string]ladoForkCleanupEntry)
	}
	entry := b.entries[id]
	entry.failures++
	entry.next = now.Add(ladoForkCleanupDelay(entry.failures))
	b.entries[id] = entry
	return entry.failures, entry.next
}

// done forgets fork id once its cleanup completed.
func (b *ladoForkCleanupBackoff) done(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.entries, id)
}

// ladoForkCleanupDelay is 0 after the first failure, then 30s, 60s, 120s, ...
// up to an hour.
func ladoForkCleanupDelay(failures int) time.Duration {
	if failures <= 1 {
		return 0
	}
	delay := ladoForkCleanupBaseDelay
	for i := 2; i < failures; i++ {
		delay *= 2
		if delay >= ladoForkCleanupMaxDelay {
			return ladoForkCleanupMaxDelay
		}
	}
	return delay
}

// ladoForkCleanupDeferred records a failed provider deletion that keeps the
// cleanup record, and logs which fork failed and when it is tried again.
func (m *sideManager) ladoForkCleanupDeferred(side domain.SideConversation, id string, err error) {
	failures, next := m.ladoCleanup.failed(id, m.service.now())
	m.service.log.Warn("side provider cleanup deferred",
		"side", side.ID, "fork", id, "session", side.SessionID,
		"failures", failures, "next_retry", next, "error", err)
}
