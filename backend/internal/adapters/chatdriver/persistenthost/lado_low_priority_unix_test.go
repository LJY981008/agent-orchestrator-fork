//go:build !windows

package persistenthost

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladopriority"
)

const ladoPriorityOutEnv = "AO_TEST_LADO_PRIORITY_OUT"

// TestLadoPriorityProviderHelper is not a test: it is the provider a lowered
// host starts. It writes its nice and whether it saw the mark, then waits for
// the host to close its input.
func TestLadoPriorityProviderHelper(t *testing.T) {
	out := os.Getenv(ladoPriorityOutEnv)
	if out == "" {
		return
	}
	raw, err := unix.Getpriority(unix.PRIO_PROCESS, 0)
	nice := "error"
	if err == nil {
		nice = strconv.Itoa(niceFromRaw(raw))
	}
	_, marked := os.LookupEnv(domain.LadoLowPriorityEnv)
	_ = os.WriteFile(out+".tmp", []byte(nice+" "+strconv.FormatBool(marked)), 0o600)
	_ = os.Rename(out+".tmp", out)
	buf := make([]byte, 512)
	for {
		if _, err := os.Stdin.Read(buf); err != nil {
			os.Exit(0)
		}
	}
}

// TestMarkedHostLowersTheProviderAndLogsIt starts a real host process with
// the mark: the provider runs at the lower nice without the mark, and the
// session's adapter.log says what the host did.
func TestMarkedHostLowersTheProviderAndLogsIt(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dir, work := t.TempDir(), t.TempDir()
	out := filepath.Join(t.TempDir(), "provider")
	tr, err := ConnectOrStart(ctx, Config{
		SessionID: "lado-worker", DataDir: dir, Workdir: work,
		Env: append(os.Environ(), ladoPriorityOutEnv+"="+out,
			domain.LadoLowPriorityEnv+"="+domain.LadoLowPriorityOn),
		Argv: []string{os.Args[0], "-test.run=^TestLadoPriorityProviderHelper$"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tr.Stdin.Close(); _ = Shutdown(context.Background(), dir, "lado-worker") })

	var report string
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if data, err := os.ReadFile(out); err == nil {
			report = string(data)
			break
		}
	}
	nice, marked, _ := strings.Cut(report, " ")
	if got, err := strconv.Atoi(nice); err != nil || got < ladopriority.Nice || marked != "false" {
		t.Fatalf("provider reported %q, want nice >= %d without the mark", report, ladopriority.Nice)
	}
	log, err := os.ReadFile(filepath.Join(dir, "chat-hosts", "lado-worker", adapterLogName))
	if err != nil || !strings.Contains(string(log), "chat-host: lado low priority: nice") {
		t.Fatalf("adapter.log = %q, %v; want the priority note", log, err)
	}
	if os.Getenv(domain.LadoLowPriorityEnv) != "" {
		t.Fatal("the test process gained the mark")
	}
}

// niceFromRaw converts Linux's getpriority value, 20 - nice; elsewhere the
// value is the nice itself.
func niceFromRaw(raw int) int {
	if runtime.GOOS == "linux" {
		return 20 - raw
	}
	return raw
}
