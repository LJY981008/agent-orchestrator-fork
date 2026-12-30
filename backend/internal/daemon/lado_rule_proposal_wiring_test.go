package daemon

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladolanguage"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoproposal"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// ladoProposalRunner is the agent of the rule proposal E2E: per project, the
// draft call answers with draft and every critique call with verdict.
type ladoProposalRunner struct {
	mu      sync.Mutex
	calls   map[domain.ProjectID]int
	drafts  map[domain.ProjectID]string
	verdict map[domain.ProjectID]string
}

func (r *ladoProposalRunner) RunLadoBackgroundTask(_ context.Context, _ domain.AgentHarness, _ string, projectID domain.ProjectID, _, _ string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls[projectID]++
	// Each project has one run that calls the agent: its first call drafts.
	if r.calls[projectID] == 1 {
		draft, ok := r.drafts[projectID]
		if !ok {
			return "", fmt.Errorf("no draft scripted for %s", projectID)
		}
		return draft, nil
	}
	return fmt.Sprintf(`{"verdicts":[{"key":"repeat-review","verdict":%q,"reason":"checked"}]}`, r.verdict[projectID]), nil
}

func (r *ladoProposalRunner) callsOf(projectID domain.ProjectID) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls[projectID]
}

// ladoProposalStageAgents runs every stage on Claude Code.
type ladoProposalStageAgents struct{}

func (ladoProposalStageAgents) StageAgent(context.Context, domain.ProjectID, domain.LadoStage) (domain.AgentHarness, ports.AgentConfig, error) {
	return domain.HarnessClaudeCode, ports.AgentConfig{Model: "plan-model"}, nil
}

type ladoProposalE2E struct {
	t       *testing.T
	store   *sqlite.Store
	raw     *sql.DB
	runner  *ladoProposalRunner
	svc     *ladoproposal.Service
	api     *httptest.Server
	session map[domain.ProjectID]domain.SessionID
	now     time.Time
}

func newLadoProposalE2E(t *testing.T) *ladoProposalE2E {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	dir := t.TempDir()
	store := sqlitetest.MustOpenAt(t, dir)
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	rules := ladopolicy.New(ladopolicy.Deps{Store: store, Projects: store, Log: log})
	runner := &ladoProposalRunner{calls: map[domain.ProjectID]int{}, drafts: map[domain.ProjectID]string{}, verdict: map[domain.ProjectID]string{}}
	svc := wireLadoRuleProposals(store, rules, runner, ladoProposalStageAgents{}, nil, ladolanguage.File{}, log)
	svc.Start(ctx)
	api := httptest.NewServer(httpd.NewRouterWithControl(config.Config{}, log, nil, httpd.APIDeps{LadoRuleProposals: svc, LadoRules: rules}, httpd.ControlDeps{}))
	t.Cleanup(func() {
		api.Close()
		cancel()
		svc.Wait()
		_ = raw.Close()
	})
	return &ladoProposalE2E{t: t, store: store, raw: raw, runner: runner, svc: svc, api: api, session: map[domain.ProjectID]domain.SessionID{}, now: time.Now().UTC()}
}

func (f *ladoProposalE2E) exec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.raw.Exec(query, args...); err != nil {
		f.t.Fatalf("%s: %v", query, err)
	}
}

// project registers a project with a worker session its PRs belong to.
func (f *ladoProposalE2E) project(id domain.ProjectID) {
	f.t.Helper()
	ctx := context.Background()
	if err := f.store.UpsertProject(ctx, domain.ProjectRecord{ID: string(id), Path: f.t.TempDir(), RegisteredAt: f.now}); err != nil {
		f.t.Fatal(err)
	}
	session, err := f.store.CreateSession(ctx, domain.SessionRecord{
		ProjectID: id, Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, Mode: domain.SessionModeChat, CreatedAt: f.now, UpdatedAt: f.now,
	})
	if err != nil {
		f.t.Fatal(err)
	}
	f.session[id] = session.ID
}

// prOf seeds a PR of a LADO task that LADO verified an hour ago: the task,
// one execution of it and a passing verification of the PR.
func (f *ladoProposalE2E) prOf(project domain.ProjectID, task, execution, prURL string) {
	f.t.Helper()
	f.exec(`INSERT OR IGNORE INTO lado_tasks (id, project_id, issue_repo, created_at, updated_at) VALUES (?, ?, 'github:acme/back', ?, ?)`, task, project, f.now, f.now)
	f.exec(`INSERT INTO lado_executions (session_id, task_id, queue_entry_id, plan_revision_id, plan_approval_id, policy_snapshot_id, attempt, started_at)
		VALUES (?, ?, ?, 'rev', 'approval', 'snapshot', 1, ?)`, execution, task, "entry-"+execution, f.now)
	f.exec(`INSERT INTO lado_verifications (execution_session_id, head_sha, pr_url, outcome, content_json, sha256, computed_at)
		VALUES (?, ?, ?, 'pass', '{}', ?, ?)`, execution, strings.Repeat("a", 40), prURL, strings.Repeat("b", 64), f.now.Add(-time.Hour))
	f.exec(`INSERT INTO pr (url, session_id, updated_at) VALUES (?, ?, ?)`, prURL, f.session[project], f.now)
}

// thread observes one review thread on a PR as the SCM observer stores it:
// the reviewer's inline comment at the provider's time, the worker's reply
// whose GitHub node id sorts before it, and a bot's comment on the same line.
func (f *ladoProposalE2E) thread(prURL, n string) {
	f.t.Helper()
	at := f.now.Add(-3 * time.Hour)
	for _, c := range []domain.PullRequestComment{
		{ID: "PRRC_kwDOzz" + n, ThreadID: "PRRT_" + n, Author: "dev", File: "internal/x.go", Line: 12, Body: "Wrap the returned error with internal/errors.", URL: prURL + "#discussion_r" + n, CreatedAt: at},
		{ID: "PRRC_kwDOaa" + n, ThreadID: "PRRT_" + n, Author: "worker", File: "internal/x.go", Line: 12, Body: "Done.", URL: prURL + "#discussion_s" + n, CreatedAt: at.Add(time.Minute)},
		{ID: "PRRC_kwDObot" + n, ThreadID: "PRRT_bot" + n, Author: "lint-bot", File: "internal/x.go", Line: 12, Body: "Wrap the returned error with internal/errors.", URL: prURL + "#discussion_b" + n, CreatedAt: at, IsBot: true},
	} {
		if err := f.store.UpsertPRReviewComment(context.Background(), prURL, c); err != nil {
			f.t.Fatal(err)
		}
	}
}

// draftCiting scripts the project's draft: one candidate citing the first
// comments of the threads on the given PRs.
func (f *ladoProposalE2E) draftCiting(project domain.ProjectID, verdict string, prs map[string]string) {
	f.t.Helper()
	var signals []string
	for prURL, n := range prs {
		signals = append(signals, domain.LadoRuleReviewSignalKey(prURL, "PRRC_kwDOzz"+n))
	}
	var ruledOut []domain.LadoRuleRuledOut
	for _, means := range domain.LadoRuleMeansInstruction.Stronger() {
		ruledOut = append(ruledOut, domain.LadoRuleRuledOut{Means: means, Why: "no tool or check sees how an error is wrapped"})
	}
	draft, err := json.Marshal(map[string]any{
		"candidates": []domain.LadoRuleCandidate{{
			Key: "repeat-review", Name: "Wrap returned errors", Category: "errors",
			Instruction: "Wrap every returned error with internal/errors and its context.",
			Rationale:   "Two tasks were told the same.", Signals: signals,
			Role: domain.LadoRuleRoleWorker, Means: domain.LadoRuleMeansInstruction, RuledOut: ruledOut,
			Case: domain.LadoRuleFailureCase{Asked: "return errors with their context", Did: "returned bare errors", Right: "wrap them with internal/errors"},
		}},
		"hits": []any{},
	})
	if err != nil {
		f.t.Fatal(err)
	}
	f.runner.mu.Lock()
	f.runner.drafts[project] = "```json\n" + string(draft) + "\n```"
	f.runner.verdict[project] = verdict
	f.runner.mu.Unlock()
}

func (f *ladoProposalE2E) call(method, path, body string, status int) map[string]any {
	f.t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, f.api.URL+path, strings.NewReader(body))
	if err != nil {
		f.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	text, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != status {
		f.t.Fatalf("%s %s = %d %s, want %d", method, path, resp.StatusCode, text, status)
	}
	var out map[string]any
	if err := json.Unmarshal(text, &out); err != nil {
		f.t.Fatalf("%s %s: %v: %s", method, path, err, text)
	}
	return out
}

// runByHand starts a run over the API and returns it once it ended.
func (f *ladoProposalE2E) runByHand(project domain.ProjectID) map[string]any {
	f.t.Helper()
	started := f.call(http.MethodPost, "/api/v1/lado/rule-proposals/runs", fmt.Sprintf(`{"projectId":%q}`, project), http.StatusAccepted)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		runs, _ := f.call(http.MethodGet, "/api/v1/lado/rule-proposals/runs?projectId="+string(project), "", http.StatusOK)["runs"].([]any)
		for _, r := range runs {
			run := r.(map[string]any)
			if run["id"] == started["id"] && run["state"] != "running" {
				return run
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	f.t.Fatalf("run %v of %s did not end", started["id"], project)
	return nil
}

func (f *ladoProposalE2E) proposals(project domain.ProjectID) []any {
	f.t.Helper()
	list, _ := f.call(http.MethodGet, "/api/v1/lado/rule-proposals?projectId="+string(project), "", http.StatusOK)["proposals"].([]any)
	return list
}

// TestLadoRuleProposalWiredEndToEnd runs the wired proposal service over a
// real store and the API: a review comment repeated in two tasks becomes one
// proposal that approving turns into a rule, while one in a single PR or in
// two PRs of one task asks the agent nothing.
func TestLadoRuleProposalWiredEndToEnd(t *testing.T) {
	f := newLadoProposalE2E(t)
	const (
		a1, a2 = "https://github.com/acme/back/pull/1", "https://github.com/acme/back/pull/2"
		b1     = "https://github.com/acme/back/pull/11"
		cBack  = "https://github.com/acme/back/pull/21"
		cFront = "https://github.com/acme/front/pull/21"
		d1, d2 = "https://github.com/acme/back/pull/31", "https://github.com/acme/back/pull/32"
	)
	for _, p := range []domain.ProjectID{"pa", "pb", "pc", "pd"} {
		f.project(p)
	}
	// (a) the same comment in the PRs of two tasks.
	f.prOf("pa", "task-a1", "exec-a1", a1)
	f.prOf("pa", "task-a2", "exec-a2", a2)
	f.thread(a1, "1")
	f.thread(a2, "2")
	// (b) the comment in one PR only.
	f.prOf("pb", "task-b1", "exec-b1", b1)
	f.thread(b1, "11")
	// (c) the comment in two PRs of one task (a multi-repository task).
	f.prOf("pc", "task-c", "exec-c1", cBack)
	f.prOf("pc", "task-c", "exec-c2", cFront)
	f.thread(cBack, "21")
	f.thread(cFront, "22")
	// (d) the comment in two tasks, but the critiques refute the draft.
	f.prOf("pd", "task-d1", "exec-d1", d1)
	f.prOf("pd", "task-d2", "exec-d2", d2)
	f.thread(d1, "31")
	f.thread(d2, "32")

	f.draftCiting("pa", "hold", map[string]string{a1: "1", a2: "2"})
	run := f.runByHand("pa")
	if run["state"] != "done" || run["proposed"] != float64(1) || run["calls"] != float64(5) {
		t.Fatalf("(a) run = %v, want done with one proposal in 5 calls", run)
	}
	list := f.proposals("pa")
	if len(list) != 1 {
		t.Fatalf("(a) proposals = %v, want 1", list)
	}
	proposal := list[0].(map[string]any)
	evidence := fmt.Sprint(proposal["evidence"])
	if proposal["state"] != "pending" || !strings.Contains(evidence, a1) || !strings.Contains(evidence, a2) ||
		strings.Contains(evidence, "PRRC_kwDOaa") || proposal["impactProject"] == nil || proposal["impactGlobal"] == nil {
		t.Fatalf("(a) proposal = %v", proposal)
	}

	for _, p := range []domain.ProjectID{"pb", "pc"} {
		run := f.runByHand(p)
		if run["state"] != "nothing_to_do" || run["reason"] != domain.LadoRuleRunReasonTooFewPRs || f.runner.callsOf(p) != 0 {
			t.Fatalf("(%s) run = %v, runner calls %d; want too_few_prs and none", p, run, f.runner.callsOf(p))
		}
		if list := f.proposals(p); len(list) != 0 {
			t.Fatalf("(%s) proposals = %v, want none", p, list)
		}
	}

	f.draftCiting("pd", "refute", map[string]string{d1: "31", d2: "32"})
	run = f.runByHand("pd")
	if run["state"] != "done" || run["proposed"] != float64(0) || len(run["refuted"].([]any)) != 1 {
		t.Fatalf("(d) run = %v, want done with the draft refuted", run)
	}
	calls := f.runner.callsOf("pd")
	// The observer stores the same threads again.
	f.thread(d1, "31")
	f.thread(d2, "32")
	scheduled, err := f.svc.RunOnce(context.Background(), "pd", domain.LadoRuleRunSchedule)
	if err != nil {
		t.Fatal(err)
	}
	if scheduled.State != domain.LadoRuleRunNothingToDo || scheduled.Reason != domain.LadoRuleRunReasonNoNewSignals || f.runner.callsOf("pd") != calls {
		t.Fatalf("(d) scheduled run = %+v, runner calls %d → %d; want no_new_signals and none", scheduled, calls, f.runner.callsOf("pd"))
	}

	// (e) approving (a)'s proposal makes the rule.
	approved := f.call(http.MethodPost, "/api/v1/lado/rule-proposals/"+proposal["id"].(string)+"/approve", `{"name":"Wrap every returned error"}`, http.StatusOK)
	ruleID, _ := approved["ruleId"].(string)
	if approved["state"] != "approved" || ruleID != string(domain.LadoRuleProposalRuleID(domain.LadoRuleProposalID(proposal["id"].(string)))) {
		t.Fatalf("(e) approved = %v", approved)
	}
	rules, _ := f.call(http.MethodGet, "/api/v1/lado/rules", "", http.StatusOK)["rules"].([]any)
	var found map[string]any
	for _, r := range rules {
		if rule := r.(map[string]any); rule["id"] == ruleID {
			found = rule
		}
	}
	if found == nil || found["name"] != "Wrap every returned error" {
		t.Fatalf("(e) rules = %v, want %s named as approved", rules, ruleID)
	}
	f.call(http.MethodPost, "/api/v1/lado/rule-proposals/"+proposal["id"].(string)+"/reject", `{"reason":"late"}`, http.StatusConflict)
}
