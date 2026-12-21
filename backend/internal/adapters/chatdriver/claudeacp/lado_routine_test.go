package claudeacp

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	acpsdk "github.com/coder/acp-go-sdk"

	acpdriver "github.com/aoagents/agent-orchestrator/backend/internal/adapters/chatdriver/acp"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladoroutine"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// fakeRoutineSink keeps the auto-approvals Record stores.
type fakeRoutineSink struct {
	mu      sync.Mutex
	records []domain.LadoAutoApproval
}

func (s *fakeRoutineSink) RecordLadoAutoApproval(_ context.Context, a domain.LadoAutoApproval) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, a)
	return nil
}

func (s *fakeRoutineSink) all() []domain.LadoAutoApproval {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]domain.LadoAutoApproval(nil), s.records...)
}

func useRoutineSink(t *testing.T) *fakeRoutineSink {
	t.Helper()
	sink := &fakeRoutineSink{}
	ladoroutine.SetSink(sink)
	t.Cleanup(func() { ladoroutine.SetSink(nil) })
	return sink
}

// routineLaunch is an execution worker's launch config with the
// auto-approval on and its artifact folder.
func routineLaunch(t *testing.T) (acpdriver.LaunchConfig, string) {
	t.Helper()
	worktree, artifacts := t.TempDir(), t.TempDir()
	return acpdriver.LaunchConfig{
		SessionID:     "proj-7",
		WorkspacePath: worktree,
		Permissions:   ports.PermissionModeAcceptEdits,
		Env: map[string]string{
			domain.LadoWorkerEnv:  "1",
			domain.LadoRoutineEnv: ladoroutine.EncodeLaunch(domain.LadoRoutineSettings{}, artifacts),
			ladoProjectIDEnv:      "proj",
		},
	}, artifacts
}

var routineOptions = []acpsdk.PermissionOption{
	{OptionId: "allow_always", Name: "Always Allow", Kind: acpsdk.PermissionOptionKindAllowAlways},
	{OptionId: "allow", Name: "Allow", Kind: acpsdk.PermissionOptionKindAllowOnce},
	{OptionId: "reject", Name: "Reject", Kind: acpsdk.PermissionOptionKindRejectOnce},
}

func bashRequest(command string) acpsdk.RequestPermissionRequest {
	return acpsdk.RequestPermissionRequest{Options: routineOptions, ToolCall: acpsdk.ToolCallUpdate{
		ToolCallId: "call-1", Kind: acpsdk.Ptr(acpsdk.ToolKindExecute),
		RawInput: map[string]any{"command": command},
		Meta:     map[string]any{"claudeCode": map[string]any{"toolName": "Bash"}},
	}}
}

func toolRequest(name string, kind acpsdk.ToolKind, input map[string]any) acpsdk.RequestPermissionRequest {
	return acpsdk.RequestPermissionRequest{Options: routineOptions, ToolCall: acpsdk.ToolCallUpdate{
		ToolCallId: "call-1", Kind: acpsdk.Ptr(kind), RawInput: input,
		Meta: map[string]any{"claudeCode": map[string]any{"toolName": name}},
	}}
}

func TestLadoRoutineHookAllowsRoutineRequestsOnce(t *testing.T) {
	cfg, artifacts := routineLaunch(t)
	tests := []struct {
		name     string
		request  acpsdk.RequestPermissionRequest
		category domain.LadoRoutineCategory
		command  string
	}{
		{"build", bashRequest("go test ./internal/..."), domain.LadoRoutineBuildTest, "go test ./internal/..."},
		{"ao report", bashRequest(`ao report --checkpoint --note "x"`), domain.LadoRoutineAOSelf, `ao report --checkpoint --note "x"`},
		{"read", bashRequest("git status"), domain.LadoRoutineRead, "git status"},
		{"execute without tool meta", acpsdk.RequestPermissionRequest{Options: routineOptions, ToolCall: acpsdk.ToolCallUpdate{
			ToolCallId: "call-1", Kind: acpsdk.Ptr(acpsdk.ToolKindExecute), RawInput: map[string]any{"command": "git status"},
		}}, domain.LadoRoutineRead, "git status"},
		{"ao MCP report", toolRequest("mcp__ao__report", acpsdk.ToolKindOther, map[string]any{"note": "x"}), domain.LadoRoutineAOSelf, "mcp__ao__report"},
		{"artifact write", toolRequest("Write", acpsdk.ToolKindEdit, map[string]any{"file_path": filepath.Join(artifacts, "report.md"), "content": "x"}),
			domain.LadoRoutineArtifactWrite, "Write " + filepath.Join(artifacts, "report.md")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sink := useRoutineSink(t)
			hook := ladoRoutinePermissionHook(cfg)
			if hook == nil {
				t.Fatal("execution worker with the auto-approval on got no hook")
			}
			selected, handled, note := hook(ports.PermissionModeAcceptEdits, tt.request)
			if !handled || selected != "allow" {
				t.Fatalf("hook = (%q, %v, %#v), want the allow-once option", selected, handled, note)
			}
			records := sink.all()
			if len(records) != 1 {
				t.Fatalf("records = %#v, want one", records)
			}
			want := domain.LadoAutoApproval{
				ProjectID: "proj", SessionID: "proj-7", Harness: domain.HarnessClaudeCode,
				Category: tt.category, Command: tt.command, Cwd: cfg.WorkspacePath,
				CreatedAt: records[0].CreatedAt,
			}
			if records[0] != want {
				t.Fatalf("record = %#v, want %#v", records[0], want)
			}
		})
	}
}

func TestLadoRoutineHookLeavesOtherRequestsWithAReason(t *testing.T) {
	cfg, _ := routineLaunch(t)
	tests := []struct {
		name     string
		request  acpsdk.RequestPermissionRequest
		category domain.LadoRoutineCategory
	}{
		{"push", bashRequest("git push origin HEAD"), ""},
		{"hidden search", bashRequest("rg --hidden token"), domain.LadoRoutineRead},
		{"compound with one outside piece", bashRequest("go test ./... && rm -rf node_modules"), ""},
		{"ao send", bashRequest(`ao send --session x --message hi`), ""},
		{"worktree write", toolRequest("Write", acpsdk.ToolKindEdit, map[string]any{"file_path": filepath.Join(cfg.WorkspacePath, "a.go")}),
			domain.LadoRoutineArtifactWrite},
		{"browser MCP", toolRequest("mcp__claude-in-chrome__computer", acpsdk.ToolKindOther, map[string]any{}), ""},
		{"unknown tool", acpsdk.RequestPermissionRequest{Options: routineOptions, ToolCall: acpsdk.ToolCallUpdate{
			ToolCallId: "call-1", Kind: acpsdk.Ptr(acpsdk.ToolKindOther),
		}}, ""},
		{"empty command", bashRequest("  "), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sink := useRoutineSink(t)
			selected, handled, note := ladoRoutinePermissionHook(cfg)(ports.PermissionModeBypassPermissions, tt.request)
			if handled || selected != "" {
				t.Fatalf("hook answered (%q, %v), want the request left for the developer", selected, handled)
			}
			if strings.TrimSpace(note.Reason) == "" {
				t.Fatalf("note = %#v, want a reason for the developer", note)
			}
			if tt.category != "" && note.Category != string(tt.category) {
				t.Fatalf("note category = %q, want %q", note.Category, tt.category)
			}
			if records := sink.all(); len(records) != 0 {
				t.Fatalf("asked request was recorded: %#v", records)
			}
		})
	}
}

func TestLadoRoutineHookNeedsAnAllowOnceOption(t *testing.T) {
	cfg, _ := routineLaunch(t)
	sink := useRoutineSink(t)
	request := bashRequest("git status")
	request.Options = []acpsdk.PermissionOption{
		{OptionId: "allow_always", Name: "Always Allow", Kind: acpsdk.PermissionOptionKindAllowAlways},
		{OptionId: "reject", Name: "Reject", Kind: acpsdk.PermissionOptionKindRejectOnce},
	}
	selected, handled, note := ladoRoutinePermissionHook(cfg)(ports.PermissionModeAcceptEdits, request)
	if handled || selected != "" || note.Reason == "" {
		t.Fatalf("hook = (%q, %v, %#v), want the request left with a reason", selected, handled, note)
	}
	if records := sink.all(); len(records) != 0 {
		t.Fatalf("unanswered request was recorded: %#v", records)
	}
}

func TestLadoRoutineHookOnlyForEnabledExecutionWorkers(t *testing.T) {
	tests := []struct {
		name string
		edit func(*acpdriver.LaunchConfig)
	}{
		{"read-only session", func(cfg *acpdriver.LaunchConfig) { cfg.ReadOnly = true }},
		{"no AO_LADO_WORKER", func(cfg *acpdriver.LaunchConfig) { delete(cfg.Env, domain.LadoWorkerEnv) }},
		{"no AO_LADO_ROUTINE", func(cfg *acpdriver.LaunchConfig) { delete(cfg.Env, domain.LadoRoutineEnv) }},
		{"auto-approval off", func(cfg *acpdriver.LaunchConfig) {
			cfg.Env[domain.LadoRoutineEnv] = ladoroutine.EncodeLaunch(domain.LadoRoutineSettings{Disabled: true}, "/tmp")
		}},
		{"bad AO_LADO_ROUTINE", func(cfg *acpdriver.LaunchConfig) { cfg.Env[domain.LadoRoutineEnv] = "not-base64!" }},
		{"plan worker", func(cfg *acpdriver.LaunchConfig) { cfg.Env[domain.LadoPlanWorkerEnv] = "1" }},
		{"read-only automation", func(cfg *acpdriver.LaunchConfig) { cfg.Env[domain.LadoReadOnlyAutomationEnv] = "1" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, _ := routineLaunch(t)
			tt.edit(&cfg)
			if hook := ladoRoutinePermissionHook(cfg); hook != nil {
				t.Fatal("launch got an auto-approval hook, want the ordinary approval flow")
			}
		})
	}
}
