package daemon

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/procmem"
	reviewcore "github.com/aoagents/agent-orchestrator/backend/internal/review"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladobrowser"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/ladoblob"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// Both places that install LADO's standing instructions, wireLadoGate and
// the setup's, which replaces it, give a single execution worker the browser
// section with the skill under the daemon's data folder, and a plan worker
// none (issue #189). wireLado, which knows no data folder, gives none.
func TestWireLadoGivesBothPromptSourcesTheBrowserSection(t *testing.T) {
	ctx := context.Background()
	cfg := config.Config{DataDir: t.TempDir(), StateDir: t.TempDir()}
	store := sqlitetest.MustOpen(t)
	at := time.Now().UTC().Truncate(time.Second)
	if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: "mer", Path: t.TempDir(), RegisteredAt: at}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if _, err := store.SetLadoMode(ctx, "mer", true, at); err != nil {
		t.Fatalf("turn LADO mode on: %v", err)
	}
	worker := func(clientRequestID string) domain.SessionID {
		t.Helper()
		rec, err := store.CreateSession(ctx, domain.SessionRecord{
			ProjectID: "mer", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode,
			ClientRequestID: clientRequestID, ClientRequestHash: domain.LadoPlanWorkerHash(clientRequestID),
			CreatedAt: at, UpdatedAt: at,
		})
		if err != nil {
			t.Fatalf("CreateSession(%s): %v", clientRequestID, err)
		}
		return rec.ID
	}
	single := worker("lado:lado-queue-1/1")
	designer := worker(domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleDesigner, 1))
	skill := filepath.Join(cfg.DataDir, "lado", "skills", "lado-browser", "SKILL.md")
	log := slog.New(slog.DiscardHandler)

	check := func(source string, prompt func(domain.SessionID) (domain.LadoStandingSection, error), wantOn bool) {
		t.Helper()
		section, err := prompt(single)
		if err != nil {
			t.Fatalf("%s: single worker's standing section: %v", source, err)
		}
		has := strings.Contains(section.Text, "## Browser (LADO)") && strings.Contains(section.Text, skill)
		if has != wantOn {
			t.Fatalf("%s: single worker's browser section with %s present = %v, want %v:\n%s", source, skill, has, wantOn, section.Text)
		}
		section, err = prompt(designer)
		if err != nil {
			t.Fatalf("%s: plan worker's standing section: %v", source, err)
		}
		if strings.Contains(section.Text, "## Browser (LADO)") || strings.Contains(section.Text, "ao lado browser") {
			t.Fatalf("%s: plan worker got the browser section:\n%s", source, section.Text)
		}
	}

	gated := &ladoGateSink{}
	wireLadoGate(store, gated, &ladoGateSink{}, nil, cfg.DataDir, log)
	check("wireLadoGate", func(id domain.SessionID) (domain.LadoStandingSection, error) {
		return gated.prompt(ctx, domain.KindWorker, "mer", id, domain.HarnessClaudeCode)
	}, true)

	bare := &ladoGateSink{}
	wireLado(store, bare, &ladoGateSink{}, nil, log)
	check("wireLado", func(id domain.SessionID) (domain.LadoStandingSection, error) {
		return bare.prompt(ctx, domain.KindWorker, "mer", id, domain.HarnessClaudeCode)
	}, false)

	setupSessions := &ladoSetupSink{}
	home := t.TempDir()
	wireLadoSetup(cfg, store, ladoblob.New(cfg.StateDir), ladoSetupDeps{
		folders:   ladoToolFolders{claudeDir: filepath.Join(home, ".claude"), claudeJSON: filepath.Join(home, ".claude.json"), codexHome: filepath.Join(home, ".codex")},
		sessions:  setupSessions,
		processes: func(context.Context) ([]procmem.Process, error) { return nil, nil },
		reviewers: func(reviewcore.LadoSystemSection) {},
	}, log)
	if setupSessions.prompt == nil {
		t.Fatal("wireLadoSetup installed no LADO prompt section")
	}
	check("wireLadoSetup", func(id domain.SessionID) (domain.LadoStandingSection, error) {
		return setupSessions.prompt(ctx, domain.KindWorker, "mer", id, domain.HarnessClaudeCode)
	}, true)
}

// browserHookSessions is a session manager fake that also takes the browser
// role settings (issue #193).
type browserHookSessions struct {
	ladoGateSink
	settings sessionmanager.LadoBrowserSettings
}

func (s *browserHookSessions) SetLadoBrowserSettings(settings sessionmanager.LadoBrowserSettings) {
	s.settings = settings
}

// The session manager has the hook wireLadoBrowserSettings looks for.
var _ ladoBrowserSessions = (*sessionmanager.Manager)(nil)

// wireLadoGate installs the project settings as the source of the browser
// roles, and the standing instructions follow the same settings (issue #193).
// Session doubles without the hook still wire (the test above).
func TestWireLadoInstallsTheBrowserRoleSettings(t *testing.T) {
	ctx := context.Background()
	store := sqlitetest.MustOpen(t)
	at := time.Now().UTC().Truncate(time.Second)
	if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: "mer", Path: t.TempDir(), RegisteredAt: at}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	const crid = "lado:lado-queue-1/1"
	rec, err := store.CreateSession(ctx, domain.SessionRecord{
		ProjectID: "mer", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode,
		ClientRequestID: crid, ClientRequestHash: domain.LadoPlanWorkerHash(crid), CreatedAt: at, UpdatedAt: at,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	sessions := &browserHookSessions{}
	wireLadoGate(store, sessions, &ladoGateSink{}, nil, t.TempDir(), slog.New(slog.DiscardHandler))
	if sessions.gate == nil || sessions.settings == nil {
		t.Fatalf("gate installed = %v, browser settings installed = %v; want both", sessions.gate != nil, sessions.settings != nil)
	}
	check := func(want bool) {
		t.Helper()
		settings, err := sessions.settings.LadoProjectSettings(ctx, "mer")
		if err != nil || settings.BrowserRoles.Single() != want {
			t.Fatalf("single role through the installed source = %v, %v; want %v", settings.BrowserRoles.Single(), err, want)
		}
		section, err := sessions.prompt(ctx, domain.KindWorker, "mer", rec.ID, domain.HarnessClaudeCode)
		if err != nil || strings.Contains(section.Text, "## Browser (LADO)") != want {
			t.Fatalf("browser section present, want %v (err %v):\n%s", want, err, section.Text)
		}
	}
	check(true)
	proof := domain.LadoPresenceProof{Nonce: "nonce-1", Action: domain.LadoPresenceBrowserRoles, SubjectID: "mer", UsedAt: at}
	event := domain.LadoAuditEvent{Actor: "human", Action: "project.browser_roles_changed", SubjectKind: "project", SubjectID: "mer", Payload: []byte("{}"), At: at}
	if err := store.SetLadoProjectBrowserRoles(ctx, "mer", domain.NewLadoBrowserRoles(false, true, true), proof, event); err != nil {
		t.Fatalf("turn single off: %v", err)
	}
	check(false)
}

// startLadoBrowser writes the skill the browser section points at before it
// returns, sweeps right away, and closes its channel once ctx ends.
func TestStartLadoBrowserWritesTheSkillAndStopsWithCtx(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir()}
	store := sqlitetest.MustOpen(t)
	// A browser folder of a session AO no longer knows, last used an hour
	// ago; nothing runs in it.
	ended := domain.LadoBrowserSessionDir(cfg.DataDir, "gone-1")
	if err := os.MkdirAll(ended, 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(ended, old, old); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := startLadoBrowser(ctx, cfg, store, slog.New(slog.DiscardHandler))

	got, err := os.ReadFile(domain.LadoBrowserSkillPath(cfg.DataDir))
	if err != nil {
		t.Fatalf("read the installed skill: %v", err)
	}
	if !bytes.Equal(got, ladobrowser.Skill()) {
		t.Fatal("the installed skill differs from the built-in one")
	}
	if runtime.GOOS == "linux" {
		// Only Linux can tell that no process uses the folder.
		deadline := time.Now().Add(10 * time.Second)
		for {
			if _, err := os.Stat(ended); os.IsNotExist(err) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the first sweep did not remove the ended session's browser folder")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("startLadoBrowser's channel did not close after ctx ended")
	}
}
