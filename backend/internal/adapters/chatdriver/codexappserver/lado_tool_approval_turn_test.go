package codexappserver

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/chatdriver/codexappserver/codexproto"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// LADO #105: AO reads an approval with no turn as a replay of the request it
// stored under the same id. An MCP tool approval that Codex sends with
// turnId null belongs to the turn in flight, so it names that turn.
func TestLadoToolApprovalWithoutTurnNamesTheActiveTurn(t *testing.T) {
	for _, tt := range []struct{ name, params, want string }{
		{
			name:   "turnId null",
			params: `{"mode":"form","serverName":"linear","turnId":null,"message":"Allow?","_meta":{"codex_approval_kind":"mcp_tool_call"}}`,
			want:   "turn-active",
		},
		{
			name:   "turnId given",
			params: `{"mode":"form","serverName":"linear","turnId":"turn-1","message":"Allow?","_meta":{"codex_approval_kind":"mcp_tool_call"}}`,
			want:   "turn-1",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := toolApprovalConversation()
			c.activeTurn = "turn-active"
			done := make(chan error, 1)
			go func() {
				_, err := c.handleServerRequest(context.Background(), serverRequest{
					ID: json.RawMessage(`0`), Method: codexproto.MethodMcpServerElicitationRequest, Params: json.RawMessage(tt.params),
				})
				done <- err
			}()
			asked := nextEvent(t, c.events, ports.ChatEventApprovalRequested)
			if asked.ProviderTurnID != tt.want {
				t.Fatalf("approval turn = %q, want %q", asked.ProviderTurnID, tt.want)
			}
			if err := c.ResolveRequest(context.Background(), asked.RequestID, ports.ChatDecision{ID: "accept"}); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("handler: %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("the handler did not answer")
			}
		})
	}
}
