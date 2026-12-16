package httpd

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
)

const ladoDesktopTestToken = "desktop-token-from-the-app"

var ladoDesktopTestNow = time.Date(2026, 10, 20, 9, 0, 0, 0, time.UTC)

func ladoDesktopTestVerifier(fromApp, dev bool) *ladopresence.Verifier {
	return ladopresence.New(ladoDesktopTestToken, fromApp, dev, func() time.Time { return ladoDesktopTestNow })
}

func ladoDesktopTestSign(method, path, nonce string, expires time.Time) string {
	return ladopresence.SignDesktop(ladopresence.DesktopKey(ladoDesktopTestToken), method, path, nonce, expires)
}

// ladoDesktopCapture runs one request through the middleware and returns what
// the handler saw: the desktop origin on its context and the proof header.
func ladoDesktopCapture(t *testing.T, mw func(http.Handler) http.Handler, req *http.Request) (ladopresence.DesktopOrigin, bool, string, int) {
	t.Helper()
	var origin ladopresence.DesktopOrigin
	var found bool
	var header string
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin, found = ladopresence.DesktopFrom(r.Context())
		header = r.Header.Get(ladopresence.DesktopHeader)
		w.WriteHeader(http.StatusNoContent)
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return origin, found, header, rec.Code
}

func TestLadoDesktopMiddlewareClassifiesWithoutRefusing(t *testing.T) {
	const path = "/api/v1/sessions/ao-7/conversation/messages"
	good := ladoDesktopTestNow.Add(60 * time.Second)
	for _, tc := range []struct {
		name     string
		fromApp  bool
		dev      bool
		header   string
		verified bool
		isDev    bool
		reason   string
	}{
		{name: "app proof", fromApp: true, header: ladoDesktopTestSign("POST", path, "AAAAAAAAAAAAAAAAAAAAAA", good), verified: true},
		{name: "no header", fromApp: true, reason: ladopresence.DesktopMissing},
		{name: "no key", fromApp: false, reason: ladopresence.DesktopUnavailable},
		{name: "dev", fromApp: false, dev: true, verified: true, isDev: true},
		{name: "forged", fromApp: true, header: ladopresence.SignDesktop(ladopresence.DesktopKey("agent-guess"), "POST", path, "AAAAAAAAAAAAAAAAAAAAAA", good), reason: ladopresence.DesktopInvalid},
		{name: "other path", fromApp: true, header: ladoDesktopTestSign("POST", "/api/v1/sessions/ao-8/send", "AAAAAAAAAAAAAAAAAAAAAA", good), reason: ladopresence.DesktopInvalid},
		{name: "expired", fromApp: true, header: ladoDesktopTestSign("POST", path, "AAAAAAAAAAAAAAAAAAAAAA", ladoDesktopTestNow.Add(-time.Second)), reason: ladopresence.DesktopExpired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, path, nil)
			if tc.header != "" {
				req.Header.Set(ladopresence.DesktopHeader, tc.header)
			}
			origin, found, header, code := ladoDesktopCapture(t, ladoDesktopMiddleware(ladoDesktopTestVerifier(tc.fromApp, tc.dev)), req)
			if code != http.StatusNoContent {
				t.Fatalf("status = %d, the middleware must refuse nothing", code)
			}
			if !found {
				t.Fatal("the handler's context carries no desktop origin")
			}
			if origin.Verified != tc.verified || origin.Dev != tc.isDev || origin.Reason != tc.reason {
				t.Fatalf("origin = %+v, want verified %v dev %v reason %q", origin, tc.verified, tc.isDev, tc.reason)
			}
			if origin.DirectSession != "ao-7" {
				t.Fatalf("direct session = %q, want ao-7", origin.DirectSession)
			}
			if header != "" {
				t.Fatalf("the handler still sees %s: %q", ladopresence.DesktopHeader, header)
			}
		})
	}
}

func TestLadoDesktopMiddlewareRefusesAReplayedProof(t *testing.T) {
	const path = "/api/v1/sessions/ao-7/send"
	mw := ladoDesktopMiddleware(ladoDesktopTestVerifier(true, false))
	header := ladoDesktopTestSign("POST", path, "AAAAAAAAAAAAAAAAAAAAAA", ladoDesktopTestNow.Add(60*time.Second))
	for i, want := range []string{"", ladopresence.DesktopReplayed} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.Header.Set(ladopresence.DesktopHeader, header)
		origin, _, _, _ := ladoDesktopCapture(t, mw, req)
		if origin.Reason != want || origin.Verified != (want == "") {
			t.Fatalf("request %d: origin = %+v, want reason %q", i+1, origin, want)
		}
	}
}

func TestLadoDesktopMiddlewareDirectSession(t *testing.T) {
	mw := ladoDesktopMiddleware(ladoDesktopTestVerifier(true, false))
	for _, tc := range []struct {
		method, target string
		want           domain.SessionID
	}{
		{http.MethodPost, "/api/v1/sessions/ao-7/send", "ao-7"},
		{http.MethodPost, "/api/v1/sessions/ao%2D7/conversation/approvals/r-1/resolve", "ao-7"},
		{http.MethodPost, "/api/v1/sessions/ao-7/conversation/inputs/r-1/resolve?x=1", "ao-7"},
		{http.MethodGet, "/api/v1/sessions/ao-7/conversation", ""},
		{http.MethodPost, "/api/v1/lado/relays", ""},
		{http.MethodPost, "/api/v1/webhooks/github", ""},
	} {
		origin, found, _, _ := ladoDesktopCapture(t, mw, httptest.NewRequest(tc.method, tc.target, nil))
		if !found || origin.DirectSession != tc.want {
			t.Errorf("%s %s: direct session = %q (found %v), want %q", tc.method, tc.target, origin.DirectSession, found, tc.want)
		}
	}
}

func TestLadoDesktopMiddlewarePassesWithoutAVerifier(t *testing.T) {
	var none *ladopresence.Verifier
	for name, presence := range map[string]any{"nil": nil, "typed nil": none, "no Desktop method": struct{}{}} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/ao-7/send", nil)
		_, found, _, code := ladoDesktopCapture(t, ladoDesktopMiddleware(presence), req)
		if found || code != http.StatusNoContent {
			t.Fatalf("%s: found %v, status %d", name, found, code)
		}
	}
}

func TestRouterCarriesTheDesktopOriginToHandlers(t *testing.T) {
	r := NewRouterWithControl(config.Config{}, nil, nil, APIDeps{LadoPresence: ladoDesktopTestVerifier(true, false)}, ControlDeps{})
	const path = "/api/v1/lado-desktop-probe/ao-7"
	var origin ladopresence.DesktopOrigin
	var found bool
	var header string
	r.Post(path, func(w http.ResponseWriter, req *http.Request) {
		origin, found = ladopresence.DesktopFrom(req.Context())
		header = req.Header.Get(ladopresence.DesktopHeader)
		w.WriteHeader(http.StatusNoContent)
	})
	req := httptest.NewRequest(http.MethodPost, path, nil)
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set(ladopresence.DesktopHeader, ladoDesktopTestSign("POST", path, "AAAAAAAAAAAAAAAAAAAAAA", ladoDesktopTestNow.Add(60*time.Second)))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if !found || !origin.Verified || header != "" {
		t.Fatalf("origin = %+v (found %v), header left %q", origin, found, header)
	}
}
