package ladoqueue

import (
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoverify"
)

// evidenceFormBytesBefore is the byte count of the evidence form before the
// skills section (#236). The form without it stays that, and the section
// with its note adds at most evidenceSkillsBytesLimit.
const (
	evidenceFormBytesBefore  = 733
	evidenceSkillsBytesLimit = 700
)

func TestEvidenceFormStaysWithinItsSize(t *testing.T) {
	if got := len(evidenceForm(false, false)); got != evidenceFormBytesBefore {
		t.Errorf("evidence form without skills = %d bytes, want %d as before", got, evidenceFormBytesBefore)
	}
	for _, integration := range []bool{false, true} {
		if got := len(evidenceForm(true, integration)); got > evidenceFormBytesBefore+evidenceSkillsBytesLimit {
			t.Errorf("evidence form with skills (integration %v) = %d bytes, want at most %d", integration, got, evidenceFormBytesBefore+evidenceSkillsBytesLimit)
		}
	}
}

// The form the prompts show is one the verifier reads: its skills section
// parses, and the other sections parse as they did.
func TestEvidenceFormParses(t *testing.T) {
	for _, integration := range []bool{false, true} {
		front, _, _ := strings.Cut(strings.TrimPrefix(evidenceForm(true, integration), "```markdown\n"), "```\n")
		file := []byte(front + "\n# Evidence\n")
		if _, ok := ladoverify.ParseEvidenceSkills(file); !ok {
			t.Errorf("integration %v: the skills section of the form does not parse:\n%s", integration, front)
		}
		if _, err := ladoverify.ParseEvidence(file); err != nil {
			t.Errorf("integration %v: the form with skills does not parse: %v", integration, err)
		}
	}
}

// Single and integration workers write the skills section, a part worker
// ends its done report with the lines the integration worker moves there,
// and a workspace project's workers get neither: LADO lists no skills there.
func TestPromptsAskForTheSkillsSection(t *testing.T) {
	task := domain.LadoTask{ID: "task-1", IssueRef: "github:acme/app#12", Repo: domain.TrackerRepo{Provider: domain.TrackerProviderGitHub, Native: "acme/app"}}
	in := mrRunInput(mrPlanText)
	part := domain.LadoTaskPart{PartID: "a", Title: "A", Steps: []int{1}, AffectedPaths: []string{"backend/**"}, Branch: "b/a"}
	parts := []domain.LadoTaskPart{part}
	run := domain.LadoPartRun{Branch: "b/root", BaseBranch: "main", HeadSHA: "def"}
	workspaceRepos := []domain.LadoPartRunRepo{
		{Relative: "back", BaseBranch: "main", BaseSHA: "1", HeadSHA: "2"},
		{Relative: "front", BaseSHA: "3", HeadSHA: "3"},
	}
	section := []string{"skills:\n", "  extra: [", "  updates:", "      wrong: ", "  candidates:", "      covers: "}
	lines := []string{"`스킬 갱신 필요: <skill> — <wrong> → <right>`", "`스킬 후보: <name> — <covers>`", "`추가로 읽은 스킬: <name>`"}
	move := "Move into it, with your own, every "

	wantAll(t, "single", workerPrompt(task, in, "main", false, nil, verifySkills{}), section, []string{move})
	wantAll(t, "integration", integrationPrompt(task, in, nil, run, parts, nil, nil, verifySkills{}, nil),
		append(append([]string{move}, section...), lines...), nil)
	wantAll(t, "part", partPrompt(task, in, part, parts, "b/a", nil, false), append([]string{"- End that note with your skill findings"}, lines...), []string{"skills:\n"})

	absent := append(append([]string{move, "스킬 갱신 필요"}, section...), lines...)
	wantAll(t, "workspace single", workerPrompt(task, in, "main", true, nil, verifySkills{}), nil, absent)
	wantAll(t, "workspace integration", integrationPrompt(task, in, nil, run, parts, workspaceRepos, nil, verifySkills{}, nil), nil, absent)
	wantAll(t, "workspace part", partPrompt(task, in, part, parts, "b/a", []string{"back/", "front/"}, true), nil, absent)
	// A workspace project's run whose plan lies in one child repository has
	// one repository, in a folder, and no folders for the part worker: it is
	// still a workspace run, for the part and the integration worker alike.
	child := []domain.LadoPartRunRepo{{Relative: "back", BaseBranch: "main", BaseSHA: "1", HeadSHA: "2"}}
	if !workspaceRun(child) {
		t.Errorf("a run in one child repository is not a workspace run")
	}
	wantAll(t, "one-child workspace part", partPrompt(task, in, part, parts, "b/a", nil, workspaceRun(child)), nil, absent)
	wantAll(t, "one-child workspace integration", integrationPrompt(task, in, nil, run, parts, child, nil, verifySkills{}, nil), nil, absent)
	// A single repository project's run has one repository with no folder.
	one := []domain.LadoPartRunRepo{{BaseBranch: "main", BaseSHA: "1", HeadSHA: "2"}}
	wantAll(t, "one-repo integration", integrationPrompt(task, in, nil, run, parts, one, nil, verifySkills{}, nil), section, nil)

	// The form without the section is the one before #236.
	if got := workerPrompt(task, in, "main", true, nil, verifySkills{}); !strings.Contains(got, evidenceForm(false, false)) {
		t.Errorf("workspace single prompt lacks the form as before:\n%s", got)
	}
}
