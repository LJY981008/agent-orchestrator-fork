package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/access"
	"github.com/aoagents/agent-orchestrator/backend/internal/caller"
	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	chatsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/chat"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/ladoblob"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// LADO fork (#143): the daemon's real gate, as wireLado installs it on the
// session manager and the Chat service, lets a person's message or answer
// reach a LADO worker only with the desktop app's origin proof, refuses the
// rest with LADO_HUMAN_INPUT_REQUIRES_APP and audits each refusal. AO's own
// messages that no request names the worker for still reach it.

// ladoHumanInputDaemon is the session manager and the Chat service over
// store, with the gate wireLado builds.
type ladoHumanInputDaemon struct {
	sessions *sessionmanager.Manager
	chat     *chatsvc.Service
	relayed  *ladoRelayChat
}

func newLadoHumanInputDaemon(t *testing.T, store *sqlite.Store) ladoHumanInputDaemon {
	t.Helper()
	reg, err := buildAgentRegistry()
	if err != nil {
		t.Fatalf("agent registry: %v", err)
	}
	relayed := &ladoRelayChat{}
	sessions := sessionmanager.New(sessionmanager.Deps{Agents: agentRegistry{reg: reg}, Store: store, Messenger: &ladoPaneMessenger{}, Chat: relayed, DataDir: t.TempDir()})
	chat := chatsvc.New(chatsvc.Options{Sessions: store})
	wireLado(store, sessions, chat, nil, nil)
	return ladoHumanInputDaemon{sessions: sessions, chat: chat, relayed: relayed}
}

// ladoDesktopCtx is a request's context as the desktop origin middleware
// leaves it.
func ladoDesktopCtx(verified bool, reason string, direct domain.SessionID) context.Context {
	return ladopresence.WithDesktop(context.Background(), ladopresence.DesktopOrigin{Verified: verified, Reason: reason, DirectSession: direct})
}

// ladoAuditTail returns the id of the latest audit event about session.
func ladoAuditTail(t *testing.T, store *sqlite.Store, session domain.SessionID) int64 {
	t.Helper()
	ev, found, err := store.LatestLadoAuditEvent(context.Background(), "session", string(session))
	if err != nil {
		t.Fatalf("read audit: %v", err)
	}
	if !found {
		return 0
	}
	return ev.ID
}

// requireLadoHumanInputRefused checks err is the human input refusal for
// worker and that it added exactly one audit event, which it returns the id
// of.
func requireLadoHumanInputRefused(t *testing.T, store *sqlite.Store, worker domain.SessionID, before int64, err error, input, reason string) int64 {
	t.Helper()
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Code != domain.LadoHumanInputRequiresApp || apiErr.Kind != apierr.KindForbidden {
		t.Fatalf("error = %v, want forbidden %s", err, domain.LadoHumanInputRequiresApp)
	}
	if apiErr.Details["sessionId"] != string(worker) || apiErr.Details["input"] != input || apiErr.Details["reason"] != reason {
		t.Fatalf("details = %v, want session %s input %s reason %s", apiErr.Details, worker, input, reason)
	}
	ev, found, readErr := store.LatestLadoAuditEvent(context.Background(), "session", string(worker))
	if readErr != nil || !found || ev.ID != before+1 && before != 0 || ev.Action != domain.LadoHumanInputAuditRefused || ev.Actor != "lado" {
		t.Fatalf("audit after refusal = %+v (found %v, err %v), want one %s after %d", ev, found, readErr, domain.LadoHumanInputAuditRefused, before)
	}
	var payload map[string]any
	if err := json.Unmarshal(ev.Payload, &payload); err != nil || payload["input"] != input || payload["reason"] != reason || payload["projectId"] != "mer" {
		t.Fatalf("audit payload = %s (%v)", ev.Payload, err)
	}
	return ev.ID
}

func TestLadoHumanInputNeedsTheDesktopApp(t *testing.T) {
	store := sqlitetest.MustOpen(t)
	at := time.Now().UTC().Truncate(time.Second)
	worker := seedLadoConflictWorker(t, store, "single", domain.HarnessClaudeCode, domain.ActivityIdle, at)
	d := newLadoHumanInputDaemon(t, store)
	human := ports.ChatUserMessage{Text: "이어서 해", Origin: domain.MessageOriginHuman}
	userAuthored := ports.MessageDeliveryOptions{AuthoredByUser: true}
	tail := ladoAuditTail(t, store, worker)

	// ① A person's message without the proof: the session manager's /send
	// path and the Chat composer's.
	missing := ladoDesktopCtx(false, ladopresence.DesktopMissing, worker)
	tail = requireLadoHumanInputRefused(t, store, worker, tail,
		d.sessions.SendWithOptions(missing, worker, "이어서 해", nil, userAuthored), "message", "missing")
	_, err := d.chat.Send(missing, worker, human)
	tail = requireLadoHumanInputRefused(t, store, worker, tail, err, "message", "missing")
	_, err = d.chat.Send(context.Background(), worker, human)
	tail = requireLadoHumanInputRefused(t, store, worker, tail, err, "message", "missing")
	if len(d.relayed.relayed()) != 0 {
		t.Fatal("a refused message reached the worker")
	}

	// ② With the app's proof the same message passes the gate.
	verified := ladoDesktopCtx(true, "", worker)
	if err := d.sessions.SendWithOptions(verified, worker, "이어서 해", nil, userAuthored); err != nil {
		t.Fatalf("verified send = %v", err)
	}
	if turns := d.relayed.relayed(); len(turns) != 1 || turns[0].id != worker {
		t.Fatalf("relayed = %+v, want the verified message", turns)
	}
	_, err = d.chat.Send(verified, worker, human)
	requireNotLadoHumanInputRefusal(t, "verified chat send", err)
	requireNotLadoHumanInputRefusal(t, "verified resolve", d.chat.Resolve(verified, worker, "r-1", ports.ChatDecision{ID: "accept"}))

	// ③ A paired device's credential is no person's proof.
	device := access.WithCaller(ladoDesktopCtx(false, ladopresence.DesktopMissing, worker), access.Caller{Kind: access.CallerDevice, ID: "phone-1"})
	_, err = d.chat.Send(device, worker, human)
	tail = requireLadoHumanInputRefused(t, store, worker, tail, err, "message", "missing")

	// ④ A caller header alone, as an orchestrator's MCP pending_respond or a
	// CLI inside a session sends it, answers and writes nothing.
	orchestrator := caller.With(ladoDesktopCtx(false, ladopresence.DesktopMissing, worker), "mer-orchestrator-1")
	tail = requireLadoHumanInputRefused(t, store, worker, tail,
		d.chat.Resolve(orchestrator, worker, "r-1", ports.ChatDecision{ID: "accept"}), "answer", "missing")
	tail = requireLadoHumanInputRefused(t, store, worker, tail,
		d.chat.ResolveInput(orchestrator, worker, "r-1", ports.ChatInputResponse{Action: ports.ChatInputActionAccept}), "answer", "missing")
	tail = requireLadoHumanInputRefused(t, store, worker, tail,
		d.sessions.SendWithOptions(orchestrator, worker, "이어서 해", nil, userAuthored), "message", "missing")

	// ⑤ A request whose path names the worker says itself who wrote it: a
	// send with no flag under the relay's label, and a body shaped as a
	// coordination delivery, need the proof as well.
	tail = requireLadoHumanInputRefused(t, store, worker, tail,
		d.sessions.SendWithOptions(missing, worker, "이어서 해", nil, ports.MessageDeliveryOptions{SenderName: domain.LadoRelaySenderLabel}), "message", "missing")
	tail = requireLadoHumanInputRefused(t, store, worker, tail,
		d.sessions.SendWithOptions(missing, worker, domain.WrapSessionDelivery("d-1", "이어서 해"), nil, ports.MessageDeliveryOptions{}), "message", "missing")
	// A replayed proof is refused with its reason.
	tail = requireLadoHumanInputRefused(t, store, worker, tail,
		d.sessions.SendWithOptions(ladoDesktopCtx(false, ladopresence.DesktopReplayed, worker), worker, "이어서 해", nil, userAuthored), "message", "replayed")

	if len(d.relayed.relayed()) != 1 {
		t.Fatalf("relayed = %+v, want only the verified message", d.relayed.relayed())
	}

	// ⑥ AO's own messages that no request names the worker for still reach
	// it: a nudge with no request, and one from a request about another
	// path.
	if err := d.sessions.SendWithOptions(context.Background(), worker, "CI failed", nil, ports.MessageDeliveryOptions{}); err != nil {
		t.Fatalf("daemon nudge = %v", err)
	}
	if err := d.sessions.SendWithOptions(ladoDesktopCtx(false, ladopresence.DesktopMissing, ""), worker, domain.WrapSessionDelivery("d-2", "보고"), nil, ports.MessageDeliveryOptions{}); err != nil {
		t.Fatalf("coordination relay from another request = %v", err)
	}
	if len(d.relayed.relayed()) != 3 {
		t.Fatalf("relayed = %+v, want the two AO messages too", d.relayed.relayed())
	}
	if got := ladoAuditTail(t, store, worker); got != tail {
		t.Fatalf("audit tail = %d, want %d: passing messages are not audited", got, tail)
	}
}

// requireNotLadoHumanInputRefusal checks err, if any, is not the human input
// refusal: the Chat service here has no controller, so a call that passed
// the gate fails later for that.
func requireNotLadoHumanInputRefusal(t *testing.T, name string, err error) {
	t.Helper()
	var apiErr *apierr.Error
	if errors.As(err, &apiErr) && apiErr.Code == domain.LadoHumanInputRequiresApp {
		t.Fatalf("%s = %v, want past the gate", name, err)
	}
}

// ⑥ Outside LADO workers nothing changes: an orchestrator of the LADO
// project, and a worker of a project with LADO mode off.
func TestLadoHumanInputLeavesOtherSessionsAlone(t *testing.T) {
	ctx := context.Background()
	store := sqlitetest.MustOpen(t)
	at := time.Now().UTC().Truncate(time.Second)
	seedLadoConflictWorker(t, store, "single", domain.HarnessClaudeCode, domain.ActivityIdle, at)
	if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: "plain", Path: t.TempDir(), RegisteredAt: at}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	var targets []domain.SessionID
	for _, rec := range []domain.SessionRecord{
		{ProjectID: "mer", Kind: domain.KindOrchestrator, Harness: domain.HarnessClaudeCode, Mode: domain.SessionModeChat},
		{ProjectID: "plain", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, Mode: domain.SessionModeChat},
	} {
		rec.CreatedAt, rec.UpdatedAt = at, at
		created, err := store.CreateSession(ctx, rec)
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		targets = append(targets, created.ID)
	}
	d := newLadoHumanInputDaemon(t, store)
	for _, target := range targets {
		missing := ladoDesktopCtx(false, ladopresence.DesktopMissing, target)
		if err := d.sessions.SendWithOptions(missing, target, "이어서 해", nil, ports.MessageDeliveryOptions{AuthoredByUser: true}); err != nil {
			t.Fatalf("send to %s = %v", target, err)
		}
		requireNotLadoHumanInputRefusal(t, "resolve", d.chat.Resolve(missing, target, "r-1", ports.ChatDecision{ID: "accept"}))
		if got := ladoAuditTail(t, store, target); got != 0 {
			t.Fatalf("audit about %s = %d, want none", target, got)
		}
	}
}

// ⑥ `ao lado relay` reaches the worker through the HTTP route with the
// desktop origin middleware on, and no proof: its path names no worker.
func TestLadoHumanInputLetsTheRelayRouteThrough(t *testing.T) {
	store := sqlitetest.MustOpen(t)
	at := time.Now().UTC().Truncate(time.Second)
	worker := seedLadoConflictWorker(t, store, "single", domain.HarnessClaudeCode, domain.ActivityIdle, at)
	orchestrator := seedLadoRelayOrchestrator(t, store, at,
		"그 워커에게 이어서 해. src/login.go 테스트를 고쳐", "[LADO] 계획 검토가 끝났습니다")
	d := newLadoHumanInputDaemon(t, store)
	blobs := ladoblob.New(t.TempDir())
	t.Cleanup(func() { _ = blobs.Close() })
	if _, err := blobs.Put([]byte(ladoVerifyPlan)); err != nil {
		t.Fatalf("pin the plan: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	presence := ladopresence.New("desktop-token", true, false, nil)
	srv := httptest.NewServer(httpd.NewRouterWithControl(config.Config{}, log, nil,
		httpd.APIDeps{LadoRelay: wireLadoRelay(store, blobs, d.sessions, log), LadoPresence: presence}, httpd.ControlDeps{}))
	t.Cleanup(srv.Close)

	status, body := ladoRelayCall(t, srv, http.MethodPost, "/api/v1/lado/relays", controllers.CreateLadoRelayRequest{
		SessionID: string(orchestrator), Task: "#12", Evidence: "그 워커에게 이어서 해", Message: "src/login.go 테스트를 고쳐",
	})
	if status != http.StatusCreated {
		t.Fatalf("POST relay = %d %s", status, body)
	}
	if turns := d.relayed.relayed(); len(turns) != 1 || turns[0].id != worker {
		t.Fatalf("relayed = %+v, want the relay to %s", turns, worker)
	}
	if ev, found, err := store.LatestLadoAuditEvent(context.Background(), "session", string(worker)); err != nil || found && ev.Action == domain.LadoHumanInputAuditRefused {
		t.Fatalf("latest audit about the worker = %+v (%v), want no refused human input", ev, err)
	}
}
