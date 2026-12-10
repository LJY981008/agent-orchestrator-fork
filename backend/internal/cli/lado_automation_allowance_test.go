package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// ladoAllowanceList is the extra allowances of the acceptance criteria.
var ladoAllowanceList = []domain.LadoAutomationAllowance{
	{Kind: domain.LadoAllowanceCommand, Value: "psql -X -h db.internal -U readonly app"},
	{Kind: domain.LadoAllowanceHTTPGet, Value: "https://api.example.com/v1/"},
	{Kind: domain.LadoAllowanceTool, Value: "mcp__claude-in-chrome__read_page"},
}

// ladoAllowanceCases are calls the list admits (allow) and refuses.
var ladoAllowanceCases = []struct {
	name  string
	tool  string
	cmd   string
	allow bool
}{
	{"psql query", "Bash", "psql -X -h db.internal -U readonly app -c 'select 1'", true},
	{"psql piped", "Bash", "psql -X -h db.internal -U readonly app -c 'select 1' | head -20", true},
	{"psql bare", "Bash", "psql -X -h db.internal -U readonly app", true},
	{"curl query", "Bash", "curl -q -sS 'https://api.example.com/v1/items?x=1'", true},
	{"curl header", "Bash", "curl -q -fsS -H 'Accept: application/json' https://api.example.com/v1/", true},
	{"curl options", "Bash", "curl -q --silent --show-error --fail-with-body --compressed -i -m 10 --connect-timeout 2.5 https://api.example.com/v1/a/b", true},
	{"curl explicit port", "Bash", "curl -q https://API.example.com:443/v1/items", true},
	{"curl piped", "Bash", "curl -q -s https://api.example.com/v1/items | grep id | wc -l", true},
	{"browser tool", "mcp__claude-in-chrome__read_page", "", true},

	{"psql other host", "Bash", "psql -X -h other.host -U readonly app", false},
	{"psql prefix cut", "Bash", "psql -X -h db.internal -U readonly", false},
	{"psql list", "Bash", "psql -X -h db.internal -U readonly app ; rm x", false},
	{"psql and list", "Bash", "psql -X -h db.internal -U readonly app && rm x", false},
	{"psql redirect", "Bash", "psql -X -h db.internal -U readonly app -o out > x", false},
	{"psql substitution", "Bash", "psql -X -h db.internal -U readonly app -c \"$(cat x)\"", false},
	{"psql piped tee", "Bash", "psql -X -h db.internal -U readonly app | tee out", false},
	{"psql after env", "Bash", "env psql -X -h db.internal -U readonly app", false},
	{"curl no -q", "Bash", "curl -sS https://api.example.com/v1/", false},
	{"curl -q not first", "Bash", "curl -sS -q https://api.example.com/v1/", false},
	{"curl post", "Bash", "curl -q -X POST https://api.example.com/v1/", false},
	{"curl data", "Bash", "curl -q -d a https://api.example.com/v1/", false},
	{"curl output", "Bash", "curl -q -o out https://api.example.com/v1/", false},
	{"curl remote name", "Bash", "curl -q -O https://api.example.com/v1/a", false},
	{"curl follow", "Bash", "curl -q -L https://api.example.com/v1/", false},
	{"curl bundle follow", "Bash", "curl -q -sL https://api.example.com/v1/", false},
	{"curl config", "Bash", "curl -q -K cfg https://api.example.com/v1/", false},
	{"curl write-out", "Bash", "curl -q -w x https://api.example.com/v1/", false},
	{"curl upload", "Bash", "curl -q -T f https://api.example.com/v1/", false},
	{"curl form", "Bash", "curl -q -F a=b https://api.example.com/v1/", false},
	{"curl method override", "Bash", "curl -q -H 'X-HTTP-Method-Override: DELETE' https://api.example.com/v1/", false},
	{"curl method override lower", "Bash", "curl -q -H 'x-method-override: PUT' https://api.example.com/v1/", false},
	{"curl x-http-method", "Bash", "curl -q --header 'X-HTTP-Method: PUT' https://api.example.com/v1/", false},
	{"curl host header", "Bash", "curl -q -H 'host: other' https://api.example.com/v1/", false},
	{"curl header file", "Bash", "curl -q -H @headers https://api.example.com/v1/", false},
	{"curl header no colon", "Bash", "curl -q -H Accept https://api.example.com/v1/", false},
	{"curl header missing", "Bash", "curl -q https://api.example.com/v1/ -H", false},
	{"curl timeout word", "Bash", "curl -q -m soon https://api.example.com/v1/", false},
	{"curl other host suffix", "Bash", "curl -q https://api.example.com.evil.example/v1/", false},
	{"curl userinfo host", "Bash", "curl -q https://api.example.com@evil.example/v1/", false},
	{"curl other path", "Bash", "curl -q https://api.example.com/v2/", false},
	{"curl prefix without slash", "Bash", "curl -q https://api.example.com/v1", false},
	{"curl dot-dot", "Bash", "curl -q https://api.example.com/v1/../admin", false},
	{"curl dot", "Bash", "curl -q https://api.example.com/v1/./admin", false},
	{"curl encoded dots upper", "Bash", "curl -q https://api.example.com/v1/%2E%2E/admin", false},
	{"curl encoded dots lower", "Bash", "curl -q https://api.example.com/v1/%2e%2e/admin", false},
	{"curl encoded slash", "Bash", "curl -q https://api.example.com/v1/a%2Fb", false},
	{"curl http scheme", "Bash", "curl -q http://api.example.com/v1/", false},
	{"curl other port", "Bash", "curl -q https://api.example.com:8443/v1/", false},
	{"curl two urls", "Bash", "curl -q https://api.example.com/v1/a https://api.example.com/v1/b", false},
	{"curl glob", "Bash", "curl -q 'https://api.example.com/v1/[1-9]'", false},
	{"curl braces", "Bash", "curl -q 'https://api.example.com/v1/{a,b}'", false},
	{"curl no scheme", "Bash", "curl -q api.example.com/v1/", false},
	{"curl end of options", "Bash", "curl -q -- https://api.example.com/v1/", false},
	{"curl list", "Bash", "curl -q https://api.example.com/v1/ ; rm x", false},
	{"wget", "Bash", "wget https://api.example.com/v1/", false},
	{"browser computer", "mcp__claude-in-chrome__computer", "", false},
	{"git push", "Bash", "git push origin HEAD", false},
	{"git commit", "Bash", "git commit -m x", false},
}

// The extra allowances admit exactly the calls their kinds describe; with
// the default empty list every one of those calls is refused.
func TestLadoAutomationAllowanceDecision(t *testing.T) {
	setReadOnlyAutomationEnv(t)
	payload := func(t *testing.T, tool, cmd string) []byte {
		if tool == "Bash" {
			return ladoAutomationPayload(t, tool, map[string]string{"command": cmd})
		}
		return ladoAutomationPayload(t, tool, nil)
	}

	t.Run("empty list", func(t *testing.T) {
		for _, env := range []string{"[]", ""} {
			t.Setenv(domain.LadoAutomationAllowancesEnv, env)
			for _, tc := range ladoAllowanceCases {
				if tc.cmd != "" && strings.HasPrefix(tc.cmd, "git ") {
					continue // the fixed rules decide git
				}
				if ladoReadOnlyAutomationToolDecision(payload(t, tc.tool, tc.cmd)) {
					t.Fatalf("%s: allowed without allowances (env %q)", tc.name, env)
				}
			}
		}
	})

	t.Setenv(domain.LadoAutomationAllowancesEnv, domain.LadoAutomationAllowancesJSON(ladoAllowanceList))
	for _, tc := range ladoAllowanceCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ladoReadOnlyAutomationToolDecision(payload(t, tc.tool, tc.cmd)); got != tc.allow {
				t.Fatalf("decision = %v, want %v", got, tc.allow)
			}
		})
	}
}

// No allowance opens notebooks or writes outside the artifact folder, not
// even an item put into the environment by hand; an item the domain's checks
// refuse is dropped, and a broken value reads as no allowances.
func TestLadoAutomationAllowancesAreCheckedAgain(t *testing.T) {
	_, worktree, _ := setReadOnlyAutomationEnv(t)
	hand := `[{"kind":"command","value":"git push"},{"kind":"command","value":"bash"},` +
		`{"kind":"tool","value":"Write"},{"kind":"tool","value":"NotebookEdit"},{"kind":"tool","value":"Bash"},` +
		`{"kind":"tool","value":"mcp__ao__session_spawn"},{"kind":"command","value":"rm"},` +
		`{"kind":"http_get","value":"https://u:p@api.example.com/"},{"kind":"tool","value":"mcp__claude-in-chrome__read_page"}]`
	t.Setenv(domain.LadoAutomationAllowancesEnv, hand)
	refused := []struct {
		tool  string
		input map[string]string
	}{
		{"Bash", map[string]string{"command": "git push origin HEAD"}},
		{"Bash", map[string]string{"command": "bash -c id"}},
		{"Bash", map[string]string{"command": "rm -rf x"}},
		{"Bash", map[string]string{"command": "curl -q https://api.example.com/"}},
		{"Write", map[string]string{"file_path": filepath.Join(worktree, "a.go")}},
		{"Edit", map[string]string{"file_path": filepath.Join(worktree, "a.go")}},
		{"NotebookEdit", map[string]string{"notebook_path": filepath.Join(worktree, "a.ipynb")}},
		{"mcp__ao__session_spawn", nil},
	}
	for _, call := range refused {
		if ladoReadOnlyAutomationToolDecision(ladoAutomationPayload(t, call.tool, call.input)) {
			t.Fatalf("%s %v allowed by a hand-made allowance", call.tool, call.input)
		}
	}
	// The valid item of the same value still applies.
	if !ladoReadOnlyAutomationToolDecision(ladoAutomationPayload(t, "mcp__claude-in-chrome__read_page", nil)) {
		t.Fatal("the valid tool item was dropped")
	}
	// Even a list that somehow holds Write cannot open the worktree.
	write := ladoReadOnlyAutomationCall{ToolName: "Write"}
	write.ToolInput.FilePath = filepath.Join(worktree, "a.go")
	if ladoAutomationAllowanceDecision(write, []domain.LadoAutomationAllowance{{Kind: domain.LadoAllowanceTool, Value: "Write"}}) {
		t.Fatal("a Write tool item opened the worktree")
	}

	for _, broken := range []string{"{", "not json", `{"kind":"tool"}`, "null"} {
		t.Setenv(domain.LadoAutomationAllowancesEnv, broken)
		if ladoReadOnlyAutomationToolDecision(ladoAutomationPayload(t, "mcp__claude-in-chrome__read_page", nil)) {
			t.Fatalf("broken allowances %q admitted a tool", broken)
		}
		if msg := ladoReadOnlyAutomationDenyMessage(); !strings.Contains(msg, "no extra commands or tools") {
			t.Fatalf("broken allowances %q: deny message %q", broken, msg)
		}
	}
}

// The refusal lists the extra allowances, an http_get one in the curl -q
// form the hook takes.
func TestLadoAutomationAllowancesDescription(t *testing.T) {
	text := ladoAutomationAllowancesDescription(ladoAllowanceList)
	for _, want := range []string{
		"command: psql -X -h db.internal -U readonly app ...",
		"curl -q",
		"'https://api.example.com/v1/...'",
		"tool: mcp__claude-in-chrome__read_page",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("description lacks %q:\n%s", want, text)
		}
	}
}
