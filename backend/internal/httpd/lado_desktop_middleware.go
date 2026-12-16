package httpd

// LADO fork (#143): the desktop origin classifier. It reads the desktop
// origin proof the desktop app's main process signs into its shell's
// requests, and the session a request's path puts a message into, and keeps
// both on the request's context for LADO's worker gate
// (docs/LJY-PRD/TDD.md §6.3). It refuses nothing, as requestSurfaceMiddleware
// refuses nothing, so the listener stays unauthenticated as ADR 0002 has it;
// the gate decides. The header is removed before any handler, so a proxied
// route or a log never carries it on.

import (
	"net/http"

	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
)

// ladoDesktopVerifier checks a desktop origin proof: the presence verifier,
// which holds the key the app shares (ladopresence.Verifier.Desktop).
type ladoDesktopVerifier interface {
	Desktop(header, method, path string) ladopresence.DesktopOrigin
}

// ladoDesktopMiddleware classifies every request when presence can check
// desktop origin proofs; without such a verifier requests pass unchanged,
// and the gate reads no desktop origin, as for work that came from no request.
func ladoDesktopMiddleware(presence any) func(http.Handler) http.Handler {
	verifier, ok := presence.(ladoDesktopVerifier)
	if typed, isVerifier := presence.(*ladopresence.Verifier); !ok || isVerifier && typed == nil {
		return func(next http.Handler) http.Handler { return next }
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.EscapedPath()
			origin := verifier.Desktop(r.Header.Get(ladopresence.DesktopHeader), r.Method, path)
			origin.DirectSession = ladopresence.DirectSession(r.Method, path)
			r.Header.Del(ladopresence.DesktopHeader)
			next.ServeHTTP(w, r.WithContext(ladopresence.WithDesktop(r.Context(), origin)))
		})
	}
}
