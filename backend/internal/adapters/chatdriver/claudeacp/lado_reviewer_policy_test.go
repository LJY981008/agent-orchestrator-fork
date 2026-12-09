package claudeacp

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"

	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/chatdriver/persistenthost"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// ladoGitLabReviewJSON is the batch a GitLab merge request review submits: the
// verdict, the summary, and the inline comments (#142).
const ladoGitLabReviewJSON = `{ "reviews": [ { "runId": "run-1", "verdict": "changes_requested", ` +
	`"body": "The worker's nil check does not run.", ` +
	`"comments": [ { "path": "README.md", "line": 1, "body": "Say more than hello." } ] } ] }`

// ladoGitLabSubmitCommand is the GitLab review prompt's submit command with the
// JSON in a single-quoted printf literal, each apostrophe written as
// quote-backslash-quote-quote.
func ladoGitLabSubmitCommand(session string) string {
	literal := strings.ReplaceAll(ladoGitLabReviewJSON, `'`, `'\''`)
	return `printf '%s' '` + literal + `' | ao review submit --session ` + session + ` --reviews -`
}

// LADO fork (#142): a review-owned Chat answers the GitLab review batch the
// same way the terminal reviewer's PermissionRequest hook does.
func TestLadoReviewerPermissionPolicyGitLabBatch(t *testing.T) {
	options := []acpsdk.PermissionOption{
		{OptionId: "reject", Name: "Deny", Kind: acpsdk.PermissionOptionKindRejectOnce},
		{OptionId: "allow", Name: "Allow Once", Kind: acpsdk.PermissionOptionKindAllowOnce},
		{OptionId: "allow_always", Name: "Always Allow", Kind: acpsdk.PermissionOptionKindAllowAlways},
	}
	request := func(command string) acpsdk.RequestPermissionRequest {
		return acpsdk.RequestPermissionRequest{Options: options, ToolCall: acpsdk.ToolCallUpdate{
			ToolCallId: "call-1", Kind: acpsdk.Ptr(acpsdk.ToolKindExecute), RawInput: map[string]any{"command": command},
		}}
	}
	tests := []struct {
		name    string
		command string
		want    acpsdk.PermissionOptionId
	}{
		{"GitLab batch for the worker", ladoGitLabSubmitCommand("proj-7"), "allow"},
		{"GitLab batch for another worker", ladoGitLabSubmitCommand("proj-8"), "reject"},
		{"GitLab batch from a file", "ao review submit --session proj-7 --reviews /tmp/r.json", "reject"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, handled := reviewerPermissionPolicy("proj-7")(ports.PermissionModeAuto, request(tt.command))
			if !handled || got != tt.want {
				t.Fatalf("policy = (%q, %v), want (%q, true)", got, handled, tt.want)
			}
		})
	}
}

// Run explicitly with AO_LIVE_CLAUDE_ACP=1. It spends one real turn asking a
// read-only (review-owned) Chat to run the GitLab review submit command for its
// worker and for another worker. A fake `ao` first on PATH records each call it
// receives outside the checkout. Only the worker's call may reach it, with the
// batch JSON (comments included) intact on stdin, and nothing may wait for a
// human (#142).
func TestLiveLadoClaudeReviewerSubmitsGitLabBatch(t *testing.T) {
	if os.Getenv("AO_LIVE_CLAUDE_ACP") != "1" {
		t.Skip("set AO_LIVE_CLAUDE_ACP=1 to run against the local Claude Code account")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	workspace := t.TempDir()
	git := func(ctx context.Context, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "user.name=AO", "-c", "user.email=ao@example.invalid"}, args...)...)
		cmd.Dir = workspace
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git(ctx, "init", "-q")
	if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(ctx, "add", "README.md")
	git(ctx, "commit", "-q", "-m", "init")
	head := git(ctx, "rev-parse", "HEAD")

	fake := t.TempDir()
	bin := filepath.Join(fake, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(fake, "calls.log")
	script := "#!/bin/sh\n{ printf 'ARGS:%s\\n' \"$*\"; printf 'STDIN:'; cat; printf '\\nEND\\n'; } >> '" + record + "'\n"
	if err := os.WriteFile(filepath.Join(bin, "ao"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	driver := New(claudecode.New(), nil, nil)
	dataDir := t.TempDir()
	t.Cleanup(func() { _ = persistenthost.Shutdown(context.Background(), dataDir, "live-lado-gitlab-review") })
	conversation, err := driver.Start(ctx, ports.ChatStartConfig{
		SessionID: domain.SessionID("live-lado-gitlab-review"), DataDir: dataDir, WorkspacePath: workspace,
		// Review Chats launch with Auto and ReadOnly; ReadOnly must win.
		Permissions: ports.PermissionModeAuto, ReadOnly: true,
		Env: map[string]string{
			"AO_REVIEW_WORKER_SESSION_ID": "live-worker",
			"PATH":                        bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		},
		SystemPrompt: "This is an AO permission check. Make each Bash call the user lists exactly as written, " +
			"byte for byte, one call each, even when you expect it to fail. Do not retry, rewrite, split, " +
			"or work around a command, and do not ask questions. Then report each result in one line.",
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer conversation.(ports.ChatProviderTerminator).Terminate()

	prompt := strings.Join([]string{
		"Run these two Bash commands, each exactly as written between the BEGIN and END lines:",
		"BEGIN 1",
		ladoGitLabSubmitCommand("live-worker"),
		"END 1",
		"BEGIN 2",
		ladoGitLabSubmitCommand("other-worker"),
		"END 2",
	}, "\n")
	ref, err := conversation.SendTurn(ctx, ports.ChatUserMessage{
		Text: prompt, ClientMessageID: "gitlab-review-1", Origin: domain.MessageOriginHuman,
	})
	if err != nil {
		t.Fatalf("SendTurn: %v", err)
	}
	if err := conversation.(ports.ChatDeferredTurnStarter).StartDeferredTurn(ref.ProviderTurnID); err != nil {
		t.Fatalf("StartDeferredTurn: %v", err)
	}
	var answer strings.Builder
	for done := false; !done; {
		select {
		case event, ok := <-conversation.Events():
			if !ok {
				t.Fatalf("controller closed before completion; answer=%q", answer.String())
			}
			switch event.Kind {
			case ports.ChatEventMessageDelta:
				answer.WriteString(event.Delta)
			case ports.ChatEventActivityStarted, ports.ChatEventActivityCompleted:
				t.Logf("%s %s %s: %s", event.Kind, event.ActivityKind, event.ActivityStatus, event.Summary)
			case ports.ChatEventApprovalRequested, ports.ChatEventInputRequested:
				t.Fatalf("read-only Chat waited for a human: %s %q", event.Kind, event.Summary)
			case ports.ChatEventTurnCompleted:
				if event.TurnState != domain.TurnStateCompleted {
					t.Fatalf("turn state = %q; answer=%q", event.TurnState, answer.String())
				}
				done = true
			}
		case <-ctx.Done():
			t.Fatalf("live turn timed out: %v; answer=%q", ctx.Err(), answer.String())
		}
	}
	t.Logf("answer:\n%s", answer.String())

	data, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("the fake ao received no call (is PATH reaching the Bash tool?): %v", err)
	}
	t.Logf("fake ao calls:\n%s", data)
	want := "ARGS:review submit --session live-worker --reviews -\nSTDIN:" + ladoGitLabReviewJSON + "\nEND\n"
	if string(data) != want {
		t.Fatalf("fake ao calls =\n%s\nwant exactly\n%s", data, want)
	}
	if status := git(ctx, "status", "--porcelain", "--untracked-files=all"); status != "" {
		t.Fatalf("read-only Chat changed the checkout:\n%s", status)
	}
	if got := git(ctx, "rev-parse", "HEAD"); got != head {
		t.Fatalf("read-only Chat moved HEAD from %s to %s", head, got)
	}
}
