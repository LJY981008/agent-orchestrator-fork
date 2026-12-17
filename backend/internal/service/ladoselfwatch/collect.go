package ladoselfwatch

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladologwatch"
)

// The collector's rhythm and bounds.
const (
	// collectRefreshEvery is how often the collector reads the settings and
	// the LADO mode, and turns the Tap on or off.
	collectRefreshEvery = 30 * time.Second
	// collectProbeEvery is how often it probes the stored sources and looks
	// at the held and collecting incidents again.
	collectProbeEvery = 60 * time.Second
	// collectFlushEvery is how often it writes what it gathered.
	collectFlushEvery = 10 * time.Second
	// collectStopFlush bounds the last write when the collector stops.
	collectStopFlush = 5 * time.Second
	// collectDay is the window of the daily caps.
	collectDay = 24 * time.Hour
	// collectMaxPending caps the fingerprints gathered between two writes;
	// the events of a new fingerprint beyond it are dropped and counted.
	collectMaxPending = 1000
	// collectKindMaxBytes and collectLocationMaxBytes cap what an event
	// gives the incident's kind and location.
	collectKindMaxBytes     = 512
	collectLocationMaxBytes = 256
)

// CollectStore is what the collector reads and writes: the sqlite store.
type CollectStore interface {
	// EnabledLadoSelfWatch reads the settings of the project with
	// self-watch on; false when none has it on.
	EnabledLadoSelfWatch(ctx context.Context) (domain.LadoSelfWatchSettings, bool, error)
	SetLadoSelfWatchCursor(ctx context.Context, project domain.ProjectID, source domain.LadoSelfWatchSource, at time.Time) error
	AddLadoSelfOccurrences(ctx context.Context, d domain.LadoSelfOccurrenceDelta) (domain.LadoSelfIncident, error)
	ListLadoSelfIncidentsByState(ctx context.Context, project domain.ProjectID, states []domain.LadoSelfIncidentState) ([]domain.LadoSelfIncident, error)
	QueueLadoSelfIncident(ctx context.Context, id domain.LadoSelfIncidentID, at time.Time) error
	HoldLadoSelfIncident(ctx context.Context, id domain.LadoSelfIncidentID, held domain.LadoSelfHold, at time.Time) error
	RestartLadoSelfIncident(ctx context.Context, id domain.LadoSelfIncidentID, previousIssueRef domain.IssueID, at time.Time) error
	CountLadoSelfIssuesSince(ctx context.Context, project domain.ProjectID, since time.Time) (int, error)
	CountLadoSelfAnalysesSince(ctx context.Context, project domain.ProjectID, since time.Time) (int, error)
	// LadoSelfProbeEvents reads a probed source's events at or after from,
	// in (At, Key) order.
	LadoSelfProbeEvents(ctx context.Context, source domain.LadoSelfWatchSource, from time.Time, limit int) ([]domain.LadoSelfEvent, error)
	// ListLadoSelfPRChecks reads the checks of the project's open PRs.
	ListLadoSelfPRChecks(ctx context.Context, project domain.ProjectID) ([]domain.LadoSelfPRCheck, error)
	LadoTask(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error)
	ListProjects(ctx context.Context) ([]domain.ProjectRecord, error)
	LadoProjectSettings(ctx context.Context, project domain.ProjectID) (domain.LadoProjectSettings, error)
}

// CollectNotices queues a notice for the self-watch project's orchestrator:
// the store's outbox, which drops a key it already has.
type CollectNotices interface {
	AddLadoOrchestratorNotice(ctx context.Context, n domain.LadoOrchestratorNotice) (bool, error)
}

// CollectLanguage reads the developer's response language (issue #116).
type CollectLanguage interface {
	ResponseLanguage(ctx context.Context) domain.LadoResponseLanguage
}

// CollectDeps wires a Collector.
type CollectDeps struct {
	Store   CollectStore
	Notices CollectNotices
	// Language is read each time a notice is made; nil writes Korean.
	Language CollectLanguage
	// Tap is the daemon's Tap; nil collects the probed sources only.
	Tap *Tap
	// Clock is nil for time.Now.
	Clock func() time.Time
	Log   *slog.Logger
}

// Collector turns the self-watch sources into incidents (see the package
// documentation). Start runs it; the step methods hold its lock, so they are
// safe to call from tests while it does not run.
type Collector struct {
	deps CollectDeps
	log  *slog.Logger
	kick chan struct{}

	// The intervals; tests shorten them.
	refreshEvery time.Duration
	probeEvery   time.Duration
	flushEvery   time.Duration

	mu sync.Mutex
	// active is whether self-watch, the LADO mode and the project are on;
	// settings are the self-watch project's, as last read.
	active   bool
	settings domain.LadoSelfWatchSettings
	// pending are the occurrences gathered since the last write, by
	// fingerprint.
	pending map[string]*domain.LadoSelfOccurrenceDelta
	// droppedPending counts the events dropped because pending was full.
	droppedPending int
	// known is each fingerprint's incident as the last write returned it, so
	// a filed incident whose task closed starts its new cycle before the
	// next occurrence is counted.
	known map[string]domain.LadoSelfIncident
	// probe is the probed sources' state (probe.go).
	probe collectProbeState
}

// NewCollector makes a Collector. Start runs it.
func NewCollector(deps CollectDeps) *Collector {
	if deps.Clock == nil {
		deps.Clock = time.Now
	}
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	return &Collector{
		deps:         deps,
		log:          deps.Log.With(SelfLogAttr),
		kick:         make(chan struct{}, 1),
		refreshEvery: collectRefreshEvery,
		probeEvery:   collectProbeEvery,
		flushEvery:   collectFlushEvery,
		pending:      map[string]*domain.LadoSelfOccurrenceDelta{},
		known:        map[string]domain.LadoSelfIncident{},
		probe:        newCollectProbeState(),
	}
}

// Kick makes the collector read the settings again now, as after the
// developer saved them. It never blocks.
func (c *Collector) Kick() {
	select {
	case c.kick <- struct{}{}:
	default:
	}
}

// Start runs the collector until ctx ends. The channel closes once it has
// stopped, turned the Tap off and written what it gathered.
func (c *Collector) Start(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.collectRun(ctx)
	}()
	return done
}

func (c *Collector) collectRun(ctx context.Context) {
	refresh := time.NewTicker(c.refreshEvery)
	defer refresh.Stop()
	probe := time.NewTicker(c.probeEvery)
	defer probe.Stop()
	flush := time.NewTicker(c.flushEvery)
	defer flush.Stop()
	var events <-chan domain.LadoSelfEvent
	if c.deps.Tap != nil {
		events = c.deps.Tap.Events()
	}
	c.collectRefresh(ctx)
	for {
		select {
		case <-ctx.Done():
			c.collectStop(ctx)
			return
		case <-c.kick:
			c.collectRefresh(ctx)
		case <-refresh.C:
			c.collectRefresh(ctx)
		case ev := <-events:
			c.collectAdd(ev)
		case <-flush.C:
			c.collectFlush(ctx)
		case <-probe.C:
			c.collectProbe(ctx)
			c.collectReview(ctx)
		}
	}
}

// collectStop turns the Tap off and writes what was gathered, within
// collectStopFlush of ctx's end.
func (c *Collector) collectStop(ctx context.Context) {
	if c.deps.Tap != nil {
		c.deps.Tap.SetEnabled(false)
	}
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), collectStopFlush)
	defer cancel()
	c.collectDrain(true)
	c.collectFlush(stopCtx)
}

// collectDrain takes what waits in the Tap's queue: into pending when keep
// is set and the collector is active, else away.
func (c *Collector) collectDrain(keep bool) {
	if c.deps.Tap == nil {
		return
	}
	for {
		select {
		case ev := <-c.deps.Tap.Events():
			if keep {
				c.collectAdd(ev)
			}
		default:
			return
		}
	}
}

// collectRefresh reads the settings, the LADO mode and the project, and
// turns the collector and the Tap on or off. A read that fails leaves
// everything as it was.
func (c *Collector) collectRefresh(ctx context.Context) {
	settings, ok, err := c.deps.Store.EnabledLadoSelfWatch(ctx)
	if err != nil {
		c.collectWarn(ctx, "lado self-watch: read the settings", err)
		return
	}
	active := ok && settings.Enabled
	if active {
		mode, err := c.deps.Store.LadoProjectSettings(ctx, settings.ProjectID)
		if err != nil {
			c.collectWarn(ctx, "lado self-watch: read the LADO mode", err, "project", settings.ProjectID)
			return
		}
		active = mode.LadoMode
	}
	if active {
		live, err := c.collectProjectLive(ctx, settings.ProjectID)
		if err != nil {
			c.collectWarn(ctx, "lado self-watch: list the projects", err)
			return
		}
		active = live
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !active {
		c.collectDeactivate()
		return
	}
	if c.active && settings.ProjectID != c.settings.ProjectID {
		c.collectDeactivate()
	}
	c.active = true
	c.settings = settings
	c.probe.sourcesChanged(settings)
	if c.deps.Tap != nil {
		c.deps.Tap.SetEnabled(settings.SourceOn(domain.LadoSelfSourceDaemonLog))
	}
}

// collectDeactivate turns the Tap off and forgets what was gathered. The
// caller holds the lock.
func (c *Collector) collectDeactivate() {
	if c.deps.Tap != nil {
		c.deps.Tap.SetEnabled(false)
	}
	c.collectDrain(false)
	if c.active {
		c.probe.restartAll()
	}
	c.active = false
	clear(c.pending)
	clear(c.known)
	c.droppedPending = 0
	c.probe.forgetFlakes()
}

// collectProjectLive reports whether the project exists and is not
// archived.
func (c *Collector) collectProjectLive(ctx context.Context, project domain.ProjectID) (bool, error) {
	records, err := c.deps.Store.ListProjects(ctx)
	if err != nil {
		return false, err
	}
	for _, p := range records {
		if domain.ProjectID(p.ID) == project {
			return p.ArchivedAt.IsZero(), nil
		}
	}
	return false, nil
}

// collectAdd gathers one event into pending, by fingerprint.
func (c *Collector) collectAdd(ev domain.LadoSelfEvent) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.collectAddLocked(ev)
}

func (c *Collector) collectAddLocked(ev domain.LadoSelfEvent) {
	if !c.active || !c.settings.SourceOn(ev.Source) {
		return
	}
	if !ev.Level.Valid() {
		ev.Level = domain.LadoSelfLevelError
	}
	kind := tapClip(ev.Kind, collectKindMaxBytes)
	location := tapClip(ev.Location, collectLocationMaxBytes)
	fp := CollectFingerprint(ev.Source, ev.Level, kind, location)
	d, ok := c.pending[fp]
	if !ok {
		if len(c.pending) >= collectMaxPending {
			c.droppedPending++
			return
		}
		d = &domain.LadoSelfOccurrenceDelta{
			Project:     c.settings.ProjectID,
			Fingerprint: fp,
			Source:      ev.Source,
			Level:       ev.Level,
			Kind:        kind,
			Location:    location,
			FirstSeen:   ev.At,
			LastSeen:    ev.At,
		}
		c.pending[fp] = d
	}
	d.Delta++
	if ev.At.Before(d.FirstSeen) {
		d.FirstSeen = ev.At
	}
	if ev.At.After(d.LastSeen) {
		d.LastSeen = ev.At
	}
	detail := tapClip(ev.Detail, domain.LadoSelfEventDetailMaxBytes)
	if detail != "" && len(d.Samples) < domain.LadoSelfIncidentMaxSamples && !slices.Contains(d.Samples, detail) {
		d.Samples = append(d.Samples, detail)
	}
	if ev.SessionID != "" && len(d.Sessions) < domain.LadoSelfIncidentMaxSessions && !slices.Contains(d.Sessions, ev.SessionID) {
		d.Sessions = append(d.Sessions, ev.SessionID)
	}
	if ev.TaskID != "" && len(d.Tasks) < domain.LadoSelfIncidentMaxTasks && !slices.Contains(d.Tasks, ev.TaskID) {
		d.Tasks = append(d.Tasks, ev.TaskID)
	}
}

// CollectFingerprint is a self-watch fingerprint: the log watch's
// fingerprint of the service "ao-self/<source>", the level, and the
// normalized kind and location.
func CollectFingerprint(source domain.LadoSelfWatchSource, level domain.LadoSelfEventLevel, kind, location string) string {
	return ladologwatch.Fingerprint("ao-self/"+string(source), string(level), ladologwatch.Normalize(kind+"\n"+location))
}

// collectFlush writes what was gathered, one fingerprint at a time, and
// judges each incident the write returns. A fingerprint whose write fails is
// kept for the next flush.
func (c *Collector) collectFlush(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.deps.Tap != nil {
		if n := c.deps.Tap.TakeDropped(); n > 0 {
			c.log.Warn("lado self-watch: the log tap's queue was full", "dropped", n)
		}
	}
	if c.droppedPending > 0 {
		c.log.Warn("lado self-watch: too many fingerprints between two writes", "dropped", c.droppedPending)
		c.droppedPending = 0
	}
	if !c.active || len(c.pending) == 0 {
		return
	}
	now := c.collectNow()
	budget := &collectBudget{}
	keys := make([]string, 0, len(c.pending))
	for fp := range c.pending {
		keys = append(keys, fp)
	}
	slices.Sort(keys)
	for _, fp := range keys {
		if ctx.Err() != nil {
			return
		}
		d := c.pending[fp]
		if prev, ok := c.known[fp]; ok {
			c.collectRestartIfClosed(ctx, prev, now)
		}
		inc, err := c.deps.Store.AddLadoSelfOccurrences(ctx, *d)
		if err != nil {
			c.collectWarn(ctx, "lado self-watch: write occurrences", err, "kind", d.Kind)
			continue
		}
		delete(c.pending, fp)
		if c.collectRestartIfClosed(ctx, inc, now) {
			// The occurrences came after the task closed: the new cycle has
			// started and counts from the next one.
			inc.State = domain.LadoSelfIncidentCollecting
			inc.CycleCount = 0
		}
		c.known[fp] = inc
		c.collectJudge(ctx, inc, budget, now)
	}
}

// collectRestartIfClosed starts a new cycle of a filed incident, or of one
// linked to a live task, whose task was cancelled or whose issue was closed.
// It reports whether it did. An incident linked to an issue without a card
// is not watched (a follow-up of issue #170).
func (c *Collector) collectRestartIfClosed(ctx context.Context, inc domain.LadoSelfIncident, now time.Time) bool {
	var task domain.LadoTaskID
	var previous domain.IssueID
	switch inc.State {
	case domain.LadoSelfIncidentFiled:
		task, previous = inc.TaskID, inc.IssueRef
	case domain.LadoSelfIncidentLinked:
		task, previous = inc.LinkedTaskID, inc.DuplicateOf
	}
	if task == "" {
		return false
	}
	t, ok, err := c.deps.Store.LadoTask(ctx, task)
	if err != nil {
		c.collectWarn(ctx, "lado self-watch: read an incident's task", err, "incident", inc.ID, "task", task)
		return false
	}
	if ok && t.CancelledAt.IsZero() && t.Issue.State != domain.IssueDone && t.Issue.State != domain.IssueCancelled {
		return false
	}
	if previous == "" && ok {
		previous = t.IssueRef
	}
	if err := c.deps.Store.RestartLadoSelfIncident(ctx, inc.ID, previous, now); err != nil {
		if !errors.Is(err, domain.ErrLadoSelfIncidentChanged) {
			c.collectWarn(ctx, "lado self-watch: start an incident's new cycle", err, "incident", inc.ID)
		}
		return false
	}
	return true
}

// collectBudget is what is left of the daily caps, read once per pass.
type collectBudget struct {
	loaded   bool
	issues   int
	analyses int
}

// collectLoadBudget counts the issues and analyses of the last 24 hours,
// with the incidents on their way to one: queued, analyzing and analyzed
// ones will each file an issue, and queued ones will each start an analysis.
func (c *Collector) collectLoadBudget(ctx context.Context, b *collectBudget, now time.Time) bool {
	if b.loaded {
		return true
	}
	project := c.settings.ProjectID
	since := now.Add(-collectDay)
	issues, err := c.deps.Store.CountLadoSelfIssuesSince(ctx, project, since)
	if err != nil {
		c.collectWarn(ctx, "lado self-watch: count the day's issues", err)
		return false
	}
	analyses, err := c.deps.Store.CountLadoSelfAnalysesSince(ctx, project, since)
	if err != nil {
		c.collectWarn(ctx, "lado self-watch: count the day's analyses", err)
		return false
	}
	inflight, err := c.deps.Store.ListLadoSelfIncidentsByState(ctx, project, []domain.LadoSelfIncidentState{
		domain.LadoSelfIncidentQueued, domain.LadoSelfIncidentAnalyzing, domain.LadoSelfIncidentAnalyzed,
	})
	if err != nil {
		c.collectWarn(ctx, "lado self-watch: list the incidents in analysis", err)
		return false
	}
	for _, inc := range inflight {
		issues++
		if inc.State == domain.LadoSelfIncidentQueued {
			analyses++
		}
	}
	*b = collectBudget{loaded: true, issues: issues, analyses: analyses}
	return true
}

// collectJudge queues or holds a collecting incident that reached its
// level's minimum count. An ignored incident is only counted.
func (c *Collector) collectJudge(ctx context.Context, inc domain.LadoSelfIncident, b *collectBudget, now time.Time) {
	if inc.Ignored || inc.State != domain.LadoSelfIncidentCollecting || inc.CycleCount < c.settings.MinCount(inc.Level) {
		return
	}
	c.collectGate(ctx, inc, b, now)
}

// collectGate queues an incident within the daily caps, checking the issue
// cap first and then the analysis cap; at a cap it holds the incident (one
// already held stays so) and queues one notice a day.
func (c *Collector) collectGate(ctx context.Context, inc domain.LadoSelfIncident, b *collectBudget, now time.Time) {
	if !c.collectLoadBudget(ctx, b, now) {
		return
	}
	var held domain.LadoSelfHold
	switch {
	case b.issues >= c.settings.DailyIssueCap:
		held = domain.LadoSelfHoldIssueCap
	case b.analyses >= c.settings.AnalysisDailyCap:
		held = domain.LadoSelfHoldAnalysisCap
	}
	if held == domain.LadoSelfHoldNone {
		if err := c.deps.Store.QueueLadoSelfIncident(ctx, inc.ID, now); err != nil {
			if !errors.Is(err, domain.ErrLadoSelfIncidentChanged) {
				c.collectWarn(ctx, "lado self-watch: queue an incident", err, "incident", inc.ID)
			}
			return
		}
		b.issues++
		b.analyses++
		return
	}
	if inc.State != domain.LadoSelfIncidentHeld {
		if err := c.deps.Store.HoldLadoSelfIncident(ctx, inc.ID, held, now); err != nil {
			if !errors.Is(err, domain.ErrLadoSelfIncidentChanged) {
				c.collectWarn(ctx, "lado self-watch: hold an incident", err, "incident", inc.ID)
			}
			return
		}
	}
	c.collectCapNotice(ctx, held, now)
}

// collectCapNotice queues the day's notice of a reached cap; the outbox
// keeps one per key.
func (c *Collector) collectCapNotice(ctx context.Context, held domain.LadoSelfHold, now time.Time) {
	if c.deps.Notices == nil {
		return
	}
	project := c.settings.ProjectID
	day := now.UTC().Format(time.DateOnly)
	lang := domain.LadoResponseLanguageKorean
	if c.deps.Language != nil {
		lang = c.deps.Language.ResponseLanguage(ctx)
	}
	n := domain.LadoOrchestratorNotice{ProjectID: project, OccurredAt: now}
	if held == domain.LadoSelfHoldIssueCap {
		n.Key = "self_cap:" + string(project) + ":" + day
		n.Text = domain.LadoNoticeSelfCapIn(lang, c.settings.DailyIssueCap)
	} else {
		n.Key = "self_analysis_cap:" + string(project) + ":" + day
		n.Text = domain.LadoNoticeSelfAnalysisCapIn(lang, c.settings.AnalysisDailyCap)
	}
	if _, err := c.deps.Notices.AddLadoOrchestratorNotice(ctx, n); err != nil {
		c.collectWarn(ctx, "lado self-watch: queue a cap notice", err, "key", n.Key)
	}
}

// collectReview looks at the collecting and held incidents again: a
// collecting one at its minimum (after the developer lowered it, or after a
// failed queue) and a held one without an analysis, which a cap held, are
// queued once the caps allow. A held incident with an analysis or a task is
// the service's.
func (c *Collector) collectReview(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.active {
		return
	}
	incidents, err := c.deps.Store.ListLadoSelfIncidentsByState(ctx, c.settings.ProjectID, []domain.LadoSelfIncidentState{
		domain.LadoSelfIncidentCollecting, domain.LadoSelfIncidentHeld,
	})
	if err != nil {
		c.collectWarn(ctx, "lado self-watch: list the incidents to review", err)
		return
	}
	slices.SortFunc(incidents, func(a, b domain.LadoSelfIncident) int { return cmp.Compare(a.ID, b.ID) })
	now := c.collectNow()
	budget := &collectBudget{}
	for _, inc := range incidents {
		if ctx.Err() != nil {
			return
		}
		switch inc.State {
		case domain.LadoSelfIncidentCollecting:
			c.collectJudge(ctx, inc, budget, now)
		case domain.LadoSelfIncidentHeld:
			if collectRegate(inc) {
				c.collectGate(ctx, inc, budget, now)
			}
		}
	}
}

// collectRegate reports whether the collector looks at a held incident
// again: one a cap or the LADO mode held before any analysis, not ignored.
func collectRegate(inc domain.LadoSelfIncident) bool {
	return !inc.Ignored && inc.Analysis == "" && inc.AnalysisFailure == "" && inc.TaskID == "" &&
		inc.Held != domain.LadoSelfHoldCreateFailed
}

func (c *Collector) collectNow() time.Time { return c.deps.Clock().UTC() }

// collectWarn logs a failure, unless ctx ended.
func (c *Collector) collectWarn(ctx context.Context, msg string, err error, args ...any) {
	if ctx.Err() != nil {
		return
	}
	c.log.Warn(msg, append(args, "err", err)...)
}
