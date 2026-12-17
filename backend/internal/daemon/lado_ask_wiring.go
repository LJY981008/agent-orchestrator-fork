package daemon

// LADO fork: wiring of the Ask list (issue #129,
// docs/LJY-PRD/adr/0019-ask-list.md). The service reads AO's reports,
// conversation activities and messages and LADO's relays, answers through
// the session manager and the chat service, and is the report coordinator's
// Brief hook, so a LADO worker's needs-input report reaches the orchestrator
// as a one-line notice while the Ask tab shows the note. It is also the
// report service's question hook (#191): a done report's non-blocking
// questions are listed apart, and their answers go to the orchestrator.

import (
	"context"
	"log/slog"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	chatsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/chat"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoask"
	reportsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/report"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var (
	_ ladoask.Store              = (*sqlite.Store)(nil)
	_ ladoask.Chat               = (*chatsvc.Service)(nil)
	_ ladoAskMessenger           = (*sessionmanager.Manager)(nil)
	_ controllers.LadoAskService = (*ladoask.Service)(nil)
	// The report service stores a done report's non-blocking questions
	// through the Ask list (#191).
	_ reportsvc.ReportQuestions = (*ladoask.Service)(nil)
)

// wireLadoAsk builds the Ask list. sender is the session manager: a
// needs-input answer goes through its SendWithOptions with AuthoredByUser
// and no sender session, the LADO gate's human path, as the app's composer
// does. Without a sender that can deliver with options, or without chat, an
// answer of that kind fails as not delivered and the question stays open.
func wireLadoAsk(store *sqlite.Store, sender ladoMessageSender, chat ladoask.Chat, language ladoask.Language, log *slog.Logger) *ladoask.Service {
	deps := ladoask.Deps{
		Store:    store,
		Chat:     chat,
		Language: language,
		Log:      log,
	}
	if messenger, ok := sender.(ladoAskMessenger); ok && messenger != nil {
		deps.Messenger = messenger
	}
	return ladoask.New(deps)
}

// ladoAskMessenger delivers with the caller's delivery facts: the session
// manager.
type ladoAskMessenger interface {
	SendWithOptions(ctx context.Context, id domain.SessionID, message string, attachment *ports.SpawnAttachment, options ports.MessageDeliveryOptions) error
}
