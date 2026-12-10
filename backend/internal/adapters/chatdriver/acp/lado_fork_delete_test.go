package acp

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	acpsdk "github.com/coder/acp-go-sdk"

	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

func TestIsLadoForkSessionMissing(t *testing.T) {
	const id = "0f8c2a3e-1111-4222-8333-444455556666"
	decode := func(t *testing.T, body string) error {
		t.Helper()
		var requestErr acpsdk.RequestError
		if err := json.Unmarshal([]byte(body), &requestErr); err != nil {
			t.Fatal(err)
		}
		return &requestErr
	}
	cases := []struct {
		name string
		body string
		id   string
		want bool
	}{
		{"any project directory", `{"code":-32603,"message":"Internal error","data":{"details":"Session ` + id + ` not found in any project directory"}}`, id, true},
		{"one project directory", `{"code":-32603,"message":"Internal error","data":{"details":"Session ` + id + ` not found in project directory for /work/project"}}`, id, true},
		{"no projects directory", `{"code":-32603,"message":"Internal error","data":{"details":"Session ` + id + ` not found (no projects directory)"}}`, id, true},
		{"other session id", `{"code":-32603,"message":"Internal error","data":{"details":"Session other-session not found in any project directory"}}`, id, false},
		{"id is only a prefix of the reported one", `{"code":-32603,"message":"Internal error","data":{"details":"Session ` + id + `-x not found in any project directory"}}`, id, false},
		{"other code", `{"code":-32000,"message":"Authentication required","data":{"details":"Session ` + id + ` not found in any project directory"}}`, id, false},
		{"other internal error", `{"code":-32603,"message":"Internal error","data":{"details":"EACCES: permission denied"}}`, id, false},
		{"plain Go error coerced to data.error", `{"code":-32603,"message":"Internal error","data":{"error":"Session ` + id + ` not found in any project directory"}}`, id, false},
		{"no data", `{"code":-32603,"message":"Internal error"}`, id, false},
		{"string data", `{"code":-32603,"message":"Internal error","data":"Session ` + id + ` not found in any project directory"}`, id, false},
		{"empty id", `{"code":-32603,"message":"Internal error","data":{"details":"Session  not found in any project directory"}}`, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isLadoForkSessionMissing(decode(t, tc.body), tc.id); got != tc.want {
				t.Fatalf("isLadoForkSessionMissing = %v, want %v", got, tc.want)
			}
		})
	}
	wrapped := fmt.Errorf("delete: %w", decode(t, cases[0].body))
	if !isLadoForkSessionMissing(wrapped, id) {
		t.Fatal("wrapped request error was not recognized")
	}
	if isLadoForkSessionMissing(nil, id) {
		t.Fatal("nil error counted as missing session")
	}
	if isLadoForkSessionMissing(errors.New("Session "+id+" not found in any project directory"), id) {
		t.Fatal("non-ACP error counted as missing session")
	}
}

func TestLadoACPDeleteForkTreatsMissingClaudeSessionAsDeleted(t *testing.T) {
	missing := func(id string) error {
		// A plain error would reach the client as data.error; the Claude
		// adapter's TypeScript SDK sends data.details.
		return &acpsdk.RequestError{Code: -32603, Message: "Internal error", Data: map[string]any{
			"details": "Session " + id + " not found in any project directory",
		}}
	}
	agent := &fakeAgent{capabilities: &acpsdk.AgentCapabilities{
		SessionCapabilities: acpsdk.SessionCapabilities{Delete: &acpsdk.SessionDeleteCapabilities{}},
	}}
	driver := forkTestDriver(agent)
	parent, err := driver.Start(t.Context(), ports.ChatStartConfig{WorkspacePath: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = parent.Close() }()
	deleter := parent.(ports.ChatForkDeleter)

	agent.mu.Lock()
	agent.deleteErr = missing("child")
	agent.mu.Unlock()
	if err := deleter.DeleteFork(t.Context(), "owned:child"); err != nil {
		t.Fatalf("missing Claude session was not treated as deleted: %v", err)
	}

	agent.mu.Lock()
	agent.deleteErr = missing("someone-else")
	agent.mu.Unlock()
	if err := deleter.DeleteFork(t.Context(), "owned:child"); err == nil {
		t.Fatal("a missing-session error for another id was treated as deleted")
	}

	agent.mu.Lock()
	defer agent.mu.Unlock()
	if len(agent.deletedForks) != 2 || agent.deletedForks[0] != "child" || agent.deletedForks[1] != "child" {
		t.Fatalf("deletions: %v", agent.deletedForks)
	}
}
