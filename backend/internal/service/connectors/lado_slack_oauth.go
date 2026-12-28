// LADO fork (#253): signing in to Slack's MCP server with a preregistered
// Slack app, Slack's token error shape and the auth.test identity.

package connectors

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

// slackTestServer is empty in every normal build. The isolated verify build
// sets it with -ldflags -X to a fake Slack server's base URL (for example
// http://127.0.0.1:8765), so that server's host gets the Slack policy and
// its /api/auth.test answers identity. No environment variable, setting or
// API changes it.
var slackTestServer string

const slackDomain = "slack.com"

// ladoState is the LADO part of Service, embedded so service.go only gains
// one line.
type ladoState struct {
	ladoOrchestrator func(ctx context.Context, sessionID string) (bool, error)
	// ladoRecorder records the human-approved changes (lado_access.go).
	ladoRecorder LadoRecorder
	// slackDomain is the host (and parent of hosts) the Slack policy applies
	// to; slackAPI is the base of Slack's Web API (auth.test).
	slackDomain string
	slackAPI    string
	// drafts are the Slack message drafts waiting for or past approval.
	drafts slackDrafts
}

func (s *Service) ladoInit() {
	s.slackDomain, s.slackAPI = slackDefaults(slackTestServer)
}

// slackDefaults returns the Slack domain and Web API base for a build.
func slackDefaults(testServer string) (domain, api string) {
	if testServer != "" {
		if parsed, err := url.Parse(testServer); err == nil && parsed.Hostname() != "" {
			return strings.ToLower(parsed.Hostname()), strings.TrimRight(testServer, "/") + "/api"
		}
	}
	return slackDomain, "https://" + slackDomain + "/api"
}

// slackHost reports whether a server URL is Slack's: its host is the Slack
// domain or below it, compared in lower case without a trailing dot.
func (s *Service) slackHost(raw string) bool {
	domain := s.slackDomain
	if domain == "" {
		return false
	}
	host := hostOf(raw)
	return host != "" && (host == domain || strings.HasSuffix(host, "."+domain))
}

// slackSignInOver are Slack token errors that mean the saved sign-in no
// longer works. They become invalid_grant, which the token source answers by
// signing out, so the screen asks to sign in again instead of retrying.
var slackSignInOver = map[string]bool{
	"invalid_grant": true, "invalid_code": true, "invalid_refresh_token": true,
	"invalid_token": true, "expired_token": true, "token_expired": true, "token_revoked": true,
}

const (
	maxSlackAnswerBytes = 64 << 10
	maxSlackNameBytes   = 256
)

// ladoSignIn adjusts a sign-in for a preregistered app and for Slack. With
// an app's client id the handler uses it instead of dynamic registration and
// sends the browser back to the app's redirect URL. A Slack server is asked
// for slackScopes only; when it does not offer them all, the sign-in stops
// before the page opens with the missing and the offered names.
func (s *Service) ladoSignIn(cfg *auth.AuthorizationCodeHandlerConfig, rec *record) {
	cfg.Client = s.oauthClient()
	if rec.Lado != nil && rec.Lado.App != nil {
		app := rec.Lado.App
		client := &oauthex.ClientCredentials{ClientID: app.ClientID}
		if app.ClientSecret != "" {
			client.ClientSecretAuth = &oauthex.ClientSecretAuth{ClientSecret: app.ClientSecret}
		}
		cfg.PreregisteredClient, cfg.DynamicClientRegistrationConfig = client, nil
		cfg.RedirectURL = s.redirectFor(rec)
	}
	if !s.slackHost(rec.URL) {
		return
	}
	// The filter and the fetcher run one after the other in the sign-in's
	// goroutine, so the refusal needs no lock.
	var refused error
	cfg.ScopeFilter = func(offered []string) []string {
		refused = missingScopes(offered)
		return slices.Clone(slackScopes)
	}
	fetch := cfg.AuthorizationCodeFetcher
	cfg.AuthorizationCodeFetcher = func(ctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
		if refused != nil {
			return nil, refused
		}
		return fetch(ctx, args)
	}
}

// missingScopes names the Slack scopes the server did not offer. A server
// that offers no list is asked for the scopes anyway; it answers itself.
func missingScopes(offered []string) error {
	if len(offered) == 0 {
		return nil
	}
	var missing []string
	for _, scope := range slackScopes {
		if !slices.Contains(offered, scope) {
			missing = append(missing, scope)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	shown := make([]string, 0, len(offered))
	for _, scope := range offered {
		if printable(scope) && len(scope) <= maxSlackNameBytes {
			shown = append(shown, scope)
		}
	}
	return errors.Errorf("the server does not offer the scopes %s; it offers %s",
		strings.Join(missing, ", "), strings.Join(shown, ", "))
}

// oauthClient is the HTTP client of sign-ins and token renewals: the
// service's client with Slack's token answers turned into standard ones.
func (s *Service) oauthClient() *http.Client {
	client := *s.http
	base := client.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	client.Transport = &slackTokenTransport{service: s, base: base}
	return &client
}

// slackTokenTransport rewrites the answers of Slack's oauth.* methods. Slack
// answers errors with ok:false (often with status 200) and a token type of
// "user"; the OAuth library expects an error status with an error code and
// a bearer token.
type slackTokenTransport struct {
	service *Service
	base    http.RoundTripper
}

func (t *slackTokenTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil || !t.service.slackHost(req.URL.String()) || !strings.HasPrefix(path.Base(req.URL.Path), "oauth.") {
		return resp, err
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxSlackAnswerBytes+1))
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	if len(raw) > maxSlackAnswerBytes {
		return nil, errors.New("the token answer is too large")
	}
	status, rewritten := slackTokenAnswer(resp.StatusCode, raw)
	out := *resp
	out.Header = resp.Header.Clone()
	out.Header.Del("Content-Length")
	if rewritten != nil {
		out.StatusCode, out.Status = status, strconv.Itoa(status)+" "+http.StatusText(status)
		out.Header.Set("Content-Type", "application/json")
		raw = rewritten
	}
	out.Body, out.ContentLength = io.NopCloser(bytes.NewReader(raw)), int64(len(raw))
	return &out, nil
}

// slackTokenAnswer returns the status and body that replace a Slack token
// answer, or a nil body to keep it.
func slackTokenAnswer(status int, raw []byte) (int, []byte) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return status, nil
	}
	if ok, has := fields["ok"]; has && string(ok) == "false" {
		var code string
		_ = json.Unmarshal(fields["error"], &code)
		if !slackCode(code) {
			code = "slack_error"
		}
		standard := code
		if slackSignInOver[code] {
			standard = "invalid_grant"
		}
		body, _ := json.Marshal(map[string]string{"error": standard, "error_description": code})
		return http.StatusBadRequest, body
	}
	if status < 200 || status > 299 {
		return status, nil
	}
	if _, has := fields["access_token"]; !has {
		var user map[string]json.RawMessage
		if json.Unmarshal(fields["authed_user"], &user) != nil || user["access_token"] == nil {
			return status, nil
		}
		for _, name := range []string{"access_token", "token_type", "refresh_token", "expires_in", "scope"} {
			if value, ok := user[name]; ok {
				fields[name] = value
			}
		}
	}
	fields["token_type"] = json.RawMessage(`"Bearer"`)
	body, err := json.Marshal(fields)
	if err != nil {
		return status, nil
	}
	return status, body
}

func slackCode(code string) bool {
	return code != "" && len(code) <= 64 && !strings.ContainsFunc(code, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_'
	})
}

// slackAuthTest is the part of Slack's auth.test answer LADO keeps.
type slackAuthTest struct {
	OK     bool   `json:"ok"`
	Team   string `json:"team"`
	TeamID string `json:"team_id"`
	User   string `json:"user"`
	UserID string `json:"user_id"`
}

// readSlackIdentity asks Slack's auth.test which workspace and user the
// connector's token belongs to. It answers nil when that is not known.
func (s *Service) readSlackIdentity(ctx context.Context, rec *record) *SlackIdentity {
	source := s.tokenSource(rec.ID)
	if source == nil || s.slackAPI == "" {
		return nil
	}
	token, err := source.Token()
	if err != nil || token.AccessToken == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.slackAPI+"/auth.test", http.NoBody)
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	client := *s.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	var answer slackAuthTest
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, maxSlackAnswerBytes)).Decode(&answer) != nil || !answer.OK {
		return nil
	}
	if !slackName(answer.TeamID) || !slackName(answer.UserID) {
		return nil
	}
	identity := &SlackIdentity{TeamID: answer.TeamID, UserID: answer.UserID, CheckedAt: s.now().UTC()}
	if slackName(answer.Team) {
		identity.TeamName = answer.Team
	}
	if slackName(answer.User) {
		identity.UserName = answer.User
	}
	return identity
}

func slackName(value string) bool {
	return value != "" && len(value) <= maxSlackNameBytes && printable(value)
}

// ladoProbed keeps a Slack connector's identity in step with a check: read
// again after a check that connected, forgotten after one that did not.
func (s *Service) ladoProbed(ctx context.Context, probed *record, connected bool) {
	if probed.Transport != TransportHTTP || !s.slackHost(probed.URL) {
		return
	}
	var identity *SlackIdentity
	if connected && probed.Auth == AuthOAuth {
		identity = s.readSlackIdentity(ctx, probed)
	}
	s.changeLado(probed, func(lado *ladoRecord) { lado.Identity = identity })
}

// changeLado saves a change of the lado part of a connector, unless the
// connector changed since it was read.
func (s *Service) changeLado(probed *record, change func(*ladoRecord)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.load() != nil {
		return
	}
	i := s.index(probed.ID)
	if i < 0 || !sameTarget(s.records[i], *probed) {
		return
	}
	next := slices.Clone(s.records)
	lado := next[i].Lado.clone()
	if lado == nil {
		lado = &ladoRecord{}
	}
	change(lado)
	if lado.empty() {
		lado = nil
	}
	if reflect.DeepEqual(lado, next[i].Lado) {
		return
	}
	next[i].Lado = lado
	_ = s.save(next)
}

// signedOut is the lado part after a sign-out: no identity.
func (l *ladoRecord) signedOut() *ladoRecord {
	out := l.clone()
	if out == nil {
		return nil
	}
	out.Identity = nil
	if out.empty() {
		return nil
	}
	return out
}
