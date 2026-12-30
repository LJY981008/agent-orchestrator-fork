package controllers_test

// LADO fork (issue #282): a send permit opens only with the desktop app's
// proof over the exact approval, for the sha256 the developer saw.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladosendpermit"
)

type sendPermitSessions struct{}

func (sendPermitSessions) GetSession(_ context.Context, id domain.SessionID) (domain.SessionRecord, bool, error) {
	return domain.SessionRecord{ID: id, ProjectID: "p1"}, id == "s1", nil
}

func newLadoSendPermitServer(t *testing.T) *httptest.Server {
	t.Helper()
	nonces := &nonceRecorder{}
	svc := ladosendpermit.New(ladosendpermit.Deps{
		Sessions: sendPermitSessions{},
		Record: func(ctx context.Context, proof *domain.LadoPresenceProof, event domain.LadoAuditEvent) error {
			if proof == nil {
				return nil
			}
			return nonces.record(ctx, proof, event)
		},
	})
	t.Cleanup(svc.Wait)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	deps := httpd.APIDeps{LadoSendPermits: svc, LadoPresence: presenceVerifier()}
	srv := httptest.NewServer(httpd.NewRouterWithControl(config.Config{}, log, nil, deps, httpd.ControlDeps{}))
	t.Cleanup(srv.Close)
	return srv
}

func sendCall[T any](t *testing.T, srv *httptest.Server, method, path, body string, wantStatus int) T {
	t.Helper()
	status, raw := ladoSigned(t, srv, method, path, "", body, "")
	if status != wantStatus {
		t.Fatalf("%s %s = %d %s, want %d", method, path, status, raw, wantStatus)
	}
	var out T
	if wantStatus == http.StatusOK {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatalf("decode %s: %v", raw, err)
		}
	}
	return out
}

func TestLadoSendPermitApprovalNeedsProofForTheSameSHA(t *testing.T) {
	srv := newLadoSendPermitServer(t)
	check := `{"sessionId":"s1","toolUseId":"t1","items":[{"kind":"message","via":"browser","place":"mail.example.com","to":"kim@example.com","toKnown":true,"content":"Hello"}]}`
	asked := sendCall[controllers.LadoSendCheckResponse](t, srv, http.MethodPost, "/api/v1/lado/send-checks", check, http.StatusOK)
	if asked.Decision != "ask" || asked.PermitID == "" {
		t.Fatalf("first check = %+v, want ask", asked)
	}
	path := "/api/v1/lado/send-permits/" + asked.PermitID
	permit := sendCall[controllers.LadoSendPermitEnvelope](t, srv, http.MethodGet, path, "", http.StatusOK).Permit
	if permit.Status != "pending" || permit.Items[0].To != "kim@example.com" || permit.Items[0].Content != "Hello" {
		t.Fatalf("permit = %+v", permit)
	}
	sendCall[struct{}](t, srv, http.MethodGet, "/api/v1/lado/send-permits/sendp_missing", "", http.StatusNotFound)
	sendCall[struct{}](t, srv, http.MethodGet, "/api/v1/lado/send-permits", "", http.StatusBadRequest)

	approve := path + "/approve"
	good := `{"sha256":"` + permit.SHA256 + `"}`
	other := `{"sha256":"` + permit.SHA256[:63] + `0"}`
	refusals := []struct {
		name, signed, body, nonce string
		want                      int
	}{
		{"no proof", "", good, "", http.StatusForbidden},
		{"proof over another body", other, good, "AAAAAAAAAAAAAAAAAAAAAA", http.StatusForbidden},
		{"other sha256", other, other, "AAAAAAAAAAAAAAAAAAAAAB", http.StatusConflict},
	}
	for _, tc := range refusals {
		if status, raw := ladoSigned(t, srv, http.MethodPost, approve, tc.signed, tc.body, tc.nonce); status != tc.want {
			t.Fatalf("%s: approve = %d %s, want %d", tc.name, status, raw, tc.want)
		}
		if now := sendCall[controllers.LadoSendPermitEnvelope](t, srv, http.MethodGet, path, "", http.StatusOK).Permit; now.Status != "pending" {
			t.Fatalf("%s: status = %q, want pending", tc.name, now.Status)
		}
	}
	if status, raw := ladoSigned(t, srv, http.MethodPost, approve, good, good, "AAAAAAAAAAAAAAAAAAAAAC"); status != http.StatusOK {
		t.Fatalf("approve = %d %s", status, raw)
	}

	recheck := `{"sessionId":"s1","toolUseId":"t2","items":[{"kind":"message","via":"browser","place":"mail.example.com","to":"kim@example.com","toKnown":true,"content":"Hello"}]}`
	if got := sendCall[controllers.LadoSendCheckResponse](t, srv, http.MethodPost, "/api/v1/lado/send-checks", recheck, http.StatusOK); got.Decision != "allow" {
		t.Fatalf("check after approval = %+v, want allow", got)
	}
	listed := sendCall[controllers.ListLadoSendPermitsResponse](t, srv, http.MethodGet, "/api/v1/lado/send-permits?projectId=p1", "", http.StatusOK)
	if len(listed.Permits) != 1 || listed.Permits[0].Status != "used" || !listed.Permits[0].Items[0].Used {
		t.Fatalf("permits = %+v", listed.Permits)
	}
}
