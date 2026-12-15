package controllers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
)

var ladoRuleProposalTime = time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)

// fakeLadoRuleProposals is a LadoRuleProposalService that answers what it
// holds, records what it was given, and fails with err.
type fakeLadoRuleProposals struct {
	settings domain.LadoRuleProposalSettings
	views    []domain.LadoRuleProposalView
	runs     []domain.LadoRuleProposalRun
	err      error
	calls    int

	gotSettings domain.LadoRuleProposalSettings
	gotFilter   domain.LadoRuleProposalFilter
	gotProject  domain.ProjectID
	gotID       domain.LadoRuleProposalID
	gotApproval domain.LadoRuleProposalApproval
	gotReason   string
}

var _ controllers.LadoRuleProposalService = (*fakeLadoRuleProposals)(nil)

func (f *fakeLadoRuleProposals) Settings(context.Context) (domain.LadoRuleProposalSettings, error) {
	f.calls++
	if f.err != nil {
		return domain.LadoRuleProposalSettings{}, f.err
	}
	if f.settings.IntervalHours == 0 {
		return domain.DefaultLadoRuleProposalSettings(), nil
	}
	return f.settings, nil
}

func (f *fakeLadoRuleProposals) SetSettings(_ context.Context, s domain.LadoRuleProposalSettings) (domain.LadoRuleProposalSettings, error) {
	f.calls++
	f.gotSettings = s
	if f.err != nil {
		return domain.LadoRuleProposalSettings{}, f.err
	}
	if s.Enabled {
		at := ladoRuleProposalTime
		s.EnabledAt = &at
	}
	f.settings = s
	return s, nil
}

func (f *fakeLadoRuleProposals) List(_ context.Context, filter domain.LadoRuleProposalFilter) ([]domain.LadoRuleProposalView, error) {
	f.calls++
	f.gotFilter = filter
	return f.views, f.err
}

func (f *fakeLadoRuleProposals) Runs(_ context.Context, project domain.ProjectID) ([]domain.LadoRuleProposalRun, error) {
	f.calls++
	f.gotProject = project
	return f.runs, f.err
}

func (f *fakeLadoRuleProposals) RequestRun(_ context.Context, project domain.ProjectID) (domain.LadoRuleProposalRun, error) {
	f.calls++
	f.gotProject = project
	if f.err != nil {
		return domain.LadoRuleProposalRun{}, f.err
	}
	return domain.LadoRuleProposalRun{
		ID: "run-1", ProjectID: project, Trigger: domain.LadoRuleRunManual, State: domain.LadoRuleRunRunning,
		Refuted: []domain.LadoRuleRefutedCandidate{}, StartedAt: ladoRuleProposalTime,
	}, nil
}

func (f *fakeLadoRuleProposals) Approve(_ context.Context, id domain.LadoRuleProposalID, approval domain.LadoRuleProposalApproval) (domain.LadoRuleProposal, error) {
	f.calls++
	f.gotID, f.gotApproval = id, approval
	if f.err != nil {
		return domain.LadoRuleProposal{}, f.err
	}
	p := ladoRuleProposalFixture()
	p.ID, p.State, p.RuleID = id, domain.LadoRuleProposalApproved, domain.LadoRuleProposalRuleID(id)
	if approval.Name != nil {
		p.Name = *approval.Name
	}
	at := ladoRuleProposalTime.Add(time.Hour)
	p.DecidedAt, p.DecidedActor = &at, "developer"
	return p, nil
}

func (f *fakeLadoRuleProposals) Reject(_ context.Context, id domain.LadoRuleProposalID, reason string) (domain.LadoRuleProposal, error) {
	f.calls++
	f.gotID, f.gotReason = id, reason
	if f.err != nil {
		return domain.LadoRuleProposal{}, f.err
	}
	p := ladoRuleProposalFixture()
	p.ID, p.State, p.DecisionReason = id, domain.LadoRuleProposalRejected, reason
	return p, nil
}

func ladoRuleProposalFixture() domain.LadoRuleProposal {
	return domain.LadoRuleProposal{
		ID: "prop-1", ProjectID: "mer", Kind: domain.LadoRuleProposalAdd, State: domain.LadoRuleProposalPending,
		Key: "close-files", Scope: domain.LadoScopeProject, ScopeID: "mer", Name: "Close files",
		Category: "resources", Instruction: "Close every file you open.", Enforcement: domain.LadoEnforcementPrompt,
		Evidence: []domain.LadoRuleEvidence{
			{Kind: domain.LadoRuleEvidenceReviewComment, SignalKey: "review:https://github.com/acme/mer/pull/1#c1", TaskID: "t1",
				PRURL: "https://github.com/acme/mer/pull/1", URL: "https://github.com/acme/mer/pull/1#discussion_r1",
				File: "main.go", Line: 12, Excerpt: "This leaks the file."},
			{Kind: domain.LadoRuleEvidenceVerifyFailure, SignalKey: "verify:https://github.com/acme/mer/pull/2:commands:test", TaskID: "t2",
				PRURL: "https://github.com/acme/mer/pull/2", VerifyKind: domain.LadoVerifyCommands, VerifyName: "test", Excerpt: "exit 1"},
		},
		Critiques: []domain.LadoRuleCritique{
			{Lens: domain.LadoRuleLensPrevents, Verdict: domain.LadoRuleVerdictHold, Reason: "both leaks"},
			{Lens: domain.LadoRuleLensFalsePositive, Verdict: domain.LadoRuleVerdictHold, Reason: "narrow"},
			{Lens: domain.LadoRuleLensCheckable, Verdict: domain.LadoRuleVerdictHold, Reason: "diff shows Close"},
		},
		RelatedRules: []domain.LadoRuleID{"lado-rule-tests"},
		RunID:        "run-0",
		CreatedAt:    ladoRuleProposalTime,
	}
}

func TestLadoAPI_RuleProposalRoutesAnswerNotImplementedWithoutAService(t *testing.T) {
	srv := newLadoTestServer(t, httpd.APIDeps{})
	for _, route := range []struct{ method, path, body string }{
		{"GET", "/api/v1/lado/rule-proposals/settings", ""},
		{"PUT", "/api/v1/lado/rule-proposals/settings", `{}`},
		{"GET", "/api/v1/lado/rule-proposals", ""},
		{"GET", "/api/v1/lado/rule-proposals/runs", ""},
		{"POST", "/api/v1/lado/rule-proposals/runs", `{"projectId":"mer"}`},
		{"POST", "/api/v1/lado/rule-proposals/prop-1/approve", `{}`},
		{"POST", "/api/v1/lado/rule-proposals/prop-1/reject", `{"reason":"no"}`},
	} {
		body, status, _ := doRequest(t, srv, route.method, route.path, route.body)
		wantLadoErrorCode(t, body, status, http.StatusNotImplemented, "NOT_IMPLEMENTED")
	}
}

// The settings read the defaults, off; a PUT reaches the service as the
// domain settings, and a value out of range is refused before the service.
func TestLadoAPI_RuleProposalSettings(t *testing.T) {
	svc := &fakeLadoRuleProposals{}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoRuleProposals: svc})
	const path = "/api/v1/lado/rule-proposals/settings"

	body, status, _ := doRequest(t, srv, "GET", path, "")
	if status != http.StatusOK {
		t.Fatalf("GET = %d %s", status, body)
	}
	var got controllers.LadoRuleProposalSettingsResponse
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	if got.Enabled || got.IntervalHours != 168 || got.WindowDays != 60 || got.MaxCandidates != 3 ||
		got.MaxInputKiB != 48 || got.MaxRunsPerDay != 5 || got.RetireAfterDays != 120 || got.EnabledAt != nil {
		t.Fatalf("defaults = %+v", got)
	}
	if got.Ranges.IntervalHours != (controllers.LadoRuleProposalRangeResponse{Min: 24, Max: 720}) ||
		got.Ranges.RetireAfterDays != (controllers.LadoRuleProposalRangeResponse{Min: 30, Max: 365}) {
		t.Fatalf("ranges = %+v", got.Ranges)
	}

	body, status, _ = doRequest(t, srv, "PUT", path,
		`{"enabled":true,"intervalHours":48,"windowDays":30,"maxCandidates":2,"maxInputKiB":16,"maxRunsPerDay":3,"retireAfterDays":90}`)
	if status != http.StatusOK {
		t.Fatalf("PUT = %d %s", status, body)
	}
	want := domain.LadoRuleProposalSettings{Enabled: true, IntervalHours: 48, WindowDays: 30, MaxCandidates: 2,
		MaxInputKiB: 16, MaxRunsPerDay: 3, RetireAfterDays: 90}
	if !reflect.DeepEqual(svc.gotSettings, want) {
		t.Fatalf("service got %+v, want %+v", svc.gotSettings, want)
	}
	if err := json.Unmarshal(body, &got); err != nil || !got.Enabled || got.EnabledAt == nil || !got.EnabledAt.Equal(ladoRuleProposalTime) {
		t.Fatalf("PUT answered %s (%v)", body, err)
	}

	calls := svc.calls
	for _, bad := range []string{
		`{"enabled":false,"intervalHours":1,"windowDays":30,"maxCandidates":2,"maxInputKiB":16,"maxRunsPerDay":3,"retireAfterDays":90}`,
		`{"enabled":false,"intervalHours":48,"windowDays":30,"maxCandidates":11,"maxInputKiB":16,"maxRunsPerDay":3,"retireAfterDays":90}`,
		`{"enabled":false}`,
	} {
		body, status, _ = doRequest(t, srv, "PUT", path, bad)
		wantLadoErrorCode(t, body, status, http.StatusBadRequest, domain.LadoRuleProposalSettingsInvalidCode)
	}
	if svc.calls != calls {
		t.Fatalf("an invalid setting reached the service")
	}
	body, status, _ = doRequest(t, srv, "PUT", path, `{"enabled":true,"surprise":1}`)
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, "INVALID_JSON")
	body, status, _ = doRequest(t, srv, "PUT", path, `{"reason":"`+strings.Repeat("x", 33<<10)+`"}`)
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, "INVALID_JSON")

	svc.err = errors.Errorf("save: %w", domain.ErrLadoRuleProposalSettingsInvalid)
	body, status, _ = doRequest(t, srv, "PUT", path,
		`{"enabled":false,"intervalHours":48,"windowDays":30,"maxCandidates":2,"maxInputKiB":16,"maxRunsPerDay":3,"retireAfterDays":90}`)
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, domain.LadoRuleProposalSettingsInvalidCode)
}

// The list passes its filter on and answers each proposal with its evidence,
// critiques and both impacts; a retire proposal carries its target.
func TestLadoAPI_RuleProposalList(t *testing.T) {
	add := ladoRuleProposalFixture()
	lastHit := ladoRuleProposalTime.Add(-48 * time.Hour)
	retire := domain.LadoRuleProposal{
		ID: "prop-2", Kind: domain.LadoRuleProposalRetire, State: domain.LadoRuleProposalPending,
		Key: domain.LadoRuleRetireKey("lado-rule-old", 3), Scope: domain.LadoScopeGlobal, Name: "Old rule",
		Instruction: "Do the old thing.", Enforcement: domain.LadoEnforcementPrompt, TargetRuleID: "lado-rule-old", TargetVersion: 3,
		Evidence: []domain.LadoRuleEvidence{}, Critiques: []domain.LadoRuleCritique{}, RelatedRules: []domain.LadoRuleID{},
		CreatedAt: ladoRuleProposalTime,
	}
	svc := &fakeLadoRuleProposals{views: []domain.LadoRuleProposalView{
		{
			LadoRuleProposal: add,
			ImpactProject: &domain.LadoRuleProposalImpact{
				Projects: []domain.LadoRuleImpactProject{{ID: "mer", Name: "Mercury"}},
				Tasks:    []domain.LadoRuleImpactTask{{ID: "t9", ProjectID: "mer", Title: "Fix", IssueRef: "github:acme/mer#9"}},
			},
			ImpactGlobal: &domain.LadoRuleProposalImpact{
				Projects: []domain.LadoRuleImpactProject{{ID: "mer", Name: "Mercury"}, {ID: "ven", Name: "Venus"}},
			},
		},
		{
			LadoRuleProposal: retire, ImpactGlobal: &domain.LadoRuleProposalImpact{},
			TargetCurrentVersion: 3, TargetName: "Old rule", TargetInstruction: "Do the old thing.", TargetLastHitAt: &lastHit,
		},
	}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoRuleProposals: svc})

	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/rule-proposals?state=pending&projectId=mer", "")
	if status != http.StatusOK {
		t.Fatalf("GET = %d %s", status, body)
	}
	if svc.gotFilter != (domain.LadoRuleProposalFilter{State: domain.LadoRuleProposalPending, ProjectID: "mer"}) {
		t.Fatalf("filter = %+v", svc.gotFilter)
	}
	var got controllers.LadoRuleProposalListResponse
	if err := json.Unmarshal(body, &got); err != nil || len(got.Proposals) != 2 {
		t.Fatalf("decode %s: %v", body, err)
	}
	first := got.Proposals[0]
	if first.ID != "prop-1" || first.Kind != "add" || first.Scope != "project" || first.ScopeID != "mer" ||
		first.Enforcement != "prompt" || len(first.Evidence) != 2 || len(first.Critiques) != 3 ||
		!reflect.DeepEqual(first.RelatedRules, []string{"lado-rule-tests"}) {
		t.Fatalf("add proposal = %+v", first)
	}
	if e := first.Evidence[0]; e.Kind != "review_comment" || e.File != "main.go" || e.Line != 12 || e.TaskID != "t1" {
		t.Fatalf("review evidence = %+v", e)
	}
	if e := first.Evidence[1]; e.Kind != "verify_failure" || e.VerifyKind != "commands" || e.VerifyName != "test" {
		t.Fatalf("verify evidence = %+v", e)
	}
	if first.ImpactProject == nil || len(first.ImpactProject.Tasks) != 1 || first.ImpactProject.Tasks[0].IssueRef != "github:acme/mer#9" ||
		first.ImpactGlobal == nil || len(first.ImpactGlobal.Projects) != 2 || first.ImpactGlobal.Tasks == nil {
		t.Fatalf("impacts = %+v / %+v", first.ImpactProject, first.ImpactGlobal)
	}
	second := got.Proposals[1]
	if second.Kind != "retire" || second.TargetRuleID != "lado-rule-old" || second.TargetVersion != 3 ||
		second.TargetCurrentVersion != 3 || second.TargetLastHitAt == nil || !second.TargetLastHitAt.Equal(lastHit) ||
		second.ImpactProject != nil || second.ImpactGlobal == nil || second.Evidence == nil {
		t.Fatalf("retire proposal = %+v", second)
	}

	body, status, _ = doRequest(t, srv, "GET", "/api/v1/lado/rule-proposals?state=open", "")
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, domain.LadoRuleProposalInvalidCode)
}

// Runs list newest first as the service gives them; a run by hand answers 202
// running, and the daily limit is 409.
func TestLadoAPI_RuleProposalRuns(t *testing.T) {
	finished := ladoRuleProposalTime.Add(5 * time.Minute)
	svc := &fakeLadoRuleProposals{runs: []domain.LadoRuleProposalRun{{
		ID: "run-0", ProjectID: "mer", Trigger: domain.LadoRuleRunSchedule, State: domain.LadoRuleRunDone,
		Calls: 4, Signals: 6, SignalsSHA256: strings.Repeat("a", 64), PRs: 3, Candidates: 2, Proposed: 1,
		Refuted:   []domain.LadoRuleRefutedCandidate{{Key: "dup", Name: "Dup", Lens: domain.LadoRuleLensCheckable, Reason: "same as a rule"}},
		StartedAt: ladoRuleProposalTime, FinishedAt: &finished,
	}}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoRuleProposals: svc})

	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/rule-proposals/runs?projectId=mer", "")
	if status != http.StatusOK || svc.gotProject != "mer" {
		t.Fatalf("GET = %d %s, project %q", status, body, svc.gotProject)
	}
	var runs controllers.LadoRuleProposalRunListResponse
	if err := json.Unmarshal(body, &runs); err != nil || len(runs.Runs) != 1 {
		t.Fatalf("decode %s: %v", body, err)
	}
	if r := runs.Runs[0]; r.State != "done" || r.Calls != 4 || r.Proposed != 1 || len(r.Refuted) != 1 ||
		r.Refuted[0].Lens != "checkable" || r.FinishedAt == nil {
		t.Fatalf("run = %+v", r)
	}
	if strings.Contains(string(body), "signalsSha256") {
		t.Fatalf("the signal hash is internal: %s", body)
	}

	body, status, _ = doRequest(t, srv, "POST", "/api/v1/lado/rule-proposals/runs", `{"projectId":"ven"}`)
	if status != http.StatusAccepted || svc.gotProject != "ven" {
		t.Fatalf("POST = %d %s, project %q", status, body, svc.gotProject)
	}
	var run controllers.LadoRuleProposalRunResponse
	if err := json.Unmarshal(body, &run); err != nil || run.State != "running" || run.Trigger != "manual" || run.FinishedAt != nil || run.Refuted == nil {
		t.Fatalf("run = %s (%v)", body, err)
	}

	body, status, _ = doRequest(t, srv, "POST", "/api/v1/lado/rule-proposals/runs", `{"projectId":""}`)
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, domain.LadoRuleProposalInvalidCode)

	svc.err = errors.Errorf("run: %w", domain.ErrLadoRuleProposalLimit)
	body, status, _ = doRequest(t, srv, "POST", "/api/v1/lado/rule-proposals/runs", `{"projectId":"ven"}`)
	wantLadoErrorCode(t, body, status, http.StatusConflict, domain.LadoRuleProposalLimitCode)
	svc.err = apierr.NotFound("LADO_PROJECT_NOT_FOUND", "no project")
	body, status, _ = doRequest(t, srv, "POST", "/api/v1/lado/rule-proposals/runs", `{"projectId":"gone"}`)
	wantLadoErrorCode(t, body, status, http.StatusNotFound, "LADO_PROJECT_NOT_FOUND")
}

// Approving passes the developer's changes on; rejecting passes the reason.
func TestLadoAPI_RuleProposalDecisions(t *testing.T) {
	svc := &fakeLadoRuleProposals{}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoRuleProposals: svc})

	body, status, _ := doRequest(t, srv, "POST", "/api/v1/lado/rule-proposals/prop-1/approve",
		`{"name":"Close every file","instruction":"Close what you open.","scope":"global"}`)
	if status != http.StatusOK {
		t.Fatalf("approve = %d %s", status, body)
	}
	if svc.gotID != "prop-1" || svc.gotApproval.Scope != domain.LadoScopeGlobal || svc.gotApproval.Name == nil ||
		*svc.gotApproval.Name != "Close every file" || svc.gotApproval.Category != nil ||
		svc.gotApproval.Instruction == nil || *svc.gotApproval.Instruction != "Close what you open." {
		t.Fatalf("approval = %+v", svc.gotApproval)
	}
	var got controllers.LadoRuleProposalResponse
	if err := json.Unmarshal(body, &got); err != nil || got.State != "approved" || got.RuleID != "lado-rule-from-prop-1" ||
		got.Name != "Close every file" || got.DecidedAt == nil || got.ImpactProject != nil {
		t.Fatalf("approved = %s (%v)", body, err)
	}

	body, status, _ = doRequest(t, srv, "POST", "/api/v1/lado/rule-proposals/prop-1/approve", `{}`)
	if status != http.StatusOK || svc.gotApproval != (domain.LadoRuleProposalApproval{}) {
		t.Fatalf("approve as proposed = %d %s, approval %+v", status, body, svc.gotApproval)
	}

	body, status, _ = doRequest(t, srv, "POST", "/api/v1/lado/rule-proposals/prop-3/reject", `{"reason":"Too broad"}`)
	if status != http.StatusOK || svc.gotID != "prop-3" || svc.gotReason != "Too broad" {
		t.Fatalf("reject = %d %s, id %q reason %q", status, body, svc.gotID, svc.gotReason)
	}
	if err := json.Unmarshal(body, &got); err != nil || got.State != "rejected" || got.DecisionReason != "Too broad" {
		t.Fatalf("rejected = %s (%v)", body, err)
	}

	calls := svc.calls
	body, status, _ = doRequest(t, srv, "POST", "/api/v1/lado/rule-proposals/prop-1/approve", `{"scope":"task"}`)
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, domain.LadoRuleProposalInvalidCode)
	body, status, _ = doRequest(t, srv, "POST", "/api/v1/lado/rule-proposals/prop-1/reject", `{"reason":"`+strings.Repeat("가", 501)+`"}`)
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, domain.LadoRuleProposalInvalidCode)
	body, status, _ = doRequest(t, srv, "POST", "/api/v1/lado/rule-proposals/prop-1/approve", ``)
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, "INVALID_JSON")
	if svc.calls != calls {
		t.Fatalf("a refused request reached the service")
	}
}

// The domain's errors answer under their codes, wrapped or not; the rule
// service's apierr errors pass as they are.
func TestLadoAPI_RuleProposalErrorEnvelopes(t *testing.T) {
	svc := &fakeLadoRuleProposals{}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoRuleProposals: svc})
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{domain.ErrLadoRuleProposalNotFound, http.StatusNotFound, domain.LadoRuleProposalNotFoundCode},
		{errors.Errorf("approve prop-1: %w", domain.ErrLadoRuleProposalDecided), http.StatusConflict, domain.LadoRuleProposalDecidedCode},
		{errors.Errorf("approve prop-1: %w", domain.ErrLadoRuleProposalStale), http.StatusConflict, domain.LadoRuleProposalStaleCode},
		{errors.Errorf("approve prop-1: %w", domain.ErrLadoRuleProposalInvalid), http.StatusBadRequest, domain.LadoRuleProposalInvalidCode},
		{apierr.Conflict("LADO_RULE_CHANGED", "The rule changed", nil), http.StatusConflict, "LADO_RULE_CHANGED"},
		{apierr.Invalid("LADO_RULE_INVALID", "name too long", map[string]any{"field": "name"}), http.StatusBadRequest, "LADO_RULE_INVALID"},
		{apierr.Conflict(domain.LadoRuleProposalStaleCode, "changed", nil), http.StatusConflict, domain.LadoRuleProposalStaleCode},
	} {
		svc.err = tc.err
		body, status, _ := doRequest(t, srv, "POST", "/api/v1/lado/rule-proposals/prop-1/approve", `{}`)
		wantLadoErrorCode(t, body, status, tc.status, tc.code)
		body, status, _ = doRequest(t, srv, "POST", "/api/v1/lado/rule-proposals/prop-1/reject", `{"reason":""}`)
		wantLadoErrorCode(t, body, status, tc.status, tc.code)
	}
	svc.err = domain.ErrLadoRuleProposalNotFound
	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/rule-proposals", "")
	wantLadoErrorCode(t, body, status, http.StatusNotFound, domain.LadoRuleProposalNotFoundCode)
}
