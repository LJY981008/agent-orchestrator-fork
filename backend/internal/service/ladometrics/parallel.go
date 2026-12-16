package ladometrics

// The parallel efficiency of a project's parts runs (docs/LJY-PRD/TDD.md
// §5.11): how much part work a parts run did at once, how much of a run the
// parts take, what the serial stretches and the fixed cost of a part are,
// what overlaps cost and how many workers ran at once. Everything is read
// from the times LADO already keeps; medians follow the stage timings (#34,
// domain.MedianLado).

import (
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// Bounds of the parallel efficiency's reads; a period with more is reported
// truncated.
const (
	// MaxPartRuns is how many parts runs, newest first, the parallel
	// efficiency reads.
	MaxPartRuns = 500
	// MaxWorkers is how many executions of any role, newest first, the
	// parallel efficiency reads.
	MaxWorkers = 2000
)

// phaseBuckets are the rows of the by-phases table: runs with one, two,
// three, and four or more distinct phases.
var phaseBuckets = []string{"1", "2", "3", "4+"}

// ParallelSummary is the parallel efficiency of the period's parts runs.
type ParallelSummary struct {
	// PartRuns counts the period's parts runs; CompleteRuns those whose
	// parts all merged with known start, done and merge times.
	PartRuns     int
	CompleteRuns int
	// The medians over the complete runs: the parts' wall clock (parts
	// start to last part merge), their summed work (Σ done − start) and the
	// parallel multiplier (work / wall).
	MedianWall       time.Duration
	MedianWork       time.Duration
	MedianMultiplier float64
	// The medians over the complete runs whose integration got an approval:
	// the parts' share of the run (wall / run, the run being parts start to
	// the first integration approval) and the run's overall multiplier
	// ((work + run − wall) / run).
	MedianPartsShare        float64
	MedianOverallMultiplier float64
	// ByPhases has one row per phase bucket, in the order 1, 2, 3, 4+.
	ByPhases    []PhaseBucket
	Serial      SerialSpans
	PerPart     PerPartCost
	Overlap     OverlapSummary
	Concurrency Concurrency
}

// PhaseBucket is the complete runs with a number of distinct phases.
type PhaseBucket struct {
	// Phases is "1", "2", "3" or "4+".
	Phases           string
	Runs             int
	MedianParts      int
	MedianWall       time.Duration
	MedianMultiplier float64
}

// Span is the median of a stretch of time over Count samples; zero for none.
type Span struct {
	Count  int
	Median time.Duration
}

// SerialSpans are the serial stretches of integration executions: start to
// the PR seen, the PR seen to verified, verified to the first integration
// approval. Estimated times (#34) are left out.
type SerialSpans struct {
	IntegrationToPR    Span
	PRToVerified       Span
	VerifiedToApproval Span
}

// PerPartCost is the fixed cost of a part: a part worker's session creation
// to its first signal, and a part's done report to its merge.
type PerPartCost struct {
	SpawnToFirstSignal Span
	DoneToMerged       Span
}

// OverlapSummary is what overlaps cost: integration approvals revoked for a
// base overlap and as a revoked approval's sibling, base_branch blocks that
// opened for a base overlap, and the tasks and parts waiting for an overlap
// now (there is no record of past waits).
type OverlapSummary struct {
	ApprovalsRevoked  int
	SiblingsRevoked   int
	BaseOverlapBlocks int
	WaitingTasksNow   int
	WaitingPartsNow   int
}

// Concurrency is how many workers ran at once: the summed length of the
// workers' runs over the length of their union, and the most at one time.
// Resolve workers are left out; a worker that ended without a known end is
// counted in UnknownEnd and nowhere else.
type Concurrency struct {
	AvgWorkers  float64
	PeakWorkers int
	Workers     int
	UnknownEnd  int
}

// parallelInput is what the parallel efficiency reads.
type parallelInput struct {
	runs    []domain.LadoMetricsPartRun
	workers []domain.LadoMetricsWorker
	events  []domain.LadoMetricsPartEvent
	overlap domain.LadoMetricsOverlap
	// blocks are the replayed verification blocks of the top-level
	// executions.
	blocks blocks
}

type partKey struct {
	entry domain.LadoQueueEntryID
	part  string
}

// runTimes is one parts run as the medians read it.
type runTimes struct {
	phases int
	parts  int
	wall   time.Duration
	work   time.Duration
	// total is parts start to the first integration approval; zero when
	// there is none.
	total time.Duration
}

func (r runTimes) multiplier() float64 { return float64(r.work) / float64(r.wall) }

// summarizeParallel computes the parallel efficiency at now.
func summarizeParallel(in parallelInput, now time.Time) ParallelSummary {
	idx := indexParallel(in)
	out := ParallelSummary{PartRuns: len(in.runs)}

	var complete []runTimes
	var doneToMerged []time.Duration
	for _, run := range in.runs {
		times, ok, merges := idx.timeRun(run)
		doneToMerged = append(doneToMerged, merges...)
		if ok {
			complete = append(complete, times)
		}
	}
	out.CompleteRuns = len(complete)
	walls := make([]time.Duration, 0, len(complete))
	works := make([]time.Duration, 0, len(complete))
	multipliers := make([]float64, 0, len(complete))
	var shares, overall []float64
	for _, r := range complete {
		walls = append(walls, r.wall)
		works = append(works, r.work)
		multipliers = append(multipliers, r.multiplier())
		if r.total > 0 {
			shares = append(shares, float64(r.wall)/float64(r.total))
			overall = append(overall, float64(r.work+r.total-r.wall)/float64(r.total))
		}
	}
	out.MedianWall = domain.MedianLado(walls)
	out.MedianWork = domain.MedianLado(works)
	out.MedianMultiplier = medianRatio(multipliers)
	out.MedianPartsShare = medianRatio(shares)
	out.MedianOverallMultiplier = medianRatio(overall)
	out.ByPhases = byPhases(complete)

	var spawn, toPR, toVerified, toApproval []time.Duration
	for _, w := range in.workers {
		switch w.Role {
		case domain.LadoRolePart:
			spawn = appendSpan(spawn, w.SessionCreatedAt, w.FirstSignalAt)
		case domain.LadoRoleIntegration:
			prSeen, verified := w.PRSeenAt, w.VerifiedAt
			if w.PRSeenEstimated {
				prSeen = time.Time{}
			}
			if w.VerifiedEstimated {
				verified = time.Time{}
			}
			toPR = appendSpan(toPR, w.StartedAt, prSeen)
			toVerified = appendSpan(toVerified, prSeen, verified)
			toApproval = appendSpan(toApproval, verified, w.FirstApprovedAt)
		}
	}
	out.Serial = SerialSpans{IntegrationToPR: spanOf(toPR), PRToVerified: spanOf(toVerified), VerifiedToApproval: spanOf(toApproval)}
	out.PerPart = PerPartCost{SpawnToFirstSignal: spanOf(spawn), DoneToMerged: spanOf(doneToMerged)}

	out.Overlap = OverlapSummary{
		ApprovalsRevoked: in.overlap.RevokedByReason[domain.LadoCodeBaseOverlap],
		SiblingsRevoked:  in.overlap.RevokedByReason[domain.LadoIntegrationSiblingRevoked],
		WaitingTasksNow:  in.overlap.WaitingTasksNow,
		WaitingPartsNow:  in.overlap.WaitingPartsNow,
	}
	for _, b := range in.blocks {
		if b.Kind == domain.LadoVerifyBaseBranch && b.Code == domain.LadoCodeBaseOverlap {
			out.Overlap.BaseOverlapBlocks++
		}
	}
	out.Concurrency = concurrency(in.workers, now)
	return out
}

// parallelIndex holds the times of the parts runs' parts by part.
type parallelIndex struct {
	// firstStart is a part's first part execution's start.
	firstStart map[partKey]time.Time
	// firstDispatch is a part's first part.dispatched event.
	firstDispatch map[partKey]time.Time
	// lastMerge is a part's last part.merged event.
	lastMerge map[partKey]time.Time
	// firstDone is a session's first done report.
	firstDone map[domain.SessionID]time.Time
	// firstApproval is the first integration approval of an entry's
	// integration executions.
	firstApproval map[domain.LadoQueueEntryID]time.Time
}

func indexParallel(in parallelInput) parallelIndex {
	idx := parallelIndex{
		firstStart: map[partKey]time.Time{}, firstDispatch: map[partKey]time.Time{}, lastMerge: map[partKey]time.Time{},
		firstDone: map[domain.SessionID]time.Time{}, firstApproval: map[domain.LadoQueueEntryID]time.Time{},
	}
	keepFirst := func(m map[partKey]time.Time, key partKey, at time.Time) {
		if at.IsZero() {
			return
		}
		if old, ok := m[key]; !ok || at.Before(old) {
			m[key] = at
		}
	}
	for _, w := range in.workers {
		if !w.FirstDoneAt.IsZero() {
			idx.firstDone[w.SessionID] = w.FirstDoneAt
		}
		switch w.Role {
		case domain.LadoRolePart:
			keepFirst(idx.firstStart, partKey{w.QueueEntryID, w.PartID}, w.StartedAt)
		case domain.LadoRoleIntegration:
			if at := w.FirstApprovedAt; !at.IsZero() {
				if old, ok := idx.firstApproval[w.QueueEntryID]; !ok || at.Before(old) {
					idx.firstApproval[w.QueueEntryID] = at
				}
			}
		}
	}
	for _, ev := range in.events {
		key := partKey{ev.QueueEntryID, ev.Part}
		switch ev.Action {
		case "part.dispatched":
			keepFirst(idx.firstDispatch, key, ev.At)
		case "part.merged":
			if old, ok := idx.lastMerge[key]; !ok || ev.At.After(old) {
				idx.lastMerge[key] = ev.At
			}
		}
	}
	return idx
}

// timeRun times a parts run. ok is false unless every part merged with a
// known start, done report and merge, and the parts' wall clock is
// positive. merges are the done-to-merge stretches of its merged parts.
func (idx parallelIndex) timeRun(run domain.LadoMetricsPartRun) (out runTimes, ok bool, merges []time.Duration) {
	ok = !run.PartsStartedAt.IsZero() && len(run.Parts) > 0
	phases := map[int]bool{}
	var lastMerge time.Time
	for _, part := range run.Parts {
		phases[part.Phase] = true
		key := partKey{run.QueueEntryID, part.PartID}
		start, found := idx.firstStart[key]
		if !found {
			start = idx.firstDispatch[key]
		}
		var done time.Time
		if part.SessionID != "" {
			done = idx.firstDone[part.SessionID]
		}
		merged := idx.lastMerge[key]
		if part.State != string(domain.LadoPartMerged) {
			ok = false
			continue
		}
		if merged.IsZero() {
			merged = part.UpdatedAt
		}
		merges = appendSpan(merges, done, merged)
		if start.IsZero() || done.IsZero() || merged.IsZero() {
			ok = false
			continue
		}
		if done.After(start) {
			out.work += done.Sub(start)
		}
		if merged.After(lastMerge) {
			lastMerge = merged
		}
	}
	out.phases, out.parts = len(phases), len(run.Parts)
	if !ok {
		return runTimes{}, false, merges
	}
	out.wall = lastMerge.Sub(run.PartsStartedAt)
	if out.wall <= 0 {
		return runTimes{}, false, merges
	}
	if approved := idx.firstApproval[run.QueueEntryID]; !approved.IsZero() {
		if total := approved.Sub(run.PartsStartedAt); total >= out.wall {
			out.total = total
		}
	}
	return out, true, merges
}

// byPhases groups the complete runs by their number of distinct phases.
func byPhases(runs []runTimes) []PhaseBucket {
	out := make([]PhaseBucket, len(phaseBuckets))
	for i, label := range phaseBuckets {
		var parts []int
		var walls []time.Duration
		var multipliers []float64
		for _, r := range runs {
			if phaseBucket(r.phases) != label {
				continue
			}
			parts = append(parts, r.parts)
			walls = append(walls, r.wall)
			multipliers = append(multipliers, r.multiplier())
		}
		out[i] = PhaseBucket{
			Phases: label, Runs: len(parts), MedianParts: domain.MedianLado(parts),
			MedianWall: domain.MedianLado(walls), MedianMultiplier: medianRatio(multipliers),
		}
	}
	return out
}

// phaseBucket is the by-phases row of a run with n distinct phases.
func phaseBucket(n int) string {
	if n >= len(phaseBuckets) {
		return phaseBuckets[len(phaseBuckets)-1]
	}
	if n < 1 {
		n = 1
	}
	return strconv.Itoa(n)
}

// ratioScale is the precision medianRatio keeps: domain.MedianLado takes
// whole numbers.
const ratioScale = 1e6

// medianRatio is the median of ratios by the rule of domain.MedianLado, to a
// millionth; 0 for none.
func medianRatio(values []float64) float64 {
	scaled := make([]int, len(values))
	for i, v := range values {
		scaled[i] = int(math.Round(v * ratioScale))
	}
	return float64(domain.MedianLado(scaled)) / ratioScale
}

// appendSpan adds the stretch from from to to when both are known and to is
// not before from.
func appendSpan(spans []time.Duration, from, to time.Time) []time.Duration {
	if from.IsZero() || to.IsZero() || to.Before(from) {
		return spans
	}
	return append(spans, to.Sub(from))
}

func spanOf(spans []time.Duration) Span {
	return Span{Count: len(spans), Median: domain.MedianLado(spans)}
}

// resolveWorker reports whether an execution is a resolve worker: a merge
// execution of no part.
func resolveWorker(w domain.LadoMetricsWorker) bool {
	return w.Role == domain.LadoRoleMerge && w.PartID == ""
}

// workerEnd is when a worker stopped working: its first done report, else
// its settlement, else its last activity, else now while its session lives.
// ok is false for an ended worker with none of them.
func workerEnd(w domain.LadoMetricsWorker, now time.Time) (time.Time, bool) {
	for _, at := range []time.Time{w.FirstDoneAt, w.SettledAt, w.LastActivityAt} {
		if !at.IsZero() {
			return at, true
		}
	}
	if w.SessionFound && !w.SessionTerminated {
		return now, true
	}
	return time.Time{}, false
}

// concurrency measures how many workers ran at once.
func concurrency(workers []domain.LadoMetricsWorker, now time.Time) Concurrency {
	type interval struct{ start, end time.Time }
	var out Concurrency
	var intervals []interval
	for _, w := range workers {
		if resolveWorker(w) {
			continue
		}
		end, ok := workerEnd(w, now)
		if !ok {
			out.UnknownEnd++
			continue
		}
		out.Workers++
		if end.After(w.StartedAt) {
			intervals = append(intervals, interval{w.StartedAt, end})
		}
	}
	if len(intervals) == 0 {
		return out
	}
	slices.SortFunc(intervals, func(a, b interval) int { return a.start.Compare(b.start) })

	var sum, union time.Duration
	cur := intervals[0]
	for _, iv := range intervals {
		sum += iv.end.Sub(iv.start)
	}
	for _, iv := range intervals[1:] {
		if iv.start.After(cur.end) {
			union += cur.end.Sub(cur.start)
			cur = iv
			continue
		}
		if iv.end.After(cur.end) {
			cur.end = iv.end
		}
	}
	union += cur.end.Sub(cur.start)
	out.AvgWorkers = float64(sum) / float64(union)

	type edge struct {
		at    time.Time
		delta int
	}
	edges := make([]edge, 0, 2*len(intervals))
	for _, iv := range intervals {
		edges = append(edges, edge{iv.start, 1}, edge{iv.end, -1})
	}
	// An end comes before a start at the same time: the runs only touch.
	slices.SortFunc(edges, func(a, b edge) int {
		if c := a.at.Compare(b.at); c != 0 {
			return c
		}
		return a.delta - b.delta
	})
	running := 0
	for _, e := range edges {
		running += e.delta
		out.PeakWorkers = max(out.PeakWorkers, running)
	}
	return out
}
