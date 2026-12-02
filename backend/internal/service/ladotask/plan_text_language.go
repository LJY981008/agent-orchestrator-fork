package ladotask

import (
	"context"
	"fmt"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// responseLanguageHeading heads the response language section, the last
// part of every orchestrator's and worker's LADO section (#116).
const responseLanguageHeading = "## Response language"

// responseLanguageText is the section's body; %s is the language's name.
// It separates two layers: the language of what the session says to the
// developer, which this setting decides ahead of any other instruction
// about the answer language, and a rule that sets one artifact's language,
// which keeps to that artifact. It lives in the standing instructions,
// which compaction, summaries and /clear do not remove.
const responseLanguageText = `Write everything you say to the developer in %[1]s: answers, progress updates, tables, questions, reports, ` + "`ao report`" + ` notes and summaries.
- This setting decides the language of your answers to the developer. It comes before any other instruction about which language to answer in, including one in an adopted CLAUDE.md or AGENTS.md or in a rule.
- A rule that sets the language of a specific artifact, such as commit messages, PR/MR titles and descriptions or a plan's body, applies to that artifact only. Your messages to the developer stay in %[1]s.
- Keep to %[1]s after reading long English tool output or English documents, and after the conversation is compacted, summarized or cleared with /clear.
- Leave code, commands, paths, identifiers, original error text and quotations as they are.`

// ResponseLanguageSection is the response language section for lang: the
// heading and the rule naming the language (domain.LadoResponseLanguage
// Name). A language Valid refuses is named as the default.
func ResponseLanguageSection(lang domain.LadoResponseLanguage) string {
	return responseLanguageHeading + "\n\n" + fmt.Sprintf(responseLanguageText, lang.Name())
}

// LanguageSection is the response language section with the language the
// source reads now, or "" without a source. Standing calls it on every
// rebuild of the instructions, so a changed setting reaches the next spawn,
// restore or resume.
func (p PromptSource) LanguageSection(ctx context.Context) string {
	if p.Language == nil {
		return ""
	}
	return ResponseLanguageSection(p.Language.ResponseLanguage(ctx))
}
