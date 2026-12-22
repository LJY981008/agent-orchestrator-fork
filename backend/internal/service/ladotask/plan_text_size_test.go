package ladotask

import (
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoknowledge"
)

// The size limit of the references and knowledge sections (#236, #187): the
// skill upkeep wording may add at most textGrowthMax bytes to a role's two
// sections together, measured on the fixed input below.
const textGrowthMax = 1200

// sizeReferences is the references section's fixed input: one skill and one
// agent, both Claude Code's, so a Codex session lists them with their
// descriptions.
var sizeReferences = []domain.LadoProjectReference{
	{Kind: domain.LadoSetupKindSkill, Loader: domain.LadoSetupToolClaudeCode, Path: ".claude/skills/bundle/SKILL.md", Name: "bundle", Description: "How bundles move."},
	{Kind: domain.LadoSetupKindAgent, Loader: domain.LadoSetupToolClaudeCode, Path: ".claude/agents/sync-debugger.md", Name: "sync-debugger", Description: "Finds why a sync failed."},
}

// sizeIndex is the knowledge section's fixed input: one note.
var sizeIndex = ladoknowledge.Index{ProjectID: "demo", Dir: "/state/lado/knowledge/demo",
	Notes:  []domain.LadoKnowledgeEntry{{Slug: "a", Title: "A", Kind: domain.LadoKnowledgeMap, Revision: 1}},
	Prompt: "### 코드 지도 (map)\n- [[a]] — A (rev 1)\n"}

// sizeRole is a session role with the two sections it gets; references is
// false for a role without a references section.
type sizeRole struct {
	name       string
	references bool
	reference  referenceRole
	harness    domain.AgentHarness
	knowledge  knowledgeRole
	// before is the two sections' bytes on the fixed input before #236.
	before int
}

var sizeRoles = []sizeRole{
	{"claude implementer", true, referenceImplementer, domain.HarnessClaudeCode, knowledgeWriter, 6392},
	{"codex implementer", true, referenceImplementer, domain.HarnessCodex, knowledgeWriter, 6274},
	{"claude orchestrator", true, referenceOrchestrator, domain.HarnessClaudeCode, knowledgeWriter, 5836},
	{"codex orchestrator", true, referenceOrchestrator, domain.HarnessCodex, knowledgeWriter, 5826},
	{"claude designer", true, referenceDesigner, domain.HarnessClaudeCode, knowledgeDesigner, 4277},
	{"codex designer", true, referenceDesigner, domain.HarnessCodex, knowledgeDesigner, 4307},
	{"claude critic", true, referenceCritic, domain.HarnessClaudeCode, knowledgeReader, 1564},
	{"claude part reviewer", true, referencePartReviewer, domain.HarnessClaudeCode, knowledgeReader, 1619},
	{"gardener", false, 0, "", knowledgeGardener, 5420},
}

// sizeOf is a role's two sections' bytes on the fixed input.
func sizeOf(r sizeRole) int {
	n := len(renderKnowledgeSection(r.knowledge, sizeIndex))
	if r.references {
		n += len(renderReferencesSection(r.reference, r.harness, sizeReferences))
	}
	return n
}

// The skill upkeep wording keeps each role's sections within the limit
// over their size before it, and puts no skill's body in them.
func TestSkillUpkeepWordingStaysSmall(t *testing.T) {
	for _, r := range sizeRoles {
		got := sizeOf(r)
		t.Logf("%s: %d bytes (before %d, +%d)", r.name, got, r.before, got-r.before)
		if got > r.before+textGrowthMax {
			t.Errorf("%s: %d bytes, more than %d + %d", r.name, got, r.before, textGrowthMax)
		}
	}
}
