package claudeacp

// LADO fork (#232): claude-agent-acp 0.118 asks an AIR client (AO sends
// _meta.jetbrains.air) for permission with only toolCallId, title and
// rawInput, after it sent the full tool_call for the same id. These tests run
// the real Claude driver against a fake adapter that sends exactly that, so
// the read-only reviewer policy and the #196 auto-approval hook both answer
// the slim request the way the old full one was answered.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"

	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/chatdriver/persistenthost"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladoroutine"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// ladoPermissionWireEnv names the file the fake adapter appends each
// permission answer to. Set, it turns the test binary into the adapter.
const ladoPermissionWireEnv = "AO_TEST_LADO_PERMISSION_WIRE_OUT"

func init() {
	out := os.Getenv(ladoPermissionWireEnv)
	if out == "" || (len(os.Args) > 1 && os.Args[1] == "chat-host") {
		return
	}
	if err := serveLadoPermissionWireFixture(out); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

// wireCall is one tool call the fake adapter makes in a turn. The test sends
// it as the prompt, between wireBegin and wireEnd.
type wireCall struct {
	ID string `json:"id"`
	// Announce sends the full tool_call before the permission request, as
	// 0.118 does; false asks for an id AO never saw.
	Announce bool           `json:"announce"`
	Kind     string         `json:"kind"`
	ToolName string         `json:"toolName"`
	Title    string         `json:"title"`
	Input    map[string]any `json:"input"`
}

// wireAnswer is how AO answered one permission request.
type wireAnswer struct {
	ID       string `json:"id"`
	Outcome  string `json:"outcome"`
	OptionID string `json:"optionId"`
}

const (
	wireBegin = "LADO-WIRE<<"
	wireEnd   = ">>LADO-WIRE"
)

// serveLadoPermissionWireFixture is a child-process ACP peer shaped like
// serveClaudeUsageLimitFixture; it never launches Claude.
func serveLadoPermissionWireFixture(out string) error {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 1<<20), 1<<24)
	encoder := json.NewEncoder(os.Stdout)
	send := func(message map[string]any) error {
		message["jsonrpc"] = "2.0"
		return encoder.Encode(message)
	}
	next := 1000
	for scanner.Scan() {
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			return err
		}
		if len(request.ID) == 0 || request.Method == "" {
			continue
		}
		result := `{}`
		switch request.Method {
		case "initialize":
			var params acpsdk.InitializeRequest
			if err := json.Unmarshal(request.Params, &params); err != nil {
				return err
			}
			// The slim request is what 0.118 sends an AIR client.
			air := claudeNestedMap(claudeNestedMap(params.ClientCapabilities.Meta, "jetbrains"), "air")
			if air["version"] != float64(1) {
				return errors.New("AO did not present itself as an AIR client")
			}
			result = `{"protocolVersion":1,"agentCapabilities":{}}`
		case "session/new":
			result = `{"sessionId":"native-claude-session"}`
		case "session/set_mode", "session/close":
		case "session/prompt":
			var params acpsdk.PromptRequest
			if err := json.Unmarshal(request.Params, &params); err != nil {
				return err
			}
			var text strings.Builder
			for _, block := range params.Prompt {
				if block.Text != nil {
					text.WriteString(block.Text.Text)
				}
			}
			start, end := strings.Index(text.String(), wireBegin), strings.Index(text.String(), wireEnd)
			if start < 0 || end < start {
				return fmt.Errorf("prompt carries no wire calls: %q", text.String())
			}
			var calls []wireCall
			if err := json.Unmarshal([]byte(text.String()[start+len(wireBegin):end]), &calls); err != nil {
				return err
			}
			for _, call := range calls {
				if call.Announce {
					update := map[string]any{
						"sessionUpdate": "tool_call", "toolCallId": call.ID, "title": call.Title,
						"kind": call.Kind, "status": "pending", "rawInput": call.Input,
						"_meta": map[string]any{"claudeCode": map[string]any{"toolName": call.ToolName}},
					}
					if err := send(map[string]any{"method": "session/update", "params": map[string]any{
						"sessionId": "native-claude-session", "update": update,
					}}); err != nil {
						return err
					}
				}
				next++
				// 0.118's permissionToolCall for an AIR client: no kind, no _meta.
				if err := send(map[string]any{"id": next, "method": "session/request_permission", "params": map[string]any{
					"sessionId": "native-claude-session",
					"toolCall":  map[string]any{"toolCallId": call.ID, "title": call.Title, "rawInput": call.Input},
					"options": []map[string]any{
						{"optionId": "allow_always", "name": "Always Allow", "kind": "allow_always"},
						{"optionId": "allow", "name": "Allow", "kind": "allow_once"},
						{"optionId": "reject", "name": "Reject", "kind": "reject_once"},
					},
				}}); err != nil {
					return err
				}
				answer, err := awaitWireResponse(scanner, next)
				if err != nil {
					return err
				}
				answer.ID = call.ID
				if err := appendWireAnswer(out, answer); err != nil {
					return err
				}
			}
			result = `{"stopReason":"end_turn"}`
		default:
			return fmt.Errorf("unexpected fixture request %q", request.Method)
		}
		if err := send(map[string]any{"id": request.ID, "result": json.RawMessage(result)}); err != nil {
			return err
		}
	}
	return scanner.Err()
}

// awaitWireResponse reads AO's answer to the fixture's request id.
func awaitWireResponse(scanner *bufio.Scanner, id int) (wireAnswer, error) {
	for scanner.Scan() {
		var message struct {
			ID     *int            `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &message); err != nil {
			return wireAnswer{}, err
		}
		if message.Method != "" || message.ID == nil || *message.ID != id {
			continue
		}
		if len(message.Error) > 0 {
			return wireAnswer{Outcome: "error: " + string(message.Error)}, nil
		}
		var response acpsdk.RequestPermissionResponse
		if err := json.Unmarshal(message.Result, &response); err != nil {
			return wireAnswer{}, err
		}
		if response.Outcome.Selected != nil {
			return wireAnswer{Outcome: "selected", OptionID: string(response.Outcome.Selected.OptionId)}, nil
		}
		return wireAnswer{Outcome: "cancelled"}, nil
	}
	if err := scanner.Err(); err != nil {
		return wireAnswer{}, err
	}
	return wireAnswer{}, errors.New("AO closed the connection before answering")
}

func appendWireAnswer(path string, answer wireAnswer) error {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	return json.NewEncoder(file).Encode(answer)
}

func readWireAnswers(t *testing.T, path string) map[string]wireAnswer {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the fake adapter recorded no answer: %v", err)
	}
	answers := map[string]wireAnswer{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var answer wireAnswer
		if err := json.Unmarshal([]byte(line), &answer); err != nil {
			t.Fatalf("answer %q: %v", line, err)
		}
		answers[answer.ID] = answer
	}
	return answers
}

// wireTurn starts a Chat on the fake adapter, runs one turn of calls and
// refuses each approval AO parks for a person. It returns AO's answers by
// call id and the ids whose approvals were parked.
func wireTurn(t *testing.T, cfg ports.ChatStartConfig, calls []wireCall) (map[string]wireAnswer, []string) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "answers.jsonl")
	t.Setenv("AO_CLAUDE_ACP_COMMAND", executable)
	t.Setenv(ladoPermissionWireEnv, out)
	// Avoid model discovery or any call to the installed Claude executable.
	t.Setenv("CLAUDE_MODEL_CONFIG", `{"availableModels":["fixture-model"]}`)
	driver := New(quotaFixtureClaudePlugin{binary: executable}, nil, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg.DataDir, cfg.WorkspacePath = t.TempDir(), t.TempDir()
	// A skill session of its own keeps a worker off the shared Claude host
	// (sharesClaudeHost), which the test binary cannot serve.
	cfg.SkillSessionID = cfg.SessionID + "-skills"
	t.Cleanup(func() { _ = persistenthost.Shutdown(context.Background(), cfg.DataDir, string(cfg.SessionID)) })
	conversation, err := driver.Start(ctx, cfg)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer conversation.(ports.ChatProviderTerminator).Terminate()
	payload, err := json.Marshal(calls)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := conversation.SendTurn(ctx, ports.ChatUserMessage{
		Text: wireBegin + string(payload) + wireEnd, ClientMessageID: "wire-1", Origin: domain.MessageOriginHuman,
	})
	if err != nil {
		t.Fatalf("SendTurn: %v", err)
	}
	if err := conversation.(ports.ChatDeferredTurnStarter).StartDeferredTurn(ref.ProviderTurnID); err != nil {
		t.Fatalf("StartDeferredTurn: %v", err)
	}
	var parked []string
	for done := false; !done; {
		select {
		case event, ok := <-conversation.Events():
			if !ok {
				t.Fatal("controller closed before the turn completed")
			}
			switch event.Kind {
			case ports.ChatEventApprovalRequested:
				var detail map[string]any
				_ = json.Unmarshal(event.Detail, &detail)
				input, _ := detail["input"].(map[string]any)
				command, _ := input["command"].(string)
				parked = append(parked, command)
				if err := conversation.ResolveRequest(ctx, event.RequestID, ports.ChatDecision{ID: rejectOption(event.Decisions)}); err != nil {
					t.Fatalf("ResolveRequest: %v", err)
				}
			case ports.ChatEventInputRequested:
				t.Fatalf("Chat asked for input: %q", event.Summary)
			case ports.ChatEventTurnCompleted:
				if event.TurnState != domain.TurnStateCompleted {
					t.Fatalf("turn state = %q: %v", event.TurnState, event.Err)
				}
				done = true
			}
		case <-ctx.Done():
			t.Fatalf("turn timed out: %v", ctx.Err())
		}
	}
	return readWireAnswers(t, out), parked
}

func bashWireCall(id, command string) wireCall {
	return wireCall{
		ID: id, Announce: true, Kind: string(acpsdk.ToolKindExecute), ToolName: "Bash", Title: command,
		Input: map[string]any{"command": command},
	}
}

func TestLadoPermissionWireReviewerSubmits(t *testing.T) {
	// The review POST of TestReviewerPermissionPolicyAllowsOnlyTheSubmitCommands.
	const post = `printf '%s' '{"event":"COMMENT"}' | gh api --method POST repos/acme/app/pulls/12/reviews --input - --jq '.id'`
	never := bashWireCall("never-announced", ladoGitLabSubmitCommand("proj-7"))
	never.Announce = false
	calls := []wireCall{
		bashWireCall("github-submit", post),
		bashWireCall("gitlab-submit", ladoGitLabSubmitCommand("proj-7")),
		bashWireCall("other-worker", ladoGitLabSubmitCommand("proj-8")),
		bashWireCall("not-a-submit", "touch pwned"),
		never,
	}
	if !allowsGitHubSubmit(post, "proj-7") {
		t.Fatalf("the GitHub command %q is not a submit the reviewer policy allows", post)
	}
	answers, parked := wireTurn(t, ports.ChatStartConfig{
		SessionID: "proj-7-review", Permissions: ports.PermissionModeAuto, ReadOnly: true,
		Env: map[string]string{"AO_REVIEW_WORKER_SESSION_ID": "proj-7"},
	}, calls)
	if len(parked) != 0 {
		t.Fatalf("read-only Chat waited for a person on %q", parked)
	}
	want := map[string]wireAnswer{
		"github-submit":   {ID: "github-submit", Outcome: "selected", OptionID: "allow"},
		"gitlab-submit":   {ID: "gitlab-submit", Outcome: "selected", OptionID: "allow"},
		"other-worker":    {ID: "other-worker", Outcome: "selected", OptionID: "reject"},
		"not-a-submit":    {ID: "not-a-submit", Outcome: "selected", OptionID: "reject"},
		"never-announced": {ID: "never-announced", Outcome: "selected", OptionID: "reject"},
	}
	for id, w := range want {
		if answers[id] != w {
			t.Errorf("answer for %s = %#v, want %#v", id, answers[id], w)
		}
	}
}

func TestLadoPermissionWireWorkerRoutine(t *testing.T) {
	sink := useRoutineSink(t)
	never := bashWireCall("never-announced", "go vet ./...")
	never.Announce = false
	calls := []wireCall{
		bashWireCall("routine", "go vet ./..."),
		bashWireCall("outside", "git push origin HEAD"),
		never,
	}
	answers, parked := wireTurn(t, ports.ChatStartConfig{
		SessionID: "proj-7", Permissions: ports.PermissionModeDefault,
		Env: map[string]string{
			domain.LadoWorkerEnv:  "1",
			domain.LadoRoutineEnv: ladoroutine.EncodeLaunch(domain.LadoRoutineSettings{}, t.TempDir()),
			ladoProjectIDEnv:      "proj",
		},
	}, calls)
	if got := answers["routine"]; got.Outcome != "selected" || got.OptionID != "allow" {
		t.Errorf("routine answer = %#v, want allow once without a person", got)
	}
	for _, id := range []string{"outside", "never-announced"} {
		if got := answers[id]; got.Outcome != "selected" || got.OptionID != "reject" {
			t.Errorf("%s answer = %#v, want the person's reject", id, got)
		}
	}
	if want := []string{"git push origin HEAD", "go vet ./..."}; strings.Join(parked, "|") != strings.Join(want, "|") {
		t.Errorf("approvals parked for %q, want %q", parked, want)
	}
	records := sink.all()
	if len(records) != 1 || records[0].Command != "go vet ./..." || records[0].Category != domain.LadoRoutineBuildTest ||
		records[0].SessionID != "proj-7" {
		t.Errorf("auto-approval records = %#v, want one build_test record of go vet ./...", records)
	}
}

// allowsGitHubSubmit checks the fixture's GitHub command against the policy
// with a full request, so the wire test fails on the merge, not the command.
func allowsGitHubSubmit(command, worker string) bool {
	got, handled := reviewerPermissionPolicy(worker)(ports.PermissionModeAuto, acpsdk.RequestPermissionRequest{
		Options: []acpsdk.PermissionOption{{OptionId: "allow", Kind: acpsdk.PermissionOptionKindAllowOnce}},
		ToolCall: acpsdk.ToolCallUpdate{
			ToolCallId: "check", Kind: acpsdk.Ptr(acpsdk.ToolKindExecute), RawInput: map[string]any{"command": command},
		},
	})
	return handled && got == "allow"
}
