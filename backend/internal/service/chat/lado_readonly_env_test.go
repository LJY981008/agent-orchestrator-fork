package chat_test

import (
	"context"
	"log/slog"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	chatsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/chat"
)

// A plan worker runs in the rules' ceiling, bypass-permissions included
// (#171), so its read-only start fails closed: a launch environment the
// session manager marked read-only (domain.LadoPlanWorkerEnv) starts the
// provider read-only even when the gate cannot read the session and answers
// false. A session without the mark starts as the gate says.
func TestLadoReadOnlyMarkStartsReadOnlyWithoutTheGate(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"marked", map[string]string{domain.LadoPlanWorkerEnv: "1"}, true},
		{"marked in another case", map[string]string{"ao_lado_plan_worker": "1"}, true},
		{"unmarked", map[string]string{"PATH": "/usr/bin"}, false},
		{"mark cleared", map[string]string{domain.LadoPlanWorkerEnv: ""}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, harness := range []domain.AgentHarness{domain.HarnessCodex, domain.HarnessClaudeCode} {
				st := openStore(t)
				provider := newFakeConversation()
				var started ports.ChatStartConfig
				svc := chatsvc.New(chatsvc.Options{
					Store: st, Sessions: st,
					Drivers: fakeRegistry{driver: fakeDriver{conv: provider, startCfg: &started}},
					Log:     slog.New(slog.DiscardHandler),
					NewID:   func() string { return "plan-conversation" },
				})
				// The gate could not read the session: it answers false.
				svc.SetWorkGate(&ladoReadOnlyGate{})
				if _, err := svc.Start(context.Background(), chatsvc.StartConfig{
					SessionID: testSession, ProjectID: testProject, Harness: harness, WorkspacePath: t.TempDir(),
					Env: tc.env, Permissions: domain.PermissionModeBypassPermissions,
				}); err != nil {
					t.Fatalf("Start(%s): %v", harness, err)
				}
				if started.ReadOnly != tc.want {
					t.Fatalf("%s: provider started with ReadOnly %v, want %v", harness, started.ReadOnly, tc.want)
				}
				svc.StopAll(context.Background())
			}
		})
	}
}
