package daemon

// LADO fork: wiring of the send and refund permits (issue #282).

import (
	"log/slog"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladosendpermit"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var (
	_ controllers.LadoSendPermitService = (*ladosendpermit.Service)(nil)
	_ ladosendpermit.Sessions           = (*sqlite.Store)(nil)
)

// wireLadoSendPermits builds the permit store over AO's session records. An
// approval's proof and audit event go into the store in one transaction, and
// a decision wakes the session through the session manager.
func wireLadoSendPermits(store *sqlite.Store, sender ladoMessageSender, log *slog.Logger) *ladosendpermit.Service {
	return ladosendpermit.New(ladosendpermit.Deps{
		Sessions:  store,
		Record:    store.RecordLadoConnectorChange,
		Messenger: ladoWakeMessenger{sender: sender},
		Log:       log,
	})
}
