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
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladobundle"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

var ladoBundleTime = time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)

// fakeLadoBundles is a LadoBundleService that answers one fixed bundle,
// records what it was given and refuses the sessions in refuse.
type fakeLadoBundles struct {
	refuse   map[domain.SessionID]error
	proposed []ladobundle.ProposeInput
	approved []ladobundle.ApproveInput
	listed   []domain.SessionID
	calls    int
}

func ladoBundleView(state domain.LadoApprovalBundleState) ladobundle.View {
	return ladobundle.View{
		Bundle: domain.LadoApprovalBundle{
			ID: "lado-bundle-1", ProjectID: "mer", OrchestratorSessionID: "mer-orch-1", Note: "1차 뒤 2차",
			After: []domain.LadoTaskID{"lado-task-9"}, State: state, CreatedAt: ladoBundleTime, SupersededCount: 1,
			Items: []domain.LadoApprovalBundleItem{
				{BundleID: "lado-bundle-1", Position: 0, TaskID: "lado-task-1", RevisionID: "rev-1", RevisionSHA256: "sha-1", Stage: 1},
				{BundleID: "lado-bundle-1", Position: 1, TaskID: "lado-task-2", RevisionID: "rev-2", RevisionSHA256: "sha-2", Stage: 2},
			},
		},
		After: []ladobundle.TaskRef{{TaskID: "lado-task-9", Issue: "github:o/r#9", Title: "앞 작업", State: domain.LadoTaskRunning}},
		Items: []ladobundle.ItemView{
			{Item: domain.LadoApprovalBundleItem{Position: 0, TaskID: "lado-task-1", RevisionID: "rev-1", RevisionSHA256: "sha-1", Stage: 1},
				Issue: "github:o/r#1", Title: "하나", State: domain.LadoTaskPlanned, RevisionNumber: 2, Risk: domain.LadoPlanRiskHigh, Parts: 3,
				IssueChanged: true, Current: true, Approvable: true},
			{Item: domain.LadoApprovalBundleItem{Position: 1, TaskID: "lado-task-2", RevisionID: "rev-2", RevisionSHA256: "sha-2", Stage: 2},
				Issue: "github:o/r#2", Title: "둘", State: domain.LadoTaskPlanned, RevisionNumber: 1, Risk: domain.LadoPlanRiskLow, Current: true, Approvable: true},
		},
	}
}

func (f *fakeLadoBundles) Propose(_ context.Context, in ladobundle.ProposeInput) (ladobundle.View, error) {
	f.calls++
	if err := f.refuse[in.SessionID]; err != nil {
		return ladobundle.View{}, err
	}
	f.proposed = append(f.proposed, in)
	return ladoBundleView(domain.LadoApprovalBundleProposed), nil
}

func (f *fakeLadoBundles) List(_ context.Context, sessionID domain.SessionID) ([]ladobundle.View, error) {
	f.calls++
	f.listed = append(f.listed, sessionID)
	return []ladobundle.View{ladoBundleView(domain.LadoApprovalBundleProposed)}, nil
}

func (f *fakeLadoBundles) Get(_ context.Context, id domain.LadoApprovalBundleID) (ladobundle.View, error) {
	f.calls++
	if id != "lado-bundle-1" {
		return ladobundle.View{}, apierr.NotFound(domain.LadoBundleNotFound, "Unknown approval bundle")
	}
	return ladoBundleView(domain.LadoApprovalBundleProposed), nil
}

func (f *fakeLadoBundles) Approve(_ context.Context, in ladobundle.ApproveInput) (ladobundle.View, []ladotask.BundleApproval, error) {
	f.calls++
	f.approved = append(f.approved, in)
	view := ladoBundleView(domain.LadoApprovalBundleApproved)
	view.Bundle.DecidedAt = ladoBundleTime.Add(time.Minute)
	view.Items[1].Item.ApprovalID = "approval-2"
	return view, []ladotask.BundleApproval{
		{RevisionID: "rev-2", TaskID: "lado-task-2", ApprovalID: "approval-2", WaitsFor: []domain.LadoTaskID{"lado-task-1"}},
	}, nil
}

func (f *fakeLadoBundles) Dismiss(_ context.Context, id domain.LadoApprovalBundleID) (ladobundle.View, error) {
	f.calls++
	return ladoBundleView(domain.LadoApprovalBundleDismissed), nil
}

func TestLadoAPI_BundleRoutesAnswerNotImplementedWithoutAService(t *testing.T) {
	srv := newLadoTestServer(t, httpd.APIDeps{})
	for _, route := range []struct{ method, path, body string }{
		{"POST", "/api/v1/lado/approval-bundles", `{"sessionId":"mer-orch-1","stages":[["#1"]]}`},
		{"GET", "/api/v1/lado/approval-bundles?sessionId=mer-orch-1", ""},
		{"GET", "/api/v1/lado/approval-bundles/lado-bundle-1", ""},
		{"POST", "/api/v1/lado/approval-bundles/lado-bundle-1/approve", `{}`},
		{"POST", "/api/v1/lado/approval-bundles/lado-bundle-1/dismiss", ""},
	} {
		body, status, _ := doRequest(t, srv, route.method, route.path, route.body)
		wantLadoErrorCode(t, body, status, http.StatusNotImplemented, "NOT_IMPLEMENTED")
	}
}

// A proposal reaches the service as the orchestrator sent it and answers
// the bundle with what the card shows of each item.
func TestLadoAPI_ProposeBundle(t *testing.T) {
	svc := &fakeLadoBundles{}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoBundles: svc})

	body, status, _ := doRequest(t, srv, "POST", "/api/v1/lado/approval-bundles",
		`{"sessionId":"mer-orch-1","stages":[["#1"],["lado-task-2"]],"after":["#9"],"note":"1차 뒤 2차"}`)
	if status != http.StatusCreated {
		t.Fatalf("POST = %d %s", status, body)
	}
	want := ladobundle.ProposeInput{SessionID: "mer-orch-1", Stages: [][]string{{"#1"}, {"lado-task-2"}}, After: []string{"#9"}, Note: "1차 뒤 2차"}
	if len(svc.proposed) != 1 || !reflect.DeepEqual(svc.proposed[0], want) {
		t.Fatalf("service got %+v, want %+v", svc.proposed, want)
	}
	var got controllers.LadoApprovalBundleResponse
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	if got.ID != "lado-bundle-1" || got.State != "proposed" || got.SupersededCount != 1 || got.DecidedAt != nil ||
		len(got.After) != 1 || got.After[0].Issue != "github:o/r#9" || len(got.Items) != 2 {
		t.Fatalf("bundle = %+v", got)
	}
	first := got.Items[0]
	if first.Stage != 1 || first.RevisionNumber != 2 || first.Risk != "high" || first.Parts != 3 || !first.IssueChanged ||
		!first.Current || !first.Approvable || first.SHA256 != "sha-1" || first.ApprovalID != "" {
		t.Fatalf("first item = %+v", first)
	}

	calls := svc.calls
	body, status, _ = doRequest(t, srv, "POST", "/api/v1/lado/approval-bundles", `{"stages":[["#1"]]}`)
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, domain.LadoBundleInvalid)
	body, status, _ = doRequest(t, srv, "POST", "/api/v1/lado/approval-bundles", `{"sessionId":"mer-orch-1","stages":[["#1"]],"approve":true}`)
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, "INVALID_JSON")
	if svc.calls != calls {
		t.Fatalf("the service was called for a refused proposal")
	}
}

// Only a live Chat orchestrator of a LADO project proposes; the service's
// refusals keep their codes.
func TestLadoAPI_ProposeBundleRefusesOtherSessions(t *testing.T) {
	svc := &fakeLadoBundles{refuse: map[domain.SessionID]error{
		"mer-orch-tui":   apierr.Conflict(domain.LadoBundleTerminalOrchestrator, "terminal", nil),
		"mer-orch-ended": apierr.New(apierr.KindForbidden, domain.LadoBundleNotOrchestrator, "ended", nil),
		"other-orch-1":   apierr.Conflict(domain.LadoBundleNotLadoProject, "not lado", nil),
	}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoBundles: svc})
	for session, want := range map[string]struct {
		status int
		code   string
	}{
		"mer-orch-tui":   {http.StatusConflict, domain.LadoBundleTerminalOrchestrator},
		"mer-orch-ended": {http.StatusForbidden, domain.LadoBundleNotOrchestrator},
		"other-orch-1":   {http.StatusConflict, domain.LadoBundleNotLadoProject},
	} {
		body, status, _ := doRequest(t, srv, "POST", "/api/v1/lado/approval-bundles", `{"sessionId":"`+session+`","stages":[["#1"]]}`)
		wantLadoErrorCode(t, body, status, want.status, want.code)
	}
	if len(svc.proposed) != 0 {
		t.Fatalf("proposed = %+v", svc.proposed)
	}
}

func TestLadoAPI_ListAndGetBundles(t *testing.T) {
	svc := &fakeLadoBundles{}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoBundles: svc})

	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/approval-bundles", "")
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, domain.LadoBundleInvalid)

	body, status, _ = doRequest(t, srv, "GET", "/api/v1/lado/approval-bundles?sessionId=mer-orch-1", "")
	if status != http.StatusOK {
		t.Fatalf("GET list = %d %s", status, body)
	}
	var list controllers.LadoApprovalBundleListResponse
	if err := json.Unmarshal(body, &list); err != nil || len(list.Bundles) != 1 || list.Bundles[0].ID != "lado-bundle-1" {
		t.Fatalf("list = %s (%v)", body, err)
	}
	if !reflect.DeepEqual(svc.listed, []domain.SessionID{"mer-orch-1"}) {
		t.Fatalf("listed = %v", svc.listed)
	}

	body, status, _ = doRequest(t, srv, "GET", "/api/v1/lado/approval-bundles/lado-bundle-1", "")
	if status != http.StatusOK {
		t.Fatalf("GET = %d %s", status, body)
	}
	body, status, _ = doRequest(t, srv, "GET", "/api/v1/lado/approval-bundles/lado-bundle-x", "")
	wantLadoErrorCode(t, body, status, http.StatusNotFound, domain.LadoBundleNotFound)
}

// Approving needs the desktop app's presence proof: without it, or without a
// verifier, the service is never called.
func TestLadoAPI_ApproveBundleNeedsPresence(t *testing.T) {
	const path = "/api/v1/lado/approval-bundles/lado-bundle-1/approve"
	const body = `{"items":[{"revisionId":"rev-2","sha256":"sha-2","policySha256":"policy","stage":1}],"dropWaits":["lado-task-1"]}`

	svc := &fakeLadoBundles{}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoBundles: svc, LadoPresence: presenceVerifier()})
	out, status, _ := doRequest(t, srv, "POST", path, body)
	wantLadoErrorCode(t, out, status, http.StatusForbidden, "LADO_PRESENCE_REQUIRED")

	// A proof over other bytes does not cover this body.
	out, status = signedRequest(t, srv, "POST", path, `{"items":[]}`, body)
	if status != http.StatusForbidden {
		t.Fatalf("a proof over another body = %d %s", status, out)
	}
	// A proof for another bundle does not approve this one.
	req, err := http.NewRequest(http.MethodPost, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ladopresence.Header, ladopresence.Sign(ladopresence.Key(presenceToken), "POST",
		"/api/v1/lado/approval-bundles/lado-bundle-2/approve", []byte(body), "AAAAAAAAAAAAAAAAAAAAAA", presenceNow.Add(time.Minute)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("a proof signed for another bundle = %d", resp.StatusCode)
	}

	unverified := &fakeLadoBundles{}
	srv = newLadoTestServer(t, httpd.APIDeps{LadoBundles: unverified})
	out, status = signedRequest(t, srv, "POST", path, body, body)
	wantLadoErrorCode(t, out, status, http.StatusForbidden, "LADO_PRESENCE_UNAVAILABLE")

	if svc.calls != 0 || unverified.calls != 0 {
		t.Fatalf("the service was called %d and %d times for unproven approvals", svc.calls, unverified.calls)
	}
}

// A signed approval reaches the service with the proof for this bundle and
// the developer's choice as sent, and answers each item's approval.
func TestLadoAPI_ApproveBundle(t *testing.T) {
	const path = "/api/v1/lado/approval-bundles/lado-bundle-1/approve"
	const body = `{"items":[{"revisionId":"rev-2","sha256":"sha-2","policySha256":"policy","stage":1}],"dropWaits":["lado-task-9"]}`
	presence := &recordingPresence{}
	svc := &fakeLadoBundles{}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoBundles: svc, LadoPresence: presence})

	out, status := signedRequest(t, srv, "POST", path, body, body)
	if status != http.StatusOK {
		t.Fatalf("approve = %d %s", status, out)
	}
	if presence.action != domain.LadoPresenceBundleApprove || presence.subject != "lado-bundle-1" || string(presence.body) != body {
		t.Fatalf("presence checked %q on %q over %s", presence.action, presence.subject, presence.body)
	}
	if len(svc.approved) != 1 {
		t.Fatalf("approved = %+v", svc.approved)
	}
	in := svc.approved[0]
	wantItems := []ladobundle.Choice{{RevisionID: "rev-2", SHA256: "sha-2", PolicySHA256: "policy", Stage: 1}}
	if in.BundleID != "lado-bundle-1" || !reflect.DeepEqual(in.Items, wantItems) ||
		!reflect.DeepEqual(in.DropWaits, []domain.LadoTaskID{"lado-task-9"}) || in.Proof.SubjectID != "lado-bundle-1" {
		t.Fatalf("service got %+v", in)
	}
	var got controllers.LadoApprovalBundleApproveResponse
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("decode %s: %v", out, err)
	}
	if got.Bundle.State != "approved" || got.Bundle.DecidedAt == nil || got.Bundle.Items[1].ApprovalID != "approval-2" ||
		len(got.Approvals) != 1 || got.Approvals[0].ApprovalID != "approval-2" || !reflect.DeepEqual(got.Approvals[0].WaitsFor, []string{"lado-task-1"}) {
		t.Fatalf("approve answered %+v", got)
	}

	out, status = signedRequest(t, srv, "POST", path, `{"items":[],"approveAll":true}`, `{"items":[],"approveAll":true}`)
	wantLadoErrorCode(t, out, status, http.StatusBadRequest, "INVALID_JSON")
}

func TestLadoAPI_DismissBundle(t *testing.T) {
	svc := &fakeLadoBundles{}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoBundles: svc})
	body, status, _ := doRequest(t, srv, "POST", "/api/v1/lado/approval-bundles/lado-bundle-1/dismiss", "")
	if status != http.StatusOK {
		t.Fatalf("dismiss = %d %s", status, body)
	}
	var got controllers.LadoApprovalBundleResponse
	if err := json.Unmarshal(body, &got); err != nil || got.State != "dismissed" {
		t.Fatalf("dismiss answered %s (%v)", body, err)
	}
}
