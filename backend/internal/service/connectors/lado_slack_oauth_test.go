package connectors

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeSlack is a sign-in server shaped like Slack's MCP server: no dynamic
// registration, client_secret_post, Slack's token answers (ok, a "user"
// token type, ok:false errors with status 200) and auth.test.
type fakeSlack struct {
	*httptest.Server
	scopes       []string
	expiresIn    int
	refreshError atomic.Value
	authTestFail atomic.Bool
	refuseAll    atomic.Bool
	// handler, when set, answers /mcp after the sign-in check in place of
	// the echo server.
	handler    http.Handler
	registered atomic.Int32
	authorized atomic.Int32
	tokens     atomic.Int32

	mu    sync.Mutex
	forms []url.Values
}

func newFakeSlack(t *testing.T, scopes []string) *fakeSlack {
	t.Helper()
	fake := &fakeSlack{scopes: scopes, expiresIn: 3600}
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-slack", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "echo", Description: "Echo the text"},
		func(_ context.Context, _ *mcp.CallToolRequest, in echoInput) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: in.Text}}}, nil, nil
		})
	streamable := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	writeJSON := func(w http.ResponseWriter, body any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if fake.refuseAll.Load() || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer lab-ut-") {
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+fake.URL+`/.well-known/oauth-protected-resource"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if fake.handler != nil {
			fake.handler.ServeHTTP(w, r)
			return
		}
		streamable.ServeHTTP(w, r)
	})
	mux.HandleFunc("/.well-known/oauth-protected-resource", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"resource": fake.URL + "/mcp", "authorization_servers": []string{fake.URL}, "scopes_supported": fake.scopes})
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"issuer": fake.URL, "authorization_endpoint": fake.URL + "/oauth/v2_user/authorize",
			"token_endpoint": fake.URL + "/api/oauth.v2.user.access", "response_types_supported": []string{"code"},
			"grant_types_supported": []string{"authorization_code", "refresh_token"}, "code_challenge_methods_supported": []string{"S256"},
			"token_endpoint_auth_methods_supported": []string{"client_secret_post"}, "scopes_supported": fake.scopes,
		})
	})
	mux.HandleFunc("/register", func(w http.ResponseWriter, _ *http.Request) {
		fake.registered.Add(1)
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc("/oauth/v2_user/authorize", func(w http.ResponseWriter, _ *http.Request) {
		fake.authorized.Add(1)
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/api/oauth.v2.user.access", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		fake.mu.Lock()
		fake.forms = append(fake.forms, r.PostForm)
		fake.mu.Unlock()
		if code, _ := fake.refreshError.Load().(string); code != "" && r.PostForm.Get("grant_type") == "refresh_token" {
			writeJSON(w, map[string]any{"ok": false, "error": code})
			return
		}
		n := strconv.Itoa(int(fake.tokens.Add(1)))
		writeJSON(w, map[string]any{
			"ok": true, "access_token": "lab-ut-" + n, "token_type": "user", "scope": strings.Join(slackScopes, ","),
			"refresh_token": "lab-rt-" + n, "expires_in": fake.expiresIn, "user_id": "U1", "team": map[string]string{"id": "T1", "name": "Acme"},
		})
	})
	mux.HandleFunc("/api/auth.test", func(w http.ResponseWriter, r *http.Request) {
		if fake.authTestFail.Load() || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer lab-ut-") {
			writeJSON(w, map[string]any{"ok": false, "error": "invalid_auth"})
			return
		}
		writeJSON(w, map[string]any{"ok": true, "url": "https://acme.slack.com/", "team": "Acme", "team_id": "T1", "user": "dev", "user_id": "U1"})
	})
	fake.Server = httptest.NewServer(mux)
	t.Cleanup(fake.Close)
	return fake
}

func (f *fakeSlack) lastForm() url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.forms) == 0 {
		return nil
	}
	return f.forms[len(f.forms)-1]
}

// slackService is a service that treats the fake server as Slack.
func slackService(t *testing.T, fake *fakeSlack) (*Service, string) {
	t.Helper()
	dir := t.TempDir()
	svc := New(dir, testBaseURL)
	target, _ := url.Parse(fake.URL)
	svc.slackDomain, svc.slackAPI = target.Hostname(), fake.URL+"/api"
	return svc, dir
}

func TestASlackAppSignsInWithoutRegistrationAndOnlyItsScopes(t *testing.T) {
	const secretMarker = "SECRET-MARKER-a91f"
	for name, secret := range map[string]string{"with a secret": secretMarker, "without a secret": ""} {
		t.Run(name, func(t *testing.T) {
			fake := newFakeSlack(t, []string{"channels:history", "groups:history", "chat:write", "search:read", "im:history"})
			svc, dir := slackService(t, fake)
			ctx := context.Background()
			created, err := svc.Create(ctx, Input{Name: "slack", Transport: TransportHTTP, URL: fake.URL + "/mcp", Auth: AuthOAuth,
				App: &AppInput{ClientID: "app-1", ClientSecret: secret}})
			if err != nil {
				t.Fatal(err)
			}
			if !created.Lado.Slack || created.Lado.AppClientID != "app-1" || created.Lado.AppSecretSaved != (secret != "") {
				t.Fatalf("created = %+v", created.Lado)
			}
			page, err := svc.StartSignIn(ctx, created.ID)
			if err != nil || !strings.HasPrefix(page, fake.URL+"/oauth/v2_user/authorize?") {
				t.Fatalf("page = %q, %v", page, err)
			}
			query := mustParse(t, page).Query()
			scopes := strings.Fields(query.Get("scope"))
			slices.Sort(scopes)
			if query.Get("client_id") != "app-1" || strings.Join(scopes, " ") != "channels:history chat:write groups:history" ||
				query.Get("redirect_uri") != "http://localhost:3001/oauth/mcp/callback" || query.Get("code_challenge") == "" {
				t.Fatalf("sign-in page asks for %v", query)
			}
			done, err := svc.CompleteSignIn(ctx, query.Get("state"), "code-1", "", "")
			if err != nil {
				t.Fatal(err)
			}
			if fake.registered.Load() != 0 {
				t.Fatalf("the sign-in registered a client %d times", fake.registered.Load())
			}
			form := fake.lastForm()
			if form.Get("client_id") != "app-1" || form.Get("client_secret") != secret || form.Get("redirect_uri") != "http://localhost:3001/oauth/mcp/callback" {
				t.Fatalf("token request = %v", form)
			}
			if done.Status != StatusConnected || !done.SignedIn {
				t.Fatalf("after sign-in = %+v", done)
			}
			identity := done.Lado.Identity
			if identity == nil || identity.TeamID != "T1" || identity.TeamName != "Acme" || identity.UserID != "U1" || identity.UserName != "dev" || identity.CheckedAt.IsZero() {
				t.Fatalf("identity = %+v", identity)
			}
			listed, err := svc.List(ctx)
			if err != nil {
				t.Fatal(err)
			}
			shown, _ := json.Marshal([]any{created, done, listed})
			if strings.Contains(string(shown), secretMarker) || strings.Contains(string(shown), "lab-ut-") || strings.Contains(string(shown), "lab-rt-") {
				t.Fatalf("a secret or token is in a connector answer: %s", shown)
			}
			if secret != "" {
				raw, _ := os.ReadFile(filepath.Join(dir, fileName))
				if !strings.Contains(string(raw), secretMarker) {
					t.Fatal("the secret is not kept with the other connector secrets")
				}
			}
			if out, err := svc.SignOut(ctx, created.ID); err != nil || out.Lado.Identity != nil || out.Lado.AppClientID != "app-1" {
				t.Fatalf("after sign-out = %+v, %v", out.Lado, err)
			}
		})
	}
}

func TestAConnectorWithoutAnAppStillRegistersItself(t *testing.T) {
	fake := newFakeServer(t, true)
	svc := New(t.TempDir(), testBaseURL)
	ctx := context.Background()
	created, err := svc.Create(ctx, Input{Name: "fake", Transport: TransportHTTP, URL: fake.URL + "/mcp", Auth: AuthOAuth})
	if err != nil {
		t.Fatal(err)
	}
	page, err := svc.StartSignIn(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CompleteSignIn(ctx, signInState(t, page), "code-1", "", ""); err != nil {
		t.Fatal(err)
	}
	if fake.registered.Load() != 1 {
		t.Fatalf("registrations = %d", fake.registered.Load())
	}
}

func TestAnAppOnAnotherServerSignsInWithItsClientAndAllOfferedScopes(t *testing.T) {
	fake := newFakeServer(t, true)
	svc := New(t.TempDir(), testBaseURL)
	ctx := context.Background()
	created, err := svc.Create(ctx, Input{Name: "fake", Transport: TransportHTTP, URL: fake.URL + "/mcp", Auth: AuthOAuth,
		App: &AppInput{ClientID: "notion-app"}})
	if err != nil {
		t.Fatal(err)
	}
	page, err := svc.StartSignIn(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	query := mustParse(t, page).Query()
	if query.Get("client_id") != "notion-app" || query.Get("redirect_uri") != "http://localhost:3001/oauth/mcp/callback" {
		t.Fatalf("sign-in page asks for %v", query)
	}
	if _, err := svc.CompleteSignIn(ctx, query.Get("state"), "code-1", "", ""); err != nil {
		t.Fatal(err)
	}
	if fake.registered.Load() != 0 {
		t.Fatalf("registrations = %d", fake.registered.Load())
	}
}

func TestAMissingSlackScopeNamesTheMissingAndTheOfferedScopes(t *testing.T) {
	fake := newFakeSlack(t, []string{"channels:history", "chat:write", "search:read"})
	svc, _ := slackService(t, fake)
	ctx := context.Background()
	created, err := svc.Create(ctx, Input{Name: "slack", Transport: TransportHTTP, URL: fake.URL + "/mcp", Auth: AuthOAuth,
		App: &AppInput{ClientID: "app-1"}})
	if err != nil {
		t.Fatal(err)
	}
	page, err := svc.StartSignIn(ctx, created.ID)
	if page != "" || errCode(err) != "CONNECTOR_SIGNIN_FAILED" || !strings.Contains(err.Error(), "groups:history") ||
		!strings.Contains(err.Error(), "search:read") || strings.Contains(err.Error(), "chat:write;") {
		t.Fatalf("page %q, err = %v", page, err)
	}
	got, _ := svc.Get(ctx, created.ID)
	if !strings.Contains(got.StatusError, "groups:history") || !strings.Contains(got.StatusError, "channels:history, chat:write, search:read") {
		t.Fatalf("status error = %q", got.StatusError)
	}
	if fake.authorized.Load() != 0 || fake.tokens.Load() != 0 {
		t.Fatal("the sign-in went on without the scopes")
	}
}

func TestAnExpiredSlackSignInAsksToSignInAgain(t *testing.T) {
	fake := newFakeSlack(t, slackScopes)
	svc, _ := slackService(t, fake)
	ctx := context.Background()
	created, err := svc.Create(ctx, Input{Name: "slack", Transport: TransportHTTP, URL: fake.URL + "/mcp", Auth: AuthOAuth,
		App: &AppInput{ClientID: "app-1", ClientSecret: "s"}})
	if err != nil {
		t.Fatal(err)
	}
	page, err := svc.StartSignIn(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done, err := svc.CompleteSignIn(ctx, mustParse(t, page).Query().Get("state"), "code-1", "", ""); err != nil || !done.SignedIn {
		t.Fatalf("after sign-in = %+v, %v", done, err)
	}
	// The server refuses the token, so it is renewed, and Slack answers the
	// renewal the way it answers an expired sign-in.
	fake.refuseAll.Store(true)
	fake.refreshError.Store("invalid_refresh_token")
	got, err := svc.Test(ctx, created.ID)
	if err != nil || got.SignedIn || got.Status != StatusNeedsSignIn || got.Lado.Identity != nil {
		t.Fatalf("after Slack refused the renewal = %+v, %v", got, err)
	}
	if fake.lastForm().Get("grant_type") != "refresh_token" {
		t.Fatalf("last token request = %v", fake.lastForm())
	}
}

func TestAFailedIdentityCheckForgetsTheIdentity(t *testing.T) {
	fake := newFakeSlack(t, slackScopes)
	svc, _ := slackService(t, fake)
	ctx := context.Background()
	created, err := svc.Create(ctx, Input{Name: "slack", Transport: TransportHTTP, URL: fake.URL + "/mcp", Auth: AuthOAuth,
		App: &AppInput{ClientID: "app-1"}})
	if err != nil {
		t.Fatal(err)
	}
	page, err := svc.StartSignIn(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done, err := svc.CompleteSignIn(ctx, mustParse(t, page).Query().Get("state"), "code-1", "", ""); err != nil || done.Lado.Identity == nil {
		t.Fatalf("after sign-in = %+v, %v", done.Lado, err)
	}
	fake.authTestFail.Store(true)
	if got, err := svc.Test(ctx, created.ID); err != nil || got.Status != StatusConnected || got.Lado.Identity != nil {
		t.Fatalf("after a failed auth.test = %+v, %v", got.Lado, err)
	}
	fake.authTestFail.Store(false)
	if got, err := svc.Test(ctx, created.ID); err != nil || got.Lado.Identity == nil || got.Lado.Identity.UserID != "U1" {
		t.Fatalf("after a working auth.test = %+v, %v", got.Lado, err)
	}
}

func TestAnHTTPSRedirectFinishesFromItsPastedAddressOnly(t *testing.T) {
	fake := newFakeSlack(t, slackScopes)
	svc, _ := slackService(t, fake)
	ctx := context.Background()
	created, err := svc.Create(ctx, Input{Name: "slack", Transport: TransportHTTP, URL: fake.URL + "/mcp", Auth: AuthOAuth,
		App: &AppInput{ClientID: "app-1", Redirect: RedirectHTTPS}})
	if err != nil {
		t.Fatal(err)
	}
	page, err := svc.StartSignIn(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	query := mustParse(t, page).Query()
	if query.Get("redirect_uri") != "https://localhost:3001/oauth/mcp/callback" {
		t.Fatalf("redirect_uri = %q", query.Get("redirect_uri"))
	}
	state := query.Get("state")
	if _, err := svc.FinishFromAddress(ctx, created.ID, "http://127.0.0.1:3001/oauth/mcp/callback?code=c&state="+state); errCode(err) != "CONNECTOR_SIGNIN_ADDRESS" {
		t.Fatalf("the daemon's own address finished an https sign-in: %v", err)
	}
	done, err := svc.FinishFromAddress(ctx, created.ID, "https://localhost:3001/oauth/mcp/callback?code=code-1&state="+state)
	if err != nil || done.Status != StatusConnected {
		t.Fatalf("pasted address = %+v, %v", done, err)
	}
	if fake.lastForm().Get("redirect_uri") != "https://localhost:3001/oauth/mcp/callback" {
		t.Fatalf("token request = %v", fake.lastForm())
	}
}

func TestSlackTokenAnswersBecomeStandardOnes(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		in     string
		want   int
		fields map[string]any
	}{
		"expired":      {200, `{"ok":false,"error":"invalid_refresh_token"}`, 400, map[string]any{"error": "invalid_grant", "error_description": "invalid_refresh_token"}},
		"revoked":      {200, `{"ok":false,"error":"token_revoked"}`, 400, map[string]any{"error": "invalid_grant"}},
		"other error":  {200, `{"ok":false,"error":"ratelimited"}`, 400, map[string]any{"error": "ratelimited"}},
		"odd error":    {200, `{"ok":false,"error":"<b>x</b>"}`, 400, map[string]any{"error": "slack_error"}},
		"user type":    {200, `{"ok":true,"access_token":"lab-ut-1","token_type":"user","expires_in":60}`, 200, map[string]any{"access_token": "lab-ut-1", "token_type": "Bearer", "expires_in": float64(60)}},
		"authed user":  {200, `{"ok":true,"authed_user":{"access_token":"lab-ut-2","token_type":"user","refresh_token":"lab-rt-2","expires_in":43200}}`, 200, map[string]any{"access_token": "lab-ut-2", "refresh_token": "lab-rt-2", "token_type": "Bearer"}},
		"standard err": {400, `{"error":"invalid_grant"}`, 400, nil},
		"not json":     {502, `bad gateway`, 502, nil},
	} {
		t.Run(name, func(t *testing.T) {
			status, body := slackTokenAnswer(tc.status, []byte(tc.in))
			if status != tc.want {
				t.Fatalf("status = %d", status)
			}
			if tc.fields == nil {
				if body != nil {
					t.Fatalf("rewrote %s", body)
				}
				return
			}
			var got map[string]any
			if err := json.Unmarshal(body, &got); err != nil {
				t.Fatal(err)
			}
			for key, value := range tc.fields {
				if got[key] != value {
					t.Fatalf("%s = %v in %s", key, got[key], body)
				}
			}
		})
	}
}

func TestTheSlackTokenTransportLeavesOtherAnswersAlone(t *testing.T) {
	answers := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":false,"error":"invalid_refresh_token"}`))
	}))
	t.Cleanup(answers.Close)
	svc := New(t.TempDir(), testBaseURL)
	target, _ := url.Parse(answers.URL)
	client := svc.oauthClient()
	for _, tc := range []struct {
		domain, path string
		rewritten    bool
	}{
		{target.Hostname(), "/api/oauth.v2.user.access", true},
		{target.Hostname(), "/api/auth.test", false},
		{"slack.com", "/api/oauth.v2.user.access", false},
	} {
		svc.slackDomain = tc.domain
		resp, err := client.Post(answers.URL+tc.path, "application/x-www-form-urlencoded", nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if (resp.StatusCode == http.StatusBadRequest) != tc.rewritten {
			t.Fatalf("%s %s: status %d", tc.domain, tc.path, resp.StatusCode)
		}
	}
}
