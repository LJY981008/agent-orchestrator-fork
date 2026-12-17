package ladogate_test

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladogate"
)

// fakeSettings holds the projects that have LADO mode on.
type fakeSettings struct {
	ladoMode map[domain.ProjectID]bool
	err      error
}

func (f fakeSettings) LadoProjectSettings(_ context.Context, projectID domain.ProjectID) (domain.LadoProjectSettings, error) {
	if f.err != nil {
		return domain.LadoProjectSettings{}, f.err
	}
	return domain.LadoProjectSettings{ProjectID: projectID, LadoMode: f.ladoMode[projectID]}, nil
}

type fakeSessions struct {
	records map[domain.SessionID]domain.SessionRecord
	err     error
}

func (f fakeSessions) GetSession(_ context.Context, id domain.SessionID) (domain.SessionRecord, bool, error) {
	if f.err != nil {
		return domain.SessionRecord{}, false, f.err
	}
	rec, ok := f.records[id]
	return rec, ok, nil
}

// fakeLease is the lease the dispatcher holds on a queue entry.
type fakeLease struct {
	attempt    int
	project    domain.ProjectID
	hash       string
	leaseUntil time.Time
}

// fakeGrants answers like the store: an entry's grant is active while its
// lease holds it for the attempt asked about, and an unknown entry has none.
type fakeGrants struct {
	leases map[domain.LadoQueueEntryID]fakeLease
	// parts are the parts run starts in progress, by client request id.
	parts map[string]fakeLease
	// reviews are the starting part review rows, by client request id
	// (#106).
	reviews map[string]fakeLease
	err     error
}

func (f fakeGrants) LadoPartReviewSpawnGrant(_ context.Context, request string, now time.Time) (domain.LadoPartReviewGrant, error) {
	if f.err != nil {
		return domain.LadoPartReviewGrant{}, f.err
	}
	lease, ok := f.reviews[request]
	if !ok || !now.Before(lease.leaseUntil) {
		return domain.LadoPartReviewGrant{}, nil
	}
	return domain.LadoPartReviewGrant{Active: true, ProjectID: lease.project, Hash: lease.hash}, nil
}

func (f fakeGrants) LadoPartSpawnGrant(_ context.Context, request string, now time.Time) (domain.LadoDispatchGrant, error) {
	if f.err != nil {
		return domain.LadoDispatchGrant{}, f.err
	}
	lease, ok := f.parts[request]
	if !ok {
		return domain.LadoDispatchGrant{}, nil
	}
	return domain.LadoDispatchGrant{ProjectID: lease.project, Hash: lease.hash, Active: now.Before(lease.leaseUntil)}, nil
}

func (f fakeGrants) LadoDispatchGrant(_ context.Context, entryID domain.LadoQueueEntryID, attempt int, now time.Time) (domain.LadoDispatchGrant, error) {
	if f.err != nil {
		return domain.LadoDispatchGrant{}, f.err
	}
	lease, ok := f.leases[entryID]
	if !ok {
		return domain.LadoDispatchGrant{}, nil
	}
	return domain.LadoDispatchGrant{
		ProjectID: lease.project,
		Hash:      lease.hash,
		Active:    lease.attempt == attempt && now.Before(lease.leaseUntil),
	}, nil
}

// fakePolicies maps client request ids to the policy of their entry.
type fakePolicies struct {
	policies map[string]domain.LadoEntryPolicy
	err      error
}

func (f fakePolicies) LadoEntryPolicyByClientRequest(_ context.Context, clientRequestID string) (domain.LadoEntryPolicy, bool, error) {
	if f.err != nil {
		return domain.LadoEntryPolicy{}, false, f.err
	}
	policy, ok := f.policies[clientRequestID]
	return policy, ok, nil
}

// fakeExecutions holds LADO's executions and their tasks.
type fakeExecutions struct {
	executions map[domain.SessionID]domain.LadoExecution
	tasks      map[domain.LadoTaskID]domain.LadoTask
	err        error
}

func (f fakeExecutions) LadoExecution(_ context.Context, id domain.SessionID) (domain.LadoExecution, bool, error) {
	if f.err != nil {
		return domain.LadoExecution{}, false, f.err
	}
	exec, ok := f.executions[id]
	return exec, ok, nil
}

func (f fakeExecutions) LadoTask(_ context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error) {
	if f.err != nil {
		return domain.LadoTask{}, false, f.err
	}
	task, ok := f.tasks[id]
	return task, ok, nil
}

func ladoProject() fakeSettings {
	return fakeSettings{ladoMode: map[domain.ProjectID]bool{"lado": true}}
}

// newGate is a gate with no queue entries.
func newGate(settings ladogate.Settings, sessions ladogate.Sessions) *ladogate.Gate {
	return ladogate.New(settings, sessions, fakeGrants{}, fakePolicies{}, fakeExecutions{})
}

func requireRefusal(t *testing.T, err error, code string) {
	t.Helper()
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %v, want an API error %s", err, code)
	}
	if apiErr.Kind != apierr.KindConflict || apiErr.Code != code {
		t.Fatalf("error = %s (kind %d), want conflict %s", apiErr.Code, apiErr.Kind, code)
	}
}

// TestAuthorizeSpawnRefusesEveryWorkerPathInALadoProject covers each spawn path
// of TDD §6.2, shaped as its caller builds the config.
func TestAuthorizeSpawnRefusesEveryWorkerPathInALadoProject(t *testing.T) {
	gate := newGate(ladoProject(), fakeSessions{})
	paths := []struct {
		name string
		cfg  ports.SpawnConfig
	}{
		{"sessions route", ports.SpawnConfig{ProjectID: "lado", Kind: domain.KindWorker, Prompt: "build it"}},
		{"sessions route without a kind", ports.SpawnConfig{ProjectID: "lado", Prompt: "build it"}},
		{"sessions route with a client request", ports.SpawnConfig{ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: "task-1", ClientRequestHash: "h"}},
		{"ao spawn from an orchestrator", ports.SpawnConfig{ProjectID: "lado", Kind: domain.KindWorker, ParentSessionID: "lado-orchestrator-1", Prompt: "build it"}},
		{"orchestrator delegate", ports.SpawnConfig{ProjectID: "lado", Kind: domain.KindWorker, ParentSessionID: "lado-orchestrator-1", NameFromPrompt: true}},
		{"tracker intake", ports.SpawnConfig{ProjectID: "lado", Kind: domain.KindWorker, IssueID: "github:owner/repo#7", Prompt: "issue"}},
		{"cue", ports.SpawnConfig{ProjectID: "lado", Kind: domain.KindWorker, Prompt: "cue prompt"}},
		{"client request named like a dispatch, without a grant", ports.SpawnConfig{ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: "lado:entry-1/1", ClientRequestHash: "h"}},
	}
	for _, path := range paths {
		t.Run(path.name, func(t *testing.T) {
			requireRefusal(t, gate.AuthorizeSpawn(context.Background(), path.cfg), "LADO_TASK_REQUIRED")
		})
	}
}

// Issue #135: an automation in a LADO project starts only as a read-only
// worker (automation_test.go); one that names no automation, and an
// orchestrator, are still refused.
func TestAuthorizeSpawnRefusesAutomationsInALadoProject(t *testing.T) {
	gate := newGate(ladoProject(), fakeSessions{})
	run := domain.AutomationRunID("run-1")
	for _, tc := range []struct {
		kind   domain.SessionKind
		reason string
	}{
		{domain.KindWorker, domain.LadoAutomationRefusedUnknown},
		{domain.KindOrchestrator, domain.LadoAutomationRefusedOrchestrator},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			err := gate.AuthorizeSpawn(context.Background(), ports.SpawnConfig{
				ProjectID: "lado", Kind: tc.kind, Prompt: "nightly", AutomationRunID: &run,
			})
			requireRefusal(t, err, "LADO_AUTOMATION_REFUSED")
			requireAutomationRefusal(t, err, tc.reason)
		})
	}
}

func TestAuthorizeSpawnAllowsWhatLadoDoesNotGate(t *testing.T) {
	gate := newGate(ladoProject(), fakeSessions{})
	allowed := []struct {
		name string
		cfg  ports.SpawnConfig
	}{
		{"orchestrator start in a LADO project", ports.SpawnConfig{ProjectID: "lado", Kind: domain.KindOrchestrator}},
		{"worker in a project without LADO mode", ports.SpawnConfig{ProjectID: "plain", Kind: domain.KindWorker, ParentSessionID: "plain-orchestrator-1"}},
		{"standalone worker", ports.SpawnConfig{Kind: domain.KindWorker, Prompt: "scratch"}},
	}
	for _, tc := range allowed {
		t.Run(tc.name, func(t *testing.T) {
			if err := gate.AuthorizeSpawn(context.Background(), tc.cfg); err != nil {
				t.Fatalf("AuthorizeSpawn = %v, want nil", err)
			}
		})
	}
}

func TestAuthorizeSpawnFailsClosedWhenSettingsCannotBeRead(t *testing.T) {
	readErr := errors.New("database is locked")
	gate := newGate(fakeSettings{err: readErr}, fakeSessions{})

	err := gate.AuthorizeSpawn(context.Background(), ports.SpawnConfig{ProjectID: "lado", Kind: domain.KindWorker})
	if !errors.Is(err, readErr) {
		t.Fatalf("AuthorizeSpawn = %v, want the read error", err)
	}
}

func TestAuthorizeSendToALadoWorkerByOrigin(t *testing.T) {
	sessions := fakeSessions{records: map[domain.SessionID]domain.SessionRecord{
		"lado-1": {ID: "lado-1", ProjectID: "lado", Kind: domain.KindWorker},
	}}
	gate := newGate(ladoProject(), sessions)
	cases := []struct {
		origin  ports.SendOrigin
		refused bool
	}{
		{ports.SendOriginHuman, false},
		{ports.SendOriginCoordination, false},
		{ports.SendOriginDaemon, false},
		{ports.SendOriginSession, true},
		{ports.SendOriginAutomation, true},
	}
	for _, tc := range cases {
		t.Run(string(tc.origin), func(t *testing.T) {
			err := gate.AuthorizeSend(context.Background(), "lado-1", tc.origin)
			if !tc.refused {
				if err != nil {
					t.Fatalf("AuthorizeSend = %v, want nil", err)
				}
				return
			}
			requireRefusal(t, err, "LADO_SEND_REFUSED")
		})
	}
}

func TestAuthorizeSendFromASessionLeavesOtherTargetsAlone(t *testing.T) {
	sessions := fakeSessions{records: map[domain.SessionID]domain.SessionRecord{
		"lado-orchestrator-1": {ID: "lado-orchestrator-1", ProjectID: "lado", Kind: domain.KindOrchestrator},
		"plain-1":             {ID: "plain-1", ProjectID: "plain", Kind: domain.KindWorker},
		"scratch-1":           {ID: "scratch-1", Kind: domain.KindWorker},
	}}
	gate := newGate(ladoProject(), sessions)
	for _, target := range []domain.SessionID{"lado-orchestrator-1", "plain-1", "scratch-1", "missing-1"} {
		t.Run(string(target), func(t *testing.T) {
			if err := gate.AuthorizeSend(context.Background(), target, ports.SendOriginSession); err != nil {
				t.Fatalf("AuthorizeSend = %v, want nil", err)
			}
		})
	}
}

func TestAuthorizeSendFailsClosedWhenItCannotRead(t *testing.T) {
	readErr := errors.New("database is locked")
	worker := fakeSessions{records: map[domain.SessionID]domain.SessionRecord{
		"lado-1": {ID: "lado-1", ProjectID: "lado", Kind: domain.KindWorker},
	}}
	cases := []struct {
		name string
		gate *ladogate.Gate
	}{
		{"session", newGate(ladoProject(), fakeSessions{err: readErr})},
		{"settings", newGate(fakeSettings{err: readErr}, worker)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.gate.AuthorizeSend(context.Background(), "lado-1", ports.SendOriginSession)
			if !errors.Is(err, readErr) {
				t.Fatalf("AuthorizeSend = %v, want the read error", err)
			}
		})
	}
}

// TestAuthorizeSpawnNeedsAnActiveGrant covers the one worker spawn a LADO
// project allows: the dispatcher's, for the entry and attempt it holds now.
func TestAuthorizeSpawnNeedsAnActiveGrant(t *testing.T) {
	now := time.Now()
	grants := fakeGrants{leases: map[domain.LadoQueueEntryID]fakeLease{
		"entry-1": {attempt: 2, project: "lado", hash: "hash-1", leaseUntil: now.Add(time.Hour)},
		"entry-2": {attempt: 1, project: "lado", hash: "hash-2", leaseUntil: now.Add(-time.Minute)},
		"entry-3": {attempt: 1, project: "other", hash: "hash-3", leaseUntil: now.Add(time.Hour)},
	}}
	gate := ladogate.New(ladoProject(), fakeSessions{}, grants, fakePolicies{}, fakeExecutions{})
	worker := func(clientRequestID, hash string) ports.SpawnConfig {
		return ports.SpawnConfig{ProjectID: "lado", Kind: domain.KindWorker, Prompt: "build it", ClientRequestID: clientRequestID, ClientRequestHash: hash}
	}
	if err := gate.AuthorizeSpawn(context.Background(), worker("lado:entry-1/2", "hash-1")); err != nil {
		t.Fatalf("AuthorizeSpawn with an active grant = %v, want nil", err)
	}
	refused := []struct {
		name string
		cfg  ports.SpawnConfig
	}{
		{"no client request", worker("", "")},
		{"not a dispatch id", worker("task-1", "hash-1")},
		{"dispatch id without an attempt", worker("lado:entry-1", "hash-1")},
		{"dispatch id with a padded attempt", worker("lado:entry-1/02", "hash-1")},
		{"another attempt", worker("lado:entry-1/1", "hash-1")},
		{"expired lease", worker("lado:entry-2/1", "hash-2")},
		{"entry of another project", worker("lado:entry-3/1", "hash-3")},
		{"another hash", worker("lado:entry-1/2", "hash-2")},
		{"no hash", worker("lado:entry-1/2", "")},
		{"unknown entry", worker("lado:entry-9/1", "hash-1")},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			requireRefusal(t, gate.AuthorizeSpawn(context.Background(), tc.cfg), "LADO_TASK_REQUIRED")
		})
	}

	run := domain.AutomationRunID("run-1")
	automation := worker("lado:entry-1/2", "hash-1")
	automation.AutomationRunID = &run
	requireRefusal(t, gate.AuthorizeSpawn(context.Background(), automation), "LADO_AUTOMATION_REFUSED")

	readErr := errors.New("database is locked")
	unreadable := ladogate.New(ladoProject(), fakeSessions{}, fakeGrants{err: readErr}, fakePolicies{}, fakeExecutions{})
	if err := unreadable.AuthorizeSpawn(context.Background(), worker("lado:entry-1/2", "hash-1")); !errors.Is(err, readErr) {
		t.Fatalf("AuthorizeSpawn when the grant cannot be read = %v, want the read error", err)
	}
	// What the gate never asks a grant for stays as it was.
	for _, cfg := range []ports.SpawnConfig{
		{ProjectID: "lado", Kind: domain.KindOrchestrator},
		{ProjectID: "plain", Kind: domain.KindWorker, Prompt: "build it"},
	} {
		if err := unreadable.AuthorizeSpawn(context.Background(), cfg); err != nil {
			t.Fatalf("AuthorizeSpawn %+v = %v, want nil", cfg, err)
		}
	}
}

// executionGate has one execution, lado-1 with ceiling auto, and sessions
// that are not executions.
func executionGate(sessionErr, policyErr error) *ladogate.Gate {
	sessions := fakeSessions{err: sessionErr, records: map[domain.SessionID]domain.SessionRecord{
		"lado-1":              {ID: "lado-1", ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: "lado:entry-1/1"},
		"lado-2":              {ID: "lado-2", ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: "lado:entry-2/1"},
		"plain-1":             {ID: "plain-1", ProjectID: "plain", Kind: domain.KindWorker, ClientRequestID: "task-1"},
		"lado-orchestrator-1": {ID: "lado-orchestrator-1", ProjectID: "lado", Kind: domain.KindOrchestrator},
	}}
	policies := fakePolicies{err: policyErr, policies: map[string]domain.LadoEntryPolicy{
		"lado:entry-1/1": {Ceiling: domain.PermissionModeAuto, Prompt: "Write commit messages in Korean."},
		// A snapshot without a ceiling never dispatches; the gate refuses
		// rather than guess one.
		"lado:entry-2/1": {},
	}}
	return ladogate.New(ladoProject(), sessions, fakeGrants{}, policies, fakeExecutions{})
}

func TestClampTurnSettingsCapsExecutions(t *testing.T) {
	gate := executionGate(nil, nil)
	turn := func(approval domain.PermissionMode) ports.ChatTurnSettings {
		return ports.ChatTurnSettings{Model: "gpt-5.5", Effort: "high", Approval: approval}
	}
	cases := []struct {
		name   string
		target domain.SessionID
		in     domain.PermissionMode
		want   domain.PermissionMode
	}{
		{"above the ceiling", "lado-1", domain.PermissionModeBypassPermissions, domain.PermissionModeAuto},
		{"default", "lado-1", domain.PermissionModeDefault, domain.PermissionModeAuto},
		{"at the ceiling", "lado-1", domain.PermissionModeAuto, domain.PermissionModeAuto},
		{"below the ceiling", "lado-1", domain.PermissionModeAcceptEdits, domain.PermissionModeAcceptEdits},
		{"no choice", "lado-1", "", ""},
		{"not an execution", "plain-1", domain.PermissionModeBypassPermissions, domain.PermissionModeBypassPermissions},
		{"orchestrator", "lado-orchestrator-1", domain.PermissionModeDefault, domain.PermissionModeDefault},
		{"unknown session", "missing-1", domain.PermissionModeBypassPermissions, domain.PermissionModeBypassPermissions},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := gate.ClampTurnSettings(context.Background(), tc.target, turn(tc.in))
			if err != nil {
				t.Fatalf("ClampTurnSettings: %v", err)
			}
			if want := turn(tc.want); got != want {
				t.Fatalf("ClampTurnSettings = %+v, want %+v", got, want)
			}
		})
	}
	if _, err := gate.ClampTurnSettings(context.Background(), "lado-2", turn(domain.PermissionModeAcceptEdits)); err == nil {
		t.Fatal("ClampTurnSettings for an execution without a ceiling = nil, want an error")
	}
	readErr := errors.New("database is locked")
	for name, unreadable := range map[string]*ladogate.Gate{
		"session": executionGate(readErr, nil),
		"policy":  executionGate(nil, readErr),
	} {
		if _, err := unreadable.ClampTurnSettings(context.Background(), "lado-1", turn(domain.PermissionModeAuto)); !errors.Is(err, readErr) {
			t.Fatalf("ClampTurnSettings when the %s cannot be read = %v, want the read error", name, err)
		}
	}
}

func TestAuthorizeConfigModeAndExecutionChange(t *testing.T) {
	gate := executionGate(nil, nil)
	ctx := context.Background()
	for _, mode := range []domain.PermissionMode{domain.PermissionModeBypassPermissions, domain.PermissionModeDefault} {
		err := gate.AuthorizeConfigMode(ctx, "lado-1", mode)
		requireRefusal(t, err, "LADO_APPROVAL_ABOVE_CEILING")
		var apiErr *apierr.Error
		errors.As(err, &apiErr)
		want := map[string]any{"sessionId": "lado-1", "mode": string(mode), "ceiling": "auto"}
		if !reflect.DeepEqual(apiErr.Details, want) {
			t.Fatalf("details = %v, want %v", apiErr.Details, want)
		}
	}
	allowed := []struct {
		target domain.SessionID
		mode   domain.PermissionMode
	}{
		{"lado-1", domain.PermissionModeAuto},
		{"lado-1", domain.PermissionModeAcceptEdits},
		{"plain-1", domain.PermissionModeBypassPermissions},
		{"lado-orchestrator-1", domain.PermissionModeDefault},
		{"missing-1", domain.PermissionModeBypassPermissions},
	}
	for _, tc := range allowed {
		if err := gate.AuthorizeConfigMode(ctx, tc.target, tc.mode); err != nil {
			t.Fatalf("AuthorizeConfigMode(%s, %s) = %v, want nil", tc.target, tc.mode, err)
		}
	}

	err := gate.AuthorizeExecutionChange(ctx, "lado-1")
	requireRefusal(t, err, "LADO_EXECUTION_FIXED")
	var apiErr *apierr.Error
	errors.As(err, &apiErr)
	if want := map[string]any{"sessionId": "lado-1"}; !reflect.DeepEqual(apiErr.Details, want) {
		t.Fatalf("details = %v, want %v", apiErr.Details, want)
	}
	for _, target := range []domain.SessionID{"plain-1", "lado-orchestrator-1", "missing-1"} {
		if err := gate.AuthorizeExecutionChange(ctx, target); err != nil {
			t.Fatalf("AuthorizeExecutionChange(%s) = %v, want nil", target, err)
		}
	}
	// An execution whose snapshot has no ceiling is refused by both.
	if err := gate.AuthorizeConfigMode(ctx, "lado-2", domain.PermissionModeAcceptEdits); err == nil {
		t.Fatal("AuthorizeConfigMode for an execution without a ceiling = nil, want an error")
	}
	if err := gate.AuthorizeExecutionChange(ctx, "lado-2"); err == nil {
		t.Fatal("AuthorizeExecutionChange for an execution without a ceiling = nil, want an error")
	}

	readErr := errors.New("database is locked")
	for name, unreadable := range map[string]*ladogate.Gate{
		"session": executionGate(readErr, nil),
		"policy":  executionGate(nil, readErr),
	} {
		if err := unreadable.AuthorizeConfigMode(ctx, "lado-1", domain.PermissionModeAcceptEdits); !errors.Is(err, readErr) {
			t.Fatalf("AuthorizeConfigMode when the %s cannot be read = %v, want the read error", name, err)
		}
		if err := unreadable.AuthorizeExecutionChange(ctx, "lado-1"); !errors.Is(err, readErr) {
			t.Fatalf("AuthorizeExecutionChange when the %s cannot be read = %v, want the read error", name, err)
		}
	}
}

// B3: a LADO client request id is the dispatcher's in every project and
// outside them, because the dispatcher takes the session that holds one for
// its queue entry's worker. Without the dispatcher's grant it is refused even
// where LADO mode is off.
func TestLadoIDsNeedAGrantEverywhere(t *testing.T) {
	now := time.Now()
	grants := fakeGrants{leases: map[domain.LadoQueueEntryID]fakeLease{
		"entry-1": {attempt: 1, project: "plain", hash: "hash-1", leaseUntil: now.Add(time.Hour)},
	}}
	gate := ladogate.New(ladoProject(), fakeSessions{}, grants, fakePolicies{}, fakeExecutions{})
	refused := []struct {
		name string
		cfg  ports.SpawnConfig
	}{
		{"standalone", ports.SpawnConfig{Kind: domain.KindWorker, ClientRequestID: "lado:entry-9/1", ClientRequestHash: "hash-1"}},
		{"a project without LADO mode", ports.SpawnConfig{ProjectID: "plain", Kind: domain.KindWorker, ClientRequestID: "lado:entry-9/1", ClientRequestHash: "hash-1"}},
		{"an orchestrator", ports.SpawnConfig{ProjectID: "plain", Kind: domain.KindOrchestrator, ClientRequestID: "lado:entry-9/1"}},
		{"another hash", ports.SpawnConfig{ProjectID: "plain", Kind: domain.KindWorker, ClientRequestID: "lado:entry-1/1", ClientRequestHash: "hash-2"}},
		{"another project", ports.SpawnConfig{ProjectID: "other", Kind: domain.KindWorker, ClientRequestID: "lado:entry-1/1", ClientRequestHash: "hash-1"}},
		{"standalone with the grant's hash", ports.SpawnConfig{Kind: domain.KindWorker, ClientRequestID: "lado:entry-1/1", ClientRequestHash: "hash-1"}},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			requireRefusal(t, gate.AuthorizeSpawn(context.Background(), tc.cfg), "LADO_TASK_REQUIRED")
		})
	}
	// The dispatcher's spawn passes, and other client request ids outside
	// LADO projects stay AO's.
	for _, cfg := range []ports.SpawnConfig{
		{ProjectID: "plain", Kind: domain.KindWorker, ClientRequestID: "lado:entry-1/1", ClientRequestHash: "hash-1"},
		{ProjectID: "plain", Kind: domain.KindWorker, ClientRequestID: "task-1", ClientRequestHash: "hash-1"},
		{Kind: domain.KindWorker, ClientRequestID: "lado-1"},
	} {
		if err := gate.AuthorizeSpawn(context.Background(), cfg); err != nil {
			t.Fatalf("AuthorizeSpawn %+v = %v, want nil", cfg, err)
		}
	}
}

// B7: a person cannot restore or resume an execution LADO stopped for good;
// other executions and other sessions restore as AO restores them.
func TestAuthorizeRestoreRefusesStoppedRuns(t *testing.T) {
	executions := fakeExecutions{
		executions: map[domain.SessionID]domain.LadoExecution{
			"lado-1": {SessionID: "lado-1", TaskID: "task-1", TimedOutAt: time.Now().Add(-time.Minute)},
			"lado-2": {SessionID: "lado-2", TaskID: "task-2"},
			"lado-3": {SessionID: "lado-3", TaskID: "task-3", SessionTerminated: true},
		},
		tasks: map[domain.LadoTaskID]domain.LadoTask{
			"task-1": {ID: "task-1"},
			"task-2": {ID: "task-2", CancelledAt: time.Now().Add(-time.Hour)},
			"task-3": {ID: "task-3"},
		},
	}
	gate := ladogate.New(ladoProject(), fakeSessions{}, fakeGrants{}, fakePolicies{}, executions)
	for id, reason := range map[domain.SessionID]string{"lado-1": "timed_out", "lado-2": "task_cancelled"} {
		err := gate.AuthorizeRestore(context.Background(), id)
		requireRefusal(t, err, "LADO_EXECUTION_FIXED")
		var apiErr *apierr.Error
		if errors.As(err, &apiErr); apiErr.Details["sessionId"] != string(id) || apiErr.Details["reason"] != reason {
			t.Fatalf("AuthorizeRestore(%s) details = %v, want the session and %s", id, apiErr.Details, reason)
		}
	}
	// An execution that ended on its own, and a session that is not one.
	for _, id := range []domain.SessionID{"lado-3", "plain-1"} {
		if err := gate.AuthorizeRestore(context.Background(), id); err != nil {
			t.Fatalf("AuthorizeRestore(%s) = %v, want nil", id, err)
		}
	}
	readErr := errors.New("database is locked")
	unreadable := ladogate.New(ladoProject(), fakeSessions{}, fakeGrants{}, fakePolicies{}, fakeExecutions{err: readErr})
	if err := unreadable.AuthorizeRestore(context.Background(), "lado-1"); !errors.Is(err, readErr) {
		t.Fatalf("AuthorizeRestore when the execution cannot be read = %v, want the read error", err)
	}
}

func TestAuthorizeSpawnGrantsOnlyThePartsRunStartInProgress(t *testing.T) {
	now := time.Now()
	grants := fakeGrants{parts: map[string]fakeLease{
		"lado:entry-1/api/1":         {project: "lado", hash: "hash-1", leaseUntil: now.Add(time.Hour)},
		"lado:entry-1/merge-api/2":   {project: "lado", hash: "hash-1", leaseUntil: now.Add(time.Hour)},
		"lado:entry-1/integration/1": {project: "lado", hash: "hash-1", leaseUntil: now.Add(time.Hour)},
		"lado:entry-2/web/1":         {project: "lado", hash: "hash-2", leaseUntil: now.Add(-time.Minute)},
	}}
	gate := ladogate.New(ladoProject(), fakeSessions{}, grants, fakePolicies{}, fakeExecutions{})
	worker := func(id, hash string) ports.SpawnConfig {
		return ports.SpawnConfig{ProjectID: "lado", Kind: domain.KindWorker, Prompt: "part", ClientRequestID: id, ClientRequestHash: hash}
	}
	for _, id := range []string{"lado:entry-1/api/1", "lado:entry-1/merge-api/2", "lado:entry-1/integration/1"} {
		if err := gate.AuthorizeSpawn(context.Background(), worker(id, "hash-1")); err != nil {
			t.Fatalf("AuthorizeSpawn(%s) = %v, want the start in progress granted", id, err)
		}
	}
	for _, cfg := range []ports.SpawnConfig{
		worker("lado:entry-1/api/2", "hash-1"),
		worker("lado:entry-1/web/1", "hash-1"),
		worker("lado:entry-2/web/1", "hash-2"),
		worker("lado:entry-1/api/1", "hash-2"),
		{Kind: domain.KindWorker, ClientRequestID: "lado:entry-9/api/1", ClientRequestHash: "hash-1"},
	} {
		requireRefusal(t, gate.AuthorizeSpawn(context.Background(), cfg), "LADO_TASK_REQUIRED")
	}
}

// A resolve worker (part "_resolve") starts through the grant of its start
// in progress, as a part does; another attempt, an expired grant and another
// hash do not.
func TestAuthorizeSpawnGrantsTheResolveStartInProgress(t *testing.T) {
	now := time.Now()
	granted := domain.LadoResolveClientRequestID("entry-1", 1)
	expired := domain.LadoResolveClientRequestID("entry-2", 1)
	grants := fakeGrants{parts: map[string]fakeLease{
		granted: {project: "lado", hash: "hash-1", leaseUntil: now.Add(time.Hour)},
		expired: {project: "lado", hash: "hash-2", leaseUntil: now.Add(-time.Minute)},
	}}
	gate := ladogate.New(ladoProject(), fakeSessions{}, grants, fakePolicies{}, fakeExecutions{})
	worker := func(id, hash string) ports.SpawnConfig {
		return ports.SpawnConfig{ProjectID: "lado", Kind: domain.KindWorker, Prompt: "resolve", ClientRequestID: id, ClientRequestHash: hash}
	}
	if granted != "lado:entry-1/_resolve/1" {
		t.Fatalf("resolve client request id = %q", granted)
	}
	if err := gate.AuthorizeSpawn(context.Background(), worker(granted, "hash-1")); err != nil {
		t.Fatalf("AuthorizeSpawn(%s) = %v, want the resolve start granted", granted, err)
	}
	for _, cfg := range []ports.SpawnConfig{
		worker(domain.LadoResolveClientRequestID("entry-1", 2), "hash-1"),
		worker(expired, "hash-2"),
		worker(granted, "hash-2"),
	} {
		requireRefusal(t, gate.AuthorizeSpawn(context.Background(), cfg), "LADO_TASK_REQUIRED")
	}
}

// fakeSelfAnalysts grants the analysis attempts it holds, by
// project/incident/attempt (#170).
type fakeSelfAnalysts struct {
	granted map[string]bool
	err     error
	asked   *[]string
}

func (f fakeSelfAnalysts) SelfAnalysisGranted(_ context.Context, project domain.ProjectID, id domain.LadoSelfIncidentID, attempt int) (bool, error) {
	key := string(project) + "/" + id.String() + "/" + strconv.Itoa(attempt)
	if f.asked != nil {
		*f.asked = append(*f.asked, key)
	}
	if f.err != nil {
		return false, f.err
	}
	return f.granted[key], nil
}

func selfAnalystSpawn(project domain.ProjectID, id domain.LadoSelfIncidentID, attempt int) ports.SpawnConfig {
	crid := domain.LadoSelfAnalystClientRequestID(project, id, attempt)
	return ports.SpawnConfig{ProjectID: project, Kind: domain.KindWorker, ClientRequestID: crid, ClientRequestHash: domain.LadoSelfAnalystHash(crid)}
}

// A self-watch analyst's client request id is LADO's (#170): it starts a
// worker only while the self-watch analysis loop starts that very attempt of
// the incident, in LADO mode or not, and never otherwise. An id that only
// starts with lado:selfwatch/ is refused as an analyst's too.
func TestAuthorizeSpawnGrantsSelfAnalystsOnlyToLADO(t *testing.T) {
	ctx := context.Background()
	grants := fakeSelfAnalysts{granted: map[string]bool{"lado/7/1": true, "plain/9/2": true}}
	gate := func(analysts ladogate.SelfAnalysts) *ladogate.Gate {
		g := ladogate.New(ladoProject(), fakeSessions{}, fakeGrants{}, fakePolicies{}, fakeExecutions{})
		if analysts != nil {
			g.SetSelfAnalysts(analysts)
		}
		return g
	}
	var asked []string
	withAsk := grants
	withAsk.asked = &asked
	if err := gate(withAsk).AuthorizeSpawn(ctx, selfAnalystSpawn("lado", 7, 1)); err != nil {
		t.Fatalf("the analyst LADO starts = %v", err)
	}
	if len(asked) != 1 || asked[0] != "lado/7/1" {
		t.Fatalf("asked %v, want lado/7/1", asked)
	}
	if err := gate(grants).AuthorizeSpawn(ctx, selfAnalystSpawn("plain", 9, 2)); err != nil {
		t.Fatalf("an analyst outside LADO mode = %v", err)
	}

	wrongHash := selfAnalystSpawn("lado", 7, 1)
	wrongHash.ClientRequestHash = "x"
	gardenerHash := selfAnalystSpawn("lado", 7, 1)
	gardenerHash.ClientRequestHash = domain.LadoGardenerHash(gardenerHash.ClientRequestID)
	orchestrator := selfAnalystSpawn("lado", 7, 1)
	orchestrator.Kind = domain.KindOrchestrator
	otherProject := selfAnalystSpawn("lado", 7, 1)
	otherProject.ProjectID = "plain"
	noProject := selfAnalystSpawn("lado", 7, 1)
	noProject.ProjectID = ""
	malformed := func(id string) ports.SpawnConfig {
		return ports.SpawnConfig{ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: id, ClientRequestHash: domain.LadoSelfAnalystHash(id)}
	}
	refused := map[string]struct {
		gate *ladogate.Gate
		cfg  ports.SpawnConfig
	}{
		"no analysis reads":    {gate(nil), selfAnalystSpawn("lado", 7, 1)},
		"no grant":             {gate(grants), selfAnalystSpawn("lado", 8, 1)},
		"another attempt":      {gate(grants), selfAnalystSpawn("lado", 7, 2)},
		"wrong hash":           {gate(grants), wrongHash},
		"gardener hash":        {gate(grants), gardenerHash},
		"orchestrator kind":    {gate(grants), orchestrator},
		"another project":      {gate(grants), otherProject},
		"no project":           {gate(grants), noProject},
		"missing attempt":      {gate(grants), malformed("lado:selfwatch/lado/7")},
		"leading zero":         {gate(grants), malformed("lado:selfwatch/lado/07/1")},
		"zero attempt":         {gate(grants), malformed("lado:selfwatch/lado/7/0")},
		"prefix alone":         {gate(grants), malformed("lado:selfwatch/")},
		"extra path segment":   {gate(grants), malformed("lado:selfwatch/lado/7/1/x")},
		"non-numeric incident": {gate(grants), malformed("lado:selfwatch/lado/x/1")},
	}
	for name, tc := range refused {
		var apiErr *apierr.Error
		if err := tc.gate.AuthorizeSpawn(ctx, tc.cfg); !errors.As(err, &apiErr) || apiErr.Code != "LADO_SELF_ANALYST_REQUIRED" {
			t.Errorf("%s = %v, want LADO_SELF_ANALYST_REQUIRED", name, err)
		}
	}
	readErr := errors.New("disk")
	if err := gate(fakeSelfAnalysts{err: readErr}).AuthorizeSpawn(ctx, selfAnalystSpawn("lado", 7, 1)); !errors.Is(err, readErr) {
		t.Fatalf("a failed read = %v, want it refused with the error", err)
	}
	// An analyst's id is no dispatch run and no Ask worker.
	id := domain.LadoSelfAnalystClientRequestID("lado", 7, 1)
	if _, ok := domain.ParseLadoRunClientRequestID(id); ok {
		t.Fatalf("%s reads as a dispatch run", id)
	}
	if domain.IsLadoAskWorkerClientRequestID(id) {
		t.Fatalf("%s reads as an Ask worker", id)
	}
}

// A self-watch analyst runs read-only in the rules' ceiling at most (#170,
// #171), as a gardener does: execution() gives it the ceiling, its turns and
// config cannot ask for more, it keeps its agent and interface, and without
// the ceiling it gets the lowest one.
func TestSelfAnalystsStayAtTheRulesCeilingAndReadOnly(t *testing.T) {
	ctx := context.Background()
	sessions := fakeSessions{records: map[domain.SessionID]domain.SessionRecord{
		"self-1": {ID: "self-1", ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: domain.LadoSelfAnalystClientRequestID("lado", 7, 1)},
		"fake-1": {ID: "fake-1", ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: "lado:selfwatch/lado/7"},
	}}
	g := ladogate.New(ladoProject(), sessions, fakeGrants{}, fakePolicies{}, fakeExecutions{})
	g.SetCeilings(fakeCeilings{ceiling: domain.PermissionModeAuto})
	if !g.ReadOnlySession(ctx, "self-1") {
		t.Fatal("an analyst is not read-only")
	}
	if g.ReadOnlySession(ctx, "fake-1") {
		t.Fatal("a malformed analyst id is read-only")
	}
	turn, err := g.ClampTurnSettings(ctx, "self-1", ports.ChatTurnSettings{Approval: domain.PermissionModeBypassPermissions})
	if err != nil || turn.Approval != domain.PermissionModeAuto {
		t.Fatalf("an analyst's bypass turn under an auto ceiling = %+v, %v; want auto", turn, err)
	}
	var apiErr *apierr.Error
	if err := g.AuthorizeConfigMode(ctx, "self-1", domain.PermissionModeBypassPermissions); !errors.As(err, &apiErr) || apiErr.Code != "LADO_APPROVAL_ABOVE_CEILING" {
		t.Fatalf("switching an analyst to bypass = %v", err)
	}
	if err := g.AuthorizeExecutionChange(ctx, "self-1"); !errors.As(err, &apiErr) || apiErr.Code != "LADO_EXECUTION_FIXED" {
		t.Fatalf("switching an analyst's agent = %v", err)
	}

	g.SetCeilings(fakeCeilings{ceiling: domain.PermissionModeBypassPermissions})
	if turn, err := g.ClampTurnSettings(ctx, "self-1", ports.ChatTurnSettings{Approval: domain.PermissionModeBypassPermissions}); err != nil || turn.Approval != domain.PermissionModeBypassPermissions {
		t.Fatalf("an analyst's bypass turn under a bypass ceiling = %+v, %v; want it kept", turn, err)
	}
	g.SetCeilings(fakeCeilings{err: errors.New("rules unreadable")})
	if turn, err := g.ClampTurnSettings(ctx, "self-1", ports.ChatTurnSettings{Approval: domain.PermissionModeAuto}); err != nil || turn.Approval != domain.LadoCeilingModes[0] {
		t.Fatalf("an analyst's auto turn without the ceiling = %+v, %v; want %s", turn, err, domain.LadoCeilingModes[0])
	}
}
