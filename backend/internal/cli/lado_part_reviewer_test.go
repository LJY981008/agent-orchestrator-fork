package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// partReviewSubmit is a verdict in the form LADO gives a part reviewer.
func partReviewSubmit(verdict, body string) string {
	return "ao lado part-review submit --request lado-part-review-1a2b --verdict " + verdict + " <<'LADO_REVIEW_EOF'\n" + body + "LADO_REVIEW_EOF"
}

// A part reviewer's Bash calls pass only as read-only git and gh commands or
// as its verdict in the exact form, one command whose here-document delimiter
// line comes once, last.
func TestLadoPartReviewerCommandDecision(t *testing.T) {
	findings := "- [P1] backend/a.go:12 — $(rm -rf /) `id` > out.txt is wrong\n- [P2] b.go:3 — 'quote'\n"
	cases := []struct {
		name    string
		command string
		allow   bool
	}{
		{"git diff range", "git diff 1a2b3c..4d5e6f", true},
		{"git diff another repository", "git -C back diff 1a2b3c..4d5e6f -- internal/domain", true},
		{"git show", "git show 4d5e6f:backend/a.go", true},
		{"git log", "git --no-pager log --oneline 1a2b3c..4d5e6f", true},
		{"git ls-files", "git ls-files 'backend/*.go'", true},
		{"git piped", "git diff --stat 1a..2b | grep lado | wc -l", true},
		{"gh pr view", "gh pr view 12 --json files", true},
		{"gh issue view", "gh issue view 106", true},
		{"changes requested", partReviewSubmit("changes_requested", findings), true},
		{"approved with note", partReviewSubmit("approved", "Looks right.\n"), true},
		{"approved empty", partReviewSubmit("approved", ""), true},
		{"trailing newline", partReviewSubmit("approved", "ok\n") + "\n", true},
		{"other delimiter", "ao lado part-review submit --request r1 --verdict approved <<'EOF'\nok\nEOF", true},

		{"unknown verdict", partReviewSubmit("rejected", "x\n"), false},
		{"verdict first", "ao lado part-review submit --verdict approved --request r1 <<'EOF'\nok\nEOF", false},
		{"no verdict", "ao lado part-review submit --request r1 <<'EOF'\nok\nEOF", false},
		{"no request", "ao lado part-review submit --verdict approved <<'EOF'\nok\nEOF", false},
		{"one line", "ao lado part-review submit --request r1 --verdict approved", false},
		{"unquoted delimiter", "ao lado part-review submit --request r1 --verdict approved <<EOF\nok\nEOF", false},
		{"dash delimiter", "ao lado part-review submit --request r1 --verdict approved <<-'EOF'\nok\nEOF", false},
		{"command after delimiter", partReviewSubmit("approved", "ok\n") + "\nrm -rf /", false},
		{"delimiter twice", partReviewSubmit("approved", "ok\nLADO_REVIEW_EOF\nmore\n"), false},
		{"list on head line", "ao lado part-review submit --request r1 --verdict approved <<'EOF' && rm x\nok\nEOF", false},
		{"redirection on head line", "ao lado part-review submit --request r1 --verdict approved <<'EOF' > out\nok\nEOF", false},
		{"carriage return", "ao lado part-review submit --request r1 --verdict approved <<'EOF'\r\nok\r\nEOF\r", false},
		{"request with a space", "ao lado part-review submit --request 'r 1' --verdict approved <<'EOF'\nok\nEOF", false},
		{"printf pipe", "printf '%s' 'ok' | ao lado part-review submit --request r1 --verdict approved", false},
		{"knowledge write", "ao lado knowledge write --note area-map <<'LADO_NOTE_EOF'\n---\ntitle: x\n---\nbody\nLADO_NOTE_EOF", false},
		{"plan submit", "ao lado plan submit --request lado-plan-request-1 <<'EOF'\nplan\nEOF", false},
		{"critique submit", "ao lado plan critique submit --request r <<'EOF'\n{}\nEOF", false},
		{"git commit", "git commit -m fix", false},
		{"git push", "git push origin HEAD", false},
		{"git checkout", "git checkout 4d5e6f", false},
		{"git output", "git diff --output=/tmp/x", false},
		{"redirection", "git diff > out.txt", false},
		{"list", "git log; rm -rf /", false},
		{"tee", "git log | tee out.txt", false},
		{"gh pr create", "gh pr create --fill", false},
		{"gh pr review", "gh pr review 12 --approve", false},
		{"cat", "cat backend/a.go", false},
		{"go test", "go test ./...", false},
		{"ao report", "ao report --done --note x", false},
		{"empty", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ladoPartReviewerCommand(tc.command); got != tc.allow {
				t.Fatalf("ladoPartReviewerCommand(%q) = %v, want %v", tc.command, got, tc.allow)
			}
		})
	}
}

// A part reviewer's tools: reading passes, and every edit, web call,
// sub-agent, skill and MCP tool is refused.
func TestLadoPartReviewerToolDecision(t *testing.T) {
	for tool, want := range map[string]bool{"Read": true, "Grep": true, "Glob": true, "LS": true, "NotebookRead": true, "TodoWrite": true,
		"Edit": false, "Write": false, "MultiEdit": false, "NotebookEdit": false, "WebFetch": false, "Task": false, "Agent": false,
		"Skill": false, "mcp__ao__preview": false} {
		payload, _ := json.Marshal(map[string]any{"tool_name": tool, "tool_input": map[string]any{"file_path": "/repo/x.go"}})
		if got := ladoPartReviewerToolDecision(payload); got != want {
			t.Errorf("%s = %v, want %v", tool, got, want)
		}
	}
	if ladoPartReviewerToolDecision([]byte("{")) {
		t.Error("allowed a payload it cannot read")
	}
}

// The plan worker's and the gardener's decisions stay as they were: neither
// passes a part reviewer's verdict.
func TestOtherReadOnlySessionsRefuseThePartReviewSubmit(t *testing.T) {
	submit := partReviewSubmit("approved", "ok\n")
	if ladoPlanWorkerCommand(submit) {
		t.Error("a plan worker may submit a part review")
	}
	if ladoGardenerCommand(submit) {
		t.Error("a gardener may submit a part review")
	}
}

// With the part reviewer's mark the hook answers with the part reviewer's
// decision and refusal, even beside the gardener's mark; the read-only
// automation's mark still comes first.
func TestAnswerLadoPlanWorkerUsesThePartReviewersDecision(t *testing.T) {
	bash := func(command string) string {
		payload, _ := json.Marshal(map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": command}})
		return string(payload)
	}
	submit := bash(partReviewSubmit("changes_requested", "- [P1] a.go:1 — wrong\n"))
	note := bash("ao lado knowledge write --note a <<'LADO_NOTE_EOF'\nx\nLADO_NOTE_EOF")
	plan := bash("ao lado plan submit --request r <<'EOF'\nplan\nEOF")
	cases := []struct {
		name                   string
		reviewer, gardener, ra bool
		event, payload         string
		want, message          string
	}{
		{"reviewer submit", true, false, false, "pre-tool-use", submit, "allow", "part reviewer"},
		{"reviewer git diff", true, false, false, "pre-tool-use", bash("git diff a1..b2"), "allow", "part reviewer"},
		{"reviewer note", true, false, false, "pre-tool-use", note, "deny", "LADO part reviewer"},
		{"reviewer plan submit", true, false, false, "pre-tool-use", plan, "deny", "LADO part reviewer"},
		{"reviewer edit prompt", true, false, false, "permission-request", `{"tool_name":"Edit","tool_input":{"file_path":"a.go"}}`, "deny", "LADO part reviewer"},
		{"reviewer beside gardener", true, true, false, "pre-tool-use", submit, "allow", "part reviewer"},
		{"automation first", true, false, true, "pre-tool-use", submit, "deny", "LADO read-only automation"},
		{"plan worker submit", false, false, false, "pre-tool-use", submit, "deny", "LADO plan worker"},
	}
	flag := func(on bool) string {
		if on {
			return "1"
		}
		return ""
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(domain.LadoPartReviewerEnv, flag(tc.reviewer))
			t.Setenv(domain.LadoKnowledgeGardenerEnv, flag(tc.gardener))
			t.Setenv(domain.LadoReadOnlyAutomationEnv, flag(tc.ra))
			var out bytes.Buffer
			if _, err := answerLadoPlanWorker(&out, tc.event, []byte(tc.payload)); err != nil {
				t.Fatal(err)
			}
			var res struct {
				HookSpecificOutput struct {
					PermissionDecision string `json:"permissionDecision"`
					Reason             string `json:"permissionDecisionReason"`
					Decision           struct {
						Behavior string `json:"behavior"`
						Message  string `json:"message"`
					} `json:"decision"`
				} `json:"hookSpecificOutput"`
			}
			if err := json.Unmarshal(out.Bytes(), &res); err != nil {
				t.Fatal(err)
			}
			got, text := res.HookSpecificOutput.PermissionDecision, res.HookSpecificOutput.Reason
			if tc.event == "permission-request" {
				got, text = res.HookSpecificOutput.Decision.Behavior, res.HookSpecificOutput.Decision.Message
			}
			if got != tc.want || !strings.Contains(text, tc.message) {
				t.Fatalf("decision = %q %q, want %q with %q", got, text, tc.want, tc.message)
			}
		})
	}
}

// A refused part reviewer reads the verdict's exact form.
func TestLadoPartReviewerDenyMessageShowsTheSubmitForm(t *testing.T) {
	head := "ao lado part-review submit --request <review id> --verdict <approved|changes_requested> <<'LADO_REVIEW_EOF'"
	if !strings.Contains(ladoPartReviewerDenyMessage, head) || !strings.Contains(ladoPartReviewerDenyMessage, "knowledge notes") {
		t.Fatalf("deny message = %q", ladoPartReviewerDenyMessage)
	}
}

// Through AO's hook command, a session with both marks gets the part
// reviewer's decision.
func TestHooksAnswerAPartReviewersToolCalls(t *testing.T) {
	t.Setenv("AO_SESSION_ID", "demo-review-1")
	t.Setenv("AO_REVIEW_SESSION_ID", "")
	t.Setenv(domain.LadoPlanWorkerEnv, "1")
	t.Setenv(domain.LadoPartReviewerEnv, "1")
	cfg := setConfigEnv(t)
	srv, _ := activityServer(t, http.StatusOK, `{"ok":true}`)
	writeRunFileFor(t, cfg, srv)
	for command, want := range map[string]string{
		partReviewSubmit("approved", "ok\n"): "allow",
		"git commit -m fix":                  "deny",
	} {
		payload, _ := json.Marshal(map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": command}})
		out, errOut, err := executeCLI(t, Deps{In: bytes.NewReader(payload), ProcessAlive: func(int) bool { return true }}, "hooks", "claude-code", "pre-tool-use")
		if err != nil {
			t.Fatalf("hooks: %v\nstderr=%s", err, errOut)
		}
		var res struct {
			HookSpecificOutput struct {
				PermissionDecision string `json:"permissionDecision"`
				Reason             string `json:"permissionDecisionReason"`
			} `json:"hookSpecificOutput"`
		}
		if err := json.Unmarshal([]byte(out), &res); err != nil {
			t.Fatalf("decode %q: %v", out, err)
		}
		if res.HookSpecificOutput.PermissionDecision != want || !strings.Contains(res.HookSpecificOutput.Reason, "part reviewer") {
			t.Fatalf("%q: output = %s, want %s", command, out, want)
		}
	}
}

func TestLadoPartReviewSubmitSendsTheVerdict(t *testing.T) {
	cases := []struct {
		name, verdict, in string
	}{
		{"changes requested", "changes_requested", "- [P1] backend/a.go:12 — the nil check is missing\n"},
		{"approved empty", "approved", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AO_SESSION_ID", "demo-review-1")
			cfg := setConfigEnv(t)
			srv, capture := ladoServer(t, http.StatusOK, `{"id":"lado-part-review-1a2b","state":"`+tc.verdict+`"}`)
			writeRunFileFor(t, cfg, srv)
			out, errOut, err := executeCLI(t, Deps{In: strings.NewReader(tc.in), ProcessAlive: func(int) bool { return true }},
				"lado", "part-review", "submit", "--request", "lado-part-review-1a2b", "--verdict", tc.verdict)
			if err != nil {
				t.Fatalf("submit: %v\nstderr=%s", err, errOut)
			}
			if capture.path != "/api/v1/lado/part-reviews/lado-part-review-1a2b/submit" {
				t.Fatalf("path = %q", capture.path)
			}
			var body map[string]any
			if err := json.Unmarshal([]byte(capture.body), &body); err != nil {
				t.Fatal(err)
			}
			want := map[string]any{"sessionId": "demo-review-1", "verdict": tc.verdict, "findings": tc.in}
			if len(body) != len(want) {
				t.Fatalf("body = %v, want %v", body, want)
			}
			for k, v := range want {
				if body[k] != v {
					t.Fatalf("body[%s] = %v, want %v", k, body[k], v)
				}
			}
			if !strings.Contains(out, "LADO took your verdict ("+tc.verdict+") on lado-part-review-1a2b") {
				t.Fatalf("out = %q", out)
			}
		})
	}
}

func TestLadoPartReviewSubmitUsageErrors(t *testing.T) {
	over := strings.Repeat("x", domain.LadoPartReviewFindingsMaxBytes+1)
	cases := []struct {
		name    string
		session string
		in      string
		args    []string
	}{
		{"no request", "demo-review-1", "x", []string{"--verdict", "approved"}},
		{"outside a session", "", "x", []string{"--request", "r", "--verdict", "approved"}},
		{"no verdict", "demo-review-1", "x", []string{"--request", "r"}},
		{"unknown verdict", "demo-review-1", "x", []string{"--request", "r", "--verdict", "rejected"}},
		{"changes without findings", "demo-review-1", " \n", []string{"--request", "r", "--verdict", "changes_requested"}},
		{"findings over the cap", "demo-review-1", over, []string{"--request", "r", "--verdict", "changes_requested"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AO_SESSION_ID", tc.session)
			cfg := setConfigEnv(t)
			srv, capture := ladoServer(t, http.StatusOK, `{}`)
			writeRunFileFor(t, cfg, srv)
			args := append([]string{"lado", "part-review", "submit"}, tc.args...)
			_, _, err := executeCLI(t, Deps{In: strings.NewReader(tc.in), ProcessAlive: func(int) bool { return true }}, args...)
			var usage usageError
			if !errors.As(err, &usage) {
				t.Fatalf("err = %v, want a usage error", err)
			}
			if capture.hits != 0 {
				t.Fatalf("the daemon got %d requests", capture.hits)
			}
		})
	}
}

// The daemon's refusal reaches the reviewer as an error.
func TestLadoPartReviewSubmitShowsTheDaemonsRefusal(t *testing.T) {
	t.Setenv("AO_SESSION_ID", "demo-review-1")
	cfg := setConfigEnv(t)
	srv, _ := ladoServer(t, http.StatusConflict, `{"code":"LADO_PART_REVIEW_SUBMIT_REFUSED","message":"the review already has a verdict"}`)
	writeRunFileFor(t, cfg, srv)
	_, _, err := executeCLI(t, Deps{In: strings.NewReader("ok"), ProcessAlive: func(int) bool { return true }},
		"lado", "part-review", "submit", "--request", "r", "--verdict", "approved")
	if err == nil || !strings.Contains(err.Error(), "LADO_PART_REVIEW_SUBMIT_REFUSED") {
		t.Fatalf("err = %v", err)
	}
}
