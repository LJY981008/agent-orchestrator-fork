package ladotask

import (
	"context"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

const browserTestSkill = "/home/u/.ao/data/lado/skills/lado-browser/SKILL.md"

// browserRoles records one session of every LADO role in the project "lado"
// and returns their ids with whether the browser is on for them.
func browserRoles(store languageStore) map[domain.SessionID]bool {
	const entry = domain.LadoQueueEntryID("lado-queue-1")
	roles := map[domain.SessionID]struct {
		clientRequestID string
		on              bool
	}{
		"single":        {"lado:lado-queue-1/1", true},
		"part":          {domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRolePart, Part: "scm", Attempt: 1}), true},
		"integration":   {domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRoleIntegration, Attempt: 1}), true},
		"merge":         {domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRoleMerge, Part: "scm", Attempt: 1}), false},
		"resolve":       {domain.LadoResolveClientRequestID(entry, 1), false},
		"designer":      {domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleDesigner, 1), false},
		"critic":        {domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleCritic, 1), false},
		"gardener":      {domain.LadoGardenerClientRequestID("lado", "run-1", 1), false},
		"judge":         {domain.LadoJudgeClientRequestID("check-1", 1), false},
		"part-reviewer": {domain.LadoPartReviewerClientRequestID("review-1"), false},
		"automation":    {"automation-run-1", false},
		"plain-worker":  {"ao-spawn-1", false},
	}
	out := map[domain.SessionID]bool{}
	for id, role := range roles {
		store.sessions[id] = domain.SessionRecord{ID: id, ProjectID: "lado", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, ClientRequestID: role.clientRequestID}
		if role.on {
			store.policies[role.clientRequestID] = domain.LadoEntryPolicy{Ceiling: domain.PermissionModeDefault, Prompt: languageRulesText}
		}
		out[id] = role.on
	}
	return out
}

// Single, part and integration workers get the browser section with the
// skill's path and the sandboxed Codex sentence; no other LADO role does,
// nor any session of a source without the skill.
func TestBrowserSectionReachesOnlyExecutionWorkers(t *testing.T) {
	ctx := context.Background()
	store := newLanguageStore(domain.HarnessClaudeCode)
	roles := browserRoles(store)
	source := PromptSource{Settings: store, Sessions: store, Policies: store, BrowserSkill: browserTestSkill}
	for id, on := range roles {
		t.Run(string(id), func(t *testing.T) {
			section := source.BrowserSection(ctx, domain.KindWorker, id)
			if (section != "") != on {
				t.Fatalf("browser section present = %v, want %v:\n%s", section != "", on, section)
			}
			if !on {
				return
			}
			for _, want := range []string{
				browserSectionHeading, browserTestSkill, "ao lado browser open", "ao lado browser snapshot",
				"--filename <artifact dir>/lado/verify/", "ao artifact add", "console error", "ao lado browser close",
				"not the developer's Chrome and not Claude in Chrome", BrowserSandboxSentence, "`status: none`",
			} {
				if !strings.Contains(section, want) {
					t.Fatalf("browser section lacks %q:\n%s", want, section)
				}
			}
			if lines := strings.Count(section, "\n") + 1; lines < 6 || lines > 9 {
				t.Fatalf("browser section has %d lines, want 6 to 9:\n%s", lines, section)
			}
			if (PromptSource{Settings: store, Sessions: store, Policies: store}).BrowserSection(ctx, domain.KindWorker, id) != "" {
				t.Fatal("a source without the skill path gave a browser section")
			}
		})
	}
	if got := source.BrowserSection(ctx, domain.KindOrchestrator, "lado-orchestrator"); got != "" {
		t.Fatalf("an orchestrator got a browser section:\n%s", got)
	}
	if got := source.BrowserSection(ctx, domain.KindWorker, "missing"); got != "" {
		t.Fatalf("a missing session got a browser section:\n%s", got)
	}
}

// In Standing the browser section comes after the worker's rules and before
// the response language; plan workers and orchestrators get none.
func TestStandingPlacesTheBrowserSection(t *testing.T) {
	ctx := context.Background()
	store := newLanguageStore(domain.HarnessClaudeCode)
	browserRoles(store)
	source := PromptSource{Settings: store, Sessions: store, Policies: store, BrowserSkill: browserTestSkill,
		Language: &fakeLanguage{lang: domain.LadoResponseLanguageKorean}}
	for _, tc := range []struct {
		id   domain.SessionID
		kind domain.SessionKind
		want bool
	}{
		{"single", domain.KindWorker, true},
		{"part", domain.KindWorker, true},
		{"integration", domain.KindWorker, true},
		{"designer", domain.KindWorker, false},
		{"critic", domain.KindWorker, false},
		{"lado-orchestrator", domain.KindOrchestrator, false},
	} {
		t.Run(string(tc.id), func(t *testing.T) {
			standing, err := source.Standing(ctx, tc.kind, "lado", tc.id, domain.HarnessClaudeCode)
			if err != nil {
				t.Fatal(err)
			}
			at := strings.Index(standing.Text, browserSectionHeading)
			if (at >= 0) != tc.want {
				t.Fatalf("browser section present = %v, want %v:\n%s", at >= 0, tc.want, standing.Text)
			}
			if !tc.want {
				return
			}
			rules, language := strings.Index(standing.Text, languageRulesText), strings.Index(standing.Text, responseLanguageHeading)
			if rules < 0 || language < 0 || !(rules < at && at < language) {
				t.Fatalf("browser section at %d, rules at %d, language at %d:\n%s", at, rules, language, standing.Text)
			}
		})
	}
}
