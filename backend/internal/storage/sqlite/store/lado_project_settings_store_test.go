package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

func TestLadoProjectSettingsDefaultToModeOff(t *testing.T) {
	s := newTestStore(t)

	got, err := s.LadoProjectSettings(context.Background(), "mer")
	if err != nil {
		t.Fatalf("LadoProjectSettings: %v", err)
	}
	if got.ProjectID != "mer" || got.LadoMode || got.MaxConcurrent != 1 || !got.UpdatedAt.IsZero() {
		t.Fatalf("settings = %+v, want project mer with LADO mode off, cap 1 and no update time", got)
	}
	if got.ReviewStart != domain.LadoReviewStartWithChecks {
		t.Fatalf("review start without a row = %q, want with_checks (#107)", got.ReviewStart)
	}
}

// #186: a project without a row, and a row another setting created, have the
// orchestrator auto clear on with 60 minutes and 80,000 tokens.
func TestLadoProjectOrchestratorAutoClearDefaultsOn(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	want := domain.LadoOrchestratorAutoClear{Enabled: true, IdleMinutes: 60, ContextTokens: 80000}
	got, err := s.LadoProjectSettings(ctx, "mer")
	if err != nil || got.OrchestratorAutoClear != want {
		t.Fatalf("auto clear without a row = %+v (%v), want %+v", got.OrchestratorAutoClear, err, want)
	}
	stored, err := s.SetLadoMode(ctx, "mer", true, time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC))
	if err != nil || stored.OrchestratorAutoClear != want {
		t.Fatalf("auto clear of a new row = %+v (%v), want %+v", stored.OrchestratorAutoClear, err, want)
	}
}

// #186: the orchestrator auto clear round-trips with its audit event,
// another setting keeps it, and the table refuses limits out of range.
func TestSetLadoProjectOrchestratorAutoClear(t *testing.T) {
	s, raw := openLadoQueueStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	event := domain.LadoAuditEvent{At: at, Actor: "human", Action: "project.orchestrator_auto_clear_changed", SubjectKind: "project", SubjectID: "mer"}
	value := domain.LadoOrchestratorAutoClear{Enabled: false, IdleMinutes: 30, ContextTokens: 150000}
	if err := s.SetLadoProjectOrchestratorAutoClear(ctx, "mer", value, event); err != nil {
		t.Fatalf("SetLadoProjectOrchestratorAutoClear: %v", err)
	}
	got, err := s.LadoProjectSettings(ctx, "mer")
	if err != nil || got.OrchestratorAutoClear != value || got.LadoMode || got.OverlapWait || !got.UpdatedAt.Equal(at) {
		t.Fatalf("settings = %+v (%v), want %+v with LADO mode and overlap wait off at %v", got, err, value, at)
	}
	var events int
	if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM lado_audit_events WHERE action = 'project.orchestrator_auto_clear_changed' AND subject_id = 'mer'`).Scan(&events); err != nil || events != 1 {
		t.Fatalf("audit events = %d (%v), want 1", events, err)
	}
	if err := s.SetLadoProjectReviewStart(ctx, "mer", domain.LadoReviewStartAfterChecks, domain.LadoAuditEvent{At: at, Actor: "human", Action: "project.review_start_changed", SubjectKind: "project", SubjectID: "mer"}); err != nil {
		t.Fatalf("SetLadoProjectReviewStart: %v", err)
	}
	if got, err := s.LadoProjectSettings(ctx, "mer"); err != nil || got.OrchestratorAutoClear != value {
		t.Fatalf("auto clear after another setting = %+v (%v)", got.OrchestratorAutoClear, err)
	}
	on := domain.DefaultLadoOrchestratorAutoClear()
	if err := s.SetLadoProjectOrchestratorAutoClear(ctx, "mer", on, event); err != nil {
		t.Fatalf("SetLadoProjectOrchestratorAutoClear back: %v", err)
	}
	if got, err := s.LadoProjectSettings(ctx, "mer"); err != nil || got.OrchestratorAutoClear != on {
		t.Fatalf("auto clear = %+v (%v), want %+v", got.OrchestratorAutoClear, err, on)
	}
	for _, bad := range []domain.LadoOrchestratorAutoClear{
		{Enabled: true, IdleMinutes: 4, ContextTokens: 80000},
		{Enabled: true, IdleMinutes: 60, ContextTokens: 2000001},
	} {
		if err := s.SetLadoProjectOrchestratorAutoClear(ctx, "mer", bad, event); err == nil {
			t.Fatalf("an out-of-range auto clear %+v was stored", bad)
		}
	}
	if got, err := s.LadoProjectSettings(ctx, "mer"); err != nil || got.OrchestratorAutoClear != on {
		t.Fatalf("auto clear after refused writes = %+v (%v), want %+v", got.OrchestratorAutoClear, err, on)
	}
}

// #193: a project without a row, and a row another setting created, leave the
// browser on for every execution worker. The setting round-trips with its
// proof and audit event, another setting keeps it, and a used proof changes
// nothing.
func TestSetLadoProjectBrowserRoles(t *testing.T) {
	s, raw := openLadoQueueStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	allOn := domain.NewLadoBrowserRoles(true, true, true)
	expect := func(step string, project domain.ProjectID, want domain.LadoBrowserRoles) {
		t.Helper()
		if got, err := s.LadoProjectSettings(ctx, project); err != nil || got.BrowserRoles != want {
			t.Fatalf("%s: browser roles = %+v (%v), want %+v", step, got.BrowserRoles, err, want)
		}
	}
	expect("no row", "mer", allOn)
	if stored, err := s.SetLadoMode(ctx, "other", true, at); err != nil || stored.BrowserRoles != allOn {
		t.Fatalf("browser roles of a new row = %+v (%v), want all on", stored.BrowserRoles, err)
	}

	event := domain.LadoAuditEvent{At: at, Actor: "human", Action: "project.browser_roles_changed", SubjectKind: "project", SubjectID: "mer"}
	proof := func(nonce string) domain.LadoPresenceProof {
		return domain.LadoPresenceProof{Nonce: nonce, Action: domain.LadoPresenceBrowserRoles, SubjectID: "mer", ExpiresAt: at.Add(time.Minute), UsedAt: at}
	}
	audits := func(want int) {
		t.Helper()
		var events int
		if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM lado_audit_events WHERE action = 'project.browser_roles_changed' AND subject_id = 'mer'`).Scan(&events); err != nil || events != want {
			t.Fatalf("audit events = %d (%v), want %d", events, err, want)
		}
	}
	for i, roles := range []domain.LadoBrowserRoles{
		domain.NewLadoBrowserRoles(false, true, true),
		domain.NewLadoBrowserRoles(true, false, true),
		domain.NewLadoBrowserRoles(true, true, false),
	} {
		if err := s.SetLadoProjectBrowserRoles(ctx, "mer", roles, proof(fmt.Sprintf("nonce-roles-%d", i)), event); err != nil {
			t.Fatalf("SetLadoProjectBrowserRoles %+v: %v", roles, err)
		}
		expect("round trip", "mer", roles)
	}
	got, err := s.LadoProjectSettings(ctx, "mer")
	if err != nil || got.LadoMode || got.OverlapWait || !got.UpdatedAt.Equal(at) {
		t.Fatalf("settings = %+v (%v), want LADO mode and overlap wait off at %v", got, err, at)
	}
	audits(3)

	integrationOff := domain.NewLadoBrowserRoles(true, true, false)
	if err := s.SetLadoProjectReviewStart(ctx, "mer", domain.LadoReviewStartAfterChecks, domain.LadoAuditEvent{At: at, Actor: "human", Action: "project.review_start_changed", SubjectKind: "project", SubjectID: "mer"}); err != nil {
		t.Fatalf("SetLadoProjectReviewStart: %v", err)
	}
	expect("after another setting", "mer", integrationOff)
	expect("another project", "other", allOn)

	if err := s.SetLadoProjectBrowserRoles(ctx, "mer", allOn, proof("nonce-roles-0"), event); !errors.Is(err, domain.ErrLadoPresenceReplayed) {
		t.Fatalf("a used proof: err = %v, want ErrLadoPresenceReplayed", err)
	}
	expect("after a used proof", "mer", integrationOff)
	audits(3)
}

// #107: the review start round-trips with its audit event, a row another
// setting created reads with_checks, and the table refuses an unknown value.
func TestSetLadoProjectReviewStart(t *testing.T) {
	s, raw := openLadoQueueStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	event := domain.LadoAuditEvent{At: at, Actor: "human", Action: "project.review_start_changed", SubjectKind: "project", SubjectID: "mer",
		Payload: json.RawMessage(`{"from":"with_checks","to":"after_checks"}`)}
	if err := s.SetLadoProjectReviewStart(ctx, "mer", domain.LadoReviewStartAfterChecks, event); err != nil {
		t.Fatalf("SetLadoProjectReviewStart: %v", err)
	}
	got, err := s.LadoProjectSettings(ctx, "mer")
	if err != nil || got.ReviewStart != domain.LadoReviewStartAfterChecks || got.LadoMode || got.OverlapWait || !got.UpdatedAt.Equal(at) {
		t.Fatalf("settings = %+v (%v), want after_checks with LADO mode and overlap wait off at %v", got, err, at)
	}
	var events int
	if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM lado_audit_events WHERE action = 'project.review_start_changed' AND subject_id = 'mer'`).Scan(&events); err != nil || events != 1 {
		t.Fatalf("audit events = %d (%v), want 1", events, err)
	}
	// Another setting keeps it.
	if err := s.SetLadoProjectCheckTimeout(ctx, "mer", domain.LadoCheckTimeoutDefault+5, domain.LadoAuditEvent{At: at, Actor: "human", Action: "project.check_timeout_changed", SubjectKind: "project", SubjectID: "mer"}); err != nil {
		t.Fatalf("SetLadoProjectCheckTimeout: %v", err)
	}
	if got, err := s.LadoProjectSettings(ctx, "mer"); err != nil || got.ReviewStart != domain.LadoReviewStartAfterChecks {
		t.Fatalf("review start after another setting = %q (%v)", got.ReviewStart, err)
	}
	if err := s.SetLadoProjectReviewStart(ctx, "mer", domain.LadoReviewStartWithChecks, event); err != nil {
		t.Fatalf("SetLadoProjectReviewStart back: %v", err)
	}
	if got, err := s.LadoProjectSettings(ctx, "mer"); err != nil || got.ReviewStart != domain.LadoReviewStartWithChecks {
		t.Fatalf("review start = %q (%v), want with_checks", got.ReviewStart, err)
	}
	// A row another setting created starts the review with the checks.
	if _, err := s.SetLadoMode(ctx, "other", true, at); err != nil {
		t.Fatalf("SetLadoMode: %v", err)
	}
	if got, err := s.LadoProjectSettings(ctx, "other"); err != nil || got.ReviewStart != domain.LadoReviewStartWithChecks {
		t.Fatalf("review start of a new row = %q (%v), want with_checks", got.ReviewStart, err)
	}
	if err := s.SetLadoProjectReviewStart(ctx, "mer", "later", event); err == nil {
		t.Fatal("an unknown review start was stored")
	}
}

func TestSetLadoModeStoresTheLatestChoice(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	turnedOn := time.Date(2026, 10, 19, 9, 0, 0, 0, time.UTC)

	stored, err := s.SetLadoMode(ctx, "mer", true, turnedOn)
	if err != nil {
		t.Fatalf("SetLadoMode on: %v", err)
	}
	if !stored.LadoMode || !stored.UpdatedAt.Equal(turnedOn) {
		t.Fatalf("stored = %+v, want LADO mode on at %s", stored, turnedOn)
	}

	turnedOff := turnedOn.Add(time.Hour)
	if _, err := s.SetLadoMode(ctx, "mer", false, turnedOff); err != nil {
		t.Fatalf("SetLadoMode off: %v", err)
	}
	got, err := s.LadoProjectSettings(ctx, "mer")
	if err != nil {
		t.Fatalf("LadoProjectSettings: %v", err)
	}
	if got.LadoMode || !got.UpdatedAt.Equal(turnedOff) {
		t.Fatalf("settings = %+v, want LADO mode off at %s", got, turnedOff)
	}

	other, err := s.LadoProjectSettings(ctx, "other")
	if err != nil {
		t.Fatalf("LadoProjectSettings other: %v", err)
	}
	if other.LadoMode {
		t.Fatalf("another project's settings = %+v, want LADO mode off", other)
	}
}

// #101: a new project does not wait on overlap. Every path that creates a
// settings row stores overlap_wait 0, and a row that has it on keeps it.
func TestLadoOverlapWaitDefaultsOffForNewProjects(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)
	event := func(project, action string) domain.LadoAuditEvent {
		return domain.LadoAuditEvent{At: at, Actor: "human", Action: action, SubjectKind: "project", SubjectID: project}
	}
	nonce := 0
	// paths are the eight writes that create a settings row for a project
	// without one.
	paths := []struct {
		name  string
		write func(t *testing.T, s *sqlite.Store, project string)
	}{
		{"SetLadoMode", func(t *testing.T, s *sqlite.Store, project string) {
			if _, err := s.SetLadoMode(ctx, domain.ProjectID(project), true, at); err != nil {
				t.Fatalf("SetLadoMode: %v", err)
			}
		}},
		{"SetLadoModeWithProof", func(t *testing.T, s *sqlite.Store, project string) {
			nonce++
			proof := domain.LadoPresenceProof{Nonce: fmt.Sprintf("nonce-overlap-%d", nonce), Action: domain.LadoPresenceModeOff, SubjectID: project, ExpiresAt: at.Add(time.Minute), UsedAt: at}
			if _, err := s.SetLadoModeWithProof(ctx, domain.ProjectID(project), false, at, proof, event(project, "project.lado_mode_off")); err != nil {
				t.Fatalf("SetLadoModeWithProof: %v", err)
			}
		}},
		{"SetLadoProjectCheckCommands", func(t *testing.T, s *sqlite.Store, project string) {
			nonce++
			proof := domain.LadoPresenceProof{Nonce: fmt.Sprintf("nonce-overlap-%d", nonce), Action: domain.LadoPresenceCheckCommands, SubjectID: project, ExpiresAt: at.Add(time.Minute), UsedAt: at}
			commands := []domain.LadoCheckCommand{{Name: "test", Command: "go test ./..."}}
			if err := s.SetLadoProjectCheckCommands(ctx, domain.ProjectID(project), domain.LadoCheckCommandsSHA256(nil), commands, &proof, event(project, "project.check_commands_changed")); err != nil {
				t.Fatalf("SetLadoProjectCheckCommands: %v", err)
			}
		}},
		{"SetLadoProjectCheckTimeout", func(t *testing.T, s *sqlite.Store, project string) {
			if err := s.SetLadoProjectCheckTimeout(ctx, domain.ProjectID(project), domain.LadoCheckTimeoutDefault+5, event(project, "project.check_timeout_changed")); err != nil {
				t.Fatalf("SetLadoProjectCheckTimeout: %v", err)
			}
		}},
		{"SetLadoProjectMaxConcurrent", func(t *testing.T, s *sqlite.Store, project string) {
			if err := s.SetLadoProjectMaxConcurrent(ctx, domain.ProjectID(project), 3, event(project, "project.max_concurrent_changed")); err != nil {
				t.Fatalf("SetLadoProjectMaxConcurrent: %v", err)
			}
		}},
		{"SetLadoProjectReviewStart", func(t *testing.T, s *sqlite.Store, project string) {
			if err := s.SetLadoProjectReviewStart(ctx, domain.ProjectID(project), domain.LadoReviewStartAfterChecks, event(project, "project.review_start_changed")); err != nil {
				t.Fatalf("SetLadoProjectReviewStart: %v", err)
			}
		}},
		{"SetLadoProjectOrchestratorAutoClear", func(t *testing.T, s *sqlite.Store, project string) {
			if err := s.SetLadoProjectOrchestratorAutoClear(ctx, domain.ProjectID(project), domain.LadoOrchestratorAutoClear{IdleMinutes: 30, ContextTokens: 50000}, event(project, "project.orchestrator_auto_clear_changed")); err != nil {
				t.Fatalf("SetLadoProjectOrchestratorAutoClear: %v", err)
			}
		}},
		{"SetLadoProjectBrowserRoles", func(t *testing.T, s *sqlite.Store, project string) {
			nonce++
			proof := domain.LadoPresenceProof{Nonce: fmt.Sprintf("nonce-overlap-%d", nonce), Action: domain.LadoPresenceBrowserRoles, SubjectID: project, ExpiresAt: at.Add(time.Minute), UsedAt: at}
			if err := s.SetLadoProjectBrowserRoles(ctx, domain.ProjectID(project), domain.NewLadoBrowserRoles(false, true, true), proof, event(project, "project.browser_roles_changed")); err != nil {
				t.Fatalf("SetLadoProjectBrowserRoles: %v", err)
			}
		}},
	}
	s, raw := openLadoQueueStore(t)
	expect := func(step, project string, want bool) {
		t.Helper()
		settings, err := s.LadoProjectSettings(ctx, domain.ProjectID(project))
		if err != nil || settings.OverlapWait != want {
			t.Fatalf("%s: LadoProjectSettings %s = %+v (%v), want overlap wait %v", step, project, settings, err, want)
		}
	}
	column := func(step, project string, want int) {
		t.Helper()
		var got int
		if err := raw.QueryRowContext(ctx, `SELECT overlap_wait FROM lado_project_settings WHERE project_id = ?`, project).Scan(&got); err != nil || got != want {
			t.Fatalf("%s: overlap_wait column of %s = %d (%v), want %d", step, project, got, err, want)
		}
	}

	// (a) A project without a row reads overlap wait off.
	expect("no row", "fresh", false)

	for i, path := range paths {
		// (b) A row the path creates stores overlap_wait 0.
		created := fmt.Sprintf("new-%d", i)
		path.write(t, s, created)
		expect(path.name+" new row", created, false)
		column(path.name+" new row", created, 0)

		// (c) A row with overlap wait on keeps it through the path: one the
		// setting turned on, and one from before #101 that took the column
		// default 1.
		turnedOn := fmt.Sprintf("on-%d", i)
		if err := s.SetLadoProjectOverlap(ctx, domain.ProjectID(turnedOn), true, nil, event(turnedOn, "project.overlap_changed")); err != nil {
			t.Fatalf("SetLadoProjectOverlap %s: %v", turnedOn, err)
		}
		legacy := fmt.Sprintf("legacy-%d", i)
		if _, err := raw.ExecContext(ctx, `INSERT INTO lado_project_settings (project_id, lado_mode, updated_at) VALUES (?, 0, ?)`, legacy, at); err != nil {
			t.Fatalf("insert legacy row %s: %v", legacy, err)
		}
		column("legacy row", legacy, 1)
		for _, project := range []string{turnedOn, legacy} {
			path.write(t, s, project)
			expect(path.name+" kept", project, true)
			column(path.name+" kept", project, 1)
		}
	}

	// (d) Turning it on for a new project reads on.
	if err := s.SetLadoProjectOverlap(ctx, "fresh", true, nil, event("fresh", "project.overlap_changed")); err != nil {
		t.Fatalf("SetLadoProjectOverlap fresh: %v", err)
	}
	expect("turned on", "fresh", true)
}
