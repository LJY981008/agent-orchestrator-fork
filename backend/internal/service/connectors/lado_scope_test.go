package connectors

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

// sessionKinds answers SetLadoSessionKind from a table: a session missing
// from it does not exist, and "broken" fails to read.
func sessionKinds(kinds map[string]bool) func(context.Context, string) (bool, error) {
	return func(_ context.Context, id string) (bool, error) {
		if id == "broken" {
			return false, errors.New("database is locked")
		}
		orchestrator, ok := kinds[id]
		if !ok {
			return false, errors.New("no such session")
		}
		return orchestrator, nil
	}
}

func countingUpstream(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"tools":[]}}`))
	}))
	t.Cleanup(upstream.Close)
	return upstream, &hits
}

func sessionEntry(t *testing.T, svc *Service, sessionID, key string) (url, token string) {
	t.Helper()
	for _, entry := range svc.ForSession(t.Context(), SessionInput{SessionID: sessionID, ProjectID: "demo"}) {
		token = entry.Headers["Authorization"]
		if entry.Name == key {
			return entry.URL, token
		}
	}
	if token == "" {
		tok, err := svc.sessionToken(sessionID)
		if err != nil {
			t.Fatal(err)
		}
		token = "Bearer " + tok
	}
	return "", token
}

func TestAnOldFileWithoutLadoGivesTheConnectorToEverySession(t *testing.T) {
	upstream, hits := countingUpstream(t)
	svc, daemon := newProxiedService(t)
	raw := fmt.Sprintf(`{"version":1,"connectors":[
		{"id":"c1","key":"remote","name":"remote","transport":"http","url":%q,"auth":"none","enabled":true,"status":"connected","createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z"},
		{"id":"c2","key":"local","name":"local","transport":"stdio","command":"run","auth":"none","enabled":true,"status":"connected","createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z"}]}`,
		upstream.URL+"/mcp")
	if err := os.WriteFile(svc.path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	svc.SetLadoSessionKind(sessionKinds(map[string]bool{"orch": true, "work": false}))
	for _, id := range []string{"orch", "work"} {
		servers := svc.ForSession(t.Context(), SessionInput{SessionID: id, ProjectID: "demo"})
		if len(servers) != 2 {
			t.Fatalf("%s got %+v", id, servers)
		}
		token := servers[0].Headers["Authorization"]
		if status, body := proxyPost(t, daemon.URL+proxyPrefix+id+"/connectors/remote", token, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); status != http.StatusOK || strings.Contains(body, "no connector named") {
			t.Fatalf("%s call = %d %s", id, status, body)
		}
		if status, body := launchGet(t, daemon.URL+proxyPrefix+id+"/connectors/local/launch", token); status != http.StatusOK {
			t.Fatalf("%s launch = %d %s", id, status, body)
		}
	}
	if hits.Load() != 2 {
		t.Fatalf("upstream requests = %d", hits.Load())
	}
	if got, _ := svc.Get(t.Context(), "remote"); got.Lado.Receivers != ReceiversAll {
		t.Fatalf("receivers of an old connector = %q", got.Lado.Receivers)
	}
}

func TestAnOrchestratorConnectorReachesOnlyOrchestrators(t *testing.T) {
	upstream, hits := countingUpstream(t)
	svc, daemon := newProxiedService(t)
	ctx := t.Context()
	for _, in := range []Input{
		{Key: "remote", Transport: TransportHTTP, URL: upstream.URL + "/mcp", Auth: AuthNone, Receivers: ReceiversOrchestrator},
		{Key: "local", Transport: TransportStdio, Command: "run", Receivers: ReceiversOrchestrator},
		{Key: "shared", Transport: TransportStdio, Command: "run"},
	} {
		if _, err := svc.Create(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	// No lookup set: nobody is an orchestrator.
	if servers := svc.ForSession(ctx, SessionInput{SessionID: "orch", ProjectID: "demo"}); len(servers) != 1 || servers[0].Name != "shared" {
		t.Fatalf("without a lookup = %+v", servers)
	}
	svc.SetLadoSessionKind(sessionKinds(map[string]bool{"orch": true, "work": false, "bot": false, "sub": false}))
	servers := svc.ForSession(ctx, SessionInput{SessionID: "orch", ProjectID: "demo"})
	if len(servers) != 3 {
		t.Fatalf("orchestrator got %+v", servers)
	}
	call := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	if status, body := proxyPost(t, servers[0].URL, servers[0].Headers["Authorization"], call); status != http.StatusOK || strings.Contains(body, "no connector named") {
		t.Fatalf("orchestrator call = %d %s", status, body)
	}
	if hits.Load() != 1 {
		t.Fatalf("upstream requests = %d", hits.Load())
	}
	for _, id := range []string{"work", "bot", "sub", "broken", "missing"} {
		got := svc.ForSession(ctx, SessionInput{SessionID: id, ProjectID: "demo"})
		if len(got) != 1 || got[0].Name != "shared" {
			t.Fatalf("%s got %+v", id, got)
		}
		_, token := sessionEntry(t, svc, id, "shared")
		status, body := proxyPost(t, daemon.URL+proxyPrefix+id+"/connectors/remote", token, call)
		if status != http.StatusOK || !strings.Contains(body, "This session has no connector named remote.") {
			t.Fatalf("%s call = %d %s", id, status, body)
		}
		if status, body := launchGet(t, daemon.URL+proxyPrefix+id+"/connectors/local/launch", token); status != http.StatusForbidden || strings.Contains(body, "run") {
			t.Fatalf("%s launch = %d %s", id, status, body)
		}
		if status, _ := launchGet(t, daemon.URL+proxyPrefix+id+"/connectors/shared/launch", token); status != http.StatusOK {
			t.Fatalf("%s shared launch = %d", id, status)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("a refused session reached the server: %d requests", hits.Load())
	}
}

func TestNewConnectorPathsSaveTheirReceivers(t *testing.T) {
	ctx := context.Background()
	svc, _ := proposalService(t)
	plain, err := svc.Create(ctx, Input{Key: "plain", Transport: TransportStdio, Command: "x"})
	if err != nil || plain.Lado.Receivers != ReceiversAll {
		t.Fatalf("plain create = %+v, %v", plain.Lado, err)
	}
	raw, err := os.ReadFile(svc.path)
	if err != nil || strings.Contains(string(raw), `"lado"`) {
		t.Fatalf("a connector without LADO settings wrote a lado object: %s, %v", raw, err)
	}
	proposal, err := svc.Propose(ctx, ProposalInput{SessionID: "ao-1", Name: "Sentry", Transport: TransportHTTP, URL: "https://mcp.sentry.dev/mcp"})
	if err != nil {
		t.Fatal(err)
	}
	if _, created, err := svc.ApproveProposal(ctx, proposal.ID, nil, nil); err != nil || created.Lado.Receivers != ReceiversOrchestrator {
		t.Fatalf("approved proposal = %+v, %v", created.Lado, err)
	}
	if _, err := svc.Create(ctx, Input{Key: "odd", Transport: TransportStdio, Command: "x", Receivers: "workers"}); errCode(err) != "INVALID_CONNECTOR_RECEIVERS" {
		t.Fatalf("an unknown receivers value = %v", err)
	}

	sourceHome(t)
	imports := New(t.TempDir(), "http://127.0.0.1:1")
	candidates, err := imports.ImportCandidates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var id string
	for _, candidate := range candidates {
		if candidate.Key == "files" {
			id = candidate.ID
		}
	}
	added, err := imports.Import(ctx, []string{id}, map[string]map[string]string{id: {"FILES_TOKEN": "typed"}})
	if err != nil || len(added) != 1 || added[0].Lado.Receivers != ReceiversOrchestrator {
		t.Fatalf("import = %+v, %v", added, err)
	}
}

func TestAnUpdateKeepsTheLadoSettings(t *testing.T) {
	ctx := context.Background()
	svc := New(t.TempDir(), "http://127.0.0.1:3001")
	created, err := svc.Create(ctx, Input{
		Name: "Slack", Transport: TransportHTTP, URL: "https://mcp.slack.com/mcp", Auth: AuthOAuth, Receivers: ReceiversOrchestrator,
		App: &AppInput{ClientID: "123.456", ClientSecret: "secret-marker-1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !created.Lado.Slack || created.Lado.AppClientID != "123.456" || !created.Lado.AppSecretSaved || created.Lado.Redirect != RedirectHTTP ||
		created.Lado.RedirectURL != "http://localhost:3001/oauth/mcp/callback" || created.Lado.RegisteredRedirectURL != created.Lado.RedirectURL {
		t.Fatalf("created = %+v", created.Lado)
	}
	if strings.Contains(fmt.Sprintf("%+v", created), "secret-marker-1") {
		t.Fatal("the public connector carries the client secret")
	}
	svc.mu.Lock()
	svc.records[0].Lado.Identity = &SlackIdentity{TeamID: "T1", UserID: "U1"}
	svc.records[0].Lado.Channels = map[string][]SlackChannel{"demo": {{ID: "C1", Name: "general"}}}
	svc.mu.Unlock()

	renamed, err := svc.Update(ctx, created.ID, Input{Name: "Slack work", Transport: TransportHTTP, URL: "https://mcp.slack.com/mcp", Auth: AuthOAuth})
	if err != nil || renamed.Lado.Receivers != ReceiversOrchestrator || renamed.Lado.AppClientID != "123.456" || !renamed.Lado.AppSecretSaved ||
		renamed.Lado.Identity == nil || renamed.Lado.Identity.TeamID != "T1" {
		t.Fatalf("renamed = %+v, %v", renamed.Lado, err)
	}
	svc.mu.Lock()
	channels := svc.records[0].ladoChannelsFor("demo")
	svc.mu.Unlock()
	if len(channels) != 1 || channels[0].ID != "C1" {
		t.Fatalf("channels after a rename = %+v", channels)
	}

	// The same client id without a secret keeps the secret; https changes the
	// target, so the status goes back to unchecked.
	svc.mu.Lock()
	svc.records[0].Status = StatusConnected
	svc.mu.Unlock()
	https, err := svc.Update(ctx, created.ID, Input{Name: "Slack work", Transport: TransportHTTP, URL: "https://mcp.slack.com/mcp", Auth: AuthOAuth,
		App: &AppInput{ClientID: "123.456", Redirect: RedirectHTTPS}})
	if err != nil || !https.Lado.AppSecretSaved || https.Lado.Redirect != RedirectHTTPS || https.Status != StatusUnchecked ||
		https.Lado.RedirectURL != "https://localhost:3001/oauth/mcp/callback" {
		t.Fatalf("https = %+v %s, %v", https.Lado, https.Status, err)
	}

	moved, err := svc.Update(ctx, created.ID, Input{Name: "Slack work", Transport: TransportHTTP, URL: "https://mcp.example.com/mcp", Auth: AuthOAuth})
	if err != nil || moved.Lado.Receivers != ReceiversOrchestrator || moved.Lado.AppClientID != "" || moved.Lado.Identity != nil || moved.Lado.Slack {
		t.Fatalf("moved = %+v, %v", moved.Lado, err)
	}
	svc.mu.Lock()
	left := svc.records[0].Lado
	svc.mu.Unlock()
	if left == nil || left.App != nil || left.Identity != nil || left.Channels != nil {
		t.Fatalf("lado after another host = %+v", left)
	}
}

func TestTheRedirectAddressFollowsTheDaemonPort(t *testing.T) {
	ctx := context.Background()
	svc := New(t.TempDir(), "http://127.0.0.1:3001")
	created, err := svc.Create(ctx, Input{Name: "Slack", Transport: TransportHTTP, URL: "https://mcp.slack.com/mcp", Auth: AuthOAuth,
		App: &AppInput{ClientID: "123.456"}})
	if err != nil {
		t.Fatal(err)
	}
	if created.Lado.AppSecretSaved {
		t.Fatalf("no secret was given: %+v", created.Lado)
	}
	svc.SetBaseURL("http://127.0.0.1:4555")
	got, err := svc.Get(ctx, created.ID)
	if err != nil || got.Lado.RedirectURL != "http://localhost:4555/oauth/mcp/callback" || got.Lado.RegisteredRedirectURL != "http://localhost:3001/oauth/mcp/callback" {
		t.Fatalf("after a port change = %+v, %v", got.Lado, err)
	}
	for _, app := range []AppInput{{ClientID: "has space"}, {ClientID: "ok", ClientSecret: "bad\nsecret"}, {ClientID: "ok", Redirect: "ftp"}} {
		if _, err := svc.Create(ctx, Input{Name: "Bad" + app.ClientID, Transport: TransportHTTP, URL: "https://mcp.slack.com/v2/mcp", Auth: AuthOAuth, App: &app}); errCode(err) != "INVALID_CONNECTOR_APP" {
			t.Fatalf("app %+v = %v", app, err)
		}
	}
	if _, err := svc.Create(ctx, Input{Name: "Keyed", Transport: TransportHTTP, URL: "https://mcp.slack.com/v3/mcp", Auth: AuthNone, App: &AppInput{ClientID: "1"}}); errCode(err) != "INVALID_CONNECTOR_APP" {
		t.Fatalf("an app without OAuth = %v", err)
	}
}

func TestSlackHostMatchesTheDomainAndItsSubdomains(t *testing.T) {
	svc := New(t.TempDir(), "http://127.0.0.1:1")
	if slackTestServer != "" || svc.slackDomain != "slack.com" || svc.slackAPI != "https://slack.com/api" {
		t.Fatalf("a normal build uses %q %q %q", slackTestServer, svc.slackDomain, svc.slackAPI)
	}
	for raw, want := range map[string]bool{
		"https://mcp.slack.com/mcp": true, "https://slack.com/mcp": true, "https://MCP.Slack.COM./mcp": true,
		"https://notslack.com/mcp": false, "https://slack.com.evil.example/mcp": false, "not a url": false,
	} {
		if got := svc.slackHost(raw); got != want {
			t.Errorf("slackHost(%q) = %v", raw, got)
		}
	}
	domain, api := slackDefaults("http://127.0.0.1:8765/")
	if domain != "127.0.0.1" || api != "http://127.0.0.1:8765/api" {
		t.Fatalf("test server defaults = %q %q", domain, api)
	}
}
