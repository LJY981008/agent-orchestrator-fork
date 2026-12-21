package daemon

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladoroutine"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// LADO fork (#196): every wire of the routine list fails quietly when it is
// missing, so each is checked here: where automatic approvals are recorded,
// the daemon's port, the settings a worker launches with, the prune of old
// records and the HTTP routes.

const ladoRoutineTestProject = domain.ProjectID("mer")

func ladoRoutineTestStore(t *testing.T) *sqlite.Store {
	t.Helper()
	store := sqlitetest.MustOpen(t)
	if err := store.UpsertProject(context.Background(), domain.ProjectRecord{
		ID: string(ladoRoutineTestProject), Path: t.TempDir(), RegisteredAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	return store
}

func ladoRoutineTestLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// resetLadoRoutine puts the process-wide routine wiring back after the test.
func resetLadoRoutine(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		ladoroutine.SetSink(nil)
		ladoroutine.SetDaemonPort(0)
	})
}

func ladoRoutineRecords(t *testing.T, store *sqlite.Store) []domain.LadoAutoApproval {
	t.Helper()
	records, err := store.ListLadoAutoApprovals(context.Background(), ladoRoutineTestProject, "", 10)
	if err != nil {
		t.Fatalf("list auto-approvals: %v", err)
	}
	return records
}

func TestWireLadoRoutineRecordsApprovals(t *testing.T) {
	resetLadoRoutine(t)
	store := ladoRoutineTestStore(t)
	wireLadoRoutine(store, 3111)

	ladoroutine.Record(context.Background(), domain.LadoAutoApproval{
		ProjectID: ladoRoutineTestProject, SessionID: "mer-1", Harness: domain.HarnessCodex,
		Category: domain.LadoRoutineAOSelf, Command: "ao report --checkpoint --note x", Cwd: "/w",
	})

	got := ladoRoutineRecords(t, store)
	if len(got) != 1 || got[0].Command != "ao report --checkpoint --note x" || got[0].SessionID != "mer-1" {
		t.Fatalf("records = %+v, want the one approval", got)
	}
}

func TestWireLadoRoutineAsksForTheDaemonPort(t *testing.T) {
	resetLadoRoutine(t)
	asks := func(url string) bool {
		return !ladoroutine.Decide(ladoroutine.Input{Command: "ao lado browser open " + url, Worktree: t.TempDir()}).Allow
	}

	wireLadoRoutine(ladoRoutineTestStore(t), 3111)
	if !asks("http://127.0.0.1:3111") {
		t.Error("opening the configured daemon port did not ask")
	}
	if asks("http://127.0.0.1:5199") {
		t.Error("opening another local port asked")
	}

	// A foreign process held the configured port, so the server bound another.
	setLadoRoutineBoundPort(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 45001})
	if !asks("http://127.0.0.1:45001/api/v1/projects") {
		t.Error("opening the port the daemon bound did not ask")
	}
}

// ladoRoutineSourceSpy keeps the source the wiring gave it.
type ladoRoutineSourceSpy struct {
	source sessionmanager.LadoRoutineSettingsSource
}

func (s *ladoRoutineSourceSpy) SetLadoRoutineSettings(src sessionmanager.LadoRoutineSettingsSource) {
	s.source = src
}

func TestWireLadoRoutineSettingsReadsTheStore(t *testing.T) {
	ctx := context.Background()
	store := ladoRoutineTestStore(t)
	current, err := store.GetLadoRoutineSettings(ctx, ladoRoutineTestProject)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.PutLadoRoutineSettings(ctx, ladoRoutineTestProject, domain.LadoRoutineSettings{Disabled: true},
		current.SHA256(), nil, domain.LadoAuditEvent{Actor: "developer", At: time.Now().UTC()}); err != nil {
		t.Fatalf("turn the list off: %v", err)
	}

	spy := &ladoRoutineSourceSpy{}
	wireLadoRoutineSettings(spy, store, ladoRoutineTestLog())
	if spy.source == nil {
		t.Fatal("the session manager got no settings source")
	}
	got, err := spy.source(ctx, ladoRoutineTestProject)
	if err != nil || !got.Disabled {
		t.Fatalf("source = %+v, %v; want the stored settings", got, err)
	}

	// The daemon's real session manager takes the source.
	manager := sessionmanager.New(sessionmanager.Deps{Store: store, DataDir: t.TempDir()})
	wireLadoRoutineSettings(manager, store, ladoRoutineTestLog())
	if reflect.ValueOf(manager).Elem().FieldByName("ladoRoutineEnv").IsNil() {
		t.Fatal("*sessionmanager.Manager did not keep the settings source")
	}

	var logged bytes.Buffer
	wireLadoRoutineSettings(struct{}{}, store, slog.New(slog.NewTextHandler(&logged, nil)))
	if !strings.Contains(logged.String(), "level=ERROR") {
		t.Fatalf("a session manager without the setter logged %q, want an error", logged.String())
	}
}

func TestLadoRoutinePruneDeletesOldRecordsAndStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := ladoRoutineTestStore(t)
	now := time.Now().UTC()
	for command, at := range map[string]time.Time{
		"old":    now.Add(-domain.LadoAutoApprovalRetention - time.Hour),
		"recent": now.Add(-domain.LadoAutoApprovalRetention + time.Hour),
	} {
		if err := store.RecordLadoAutoApproval(ctx, domain.LadoAutoApproval{
			ProjectID: ladoRoutineTestProject, SessionID: "mer-1", Category: domain.LadoRoutineRead, Command: command, CreatedAt: at,
		}); err != nil {
			t.Fatal(err)
		}
	}

	done := startLadoRoutinePrune(ctx, store, time.Hour, func() time.Time { return now }, ladoRoutineTestLog())
	deadline := time.Now().Add(10 * time.Second)
	for len(ladoRoutineRecords(t, store)) != 1 {
		if time.Now().After(deadline) {
			t.Fatalf("records = %+v, want the recent one alone", ladoRoutineRecords(t, store))
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := ladoRoutineRecords(t, store)[0].Command; got != "recent" {
		t.Fatalf("the prune kept %q, want recent", got)
	}

	select {
	case <-done:
		t.Fatal("the prune loop stopped before its context ended")
	default:
	}
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the prune loop did not stop with its context")
	}
}

func TestLadoRoutineRoutesAreServed(t *testing.T) {
	store := ladoRoutineTestStore(t)
	server := httptest.NewServer(httpd.NewRouterWithControl(config.Config{}, ladoRoutineTestLog(), nil,
		httpd.APIDeps{LadoRoutine: store}, httpd.ControlDeps{}))
	defer server.Close()

	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodGet, "routine", "", http.StatusOK},
		{http.MethodPut, "routine", `{"disabled":true,"extraCommands":[],"baseSha256":"` + strings.Repeat("0", 64) + `"}`, http.StatusConflict},
		{http.MethodGet, "auto-approvals", "", http.StatusOK},
	} {
		req, err := http.NewRequestWithContext(context.Background(), tc.method,
			server.URL+"/api/v1/lado/projects/"+string(ladoRoutineTestProject)+"/"+tc.path, strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		if tc.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != tc.want {
			t.Errorf("%s %s = %d %s, want %d", tc.method, tc.path, res.StatusCode, body, tc.want)
		}
	}
}
