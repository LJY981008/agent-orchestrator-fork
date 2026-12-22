package ladosetup

// Issue #162: does a remote MCP server's sign-in reach a LADO session's
// Claude home? The probe signs in to a fake OAuth MCP server the way the
// Connectors tab does (agentmcp StartSignIn and FinishSignIn over a pty),
// adopts the server, prepares a lean worker home and asks the real claude
// whether it connects. The server records the Bearer each request brings.
//
// It runs only with AO_LADO_SETUP_PROBE=1, on Linux, where Claude keeps its
// logins in a file and the probe can hold everything under t.TempDir():
// HOME, the Claude folder and ~/.claude.json. macOS Keychain is never
// touched. Inherited CLAUDE*, ANTHROPIC_* and CODEX_* variables are cleared,
// the autoupdater is off, and every CLI run has a time limit. Tokens are
// random per run and the log says only whether they match.
//
// Rerun: cd backend && AO_LADO_SETUP_PROBE=1 go test ./internal/service/ladosetup/ -run TestMCPLoginProbe -count=1 -v

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/chatdriver/processenv"
	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/runtime/ptyexec"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/process"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/agentmcp"
)

const mcpProbeEnv = "AO_LADO_SETUP_PROBE"

// probeCLITimeout bounds every claude run of the probe.
const probeCLITimeout = 90 * time.Second

// randomToken is a fresh opaque value; nothing in the source looks like a
// token.
func randomToken(t *testing.T) string {
	t.Helper()
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

// mcpCall is one request the fake server's MCP endpoint saw: the access
// token it brought, by its issue number (1 is the first issued), 0 for none
// and -1 for one the server never issued or that expired.
type mcpCall struct {
	token int
	ok    bool
}

// fakeOAuthMCP is a remote MCP server behind OAuth: protected-resource and
// authorization-server metadata, dynamic registration, an authorize endpoint
// that approves at once by redirecting, a token endpoint with PKCE and
// refresh, and an MCP endpoint that wants a Bearer it issued.
type fakeOAuthMCP struct {
	t   *testing.T
	srv *httptest.Server
	// ttl is how long an access token lives.
	ttl time.Duration

	mu       sync.Mutex
	clients  map[string]bool
	codes    map[string]string // code -> PKCE challenge
	access   []string          // issued access tokens, in order
	expires  []time.Time
	refresh  map[string]bool
	calls    []mcpCall
	refreshs int
}

func newFakeOAuthMCP(t *testing.T, ttl time.Duration) *fakeOAuthMCP {
	t.Helper()
	f := &fakeOAuthMCP{t: t, ttl: ttl, clients: map[string]bool{}, codes: map[string]string{}, refresh: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-protected-resource", f.resourceMeta)
	mux.HandleFunc("/.well-known/oauth-protected-resource/mcp", f.resourceMeta)
	mux.HandleFunc("/.well-known/oauth-authorization-server", f.serverMeta)
	mux.HandleFunc("/register", f.register)
	mux.HandleFunc("/authorize", f.authorize)
	mux.HandleFunc("/token", f.token)
	mux.HandleFunc("/mcp", f.mcp)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeOAuthMCP) url() string { return f.srv.URL + "/mcp" }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (f *fakeOAuthMCP) resourceMeta(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":                 f.url(),
		"authorization_servers":    []string{f.srv.URL},
		"bearer_methods_supported": []string{"header"},
	})
}

func (f *fakeOAuthMCP) serverMeta(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                f.srv.URL,
		"authorization_endpoint":                f.srv.URL + "/authorize",
		"token_endpoint":                        f.srv.URL + "/token",
		"registration_endpoint":                 f.srv.URL + "/register",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
	})
}

func (f *fakeOAuthMCP) register(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_client_metadata"})
		return
	}
	id := randomToken(f.t)
	f.mu.Lock()
	f.clients[id] = true
	f.mu.Unlock()
	body["client_id"] = id
	body["client_id_issued_at"] = time.Now().Unix()
	body["token_endpoint_auth_method"] = "none"
	writeJSON(w, http.StatusCreated, body)
}

func (f *fakeOAuthMCP) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f.mu.Lock()
	known := f.clients[q.Get("client_id")]
	f.mu.Unlock()
	redirect, err := url.Parse(q.Get("redirect_uri"))
	if !known || err != nil || q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256" {
		http.Error(w, "bad authorize request", http.StatusBadRequest)
		return
	}
	code := randomToken(f.t)
	f.mu.Lock()
	f.codes[code] = q.Get("code_challenge")
	f.mu.Unlock()
	back := redirect.Query()
	back.Set("code", code)
	if state := q.Get("state"); state != "" {
		back.Set("state", state)
	}
	redirect.RawQuery = back.Encode()
	http.Redirect(w, r, redirect.String(), http.StatusFound)
}

func (f *fakeOAuthMCP) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		challenge, ok := f.codes[r.PostForm.Get("code")]
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
		delete(f.codes, r.PostForm.Get("code"))
	case "refresh_token":
		if !f.refresh[r.PostForm.Get("refresh_token")] {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
		delete(f.refresh, r.PostForm.Get("refresh_token"))
		f.refreshs++
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
		return
	}
	access, refresh := randomToken(f.t), randomToken(f.t)
	f.access = append(f.access, access)
	f.expires = append(f.expires, time.Now().Add(f.ttl))
	f.refresh[refresh] = true
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  access,
		"token_type":    "Bearer",
		"expires_in":    int(f.ttl / time.Second),
		"refresh_token": refresh,
	})
}

// tokenNumber is the issue number of a presented Bearer: 0 for none, -1 for
// one not issued here or expired.
func (f *fakeOAuthMCP) tokenNumber(r *http.Request) int {
	bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || bearer == "" {
		return 0
	}
	for i, issued := range f.access {
		if issued == bearer {
			if time.Now().After(f.expires[i]) {
				return -1
			}
			return i + 1
		}
	}
	return -1
}

func (f *fakeOAuthMCP) mcp(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	n := f.tokenNumber(r)
	f.calls = append(f.calls, mcpCall{token: n, ok: n > 0})
	f.mu.Unlock()
	if n <= 0 {
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+f.srv.URL+`/.well-known/oauth-protected-resource/mcp"`)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_token"})
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			ProtocolVersion string `json:"protocolVersion"`
		} `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if len(req.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	var result any = map[string]any{}
	switch req.Method {
	case "initialize":
		result = map[string]any{
			"protocolVersion": req.Params.ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "lado-probe", "version": "1"},
		}
	case "tools/list":
		result = map[string]any{"tools": []any{}}
	}
	writeJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
}

// mark is where the next CLI run's calls start.
func (f *fakeOAuthMCP) mark() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// tokensSince are the issue numbers the accepted calls since mark brought,
// each once, and whether a call came without a usable token.
func (f *fakeOAuthMCP) tokensSince(mark int) (accepted []int, refused bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	seen := map[int]bool{}
	for _, c := range f.calls[mark:] {
		if !c.ok {
			refused = true
			continue
		}
		if !seen[c.token] {
			seen[c.token] = true
			accepted = append(accepted, c.token)
		}
	}
	return accepted, refused
}

// latest is the access token issued last.
func (f *fakeOAuthMCP) latest() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.access[len(f.access)-1]
}

func (f *fakeOAuthMCP) issued() (access, refreshes int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.access), f.refreshs
}

// claudeProbe is a fake computer for the probe: the adoption fixture with
// HOME pointed at it and the inherited Claude variables cleared, so both
// the probe's own runs and agentmcp's runs see only the temp folders.
type claudeProbe struct {
	*adoptionFixture
	bin     string
	version string
}

func newClaudeProbe(t *testing.T) *claudeProbe {
	t.Helper()
	if os.Getenv(mcpProbeEnv) != "1" {
		t.Skipf("%s is not 1: the MCP sign-in probe runs only on request, with the real binaries", mcpProbeEnv)
	}
	if runtime.GOOS != "linux" {
		t.Skipf("the MCP sign-in probe runs on Linux only, so it never touches the Keychain or the Credential Manager (GOOS %s)", runtime.GOOS)
	}
	path, err := exec.LookPath("claude")
	if err != nil {
		t.Fatalf("claude is not on PATH: %v", err)
	}
	bin, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	f := newAdoption(t)
	clearToolEnv(t)
	t.Setenv("HOME", f.root)
	t.Setenv("DISABLE_AUTOUPDATER", "1")
	t.Chdir(f.root)
	// A plain computer: no login file yet and settings that run nothing.
	if err := os.Remove(filepath.Join(f.claude, ".credentials.json")); err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(f.claude, "settings.json"), "{}\n")
	p := &claudeProbe{adoptionFixture: f, bin: bin}
	out, err := p.run(nil, "--version")
	if err != nil {
		t.Fatalf("claude --version: %v: %s", err, out)
	}
	p.version = strings.TrimSpace(string(out))
	return p
}

// clearToolEnv unsets, for the test, every variable that would steer Claude
// Code or Codex at the developer's own folders or login.
func clearToolEnv(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(key, "CLAUDE") || strings.HasPrefix(key, "ANTHROPIC_") || strings.HasPrefix(key, "CODEX_") {
			t.Setenv(key, "")
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// run runs claude with the process env and overlay, the way agentmcp builds
// it, in the fake home.
func (p *claudeProbe) run(overlay map[string]string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), probeCLITimeout)
	defer cancel()
	cmd := process.CommandContext(ctx, p.bin, args...)
	cmd.Env = processenv.Merge(overlay)
	cmd.Dir = p.root
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.Bytes(), err
}

// status is the Status line `claude mcp get name` prints.
func (p *claudeProbe) status(overlay map[string]string, name string) string {
	p.t.Helper()
	out, _ := p.run(overlay, "mcp", "get", name)
	for _, line := range strings.Split(string(out), "\n") {
		if s, ok := strings.CutPrefix(strings.TrimSpace(line), "Status:"); ok {
			return strings.TrimSpace(s)
		}
	}
	p.t.Fatalf("claude mcp get %s printed no Status line:\n%s", name, out)
	return ""
}

// signIn signs in to name the way the Connectors tab does, with overlay as
// the account env, and approves on the fake server at once.
func (p *claudeProbe) signIn(overlay map[string]string, name string) agentmcp.SignIn {
	p.t.Helper()
	svc := agentmcp.New(agentmcp.Deps{
		Binary:       func(context.Context, domain.AgentHarness) (string, error) { return p.bin, nil },
		AccountEnv:   func(context.Context, domain.AgentHarness) (map[string]string, error) { return overlay, nil },
		ClaudeConfig: p.claudeJSON,
		Spawn: func(ctx context.Context, argv, env []string) (ports.Stream, error) {
			return ptyexec.Spawn(ctx, argv, env, 24, 4000)
		},
	})
	ctx, cancel := context.WithTimeout(context.Background(), probeCLITimeout)
	defer cancel()
	started, err := svc.StartSignIn(ctx, domain.HarnessClaudeCode, name)
	if err != nil {
		p.t.Fatalf("StartSignIn %s: %v", name, err)
	}
	if !started.NeedsAddress || started.AuthorizationURL == "" {
		p.t.Fatalf("StartSignIn %s gave no page to approve: %+v", name, started)
	}
	back := approve(p.t, started.AuthorizationURL)
	done, err := svc.FinishSignIn(ctx, started.ID, back)
	if err != nil {
		p.t.Fatalf("FinishSignIn %s: %v", name, err)
	}
	return done
}

// approve opens the authorization page the way a browser would and returns
// the address it sends the browser back to.
func approve(t *testing.T, page string) string {
	t.Helper()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(page)
	if err != nil {
		t.Fatalf("open the authorization page: %v", err)
	}
	_ = resp.Body.Close()
	back := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusFound || back == "" {
		t.Fatalf("the authorization page answered %d without a redirect", resp.StatusCode)
	}
	return back
}

// logCase writes the case's result line; the doc's result table has the
// same columns.
func (p *claudeProbe) logCase(name, observed string) {
	p.t.Helper()
	p.t.Logf("RESULT | %s | %s/%s | claude %s | %s", name, runtime.GOOS, runtime.GOARCH, p.version, observed)
}

// leanEnv prepares a LADO worker's lean home for session and returns its
// env.
func (p *claudeProbe) leanEnv(session domain.SessionID) map[string]string {
	p.t.Helper()
	return mustPrepare(p.t, p.service(), ports.LadoSetupHomeInput{SessionID: session, ProjectID: "p", ClientRequestID: workerID})
}

func (p *claudeProbe) addServers(servers map[string]string) {
	p.t.Helper()
	members := map[string]any{}
	for name, u := range servers {
		members[name] = map[string]string{"type": "http", "url": u}
	}
	data, err := json.MarshalIndent(map[string]any{"numStartups": 1, "mcpServers": members}, "", "  ")
	if err != nil {
		p.t.Fatal(err)
	}
	p.write(p.claudeJSON, string(data)+"\n")
}

func TestMCPLoginProbeClaude(t *testing.T) {
	p := newClaudeProbe(t)
	remote := newFakeOAuthMCP(t, time.Hour)
	other := newFakeOAuthMCP(t, time.Hour)
	short := newFakeOAuthMCP(t, 2*time.Second)
	p.addServers(map[string]string{"remote": remote.url(), "other": other.url(), "short": short.url()})
	loginFile := filepath.Join(p.claude, ".credentials.json")
	homeLogin := func(session domain.SessionID) string {
		return credShape(t, filepath.Join(p.sessionHome(session), ".credentials.json"))
	}

	// L0, the positive control: the computer's own login signs in through
	// the Connectors tab's path, and Claude brings the issued Bearer.
	if done := p.signIn(nil, "remote"); done.Error != "" {
		t.Fatalf("L0: the sign-in did not finish: %s", done.Error)
	}
	got := p.observe(remote, nil, "remote")
	p.logCase("L0", got.String()+"; login file "+credShape(t, loginFile))
	if !got.connected() || !got.brought(1) {
		t.Fatalf("L0 (positive control) failed, so the probe proves nothing: %s", got)
	}
	if !strings.Contains(credShape(t, loginFile), "mcpOAuth.remote{") {
		t.Fatalf("L0: the login file keeps no mcpOAuth entry for remote: %s", credShape(t, loginFile))
	}
	// L5 needs a sign-in made before the adoption too.
	if done := p.signIn(nil, "short"); done.Error != "" {
		t.Fatalf("L5: the sign-in did not finish: %s", done.Error)
	}

	ids := itemIDs(p.mustAdopt(p.service(),
		claudeMove(domain.LadoSetupKindMCPServer, "remote"),
		claudeMove(domain.LadoSetupKindMCPServer, "other"),
		claudeMove(domain.LadoSetupKindMCPServer, "short")))
	if strings.Contains(readFile(t, p.claudeJSON), `"remote"`) {
		t.Fatal("the adoption left remote in ~/.claude.json")
	}

	// L1: a worker's lean home reaches the sign-in made before the
	// adoption, through CLAUDE_SECURESTORAGE_CONFIG_DIR, and keeps no login
	// file of its own.
	env := p.leanEnv("s-1")
	got = p.observe(remote, env, "remote")
	p.logCase("L1", got.String()+"; home login file "+homeLogin("s-1"))
	if !got.connected() || !got.brought(1) || homeLogin("s-1") != "absent" {
		t.Fatalf("L1: %s; home login file %s", got, homeLogin("s-1"))
	}

	// L2, the negative control: the same lean home, in a session of its
	// own, without the login folder. Claude then writes what it discovered
	// into the home's own login file, and the computer's login file stays
	// as it was.
	neg := p.leanEnv("s-neg")
	delete(neg, envClaudeSecureStorage)
	before := readFile(t, loginFile)
	got = p.observe(remote, neg, "remote")
	p.logCase("L2", got.String()+"; home login file "+homeLogin("s-neg"))
	if got.connected() || !strings.Contains(got.status, "Needs authentication") || len(got.accepted) != 0 || !got.refused {
		t.Fatalf("L2 (negative control) failed, so the probe proves nothing: %s", got)
	}
	if readFile(t, loginFile) != before {
		t.Fatal("L2: a home without the login folder changed the computer's login file")
	}
	if shape := homeLogin("s-neg"); !strings.Contains(shape, "mcpOAuth.remote{") || strings.Contains(shape, "refreshToken") {
		t.Fatalf("L2: the home's own login file is %s, want a discovery entry for remote without a refresh token", shape)
	}

	// L4: a sign-in made in one worker's home serves the next worker's.
	env2 := p.leanEnv("s-2")
	if done := p.signIn(env2, "other"); done.Error != "" {
		t.Fatalf("L4: the sign-in in a lean home did not finish: %s", done.Error)
	}
	got = p.observe(other, p.leanEnv("s-3"), "other")
	p.logCase("L4", got.String()+"; s-2 home login file "+homeLogin("s-2")+"; login file has other: "+
		strconv.FormatBool(strings.Contains(credShape(t, loginFile), "mcpOAuth.other{")))
	if !got.connected() || !got.brought(1) || homeLogin("s-2") != "absent" || !strings.Contains(credShape(t, loginFile), "mcpOAuth.other{") {
		t.Fatalf("L4: %s; s-2 home login file %s; login file %s", got, homeLogin("s-2"), credShape(t, loginFile))
	}

	// L5: an expired access token is refreshed from the lean home and the
	// new one is kept in the computer's login file, not in the home.
	_, refreshesBefore := short.issued()
	time.Sleep(3 * time.Second)
	got = p.observe(short, env, "short")
	_, refreshesAfter := short.issued()
	keptLatest := strings.Contains(readFile(t, loginFile), short.latest())
	p.logCase("L5", got.String()+"; refreshes "+strconv.Itoa(refreshesBefore)+"->"+strconv.Itoa(refreshesAfter)+
		"; login file keeps the latest token: "+strconv.FormatBool(keptLatest)+"; home login file "+homeLogin("s-1"))
	if !got.connected() || got.refused || refreshesAfter <= refreshesBefore || !keptLatest || homeLogin("s-1") != "absent" {
		t.Fatalf("L5: %s; refreshes %d->%d; login file keeps the latest: %v; home login file %s",
			got, refreshesBefore, refreshesAfter, keptLatest, homeLogin("s-1"))
	}

	// L3: a new version of the adopted server with another header is
	// another server to Claude's sign-in store, so it needs a sign-in of
	// its own; the old one stays in the login file.
	p.mustApplyChange(Change{Op: OpEdit, ItemID: ids["remote"], BaseVersion: 1,
		Content: json.RawMessage(`{"type":"http","url":"` + remote.url() + `","headers":{"X-Lado-Probe":"2"}}`)})
	env = p.leanEnv("s-1")
	if !strings.Contains(readFile(t, filepath.Join(env["CLAUDE_CONFIG_DIR"], ".claude.json")), "X-Lado-Probe") {
		t.Fatal("L3: the home has not got the new version")
	}
	got = p.observe(remote, env, "remote")
	shape := credShape(t, loginFile)
	p.logCase("L3", got.String()+"; login file remote entries "+strconv.Itoa(strings.Count(shape, "mcpOAuth.remote{")))
	if got.connected() || !strings.Contains(got.status, "Needs authentication") || len(got.accepted) != 0 || !got.refused {
		t.Fatalf("L3: %s", got)
	}
	if strings.Count(shape, "mcpOAuth.remote{accessToken,clientId,discoveryState,expiresAt,issuer,redirectUri,refreshToken,") != 1 {
		t.Fatalf("L3: the first sign-in left the login file: %s", shape)
	}
}

// observation is what one `claude mcp get` printed and what the server saw.
type observation struct {
	status   string
	accepted []int
	refused  bool
}

func (o observation) connected() bool { return strings.Contains(o.status, "✔") }

// brought tells that every accepted call brought the token issued n-th.
func (o observation) brought(n int) bool { return slices.Equal(o.accepted, []int{n}) }

func (o observation) String() string {
	parts := make([]string, len(o.accepted))
	for i, n := range o.accepted {
		parts[i] = strconv.Itoa(n)
	}
	return "status " + strconv.Quote(o.status) + ", accepted Bearer issue no. [" + strings.Join(parts, " ") +
		"], refused calls " + strconv.FormatBool(o.refused)
}

// observe runs `claude mcp get name` with overlay and reads what server saw.
func (p *claudeProbe) observe(server *fakeOAuthMCP, overlay map[string]string, name string) observation {
	p.t.Helper()
	mark := server.mark()
	status := p.status(overlay, name)
	accepted, refused := server.tokensSince(mark)
	return observation{status: status, accepted: accepted, refused: refused}
}

// credShape is the shape of a login file: its top-level keys and, under
// mcpOAuth, the server each entry is for, with the fields it holds. No
// value is shown.
func credShape(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "absent"
	}
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return "not JSON"
	}
	var out []string
	for key, raw := range top {
		if key != "mcpOAuth" {
			out = append(out, key)
			continue
		}
		var entries map[string]map[string]json.RawMessage
		_ = json.Unmarshal(raw, &entries)
		for k, fields := range entries {
			name, _, _ := strings.Cut(k, "|")
			var fs []string
			for f := range fields {
				fs = append(fs, f)
			}
			slices.Sort(fs)
			out = append(out, "mcpOAuth."+name+"{"+strings.Join(fs, ",")+"}")
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// mustApplyChange makes a change with a fresh confirmation.
func (p *claudeProbe) mustApplyChange(c Change) {
	p.t.Helper()
	if _, err := p.service().Apply(context.Background(), c, p.presence()); err != nil {
		p.t.Fatalf("%s: %v", c.Op, err)
	}
}
