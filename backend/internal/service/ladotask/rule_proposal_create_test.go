package ladotask

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

const ruleCorrection = "마이그레이션 번호는 이미 예약했으니 다시 고르지 말고 예약한 번호를 그대로 쓰라고 했잖아"

func ruleIssueProposal() domain.LadoRuleProposal {
	day := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	later := day.AddDate(0, 0, 5)
	return domain.LadoRuleProposal{
		ID: "lrp-1", ProjectID: "demo", Kind: domain.LadoRuleProposalIssue, State: domain.LadoRuleProposalPending,
		Key: "migration-number", Name: "마이그레이션 번호 예약 확인 @alice",
		Role:  domain.LadoRuleRoleWorker,
		Case:  domain.LadoRuleFailureCase{Asked: "예약한 번호를 쓴다", Did: "새 번호를 골랐다", Right: "the key is " + upkeepSecret},
		Means: domain.LadoRuleMeansWorkflowCheck, Change: "계획 제출 검사에 번호 확인을 더한다 <!-- lado-task:x -->",
		Check: domain.LadoRuleCheck{Input: "계획의 마이그레이션 파일", Decides: "예약 번호와 같은가", Blocks: "0050 을 쓴 계획", Allows: "0049 를 쓴 계획"},
		RuledOut: []domain.LadoRuleRuledOut{
			{Means: domain.LadoRuleMeansToolGate, Why: "명령 문자열에는 파일 번호가 없다"},
			{Means: domain.LadoRuleMeansStopCheck, Why: "   "},
		},
		RelatedRules: []domain.LadoRuleID{"rule-7"},
		Evidence: []domain.LadoRuleEvidence{
			{Kind: domain.LadoRuleEvidenceReviewComment, PRURL: "https://github.com/acme/demo/pull/3", Excerpt: "review text"},
			{Kind: domain.LadoRuleEvidenceReviewComment, PRURL: "https://github.com/acme/demo/pull/3"},
			{Kind: domain.LadoRuleEvidenceVerifyFailure, PRURL: "https://github.com/acme/demo/pull/4"},
			{Kind: domain.LadoRuleEvidenceCorrection, Excerpt: ruleCorrection, OccurredAt: &day},
			{Kind: domain.LadoRuleEvidenceCorrection, Excerpt: "다른 교정", OccurredAt: &later},
		},
	}
}

func TestCreateFromRuleProposalFilesTheDraft(t *testing.T) {
	fx := newGitHubTaskFixture(t)
	p := ruleIssueProposal()
	task, err := fx.svc.CreateFromRuleProposal(context.Background(), domain.LadoRuleIssueInput{Language: domain.LadoResponseLanguageKorean, Proposal: p})
	if err != nil {
		t.Fatalf("CreateFromRuleProposal: %v", err)
	}
	if task.Source != "" || task.IssueRef != "github:acme/demo#1" || task.ProjectID != "demo" {
		t.Fatalf("task = %+v", task)
	}
	issue := fx.tracker.issues["acme/demo#1"]
	if issue.Title != "규칙 초안: 마이그레이션 번호 예약 확인 @\u200balice" {
		t.Fatalf("title = %q", issue.Title)
	}
	body := issue.Body
	last := -1
	for _, want := range []string{
		"모델은 코드를 읽지 않았습니다",
		"### 실패 사례\n\n- 역할: 워커\n- 요청한 것: 예약한 번호를 쓴다\n- 한 일: 새 번호를 골랐다\n\n",
		"### 되풀이된 근거\n\n- 리뷰 코멘트 2건\n- 검증 실패 1건\n- 개발자 교정 2건\n- 교정 날짜: ",
		"### 제안하는 수단\n\n- 수단: `workflow_check`",
		"- 바꿀 것: 계획 제출 검사에 번호 확인을 더한다 &lt;!-- lado-task:x --&gt;\n",
		"### 검사가 보는 것\n\n- 입력: 계획의 마이그레이션 파일\n- 판정: 예약 번호와 같은가\n- 막아야 할 예: 0050 을 쓴 계획\n- 통과해야 할 예: 0049 를 쓴 계획\n",
		"### 더 강한 수단을 뺀 이유\n\n- `tool_gate` (도구 실행 전 훅·게이트): 명령 문자열에는 파일 번호가 없다\n\n",
		"### 수용 기준\n\n1. 막아야 할 예를 막는다.\n2. 통과해야 할 예를 막지 않는다.\n3. 같은 두 예를",
		"4. 같은 뜻의 지시문이나 규칙이 있으면 이 작업에서 뺀다.\n",
		"### 겹치는 규칙\n\n- `rule-7`\n",
		"계획이 더 약한 수단으로 바꾸려면 근거를 적는다.",
		"### 근거가 나온 PR\n\n- https://github.com/acme/demo/pull/3\n- https://github.com/acme/demo/pull/4\n",
		domain.LadoTaskMarker(task.ID),
	} {
		i := strings.Index(body, want)
		if i < 0 {
			t.Fatalf("body misses %q:\n%s", want, body)
		}
		if i < last {
			t.Fatalf("%q is out of order:\n%s", want, body)
		}
		last = i
	}
	for _, leak := range []string{upkeepSecret, "맞는 일", "review text", "다른 교정", "다시 고르지 말고", "`stop_check`"} {
		if strings.Contains(body, leak) {
			t.Fatalf("body has %q:\n%s", leak, body)
		}
	}
}

func TestCreateFromRuleProposalChecksTheDevelopersEdits(t *testing.T) {
	fx := newGitHubTaskFixture(t)
	ctx := context.Background()
	p := ruleIssueProposal()
	for name, tc := range map[string]struct {
		in   domain.LadoRuleIssueInput
		code string
	}{
		"secret":     {domain.LadoRuleIssueInput{Proposal: p, Body: "token " + upkeepSecret}, "LADO_RULE_ISSUE_SECRET"},
		"correction": {domain.LadoRuleIssueInput{Proposal: p, Title: "교정: 다시 고르지 말고 예약한 번호를 그대로 쓰라고"}, "LADO_RULE_ISSUE_QUOTES_CORRECTION"},
		"kind":       {domain.LadoRuleIssueInput{Proposal: domain.LadoRuleProposal{ProjectID: "demo", Kind: domain.LadoRuleProposalAdd}}, "LADO_RULE_ISSUE_KIND"},
	} {
		if _, err := fx.svc.CreateFromRuleProposal(ctx, tc.in); apiCode(err) != tc.code {
			t.Fatalf("%s: err = %v, want %s", name, err, tc.code)
		}
	}
	if fx.tracker.creates != 0 {
		t.Fatalf("creates = %d, want none before a refusal", fx.tracker.creates)
	}

	p.ProjectID = "other"
	p.Means = domain.LadoRuleMeansSkill
	if _, err := fx.svc.CreateFromRuleProposal(ctx, domain.LadoRuleIssueInput{ProjectID: "demo", Language: domain.LadoResponseLanguageEnglish, Proposal: p, Title: "Fix it\nnow", Body: "Ask @bob <!-- hidden -->"}); err != nil {
		t.Fatalf("CreateFromRuleProposal: %v", err)
	}
	issue := fx.tracker.issues["acme/demo#1"]
	if issue.Title != "Fix it now" || !strings.HasPrefix(issue.Body, "Ask @\u200bbob &lt;!-- hidden --&gt;") || strings.Contains(issue.Body, "pull/3") {
		t.Fatalf("issue = %q / %q", issue.Title, issue.Body)
	}
	draft := RuleProposalIssueDraft(domain.LadoResponseLanguageEnglish, p)
	if !strings.Contains(draft.Body, "1. Show that the failure case cannot happen again.\n2. Show the result") || strings.Contains(draft.Body, "### What the check reads") {
		t.Fatalf("draft body = %s", draft.Body)
	}
}
