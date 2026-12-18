package ladobrowser

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPrepareCreatesTheSessionFolder(t *testing.T) {
	plan, err := LaunchPlan(shortTempDir(t), "session-1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := Prepare(plan); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{".playwright", "d", "s", "t", "out", "r"} {
		info, err := os.Stat(filepath.Join(plan.Dir, sub))
		if err != nil || !info.IsDir() {
			t.Fatalf("%s: %v", sub, err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(plan.Dir, ".playwright"))
	if err != nil || len(entries) != 0 {
		t.Fatalf(".playwright holds %v (%v), want nothing", entries, err)
	}
	got, err := os.ReadFile(filepath.Join(plan.Dir, "session"))
	if err != nil || string(got) != "session-1\n" {
		t.Fatalf("session file = %q (%v)", got, err)
	}
	// The global config's folder stays absent.
	if _, err := os.Stat(filepath.Join(plan.Dir, "g")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("g exists: %v", err)
	}
	// A second Prepare succeeds on the same folder.
	if err := Prepare(plan); err != nil {
		t.Fatal(err)
	}
}

func TestPrepareRefusesAConfigFile(t *testing.T) {
	plan, err := LaunchPlan(shortTempDir(t), "session-1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(plan.Dir, ".playwright"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(plan.Dir, ".playwright", "cli.config.json")
	if err := os.WriteFile(cfg, []byte(`{"browser":{"userDataDir":"/home/someone/.config/google-chrome"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Prepare(plan); !errors.Is(err, ErrConfigPresent) {
		t.Fatalf("Prepare = %v, want ErrConfigPresent", err)
	}
}

func TestPrepareReportsAReadOnlyFolderAsSandboxed(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	data := shortTempDir(t)
	root := filepath.Join(data, "lado", "browser")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o700) })
	plan, err := LaunchPlan(data, "session-1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := Prepare(plan); !errors.Is(err, ErrSandboxed) {
		t.Fatalf("Prepare = %v, want ErrSandboxed", err)
	}
}

func TestPrepareReadsCodexSandboxMarks(t *testing.T) {
	for _, mark := range []string{"CODEX_SANDBOX_NETWORK_DISABLED=1", "CODEX_SANDBOX=seatbelt"} {
		data := shortTempDir(t)
		plan, err := LaunchPlan(data, "session-1", []string{"PATH=/usr/bin", mark})
		if err != nil {
			t.Fatal(err)
		}
		if err := Prepare(plan); !errors.Is(err, ErrSandboxed) {
			t.Fatalf("%s: Prepare = %v, want ErrSandboxed", mark, err)
		}
		if _, err := os.Stat(plan.Dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s: Prepare created the folder", mark)
		}
	}
	plan, err := LaunchPlan(shortTempDir(t), "session-1", []string{"CODEX_SANDBOX_NETWORK_DISABLED=0", "CODEX_SANDBOX="})
	if err != nil {
		t.Fatal(err)
	}
	if err := Prepare(plan); err != nil {
		t.Fatalf("unset marks: %v", err)
	}
}
