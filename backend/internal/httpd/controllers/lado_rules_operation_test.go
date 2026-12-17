package controllers_test

// Rule operating modes (#124): the operation on rules and their versions,
// its change through PATCH, and what a rule in observe let through.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

func koreanContent(operation domain.LadoRuleOperation) domain.LadoRuleContent {
	return domain.LadoRuleContent{
		Name: "Commit messages in Korean", Category: "git", Instruction: "Write commit messages in Korean.",
		Enforcement: []domain.LadoEnforcement{domain.LadoEnforcementPrompt, domain.LadoEnforcementValidator},
		Operation:   operation,
	}.Normalize()
}

// koreanRuleView is the Korean commits rule in observe, at its second
// version.
func koreanRuleView() ladopolicy.RuleView {
	content := koreanContent(domain.LadoRuleObserve)
	return ladopolicy.RuleView{Rule: domain.LadoRule{
		ID: domain.LadoRuleKoreanCommits, Builtin: true,
		Version: domain.LadoRuleVersion{
			ID: "v-korean-2", RuleID: domain.LadoRuleKoreanCommits, Number: 2, Content: content,
			SHA256: content.SHA256(), Actor: "human", CreatedAt: ladoRuleTime.Add(time.Hour),
		},
		Global:    domain.LadoBindingOn,
		Overrides: []domain.LadoRuleBinding{},
		CreatedAt: ladoRuleTime,
	}, Labels: map[string]string{}, Operation: domain.LadoRuleObserve, ObservedRuns: 3, ObservedHeads: 5}
}

func koreanVersions() []domain.LadoRuleVersion {
	first, second := koreanContent(""), koreanContent(domain.LadoRuleObserve)
	return []domain.LadoRuleVersion{
		{ID: "v-korean-1", RuleID: domain.LadoRuleKoreanCommits, Number: 1, Content: first, SHA256: first.SHA256(), Actor: "lado", CreatedAt: ladoRuleTime},
		{ID: "v-korean-2", RuleID: domain.LadoRuleKoreanCommits, Number: 2, Content: second, SHA256: second.SHA256(), Actor: "human", CreatedAt: ladoRuleTime.Add(time.Hour)},
	}
}

func TestLadoAPI_RulesCarryTheirOperation(t *testing.T) {
	svc := &fakeLadoRuleService{views: []ladopolicy.RuleView{koreanRuleView(), ceilingRuleView(), userRuleView()}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoRules: svc})

	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/rules", "")
	if status != http.StatusOK {
		t.Fatalf("status = %d, body %s", status, body)
	}
	var raw struct {
		Rules []map[string]json.RawMessage `json:"rules"`
	}
	if err := json.Unmarshal(body, &raw); err != nil || len(raw.Rules) != 3 {
		t.Fatalf("rules = %s (%v)", body, err)
	}
	korean := raw.Rules[0]
	if string(korean["operation"]) != `"observe"` || string(korean["observedRuns"]) != "3" || string(korean["observedHeads"]) != "5" {
		t.Fatalf("Korean rule JSON = %s, want observe with 3 runs and 5 heads", body)
	}
	// A protected rule and a prompt rule have no operation, and no
	// observations.
	for _, rule := range raw.Rules[1:] {
		if _, ok := rule["operation"]; ok {
			t.Fatalf("rule %s carries an operation: %s", rule["id"], body)
		}
		// A count of 0 is omitted; a client reads a missing count as 0.
		for _, key := range []string{"observedRuns", "observedHeads"} {
			if got, ok := rule[key]; ok && string(got) != "0" {
				t.Fatalf("rule %s %s = %s, want absent or 0", rule["id"], key, got)
			}
		}
	}

	// The history shows each version's operation: the seed's enforce,
	// then observe.
	svc.views, svc.versions = []ladopolicy.RuleView{koreanRuleView()}, koreanVersions()
	body, status, _ = doRequest(t, srv, "GET", "/api/v1/lado/rules/git.commit.message.korean", "")
	detail := decodeLadoJSON[controllers.LadoRuleDetailResponse](t, body)
	if status != http.StatusOK || detail.Rule.Operation != "observe" || len(detail.Versions) != 2 ||
		detail.Versions[0].Operation != "enforce" || detail.Versions[1].Operation != "observe" {
		t.Fatalf("detail: status %d, %+v", status, detail)
	}
	svc.views, svc.versions = []ladopolicy.RuleView{ceilingRuleView()}, []domain.LadoRuleVersion{ceilingRuleView().Rule.Version}
	body, _, _ = doRequest(t, srv, "GET", "/api/v1/lado/rules/agent.permission.ceiling", "")
	if strings.Contains(string(body), `"operation"`) {
		t.Fatalf("the protected ceiling's history carries an operation: %s", body)
	}
}

func TestLadoAPI_UpdateRuleOperation(t *testing.T) {
	presence := &recordingPresence{}
	svc := &fakeLadoRuleService{result: ladopolicy.ChangeResult{Rule: koreanRuleView(), Impact: sampleImpact(), Applied: true}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoRules: svc, LadoPresence: presence})

	path := "/api/v1/lado/rules/git.commit.message.korean"
	sent := `{"baseVersion":1,"operation":{"mode":"observe"}}`
	body, status := ladoHeaderRequest(t, srv, "PATCH", path, sent, map[string]string{"X-LADO-Presence": "v1.proof-from-the-app"})
	if status != http.StatusOK {
		t.Fatalf("status = %d, body %s", status, body)
	}
	in := svc.gotUpdate
	if in.Operation == nil || *in.Operation != domain.LadoRuleObserve || in.BaseVersion != 1 || in.CeilingMode != nil || in.Paths != nil || in.Name != nil {
		t.Fatalf("service got %+v", in)
	}
	if string(presence.body) != sent || presence.action != domain.LadoPresenceRuleChange || presence.subject != string(domain.LadoRuleKoreanCommits) {
		t.Fatalf("verifier got body %q for %s %s", presence.body, presence.action, presence.subject)
	}
	resp := decodeLadoJSON[controllers.LadoRuleChangeResponse](t, body)
	if !resp.Applied || resp.Rule == nil || resp.Rule.Operation != "observe" || !reflect.DeepEqual(resp.Impact, wantImpact()) {
		t.Fatalf("response = %+v", resp)
	}

	// The service's refusal reaches the caller as it is.
	svc.err = apierr.Invalid(domain.LadoRuleOperationInvalidCode, "Change a rule's operating mode on its own.", map[string]any{"rule": "git.commit.message.korean"})
	body, status, _ = doRequest(t, srv, "PATCH", path, `{"baseVersion":1,"name":"x","operation":{"mode":"enforce"},"dryRun":true}`)
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, domain.LadoRuleOperationInvalidCode)
	if in := svc.gotUpdate; in.Operation == nil || *in.Operation != domain.LadoRuleEnforce || in.Name == nil || !in.DryRun {
		t.Fatalf("service got %+v", in)
	}

	before := svc.calls
	body, status, _ = doRequest(t, srv, "PATCH", path, `{"baseVersion":1,"operation":{"mode":"observe","why":"x"}}`)
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, "INVALID_JSON")
	if svc.calls != before {
		t.Fatalf("the service was called for an operation with an unknown field")
	}
}

func TestLadoAPI_RuleObservations(t *testing.T) {
	at := ladoRuleTime.Add(3 * time.Hour)
	svc := &fakeLadoRuleService{observed: ladopolicy.Observations{Runs: 2, Heads: 3, Outcomes: []domain.LadoRuleOutcome{{
		RuleID: domain.LadoRuleKoreanCommits, RuleVersionID: "v-korean-2", RuleVersion: 2, Operation: domain.LadoRuleObserve,
		TaskID: "lado-task-1", ExecutionSessionID: "mer-7", PRURL: "https://github.com/acme/demo/pull/9", HeadSHA: "abc123",
		ItemKind: domain.LadoVerifyCommitMessages, Outcome: domain.LadoVerifyFail, Code: domain.LadoCodeCommitMessagesFailed,
		Summary: "1 commit is not in Korean", FixRequested: true, CreatedAt: at, UpdatedAt: at.Add(time.Minute),
	}}}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoRules: svc})
	path := "/api/v1/lado/rules/git.commit.message.korean/observations"

	body, status, _ := doRequest(t, srv, "GET", path, "")
	if status != http.StatusOK || svc.gotID != domain.LadoRuleKoreanCommits || svc.gotLimit != 20 {
		t.Fatalf("status = %d, body %s, service got %q limit %d; want the default limit 20", status, body, svc.gotID, svc.gotLimit)
	}
	got := decodeLadoJSON[controllers.LadoRuleObservationsResponse](t, body)
	want := controllers.LadoRuleObservationsResponse{Runs: 2, Heads: 3, Observations: []controllers.LadoRuleObservationResponse{{
		TaskID: "lado-task-1", SessionID: "mer-7", PRURL: "https://github.com/acme/demo/pull/9", HeadSHA: "abc123",
		Kind: "commit_messages", Outcome: "fail", Code: "commit_messages_failed", Summary: "1 commit is not in Korean",
		RuleVersion: 2, CreatedAt: at,
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("response = %+v, want %+v", got, want)
	}
	// The wire names the app reads.
	for _, key := range []string{`"runs":2`, `"heads":3`, `"taskId"`, `"sessionId"`, `"prUrl"`, `"headSha"`, `"kind"`, `"outcome"`, `"code"`, `"summary"`, `"ruleVersion":2`, `"createdAt"`} {
		if !strings.Contains(string(body), key) {
			t.Fatalf("response JSON lacks %s: %s", key, body)
		}
	}

	if _, status, _ = doRequest(t, srv, "GET", path+"?limit=100", ""); status != http.StatusOK || svc.gotLimit != 100 {
		t.Fatalf("limit=100: status %d, service got limit %d", status, svc.gotLimit)
	}
	before := svc.calls
	for _, limit := range []string{"0", "101", "abc", "-1"} {
		body, status, _ := doRequest(t, srv, "GET", path+"?limit="+limit, "")
		wantLadoErrorCode(t, body, status, http.StatusBadRequest, "INVALID_QUERY")
	}
	if svc.calls != before {
		t.Fatalf("the service was called for a bad limit")
	}

	// No observations is an empty list, never null.
	svc.observed = ladopolicy.Observations{}
	body, _, _ = doRequest(t, srv, "GET", path, "")
	if !strings.Contains(string(body), `"observations":[]`) {
		t.Fatalf("empty observations JSON = %s, want []", body)
	}
}

// The operating mode change and the observations through the real presence
// check and the real rule service.
func TestLadoAPI_OperationChangeEndToEnd(t *testing.T) {
	ctx := context.Background()
	store := sqlitetest.MustOpen(t)
	rules := ladopolicy.New(ladopolicy.Deps{Store: store, Projects: store, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err := rules.EnsureBuiltins(ctx); err != nil {
		t.Fatalf("EnsureBuiltins: %v", err)
	}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoRules: rules, LadoPresence: presenceVerifier()})
	path := "/api/v1/lado/rules/" + string(domain.LadoRuleKoreanCommits)
	change := `{"baseVersion":1,"operation":{"mode":"observe"}}`

	body, status, _ := doRequest(t, srv, "PATCH", path, change)
	wantLadoErrorCode(t, body, status, http.StatusForbidden, "LADO_PRESENCE_REQUIRED")

	body, status, _ = doRequest(t, srv, "PATCH", "/api/v1/lado/rules/"+string(domain.LadoRulePlanApproval), `{"baseVersion":1,"operation":{"mode":"observe"}}`)
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, domain.LadoRuleOperationInvalidCode)

	body, status = signedRequest(t, srv, "PATCH", path, change, change)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body %s", status, body)
	}
	resp := decodeLadoJSON[controllers.LadoRuleChangeResponse](t, body)
	if !resp.Applied || resp.Rule == nil || resp.Rule.Version != 2 || resp.Rule.Operation != "observe" {
		t.Fatalf("response = %+v, want version 2 in observe", resp)
	}
	rule, ok, err := store.LadoRule(ctx, domain.LadoRuleKoreanCommits)
	if err != nil || !ok || rule.Version.Number != 2 || rule.Version.Content.Operation != domain.LadoRuleObserve || rule.Version.Actor != "human" {
		t.Fatalf("stored rule = %+v (%v, %v), want version 2 in observe by human", rule.Version, ok, err)
	}

	// Nothing observed yet; a protected rule observes nothing; an unknown
	// rule is not found.
	body, status, _ = doRequest(t, srv, "GET", path+"/observations?limit=5", "")
	if status != http.StatusOK || !strings.Contains(string(body), `"runs":0`) || !strings.Contains(string(body), `"observations":[]`) {
		t.Fatalf("observations: status %d, body %s", status, body)
	}
	body, status, _ = doRequest(t, srv, "GET", "/api/v1/lado/rules/"+string(domain.LadoRulePlanApproval)+"/observations", "")
	if status != http.StatusOK || !strings.Contains(string(body), `"observations":[]`) {
		t.Fatalf("protected rule observations: status %d, body %s", status, body)
	}
	body, status, _ = doRequest(t, srv, "GET", "/api/v1/lado/rules/lado-rule-missing/observations", "")
	wantLadoErrorCode(t, body, status, http.StatusNotFound, "LADO_RULE_NOT_FOUND")
}
