package ladoselfwatch

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// The probes' bounds.
const (
	// probePageSize is how many rows one read of a source takes.
	probePageSize = 500
	// probeMaxPages caps the reads of one source in one pass; the rest waits
	// for the next pass.
	probeMaxPages = 20
	// probeMaxLookback is how far back a cursor may stand: an older one (the
	// daemon was down, or the source was off for long) starts again at now
	// instead of reading a backlog the developer did not watch.
	probeMaxLookback = 24 * time.Hour
	// probeFlakeLocation is the location of a flaky check's events.
	probeFlakeLocation = "pr_checks"
	// probeReportKindPrefix is the kind prefix of a worker report's events;
	// they count only when the report's note matches LadoSelfReportMatches.
	probeReportKindPrefix = "report:"
)

// probeSources are the sources read from the store's tables, in the order a
// pass reads them. ci_flake is read from the PR checks; daemon_log comes from
// the Tap.
var probeSources = []domain.LadoSelfWatchSource{
	domain.LadoSelfSourceLadoFailure,
	domain.LadoSelfSourceWorkerReport,
	domain.LadoSelfSourceAutomation,
}

// collectProbeState is what the probes remember between passes. The
// collector's lock guards it.
type collectProbeState struct {
	// cursors are the probed sources' cursors: the At of the last row read.
	cursors map[domain.LadoSelfWatchSource]time.Time
	// seen are the Keys read at a source's cursor time; a read includes that
	// time, so they are skipped once more.
	seen map[domain.LadoSelfWatchSource]map[string]struct{}
	// fromStore marks a cursor taken from the stored settings, whose keys at
	// that time are not known: rows at exactly that time are skipped.
	fromStore map[domain.LadoSelfWatchSource]bool
	// restarted marks a source whose stored cursor is not to be used: it was
	// turned off, or self-watch was, so it starts again at now.
	restarted map[domain.LadoSelfWatchSource]bool
	// on is each source's state at the last refresh.
	on map[domain.LadoSelfWatchSource]bool
	// flakes maps a check (PR, name, commit) to whether it was seen failed.
	flakes map[string]bool
}

func newCollectProbeState() collectProbeState {
	return collectProbeState{
		cursors:   map[domain.LadoSelfWatchSource]time.Time{},
		seen:      map[domain.LadoSelfWatchSource]map[string]struct{}{},
		fromStore: map[domain.LadoSelfWatchSource]bool{},
		restarted: map[domain.LadoSelfWatchSource]bool{},
		on:        map[domain.LadoSelfWatchSource]bool{},
		flakes:    map[string]bool{},
	}
}

// restartAll forgets every source's cursor: when self-watch is turned on
// again, each source starts at now.
func (p *collectProbeState) restartAll() {
	for _, s := range probeSources {
		p.restart(s)
	}
	clear(p.on)
}

func (p *collectProbeState) restart(s domain.LadoSelfWatchSource) {
	delete(p.cursors, s)
	delete(p.seen, s)
	delete(p.fromStore, s)
	p.restarted[s] = true
}

// sourcesChanged notes the sources turned off since the last refresh; one
// turned on again starts at now. A ci_flake turned off forgets its checks.
func (p *collectProbeState) sourcesChanged(settings domain.LadoSelfWatchSettings) {
	for _, s := range probeSources {
		on := settings.SourceOn(s)
		if !on && p.on[s] {
			p.restart(s)
		}
		p.on[s] = on
	}
	if !settings.SourceOn(domain.LadoSelfSourceCIFlake) {
		p.forgetFlakes()
	}
}

func (p *collectProbeState) forgetFlakes() { clear(p.flakes) }

// collectProbe reads the probed sources that are on from their cursors, and
// the self-watch project's PR checks, into pending.
func (c *Collector) collectProbe(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.active {
		return
	}
	now := c.collectNow()
	for _, s := range probeSources {
		if ctx.Err() != nil {
			return
		}
		if c.settings.SourceOn(s) {
			c.probeSource(ctx, s, now)
		}
	}
	if ctx.Err() == nil && c.settings.SourceOn(domain.LadoSelfSourceCIFlake) {
		c.probeFlakes(ctx, now)
	}
}

// probeSource reads one source's rows at or after its cursor. Rows at the
// cursor's time that were read already are skipped by Key. The first cursor,
// and one older than probeMaxLookback, is now.
func (c *Collector) probeSource(ctx context.Context, s domain.LadoSelfWatchSource, now time.Time) {
	p := &c.probe
	project := c.settings.ProjectID
	cursor, ok := p.cursors[s]
	if !ok && !p.restarted[s] {
		cursor = c.settings.Cursors[s]
		p.fromStore[s] = !cursor.IsZero()
	}
	if cursor.IsZero() || now.Sub(cursor) > probeMaxLookback {
		if err := c.deps.Store.SetLadoSelfWatchCursor(ctx, project, s, now); err != nil {
			c.collectWarn(ctx, "lado self-watch: set a probe cursor", err, "source", s)
			return
		}
		p.cursors[s] = now
		delete(p.seen, s)
		delete(p.fromStore, s)
		delete(p.restarted, s)
		return
	}
	p.cursors[s] = cursor
	delete(p.restarted, s)
	start := cursor
	for range probeMaxPages {
		rows, err := c.deps.Store.LadoSelfProbeEvents(ctx, s, cursor, probePageSize)
		if err != nil {
			c.collectWarn(ctx, "lado self-watch: read a probed source", err, "source", s)
			break
		}
		from := cursor
		for _, ev := range rows {
			if !c.probeTake(s, ev) {
				continue
			}
			c.probeAdd(s, ev)
		}
		cursor = p.cursors[s]
		if len(rows) < probePageSize {
			break
		}
		if !cursor.After(from) {
			// A whole page at one time: the next read would return it again.
			c.log.Warn("lado self-watch: a probe page did not move the cursor", "source", s, "at", cursor)
			break
		}
	}
	if !cursor.Equal(start) {
		if err := c.deps.Store.SetLadoSelfWatchCursor(ctx, project, s, cursor); err != nil {
			c.collectWarn(ctx, "lado self-watch: set a probe cursor", err, "source", s)
		}
	}
}

// probeTake moves the source's cursor past ev and reports whether ev is new:
// after the cursor, or at it with a Key not read yet.
func (c *Collector) probeTake(s domain.LadoSelfWatchSource, ev domain.LadoSelfEvent) bool {
	p := &c.probe
	cursor := p.cursors[s]
	switch {
	case ev.At.Before(cursor):
		return false
	case ev.At.Equal(cursor):
		if p.fromStore[s] {
			return false
		}
		seen := p.seen[s]
		if _, dup := seen[ev.Key]; dup {
			return false
		}
		if seen == nil {
			seen = map[string]struct{}{}
			p.seen[s] = seen
		}
		seen[ev.Key] = struct{}{}
		return true
	default:
		p.cursors[s] = ev.At
		p.seen[s] = map[string]struct{}{ev.Key: {}}
		delete(p.fromStore, s)
		return true
	}
}

// probeAdd gathers a probed row, after the worker report filter.
func (c *Collector) probeAdd(s domain.LadoSelfWatchSource, ev domain.LadoSelfEvent) {
	if ev.Source == "" {
		ev.Source = s
	}
	if ev.Source == domain.LadoSelfSourceWorkerReport && strings.HasPrefix(ev.Kind, probeReportKindPrefix) &&
		!domain.LadoSelfReportMatches(ev.Detail) {
		return
	}
	if !ev.Level.Valid() {
		ev.Level = domain.LadoSelfLevelError
	}
	c.collectAddLocked(ev)
}

// probeFlakes reads the self-watch project's open PR checks and gathers a
// check that failed and then passed on the same commit. What was seen failed
// lives in memory; a check no longer listed is forgotten.
func (c *Collector) probeFlakes(ctx context.Context, now time.Time) {
	checks, err := c.deps.Store.ListLadoSelfPRChecks(ctx, c.settings.ProjectID)
	if err != nil {
		c.collectWarn(ctx, "lado self-watch: read the PR checks", err)
		return
	}
	flakes := c.probe.flakes
	listed := make(map[string]struct{}, len(checks))
	for _, ch := range checks {
		key := ch.PRURL + "\n" + ch.Name + "\n" + ch.CommitHash
		listed[key] = struct{}{}
		switch ch.Status {
		case string(domain.PRCheckFailed):
			flakes[key] = true
		case string(domain.PRCheckPassed):
			failed := flakes[key]
			flakes[key] = false
			if !failed {
				continue
			}
			c.collectAddLocked(domain.LadoSelfEvent{
				Source:    domain.LadoSelfSourceCIFlake,
				Level:     domain.LadoSelfLevelError,
				Key:       probeFlakeLocation + ":" + strings.ReplaceAll(key, "\n", " "),
				Kind:      ch.Name,
				Location:  probeFlakeLocation,
				Detail:    tapClip("check "+strconv.Quote(ch.Name)+" failed, then passed on the same commit "+probeShortCommit(ch.CommitHash)+" of "+ch.PRURL, domain.LadoSelfEventDetailMaxBytes),
				ProjectID: c.settings.ProjectID,
				SessionID: ch.SessionID,
				TaskID:    ch.TaskID,
				At:        now,
			})
		}
	}
	for key := range flakes {
		if _, ok := listed[key]; !ok {
			delete(flakes, key)
		}
	}
}

// probeShortCommit is a commit hash's first 12 characters.
func probeShortCommit(hash string) string {
	if len(hash) > 12 {
		return hash[:12]
	}
	return hash
}
