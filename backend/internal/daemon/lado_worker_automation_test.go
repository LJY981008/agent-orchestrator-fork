package daemon

// LADO fork (issue #164): worker automations in a project in LADO mode and the
// close of a reported automation run, through the real store, the gate
// wireLado installs, the automation scheduler wireLadoAutomationGate hands it
// to, and the run reports route.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	automationsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/automation"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoautomation"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

// workerAutomationSpawner starts each automation session as a live Chat
// worker in the store, launches it through the gate as the session manager
// does, and ends a session it is asked to kill.
type workerAutomationSpawner struct {
	t       *testing.T
	store   *sqlite.Store
	launch  func(domain.SessionID) (domain.LadoAutomationAccess, bool)
	at      time.Time
	spawns  []ports.SpawnConfig
	kills   []domain.SessionID
	access  map[domain.SessionID]domain.LadoAutomationAccess
	created []domain.SessionRecord
}

func (s *workerAutomationSpawner) Spawn(ctx context.Context, cfg ports.SpawnConfig) (domain.Session, int, int, error) {
	s.spawns = append(s.spawns, cfg)
	rec, _, err := s.store.CreateAutomationSession(ctx, domain.SessionRecord{
		ProjectID: cfg.ProjectID, Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, Mode: domain.SessionModeChat,
		AutomationRunID: cfg.AutomationRunID,
		Activity:        domain.Activity{State: domain.ActivityActive, LastActivityAt: s.at},
		FirstSignalAt:   s.at, CreatedAt: s.at, UpdatedAt: s.at,
	})
	if err != nil {
		s.t.Fatalf("create automation session: %v", err)
	}
	access, ok := s.launch(rec.ID)
	if !ok {
		s.t.Fatalf("session %s is no LADO automation session", rec.ID)
	}
	s.access[rec.ID] = access
	s.created = append(s.created, rec)
	return domain.Session{SessionRecord: rec}, 0, 0, nil
}

func (s *workerAutomationSpawner) ResumeAutomationAgent(ctx context.Context, id domain.SessionID, _ string) error {
	return s.ResumeAgent(ctx, id)
}

func (s *workerAutomationSpawner) SendAutomationPrompt(ctx context.Context, id domain.SessionID, message, clientMessageID, _, _ string) error {
	return s.SendWithClientMessageID(ctx, id, message, clientMessageID)
}

func (s *workerAutomationSpawner) RequestAutomationKill(ctx context.Context, id domain.SessionID, _ string) (sessionmanager.KillResult, error) {
	return s.RequestKill(ctx, id)
}

func (s *workerAutomationSpawner) RequestKill(ctx context.Context, id domain.SessionID) (sessionmanager.KillResult, error) {
	s.kills = append(s.kills, id)
	rec, found, err := s.store.GetSession(ctx, id)
	if err != nil || !found {
		s.t.Fatalf("read killed session %s: %v %v", id, found, err)
	}
	rec.IsTerminated = true
	rec.Activity.State = domain.ActivityExited
	if err := s.store.UpdateSession(ctx, rec); err != nil {
		s.t.Fatalf("end session %s: %v", id, err)
	}
	return sessionmanager.KillResult{}, nil
}

func (s *workerAutomationSpawner) ResumeAgent(context.Context, domain.SessionID) error { return nil }

func (s *workerAutomationSpawner) SendWithClientMessageID(context.Context, domain.SessionID, string, string) error {
	return nil
}

// idleWithReport leaves the session idle after it reported state with note.
func idleWithReport(t *testing.T, store *sqlite.Store, id domain.SessionID, reportID string, state domain.ReportState, note string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	rec, found, err := store.GetSession(ctx, id)
	if err != nil || !found {
		t.Fatalf("read session %s: %v %v", id, found, err)
	}
	report := domain.ReportRecord{
		ID: reportID, SessionID: id, ProjectID: rec.ProjectID, State: state, Note: note,
		CreatedAt: at, AvailableAt: at, DeliveryState: domain.ReportPending, RepeatCount: 1,
	}
	if state == domain.ReportDone {
		report.SettlementDeadline = at.Add(domain.ReportSettlementWindow)
	}
	if _, err := store.CreateReport(ctx, report); err != nil {
		t.Fatalf("CreateReport: %v", err)
	}
	rec.Activity = domain.Activity{State: domain.ActivityIdle, LastActivityAt: at}
	if err := store.UpdateSession(ctx, rec); err != nil {
		t.Fatalf("idle session %s: %v", id, err)
	}
}

// A worker automation of a project in LADO mode starts with the rules'
// permission ceiling and the worker mark; its done report closes the run as
// completed and ends the session, which keeps its reports, and the run
// report route shows the note. A stuck report on the next run fails it with
// its note, never as unfinished, while the next occurrence starts.
func TestWorkerAutomationRunsAtTheCeilingAndClosesOnReport(t *testing.T) {
	ctx := context.Background()
	f := newReadOnlyAutomationFixture(t)
	rules := ladopolicy.New(ladopolicy.Deps{Store: f.store, Projects: f.store})
	if err := rules.EnsureBuiltins(ctx); err != nil {
		t.Fatalf("EnsureBuiltins: %v", err)
	}
	ceiling, err := rules.Ceiling(ctx)
	if err != nil || domain.LadoPermissionRank(ceiling) == 0 {
		t.Fatalf("rules ceiling = %q, %v", ceiling, err)
	}
	f.automation(t, "lado", "auto-w", false)
	proof := &domain.LadoPresenceProof{Nonce: "nonce-w", Action: domain.LadoPresenceAutomationAccess, SubjectID: "auto-w",
		ExpiresAt: f.base.Add(time.Hour), UsedAt: f.base}
	if _, err := f.store.SetLadoAutomationAccess(ctx, "auto-w", domain.LadoAutomationWorker, proof, domain.LadoAuditEvent{Actor: "human", At: f.base}); err != nil {
		t.Fatalf("SetLadoAutomationAccess: %v", err)
	}

	now := f.base.Add(time.Hour)
	spawner := &workerAutomationSpawner{t: t, store: f.store, at: now, access: map[domain.SessionID]domain.LadoAutomationAccess{}}
	spawner.launch = func(id domain.SessionID) (domain.LadoAutomationAccess, bool) {
		access, _, ok, err := f.gate.LaunchLadoAutomation(ctx, id)
		if err != nil {
			t.Fatalf("LaunchLadoAutomation: %v", err)
		}
		return access, ok
	}
	clock := now
	svc := automationsvc.New(automationsvc.Deps{Store: f.store, Spawner: spawner, Clock: func() time.Time { return clock }})
	wireLadoAutomationGate(svc, gateSource{gate: f.gate})

	f.pendingRun(t, "auto-w", "run-1", now)
	if err := svc.Tick(ctx, now); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if len(spawner.spawns) != 1 || spawner.spawns[0].AgentConfig.Permissions != ceiling {
		t.Fatalf("spawns = %+v, want one at the ceiling %q", spawner.spawns, ceiling)
	}
	session := spawner.created[0]
	if spawner.access[session.ID] != domain.LadoAutomationWorker {
		t.Fatalf("launch access = %q, want worker", spawner.access[session.ID])
	}
	if launch, found, err := f.store.LadoAutomationLaunch(ctx, session.ID); err != nil || !found || launch.Access != domain.LadoAutomationWorker {
		t.Fatalf("launch record = %+v %v %v", launch, found, err)
	}
	if f.gate.ReadOnlySession(ctx, session.ID) {
		t.Fatal("the worker automation session is read-only")
	}
	clamped, err := f.gate.ClampTurnSettings(ctx, session.ID, ports.ChatTurnSettings{Approval: domain.PermissionModeBypassPermissions})
	if err != nil || clamped.Approval != ceiling {
		t.Fatalf("ClampTurnSettings = %+v, %v; want the ceiling %q", clamped, err, ceiling)
	}

	// Still working: the run stays open.
	clock = now.Add(5 * time.Minute)
	if err := svc.Tick(ctx, clock); err != nil {
		t.Fatalf("Tick while working: %v", err)
	}
	if run, _, _ := f.store.GetAutomationRun(ctx, "run-1"); run.Status != domain.AutomationRunRunning {
		t.Fatalf("run while working = %+v", run)
	}

	idleWithReport(t, f.store, session.ID, "report-1", domain.ReportDone, "checked the database and the dashboard", clock.Add(time.Minute))
	clock = clock.Add(2 * time.Minute)
	if err := svc.Tick(ctx, clock); err != nil {
		t.Fatalf("Tick after the report: %v", err)
	}
	run, _, err := f.store.GetAutomationRun(ctx, "run-1")
	if err != nil || run.Status != domain.AutomationRunCompleted {
		t.Fatalf("run after done = %+v, %v; want completed", run, err)
	}
	if len(spawner.kills) != 1 || spawner.kills[0] != session.ID {
		t.Fatalf("kills = %v, want the session ended once", spawner.kills)
	}
	ended, found, err := f.store.GetSession(ctx, session.ID)
	if err != nil || !found || !ended.IsTerminated {
		t.Fatalf("session after close = %+v %v %v; want it kept, terminated", ended, found, err)
	}
	reports, err := f.store.ListReportsBySession(ctx, session.ID)
	if err != nil || len(reports) != 1 || reports[0].Note != "checked the database and the dashboard" {
		t.Fatalf("reports after close = %+v, %v", reports, err)
	}

	// The run reports route shows the run's report.
	router := chi.NewRouter()
	router.Route("/api/v1", func(r chi.Router) {
		(&controllers.LadoAutomationsController{Svc: ladoautomation.New(ladoautomation.Deps{Store: f.store})}).Register(r)
	})
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	resp, err := http.Get(srv.URL + "/api/v1/lado/automations/auto-w/run-reports")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var list controllers.LadoAutomationRunReportsResponse
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&list) != nil || len(list.Items) != 1 {
		t.Fatalf("run reports = %d %+v", resp.StatusCode, list)
	}
	if item := list.Items[0]; item.RunID != "run-1" || item.SessionID != string(session.ID) || item.ReportID != "report-1" ||
		item.State != "done" || item.Note != "checked the database and the dashboard" {
		t.Fatalf("run report = %+v", item)
	}

	// The next occurrence: its session reports stuck while the one after is
	// due. The run fails with the note, not as unfinished, and the next
	// occurrence starts.
	f.pendingRun(t, "auto-w", "run-2", clock)
	if err := svc.Tick(ctx, clock); err != nil {
		t.Fatalf("Tick for run-2: %v", err)
	}
	second := spawner.created[len(spawner.created)-1]
	idleWithReport(t, f.store, second.ID, "report-2", domain.ReportStuck, "no access to the database", clock.Add(time.Minute))
	definition, _, err := f.store.GetAutomation(ctx, "auto-w")
	if err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(2 * time.Minute)
	// The next occurrence came due: upstream fails a run that is still open
	// then as unfinished.
	definition.LastRunAt = &clock
	if _, err := f.store.UpdateAutomation(ctx, definition); err != nil {
		t.Fatalf("UpdateAutomation: %v", err)
	}
	f.pendingRun(t, "auto-w", "run-3", clock)
	if err := svc.Tick(ctx, clock); err != nil {
		t.Fatalf("Tick with the next occurrence due: %v", err)
	}
	run2, _, err := f.store.GetAutomationRun(ctx, "run-2")
	if err != nil || run2.Status != domain.AutomationRunFailed || run2.ErrorMessage != "LADO automation reported stuck: no access to the database" {
		t.Fatalf("run-2 = %+v, %v; want failed with the report", run2, err)
	}
	clock = clock.Add(time.Minute)
	_ = svc.Tick(ctx, clock)
	page, err := f.store.ListAutomationRuns(ctx, domain.AutomationRunFilter{AutomationID: "auto-w", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range page.Items {
		if r.ErrorMessage == "Did not finish before the next scheduled run" {
			t.Fatalf("run %s failed as unfinished: %+v", r.ID, r)
		}
	}
	if len(spawner.spawns) < 3 {
		t.Fatalf("spawns = %d, want the next occurrence started", len(spawner.spawns))
	}
	if reports, err := ladoautomation.New(ladoautomation.Deps{Store: f.store}).RunReports(ctx, "auto-w", 0); err != nil || len(reports) != 2 || reports[0].RunID != "run-2" {
		t.Fatalf("run reports = %+v, %v", reports, err)
	}
}
