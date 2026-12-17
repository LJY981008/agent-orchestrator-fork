package ladoqueue

// LADO fork (#122), end to end case (c) of the completion check: enforce with
// parts judged. The dispatcher's part runs over a real store and a real
// repository (the parts fixture), LADO's real judge loop (ladotask) and the
// real worker gate (ladogate) in front of every judge spawn and every daemon
// message: a part whose worker skipped its step is held before its merge,
// its worker hears what is missing, and the part merges only once a check of
// its fixed tip passes. The daemon's own wiring runs cases (a), (b) and (d)
// in daemon/lado_completion_e2e_test.go.

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladogate"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/store"
)

// e2ePlanBlobs gives the judge loop the parts plan the fixture approved.
type e2ePlanBlobs struct{}

func (e2ePlanBlobs) Put([]byte) (string, error)        { return "", nil }
func (e2ePlanBlobs) Get(string, int64) ([]byte, error) { return []byte(partsPlanText), nil }

// e2eJudgeSessions is AO's session service and session manager to the judge
// loop: a judge spawn and a daemon message pass the real gate first.
type e2eJudgeSessions struct {
	db   *store.Store
	gate *ladogate.Gate
	mu   sync.Mutex
	sent map[domain.SessionID][]string
	stop []domain.SessionID
}

func (s *e2eJudgeSessions) Spawn(ctx context.Context, cfg ports.SpawnConfig) (domain.Session, int, int, error) {
	if err := s.gate.AuthorizeSpawn(ctx, cfg); err != nil {
		return domain.Session{}, 0, 0, err
	}
	now := time.Now().UTC()
	rec, _, err := s.db.CreateClientRequestSession(ctx, domain.SessionRecord{
		ProjectID: cfg.ProjectID, Kind: cfg.Kind, Harness: cfg.Harness,
		ClientRequestID: cfg.ClientRequestID, ClientRequestHash: cfg.ClientRequestHash, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		return domain.Session{}, 0, 0, err
	}
	return domain.Session{SessionRecord: rec}, 0, 0, s.db.CommitClientRequestSession(ctx, rec.ID)
}

func (s *e2eJudgeSessions) Session(ctx context.Context, id domain.SessionID) (domain.SessionRecord, bool, error) {
	return s.db.GetSession(ctx, id)
}

func (s *e2eJudgeSessions) SessionByClientRequest(ctx context.Context, id string) (domain.SessionRecord, bool, error) {
	return s.db.GetSessionByClientRequestID(ctx, id)
}

func (s *e2eJudgeSessions) Send(ctx context.Context, id domain.SessionID, message string) error {
	if err := s.gate.AuthorizeSend(ctx, id, ports.SendOriginDaemon); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent[id] = append(s.sent[id], message)
	return nil
}

func (s *e2eJudgeSessions) Stop(_ context.Context, id domain.SessionID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stop = append(s.stop, id)
	return nil
}

func (s *e2eJudgeSessions) messages(id domain.SessionID) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.sent[id])
}

// completionE2E is the parts fixture under enforce with parts judged, with
// LADO's judge loop and the real gate.
type completionE2E struct {
	pf     *partsFixture
	judges *e2eJudgeSessions
	loop   *ladotask.Service
}

func newCompletionE2E(t *testing.T) *completionE2E {
	t.Helper()
	ctx := context.Background()
	pf := newPartsFixture(t)
	pf.setCompletion(t, domain.LadoCompletionEnforce, true, t0.Add(-time.Hour))
	// The project's agent runs the judges.
	project, ok, err := pf.db.GetProject(ctx, "proj-1")
	if err != nil || !ok {
		t.Fatalf("read the project: %v, %v", ok, err)
	}
	project.Config.Worker.Harness = domain.HarnessClaudeCode
	if err := pf.db.UpsertProject(ctx, project); err != nil {
		t.Fatalf("give the project an agent: %v", err)
	}
	gate := ladogate.New(pf.db, pf.db, pf.db, pf.db, pf.db)
	gate.SetPlanWorkers(pf.db)
	gate.SetCompletions(pf.db)
	gate.SetHumanInput(pf.db)
	judges := &e2eJudgeSessions{db: pf.db, gate: gate, sent: map[domain.SessionID][]string{}}
	loop := ladotask.New(ladotask.Deps{Store: pf.db, Projects: pf.db, Blobs: e2ePlanBlobs{}, PlanSessions: judges, Log: slog.New(slog.DiscardHandler)})

	return &completionE2E{pf: pf, judges: judges, loop: loop}
}

// judge starts the judge of check through the judge loop and the gate and
// submits verdict as that judge, which LADO then stops.
func (e *completionE2E) judge(t *testing.T, check domain.LadoCompletionCheck, verdict string) domain.LadoCompletionCheck {
	t.Helper()
	ctx, pf, loop, judges := context.Background(), e.pf, e.loop, e.judges
	loop.DriveCompletionChecks(ctx)
	checks := pf.checks(t, check.ExecutionSessionID)
	var judging domain.LadoCompletionCheck
	for _, c := range checks {
		if c.ID == check.ID {
			judging = c
		}
	}
	if judging.State != domain.LadoCompletionJudging || judging.JudgeSessionID == "" {
		t.Fatalf("check = %+v, want judging by a judge the gate let start", judging)
	}
	got, err := loop.SubmitCompletionVerdict(ctx, judging.ID, judging.JudgeSessionID, verdict)
	if err != nil {
		t.Fatalf("submit the verdict: %v", err)
	}
	judges.mu.Lock()
	stopped := slices.Contains(judges.stop, judging.JudgeSessionID)
	judges.mu.Unlock()
	if !stopped {
		t.Fatalf("LADO did not stop judge %s", judging.JudgeSessionID)
	}
	return got
}

func TestCompletionE2EEnforcedPartThatSkippedItsStepIsHeldBeforeItsMerge(t *testing.T) {
	e := newCompletionE2E(t)
	pf, judges, judge := e.pf, e.judges, e.judge
	pf.tick(t, t0)
	a := pf.parts(t, storeEntry)["a"]
	integration := domain.LadoIntegrationBranch("task-1", storeEntry)
	// Part a's worker reports done without its step: its branch is main's.
	pf.reportDone(t, a.SessionID, "Done.")
	pf.tick(t, t0.Add(time.Minute))
	checks := pf.checks(t, a.SessionID)
	if len(checks) != 1 || checks[0].Mode != domain.LadoCompletionEnforce || checks[0].Heads[""] != pf.main {
		t.Fatalf("checks = %+v, want one enforce check of main's tip", checks)
	}
	got := judge(t, checks[0], `{"result":"incomplete","summary":"The branch adds nothing.","missing":[{"id":"S1","reason":"No commit on the part's branch adds svc/a.go."}]}`)
	if got.State != domain.LadoCompletionIncomplete {
		t.Fatalf("verdict = %+v, want incomplete", got)
	}
	if sent := judges.messages(a.SessionID); len(sent) != 1 || !strings.Contains(sent[0], "S1") {
		t.Fatalf("part a's worker heard %q, want what is missing", sent)
	}
	pf.tick(t, t0.Add(2*time.Minute))
	if part := pf.parts(t, storeEntry)["a"]; part.State != domain.LadoPartRunning || part.WaitingReason != domain.LadoWaitingCompletionCheck ||
		pf.branch(t, integration) != pf.main || slices.Contains(pf.sessions.killed(), a.SessionID) {
		t.Fatalf("part a = %+v, want it running, held for its check and not merged", part)
	}

	// The worker does its step and reports done again: the new check passes
	// and the part merges at its checked tip.
	fixed := commitOn(t, pf.repo, a.Branch, map[string]string{"svc/a.go": "package svc\n"})
	pf.setClock(t0.Add(3 * time.Minute))
	pf.reportDone(t, a.SessionID, "S1: svc/a.go adds the service.")
	pf.tick(t, t0.Add(3*time.Minute))
	checks = pf.checks(t, a.SessionID)
	if len(checks) != 2 || checks[1].Heads[""] != fixed {
		t.Fatalf("checks = %+v, want a second check of %s", checks, fixed)
	}
	if got := judge(t, checks[1], `{"result":"complete","summary":"svc/a.go adds the service.","missing":[]}`); got.State != domain.LadoCompletionComplete {
		t.Fatalf("verdict = %+v, want complete", got)
	}
	pf.tick(t, t0.Add(4*time.Minute))
	if part := pf.parts(t, storeEntry)["a"]; part.State != domain.LadoPartMerged || !slices.Contains(pf.sessions.killed(), a.SessionID) {
		t.Fatalf("part a = %+v, want it merged and its worker stopped", part)
	}
	if parents := strings.Fields(gitIn(t, pf.repo, nil, "rev-list", "--parents", "-n", "1", pf.branch(t, integration))); len(parents) < 3 || parents[2] != fixed {
		t.Fatalf("merge parents = %v, want the checked tip %s", parents, fixed)
	}
	if n := len(judges.messages(a.SessionID)); n != 1 {
		t.Fatalf("part a's worker heard %d messages, want only the incomplete one", n)
	}
}

// Turning parts off releases an enforced part as lowering the mode does:
// the judge loop, the part gate and the stall watch all ask
// domain.LadoCompletionEnforced, so an incomplete verdict that lands after
// the change sends the worker nothing, raises nothing and the part merges.
func TestCompletionE2EPartsTurnedOffReleaseAnEnforcedPart(t *testing.T) {
	e := newCompletionE2E(t)
	pf := e.pf
	pf.tick(t, t0)
	a := pf.parts(t, storeEntry)["a"]
	// Half the step: a stub, not the service.
	commitOn(t, pf.repo, a.Branch, map[string]string{"svc/TODO.md": "the service\n"})
	pf.reportDone(t, a.SessionID, "Done.")
	pf.tick(t, t0.Add(time.Minute))
	checks := pf.checks(t, a.SessionID)
	if len(checks) != 1 || checks[0].Mode != domain.LadoCompletionEnforce {
		t.Fatalf("checks = %+v, want one enforce check", checks)
	}
	pf.setCompletion(t, domain.LadoCompletionEnforce, false, t0.Add(-time.Hour))
	got := e.judge(t, checks[0], `{"result":"incomplete","summary":"The branch adds nothing.","missing":[{"id":"S1","reason":"No commit adds svc/a.go."}]}`)
	if got.State != domain.LadoCompletionIncomplete || got.Escalation != "" {
		t.Fatalf("verdict = %+v, want a recorded incomplete verdict", got)
	}
	if sent := e.judges.messages(a.SessionID); len(sent) != 0 {
		t.Fatalf("a part no longer enforced was sent %q", sent)
	}
	pf.tick(t, t0.Add(2*time.Minute))
	if part := pf.parts(t, storeEntry)["a"]; part.State != domain.LadoPartMerged {
		t.Fatalf("part a = %+v, want it released and merged", part)
	}
}
