package daemon

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// LADO fork (#141): an orchestrator's proposal reaches the bundle service
// wireLadoBundles builds over the daemon's own tasks service and store,
// behind the HTTP route. Only a live Chat orchestrator of a LADO project may
// propose, and approving needs the desktop app's proof.

// seedLadoBundleSessions gives project mer (LADO mode) a live Chat
// orchestrator, a terminal orchestrator, an ended Chat orchestrator and a
// worker, and project other (not LADO mode) a Chat orchestrator.
func seedLadoBundleSessions(t *testing.T, store *sqlite.Store, at time.Time) map[string]domain.SessionID {
	t.Helper()
	ctx := context.Background()
	for _, project := range []domain.ProjectID{"mer", "other"} {
		if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: string(project), Path: t.TempDir(), RegisteredAt: at}); err != nil {
			t.Fatalf("seed project %s: %v", project, err)
		}
	}
	if _, err := store.SetLadoMode(ctx, "mer", true, at); err != nil {
		t.Fatalf("SetLadoMode: %v", err)
	}
	ids := map[string]domain.SessionID{}
	for _, s := range []struct {
		name    string
		project domain.ProjectID
		kind    domain.SessionKind
		mode    domain.SessionMode
		ended   bool
	}{
		{"chat", "mer", domain.KindOrchestrator, domain.SessionModeChat, false},
		{"terminal", "mer", domain.KindOrchestrator, domain.SessionModeTUI, false},
		{"ended", "mer", domain.KindOrchestrator, domain.SessionModeChat, true},
		{"worker", "mer", domain.KindWorker, domain.SessionModeChat, false},
		{"other", "other", domain.KindOrchestrator, domain.SessionModeChat, false},
	} {
		rec, err := store.CreateSession(ctx, domain.SessionRecord{
			ProjectID: s.project, Kind: s.kind, Harness: domain.HarnessClaudeCode, Mode: s.mode,
			IsTerminated: s.ended, CreatedAt: at, UpdatedAt: at,
		})
		if err != nil {
			t.Fatalf("CreateSession %s: %v", s.name, err)
		}
		if s.ended {
			got, _, err := store.GetSession(ctx, rec.ID)
			if err != nil || !got.IsTerminated {
				t.Fatalf("the ended orchestrator reads %+v (%v); want it terminated", got, err)
			}
		}
		ids[s.name] = rec.ID
	}
	return ids
}

func TestLadoBundleProposalsGoThroughTheDaemonWiring(t *testing.T) {
	ctx := context.Background()
	useLadoStoredTokens(t, nil)
	cfg := config.Config{DataDir: t.TempDir(), StateDir: t.TempDir()}
	store := sqlitetest.MustOpen(t)
	at := time.Now().UTC().Truncate(time.Second)
	sessions := seedLadoBundleSessions(t, store, at)
	log := slog.New(slog.DiscardHandler)

	work := wireLadoWork(ctx, cfg, store, &recordingProjectCloner{}, ladoWorkDeps{}, log)
	bundles := wireLadoBundles(store, work.tasks, log)
	srv := httptest.NewServer(httpd.NewRouterWithControl(config.Config{}, log, nil, httpd.APIDeps{LadoBundles: bundles}, httpd.ControlDeps{}))
	t.Cleanup(srv.Close)

	for name, want := range map[string]struct {
		status int
		code   string
	}{
		"terminal": {http.StatusConflict, domain.LadoBundleTerminalOrchestrator},
		"ended":    {http.StatusForbidden, domain.LadoBundleNotOrchestrator},
		"worker":   {http.StatusForbidden, domain.LadoBundleNotOrchestrator},
		"other":    {http.StatusConflict, domain.LadoBundleNotLadoProject},
		// The live Chat orchestrator passes the session checks and reaches
		// the project's tasks, which have no #12.
		"chat": {http.StatusNotFound, domain.LadoBundleTaskNotFound},
	} {
		status, body := ladoRelayCall(t, srv, http.MethodPost, "/api/v1/lado/approval-bundles", controllers.CreateLadoApprovalBundleRequest{
			SessionID: string(sessions[name]), Stages: [][]string{{"#12"}},
		})
		var apiErr envelope.APIError
		if err := json.Unmarshal(body, &apiErr); err != nil || status != want.status || apiErr.Code != want.code {
			t.Errorf("%s proposes = %d %s; want %d %s", name, status, body, want.status, want.code)
		}
	}

	status, body := ladoRelayCall(t, srv, http.MethodGet, "/api/v1/lado/approval-bundles?sessionId="+string(sessions["chat"]), nil)
	var list controllers.LadoApprovalBundleListResponse
	if err := json.Unmarshal(body, &list); err != nil || status != http.StatusOK || len(list.Bundles) != 0 {
		t.Fatalf("list = %d %s (%v); want no bundles", status, body, err)
	}

	// The daemon's router without a presence verifier refuses every approval.
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/lado/approval-bundles/lado-bundle-1/approve", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(resp.Body)
	var apiErr envelope.APIError
	if err := json.Unmarshal(out, &apiErr); err != nil || resp.StatusCode != http.StatusForbidden || apiErr.Code != "LADO_PRESENCE_UNAVAILABLE" {
		t.Fatalf("unsigned approve = %d %s; want 403 LADO_PRESENCE_UNAVAILABLE", resp.StatusCode, out)
	}
	if got, err := store.ListLadoApprovalBundles(ctx, sessions["chat"], time.Time{}); err != nil || len(got) != 0 {
		t.Fatalf("bundles stored = %+v (%v); want none", got, err)
	}
}
