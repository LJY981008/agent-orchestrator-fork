package automation

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// fakeLadoGate refuses the automations it lists and continues the sessions
// it lists; it records what the scheduler asked.
type fakeLadoGate struct {
	refuse      map[domain.AutomationID]error
	stuck       map[domain.SessionID]bool // sessions a later run may not continue
	asked       []ports.SpawnConfig
	askedResume []domain.SessionID
	// Issue #164.
	permissions map[domain.AutomationID]domain.PermissionMode
	permErr     error
	reports     map[domain.SessionID]domain.LadoAutomationRunReport
	recorded    []domain.LadoAutomationRunReport
}

func (g *fakeLadoGate) AutomationPermissions(_ context.Context, cfg ports.SpawnConfig) (domain.PermissionMode, bool, error) {
	if g.permErr != nil {
		return "", false, g.permErr
	}
	mode, ok := g.permissions[cfg.AutomationID]
	return mode, ok, nil
}

func (g *fakeLadoGate) AutomationRunReport(_ context.Context, run domain.AutomationRun, session domain.SessionRecord) (domain.LadoAutomationRunReport, bool, error) {
	report, ok := g.reports[session.ID]
	if !ok || !domain.LadoAutomationReportClosesRun(report.State) {
		return domain.LadoAutomationRunReport{}, false, nil
	}
	report.RunID, report.AutomationID, report.SessionID = run.ID, run.AutomationID, session.ID
	return report, true, nil
}

func (g *fakeLadoGate) RecordAutomationRunReport(_ context.Context, report domain.LadoAutomationRunReport) error {
	for _, r := range g.recorded {
		if r.RunID == report.RunID {
			return nil
		}
	}
	g.recorded = append(g.recorded, report)
	return nil
}

func (g *fakeLadoGate) AuthorizeAutomation(_ context.Context, cfg ports.SpawnConfig) error {
	g.asked = append(g.asked, cfg)
	return g.refuse[cfg.AutomationID]
}

func (g *fakeLadoGate) ContinuableAutomationSession(_ context.Context, id domain.SessionID) bool {
	g.askedResume = append(g.askedResume, id)
	return !g.stuck[id]
}

func ladoRefused(reason string) error {
	return apierr.Conflict(domain.LadoAutomationRefusedCode,
		"This project is in LADO mode: an automation that changes code cannot start here.",
		map[string]any{"projectId": "scheduled", "reason": reason})
}

func pendingRun(id domain.AutomationRunID, automation domain.AutomationID, at time.Time) domain.AutomationRun {
	return domain.AutomationRun{ID: id, AutomationID: automation, ScheduledFor: at, Status: domain.AutomationRunPending}
}

func TestLadoRefusedRunFailsWithReasonWhileOthersRun(t *testing.T) {
	now := time.Date(2026, time.December, 10, 9, 0, 0, 0, time.UTC)
	store := newSchedulerStore()
	store.automations["writer"] = domain.Automation{ID: "writer", ProjectID: "scheduled", Prompt: "Fix it", Kind: domain.KindWorker, Enabled: true, NextRunAt: now.Add(time.Hour)}
	store.automations["reader"] = domain.Automation{ID: "reader", ProjectID: "scheduled", Prompt: "Report", Kind: domain.KindWorker, Enabled: true, NextRunAt: now.Add(time.Hour)}
	store.runs["run-w"] = pendingRun("run-w", "writer", now.Add(-time.Minute))
	store.runs["run-r"] = pendingRun("run-r", "reader", now)
	spawner := &recordingSpawner{store: store}
	gate := &fakeLadoGate{refuse: map[domain.AutomationID]error{"writer": ladoRefused(domain.LadoAutomationRefusedWrites)}}
	svc := New(Deps{Store: store, Spawner: spawner, Clock: func() time.Time { return now }})
	svc.SetLadoGate(gate)

	err := svc.Tick(context.Background(), now)
	if err == nil || !ladoRefusal(err) {
		t.Fatalf("Tick = %v, want the refusal reported", err)
	}
	refused := store.runs["run-w"]
	if refused.Status != domain.AutomationRunFailed {
		t.Fatalf("refused run = %+v, want failed, not pending", refused)
	}
	if !strings.Contains(refused.ErrorMessage, domain.LadoAutomationRefusedCode) || !strings.Contains(refused.ErrorMessage, "("+domain.LadoAutomationRefusedWrites+")") || !strings.Contains(refused.ErrorMessage, "changes code") {
		t.Fatalf("refused run error = %q, want the code, the reason and the gate's message", refused.ErrorMessage)
	}
	if got := store.runs["run-r"]; got.Status != domain.AutomationRunRunning {
		t.Fatalf("other automation's run = %+v, want running in the same tick", got)
	}
	if len(spawner.calls) != 1 || spawner.calls[0].AutomationID != "reader" {
		t.Fatalf("spawns = %+v, want only the allowed automation", spawner.calls)
	}
	// The gate saw the very config the spawn used.
	var readerCfg ports.SpawnConfig
	for _, cfg := range gate.asked {
		if cfg.AutomationID == "reader" {
			readerCfg = cfg
		}
	}
	if readerCfg.AutomationRunID == nil || *readerCfg.AutomationRunID != "run-r" || readerCfg.Kind != domain.KindWorker || readerCfg.Prompt != "Report" || readerCfg.ProjectID != "scheduled" {
		t.Fatalf("gate asked %+v, want the spawn config", readerCfg)
	}
}

func TestLadoGateCheckFailureLeavesRunPending(t *testing.T) {
	now := time.Date(2026, time.December, 10, 9, 0, 0, 0, time.UTC)
	store := newSchedulerStore()
	store.automations["reader"] = domain.Automation{ID: "reader", ProjectID: "scheduled", Prompt: "Report", Kind: domain.KindWorker, Enabled: true, NextRunAt: now.Add(time.Hour)}
	store.runs["run-1"] = pendingRun("run-1", "reader", now)
	spawner := &recordingSpawner{store: store}
	gate := &fakeLadoGate{refuse: map[domain.AutomationID]error{"reader": apierr.Internal("LADO_AUTOMATION_CHECK_FAILED", "LADO could not read the project")}}
	svc := New(Deps{Store: store, Spawner: spawner, Clock: func() time.Time { return now }})
	svc.SetLadoGate(gate)

	if err := svc.Tick(context.Background(), now); err == nil {
		t.Fatal("Tick succeeded, want the check failure reported")
	}
	run := store.runs["run-1"]
	if run.Status != domain.AutomationRunPending || run.ClaimedAt != nil || len(spawner.calls) != 0 {
		t.Fatalf("run = %+v spawns = %d, want it back in pending without a spawn", run, len(spawner.calls))
	}

	// A Run now ends on its first launch error, as upstream's dispatch does.
	store.runs["run-1"] = domain.AutomationRun{ID: "run-1", AutomationID: "reader", ScheduledFor: now, Status: domain.AutomationRunPending, Manual: true}
	_ = svc.Tick(context.Background(), now)
	if run := store.runs["run-1"]; run.Status != domain.AutomationRunFailed {
		t.Fatalf("manual run = %+v, want failed", run)
	}
}

func TestLadoRefusalFromSpawnFailsTheRun(t *testing.T) {
	// The scheduler's check passes an automation whose harness is not known
	// yet; the spawn's own gate check refuses it once the role harness is in.
	now := time.Date(2026, time.December, 10, 9, 0, 0, 0, time.UTC)
	store := newSchedulerStore()
	store.automations["reader"] = domain.Automation{ID: "reader", ProjectID: "scheduled", Prompt: "Report", Kind: domain.KindWorker, Enabled: true, NextRunAt: now.Add(time.Hour)}
	store.runs["run-1"] = pendingRun("run-1", "reader", now)
	spawner := &recordingSpawner{store: store, spawnErr: ladoRefused(domain.LadoAutomationRefusedHarness)}
	svc := New(Deps{Store: store, Spawner: spawner, Clock: func() time.Time { return now }})
	svc.SetLadoGate(&fakeLadoGate{})

	_ = svc.Tick(context.Background(), now)
	if run := store.runs["run-1"]; run.Status != domain.AutomationRunFailed || len(spawner.calls) != 1 {
		t.Fatalf("run = %+v spawns = %d, want failed after one spawn", run, len(spawner.calls))
	}
}

func TestLadoRefusedContinueSessionRunFailsWithoutSending(t *testing.T) {
	now := time.Date(2026, time.December, 4, 9, 0, 0, 0, time.UTC)
	session := domain.SessionRecord{ID: "session-1", Mode: domain.SessionModeChat, Harness: domain.HarnessClaudeCode, Kind: domain.KindWorker, Activity: domain.Activity{State: domain.ActivityExited}}
	store := continuedRunStore(now, session)
	spawner := &recordingSpawner{store: store}
	svc := New(Deps{Store: store, Spawner: spawner, Clock: func() time.Time { return now }})
	svc.SetLadoGate(&fakeLadoGate{refuse: map[domain.AutomationID]error{"automation-1": ladoRefused(domain.LadoAutomationRefusedWrites)}})

	_ = svc.Tick(context.Background(), now)
	run := store.runs["run-2"]
	if run.Status != domain.AutomationRunFailed || len(spawner.sent) != 0 || len(spawner.calls) != 0 || len(spawner.resumed) != 0 {
		t.Fatalf("run = %+v sent = %v spawns = %d resumed = %v, want failed with nothing sent, spawned or resumed", run, spawner.sent, len(spawner.calls), spawner.resumed)
	}
}

func TestLadoContinueSessionStartsNewSessionWhenNotContinuable(t *testing.T) {
	now := time.Date(2026, time.December, 4, 9, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		state domain.ActivityState
	}{
		{name: "idle", state: domain.ActivityIdle},
		{name: "exited is not resumed", state: domain.ActivityExited},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session := domain.SessionRecord{ID: "session-1", Mode: domain.SessionModeChat, Harness: domain.HarnessClaudeCode, Kind: domain.KindWorker, Activity: domain.Activity{State: tc.state}}
			store := continuedRunStore(now, session)
			spawner := &recordingSpawner{store: store}
			gate := &fakeLadoGate{stuck: map[domain.SessionID]bool{"session-1": true}}
			svc := New(Deps{Store: store, Spawner: spawner, Clock: func() time.Time { return now }})
			svc.SetLadoGate(gate)

			if err := svc.Tick(context.Background(), now); err != nil {
				t.Fatal(err)
			}
			run := store.runs["run-2"]
			if len(spawner.sent) != 0 || len(spawner.resumed) != 0 {
				t.Fatalf("sent = %v resumed = %v, want the old session left alone", spawner.sent, spawner.resumed)
			}
			if len(spawner.calls) != 1 || run.Status != domain.AutomationRunRunning || run.SessionID == nil || *run.SessionID == session.ID {
				t.Fatalf("spawns = %d run = %+v, want a new session", len(spawner.calls), run)
			}
			if len(spawner.kills) != 0 {
				t.Fatalf("kills = %v, want the old session kept", spawner.kills)
			}
		})
	}
}

func TestLadoContinuableSessionStillTakesThePrompt(t *testing.T) {
	now := time.Date(2026, time.December, 4, 9, 0, 0, 0, time.UTC)
	session := domain.SessionRecord{ID: "session-1", Mode: domain.SessionModeChat, Harness: domain.HarnessClaudeCode, Kind: domain.KindWorker, Activity: domain.Activity{State: domain.ActivityExited}}
	store := continuedRunStore(now, session)
	spawner := &recordingSpawner{store: store}
	gate := &fakeLadoGate{}
	svc := New(Deps{Store: store, Spawner: spawner, Clock: func() time.Time { return now }})
	svc.SetLadoGate(gate)

	if err := svc.Tick(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	if got := spawner.sent[session.ID]; len(got) != 1 || len(spawner.resumed) != 1 || len(spawner.calls) != 0 {
		t.Fatalf("sent = %v resumed = %v spawns = %d, want the prompt continued in the old session", spawner.sent, spawner.resumed, len(spawner.calls))
	}
	if len(gate.asked) != 1 || len(gate.askedResume) == 0 || gate.askedResume[0] != session.ID {
		t.Fatalf("gate asked = %+v resume = %v, want both checks", gate.asked, gate.askedResume)
	}
}

func TestNoLadoGateKeepsUpstreamScheduling(t *testing.T) {
	// Without LADO's gate the scheduler continues sessions as upstream's.
	now := time.Date(2026, time.December, 4, 9, 0, 0, 0, time.UTC)
	session := domain.SessionRecord{ID: "session-1", Mode: domain.SessionModeChat, Harness: domain.HarnessClaudeCode, Kind: domain.KindWorker, Activity: domain.Activity{State: domain.ActivityIdle}}
	store := continuedRunStore(now, session)
	spawner := &recordingSpawner{store: store}
	svc := New(Deps{Store: store, Spawner: spawner, Clock: func() time.Time { return now }})
	svc.SetLadoGate(nil)

	if err := svc.Tick(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	if got := spawner.sent[session.ID]; len(got) != 1 || len(spawner.calls) != 0 {
		t.Fatalf("sent = %v spawns = %d, want upstream's continued session", spawner.sent, len(spawner.calls))
	}
}

func TestLadoRunErrorReadsOtherErrorsAsUpstream(t *testing.T) {
	if got := ladoRunError(apierr.Conflict("OTHER", "plain   message", nil)); got != "plain message" {
		t.Fatalf("ladoRunError = %q", got)
	}
	if got := ladoRunError(apierr.Conflict(domain.LadoAutomationRefusedCode, "refused", nil)); got != domain.LadoAutomationRefusedCode+": refused" {
		t.Fatalf("ladoRunError without reason = %q", got)
	}
}

// reportedRunStore holds a running worker automation run whose session is in
// state; the automation's next occurrence is not due yet.
func reportedRunStore(now time.Time, state domain.ActivityState) *schedulerMemoryStore {
	store := newSchedulerStore()
	store.automations["checker"] = domain.Automation{ID: "checker", ProjectID: "scheduled", Prompt: "Check", Kind: domain.KindWorker, Enabled: true, NextRunAt: now.Add(time.Hour)}
	run := domain.AutomationRunID("run-1")
	session := domain.SessionID("session-1")
	started := now.Add(-10 * time.Minute)
	store.runs[run] = domain.AutomationRun{ID: run, AutomationID: "checker", ScheduledFor: started, Status: domain.AutomationRunRunning, SessionID: &session, StartedAt: &started}
	store.sessions[session] = domain.SessionRecord{ID: session, ProjectID: "scheduled", Kind: domain.KindWorker, Mode: domain.SessionModeChat,
		Harness: domain.HarnessClaudeCode, AutomationRunID: &run, Activity: domain.Activity{State: state}}
	return store
}

func ladoReport(state domain.ReportState, note string, at time.Time) domain.LadoAutomationRunReport {
	return domain.LadoAutomationRunReport{ReportID: "report-1", State: state, Note: note, ReportedAt: at}
}

// Issue #164: a LADO mode automation session that reported done and stopped
// completes its run, is ended once and leaves one run report.
func TestLadoReportedDoneCompletesTheRun(t *testing.T) {
	now := time.Date(2026, time.December, 14, 9, 0, 0, 0, time.UTC)
	store := reportedRunStore(now, domain.ActivityIdle)
	spawner := &recordingSpawner{store: store}
	gate := &fakeLadoGate{reports: map[domain.SessionID]domain.LadoAutomationRunReport{"session-1": ladoReport(domain.ReportDone, "all good", now.Add(-time.Minute))}}
	svc := New(Deps{Store: store, Spawner: spawner, Clock: func() time.Time { return now }})
	svc.SetLadoGate(gate)

	if err := svc.Tick(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	run := store.runs["run-1"]
	if run.Status != domain.AutomationRunCompleted || run.ErrorMessage != "" {
		t.Fatalf("run = %+v, want completed", run)
	}
	if len(spawner.kills) != 1 || spawner.kills[0] != "session-1" {
		t.Fatalf("kills = %v, want the session ended once", spawner.kills)
	}
	if len(gate.recorded) != 1 || gate.recorded[0].RunID != "run-1" || gate.recorded[0].Note != "all good" || !gate.recorded[0].SettledAt.Equal(now) {
		t.Fatalf("run reports = %+v", gate.recorded)
	}
	if len(store.turnOnly) != 0 {
		t.Fatal("upstream's completion check ran on a settled run")
	}
	// A later pass leaves the closed run alone.
	if err := svc.Tick(context.Background(), now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(spawner.kills) != 1 || len(gate.recorded) != 1 {
		t.Fatalf("a later pass killed %v and recorded %d", spawner.kills, len(gate.recorded))
	}
}

// stuck and needs_input fail the run with the state and the note, whether the
// session is idle, waiting for input or blocked.
func TestLadoReportedStuckOrNeedsInputFailsTheRun(t *testing.T) {
	now := time.Date(2026, time.December, 14, 9, 0, 0, 0, time.UTC)
	for _, state := range []domain.ReportState{domain.ReportStuck, domain.ReportNeedsInput} {
		for _, activity := range []domain.ActivityState{domain.ActivityIdle, domain.ActivityWaitingInput, domain.ActivityBlocked} {
			t.Run(string(state)+"/"+string(activity), func(t *testing.T) {
				store := reportedRunStore(now, activity)
				spawner := &recordingSpawner{store: store}
				gate := &fakeLadoGate{reports: map[domain.SessionID]domain.LadoAutomationRunReport{"session-1": ladoReport(state, "no allowed extra commands\nmore", now)}}
				svc := New(Deps{Store: store, Spawner: spawner, Clock: func() time.Time { return now }})
				svc.SetLadoGate(gate)

				if err := svc.Tick(context.Background(), now); err != nil {
					t.Fatal(err)
				}
				run := store.runs["run-1"]
				want := "LADO automation reported " + string(state) + ": no allowed extra commands"
				if run.Status != domain.AutomationRunFailed || run.ErrorMessage != want {
					t.Fatalf("run = %+v, want failed with %q", run, want)
				}
				if len(spawner.kills) != 1 || len(gate.recorded) != 1 || gate.recorded[0].State != state {
					t.Fatalf("kills = %v reports = %+v", spawner.kills, gate.recorded)
				}
			})
		}
	}
}

// A checkpoint, no report and a session still working leave the run running.
func TestLadoUnreportedOrActiveSessionKeepsTheRun(t *testing.T) {
	now := time.Date(2026, time.December, 14, 9, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		activity domain.ActivityState
		report   *domain.LadoAutomationRunReport
	}{
		"checkpoint": {domain.ActivityIdle, &domain.LadoAutomationRunReport{ReportID: "r", State: domain.ReportCheckpoint, Note: "half", ReportedAt: now}},
		"no report":  {domain.ActivityIdle, nil},
		"active":     {domain.ActivityActive, &domain.LadoAutomationRunReport{ReportID: "r", State: domain.ReportDone, Note: "done", ReportedAt: now}},
	} {
		t.Run(name, func(t *testing.T) {
			store := reportedRunStore(now, tc.activity)
			spawner := &recordingSpawner{store: store}
			gate := &fakeLadoGate{reports: map[domain.SessionID]domain.LadoAutomationRunReport{}}
			if tc.report != nil {
				gate.reports["session-1"] = *tc.report
			}
			svc := New(Deps{Store: store, Spawner: spawner, Clock: func() time.Time { return now }})
			svc.SetLadoGate(gate)

			if err := svc.Tick(context.Background(), now); err != nil {
				t.Fatal(err)
			}
			if run := store.runs["run-1"]; run.Status != domain.AutomationRunRunning || len(spawner.kills) != 0 || len(gate.recorded) != 0 {
				t.Fatalf("run = %+v kills = %v reports = %d, want it running", run, spawner.kills, len(gate.recorded))
			}
		})
	}
}

// An automation that continues its session closes the run without ending the
// session.
func TestLadoReportedContinuedSessionIsKept(t *testing.T) {
	now := time.Date(2026, time.December, 14, 9, 0, 0, 0, time.UTC)
	store := reportedRunStore(now, domain.ActivityIdle)
	definition := store.automations["checker"]
	definition.ContinueSession, definition.Harness = true, domain.HarnessClaudeCode
	store.automations["checker"] = definition
	spawner := &recordingSpawner{store: store}
	gate := &fakeLadoGate{reports: map[domain.SessionID]domain.LadoAutomationRunReport{"session-1": ladoReport(domain.ReportDone, "ok", now)}}
	svc := New(Deps{Store: store, Spawner: spawner, Clock: func() time.Time { return now }})
	svc.SetLadoGate(gate)

	if err := svc.Tick(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	if run := store.runs["run-1"]; run.Status != domain.AutomationRunCompleted || len(spawner.kills) != 0 {
		t.Fatalf("run = %+v kills = %v, want completed with the session kept", run, spawner.kills)
	}
}

// A gate that finds no LADO report (a project not in LADO mode) leaves
// upstream's completion as it is.
func TestLadoNoReportKeepsUpstreamCompletion(t *testing.T) {
	now := time.Date(2026, time.December, 14, 9, 0, 0, 0, time.UTC)
	store := reportedRunStore(now, domain.ActivityIdle)
	store.ready = true
	spawner := &recordingSpawner{store: store}
	gate := &fakeLadoGate{}
	svc := New(Deps{Store: store, Spawner: spawner, Clock: func() time.Time { return now }})
	svc.SetLadoGate(gate)

	if err := svc.Tick(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	if run := store.runs["run-1"]; run.Status != domain.AutomationRunCompleted || len(spawner.kills) != 1 || len(store.turnOnly) != 1 || len(gate.recorded) != 0 {
		t.Fatalf("run = %+v kills = %v ready checks = %d reports = %d, want upstream's completion", run, spawner.kills, len(store.turnOnly), len(gate.recorded))
	}
}

// Once the next occurrence is due, a reported run is closed with its report,
// never with upstream's "Did not finish before the next scheduled run".
func TestLadoReportedRunDoesNotFailAsUnfinished(t *testing.T) {
	now := time.Date(2026, time.December, 14, 9, 0, 0, 0, time.UTC)
	for _, state := range []domain.ReportState{domain.ReportDone, domain.ReportStuck} {
		t.Run(string(state), func(t *testing.T) {
			store := reportedRunStore(now, domain.ActivityIdle)
			definition := store.automations["checker"]
			last := now.Add(-time.Minute)
			definition.LastRunAt = &last
			store.automations["checker"] = definition
			spawner := &recordingSpawner{store: store}
			gate := &fakeLadoGate{reports: map[domain.SessionID]domain.LadoAutomationRunReport{"session-1": ladoReport(state, "checked", now.Add(-2*time.Minute))}}
			svc := New(Deps{Store: store, Spawner: spawner, Clock: func() time.Time { return now }})
			svc.SetLadoGate(gate)

			if err := svc.Tick(context.Background(), now); err != nil {
				t.Fatal(err)
			}
			run := store.runs["run-1"]
			if run.ErrorMessage == unfinishedRunMessage {
				t.Fatalf("run = %+v failed as unfinished", run)
			}
			want := domain.AutomationRunCompleted
			if state != domain.ReportDone {
				want = domain.AutomationRunFailed
			}
			if run.Status != want {
				t.Fatalf("run = %+v, want %s", run, want)
			}
		})
	}
}

// A worker automation spawns with the gate's permission mode; one the gate
// cannot decide goes back to pending without a spawn.
func TestLadoWorkerAutomationSpawnsAtTheCeiling(t *testing.T) {
	now := time.Date(2026, time.December, 14, 9, 0, 0, 0, time.UTC)
	store := newSchedulerStore()
	store.automations["checker"] = domain.Automation{ID: "checker", ProjectID: "scheduled", Prompt: "Check", Kind: domain.KindWorker, Enabled: true, NextRunAt: now.Add(time.Hour)}
	store.runs["run-1"] = pendingRun("run-1", "checker", now)
	spawner := &recordingSpawner{store: store}
	gate := &fakeLadoGate{permissions: map[domain.AutomationID]domain.PermissionMode{"checker": domain.PermissionModeAcceptEdits}}
	svc := New(Deps{Store: store, Spawner: spawner, Clock: func() time.Time { return now }})
	svc.SetLadoGate(gate)

	if err := svc.Tick(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	if len(spawner.calls) != 1 || spawner.calls[0].AgentConfig.Permissions != domain.PermissionModeAcceptEdits {
		t.Fatalf("spawns = %+v, want the ceiling", spawner.calls)
	}

	store = newSchedulerStore()
	store.automations["checker"] = domain.Automation{ID: "checker", ProjectID: "scheduled", Prompt: "Check", Kind: domain.KindWorker, Enabled: true, NextRunAt: now.Add(time.Hour)}
	store.runs["run-1"] = pendingRun("run-1", "checker", now)
	spawner = &recordingSpawner{store: store}
	svc = New(Deps{Store: store, Spawner: spawner, Clock: func() time.Time { return now }})
	svc.SetLadoGate(&fakeLadoGate{permErr: apierr.Internal("LADO_AUTOMATION_CHECK_FAILED", "no ceiling")})
	if err := svc.Tick(context.Background(), now); err == nil {
		t.Fatal("Tick succeeded without a ceiling")
	}
	if run := store.runs["run-1"]; run.Status != domain.AutomationRunPending || len(spawner.calls) != 0 {
		t.Fatalf("run = %+v spawns = %d, want pending without a spawn", run, len(spawner.calls))
	}
}
