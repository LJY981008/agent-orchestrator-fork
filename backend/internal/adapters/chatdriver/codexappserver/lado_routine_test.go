package codexappserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/chatdriver/codexappserver/codexproto"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladoroutine"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// routineSink keeps the auto-approvals ladoroutine.Record stores.
type routineSink struct {
	mu   sync.Mutex
	recs []domain.LadoAutoApproval
}

func (s *routineSink) RecordLadoAutoApproval(_ context.Context, a domain.LadoAutoApproval) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recs = append(s.recs, a)
	return nil
}

func (s *routineSink) records() []domain.LadoAutoApproval {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]domain.LadoAutoApproval(nil), s.recs...)
}

func useRoutineSink(t *testing.T) *routineSink {
	t.Helper()
	s := &routineSink{}
	ladoroutine.SetSink(s)
	t.Cleanup(func() { ladoroutine.SetSink(nil) })
	return s
}

// workerEnv is an execution worker's launch environment with the routine
// list on.
func workerEnv(artifacts string) map[string]string {
	return map[string]string{
		domain.LadoWorkerEnv:  "1",
		domain.LadoRoutineEnv: ladoroutine.EncodeLaunch(domain.LadoRoutineSettings{}, artifacts),
		"AO_SESSION_ID":       "ao-7",
		"AO_PROJECT_ID":       "proj-1",
	}
}

// routineWorktree is a real folder: the routine list resolves links.
func routineWorktree(t *testing.T) string {
	t.Helper()
	wt, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "go.mod"), []byte("module example.com/x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return wt
}

// startRoutineWorker starts a conversation of a driver with the routine
// policy on.
func startRoutineWorker(t *testing.T, cfg ports.ChatStartConfig) (ports.ChatConversation, *scriptedServer) {
	t.Helper()
	d, srv := newTestDriver(t)
	d.SetLadoRoutine(ladoroutine.ForLaunch)
	cfg.SessionID = "ao-7"
	conv, err := d.Start(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = conv.Close() })
	return conv, srv
}

// commandApproval is a command approval shaped after a real capture: the
// command wrapped in the login shell, the decisions offered.
func commandApproval(id int, command, cwd, extra string) string {
	params := `"threadId":"thread-1","turnId":"turn-1","itemId":"exec-` + strconv.Itoa(id) + `",` +
		`"command":` + strconv.Quote(command) + `,"cwd":` + strconv.Quote(cwd) + `,` +
		`"availableDecisions":["accept",{"acceptWithExecpolicyAmendment":{"execpolicy_amendment":["ao"]}},"cancel"]`
	if extra != "" {
		params += "," + extra
	}
	return `{"id":` + strconv.Itoa(id) + `,"method":"item/commandExecution/requestApproval","params":{` + params + `}}`
}

func awaitReply(t *testing.T, srv *scriptedServer, id int) string {
	t.Helper()
	want := strconv.Itoa(id)
	reply := srv.awaitFrame(func(f frame) bool { return f.ID != nil && string(*f.ID) == want && f.Method == "" })
	var payload struct {
		Decision json.RawMessage `json:"decision"`
	}
	if err := json.Unmarshal(reply.Result, &payload); err != nil {
		t.Fatalf("reply %s: %v", reply.Result, err)
	}
	return string(payload.Decision)
}

func noApprovalEvent(t *testing.T, events <-chan ports.ChatEvent) {
	t.Helper()
	for {
		select {
		case ev := <-events:
			if ev.Kind == ports.ChatEventApprovalRequested {
				t.Fatalf("a routine command was sent to a person: %+v", ev)
			}
		default:
			return
		}
	}
}

func routineDetail(t *testing.T, ev ports.ChatEvent) map[string]any {
	t.Helper()
	var detail map[string]any
	if err := json.Unmarshal(ev.Detail, &detail); err != nil {
		t.Fatalf("detail %s: %v", ev.Detail, err)
	}
	return detail
}

func TestLadoRoutineCommandInTheLoginShellIsAllowedOnceAndRecorded(t *testing.T) {
	sink := useRoutineSink(t)
	wt := routineWorktree(t)
	conv, srv := startRoutineWorker(t, ports.ChatStartConfig{WorkspacePath: wt, Env: workerEnv("")})

	for i, command := range []string{
		`/bin/zsh -lc 'ao report --checkpoint --note "다음 단계로 간다"'`,
		`/bin/zsh -lc 'go test ./... 2>&1 | tail -5'`,
		`/bin/zsh -lc 'git status --short'`,
	} {
		id := 40 + i
		srv.push(commandApproval(id, command, wt, ""))
		if got := awaitReply(t, srv, id); got != `"accept"` {
			t.Fatalf("%s: decision = %s, want the one-time accept", command, got)
		}
	}
	noApprovalEvent(t, conv.Events())

	recs := sink.records()
	if len(recs) != 3 {
		t.Fatalf("records = %+v, want one per allowed command", recs)
	}
	first := recs[0]
	if first.ProjectID != "proj-1" || first.SessionID != "ao-7" || first.Harness != domain.HarnessCodex ||
		first.Category != domain.LadoRoutineAOSelf || first.Cwd != wt ||
		first.Command != `ao report --checkpoint --note "다음 단계로 간다"` {
		t.Fatalf("record = %+v", first)
	}
	if recs[1].Category != domain.LadoRoutineBuildTest || recs[2].Category != domain.LadoRoutineRead {
		t.Fatalf("categories = %s, %s", recs[1].Category, recs[2].Category)
	}
}

func TestLadoRoutineTakesTheMarksFromThePreparedEnvironment(t *testing.T) {
	sink := useRoutineSink(t)
	wt := routineWorktree(t)
	conv, srv := startRoutineWorker(t, ports.ChatStartConfig{
		WorkspacePath: wt,
		// The configured environment is the base one; the prepared one is
		// what the app-server runs with.
		Env:        map[string]string{"PATH": "/usr/bin"},
		PrepareEnv: func(context.Context) (map[string]string, error) { return workerEnv(""), nil },
	})
	srv.push(commandApproval(5, `/bin/zsh -lc 'ao session get "$AO_SESSION_ID"'`, wt, ""))
	if got := awaitReply(t, srv, 5); got != `"accept"` {
		t.Fatalf("decision = %s", got)
	}
	noApprovalEvent(t, conv.Events())
	if len(sink.records()) != 1 {
		t.Fatalf("records = %+v", sink.records())
	}
}

func TestLadoRoutineSendsWiderRequestsToAPersonWithTheReason(t *testing.T) {
	sink := useRoutineSink(t)
	wt := routineWorktree(t)
	outside := routineWorktree(t)
	conv, srv := startRoutineWorker(t, ports.ChatStartConfig{WorkspacePath: wt, Env: workerEnv("")})

	for i, tt := range []struct {
		name, request, reason string
	}{
		{
			name:    "network access",
			request: commandApproval(10, `/bin/zsh -lc 'go test ./...'`, wt, `"networkApprovalContext":{"host":"proxy.golang.org","protocol":"https"}`),
			reason:  "네트워크 접근",
		},
		{
			name:    "network policy amendment",
			request: commandApproval(11, `/bin/zsh -lc 'go test ./...'`, wt, `"proposedNetworkPolicyAmendments":[{"host":"example.com","action":"allow"}]`),
			reason:  "네트워크 정책",
		},
		{
			name:    "outside the sandbox",
			request: commandApproval(12, `/bin/zsh -lc 'go build ./...'`, wt, `"reason":"needs to write the Go build cache"`),
			reason:  "샌드박스 밖",
		},
		{
			name:    "cwd outside the worktree",
			request: commandApproval(13, `/bin/zsh -lc 'git status'`, outside, ""),
			reason:  "워크트리 밖",
		},
		{
			name:    "a command off the list",
			request: commandApproval(14, `/bin/zsh -lc 'git push origin HEAD'`, wt, ""),
			reason:  "",
		},
		{
			name:    "one piece off the list",
			request: commandApproval(15, `/bin/zsh -lc 'git status && rm -rf node_modules'`, wt, ""),
			reason:  "",
		},
		{
			name: "more permissions",
			request: `{"id":16,"method":"` + codexproto.MethodItemPermissionsRequestApproval + `","params":{"threadId":"thread-1","turnId":"turn-1",` +
				`"itemId":"perm-1","cwd":` + strconv.Quote(wt) + `,"permissions":{"network":{"enabled":true}},"availableDecisions":["accept","cancel"]}}`,
			reason: "권한을 넓히는",
		},
		{
			name: "file change",
			request: `{"id":17,"method":"` + codexproto.MethodItemFileChangeRequestApproval + `","params":{"threadId":"thread-1","turnId":"turn-1",` +
				`"itemId":"patch-1","availableDecisions":["accept","acceptForSession","cancel"]}}`,
			reason: "파일 변경",
		},
		{
			name: "file change granting a root",
			request: `{"id":18,"method":"` + codexproto.MethodItemFileChangeRequestApproval + `","params":{"threadId":"thread-1","turnId":"turn-1",` +
				`"itemId":"patch-2","grantRoot":"/etc","availableDecisions":["accept","cancel"]}}`,
			reason: "/etc",
		},
	} {
		srv.push(tt.request)
		ev := nextEvent(t, conv.Events(), ports.ChatEventApprovalRequested)
		if ev.RequestID != strconv.Itoa(10+i) {
			t.Fatalf("%s: request id = %s", tt.name, ev.RequestID)
		}
		detail := routineDetail(t, ev)
		reason, _ := detail[ladoRoutineReasonKey].(string)
		if reason == "" || !strings.Contains(reason, tt.reason) {
			t.Fatalf("%s: %s = %q, want it to name %q (detail %s)", tt.name, ladoRoutineReasonKey, reason, tt.reason, ev.Detail)
		}
		if _, ok := detail["method"]; !ok {
			t.Fatalf("%s: the provider detail was lost: %s", tt.name, ev.Detail)
		}
		if err := conv.ResolveRequest(context.Background(), ev.RequestID, ports.ChatDecision{ID: "cancel"}); err != nil {
			t.Fatalf("%s: resolve: %v", tt.name, err)
		}
	}
	if recs := sink.records(); len(recs) != 0 {
		t.Fatalf("records = %+v, want none", recs)
	}
}

func TestLadoRoutineReasonCarriesTheCommandsCategory(t *testing.T) {
	useRoutineSink(t)
	wt := routineWorktree(t)
	conv, srv := startRoutineWorker(t, ports.ChatStartConfig{WorkspacePath: wt, Env: workerEnv("")})
	srv.push(commandApproval(3, `/bin/zsh -lc 'rg --hidden token .'`, wt, ""))
	ev := nextEvent(t, conv.Events(), ports.ChatEventApprovalRequested)
	detail := routineDetail(t, ev)
	if detail[ladoRoutineCategoryKey] != string(domain.LadoRoutineRead) || detail[ladoRoutineReasonKey] == "" {
		t.Fatalf("detail = %s", ev.Detail)
	}
}

func TestLadoRoutineLeavesOtherSessionsAsTheyWere(t *testing.T) {
	sink := useRoutineSink(t)
	wt := routineWorktree(t)
	withoutRoutine := workerEnv("")
	delete(withoutRoutine, domain.LadoRoutineEnv)
	withoutWorker := workerEnv("")
	delete(withoutWorker, domain.LadoWorkerEnv)

	for _, tt := range []struct {
		name   string
		policy bool
		cfg    ports.ChatStartConfig
	}{
		{name: "no policy", cfg: ports.ChatStartConfig{WorkspacePath: wt, Env: workerEnv("")}},
		{name: "no AO_LADO_ROUTINE", policy: true, cfg: ports.ChatStartConfig{WorkspacePath: wt, Env: withoutRoutine}},
		{name: "no AO_LADO_WORKER", policy: true, cfg: ports.ChatStartConfig{WorkspacePath: wt, Env: withoutWorker}},
		{name: "read-only session", policy: true, cfg: ports.ChatStartConfig{WorkspacePath: wt, Env: workerEnv(""), ReadOnly: true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d, srv := newTestDriver(t)
			if tt.policy {
				d.SetLadoRoutine(ladoroutine.ForLaunch)
			}
			conv, err := d.Start(context.Background(), tt.cfg)
			if err != nil {
				t.Fatalf("Start: %v", err)
			}
			defer func() { _ = conv.Close() }()
			srv.push(commandApproval(1, `/bin/zsh -lc 'git status'`, wt, ""))
			ev := nextEvent(t, conv.Events(), ports.ChatEventApprovalRequested)
			if strings.Contains(string(ev.Detail), "ladoRoutine") {
				t.Fatalf("detail = %s, want the provider's own", ev.Detail)
			}
		})
	}
	if recs := sink.records(); len(recs) != 0 {
		t.Fatalf("records = %+v", recs)
	}
}

func TestLadoRoutineWithoutAOneTimeChoiceAsks(t *testing.T) {
	useRoutineSink(t)
	wt := routineWorktree(t)
	conv, srv := startRoutineWorker(t, ports.ChatStartConfig{WorkspacePath: wt, Env: workerEnv("")})
	srv.push(`{"id":9,"method":"item/commandExecution/requestApproval","params":{"threadId":"thread-1","turnId":"turn-1",` +
		`"itemId":"exec-9","command":"/bin/zsh -lc 'git status'","cwd":` + strconv.Quote(wt) + `,"availableDecisions":["acceptForSession","cancel"]}}`)
	ev := nextEvent(t, conv.Events(), ports.ChatEventApprovalRequested)
	if reason, _ := routineDetail(t, ev)[ladoRoutineReasonKey].(string); !strings.Contains(reason, "이번만 허용") {
		t.Fatalf("detail = %s", ev.Detail)
	}
}

func TestLadoRoutineCarrierPreparedEnvironmentWins(t *testing.T) {
	c := newLadoRoutineCarrier(ladoroutine.ForLaunch, "ao-1", "/wt")
	c.observe(workerEnv(""))
	if c.result() == nil {
		t.Fatal("the configured environment of a worker gave no gate")
	}
	prepare := c.wrap(func(context.Context) (map[string]string, error) { return map[string]string{"PATH": "/bin"}, nil })
	if _, err := prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c.result() != nil {
		t.Fatal("a prepared environment without the marks kept the gate")
	}
	if newLadoRoutineCarrier(nil, "ao-1", "/wt") != nil {
		t.Fatal("no policy built a carrier")
	}
	var none *ladoRoutineCarrier
	if env := none.observe(map[string]string{"A": "1"}); env["A"] != "1" || none.result() != nil || none.wrap(nil) != nil {
		t.Fatal("a nil carrier changed something")
	}
}

func TestWithLadoRoutineReasonKeepsANonObjectDetail(t *testing.T) {
	out := &ladoRoutineOutcome{reason: "x"}
	if got := withLadoRoutineReason([]byte(`"text"`), out); string(got) != `"text"` {
		t.Fatalf("detail = %s", got)
	}
	if got := withLadoRoutineReason(nil, out); !strings.Contains(string(got), `"ladoRoutineReason":"x"`) {
		t.Fatalf("detail = %s", got)
	}
}
