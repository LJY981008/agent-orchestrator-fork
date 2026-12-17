package webhook

// LADO fork: LADO's one-line notices (docs/LJY-PRD/TDD.md §5.1) go to the
// saved webhook as their own event type, beside the orchestrator line (#140).

import (
	"strconv"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// typeLadoNotice is the event type of a LADO notice.
const typeLadoNotice = "lado_notice"

// LadoNotice queues a lado_notice event for a LADO notice. Its id,
// lado-notice-<notice id>, lets a receiver drop a repeat. It never blocks.
// The title is the notice's first line only: the lines below it, such as a
// non-blocking question and the developer's answer (#191), stay local.
func (d *Dispatcher) LadoNotice(n domain.LadoOrchestratorNotice) {
	title, _, _ := strings.Cut(n.Text, "\n")
	at := n.CreatedAt
	if at.IsZero() {
		at = time.Now()
	}
	d.queue(Payload{
		ID: "lado-notice-" + strconv.FormatInt(n.ID, 10), Type: typeLadoNotice, Title: title,
		ProjectID: string(n.ProjectID), CreatedAt: at.UTC(),
	})
}
