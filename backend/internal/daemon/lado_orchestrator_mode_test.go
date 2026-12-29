package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	settingssvc "github.com/aoagents/agent-orchestrator/backend/internal/service/settings"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// Orchestrator V2 stays off in the LADO fork (#214): a V2 another build saved
// reads as V1 everywhere, and switching to it is refused and saves nothing.
func TestOrchestratorModeIsV1WhateverIsSaved(t *testing.T) {
	ctx := context.Background()
	store := sqlitetest.MustOpenAt(t, t.TempDir())
	svc := settingssvc.New(settingsStore{store: store}, nil, settingssvc.Offering{}, nil)
	changed := 0
	svc.SetOrchestratorModeChanged(func(context.Context, domain.OrchestratorMode) { changed++ })
	router := chi.NewRouter()
	(&controllers.SettingsController{Svc: svc}).Register(router)
	call := func(method, path, body string) (int, map[string]any) {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		var got map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("%s %s: %v in %q", method, path, err, w.Body.String())
		}
		return w.Code, got
	}
	saved := func() domain.OrchestratorMode {
		t.Helper()
		row, err := store.GetAppSettings(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return row.OrchestratorMode
	}

	for _, mode := range []domain.OrchestratorMode{domain.OrchestratorModeV1, domain.OrchestratorModeV2} {
		if err := store.SetOrchestratorMode(ctx, mode, time.Now()); err != nil {
			t.Fatal(err)
		}
		if got := svc.OrchestratorMode(ctx); got != domain.OrchestratorModeV1 {
			t.Fatalf("OrchestratorMode with %s saved = %s, want v1", mode, got)
		}
		if got, err := svc.LoadOrchestratorMode(ctx); err != nil || got != domain.OrchestratorModeV1 {
			t.Fatalf("LoadOrchestratorMode with %s saved = %s, %v, want v1", mode, got, err)
		}
		if code, got := call(http.MethodGet, "/settings", ""); code != http.StatusOK || got["orchestratorMode"] != "v1" {
			t.Fatalf("GET /settings with %s saved = %d %v, want v1", mode, code, got["orchestratorMode"])
		}
		code, got := call(http.MethodPatch, "/settings/orchestrator-mode", `{"mode":"v2"}`)
		if code != http.StatusConflict || got["code"] != "LADO_ORCHESTRATOR_V2_UNSUPPORTED" {
			t.Fatalf("PATCH v2 with %s saved = %d %v, want a 409", mode, code, got)
		}
		if saved() != mode || changed != 0 {
			t.Fatalf("after the refusal: saved %s and %d change callbacks, want %s and none", saved(), changed, mode)
		}
	}

	if code, got := call(http.MethodPatch, "/settings/orchestrator-mode", `{"mode":"v3"}`); code != http.StatusBadRequest {
		t.Fatalf("PATCH v3 = %d %v, want 400", code, got)
	}
	if code, got := call(http.MethodPatch, "/settings/orchestrator-mode", `{"mode":"v1"}`); code != http.StatusOK || got["orchestratorMode"] != "v1" {
		t.Fatalf("PATCH v1 = %d %v, want 200 v1", code, got)
	}
	if saved() != domain.OrchestratorModeV1 {
		t.Fatalf("saved after PATCH v1 = %s", saved())
	}
}
