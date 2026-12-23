package ladotask

// LADO fork: skill names a plan marks that the project has no skill of
// (#236). A plan designer writes "(스킬: <name>)" after a step; a name no
// skill of the project's repository has is a warning in the plan view, a
// section of the critic's first message and a line of the message that says
// LADO skipped the review. It never blocks the approval: a later step may use
// a skill an earlier step of the same work creates. In a project with several
// repositories (#239) a name that skills of more than one repository have is
// an ambiguous name, warned about the same way, and a name that may be a
// skill of a repository LADO could not read is no warning.

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// planViewSkillsTimeout is the longest the plan view waits for the
// project's skill list. A slower repository shows the plan without the
// warning.
const planViewSkillsTimeout = 2 * time.Second

// draftSkillsTimeout is the longest the plan worker's loop waits for the
// list when it reviews a draft; ladosetup stops its own git call at five
// seconds as well.
const draftSkillsTimeout = 5 * time.Second

// unknownSkillsListed is the most names a message to a plan worker lists;
// the rest are counted.
const unknownSkillsListed = 20

// skillNameCheck is what LADO found of the skill names a plan marks: the
// names no skill of the project has (unknown) and, in a project with several
// repositories (#239), the names skills of more than one repository have
// (ambiguous), each with the names that pick one of them (choices).
type skillNameCheck struct {
	unknown   []string
	ambiguous []string
	choices   map[string][]string
}

// checkSkillNames checks the names plan marks against the task's project's
// skills, and finds nothing when the plan names none (it does not ask for
// the list then), without References, for a project References does not
// know or when the list cannot be read within timeout. A name that may be a
// skill of a repository LADO could not read is neither unknown nor
// ambiguous.
func (s *Service) checkSkillNames(ctx context.Context, task domain.LadoTask, plan domain.LadoPlan, timeout time.Duration) skillNameCheck {
	if s.deps.References == nil || len(domain.LadoPlanSkills(plan, domain.LadoRoleSingle, "")) == 0 {
		return skillNameCheck{}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	list, known, err := s.deps.References.SkillList(ctx, task.ProjectID)
	if err != nil {
		s.deps.Log.Debug("LADO could not list the project's skills to check a plan's skill names", "task", task.ID, "err", err)
		return skillNameCheck{}
	}
	if !known {
		return skillNameCheck{}
	}
	var check skillNameCheck
	check.unknown, check.ambiguous = domain.LadoCheckSkillNames(plan, list)
	for _, name := range check.ambiguous {
		var choices []string
		for _, ref := range domain.LadoResolveSkill(name, list).Refs {
			if choice := domain.LadoSkillDisplayName(ref.Repo, skillRefFolder(ref)); !slices.Contains(choices, choice) {
				choices = append(choices, choice)
			}
		}
		if check.choices == nil {
			check.choices = map[string][]string{}
		}
		check.choices[name] = choices
	}
	return check
}

// skillRefFolder is the <n> of a skill's <dir>/skills/<n>/SKILL.md, the
// name a "<repository>/<n>" mark resolves by.
func skillRefFolder(ref domain.LadoSkillRef) string {
	return path.Base(path.Dir(ref.Path))
}

// draftSkillNames is checkSkillNames for a plan worker's draft.
func (s *Service) draftSkillNames(ctx context.Context, task domain.LadoTask, draft []byte) skillNameCheck {
	plan, _ := domain.ParseLadoPlan(draft, domain.LadoPlanExpectations{Task: task.ID, Issue: task.IssueRef})
	return s.checkSkillNames(ctx, task, plan, draftSkillsTimeout)
}

// skillNamesText lists names in backticks, separated by commas, with the
// names past unknownSkillsListed counted.
func skillNamesText(names []string) string {
	shown := names
	if len(shown) > unknownSkillsListed {
		shown = shown[:unknownSkillsListed]
	}
	quoted := make([]string, 0, len(shown))
	for _, name := range shown {
		quoted = append(quoted, "`"+oneLineText(name)+"`")
	}
	text := strings.Join(quoted, ", ")
	if more := len(names) - len(shown); more > 0 {
		text += fmt.Sprintf(" and %d more", more)
	}
	return text
}

// skillNamesSection asks the critic to check the names the draft marks
// that the project has no skill of, and the names more than one of its
// repositories has a skill of; empty when there are none.
func skillNamesSection(check skillNameCheck) string {
	var b strings.Builder
	if len(check.unknown) > 0 {
		b.WriteString("## Skill names\n\n" +
			"The draft marks these skills with `(스킬: <name>)`, but the project's repository tracks no skill of that name or folder: " + skillNamesText(check.unknown) + ". " +
			"A worker cannot read a skill that does not exist. Unless a step of this plan creates the skill before the step that names it, " +
			"report each name as a minor finding that asks for a skill the project has, or for a skill candidate in the plan's prose instead. " +
			"LADO only warns about these names; they do not block the approval.\n\n")
	}
	if len(check.ambiguous) > 0 {
		if b.Len() == 0 {
			b.WriteString("## Skill names\n\n")
		}
		b.WriteString("The draft marks these skills with `(스킬: <name>)` by a name that skills of more than one of the project's repositories have: " + ambiguousSkillsText(check) + ". " +
			"A worker cannot tell which repository's skill the step means. Report each name as a minor finding that asks for one of the names in brackets. " +
			ambiguousSkillsForm + " LADO only warns about these names; they do not block the approval.\n\n")
	}
	return b.String()
}

// skillNamesNote tells the designer, when LADO skipped the review, which
// names the project has no skill of and which more than one of its
// repositories has a skill of; empty when there are none.
func skillNamesNote(check skillNameCheck) string {
	var b strings.Builder
	if len(check.unknown) > 0 {
		b.WriteString("LADO found no skill of the project named " + skillNamesText(check.unknown) + ". " +
			"Mark only skills the project has, or a skill an earlier step of this plan creates, with `(스킬: <name>)`; " +
			"for knowledge no skill holds, write a skill candidate in the plan's prose instead. This warning does not block the approval.\n\n")
	}
	if len(check.ambiguous) > 0 {
		b.WriteString("More than one of the project's repositories has a skill named " + ambiguousSkillsText(check) + ". " +
			ambiguousSkillsForm + " This warning does not block the approval.\n\n")
	}
	return b.String()
}

// ambiguousSkillsForm is how a plan names a skill more than one repository
// of a workspace project has (#239).
const ambiguousSkillsForm = "Write a name that skills of more than one repository have as `<repository>/<skill>`, such as `back/verify`, and a skill of the root folder as `./<skill>`."

// ambiguousSkillsText lists the ambiguous names as skillNamesText does,
// each with the names that pick one repository's skill in brackets.
func ambiguousSkillsText(check skillNameCheck) string {
	shown := check.ambiguous
	if len(shown) > unknownSkillsListed {
		shown = shown[:unknownSkillsListed]
	}
	quoted := make([]string, 0, len(shown))
	for _, name := range shown {
		text := "`" + oneLineText(name) + "`"
		if choices := check.choices[name]; len(choices) > 0 {
			text += " (" + skillNamesText(choices) + ")"
		}
		quoted = append(quoted, text)
	}
	text := strings.Join(quoted, ", ")
	if more := len(check.ambiguous) - len(shown); more > 0 {
		text += fmt.Sprintf(" and %d more", more)
	}
	return text
}
