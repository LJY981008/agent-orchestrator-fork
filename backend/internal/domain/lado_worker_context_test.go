package domain_test

import (
	"slices"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func TestLadoWorkerContextRoleOf(t *testing.T) {
	readonly := domain.LadoWorkerContextReadOnly
	execution := domain.LadoWorkerContextExecution
	cases := []struct {
		name string
		id   string
		role domain.LadoWorkerContextRole
		ok   bool
	}{
		{"plan designer", domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleDesigner, 1), readonly, true},
		{"plan critic", domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleCritic, 2), readonly, true},
		{"gardener", domain.LadoGardenerClientRequestID("p-1", "run-1", 1), readonly, true},
		{"judge", domain.LadoJudgeClientRequestID("lado-completion-abc", 1), readonly, true},
		{"part reviewer", domain.LadoPartReviewerClientRequestID("lado-part-review-0f4c7b1e"), readonly, true},
		{"self-watch analyst", domain.LadoSelfAnalystClientRequestID("p-1", domain.LadoSelfIncidentID(42), 1), readonly, true},
		{"execution", "lado:lado-queue-1/1", execution, true},
		{"part", "lado:lado-queue-1/back/1", execution, true},
		{"part merge", "lado:lado-queue-1/merge-back/1", execution, true},
		{"integration", "lado:lado-queue-1/integration/1", execution, true},
		{"resolve", "lado:lado-queue-1/_resolve/1", execution, true},
		// A malformed read-only id is still a LADO worker: it gets the
		// execution worker's context, which keeps every section.
		{"malformed plan id", "lado:plan/x", execution, true},
		{"orchestrator chat", "", "", false},
		{"human session", "web-1234", "", false},
		{"automation", "automation:abc/1", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !tc.ok && tc.id != "" && domain.IsLadoWorkerClientRequestID(tc.id) {
				t.Fatalf("%q is a LADO worker id", tc.id)
			}
			role, ok := domain.LadoWorkerContextRoleOf(tc.id)
			if role != tc.role || ok != tc.ok {
				t.Fatalf("LadoWorkerContextRoleOf(%q) = %q, %v; want %q, %v", tc.id, role, ok, tc.role, tc.ok)
			}
		})
	}
}

func TestLadoWorkerContextLaunchEnv(t *testing.T) {
	env := domain.LadoWorkerContextLaunchEnv()
	want := map[string]string{
		"CLAUDE_CODE_DISABLE_AUTO_MEMORY": "1",
		"ENABLE_CLAUDEAI_MCP_SERVERS":     "false",
		"AO_LADO_SESSION":                 "1",
	}
	if len(env) != len(want) {
		t.Fatalf("env = %v, want %v", env, want)
	}
	for k, v := range want {
		if env[k] != v {
			t.Fatalf("env[%s] = %q, want %q", k, env[k], v)
		}
	}
	if domain.LadoSessionEnv != "AO_LADO_SESSION" {
		t.Fatalf("LadoSessionEnv = %q", domain.LadoSessionEnv)
	}
	// A fresh map each call.
	env["AO_LADO_SESSION"] = "changed"
	if domain.LadoWorkerContextLaunchEnv()["AO_LADO_SESSION"] != "1" {
		t.Fatal("LadoWorkerContextLaunchEnv shares its map")
	}
}

func TestLadoWorkerTrimmedTools(t *testing.T) {
	for _, keep := range []string{"Monitor", "TaskCreate", "TaskUpdate", "TaskList", "TaskGet", "TaskStop", "SendMessage", "WebFetch", "WebSearch", "mcp__ao__report"} {
		if slices.Contains(domain.LadoWorkerTrimmedTools, keep) {
			t.Fatalf("%s must stay", keep)
		}
	}
	for _, drop := range []string{"CronCreate", "RemoteTrigger", "SendToProject", "PushNotification", "EnterWorktree", "mcp__ao__html_render"} {
		if !slices.Contains(domain.LadoWorkerTrimmedTools, drop) {
			t.Fatalf("%s is missing", drop)
		}
	}
	seen := map[string]bool{}
	for _, name := range domain.LadoWorkerTrimmedTools {
		if seen[name] {
			t.Fatalf("%s twice", name)
		}
		seen[name] = true
	}
}

func TestLadoWorkerHomeDroppedSettingKeys(t *testing.T) {
	want := []string{"enabledPlugins", "extraKnownMarketplaces", "hooks", "outputStyle"}
	if !slices.Equal(domain.LadoWorkerHomeDroppedSettingKeys, want) {
		t.Fatalf("keys = %v, want %v", domain.LadoWorkerHomeDroppedSettingKeys, want)
	}
	for _, keep := range []string{"model", "permissions", "env"} {
		if slices.Contains(domain.LadoWorkerHomeDroppedSettingKeys, keep) {
			t.Fatalf("%s must stay", keep)
		}
	}
}
