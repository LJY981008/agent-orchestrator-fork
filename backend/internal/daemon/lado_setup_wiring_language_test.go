package daemon

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/procmem"
	reviewcore "github.com/aoagents/agent-orchestrator/backend/internal/review"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/ladoblob"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// The setup's source of standing instructions and its reviewer section read
// the response language (#116) from the state folder, the parent of
// running.json: the desktop's choice in lado/desktop.json, else the app's
// locale in ui-settings.json. A change reaches the next build of the
// instructions without rewiring.
func TestLadoSetupWiringAddsTheResponseLanguage(t *testing.T) {
	ctx := context.Background()
	state := t.TempDir()
	cfg := config.Config{DataDir: t.TempDir(), StateDir: t.TempDir(), RunFilePath: filepath.Join(state, "running.json")}
	store := sqlitetest.MustOpen(t)
	at := time.Now().UTC().Truncate(time.Second)
	if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: "mer", Path: t.TempDir(), RegisteredAt: at}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	writeLadoFile(t, filepath.Join(state, "ui-settings.json"), `{"locale":"ja"}`)
	sessions := &ladoSetupSink{}
	var reviewerSection reviewcore.LadoSystemSection
	home := t.TempDir()
	wireLadoSetup(cfg, store, ladoblob.New(cfg.StateDir), ladoSetupDeps{
		folders:   ladoToolFolders{claudeDir: filepath.Join(home, ".claude"), claudeJSON: filepath.Join(home, ".claude.json"), codexHome: filepath.Join(home, ".codex")},
		sessions:  sessions,
		processes: func(context.Context) ([]procmem.Process, error) { return nil, nil },
		reviewers: func(section reviewcore.LadoSystemSection) { reviewerSection = section },
	}, slog.New(slog.DiscardHandler))
	if sessions.prompt == nil || reviewerSection == nil {
		t.Fatalf("prompt set %v, reviewer section set %v", sessions.prompt != nil, reviewerSection != nil)
	}
	orchestrator, err := store.CreateSession(ctx, domain.SessionRecord{ProjectID: "mer", Kind: domain.KindOrchestrator, Harness: domain.HarnessClaudeCode, CreatedAt: at, UpdatedAt: at})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	worker, err := store.CreateSession(ctx, domain.SessionRecord{ProjectID: "mer", Kind: domain.KindWorker, Harness: domain.HarnessCodex, CreatedAt: at, UpdatedAt: at})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	check := func(lang domain.LadoResponseLanguage) {
		t.Helper()
		want := ladotask.ResponseLanguageSection(lang)
		for _, c := range []struct {
			id      domain.SessionID
			kind    domain.SessionKind
			harness domain.AgentHarness
		}{{orchestrator.ID, domain.KindOrchestrator, domain.HarnessClaudeCode}, {worker.ID, domain.KindWorker, domain.HarnessCodex}} {
			section, err := sessions.prompt(ctx, c.kind, "mer", c.id, c.harness)
			if err != nil || !strings.HasSuffix(section.Text, want) {
				t.Fatalf("%s %s standing section = %q, %v; want it to end with the %s section", c.kind, c.harness, section.Text, err, lang)
			}
		}
		if section, err := reviewerSection(ctx, worker.ID, domain.HarnessCodex); err != nil || !strings.HasSuffix(section, want) {
			t.Fatalf("reviewer section = %q, %v; want it to end with the %s section", section, err, lang)
		}
	}
	// The app's locale, then the developer's choice over it, then the
	// choice cleared: the app's locale again.
	check(domain.LadoResponseLanguageJapanese)
	writeLadoFile(t, filepath.Join(state, "lado", "desktop.json"), `{"keepRunning":true,"responseLanguage":"en"}`)
	check(domain.LadoResponseLanguageEnglish)
	writeLadoFile(t, filepath.Join(state, "lado", "desktop.json"), `{"keepRunning":true}`)
	check(domain.LadoResponseLanguageJapanese)
}

// Without a run file the language section names the default, Korean, and
// reads no file.
func TestLadoResponseLanguageWithoutRunFile(t *testing.T) {
	file := ladoResponseLanguage(config.Config{StateDir: t.TempDir()}, slog.New(slog.DiscardHandler))
	if file.StateDir != "" {
		t.Fatalf("StateDir = %q, want none without a run file", file.StateDir)
	}
	if got := file.ResponseLanguage(context.Background()); got != domain.LadoResponseLanguageKorean {
		t.Fatalf("ResponseLanguage = %q, want ko", got)
	}
	state := t.TempDir()
	if got := ladoResponseLanguage(config.Config{RunFilePath: filepath.Join(state, "running.json")}, nil).StateDir; got != state {
		t.Fatalf("StateDir = %q, want the run file's folder %q", got, state)
	}
}

type fixedLadoLanguage domain.LadoResponseLanguage

func (l fixedLadoLanguage) ResponseLanguage(context.Context) domain.LadoResponseLanguage {
	return domain.LadoResponseLanguage(l)
}

// A reviewer gets the response language section after the setup's section,
// alone when the setup has none, and alone when the setup fails: a reviewer
// never starts without the language rule.
func TestLadoReviewerSectionKeepsTheLanguage(t *testing.T) {
	ctx := context.Background()
	lang := ladotask.ResponseLanguageSection(domain.LadoResponseLanguageGerman)
	for _, c := range []struct {
		name    string
		section reviewcore.LadoSystemSection
		want    string
	}{
		{"instructions", func(context.Context, domain.SessionID, domain.AgentHarness) (string, error) {
			return "## User instructions (managed by LADO)\n\nBe brief.\n", nil
		}, "## User instructions (managed by LADO)\n\nBe brief.\n\n" + lang},
		{"empty", func(context.Context, domain.SessionID, domain.AgentHarness) (string, error) { return " \n", nil }, lang},
		{"error", func(context.Context, domain.SessionID, domain.AgentHarness) (string, error) {
			return "partial", errors.New("the store is closed")
		}, lang},
	} {
		got, err := ladoReviewerSection(c.section, nil, fixedLadoLanguage(domain.LadoResponseLanguageGerman), slog.New(slog.DiscardHandler))(ctx, "w-1", domain.HarnessClaudeCode)
		if err != nil || got != c.want {
			t.Fatalf("%s: section = %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}
