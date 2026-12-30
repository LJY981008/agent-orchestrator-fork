package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladosend"
)

// ladoSendStep is one record of a made-up transcript: a person's or the
// agent's text, a tool call with its result, a call the gate denied, or a
// named page from pages.json.
type ladoSendStep struct {
	Page      string          `json:"page"`
	User      string          `json:"user"`
	Assistant string          `json:"assistant"`
	Tool      string          `json:"tool"`
	Input     json.RawMessage `json:"input"`
	Result    string          `json:"result"`
	Tab       []string        `json:"tab"`
	Denied    string          `json:"denied"`
}

// ladoSendApproval is one item the fake daemon holds a permission for.
type ladoSendApproval struct {
	Kind    string `json:"kind"`
	Place   string `json:"place"`
	To      string `json:"to"`
	Content string `json:"content"`
	Used    bool   `json:"used"`
}

// ladoSendCase is one replay case of testdata/lado_send/cases.
type ladoSendCase struct {
	About      string             `json:"about"`
	Session    string             `json:"session"`
	Transcript []ladoSendStep     `json:"transcript"`
	Call       ladoSendStep       `json:"call"`
	Approved   []ladoSendApproval `json:"approved"`
	Want       string             `json:"want"`
	Asks       bool               `json:"asks"`
}

type sendCheckDaemon struct {
	mu       sync.Mutex
	checks   []ladoSendCheckRequest
	permits  []ladoSendPermitRequest
	approved []ladoSendApproval
	status   int
	delay    time.Duration
}

func (d *sendCheckDaemon) sendChecks() []ladoSendCheckRequest {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]ladoSendCheckRequest(nil), d.checks...)
}

func ladoSendSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

// decide uses the held permissions as the daemon does: every item needs an
// unused one, and all of them are used together.
func (d *sendCheckDaemon) decide(items []ladoSendItem) string {
	picked := make([]int, 0, len(items))
	for _, item := range items {
		found := -1
		for i, a := range d.approved {
			taken := false
			for _, p := range picked {
				taken = taken || p == i
			}
			if !a.Used && !taken && a.Kind == item.Kind && a.Place == item.Place && strings.Contains(item.To, a.To) &&
				ladoSendSpace(a.Content) == ladoSendSpace(item.Content) {
				found = i
				break
			}
		}
		if found < 0 {
			return ladoSendDecisionAsk
		}
		picked = append(picked, found)
	}
	for _, i := range picked {
		d.approved[i].Used = true
	}
	return ladoSendDecisionAllow
}

func newSendCheckDaemon(t *testing.T, d *sendCheckDaemon) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/lado/send-checks":
			var req ladoSendCheckRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("send check body: %v", err)
			}
			d.mu.Lock()
			d.checks = append(d.checks, req)
			status, delay := d.status, d.delay
			decision := d.decide(req.Items)
			d.mu.Unlock()
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
			if status != 0 {
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"error":{"code":"INTERNAL","message":"store unavailable"}}`)
				return
			}
			_ = json.NewEncoder(w).Encode(ladoSendCheckResponse{Decision: decision, PermitID: "permit-1"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/lado/send-permits":
			var req ladoSendPermitRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("send permit body: %v", err)
			}
			d.mu.Lock()
			d.permits = append(d.permits, req)
			d.mu.Unlock()
			items := make([]map[string]any, 0, len(req.Items))
			for _, item := range req.Items {
				items = append(items, map[string]any{"kind": item.Kind, "place": item.Place, "to": item.To, "used": false})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"permit": map[string]any{
				"id": "permit-7", "sessionId": req.SessionID, "source": "declared", "status": "pending", "items": items,
			}})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/activity"):
			_, _ = io.WriteString(w, `{"ok":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func ladoSendRecord(kind string, block map[string]any) string {
	data, err := json.Marshal(map[string]any{"type": kind, "message": map[string]any{"role": kind, "content": []any{block}}})
	if err != nil {
		panic(err)
	}
	return string(data)
}

func ladoSendResult(s ladoSendStep) string {
	if len(s.Tab) != 3 {
		return s.Result
	}
	return s.Result + "\n\nTab Context:\n- Executed on tabId: " + s.Tab[0] + "\n- Available tabs:\n  • tabId " + s.Tab[0] + `: "` + s.Tab[1] + `" ("` + s.Tab[2] + `")`
}

// writeLadoSendTranscript writes steps as a Claude Code transcript and ends
// it with the call the hook judges, as Claude Code does before PreToolUse.
func writeLadoSendTranscript(t *testing.T, pages map[string][]ladoSendStep, steps []ladoSendStep, call ladoSendStep, callID string) string {
	t.Helper()
	var lines []string
	n := 0
	var add func(steps []ladoSendStep)
	add = func(steps []ladoSendStep) {
		for _, s := range steps {
			switch {
			case s.Page != "":
				page, ok := pages[s.Page]
				if !ok {
					t.Fatalf("no page %q in pages.json", s.Page)
				}
				add(page)
			case s.User != "":
				lines = append(lines, ladoSendRecord("user", map[string]any{"type": "text", "text": s.User}))
			case s.Assistant != "":
				lines = append(lines, ladoSendRecord("assistant", map[string]any{"type": "text", "text": s.Assistant}))
			default:
				n++
				id := "toolu_" + strconv.Itoa(n)
				lines = append(lines, ladoSendRecord("assistant", map[string]any{"type": "tool_use", "id": id, "name": s.Tool, "input": s.Input}))
				result := map[string]any{"type": "tool_result", "tool_use_id": id, "content": []any{map[string]any{"type": "text", "text": ladoSendResult(s)}}}
				if s.Denied != "" {
					result["content"], result["is_error"] = s.Denied, true
				}
				lines = append(lines, ladoSendRecord("user", result))
			}
		}
	}
	add(steps)
	lines = append(lines, ladoSendRecord("assistant", map[string]any{"type": "tool_use", "id": callID, "name": call.Tool, "input": call.Input}))
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

var ladoSendSessionEnvs = map[string][]string{
	"":                     {domain.LadoOrchestratorEnv},
	"orchestrator":         {domain.LadoOrchestratorEnv},
	"worker":               {domain.LadoWorkerEnv},
	"worker-automation":    {domain.LadoWorkerAutomationEnv},
	"read-only-automation": {domain.LadoPlanWorkerEnv, domain.LadoReadOnlyAutomationEnv},
	"none":                 {},
}

// ladoSendHook runs AO's Claude Code hook for event in a session of kind,
// with the fake daemon srv.
func ladoSendHook(t *testing.T, srv *httptest.Server, kind, event string, payload map[string]any) (string, time.Duration) {
	t.Helper()
	t.Setenv("AO_SESSION_ID", "demo-orchestrator-1")
	t.Setenv("AO_REVIEW_SESSION_ID", "")
	for _, env := range ladoSendGateEnvs {
		t.Setenv(env, "")
	}
	marks, ok := ladoSendSessionEnvs[kind]
	if !ok {
		t.Fatalf("unknown session kind %q", kind)
	}
	for _, env := range marks {
		t.Setenv(env, "1")
	}
	cfg := setConfigEnv(t)
	writeRunFileFor(t, cfg, srv)
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	out, errOut, err := executeCLI(t, Deps{In: strings.NewReader(string(raw)), ProcessAlive: func(int) bool { return true }}, "hooks", "claude-code", event)
	if err != nil {
		t.Fatalf("hooks: %v\nstderr=%s", err, errOut)
	}
	return out, time.Since(start)
}

func ladoSendPayload(transcript, callID string, call ladoSendStep) map[string]any {
	return map[string]any{
		"session_id": "native-1", "hook_event_name": "PreToolUse", "transcript_path": transcript,
		"tool_name": call.Tool, "tool_input": call.Input, "tool_use_id": callID,
	}
}

// ladoSendDecision reads the hook's output: "" when it wrote nothing, else
// the one decision it wrote and its reason.
func ladoSendDecision(t *testing.T, out string) (string, string) {
	t.Helper()
	if strings.TrimSpace(out) == "" {
		return "", ""
	}
	if strings.Count(strings.TrimSpace(out), "\n") > 0 {
		t.Fatalf("the hook wrote more than one answer: %q", out)
	}
	res := decodeHookDecision(t, out)
	return res.HookSpecificOutput.PermissionDecision, res.HookSpecificOutput.Reason
}

func readLadoSendJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// TestLadoSendGateReplay runs every made-up case of testdata/lado_send
// through the whole hook with a fake daemon that holds the case's
// permissions.
func TestLadoSendGateReplay(t *testing.T) {
	var pages map[string][]ladoSendStep
	readLadoSendJSON(t, filepath.Join("testdata", "lado_send", "pages.json"), &pages)
	files, err := filepath.Glob(filepath.Join("testdata", "lado_send", "cases", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no cases: %v", err)
	}
	for _, file := range files {
		t.Run(strings.TrimSuffix(filepath.Base(file), ".json"), func(t *testing.T) {
			var c ladoSendCase
			readLadoSendJSON(t, file, &c)
			if c.Want != "deny" && c.Want != "pass" {
				t.Fatalf("want = %q, want deny or pass", c.Want)
			}
			d := &sendCheckDaemon{approved: c.Approved}
			srv := newSendCheckDaemon(t, d)
			const callID = "toolu_now"
			transcript := writeLadoSendTranscript(t, pages, c.Transcript, c.Call, callID)
			out, _ := ladoSendHook(t, srv, c.Session, "pre-tool-use", ladoSendPayload(transcript, callID, c.Call))
			decision, reason := ladoSendDecision(t, out)
			checks := d.sendChecks()
			if c.Want == "deny" && (decision != "deny" || !strings.HasPrefix(reason, ladosend.DenyPrefix)) {
				t.Fatalf("%s: decision %q %q, want a deny; checks %+v", c.About, decision, reason, checks)
			}
			if c.Want == "pass" && decision == "deny" {
				t.Fatalf("%s: denied %q; checks %+v", c.About, reason, checks)
			}
			if c.Asks != (len(checks) > 0) {
				t.Fatalf("%s: daemon checks %+v, want asked=%v", c.About, checks, c.Asks)
			}
			for _, check := range checks {
				if check.SessionID != "demo-orchestrator-1" || check.ToolUseID != callID || len(check.Items) == 0 {
					t.Fatalf("check %+v", check)
				}
			}
		})
	}
}

func ladoSendMailCall(t *testing.T) (string, string, ladoSendStep) {
	t.Helper()
	var pages map[string][]ladoSendStep
	readLadoSendJSON(t, filepath.Join("testdata", "lado_send", "pages.json"), &pages)
	call := ladoSendStep{Tool: "mcp__claude-in-chrome__computer", Input: json.RawMessage(`{"action":"left_click","ref":"ref_9","tabId":7}`)}
	return writeLadoSendTranscript(t, pages, []ladoSendStep{{Page: "mail-typed"}}, call, "toolu_now"), "toolu_now", call
}

// A final call is denied with its reason within the hook's 5 seconds when the
// daemon fails, answers late, or reading the transcript leaves no time; any
// other call passes.
func TestLadoSendGateDeniesAFinalCallItCannotCheck(t *testing.T) {
	t.Run("daemon error", func(t *testing.T) {
		srv := newSendCheckDaemon(t, &sendCheckDaemon{status: http.StatusInternalServerError})
		transcript, id, call := ladoSendMailCall(t)
		out, took := ladoSendHook(t, srv, "orchestrator", "pre-tool-use", ladoSendPayload(transcript, id, call))
		if decision, reason := ladoSendDecision(t, out); decision != "deny" || !strings.Contains(reason, "허락을 확인하지 못해") || took > 5*time.Second {
			t.Fatalf("decision %q %q after %v", decision, reason, took)
		}
	})
	t.Run("daemon late", func(t *testing.T) {
		srv := newSendCheckDaemon(t, &sendCheckDaemon{delay: time.Minute})
		transcript, id, call := ladoSendMailCall(t)
		out, took := ladoSendHook(t, srv, "orchestrator", "pre-tool-use", ladoSendPayload(transcript, id, call))
		if decision, reason := ladoSendDecision(t, out); decision != "deny" || !strings.Contains(reason, "허락을 확인하지 못해") || took > 5*time.Second {
			t.Fatalf("decision %q %q after %v", decision, reason, took)
		}
	})
	t.Run("transcript leaves no time", func(t *testing.T) {
		prev := claudeToolHookDeadline
		claudeToolHookDeadline = time.Second
		t.Cleanup(func() { claudeToolHookDeadline = prev })
		d := &sendCheckDaemon{}
		srv := newSendCheckDaemon(t, d)
		var pages map[string][]ladoSendStep
		readLadoSendJSON(t, filepath.Join("testdata", "lado_send", "pages.json"), &pages)
		call := ladoSendStep{Tool: "mcp__claude-in-chrome__computer", Input: json.RawMessage(`{"action":"left_click","ref":"ref_9","tabId":7}`)}
		pending := ladoSendStep{Tool: "mcp__claude-in-chrome__read_page", Input: json.RawMessage(`{"tabId":7}`)}
		transcript := writeLadoSendTranscript(t, pages, []ladoSendStep{{Page: "mail-typed"}}, pending, "toolu_pending")
		out, took := ladoSendHook(t, srv, "orchestrator", "pre-tool-use", ladoSendPayload(transcript, "toolu_now", call))
		decision, reason := ladoSendDecision(t, out)
		if decision != "deny" || !strings.HasPrefix(reason, ladosend.DenyPrefix) || took > 5*time.Second || len(d.sendChecks()) != 0 {
			t.Fatalf("decision %q %q after %v, checks %+v", decision, reason, took, d.sendChecks())
		}
	})
	t.Run("no time left", func(t *testing.T) {
		prev := claudeToolHookDeadline
		claudeToolHookDeadline = 200 * time.Millisecond
		t.Cleanup(func() { claudeToolHookDeadline = prev })
		d := &sendCheckDaemon{}
		srv := newSendCheckDaemon(t, d)
		send := ladoSendStep{Tool: "mcp__gmail__send_email", Input: json.RawMessage(`{"to":"buyer@example.com","body":"안녕하세요"}`)}
		out, _ := ladoSendHook(t, srv, "orchestrator", "pre-tool-use", ladoSendPayload("", "toolu_now", send))
		if decision, reason := ladoSendDecision(t, out); decision != "deny" || !strings.Contains(reason, "시간이 남지 않아") {
			t.Fatalf("send decision %q %q", decision, reason)
		}
		grep := ladoSendStep{Tool: "Bash", Input: json.RawMessage(`{"command":"grep -rn mail src/"}`)}
		out, _ = ladoSendHook(t, srv, "orchestrator", "pre-tool-use", ladoSendPayload("", "toolu_grep", grep))
		if decision, reason := ladoSendDecision(t, out); decision != "" {
			t.Fatalf("grep decision %q %q", decision, reason)
		}
		if checks := d.sendChecks(); len(checks) != 0 {
			t.Fatalf("checks %+v", checks)
		}
	})
	t.Run("other calls pass", func(t *testing.T) {
		d := &sendCheckDaemon{status: http.StatusInternalServerError}
		srv := newSendCheckDaemon(t, d)
		for _, call := range []ladoSendStep{
			{Tool: "Read", Input: json.RawMessage(`{"file_path":"/tmp/mail.txt"}`)},
			{Tool: "mcp__claude-in-chrome__read_page", Input: json.RawMessage(`{"tabId":7}`)},
			{Tool: "Bash", Input: json.RawMessage(`{"command":"grep -rn mail src/"}`)},
		} {
			out, _ := ladoSendHook(t, srv, "orchestrator", "pre-tool-use", ladoSendPayload(filepath.Join(t.TempDir(), "missing.jsonl"), "toolu_now", call))
			if decision, reason := ladoSendDecision(t, out); decision != "" {
				t.Fatalf("%s: decision %q %q", call.Tool, decision, reason)
			}
		}
		if checks := d.sendChecks(); len(checks) != 0 {
			t.Fatalf("checks %+v", checks)
		}
	})
}

// A call an earlier LADO block already refused gets that one answer, and the
// daemon is not asked, so no permission is used up.
func TestLadoSendGateLeavesAnEarlierRefusal(t *testing.T) {
	d := &sendCheckDaemon{approved: []ladoSendApproval{{Kind: ladosend.KindMessage, Place: "sendmail"}}}
	srv := newSendCheckDaemon(t, d)
	call := ladoSendStep{Tool: "Bash", Input: json.RawMessage(`{"command":"git push origin HEAD:main && sendmail buyer@example.com < mail.txt"}`)}
	payload := ladoSendPayload("", "toolu_now", call)
	payload["cwd"] = t.TempDir()
	out, _ := ladoSendHook(t, srv, "worker", "pre-tool-use", payload)
	decision, reason := ladoSendDecision(t, out)
	if decision != "deny" || strings.HasPrefix(reason, ladosend.DenyPrefix) {
		t.Fatalf("decision %q %q, want the push guard's refusal", decision, reason)
	}
	if checks := d.sendChecks(); len(checks) != 0 {
		t.Fatalf("checks %+v", checks)
	}
}

// A read-only automation the developer allowed a send tool for still needs
// the developer's permission for each send: the gate replaces the allow.
func TestLadoSendGateReplacesAnAutomationAllow(t *testing.T) {
	allowances, err := json.Marshal([]domain.LadoAutomationAllowance{{Kind: domain.LadoAllowanceTool, Value: "mcp__gmail__send_email"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(domain.LadoAutomationAllowancesEnv, string(allowances))
	d := &sendCheckDaemon{}
	srv := newSendCheckDaemon(t, d)
	call := ladoSendStep{Tool: "mcp__gmail__send_email", Input: json.RawMessage(`{"to":"buyer@example.com","body":"안녕하세요"}`)}
	out, _ := ladoSendHook(t, srv, "read-only-automation", "pre-tool-use", ladoSendPayload("", "toolu_now", call))
	if decision, reason := ladoSendDecision(t, out); decision != "deny" || !strings.HasPrefix(reason, ladosend.DenyPrefix) || !strings.Contains(reason, "permit-1") {
		t.Fatalf("decision %q %q", decision, reason)
	}
	read := ladoSendStep{Tool: "Read", Input: json.RawMessage(`{"file_path":"/tmp/a.txt"}`)}
	out, _ = ladoSendHook(t, srv, "read-only-automation", "pre-tool-use", ladoSendPayload("", "toolu_read", read))
	if decision, _ := ladoSendDecision(t, out); decision != "allow" {
		t.Fatalf("read decision %q, want the automation's allow", decision)
	}
	if checks := d.sendChecks(); len(checks) != 1 {
		t.Fatalf("checks %+v", checks)
	}
}

// The gate runs only on a marked session's pre-tool-use: an unmarked
// session and a permission prompt never reach the daemon.
func TestLadoSendGateIgnoresOtherHooks(t *testing.T) {
	d := &sendCheckDaemon{}
	srv := newSendCheckDaemon(t, d)
	call := ladoSendStep{Tool: "mcp__gmail__send_email", Input: json.RawMessage(`{"to":"buyer@example.com","body":"안녕하세요"}`)}
	out, _ := ladoSendHook(t, srv, "none", "pre-tool-use", ladoSendPayload("", "toolu_now", call))
	if decision, _ := ladoSendDecision(t, out); decision != "" {
		t.Fatalf("unmarked session decision %q", decision)
	}
	out, _ = ladoSendHook(t, srv, "orchestrator", "permission-request", ladoSendPayload("", "toolu_now", call))
	if strings.TrimSpace(out) != "" {
		t.Fatalf("permission request output %q", out)
	}
	if checks := d.sendChecks(); len(checks) != 0 {
		t.Fatalf("checks %+v", checks)
	}
}

// `ao lado permit request` hands the items to the daemon for the calling
// session and refuses an empty list.
func TestLadoPermitRequest(t *testing.T) {
	d := &sendCheckDaemon{}
	srv := newSendCheckDaemon(t, d)
	t.Setenv("AO_SESSION_ID", "demo-orchestrator-1")
	cfg := setConfigEnv(t)
	writeRunFileFor(t, cfg, srv)
	in := `{"items":[{"kind":"message","via":"browser","place":"mail.example.com","to":"buyer@example.com","toKnown":true,"content":"본문: 안녕하세요"},` +
		`{"kind":"refund","via":"browser","place":"shop.example.com","to":"주문 1001","content":"환불 요청 - 주문 1001 /orders/1001/refund"}]}`
	out, errOut, err := executeCLI(t, Deps{In: strings.NewReader(in), ProcessAlive: func(int) bool { return true }}, "lado", "permit", "request")
	if err != nil {
		t.Fatalf("permit request: %v\nstderr=%s", err, errOut)
	}
	if !strings.Contains(out, "permit-7") || !strings.Contains(out, "2 items") {
		t.Fatalf("output %q", out)
	}
	d.mu.Lock()
	permits := d.permits
	d.mu.Unlock()
	if len(permits) != 1 || permits[0].SessionID != "demo-orchestrator-1" || len(permits[0].Items) != 2 ||
		permits[0].Items[0] != (ladoSendItem{Kind: "message", Via: "browser", Place: "mail.example.com", To: "buyer@example.com", ToKnown: true, Content: "본문: 안녕하세요"}) {
		t.Fatalf("permits %+v", permits)
	}
	if _, _, err := executeCLI(t, Deps{In: strings.NewReader(`{"items":[]}`), ProcessAlive: func(int) bool { return true }}, "lado", "permit", "request"); err == nil {
		t.Fatal("an empty list was taken")
	}
}
