package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// LADO fork (#191): --question goes on a done report in order and as written.
func TestReportQuestionsAreSentInOrder(t *testing.T) {
	t.Setenv("AO_SESSION_ID", "worker-1")
	cfg := setConfigEnv(t)
	var got reportAPIRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/reports" {
			_ = json.NewDecoder(r.Body).Decode(&got)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"rpt_1"}`)
	}))
	defer srv.Close()
	writeRunFileFor(t, cfg, srv)
	if _, _, err := executeCLI(t, Deps{ProcessAlive: func(int) bool { return true }}, "report", "--done", "--note", "x", "--question", "a", "--question", " b\n  c "); err != nil {
		t.Fatal(err)
	}
	want := reportAPIRequest{SessionID: "worker-1", State: "done", Note: "x", Questions: []string{"a", " b\n  c "}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("request=%+v want=%+v", got, want)
	}
}

// LADO fork (#191): a misplaced or invalid --question is refused before any
// request is made.
func TestReportQuestionsRefusedBeforeRequest(t *testing.T) {
	t.Setenv("AO_SESSION_ID", "worker-1")
	six := []string{"report", "--done", "--note", "x"}
	for i := 0; i < 6; i++ {
		six = append(six, "--question", "q")
	}
	tests := []struct {
		name string
		args []string
	}{
		{"needs input", []string{"report", "--needs-input", "--note", "x", "--question", "q"}},
		{"checkpoint", []string{"report", "--checkpoint", "--note", "x", "--question", "q"}},
		{"no state", []string{"report", "--artifact", "ref", "--question", "q"}},
		{"six questions", six},
		{"blank question", []string{"report", "--done", "--note", "x", "--question", "  "}},
		{"too long", []string{"report", "--done", "--note", "x", "--question", strings.Repeat("x", 1001)}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := setConfigEnv(t)
			called := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/reports" {
					called = true
				}
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"id":"rpt_1"}`)
			}))
			defer srv.Close()
			writeRunFileFor(t, cfg, srv)
			_, _, err := executeCLI(t, Deps{ProcessAlive: func(int) bool { return true }}, tc.args...)
			if err == nil || ExitCode(err) != 2 || called {
				t.Fatalf("err=%v exit=%d called=%v", err, ExitCode(err), called)
			}
		})
	}
}
