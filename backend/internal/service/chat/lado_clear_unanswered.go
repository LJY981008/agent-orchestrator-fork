package chat

import (
	"encoding/json"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// ladoClearedAfter reports whether /clear ran after the row at sequence
// (#214). A turn /clear left behind, such as a memo request that was stopped,
// belongs to the conversation the user asked the agent to forget, so AO must
// not quote it as an unanswered request in the new one.
func ladoClearedAfter(activities []domain.ConversationActivity, sequence int64) bool {
	for i := len(activities) - 1; i >= 0; i-- {
		activity := activities[i]
		if activity.Kind != domain.ActivityKindSystem || activity.Sequence <= sequence || len(activity.Detail) == 0 {
			continue
		}
		var detail struct {
			Event  string `json:"event"`
			Reason string `json:"reason"`
		}
		if json.Unmarshal(activity.Detail, &detail) == nil &&
			detail.Event == "context.reset" && detail.Reason == ContextResetUserClearReason {
			return true
		}
	}
	return false
}
