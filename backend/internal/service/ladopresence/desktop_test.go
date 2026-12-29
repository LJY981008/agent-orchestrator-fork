package ladopresence_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
)

// The fixed vector the desktop app's signer checks too
// (frontend/src/main/lado-desktop-origin.test.ts): both must compute the same
// header for the same token, method, path, nonce and expiry.
const (
	desktopVectorPath   = "/api/v1/sessions/ao-7/conversation/messages"
	desktopVectorHeader = "v1.AAAAAAAAAAAAAAAAAAAAAA.1792486860.F1fniuTwe1h1v9D6Fg6XCJEGuMYnA2VfcrnAeQjhkNI"
)

func TestDesktopKeyIsTheTokensHMACOfItsOwnLabel(t *testing.T) {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte("lado-desktop-v1"))
	if !hmac.Equal(ladopresence.DesktopKey(token), mac.Sum(nil)) {
		t.Fatal("DesktopKey must be HMAC-SHA256(token, \"lado-desktop-v1\")")
	}
	if hmac.Equal(ladopresence.DesktopKey(token), ladopresence.Key(token)) {
		t.Fatal("the desktop origin key must differ from the presence key")
	}
}

func TestSignDesktopMatchesTheFixedVector(t *testing.T) {
	expires := now.Add(60 * time.Second)
	if expires.Unix() != 1792486860 {
		t.Fatalf("expires = %d", expires.Unix())
	}
	got := ladopresence.SignDesktop(ladopresence.DesktopKey(token), "POST", desktopVectorPath, nonce, expires)
	if got != desktopVectorHeader {
		t.Fatalf("SignDesktop = %q, want %q", got, desktopVectorHeader)
	}
	origin := verifier(true, false).Desktop(desktopVectorHeader, "POST", desktopVectorPath)
	if !origin.Verified || origin.Dev || origin.Reason != "" {
		t.Fatalf("Desktop(vector) = %+v", origin)
	}
}

func TestDesktopRefusesWhatTheAppDidNotSign(t *testing.T) {
	key := ladopresence.DesktopKey(token)
	sign := func(method, p, n string, expires time.Time) string {
		return ladopresence.SignDesktop(key, method, p, n, expires)
	}
	good := now.Add(60 * time.Second)
	for _, tc := range []struct {
		name, header, method, path, want string
	}{
		{"other path", sign("POST", desktopVectorPath, nonce, good), "POST", "/api/v1/sessions/ao-8/send", ladopresence.DesktopInvalid},
		{"other method", sign("POST", desktopVectorPath, nonce, good), "PUT", desktopVectorPath, ladopresence.DesktopInvalid},
		{"presence key", ladopresence.Sign(ladopresence.Key(token), "POST", desktopVectorPath, nil, nonce, good), "POST", desktopVectorPath, ladopresence.DesktopInvalid},
		{"other token", ladopresence.SignDesktop(ladopresence.DesktopKey("other"), "POST", desktopVectorPath, nonce, good), "POST", desktopVectorPath, ladopresence.DesktopInvalid},
		{"short nonce", sign("POST", desktopVectorPath, "short", good), "POST", desktopVectorPath, ladopresence.DesktopInvalid},
		{"bad version", "v2" + strings.TrimPrefix(sign("POST", desktopVectorPath, nonce, good), "v1"), "POST", desktopVectorPath, ladopresence.DesktopInvalid},
		{"garbage", "v1.x", "POST", desktopVectorPath, ladopresence.DesktopInvalid},
		{"expired", sign("POST", desktopVectorPath, nonce, now), "POST", desktopVectorPath, ladopresence.DesktopExpired},
		{"too far ahead", sign("POST", desktopVectorPath, nonce, now.Add(10*time.Minute)), "POST", desktopVectorPath, ladopresence.DesktopExpired},
		{"missing", "", "POST", desktopVectorPath, ladopresence.DesktopMissing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := verifier(true, false).Desktop(tc.header, tc.method, tc.path)
			if got.Verified || got.Reason != tc.want {
				t.Fatalf("Desktop = %+v, want reason %q", got, tc.want)
			}
		})
	}
}

func TestDesktopAcceptsAProofOnce(t *testing.T) {
	v := verifier(true, false)
	if got := v.Desktop(desktopVectorHeader, "POST", desktopVectorPath); !got.Verified {
		t.Fatalf("first use = %+v", got)
	}
	if got := v.Desktop(desktopVectorHeader, "POST", desktopVectorPath); got.Verified || got.Reason != ladopresence.DesktopReplayed {
		t.Fatalf("second use = %+v, want replayed", got)
	}
	other := ladopresence.SignDesktop(ladopresence.DesktopKey(token), "POST", desktopVectorPath, "BBBBBBBBBBBBBBBBBBBBBB", now.Add(60*time.Second))
	if got := v.Desktop(other, "POST", desktopVectorPath); !got.Verified {
		t.Fatalf("another nonce = %+v", got)
	}
}

func TestDesktopForgetsExpiredNonces(t *testing.T) {
	clock := now
	v := ladopresence.New(token, true, false, func() time.Time { return clock })
	first := ladopresence.SignDesktop(ladopresence.DesktopKey(token), "POST", desktopVectorPath, nonce, clock.Add(10*time.Second))
	if got := v.Desktop(first, "POST", desktopVectorPath); !got.Verified {
		t.Fatalf("first = %+v", got)
	}
	clock = clock.Add(20 * time.Second)
	// The same nonce under a later expiry verifies again once the first
	// proof expired: the record keeps a nonce only as long as its proof.
	again := ladopresence.SignDesktop(ladopresence.DesktopKey(token), "POST", desktopVectorPath, nonce, clock.Add(10*time.Second))
	if got := v.Desktop(again, "POST", desktopVectorPath); !got.Verified {
		t.Fatalf("after expiry = %+v", got)
	}
}

func TestDesktopWithoutAnAppKeyOrInDevelopment(t *testing.T) {
	if got := verifier(false, false).Desktop("", "POST", desktopVectorPath); got.Verified || got.Reason != ladopresence.DesktopUnavailable {
		t.Fatalf("no key, no header = %+v", got)
	}
	if got := verifier(false, false).Desktop(desktopVectorHeader, "POST", desktopVectorPath); got.Verified || got.Reason != ladopresence.DesktopUnavailable {
		t.Fatalf("no key, header = %+v", got)
	}
	if got := verifier(false, true).Desktop("", "POST", desktopVectorPath); !got.Verified || !got.Dev {
		t.Fatalf("dev = %+v", got)
	}
}

func TestDesktopContextCarriesTheOrigin(t *testing.T) {
	if _, ok := ladopresence.DesktopFrom(context.Background()); ok {
		t.Fatal("a bare context has no desktop origin")
	}
	want := ladopresence.DesktopOrigin{Verified: true, DirectSession: "ao-7"}
	got, ok := ladopresence.DesktopFrom(ladopresence.WithDesktop(context.Background(), want))
	if !ok || got != want {
		t.Fatalf("DesktopFrom = %+v, %v", got, ok)
	}
}

func TestDirectSession(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		want         domain.SessionID
	}{
		{"POST", "/api/v1/sessions/ao-7/send", "ao-7"},
		{"POST", "/api/v1/sessions/ao-7/conversation/messages", "ao-7"},
		{"POST", "/api/v1/sessions/ao-7/conversation/steer", "ao-7"},
		{"POST", "/api/v1/sessions/ao-7/conversation/steer-or-send", "ao-7"},
		{"POST", "/api/v1/sessions/ao-7/conversation/switch-and-continue", "ao-7"},
		{"POST", "/api/v1/sessions/ao-7/conversation/goal", "ao-7"},
		{"PATCH", "/api/v1/sessions/ao-7/conversation/goal", ""},
		{"POST", "/api/v1/sessions/ao-7/conversation/turns/t-1/edit", "ao-7"},
		{"POST", "/api/v1/sessions/ao-7/conversation/turns/t-1/steer", "ao-7"},
		{"POST", "/api/v1/sessions/ao-7/conversation/turns/t-1/queue/edit", "ao-7"},
		{"POST", "/api/v1/sessions/ao-7/conversation/approvals/r-1/resolve", "ao-7"},
		{"POST", "/api/v1/sessions/ao-7/conversation/inputs/r-1/resolve", "ao-7"},
		{"POST", "/api/v1/sessions/ao%2D7/send", "ao-7"},
		{"POST", "/api/v1/sessions/ao%207/send", "ao 7"},
		// An encoded slash stays inside its segment, as the router reads it.
		{"POST", "/api/v1/sessions/ao-7/conversation/turns/a%2Fb/edit", "ao-7"},
		{"POST", "/api/v1/sessions/ao-7/conversation/turns//edit", ""},
		{"GET", "/api/v1/sessions/ao-7/conversation/messages", ""},
		{"PUT", "/api/v1/sessions/ao-7/send", ""},
		{"POST", "/api/v1/sessions/ao-7/conversation/interrupt", ""},
		{"POST", "/api/v1/sessions/ao-7/conversation/side-chats/s-1/messages", ""},
		{"POST", "/api/v1/sessions/ao-7/send/", ""},
		{"POST", "/api/v1/sessions//send", ""},
		{"POST", "/api/v1/sessions/ao%zz/send", ""},
		{"POST", "/api/v1/lado/relays", ""},
		{"POST", "/api/v1/lado/asks/answer", ""},
		{"POST", "/api/v1/reviews/r-1/conversation/messages", ""},
		{"POST", "/api/v1/webhooks/github", ""},
	} {
		if got := ladopresence.DirectSession(tc.method, tc.path); got != tc.want {
			t.Errorf("DirectSession(%s %s) = %q, want %q", tc.method, tc.path, got, tc.want)
		}
	}
}
