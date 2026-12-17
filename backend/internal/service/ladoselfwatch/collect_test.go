package ladoselfwatch

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

const collectTestProject domain.ProjectID = "ao-self"

var collectTestStart = time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)

// collectFakeStore is an in-memory CollectStore with the store's transition
// guards.
type collectFakeStore struct {
	mu sync.Mutex

	settings domain.LadoSelfWatchSettings
	enabled  bool
	ladoMode bool
	archived bool

	incidents []*domain.LadoSelfIncident
	tasks     map[domain.LadoTaskID]domain.LadoTask
	issues    int // issues filed in the last day
	analyses  int // analyses started in the last day

	probe  map[domain.LadoSelfWatchSource][]domain.LadoSelfEvent
	checks []domain.LadoSelfPRCheck

	cursors    map[domain.LadoSelfWatchSource]time.Time
	restarts   []collectFakeRestart
	calls      []string
	failAdd    error
	probeReads map[domain.LadoSelfWatchSource]int
}

type collectFakeRestart struct {
	ID       domain.LadoSelfIncidentID
	Previous domain.IssueID
}

func collectNewFakeStore() *collectFakeStore {
	s := domain.DefaultLadoSelfWatchSettings(collectTestProject)
	s.Enabled = true
	return &collectFakeStore{
		settings:   s,
		enabled:    true,
		ladoMode:   true,
		tasks:      map[domain.LadoTaskID]domain.LadoTask{},
		probe:      map[domain.LadoSelfWatchSource][]domain.LadoSelfEvent{},
		cursors:    map[domain.LadoSelfWatchSource]time.Time{},
		probeReads: map[domain.LadoSelfWatchSource]int{},
	}
}

func (f *collectFakeStore) call(name string) { f.calls = append(f.calls, name) }

func (f *collectFakeStore) callsSnapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func (f *collectFakeStore) EnabledLadoSelfWatch(context.Context) (domain.LadoSelfWatchSettings, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("EnabledLadoSelfWatch")
	if !f.enabled {
		return domain.LadoSelfWatchSettings{}, false, nil
	}
	s := f.settings
	s.Cursors = map[domain.LadoSelfWatchSource]time.Time{}
	for k, v := range f.cursors {
		s.Cursors[k] = v
	}
	return s, true, nil
}

func (f *collectFakeStore) SetLadoSelfWatchCursor(_ context.Context, project domain.ProjectID, source domain.LadoSelfWatchSource, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("SetLadoSelfWatchCursor")
	if project != f.settings.ProjectID {
		return errors.New("wrong project")
	}
	f.cursors[source] = at
	return nil
}

func (f *collectFakeStore) find(fp string) *domain.LadoSelfIncident {
	for _, inc := range f.incidents {
		if inc.Fingerprint == fp {
			return inc
		}
	}
	return nil
}

func (f *collectFakeStore) byID(id domain.LadoSelfIncidentID) *domain.LadoSelfIncident {
	for _, inc := range f.incidents {
		if inc.ID == id {
			return inc
		}
	}
	return nil
}

func (f *collectFakeStore) AddLadoSelfOccurrences(_ context.Context, d domain.LadoSelfOccurrenceDelta) (domain.LadoSelfIncident, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("AddLadoSelfOccurrences")
	if f.failAdd != nil {
		return domain.LadoSelfIncident{}, f.failAdd
	}
	inc := f.find(d.Fingerprint)
	if inc == nil {
		inc = &domain.LadoSelfIncident{
			ID: domain.LadoSelfIncidentID(len(f.incidents) + 1), ProjectID: d.Project, Fingerprint: d.Fingerprint,
			Source: d.Source, Level: d.Level, Kind: d.Kind, Location: d.Location,
			State: domain.LadoSelfIncidentCollecting, FirstSeenAt: d.FirstSeen,
		}
		f.incidents = append(f.incidents, inc)
	}
	inc.Count += d.Delta
	inc.CycleCount += d.Delta
	inc.LastSeenAt = d.LastSeen
	for _, s := range d.Samples {
		if len(inc.Samples) < domain.LadoSelfIncidentMaxSamples {
			inc.Samples = append(inc.Samples, s)
		}
	}
	inc.AffectedSessions = append(inc.AffectedSessions, d.Sessions...)
	inc.AffectedTasks = append(inc.AffectedTasks, d.Tasks...)
	return *inc, nil
}

func (f *collectFakeStore) ListLadoSelfIncidentsByState(_ context.Context, project domain.ProjectID, states []domain.LadoSelfIncidentState) ([]domain.LadoSelfIncident, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("ListLadoSelfIncidentsByState")
	var out []domain.LadoSelfIncident
	for _, inc := range f.incidents {
		if inc.ProjectID == project && slices.Contains(states, inc.State) {
			out = append(out, *inc)
		}
	}
	return out, nil
}

func (f *collectFakeStore) QueueLadoSelfIncident(_ context.Context, id domain.LadoSelfIncidentID, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("QueueLadoSelfIncident")
	inc := f.byID(id)
	if inc == nil {
		return domain.ErrLadoSelfIncidentNotFound
	}
	if inc.State != domain.LadoSelfIncidentCollecting && inc.State != domain.LadoSelfIncidentHeld {
		return domain.ErrLadoSelfIncidentChanged
	}
	inc.State, inc.Held = domain.LadoSelfIncidentQueued, domain.LadoSelfHoldNone
	return nil
}

func (f *collectFakeStore) HoldLadoSelfIncident(_ context.Context, id domain.LadoSelfIncidentID, held domain.LadoSelfHold, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("HoldLadoSelfIncident")
	inc := f.byID(id)
	if inc == nil {
		return domain.ErrLadoSelfIncidentNotFound
	}
	switch inc.State {
	case domain.LadoSelfIncidentCollecting, domain.LadoSelfIncidentQueued, domain.LadoSelfIncidentAnalyzed:
	default:
		return domain.ErrLadoSelfIncidentChanged
	}
	inc.State, inc.Held = domain.LadoSelfIncidentHeld, held
	return nil
}

func (f *collectFakeStore) RestartLadoSelfIncident(_ context.Context, id domain.LadoSelfIncidentID, previous domain.IssueID, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("RestartLadoSelfIncident")
	inc := f.byID(id)
	if inc == nil {
		return domain.ErrLadoSelfIncidentNotFound
	}
	if inc.State != domain.LadoSelfIncidentFiled && inc.State != domain.LadoSelfIncidentLinked {
		return domain.ErrLadoSelfIncidentChanged
	}
	f.restarts = append(f.restarts, collectFakeRestart{ID: id, Previous: previous})
	inc.State, inc.CycleCount, inc.PreviousIssueRef = domain.LadoSelfIncidentCollecting, 0, previous
	inc.TaskID, inc.IssueRef, inc.LinkedTaskID, inc.DuplicateOf, inc.Analysis = "", "", "", "", ""
	return nil
}

func (f *collectFakeStore) CountLadoSelfIssuesSince(context.Context, domain.ProjectID, time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("CountLadoSelfIssuesSince")
	return f.issues, nil
}

func (f *collectFakeStore) CountLadoSelfAnalysesSince(context.Context, domain.ProjectID, time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("CountLadoSelfAnalysesSince")
	return f.analyses, nil
}

func (f *collectFakeStore) LadoSelfProbeEvents(_ context.Context, source domain.LadoSelfWatchSource, from time.Time, limit int) ([]domain.LadoSelfEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("LadoSelfProbeEvents")
	f.probeReads[source]++
	rows := slices.Clone(f.probe[source])
	sort.SliceStable(rows, func(i, j int) bool {
		if !rows[i].At.Equal(rows[j].At) {
			return rows[i].At.Before(rows[j].At)
		}
		return rows[i].Key < rows[j].Key
	})
	var out []domain.LadoSelfEvent
	for _, r := range rows {
		if r.At.Before(from) {
			continue
		}
		if len(out) == limit {
			break
		}
		out = append(out, r)
	}
	return out, nil
}

func (f *collectFakeStore) ListLadoSelfPRChecks(context.Context, domain.ProjectID) ([]domain.LadoSelfPRCheck, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("ListLadoSelfPRChecks")
	return slices.Clone(f.checks), nil
}

func (f *collectFakeStore) LadoTask(_ context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("LadoTask")
	t, ok := f.tasks[id]
	return t, ok, nil
}

func (f *collectFakeStore) ListProjects(context.Context) ([]domain.ProjectRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("ListProjects")
	p := domain.ProjectRecord{ID: string(collectTestProject)}
	if f.archived {
		p.ArchivedAt = collectTestStart
	}
	return []domain.ProjectRecord{{ID: "other"}, p}, nil
}

func (f *collectFakeStore) LadoProjectSettings(_ context.Context, project domain.ProjectID) (domain.LadoProjectSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("LadoProjectSettings")
	return domain.LadoProjectSettings{ProjectID: project, LadoMode: f.ladoMode}, nil
}

// incident reads a stored incident by fingerprint.
func (f *collectFakeStore) incident(t *testing.T, fp string) domain.LadoSelfIncident {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	inc := f.find(fp)
	if inc == nil {
		t.Fatalf("no incident for %q", fp)
	}
	return *inc
}

// set changes a stored incident.
func (f *collectFakeStore) set(fp string, change func(*domain.LadoSelfIncident)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f.find(fp))
}

// collectFakeNotices is the notice outbox: it keeps one notice per key.
type collectFakeNotices struct {
	mu      sync.Mutex
	notices []domain.LadoOrchestratorNotice
}

func (n *collectFakeNotices) AddLadoOrchestratorNotice(_ context.Context, notice domain.LadoOrchestratorNotice) (bool, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, have := range n.notices {
		if have.Key == notice.Key {
			return false, nil
		}
	}
	n.notices = append(n.notices, notice)
	return true, nil
}

func (n *collectFakeNotices) all() []domain.LadoOrchestratorNotice {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.notices)
}

type collectFakeLanguage domain.LadoResponseLanguage

func (l collectFakeLanguage) ResponseLanguage(context.Context) domain.LadoResponseLanguage {
	return domain.LadoResponseLanguage(l)
}

// collectHarness is a collector on fakes, with a Tap logger and a clock the
// test moves.
type collectHarness struct {
	store   *collectFakeStore
	notices *collectFakeNotices
	tap     *Tap
	log     *slog.Logger
	logOut  *bytes.Buffer
	c       *Collector
	now     time.Time
}

func collectNewHarness(t *testing.T) *collectHarness {
	t.Helper()
	h := &collectHarness{store: collectNewFakeStore(), notices: &collectFakeNotices{}, now: collectTestStart}
	h.tap, h.log, h.logOut = tapTestLogger(slog.LevelInfo)
	h.c = NewCollector(CollectDeps{
		Store: h.store, Notices: h.notices, Tap: h.tap,
		Clock: func() time.Time { return h.now },
		Log:   h.log,
	})
	return h
}

// pump moves the Tap's queue into the collector and writes it.
func (h *collectHarness) pump(ctx context.Context) {
	h.c.collectDrain(true)
	h.c.collectFlush(ctx)
}

// onlyIncident reads the one stored incident.
func (h *collectHarness) onlyIncident(t *testing.T) domain.LadoSelfIncident {
	t.Helper()
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	if len(h.store.incidents) != 1 {
		t.Fatalf("incidents = %d, want 1", len(h.store.incidents))
	}
	return *h.store.incidents[0]
}

func collectLogSameError(log *slog.Logger, n int) {
	for i := range n {
		log.Error("store write failed", "attempt", i)
	}
}

func TestCollectQueuesAfterTheMinimumCount(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	h.c.collectRefresh(ctx)
	if !h.tap.On() {
		t.Fatal("tap is off after refresh with self-watch on")
	}
	collectLogSameError(h.log, 2)
	h.pump(ctx)
	inc := h.onlyIncident(t)
	if inc.Count != 2 || inc.State != domain.LadoSelfIncidentCollecting {
		t.Fatalf("after 2: count %d state %s", inc.Count, inc.State)
	}
	collectLogSameError(h.log, 1)
	h.pump(ctx)
	inc = h.onlyIncident(t)
	if inc.Count != 3 || inc.State != domain.LadoSelfIncidentQueued {
		t.Fatalf("after 3: count %d state %s, want 3 queued", inc.Count, inc.State)
	}
	if inc.Source != domain.LadoSelfSourceDaemonLog || inc.Level != domain.LadoSelfLevelError || inc.Kind != "store write failed" {
		t.Fatalf("incident = %+v", inc)
	}
	if want := CollectFingerprint(inc.Source, inc.Level, inc.Kind, inc.Location); inc.Fingerprint != want {
		t.Fatalf("fingerprint = %q, want %q", inc.Fingerprint, want)
	}
	if len(inc.Samples) != 3 {
		t.Fatalf("samples = %d, want 3 distinct", len(inc.Samples))
	}
}

func TestCollectWarningsNeedTheirOwnMinimum(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	h.store.settings.WarnMinCount = 4
	h.c.collectRefresh(ctx)
	for range 3 {
		h.log.Warn("slow projection")
	}
	h.pump(ctx)
	if inc := h.onlyIncident(t); inc.State != domain.LadoSelfIncidentCollecting {
		t.Fatalf("state = %s after 3 warnings", inc.State)
	}
	h.log.Warn("slow projection")
	h.pump(ctx)
	if inc := h.onlyIncident(t); inc.State != domain.LadoSelfIncidentQueued || inc.Level != domain.LadoSelfLevelWarn {
		t.Fatalf("incident = %+v, want a queued warning", inc)
	}
}

func TestCollectRecurrenceWhileTheIssueIsOpenOnlyCounts(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	h.c.collectRefresh(ctx)
	collectLogSameError(h.log, 3)
	h.pump(ctx)
	inc := h.onlyIncident(t)
	h.store.tasks["t-1"] = domain.LadoTask{ID: "t-1", IssueRef: "github:o/r#5", Issue: domain.LadoObservedIssue{State: domain.IssueOpen}}
	h.store.set(inc.Fingerprint, func(i *domain.LadoSelfIncident) {
		i.State, i.TaskID, i.IssueRef = domain.LadoSelfIncidentFiled, "t-1", "github:o/r#5"
	})
	collectLogSameError(h.log, 5)
	h.pump(ctx)
	inc = h.onlyIncident(t)
	if inc.Count != 8 || inc.State != domain.LadoSelfIncidentFiled {
		t.Fatalf("count %d state %s, want 8 filed", inc.Count, inc.State)
	}
	if len(h.store.restarts) != 0 {
		t.Fatalf("restarts = %+v while the issue is open", h.store.restarts)
	}
	if n := strings.Count(strings.Join(h.store.callsSnapshot(), ","), "QueueLadoSelfIncident"); n != 1 {
		t.Fatalf("queue calls = %d, want 1", n)
	}
}

func TestCollectRecurrenceAfterTheIssueClosedStartsANewCycle(t *testing.T) {
	for _, tc := range []struct {
		name  string
		task  domain.LadoTask
		known bool
	}{
		{"issue done", domain.LadoTask{ID: "t-1", Issue: domain.LadoObservedIssue{State: domain.IssueDone}}, true},
		{"issue cancelled", domain.LadoTask{ID: "t-1", Issue: domain.LadoObservedIssue{State: domain.IssueCancelled}}, true},
		{"task cancelled", domain.LadoTask{ID: "t-1", CancelledAt: collectTestStart}, true},
		{"after a daemon restart", domain.LadoTask{ID: "t-1", Issue: domain.LadoObservedIssue{State: domain.IssueDone}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			h := collectNewHarness(t)
			h.c.collectRefresh(ctx)
			collectLogSameError(h.log, 3)
			h.pump(ctx)
			inc := h.onlyIncident(t)
			h.store.tasks["t-1"] = tc.task
			h.store.set(inc.Fingerprint, func(i *domain.LadoSelfIncident) {
				i.State, i.TaskID, i.IssueRef = domain.LadoSelfIncidentFiled, "t-1", "github:o/r#5"
			})
			if tc.known {
				h.c.known[inc.Fingerprint] = h.store.incident(t, inc.Fingerprint)
			} else {
				clear(h.c.known)
			}
			collectLogSameError(h.log, 1)
			h.pump(ctx)
			if len(h.store.restarts) != 1 || h.store.restarts[0].Previous != "github:o/r#5" {
				t.Fatalf("restarts = %+v, want one with the closed issue", h.store.restarts)
			}
			if inc := h.onlyIncident(t); inc.State != domain.LadoSelfIncidentCollecting {
				t.Fatalf("state = %s, want collecting", inc.State)
			}
			collectLogSameError(h.log, 3)
			h.pump(ctx)
			inc = h.onlyIncident(t)
			if inc.State != domain.LadoSelfIncidentQueued || inc.PreviousIssueRef != "github:o/r#5" {
				t.Fatalf("incident = %+v, want queued with the previous issue", inc)
			}
		})
	}
}

func TestCollectIncidentLinkedToAnIssueRestartsOnlyWithATask(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	h.c.collectRefresh(ctx)
	collectLogSameError(h.log, 3)
	h.pump(ctx)
	inc := h.onlyIncident(t)
	// Linked to an issue without a card: counted only.
	h.store.set(inc.Fingerprint, func(i *domain.LadoSelfIncident) {
		i.State, i.DuplicateOf = domain.LadoSelfIncidentLinked, "github:o/r#9"
	})
	collectLogSameError(h.log, 4)
	h.pump(ctx)
	if inc := h.onlyIncident(t); inc.State != domain.LadoSelfIncidentLinked || inc.Count != 7 || len(h.store.restarts) != 0 {
		t.Fatalf("incident = %+v restarts %+v, want linked and counted", inc, h.store.restarts)
	}
	// Linked to a live task that is then cancelled: a new cycle.
	h.store.tasks["t-9"] = domain.LadoTask{ID: "t-9", IssueRef: "github:o/r#9", CancelledAt: collectTestStart}
	h.store.set(inc.Fingerprint, func(i *domain.LadoSelfIncident) { i.LinkedTaskID = "t-9" })
	collectLogSameError(h.log, 1)
	h.pump(ctx)
	if len(h.store.restarts) != 1 || h.store.restarts[0].Previous != "github:o/r#9" {
		t.Fatalf("restarts = %+v, want one with the duplicate's issue", h.store.restarts)
	}
}

func TestCollectCapHoldsAndQueuesOneNotice(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	h.store.settings.DailyIssueCap = 2
	h.store.issues = 1
	h.c.collectRefresh(ctx)
	for _, msg := range []string{"first failure", "second failure", "third failure"} {
		for range 3 {
			h.log.Error(msg)
		}
	}
	h.pump(ctx)
	h.store.mu.Lock()
	var queued, held int
	for _, inc := range h.store.incidents {
		switch {
		case inc.State == domain.LadoSelfIncidentQueued:
			queued++
		case inc.State == domain.LadoSelfIncidentHeld && inc.Held == domain.LadoSelfHoldIssueCap:
			held++
		}
	}
	h.store.mu.Unlock()
	if queued != 1 || held != 2 {
		t.Fatalf("queued %d held %d, want 1 and 2 (one issue left today)", queued, held)
	}
	notices := h.notices.all()
	if len(notices) != 1 {
		t.Fatalf("notices = %+v, want one", notices)
	}
	n := notices[0]
	if n.Key != "self_cap:ao-self:2026-12-17" || n.ProjectID != collectTestProject ||
		n.Text != domain.LadoNoticeSelfCapIn(domain.LadoResponseLanguageKorean, 2) {
		t.Fatalf("notice = %+v", n)
	}
	// More of the same: still held, still one notice.
	for range 5 {
		h.log.Error("third failure")
	}
	h.pump(ctx)
	h.c.collectReview(ctx)
	if got := len(h.notices.all()); got != 1 {
		t.Fatalf("notices = %d, want 1", got)
	}
}

func TestCollectAnalysisCapHolds(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	h.c.deps.Language = collectFakeLanguage(domain.LadoResponseLanguageEnglish)
	h.store.settings.AnalysisDailyCap = 1
	h.store.analyses = 1
	h.c.collectRefresh(ctx)
	collectLogSameError(h.log, 3)
	h.pump(ctx)
	inc := h.onlyIncident(t)
	if inc.State != domain.LadoSelfIncidentHeld || inc.Held != domain.LadoSelfHoldAnalysisCap {
		t.Fatalf("incident = %+v, want held by the analysis cap", inc)
	}
	notices := h.notices.all()
	if len(notices) != 1 || notices[0].Key != "self_analysis_cap:ao-self:2026-12-17" ||
		notices[0].Text != domain.LadoNoticeSelfAnalysisCapIn(domain.LadoResponseLanguageEnglish, 1) {
		t.Fatalf("notices = %+v", notices)
	}
}

func TestCollectReviewQueuesHeldIncidentsUnderTheCap(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	h.store.settings.DailyIssueCap = 1
	h.store.issues = 1
	h.c.collectRefresh(ctx)
	for _, msg := range []string{"capped", "analyzed already", "create failed"} {
		for range 3 {
			h.log.Error(msg)
		}
	}
	h.pump(ctx)
	h.store.mu.Lock()
	for _, inc := range h.store.incidents {
		if inc.State != domain.LadoSelfIncidentHeld {
			t.Fatalf("incident %q state %s, want held", inc.Kind, inc.State)
		}
		switch inc.Kind {
		case "analyzed already":
			inc.Analysis = "## 원인 후보"
		case "create failed":
			inc.Analysis, inc.Held = "## 원인 후보", domain.LadoSelfHoldCreateFailed
		}
	}
	h.store.issues = 0
	h.store.mu.Unlock()
	h.c.collectReview(ctx)
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	for _, inc := range h.store.incidents {
		want := domain.LadoSelfIncidentHeld
		if inc.Kind == "capped" {
			want = domain.LadoSelfIncidentQueued
		}
		if inc.State != want {
			t.Fatalf("incident %q state %s, want %s", inc.Kind, inc.State, want)
		}
	}
}

func TestCollectReviewQueuesCollectingIncidentsAtTheMinimum(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	h.c.collectRefresh(ctx)
	collectLogSameError(h.log, 2)
	h.pump(ctx)
	h.store.settings.ErrorMinCount = 2
	h.c.collectRefresh(ctx)
	h.c.collectReview(ctx)
	if inc := h.onlyIncident(t); inc.State != domain.LadoSelfIncidentQueued {
		t.Fatalf("state = %s, want queued after the minimum was lowered", inc.State)
	}
}

func TestCollectIgnoredIncidentsOnlyCount(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	h.c.collectRefresh(ctx)
	collectLogSameError(h.log, 1)
	h.pump(ctx)
	inc := h.onlyIncident(t)
	h.store.set(inc.Fingerprint, func(i *domain.LadoSelfIncident) { i.Ignored = true })
	collectLogSameError(h.log, 9)
	h.pump(ctx)
	h.c.collectReview(ctx)
	inc = h.onlyIncident(t)
	if inc.Count != 10 || inc.State != domain.LadoSelfIncidentCollecting {
		t.Fatalf("count %d state %s, want 10 collecting", inc.Count, inc.State)
	}
}

func TestCollectOffCallsNothingElse(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*collectFakeStore)
		calls []string
	}{
		{"self-watch off", func(f *collectFakeStore) { f.enabled = false }, []string{"EnabledLadoSelfWatch"}},
		{"LADO mode off", func(f *collectFakeStore) { f.ladoMode = false }, []string{"EnabledLadoSelfWatch", "LadoProjectSettings"}},
		{"project archived", func(f *collectFakeStore) { f.archived = true }, []string{"EnabledLadoSelfWatch", "LadoProjectSettings", "ListProjects"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			h := collectNewHarness(t)
			tc.setup(h.store)
			h.store.probe[domain.LadoSelfSourceLadoFailure] = []domain.LadoSelfEvent{{Kind: "x", At: collectTestStart}}
			h.c.collectRefresh(ctx)
			if h.tap.On() {
				t.Fatal("tap is on")
			}
			collectLogSameError(h.log, 5)
			h.c.collectAdd(domain.LadoSelfEvent{Source: domain.LadoSelfSourceDaemonLog, Level: domain.LadoSelfLevelError, Kind: "direct"})
			h.pump(ctx)
			h.c.collectProbe(ctx)
			h.c.collectReview(ctx)
			if got := h.store.callsSnapshot(); !slices.Equal(got, tc.calls) {
				t.Fatalf("calls = %v, want %v", got, tc.calls)
			}
		})
	}
}

func TestCollectTurningOffForgetsAndTurnsTheTapOff(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	h.c.collectRefresh(ctx)
	collectLogSameError(h.log, 2)
	h.c.collectDrain(true)
	h.store.enabled = false
	h.c.collectRefresh(ctx)
	if h.tap.On() {
		t.Fatal("tap stayed on")
	}
	h.store.enabled = true
	h.c.collectRefresh(ctx)
	h.c.collectFlush(ctx)
	if len(h.store.incidents) != 0 {
		t.Fatalf("occurrences gathered before turning off were written: %+v", h.store.incidents)
	}
}

func TestCollectSourceOffIsNotGathered(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	h.store.settings.Sources = []domain.LadoSelfWatchSource{domain.LadoSelfSourceLadoFailure}
	h.c.collectRefresh(ctx)
	if h.tap.On() {
		t.Fatal("tap is on with daemon_log off")
	}
	h.c.collectAdd(domain.LadoSelfEvent{Source: domain.LadoSelfSourceDaemonLog, Level: domain.LadoSelfLevelError, Kind: "x"})
	h.c.collectFlush(ctx)
	if len(h.store.incidents) != 0 {
		t.Fatal("an event of a source that is off was written")
	}
}

func TestCollectFailedWriteIsKeptAndItsWarningIsSelfMarked(t *testing.T) {
	ctx := context.Background()
	h := collectNewHarness(t)
	h.c.collectRefresh(ctx)
	h.store.failAdd = errors.New("database is locked")
	collectLogSameError(h.log, 3)
	h.pump(ctx)
	if !strings.Contains(h.logOut.String(), "write occurrences") {
		t.Fatalf("no warning logged: %q", h.logOut.String())
	}
	if got := tapTake(h.tap); len(got) != 0 {
		t.Fatalf("the collector's own warning reached the tap: %+v", got)
	}
	h.store.failAdd = nil
	h.c.collectFlush(ctx)
	if inc := h.onlyIncident(t); inc.Count != 3 || inc.State != domain.LadoSelfIncidentQueued {
		t.Fatalf("incident = %+v, want the kept occurrences written", inc)
	}
}

func TestCollectStartRunsAndFlushesOnStop(t *testing.T) {
	h := collectNewHarness(t)
	h.c.refreshEvery, h.c.probeEvery, h.c.flushEvery = time.Hour, time.Hour, time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	done := h.c.Start(ctx)
	deadline := time.Now().Add(5 * time.Second)
	for !h.tap.On() {
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("the collector did not turn the tap on")
		}
		time.Sleep(5 * time.Millisecond)
	}
	collectLogSameError(h.log, 3)
	h.c.Kick()
	h.c.Kick() // never blocks
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the collector did not stop")
	}
	if h.tap.On() {
		t.Fatal("tap stayed on after stop")
	}
	if inc := h.onlyIncident(t); inc.Count != 3 || inc.State != domain.LadoSelfIncidentQueued {
		t.Fatalf("incident = %+v, want 3 queued after the last write", inc)
	}
}
