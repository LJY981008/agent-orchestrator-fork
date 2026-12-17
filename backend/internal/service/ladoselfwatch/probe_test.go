package ladoselfwatch

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// probePendingDelta is the gathered count of kind's fingerprint.
func (h *collectHarness) probePendingDelta(kind string) int {
	h.c.mu.Lock()
	defer h.c.mu.Unlock()
	n := 0
	for _, d := range h.c.pending {
		if d.Kind == kind {
			n += d.Delta
		}
	}
	return n
}

func probeEvent(source domain.LadoSelfWatchSource, key, kind string, at time.Time) domain.LadoSelfEvent {
	return domain.LadoSelfEvent{Source: source, Level: domain.LadoSelfLevelError, Key: key, Kind: kind, Location: "lado_plan_requests", At: at}
}

func TestProbeFirstCursorIsNow(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	src := domain.LadoSelfSourceLadoFailure
	h.store.probe[src] = []domain.LadoSelfEvent{probeEvent(src, "lado_plan_requests:old", "plan_failed", collectTestStart.Add(-time.Minute))}
	h.c.collectRefresh(ctx)
	h.c.collectProbe(ctx)
	if got := h.store.cursors[src]; !got.Equal(collectTestStart) {
		t.Fatalf("cursor = %v, want now", got)
	}
	if h.store.probeReads[src] != 0 || h.probePendingDelta("plan_failed") != 0 {
		t.Fatal("the first pass read the backlog")
	}
	h.store.probe[src] = append(h.store.probe[src], probeEvent(src, "lado_plan_requests:new", "plan_failed", collectTestStart.Add(time.Second)))
	h.now = collectTestStart.Add(time.Minute)
	h.c.collectProbe(ctx)
	if got := h.probePendingDelta("plan_failed"); got != 1 {
		t.Fatalf("gathered %d, want the new row only", got)
	}
	if got := h.store.cursors[src]; !got.Equal(collectTestStart.Add(time.Second)) {
		t.Fatalf("cursor = %v, want the new row's time", got)
	}
}

func TestProbeRowsAtTheCursorTimeCountOnce(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	src := domain.LadoSelfSourceAutomation
	h.store.cursors[src] = collectTestStart.Add(-time.Hour)
	t1 := collectTestStart.Add(-time.Minute)
	h.store.probe[src] = []domain.LadoSelfEvent{
		probeEvent(src, "automation_runs:a", "run failed", t1),
		probeEvent(src, "automation_runs:b", "run failed", t1),
	}
	h.c.collectRefresh(ctx)
	h.c.collectProbe(ctx)
	if got := h.probePendingDelta("run failed"); got != 2 {
		t.Fatalf("gathered %d, want 2", got)
	}
	// The next read includes t1 again, with a row that came late.
	h.store.probe[src] = append(h.store.probe[src], probeEvent(src, "automation_runs:c", "run failed", t1))
	h.c.collectProbe(ctx)
	h.c.collectProbe(ctx)
	if got := h.probePendingDelta("run failed"); got != 3 {
		t.Fatalf("gathered %d, want 3 (a and b once)", got)
	}
	if got := h.store.cursors[src]; !got.Equal(t1) {
		t.Fatalf("cursor = %v, want %v", got, t1)
	}
}

func TestProbeStoredCursorSkipsRowsAtItsTime(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	src := domain.LadoSelfSourceLadoFailure
	t0 := collectTestStart.Add(-10 * time.Minute)
	h.store.cursors[src] = t0
	h.store.probe[src] = []domain.LadoSelfEvent{
		probeEvent(src, "k:read-before-restart", "plan_failed", t0),
		probeEvent(src, "k:new", "plan_failed", t0.Add(time.Second)),
	}
	h.c.collectRefresh(ctx)
	h.c.collectProbe(ctx)
	if got := h.probePendingDelta("plan_failed"); got != 1 {
		t.Fatalf("gathered %d, want the row after the stored cursor only", got)
	}
}

func TestProbeOldCursorStartsAtNow(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	src := domain.LadoSelfSourceLadoFailure
	h.store.cursors[src] = collectTestStart.Add(-48 * time.Hour)
	h.store.probe[src] = []domain.LadoSelfEvent{probeEvent(src, "k:1", "plan_failed", collectTestStart.Add(-30*time.Hour))}
	h.c.collectRefresh(ctx)
	h.c.collectProbe(ctx)
	if h.probePendingDelta("plan_failed") != 0 || !h.store.cursors[src].Equal(collectTestStart) {
		t.Fatalf("an old cursor read the backlog (cursor %v)", h.store.cursors[src])
	}
}

func TestProbeReadsPagesAndStopsOnAStuckPage(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	src := domain.LadoSelfSourceLadoFailure
	h.store.cursors[src] = collectTestStart.Add(-time.Hour)
	for i := range probePageSize + 100 {
		at := collectTestStart.Add(-time.Hour + time.Duration(i+1)*time.Millisecond)
		h.store.probe[src] = append(h.store.probe[src], probeEvent(src, "k:"+strconv.Itoa(i), "plan_failed", at))
	}
	h.c.collectRefresh(ctx)
	h.c.collectProbe(ctx)
	if got := h.probePendingDelta("plan_failed"); got != probePageSize+100 {
		t.Fatalf("gathered %d, want %d", got, probePageSize+100)
	}

	// A whole page at one time does not loop.
	h2 := collectNewHarness(t)
	h2.store.cursors[src] = collectTestStart.Add(-time.Hour)
	at := collectTestStart.Add(-time.Minute)
	for i := range probePageSize {
		h2.store.probe[src] = append(h2.store.probe[src], probeEvent(src, "k:"+strconv.Itoa(1000+i), "plan_failed", at))
	}
	h2.c.collectRefresh(ctx)
	h2.c.collectProbe(ctx)
	if got := h2.store.probeReads[src]; got > 2 {
		t.Fatalf("reads = %d, want the pass to stop", got)
	}
	if got := h2.probePendingDelta("plan_failed"); got != probePageSize {
		t.Fatalf("gathered %d, want %d", got, probePageSize)
	}
}

func TestProbeWorkerReportsAreFiltered(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	src := domain.LadoSelfSourceWorkerReport
	h.store.cursors[src] = collectTestStart.Add(-time.Hour)
	at := collectTestStart.Add(-time.Minute)
	h.store.probe[src] = []domain.LadoSelfEvent{
		{Source: src, Level: domain.LadoSelfLevelWarn, Key: "reports:1", Kind: "report:stuck", Detail: "waiting for the review of the plan", At: at},
		{Source: src, Level: domain.LadoSelfLevelWarn, Key: "reports:2", Kind: "report:needs_input", Detail: "PreToolUse hook denied git push", At: at},
		{Source: src, Level: domain.LadoSelfLevelWarn, Key: "lado_session_watch:s-1", Kind: "stalled", At: at},
	}
	h.c.collectRefresh(ctx)
	h.c.collectProbe(ctx)
	if got := h.probePendingDelta("report:stuck"); got != 0 {
		t.Fatalf("a report without a refusal was gathered")
	}
	if h.probePendingDelta("report:needs_input") != 1 || h.probePendingDelta("stalled") != 1 {
		t.Fatal("a matching report or a stall was not gathered")
	}
}

func TestProbeSourceOffIsNotRead(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	h.store.settings.Sources = []domain.LadoSelfWatchSource{domain.LadoSelfSourceDaemonLog}
	h.c.collectRefresh(ctx)
	h.c.collectProbe(ctx)
	for _, call := range h.store.callsSnapshot() {
		if call == "LadoSelfProbeEvents" || call == "ListLadoSelfPRChecks" || call == "SetLadoSelfWatchCursor" {
			t.Fatalf("a source that is off was probed: %v", h.store.callsSnapshot())
		}
	}
}

func TestProbeSourceTurnedOffAndOnStartsAtNow(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	src := domain.LadoSelfSourceLadoFailure
	h.c.collectRefresh(ctx)
	h.c.collectProbe(ctx)
	h.store.settings.Sources = []domain.LadoSelfWatchSource{domain.LadoSelfSourceDaemonLog}
	h.c.collectRefresh(ctx)
	h.store.probe[src] = []domain.LadoSelfEvent{probeEvent(src, "k:while-off", "plan_failed", collectTestStart.Add(time.Minute))}
	h.now = collectTestStart.Add(10 * time.Minute)
	h.store.settings.Sources = domain.LadoSelfWatchSources()
	h.c.collectRefresh(ctx)
	h.c.collectProbe(ctx)
	if h.probePendingDelta("plan_failed") != 0 || !h.store.cursors[src].Equal(h.now) {
		t.Fatalf("a source turned on again read what came while it was off (cursor %v)", h.store.cursors[src])
	}
}

func TestProbeFlakyChecks(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	h.c.collectRefresh(ctx)
	pr := "https://example.test/o/r/pull/7"
	check := func(name, commit, status string) domain.LadoSelfPRCheck {
		return domain.LadoSelfPRCheck{PRURL: pr, Name: name, CommitHash: commit, Status: status, SessionID: "s-7", TaskID: "t-7"}
	}
	h.store.checks = []domain.LadoSelfPRCheck{
		check("go / backend-core", "c1", string(domain.PRCheckFailed)),
		check("frontend", "c1", string(domain.PRCheckPassed)),
	}
	h.c.collectProbe(ctx)
	if got := h.probePendingDelta("go / backend-core") + h.probePendingDelta("frontend"); got != 0 {
		t.Fatalf("gathered %d before any flake", got)
	}
	// Re-run on the same commit passes: one flake.
	h.store.checks = []domain.LadoSelfPRCheck{
		check("go / backend-core", "c1", string(domain.PRCheckPassed)),
		check("frontend", "c1", string(domain.PRCheckPassed)),
	}
	h.c.collectProbe(ctx)
	h.c.collectProbe(ctx)
	if got := h.probePendingDelta("go / backend-core"); got != 1 {
		t.Fatalf("flakes = %d, want 1", got)
	}
	// A failure fixed by a new commit is not a flake.
	h.store.checks = []domain.LadoSelfPRCheck{check("lint", "c2", string(domain.PRCheckFailed))}
	h.c.collectProbe(ctx)
	h.store.checks = []domain.LadoSelfPRCheck{check("lint", "c3", string(domain.PRCheckPassed))}
	h.c.collectProbe(ctx)
	if got := h.probePendingDelta("lint"); got != 0 {
		t.Fatalf("a pass on another commit counted as a flake")
	}
	h.c.collectFlush(ctx)
	var flake domain.LadoSelfIncident
	for _, inc := range h.store.incidents {
		if inc.Kind == "go / backend-core" {
			flake = *inc
		}
	}
	if flake.Source != domain.LadoSelfSourceCIFlake || flake.Location != probeFlakeLocation ||
		len(flake.AffectedSessions) != 1 || len(flake.AffectedTasks) != 1 {
		t.Fatalf("flake incident = %+v", flake)
	}
	if len(h.c.probe.flakes) != 1 {
		t.Fatalf("flakes remembered = %d, want only the listed check", len(h.c.probe.flakes))
	}
}
