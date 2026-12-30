package ladotask

import (
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoknowledge"
)

// A worker and a plan designer are told that a feature's behaviour belongs in
// a skill, to report a skill candidate when no skill covers one, and not to
// choose when a skill's required behaviour differs from the code (#236).
func TestReferencesSectionSplitsSkillsAndNotes(t *testing.T) {
	for _, harness := range []domain.AgentHarness{domain.HarnessClaudeCode, domain.HarnessCodex} {
		worker := renderReferencesSection(referenceImplementer, harness, sizeReferences)
		for _, want := range []string{
			skillsHoldFeatures,
			"report a skill candidate instead of writing a knowledge note",
			"When a skill and the code differ on a path, a command or a like description, follow the code and report the skill.",
			"When they differ on a required behaviour or a prohibition, do not choose: ask the developer with `ao report --needs-input`.",
			"If you need a skill the plan does not name, read it too and report it.",
			"`스킬 갱신 필요: <skill> — <wrong> → <right>`", "`스킬 후보: <name> — <covers>`", "`추가로 읽은 스킬: <name>`",
			"skills section of your evidence file",
		} {
			if !strings.Contains(worker, want) {
				t.Errorf("%s worker lacks %q:\n%s", harness, want, worker)
			}
		}

		designer := renderReferencesSection(referenceDesigner, harness, sizeReferences)
		for _, want := range []string{
			"(스킬: <name>)", "with names from the lists below only",
			skillsHoldFeatures,
			"When no listed skill covers a step's feature, write a skill candidate in the plan's prose",
			"Where its required behaviour or a prohibition differs from the code or the issue, do not choose: leave it as an open question in the plan.",
		} {
			if !strings.Contains(designer, want) {
				t.Errorf("%s designer lacks %q:\n%s", harness, want, designer)
			}
		}
		// The designer plans; the worker's report lines are not its.
		if strings.Contains(designer, "추가로 읽은 스킬") || strings.Contains(designer, "--needs-input") {
			t.Errorf("%s designer got the worker's report guidance:\n%s", harness, designer)
		}
	}
	if critic := renderReferencesSection(referenceCritic, domain.HarnessClaudeCode, sizeReferences); !strings.Contains(critic, "should be a skill candidate in the plan's prose") {
		t.Errorf("critic lacks the candidate check:\n%s", critic)
	}
}

// The knowledge section, which every project gets, skills or not, says what
// notes hold and where each writing role reports a skill candidate; a reader
// gets none of it.
func TestKnowledgeSectionReportsSkillCandidates(t *testing.T) {
	for _, tc := range []struct {
		role knowledgeRole
		want string
	}{
		{knowledgeWriter, "report a skill candidate: in your evidence file's skills section if you have one, else as `스킬 후보: <name> — <covers>` in your done report or pull request description."},
		{knowledgeDesigner, "write a skill candidate in the plan's prose."},
		{knowledgeGardener, "name it as a skill candidate in your report"},
		{knowledgeOrchestrator, "tell the developer, and when they agree, create an issue that adds or changes the skill."},
	} {
		section := renderKnowledgeSection(tc.role, sizeIndex)
		for _, want := range []string{domain.LadoRecordPlaces(), tc.want} {
			if !strings.Contains(section, want) {
				t.Errorf("role %d lacks %q:\n%s", tc.role, want, section)
			}
		}
	}
	if reader := renderKnowledgeSection(knowledgeReader, sizeIndex); strings.Contains(reader, "skill candidate") {
		t.Errorf("a reader got the candidate guidance:\n%s", reader)
	}
}

// In a project that lists no skill the references section is left out, so
// the worker's candidate guidance comes from the knowledge section.
func TestSkillCandidateGuidanceWithoutSkills(t *testing.T) {
	pf := newPlanFixture(t)
	claude := recordReferenceSessions(t, pf, domain.HarnessClaudeCode)
	knowledge := &fakeKnowledge{index: ladoknowledge.Index{ProjectID: "demo", Dir: "/state/lado/knowledge/demo"}}
	source := PromptSource{Settings: pf.store, Sessions: pf.store, Policies: pf.store, Knowledge: knowledge, References: &fakeReferences{}}
	for name, id := range map[string]domain.SessionID{"worker": claude.worker, "designer": claude.designer} {
		section, references := referencesOf(t, source, domain.KindWorker, id, domain.HarnessClaudeCode)
		if references != "" {
			t.Fatalf("%s: a project without skills got a references section:\n%s", name, references)
		}
		if !strings.Contains(section, domain.LadoRecordPlaces()) || !strings.Contains(section, "skill candidate") {
			t.Errorf("%s: no candidate guidance without skills:\n%s", name, section)
		}
	}
}

// A gardener names a feature note as a skill candidate and does not move it
// for that reason.
func TestGardenerNamesFeatureNotesAsCandidates(t *testing.T) {
	section := gardenerSection("demo", "run-1")
	for _, want := range []string{"`스킬 후보: <name>`", "Do not archive, merge or rewrite a note for that reason."} {
		if !strings.Contains(section, want) {
			t.Errorf("gardener lacks %q:\n%s", want, section)
		}
	}
}

// #278: no assembled role prompt or issue block notice keeps the old record
// places, and each role gets the wording its job needs.
func TestAssembledRolesSayWhereThingsGo(t *testing.T) {
	flat := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	readers := []string{"critic", "part-reviewer", "judge", "self-analyst", "automation-read-only", "automation-worker"}
	writers := []string{"orchestrator", "single", "part", "integration", "designer", "gardener"}
	automations := []string{"automation-read-only", "automation-worker"}
	cases := []struct {
		roles     []string
		forbidden []string
		required  []string
	}{
		{roles: append(append([]string{}, writers...), readers...), forbidden: []string{"project memo or a LADO knowledge note", "in the project memo", "knowledge note instead of the issue"}},
		{roles: readers, forbidden: []string{"ao lado knowledge write"}},
		{roles: writers, required: []string{domain.LadoRecordPlaces()}},
		{roles: []string{"orchestrator"}, forbidden: []string{"in your evidence file's skills section if you have one"}, required: []string{"create an issue that adds or changes the skill", domain.LadoFeaturesCommand}},
		{roles: automations, forbidden: []string{"Add each database change as a new SQL file", "update it on your branch"}, required: []string{"the commands in them that change something are not for this session"}},
	}
	p := assembledRoles()
	for _, c := range cases {
		for _, id := range c.roles {
			rec := p.Sessions.(languageStore).sessions[domain.SessionID(id)]
			text := flat(standing(t, p, rec.Kind, rec.ID, rec.Harness).Text)
			for _, f := range c.forbidden {
				if strings.Contains(text, f) {
					t.Errorf("%s: has %q", id, f)
				}
			}
			for _, r := range c.required {
				if !strings.Contains(text, flat(r)) {
					t.Errorf("%s: missing %q", id, r)
				}
			}
		}
	}
	notice := flat(issueWriteBlockedMessage(domain.LadoTask{}, "comment"))
	for _, f := range []string{"project memo or a LADO knowledge note", "in the project memo", "knowledge note instead of the issue"} {
		if strings.Contains(notice, f) {
			t.Errorf("issue block notice has %q", f)
		}
	}
	if !strings.Contains(notice, flat(domain.LadoIssueWriteAlternative())) {
		t.Errorf("issue block notice misses the record places: %s", notice)
	}
}
