package ladotask

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// selfFailure is one FailSelfAnalysis call.
type selfFailure struct {
	id     domain.LadoSelfIncidentID
	code   string
	detail string
}

// fakeSelfAnalyses is self-watch's analysis state, in memory. A failed
// attempt goes back to the queue until it is the last one, as self-watch
// does; a report or a last failure takes the incident out.
type fakeSelfAnalyses struct {
	mu        sync.Mutex
	now       func() time.Time
	settings  domain.LadoSelfWatchSettings
	incidents []*domain.LadoSelfIncident
	failures  []selfFailure
	prompts   int
	queueErr  error
}

func newFakeSelfAnalyses(now func() time.Time) *fakeSelfAnalyses {
	settings := domain.DefaultLadoSelfWatchSettings("demo")
	settings.Enabled = true
	return &fakeSelfAnalyses{now: now, settings: settings}
}

// queue adds a queued incident of demo.
func (f *fakeSelfAnalyses) queue(id domain.LadoSelfIncidentID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.incidents = append(f.incidents, &domain.LadoSelfIncident{ID: id, ProjectID: "demo", State: domain.LadoSelfIncidentQueued, UpdatedAt: f.now()})
}

func (f *fakeSelfAnalyses) find(id domain.LadoSelfIncidentID) (*domain.LadoSelfIncident, error) {
	for _, inc := range f.incidents {
		if inc.ID == id {
			return inc, nil
		}
	}
	return nil, domain.ErrLadoSelfIncidentNotFound
}

// incident returns a copy of incident id.
func (f *fakeSelfAnalyses) incident(t *testing.T, id domain.LadoSelfIncidentID) domain.LadoSelfIncident {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	inc, err := f.find(id)
	if err != nil {
		t.Fatalf("incident %d: %v", id, err)
	}
	return *inc
}

func (f *fakeSelfAnalyses) failed() []selfFailure {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.failures)
}

// finish ends incident id's analysis as its session's report does.
func (f *fakeSelfAnalyses) finish(id domain.LadoSelfIncidentID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	inc, _ := f.find(id)
	inc.State, inc.AnalysisFinishedAt = domain.LadoSelfIncidentAnalyzed, f.now()
}

func (f *fakeSelfAnalyses) SelfAnalysisQueue(context.Context) (domain.LadoSelfAnalysisQueue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.queueErr != nil {
		return domain.LadoSelfAnalysisQueue{}, f.queueErr
	}
	q := domain.LadoSelfAnalysisQueue{Settings: f.settings}
	for _, inc := range f.incidents {
		switch inc.State {
		case domain.LadoSelfIncidentQueued:
			q.Queued = append(q.Queued, *inc)
		case domain.LadoSelfIncidentAnalyzing:
			q.Running = append(q.Running, *inc)
		}
	}
	return q, nil
}

func (f *fakeSelfAnalyses) BeginSelfAnalysis(_ context.Context, id domain.LadoSelfIncidentID) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	inc, err := f.find(id)
	if err != nil {
		return 0, err
	}
	inc.AnalysisAttempts++
	return inc.AnalysisAttempts, nil
}

func (f *fakeSelfAnalyses) StartSelfAnalysis(_ context.Context, id domain.LadoSelfIncidentID, attempt int, session domain.SessionID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	inc, err := f.find(id)
	if err != nil {
		return err
	}
	if inc.State != domain.LadoSelfIncidentQueued || attempt != inc.AnalysisAttempts {
		return domain.ErrLadoSelfIncidentChanged
	}
	inc.State, inc.AnalysisSessionID, inc.AnalysisStartedAt = domain.LadoSelfIncidentAnalyzing, session, f.now()
	return nil
}

func (f *fakeSelfAnalyses) FailSelfAnalysis(_ context.Context, id domain.LadoSelfIncidentID, code, detail string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	inc, err := f.find(id)
	if err != nil {
		return err
	}
	f.failures = append(f.failures, selfFailure{id: id, code: code, detail: detail})
	inc.AnalysisFailure = code
	if inc.AnalysisAttempts < domain.LadoSelfAnalysisMaxAttempts && code != domain.LadoSelfAnalysisDisabled && code != domain.LadoSelfAnalysisModeOff &&
		code != domain.LadoSelfAnalysisAgentUnsupported {
		inc.State = domain.LadoSelfIncidentQueued
		return nil
	}
	inc.State = domain.LadoSelfIncidentFiled
	return nil
}

func (f *fakeSelfAnalyses) SelfAnalysisPrompt(_ context.Context, id domain.LadoSelfIncidentID) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prompts++
	return "Analyse self-watch incident " + id.String() + ".\n\n```sh\n" + domain.LadoSelfReportCommandExample(id) + "\n```\n", nil
}

// logLines are the JSON log lines a test captured.
type logLines struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logLines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logLines) records(t *testing.T) []map[string]any {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []map[string]any
	sc := bufio.NewScanner(bytes.NewReader(l.buf.Bytes()))
	for sc.Scan() {
		var rec map[string]any
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil {
			t.Fatalf("log line %q: %v", sc.Text(), err)
		}
		out = append(out, rec)
	}
	return out
}

// newSelfAnalystFixture is a plan fixture whose project "demo" (LADO mode)
// has self-watch on, with its analysis state installed and the loop's logs
// captured at every level.
func newSelfAnalystFixture(t *testing.T) (*planFixture, *fakeSelfAnalyses, *logLines) {
	t.Helper()
	pf := newPlanFixture(t)
	analyses := newFakeSelfAnalyses(func() time.Time { return pf.now })
	pf.svc.SetSelfAnalyses(analyses)
	logs := &logLines{}
	pf.svc.deps.Log = slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	return pf, analyses, logs
}

// assertSelfMarked fails unless every captured log line carries the
// self-watch mark, and at least one line was logged.
func assertSelfMarked(t *testing.T, logs *logLines) {
	t.Helper()
	records := logs.records(t)
	if len(records) == 0 {
		t.Fatal("the analysis loop logged nothing")
	}
	for _, rec := range records {
		if rec[domain.LadoSelfWatchLogKey] != true {
			t.Fatalf("log line without %s: %v", domain.LadoSelfWatchLogKey, rec)
		}
	}
}

// startSelfAnalyst queues incident id and starts its session.
func startSelfAnalyst(t *testing.T, pf *planFixture, analyses *fakeSelfAnalyses, id domain.LadoSelfIncidentID) domain.SessionID {
	t.Helper()
	analyses.queue(id)
	pf.svc.DriveSelfAnalysts(context.Background())
	inc := analyses.incident(t, id)
	if inc.State != domain.LadoSelfIncidentAnalyzing || inc.AnalysisSessionID == "" {
		t.Fatalf("incident = %+v, want its analysis started", inc)
	}
	return inc.AnalysisSessionID
}

// A queued incident gets a read-only analysis session with the plan stage's
// agent, model and effort in the rules' ceiling, an analyst's client request
// id and hash, and self-watch's prompt. Every log line of the loop carries
// the self-watch mark (#170).
func TestSelfAnalystStartsWithThePlanStage(t *testing.T) {
	pf, analyses, logs := newSelfAnalystFixture(t)
	pf.setStageAgents(t, "demo", domain.LadoStageAgents{
		domain.LadoStagePlan:   {Harness: domain.HarnessClaudeCode, Model: "fable", Effort: "medium"},
		domain.LadoStageCritic: {Harness: domain.HarnessClaudeCode, Model: "haiku", Effort: "low"},
	})
	session := startSelfAnalyst(t, pf, analyses, 7)

	spawns := pf.sessions.spawns()
	if len(spawns) != 1 {
		t.Fatalf("%d spawns, want one", len(spawns))
	}
	sp := spawns[0]
	id := domain.LadoSelfAnalystClientRequestID("demo", 7, 1)
	if sp.ClientRequestID != id || sp.ClientRequestHash != domain.LadoSelfAnalystHash(id) || sp.Kind != domain.KindWorker ||
		sp.Harness != domain.HarnessClaudeCode || sp.RequestedMode != domain.SessionModeChat || sp.ProjectID != "demo" ||
		sp.DisplayName != "자가 개선 분석 #7" {
		t.Errorf("spawn = %+v", sp)
	}
	if want := (ports.AgentConfig{Model: "fable", Effort: "medium", Permissions: domain.PermissionModeAuto}); sp.AgentConfig != want {
		t.Errorf("agent = %+v, want the plan stage's %+v", sp.AgentConfig, want)
	}
	if !strings.Contains(sp.Prompt, "Analyse self-watch incident 7") {
		t.Errorf("prompt = %q, want self-watch's", sp.Prompt)
	}
	if inc := analyses.incident(t, 7); inc.AnalysisAttempts != 1 || inc.AnalysisSessionID != session {
		t.Errorf("incident = %+v", inc)
	}
	pf.svc.DriveSelfAnalysts(context.Background())
	if n := len(pf.sessions.spawns()); n != 1 {
		t.Fatalf("%d spawns after a second pass, want one", n)
	}
	assertSelfMarked(t, logs)
}

// Without self-watch's state, or without sessions, the loop does nothing.
func TestSelfAnalystsNeedTheirState(t *testing.T) {
	pf := newPlanFixture(t)
	pf.svc.DriveSelfAnalysts(context.Background())
	analyses := newFakeSelfAnalyses(func() time.Time { return pf.now })
	analyses.queue(1)
	pf.svc.SetSelfAnalyses(analyses)
	pf.svc.deps.PlanSessions = nil
	pf.svc.DriveSelfAnalysts(context.Background())
	if inc := analyses.incident(t, 1); inc.State != domain.LadoSelfIncidentQueued || inc.AnalysisAttempts != 0 {
		t.Fatalf("incident = %+v, want it untouched", inc)
	}
}

// When LADO cannot read the stage settings or the rules' ceiling, the
// analysis waits: no session, the incident stays queued and no attempt is
// counted. Once they read, the session starts in the ceiling (#170, #171).
func TestSelfAnalystWaitsWhenTheCeilingCannotBeRead(t *testing.T) {
	pf, analyses, logs := newSelfAnalystFixture(t)
	ctx := context.Background()
	pf.policy.setCeiling("", errors.New("database is locked"))
	analyses.queue(3)
	pf.svc.DriveSelfAnalysts(ctx)
	pf.svc.DriveSelfAnalysts(ctx)
	if n := len(pf.sessions.spawns()); n != 0 {
		t.Fatalf("%d spawns without the ceiling, want none", n)
	}
	if inc := analyses.incident(t, 3); inc.State != domain.LadoSelfIncidentQueued || inc.AnalysisAttempts != 0 || inc.AnalysisSessionID != "" {
		t.Fatalf("incident = %+v, want it queued with no attempt", inc)
	}
	if f := analyses.failed(); len(f) != 0 {
		t.Fatalf("failures = %+v, want none", f)
	}
	assertSelfMarked(t, logs)

	pf.policy.setCeiling(domain.PermissionModeBypassPermissions, nil)
	pf.svc.DriveSelfAnalysts(ctx)
	spawns := pf.sessions.spawns()
	if len(spawns) != 1 || spawns[0].AgentConfig.Permissions != domain.PermissionModeBypassPermissions {
		t.Fatalf("spawns = %+v, want the analyst in the ceiling", spawns)
	}
}

// One analysis runs at a time in the whole daemon: the next queued incident
// waits until the running one reports, and its session then stops.
func TestOneSelfAnalystRunsAtATime(t *testing.T) {
	pf, analyses, _ := newSelfAnalystFixture(t)
	ctx := context.Background()
	first := startSelfAnalyst(t, pf, analyses, 1)
	analyses.queue(2)
	pf.svc.DriveSelfAnalysts(ctx)
	if n := len(pf.sessions.spawns()); n != 1 {
		t.Fatalf("%d spawns, want one", n)
	}
	if inc := analyses.incident(t, 2); inc.State != domain.LadoSelfIncidentQueued || inc.AnalysisAttempts != 0 {
		t.Fatalf("second incident = %+v, want it waiting", inc)
	}
	if slices.Contains(pf.sessions.stops(), first) {
		t.Fatal("the running analysis stopped")
	}

	analyses.finish(1)
	pf.svc.DriveSelfAnalysts(ctx)
	if !slices.Contains(pf.sessions.stops(), first) {
		t.Fatal("the session of a reported analysis still runs")
	}
	if inc := analyses.incident(t, 2); inc.State != domain.LadoSelfIncidentAnalyzing || len(pf.sessions.spawns()) != 2 {
		t.Fatalf("second incident = %+v, want it started once the first reported", inc)
	}
}

// An analysis waits while memory is tight, its account is at its limit or
// its agent cannot start, and counts no attempt meanwhile.
func TestSelfAnalystWaitsForMemoryAccountAndAgent(t *testing.T) {
	pf, analyses, logs := newSelfAnalystFixture(t)
	ctx := context.Background()
	analyses.queue(4)
	waits := func(what string) {
		t.Helper()
		pf.svc.DriveSelfAnalysts(ctx)
		if inc := analyses.incident(t, 4); inc.State != domain.LadoSelfIncidentQueued || inc.AnalysisAttempts != 0 || len(pf.sessions.spawns()) != 0 {
			t.Fatalf("%s: incident = %+v, %d spawns; want it waiting", what, inc, len(pf.sessions.spawns()))
		}
	}
	pf.queue.mu.Lock()
	pf.queue.tight = true
	pf.queue.mu.Unlock()
	waits("memory")
	pf.queue.mu.Lock()
	pf.queue.tight = false
	pf.queue.mu.Unlock()

	pf.svc.deps.AccountLimits = &fakeLimits{resetAt: pf.now.Add(time.Hour)}
	waits("account")
	pf.svc.deps.AccountLimits = nil

	preflight := &fakePreflight{err: errors.New("claude: native binary not found")}
	pf.svc.deps.Preflight = preflight
	waits("agent")
	preflight.mu.Lock()
	preflight.err = nil
	preflight.mu.Unlock()
	pf.svc.DriveSelfAnalysts(ctx)
	if inc := analyses.incident(t, 4); inc.State != domain.LadoSelfIncidentAnalyzing {
		t.Fatalf("incident = %+v, want started", inc)
	}
	if f := analyses.failed(); len(f) != 0 {
		t.Fatalf("failures = %+v, want none", f)
	}
	assertSelfMarked(t, logs)
}

// An analysis of a project out of LADO mode, or of an agent LADO cannot keep
// read-only, ends without a session.
func TestSelfAnalystEndsWhereItCannotRun(t *testing.T) {
	ctx := context.Background()
	t.Run("mode_off", func(t *testing.T) {
		pf, analyses, _ := newSelfAnalystFixture(t)
		if _, err := pf.store.SetLadoMode(ctx, "demo", false, pf.now); err != nil {
			t.Fatal(err)
		}
		analyses.queue(5)
		pf.svc.DriveSelfAnalysts(ctx)
		if f := analyses.failed(); len(f) != 1 || f[0].code != domain.LadoSelfAnalysisModeOff || len(pf.sessions.spawns()) != 0 {
			t.Fatalf("failures = %+v, %d spawns; want mode_off", f, len(pf.sessions.spawns()))
		}
	})
	t.Run("agent_unsupported", func(t *testing.T) {
		pf, analyses, _ := newSelfAnalystFixture(t)
		project, _, _ := pf.store.GetProject(ctx, "demo")
		project.Config.Orchestrator.Harness = domain.HarnessAider
		if err := pf.store.UpsertProject(ctx, project); err != nil {
			t.Fatal(err)
		}
		analyses.queue(5)
		pf.svc.DriveSelfAnalysts(ctx)
		if f := analyses.failed(); len(f) != 1 || f[0].code != domain.LadoSelfAnalysisAgentUnsupported || len(pf.sessions.spawns()) != 0 {
			t.Fatalf("failures = %+v, %d spawns; want agent_unsupported", f, len(pf.sessions.spawns()))
		}
	})
}

// With self-watch off, every analysis ends as disabled and the running
// session stops.
func TestSelfAnalystsEndWhenSelfWatchIsOff(t *testing.T) {
	pf, analyses, _ := newSelfAnalystFixture(t)
	ctx := context.Background()
	session := startSelfAnalyst(t, pf, analyses, 1)
	analyses.queue(2)
	analyses.mu.Lock()
	analyses.settings.Enabled = false
	analyses.mu.Unlock()
	pf.svc.DriveSelfAnalysts(ctx)
	f := analyses.failed()
	if len(f) != 2 || f[0].code != domain.LadoSelfAnalysisDisabled || f[1].code != domain.LadoSelfAnalysisDisabled {
		t.Fatalf("failures = %+v, want both disabled", f)
	}
	if !slices.Contains(pf.sessions.stops(), session) || len(pf.sessions.spawns()) != 1 {
		t.Fatalf("stops %v, %d spawns; want the running session stopped and none started", pf.sessions.stops(), len(pf.sessions.spawns()))
	}
}

// An analysis fails with its code: past the settings' timeout, its session
// ended, or its turn ended twice around a reminder without a report. Its
// session stops.
func TestSelfAnalystFailures(t *testing.T) {
	ctx := context.Background()
	t.Run("timed_out", func(t *testing.T) {
		pf, analyses, _ := newSelfAnalystFixture(t)
		analyses.settings.AnalysisTimeoutMinutes = 10
		session := startSelfAnalyst(t, pf, analyses, 1)
		pf.now = pf.now.Add(9 * time.Minute)
		pf.svc.DriveSelfAnalysts(ctx)
		if f := analyses.failed(); len(f) != 0 {
			t.Fatalf("failures = %+v before the timeout", f)
		}
		pf.now = pf.now.Add(time.Minute + time.Second)
		pf.svc.DriveSelfAnalysts(ctx)
		if f := analyses.failed(); len(f) != 1 || f[0].code != domain.LadoSelfAnalysisTimedOut || !slices.Contains(pf.sessions.stops(), session) {
			t.Fatalf("failures = %+v, stops %v", f, pf.sessions.stops())
		}
	})
	t.Run("ended_without_report", func(t *testing.T) {
		pf, analyses, _ := newSelfAnalystFixture(t)
		session := startSelfAnalyst(t, pf, analyses, 1)
		pf.sessions.end(session)
		pf.svc.DriveSelfAnalysts(ctx)
		if f := analyses.failed(); len(f) != 1 || f[0].code != domain.LadoSelfAnalysisEndedWithoutReport {
			t.Fatalf("failures = %+v", f)
		}
	})
	t.Run("no_report", func(t *testing.T) {
		pf, analyses, logs := newSelfAnalystFixture(t)
		session := startSelfAnalyst(t, pf, analyses, 9)
		pf.now = pf.now.Add(5 * time.Minute)
		pf.sessions.idle(session, pf.now.Add(-planIdleGrace+time.Second))
		pf.svc.DriveSelfAnalysts(ctx)
		if n := len(pf.sessions.messages(session)); n != 0 {
			t.Fatalf("%d reminders before the grace ended", n)
		}
		pf.now = pf.now.Add(time.Minute)
		pf.svc.DriveSelfAnalysts(ctx)
		msgs := pf.sessions.messages(session)
		if len(msgs) != 1 {
			t.Fatalf("messages = %q, want one reminder", msgs)
		}
		if blocks := shellBlocks(msgs[0]); len(blocks) != 1 || blocks[0] != domain.LadoSelfReportCommandExample(9) {
			t.Fatalf("reminder blocks = %q, want the domain's report example for incident 9", blocks)
		}
		pf.svc.DriveSelfAnalysts(ctx)
		if len(pf.sessions.messages(session)) != 1 {
			t.Fatal("reminded twice")
		}
		pf.now = pf.now.Add(time.Minute)
		pf.sessions.idle(session, pf.now)
		pf.now = pf.now.Add(planIdleGrace)
		pf.svc.DriveSelfAnalysts(ctx)
		if f := analyses.failed(); len(f) != 1 || f[0].code != domain.LadoSelfAnalysisNoReport || !slices.Contains(pf.sessions.stops(), session) {
			t.Fatalf("failures = %+v, stops %v", f, pf.sessions.stops())
		}
		assertSelfMarked(t, logs)
	})
}

// A failed attempt that self-watch queues again starts a new session with
// the next attempt's id; the failed attempt's session is not taken back.
func TestSelfAnalystRetriesWithTheNextAttempt(t *testing.T) {
	pf, analyses, _ := newSelfAnalystFixture(t)
	ctx := context.Background()
	first := startSelfAnalyst(t, pf, analyses, 1)
	// The first session is stopped and failed, but a session that had not
	// ended would be the same: it was the recorded one.
	pf.now = pf.now.Add(analyses.settings.AnalysisTimeout() + time.Second)
	pf.svc.DriveSelfAnalysts(ctx)
	if inc := analyses.incident(t, 1); inc.State != domain.LadoSelfIncidentQueued || inc.AnalysisSessionID != first {
		t.Fatalf("incident = %+v, want it queued again", inc)
	}
	pf.svc.DriveSelfAnalysts(ctx)
	inc := analyses.incident(t, 1)
	spawns := pf.sessions.spawns()
	if inc.State != domain.LadoSelfIncidentAnalyzing || inc.AnalysisAttempts != 2 || inc.AnalysisSessionID == first || len(spawns) != 2 ||
		spawns[1].ClientRequestID != domain.LadoSelfAnalystClientRequestID("demo", 1, 2) {
		t.Fatalf("incident = %+v, spawns %+v; want the second attempt started", inc, spawns)
	}
}

// An analysis whose session does not start twice fails as spawn_failed; a
// session AO started for the last attempt before a lost reply is taken.
func TestSelfAnalystSpawnFailures(t *testing.T) {
	pf, analyses, _ := newSelfAnalystFixture(t)
	ctx := context.Background()
	analyses.queue(1)
	pf.sessions.spawnErrs = []error{errors.New("boom"), errors.New("boom again")}
	pf.svc.DriveSelfAnalysts(ctx)
	if inc := analyses.incident(t, 1); inc.AnalysisAttempts != 1 || inc.State != domain.LadoSelfIncidentQueued || len(analyses.failed()) != 0 {
		t.Fatalf("incident = %+v after one failed start", inc)
	}
	pf.svc.DriveSelfAnalysts(ctx)
	if f := analyses.failed(); len(f) != 1 || f[0].code != domain.LadoSelfAnalysisSpawnFailed || f[0].detail != "boom again" {
		t.Fatalf("failures = %+v, want spawn_failed", f)
	}

	// A session AO started for the last attempt is taken, not spawned again.
	analyses.queue(2)
	cfg := ports.SpawnConfig{ProjectID: "demo", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode}
	cfg.ClientRequestID = domain.LadoSelfAnalystClientRequestID("demo", 2, 1)
	cfg.ClientRequestHash = domain.LadoSelfAnalystHash(cfg.ClientRequestID)
	session, _, _, _ := pf.sessions.Spawn(ctx, cfg)
	if _, err := analyses.BeginSelfAnalysis(ctx, 2); err != nil {
		t.Fatal(err)
	}
	spawned := len(pf.sessions.spawns())
	pf.svc.DriveSelfAnalysts(ctx)
	if inc := analyses.incident(t, 2); inc.AnalysisSessionID != session.ID || len(pf.sessions.spawns()) != spawned {
		t.Fatalf("incident = %+v, %d spawns; want the started session taken", inc, len(pf.sessions.spawns()))
	}
}

// After a restart LADO goes on watching the running analysis it finds.
func TestSelfAnalystGoesOnAfterARestart(t *testing.T) {
	pf, analyses, _ := newSelfAnalystFixture(t)
	ctx := context.Background()
	session := startSelfAnalyst(t, pf, analyses, 1)
	restarted := New(pf.svc.deps)
	restarted.SetSelfAnalyses(analyses)
	pf.now = pf.now.Add(analyses.settings.AnalysisTimeout() + time.Second)
	restarted.DriveSelfAnalysts(ctx)
	if f := analyses.failed(); len(f) != 1 || f[0].code != domain.LadoSelfAnalysisTimedOut || !slices.Contains(pf.sessions.stops(), session) {
		t.Fatalf("failures = %+v, stops %v; want the restarted loop to watch it", f, pf.sessions.stops())
	}
}

// A queue LADO cannot read changes nothing, and its warning carries the
// self-watch mark.
func TestSelfAnalystQueueReadFailure(t *testing.T) {
	pf, analyses, logs := newSelfAnalystFixture(t)
	analyses.queue(1)
	analyses.queueErr = errors.New("database is locked")
	pf.svc.DriveSelfAnalysts(context.Background())
	if len(pf.sessions.spawns()) != 0 {
		t.Fatal("an analysis started without its queue")
	}
	assertSelfMarked(t, logs)
}
