package ladogate_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/access"
	"github.com/aoagents/agent-orchestrator/backend/internal/caller"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladogate"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
)

// fakeAudit records the audit events the gate appends.
type fakeAudit struct {
	events []domain.LadoAuditEvent
	err    error
}

func (f *fakeAudit) AppendLadoAuditEvent(_ context.Context, ev domain.LadoAuditEvent) (domain.LadoAuditEvent, error) {
	if f.err != nil {
		return domain.LadoAuditEvent{}, f.err
	}
	f.events = append(f.events, ev)
	return ev, nil
}

// humanInputGate has a LADO worker lado-1, an orchestrator lado-orch of the
// same project and a worker plain-1 of a project with LADO mode off, with the
// human input rule on.
func humanInputGate() (*ladogate.Gate, *fakeAudit) {
	gate := newGate(ladoProject(), fakeSessions{records: map[domain.SessionID]domain.SessionRecord{
		"lado-1":    {ID: "lado-1", ProjectID: "lado", Kind: domain.KindWorker},
		"lado-orch": {ID: "lado-orch", ProjectID: "lado", Kind: domain.KindOrchestrator},
		"plain-1":   {ID: "plain-1", ProjectID: "plain", Kind: domain.KindWorker},
	}})
	audit := &fakeAudit{}
	gate.SetHumanInput(audit)
	return gate, audit
}

func desktop(verified bool, reason string, direct domain.SessionID) context.Context {
	return ladopresence.WithDesktop(context.Background(), ladopresence.DesktopOrigin{Verified: verified, Reason: reason, DirectSession: direct})
}

func requireHumanInputRefusal(t *testing.T, err error, input, reason, origin string) {
	t.Helper()
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %v, want %s", err, domain.LadoHumanInputRequiresApp)
	}
	if apiErr.Kind != apierr.KindForbidden || apiErr.Code != domain.LadoHumanInputRequiresApp {
		t.Fatalf("error = %s (kind %d), want forbidden %s", apiErr.Code, apiErr.Kind, domain.LadoHumanInputRequiresApp)
	}
	want := map[string]any{"sessionId": "lado-1", "input": input, "reason": reason, "origin": origin}
	for key, value := range want {
		if apiErr.Details[key] != value {
			t.Fatalf("details = %v, want %v", apiErr.Details, want)
		}
	}
}

// Row: another session's or automation's message is refused as before, with
// LADO_SEND_REFUSED, before any desktop origin is looked at.
func TestHumanInputSessionAndAutomationStayRefusedFirst(t *testing.T) {
	gate, audit := humanInputGate()
	for _, origin := range []ports.SendOrigin{ports.SendOriginSession, ports.SendOriginAutomation} {
		requireRefusal(t, gate.AuthorizeSend(desktop(true, "", "lado-1"), "lado-1", origin), "LADO_SEND_REFUSED")
	}
	if len(audit.events) != 0 {
		t.Fatalf("audit = %+v, want none", audit.events)
	}
}

// Row: a person's message or answer with the app's proof, or with development
// presence, passes.
func TestHumanInputWithTheDesktopOriginPasses(t *testing.T) {
	gate, audit := humanInputGate()
	for name, ctx := range map[string]context.Context{
		"app proof": desktop(true, "", "lado-1"),
		"dev":       ladopresence.WithDesktop(context.Background(), ladopresence.DesktopOrigin{Verified: true, Dev: true}),
	} {
		if err := gate.AuthorizeSend(ctx, "lado-1", ports.SendOriginHuman); err != nil {
			t.Fatalf("%s: message = %v", name, err)
		}
		if err := gate.AuthorizeAnswer(ctx, "lado-1"); err != nil {
			t.Fatalf("%s: answer = %v", name, err)
		}
	}
	if len(audit.events) != 0 {
		t.Fatalf("audit = %+v, want none", audit.events)
	}
}

// Row: a person's message or answer without a verified proof is refused and
// audited, with the reason the middleware found.
func TestHumanInputWithoutTheDesktopOriginIsRefusedAndAudited(t *testing.T) {
	for _, reason := range []string{ladopresence.DesktopMissing, ladopresence.DesktopInvalid, ladopresence.DesktopExpired, ladopresence.DesktopReplayed, ladopresence.DesktopUnavailable} {
		t.Run(reason, func(t *testing.T) {
			gate, audit := humanInputGate()
			ctx := desktop(false, reason, "lado-1")
			requireHumanInputRefusal(t, gate.AuthorizeSend(ctx, "lado-1", ports.SendOriginHuman), "message", reason, "human")
			requireHumanInputRefusal(t, gate.AuthorizeAnswer(ctx, "lado-1"), "answer", reason, "human")
			if len(audit.events) != 2 {
				t.Fatalf("audit = %+v, want two refusals", audit.events)
			}
			ev := audit.events[0]
			if ev.Actor != "lado" || ev.Action != domain.LadoHumanInputAuditRefused || ev.SubjectKind != "session" || ev.SubjectID != "lado-1" {
				t.Fatalf("audit event = %+v", ev)
			}
			var payload map[string]any
			if err := json.Unmarshal(ev.Payload, &payload); err != nil {
				t.Fatal(err)
			}
			if payload["sessionId"] != "lado-1" || payload["projectId"] != "lado" || payload["input"] != "message" ||
				payload["reason"] != reason || payload["origin"] != "human" {
				t.Fatalf("payload = %v", payload)
			}
		})
	}
}

// Row: a person's input with only a caller header (MCP pending_respond, a CLI
// inside a session) or a paired device's credential is refused the same way,
// and the audit names the caller.
func TestHumanInputFromACallerOrADeviceIsRefused(t *testing.T) {
	gate, audit := humanInputGate()
	agent := caller.With(desktop(false, ladopresence.DesktopMissing, "lado-1"), "lado-orch")
	requireHumanInputRefusal(t, gate.AuthorizeAnswer(agent, "lado-1"), "answer", "missing", "human")
	device := access.WithCaller(desktop(false, ladopresence.DesktopMissing, ""), access.Caller{Kind: access.CallerDevice, ID: "phone-1"})
	requireHumanInputRefusal(t, gate.AuthorizeSend(device, "lado-1", ports.SendOriginHuman), "message", "missing", "human")
	var first, second map[string]any
	_ = json.Unmarshal(audit.events[0].Payload, &first)
	_ = json.Unmarshal(audit.events[1].Payload, &second)
	if first["callerSessionId"] != "lado-orch" || first["callerKind"] != access.CallerUser {
		t.Fatalf("caller payload = %v", first)
	}
	if second["callerKind"] != access.CallerDevice {
		t.Fatalf("device payload = %v", second)
	}
	// A context no request classified carries no proof either.
	requireHumanInputRefusal(t, gate.AuthorizeSend(context.Background(), "lado-1", ports.SendOriginHuman), "message", "missing", "human")
}

// Row: AO's own and the report relay's messages of a request whose path names
// the worker need the proof too: such a request says itself who wrote it.
func TestHumanInputDirectRequestsNeedTheDesktopOrigin(t *testing.T) {
	gate, audit := humanInputGate()
	ctx := desktop(false, ladopresence.DesktopMissing, "lado-1")
	requireHumanInputRefusal(t, gate.AuthorizeSend(ctx, "lado-1", ports.SendOriginDaemon), "message", "missing", "daemon")
	requireHumanInputRefusal(t, gate.AuthorizeSend(ctx, "lado-1", ports.SendOriginCoordination), "message", "missing", "coordination")
	if len(audit.events) != 2 {
		t.Fatalf("audit = %+v, want two refusals", audit.events)
	}
	if err := gate.AuthorizeSend(desktop(true, "", "lado-1"), "lado-1", ports.SendOriginDaemon); err != nil {
		t.Fatalf("direct daemon message with the proof = %v", err)
	}
}

// Row: AO's own and the report relay's messages that no request names the
// worker for (nudges, `ao lado relay`, report relays, webhooks) pass.
func TestHumanInputIndirectAOMessagesPass(t *testing.T) {
	gate, audit := humanInputGate()
	for name, ctx := range map[string]context.Context{
		"in-process":           context.Background(),
		"relay request":        desktop(false, ladopresence.DesktopMissing, ""),
		"another session path": desktop(false, ladopresence.DesktopMissing, "lado-orch"),
	} {
		for _, origin := range []ports.SendOrigin{ports.SendOriginDaemon, ports.SendOriginCoordination} {
			if err := gate.AuthorizeSend(ctx, "lado-1", origin); err != nil {
				t.Fatalf("%s %s = %v", name, origin, err)
			}
		}
	}
	if len(audit.events) != 0 {
		t.Fatalf("audit = %+v, want none", audit.events)
	}
}

// Row: orchestrators, projects with LADO mode off and unknown sessions stay
// outside the rule.
func TestHumanInputOutsideLadoWorkersIsUnchanged(t *testing.T) {
	gate, audit := humanInputGate()
	ctx := desktop(false, ladopresence.DesktopMissing, "lado-orch")
	for _, target := range []domain.SessionID{"lado-orch", "plain-1", "unknown"} {
		if err := gate.AuthorizeSend(ctx, target, ports.SendOriginHuman); err != nil {
			t.Fatalf("message to %s = %v", target, err)
		}
		if err := gate.AuthorizeAnswer(ctx, target); err != nil {
			t.Fatalf("answer to %s = %v", target, err)
		}
	}
	if len(audit.events) != 0 {
		t.Fatalf("audit = %+v, want none", audit.events)
	}
}

// Without SetHumanInput the gate lets a person's input through as before #143.
func TestHumanInputRuleIsOffUntilSet(t *testing.T) {
	gate := newGate(ladoProject(), fakeSessions{records: map[domain.SessionID]domain.SessionRecord{
		"lado-1": {ID: "lado-1", ProjectID: "lado", Kind: domain.KindWorker},
	}})
	if err := gate.AuthorizeSend(context.Background(), "lado-1", ports.SendOriginHuman); err != nil {
		t.Fatalf("message = %v", err)
	}
	if err := gate.AuthorizeAnswer(context.Background(), "lado-1"); err != nil {
		t.Fatalf("answer = %v", err)
	}
}

// A failed audit write leaves the refusal as it is; a failed session read
// refuses with the read error.
func TestHumanInputAuditFailureAndReadErrors(t *testing.T) {
	gate, audit := humanInputGate()
	audit.err = errors.New("disk full")
	requireHumanInputRefusal(t, gate.AuthorizeSend(context.Background(), "lado-1", ports.SendOriginHuman), "message", "missing", "human")

	readErr := errors.New("database is locked")
	unreadable := newGate(ladoProject(), fakeSessions{err: readErr})
	unreadable.SetHumanInput(&fakeAudit{})
	if err := unreadable.AuthorizeAnswer(context.Background(), "lado-1"); !errors.Is(err, readErr) {
		t.Fatalf("answer when the session cannot be read = %v, want the read error", err)
	}
}
