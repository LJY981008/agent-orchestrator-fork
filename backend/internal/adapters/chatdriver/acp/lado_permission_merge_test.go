package acp

// LADO fork (#232): claude-agent-acp 0.118 sends an AIR client its permission
// requests as {toolCallId, title, rawInput} only, after the full tool_call
// for the same id. RequestPermission fills what the request leaves out from
// that stored call (mergePermissionToolCall), so the #196 hook, the providers'
// policies and the Qwen question check all see the whole call. These tests
// pin the slim request shape.

import (
	"context"
	"sync"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"

	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// announceTool stores a tool_call the way the adapter sends it before its
// permission request.
func announceTool(t *testing.T, conv *conversation, call acpsdk.SessionUpdateToolCall) {
	t.Helper()
	if err := conv.SessionUpdate(context.Background(), acpsdk.SessionNotification{
		SessionId: "sess-1",
		Update:    acpsdk.SessionUpdate{ToolCall: &call},
	}); err != nil {
		t.Fatalf("SessionUpdate: %v", err)
	}
}

// slimRequest is a permission request as claude-agent-acp 0.118 sends an AIR
// client: no kind and no tool name.
func slimRequest(id, title string, input map[string]any) acpsdk.RequestPermissionRequest {
	return acpsdk.RequestPermissionRequest{
		ToolCall: acpsdk.ToolCallUpdate{ToolCallId: acpsdk.ToolCallId(id), Title: acpsdk.Ptr(title), RawInput: input},
		Options:  offered(acpsdk.PermissionOptionKindAllowOnce, acpsdk.PermissionOptionKindRejectOnce),
	}
}

// waitForEvent returns the first event of kind, skipping the activity events
// the announcement emits.
func waitForEvent(t *testing.T, events <-chan ports.ChatEvent, kind ports.ChatEventKind) ports.ChatEvent {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case event := <-events:
			if event.Kind == kind {
				return event
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %s", kind)
			return ports.ChatEvent{}
		}
	}
}

func TestLadoPermissionMergeFillsTheHookRequest(t *testing.T) {
	tests := []struct {
		name      string
		announced *acpsdk.SessionUpdateToolCall
		request   acpsdk.RequestPermissionRequest
		wantKind  acpsdk.ToolKind
		wantTool  string
		wantMCP   string
	}{
		{
			name: "Bash call",
			announced: &acpsdk.SessionUpdateToolCall{
				ToolCallId: "bash-1", Title: "go vet ./...", Kind: acpsdk.ToolKindExecute,
				Status:   acpsdk.ToolCallStatusPending,
				RawInput: map[string]any{"command": "go vet ./..."},
				Meta:     map[string]any{"claudeCode": map[string]any{"toolName": "Bash"}},
			},
			request:  slimRequest("bash-1", "go vet ./...", map[string]any{"command": "go vet ./..."}),
			wantKind: acpsdk.ToolKindExecute, wantTool: "Bash",
		},
		{
			name: "MCP call whose request names only the server",
			announced: &acpsdk.SessionUpdateToolCall{
				ToolCallId: "mcp-1", Title: "mcp__ao__report", Kind: acpsdk.ToolKindOther,
				Status:   acpsdk.ToolCallStatusPending,
				RawInput: map[string]any{"note": "x"},
				Meta:     map[string]any{"claudeCode": map[string]any{"toolName": "mcp__ao__report"}},
			},
			request: func() acpsdk.RequestPermissionRequest {
				r := slimRequest("mcp-1", "mcp__ao__report", map[string]any{"note": "x"})
				r.ToolCall.Meta = map[string]any{"claudeCode": map[string]any{"mcpServer": "ao"}}
				return r
			}(),
			wantKind: acpsdk.ToolKindOther, wantTool: "mcp__ao__report", wantMCP: "ao",
		},
		{
			name:    "request for an id never announced",
			request: slimRequest("unknown-1", "go vet ./...", map[string]any{"command": "go vet ./..."}),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var mu sync.Mutex
			var seen acpsdk.ToolCallUpdate
			r := &hookRecorder{answer: func(params acpsdk.RequestPermissionRequest) (acpsdk.PermissionOptionId, bool, PermissionNote) {
				mu.Lock()
				seen = params.ToolCall
				mu.Unlock()
				return "allow_once", true, PermissionNote{}
			}}
			conv := newPermissionTestConversation()
			conv.permissionHook = r.factory(LaunchConfig{})
			if tt.announced != nil {
				announceTool(t, conv, *tt.announced)
			}
			response, err := conv.RequestPermission(context.Background(), tt.request)
			if err != nil || response.Outcome.Selected == nil || response.Outcome.Selected.OptionId != "allow_once" {
				t.Fatalf("response = %#v, %v; want the hook's allow_once", response, err)
			}
			mu.Lock()
			defer mu.Unlock()
			if got := pointerValue(seen.Kind); got != tt.wantKind {
				t.Fatalf("hook saw kind %q, want %q", got, tt.wantKind)
			}
			claude := nestedMap(seen.Meta, "claudeCode")
			if got, _ := claude["toolName"].(string); got != tt.wantTool {
				t.Fatalf("hook saw claudeCode.toolName %q, want %q (meta %#v)", got, tt.wantTool, seen.Meta)
			}
			if got, _ := claude["mcpServer"].(string); got != tt.wantMCP {
				t.Fatalf("hook saw claudeCode.mcpServer %q, want %q", got, tt.wantMCP)
			}
			if input, _ := seen.RawInput.(map[string]any); input == nil {
				t.Fatal("hook lost the request's rawInput")
			}
		})
	}
}

// The merge reaches every ACP harness that uses StandardPermissionPolicy: in
// accept-edits an edit request without a kind is now allowed from the stored
// kind, as upstream does; one never announced still asks; the request's own
// kind wins over the stored one.
func TestLadoPermissionMergeStandardPolicyAcceptEdits(t *testing.T) {
	editCall := acpsdk.SessionUpdateToolCall{
		ToolCallId: "edit-1", Title: "Edit main.go", Kind: acpsdk.ToolKindEdit,
		Status:   acpsdk.ToolCallStatusPending,
		RawInput: map[string]any{"file_path": "/repo/main.go"},
		Meta:     map[string]any{"claudeCode": map[string]any{"toolName": "Edit"}},
	}
	tests := []struct {
		name      string
		announced *acpsdk.SessionUpdateToolCall
		request   acpsdk.RequestPermissionRequest
		wantAllow bool
	}{
		{"edit with the stored kind", &editCall, slimRequest("edit-1", "Edit main.go", map[string]any{"file_path": "/repo/main.go"}), true},
		{"edit never announced", nil, slimRequest("edit-1", "Edit main.go", map[string]any{"file_path": "/repo/main.go"}), false},
		{"request kind execute over a stored edit", &editCall, func() acpsdk.RequestPermissionRequest {
			r := slimRequest("edit-1", "touch x", map[string]any{"command": "touch x"})
			r.ToolCall.Kind = acpsdk.Ptr(acpsdk.ToolKindExecute)
			return r
		}(), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conv := newPermissionTestConversation()
			conv.permissionFor = StandardPermissionPolicy()
			conv.permissionMode = ports.PermissionModeAcceptEdits
			if tt.announced != nil {
				announceTool(t, conv, *tt.announced)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan acpsdk.RequestPermissionResponse, 1)
			go func() {
				response, _ := conv.RequestPermission(ctx, tt.request)
				done <- response
			}()
			if tt.wantAllow {
				select {
				case response := <-done:
					if response.Outcome.Selected == nil || response.Outcome.Selected.OptionId != "allow_once" {
						t.Fatalf("response = %#v, want allow_once from the policy", response)
					}
				case <-time.After(2 * time.Second):
					t.Fatal("the edit waited for a person, want the accept-edits policy to allow it")
				}
				return
			}
			approval := waitForEvent(t, conv.events, ports.ChatEventApprovalRequested)
			if approval.RequestID == "" {
				t.Fatalf("approval = %#v, want a parked request", approval)
			}
			cancel()
			if response := <-done; response.Outcome.Cancelled == nil {
				t.Fatalf("cancelled approval response = %#v", response)
			}
		})
	}
}

// A Qwen question whose request carries only its id is read as a question
// from the stored call, after the merge, and is asked as input, not as an
// approval.
func TestLadoPermissionMergeQwenQuestionFromStoredCall(t *testing.T) {
	conv := newPermissionTestConversation()
	conv.accepted = make(map[string]persistentInteractionCommand)
	announceTool(t, conv, acpsdk.SessionUpdateToolCall{
		ToolCallId: "qwen-1", Title: "Ask the user", Status: acpsdk.ToolCallStatusPending,
		Meta: map[string]any{
			"qwenInteractionKind": "user_question",
			"qwenQuestions": []any{map[string]any{
				"question": "Which path?",
				"options":  []any{map[string]any{"label": "Path A"}, map[string]any{"label": "Path B"}},
			}},
		},
	})
	params := acpsdk.RequestPermissionRequest{
		ToolCall: acpsdk.ToolCallUpdate{ToolCallId: "qwen-1"},
		Options:  []acpsdk.PermissionOption{{OptionId: "proceed_once", Kind: acpsdk.PermissionOptionKindAllowOnce}},
	}
	if isQwenUserQuestion(params.ToolCall) {
		t.Fatal("the bare request is already a question; the test no longer needs the merge")
	}
	done := make(chan acpsdk.RequestPermissionResponse, 1)
	go func() {
		response, _ := conv.RequestPermission(context.Background(), params)
		done <- response
	}()
	input := waitForEvent(t, conv.events, ports.ChatEventInputRequested)
	if err := conv.ResolveInput(context.Background(), input.RequestID, ports.ChatInputResponse{
		Action: ports.ChatInputActionAccept, Content: map[string]any{"question_0": "Path A"},
	}); err != nil {
		t.Fatalf("ResolveInput: %v", err)
	}
	select {
	case response := <-done:
		if response.Outcome.Selected == nil || response.Outcome.Selected.OptionId != "proceed_once" {
			t.Fatalf("response = %#v, want the answered question", response)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for the answered question")
	}
}
