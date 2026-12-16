package ladometrics

import (
	"context"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func mins(n float64) time.Duration { return time.Duration(n * float64(time.Minute)) }

// partWorker is a part execution of part of entry that started at start
// (minutes) and first reported done at done (minutes; negative for never).
func partWorker(entry domain.LadoQueueEntryID, part string, session domain.SessionID, start, done int) domain.LadoMetricsWorker {
	w := domain.LadoMetricsWorker{
		SessionID: session, QueueEntryID: entry, Role: domain.LadoRolePart, PartID: part, StartedAt: at(start),
		SessionFound: true, SessionTerminated: true,
	}
	if done >= 0 {
		w.FirstDoneAt = at(done)
	}
	return w
}

func mergedPart(id string, phase int, session domain.SessionID, updated int) domain.LadoMetricsPart {
	return domain.LadoMetricsPart{PartID: id, Phase: phase, State: string(domain.LadoPartMerged), SessionID: session, UpdatedAt: at(updated)}
}

// twoPhaseRun is a parts run of entry with three parts in two phases: the
// parts work 90 minutes in all, their wall clock is 60 minutes and the
// integration is approved 120 minutes after the parts started.
func twoPhaseRun(entry domain.LadoQueueEntryID) parallelInput {
	run := domain.LadoMetricsPartRun{
		QueueEntryID: entry, PartsStartedAt: at(0),
		Parts: []domain.LadoMetricsPart{
			mergedPart("a", 1, domain.SessionID(entry)+"-a", 99), // merged by its last part.merged event at 35
			mergedPart("b", 1, domain.SessionID(entry)+"-b", 40), // no part.merged event: merged at its row's update
			mergedPart("c", 2, domain.SessionID(entry)+"-c", 99), // merged at 60
		},
	}
	return parallelInput{
		runs: []domain.LadoMetricsPartRun{run},
		workers: []domain.LadoMetricsWorker{
			partWorker(entry, "a", domain.SessionID(entry)+"-a", 0, 30),
			// b's part execution is not among the workers read (only a row
			// of its session under another role is): it started at its
			// part.dispatched event.
			{SessionID: domain.SessionID(entry) + "-b", QueueEntryID: entry, Role: domain.LadoRoleMerge, PartID: "b", StartedAt: at(0), FirstDoneAt: at(30)},
			partWorker(entry, "c", domain.SessionID(entry)+"-c", 30, 60),
			{SessionID: domain.SessionID(entry) + "-int", QueueEntryID: entry, Role: domain.LadoRoleIntegration, StartedAt: at(61), FirstApprovedAt: at(120)},
		},
		events: []domain.LadoMetricsPartEvent{
			{QueueEntryID: entry, At: at(0), Action: "parts.started"},
			{QueueEntryID: entry, At: at(0), Action: "part.dispatched", Part: "b"},
			{QueueEntryID: entry, At: at(20), Action: "part.merged", Part: "a"},
			{QueueEntryID: entry, At: at(35), Action: "part.merged", Part: "a"},
			{QueueEntryID: entry, At: at(60), Action: "part.merged", Part: "c"},
		},
	}
}

func TestSummarizeParallelTwoPhaseRun(t *testing.T) {
	// A first attempt of c at 25: c starts with its first part execution,
	// work = (30-0) + (30-0) + (60-25) = 95.
	retried := twoPhaseRun("e1")
	retried.workers = append(retried.workers, partWorker("e1", "c", "e1-c-old", 25, -1))
	if got := summarizeParallel(retried, at(500)); got.MedianWork != mins(95) {
		t.Fatalf("work = %v, want 95m (a part starts with its first execution)", got.MedianWork)
	}

	got := summarizeParallel(twoPhaseRun("e1"), at(500))
	if got.PartRuns != 1 || got.CompleteRuns != 1 {
		t.Fatalf("runs = %d/%d, want 1/1", got.CompleteRuns, got.PartRuns)
	}
	if got.MedianWall != mins(60) || got.MedianWork != mins(90) {
		t.Fatalf("wall %v work %v, want 60m and 90m", got.MedianWall, got.MedianWork)
	}
	if got.MedianMultiplier != 1.5 || got.MedianPartsShare != 0.5 || got.MedianOverallMultiplier != 1.25 {
		t.Fatalf("multiplier %v share %v overall %v, want 1.5, 0.5, 1.25", got.MedianMultiplier, got.MedianPartsShare, got.MedianOverallMultiplier)
	}
	want := []PhaseBucket{
		{Phases: "1"},
		{Phases: "2", Runs: 1, MedianParts: 3, MedianWall: mins(60), MedianMultiplier: 1.5},
		{Phases: "3"},
		{Phases: "4+"},
	}
	for i := range want {
		if got.ByPhases[i] != want[i] {
			t.Fatalf("by phases = %+v, want %+v", got.ByPhases, want)
		}
	}
	// Done to merged: a 30→35, b 30→40, c 60→60.
	if got.PerPart.DoneToMerged != (Span{Count: 3, Median: mins(5)}) {
		t.Fatalf("done to merged = %+v", got.PerPart.DoneToMerged)
	}
}

func TestSummarizeParallelRunsLeftOut(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*parallelInput)
		// shared: the run stays complete but has no run total.
		shared bool
	}{
		{name: "a part not merged", change: func(in *parallelInput) { in.runs[0].Parts[2].State = string(domain.LadoPartDone) }},
		{name: "a part failed", change: func(in *parallelInput) { in.runs[0].Parts[0].State = string(domain.LadoPartFailed) }},
		{name: "no done report", change: func(in *parallelInput) { in.workers[0].FirstDoneAt = time.Time{} }},
		{name: "no part start", change: func(in *parallelInput) { in.events = in.events[2:] }},
		{name: "parts never started", change: func(in *parallelInput) { in.runs[0].PartsStartedAt = time.Time{} }},
		{name: "no integration approval", change: func(in *parallelInput) { in.workers[3].FirstApprovedAt = time.Time{} }, shared: true},
	} {
		in := twoPhaseRun("e1")
		tc.change(&in)
		got := summarizeParallel(in, at(500))
		if tc.shared {
			if got.CompleteRuns != 1 || got.MedianMultiplier != 1.5 || got.MedianPartsShare != 0 || got.MedianOverallMultiplier != 0 {
				t.Fatalf("%s: %+v, want a complete run without its share", tc.name, got)
			}
			continue
		}
		if got.PartRuns != 1 || got.CompleteRuns != 0 || got.MedianWall != 0 || got.MedianMultiplier != 0 || got.ByPhases[1].Runs != 0 {
			t.Fatalf("%s: %+v, want the run left out", tc.name, got)
		}
	}
}

func TestSummarizeParallelPhaseBuckets(t *testing.T) {
	var in parallelInput
	for i, phases := range []int{1, 3, 5, 4} {
		entry := domain.LadoQueueEntryID("e" + string(rune('a'+i)))
		run := domain.LadoMetricsPartRun{QueueEntryID: entry, PartsStartedAt: at(0)}
		for p := range phases {
			id := string(rune('a' + p))
			session := domain.SessionID(string(entry) + id)
			run.Parts = append(run.Parts, mergedPart(id, p+1, session, 20))
			in.workers = append(in.workers, partWorker(entry, id, session, 0, 10))
		}
		in.runs = append(in.runs, run)
	}
	got := summarizeParallel(in, at(500))
	runs := map[string]int{}
	for _, row := range got.ByPhases {
		runs[row.Phases] = row.Runs
	}
	if got.CompleteRuns != 4 || runs["1"] != 1 || runs["2"] != 0 || runs["3"] != 1 || runs["4+"] != 2 {
		t.Fatalf("by phases = %+v, want 1, 0, 1, 2 (five phases are 4+)", got.ByPhases)
	}
	if got.ByPhases[3].MedianParts != 4 || got.ByPhases[3].MedianWall != mins(20) || got.ByPhases[3].MedianMultiplier != 2.25 {
		t.Fatalf("4+ row = %+v, want median 4 parts (4 and 5), 20m, 2.25", got.ByPhases[3])
	}
}

func TestSummarizeParallelSerialLeavesOutEstimates(t *testing.T) {
	in := parallelInput{workers: []domain.LadoMetricsWorker{
		{SessionID: "i1", Role: domain.LadoRoleIntegration, StartedAt: at(0), PRSeenAt: at(10), VerifiedAt: at(25), FirstApprovedAt: at(40)},
		{SessionID: "i2", Role: domain.LadoRoleIntegration, StartedAt: at(0), PRSeenAt: at(5), PRSeenEstimated: true, VerifiedAt: at(50), FirstApprovedAt: at(60)},
		{SessionID: "i3", Role: domain.LadoRoleIntegration, StartedAt: at(0), PRSeenAt: at(20), VerifiedAt: at(30), VerifiedEstimated: true, FirstApprovedAt: at(35)},
		// Not integration executions.
		{SessionID: "s1", Role: domain.LadoRoleSingle, StartedAt: at(0), PRSeenAt: at(1), VerifiedAt: at(2), FirstApprovedAt: at(3)},
		// A part worker's spawn to first signal, and one without a signal.
		{SessionID: "p1", Role: domain.LadoRolePart, StartedAt: at(0), SessionCreatedAt: at(0), FirstSignalAt: at(2)},
		{SessionID: "p2", Role: domain.LadoRolePart, StartedAt: at(0), SessionCreatedAt: at(0)},
	}}
	got := summarizeParallel(in, at(500))
	want := SerialSpans{
		IntegrationToPR:    Span{Count: 2, Median: mins(15)},   // 10, 20
		PRToVerified:       Span{Count: 1, Median: mins(15)},   // 10→25
		VerifiedToApproval: Span{Count: 2, Median: mins(12.5)}, // 15, 10
	}
	if got.Serial != want {
		t.Fatalf("serial = %+v, want %+v", got.Serial, want)
	}
	if got.PerPart.SpawnToFirstSignal != (Span{Count: 1, Median: mins(2)}) {
		t.Fatalf("spawn to first signal = %+v", got.PerPart.SpawnToFirstSignal)
	}
}

func TestSummarizeParallelConcurrency(t *testing.T) {
	now := at(500)
	in := parallelInput{workers: []domain.LadoMetricsWorker{
		// [0, 60] by its done report, [30, 90] by its settlement, [120, 150]
		// by its last activity.
		{SessionID: "a", Role: domain.LadoRolePart, PartID: "a", StartedAt: at(0), FirstDoneAt: at(60), SettledAt: at(70)},
		{SessionID: "b", Role: domain.LadoRoleSingle, StartedAt: at(30), SettledAt: at(90), LastActivityAt: at(95)},
		{SessionID: "c", Role: domain.LadoRoleIntegration, StartedAt: at(120), LastActivityAt: at(150), SessionFound: true, SessionTerminated: true},
		// A resolve worker is left out.
		{SessionID: "r", Role: domain.LadoRoleMerge, StartedAt: at(0), FirstDoneAt: at(150)},
		// An ended worker without any end.
		{SessionID: "u", Role: domain.LadoRolePart, PartID: "u", StartedAt: at(10), SessionFound: true, SessionTerminated: true},
		{SessionID: "g", Role: domain.LadoRolePart, PartID: "g", StartedAt: at(10)},
	}}
	got := summarizeParallel(in, now).Concurrency
	if got != (Concurrency{AvgWorkers: 1.25, PeakWorkers: 2, Workers: 3, UnknownEnd: 2}) {
		t.Fatalf("concurrency = %+v, want avg 1.25, peak 2, 3 workers, 2 unknown ends", got)
	}

	// A live worker runs until now; runs that only touch do not overlap; a
	// merge worker of a part counts.
	in = parallelInput{workers: []domain.LadoMetricsWorker{
		{SessionID: "a", Role: domain.LadoRolePart, StartedAt: at(0), FirstDoneAt: at(60)},
		{SessionID: "m", Role: domain.LadoRoleMerge, PartID: "a", StartedAt: at(60), FirstDoneAt: at(80)},
		{SessionID: "live", Role: domain.LadoRoleIntegration, StartedAt: at(480), SessionFound: true},
	}}
	got = summarizeParallel(in, now).Concurrency
	if got != (Concurrency{AvgWorkers: 1, PeakWorkers: 1, Workers: 3}) {
		t.Fatalf("concurrency = %+v, want avg 1, peak 1, 3 workers", got)
	}
}

func TestSummarizeParallelOverlap(t *testing.T) {
	in := parallelInput{
		overlap: domain.LadoMetricsOverlap{
			RevokedByReason: map[string]int{domain.LadoCodeBaseOverlap: 2, domain.LadoIntegrationSiblingRevoked: 1, "other": 4},
			WaitingTasksNow: 3, WaitingPartsNow: 1,
		},
		blocks: blocks{
			{Kind: domain.LadoVerifyBaseBranch, Code: domain.LadoCodeBaseOverlap, End: EndFixed},
			{Kind: domain.LadoVerifyBaseBranch, Code: domain.LadoCodeBaseOverlap, End: EndOverridden},
			{Kind: domain.LadoVerifyBaseBranch, Code: "base_moved"},
			{Kind: domain.LadoVerifyCommands, Code: domain.LadoCodeBaseOverlap},
		},
	}
	got := summarizeParallel(in, at(500)).Overlap
	if got != (OverlapSummary{ApprovalsRevoked: 2, SiblingsRevoked: 1, BaseOverlapBlocks: 2, WaitingTasksNow: 3, WaitingPartsNow: 1}) {
		t.Fatalf("overlap = %+v", got)
	}
}

func TestSummarizeParallelEmpty(t *testing.T) {
	got := summarizeParallel(parallelInput{}, at(500))
	want := ParallelSummary{ByPhases: []PhaseBucket{{Phases: "1"}, {Phases: "2"}, {Phases: "3"}, {Phases: "4+"}}}
	if got.PartRuns != 0 || got.CompleteRuns != 0 || got.MedianWall != 0 || got.MedianWork != 0 || got.MedianMultiplier != 0 ||
		got.MedianPartsShare != 0 || got.MedianOverallMultiplier != 0 || got.Serial != want.Serial || got.PerPart != want.PerPart ||
		got.Overlap != want.Overlap || got.Concurrency != want.Concurrency || len(got.ByPhases) != 4 {
		t.Fatalf("empty = %+v, want zeros", got)
	}
	for i, row := range got.ByPhases {
		if row != want.ByPhases[i] {
			t.Fatalf("by phases = %+v, want %+v", got.ByPhases, want.ByPhases)
		}
	}
}

// ProjectMetrics reads the parallel facts of the period and reports a
// period with more parts runs or workers than the bounds truncated.
func TestProjectMetricsParallel(t *testing.T) {
	store := newFakeStore()
	in := twoPhaseRun("e1")
	store.partRuns, store.workers, store.partEvents = in.runs, in.workers, in.events
	store.partEvents = append(store.partEvents, domain.LadoMetricsPartEvent{QueueEntryID: "other", At: at(1), Action: "part.merged", Part: "a"})
	store.overlap = domain.LadoMetricsOverlap{RevokedByReason: map[string]int{domain.LadoIntegrationSiblingRevoked: 1}, WaitingPartsNow: 2}
	got, err := newService(store, nil).ProjectMetrics(context.Background(), "proj", 30)
	if err != nil {
		t.Fatal(err)
	}
	p := got.Parallel
	if got.Truncated || p.PartRuns != 1 || p.CompleteRuns != 1 || p.MedianMultiplier != 1.5 || p.MedianOverallMultiplier != 1.25 ||
		p.Overlap.SiblingsRevoked != 1 || p.Overlap.WaitingPartsNow != 2 || p.Concurrency.Workers != 3 || p.Concurrency.UnknownEnd != 1 {
		t.Fatalf("parallel = %+v (truncated %v)", p, got.Truncated)
	}

	for _, tc := range []struct {
		name string
		fill func(*fakeStore)
	}{
		{"parts runs", func(s *fakeStore) {
			s.partRuns = make([]domain.LadoMetricsPartRun, MaxPartRuns+1)
		}},
		{"workers", func(s *fakeStore) {
			s.workers = make([]domain.LadoMetricsWorker, MaxWorkers+1)
		}},
	} {
		store := newFakeStore()
		tc.fill(store)
		got, err := newService(store, nil).ProjectMetrics(context.Background(), "proj", 30)
		if err != nil || !got.Truncated || got.Parallel.PartRuns > MaxPartRuns {
			t.Fatalf("%s: truncated %v, part runs %d (%v)", tc.name, got.Truncated, got.Parallel.PartRuns, err)
		}
	}
}
