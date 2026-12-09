package claudecode

import "testing"

// LADO fork (#142): the GitLab merge request review prompt submits its review
// as a `--reviews -` stdin batch. The reviewer policy accepts that batch only
// for the reviewed worker and only on stdin.
func TestLadoReviewerSubmitAcceptsGitLabBatch(t *testing.T) {
	const batch = `{ "reviews": [ { "runId": "run-1", "verdict": "changes_requested", "body": "BODY", ` +
		`"comments": [ { "path": "a.go", "line": 3, "body": "fix" } ] } ] }`
	pipe := func(session, body, tail string) string {
		json := batch
		if body != "" {
			json = `{ "reviews": [ { "runId": "run-1", "verdict": "approved", "body": "` + body + `" } ] }`
		}
		return `printf '%s' '` + json + `' | ao review submit --session ` + session + ` ` + tail
	}
	heredoc := func(session, delimiter string) string {
		return `ao review submit --session ` + session + ` --reviews - <<` + delimiter + "\n" +
			batch + "\nAO_REVIEW_EOF\n"
	}
	tests := []struct {
		name    string
		command string
		worker  string
		want    bool
	}{
		{"batch pipe for the worker", pipe("w-1", "", "--reviews -"), "w-1", true},
		{"batch heredoc for the worker", heredoc("w-1", "'AO_REVIEW_EOF'"), "w-1", true},
		{"apostrophe escaped as '\\''", pipe("w-1", `it'\''s fine`, "--reviews -"), "w-1", true},
		{"apostrophe escaped as '\"'\"'", pipe("w-1", `it'"'"'s fine`, "--reviews -"), "w-1", true},
		{"batch for another worker", pipe("w-2", "", "--reviews -"), "w-1", false},
		{"batch heredoc for another worker", heredoc("w-2", "'AO_REVIEW_EOF'"), "w-1", false},
		{"batch from a file", pipe("w-1", "", "--reviews /tmp/r.json"), "w-1", false},
		{"chained command", pipe("w-1", "", "--reviews -; touch x"), "w-1", false},
		{"batch mixed with --run", pipe("w-1", "", "--reviews - --run r"), "w-1", false},
		{"unquoted heredoc delimiter", heredoc("w-1", "AO_REVIEW_EOF"), "w-1", false},
		{"launch without a worker", pipe("w-1", "", "--reviews -"), "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ReviewerSubmitCommandAllowed(tt.command, tt.worker); got != tt.want {
				t.Fatalf("ReviewerSubmitCommandAllowed(%q, %q) = %v, want %v", tt.command, tt.worker, got, tt.want)
			}
		})
	}
}
