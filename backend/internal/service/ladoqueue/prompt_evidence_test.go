package ladoqueue

import (
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoverify"
)

// evidenceFormBytesBefore is the byte count of the evidence form before the
// skills section (#236), and evidenceSkillsBytesLimit the most the section
// with its note adds; a workspace project's section (#239) adds at most
// evidenceWorkspaceSkillsBytesLimit.
const (
	evidenceFormBytesBefore           = 733
	evidenceSkillsBytesLimit          = 700
	evidenceWorkspaceSkillsBytesLimit = 1100
)

func TestEvidenceFormStaysWithinItsSize(t *testing.T) {
	if got := len(evidenceFormHead + evidenceFormTail); got != evidenceFormBytesBefore {
		t.Errorf("evidence form without skills = %d bytes, want %d as before", got, evidenceFormBytesBefore)
	}
	for _, integration := range []bool{false, true} {
		if got := len(evidenceForm(false, integration)); got > evidenceFormBytesBefore+evidenceSkillsBytesLimit {
			t.Errorf("evidence form with skills (integration %v) = %d bytes, want at most %d", integration, got, evidenceFormBytesBefore+evidenceSkillsBytesLimit)
		}
		if got := len(evidenceForm(true, integration)); got > evidenceFormBytesBefore+evidenceWorkspaceSkillsBytesLimit {
			t.Errorf("workspace evidence form (integration %v) = %d bytes, want at most %d", integration, got, evidenceFormBytesBefore+evidenceWorkspaceSkillsBytesLimit)
		}
	}
}

// The form the prompts show is one the verifier reads: its skills section
// parses, and the other sections parse as they did. The workspace form's
// placeholders read as one repository each.
func TestEvidenceFormParses(t *testing.T) {
	for _, workspace := range []bool{false, true} {
		for _, integration := range []bool{false, true} {
			front, _, _ := strings.Cut(strings.TrimPrefix(evidenceForm(workspace, integration), "```markdown\n"), "```\n")
			file := []byte(front + "\n# Evidence\n")
			report, ok := ladoverify.ParseEvidenceSkills(file)
			if !ok {
				t.Errorf("workspace %v integration %v: the skills section of the form does not parse:\n%s", workspace, integration, front)
			}
			if len(report.Extra) != 1 || len(report.Updates) != 1 || len(report.Candidates) != 1 {
				t.Errorf("workspace %v integration %v: the form reads as %+v, want one entry of each kind", workspace, integration, report)
			}
			// The workspace form's extra is always "<repo>/<skill>" (#242).
			if workspace && (len(report.Extra) != 1 || !strings.HasPrefix(report.Extra[0], "<repo>/")) {
				t.Errorf("workspace integration %v: extra = %q, want one <repo>/<skill>", integration, report.Extra)
			}
			if workspace && !strings.Contains(evidenceForm(workspace, integration), "Write each extra skill as <repo>/<skill>, ./<skill>") {
				t.Errorf("workspace form (integration %v) does not ask for <repo>/<skill> in extra", integration)
			}
			if _, err := ladoverify.ParseEvidence(file); err != nil {
				t.Errorf("workspace %v integration %v: the form with skills does not parse: %v", workspace, integration, err)
			}
		}
	}
	// A filled workspace section reads both the "<repo>/<skill>" form and a
	// bare name in extra.
	filled := []byte("---\nhead: abc\ncriteria: []\nskills:\n  extra: [back/verify, ./guide, design]\n  updates: []\n  candidates: []\n---\n")
	if report, ok := ladoverify.ParseEvidenceSkills(filled); !ok || strings.Join(report.Extra, ",") != "back/verify,./guide,design" {
		t.Errorf("filled workspace extra reads as %+v, %v", report, ok)
	}
}

// A single repository project's form is the form of #236, byte for byte
// (#239): the skills section without repo.
func TestSingleRepoEvidenceFormIsAsBefore(t *testing.T) {
	const before = "skills:\n" +
		"  extra: [<a skill you read beyond the plan>]\n" +
		"  updates:                  # 스킬 갱신 필요\n" +
		"    - skill: <name>\n" +
		"      wrong: <the wrong statement, one line>\n" +
		"      right: <what is true now, one line, with a path>\n" +
		"  candidates:               # 스킬 후보\n" +
		"    - name: <kebab-case>\n" +
		"      covers: <the behaviour it would hold, one line>\n"
	const note = "In skills, leave a list empty when you have nothing for it; the verification does not read the section."
	if got, want := evidenceForm(false, false), evidenceFormHead+before+evidenceFormTail+note+"\n"; got != want {
		t.Errorf("single form = %q\nwant %q", got, want)
	}
	move := " Move into it, with your own, every `스킬 갱신 필요: <skill> — <wrong> → <right>`, `스킬 후보: <name> — <covers>`, `추가로 읽은 스킬: <name>` finding the parts' workers reported above."
	if got, want := evidenceForm(false, true), evidenceFormHead+before+evidenceFormTail+note+move+"\n"; got != want {
		t.Errorf("single integration form = %q\nwant %q", got, want)
	}
}

// Single and integration workers write the skills section and a part worker
// ends its done report with the lines the integration worker moves there.
// In a workspace project (#239) they do so too, naming each finding's
// repository: repo in the section, "<repo>/" in the lines.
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
	repo := []string{"    - repo: <the repository folder the skill is in", "    - repo: <the repository folder the skill belongs in>", "in repo."}
	lines := []string{"`스킬 갱신 필요: <skill> — <wrong> → <right>`", "`스킬 후보: <name> — <covers>`", "`추가로 읽은 스킬: <name>`"}
	workspaceLines := []string{"`스킬 갱신 필요: <repo>/<skill> — <wrong> → <right>`", "`스킬 후보: <repo>/<name> — <covers>`", "`추가로 읽은 스킬: <repo>/<name>`"}
	move := "Move into it, with your own, every "
	ends := "- End that note with your skill findings"
	with := func(lists ...[]string) []string {
		var all []string
		for _, l := range lists {
			all = append(all, l...)
		}
		return all
	}

	wantAll(t, "single", workerPrompt(task, in, "main", false, nil, verifySkills{}), section, with([]string{move}, repo))
	wantAll(t, "integration", integrationPrompt(task, in, nil, run, parts, nil, nil, verifySkills{}, nil),
		with([]string{move}, section, lines), with(repo, workspaceLines))
	wantAll(t, "part", partPrompt(task, in, part, parts, "b/a", nil, false), with([]string{ends}, lines), with([]string{"skills:\n"}, workspaceLines))

	wantAll(t, "workspace single", workerPrompt(task, in, "main", true, nil, verifySkills{}), with(section, repo), []string{move})
	wantAll(t, "workspace integration", integrationPrompt(task, in, nil, run, parts, workspaceRepos, nil, verifySkills{}, nil),
		with([]string{move, "Put the folder in repo for updates and candidates, and keep it in extra's names."}, section, repo, workspaceLines), lines)
	wantAll(t, "workspace part", partPrompt(task, in, part, parts, "b/a", []string{"back/", "front/"}, true), with([]string{ends}, workspaceLines), with([]string{"skills:\n"}, lines))
	// A workspace project's run whose plan lies in one child repository has
	// one repository, in a folder, and no folders for the part worker: it is
	// still a workspace run, for the part and the integration worker alike.
	child := []domain.LadoPartRunRepo{{Relative: "back", BaseBranch: "main", BaseSHA: "1", HeadSHA: "2"}}
	if !workspaceRun(child) {
		t.Errorf("a run in one child repository is not a workspace run")
	}
	wantAll(t, "one-child workspace part", partPrompt(task, in, part, parts, "b/a", nil, workspaceRun(child)), with([]string{ends}, workspaceLines), lines)
	wantAll(t, "one-child workspace integration", integrationPrompt(task, in, nil, run, parts, child, nil, verifySkills{}, nil), with(section, repo, workspaceLines), lines)
	// A single repository project's run has one repository with no folder.
	one := []domain.LadoPartRunRepo{{BaseBranch: "main", BaseSHA: "1", HeadSHA: "2"}}
	if workspaceRun(one) {
		t.Errorf("a single repository project's run is a workspace run")
	}
	wantAll(t, "one-repo integration", integrationPrompt(task, in, nil, run, parts, one, nil, verifySkills{}, nil), with(section, lines), with(repo, workspaceLines))

	// Each prompt carries its form whole.
	if got := workerPrompt(task, in, "main", true, nil, verifySkills{}); !strings.Contains(got, evidenceForm(true, false)) {
		t.Errorf("workspace single prompt lacks the workspace form:\n%s", got)
	}
	if got := workerPrompt(task, in, "main", false, nil, verifySkills{}); !strings.Contains(got, evidenceForm(false, false)) {
		t.Errorf("single prompt lacks the form:\n%s", got)
	}
}
