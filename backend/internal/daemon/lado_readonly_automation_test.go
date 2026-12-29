package daemon

// LADO fork (issue #135): read-only automations in a project in LADO mode,
// through the real store, the gate wireLado installs and the automation
// scheduler wireLadoAutomationGate hands it to.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	automationsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/automation"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladogate"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// readOnlyAutomationSpawner records the scheduler's launch calls; every
// spawn fails as unavailable, so a run it reached goes back to pending.
type readOnlyAutomationSpawner struct {
	spawns  []ports.SpawnConfig
	sends   []domain.SessionID
	resumes []domain.SessionID
}

func (s *readOnlyAutomationSpawner) Spawn(_ context.Context, cfg ports.SpawnConfig) (domain.Session, int, int, error) {
	s.spawns = append(s.spawns, cfg)
	return domain.Session{}, 0, 0, apierr.Unavailable("SPAWN_UNAVAILABLE", "no runtime in this test")
}

func (s *readOnlyAutomationSpawner) RequestKill(context.Context, domain.SessionID) (sessionmanager.KillResult, error) {
	return sessionmanager.KillResult{}, nil
}

func (s *readOnlyAutomationSpawner) ResumeAutomationAgent(ctx context.Context, id domain.SessionID, _ string) error {
	return s.ResumeAgent(ctx, id)
}

func (s *readOnlyAutomationSpawner) SendAutomationPrompt(ctx context.Context, id domain.SessionID, message, clientMessageID, _, _ string) error {
	return s.SendWithClientMessageID(ctx, id, message, clientMessageID)
}

func (s *readOnlyAutomationSpawner) RequestAutomationKill(ctx context.Context, id domain.SessionID, _ string) (sessionmanager.KillResult, error) {
	return s.RequestKill(ctx, id)
}

func (s *readOnlyAutomationSpawner) ResumeAgent(_ context.Context, id domain.SessionID) error {
	s.resumes = append(s.resumes, id)
	return nil
}

func (s *readOnlyAutomationSpawner) SendWithClientMessageID(_ context.Context, id domain.SessionID, _, _ string) error {
	s.sends = append(s.sends, id)
	return nil
}

// gateSource stands for the session manager the daemon wires LADO on.
type gateSource struct{ gate ports.WorkGate }

func (g gateSource) LadoWorkGate() ports.WorkGate { return g.gate }

type readOnlyAutomationFixture struct {
	store *sqlite.Store
	gate  *ladogate.Gate
	base  time.Time
}

// newReadOnlyAutomationFixture opens a store with project "lado" in LADO mode
// and project "plain" without it, and wires LADO's gate on it as the daemon
// does.
func newReadOnlyAutomationFixture(t *testing.T) readOnlyAutomationFixture {
	t.Helper()
	ctx := context.Background()
	store := sqlitetest.MustOpen(t)
	base := time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC)
	for _, id := range []string{"lado", "plain"} {
		if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: id, Path: "/tmp/" + id, RegisteredAt: base}); err != nil {
			t.Fatalf("seed project %s: %v", id, err)
		}
	}
	sessions, chat := &ladoGateSink{}, &ladoGateSink{}
	wireLado(store, sessions, chat, nil, nil)
	gate, ok := sessions.gate.(*ladogate.Gate)
	if !ok {
		t.Fatalf("wireLado installed %T, want *ladogate.Gate", sessions.gate)
	}
	if _, err := store.SetLadoMode(ctx, "lado", true, base); err != nil {
		t.Fatalf("SetLadoMode: %v", err)
	}
	return readOnlyAutomationFixture{store: store, gate: gate, base: base}
}

func (f readOnlyAutomationFixture) automation(t *testing.T, project, id string, continueSession bool) domain.Automation {
	t.Helper()
	created, err := f.store.CreateAutomation(context.Background(), domain.Automation{
		ID: domain.AutomationID(id), ProjectID: domain.ProjectID(project), DisplayName: "Morning check " + id, Prompt: "Report",
		Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, ContinueSession: continueSession,
		RRuleText: "FREQ=DAILY", Timezone: "UTC", Enabled: true,
		NextRunAt: f.base.Add(30 * 24 * time.Hour), CreatedAt: f.base, UpdatedAt: f.base,
	})
	if err != nil {
		t.Fatalf("create automation %s: %v", id, err)
	}
	return created
}

func (f readOnlyAutomationFixture) pendingRun(t *testing.T, automation, id string, at time.Time) {
	t.Helper()
	if _, _, err := f.store.CreateAutomationRun(context.Background(), domain.AutomationRun{
		ID: domain.AutomationRunID(id), AutomationID: domain.AutomationID(automation), ScheduledFor: at,
		Status: domain.AutomationRunPending, CreatedAt: at, UpdatedAt: at,
	}); err != nil {
		t.Fatalf("create run %s: %v", id, err)
	}
}

// chatSession runs one finished occurrence of the automation that left a live
// Chat worker session behind, as an automation run started before LADO
// recorded launches does: no launch record.
func (f readOnlyAutomationFixture) chatSession(t *testing.T, project, automation, run string, at time.Time) domain.SessionRecord {
	t.Helper()
	ctx := context.Background()
	f.pendingRun(t, automation, run, at)
	claimed, ok, err := f.store.ClaimNextAutomationRun(ctx, at, at.Add(time.Minute))
	if err != nil || !ok || claimed.ID != domain.AutomationRunID(run) {
		t.Fatalf("claim %s = %+v, %v, %v", run, claimed, ok, err)
	}
	runID := domain.AutomationRunID(run)
	rec, _, err := f.store.CreateAutomationSession(ctx, domain.SessionRecord{
		ProjectID: domain.ProjectID(project), Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, Mode: domain.SessionModeChat,
		AutomationRunID: &runID,
		Activity:        domain.Activity{State: domain.ActivityIdle, LastActivityAt: at},
		FirstSignalAt:   at, CreatedAt: at, UpdatedAt: at,
	})
	if err != nil {
		t.Fatalf("create automation session: %v", err)
	}
	if ok, err := f.store.MarkAutomationRunRunning(ctx, runID, rec.ID, at); err != nil || !ok {
		t.Fatalf("mark %s running: %v, %v", run, ok, err)
	}
	if ok, err := f.store.CompleteAutomationRun(ctx, runID, at.Add(time.Minute)); err != nil || !ok {
		t.Fatalf("complete %s: %v, %v", run, ok, err)
	}
	return rec
}

func refusalReason(t *testing.T, err error) string {
	t.Helper()
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Code != domain.LadoAutomationRefusedCode {
		t.Fatalf("err = %v, want %s", err, domain.LadoAutomationRefusedCode)
	}
	reason, _ := apiErr.Details["reason"].(string)
	return reason
}

// The gate admits a read-only automation of a project in LADO mode and runs
// its session read-only, refuses it once its access is writes, and leaves a
// project without LADO mode as it was.
func TestReadOnlyAutomationGateAdmitsAndRefusesThroughTheStore(t *testing.T) {
	ctx := context.Background()
	f := newReadOnlyAutomationFixture(t)
	f.automation(t, "lado", "auto-lado", true)
	f.automation(t, "plain", "auto-plain", true)
	runID := domain.AutomationRunID("run-new")
	cfg := func(project, automation string) ports.SpawnConfig {
		return ports.SpawnConfig{
			ProjectID: domain.ProjectID(project), Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode,
			AutomationRunID: &runID, AutomationID: domain.AutomationID(automation), Prompt: "Report",
		}
	}

	if err := f.gate.AuthorizeAutomation(ctx, cfg("lado", "auto-lado")); err != nil {
		t.Fatalf("AuthorizeAutomation(read-only) = %v, want nil", err)
	}
	if err := f.gate.AuthorizeSpawn(ctx, cfg("lado", "auto-lado")); err != nil {
		t.Fatalf("AuthorizeSpawn(read-only) = %v, want nil", err)
	}
	session := f.chatSession(t, "lado", "auto-lado", "run-old", f.base.Add(time.Hour))
	if !f.gate.ReadOnlySession(ctx, session.ID) || !f.gate.ReadOnlyAutomation(ctx, session.ID) {
		t.Fatal("the automation session of a project in LADO mode is not read-only")
	}
	// The scheduler continues a session through the session manager, whose
	// send names no sender: LADO lets it through.
	if err := f.gate.AuthorizeSend(ctx, session.ID, ports.SendOriginDaemon); err != nil {
		t.Fatalf("AuthorizeSend(daemon) = %v, want nil", err)
	}

	audit := domain.LadoAuditEvent{Actor: "api", At: f.base}
	for _, id := range []domain.AutomationID{"auto-lado", "auto-plain"} {
		if _, err := f.store.SetLadoAutomationAccess(ctx, id, domain.LadoAutomationWrites, nil, audit); err != nil {
			t.Fatalf("SetLadoAutomationAccess(%s): %v", id, err)
		}
	}
	if reason := refusalReason(t, f.gate.AuthorizeAutomation(ctx, cfg("lado", "auto-lado"))); reason != domain.LadoAutomationRefusedWrites {
		t.Fatalf("refusal reason = %q, want %q", reason, domain.LadoAutomationRefusedWrites)
	}
	if reason := refusalReason(t, f.gate.AuthorizeSpawn(ctx, cfg("lado", "auto-lado"))); reason != domain.LadoAutomationRefusedWrites {
		t.Fatalf("spawn refusal reason = %q, want %q", reason, domain.LadoAutomationRefusedWrites)
	}
	if err := f.gate.AuthorizeAutomation(ctx, cfg("plain", "auto-plain")); err != nil {
		t.Fatalf("AuthorizeAutomation outside LADO mode = %v, want nil whatever the access", err)
	}
	if err := f.gate.AuthorizeSpawn(ctx, cfg("plain", "auto-plain")); err != nil {
		t.Fatalf("AuthorizeSpawn outside LADO mode = %v, want nil", err)
	}
}

// A Chat automation session started before LADO mode was on, still alive and
// with no launch record, is not continued: the scheduler starts a new session
// instead of sending to it. A launch record for the current allowances makes
// it continuable, and changing the allowances ends that.
func TestReadOnlyAutomationContinuesOnlyRecordedLaunches(t *testing.T) {
	ctx := context.Background()
	f := newReadOnlyAutomationFixture(t)
	f.automation(t, "lado", "auto-lado", true)
	f.automation(t, "plain", "auto-plain", true)
	old := f.chatSession(t, "lado", "auto-lado", "run-old", f.base.Add(time.Hour))
	plain := f.chatSession(t, "plain", "auto-plain", "run-plain-old", f.base.Add(time.Hour))

	if f.gate.ContinuableAutomationSession(ctx, old.ID) {
		t.Fatal("a session with no launch record is continuable")
	}
	if !f.gate.ContinuableAutomationSession(ctx, plain.ID) {
		t.Fatal("a session outside LADO mode is not continuable")
	}

	// Through the scheduler: the next run spawns, it neither sends to the
	// old session nor resumes it.
	spawner := &readOnlyAutomationSpawner{}
	now := f.base.Add(24 * time.Hour)
	svc := automationsvc.New(automationsvc.Deps{Store: f.store, Spawner: spawner, Clock: func() time.Time { return now }})
	wireLadoAutomationGate(svc, gateSource{gate: f.gate})
	f.pendingRun(t, "auto-lado", "run-next", now)
	_ = svc.Tick(ctx, now)
	if len(spawner.sends) != 0 || len(spawner.resumes) != 0 {
		t.Fatalf("sends %v resumes %v, want none to the unrecorded session", spawner.sends, spawner.resumes)
	}
	if len(spawner.spawns) != 1 || spawner.spawns[0].AutomationID != "auto-lado" {
		t.Fatalf("spawns = %+v, want one new session for auto-lado", spawner.spawns)
	}

	_, allowances, readOnly, err := f.gate.LaunchLadoAutomation(ctx, old.ID)
	if err != nil || !readOnly || len(allowances) != 0 {
		t.Fatalf("LaunchReadOnlyAutomation = %v, %v, %v; want no allowances, read-only", allowances, readOnly, err)
	}
	if !f.gate.ContinuableAutomationSession(ctx, old.ID) {
		t.Fatal("a session launched with the current allowances is not continuable")
	}
	list := []domain.LadoAutomationAllowance{{Kind: domain.LadoAllowanceTool, Value: "mcp__claude-in-chrome__read_page"}}
	proof := domain.LadoPresenceProof{
		Nonce: "nonce-1", Action: domain.LadoPresenceAutomationAllowances, SubjectID: "auto-lado",
		ExpiresAt: now.Add(time.Minute), UsedAt: now,
	}
	if err := f.store.SetLadoAutomationAllowances(ctx, "auto-lado", list, domain.LadoAutomationAllowancesSHA256(nil), proof,
		domain.LadoAuditEvent{Actor: "human", At: now}, now); err != nil {
		t.Fatalf("SetLadoAutomationAllowances: %v", err)
	}
	if f.gate.ContinuableAutomationSession(ctx, old.ID) {
		t.Fatal("a session launched before the allowances changed is continuable")
	}
	_, allowances, readOnly, err = f.gate.LaunchLadoAutomation(ctx, old.ID)
	if err != nil || !readOnly || len(allowances) != 1 || allowances[0] != list[0] || !f.gate.ContinuableAutomationSession(ctx, old.ID) {
		t.Fatalf("relaunch = %v, %v; want the new list and a continuable session", allowances, readOnly)
	}
}

// startAutomations' wiring hands the session manager's gate to the
// scheduler: a run LADO mode refuses fails at once with its reason and
// launches nothing. Without a gate the scheduler is upstream's.
func TestAutomationGateWiringFailsRefusedRuns(t *testing.T) {
	ctx := context.Background()
	f := newReadOnlyAutomationFixture(t)
	f.automation(t, "lado", "auto-writes", false)
	if _, err := f.store.SetLadoAutomationAccess(ctx, "auto-writes", domain.LadoAutomationWrites, nil, domain.LadoAuditEvent{Actor: "api", At: f.base}); err != nil {
		t.Fatalf("SetLadoAutomationAccess: %v", err)
	}
	now := f.base.Add(time.Hour)

	// Without a gate the run reaches the spawner (which fails it back to
	// pending here, as any launch error).
	spawner := &readOnlyAutomationSpawner{}
	svc := automationsvc.New(automationsvc.Deps{Store: f.store, Spawner: spawner, Clock: func() time.Time { return now }})
	wireLadoAutomationGate(svc, struct{}{})
	f.pendingRun(t, "auto-writes", "run-1", now)
	_ = svc.Tick(ctx, now)
	if len(spawner.spawns) != 1 {
		t.Fatalf("spawns without a gate = %d, want 1", len(spawner.spawns))
	}

	spawner = &readOnlyAutomationSpawner{}
	later := now.Add(time.Hour)
	svc = automationsvc.New(automationsvc.Deps{Store: f.store, Spawner: spawner, Clock: func() time.Time { return later }})
	wireLadoAutomationGate(svc, gateSource{gate: f.gate})
	f.pendingRun(t, "auto-writes", "run-2", later)
	_ = svc.Tick(ctx, later)
	if len(spawner.spawns) != 0 {
		t.Fatalf("spawns = %+v, want none for a refused automation", spawner.spawns)
	}
	run, found, err := f.store.GetAutomationRun(ctx, "run-2")
	if err != nil || !found {
		t.Fatalf("GetAutomationRun: %v, %v", found, err)
	}
	if run.Status != domain.AutomationRunFailed || !strings.Contains(run.ErrorMessage, domain.LadoAutomationRefusedCode) ||
		!strings.Contains(run.ErrorMessage, "("+domain.LadoAutomationRefusedWrites+")") {
		t.Fatalf("refused run = %+v, want failed with the code and reason", run)
	}
	// A manager without a gate installs nothing.
	wireLadoAutomationGate(svc, gateSource{})
}
