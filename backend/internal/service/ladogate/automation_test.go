package ladogate_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladogate"
)

// fakeAutomations holds automations' LADO access rows, the runs behind
// sessions and the recorded launches, like the store: no row is read_only
// with no allowances.
type fakeAutomations struct {
	access     map[domain.AutomationID]domain.LadoAutomationAccessRecord
	runs       map[domain.AutomationRunID]domain.AutomationRun
	launches   map[domain.SessionID]domain.LadoAutomationLaunch
	reports    []domain.LadoAutomationRunReport
	runReports []domain.LadoAutomationRunReport
	accessErr  error
	launchErr  error
	reportErr  error
}

// LadoAutomationSessionReport returns the newest of reports for the session
// at or after since; reports are in the order they were made.
func (f *fakeAutomations) LadoAutomationSessionReport(_ context.Context, id domain.SessionID, since time.Time) (domain.LadoAutomationRunReport, bool, error) {
	if f.reportErr != nil {
		return domain.LadoAutomationRunReport{}, false, f.reportErr
	}
	for i := len(f.reports) - 1; i >= 0; i-- {
		if r := f.reports[i]; r.SessionID == id && !r.ReportedAt.Before(since) {
			return r, true, nil
		}
	}
	return domain.LadoAutomationRunReport{}, false, nil
}

func (f *fakeAutomations) RecordLadoAutomationRunReport(_ context.Context, report domain.LadoAutomationRunReport) (bool, error) {
	for _, r := range f.runReports {
		if r.RunID == report.RunID {
			return false, nil
		}
	}
	f.runReports = append(f.runReports, report)
	return true, nil
}

// fakeCeilings is the rules' permission ceiling.
type fakeCeilings struct {
	ceiling domain.PermissionMode
	err     error
}

func (f fakeCeilings) Ceiling(context.Context) (domain.PermissionMode, error) {
	return f.ceiling, f.err
}

func newFakeAutomations() *fakeAutomations {
	return &fakeAutomations{
		access:   map[domain.AutomationID]domain.LadoAutomationAccessRecord{},
		runs:     map[domain.AutomationRunID]domain.AutomationRun{},
		launches: map[domain.SessionID]domain.LadoAutomationLaunch{},
	}
}

func (f *fakeAutomations) GetAutomationRun(_ context.Context, id domain.AutomationRunID) (domain.AutomationRun, bool, error) {
	run, ok := f.runs[id]
	return run, ok, nil
}

func (f *fakeAutomations) LadoAutomationAccess(_ context.Context, id domain.AutomationID) (domain.LadoAutomationAccessRecord, error) {
	if f.accessErr != nil {
		return domain.LadoAutomationAccessRecord{}, f.accessErr
	}
	rec, ok := f.access[id]
	if !ok {
		return domain.LadoAutomationAccessRecord{AutomationID: id, Access: domain.LadoAutomationReadOnly}, nil
	}
	return rec, nil
}

func (f *fakeAutomations) RecordLadoAutomationLaunch(_ context.Context, launch domain.LadoAutomationLaunch) error {
	if f.launchErr != nil {
		return f.launchErr
	}
	f.launches[launch.SessionID] = launch
	return nil
}

func (f *fakeAutomations) LadoAutomationLaunch(_ context.Context, id domain.SessionID) (domain.LadoAutomationLaunch, bool, error) {
	if f.launchErr != nil {
		return domain.LadoAutomationLaunch{}, false, f.launchErr
	}
	launch, ok := f.launches[id]
	return launch, ok, nil
}

// fakeProjects holds AO's projects by id.
type fakeProjects struct {
	projects map[string]domain.ProjectRecord
	err      error
}

func (f fakeProjects) GetProject(_ context.Context, id string) (domain.ProjectRecord, bool, error) {
	if f.err != nil {
		return domain.ProjectRecord{}, false, f.err
	}
	rec, ok := f.projects[id]
	return rec, ok, nil
}

func claudeProjects() fakeProjects {
	worker := func(id string) domain.ProjectRecord {
		return domain.ProjectRecord{ID: id, Config: domain.ProjectConfig{Worker: domain.RoleOverride{Harness: domain.HarnessClaudeCode}}}
	}
	return fakeProjects{projects: map[string]domain.ProjectRecord{"lado": worker("lado"), "plain": worker("plain")}}
}

func automationGate(sessions ladogate.Sessions, automations *fakeAutomations, projects ladogate.Projects) *ladogate.Gate {
	settings := fakeSettings{ladoMode: map[domain.ProjectID]bool{"lado": true}}
	g := ladogate.New(settings, sessions, fakeGrants{}, fakePolicies{}, fakeExecutions{})
	g.SetAutomations(automations)
	g.SetProjects(projects)
	return g
}

func automationSpawn(project domain.ProjectID, kind domain.SessionKind, harness domain.AgentHarness) ports.SpawnConfig {
	run := domain.AutomationRunID("run-1")
	return ports.SpawnConfig{ProjectID: project, Kind: kind, Harness: harness, Prompt: "nightly report", AutomationRunID: &run, AutomationID: "auto-1"}
}

func requireAutomationRefusal(t *testing.T, err error, reason string) {
	t.Helper()
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Kind != apierr.KindConflict || apiErr.Code != domain.LadoAutomationRefusedCode {
		t.Fatalf("error = %v, want conflict %s", err, domain.LadoAutomationRefusedCode)
	}
	if got := apiErr.Details["reason"]; got != reason {
		t.Fatalf("details.reason = %v, want %s", got, reason)
	}
}

func requireCheckFailed(t *testing.T, err, cause error) {
	t.Helper()
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Kind != apierr.KindInternal || apiErr.Code != "LADO_AUTOMATION_CHECK_FAILED" {
		t.Fatalf("error = %v, want internal LADO_AUTOMATION_CHECK_FAILED", err)
	}
	if !errors.Is(err, cause) {
		t.Fatalf("error = %v, want it to keep the read error %v", err, cause)
	}
}

// Both checks, the scheduler's AuthorizeAutomation and the spawn's own
// AuthorizeSpawn, admit a read-only Claude Code worker of an automation in
// LADO mode and refuse the rest with a reason.
func TestAutomationsInALadoProjectStartOnlyReadOnlyClaudeWorkers(t *testing.T) {
	ctx := context.Background()
	automations := newFakeAutomations()
	gate := automationGate(fakeSessions{}, automations, claudeProjects())
	check := map[string]func(context.Context, ports.SpawnConfig) error{
		"AuthorizeAutomation": gate.AuthorizeAutomation,
		"AuthorizeSpawn":      gate.AuthorizeSpawn,
	}
	for name, authorize := range check {
		t.Run(name, func(t *testing.T) {
			// No access row: read_only.
			if err := authorize(ctx, automationSpawn("lado", domain.KindWorker, domain.HarnessClaudeCode)); err != nil {
				t.Fatalf("read-only Claude worker = %v, want nil", err)
			}
			// The project's worker harness when the automation names none.
			if err := authorize(ctx, automationSpawn("lado", domain.KindWorker, "")); err != nil {
				t.Fatalf("read-only worker on the project's Claude Code = %v, want nil", err)
			}
			requireAutomationRefusal(t, authorize(ctx, automationSpawn("lado", domain.KindOrchestrator, domain.HarnessClaudeCode)), domain.LadoAutomationRefusedOrchestrator)
			requireAutomationRefusal(t, authorize(ctx, automationSpawn("lado", domain.KindWorker, domain.HarnessCodex)), domain.LadoAutomationRefusedHarness)
			unnamed := automationSpawn("lado", domain.KindWorker, domain.HarnessClaudeCode)
			unnamed.AutomationID = ""
			requireAutomationRefusal(t, authorize(ctx, unnamed), domain.LadoAutomationRefusedUnknown)

			automations.access["auto-1"] = domain.LadoAutomationAccessRecord{AutomationID: "auto-1", Access: domain.LadoAutomationWrites}
			defer delete(automations.access, "auto-1")
			requireAutomationRefusal(t, authorize(ctx, automationSpawn("lado", domain.KindWorker, domain.HarnessClaudeCode)), domain.LadoAutomationRefusedWrites)
			// Outside LADO mode the access does not matter.
			for _, cfg := range []ports.SpawnConfig{
				automationSpawn("plain", domain.KindWorker, domain.HarnessClaudeCode),
				automationSpawn("plain", domain.KindOrchestrator, domain.HarnessCodex),
			} {
				if err := authorize(ctx, cfg); err != nil {
					t.Fatalf("automation outside LADO mode %+v = %v, want nil", cfg, err)
				}
			}
		})
	}
	// The project's Codex worker harness is refused too.
	codex := claudeProjects()
	codex.projects["lado"] = domain.ProjectRecord{ID: "lado", Config: domain.ProjectConfig{Worker: domain.RoleOverride{Harness: domain.HarnessCodex}}}
	requireAutomationRefusal(t, automationGate(fakeSessions{}, newFakeAutomations(), codex).AuthorizeAutomation(ctx, automationSpawn("lado", domain.KindWorker, "")), domain.LadoAutomationRefusedHarness)
}

// With no harness on the spawn or the project the scheduler's check lets the
// run through: AO's session service fills the role's harness, and the
// spawn's AuthorizeSpawn decides with it.
func TestAuthorizeAutomationLeavesAnUnnamedHarnessToTheSpawn(t *testing.T) {
	ctx := context.Background()
	empty := fakeProjects{projects: map[string]domain.ProjectRecord{"lado": {ID: "lado"}}}
	gate := automationGate(fakeSessions{}, newFakeAutomations(), empty)
	if err := gate.AuthorizeAutomation(ctx, automationSpawn("lado", domain.KindWorker, "")); err != nil {
		t.Fatalf("AuthorizeAutomation with no harness = %v, want nil", err)
	}
	// The spawn, with the filled harness, decides.
	requireAutomationRefusal(t, gate.AuthorizeSpawn(ctx, automationSpawn("lado", domain.KindWorker, domain.HarnessCodex)), domain.LadoAutomationRefusedHarness)
	if err := gate.AuthorizeSpawn(ctx, automationSpawn("lado", domain.KindWorker, domain.HarnessClaudeCode)); err != nil {
		t.Fatalf("AuthorizeSpawn with the filled Claude Code = %v, want nil", err)
	}
}

// A read the decision needs that fails is LADO_AUTOMATION_CHECK_FAILED, an
// internal error the scheduler retries, never a refusal it records as failed.
func TestAuthorizeAutomationReadFailuresAreCheckFailures(t *testing.T) {
	ctx := context.Background()
	readErr := errors.New("database is locked")

	projects := automationGate(fakeSessions{}, newFakeAutomations(), fakeProjects{err: readErr})
	requireCheckFailed(t, projects.AuthorizeAutomation(ctx, automationSpawn("lado", domain.KindWorker, "")), readErr)

	access := newFakeAutomations()
	access.accessErr = readErr
	requireCheckFailed(t, automationGate(fakeSessions{}, access, claudeProjects()).AuthorizeAutomation(ctx, automationSpawn("lado", domain.KindWorker, domain.HarnessClaudeCode)), readErr)

	settings := ladogate.New(fakeSettings{err: readErr}, fakeSessions{}, fakeGrants{}, fakePolicies{}, fakeExecutions{})
	settings.SetAutomations(newFakeAutomations())
	settings.SetProjects(claudeProjects())
	requireCheckFailed(t, settings.AuthorizeAutomation(ctx, automationSpawn("lado", domain.KindWorker, domain.HarnessClaudeCode)), readErr)
}

// A gate without the automation reads refuses automations in LADO mode, as it
// did before issue #135.
func TestAuthorizeAutomationWithoutReadsRefuses(t *testing.T) {
	ctx := context.Background()
	gate := newGate(ladoProject(), fakeSessions{})
	requireAutomationRefusal(t, gate.AuthorizeAutomation(ctx, automationSpawn("lado", domain.KindWorker, domain.HarnessClaudeCode)), domain.LadoAutomationRefusedUnknown)
	requireAutomationRefusal(t, gate.AuthorizeSpawn(ctx, automationSpawn("lado", domain.KindWorker, domain.HarnessClaudeCode)), domain.LadoAutomationRefusedUnknown)
	if err := gate.AuthorizeAutomation(ctx, automationSpawn("plain", domain.KindWorker, domain.HarnessClaudeCode)); err != nil {
		t.Fatalf("outside LADO mode = %v, want nil", err)
	}
}

func automationSession(id domain.SessionID, project domain.ProjectID, kind domain.SessionKind) domain.SessionRecord {
	run := domain.AutomationRunID("run-" + string(id))
	return domain.SessionRecord{ID: id, ProjectID: project, Kind: kind, Harness: domain.HarnessClaudeCode, Mode: domain.SessionModeChat, AutomationRunID: &run}
}

func automationSessions() fakeSessions {
	plan := automationSession("plan-auto", "lado", domain.KindWorker)
	plan.ClientRequestID = "lado:plan/req-1/designer/1"
	return fakeSessions{records: map[domain.SessionID]domain.SessionRecord{
		"auto-1":       automationSession("auto-1", "lado", domain.KindWorker),
		"plain-auto":   automationSession("plain-auto", "plain", domain.KindWorker),
		"orchestrator": automationSession("orchestrator", "lado", domain.KindOrchestrator),
		"plan-auto":    plan,
		"person":       {ID: "person", ProjectID: "lado", Kind: domain.KindWorker},
	}}
}

// A read-only automation session runs like a plan worker: read-only, its
// agent and interface fixed. Its approval stays at auto at most, also under
// a bypass ceiling, which plan workers reach since #171.
func TestReadOnlyAutomationSessionRunsLikeAPlanWorker(t *testing.T) {
	ctx := context.Background()
	gate := automationGate(automationSessions(), newFakeAutomations(), claudeProjects())
	gate.SetCeilings(fakeCeilings{ceiling: domain.PermissionModeBypassPermissions})
	if !gate.ReadOnlySession(ctx, "auto-1") || !gate.ReadOnlyAutomation(ctx, "auto-1") {
		t.Fatal("a LADO mode automation worker is not read-only")
	}
	for _, id := range []domain.SessionID{"plain-auto", "orchestrator", "person", "missing"} {
		if gate.ReadOnlyAutomation(ctx, id) {
			t.Fatalf("%s counts as a read-only automation session", id)
		}
	}
	if gate.ReadOnlySession(ctx, "plain-auto") {
		t.Fatal("an automation outside LADO mode is read-only")
	}
	requireRefusal(t, gate.AuthorizeExecutionChange(ctx, "auto-1"), "LADO_EXECUTION_FIXED")
	got, err := gate.ClampTurnSettings(ctx, "auto-1", ports.ChatTurnSettings{Approval: domain.PermissionModeBypassPermissions})
	if err != nil || got.Approval != domain.PermissionModeAuto {
		t.Fatalf("ClampTurnSettings = %+v, %v; want auto", got, err)
	}
	requireRefusal(t, gate.AuthorizeConfigMode(ctx, "auto-1", domain.PermissionModeBypassPermissions), "LADO_APPROVAL_ABOVE_CEILING")
	if err := gate.AuthorizeExecutionChange(ctx, "plain-auto"); err != nil {
		t.Fatalf("AuthorizeExecutionChange outside LADO mode = %v, want nil", err)
	}
}

// LaunchLadoAutomation hands a read-only automation session the
// automation's stored allowances and records the launch with their sha256;
// any other session gets nothing and no record.
func TestLaunchLadoAutomationRecordsTheAllowances(t *testing.T) {
	ctx := context.Background()
	automations := newFakeAutomations()
	automations.runs["run-auto-1"] = domain.AutomationRun{ID: "run-auto-1", AutomationID: "auto-1"}
	automations.runs["run-plain-auto"] = domain.AutomationRun{ID: "run-plain-auto", AutomationID: "auto-2"}
	list := []domain.LadoAutomationAllowance{
		{Kind: domain.LadoAllowanceCommand, Value: "psql -X -h db.internal -U readonly app"},
		{Kind: domain.LadoAllowanceTool, Value: "mcp__claude-in-chrome__read_page"},
	}
	automations.access["auto-1"] = domain.LadoAutomationAccessRecord{AutomationID: "auto-1", Access: domain.LadoAutomationReadOnly, Allowances: list}
	gate := automationGate(automationSessions(), automations, claudeProjects())

	before := time.Now().UTC()
	_, got, readOnly, err := gate.LaunchLadoAutomation(ctx, "auto-1")
	if err != nil || !readOnly || len(got) != 2 || got[0] != list[0] || got[1] != list[1] {
		t.Fatalf("LaunchLadoAutomation = %v, %v; want the stored list", got, readOnly)
	}
	launch, ok := automations.launches["auto-1"]
	if !ok || launch.AutomationID != "auto-1" || launch.AllowancesSHA256 != domain.LadoAutomationAllowancesSHA256(list) || launch.LaunchedAt.Before(before) {
		t.Fatalf("launch record = %+v (%v)", launch, ok)
	}
	for _, id := range []domain.SessionID{"plain-auto", "orchestrator", "plan-auto", "person"} {
		if _, list, readOnly, err := gate.LaunchLadoAutomation(ctx, id); err != nil || readOnly || list != nil {
			t.Fatalf("LaunchLadoAutomation(%s) = %v, %v, %v; want none", id, list, readOnly, err)
		}
		if _, ok := automations.launches[id]; ok {
			t.Fatalf("%s got a launch record", id)
		}
	}

	// Allowances that cannot be read are none; a failed record is only
	// logged, and leaves the session not continuable.
	broken := newFakeAutomations()
	broken.runs = automations.runs
	broken.accessErr = errors.New("database is locked")
	if _, list, readOnly, err := automationGate(automationSessions(), broken, claudeProjects()).LaunchLadoAutomation(ctx, "auto-1"); err != nil || !readOnly || len(list) != 0 {
		t.Fatalf("with unreadable allowances = %v, %v; want read-only with none", list, readOnly)
	}
	unrecorded := newFakeAutomations()
	unrecorded.runs = automations.runs
	unrecorded.launchErr = errors.New("disk full")
	gate = automationGate(automationSessions(), unrecorded, claudeProjects())
	if _, _, readOnly, err := gate.LaunchLadoAutomation(ctx, "auto-1"); err != nil || !readOnly {
		t.Fatal("a failed launch record made the session not read-only")
	}
	if gate.ContinuableAutomationSession(ctx, "auto-1") {
		t.Fatal("a session whose launch was not recorded is continuable")
	}
}

// In LADO mode only a session LADO recorded the launch of, with the current
// allowances, is continued; outside it every session is.
func TestContinuableAutomationSessionNeedsALaunchForTheCurrentAllowances(t *testing.T) {
	ctx := context.Background()
	automations := newFakeAutomations()
	automations.runs["run-auto-1"] = domain.AutomationRun{ID: "run-auto-1", AutomationID: "auto-1"}
	gate := automationGate(automationSessions(), automations, claudeProjects())

	if !gate.ContinuableAutomationSession(ctx, "plain-auto") {
		t.Fatal("a session outside LADO mode is not continuable")
	}
	// Started before LADO mode was on: a Chat automation worker with no
	// launch record.
	if gate.ContinuableAutomationSession(ctx, "auto-1") {
		t.Fatal("a session with no launch record is continuable")
	}
	if _, _, readOnly, err := gate.LaunchLadoAutomation(ctx, "auto-1"); err != nil || !readOnly {
		t.Fatal("not a read-only automation")
	}
	if !gate.ContinuableAutomationSession(ctx, "auto-1") {
		t.Fatal("a session launched with the current allowances is not continuable")
	}
	automations.access["auto-1"] = domain.LadoAutomationAccessRecord{AutomationID: "auto-1", Access: domain.LadoAutomationReadOnly,
		Allowances: []domain.LadoAutomationAllowance{{Kind: domain.LadoAllowanceTool, Value: "mcp__claude-in-chrome__read_page"}}}
	if gate.ContinuableAutomationSession(ctx, "auto-1") {
		t.Fatal("a session launched before the allowances changed is continuable")
	}
	for _, id := range []domain.SessionID{"orchestrator", "plan-auto", "person", "missing"} {
		if gate.ContinuableAutomationSession(ctx, id) {
			t.Fatalf("%s is continuable in LADO mode", id)
		}
	}

	readErr := errors.New("database is locked")
	automations.launchErr = readErr
	if gate.ContinuableAutomationSession(ctx, "auto-1") {
		t.Fatal("continuable when the launch cannot be read")
	}
	unreadable := ladogate.New(fakeSettings{err: readErr}, automationSessions(), fakeGrants{}, fakePolicies{}, fakeExecutions{})
	unreadable.SetAutomations(newFakeAutomations())
	if unreadable.ContinuableAutomationSession(ctx, "plain-auto") {
		t.Fatal("continuable when LADO mode cannot be read")
	}
	if automationGate(fakeSessions{err: readErr}, newFakeAutomations(), claudeProjects()).ContinuableAutomationSession(ctx, "plain-auto") {
		t.Fatal("continuable when the session cannot be read")
	}
}

// A session or LADO mode that cannot be read is no answer: the launch gets an
// error, never "not an automation", so it cannot start without its marks.
// A session that is no automation worker never reads LADO mode.
func TestLaunchLadoAutomationFailsClosedOnReadErrors(t *testing.T) {
	ctx := context.Background()
	automations := newFakeAutomations()
	automations.runs["run-auto-1"] = domain.AutomationRun{ID: "run-auto-1", AutomationID: "auto-1"}

	sessions := automationSessions()
	sessions.err = errors.New("database is locked")
	if _, list, readOnly, err := automationGate(sessions, automations, claudeProjects()).LaunchLadoAutomation(ctx, "auto-1"); err == nil || readOnly || list != nil {
		t.Fatalf("unreadable session = %v, %v, %v; want an error", list, readOnly, err)
	}

	settings := fakeSettings{err: errors.New("database is locked")}
	gate := ladogate.New(settings, automationSessions(), fakeGrants{}, fakePolicies{}, fakeExecutions{})
	gate.SetAutomations(automations)
	gate.SetProjects(claudeProjects())
	if _, list, readOnly, err := gate.LaunchLadoAutomation(ctx, "auto-1"); err == nil || readOnly || list != nil {
		t.Fatalf("unreadable LADO mode = %v, %v, %v; want an error", list, readOnly, err)
	}
	if _, ok := automations.launches["auto-1"]; ok {
		t.Fatal("a launch was recorded without knowing LADO mode")
	}
	for _, id := range []domain.SessionID{"orchestrator", "plan-auto", "person", "missing"} {
		if _, list, readOnly, err := gate.LaunchLadoAutomation(ctx, id); err != nil || readOnly || list != nil {
			t.Fatalf("%s with unreadable LADO mode = %v, %v, %v; want none without an error", id, list, readOnly, err)
		}
	}
}

// Issue #164: a worker automation of a project in LADO mode starts on Claude
// Code only; writes is still refused.
func TestWorkerAutomationStartsOnlyOnClaudeCode(t *testing.T) {
	ctx := context.Background()
	automations := newFakeAutomations()
	automations.access["auto-1"] = domain.LadoAutomationAccessRecord{AutomationID: "auto-1", Access: domain.LadoAutomationWorker}
	gate := automationGate(fakeSessions{}, automations, claudeProjects())
	for name, authorize := range map[string]func(context.Context, ports.SpawnConfig) error{
		"AuthorizeAutomation": gate.AuthorizeAutomation,
		"AuthorizeSpawn":      gate.AuthorizeSpawn,
	} {
		if err := authorize(ctx, automationSpawn("lado", domain.KindWorker, domain.HarnessClaudeCode)); err != nil {
			t.Fatalf("%s worker on Claude Code = %v, want nil", name, err)
		}
		requireAutomationRefusal(t, authorize(ctx, automationSpawn("lado", domain.KindWorker, domain.HarnessCodex)), domain.LadoAutomationRefusedHarness)
		requireAutomationRefusal(t, authorize(ctx, automationSpawn("lado", domain.KindOrchestrator, domain.HarnessClaudeCode)), domain.LadoAutomationRefusedOrchestrator)
	}
	automations.access["auto-1"] = domain.LadoAutomationAccessRecord{AutomationID: "auto-1", Access: domain.LadoAutomationWrites}
	requireAutomationRefusal(t, gate.AuthorizeAutomation(ctx, automationSpawn("lado", domain.KindWorker, domain.HarnessClaudeCode)), domain.LadoAutomationRefusedWrites)
}

// A worker automation spawns with the rules' permission ceiling; read-only
// automations, other projects and orchestrators keep AO's choice, and a
// ceiling that cannot be read is a check failure.
func TestAutomationPermissionsIsTheCeilingForWorkers(t *testing.T) {
	ctx := context.Background()
	automations := newFakeAutomations()
	automations.access["auto-1"] = domain.LadoAutomationAccessRecord{AutomationID: "auto-1", Access: domain.LadoAutomationWorker}
	gate := automationGate(fakeSessions{}, automations, claudeProjects())
	gate.SetCeilings(fakeCeilings{ceiling: domain.PermissionModeAcceptEdits})
	if mode, ok, err := gate.AutomationPermissions(ctx, automationSpawn("lado", domain.KindWorker, domain.HarnessClaudeCode)); err != nil || !ok || mode != domain.PermissionModeAcceptEdits {
		t.Fatalf("worker = %q, %v, %v; want accept-edits", mode, ok, err)
	}
	for name, cfg := range map[string]ports.SpawnConfig{
		"plain":        automationSpawn("plain", domain.KindWorker, domain.HarnessClaudeCode),
		"orchestrator": automationSpawn("lado", domain.KindOrchestrator, domain.HarnessClaudeCode),
	} {
		if mode, ok, err := gate.AutomationPermissions(ctx, cfg); err != nil || ok || mode != "" {
			t.Fatalf("%s = %q, %v, %v; want none", name, mode, ok, err)
		}
	}
	automations.access["auto-1"] = domain.LadoAutomationAccessRecord{AutomationID: "auto-1", Access: domain.LadoAutomationReadOnly}
	if _, ok, err := gate.AutomationPermissions(ctx, automationSpawn("lado", domain.KindWorker, domain.HarnessClaudeCode)); err != nil || ok {
		t.Fatalf("read-only = %v, %v; want none", ok, err)
	}
	automations.access["auto-1"] = domain.LadoAutomationAccessRecord{AutomationID: "auto-1", Access: domain.LadoAutomationWorker}
	readErr := errors.New("rules unreadable")
	gate.SetCeilings(fakeCeilings{err: readErr})
	_, _, err := gate.AutomationPermissions(ctx, automationSpawn("lado", domain.KindWorker, domain.HarnessClaudeCode))
	requireCheckFailed(t, err, readErr)
	gate.SetCeilings(fakeCeilings{ceiling: "default"})
	if _, _, err := gate.AutomationPermissions(ctx, automationSpawn("lado", domain.KindWorker, domain.HarnessClaudeCode)); err == nil {
		t.Fatal("a ceiling LADO does not rank was used")
	}
}

// A worker automation session is not read-only, runs at the rules' ceiling
// with its agent and interface fixed, and is recorded with its access.
func TestWorkerAutomationSessionRunsAtTheCeiling(t *testing.T) {
	ctx := context.Background()
	automations := newFakeAutomations()
	automations.runs["run-auto-1"] = domain.AutomationRun{ID: "run-auto-1", AutomationID: "auto-1"}
	automations.access["auto-1"] = domain.LadoAutomationAccessRecord{AutomationID: "auto-1", Access: domain.LadoAutomationWorker,
		Allowances: []domain.LadoAutomationAllowance{{Kind: domain.LadoAllowanceTool, Value: "WebFetch"}}}
	gate := automationGate(automationSessions(), automations, claudeProjects())
	gate.SetCeilings(fakeCeilings{ceiling: domain.PermissionModeAuto})

	access, list, ok, err := gate.LaunchLadoAutomation(ctx, "auto-1")
	if err != nil || !ok || access != domain.LadoAutomationWorker || list != nil {
		t.Fatalf("LaunchLadoAutomation = %q, %v, %v, %v; want worker without allowances", access, list, ok, err)
	}
	if launch := automations.launches["auto-1"]; launch.Access != domain.LadoAutomationWorker || launch.AllowancesSHA256 != domain.LadoAutomationAllowancesSHA256(nil) {
		t.Fatalf("launch record = %+v", launch)
	}
	if gate.ReadOnlySession(ctx, "auto-1") || gate.ReadOnlyAutomation(ctx, "auto-1") {
		t.Fatal("a worker automation session is read-only")
	}
	got, err := gate.ClampTurnSettings(ctx, "auto-1", ports.ChatTurnSettings{Approval: domain.PermissionModeBypassPermissions})
	if err != nil || got.Approval != domain.PermissionModeAuto {
		t.Fatalf("ClampTurnSettings = %+v, %v; want the ceiling auto", got, err)
	}
	requireRefusal(t, gate.AuthorizeConfigMode(ctx, "auto-1", domain.PermissionModeBypassPermissions), "LADO_APPROVAL_ABOVE_CEILING")
	requireRefusal(t, gate.AuthorizeExecutionChange(ctx, "auto-1"), "LADO_EXECUTION_FIXED")
	if !gate.ContinuableAutomationSession(ctx, "auto-1") {
		t.Fatal("a worker session launched with the current access is not continuable")
	}

	// The session keeps the access it started with when the automation's
	// access changes, and is no longer continued; its next launch, a Chat
	// start, records the new access.
	automations.access["auto-1"] = domain.LadoAutomationAccessRecord{AutomationID: "auto-1", Access: domain.LadoAutomationReadOnly}
	rec := automationSession("auto-1", "lado", domain.KindWorker)
	if access, ok, err := gate.AutomationSessionAccess(ctx, rec); err != nil || !ok || access != domain.LadoAutomationWorker {
		t.Fatalf("AutomationSessionAccess = %q, %v, %v; want the launched worker", access, ok, err)
	}
	if access, ok, err := gate.AutomationLaunchAccess(ctx, rec); err != nil || !ok || access != domain.LadoAutomationReadOnly {
		t.Fatalf("AutomationLaunchAccess = %q, %v, %v; want the next launch read-only", access, ok, err)
	}
	if !gate.ReadOnlySession(ctx, "auto-1") {
		t.Fatal("a Chat start after the access was lowered does not start read-only")
	}
	if gate.ContinuableAutomationSession(ctx, "auto-1") {
		t.Fatal("a worker session is continued as read-only")
	}

	// A ceiling that cannot be read refuses the turn rather than guess.
	automations.access["auto-1"] = domain.LadoAutomationAccessRecord{AutomationID: "auto-1", Access: domain.LadoAutomationWorker}
	gate.SetCeilings(fakeCeilings{err: errors.New("rules unreadable")})
	if _, err := gate.ClampTurnSettings(ctx, "auto-1", ports.ChatTurnSettings{Approval: domain.PermissionModeAuto}); err == nil {
		t.Fatal("ClampTurnSettings without a ceiling did not fail")
	}

	// A worker launch that cannot be recorded fails the launch.
	unrecorded := newFakeAutomations()
	unrecorded.runs = automations.runs
	unrecorded.access = automations.access
	unrecorded.launchErr = errors.New("disk full")
	if _, _, _, err := automationGate(automationSessions(), unrecorded, claudeProjects()).LaunchLadoAutomation(ctx, "auto-1"); err == nil {
		t.Fatal("an unrecorded worker launch did not fail")
	}
}

// A read-only session launched with read_only is not continued after the
// automation is raised to worker.
func TestReadOnlySessionIsNotContinuedAsWorker(t *testing.T) {
	ctx := context.Background()
	automations := newFakeAutomations()
	automations.runs["run-auto-1"] = domain.AutomationRun{ID: "run-auto-1", AutomationID: "auto-1"}
	gate := automationGate(automationSessions(), automations, claudeProjects())
	if access, _, ok, err := gate.LaunchLadoAutomation(ctx, "auto-1"); err != nil || !ok || access != domain.LadoAutomationReadOnly {
		t.Fatalf("launch = %q, %v, %v", access, ok, err)
	}
	automations.access["auto-1"] = domain.LadoAutomationAccessRecord{AutomationID: "auto-1", Access: domain.LadoAutomationWorker}
	if gate.ContinuableAutomationSession(ctx, "auto-1") {
		t.Fatal("a read-only session is continued as worker")
	}
	// Until it is launched again, its turns stay at the read-only ceiling.
	gate.SetCeilings(fakeCeilings{ceiling: domain.PermissionModeBypassPermissions})
	got, err := gate.ClampTurnSettings(ctx, "auto-1", ports.ChatTurnSettings{Approval: domain.PermissionModeBypassPermissions})
	if err != nil || got.Approval != domain.PermissionModeAuto {
		t.Fatalf("ClampTurnSettings = %+v, %v; want auto, the read-only launch's ceiling", got, err)
	}
}

// Issue #164 review: a session with no launch record never got the worker
// mark (it started before LADO mode was on, or its read-only launch was not
// recorded), so raising the automation to worker does not give its turns the
// worker ceiling; only its next launch, which records worker and sets the
// mark, does.
func TestUnrecordedSessionDoesNotGetTheWorkerCeiling(t *testing.T) {
	ctx := context.Background()
	automations := newFakeAutomations()
	automations.runs["run-auto-1"] = domain.AutomationRun{ID: "run-auto-1", AutomationID: "auto-1"}
	automations.access["auto-1"] = domain.LadoAutomationAccessRecord{AutomationID: "auto-1", Access: domain.LadoAutomationWorker}
	gate := automationGate(automationSessions(), automations, claudeProjects())
	gate.SetCeilings(fakeCeilings{ceiling: domain.PermissionModeBypassPermissions})
	rec := automationSession("auto-1", "lado", domain.KindWorker)

	if access, ok, err := gate.AutomationSessionAccess(ctx, rec); err != nil || !ok || access != domain.LadoAutomationReadOnly {
		t.Fatalf("AutomationSessionAccess = %q, %v, %v; want read_only without a launch record", access, ok, err)
	}
	got, err := gate.ClampTurnSettings(ctx, "auto-1", ports.ChatTurnSettings{Approval: domain.PermissionModeBypassPermissions})
	if err != nil || got.Approval != domain.PermissionModeAuto {
		t.Fatalf("ClampTurnSettings = %+v, %v; want auto, not the worker ceiling", got, err)
	}
	requireRefusal(t, gate.AuthorizeConfigMode(ctx, "auto-1", domain.PermissionModeBypassPermissions), "LADO_APPROVAL_ABOVE_CEILING")
	if gate.ContinuableAutomationSession(ctx, "auto-1") {
		t.Fatal("a session without a launch record is continued")
	}

	// What is decided right before its next launch reads worker, and that
	// launch records worker: from then on its turns get the worker ceiling.
	if access, ok, err := gate.AutomationLaunchAccess(ctx, rec); err != nil || !ok || access != domain.LadoAutomationWorker {
		t.Fatalf("AutomationLaunchAccess = %q, %v, %v; want worker", access, ok, err)
	}
	if access, _, ok, err := gate.LaunchLadoAutomation(ctx, "auto-1"); err != nil || !ok || access != domain.LadoAutomationWorker {
		t.Fatalf("LaunchLadoAutomation = %q, %v, %v", access, ok, err)
	}
	got, err = gate.ClampTurnSettings(ctx, "auto-1", ports.ChatTurnSettings{Approval: domain.PermissionModeBypassPermissions})
	if err != nil || got.Approval != domain.PermissionModeBypassPermissions {
		t.Fatalf("ClampTurnSettings after the worker launch = %+v, %v; want the ceiling", got, err)
	}
}

// The run report is the newest done, stuck or needs_input report the session
// made during the run: since the session was created for the run that
// started it, since the run started for a continued session.
func TestAutomationRunReport(t *testing.T) {
	ctx := context.Background()
	base := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	automations := newFakeAutomations()
	gate := automationGate(automationSessions(), automations, claudeProjects())
	session := automationSession("auto-1", "lado", domain.KindWorker)
	session.CreatedAt = base
	run := domain.AutomationRun{ID: *session.AutomationRunID, AutomationID: "auto-1"}

	if _, ok, err := gate.AutomationRunReport(ctx, run, session); err != nil || ok {
		t.Fatalf("no report = %v, %v", ok, err)
	}
	automations.reports = append(automations.reports, domain.LadoAutomationRunReport{SessionID: "auto-1", ReportID: "r1", State: domain.ReportCheckpoint, ReportedAt: base.Add(time.Minute)})
	if _, ok, err := gate.AutomationRunReport(ctx, run, session); err != nil || ok {
		t.Fatalf("checkpoint = %v, %v; want open", ok, err)
	}
	for _, state := range []domain.ReportState{domain.ReportDone, domain.ReportStuck, domain.ReportNeedsInput} {
		automations.reports = append(automations.reports, domain.LadoAutomationRunReport{SessionID: "auto-1", ReportID: "r-" + string(state), State: state, Note: "n", ReportedAt: base.Add(2 * time.Minute)})
		got, ok, err := gate.AutomationRunReport(ctx, run, session)
		if err != nil || !ok || got.State != state || got.RunID != run.ID || got.AutomationID != "auto-1" || got.SessionID != "auto-1" || got.ReportID != "r-"+string(state) {
			t.Fatalf("%s = %+v, %v, %v", state, got, ok, err)
		}
	}
	// A continued session: only reports since the run started count.
	started := base.Add(time.Hour)
	next := domain.AutomationRun{ID: "run-2", AutomationID: "auto-1", StartedAt: &started}
	if _, ok, err := gate.AutomationRunReport(ctx, next, session); err != nil || ok {
		t.Fatalf("an earlier run's report closed the next run: %v, %v", ok, err)
	}
	automations.reports = append(automations.reports, domain.LadoAutomationRunReport{SessionID: "auto-1", ReportID: "r-next", State: domain.ReportDone, ReportedAt: started.Add(time.Minute)})
	if got, ok, err := gate.AutomationRunReport(ctx, next, session); err != nil || !ok || got.ReportID != "r-next" || got.RunID != "run-2" {
		t.Fatalf("continued run = %+v, %v, %v", got, ok, err)
	}
	if err := gate.RecordAutomationRunReport(ctx, domain.LadoAutomationRunReport{RunID: "run-2", ReportID: "r-next"}); err != nil || len(automations.runReports) != 1 {
		t.Fatalf("RecordAutomationRunReport = %v, %d", err, len(automations.runReports))
	}

	// Not a LADO mode automation session: no report.
	plain := automationSession("plain-auto", "plain", domain.KindWorker)
	automations.reports = append(automations.reports, domain.LadoAutomationRunReport{SessionID: "plain-auto", ReportID: "p", State: domain.ReportDone, ReportedAt: base})
	if _, ok, err := gate.AutomationRunReport(ctx, domain.AutomationRun{ID: *plain.AutomationRunID}, plain); err != nil || ok {
		t.Fatalf("outside LADO mode = %v, %v", ok, err)
	}
	automations.reportErr = errors.New("database is locked")
	if _, _, err := gate.AutomationRunReport(ctx, run, session); err == nil {
		t.Fatal("an unreadable report is no error")
	}
}
