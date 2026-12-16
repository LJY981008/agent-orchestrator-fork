package daemon

// LADO fork (#122): the completion check end to end, through the daemon's own
// wiring. wireLado's gate (the judge's spawn grant and AuthorizeSend) and
// wireLadoWork's task service (the judge loop) and verification loop run on
// one store, over a real worker folder: AO's session service and session
// manager are fakes that ask the real gate first, as the session manager
// does. The judge's verdict goes in as the submit route hands it to the task
// service.
//
//   (a) enforce: a worker that skipped a step reports done, its check is
//       judged incomplete, the worker hears what is missing as the daemon and
//       the verification item waits; the worker fixes it and reports done
//       again, the new check is complete and the item passes.
//   (b) observe: the same worker's checks are only recorded: no message, no
//       verification item.
//   (d) enforce, escalated, then the mode turned off: the item that failed
//       passes as completion_released.
//
// (c), a part held before its merge, runs the dispatcher's part runs, which
// need its parts fixture: ladoqueue/completion_e2e_test.go.

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoverify"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// completionE2ESessions is AO's session service: a spawn the real gate grants
// becomes a session row, and a kill ends it.
type completionE2ESessions struct {
	store *sqlite.Store
	gate  ports.WorkGate
	mu    sync.Mutex
	spawn []ports.SpawnConfig
	kills []domain.SessionID
}

func (s *completionE2ESessions) Spawn(ctx context.Context, cfg ports.SpawnConfig) (domain.Session, int, int, error) {
	if err := s.gate.AuthorizeSpawn(ctx, cfg); err != nil {
		return domain.Session{}, 0, 0, err
	}
	now := time.Now().UTC()
	rec, err := s.store.CreateSession(ctx, domain.SessionRecord{
		ProjectID: cfg.ProjectID, Kind: cfg.Kind, Harness: cfg.Harness,
		ClientRequestID: cfg.ClientRequestID, ClientRequestHash: cfg.ClientRequestHash,
		CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		return domain.Session{}, 0, 0, err
	}
	s.mu.Lock()
	s.spawn = append(s.spawn, cfg)
	s.mu.Unlock()
	return domain.Session{SessionRecord: rec}, 0, 0, nil
}

func (s *completionE2ESessions) RequestKill(ctx context.Context, id domain.SessionID) (sessionmanager.KillResult, error) {
	s.mu.Lock()
	s.kills = append(s.kills, id)
	s.mu.Unlock()
	rec, ok, err := s.store.GetSession(ctx, id)
	if err != nil || !ok {
		return sessionmanager.KillResult{}, err
	}
	rec.IsTerminated = true
	return sessionmanager.KillResult{Freed: true}, s.store.UpdateSession(ctx, rec)
}

func (s *completionE2ESessions) killed(id domain.SessionID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range s.kills {
		if k == id {
			return true
		}
	}
	return false
}

// completionE2ESender is AO's session manager: a message from the daemon
// reaches a LADO worker only when the real gate lets it, as
// authorizeLadoSend asks it.
type completionE2ESender struct {
	gate ports.WorkGate
	mu   sync.Mutex
	sent map[domain.SessionID][]string
}

func (s *completionE2ESender) Send(ctx context.Context, id domain.SessionID, message string, _ *ports.SpawnAttachment) error {
	if err := s.gate.AuthorizeSend(ctx, id, ports.SendOriginDaemon); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent[id] = append(s.sent[id], message)
	return nil
}

func (s *completionE2ESender) messages(id domain.SessionID) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.sent[id]...)
}

// completionE2E is one approved single execution of project mer whose worker
// works in a real repository.
type completionE2E struct {
	ctx      context.Context
	store    *sqlite.Store
	gate     ports.WorkGate
	sessions *completionE2ESessions
	sender   *completionE2ESender
	tasks    *ladotask.Service
	verify   *ladoverify.Service
	worker   domain.SessionID
	folder   string
	at       time.Time
	reports  int
}

func newCompletionE2E(t *testing.T, mode domain.LadoCompletionMode) *completionE2E {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	useLadoStoredTokens(t, nil)
	clearProviderTokenEnv(t)
	t.Setenv("GLAB_CONFIG_DIR", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg := config.Config{DataDir: t.TempDir(), StateDir: t.TempDir()}
	store := sqlitetest.MustOpen(t)
	at := time.Now().UTC().Truncate(time.Second)
	// The mode changes a minute before the run starts, so an enforce run is
	// enforced.
	if _, err := store.SetLadoCompletionSettings(ctx, domain.LadoCompletionSettings{Mode: mode, MaxChecks: 5}, at.Add(-time.Minute)); err != nil {
		t.Fatalf("set the completion mode: %v", err)
	}
	worker := seedLadoVerifyExecution(t, store, cfg, at)
	// The project's agent runs the judge.
	project, ok, err := store.GetProject(ctx, "mer")
	if err != nil || !ok {
		t.Fatalf("read the project: %v, %v", ok, err)
	}
	project.Config.Worker.Harness = domain.HarnessClaudeCode
	if err := store.UpsertProject(ctx, project); err != nil {
		t.Fatalf("give the project an agent: %v", err)
	}
	// The worker's folder: a repository with the first commit.
	folder := filepath.Join(t.TempDir(), "worker")
	ladoGit(t, filepath.Dir(folder), "init", "-q", "-b", "lado/work", folder)
	e := &completionE2E{ctx: ctx, store: store, worker: worker, folder: folder, at: at}
	e.commit(t, "README.md", "# mer\n")
	rec, ok, err := store.GetSession(ctx, worker)
	if err != nil || !ok {
		t.Fatalf("read the worker: %v, %v", ok, err)
	}
	rec.Metadata.WorkspacePath = folder
	if err := store.UpdateSession(ctx, rec); err != nil {
		t.Fatalf("give the worker its folder: %v", err)
	}

	log := slog.New(slog.DiscardHandler)
	sink := &ladoGateSink{}
	wireLado(store, sink, &ladoGateSink{}, nil, log)
	e.gate = sink.gate
	e.sessions = &completionE2ESessions{store: store, gate: e.gate}
	e.sender = &completionE2ESender{gate: e.gate, sent: map[domain.SessionID][]string{}}
	work := wireLadoWork(ctx, cfg, store, &recordingProjectCloner{}, ladoWorkDeps{sessions: e.sessions, sender: e.sender}, log)
	e.tasks, e.verify = work.tasks, work.verify
	return e
}

// commit commits file in the worker's folder and returns the new head.
func (e *completionE2E) commit(t *testing.T, file, content string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(e.folder, file), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	ladoGit(t, e.folder, "add", "-A")
	ladoGit(t, e.folder, "-c", "user.name=LADO", "-c", "user.email=lado@example.com", "-c", "commit.gpgsign=false",
		"commit", "-q", "--no-verify", "-m", "Work on "+file)
	return ladoGit(t, e.folder, "rev-parse", "HEAD")
}

// done has the worker report done with note, a minute after its last report.
func (e *completionE2E) done(t *testing.T, note string) {
	t.Helper()
	e.reports++
	at := e.at.Add(time.Duration(e.reports) * time.Minute)
	if _, err := e.store.CreateReport(e.ctx, domain.ReportRecord{
		ID: "report-" + string(rune('0'+e.reports)), SessionID: e.worker, ProjectID: "mer", State: domain.ReportDone, Note: note,
		CreatedAt: at, AvailableAt: at, SettlementDeadline: at.Add(time.Hour), RepeatCount: 1, DeliveryState: domain.ReportPending,
	}); err != nil {
		t.Fatalf("report done: %v", err)
	}
}

// judging runs one pass of the judge loop and returns the worker's newest
// check, which must be judging by the judge the real gate let start.
func (e *completionE2E) judging(t *testing.T) domain.LadoCompletionCheck {
	t.Helper()
	e.tasks.DriveCompletionChecks(e.ctx)
	check := e.newest(t)
	if check.State != domain.LadoCompletionJudging || check.JudgeSessionID == "" || check.Attempts != 1 {
		t.Fatalf("check = %+v, want judging by its first judge", check)
	}
	judge, ok, err := e.store.GetSession(e.ctx, check.JudgeSessionID)
	if err != nil || !ok || judge.ClientRequestID != domain.LadoJudgeClientRequestID(check.ID, 1) {
		t.Fatalf("judge session = %+v, %v, %v", judge, ok, err)
	}
	// The gate grants that attempt once: a second spawn of it is refused.
	err = e.gate.AuthorizeSpawn(e.ctx, ports.SpawnConfig{ProjectID: "mer", Kind: domain.KindWorker,
		ClientRequestID: judge.ClientRequestID, ClientRequestHash: domain.LadoCompletionJudgeHash(judge.ClientRequestID)})
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Code != "LADO_JUDGE_REQUIRED" {
		t.Fatalf("a second spawn of the judge = %v, want LADO_JUDGE_REQUIRED", err)
	}
	return check
}

func (e *completionE2E) newest(t *testing.T) domain.LadoCompletionCheck {
	t.Helper()
	checks, err := e.store.LadoCompletionChecksBySession(e.ctx, e.worker)
	if err != nil || len(checks) == 0 {
		t.Fatalf("checks = %+v, %v; want one", checks, err)
	}
	newest := checks[0]
	for _, c := range checks[1:] {
		if c.CreatedAt.After(newest.CreatedAt) {
			newest = c
		}
	}
	return newest
}

// verdict submits the judge's verdict as the submit route does and checks
// that LADO stopped the judge.
func (e *completionE2E) verdict(t *testing.T, check domain.LadoCompletionCheck, content string) domain.LadoCompletionCheck {
	t.Helper()
	got, err := e.tasks.SubmitCompletionVerdict(e.ctx, check.ID, check.JudgeSessionID, content)
	if err != nil {
		t.Fatalf("submit the verdict: %v", err)
	}
	if !e.sessions.killed(check.JudgeSessionID) {
		t.Fatalf("LADO did not stop judge %s after its verdict", check.JudgeSessionID)
	}
	return got
}

// item verifies the worker's PR at head and returns its completion item,
// false when the record has none.
func (e *completionE2E) item(t *testing.T, head string) (domain.LadoVerifyItem, bool) {
	t.Helper()
	writeLadoVerifyPR(t, e.store, e.worker, head, e.at.Add(time.Hour))
	if err := e.verify.Tick(e.ctx); err != nil {
		t.Fatalf("verify: %v", err)
	}
	record, ok, err := e.store.GetLadoVerification(e.ctx, e.worker, head)
	if err != nil || !ok {
		t.Fatalf("record of %s = %v, %v", head, ok, err)
	}
	for _, item := range record.Items {
		if item.Kind == domain.LadoVerifyCompletion {
			return item, true
		}
	}
	return domain.LadoVerifyItem{}, false
}

const (
	completionE2EIncomplete = `{"result":"incomplete","summary":"README.md only; the login route is not there.","missing":[{"id":"S1","reason":"No commit adds the login route; the head changes README.md only."}]}`
	completionE2EComplete   = `{"result":"complete","summary":"src/login.go adds the login route, and the note names it.","missing":[]}`
)

// (a) enforce: a worker that skipped a step is held and told, then passes
// once it does the step.
func TestLadoCompletionE2EEnforceHoldsAWorkerThatSkippedAStep(t *testing.T) {
	e := newCompletionE2E(t, domain.LadoCompletionEnforce)
	skipped := ladoGit(t, e.folder, "rev-parse", "HEAD")
	e.done(t, "Done.")
	check := e.judging(t)
	if check.Mode != domain.LadoCompletionEnforce || check.Heads[""] != skipped {
		t.Fatalf("check = %+v, want an enforce check of %s", check, skipped)
	}
	judged := e.verdict(t, check, completionE2EIncomplete)
	if judged.State != domain.LadoCompletionIncomplete {
		t.Fatalf("verdict = %+v, want incomplete", judged)
	}
	sent := e.sender.messages(e.worker)
	if len(sent) != 1 || !strings.Contains(sent[0], "S1: Add the login route") || !strings.Contains(sent[0], "ao report --done") {
		t.Fatalf("the worker heard %q, want what is missing and to report done again", sent)
	}
	if item, ok := e.item(t, skipped); !ok || item.Outcome != domain.LadoVerifyWait || item.Code != domain.LadoCodeCompletionIncomplete {
		t.Fatalf("completion item = %+v (%v), want wait completion_incomplete", item, ok)
	}

	fixed := e.commit(t, "src.go", "package mer // the login route\n")
	e.done(t, "S1: src.go adds the login route. A1: a user signs in through it.")
	again := e.judging(t)
	if again.ID == check.ID || again.Heads[""] != fixed {
		t.Fatalf("new check = %+v, want a new check of %s", again, fixed)
	}
	if got := e.verdict(t, again, completionE2EComplete); got.State != domain.LadoCompletionComplete {
		t.Fatalf("verdict = %+v, want complete", got)
	}
	if n := len(e.sender.messages(e.worker)); n != 1 {
		t.Fatalf("the worker heard %d messages, want only the first incomplete one", n)
	}
	if item, ok := e.item(t, fixed); !ok || item.Outcome != domain.LadoVerifyPass || item.Code != "" {
		t.Fatalf("completion item = %+v (%v), want pass", item, ok)
	}
}

// (b) observe: the same worker is only recorded.
func TestLadoCompletionE2EObserveOnlyRecords(t *testing.T) {
	e := newCompletionE2E(t, domain.LadoCompletionObserve)
	head := ladoGit(t, e.folder, "rev-parse", "HEAD")
	e.done(t, "Done.")
	check := e.judging(t)
	if check.Mode != domain.LadoCompletionObserve {
		t.Fatalf("check = %+v, want an observe check", check)
	}
	if got := e.verdict(t, check, completionE2EIncomplete); got.State != domain.LadoCompletionIncomplete || got.Escalation != "" {
		t.Fatalf("verdict = %+v, want a recorded incomplete verdict", got)
	}
	if sent := e.sender.messages(e.worker); len(sent) != 0 {
		t.Fatalf("an observe check sent the worker %q", sent)
	}
	if item, ok := e.item(t, head); ok {
		t.Fatalf("an observe run's record has a completion item: %+v", item)
	}
}

// (d) enforce, escalated, then the mode turned off: released.
func TestLadoCompletionE2ELoweredModeReleasesAnEscalatedRun(t *testing.T) {
	e := newCompletionE2E(t, domain.LadoCompletionEnforce)
	head := ladoGit(t, e.folder, "rev-parse", "HEAD")
	for i := range domain.LadoCompletionSameReasonLimit {
		e.done(t, "Done.")
		check := e.judging(t)
		got := e.verdict(t, check, completionE2EIncomplete)
		if last := i == domain.LadoCompletionSameReasonLimit-1; last != (got.State == domain.LadoCompletionEscalated) {
			t.Fatalf("verdict %d = %+v", i+1, got)
		}
	}
	escalated := e.newest(t)
	if escalated.Escalation != domain.LadoCompletionSameReason {
		t.Fatalf("check = %+v, want escalated for the same reason", escalated)
	}
	alerts, err := e.store.ListLadoAlertsByTask(e.ctx, "lado-task-1")
	if err != nil || len(alerts) != 1 || alerts[0].Kind != domain.LadoAlertCompletionEscalated {
		t.Fatalf("alerts = %+v, %v; want one completion_escalated", alerts, err)
	}
	if item, ok := e.item(t, head); !ok || item.Outcome != domain.LadoVerifyFail || item.Code != domain.LadoCodeCompletionEscalated {
		t.Fatalf("completion item = %+v (%v), want fail completion_escalated", item, ok)
	}

	if _, err := e.store.SetLadoCompletionSettings(e.ctx, domain.LadoCompletionSettings{Mode: domain.LadoCompletionOff, MaxChecks: 5}, time.Now().UTC()); err != nil {
		t.Fatalf("turn the checks off: %v", err)
	}
	if item, ok := e.item(t, head); !ok || item.Outcome != domain.LadoVerifyPass || item.Code != domain.LadoCodeCompletionReleased {
		t.Fatalf("completion item = %+v (%v), want pass completion_released", item, ok)
	}
}
