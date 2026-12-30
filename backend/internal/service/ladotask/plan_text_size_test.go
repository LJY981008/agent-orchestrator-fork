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

// assembledMaxBytes is each role's whole standing LADO section on the fixed
// input of assembledRoles, measured before #278 changed any wording. It is
// never raised: new wording takes the same bytes out elsewhere.
var assembledMaxBytes = map[domain.SessionID]int{
	"orchestrator":         18900,
	"single":               10670,
	"part":                 10670,
	"integration":          10670,
	"designer":             8486,
	"critic":               4826,
	"gardener":             10108,
	"self-analyst":         5395,
	"part-reviewer":        6740,
	"judge":                5787,
	"automation-read-only": 12183,
	"automation-worker":    11931,
}

// assembledRoles is a prompt source with one session of every LADO role in
// the project "lado", each reading the same fixed knowledge, references,
// database change and browser input.
func assembledRoles() PromptSource {
	const entry = domain.LadoQueueEntryID("lado-queue-1")
	store := newLanguageStore(domain.HarnessClaudeCode)
	run := domain.AutomationRunID("run-1")
	for id, rec := range map[domain.SessionID]domain.SessionRecord{
		"orchestrator":         {Kind: domain.KindOrchestrator},
		"single":               {ClientRequestID: "lado:lado-queue-1/1"},
		"part":                 {ClientRequestID: domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRolePart, Part: "scm", Attempt: 1})},
		"integration":          {ClientRequestID: domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRoleIntegration, Attempt: 1})},
		"designer":             {ClientRequestID: domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleDesigner, 1)},
		"critic":               {ClientRequestID: domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleCritic, 1)},
		"gardener":             {ClientRequestID: domain.LadoGardenerClientRequestID("lado", "run-1", 1)},
		"self-analyst":         {ClientRequestID: domain.LadoSelfAnalystClientRequestID("lado", 7, 1)},
		"part-reviewer":        {ClientRequestID: domain.LadoPartReviewerClientRequestID("review-1")},
		"judge":                {ClientRequestID: domain.LadoJudgeClientRequestID("check-1", 1)},
		"automation-read-only": {ClientRequestID: "automation-run-1", AutomationRunID: &run},
		"automation-worker":    {ClientRequestID: "automation-run-2", AutomationRunID: &run},
	} {
		rec.ID, rec.ProjectID, rec.Harness = id, "lado", domain.HarnessClaudeCode
		if rec.Kind == "" {
			rec.Kind = domain.KindWorker
		}
		store.sessions[id] = rec
		if id == "part" || id == "integration" {
			store.policies[rec.ClientRequestID] = domain.LadoEntryPolicy{Ceiling: domain.PermissionModeDefault, Prompt: languageRulesText}
		}
	}
	return PromptSource{
		Settings: store, Sessions: store, Policies: store,
		Knowledge:    &fakeKnowledge{index: sizeIndex},
		References:   &fakeReferences{refs: sizeReferences},
		DBChanges:    &fakeDBChanges{settings: dbChangeSettingsOn()},
		BrowserSkill: browserTestSkill,
		Language:     &fakeLanguage{lang: domain.LadoResponseLanguageKorean},
		Automations: automationAccesses{access: map[domain.SessionID]domain.LadoAutomationAccess{
			"automation-read-only": domain.LadoAutomationReadOnly, "automation-worker": domain.LadoAutomationWorker,
		}},
	}
}

// #278: no role's whole standing section grows past the bytes it had before
// the record places and features wording came in.
func TestAssembledRoleSectionsStayWithinMeasuredBytes(t *testing.T) {
	p := assembledRoles()
	for id, limit := range assembledMaxBytes {
		rec := p.Sessions.(languageStore).sessions[id]
		got := len(standing(t, p, rec.Kind, id, rec.Harness).Text)
		t.Logf("%s: %d bytes (limit %d)", id, got, limit)
		if got == 0 || got > limit {
			t.Errorf("%s: %d bytes, want 1 to %d", id, got, limit)
		}
	}
}
