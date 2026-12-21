package acp

// LADO fork (#196): the SessionPermissionHook answers a permission request the
// policies left, before AO parks it for a person, and the request it leaves
// carries its note on the approval Detail.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// hookRecorder builds a hook per launch and counts its calls.
type hookRecorder struct {
	mu       sync.Mutex
	launches []LaunchConfig
	calls    int
	answer   func(acpsdk.RequestPermissionRequest) (acpsdk.PermissionOptionId, bool, PermissionNote)
}

func (r *hookRecorder) factory(cfg LaunchConfig) SessionPermissionHook {
	r.mu.Lock()
	r.launches = append(r.launches, cfg)
	r.mu.Unlock()
	return func(_ ports.PermissionMode, params acpsdk.RequestPermissionRequest) (acpsdk.PermissionOptionId, bool, PermissionNote) {
		r.mu.Lock()
		r.calls++
		r.mu.Unlock()
		return r.answer(params)
	}
}

func (r *hookRecorder) counts() (int, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.launches), r.calls
}

func hookDriver(t *testing.T, r *hookRecorder, policy PermissionPolicy) (*Driver, *fakeAgent) {
	t.Helper()
	agent := &fakeAgent{}
	driver := New(Config{
		Harness:               domain.HarnessClaudeCode,
		Capabilities:          ports.ChatCapabilities{ports.ChatCapabilityApprovals: true},
		Probe:                 func(context.Context) error { return nil },
		Launch:                func(context.Context, LaunchConfig) (Launch, error) { return Launch{Command: "fake"}, nil },
		PermissionPolicy:      policy,
		SessionPermissionHook: r.factory,
		ReadOnly: func(LaunchConfig) ReadOnlySession {
			return ReadOnlySession{Mode: "default", PermissionPolicy: func(ports.PermissionMode, acpsdk.RequestPermissionRequest) (acpsdk.PermissionOptionId, bool) {
				return "reject-once", true
			}}
		},
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	driver.useTestProcess(fakeSpawn(agent))
	return driver, agent
}

func bashPermissionRequest(command string) acpsdk.RequestPermissionRequest {
	return acpsdk.RequestPermissionRequest{
		ToolCall: acpsdk.ToolCallUpdate{
			ToolCallId: "bash-1", Kind: acpsdk.Ptr(acpsdk.ToolKindExecute),
			RawInput: map[string]any{"command": command},
			Meta:     map[string]any{"claudeCode": map[string]any{"toolName": "Bash"}},
		},
		Options: []acpsdk.PermissionOption{
			{OptionId: "allow-always", Name: "Always", Kind: acpsdk.PermissionOptionKindAllowAlways},
			{OptionId: "allow-once", Name: "Allow", Kind: acpsdk.PermissionOptionKindAllowOnce},
			{OptionId: "reject-once", Name: "Deny", Kind: acpsdk.PermissionOptionKindRejectOnce},
		},
	}
}

func expectNoEvent(t *testing.T, events <-chan ports.ChatEvent) {
	t.Helper()
	select {
	case event := <-events:
		t.Fatalf("hook-answered request emitted an event: %#v", event)
	case <-time.After(30 * time.Millisecond):
	}
}

func TestSessionPermissionHookAnswersBeforeParking(t *testing.T) {
	r := &hookRecorder{answer: func(acpsdk.RequestPermissionRequest) (acpsdk.PermissionOptionId, bool, PermissionNote) {
		return "allow-once", true, PermissionNote{}
	}}
	driver, _ := hookDriver(t, r, nil)
	env := map[string]string{"AO_LADO_WORKER": "1"}
	opened, err := driver.Start(context.Background(), ports.ChatStartConfig{
		SessionID: "worker-1", WorkspacePath: t.TempDir(), Env: env,
		Permissions: ports.PermissionModeAcceptEdits,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer opened.Close()
	_ = nextEvent(t, opened.Events())

	response, err := opened.(*conversation).RequestPermission(context.Background(), bashPermissionRequest("go test ./..."))
	if err != nil {
		t.Fatalf("RequestPermission: %v", err)
	}
	if response.Outcome.Selected == nil || response.Outcome.Selected.OptionId != "allow-once" {
		t.Fatalf("permission response = %#v, want the hook's allow-once", response)
	}
	expectNoEvent(t, opened.Events())
	launches, calls := r.counts()
	if launches != 1 || calls != 1 {
		t.Fatalf("hook launches = %d, calls = %d; want 1 and 1", launches, calls)
	}
	r.mu.Lock()
	got := r.launches[0]
	r.mu.Unlock()
	if got.SessionID != "worker-1" || got.Env["AO_LADO_WORKER"] != "1" {
		t.Fatalf("hook launch config = %#v, want the session's launch", got)
	}
}

func TestSessionPermissionHookOnResume(t *testing.T) {
	r := &hookRecorder{answer: func(acpsdk.RequestPermissionRequest) (acpsdk.PermissionOptionId, bool, PermissionNote) {
		return "allow-once", true, PermissionNote{}
	}}
	driver, _ := hookDriver(t, r, nil)
	opened, err := driver.Resume(context.Background(), ports.ChatResumeConfig{
		SessionID: "worker-1", ProviderConversationID: "provider-session-1", WorkspacePath: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	defer opened.Close()
	response, err := opened.(*conversation).RequestPermission(context.Background(), bashPermissionRequest("go test ./..."))
	if err != nil {
		t.Fatalf("RequestPermission: %v", err)
	}
	if response.Outcome.Selected == nil || response.Outcome.Selected.OptionId != "allow-once" {
		t.Fatalf("permission response after resume = %#v, want the hook's allow-once", response)
	}
}

func TestSessionPermissionHookNoteGoesOnTheApprovalDetail(t *testing.T) {
	r := &hookRecorder{answer: func(acpsdk.RequestPermissionRequest) (acpsdk.PermissionOptionId, bool, PermissionNote) {
		return "", false, PermissionNote{Reason: "rg --hidden 은 숨김 파일을 읽음", Category: "read"}
	}}
	driver, _ := hookDriver(t, r, nil)
	opened, err := driver.Start(context.Background(), ports.ChatStartConfig{WorkspacePath: t.TempDir()})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer opened.Close()
	_ = nextEvent(t, opened.Events())

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan acpsdk.RequestPermissionResponse, 1)
	go func() {
		response, _ := opened.(*conversation).RequestPermission(ctx, bashPermissionRequest("rg --hidden token"))
		done <- response
	}()
	requested := nextEvent(t, opened.Events())
	if requested.Kind != ports.ChatEventApprovalRequested {
		t.Fatalf("event = %#v, want the parked approval", requested)
	}
	var detail map[string]any
	if err := json.Unmarshal(requested.Detail, &detail); err != nil {
		t.Fatalf("approval detail: %v", err)
	}
	if detail["ladoRoutineReason"] != "rg --hidden 은 숨김 파일을 읽음" || detail["ladoRoutineCategory"] != "read" {
		t.Fatalf("approval detail = %#v, want the hook's note", detail)
	}
	if detail["providerToolName"] != "Bash" || detail["toolKind"] != "execute" {
		t.Fatalf("approval detail lost its tool fields: %#v", detail)
	}
	cancel()
	if response := <-done; response.Outcome.Cancelled == nil {
		t.Fatalf("cancelled approval response = %#v", response)
	}
}

func TestApprovalDetailWithoutNoteHasNoRoutineKeys(t *testing.T) {
	detail := string(approvalToolDetail(acpsdk.ToolCallUpdate{Kind: acpsdk.Ptr(acpsdk.ToolKindExecute)}, domain.ActivityKindCommand))
	if strings.Contains(detail, "ladoRoutine") {
		t.Fatalf("detail without a note = %s, want no ladoRoutine keys", detail)
	}
}

func TestSessionPermissionHookRunsAfterThePolicy(t *testing.T) {
	r := &hookRecorder{answer: func(acpsdk.RequestPermissionRequest) (acpsdk.PermissionOptionId, bool, PermissionNote) {
		return "allow-once", true, PermissionNote{}
	}}
	driver, _ := hookDriver(t, r, func(ports.PermissionMode, acpsdk.RequestPermissionRequest) (acpsdk.PermissionOptionId, bool) {
		return "reject-once", true
	})
	opened, err := driver.Start(context.Background(), ports.ChatStartConfig{WorkspacePath: t.TempDir()})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer opened.Close()
	_ = nextEvent(t, opened.Events())
	response, err := opened.(*conversation).RequestPermission(context.Background(), bashPermissionRequest("go test ./..."))
	if err != nil {
		t.Fatalf("RequestPermission: %v", err)
	}
	if response.Outcome.Selected == nil || response.Outcome.Selected.OptionId != "reject-once" {
		t.Fatalf("permission response = %#v, want the policy's answer", response)
	}
	if _, calls := r.counts(); calls != 0 {
		t.Fatalf("hook calls = %d after the policy handled the request, want 0", calls)
	}
}

func TestSessionPermissionHookSkipsReadOnlyLaunches(t *testing.T) {
	r := &hookRecorder{answer: func(acpsdk.RequestPermissionRequest) (acpsdk.PermissionOptionId, bool, PermissionNote) {
		return "allow-once", true, PermissionNote{}
	}}
	driver, _ := hookDriver(t, r, nil)
	opened, err := driver.Start(context.Background(), ports.ChatStartConfig{WorkspacePath: t.TempDir(), ReadOnly: true})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer opened.Close()
	_ = nextEvent(t, opened.Events())
	response, err := opened.(*conversation).RequestPermission(context.Background(), bashPermissionRequest("go test ./..."))
	if err != nil {
		t.Fatalf("RequestPermission: %v", err)
	}
	if response.Outcome.Selected == nil || response.Outcome.Selected.OptionId != "reject-once" {
		t.Fatalf("read-only response = %#v, want the read-only policy's answer", response)
	}
	if launches, calls := r.counts(); launches != 0 || calls != 0 {
		t.Fatalf("read-only launch built %d hooks and called %d, want none", launches, calls)
	}
}

func TestSessionPermissionHookRefusesUnofferedOption(t *testing.T) {
	r := &hookRecorder{answer: func(acpsdk.RequestPermissionRequest) (acpsdk.PermissionOptionId, bool, PermissionNote) {
		return "made-up", true, PermissionNote{}
	}}
	driver, _ := hookDriver(t, r, nil)
	opened, err := driver.Start(context.Background(), ports.ChatStartConfig{WorkspacePath: t.TempDir()})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer opened.Close()
	_ = nextEvent(t, opened.Events())
	_, err = opened.(*conversation).RequestPermission(context.Background(), bashPermissionRequest("go test ./..."))
	if err == nil || !strings.Contains(err.Error(), "session permission hook selected unoffered option") {
		t.Fatalf("RequestPermission error = %v, want the unoffered-option refusal", err)
	}
}
