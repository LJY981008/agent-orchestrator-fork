package store_test

import (
	"context"
	"encoding/json"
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
	// paths are the six writes that create a settings row for a project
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
