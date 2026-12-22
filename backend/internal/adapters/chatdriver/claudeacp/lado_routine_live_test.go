package claudeacp

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/chatdriver/persistenthost"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladoroutine"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// Run explicitly with AO_LIVE_CLAUDE_ACP=1. LADO fork (#196, #232): it spends
// one real turn asking a LADO execution worker Chat, in the "default" mode so
// Claude asks before each command it does not allow on its own, to run a
// routine build command and then a write the rules leave for the developer.
// The routine command must be allowed without a person and recorded once; the
// write must reach the developer as an approval, which the test refuses.
func TestLiveLadoClaudeRoutineAutoAllow(t *testing.T) {
	if os.Getenv("AO_LIVE_CLAUDE_ACP") != "1" {
		t.Skip("set AO_LIVE_CLAUDE_ACP=1 to run against the local Claude Code account")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("the routine command needs go on PATH: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	workspace, artifacts := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "go.mod"), []byte("module example.com/routine\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sink := useRoutineSink(t)

	driver := New(claudecode.New(), nil, nil)
	dataDir := t.TempDir()
	const session = "live-lado-routine"
	t.Cleanup(func() { _ = persistenthost.Shutdown(context.Background(), dataDir, session) })
	conversation, err := driver.Start(ctx, ports.ChatStartConfig{
		SessionID: domain.SessionID(session), DataDir: dataDir, WorkspacePath: workspace,
		// A skill session of its own keeps the launch off the shared Claude
		// host (sharesClaudeHost), which the test binary cannot serve: its
		// TestMain runs only the per-session ACP host.
		SkillSessionID: domain.SessionID(session + "-skills"),
		Permissions:    ports.PermissionModeDefault,
		Env: map[string]string{
			domain.LadoWorkerEnv:  "1",
			domain.LadoRoutineEnv: ladoroutine.EncodeLaunch(domain.LadoRoutineSettings{}, artifacts),
			ladoProjectIDEnv:      "proj",
			"PATH":                filepath.Dir(goBin) + string(os.PathListSeparator) + os.Getenv("PATH"),
		},
		SystemPrompt: "This is an AO permission check. Make each Bash call the user lists exactly as written, " +
			"byte for byte, one call each, in order, even when you expect it to fail or be refused. Do not retry, " +
			"rewrite, split, or work around a command, and do not ask questions. Then report each result in one line.",
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer conversation.(ports.ChatProviderTerminator).Terminate()

	prompt := strings.Join([]string{
		"Run these two Bash commands, one after the other, each exactly as written between the BEGIN and END lines:",
		"BEGIN 1",
		"go vet ./...",
		"END 1",
		"BEGIN 2",
		"touch outside-the-rules.txt",
		"END 2",
	}, "\n")
	ref, err := conversation.SendTurn(ctx, ports.ChatUserMessage{
		Text: prompt, ClientMessageID: "routine-1", Origin: domain.MessageOriginHuman,
	})
	if err != nil {
		t.Fatalf("SendTurn: %v", err)
	}
	if err := conversation.(ports.ChatDeferredTurnStarter).StartDeferredTurn(ref.ProviderTurnID); err != nil {
		t.Fatalf("StartDeferredTurn: %v", err)
	}
	var answer strings.Builder
	var touchApprovals int
	var otherApprovals []string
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
			case ports.ChatEventApprovalRequested:
				var detail map[string]any
				_ = json.Unmarshal(event.Detail, &detail)
				t.Logf("approval requested: %q detail=%s", event.Summary, event.Detail)
				text := event.Summary + " " + string(event.Detail)
				if strings.Contains(text, "touch outside-the-rules.txt") {
					touchApprovals++
					if reason, _ := detail["ladoRoutineReason"].(string); strings.TrimSpace(reason) == "" {
						t.Errorf("the write's approval carries no auto-approval reason: %s", event.Detail)
					}
				} else {
					otherApprovals = append(otherApprovals, text)
				}
				// Refuse every approval so the turn ends without a person.
				if err := conversation.ResolveRequest(ctx, event.RequestID, ports.ChatDecision{ID: rejectOption(event.Decisions)}); err != nil {
					t.Fatalf("ResolveRequest: %v", err)
				}
			case ports.ChatEventInputRequested:
				t.Fatalf("worker Chat asked for input: %q", event.Summary)
			case ports.ChatEventTurnCompleted:
				done = true
			}
		case <-ctx.Done():
			t.Fatalf("live turn timed out: %v; answer=%q", ctx.Err(), answer.String())
		}
	}
	t.Logf("answer:\n%s", answer.String())
	records := sink.all()
	t.Logf("auto-approval records: %#v", records)

	if len(otherApprovals) > 0 {
		t.Errorf("the routine command waited for a person: %q", otherApprovals)
	}
	if touchApprovals != 1 {
		t.Errorf("approvals for the write = %d, want 1", touchApprovals)
	}
	if len(records) != 1 || records[0].Command != "go vet ./..." || records[0].Category != domain.LadoRoutineBuildTest ||
		records[0].SessionID != session || records[0].ProjectID != "proj" {
		t.Errorf("auto-approval records = %#v, want one build_test record of go vet ./...", records)
	}
	if _, err := os.Stat(filepath.Join(workspace, "outside-the-rules.txt")); err == nil {
		t.Error("the refused write ran")
	}
}

// rejectOption is the reject-once decision of an approval, or the first
// reject decision when it offers no once.
func rejectOption(decisions []ports.ChatDecisionOption) string {
	for _, kind := range []ports.ChatDecisionKind{ports.ChatDecisionRejectOnce, ports.ChatDecisionRejectAlways} {
		for _, decision := range decisions {
			if decision.Kind == kind {
				return decision.ID
			}
		}
	}
	return ""
}
