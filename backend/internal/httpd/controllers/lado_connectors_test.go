package controllers_test

// LADO fork (issue #253): the routes that change who may use a connector and
// approve a Slack draft need the desktop app's proof over the exact request.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/connectors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
)

const ladoSecretMarker = "SECRET-MARKER-253"

// nonceRecorder stands in for the store: a nonce is good once.
type nonceRecorder struct {
	mu     sync.Mutex
	used   map[string]bool
	events []domain.LadoAuditEvent
}

func (r *nonceRecorder) record(_ context.Context, proof *domain.LadoPresenceProof, event domain.LadoAuditEvent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.used == nil {
		r.used = map[string]bool{}
	}
	if r.used[proof.Nonce] {
		return domain.ErrLadoPresenceReplayed
	}
	r.used[proof.Nonce] = true
	r.events = append(r.events, event)
	return nil
}

func newLadoConnectorServer(t *testing.T, svc controllers.ConnectorService, presence controllers.LadoPresence) *httptest.Server {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	deps := httpd.APIDeps{Connectors: svc}
	if presence != nil {
		deps.LadoPresence = presence
	}
	srv := httptest.NewServer(httpd.NewRouterWithControl(config.Config{}, log, nil, deps, httpd.ControlDeps{}))
	t.Cleanup(srv.Close)
	return srv
}

// ladoSigned sends body with a proof signed over signedBody with nonce.
func ladoSigned(t *testing.T, srv *httptest.Server, method, path, signedBody, body, nonce string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if nonce != "" {
		req.Header.Set(ladopresence.Header, ladopresence.Sign(ladopresence.Key(presenceToken), method, path, []byte(signedBody), nonce, presenceNow.Add(time.Minute)))
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func accessOf(t *testing.T, srv *httptest.Server, key string) controllers.LadoConnectorAccessResponse {
	t.Helper()
	status, body := connectorCall(t, srv, http.MethodGet, "/api/v1/lado/connectors/"+key+"/access", "")
	if status != http.StatusOK {
		t.Fatalf("GET access = %d %s", status, body)
	}
	var out controllers.LadoConnectorAccessResponse
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return out
}

func TestLadoConnectorAccessNeedsAFreshProofOverTheSameBody(t *testing.T) {
	svc := connectorsOn(t)
	recorder := &nonceRecorder{}
	svc.SetLadoRecorder(recorder.record)
	srv := newLadoConnectorServer(t, svc, presenceVerifier())
	if status, body := connectorCall(t, srv, http.MethodPost, "/api/v1/connectors", `{"name":"slack","transport":"http","url":"https://mcp.slack.com/mcp","auth":"oauth"}`); status != http.StatusCreated {
		t.Fatalf("create = %d %s", status, body)
	}
	// The key "slack" must reach the access route, not the drafts routes.
	before := accessOf(t, srv, "slack")
	if before.Receivers != "orchestrator" || !before.Slack || len(before.Channels) != 0 {
		t.Fatalf("access of a new connector = %+v", before)
	}
	const path = "/api/v1/lado/connectors/slack/access"
	change := `{"receivers":"all","channels":{"demo":[{"id":"C0ALLOWED","name":"partner"}]},"baseSha256":"` + before.SHA256 + `"}`
	unchanged := func(step string) {
		t.Helper()
		if got := accessOf(t, srv, "slack"); got.SHA256 != before.SHA256 || got.Receivers != "orchestrator" || len(got.Channels) != 0 {
			t.Fatalf("%s changed the access: %+v", step, got)
		}
	}

	if status, body := ladoSigned(t, srv, http.MethodPut, path, "", change, ""); status != http.StatusForbidden || !strings.Contains(body, "LADO_PRESENCE_REQUIRED") {
		t.Fatalf("no proof = %d %s", status, body)
	}
	unchanged("no proof")
	other := strings.Replace(change, `"all"`, `"orchestrator"`, 1)
	if status, body := ladoSigned(t, srv, http.MethodPut, path, other, change, "AAAAAAAAAAAAAAAAAAAAAA"); status != http.StatusForbidden || !strings.Contains(body, "LADO_PRESENCE_INVALID") {
		t.Fatalf("a proof over another body = %d %s", status, body)
	}
	unchanged("a proof over another body")
	if status, body := ladoSigned(t, srv, "PUT", "/api/v1/lado/connectors/other/access", change, change, "AAAAAAAAAAAAAAAAAAAAAB"); status != http.StatusNotFound {
		t.Fatalf("an unknown connector = %d %s", status, body)
	}

	status, body := ladoSigned(t, srv, http.MethodPut, path, change, change, "AAAAAAAAAAAAAAAAAAAAAC")
	if status != http.StatusOK || !strings.Contains(body, `"receivers":"all"`) || !strings.Contains(body, `"C0ALLOWED"`) {
		t.Fatalf("a proved change = %d %s", status, body)
	}
	after := accessOf(t, srv, "slack")
	if len(recorder.events) != 1 || recorder.events[0].Action != connectors.AuditAccessChanged || recorder.events[0].Actor != "human" {
		t.Fatalf("audit = %+v", recorder.events)
	}

	// The same proof again, for another change signed with the same nonce.
	again := `{"receivers":"orchestrator","channels":{},"baseSha256":"` + after.SHA256 + `"}`
	if status, body := ladoSigned(t, srv, http.MethodPut, path, again, again, "AAAAAAAAAAAAAAAAAAAAAC"); status != http.StatusForbidden || !strings.Contains(body, "LADO_PRESENCE_REPLAYED") {
		t.Fatalf("a reused proof = %d %s", status, body)
	}
	if got := accessOf(t, srv, "slack"); got.SHA256 != after.SHA256 {
		t.Fatalf("a reused proof changed the access: %+v", got)
	}
	// A change made from a stale view is refused before any proof is used.
	if status, body := ladoSigned(t, srv, http.MethodPut, path, change, change, "AAAAAAAAAAAAAAAAAAAAAD"); status != http.StatusConflict || !strings.Contains(body, "LADO_CONNECTOR_ACCESS_CHANGED") {
		t.Fatalf("a stale base = %d %s", status, body)
	}
}

func TestLadoConnectorAccessWithoutTheDesktopAppIsRefused(t *testing.T) {
	svc := connectorsOn(t)
	svc.SetLadoRecorder((&nonceRecorder{}).record)
	srv := newLadoConnectorServer(t, svc, nil)
	if status, body := connectorCall(t, srv, http.MethodPost, "/api/v1/connectors", `{"name":"notion","transport":"http","url":"https://mcp.notion.com/mcp"}`); status != http.StatusCreated {
		t.Fatalf("create = %d %s", status, body)
	}
	before := accessOf(t, srv, "notion")
	if before.Slack || before.Receivers != "orchestrator" {
		t.Fatalf("access = %+v", before)
	}
	change := `{"receivers":"all","baseSha256":"` + before.SHA256 + `"}`
	if status, body := ladoSigned(t, srv, http.MethodPut, "/api/v1/lado/connectors/notion/access", change, change, "AAAAAAAAAAAAAAAAAAAAAA"); status != http.StatusForbidden || !strings.Contains(body, "LADO_PRESENCE_UNAVAILABLE") {
		t.Fatalf("no verifier = %d %s", status, body)
	}
	if got := accessOf(t, srv, "notion"); got.Receivers != "orchestrator" {
		t.Fatalf("access changed: %+v", got)
	}
}

// draftService is the real connector service with one Slack draft whose
// approval follows the service's order: pending only, the proof, the
// one-time record, then exactly one send.
type draftService struct {
	*connectors.Service
	mu     sync.Mutex
	draft  connectors.SlackDraft
	used   map[string]bool
	sends  int
	denied int
}

func newDraftService(t *testing.T) *draftService {
	t.Helper()
	at := presenceNow
	return &draftService{
		Service: connectorsOn(t),
		used:    map[string]bool{},
		draft: connectors.SlackDraft{
			ID: "draft-1", SessionID: "orch-1", ProjectID: "demo", ConnectorID: "c1", ConnectorName: "Slack",
			Identity: connectors.SlackIdentity{TeamID: "T1", TeamName: "Acme", UserID: "U1", UserName: "dev"},
			Channel:  connectors.SlackChannel{ID: "C0ALLOWED", Name: "partner"}, Thread: "1700000000.000100",
			Text: "line one\nline two", SHA256: strings.Repeat("a", 64), State: connectors.DraftPending,
			CreatedAt: at, ExpiresAt: at.Add(30 * time.Minute),
		},
	}
}

func (d *draftService) SlackDrafts(sessionID string) []connectors.SlackDraft {
	d.mu.Lock()
	defer d.mu.Unlock()
	if sessionID != d.draft.SessionID {
		return nil
	}
	return []connectors.SlackDraft{d.draft}
}

func (d *draftService) SlackDraft(id string) (connectors.SlackDraft, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if id != d.draft.ID {
		return connectors.SlackDraft{}, apierr.NotFound("SLACK_DRAFT_NOT_FOUND", "no such draft")
	}
	return d.draft, nil
}

func (d *draftService) DeclineSlackDraft(id string) (connectors.SlackDraft, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if id != d.draft.ID {
		return connectors.SlackDraft{}, apierr.NotFound("SLACK_DRAFT_NOT_FOUND", "no such draft")
	}
	if d.draft.State != connectors.DraftPending {
		return connectors.SlackDraft{}, apierr.Conflict("SLACK_DRAFT_NOT_PENDING", "not pending", nil)
	}
	d.draft.State = connectors.DraftDeclined
	return d.draft, nil
}

func (d *draftService) ApproveSlackDraftAsHuman(_ context.Context, id, sha string, presence connectors.Presence) (connectors.SlackDraft, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if id != d.draft.ID {
		return connectors.SlackDraft{}, apierr.NotFound("SLACK_DRAFT_NOT_FOUND", "no such draft")
	}
	if d.draft.State != connectors.DraftPending {
		return connectors.SlackDraft{}, apierr.Conflict("SLACK_DRAFT_NOT_PENDING", "not pending", nil)
	}
	if sha != d.draft.SHA256 {
		return connectors.SlackDraft{}, apierr.Conflict("SLACK_DRAFT_CHANGED", "changed", nil)
	}
	proof, err := presence(domain.LadoPresenceSlackSend, domain.LadoSlackSendSubject(d.draft.ID, d.draft.SHA256))
	if err != nil {
		d.denied++
		return connectors.SlackDraft{}, err
	}
	if proof.SubjectID != d.draft.ID+":"+d.draft.SHA256 || proof.Action != domain.LadoPresenceSlackSend {
		return connectors.SlackDraft{}, apierr.Forbidden("TEST_WRONG_SUBJECT", proof.SubjectID)
	}
	if d.used[proof.Nonce] {
		d.denied++
		return connectors.SlackDraft{}, ladopresence.Replayed()
	}
	d.used[proof.Nonce] = true
	d.sends++
	d.draft.State = connectors.DraftSending
	return d.draft, nil
}

func TestLadoSlackDraftApprovalNeedsTheDesktopProof(t *testing.T) {
	svc := newDraftService(t)
	srv := newLadoConnectorServer(t, svc, presenceVerifier())
	const path = "/api/v1/lado/connectors/slack/drafts/draft-1/approve"
	approve := `{"sha256":"` + svc.draft.SHA256 + `"}`

	if status, body := ladoSigned(t, srv, http.MethodPost, path, "", approve, ""); status != http.StatusForbidden || !strings.Contains(body, "LADO_PRESENCE_REQUIRED") {
		t.Fatalf("no proof = %d %s", status, body)
	}
	if status, body := ladoSigned(t, srv, http.MethodPost, path, `{"sha256":"other"}`, approve, "AAAAAAAAAAAAAAAAAAAAAA"); status != http.StatusForbidden || !strings.Contains(body, "LADO_PRESENCE_INVALID") {
		t.Fatalf("a proof over another body = %d %s", status, body)
	}
	// A proof signed for another draft's route does not approve this one.
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+path, strings.NewReader(approve))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(ladopresence.Header, ladopresence.Sign(ladopresence.Key(presenceToken), http.MethodPost,
		"/api/v1/lado/connectors/slack/drafts/draft-2/approve", []byte(approve), "AAAAAAAAAAAAAAAAAAAAAA", presenceNow.Add(time.Minute)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(raw), "LADO_PRESENCE_INVALID") {
		t.Fatalf("a proof for another draft's route = %d %s", resp.StatusCode, raw)
	}
	if status, body := ladoSigned(t, srv, http.MethodPost, path, `{}`, `{}`, "AAAAAAAAAAAAAAAAAAAAAA"); status != http.StatusBadRequest {
		t.Fatalf("no sha256 = %d %s", status, body)
	}
	if svc.sends != 0 || svc.draft.State != connectors.DraftPending {
		t.Fatalf("a refused approval sent: sends=%d state=%s", svc.sends, svc.draft.State)
	}

	// Two approvals at once, each with its own proof: one sends.
	var wg sync.WaitGroup
	statuses := make([]int, 2)
	for i, nonce := range []string{"BBBBBBBBBBBBBBBBBBBBBB", "CCCCCCCCCCCCCCCCCCCCCC"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i], _ = ladoSigned(t, srv, http.MethodPost, path, approve, approve, nonce)
		}()
	}
	wg.Wait()
	ok := 0
	for _, status := range statuses {
		if status == http.StatusOK {
			ok++
		} else if status != http.StatusConflict {
			t.Fatalf("approval statuses = %v", statuses)
		}
	}
	if ok != 1 || svc.sends != 1 || svc.draft.State != connectors.DraftSending {
		t.Fatalf("approvals = %v, sends = %d, state = %s", statuses, svc.sends, svc.draft.State)
	}
	if status, body := ladoSigned(t, srv, http.MethodPost, path, approve, approve, "BBBBBBBBBBBBBBBBBBBBBB"); status != http.StatusConflict || svc.sends != 1 {
		t.Fatalf("approving a sent draft = %d %s, sends %d", status, body, svc.sends)
	}
}

func TestLadoSlackDraftReadAndDeclineNeedNoProof(t *testing.T) {
	svc := newDraftService(t)
	srv := newLadoConnectorServer(t, svc, presenceVerifier())
	if status, body := connectorCall(t, srv, http.MethodGet, "/api/v1/lado/connectors/slack/drafts", ""); status != http.StatusBadRequest || !strings.Contains(body, "INVALID_SESSION_ID") {
		t.Fatalf("list without a session = %d %s", status, body)
	}
	status, body := connectorCall(t, srv, http.MethodGet, "/api/v1/lado/connectors/slack/drafts?sessionId=orch-1", "")
	if status != http.StatusOK {
		t.Fatalf("list = %d %s", status, body)
	}
	var list controllers.ListLadoSlackDraftsResponse
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Drafts) != 1 {
		t.Fatalf("drafts = %+v", list.Drafts)
	}
	got := list.Drafts[0]
	if got.Text != "line one\nline two" || got.Identity.TeamName != "Acme" || got.Identity.UserName != "dev" ||
		got.Channel.ID != "C0ALLOWED" || got.Thread != "1700000000.000100" || got.State != "pending" || got.FinishedAt != nil {
		t.Fatalf("draft = %+v", got)
	}
	if status, body := connectorCall(t, srv, http.MethodGet, "/api/v1/lado/connectors/slack/drafts?sessionId=other", ""); status != http.StatusOK || !strings.Contains(body, `"drafts":[]`) {
		t.Fatalf("another session's list = %d %s", status, body)
	}
	if status, body := connectorCall(t, srv, http.MethodGet, "/api/v1/lado/connectors/slack/drafts/nope", ""); status != http.StatusNotFound {
		t.Fatalf("unknown draft = %d %s", status, body)
	}
	if status, body := connectorCall(t, srv, http.MethodPost, "/api/v1/lado/connectors/slack/drafts/draft-1/decline", ""); status != http.StatusOK || !strings.Contains(body, `"state":"declined"`) {
		t.Fatalf("decline = %d %s", status, body)
	}
	approve := `{"sha256":"` + svc.draft.SHA256 + `"}`
	if status, body := ladoSigned(t, srv, http.MethodPost, "/api/v1/lado/connectors/slack/drafts/draft-1/approve", approve, approve, "DDDDDDDDDDDDDDDDDDDDDD"); status != http.StatusConflict || svc.sends != 0 {
		t.Fatalf("approving a declined draft = %d %s, sends %d", status, body, svc.sends)
	}
	if !httpd.IsLANControlBlockedPathForTest("/api/v1/lado/connectors/slack/drafts/draft-1/approve") {
		t.Fatal("the approval must not answer on the remote listener")
	}
}

func TestLadoConnectorAppIsSavedWithoutShowingTheSecret(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := stubSignIn{connectorsOn(t)}
	srv := httptest.NewServer(httpd.NewRouterWithControl(config.Config{}, log, nil, httpd.APIDeps{Connectors: svc}, httpd.ControlDeps{}))
	t.Cleanup(srv.Close)

	status, body := connectorCall(t, srv, http.MethodGet, "/api/v1/lado/connectors/redirects", "")
	if status != http.StatusOK || !strings.Contains(body, `"http":"http://localhost:3001/oauth/mcp/callback"`) || !strings.Contains(body, `"https":"https://localhost:3001/oauth/mcp/callback"`) {
		t.Fatalf("redirects = %d %s", status, body)
	}
	status, body = connectorCall(t, srv, http.MethodPost, "/api/v1/connectors",
		`{"name":"slack","transport":"http","url":"https://mcp.slack.com/mcp","auth":"oauth","app":{"clientId":"123.456","clientSecret":"`+ladoSecretMarker+`","redirect":"http"}}`)
	if status != http.StatusCreated || strings.Contains(body, ladoSecretMarker) ||
		!strings.Contains(body, `"clientId":"123.456"`) || !strings.Contains(body, `"secretSaved":true`) ||
		!strings.Contains(body, `"redirectUrl":"http://localhost:3001/oauth/mcp/callback"`) || !strings.Contains(body, `"receivers":"orchestrator"`) {
		t.Fatalf("create with an app = %d %s", status, body)
	}
	for _, path := range []string{"/api/v1/connectors", "/api/v1/connectors/slack", "/api/v1/lado/connectors/slack/access"} {
		if status, body := connectorCall(t, srv, http.MethodGet, path, ""); status != http.StatusOK || strings.Contains(body, ladoSecretMarker) {
			t.Fatalf("GET %s = %d %s", path, status, body)
		}
	}
	// The sign-in uses the address registered in the Slack app.
	status, body = connectorCall(t, srv, http.MethodPost, "/api/v1/connectors/slack/connect", "")
	if status != http.StatusOK || !strings.Contains(body, `"callbackUrl":"http://localhost:3001/oauth/mcp/callback"`) || strings.Contains(body, ladoSecretMarker) {
		t.Fatalf("connect = %d %s", status, body)
	}
	// Clearing the secret keeps the app.
	status, body = connectorCall(t, srv, http.MethodPatch, "/api/v1/connectors/slack", `{"app":{"clientId":"123.456","clearSecret":true,"redirect":"https"}}`)
	if status != http.StatusOK || !strings.Contains(body, `"secretSaved":false`) || !strings.Contains(body, `"redirectUrl":"https://localhost:3001/oauth/mcp/callback"`) {
		t.Fatalf("clear the secret = %d %s", status, body)
	}
}

// The Slack app's redirect is http(s)://localhost:<port>; a browser may reach
// the daemon over 127.0.0.1 or [::1] (bindIPv6Loopback) with that Host.
func TestLadoSlackCallbackOnLocalhostPassesTheHostCheck(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(httpd.NewRouterWithControl(config.Config{}, log, nil, httpd.APIDeps{Connectors: stubSignIn{connectorsOn(t)}}, httpd.ControlDeps{}))
	t.Cleanup(srv.Close)
	call := func(host string) (int, string) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/oauth/mcp/callback?state=s1&code=c1", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		req.Header.Set("Sec-Fetch-Mode", "navigate")
		req.Header.Set("Sec-Fetch-Dest", "document")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw)
	}
	if status, body := call("localhost:3001"); status != http.StatusOK || !strings.Contains(body, "Signed in to Linear") {
		t.Fatalf("callback on localhost = %d %s", status, body)
	}
	if status, body := call("[::1]:3001"); status != http.StatusOK {
		t.Fatalf("callback on [::1] = %d %s", status, body)
	}
}
