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
	access    map[domain.AutomationID]domain.LadoAutomationAccessRecord
	runs      map[domain.AutomationRunID]domain.AutomationRun
	launches  map[domain.SessionID]domain.LadoAutomationLaunch
	accessErr error
	launchErr error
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
// agent and interface fixed, its approval at auto at most.
func TestReadOnlyAutomationSessionRunsLikeAPlanWorker(t *testing.T) {
	ctx := context.Background()
	gate := automationGate(automationSessions(), newFakeAutomations(), claudeProjects())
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

// LaunchReadOnlyAutomation hands a read-only automation session the
// automation's stored allowances and records the launch with their sha256;
// any other session gets nothing and no record.
func TestLaunchReadOnlyAutomationRecordsTheAllowances(t *testing.T) {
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
	got, readOnly, err := gate.LaunchReadOnlyAutomation(ctx, "auto-1")
	if err != nil || !readOnly || len(got) != 2 || got[0] != list[0] || got[1] != list[1] {
		t.Fatalf("LaunchReadOnlyAutomation = %v, %v; want the stored list", got, readOnly)
	}
	launch, ok := automations.launches["auto-1"]
	if !ok || launch.AutomationID != "auto-1" || launch.AllowancesSHA256 != domain.LadoAutomationAllowancesSHA256(list) || launch.LaunchedAt.Before(before) {
		t.Fatalf("launch record = %+v (%v)", launch, ok)
	}
	for _, id := range []domain.SessionID{"plain-auto", "orchestrator", "plan-auto", "person"} {
		if list, readOnly, err := gate.LaunchReadOnlyAutomation(ctx, id); err != nil || readOnly || list != nil {
			t.Fatalf("LaunchReadOnlyAutomation(%s) = %v, %v, %v; want none", id, list, readOnly, err)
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
	if list, readOnly, err := automationGate(automationSessions(), broken, claudeProjects()).LaunchReadOnlyAutomation(ctx, "auto-1"); err != nil || !readOnly || len(list) != 0 {
		t.Fatalf("with unreadable allowances = %v, %v; want read-only with none", list, readOnly)
	}
	unrecorded := newFakeAutomations()
	unrecorded.runs = automations.runs
	unrecorded.launchErr = errors.New("disk full")
	gate = automationGate(automationSessions(), unrecorded, claudeProjects())
	if _, readOnly, err := gate.LaunchReadOnlyAutomation(ctx, "auto-1"); err != nil || !readOnly {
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
	if _, readOnly, err := gate.LaunchReadOnlyAutomation(ctx, "auto-1"); err != nil || !readOnly {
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
func TestLaunchReadOnlyAutomationFailsClosedOnReadErrors(t *testing.T) {
	ctx := context.Background()
	automations := newFakeAutomations()
	automations.runs["run-auto-1"] = domain.AutomationRun{ID: "run-auto-1", AutomationID: "auto-1"}

	sessions := automationSessions()
	sessions.err = errors.New("database is locked")
	if list, readOnly, err := automationGate(sessions, automations, claudeProjects()).LaunchReadOnlyAutomation(ctx, "auto-1"); err == nil || readOnly || list != nil {
		t.Fatalf("unreadable session = %v, %v, %v; want an error", list, readOnly, err)
	}

	settings := fakeSettings{err: errors.New("database is locked")}
	gate := ladogate.New(settings, automationSessions(), fakeGrants{}, fakePolicies{}, fakeExecutions{})
	gate.SetAutomations(automations)
	gate.SetProjects(claudeProjects())
	if list, readOnly, err := gate.LaunchReadOnlyAutomation(ctx, "auto-1"); err == nil || readOnly || list != nil {
		t.Fatalf("unreadable LADO mode = %v, %v, %v; want an error", list, readOnly, err)
	}
	if _, ok := automations.launches["auto-1"]; ok {
		t.Fatal("a launch was recorded without knowing LADO mode")
	}
	for _, id := range []domain.SessionID{"orchestrator", "plan-auto", "person", "missing"} {
		if list, readOnly, err := gate.LaunchReadOnlyAutomation(ctx, id); err != nil || readOnly || list != nil {
			t.Fatalf("%s with unreadable LADO mode = %v, %v, %v; want none without an error", id, list, readOnly, err)
		}
	}
}
