package domain

// LADO fork: the skills a plan names for its steps (#236). A plan designer
// writes "(스킬: <name>)" after a step for the project skills its worker reads
// first (#29, docs/LJY-PRD/HARNESS.md §9.4). LADO reads the names back to
// check that each worker read the skills of its steps, and to warn about a
// name the project has no skill of.

import (
	"path"
	"strings"
	"unicode/utf8"
)

// ladoSkillMarker opens a step's skill list; ladoAgentMarker opens the agent
// list, which may follow inside the same parentheses.
const (
	ladoSkillMarker = "(스킬"
	ladoAgentMarker = "에이전트:"
)

// ladoSkillNameMax is the most characters of a name LADO keeps. A longer one
// is not a skill name a worker could load.
const ladoSkillNameMax = 128

// LadoSkillRef is one skill the project's repository tracks. Path is its
// SKILL.md, relative to the repository's root, or in a workspace project to
// the workspace's root; Repo and Untracked are as in LadoProjectReference
// (#239).
type LadoSkillRef struct {
	Name      string
	Path      string
	Repo      string
	Untracked bool
}

// LadoStepSkills returns the skill names a step marks with "(스킬: a, b)", in
// order and each once. Backticks and a leading "/" are taken off, and
// "없음", "none" and "-" are dropped. When "에이전트:" follows inside the same
// parentheses, only the text before it is read.
func LadoStepSkills(step string) []string {
	var out []string
	seen := map[string]bool{}
	rest := step
	for {
		i := strings.Index(rest, ladoSkillMarker)
		if i < 0 {
			return out
		}
		rest = rest[i+len(ladoSkillMarker):]
		inner := strings.TrimLeft(rest, " ")
		if !strings.HasPrefix(inner, ":") {
			continue
		}
		inner = inner[1:]
		end := strings.Index(inner, ")")
		if end < 0 {
			end = len(inner)
		}
		rest = inner[end:]
		inner = inner[:end]
		if j := strings.Index(inner, ladoAgentMarker); j >= 0 {
			inner = inner[:j]
		}
		for _, field := range strings.FieldsFunc(inner, func(r rune) bool { return r == ',' || r == ';' || r == '、' }) {
			name := ladoSkillName(field)
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, name)
		}
	}
}

// ladoSkillName is one name of a skill list as LADO compares it, or empty
// for none.
func ladoSkillName(field string) string {
	name := strings.TrimSpace(strings.ReplaceAll(field, "`", ""))
	name = strings.TrimSpace(strings.TrimLeft(name, "/"))
	switch strings.ToLower(name) {
	case "", "없음", "none", "-":
		return ""
	}
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > ladoSkillNameMax || strings.ContainsAny(name, "\n\r\t") {
		return ""
	}
	return name
}

// LadoPlanSkills returns the skill names of the steps a role takes, in step
// order and each once: every step for LadoRoleSingle, the part's steps for
// LadoRolePart, plan.IntegrationSteps() for LadoRoleIntegration, and none
// for LadoRoleMerge or an unknown role or part.
func LadoPlanSkills(plan LadoPlan, role, partID string) []string {
	var steps []int
	switch role {
	case LadoRoleSingle:
		for n := 1; n <= len(plan.Steps); n++ {
			steps = append(steps, n)
		}
	case LadoRolePart:
		for _, part := range plan.Parts {
			if part.ID == partID {
				steps = part.Steps
				break
			}
		}
	case LadoRoleIntegration:
		steps = plan.IntegrationSteps()
	default:
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, n := range steps {
		if n < 1 || n > len(plan.Steps) {
			continue
		}
		for _, name := range LadoStepSkills(plan.Steps[n-1]) {
			if !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	return out
}

// LadoFindSkills returns every skill whose name or folder is name. The same
// skill can be in both .claude/skills and .agents/skills.
func LadoFindSkills(name string, refs []LadoSkillRef) []LadoSkillRef {
	var out []LadoSkillRef
	for _, ref := range refs {
		if ref.Name == name || path.Base(path.Dir(ref.Path)) == name {
			out = append(out, ref)
		}
	}
	return out
}

// LadoUnknownSkills returns the names the plan's steps mark that no skill of
// refs has, in step order and each once.
func LadoUnknownSkills(plan LadoPlan, refs []LadoSkillRef) []string {
	var out []string
	for _, name := range LadoPlanSkills(plan, LadoRoleSingle, "") {
		if len(LadoFindSkills(name, refs)) == 0 {
			out = append(out, name)
		}
	}
	return out
}
