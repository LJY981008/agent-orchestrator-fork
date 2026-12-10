package sessionmanager

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// newRecheckManager is a manager whose LADO source answers with the section
// in *section.
func newRecheckManager(t *testing.T, dataDir string, section *domain.LadoStandingSection, sourceErr *error) *Manager {
	t.Helper()
	st := newFakeStore()
	lookPath := func(string) (string, error) { return "/bin/true", nil }
	m := New(Deps{Runtime: &fakeRuntime{}, Agents: singleAgent{agent: &recordingAgent{}}, Workspace: &fakeWorkspace{}, Store: st, Messenger: &fakeMessenger{}, Lifecycle: &fakeLCM{store: st}, LookPath: lookPath, DataDir: dataDir})
	m.SetLadoPrompt(func(context.Context, domain.SessionKind, domain.ProjectID, domain.SessionID, domain.AgentHarness) (domain.LadoStandingSection, error) {
		if sourceErr != nil && *sourceErr != nil {
			return domain.LadoStandingSection{}, *sourceErr
		}
		return *section, nil
	})
	return m
}

func readRecheck(t *testing.T, path string) (string, bool) {
	t.Helper()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data), true
}

// leftoverTemps lists temporary recheck files left in dir.
func leftoverTemps(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read dir: %v", err)
	}
	var temps []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			temps = append(temps, e.Name())
		}
	}
	return temps
}

// A section with a recheck block writes it to the session's prompt folder,
// a later block replaces it, and an empty block removes it; the section
// comes back as the source gave it each time.
func TestLadoRecheckFileFollowsTheSection(t *testing.T) {
	dataDir := t.TempDir()
	section := domain.LadoStandingSection{Text: ladoWorkerSection, Recheck: "## LADO recheck\n\nReply in Korean."}
	m := newRecheckManager(t, dataDir, &section, nil)
	path := domain.LadoRecheckPath(dataDir, "mer-2")
	if want := filepath.Join(dataDir, "prompts", "mer-2", "lado-recheck.md"); path != want {
		t.Fatalf("path %q, want %q", path, want)
	}

	got, err := m.ladoPromptSection(context.Background(), domain.KindWorker, "mer", "mer-2")
	if err != nil || got != section {
		t.Fatalf("section %+v, %v; want %+v", got, err, section)
	}
	if body, ok := readRecheck(t, path); !ok || body != section.Recheck {
		t.Fatalf("file %q (exists %v), want %q", body, ok, section.Recheck)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("file mode %o, want 600", mode)
		}
		dirInfo, err := os.Stat(filepath.Dir(path))
		if err != nil {
			t.Fatal(err)
		}
		if mode := dirInfo.Mode().Perm(); mode != 0o700 {
			t.Fatalf("folder mode %o, want 700", mode)
		}
	}

	section.Recheck = "## LADO recheck\n\nReply in English."
	if _, err := m.ladoPromptSection(context.Background(), domain.KindWorker, "mer", "mer-2"); err != nil {
		t.Fatal(err)
	}
	if body, _ := readRecheck(t, path); body != section.Recheck {
		t.Fatalf("file %q after the overwrite, want %q", body, section.Recheck)
	}

	// The system prompt build goes through the same path.
	section.Recheck = "## LADO recheck\n\nRebuilt."
	if _, err := m.buildSystemPrompt(context.Background(), domain.KindWorker, "mer", "mer-2", "", false); err != nil {
		t.Fatalf("buildSystemPrompt: %v", err)
	}
	if body, _ := readRecheck(t, path); body != section.Recheck {
		t.Fatalf("file %q after a prompt build, want %q", body, section.Recheck)
	}

	section.Recheck = ""
	got, err = m.ladoPromptSection(context.Background(), domain.KindWorker, "mer", "mer-2")
	if err != nil || got != section {
		t.Fatalf("section %+v, %v; want %+v", got, err, section)
	}
	if _, ok := readRecheck(t, path); ok {
		t.Fatal("an empty block must remove the file")
	}
	// Removing a file that is not there is no failure.
	if _, err := m.ladoPromptSection(context.Background(), domain.KindWorker, "mer", "mer-2"); err != nil {
		t.Fatal(err)
	}
	if temps := leftoverTemps(t, filepath.Dir(path)); len(temps) != 0 {
		t.Fatalf("temporary files left: %v", temps)
	}
}

// A source error leaves the file as it was and fails the build as before.
func TestLadoRecheckKeptWhenTheSourceFails(t *testing.T) {
	dataDir := t.TempDir()
	section := domain.LadoStandingSection{Text: ladoWorkerSection, Recheck: "block"}
	var sourceErr error
	m := newRecheckManager(t, dataDir, &section, &sourceErr)
	if _, err := m.ladoPromptSection(context.Background(), domain.KindWorker, "mer", "mer-2"); err != nil {
		t.Fatal(err)
	}
	sourceErr = errors.New("settings unreadable")
	if _, err := m.ladoPromptSection(context.Background(), domain.KindWorker, "mer", "mer-2"); err == nil {
		t.Fatal("a source error must still fail")
	}
	if body, _ := readRecheck(t, domain.LadoRecheckPath(dataDir, "mer-2")); body != "block" {
		t.Fatalf("file %q, want the old block", body)
	}
}

// Without a data dir no file is written and the section still comes back.
func TestLadoRecheckWithoutADataDir(t *testing.T) {
	section := domain.LadoStandingSection{Text: ladoWorkerSection, Recheck: "block"}
	m := newRecheckManager(t, "", &section, nil)
	got, err := m.ladoPromptSection(context.Background(), domain.KindWorker, "mer", "mer-2")
	if err != nil || got != section {
		t.Fatalf("section %+v, %v; want %+v", got, err, section)
	}
	if path := domain.LadoRecheckPath("", "mer-2"); path != "" {
		t.Fatalf("path %q without a data dir", path)
	}
}

// A folder that cannot be made does not fail the spawn: the section comes
// back whole.
func TestLadoRecheckWriteFailureKeepsTheSection(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	if err := os.WriteFile(dataDir, []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	section := domain.LadoStandingSection{Text: ladoWorkerSection, Recheck: "block", ReplacesOrchestratorRole: true}
	m := newRecheckManager(t, dataDir, &section, nil)
	got, err := m.ladoPromptSection(context.Background(), domain.KindOrchestrator, "mer", "mer-1")
	if err != nil || got != section {
		t.Fatalf("section %+v, %v; want %+v", got, err, section)
	}
	section.Recheck = ""
	if _, err := m.ladoPromptSection(context.Background(), domain.KindOrchestrator, "mer", "mer-1"); err != nil {
		t.Fatalf("a removal that cannot reach the folder must not fail: %v", err)
	}
}

// A rename that fails once is tried again; one that keeps failing (a file
// the hook holds open on Windows) leaves the old block and no temporary
// file.
func TestLadoRecheckRenameRetry(t *testing.T) {
	dataDir := t.TempDir()
	section := domain.LadoStandingSection{Text: ladoWorkerSection, Recheck: "old"}
	m := newRecheckManager(t, dataDir, &section, nil)
	path := domain.LadoRecheckPath(dataDir, "mer-2")
	if _, err := m.ladoPromptSection(context.Background(), domain.KindWorker, "mer", "mer-2"); err != nil {
		t.Fatal(err)
	}

	savedRename, savedWait := ladoRecheckRename, ladoRecheckRenameRetry
	t.Cleanup(func() { ladoRecheckRename, ladoRecheckRenameRetry = savedRename, savedWait })
	ladoRecheckRenameRetry = 0
	failures := 1
	calls := 0
	ladoRecheckRename = func(from, to string) error {
		calls++
		if failures > 0 {
			failures--
			return errors.New("sharing violation")
		}
		return os.Rename(from, to)
	}
	section.Recheck = "retried"
	got, err := m.ladoPromptSection(context.Background(), domain.KindWorker, "mer", "mer-2")
	if err != nil || got != section {
		t.Fatalf("section %+v, %v", got, err)
	}
	if body, _ := readRecheck(t, path); body != "retried" || calls != 2 {
		t.Fatalf("file %q after %d renames, want the retried block after 2", body, calls)
	}

	failures, calls = 2, 0
	section.Recheck = "lost"
	got, err = m.ladoPromptSection(context.Background(), domain.KindWorker, "mer", "mer-2")
	if err != nil || got != section {
		t.Fatalf("section %+v, %v", got, err)
	}
	if body, _ := readRecheck(t, path); body != "retried" || calls != 2 {
		t.Fatalf("file %q after %d renames, want the old block after 2", body, calls)
	}
	if temps := leftoverTemps(t, filepath.Dir(path)); len(temps) != 0 {
		t.Fatalf("temporary files left: %v", temps)
	}
}
