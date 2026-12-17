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
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// #106: the boundary review's section goes after the setup's and before the
// response language; one that fails or is empty is left out, and the
// language section always comes.
func TestLadoReviewerSectionAddsTheBoundary(t *testing.T) {
	ctx := context.Background()
	lang := ladotask.ResponseLanguageSection(domain.LadoResponseLanguageKorean)
	setup := func(context.Context, domain.SessionID, domain.AgentHarness) (string, error) { return "## Setup\n", nil }
	failingSetup := func(context.Context, domain.SessionID, domain.AgentHarness) (string, error) {
		return "", errors.New("closed")
	}
	for _, c := range []struct {
		name     string
		section  reviewcore.LadoSystemSection
		boundary func(context.Context, domain.SessionID) (string, error)
		want     string
	}{
		{"both", setup, func(_ context.Context, worker domain.SessionID) (string, error) {
			return "## Boundary review of " + string(worker) + "\n", nil
		}, "## Setup\n\n## Boundary review of w-1\n\n" + lang},
		{"no boundary", setup, func(context.Context, domain.SessionID) (string, error) { return "", nil }, "## Setup\n\n" + lang},
		{"a failing boundary", setup, func(context.Context, domain.SessionID) (string, error) {
			return "partial", errors.New("the store is closed")
		}, "## Setup\n\n" + lang},
		{"a failing setup", failingSetup, func(context.Context, domain.SessionID) (string, error) { return "## Boundary\n", nil }, "## Boundary\n\n" + lang},
	} {
		got, err := ladoReviewerSection(c.section, c.boundary, fixedLadoLanguage(domain.LadoResponseLanguageKorean), slog.New(slog.DiscardHandler))(ctx, "w-1", domain.HarnessClaudeCode)
		if err != nil || got != c.want {
			t.Fatalf("%s: section = %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}

// #106: wireLadoSetup gives the reviewer of a parts run's integration worker
// the boundary review's section from the store, and the reviewer of a
// single worker none.
func TestLadoSetupWiringAddsTheBoundarySection(t *testing.T) {
	ctx := context.Background()
	at := time.Now().UTC().Truncate(time.Second)
	reviewerOf := func(t *testing.T, store *sqlite.Store) reviewcore.LadoSystemSection {
		t.Helper()
		var section reviewcore.LadoSystemSection
		home := t.TempDir()
		cfg := config.Config{DataDir: t.TempDir(), StateDir: t.TempDir()}
		wireLadoSetup(cfg, store, ladoblob.New(cfg.StateDir), ladoSetupDeps{
			folders:   ladoToolFolders{claudeDir: filepath.Join(home, ".claude"), claudeJSON: filepath.Join(home, ".claude.json"), codexHome: filepath.Join(home, ".codex")},
			sessions:  &ladoSetupSink{},
			processes: func(context.Context) ([]procmem.Process, error) { return nil, nil },
			reviewers: func(s reviewcore.LadoSystemSection) { section = s },
		}, slog.New(slog.DiscardHandler))
		if section == nil {
			t.Fatal("no reviewer section installed")
		}
		return section
	}
	lang := ladotask.ResponseLanguageSection(domain.LadoResponseLanguageKorean)

	t.Run("integration", func(t *testing.T) {
		store := sqlitetest.MustOpen(t)
		worker := seedLadoConflictWorker(t, store, "integration", domain.HarnessClaudeCode, domain.ActivityActive, at)
		start, tip := strings.Repeat("a", 40), strings.Repeat("b", 40)
		if err := store.CreateLadoPartReview(ctx, domain.LadoPartReview{
			ID: "lado-part-review-1", QueueEntryID: "lado-queue-1", TaskID: "lado-task-1", PartID: "a", Round: 1, Attempt: 1,
			State: domain.LadoPartReviewApproved, Ranges: []domain.LadoPartReviewRange{{BaseSHA: start, HeadSHA: tip}},
			PartDoneAt: at, StartedAt: at, SubmittedAt: at,
		}, nil); err != nil {
			t.Fatalf("CreateLadoPartReview: %v", err)
		}
		got, err := reviewerOf(t, store)(ctx, worker, domain.HarnessClaudeCode)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"## Boundary review (LADO parts run)", "- `a`: approved in round 1. Approved, do not read again: `" + start + ".." + tip + "`."} {
			if !strings.Contains(got, want) {
				t.Errorf("section lacks %q:\n%s", want, got)
			}
		}
		if !strings.HasSuffix(got, "\n\n"+lang) {
			t.Errorf("section does not end with the language section:\n%s", got)
		}
	})
	t.Run("single worker", func(t *testing.T) {
		store := sqlitetest.MustOpen(t)
		worker := seedLadoConflictWorker(t, store, "single", domain.HarnessClaudeCode, domain.ActivityActive, at)
		got, err := reviewerOf(t, store)(ctx, worker, domain.HarnessClaudeCode)
		if err != nil || got != lang {
			t.Fatalf("section = %q, %v; want only the language section", got, err)
		}
	})
}
