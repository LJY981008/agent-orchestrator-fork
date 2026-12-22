package ladotask

// LADO fork: skill names a plan marks that the project has no skill of
// (#236). A plan designer writes "(스킬: <name>)" after a step; a name no
// skill of the project's repository has is a warning in the plan view, a
// section of the critic's first message and a line of the message that says
// LADO skipped the review. It never blocks the approval: a later step may use
// a skill an earlier step of the same work creates.

import (
	"context"
	"fmt"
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

// unknownSkills returns the names plan marks that the task's project has no
// skill of, or nil. It does not ask for the project's skills when the plan
// names none, and warns about nothing without References, for a project
// References does not know, such as a workspace project, or when the list
// cannot be read within timeout.
func (s *Service) unknownSkills(ctx context.Context, task domain.LadoTask, plan domain.LadoPlan, timeout time.Duration) []string {
	if s.deps.References == nil || len(domain.LadoPlanSkills(plan, domain.LadoRoleSingle, "")) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	refs, known, err := s.deps.References.PlanSkillRefs(ctx, task.ProjectID)
	if err != nil {
		s.deps.Log.Debug("LADO could not list the project's skills to check a plan's skill names", "task", task.ID, "err", err)
		return nil
	}
	if !known {
		return nil
	}
	return domain.LadoUnknownSkills(plan, refs)
}

// draftUnknownSkills is unknownSkills for a plan worker's draft.
func (s *Service) draftUnknownSkills(ctx context.Context, task domain.LadoTask, draft []byte) []string {
	plan, _ := domain.ParseLadoPlan(draft, domain.LadoPlanExpectations{Task: task.ID, Issue: task.IssueRef})
	return s.unknownSkills(ctx, task, plan, draftSkillsTimeout)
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

// unknownSkillsSection asks the critic to check the names the draft marks
// that the project has no skill of; empty when there are none.
func unknownSkillsSection(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return "## Skill names\n\n" +
		"The draft marks these skills with `(스킬: <name>)`, but the project's repository tracks no skill of that name or folder: " + skillNamesText(names) + ". " +
		"A worker cannot read a skill that does not exist. Unless a step of this plan creates the skill before the step that names it, " +
		"report each name as a minor finding that asks for a skill the project has, or for a skill candidate in the plan's prose instead. " +
		"LADO only warns about these names; they do not block the approval.\n\n"
}

// unknownSkillsNote tells the designer, when LADO skipped the review, which
// names the project has no skill of; empty when there are none.
func unknownSkillsNote(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return "LADO found no skill of the project named " + skillNamesText(names) + ". " +
		"Mark only skills the project has, or a skill an earlier step of this plan creates, with `(스킬: <name>)`; " +
		"for knowledge no skill holds, write a skill candidate in the plan's prose instead. This warning does not block the approval.\n\n"
}
