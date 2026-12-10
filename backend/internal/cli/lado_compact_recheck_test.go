package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

const recheckTestBlock = "## LADO recheck after a context summary\n\nReply in Korean (한국어).\nDo not change paths outside affected_paths."

// recheckHookEnv describes one hook run of the recheck tests.
type recheckHookEnv struct {
	agent     string
	event     string
	payload   string
	sessionID string // "" leaves AO_SESSION_ID unset
	block     string // "" writes no recheck file
	plan      bool   // AO_LADO_PLAN_WORKER=1
	worker    bool   // the LADO execution worker env
	orch      bool   // AO_LADO_ORCHESTRATOR=1 (#134's issue guard)
}

// runRecheckHook runs AO's hook with a recheck file in the session's prompt
// folder and returns its stdout.
func runRecheckHook(t *testing.T, env recheckHookEnv) string {
	t.Helper()
	t.Setenv("AO_SESSION_ID", env.sessionID)
	t.Setenv("AO_REVIEW_SESSION_ID", "")
	plan, worker := "", ""
	if env.plan {
		plan = "1"
	}
	if env.worker || env.plan {
		worker = "1"
	}
	t.Setenv(domain.LadoPlanWorkerEnv, plan)
	t.Setenv(domain.LadoWorkerEnv, worker)
	t.Setenv(domain.LadoBaseBranchesEnv, "")
	orch := ""
	if env.orch {
		orch = "1"
	}
	t.Setenv(domain.LadoOrchestratorEnv, orch)
	cfg := setConfigEnv(t)
	srv, _ := activityServer(t, http.StatusOK, `{"ok":true}`)
	writeRunFileFor(t, cfg, srv)
	if env.block != "" {
		path := domain.LadoRecheckPath(cfg.dataDir, "demo-1")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(env.block), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out, errOut, err := executeCLI(t, Deps{In: strings.NewReader(env.payload), ProcessAlive: func(int) bool { return true }}, "hooks", env.agent, env.event)
	if err != nil {
		t.Fatalf("hooks: %v\nstderr=%s", err, errOut)
	}
	return out
}

// decodeHookOutputs decodes every JSON value the hook wrote.
func decodeHookOutputs(t *testing.T, out string) []sessionStartHookOutput {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(out))
	var values []sessionStartHookOutput
	for {
		var v sessionStartHookOutput
		if err := dec.Decode(&v); err == io.EOF {
			return values
		} else if err != nil {
			t.Fatalf("decode %q: %v", out, err)
		}
		values = append(values, v)
	}
}

func compactPayload(source string) string {
	return `{"session_id":"agent-1","hook_event_name":"SessionStart","source":"` + source + `"}`
}

// After a compact, a Claude Code session's SessionStart hook writes exactly
// one JSON value: the recheck block as additionalContext. Plan workers and
// execution workers get it the same way, and so do LADO orchestrators,
// whose issue guard (#134) writes nothing at a session start.
func TestRecheckHookSendsTheBlockAfterACompact(t *testing.T) {
	cases := map[string]recheckHookEnv{
		"session":           {},
		"plan worker":       {plan: true},
		"execution worker":  {worker: true},
		"LADO orchestrator": {orch: true},
	}
	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			env.agent, env.event, env.payload = "claude-code", "session-start", compactPayload("compact")
			env.sessionID, env.block = "demo-1", recheckTestBlock
			values := decodeHookOutputs(t, runRecheckHook(t, env))
			if len(values) != 1 {
				t.Fatalf("got %d JSON values, want 1: %+v", len(values), values)
			}
			got := values[0].HookSpecificOutput
			if got.HookEventName != "SessionStart" || got.AdditionalContext != recheckTestBlock {
				t.Fatalf("output %+v", got)
			}
		})
	}
}

// No other start, event, agent or session gets the block, and a missing,
// empty or oversized file sends nothing.
func TestRecheckHookStaysQuietOtherwise(t *testing.T) {
	cases := map[string]recheckHookEnv{
		"startup":            {agent: "claude-code", event: "session-start", payload: compactPayload("startup")},
		"resume":             {agent: "claude-code", event: "session-start", payload: compactPayload("resume")},
		"clear":              {agent: "claude-code", event: "session-start", payload: compactPayload("clear")},
		"fork":               {agent: "claude-code", event: "session-start", payload: compactPayload("fork")},
		"no source":          {agent: "claude-code", event: "session-start", payload: `{"session_id":"agent-1"}`},
		"user prompt submit": {agent: "claude-code", event: "user-prompt-submit", payload: `{"source":"compact","prompt":"go on"}`},
		"no file":            {agent: "claude-code", event: "session-start", payload: compactPayload("compact"), block: "-"},
		"empty file":         {agent: "claude-code", event: "session-start", payload: compactPayload("compact"), block: " \n"},
		"oversized file":     {agent: "claude-code", event: "session-start", payload: compactPayload("compact"), block: strings.Repeat("x", domain.LadoRecheckMaxBytes+1)},
		"no session":         {agent: "claude-code", event: "session-start", payload: compactPayload("compact"), sessionID: "-"},
		"plan worker resume": {agent: "claude-code", event: "session-start", payload: compactPayload("resume"), plan: true},
		"worker startup":     {agent: "claude-code", event: "session-start", payload: compactPayload("startup"), worker: true},
	}
	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			switch env.block {
			case "":
				env.block = recheckTestBlock
			case "-":
				env.block = ""
			}
			switch env.sessionID {
			case "":
				env.sessionID = "demo-1"
			case "-":
				env.sessionID = ""
			}
			if out := runRecheckHook(t, env); strings.TrimSpace(out) != "" {
				t.Fatalf("output %q, want none", out)
			}
		})
	}
	t.Run("codex", func(t *testing.T) {
		out := runRecheckHook(t, recheckHookEnv{
			agent: "codex", event: "session-start", payload: compactPayload("compact"),
			sessionID: "demo-1", block: recheckTestBlock,
		})
		if strings.Contains(out, "LADO recheck") {
			t.Fatalf("a Codex hook sent the block: %q", out)
		}
	})
}

func TestRecheckCompactSource(t *testing.T) {
	for payload, want := range map[string]bool{
		`{"source":"compact"}`: true,
		`{"source":"startup"}`: false,
		`{"source":"Compact"}`: false,
		`{}`:                   false,
		``:                     false,
		`not json`:             false,
	} {
		if got := ladoCompactSource([]byte(payload)); got != want {
			t.Errorf("%q: %v, want %v", payload, got, want)
		}
	}
}
