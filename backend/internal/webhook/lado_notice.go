package webhook

// LADO fork: LADO's one-line notices (docs/LJY-PRD/TDD.md §5.1) go to the
// saved webhook as their own event type, beside the orchestrator line (#140).

import (
	"strconv"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// typeLadoNotice is the event type of a LADO notice.
const typeLadoNotice = "lado_notice"

// LadoNotice queues a lado_notice event for a LADO notice. Its id,
// lado-notice-<notice id>, lets a receiver drop a repeat. It never blocks.
func (d *Dispatcher) LadoNotice(n domain.LadoOrchestratorNotice) {
	at := n.CreatedAt
	if at.IsZero() {
		at = time.Now()
	}
	d.queue(Payload{
		ID: "lado-notice-" + strconv.FormatInt(n.ID, 10), Type: typeLadoNotice, Title: n.Text,
		ProjectID: string(n.ProjectID), CreatedAt: at.UTC(),
	})
}
