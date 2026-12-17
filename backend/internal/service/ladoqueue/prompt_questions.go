package ladoqueue

// doneQuestionsText tells a LADO worker how to leave a question that does not
// block the work (#191): on its done report, with --question, at most five.
// The work completes as usual; the developer answers in the Ask list and the
// answer goes to the project orchestrator, not back to the worker. A question
// the worker cannot go on without stays a --needs-input report.
const doneQuestionsText = "If you have a question that does not block the work, such as a choice the developer may want to change or a follow-up worth considering, " +
	"add it to your `ao report --done` with `--question \"<the question>\"`, once per question, at most 5. " +
	"The work still completes: the developer answers in LADO's Ask list, and the answer goes to the project orchestrator, not to you. " +
	"A question you cannot go on without stays an `ao report --needs-input` report."

// doneQuestionsLine is doneQuestionsText as a bullet of a task list.
const doneQuestionsLine = "- " + doneQuestionsText + "\n"

// doneQuestionsParagraph is doneQuestionsText as its own paragraph, after the
// evidence form of the single run and integration prompts.
const doneQuestionsParagraph = "\n" + doneQuestionsText + "\n"
