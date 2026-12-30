package ladoqueue

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

func TestPlanContractReadsTheContractSection(t *testing.T) {
	cases := []struct {
		name, body, want string
	}{
		{"korean heading, ends at the next ##", "# Plan\n\n## 계약\n\nA\nB\n\n## Next\nC", "A\nB"},
		{"english heading with a note, ends at #", "## Contract (API)\nA\n# Top\nB", "A"},
		{"contracts in any case with a colon", "## contracts: shapes\nA", "A"},
		{"closing hashes", "## 계약 ##\nA\n## End", "A"},
		{"indented heading", "   ## Contract\nA", "A"},
		{"level 3 heading is not the section", "### 계약\nA\n## End", ""},
		{"longer word is not the section", "## 계약서\nA", ""},
		{"contractor is not the section", "## Contractor\nA", ""},
		{"no section", "# Plan\ntext", ""},
		{"empty section", "## 계약\n\n## Next\nB", ""},
		{"heading in a fence before is ignored", "```\n## 계약\n```\nText", ""},
		{"level 3 heading inside does not end it", "## 계약\n### Types\nA\n## End", "### Types\nA"},
		{"heading in a fence inside does not end it", "## 계약\n```sh\n## a comment\n```\nA\n## Next\nB", "```sh\n## a comment\n```\nA"},
		{"~~~ inside ``` does not close it", "## 계약\n```\n~~~\n## x\n```\nA\n## End\nB", "```\n~~~\n## x\n```\nA"},
		{"``` inside ```` does not close it", "## 계약\n````md\n```\n## x\n```\n````\nA\n## End", "````md\n```\n## x\n```\n````\nA"},
		{"```go does not close it", "## 계약\n```\n```go\n## x\n```\nA\n## End", "```\n```go\n## x\n```\nA"},
		{"the first section only", "## 계약\nA\n## Next\n## Contract\nB", "A"},
	}
	for _, c := range cases {
		if got := planContract(c.body); got != c.want {
			t.Errorf("%s: planContract = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestClipContractKeepsValidUTF8AndClosesFences(t *testing.T) {
	cases := []struct {
		name, in string
		limit    int
		want     string
		cut      bool
	}{
		{"short stays", "aaa\nbbb", 100, "aaa\nbbb", false},
		{"cut at the last line end", "aaa\nbbb\nccc", 9, "aaa\nbbb", true},
		{"one long line cut at a rune", strings.Repeat("가", 10), 10, "가가가", true},
		{"open ``` closed", "x\n```go\ncode\ncode2\n```\nafter", len("x\n```go\ncode\nco"), "x\n```go\ncode\n```", true},
		{"open ~~~~ closed with its own fence", "~~~~\n```\nline\nline\n~~~~\n", len("~~~~\n```\nline\nli"), "~~~~\n```\nline\n~~~~", true},
		{"closed fence stays", "```\na\n```\nbbbb", len("```\na\n```\nbb"), "```\na\n```", true},
	}
	for _, c := range cases {
		got, cut := clipContract(c.in, c.limit)
		if got != c.want || cut != c.cut {
			t.Errorf("%s: clipContract = %q, %v; want %q, %v", c.name, got, cut, c.want, c.cut)
		}
		if !utf8.ValidString(got) {
			t.Errorf("%s: result is not valid UTF-8", c.name)
		}
	}
}

// contractTestPart is a part of a test plan.
type contractTestPart struct {
	id, title string
	steps     []int
	dependsOn []string
}

// contractTestPlan is a plan file with steps, parts and body.
func contractTestPlan(steps []string, parts []contractTestPart, body string) string {
	var b strings.Builder
	b.WriteString("---\ntask: task-1\nissue: github:o/r#154\nbase_ref: main\nsteps:\n")
	for _, step := range steps {
		fmt.Fprintf(&b, "  - %q\n", step)
	}
	b.WriteString("acceptance_criteria:\n  - \"works\"\naffected_paths:\n  - \"backend/**\"\nparts:\n")
	for _, part := range parts {
		fmt.Fprintf(&b, "  - id: %s\n    title: %q\n    steps: [%s]\n    affected_paths:\n      - \"backend/%s/**\"\n", part.id, part.title, stepNumbers(part.steps), part.id)
		if len(part.dependsOn) > 0 {
			fmt.Fprintf(&b, "    depends_on: [%s]\n", strings.Join(part.dependsOn, ", "))
		}
	}
	b.WriteString("---\n\n" + body)
	return b.String()
}

func stepNumbers(steps []int) string {
	names := make([]string, len(steps))
	for i, n := range steps {
		names[i] = fmt.Sprint(n)
	}
	return strings.Join(names, ", ")
}

// contractTestRun is the run's parts of a test plan just after it started:
// the parts without dependencies running, the others waiting.
func contractTestRun(parts []contractTestPart) []domain.LadoTaskPart {
	run := make([]domain.LadoTaskPart, len(parts))
	for i, part := range parts {
		state := domain.LadoPartRunning
		if len(part.dependsOn) > 0 {
			state = domain.LadoPartWaiting
		}
		run[i] = domain.LadoTaskPart{
			PartID: part.id, Title: part.title, Steps: part.steps, DependsOn: part.dependsOn,
			AffectedPaths: []string{"backend/" + part.id + "/**"}, State: state, Position: i,
		}
	}
	return run
}

func contractTestPrompt(plan string, part domain.LadoTaskPart, run []domain.LadoTaskPart) string {
	task := domain.LadoTask{ID: "task-1", IssueRef: "github:o/r#154", Issue: domain.LadoObservedIssue{Title: "Contract"}}
	in := ladotask.RunInput{PlanText: plan, Revision: domain.LadoPlanRevision{Number: 1, SHA256: strings.Repeat("a", 64)}}
	return partPrompt(task, in, part, run, "b/"+part.PartID, nil, false)
}

func partByID(run []domain.LadoTaskPart, id string) domain.LadoTaskPart {
	for _, part := range run {
		if part.PartID == id {
			return part
		}
	}
	return domain.LadoTaskPart{}
}

// section is the prompt's contract section, "" without one.
func section(prompt string) string {
	at := strings.Index(prompt, partContractHeading)
	if at < 0 {
		return ""
	}
	end := strings.Index(prompt[at:], "## Approved plan")
	if end < 0 {
		return prompt[at:]
	}
	return prompt[at : at+end]
}

const needsInputLine = "- If you cannot go on without a decision, run `ao report --needs-input --note \"<one-sentence question>?\"` with the choices and a `Recommendation:` line on the lines below, and wait.\n"

func TestPartPromptShowsTheContractAndSamePhaseParts(t *testing.T) {
	steps := []string{
		"Add the Store type with Save and Load.",
		"Add the store's migration.",
		"Serve GET /items from the Store interface, tested against the fakeStore in api_test.go.",
		"Show the items list, tested against a stub of GET /items.",
		"Wire the API into the daemon.",
		"Check the whole flow.",
	}
	parts := []contractTestPart{
		{id: "store", title: "Store types", steps: []int{1, 2}},
		{id: "api", title: "Items API", steps: []int{3}},
		{id: "ui", title: "Items view", steps: []int{4}},
		{id: "wire", title: "Daemon wiring", steps: []int{5}, dependsOn: []string{"store", "api"}},
		{id: "check", title: "Flow check", steps: []int{6}, dependsOn: []string{"wire"}},
	}
	contract := "Store interface:\n\n```go\ntype Store interface {\n\t## not a heading\n\tSave(Item) error\n}\n```\n\nGET /items returns `[]Item` as JSON."
	plan := contractTestPlan(steps, parts, "# Items\n\n## 계약\n\n"+contract+"\n\n## 접근\n\nSplit by layer.\n")

	run := contractTestRun(parts)
	run[0].State = domain.LadoPartMerged
	prompt := contractTestPrompt(plan, partByID(run, "api"), run)

	your := strings.Index(prompt, "## Your part")
	head := strings.Index(prompt, partContractHeading)
	approved := strings.Index(prompt, "## Approved plan")
	if your < 0 || head < your || approved < head {
		t.Fatalf("the contract section must sit between ## Your part and ## Approved plan:\n%s", prompt)
	}
	got := section(prompt)
	for _, want := range []string{
		"- `store` (Store types): steps 1 and 2. It is already merged into your branch: build on its real code, not on a fake.\n",
		"- `ui` (Items view): steps 4. It is being built beside you and is not in your branch.\n",
		"Parts `wire` and `check` start after the parts they depend on are merged; they are not running beside you, so do not wait for them.\n",
		"Your steps:\n\n- Step 3: Serve GET /items from the Store interface, tested against the fakeStore in api_test.go.\n",
		"<contract>\n" + contract + "\n</contract>\n",
		"find which side of the contract your steps build",
		"build that side exactly as written",
		"Do not change the contract",
		"`ao report --needs-input --note \"<one-sentence question>?\"` that asks for the change, with why and a `Recommendation:` line on the lines below, and wait.",
		"Do not wait for the parts beside you and do not build their side",
		"In your done report, say which side of the contract you built and which fake or stub you tested against",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the contract section lacks %q:\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"`api` (", "`wire` (", "`check` (", "was cut at"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("the contract section has %q:\n%s", unwanted, got)
		}
	}
	if strings.Contains(prompt, "run beside you") {
		t.Errorf("with a contract the old siblings line must go:\n%s", prompt)
	}
	if !strings.Contains(prompt, needsInputLine+"\n"+wantAskForm+"\n"+partContractHeading) || !strings.Contains(got, "\n\n") {
		t.Errorf("the section must follow the ## Your part list:\n%s", prompt)
	}

	t.Run("finished parts are not merged yet", func(t *testing.T) {
		for _, state := range []domain.LadoPartState{domain.LadoPartDone, domain.LadoPartMerging, domain.LadoPartConflict} {
			run := contractTestRun(parts)
			run[2].State = state
			got := section(contractTestPrompt(plan, partByID(run, "api"), run))
			if !strings.Contains(got, "- `ui` (Items view): steps 4. It is finished but not yet merged into your branch.\n") {
				t.Errorf("%s: the ui part is not marked finished:\n%s", state, got)
			}
			if !strings.Contains(got, "Do not wait for the parts beside you") {
				t.Errorf("%s: an unmerged part beside it needs the fake rule", state)
			}
		}
	})

	t.Run("every part beside it merged", func(t *testing.T) {
		run := contractTestRun(parts)
		run[0].State = domain.LadoPartMerged
		run[2].State = domain.LadoPartMerged
		got := section(contractTestPrompt(plan, partByID(run, "api"), run))
		if strings.Contains(got, "Do not wait for the parts beside you") {
			t.Errorf("with every part beside it merged, there is nothing to fake:\n%s", got)
		}
		if !strings.Contains(got, "In your done report, say which side") {
			t.Errorf("the done report rule must stay:\n%s", got)
		}
	})

	t.Run("a later phase alone", func(t *testing.T) {
		run := contractTestRun(parts)
		for i := range 3 {
			run[i].State = domain.LadoPartMerged
		}
		run[3].State = domain.LadoPartRunning
		got := section(contractTestPrompt(plan, partByID(run, "wire"), run))
		if !strings.Contains(got, "No other part runs beside you.\n") {
			t.Errorf("the wire part runs alone:\n%s", got)
		}
		if !strings.Contains(got, "Part `check` starts after the parts it depends on are merged; it is not running beside you, so do not wait for it.\n") {
			t.Errorf("the check part is a later phase:\n%s", got)
		}
		if strings.Contains(got, "`store` (") || strings.Contains(got, "`ui` (") || strings.Contains(got, "Do not wait for the parts beside you") {
			t.Errorf("merged parts of earlier phases are not beside it:\n%s", got)
		}
	})

	// A part starts once the parts it depends on are merged, whatever its
	// phase: c depends on a only, so it runs beside b once a is merged.
	t.Run("a part of another phase running beside it", func(t *testing.T) {
		parts := []contractTestPart{
			{id: "a", title: "A", steps: []int{1}},
			{id: "b", title: "B", steps: []int{2}},
			{id: "c", title: "C", steps: []int{3}, dependsOn: []string{"a"}},
		}
		plan := contractTestPlan([]string{"One.", "Two.", "Three."}, parts, "## 계약\n\nX\n")
		run := contractTestRun(parts)
		run[0].State = domain.LadoPartMerged
		run[2].State = domain.LadoPartRunning

		got := section(contractTestPrompt(plan, partByID(run, "c"), run))
		for _, want := range []string{
			"- `b` (B): steps 2. It is being built beside you and is not in your branch.\n",
			"Do not wait for the parts beside you and do not build their side",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("c's section lacks %q:\n%s", want, got)
			}
		}
		if strings.Contains(got, "`a` (") || strings.Contains(got, "not running beside you") || strings.Contains(got, "No other part runs") {
			t.Errorf("c depends on a, and b runs beside it:\n%s", got)
		}

		// b retried while c runs: c is beside b, not a part that starts later.
		got = section(contractTestPrompt(plan, partByID(run, "b"), run))
		if !strings.Contains(got, "- `c` (C): steps 3. It is being built beside you and is not in your branch.\n") || strings.Contains(got, "Part `c` starts after") {
			t.Errorf("c runs beside b:\n%s", got)
		}
	})
}

func TestPartPromptWithoutAContractIsUnchanged(t *testing.T) {
	steps := []string{"One.", "Two.", "Three."}
	parts := []contractTestPart{
		{id: "store", title: "Store", steps: []int{1}},
		{id: "api", title: "API", steps: []int{2}},
		{id: "wire", title: "Wire", steps: []int{3}, dependsOn: []string{"store"}},
	}
	bodies := map[string]string{
		"before #127":         "# Plan\n\n## 접근\n\nSplit by layer.\n",
		"only inside a fence": "# Plan\n\n```md\n## 계약\nnot a contract\n```\n\n## 접근\n\nText.\n",
		"level 3 heading":     "# Plan\n\n### 계약\n\nnot a section\n",
	}
	for name, body := range bodies {
		run := contractTestRun(parts)
		prompt := contractTestPrompt(contractTestPlan(steps, parts, body), partByID(run, "store"), run)
		if strings.Contains(prompt, partContractHeading) || strings.Contains(prompt, "<contract>") {
			t.Errorf("%s: a plan without a contract section got one:\n%s", name, prompt)
		}
		if !strings.Contains(prompt, "- Parts `api` and `wire` run beside you. Do not do their steps, even when you see they are not done yet.\n") {
			t.Errorf("%s: the siblings line must stay as it was:\n%s", name, prompt)
		}
		if !strings.Contains(prompt, needsInputLine+"\n"+wantAskForm+"\n## Approved plan") {
			t.Errorf("%s: the plan must follow the ## Your part list:\n%s", name, prompt)
		}
	}
}

func TestPartContractSectionIsCapped(t *testing.T) {
	// A contract of 20 KB whose code block spans the 4096 byte cut.
	var contract strings.Builder
	for contract.Len() < 3900 {
		contract.WriteString("계약 문장은 타입과 API 를 정한다.\n")
	}
	contract.WriteString("```go\n")
	for contract.Len() < 20*1024 {
		contract.WriteString("\tField string // 필드 설명\n")
	}
	contract.WriteString("```\n\nEnd.")

	steps := make([]string, 10)
	for i := range steps {
		steps[i] = strings.Repeat("단계를 길게 쓴다 ", 1024/len("단계를 길게 쓴다 ")+1)
	}
	parts := make([]contractTestPart, domain.LadoPlanMaxParts)
	for i := range parts {
		id := fmt.Sprintf("p%d", i) + strings.Repeat("x", 29)
		parts[i] = contractTestPart{id: id, title: strings.Repeat("제", 100), steps: []int{i + 1}}
	}
	parts[0].steps = []int{1, 2, 3}
	for i := 1; i < len(parts); i++ {
		parts[i].steps = []int{i + 3}
	}
	plan := contractTestPlan(steps, parts, "## Contract\n\n"+contract.String()+"\n")
	if got := planContract(mustParsePlan(t, plan).Body); got != strings.TrimSpace(contract.String()) {
		t.Fatalf("the test contract does not read back whole")
	}

	run := contractTestRun(parts)
	// Run parts can name more steps than the plan warns about.
	all := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	for i := range run {
		run[i].Steps = all
	}
	got := section(contractTestPrompt(plan, run[0], run))
	if got == "" {
		t.Fatal("no contract section")
	}
	t.Logf("the largest section is %d bytes", len(got))
	if len(got) > partContractSectionMaxBytes {
		t.Errorf("the section is %d bytes, more than %d", len(got), partContractSectionMaxBytes)
	}
	if !utf8.ValidString(got) {
		t.Error("the section is not valid UTF-8")
	}
	start := strings.Index(got, "<contract>\n")
	end := strings.Index(got, "\n</contract>\n")
	if start < 0 || end < start {
		t.Fatalf("no contract block:\n%s", got)
	}
	body := got[start+len("<contract>\n") : end]
	if !strings.HasSuffix(body, "\n```") {
		t.Errorf("the cut code block must be closed before </contract>:\n%s", body[max(0, len(body)-200):])
	}
	if n := len(strings.TrimSuffix(body, "\n```")); n > partContractMaxBytes {
		t.Errorf("the contract is %d bytes, more than %d", n, partContractMaxBytes)
	}
	if !strings.Contains(got, "\n</contract>\n(The contract was cut at 4096 bytes: read the whole contract section in the plan below.)\n") {
		t.Errorf("the cut note must follow </contract>:\n%s", got[end:])
	}
	if !strings.Contains(got, "- and 6 more steps: read them in the plan below.\n") {
		t.Errorf("own steps are not capped at %d", domain.LadoPlanPartMaxSteps)
	}
	if !strings.Contains(got, ": steps 1, 2, 3 and 4 and 6 more. ") {
		t.Errorf("a sibling's steps are not capped")
	}
	for _, line := range strings.Split(got, "\n") {
		if strings.HasPrefix(line, "- Step ") && len(line) > partBriefMaxBytes+len("- Step 10: ") {
			t.Errorf("a step line is %d bytes", len(line))
		}
	}
}

func mustParsePlan(t *testing.T, text string) domain.LadoPlan {
	t.Helper()
	plan, _ := domain.ParseLadoPlan([]byte(text), domain.LadoPlanExpectations{})
	if len(plan.Steps) == 0 {
		t.Fatalf("the test plan does not parse:\n%s", text)
	}
	return plan
}

func TestPartContractSectionToleratesAMismatchedPlan(t *testing.T) {
	steps := []string{"One.", "Two.", "Three."}
	parts := []contractTestPart{
		{id: "store", title: "Store", steps: []int{1}},
		{id: "api", title: "API", steps: []int{2, 3}},
	}
	plan := contractTestPlan(steps, parts, "## 계약\n\nThe Store interface.\n")
	ghost := domain.LadoTaskPart{PartID: "ghost", Title: "Ghost", Steps: []int{0, 2, 99, -1}, AffectedPaths: []string{"backend/**"}, State: domain.LadoPartRunning}
	run := append(contractTestRun(parts), ghost)

	got := section(contractTestPrompt(plan, ghost, run))
	if got == "" {
		t.Fatal("a part the plan does not name still gets the contract")
	}
	for _, unwanted := range []string{"The parts beside you", "No other part runs", "start after", "starts after", "Step 0", "Step 99", "Step -1", "Do not wait for the parts beside you"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("the section has %q:\n%s", unwanted, got)
		}
	}
	for _, want := range []string{"- Step 2: Two.\n", "<contract>\nThe Store interface.\n</contract>\n", "find which side of the contract your steps build"} {
		if !strings.Contains(got, want) {
			t.Errorf("the section lacks %q:\n%s", want, got)
		}
	}

	// With no step in range there is no steps list at all.
	ghost.Steps = []int{7}
	if got := section(contractTestPrompt(plan, ghost, run)); strings.Contains(got, "Your steps:") {
		t.Errorf("no step in range, no steps list:\n%s", got)
	}
}
