package cli

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// An analyst's report reaches the incident's report route as the calling
// session with the report as the analyst piped it in; the daemon reads it
// and files or links the issue (#170).
func TestLadoSelfWatchReportSendsTheReportAsTheSession(t *testing.T) {
	t.Setenv("AO_SESSION_ID", "demo-self-1")
	cfg := setConfigEnv(t)
	srv, capture := ladoServer(t, http.StatusOK, `{"id":7,"state":"filed"}`)
	writeRunFileFor(t, cfg, srv)
	report := "---\nincident: 7\nduplicate_of: none\nupstream_candidate: false\n---\n## 원인 후보\n1. x\n"
	out, errOut, err := executeCLI(t, Deps{In: strings.NewReader(report), ProcessAlive: func(int) bool { return true }},
		"lado", "selfwatch", "report", "--incident", "7")
	if err != nil {
		t.Fatalf("report: %v\nstderr=%s", err, errOut)
	}
	if capture.path != "/api/v1/lado/self-watch/incidents/7/report" {
		t.Fatalf("path = %q", capture.path)
	}
	var body submitLadoSelfAnalysisReportRequest
	if err := json.Unmarshal([]byte(capture.body), &body); err != nil || body.SessionID != "demo-self-1" || body.Content != report {
		t.Fatalf("body = %+v, %v", body, err)
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(capture.body), &fields); err != nil || len(fields) != 2 || fields["sessionId"] == nil || fields["content"] == nil {
		t.Fatalf("body fields = %v, %v; want sessionId and content", fields, err)
	}
	if !strings.Contains(out, "took the report on incident 7") {
		t.Fatalf("out = %q", out)
	}
}

// The report example the analyst's instructions show runs as the CLI's
// command: its head names the incident the CLI sends, and its body is the
// report domain reads.
func TestLadoSelfWatchReportExampleParses(t *testing.T) {
	example := domain.LadoSelfReportCommandExample(7)
	id, ok := domain.LadoSelfReportCommandMatches(example)
	if !ok || id != 7 {
		t.Fatalf("example = %d, %v", id, ok)
	}
	lines := strings.Split(example, "\n")
	body := strings.Join(lines[1:len(lines)-1], "\n")
	if len(body) > ladoSelfReportMaxBytes {
		t.Fatalf("example body is over the CLI's limit")
	}
	report, err := domain.ParseLadoSelfAnalysisReport(body)
	if err != nil || report.Incident != 7 {
		t.Fatalf("example body = %+v, %v", report, err)
	}
}

func TestLadoSelfWatchReportUsageErrors(t *testing.T) {
	report := "---\nincident: 7\n---\n"
	cases := []struct {
		name    string
		session string
		in      string
		args    []string
	}{
		{"no incident", "demo-self-1", report, []string{"lado", "selfwatch", "report"}},
		{"zero incident", "demo-self-1", report, []string{"lado", "selfwatch", "report", "--incident", "0"}},
		{"negative incident", "demo-self-1", report, []string{"lado", "selfwatch", "report", "--incident", "-3"}},
		{"not a number", "demo-self-1", report, []string{"lado", "selfwatch", "report", "--incident", "7/../8"}},
		{"outside a session", "", report, []string{"lado", "selfwatch", "report", "--incident", "7"}},
		{"empty stdin", "demo-self-1", " \n", []string{"lado", "selfwatch", "report", "--incident", "7"}},
		{"over the limit", "demo-self-1", strings.Repeat("x", ladoSelfReportMaxBytes+1), []string{"lado", "selfwatch", "report", "--incident", "7"}},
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
