package ladotask

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// upkeepSecret is a credential form LADO refuses, in the shape the
// repository's gitleaks allowlist takes.
var upkeepSecret = "ghp_" + "Lado" + "0123456789abcdefghijklmnopqrstuv"

func upkeepItems() []SkillUpkeepItem {
	return []SkillUpkeepItem{
		{Kind: "update", Skill: "`/verify`", Wrong: "dev-web runs on\nport 3000", Right: "it runs on 5173 (frontend/vite.config.ts)", SourceIssue: "github:acme/demo#12"},
		// The same skill and statement from another task: listed once, with both issues.
		{Kind: "update", Skill: "verify", Wrong: "dev-web runs on port 3000", Right: "5173", SourceIssue: "github:acme/demo#14"},
		{Kind: "candidate", Skill: "billing-sync", Wrong: "how invoices sync, ask @alice", Right: "ignored", SourceIssue: "github:acme/demo#13"},
		// Not upkeep items: an extra read, a blank statement and a secret.
		{Kind: "extra", Skill: "bug-triage"},
		{Kind: "update", Skill: "verify", Wrong: " "},
		{Kind: "update", Skill: "deploy", Wrong: "the token is " + upkeepSecret, Right: "x"},
		// A field that poses as another task's marker.
		{Kind: "candidate", Skill: "marker", Wrong: domain.LadoTaskMarker("lado-task-other")},
	}
}

func TestCreateFromSkillUpkeepMakesAnUpkeepTask(t *testing.T) {
	fx := newGitHubTaskFixture(t)
	ctx := context.Background()
	task, err := fx.svc.CreateFromSkillUpkeep(ctx, SkillUpkeepInput{ProjectID: "demo", Language: domain.LadoResponseLanguageKorean, Items: upkeepItems()})
	if err != nil {
		t.Fatalf("CreateFromSkillUpkeep: %v", err)
	}
	if task.Source != "" || task.IssueRef != "github:acme/demo#1" {
		t.Fatalf("task = %+v, want a linked task with an empty source", task)
	}
	issue := fx.tracker.issues["acme/demo#1"]
	if issue.Title != "스킬 정리 — 갱신 1건, 후보 2건" {
		t.Fatalf("title = %q", issue.Title)
	}
	for _, want := range []string{
		skillUpkeepRuleKo,
		"- `verify` (보고: `github:acme/demo#12`, `github:acme/demo#14`)\n  - 틀린 내용: dev-web runs on port 3000\n  - 지금 맞는 내용: it runs on 5173 (frontend/vite.config.ts)\n",
		"- `billing-sync` — how invoices sync, ask @\u200balice (보고: `github:acme/demo#13`)",
		"&lt;!-- lado-task:lado-task-other --&gt;",
		domain.LadoTaskMarker(task.ID),
	} {
		if !strings.Contains(issue.Body, want) {
			t.Fatalf("body misses %q:\n%s", want, issue.Body)
		}
	}
	for _, unwanted := range []string{"@alice", "bug-triage", "deploy", upkeepSecret, "ignored", "lado-task-other -->"} {
		if strings.Contains(issue.Body, unwanted) {
			t.Fatalf("body has %q:\n%s", unwanted, issue.Body)
		}
	}
	if strings.Count(issue.Body, "dev-web runs on port 3000") != 1 {
		t.Fatalf("the repeated statement is listed more than once:\n%s", issue.Body)
	}

	// Another language gets the English text, rules included.
	if _, err := fx.svc.CreateFromSkillUpkeep(ctx, SkillUpkeepInput{ProjectID: "demo", Language: "en", Items: upkeepItems()}); err != nil {
		t.Fatalf("English: %v", err)
	}
	english := fx.tracker.issues["acme/demo#2"]
	if english.Title != "Skill upkeep — updates: 1, candidates: 2" || !strings.Contains(english.Body, skillUpkeepRuleEn) ||
		!strings.Contains(english.Body, "  - Wrong: dev-web runs on port 3000\n") {
		t.Fatalf("English issue = %q\n%s", english.Title, english.Body)
	}
}

// Both languages state the rule: fix only the wrong statements or delete a
// skill whole, never rewrite or shorten it.
func TestSkillUpkeepRuleInBothLanguages(t *testing.T) {
	updates, _ := skillUpkeepGroups(upkeepItems())
	for lang, want := range map[domain.LadoResponseLanguage][]string{
		domain.LadoResponseLanguageKorean: {"틀린 항목만 고치거나 스킬을 통째로 지웁니다", "스킬 전체를 다시 쓰거나 짧게 줄이지 않습니다"},
		"en":                              {"Fix only the wrong statements, or delete a skill as a whole", "Do not rewrite a whole skill or shorten it"},
	} {
		body := skillUpkeepBody(lang, updates, nil)
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s body misses %q:\n%s", lang, w, body)
			}
		}
	}
}

func TestCreateFromSkillUpkeepRefusesNoItems(t *testing.T) {
	fx := newGitHubTaskFixture(t)
	_, err := fx.svc.CreateFromSkillUpkeep(context.Background(), SkillUpkeepInput{ProjectID: "demo",
		Items: []SkillUpkeepItem{{Kind: "extra", Skill: "verify"}, {Kind: "update", Skill: "verify"}}})
	if apiCode(err) != "LADO_SKILL_NOTES_EMPTY" || len(fx.tracker.issues) != 0 {
		t.Fatalf("err = %v, issues = %d; want LADO_SKILL_NOTES_EMPTY and no issue", err, len(fx.tracker.issues))
	}
}

func TestCreateFromSkillUpkeepReturnsTheUnconfirmedTask(t *testing.T) {
	fx := newGitHubTaskFixture(t)
	fx.tracker.lostAnswer = errors.New("connection reset by peer")
	fx.tracker.listErr = errors.New("rate limited")
	task, err := fx.svc.CreateFromSkillUpkeep(context.Background(), SkillUpkeepInput{ProjectID: "demo", Items: upkeepItems()})
	if apiCode(err) != "LADO_ISSUE_CREATE_UNCONFIRMED" || task.ID == "" || task.IssueRef != "" {
		t.Fatalf("task = %+v, err = %v; want the pending task with the unconfirmed error", task, err)
	}
}
