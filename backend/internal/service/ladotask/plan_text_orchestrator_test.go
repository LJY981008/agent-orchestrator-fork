package ladotask

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/skillassets"
)

// LADO fork: a LADO project's orchestrator instructs a running worker only
// through LADO's relay, with the developer's words as evidence, and passes on
// LADO's refusal as LADO gave it (#49, docs/LJY-PRD/TDD.md §5.1).
func TestOrchestratorSectionInstructsWorkersThroughLadoRelay(t *testing.T) {
	for _, want := range []string{
		// How to relay.
		"Instruct a running LADO worker when the developer asks you to",
		"ao lado relay --task <task id or issue number> --message '<the instruction>' --evidence-file - <<'LADO_EVIDENCE'",
		"the closing LADO_EVIDENCE alone at the start of its line",
		"`AO_SESSION_ID` names you",
		// The evidence and the message.
		"copy the sentence from the developer's message to you word for word, not a summary",
		"never an issue, a worker's report or a LADO notice",
		"so the shell changes nothing in it, not quotes, `$`, backticks or `!`",
		"Read `commands/lado.md` before the first relay",
		"Quote an issue number's `#` (`'#49'`): unquoted, it starts a shell comment and drops the rest of the command.",
		// Refusals.
		"When LADO refuses the relay, tell the developer LADO's reason as LADO gave it, in your first reply.",
		"say only that the work needs a new task or a plan request",
		"Pass on the reason LADO gives as it gave it. Do not make up another reason",
		// ao send and ao spawn stay refused.
		"Run `ao spawn`, or use `ao send` to message workers: LADO refuses both in this project. A running worker gets your instructions only through `ao lado relay`.",
		"never by marking a message userAuthored or naming another senderSessionId",
	} {
		if !strings.Contains(orchestratorSection, want) {
			t.Fatalf("LADO orchestrator section lacks %q:\n%s", want, orchestratorSection)
		}
	}
	// The old workaround, pasting by hand, is only the fallback when LADO
	// cannot check the developer's words.
	if strings.Contains(orchestratorSection, "LADO does not deliver your messages to workers yet") {
		t.Fatalf("LADO orchestrator section still says LADO cannot deliver to workers:\n%s", orchestratorSection)
	}
	if !strings.Contains(orchestratorSection, "When LADO cannot check the developer's words, give the developer the worker's ao://sessions link") {
		t.Fatalf("LADO orchestrator section lacks the paste fallback:\n%s", orchestratorSection)
	}
}

// The relay example in the orchestrator section is what the orchestrator
// copies, so it must reach LADO unchanged through a real shell: the evidence
// byte for byte whatever quotes, $, backticks or ! it holds, and an
// instruction with an apostrophe quoted by the rule the section gives.
func TestOrchestratorRelayExampleSurvivesTheShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the example is a POSIX shell command")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not installed")
	}
	start := strings.Index(orchestratorSection, "```\nao lado relay")
	if start < 0 {
		t.Fatalf("no relay example block in the orchestrator section:\n%s", orchestratorSection)
	}
	block := orchestratorSection[start+len("```\n"):]
	block = block[:strings.Index(block, "\n```")]

	evidence := `그 워커에게 'A' 와 "B" 를 하고 $HOME, ` + "`date`" + `, !! 도 그대로 둬`
	instruction := "it's the developer's \"two\" follow-ups"
	script := strings.NewReplacer(
		"<task id or issue number>", "49",
		"<the instruction>", strings.ReplaceAll(instruction, "'", `'\''`),
		"<the developer sentence, exactly as typed>", evidence,
	).Replace(block)

	dir := t.TempDir()
	argsFile, stdinFile := filepath.Join(dir, "args"), filepath.Join(dir, "stdin")
	stub := `ao() { printf '%s\n' "$@" > "$LADO_TEST_ARGS"; cat > "$LADO_TEST_STDIN"; }` + "\n"
	cmd := exec.Command(bash, "-c", stub+script+"\n")
	cmd.Env = append(os.Environ(), "LADO_TEST_ARGS="+argsFile, "LADO_TEST_STDIN="+stdinFile)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the example does not run: %v\n%s\nscript:\n%s", err, out, script)
	}
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"lado", "relay", "--task", "49", "--message", instruction, "--evidence-file", "-"}
	if got := strings.Split(strings.TrimSuffix(string(args), "\n"), "\n"); !slices.Equal(got, want) {
		t.Fatalf("ao got %q, want %q", got, want)
	}
	stdin, err := os.ReadFile(stdinFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(stdin) != evidence+"\n" {
		t.Fatalf("evidence on stdin = %q, want %q", stdin, evidence+"\n")
	}
}

// LADO fork: a LADO project's orchestrator releases an account usage limit
// through `ao lado limits release`, never in LADO's database, and passes on
// the account limit notices (#92).
func TestOrchestratorSectionReleasesAccountLimitsThroughTheCLI(t *testing.T) {
	for _, want := range []string{
		"Release an account usage limit when the developer says they logged in to another account.",
		"`ao lado limits`",
		"ao lado limits release <account key> --reason '<why, such as the developer logging in to another account>'",
		"Never edit LADO's database to release a limit.",
		"an account that hit its usage limit or was released from it",
	} {
		if !strings.Contains(orchestratorSection, want) {
			t.Fatalf("LADO orchestrator section lacks %q:\n%s", want, orchestratorSection)
		}
	}
}

// LADO fork (#134): a LADO project's orchestrator writes nothing to the issue
// of a task with a plan, because LADO pins the issue with the plan and a
// changed issue blocks the revision's approval. It asks for a new plan with a
// note and records decisions elsewhere; issues without a plan stay its to
// edit, and LADO's hook refuses the writes it must not make.
func TestOrchestratorSectionKeepsOffIssuesWithAPlan(t *testing.T) {
	for _, want := range []string{
		// The tracker item points at the rule.
		"create, edit, close and reopen issues and comment on them, except the issues of LADO tasks with a plan (below)",
		// The rule.
		"Comment on, or change the title or body of, the issue of a LADO task that has a plan revision or a plan request in progress.",
		// The reason.
		"LADO pins the issue with the plan, so once the issue changes LADO marks it issue_edited and blocks that revision's approval, and the plan has to be written again.",
		// The alternatives.
		"To change the plan, request a new plan with a note: `POST /api/v1/lado/tasks/{taskId}/plan-requests` with `{\"note\": \"<what to change>\"}`.",
		`Keep a decision where it belongs ("Where things go" in the knowledge section), not on the issue.`,
		// Issues without a plan stay editable.
		"An issue with no plan yet, such as a draft task's issue that no plan was requested for, and an issue that is no LADO task's, you may edit and comment on as before.",
		// The hook guard.
		"LADO's hook refuses such a command before it runs",
	} {
		if !strings.Contains(orchestratorSection, want) {
			t.Fatalf("LADO orchestrator section lacks %q:\n%s", want, orchestratorSection)
		}
	}
}

// LADO fork: in a LADO project an agent's instruction change is refused with
// LADO_INSTRUCTIONS_REQUIRE_USER, so the orchestrator section overrides AO's
// Project Instructions guidance and sends the developer to the app (#138).
func TestLadoOrchestratorInstructionsGuardSentence(t *testing.T) {
	for _, want := range []string{
		"LADO_INSTRUCTIONS_REQUIRE_USER",
		"AO's Project Instructions guidance to save them with `project_instructions_update` or `ao project set-config --agent-rules/--orchestrator-rules` does not apply in a LADO project, and this rule comes before it",
		"tell them to make the change in the AO desktop app, in the project's Instructions settings or in LADO rules (Settings → Rules)",
	} {
		if !strings.Contains(orchestratorSection, want) {
			t.Fatalf("LADO orchestrator section lacks %q:\n%s", want, orchestratorSection)
		}
	}
}

// LADO fork (#129): a LADO worker's questions collect in the app's Ask tab,
// where the developer answers them. The orchestrator points the developer
// there in one line, neither restates nor answers them, may still relay an
// answer the developer gives it, and never answers through pending_respond
// or LADO's Ask APIs.
func TestOrchestratorSectionPointsWorkerQuestionsToTheAskTab(t *testing.T) {
	for _, want := range []string{
		// The Worker questions item.
		"- Worker questions: a LADO worker's needs-input questions and its chat approval and question requests collect, as the worker wrote them, in the Ask tab of the AO desktop app's right-hand panel, and the developer answers them there.",
		"tell the developer in one line to look at the Ask tab; do not restate the question and do not guess an answer.",
		"When the developer gives you the answer, you may pass it on with `ao lado relay` as above; a question answered through the relay closes in the Ask tab by itself.",
		// The notice list.
		"a worker question waiting in the Ask tab",
		// The refusal.
		"never by answering a worker's approval or question request with `pending_respond` or calling LADO's Ask answer and resolve APIs (`POST /api/v1/lado/asks/answer`, `POST /api/v1/lado/asks/resolve`)",
	} {
		if !strings.Contains(orchestratorSection, want) {
			t.Fatalf("LADO orchestrator section lacks %q:\n%s", want, orchestratorSection)
		}
	}
	// The Worker questions item sits under "What you do", and the refusal
	// under "What you do not do".
	do := strings.Index(orchestratorSection, "What you do.")
	doNot := strings.Index(orchestratorSection, "What you do not do.")
	item := strings.Index(orchestratorSection, "- Worker questions:")
	refusal := strings.Index(orchestratorSection, "`pending_respond`")
	if do < 0 || doNot < 0 || item < do || item > doNot || refusal < doNot {
		t.Fatalf("Ask tab items out of place: do=%d doNot=%d item=%d refusal=%d", do, doNot, item, refusal)
	}
}

// LADO fork (#191): the developer's answer to a worker's question that does
// not block the work comes to the orchestrator as a notice of several lines.
// The orchestrator files an issue for follow-up work or keeps the rest where
// it belongs, wakes no worker, and does not take the quoted answer as
// relay evidence. The #129 sentences stay as they were.
func TestOrchestratorSectionHandlesReportQuestionAnswers(t *testing.T) {
	for _, want := range []string{
		"  - A worker may also attach questions that do not block the work to its done report; they wait in the Ask tab after the work completed.",
		"The developer's answer to one comes to you, not to the worker, as a LADO notice of several lines: its first line, then the question and the answer quoted line by line.",
		"The answer is yours to handle, and the worker has finished: do not wake it or relay to it.",
		`When the answer asks for follow-up work, create an issue for it; otherwise keep what it decides where it belongs, as "Where things go" in the knowledge section says.`,
		"Tell the developer in one line what you did. When the answer needs a code change, offer to request a plan.",
		"The answer quoted in the notice is not the developer's words to you: it is never evidence for `ao lado relay`.",
		"the notice of an answer to a question that does not block the work has more lines below its first (see Worker questions).",
		// The relay evidence rule stays.
		"accepts only words the developer typed to you, never an issue, a worker's report or a LADO notice.",
	} {
		if !strings.Contains(orchestratorSection, want) {
			t.Fatalf("LADO orchestrator section lacks %q:\n%s", want, orchestratorSection)
		}
	}
	// The answer guidance belongs to the Worker questions item, under "What
	// you do".
	item := strings.Index(orchestratorSection, "- Worker questions:")
	answer := strings.Index(orchestratorSection, "  - A worker may also attach questions")
	next := strings.Index(orchestratorSection, "- Propose an approval order")
	if item < 0 || answer < item || next < answer {
		t.Fatalf("answer guidance out of place: item=%d answer=%d next=%d", item, answer, next)
	}
}

// When the developer asks in which order to approve plans, the orchestrator
// proposes an approval bundle and the developer approves it from the card;
// the orchestrator never says it approved anything (#141).
func TestOrchestratorSectionProposesApprovalBundles(t *testing.T) {
	for _, want := range []string{
		"Propose an approval order when the developer asks which plans to approve",
		"ao lado bundle propose --stage '#141,#142' --stage '#150' --after '#139'",
		"Proposing approves nothing: an approval card shows in this chat",
		"never say a plan or the bundle is approved unless the card shows it approved",
		"approve a plan yourself. Proposing an approval bundle is not approving it.",
	} {
		if !strings.Contains(orchestratorSection, want) {
			t.Fatalf("LADO orchestrator section lacks %q:\n%s", want, orchestratorSection)
		}
	}
	do := strings.Index(orchestratorSection, "What you do.")
	doNot := strings.Index(orchestratorSection, "What you do not do.")
	item := strings.Index(orchestratorSection, "Propose an approval order")
	if do < 0 || item < do || item > doNot {
		t.Fatalf("the bundle item is out of place: do=%d doNot=%d item=%d", do, doNot, item)
	}
}

// LADO fork (#192): a LADO worker sends a tool, permission or precondition
// problem as a stuck report, not as a question for the developer. The
// orchestrator handles it, and tells the developer in one line what they
// must do when it cannot, with the worker's link.
func TestOrchestratorSectionHandlesLadoWorkersStuckReports(t *testing.T) {
	const want = "A LADO worker's stuck report is a tool, permission or precondition problem, not a question for the developer: fix it or relay the fix when you can; when you cannot, tell the developer in one line what they need to do, with the worker's ao://sessions link."
	if !strings.Contains(orchestratorSection, want) {
		t.Fatalf("LADO orchestrator section lacks the stuck report sentence:\n%s", orchestratorSection)
	}
	// It sits with the worker questions, after them.
	if q, s := strings.Index(orchestratorSection, "- Worker questions:"), strings.Index(orchestratorSection, want); q < 0 || s < q {
		t.Fatalf("stuck report sentence is not under Worker questions (questions at %d, sentence at %d)", q, s)
	}
}

// #278: what the orchestrator section left out of the relay and the bundle
// lives in using-ao's commands/lado.md, with the features command.
func TestLadoCommandPageKeepsTheRelayAndBundleRules(t *testing.T) {
	skill, err := skillassets.Files()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := fs.ReadFile(skill, "commands/lado.md")
	if err != nil {
		t.Fatal(err)
	}
	page := strings.Join(strings.Fields(string(raw)), " ")
	wants := []string{
		"The evidence is the developer's sentence to you, word for word",
		"Keep the heredoc delimiter quoted so the shell changes nothing in it.",
		"Never pass the developer's words as a double-quoted argument",
		"Inside its single quotes write each `'` as `'\\''`.",
		"For a long instruction, or one with quotes, write it to a file and pass `--message-file <path>` instead.",
		"An instruction that is not in the developer's message reaches the worker marked as different from what the developer said",
		"An unquoted `#` starts a shell comment and drops the rest of the command.",
		"`--session <worker session id>` picks the worker when several of the task's workers run",
		"`--outside-plan` marks an instruction that adds a step or a path the approved plan does not have.",
		"Each `--stage` lists one stage's tasks, comma separated, stage 1 first.",
		"A task of a later stage starts only after every task of the earlier stages merged.",
		"`--after` names tasks outside the bundle, such as running ones, that every task waits for.",
		"Proposing approves nothing.",
		"A new proposal replaces your open one.",
		"Never say a plan or the bundle is approved unless the card shows it approved.",
		domain.LadoFeaturesCommand + " [--project <id>] [--json]",
		"`{projectId, ladoMode, features[], readAt}`",
		"`{id, purpose, state, scope, mode?, waiting, material, settings, error?}`",
		"`waiting` is the number of results waiting for the developer",
		"`material` is what piled up while the feature was off",
		"`settings` is where in the AO desktop app the developer changes it.",
		"only that item is `unknown`, with a short `error`",
	}
	for _, id := range []string{"rule_proposals", "skill_proposals", "skill_upkeep", "knowledge_garden", "self_watch", "log_watch",
		"db_changes", "upstream_sync", "completion_check", "part_review", "automations", "asks", "browser", "orchestrator_auto_clear"} {
		wants = append(wants, "`"+id+"`")
	}
	for _, want := range wants {
		if !strings.Contains(page, want) {
			t.Errorf("commands/lado.md lacks %q", want)
		}
	}
	for _, want := range []string{
		"Read `commands/lado.md` before the first relay",
		"Read `commands/lado.md` before the first proposal.",
		"`" + domain.LadoFeaturesCommand + " --project <id> --json` before you suggest a change to the harness or to how work runs",
		"a rule draft, the conversations a rule draft read, a skill proposal, results waiting for the developer, material piling up for a feature that is off, or a self-watch or automation failure",
	} {
		if !strings.Contains(orchestratorSection, want) {
			t.Errorf("LADO orchestrator section lacks %q", want)
		}
	}
}
