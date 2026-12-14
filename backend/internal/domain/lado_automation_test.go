package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestLadoAutomationAccessValidate(t *testing.T) {
	for _, ok := range []LadoAutomationAccess{LadoAutomationReadOnly, LadoAutomationWorker, LadoAutomationWrites} {
		if err := ok.Validate(); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []LadoAutomationAccess{"", "read-only", "WRITES", "none", "Worker"} {
		if err := bad.Validate(); err == nil {
			t.Errorf("%q validated", bad)
		}
	}
}

// The accepted examples of issue #135's acceptance criteria.
var ladoAllowanceExamples = []LadoAutomationAllowance{
	{Kind: LadoAllowanceCommand, Value: "psql -X -h db.internal -U readonly app"},
	{Kind: LadoAllowanceHTTPGet, Value: "https://api.example.com/v1/"},
	{Kind: LadoAllowanceTool, Value: "mcp__claude-in-chrome__read_page"},
}

func TestValidateLadoAutomationAllowancesAccepts(t *testing.T) {
	if got := ValidateLadoAutomationAllowances(nil); len(got) != 0 {
		t.Fatalf("no allowances: %v", got)
	}
	if got := ValidateLadoAutomationAllowances(ladoAllowanceExamples); len(got) != 0 {
		t.Fatalf("examples refused: %v", got)
	}
	for _, item := range []LadoAutomationAllowance{
		{Kind: LadoAllowanceCommand, Value: "/usr/local/bin/report-db"},
		{Kind: LadoAllowanceCommand, Value: "python3 scripts/report.py --since=1d"},
		{Kind: LadoAllowanceCommand, Value: "C:/tools/psql.exe -X"},
		{Kind: LadoAllowanceCommand, Value: "kubectl get pods"},
		{Kind: LadoAllowanceHTTPGet, Value: "http://localhost:8080/health"},
		{Kind: LadoAllowanceHTTPGet, Value: "https://api.example.com"},
		{Kind: LadoAllowanceHTTPGet, Value: "https://[::1]:9000/metrics"},
		{Kind: LadoAllowanceTool, Value: "WebFetch"},
	} {
		if got := ValidateLadoAutomationAllowances([]LadoAutomationAllowance{item}); len(got) != 0 {
			t.Errorf("%+v refused: %v", item, got)
		}
	}
	// Twenty is the most.
	twenty := make([]LadoAutomationAllowance, LadoAutomationMaxAllowances)
	for i := range twenty {
		twenty[i] = LadoAutomationAllowance{Kind: LadoAllowanceCommand, Value: fmt.Sprintf("report-%d", i)}
	}
	if got := ValidateLadoAutomationAllowances(twenty); len(got) != 0 {
		t.Fatalf("twenty allowances refused: %v", got)
	}
}

func TestValidateLadoAutomationAllowancesRefuses(t *testing.T) {
	cmd := func(v string) LadoAutomationAllowance {
		return LadoAutomationAllowance{Kind: LadoAllowanceCommand, Value: v}
	}
	get := func(v string) LadoAutomationAllowance {
		return LadoAutomationAllowance{Kind: LadoAllowanceHTTPGet, Value: v}
	}
	tool := func(v string) LadoAutomationAllowance {
		return LadoAutomationAllowance{Kind: LadoAllowanceTool, Value: v}
	}
	for _, tc := range []struct {
		item   LadoAutomationAllowance
		field  string
		reason string
	}{
		{cmd("git push"), "value", LadoAllowanceProblemDenied},
		{cmd("bash"), "value", LadoAllowanceProblemDenied},
		{cmd("sh -c"), "value", LadoAllowanceProblemDenied},
		{cmd("curl"), "value", LadoAllowanceProblemDenied},
		{cmd("wget"), "value", LadoAllowanceProblemDenied},
		{cmd("rm"), "value", LadoAllowanceProblemDenied},
		{cmd("/usr/bin/sudo psql"), "value", LadoAllowanceProblemDenied},
		{cmd("BASH.EXE"), "value", LadoAllowanceProblemDenied},
		{cmd("python3 -c"), "value", LadoAllowanceProblemInterpreter},
		{cmd("python3"), "value", LadoAllowanceProblemInterpreter},
		{cmd("python3.12 -m http.server"), "value", LadoAllowanceProblemInterpreter},
		{cmd("node -e"), "value", LadoAllowanceProblemInterpreter},
		{cmd(`psql -c 'select 1'`), "value", LadoAllowanceProblemCharacters},
		{cmd(`psql -c "select 1"`), "value", LadoAllowanceProblemCharacters},
		{cmd("psql -h $HOST"), "value", LadoAllowanceProblemCharacters},
		{cmd("ls *"), "value", LadoAllowanceProblemCharacters},
		{cmd("psql; rm x"), "value", LadoAllowanceProblemCharacters},
		{cmd("-rf"), "value", LadoAllowanceProblemCharacters},
		{cmd("psql  -X"), "value", LadoAllowanceProblemSpacing},
		{cmd(" psql"), "value", LadoAllowanceProblemSpacing},
		{cmd("psql\t-X"), "value", LadoAllowanceProblemSpacing},
		{cmd(strings.Repeat("a ", 16) + "a"), "value", LadoAllowanceProblemTooManyWord},
		{cmd(strings.Repeat("a", 257)), "value", LadoAllowanceProblemTooLong},
		{cmd(""), "value", LadoAllowanceProblemEmpty},
		{get("https://u:p@api.example.com/"), "value", LadoAllowanceProblemUserinfo},
		{get("https://api.example.com/v1?x=1"), "value", LadoAllowanceProblemQuery},
		{get("https://api.example.com/v1?"), "value", LadoAllowanceProblemQuery},
		{get("https://api.example.com/v1#top"), "value", LadoAllowanceProblemFragment},
		{get("https://api.example.com/a/../b"), "value", LadoAllowanceProblemDotSegment},
		{get("https://api.example.com/a/./b"), "value", LadoAllowanceProblemDotSegment},
		{get("https://api.example.com/a/%2E%2E/b"), "value", LadoAllowanceProblemEncoded},
		{get("https://api.example.com/a/%2e%2e/b"), "value", LadoAllowanceProblemEncoded},
		{get("https://api.example.com/a%2Fb"), "value", LadoAllowanceProblemEncoded},
		{get("ftp://h/"), "value", LadoAllowanceProblemScheme},
		{get("file:///etc/passwd"), "value", LadoAllowanceProblemScheme},
		{get("https:///v1"), "value", LadoAllowanceProblemHost},
		{get("https:api.example.com"), "value", LadoAllowanceProblemHost},
		{get("https://api.example.com/v1 x"), "value", LadoAllowanceProblemCharacters},
		{get("https://api.example.com/$(id)"), "value", LadoAllowanceProblemCharacters},
		{get("https://api.example.com/" + strings.Repeat("a", 512)), "value", LadoAllowanceProblemTooLong},
		{tool("Write"), "value", LadoAllowanceProblemDenied},
		{tool("Bash"), "value", LadoAllowanceProblemDenied},
		{tool("bash"), "value", LadoAllowanceProblemDenied},
		{tool("NotebookEdit"), "value", LadoAllowanceProblemDenied},
		{tool("Task"), "value", LadoAllowanceProblemDenied},
		{tool("mcp__ao__session_spawn"), "value", LadoAllowanceProblemDenied},
		{tool("mcp__claude-in-chrome__*"), "value", LadoAllowanceProblemCharacters},
		{tool("Bash(git push:*)"), "value", LadoAllowanceProblemCharacters},
		{tool(strings.Repeat("a", 129)), "value", LadoAllowanceProblemTooLong},
		{LadoAutomationAllowance{Kind: "shell", Value: "x"}, "kind", LadoAllowanceProblemKind},
		{LadoAutomationAllowance{Kind: "", Value: ""}, "kind", LadoAllowanceProblemKind},
	} {
		got := ValidateLadoAutomationAllowances([]LadoAutomationAllowance{tc.item})
		want := []LadoAutomationAllowanceProblem{{Index: 0, Field: tc.field, Reason: tc.reason}}
		if !slices.Equal(got, want) {
			t.Errorf("%+v: problems %v, want %v", tc.item, got, want)
		}
	}
}

func TestValidateLadoAutomationAllowancesListProblems(t *testing.T) {
	list := make([]LadoAutomationAllowance, LadoAutomationMaxAllowances+1)
	for i := range list {
		list[i] = LadoAutomationAllowance{Kind: LadoAllowanceCommand, Value: fmt.Sprintf("report-%d", i)}
	}
	got := ValidateLadoAutomationAllowances(list)
	if want := []LadoAutomationAllowanceProblem{{Index: -1, Reason: LadoAllowanceProblemTooMany}}; !slices.Equal(got, want) {
		t.Fatalf("21 allowances: %v, want %v", got, want)
	}

	dup := []LadoAutomationAllowance{ladoAllowanceExamples[0], ladoAllowanceExamples[1], ladoAllowanceExamples[0]}
	got = ValidateLadoAutomationAllowances(dup)
	if want := []LadoAutomationAllowanceProblem{{Index: 2, Field: "value", Reason: LadoAllowanceProblemDuplicate}}; !slices.Equal(got, want) {
		t.Fatalf("duplicate: %v, want %v", got, want)
	}
	// The same value of another kind is no repeat.
	other := []LadoAutomationAllowance{{Kind: LadoAllowanceCommand, Value: "WebFetch"}, {Kind: LadoAllowanceTool, Value: "WebFetch"}}
	if got := ValidateLadoAutomationAllowances(other); len(got) != 0 {
		t.Fatalf("same value, other kind: %v", got)
	}
}

func TestParseLadoAutomationAllowancesEnv(t *testing.T) {
	for _, broken := range []string{"", "not json", "{}", `[{"kind":1}]`, "null x"} {
		got := ParseLadoAutomationAllowancesEnv(broken)
		if got == nil || len(got) != 0 {
			t.Errorf("%q: %v, want an empty list", broken, got)
		}
	}
	if got := ParseLadoAutomationAllowancesEnv("[]"); got == nil || len(got) != 0 {
		t.Errorf("[]: %v", got)
	}

	text := `[{"kind":"command","value":"psql -X -h db.internal -U readonly app"},
		{"kind":"command","value":"git push"},
		{"kind":"tool","value":"Bash"},
		{"kind":"http_get","value":"https://api.example.com/v1/","extra":true},
		{"kind":"command","value":"psql -X -h db.internal -U readonly app"},
		{"kind":"other","value":"x"},
		{"kind":"tool","value":"mcp__claude-in-chrome__read_page"}]`
	if got := ParseLadoAutomationAllowancesEnv(text); !slices.Equal(got, ladoAllowanceExamples) {
		t.Fatalf("parsed %v, want %v", got, ladoAllowanceExamples)
	}

	// The round trip of the stored form.
	if got := ParseLadoAutomationAllowancesEnv(LadoAutomationAllowancesJSON(ladoAllowanceExamples)); !slices.Equal(got, ladoAllowanceExamples) {
		t.Fatalf("round trip %v", got)
	}

	var many []string
	for i := range LadoAutomationMaxAllowances + 3 {
		many = append(many, fmt.Sprintf(`{"kind":"command","value":"report-%d"}`, i))
	}
	if got := ParseLadoAutomationAllowancesEnv("[" + strings.Join(many, ",") + "]"); len(got) != LadoAutomationMaxAllowances {
		t.Fatalf("kept %d of %d, want %d", len(got), len(many), LadoAutomationMaxAllowances)
	}
}

func TestLadoAutomationAllowancesSHA256(t *testing.T) {
	empty := sha256.Sum256([]byte("[]"))
	if got, want := LadoAutomationAllowancesSHA256(nil), hex.EncodeToString(empty[:]); got != want {
		t.Fatalf("nil list: %s, want %s", got, want)
	}
	if LadoAutomationAllowancesSHA256([]LadoAutomationAllowance{}) != LadoAutomationAllowancesSHA256(nil) {
		t.Fatal("an empty list and nil hash apart")
	}
	if got, want := LadoAutomationAllowancesJSON(ladoAllowanceExamples[:1]),
		`[{"kind":"command","value":"psql -X -h db.internal -U readonly app"}]`; got != want {
		t.Fatalf("JSON %s, want %s", got, want)
	}
	a := LadoAutomationAllowancesSHA256(ladoAllowanceExamples)
	if a == LadoAutomationAllowancesSHA256(nil) || len(a) != 64 {
		t.Fatalf("sha %q", a)
	}
	reordered := []LadoAutomationAllowance{ladoAllowanceExamples[1], ladoAllowanceExamples[0], ladoAllowanceExamples[2]}
	if LadoAutomationAllowancesSHA256(reordered) == a {
		t.Fatal("order does not change the sha")
	}
}

func TestLadoAutomationCommandWords(t *testing.T) {
	if got, want := LadoAutomationCommandWords(" psql  -X\t-h db "), []string{"psql", "-X", "-h", "db"}; !slices.Equal(got, want) {
		t.Fatalf("words %v, want %v", got, want)
	}
	for word, want := range map[string]string{"psql": "psql", "/usr/bin/psql": "psql", `C:\pg\PSQL.EXE`: "psql", "Git.exe": "git"} {
		if got := LadoCommandName(word); got != want {
			t.Errorf("LadoCommandName(%q) = %q, want %q", word, got, want)
		}
	}
}

func TestLadoNoticeAutomationFailedIn(t *testing.T) {
	got := LadoNoticeAutomationFailedIn(LadoResponseLanguageKorean, "아침 점검", "LADO mode refuses\nwrites")
	if want := LadoNoticePrefix + `자동화 "아침 점검" 실패: LADO mode refuses writes`; got != want {
		t.Fatalf("ko: %q, want %q", got, want)
	}
	got = LadoNoticeAutomationFailedIn(LadoResponseLanguageEnglish, "daily", "")
	if want := LadoNoticePrefix + `automation "daily" failed: unknown reason`; got != want {
		t.Fatalf("en: %q, want %q", got, want)
	}
	long := LadoNoticeAutomationFailedIn(LadoResponseLanguageKorean, "n", strings.Repeat("x", 400))
	if n := len([]rune(long)); n != LadoNoticeMaxRunes {
		t.Fatalf("long line has %d runes, want %d", n, LadoNoticeMaxRunes)
	}
}

// An automation run's worker is an automation worker unless LADO started it;
// a person's session, an orchestrator and a session without a project are not.
func TestIsLadoAutomationWorker(t *testing.T) {
	run := AutomationRunID("run-1")
	empty := AutomationRunID("")
	base := SessionRecord{ProjectID: "p", Kind: KindWorker, AutomationRunID: &run}
	cases := []struct {
		name string
		edit func(*SessionRecord)
		want bool
	}{
		{"automation worker", func(*SessionRecord) {}, true},
		{"no run", func(r *SessionRecord) { r.AutomationRunID = nil }, false},
		{"empty run", func(r *SessionRecord) { r.AutomationRunID = &empty }, false},
		{"orchestrator", func(r *SessionRecord) { r.Kind = KindOrchestrator }, false},
		{"no project", func(r *SessionRecord) { r.ProjectID = "" }, false},
		{"LADO plan worker", func(r *SessionRecord) { r.ClientRequestID = "lado:plan/req/designer/1" }, false},
		{"LADO run worker", func(r *SessionRecord) { r.ClientRequestID = "lado:entry/1" }, false},
		{"other client request", func(r *SessionRecord) { r.ClientRequestID = "desktop:abc" }, true},
	}
	for _, tc := range cases {
		rec := base
		tc.edit(&rec)
		if got := IsLadoAutomationWorker(rec); got != tc.want {
			t.Errorf("%s: IsLadoAutomationWorker = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestLadoAutomationReportClosesRun(t *testing.T) {
	for state, want := range map[ReportState]bool{
		ReportDone: true, ReportStuck: true, ReportNeedsInput: true,
		ReportCheckpoint: false, "": false, "unknown": false,
	} {
		if got := LadoAutomationReportClosesRun(state); got != want {
			t.Errorf("%q: got %v, want %v", state, got, want)
		}
	}
}

func TestLadoAutomationReportedFailure(t *testing.T) {
	for _, c := range []struct {
		state ReportState
		note  string
		want  string
	}{
		{ReportStuck, "db down", "LADO automation reported stuck: db down"},
		{ReportNeedsInput, "  which db?\nmore lines\n", "LADO automation reported needs_input: which db?"},
		{ReportStuck, "first\r\nsecond", "LADO automation reported stuck: first"},
		{ReportStuck, "", "LADO automation reported stuck"},
		{ReportStuck, "\nsecond", "LADO automation reported stuck: second"},
	} {
		if got := LadoAutomationReportedFailure(c.state, c.note); got != c.want {
			t.Errorf("%q %q: got %q, want %q", c.state, c.note, got, c.want)
		}
	}
	long := strings.Repeat("가", 600)
	got := LadoAutomationReportedFailure(ReportStuck, long)
	if !strings.HasSuffix(got, "…") || len([]rune(got)) != len([]rune("LADO automation reported stuck: "))+501 {
		t.Errorf("long note not cut: %d runes", len([]rune(got)))
	}
}

func TestLadoWorkerAutomationLists(t *testing.T) {
	for _, tool := range LadoWorkerAutomationAOTools {
		if slices.Contains(LadoWorkerAutomationDisallowedTools, tool) {
			t.Errorf("%s is both allowed and disallowed", tool)
		}
		if !strings.HasPrefix(tool, "mcp__ao__") {
			t.Errorf("%s is not an AO tool", tool)
		}
	}
	for _, want := range []string{"Bash(git push:*)", "Bash(gh pr create:*)", "Bash(ao session claim-pr:*)", "mcp__ao__pr_claim", "mcp__ao__call"} {
		if !slices.Contains(LadoWorkerAutomationDisallowedTools, want) {
			t.Errorf("%s not disallowed", want)
		}
	}
	for _, denied := range []string{"spawn", "send", "session", "pr", "automation", "lado"} {
		if slices.Contains(LadoWorkerAutomationAOCommands, denied) {
			t.Errorf("ao %s is allowed", denied)
		}
	}
}
