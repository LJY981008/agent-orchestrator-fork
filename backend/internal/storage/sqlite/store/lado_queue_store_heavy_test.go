package store_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// Issue #257: the worker CPU cap and the heavy runs at once read as automatic
// from a row stored before them, and every value Validate takes (-1, 0 and
// the ends of the ranges) comes back as stored.
func TestLadoDispatchSettingsHeavyRunsRoundTrip(t *testing.T) {
	s, raw := openLadoQueueStore(t)
	ctx := context.Background()
	if _, err := raw.Exec(`INSERT INTO lado_dispatch_settings (id, max_concurrent, max_run_minutes, hold_on_memory_tight, updated_at)
		VALUES (1, 3, 480, 1, CURRENT_TIMESTAMP)`); err != nil {
		t.Fatalf("insert a row without the new columns: %v", err)
	}
	got, err := s.LadoDispatchSettings(ctx)
	if err != nil || got.WorkerCPULimit != domain.LadoHeavyAuto || got.MaxHeavyRuns != domain.LadoHeavyAuto {
		t.Fatalf("LadoDispatchSettings = (%+v, %v), want the CPU cap and the heavy runs automatic", got, err)
	}

	at := ladoQueueAt
	for i, values := range [][2]int{{0, 0}, {1, 1}, {64, 8}, {domain.LadoHeavyAuto, domain.LadoHeavyAuto}} {
		settings := domain.DefaultLadoDispatchSettings()
		settings.WorkerCPULimit, settings.MaxHeavyRuns = values[0], values[1]
		changedAt := at.Add(time.Duration(i) * time.Minute)
		stored, err := s.SetLadoDispatchSettings(ctx, settings, domain.LadoAuditEvent{
			At: changedAt, Actor: "api", Action: "dispatch.settings_changed",
			SubjectKind: "dispatch_settings", SubjectID: "global", Payload: json.RawMessage(`{}`),
		})
		if err != nil || stored.WorkerCPULimit != values[0] || stored.MaxHeavyRuns != values[1] {
			t.Fatalf("SetLadoDispatchSettings %v = (%+v, %v)", values, stored, err)
		}
		if got, err := s.LadoDispatchSettings(ctx); err != nil || got.WorkerCPULimit != values[0] || got.MaxHeavyRuns != values[1] {
			t.Fatalf("LadoDispatchSettings after %v = (%+v, %v)", values, got, err)
		}
	}
}
