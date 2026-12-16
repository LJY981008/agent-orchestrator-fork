package cli

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// A judge's verdict reaches the check's verdict route as the calling session
// with the JSON as the judge piped it in; the daemon reads it against the
// check's conditions (#122).
func TestLadoCompletionSubmitSendsTheVerdictAsTheSession(t *testing.T) {
	t.Setenv("AO_SESSION_ID", "demo-judge-1")
	cfg := setConfigEnv(t)
	srv, capture := ladoServer(t, http.StatusOK, `{"id":"lado-completion-abc","state":"incomplete"}`)
	writeRunFileFor(t, cfg, srv)
	verdict := "{\"result\":\"incomplete\",\"summary\":\"S2 is not done\",\"missing\":[{\"id\":\"S2\",\"reason\":\"no test\"}]}\n"
	out, errOut, err := executeCLI(t, Deps{In: strings.NewReader(verdict), ProcessAlive: func(int) bool { return true }},
		"lado", "completion", "submit", "--check", "lado-completion-abc")
	if err != nil {
		t.Fatalf("submit: %v\nstderr=%s", err, errOut)
	}
	if capture.path != "/api/v1/lado/completion-checks/lado-completion-abc/verdict" {
		t.Fatalf("path = %q", capture.path)
	}
	var body submitLadoCompletionVerdictRequest
	if err := json.Unmarshal([]byte(capture.body), &body); err != nil || body.SessionID != "demo-judge-1" || body.Content != verdict {
		t.Fatalf("body = %+v, %v", body, err)
	}
	if !strings.Contains(out, "took the verdict on lado-completion-abc") {
		t.Fatalf("out = %q", out)
	}
}

// The submit example the judge's instructions show runs as the CLI's
// command: its head names the check the CLI sends, and its body is the
// verdict JSON domain reads.
func TestLadoCompletionSubmitExampleParses(t *testing.T) {
	conditions := []domain.LadoCompletionCondition{{ID: "W1"}, {ID: "S1"}, {ID: "S2"}}
	for _, result := range []domain.LadoCompletionResult{domain.LadoCompletionResultComplete, domain.LadoCompletionResultIncomplete} {
		example := domain.LadoCompletionSubmitExample("lado-completion-abc", result)
		check, ok := domain.LadoCompletionSubmitMatches(example)
		if !ok || check != "lado-completion-abc" {
			t.Fatalf("%s example = %q, %v", result, check, ok)
		}
		lines := strings.Split(example, "\n")
		body := strings.Join(lines[1:len(lines)-1], "\n")
		if _, err := domain.ParseLadoCompletionVerdict([]byte(body), conditions); err != nil {
			t.Fatalf("%s example body: %v", result, err)
		}
	}
}

func TestLadoCompletionSubmitUsageErrors(t *testing.T) {
	cases := []struct {
		name    string
		session string
		in      string
		args    []string
	}{
		{"no check", "demo-judge-1", "{}", []string{"lado", "completion", "submit"}},
		{"invalid check", "demo-judge-1", "{}", []string{"lado", "completion", "submit", "--check", "a/b"}},
		{"outside a session", "", "{}", []string{"lado", "completion", "submit", "--check", "lado-completion-abc"}},
		{"empty stdin", "demo-judge-1", " \n", []string{"lado", "completion", "submit", "--check", "lado-completion-abc"}},
		{"over the limit", "demo-judge-1", strings.Repeat("x", domain.LadoCompletionVerdictMaxBytes+1), []string{"lado", "completion", "submit", "--check", "lado-completion-abc"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AO_SESSION_ID", tc.session)
			setConfigEnv(t)
			_, _, err := executeCLI(t, Deps{In: strings.NewReader(tc.in), ProcessAlive: func(int) bool { return true }}, tc.args...)
			var usage usageError
			if !errors.As(err, &usage) {
				t.Fatalf("err = %v, want a usage error", err)
			}
		})
	}
}
