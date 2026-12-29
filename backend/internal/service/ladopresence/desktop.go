package ladopresence

// LADO fork (#143): the desktop origin proof. The desktop app's main process
// signs every state-changing request its shell's main frame sends to the
// daemon (frontend/src/main/lado-desktop-origin.ts), with no confirmation:
// it only proves the request comes from the app's window, where a person
// types and clicks. The LADO gate then lets a person's message to a LADO
// worker, or a person's answer to its request, through only with that proof
// (docs/LJY-PRD/adr/0002-human-presence-approval-channel.md, amended for #143).
//
// Proof header:
//
//	X-LADO-Desktop: v1.<nonce>.<expires>.<mac>
//
// The key is HMAC-SHA256(desktop token, "lado-desktop-v1"), apart from the
// presence key, and mac is the base64url (no padding) HMAC-SHA256, under that
// key, of
//
//	"lado-desktop-v1\n" + method + "\n" + escaped path + "\n" + nonce + "\n" + expires
//
// The body is not signed: the main process adds the header where it cannot
// read the body. nonce and expires follow the presence proof's rules, and the
// verifier remembers every nonce it accepted until the proof expires, so a
// proof works for one request.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// DesktopHeader carries the desktop origin proof.
const DesktopHeader = "X-LADO-Desktop"

// desktopKeyLabel separates the desktop origin key from the desktop token and
// from the presence key.
const desktopKeyLabel = "lado-desktop-v1"

// Reasons a request carries no verified desktop origin.
const (
	DesktopMissing     = "missing"
	DesktopInvalid     = "invalid"
	DesktopExpired     = "expired"
	DesktopReplayed    = "replayed"
	DesktopUnavailable = "unavailable"
)

// DesktopKey derives the desktop origin key from the desktop token.
func DesktopKey(token string) []byte {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte(desktopKeyLabel))
	return mac.Sum(nil)
}

// SignDesktop returns the desktop origin header value for a request. The
// desktop app's main process computes the same value.
func SignDesktop(key []byte, method, path, nonce string, expires time.Time) string {
	unix := strconv.FormatInt(expires.Unix(), 10)
	return "v1." + nonce + "." + unix + "." + base64.RawURLEncoding.EncodeToString(desktopSignature(key, method, path, nonce, unix))
}

func desktopSignature(key []byte, method, path, nonce, expires string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(desktopKeyLabel + "\n" + method + "\n" + path + "\n" + nonce + "\n" + expires))
	return mac.Sum(nil)
}

// DesktopOrigin is what the daemon learned about a request's origin: whether
// the desktop app's main process signed it (or development presence stands
// in for it, Dev), why not when it did not, and the session the request's
// path names as the one it puts a message into, if any.
type DesktopOrigin struct {
	Verified      bool
	Dev           bool
	Reason        string
	DirectSession domain.SessionID
}

type desktopKey struct{}

// WithDesktop records a request's desktop origin on its context.
func WithDesktop(ctx context.Context, origin DesktopOrigin) context.Context {
	return context.WithValue(ctx, desktopKey{}, origin)
}

// DesktopFrom reads the desktop origin recorded on a context; false when the
// work did not come from an HTTP request the daemon classified.
func DesktopFrom(ctx context.Context) (DesktopOrigin, bool) {
	origin, ok := ctx.Value(desktopKey{}).(DesktopOrigin)
	return origin, ok
}

// Desktop checks a request's desktop origin proof. path is the request's
// escaped path, as the app signs it. A proof that verifies is remembered
// until it expires, and the same nonce again is replayed. Without a header
// the request is development presence's when that is on, else missing, or
// unavailable when the daemon has no key the app shares.
func (v *Verifier) Desktop(header, method, path string) DesktopOrigin {
	now := v.now().UTC()
	header = strings.TrimSpace(header)
	if header == "" {
		switch {
		case v.dev:
			return DesktopOrigin{Verified: true, Dev: true}
		case v.desktopKey == nil:
			return DesktopOrigin{Reason: DesktopUnavailable}
		}
		return DesktopOrigin{Reason: DesktopMissing}
	}
	if v.desktopKey == nil {
		return DesktopOrigin{Reason: DesktopUnavailable}
	}
	parts := strings.Split(header, ".")
	if len(parts) != 4 || parts[0] != "v1" || !validNonce(parts[1]) {
		return DesktopOrigin{Reason: DesktopInvalid}
	}
	nonce, expiresText, macText := parts[1], parts[2], parts[3]
	unix, err := strconv.ParseInt(expiresText, 10, 64)
	if err != nil || strconv.FormatInt(unix, 10) != expiresText {
		return DesktopOrigin{Reason: DesktopInvalid}
	}
	expires := time.Unix(unix, 0).UTC()
	if !expires.After(now) || expires.After(now.Add(MaxLifetime+clockSkew)) {
		return DesktopOrigin{Reason: DesktopExpired}
	}
	got, err := base64.RawURLEncoding.DecodeString(macText)
	if err != nil || !hmac.Equal(got, desktopSignature(v.desktopKey, method, path, nonce, expiresText)) {
		return DesktopOrigin{Reason: DesktopInvalid}
	}
	if !v.useDesktopNonce(nonce, expires, now) {
		return DesktopOrigin{Reason: DesktopReplayed}
	}
	return DesktopOrigin{Verified: true}
}

// useDesktopNonce records nonce until expires and reports whether it was new.
// Only proofs with a right MAC reach it, so a process without the key cannot
// fill the record; recording drops the entries that expired.
func (v *Verifier) useDesktopNonce(nonce string, expires, now time.Time) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	for seen, until := range v.desktopNonces {
		if !until.After(now) {
			delete(v.desktopNonces, seen)
		}
	}
	if _, used := v.desktopNonces[nonce]; used {
		return false
	}
	if v.desktopNonces == nil {
		v.desktopNonces = map[string]time.Time{}
	}
	v.desktopNonces[nonce] = expires
	return true
}

// directSessionRoutes are the POST routes under /api/v1/sessions/{id}/ that
// put a message into session id's conversation or answer its request, as
// segments after the id; "*" stands for one segment, a turn or request id.
var directSessionRoutes = [][]string{
	{"send"},
	{"conversation", "messages"},
	{"conversation", "steer"},
	{"conversation", "steer-or-send"},
	{"conversation", "switch-and-continue"},
	{"conversation", "goal"},
	{"conversation", "turns", "*", "edit"},
	{"conversation", "turns", "*", "steer"},
	{"conversation", "turns", "*", "queue", "edit"},
	{"conversation", "approvals", "*", "resolve"},
	{"conversation", "inputs", "*", "resolve"},
}

// DirectSession is the session a request's path names as the one it puts a
// message into, or answers a request of: the {id} of the POST routes in
// directSessionRoutes, with its percent-encoding undone; "" for any other
// request. path is the request's escaped path (r.URL.EscapedPath()): it is
// cut into segments before each is decoded, as the router matches them, so
// an encoded slash cannot move the id out of its place.
func DirectSession(method, path string) domain.SessionID {
	if method != http.MethodPost {
		return ""
	}
	const prefix = "/api/v1/sessions/"
	if !strings.HasPrefix(path, prefix) {
		return ""
	}
	segments := strings.Split(strings.TrimPrefix(path, prefix), "/")
	if len(segments) < 2 || segments[0] == "" {
		return ""
	}
	for _, route := range directSessionRoutes {
		if matchSegments(segments[1:], route) {
			id, err := url.PathUnescape(segments[0])
			if err != nil || id == "" {
				return ""
			}
			return domain.SessionID(id)
		}
	}
	return ""
}

func matchSegments(segments, route []string) bool {
	if len(segments) != len(route) {
		return false
	}
	for i, want := range route {
		if segments[i] == "" || want != "*" && segments[i] != want {
			return false
		}
	}
	return true
}
