package ladoqueue

import (
	"fmt"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// The question form of a LADO worker's --needs-input note (#192). The
// developer answers these questions in LADO's Ask list, which shows the first
// line as the title and folds the background away, and the report service
// refuses an Ask worker's needs_input note whose first line is empty, longer
// than domain.LadoAskQuestionMaxFirstLine or not a question
// (domain.CheckLadoAskQuestion), or that has no recommendation line (#280,
// domain.CheckLadoAskRecommendation). The limits, the risk mark, the "none"
// recommendation, the example and the stuck sentence come from the domain
// package, so the instructions and the check cannot drift apart.

// askFormHeading heads the question form section.
const askFormHeading = "## Questions for the developer"

// askFormPrecedence says the section wins over any other instruction about
// --needs-input reports, the AO standing ones included.
const askFormPrecedence = "For `ao report --needs-input` reports, this section comes before any other instruction about them."

// askDecisionNote is the note placeholder of a decision question in the part,
// merge, integration and contract lines. Its first line ends in "?" as the
// check wants, so the placeholder itself has the question's shape.
const askDecisionNote = "<one-sentence question>?"

// askFormParagraph is the question form section of the prompts of the
// workers whose questions reach the Ask list: the single run worker and the
// part, merge and integration workers. A resolve worker's question is not an
// Ask, so its prompt has none. It starts with the heading and ends with a
// line break.
func askFormParagraph() string {
	return fmt.Sprintf(askFormHeading+"\n\n"+
		"An `ao report --needs-input` note is a question the developer answers in LADO's Ask list, which shows its first line as the title. "+
		"Write the note in this form; LADO refuses a note whose first line breaks it or that has no `Recommendation:` line above `Background:`, and says why:\n\n"+
		"- First line: one question in one sentence, at most %d characters, ending in `?`. "+
		"When the question asks to allow something risky, such as writing to a production database, sending data outside or anything that cannot be undone, start the line with `%s`.\n"+
		"- Then, each on its own line: `Options:` the choices and what happens with each; "+
		"`Recommendation:` the choice you recommend and why, in one line that makes sense as the answer when the developer takes it with one press and it is sent back to you as written, "+
		"or `Recommendation: %s` when you recommend none; `If no answer:` what happens while nobody answers.\n"+
		"- Last, `Background:` the evidence and details, which the Ask list folds away.\n"+
		"- Keep the whole note within %d characters.\n\n"+
		"For example: `ao report --needs-input --note \"%s\"`\n\n"+
		"%s "+askFormPrecedence+"\n",
		domain.LadoAskQuestionMaxFirstLine, domain.LadoAskRiskMark, domain.LadoAskRecommendationNone,
		domain.MaxReportTextCharacters, domain.LadoAskNoteExample, domain.LadoAskStuckSentence)
}
