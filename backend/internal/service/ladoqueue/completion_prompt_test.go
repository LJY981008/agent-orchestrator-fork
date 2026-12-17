package ladoqueue

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// The completion section names each condition, asks to commit everything
// and to give evidence by id, and says what the verdict does: nothing in
// observe, a returned list and a held merge or approval in enforce.
func TestCompletionSectionByRoleAndMode(t *testing.T) {
	conditions := []domain.LadoCompletionCondition{
		{ID: "W1", Kind: domain.LadoCompletionConditionCommit, Text: "everything committed"},
		{ID: "S1", Kind: domain.LadoCompletionConditionStep, Text: "Add the\nservice"},
		{ID: "T1", Kind: domain.LadoCompletionConditionTest, Text: strings.Repeat("x", completionConditionMaxRunes+10)},
	}
	common := []string{"## Completion check", "- `W1`: everything committed", "- `S1`: Add the service", "commit all of your work",
		"for each condition id", "cannot run commands", "- `T1`: " + strings.Repeat("x", completionConditionMaxRunes) + "…"}
	for name, tc := range map[string]struct {
		role    string
		enforce bool
		want    string
	}{
		"observe single":      {domain.LadoRoleSingle, false, "it does not hold your work"},
		"enforce single":      {domain.LadoRoleSingle, true, "cannot approve the integration until a check passes"},
		"enforce integration": {domain.LadoRoleIntegration, true, "fix them, commit, push, and report done again"},
		"enforce part":        {domain.LadoRolePart, true, "LADO merges your part only after a check passes, and only the commit that check read"},
		"observe part":        {domain.LadoRolePart, false, "it does not hold your work"},
	} {
		section := completionSection(conditions, tc.role, tc.enforce)
		for _, want := range append(common, tc.want) {
			if !strings.Contains(section, want) {
				t.Errorf("%s: section lacks %q:\n%s", name, want, section)
			}
		}
		if !tc.enforce && strings.Contains(section, "sends you their ids") {
			t.Errorf("%s: an observed worker is told the verdict comes back", name)
		}
	}
	if got := completionSection(nil, domain.LadoRoleSingle, true); got != "" {
		t.Fatalf("section without conditions = %q, want none", got)
	}
}

// A single worker's prompt carries the section under the default observe
// mode and none with the mode off. A part's prompt has none while parts are
// not judged; an integration worker's has the whole plan's conditions.
func TestCompletionPromptFollowsTheSettings(t *testing.T) {
	sf := newStoreFixture(t, nil)
	sf.tick(t, t0)
	prompt := sf.sessions.spawned()[0].Prompt
	for _, want := range []string{"## Completion check", "- `W1`:", "LADO records the judge's verdict for the developer"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("the single worker's prompt under observe lacks %q:\n%s", want, prompt)
		}
	}

	off := newStoreFixture(t, nil)
	if _, err := off.db.SetLadoCompletionSettings(context.Background(), domain.LadoCompletionSettings{Mode: domain.LadoCompletionOff, MaxChecks: 5}, t0.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	off.tick(t, t0)
	if prompt := off.sessions.spawned()[0].Prompt; strings.Contains(prompt, "## Completion check") {
		t.Fatalf("the prompt has a completion section with the mode off:\n%s", prompt)
	}

	pf := newPartsFixture(t)
	pf.tick(t, t0)
	if prompt := pf.sessions.spawned()[0].Prompt; strings.Contains(prompt, "## Completion check") {
		t.Fatalf("a part's prompt has a completion section while parts are not judged:\n%s", prompt)
	}
	plan := planOf(pf.tasks.input)
	integration := pf.svc.completionPrompt(context.Background(), plan, domain.LadoRoleIntegration, "", false)
	for _, want := range []string{"- `S1`: Add the service", "- `S4`: Check everything together", "- `A1`: works", "it does not hold your work"} {
		if !strings.Contains(integration, want) {
			t.Fatalf("the integration section lacks %q:\n%s", want, integration)
		}
	}
	if got := pf.svc.completionPrompt(context.Background(), plan, domain.LadoRoleMerge, "", false); got != "" {
		t.Fatalf("a merge worker's section = %q, want none", got)
	}
	// In enforce, a run in several repositories is only observed.
	pf.setCompletion(t, domain.LadoCompletionEnforce, true, t0)
	if got := pf.svc.completionPrompt(context.Background(), plan, domain.LadoRolePart, "a", true); !strings.Contains(got, "it does not hold your work") {
		t.Fatalf("a multi-repository part's section = %q, want the observe line", got)
	}
}
