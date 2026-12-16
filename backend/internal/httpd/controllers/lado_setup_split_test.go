package controllers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladosetup"
)

// Like the real service, the fake refuses with f.err before it reads a
// proof, and asks presence only for an approval or a revert that is no dry
// run.

func (f *fakeLadoSetupService) RepoSplitPreview(_ context.Context, project domain.ProjectID) (ladosetup.RepoSplitPreview, error) {
	f.calls++
	f.gotID = string(project)
	return f.splitPreview, f.err
}

func (f *fakeLadoSetupService) ApproveRepoSplit(_ context.Context, req ladosetup.RepoSplitRequest) (ladosetup.RepoSplitResult, error) {
	f.calls++
	f.gotSplit = req
	if f.err != nil {
		return ladosetup.RepoSplitResult{}, f.err
	}
	if !req.DryRun {
		if err := f.confirm(req.Presence, domain.LadoPresenceSetupRepoSplit, req.PlanSHA256); err != nil {
			return ladosetup.RepoSplitResult{}, err
		}
	}
	return f.splitResult, nil
}

func (f *fakeLadoSetupService) RepoSplit(_ context.Context, id domain.LadoSetupRepoSplitID) (ladosetup.RepoSplitView, error) {
	f.calls++
	f.gotID = string(id)
	return f.splitView, f.err
}

func (f *fakeLadoSetupService) RevertRepoSplit(_ context.Context, req ladosetup.RevertRequest) (ladosetup.RevertResult, error) {
	f.calls++
	f.gotRevert = req
	if f.err != nil {
		return ladosetup.RevertResult{}, f.err
	}
	if !req.DryRun {
		if err := f.confirm(req.Presence, domain.LadoPresenceSetupRepoSplitRevert, string(req.SplitID)); err != nil {
			return ladosetup.RevertResult{}, err
		}
	}
	return f.revertResult, nil
}

func (f *fakeLadoSetupService) DiscardRepoSplit(_ context.Context, id domain.LadoSetupRepoSplitID) (ladosetup.RepoSplitView, error) {
	f.calls++
	f.gotID = string(id)
	return f.splitView, f.err
}

const splitBaseCommit = "0123456789abcdef0123456789abcdef01234567"

func sampleRepoSplitView() ladosetup.RepoSplitView {
	return ladosetup.RepoSplitView{
		LadoSetupRepoSplit: domain.LadoSetupRepoSplit{
			ID: "split-1", ProjectID: "mer", State: domain.LadoSetupRepoSplitActive, BaseRef: "origin/main", BaseCommit: splitBaseCommit,
			PlanSHA256: setupSum("a"), OS: "linux", Actor: "human", TaskID: "lado-task-1",
			CreatedAt: ladoSetupTime, ActivatedAt: ladoSetupTime.Add(1e9),
		},
		TaskState: domain.LadoTaskCompleted, IssueURL: "https://github.com/acme/mer/issues/7",
		InstructionsMissing: true,
		Entries: []ladosetup.RepoSplitViewEntry{
			{LadoSetupRepoSplitEntry: domain.LadoSetupRepoSplitEntry{
				SplitID: "split-1", Position: 0, Target: domain.LadoSetupRepoSplitTargetInstructions, Tool: domain.LadoSetupToolClaudeCode,
				Kind: domain.LadoSetupKindInstructions, Name: "CLAUDE.md", RepoPath: "CLAUDE.md", OriginalSHA256: setupSum("b"),
				ContentSHA256: setupSum("b"), Size: 5, InstructionTarget: domain.LadoSetupInstructionBoth, State: domain.LadoSetupRepoSplitEntryActive,
			}, Content: "Rules"},
			{LadoSetupRepoSplitEntry: domain.LadoSetupRepoSplitEntry{
				SplitID: "split-1", Position: 1, Target: domain.LadoSetupRepoSplitTargetConnector, Tool: domain.LadoSetupToolClaudeCode,
				Kind: domain.LadoSetupKindMCPServer, Name: "docs", RepoPath: ".mcp.json", Key: "docs", OriginalSHA256: setupSum("c"),
				ContentSHA256: setupSum("c"), ConnectorKey: "docs", State: domain.LadoSetupRepoSplitEntrySkipped,
				SkipReason: domain.LadoSetupRepoSplitReasonConnectorKeyTaken,
			}, Content: `{"command":"docs-mcp"}`, Truncated: true},
		},
		StillInRepo: []string{".mcp.json#docs"},
	}
}

func TestLadoAPI_RepoSplitPreview(t *testing.T) {
	svc := &fakeLadoSetupService{splitPreview: ladosetup.RepoSplitPreview{
		ProjectID: "mer", BaseRef: "origin/main", BaseCommit: splitBaseCommit, HeadDiffers: true, OS: "linux", OSVerified: true,
		LadoMode: true, RepositoryConnected: false,
		Entries: []ladosetup.RepoSplitEntry{{
			Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindMCPServer, Name: "Docs Server", RepoPath: ".mcp.json", Key: "Docs Server",
			SHA256: setupSum("d"), Size: 30, Target: domain.LadoSetupRepoSplitTargetConnector, ConnectorKey: "docs-server",
			Proposal: domain.LadoSetupRepoSplitMove, Reason: domain.LadoSetupRepoSplitReasonConnector, Movable: true,
			Warnings: []domain.LadoSetupRepoSplitWarning{domain.LadoSetupRepoSplitWarnConnectorKeyRenamed},
		}},
		Splits: []ladosetup.RepoSplitView{sampleRepoSplitView()},
	}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoSetup: svc})
	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/projects/mer/setup/repo-split", "")
	if status != http.StatusOK || svc.gotID != "mer" {
		t.Fatalf("status = %d, project %q, body %s", status, svc.gotID, body)
	}
	resp := decodeLadoJSON[controllers.LadoSetupRepoSplitPreviewResponse](t, body)
	wantEntry := controllers.LadoSetupRepoSplitEntryResponse{
		Tool: "claude-code", Kind: "mcp_server", Name: "Docs Server", RepoPath: ".mcp.json", Key: "Docs Server", SHA256: setupSum("d"), Size: 30,
		Target: "connector", ConnectorKey: "docs-server", Proposal: "move", Reason: "connector", Movable: true, Warnings: []string{"connector_key_renamed"},
	}
	if resp.ProjectID != "mer" || resp.BaseCommit != splitBaseCommit || !resp.HeadDiffers || !resp.OSVerified || !resp.LadoMode || resp.RepositoryConnected ||
		len(resp.Entries) != 1 || !reflect.DeepEqual(resp.Entries[0], wantEntry) || len(resp.Splits) != 1 || resp.Splits[0].ID != "split-1" {
		t.Fatalf("preview = %+v", resp)
	}

	// The service's refusals keep their codes.
	svc.err = apierr.Invalid(ladosetup.CodeSplitInvalid, "Only a project with one repository can move its harness to LADO.", map[string]any{"reason": "project_kind"})
	body, status, _ = doRequest(t, srv, "GET", "/api/v1/lado/projects/ws/setup/repo-split", "")
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, "LADO_SETUP_SPLIT_INVALID")
}

func TestLadoAPI_RepoSplitView(t *testing.T) {
	svc := &fakeLadoSetupService{splitView: sampleRepoSplitView()}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoSetup: svc})
	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/setup/repo-splits/split-1", "")
	if status != http.StatusOK || svc.gotID != "split-1" {
		t.Fatalf("status = %d, id %q, body %s", status, svc.gotID, body)
	}
	resp := decodeLadoJSON[controllers.LadoSetupRepoSplitResponse](t, body)
	if resp.ID != "split-1" || resp.ProjectID != "mer" || resp.State != "active" || resp.TaskState != "completed" || resp.IssueURL == "" ||
		resp.ActivatedAt == nil || resp.EndedAt != nil || !resp.InstructionsMissing || !reflect.DeepEqual(resp.StillInRepo, []string{".mcp.json#docs"}) {
		t.Fatalf("split = %+v", resp)
	}
	wantSkipped := controllers.LadoSetupRepoSplitViewEntryResponse{
		Position: 1, Target: "connector", EntryState: "skipped", SkipReason: "connector_key_taken", Tool: "claude-code", Kind: "mcp_server",
		Name: "docs", RepoPath: ".mcp.json", Key: "docs", SHA256: setupSum("c"), ContentSHA256: setupSum("c"), ConnectorKey: "docs",
		Content: `{"command":"docs-mcp"}`, Truncated: true,
	}
	if len(resp.Entries) != 2 || resp.Entries[0].InstructionTarget != "both" || resp.Entries[0].Content != "Rules" || !reflect.DeepEqual(resp.Entries[1], wantSkipped) {
		t.Fatalf("entries = %+v", resp.Entries)
	}
	// Times without a value are left out, not sent as zero.
	if strings.Contains(string(body), "endedAt") || strings.Contains(string(body), "0001-01-01") {
		t.Fatalf("body sends a zero time: %s", body)
	}

	svc.err = apierr.NotFound(ladosetup.CodeSplitNotFound, "Unknown repository split")
	body, status, _ = doRequest(t, srv, "GET", "/api/v1/lado/setup/repo-splits/gone", "")
	wantLadoErrorCode(t, body, status, http.StatusNotFound, "LADO_SETUP_SPLIT_NOT_FOUND")
}

// An approval needs the desktop app's proof over the exact body for the plan
// hash; a dry run needs none, and what the daemon refuses is refused before
// a proof is read.
func TestLadoAPI_RepoSplitApprovalNeedsPresence(t *testing.T) {
	plan := setupSum("a")
	svc := &fakeLadoSetupService{splitResult: ladosetup.RepoSplitResult{Preview: &ladosetup.RepoSplitPlanView{
		PlanSHA256: plan, OS: "linux", OSVerified: true, LadoMode: true, RepositoryConnected: true, Items: 1, Kept: 2,
		Instructions: []ladosetup.RepoSplitInstructionMove{{RepoPath: "CLAUDE.md", InstructionTarget: domain.LadoSetupInstructionWorker}},
		Connectors:   []ladosetup.RepoSplitConnectorMove{{Name: "docs", Key: "docs"}},
		DeletePaths:  []string{"CLAUDE.md"},
		EditKeys:     []ladosetup.RepoSplitKeyEdit{{Path: ".claude/settings.json", Key: "model"}, {Path: ".mcp.json", Key: "docs"}},
		Warnings:     []ladosetup.RepoSplitWarning{{RepoPath: "CLAUDE.md", Code: domain.LadoSetupRepoSplitWarnInstructionsAllHarnesses}},
		Conflicts:    []ladosetup.RepoSplitConflict{{Code: ladosetup.CodeSplitNotMovable, Details: map[string]any{"name": "hooks", "reason": "repo_relative_path"}}},
	}}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoSetup: svc, LadoPresence: presenceVerifier()})
	path := "/api/v1/lado/projects/mer/setup/repo-splits"
	entries := `"entries":[{"tool":"claude-code","kind":"instructions","name":"CLAUDE.md","action":"move","instructionTarget":"worker"},` +
		`{"tool":"claude-code","kind":"setting","name":"model","action":"move"}]`
	wantChoices := []ladosetup.RepoSplitChoice{
		{Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindInstructions, Name: "CLAUDE.md", Action: domain.LadoSetupRepoSplitActionMove, InstructionTarget: domain.LadoSetupInstructionWorker},
		{Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindSetting, Name: "model", Action: domain.LadoSetupRepoSplitActionMove},
	}

	t.Run("a dry run without a proof", func(t *testing.T) {
		body, status, _ := doRequest(t, srv, "POST", path, "{"+entries+`,"dryRun":true}`)
		if status != http.StatusOK {
			t.Fatalf("status = %d, body %s", status, body)
		}
		if got := svc.gotSplit; !got.DryRun || got.Presence != nil || got.ProjectID != "mer" || !reflect.DeepEqual(got.Entries, wantChoices) || svc.gotProof != nil {
			t.Fatalf("service got %+v (presence set: %v)", got, got.Presence != nil)
		}
		resp := decodeLadoJSON[controllers.LadoSetupRepoSplitApproveResponse](t, body)
		if resp.Applied || resp.Split != nil || resp.PlanSHA256 != plan || !resp.OSVerified || !resp.LadoMode || !resp.RepositoryConnected ||
			resp.Items != 1 || resp.Kept != 2 || len(resp.Instructions) != 1 || resp.Instructions[0].InstructionTarget != "worker" ||
			len(resp.Connectors) != 1 || !reflect.DeepEqual(resp.DeletePaths, []string{"CLAUDE.md"}) || len(resp.EditKeys) != 2 ||
			len(resp.Warnings) != 1 || resp.Warnings[0].Code != "instructions_all_harnesses" ||
			len(resp.Conflicts) != 1 || resp.Conflicts[0].Code != "LADO_SETUP_SPLIT_NOT_MOVABLE" || resp.Conflicts[0].Details["reason"] != "repo_relative_path" ||
			resp.TaskWarnings == nil {
			t.Fatalf("dry run = %+v", resp)
		}
		// The desktop app reads the plan from the top level.
		var raw map[string]json.RawMessage
		if json.Unmarshal(body, &raw) != nil || raw["planSha256"] == nil || raw["split"] != nil {
			t.Fatalf("body = %s", body)
		}
	})
	apply := "{" + entries + `,"planSha256":"` + plan + `"}`
	t.Run("an approval without a proof", func(t *testing.T) {
		body, status, _ := doRequest(t, srv, "POST", path, apply)
		wantLadoErrorCode(t, body, status, http.StatusForbidden, "LADO_PRESENCE_REQUIRED")
	})
	t.Run("a proof over another body", func(t *testing.T) {
		other := "{" + entries + `,"planSha256":"` + setupSum("9") + `"}`
		body, status := signedRequest(t, srv, "POST", path, other, apply)
		wantLadoErrorCode(t, body, status, http.StatusForbidden, "LADO_PRESENCE_INVALID")
		if svc.gotProof != nil {
			t.Fatalf("the service got a proof: %+v", svc.gotProof)
		}
	})
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{apierr.Conflict("LADO_MODE_OFF", "This project is not in LADO mode.", nil), http.StatusConflict, "LADO_MODE_OFF"},
		{apierr.Conflict("LADO_REPOSITORY_NOT_CONNECTED", "Connect one first.", nil), http.StatusConflict, "LADO_REPOSITORY_NOT_CONNECTED"},
		{apierr.Conflict(ladosetup.CodeOSUnverified, "Not on this OS yet.", map[string]any{"os": "windows"}), http.StatusConflict, "LADO_SETUP_OS_UNVERIFIED"},
		{apierr.Conflict(ladosetup.CodeSplitPending, "Finish the other split first.", nil), http.StatusConflict, "LADO_SETUP_SPLIT_PENDING"},
		{apierr.Conflict(ladosetup.CodeChanged, "The repository's harness changed.", map[string]any{"planSha256": setupSum("e")}), http.StatusConflict, "LADO_SETUP_CHANGED"},
		{apierr.Invalid(ladosetup.CodeSplitNotMovable, "An entry chosen to move cannot move to LADO.", map[string]any{"reason": "literal_credentials"}), http.StatusBadRequest, "LADO_SETUP_SPLIT_NOT_MOVABLE"},
		{apierr.NotImplemented(ladosetup.CodeSplitUnavailable, "Not in this daemon."), http.StatusNotImplemented, "LADO_SETUP_SPLIT_UNAVAILABLE"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			svc.err, svc.gotProof = tc.err, nil
			defer func() { svc.err = nil }()
			body, status := signedRequest(t, srv, "POST", path, apply, apply)
			wantLadoErrorCode(t, body, status, tc.status, tc.code)
			if svc.gotProof != nil {
				t.Fatalf("the proof was read for a refused approval: %+v", svc.gotProof)
			}
		})
	}
	t.Run("a proof over the exact body", func(t *testing.T) {
		view := sampleRepoSplitView()
		view.State = domain.LadoSetupRepoSplitPendingMerge
		svc.splitResult = ladosetup.RepoSplitResult{Applied: true, Split: &view, Warnings: []string{"LADO_ISSUE_CREATE_UNCONFIRMED"}}
		body, status := signedRequest(t, srv, "POST", path, apply, apply)
		if status != http.StatusOK {
			t.Fatalf("status = %d, body %s", status, body)
		}
		if got := svc.gotSplit; got.DryRun || got.PlanSHA256 != plan || !reflect.DeepEqual(got.Entries, wantChoices) {
			t.Fatalf("service got %+v", got)
		}
		if p := svc.gotProof; p == nil || p.Action != domain.LadoPresenceSetupRepoSplit || p.SubjectID != plan {
			t.Fatalf("proof = %+v, want the app's for setup.repo_split of the plan", p)
		}
		resp := decodeLadoJSON[controllers.LadoSetupRepoSplitApproveResponse](t, body)
		if !resp.Applied || resp.Split == nil || resp.Split.ID != "split-1" || resp.Split.ProjectID != "mer" || resp.Split.State != "pending_merge" ||
			!reflect.DeepEqual(resp.TaskWarnings, []string{"LADO_ISSUE_CREATE_UNCONFIRMED"}) {
			t.Fatalf("response = %+v", resp)
		}
	})
	t.Run("a body with an unknown field", func(t *testing.T) {
		before := svc.calls
		body, status, _ := doRequest(t, srv, "POST", path, "{"+entries+`,"force":true}`)
		wantLadoErrorCode(t, body, status, http.StatusBadRequest, "INVALID_JSON")
		if svc.calls != before {
			t.Fatal("the service was called for a body with an unknown field")
		}
	})
}

// A revert needs the desktop app's proof over the exact body for the split
// id; its dry run needs none.
func TestLadoAPI_RepoSplitRevertNeedsPresence(t *testing.T) {
	svc := &fakeLadoSetupService{revertResult: ladosetup.RevertResult{Preview: &ladosetup.RevertPreview{
		SplitID: "split-1", ChangedCount: 1,
		Entries: []ladosetup.RevertEntry{{
			Target: domain.LadoSetupRepoSplitTargetItem, Name: "env", RepoPath: ".claude/settings.json", Key: "env",
			OriginalSHA256: setupSum("a"), CurrentSHA256: setupSum("b"), Version: 3, Changed: true,
		}},
	}}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoSetup: svc, LadoPresence: presenceVerifier()})
	path := "/api/v1/lado/setup/repo-splits/split-1/revert"

	body, status, _ := doRequest(t, srv, "POST", path, `{"dryRun":true}`)
	if status != http.StatusOK || !svc.gotRevert.DryRun || svc.gotRevert.Presence != nil || svc.gotRevert.SplitID != "split-1" {
		t.Fatalf("status = %d, service got %+v, body %s", status, svc.gotRevert, body)
	}
	preview := decodeLadoJSON[controllers.LadoSetupRepoSplitRevertResponse](t, body)
	wantEntry := controllers.LadoSetupRepoSplitRevertEntryResponse{
		Target: "item", Name: "env", RepoPath: ".claude/settings.json", Key: "env",
		OriginalSHA256: setupSum("a"), CurrentSHA256: setupSum("b"), Version: 3, Changed: true,
	}
	if preview.Applied || preview.SplitID != "split-1" || preview.ChangedCount != 1 || len(preview.Entries) != 1 || preview.Entries[0] != wantEntry || preview.Split != nil {
		t.Fatalf("dry run = %+v", preview)
	}

	body, status, _ = doRequest(t, srv, "POST", path, "{}")
	wantLadoErrorCode(t, body, status, http.StatusForbidden, "LADO_PRESENCE_REQUIRED")
	body, status = signedRequest(t, srv, "POST", path, `{"dryRun":false,"x":1}`, "{}")
	wantLadoErrorCode(t, body, status, http.StatusForbidden, "LADO_PRESENCE_INVALID")
	if svc.gotProof != nil {
		t.Fatalf("the service got a proof: %+v", svc.gotProof)
	}

	// A changed entry that looks like a secret is refused before the proof.
	svc.err = apierr.Conflict(ladosetup.CodeSplitRevertSecret, "Remove the value in LADO first.",
		map[string]any{"entries": []map[string]any{{"target": "item", "name": "env", "repoPath": ".claude/settings.json", "key": "env"}}})
	body, status = signedRequest(t, srv, "POST", path, "{}", "{}")
	wantLadoErrorCode(t, body, status, http.StatusConflict, "LADO_SETUP_SPLIT_REVERT_SECRET")
	if apiErr := decodeLadoJSON[envelope.APIError](t, body); apiErr.Details["entries"] == nil || svc.gotProof != nil {
		t.Fatalf("envelope = %s, proof %+v", body, svc.gotProof)
	}
	svc.err = nil

	view := sampleRepoSplitView()
	view.State = domain.LadoSetupRepoSplitReverting
	svc.revertResult = ladosetup.RevertResult{Applied: true, Split: &view}
	for _, sent := range []string{"", "{}"} {
		svc.gotProof = nil
		body, status = signedRequest(t, srv, "POST", path, sent, sent)
		if status != http.StatusOK {
			t.Fatalf("revert with body %q: status = %d, body %s", sent, status, body)
		}
		if p := svc.gotProof; svc.gotRevert.DryRun || p == nil || p.Action != domain.LadoPresenceSetupRepoSplitRevert || p.SubjectID != "split-1" {
			t.Fatalf("service got %+v with proof %+v", svc.gotRevert, p)
		}
		resp := decodeLadoJSON[controllers.LadoSetupRepoSplitRevertResponse](t, body)
		if !resp.Applied || resp.SplitID != "split-1" || resp.Split == nil || resp.Split.State != "reverting" || resp.Entries == nil || resp.TaskWarnings == nil {
			t.Fatalf("response = %+v", resp)
		}
	}
}

func TestLadoAPI_RepoSplitDiscard(t *testing.T) {
	view := sampleRepoSplitView()
	view.State, view.AbandonReason, view.EndedAt = domain.LadoSetupRepoSplitAbandoned, domain.LadoSetupRepoSplitDiscarded, ladoSetupTime.Add(2e9)
	svc := &fakeLadoSetupService{splitView: view}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoSetup: svc})
	path := "/api/v1/lado/setup/repo-splits/split-1/discard"
	body, status, _ := doRequest(t, srv, "POST", path, "")
	if status != http.StatusOK || svc.gotID != "split-1" {
		t.Fatalf("status = %d, id %q, body %s", status, svc.gotID, body)
	}
	resp := decodeLadoJSON[controllers.LadoSetupRepoSplitDiscardResponse](t, body)
	if resp.Split.State != "abandoned" || resp.Split.AbandonReason != "discarded" || resp.Split.EndedAt == nil {
		t.Fatalf("response = %+v", resp)
	}
	svc.err = apierr.Conflict(ladosetup.CodeSplitState, "Only a split still waiting for its cleanup task can be discarded.", nil)
	body, status, _ = doRequest(t, srv, "POST", path, "")
	wantLadoErrorCode(t, body, status, http.StatusConflict, "LADO_SETUP_SPLIT_STATE")
}

// The routes are mounted without the setup service too, so the router and
// the API spec stay alike.
func TestLadoAPI_RepoSplitRoutesWithoutTheService(t *testing.T) {
	srv := newLadoTestServer(t, httpd.APIDeps{})
	for _, route := range []struct{ method, path, body string }{
		{"GET", "/api/v1/lado/projects/mer/setup/repo-split", ""},
		{"POST", "/api/v1/lado/projects/mer/setup/repo-splits", `{"entries":[],"dryRun":true}`},
		{"GET", "/api/v1/lado/setup/repo-splits/split-1", ""},
		{"POST", "/api/v1/lado/setup/repo-splits/split-1/revert", `{"dryRun":true}`},
		{"POST", "/api/v1/lado/setup/repo-splits/split-1/discard", ""},
	} {
		body, status, _ := doRequest(t, srv, route.method, route.path, route.body)
		var resp struct {
			Code string          `json:"code"`
			Spec json.RawMessage `json:"spec"`
		}
		if status != http.StatusNotImplemented || json.Unmarshal(body, &resp) != nil || resp.Code != "NOT_IMPLEMENTED" || len(resp.Spec) == 0 {
			t.Errorf("%s %s status = %d, body %s; want 501 with its operation", route.method, route.path, status, body)
		}
	}
}

// A managed item tells its owning project.
func TestLadoAPI_SetupItemNamesItsProject(t *testing.T) {
	svc := &fakeLadoSetupService{item: ladosetup.ItemView{Item: domain.LadoSetupItem{
		ID: "item-9", Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindAgent, Name: "reviewer.md", ProjectID: "mer", CreatedAt: ladoSetupTime,
	}}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoSetup: svc})
	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/setup/items/item-9", "")
	if status != http.StatusOK {
		t.Fatalf("status = %d, body %s", status, body)
	}
	if resp := decodeLadoJSON[controllers.LadoSetupItemDetailResponse](t, body); resp.Item.ProjectID != "mer" {
		t.Fatalf("item = %+v", resp.Item)
	}
}
