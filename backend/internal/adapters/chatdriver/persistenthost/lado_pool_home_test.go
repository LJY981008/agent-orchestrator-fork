package persistenthost

import (
	"context"
	"net"
	"os"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// LADO gives every worker session its own Claude and Codex home and marks
// read-only sessions in the environment. Upstream's shared Chat host runs
// every chat of one pool in one process, so sessions that differ in either
// must not share one (#214).

func TestLadoSessionsDoNotShareAClaudeHost(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dir, work, login := t.TempDir(), t.TempDir(), t.TempDir()
	homeA, homeB := t.TempDir(), t.TempDir()
	open := func(id string, env ...string) int {
		t.Helper()
		tr, err := ConnectOrStart(ctx, Config{
			DataDir: dir, Workdir: work, SessionID: id,
			Protocol: ProtocolACP, OwnershipFingerprint: "workspace-" + id,
			Prepare: func(context.Context) (PreparedProvider, error) {
				return PreparedProvider{
					ShareClaude: true, Argv: []string{os.Args[0], "-test.run=TestClaudePoolHelper"},
					Env: append(append(os.Environ(), "AO_TEST_CLAUDE_POOL=1", "AO_SESSION_ID="+id,
						"AO_BROWSER_CAPABILITY=test-"+id, "CLAUDE_SECURESTORAGE_CONFIG_DIR="+login), env...),
				}, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tr.Stdin.Close(); _ = Shutdown(context.Background(), dir, id) })
		return awaitDescriptor(t, dir, id).PID
	}
	a := open("a", "CLAUDE_CONFIG_DIR="+homeA)
	if again := open("a2", "CLAUDE_CONFIG_DIR="+homeA); again != a {
		t.Fatal("chats with one home used separate hosts, so this test proves nothing")
	}
	if b := open("b", "CLAUDE_CONFIG_DIR="+homeB); b == a {
		t.Fatal("two LADO homes with one login shared a host")
	}
	if readOnly := open("plan", "CLAUDE_CONFIG_DIR="+homeA, domain.LadoPlanWorkerEnv+"=1"); readOnly == a {
		t.Fatal("a read-only LADO session shared a host with a writing one")
	}
	// A host lowers its own priority for a marked session (#248), so a marked
	// session must not share a host with an ordinary one.
	if lowered := open("worker", "CLAUDE_CONFIG_DIR="+homeA, domain.LadoLowPriorityEnv+"="+domain.LadoLowPriorityOn); lowered == a {
		t.Fatal("a lowered LADO session shared a host with an ordinary one")
	}
}

func TestLadoSessionsDoNotShareACodexHost(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dir, work := t.TempDir(), t.TempDir()
	homeA, homeB := t.TempDir(), t.TempDir()
	open := func(id string, env ...string) int {
		t.Helper()
		tr, err := ConnectOrStart(ctx, Config{
			ShareCodex: true, DataDir: dir, Workdir: work, SessionID: id,
			Env:  append(append(os.Environ(), "AO_CHAT_HOST_PROVIDER_HELPER=1"), env...),
			Argv: []string{os.Args[0], "-test.run=TestProviderHelper"},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tr.Stdin.Close(); _ = Shutdown(context.Background(), dir, id) })
		_ = tr.Stdin.(net.Conn).SetReadDeadline(time.Now().Add(10 * time.Second))
		return requestProviderPID(t, tr, 1, "pid")
	}
	a := open("a", "CODEX_HOME="+homeA)
	if again := open("a2", "CODEX_HOME="+homeA); again != a {
		t.Fatal("chats with one home used separate servers, so this test proves nothing")
	}
	if b := open("b", "CODEX_HOME="+homeB); b == a {
		t.Fatal("two Codex homes shared a server")
	}
	if readOnly := open("plan", "CODEX_HOME="+homeA, domain.LadoPlanWorkerEnv+"=1"); readOnly == a {
		t.Fatal("a read-only LADO session shared a server with a writing one")
	}
}
