package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var ladoSelfAt = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// ladoSelfDelta is a batch of one occurrence of fingerprint fp in project mer.
func ladoSelfDelta(fp string) domain.LadoSelfOccurrenceDelta {
	return domain.LadoSelfOccurrenceDelta{
		Project: "mer", Fingerprint: fp, Source: domain.LadoSelfSourceDaemonLog, Level: domain.LadoSelfLevelError,
		Kind: "lado queue: dispatch failed", Location: "ladoqueue", Delta: 1,
		FirstSeen: ladoSelfAt, LastSeen: ladoSelfAt,
	}
}

func mustAddLadoSelf(t *testing.T, s *sqlite.Store, d domain.LadoSelfOccurrenceDelta) domain.LadoSelfIncident {
	t.Helper()
	inc, err := s.AddLadoSelfOccurrences(context.Background(), d)
	if err != nil {
		t.Fatalf("AddLadoSelfOccurrences %s: %v", d.Fingerprint, err)
	}
	return inc
}

func mustReadLadoSelf(t *testing.T, s *sqlite.Store, id domain.LadoSelfIncidentID) domain.LadoSelfIncident {
	t.Helper()
	inc, ok, err := s.LadoSelfIncident(context.Background(), id)
	if err != nil || !ok {
		t.Fatalf("LadoSelfIncident %d = (%v, %v)", id, ok, err)
	}
	return inc
}

// Saving settings keeps the read cursors the collector moved, and one project
// at most has self-watch on.
func TestLadoSelfWatchSettingsKeepCursors(t *testing.T) {
	ctx := context.Background()
	s, _ := openLadoQueueStore(t)
	if _, ok, err := s.LadoSelfWatchSettings(ctx, "mer"); ok || err != nil {
		t.Fatalf("settings before saving = (%v, %v), want none", ok, err)
	}
	if _, ok, err := s.EnabledLadoSelfWatch(ctx); ok || err != nil {
		t.Fatalf("enabled before saving = (%v, %v), want none", ok, err)
	}
	want := domain.DefaultLadoSelfWatchSettings("mer")
	want.Enabled = true
	want.Sources = []domain.LadoSelfWatchSource{domain.LadoSelfSourceDaemonLog, domain.LadoSelfSourceCIFlake}
	want.Repository = "github:acme/demo"
	want.ErrorMinCount = 4
	want.RedactTerms = []string{"Example Corp"}
	want.UpdatedAt = ladoSelfAt
	want.Cursors = map[domain.LadoSelfWatchSource]time.Time{domain.LadoSelfSourceAutomation: ladoSelfAt}
	if err := s.PutLadoSelfWatchSettings(ctx, want); err != nil {
		t.Fatalf("PutLadoSelfWatchSettings: %v", err)
	}
	got, ok, err := s.LadoSelfWatchSettings(ctx, "mer")
	if err != nil || !ok {
		t.Fatalf("LadoSelfWatchSettings = (%v, %v)", ok, err)
	}
	// A new row starts with no cursors, whatever the settings carried.
	want.Cursors = map[domain.LadoSelfWatchSource]time.Time{}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("settings = %+v, want %+v", got, want)
	}

	cursor := ladoSelfAt.Add(90*time.Second + 123456789*time.Nanosecond)
	if err := s.SetLadoSelfWatchCursor(ctx, "mer", domain.LadoSelfSourceLadoFailure, cursor.In(time.FixedZone("KST", 9*3600))); err != nil {
		t.Fatalf("SetLadoSelfWatchCursor: %v", err)
	}
	if err := s.SetLadoSelfWatchCursor(ctx, "mer", domain.LadoSelfSourceAutomation, ladoSelfAt); err != nil {
		t.Fatalf("SetLadoSelfWatchCursor: %v", err)
	}
	want.Enabled = false
	want.WarnMinCount = 50
	want.Sources = nil
	want.RedactTerms = nil
	want.Cursors = map[domain.LadoSelfWatchSource]time.Time{domain.LadoSelfSourceLadoFailure: ladoSelfAt}
	if err := s.PutLadoSelfWatchSettings(ctx, want); err != nil {
		t.Fatalf("PutLadoSelfWatchSettings again: %v", err)
	}
	got, _, err = s.LadoSelfWatchSettings(ctx, "mer")
	if err != nil {
		t.Fatal(err)
	}
	wantCursors := map[domain.LadoSelfWatchSource]time.Time{
		domain.LadoSelfSourceLadoFailure: cursor, domain.LadoSelfSourceAutomation: ladoSelfAt,
	}
	if !reflect.DeepEqual(got.Cursors, wantCursors) {
		t.Fatalf("cursors after saving again = %v, want %v", got.Cursors, wantCursors)
	}
	if got.Enabled || got.WarnMinCount != 50 || got.Sources == nil || len(got.Sources) != 0 || got.RedactTerms == nil {
		t.Fatalf("settings after saving again = %+v", got)
	}

	other := domain.DefaultLadoSelfWatchSettings("ops")
	other.Enabled = true
	if err := s.PutLadoSelfWatchSettings(ctx, other); err != nil {
		t.Fatalf("turning ops on while mer is off: %v", err)
	}
	mine := domain.DefaultLadoSelfWatchSettings("mer")
	mine.Enabled = true
	if err := s.PutLadoSelfWatchSettings(ctx, mine); !errors.Is(err, domain.ErrLadoSelfWatchTaken) {
		t.Fatalf("turning mer on while ops is on = %v, want ErrLadoSelfWatchTaken", err)
	}
	// Saving the project that has it on is not taken.
	other.DailyIssueCap = 5
	if err := s.PutLadoSelfWatchSettings(ctx, other); err != nil {
		t.Fatalf("saving ops again: %v", err)
	}
	on, ok, err := s.EnabledLadoSelfWatch(ctx)
	if err != nil || !ok || on.ProjectID != "ops" || on.DailyIssueCap != 5 {
		t.Fatalf("EnabledLadoSelfWatch = %+v, %v, %v; want ops", on, ok, err)
	}
	if err := s.SetLadoSelfWatchCursor(ctx, "none", domain.LadoSelfSourceAutomation, ladoSelfAt); err == nil {
		t.Fatal("a cursor of a project with no settings was set")
	}
	if err := s.SetLadoSelfWatchCursor(ctx, "mer", "syslog", ladoSelfAt); err == nil {
		t.Fatal("a cursor of an unknown source was set")
	}
}

// Occurrences of one fingerprint add up in one incident; the samples,
// sessions and tasks drop repeats and empty values, keep the stored ones
// first and stop at their caps.
func TestLadoSelfOccurrencesCapAndDedupe(t *testing.T) {
	s, _ := openLadoQueueStore(t)
	first := ladoSelfDelta("fp")
	first.Delta = 3
	first.FirstSeen, first.LastSeen = ladoSelfAt, ladoSelfAt.Add(time.Minute)
	first.Samples = []string{"s1", "s2", "s1", "", "s3"}
	for i := range 15 {
		first.Sessions = append(first.Sessions, domain.SessionID(fmt.Sprintf("sess-%02d", i)))
		first.Tasks = append(first.Tasks, domain.LadoTaskID(fmt.Sprintf("task-%02d", i)))
	}
	inc := mustAddLadoSelf(t, s, first)
	if inc.ID == 0 || inc.State != domain.LadoSelfIncidentCollecting || inc.Count != 3 || inc.CycleCount != 3 ||
		!inc.CycleStartedAt.Equal(ladoSelfAt) || !slices.Equal(inc.Samples, []string{"s1", "s2", "s3"}) ||
		len(inc.AffectedSessions) != 15 || len(inc.AffectedTasks) != 15 {
		t.Fatalf("new incident = %+v", inc)
	}

	second := ladoSelfDelta("fp")
	second.Delta = 2
	second.FirstSeen, second.LastSeen = ladoSelfAt.Add(-time.Hour), ladoSelfAt.Add(time.Hour)
	second.Kind = "another wording"
	second.Samples = []string{"s3", "s4", "s5", "s6", "s7"}
	for i := 10; i < 30; i++ {
		second.Sessions = append(second.Sessions, domain.SessionID(fmt.Sprintf("sess-%02d", i)))
		second.Tasks = append(second.Tasks, domain.LadoTaskID(fmt.Sprintf("task-%02d", i)))
	}
	got := mustAddLadoSelf(t, s, second)
	if got.ID != inc.ID || got.Count != 5 || got.CycleCount != 5 || got.Kind != first.Kind {
		t.Fatalf("incident after the second batch = %+v", got)
	}
	if !got.FirstSeenAt.Equal(ladoSelfAt.Add(-time.Hour)) || !got.LastSeenAt.Equal(ladoSelfAt.Add(time.Hour)) ||
		!got.CycleStartedAt.Equal(ladoSelfAt) {
		t.Fatalf("seen times = %v %v %v", got.FirstSeenAt, got.LastSeenAt, got.CycleStartedAt)
	}
	if want := []string{"s1", "s2", "s3", "s4", "s5"}; !slices.Equal(got.Samples, want) {
		t.Fatalf("samples = %v, want %v", got.Samples, want)
	}
	if len(got.AffectedSessions) != domain.LadoSelfIncidentMaxSessions || got.AffectedSessions[0] != "sess-00" ||
		got.AffectedSessions[19] != "sess-19" {
		t.Fatalf("sessions = %v", got.AffectedSessions)
	}
	if len(got.AffectedTasks) != domain.LadoSelfIncidentMaxTasks || got.AffectedTasks[19] != "task-19" {
		t.Fatalf("tasks = %v", got.AffectedTasks)
	}
	if read := mustReadLadoSelf(t, s, inc.ID); !reflect.DeepEqual(read, got) {
		t.Fatalf("read back = %+v, want %+v", read, got)
	}

	// The same fingerprint of another project is another incident.
	elsewhere := ladoSelfDelta("fp")
	elsewhere.Project = "ops"
	if other := mustAddLadoSelf(t, s, elsewhere); other.ID == inc.ID || other.Count != 1 {
		t.Fatalf("incident of ops = %+v", other)
	}
	for name, d := range map[string]domain.LadoSelfOccurrenceDelta{
		"no fingerprint":   {Project: "mer", Source: domain.LadoSelfSourceDaemonLog, Level: domain.LadoSelfLevelWarn, Delta: 1},
		"an unknown level": {Project: "mer", Fingerprint: "x", Source: domain.LadoSelfSourceDaemonLog, Level: "info", Delta: 1},
		"a negative delta": {Project: "mer", Fingerprint: "x", Source: domain.LadoSelfSourceDaemonLog, Level: domain.LadoSelfLevelWarn, Delta: -1},
	} {
		if _, err := s.AddLadoSelfOccurrences(context.Background(), d); err == nil {
			t.Errorf("%s was added", name)
		}
	}
}

// An incident moves only along the state machine: a change from another
// state is ErrLadoSelfIncidentChanged, a missing incident
// ErrLadoSelfIncidentNotFound.
func TestLadoSelfIncidentTransitions(t *testing.T) {
	ctx := context.Background()
	s, _ := openLadoQueueStore(t)
	seedProject(t, s, "mer")
	task := mustCreateLadoTask(t, s, pendingLadoTask("lado-task-self"))
	inc := mustAddLadoSelf(t, s, ladoSelfDelta("fp"))
	id := inc.ID
	at := ladoSelfAt.Add(time.Hour)
	changed := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, domain.ErrLadoSelfIncidentChanged) {
			t.Fatalf("%s = %v, want ErrLadoSelfIncidentChanged", name, err)
		}
	}
	state := func(want domain.LadoSelfIncidentState) domain.LadoSelfIncident {
		t.Helper()
		got := mustReadLadoSelf(t, s, id)
		if got.State != want {
			t.Fatalf("state = %s, want %s", got.State, want)
		}
		return got
	}

	if _, err := s.BeginLadoSelfAnalysis(ctx, id, at); err == nil {
		t.Fatal("a collecting incident began an analysis")
	} else {
		changed("begin collecting", err)
	}
	changed("link collecting", s.LinkLadoSelfIncidentIssue(ctx, id, task.ID, "", at))
	changed("restart collecting", s.RestartLadoSelfIncident(ctx, id, "", at))
	if err := s.HoldLadoSelfIncident(ctx, id, domain.LadoSelfHoldNone, at); err == nil {
		t.Fatal("a hold without a reason was accepted")
	}
	if err := s.HoldLadoSelfIncident(ctx, id, domain.LadoSelfHoldAnalysisCap, at); err != nil {
		t.Fatal(err)
	}
	if got := state(domain.LadoSelfIncidentHeld); got.Held != domain.LadoSelfHoldAnalysisCap || !got.HeldAt.Equal(at) {
		t.Fatalf("held incident = %+v", got)
	}
	if err := s.QueueLadoSelfIncident(ctx, id, at); err != nil {
		t.Fatal(err)
	}
	if got := state(domain.LadoSelfIncidentQueued); got.Held != "" || !got.HeldAt.IsZero() || !got.UpdatedAt.Equal(at) {
		t.Fatalf("queued incident = %+v", got)
	}
	changed("queue queued", s.QueueLadoSelfIncident(ctx, id, at))

	attempt, err := s.BeginLadoSelfAnalysis(ctx, id, at)
	if err != nil || attempt != 1 {
		t.Fatalf("BeginLadoSelfAnalysis = %d, %v; want 1", attempt, err)
	}
	changed("hold analysing", s.HoldLadoSelfIncident(ctx, id, domain.LadoSelfHoldIssueCap, at))
	changed("session of another attempt", s.SetLadoSelfAnalysisSession(ctx, id, 2, "sess-a"))
	if err := s.SetLadoSelfAnalysisSession(ctx, id, 1, "sess-a"); err != nil {
		t.Fatal(err)
	}
	refs := []domain.IssueID{"github:acme/demo#3", "github:acme/demo#5"}
	changed("candidates of another attempt", s.SetLadoSelfDuplicateCandidates(ctx, id, 2, refs))
	if err := s.SetLadoSelfDuplicateCandidates(ctx, id, 1, refs); err != nil {
		t.Fatal(err)
	}
	got := state(domain.LadoSelfIncidentAnalyzing)
	if got.AnalysisSessionID != "sess-a" || !slices.Equal(got.DuplicateCandidates, refs) || !got.AnalysisStartedAt.Equal(at) {
		t.Fatalf("analysing incident = %+v", got)
	}
	changed("finish by another session", s.FinishLadoSelfAnalysis(ctx, id, "sess-b", domain.LadoSelfAnalysisReport{Body: "x"}, at))
	changed("finish of another incident", s.FinishLadoSelfAnalysis(ctx, id, "sess-a", domain.LadoSelfAnalysisReport{Incident: id + 1, Body: "x"}, at))

	// The first failure queues the incident again; the next attempt starts
	// clean.
	if err := s.FailLadoSelfAnalysis(ctx, id, domain.LadoSelfAnalysisTimedOut, at); err != nil {
		t.Fatal(err)
	}
	if got := state(domain.LadoSelfIncidentQueued); got.AnalysisFailure != domain.LadoSelfAnalysisTimedOut || got.AnalysisAttempts != 1 {
		t.Fatalf("incident after a failure = %+v", got)
	}
	later := at.Add(time.Hour)
	if attempt, err := s.BeginLadoSelfAnalysis(ctx, id, later); err != nil || attempt != 2 {
		t.Fatalf("second BeginLadoSelfAnalysis = %d, %v; want 2", attempt, err)
	}
	got = state(domain.LadoSelfIncidentAnalyzing)
	if got.AnalysisSessionID != "" || len(got.DuplicateCandidates) != 0 || got.AnalysisFailure != "" || !got.AnalysisStartedAt.Equal(later) {
		t.Fatalf("second attempt = %+v", got)
	}
	// The last failure leaves an analyzed incident with the failure only.
	if err := s.FailLadoSelfAnalysis(ctx, id, domain.LadoSelfAnalysisNoReport, later); err != nil {
		t.Fatal(err)
	}
	if got := state(domain.LadoSelfIncidentAnalyzed); got.AnalysisFailure != domain.LadoSelfAnalysisNoReport || got.Analysis != "" {
		t.Fatalf("incident after the last failure = %+v", got)
	}
	changed("fail analyzed", s.FailLadoSelfAnalysis(ctx, id, domain.LadoSelfAnalysisNoReport, later))

	// A task waiting for its issue files the incident with no ref; the ref is
	// filled in once and never replaced.
	if err := s.HoldLadoSelfIncident(ctx, id, domain.LadoSelfHoldCreateFailed, later); err != nil {
		t.Fatal(err)
	}
	if err := s.LinkLadoSelfIncidentIssue(ctx, id, task.ID, "", later); err != nil {
		t.Fatalf("filing with a waiting task: %v", err)
	}
	got = state(domain.LadoSelfIncidentFiled)
	if got.TaskID != task.ID || got.IssueRef != "" || got.Held != "" || !got.IssueCreatedAt.Equal(later) {
		t.Fatalf("filed incident = %+v", got)
	}
	changed("filling with another task", s.LinkLadoSelfIncidentIssue(ctx, id, "lado-task-other", "github:acme/demo#7", later))
	// Filing again with no ref is the same link, not a change.
	if err := s.LinkLadoSelfIncidentIssue(ctx, id, task.ID, "", later.Add(time.Minute)); err != nil {
		t.Fatalf("filing again with no ref: %v", err)
	}
	if err := s.LinkLadoSelfIncidentIssue(ctx, id, task.ID, "github:acme/demo#7", later.Add(time.Hour)); err != nil {
		t.Fatalf("filling the ref: %v", err)
	}
	if got := state(domain.LadoSelfIncidentFiled); got.IssueRef != "github:acme/demo#7" || !got.IssueCreatedAt.Equal(later) {
		t.Fatalf("incident after filling the ref = %+v", got)
	}
	changed("replacing the ref", s.LinkLadoSelfIncidentIssue(ctx, id, task.ID, "github:acme/demo#8", later))
	if err := s.LinkLadoSelfIncidentIssue(ctx, id, task.ID, "github:acme/demo#7", later); err != nil {
		t.Fatalf("filling the same ref again: %v", err)
	}
	changed("queue filed", s.QueueLadoSelfIncident(ctx, id, later))
	changed("duplicate of filed", s.LinkLadoSelfIncidentDuplicate(ctx, id, "", later))

	// A new cycle forgets the work and keeps the previous issue.
	mustAddLadoSelf(t, s, ladoSelfDelta("fp"))
	restart := later.Add(24 * time.Hour)
	if err := s.RestartLadoSelfIncident(ctx, id, "github:acme/demo#7", restart); err != nil {
		t.Fatal(err)
	}
	got = state(domain.LadoSelfIncidentCollecting)
	if got.CycleCount != 0 || got.Count != 2 || !got.CycleStartedAt.Equal(restart) || got.TaskID != "" || got.IssueRef != "" ||
		got.PreviousIssueRef != "github:acme/demo#7" || got.AnalysisAttempts != 0 || got.AnalysisFailure != "" ||
		!got.IssueCreatedAt.Equal(later) {
		t.Fatalf("restarted incident = %+v", got)
	}

	// A duplicate of an open issue with no card links with no task.
	dup := mustAddLadoSelf(t, s, ladoSelfDelta("fp-dup")).ID
	if err := s.QueueLadoSelfIncident(ctx, dup, at); err != nil {
		t.Fatal(err)
	}
	if attempt, err := s.BeginLadoSelfAnalysis(ctx, dup, at); err != nil || attempt != 1 {
		t.Fatalf("BeginLadoSelfAnalysis dup = %d, %v", attempt, err)
	}
	if err := s.SetLadoSelfAnalysisSession(ctx, dup, 1, "sess-d"); err != nil {
		t.Fatal(err)
	}
	report := domain.LadoSelfAnalysisReport{Incident: dup, DuplicateOf: "github:acme/demo#5", UpstreamCandidate: true, Body: "## cause"}
	if err := s.FinishLadoSelfAnalysis(ctx, dup, "sess-d", report, at); err != nil {
		t.Fatal(err)
	}
	if got := mustReadLadoSelf(t, s, dup); got.State != domain.LadoSelfIncidentAnalyzed || got.Analysis != "## cause" ||
		got.DuplicateOf != report.DuplicateOf || !got.UpstreamCandidate || !got.AnalysisFinishedAt.Equal(at) {
		t.Fatalf("analyzed incident = %+v", got)
	}
	if err := s.LinkLadoSelfIncidentDuplicate(ctx, dup, "", at); err != nil {
		t.Fatalf("linking to an issue with no card: %v", err)
	}
	if got := mustReadLadoSelf(t, s, dup); got.State != domain.LadoSelfIncidentLinked || got.LinkedTaskID != "" {
		t.Fatalf("linked incident = %+v", got)
	}
	changed("link linked again", s.LinkLadoSelfIncidentDuplicate(ctx, dup, task.ID, at))
	if err := s.RestartLadoSelfIncident(ctx, dup, "github:acme/demo#5", at); err != nil {
		t.Fatalf("restarting a linked incident: %v", err)
	}
	if got := mustReadLadoSelf(t, s, dup); got.State != domain.LadoSelfIncidentCollecting || got.DuplicateOf != "" || got.Analysis != "" {
		t.Fatalf("restarted linked incident = %+v", got)
	}

	missing := domain.LadoSelfIncidentID(999)
	for name, err := range map[string]error{
		"queue":     s.QueueLadoSelfIncident(ctx, missing, at),
		"hold":      s.HoldLadoSelfIncident(ctx, missing, domain.LadoSelfHoldIssueCap, at),
		"link":      s.LinkLadoSelfIncidentIssue(ctx, missing, task.ID, "", at),
		"duplicate": s.LinkLadoSelfIncidentDuplicate(ctx, missing, "", at),
		"restart":   s.RestartLadoSelfIncident(ctx, missing, "", at),
		"auto plan": s.SetLadoSelfAutoPlan(ctx, missing, at, ""),
	} {
		if !errors.Is(err, domain.ErrLadoSelfIncidentNotFound) {
			t.Errorf("%s of a missing incident = %v, want ErrLadoSelfIncidentNotFound", name, err)
		}
	}
	if _, ok, err := s.LadoSelfIncident(ctx, missing); ok || err != nil {
		t.Errorf("LadoSelfIncident of a missing incident = (%v, %v)", ok, err)
	}
}

// The lists split open incidents from the settled ones; the day's counts are
// per incident; ignoring is per project.
func TestLadoSelfIncidentListsCountsIgnored(t *testing.T) {
	ctx := context.Background()
	s, _ := openLadoQueueStore(t)
	seedProject(t, s, "mer")
	task := mustCreateLadoTask(t, s, pendingLadoTask("lado-task-self"))
	var ids []domain.LadoSelfIncidentID
	for i := range 4 {
		d := ladoSelfDelta(fmt.Sprintf("fp-%d", i))
		d.FirstSeen, d.LastSeen = ladoSelfAt.Add(time.Duration(i)*time.Minute), ladoSelfAt.Add(time.Duration(i)*time.Minute)
		ids = append(ids, mustAddLadoSelf(t, s, d).ID)
	}
	file := func(id domain.LadoSelfIncidentID, at time.Time) {
		t.Helper()
		if err := s.QueueLadoSelfIncident(ctx, id, at); err != nil {
			t.Fatal(err)
		}
		if _, err := s.BeginLadoSelfAnalysis(ctx, id, at); err != nil {
			t.Fatal(err)
		}
		if err := s.SetLadoSelfAnalysisSession(ctx, id, 1, "sess"); err != nil {
			t.Fatal(err)
		}
		if err := s.FinishLadoSelfAnalysis(ctx, id, "sess", domain.LadoSelfAnalysisReport{Body: "b"}, at); err != nil {
			t.Fatal(err)
		}
		if err := s.LinkLadoSelfIncidentIssue(ctx, id, task.ID, "", at); err != nil {
			t.Fatal(err)
		}
	}
	file(ids[0], ladoSelfAt)
	file(ids[1], ladoSelfAt.Add(2*time.Hour))
	if err := s.HoldLadoSelfIncident(ctx, ids[2], domain.LadoSelfHoldIssueCap, ladoSelfAt); err != nil {
		t.Fatal(err)
	}
	mustAddLadoSelf(t, s, domain.LadoSelfOccurrenceDelta{Project: "ops", Fingerprint: "fp-0", Source: domain.LadoSelfSourceAutomation,
		Level: domain.LadoSelfLevelWarn, Delta: 1, FirstSeen: ladoSelfAt})

	idsOf := func(list []domain.LadoSelfIncident) []domain.LadoSelfIncidentID {
		out := make([]domain.LadoSelfIncidentID, 0, len(list))
		for _, inc := range list {
			out = append(out, inc.ID)
		}
		return out
	}
	list, err := s.ListLadoSelfIncidents(ctx, "mer", 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := []domain.LadoSelfIncidentID{ids[3], ids[2], ids[1]}; !slices.Equal(idsOf(list), want) {
		t.Fatalf("ListLadoSelfIncidents = %v, want %v", idsOf(list), want)
	}
	if list, err := s.ListLadoSelfIncidents(ctx, "mer", 0); err != nil || len(list) != 2 {
		t.Fatalf("ListLadoSelfIncidents with no others = %v, %v", idsOf(list), err)
	}
	byState, err := s.ListLadoSelfIncidentsByState(ctx, "mer", []domain.LadoSelfIncidentState{
		domain.LadoSelfIncidentFiled, domain.LadoSelfIncidentHeld,
	})
	if err != nil || !slices.Equal(idsOf(byState), ids[:3]) {
		t.Fatalf("ListLadoSelfIncidentsByState = %v, %v; want %v", idsOf(byState), err, ids[:3])
	}
	if none, err := s.ListLadoSelfIncidentsByState(ctx, "mer", nil); err != nil || len(none) != 0 {
		t.Fatalf("ListLadoSelfIncidentsByState of no states = %v, %v", none, err)
	}

	count := func(name string, fn func(context.Context, domain.ProjectID, time.Time) (int, error), since time.Time, want int) {
		t.Helper()
		if got, err := fn(ctx, "mer", since); err != nil || got != want {
			t.Errorf("%s since %v = %d, %v; want %d", name, since, got, err, want)
		}
	}
	count("issues", s.CountLadoSelfIssuesSince, ladoSelfAt, 2)
	count("issues", s.CountLadoSelfIssuesSince, ladoSelfAt.Add(time.Hour), 1)
	count("analyses", s.CountLadoSelfAnalysesSince, ladoSelfAt, 2)
	count("analyses", s.CountLadoSelfAnalysesSince, ladoSelfAt.Add(3*time.Hour), 0)
	count("plans", s.CountLadoSelfAutoPlansSince, ladoSelfAt, 0)
	if err := s.SetLadoSelfAutoPlan(ctx, ids[0], ladoSelfAt.Add(time.Hour), ""); err != nil {
		t.Fatal(err)
	}
	if err := s.SetLadoSelfAutoPlan(ctx, ids[1], time.Time{}, domain.LadoLogAutoPlanHeldOff); err != nil {
		t.Fatal(err)
	}
	count("plans", s.CountLadoSelfAutoPlansSince, ladoSelfAt, 1)
	if got := mustReadLadoSelf(t, s, ids[1]); got.AutoPlanHeld != domain.LadoLogAutoPlanHeldOff || !got.AutoPlanRequestedAt.IsZero() {
		t.Fatalf("auto plan hold = %+v", got)
	}

	if _, err := s.SetLadoSelfIncidentIgnored(ctx, "ops", ids[2], true, ladoSelfAt); !errors.Is(err, domain.ErrLadoSelfIncidentNotFound) {
		t.Fatalf("ignoring another project's incident = %v, want ErrLadoSelfIncidentNotFound", err)
	}
	got, err := s.SetLadoSelfIncidentIgnored(ctx, "mer", ids[2], true, ladoSelfAt)
	if err != nil || !got.Ignored || !got.IgnoredAt.Equal(ladoSelfAt) {
		t.Fatalf("SetLadoSelfIncidentIgnored = %+v, %v", got, err)
	}
	got, err = s.SetLadoSelfIncidentIgnored(ctx, "mer", ids[2], false, ladoSelfAt)
	if err != nil || got.Ignored || !got.IgnoredAt.IsZero() {
		t.Fatalf("SetLadoSelfIncidentIgnored off = %+v, %v", got, err)
	}
}

// The probes read the failures at or after a time, the same time included,
// in time and key order, and leave out the developer's own replacements.
func TestLadoSelfProbeEvents(t *testing.T) {
	ctx := context.Background()
	s, raw := openLadoQueueStore(t)
	seedProject(t, s, "mer")
	seedProject(t, s, "ops")
	task := mustCreateLadoTask(t, s, pendingLadoTask("lado-task-self"))
	session, err := s.CreateSession(ctx, sampleRecord("mer"))
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := raw.Exec(query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	at := ladoSelfAt
	sha := strings.Repeat("a", 64)
	planRequest := func(id, code, deliveryError string, failedAt time.Time) {
		exec(`INSERT INTO lado_plan_requests (id, task_id, session_id, issue_snapshot_sha256, requested_at, delivery_error, failed_at, failure_code, kind)
			VALUES (?, ?, 'plan-sess', ?, ?, ?, ?, ?, 'worker')`, id, string(task.ID), sha, at.Add(-time.Hour), deliveryError, failedAt, code)
	}
	planRequest("req-1", "plan_worker_timed_out", "", at)
	planRequest("req-2", domain.LadoPlanRequestReplaced, "", at)
	planRequest("req-3", "", "deliver failed: session gone", at.Add(time.Second))
	planRequest("req-0", "plan_worker_no_plan", "", at.Add(-time.Second))
	exec(`INSERT INTO lado_plan_critiques (id, request_id, attempt, session_id, state, failure_reason, started_at, finished_at)
		VALUES ('crit-1', 'req-1', 1, 'critic-sess', 'failed', 'critic timed out', ?, ?)`, at.Add(-time.Minute), at)
	exec(`INSERT INTO lado_plan_critiques (id, request_id, attempt, session_id, state, started_at, finished_at)
		VALUES ('crit-2', 'req-1', 2, 'critic-sess', 'done', ?, ?)`, at.Add(-time.Minute), at)
	audit, err := s.AppendLadoAuditEvent(ctx, domain.LadoAuditEvent{
		At: at, Actor: "lado", Action: "part.failed", SubjectKind: "execution", SubjectID: "part-sess",
		Payload: []byte(`{"task":"` + string(task.ID) + `","part":"store","reason":"tests failed"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendLadoAuditEvent(ctx, domain.LadoAuditEvent{
		At: at, Actor: "lado", Action: "integration.approved", SubjectKind: "execution", SubjectID: "x", Payload: []byte(`{}`),
	}); err != nil {
		t.Fatal(err)
	}

	events, err := s.LadoSelfProbeEvents(ctx, domain.LadoSelfSourceLadoFailure, at, 10)
	if err != nil {
		t.Fatal(err)
	}
	keys := func(events []domain.LadoSelfEvent) []string {
		out := make([]string, 0, len(events))
		for _, e := range events {
			out = append(out, e.Key)
		}
		return out
	}
	auditKey := fmt.Sprintf("lado_audit_events:%d", audit.ID)
	if want := []string{auditKey, "lado_plan_critiques:crit-1", "lado_plan_requests:req-1", "lado_plan_requests:req-3"}; !slices.Equal(keys(events), want) {
		t.Fatalf("lado_failure keys = %v, want %v", keys(events), want)
	}
	byKey := map[string]domain.LadoSelfEvent{}
	for _, e := range events {
		if e.Source != domain.LadoSelfSourceLadoFailure || e.Level != domain.LadoSelfLevelError || e.ProjectID != "mer" || e.TaskID != task.ID {
			t.Errorf("event %s = %+v", e.Key, e)
		}
		byKey[e.Key] = e
	}
	for key, want := range map[string]struct{ kind, detail, session string }{
		auditKey:                     {"part.failed", "part store: tests failed", "part-sess"},
		"lado_plan_critiques:crit-1": {"plan_critique_failed", "critic timed out", "critic-sess"},
		"lado_plan_requests:req-1":   {"plan_worker_timed_out", "", "plan-sess"},
		"lado_plan_requests:req-3":   {"plan_delivery_failed", "deliver failed: session gone", "plan-sess"},
	} {
		e := byKey[key]
		if e.Kind != want.kind || e.Detail != want.detail || string(e.SessionID) != want.session {
			t.Errorf("%s = kind %q detail %q session %q, want %+v", key, e.Kind, e.Detail, e.SessionID, want)
		}
	}
	if !byKey["lado_plan_requests:req-3"].At.Equal(at.Add(time.Second)) {
		t.Errorf("req-3 at = %v", byKey["lado_plan_requests:req-3"].At)
	}
	if events, err := s.LadoSelfProbeEvents(ctx, domain.LadoSelfSourceLadoFailure, at, 2); err != nil ||
		!slices.Equal(keys(events), []string{auditKey, "lado_plan_critiques:crit-1"}) {
		t.Fatalf("limited lado_failure = %v, %v", keys(events), err)
	}
	if events, err := s.LadoSelfProbeEvents(ctx, domain.LadoSelfSourceLadoFailure, at.Add(time.Nanosecond), 10); err != nil ||
		!slices.Equal(keys(events), []string{"lado_plan_requests:req-3"}) {
		t.Fatalf("lado_failure after the time = %v, %v", keys(events), err)
	}

	// Worker reports, account limits and stalls.
	report := func(id, state, note string, created time.Time) {
		exec(`INSERT INTO reports (id, session_id, project_id, state, note, created_at, available_at)
			VALUES (?, ?, 'mer', ?, ?, ?, ?)`, id, string(session.ID), state, note, created, created)
	}
	report("rep-1", "stuck", "the build is stuck", at)
	report("rep-2", "needs_input", "which branch?", at)
	report("rep-3", "checkpoint", "half way", at)
	report("rep-4", "stuck", "earlier", at.Add(-time.Second))
	exec(`INSERT INTO lado_session_watch (session_id, task_id, limit_state, limit_seen_at, limit_reset_at, created_at, updated_at)
		VALUES ('limited-sess', ?, 'limited', ?, ?, ?, ?)`, string(task.ID), at, at.Add(time.Hour), at, at)
	exec(`INSERT INTO lado_session_watch (session_id, task_id, stall_state, stalled_at, stalls, created_at, updated_at)
		VALUES ('stalled-sess', ?, 'stalled', ?, 2, ?, ?)`, string(task.ID), at.Add(time.Second), at, at)
	exec(`INSERT INTO lado_session_watch (session_id, task_id, created_at, updated_at) VALUES ('quiet-sess', ?, ?, ?)`, string(task.ID), at, at)
	events, err = s.LadoSelfProbeEvents(ctx, domain.LadoSelfSourceWorkerReport, at, 10)
	if err != nil {
		t.Fatal(err)
	}
	stalledKey := "lado_session_watch:stalled-sess/stalled/" + at.Add(time.Second).Format(time.RFC3339Nano)
	limitedKey := "lado_session_watch:limited-sess/limited/" + at.Format(time.RFC3339Nano)
	if want := []string{limitedKey, "reports:rep-1", "reports:rep-2", stalledKey}; !slices.Equal(keys(events), want) {
		t.Fatalf("worker_report keys = %v, want %v", keys(events), want)
	}
	kinds := map[string]string{}
	for _, e := range events {
		kinds[e.Key] = e.Kind
	}
	if kinds["reports:rep-1"] != "report:stuck" || kinds["reports:rep-2"] != "report:needs_input" ||
		kinds[limitedKey] != "account_limited" || kinds[stalledKey] != "stalled" {
		t.Fatalf("worker_report kinds = %v", kinds)
	}
	if e := events[1]; e.SessionID != session.ID || e.ProjectID != "mer" || e.Detail != "the build is stuck" {
		t.Fatalf("report event = %+v", e)
	}
	if e := events[0]; e.TaskID != task.ID || e.SessionID != "limited-sess" || e.ProjectID != "mer" {
		t.Fatalf("account limit event = %+v", e)
	}

	// Failed automation runs, with the head of the error as the kind.
	if _, err := s.CreateAutomation(ctx, domain.Automation{ID: "auto-1", ProjectID: "ops", DisplayName: "Nightly", Prompt: "Review",
		Kind: domain.KindWorker, RRuleText: "FREQ=DAILY", Timezone: "UTC", Enabled: true, NextRunAt: at, CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	run := func(id, status string, message sql.NullString, scheduled, finished time.Time) {
		exec(`INSERT INTO automation_runs (id, automation_id, scheduled_for, status, finished_at, error_message, created_at, updated_at)
			VALUES (?, 'auto-1', ?, ?, ?, ?, ?, ?)`, id, scheduled, status, finished, message, at, at)
	}
	long := strings.Repeat("x", 100)
	run("run-1", "failed", sql.NullString{String: "spawn failed: no agent\nstack", Valid: true}, at.Add(-2*time.Hour), at)
	run("run-2", "failed", sql.NullString{}, at.Add(-3*time.Hour), at)
	run("run-3", "completed", sql.NullString{}, at.Add(-4*time.Hour), at)
	run("run-4", "failed", sql.NullString{String: long + strings.Repeat("y", 2000), Valid: true}, at.Add(-5*time.Hour), at.Add(time.Second))
	events, err = s.LadoSelfProbeEvents(ctx, domain.LadoSelfSourceAutomation, at, 10)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"automation_runs:run-1", "automation_runs:run-2", "automation_runs:run-4"}; !slices.Equal(keys(events), want) {
		t.Fatalf("automation keys = %v, want %v", keys(events), want)
	}
	if e := events[0]; e.Kind != "spawn failed: no agent" || e.Detail != "Nightly: spawn failed: no agent\nstack" || e.ProjectID != "ops" {
		t.Fatalf("automation event = %+v", e)
	}
	if e := events[1]; e.Kind != "automation_failed" || e.Detail != "Nightly" {
		t.Fatalf("automation event with no message = %+v", e)
	}
	if e := events[2]; e.Kind != strings.Repeat("x", 80) || len(e.Detail) != domain.LadoSelfEventDetailMaxBytes {
		t.Fatalf("long automation event kind %q detail %d bytes", e.Kind, len(e.Detail))
	}

	if none, err := s.LadoSelfProbeEvents(ctx, domain.LadoSelfSourceAutomation, at, 0); err != nil || len(none) != 0 {
		t.Fatalf("probe with no limit = %v, %v", none, err)
	}
	for _, source := range []domain.LadoSelfWatchSource{domain.LadoSelfSourceDaemonLog, domain.LadoSelfSourceCIFlake, "syslog"} {
		if _, err := s.LadoSelfProbeEvents(ctx, source, at, 10); err == nil {
			t.Errorf("probe of %s was read", source)
		}
	}
}

// The PR checks are those of the open PRs of the project's sessions.
func TestListLadoSelfPRChecks(t *testing.T) {
	ctx := context.Background()
	s, _ := openLadoQueueStore(t)
	seedProject(t, s, "mer")
	seedProject(t, s, "ops")
	mine, err := s.CreateSession(ctx, sampleRecord("mer"))
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := s.CreateSession(ctx, sampleRecord("ops"))
	if err != nil {
		t.Fatal(err)
	}
	write := func(session domain.SessionID, number int, closed bool, checks ...domain.PullRequestCheck) {
		t.Helper()
		if err := s.WritePR(ctx, domain.PullRequest{
			URL: fmt.Sprintf("https://github.com/acme/demo/pull/%d", number), SessionID: session, Number: number,
			Closed: closed, UpdatedAt: ladoSelfAt,
		}, checks, nil); err != nil {
			t.Fatalf("write PR %d: %v", number, err)
		}
	}
	write(mine.ID, 1, false,
		domain.PullRequestCheck{Name: "test", CommitHash: "c1", Status: domain.PRCheckFailed, CreatedAt: ladoSelfAt},
		domain.PullRequestCheck{Name: "lint", CommitHash: "c1", Status: domain.PRCheckPassed, CreatedAt: ladoSelfAt})
	write(mine.ID, 2, true, domain.PullRequestCheck{Name: "test", CommitHash: "c2", Status: domain.PRCheckFailed, CreatedAt: ladoSelfAt})
	write(theirs.ID, 3, false, domain.PullRequestCheck{Name: "test", CommitHash: "c3", Status: domain.PRCheckFailed, CreatedAt: ladoSelfAt})

	got, err := s.ListLadoSelfPRChecks(ctx, "mer")
	if err != nil {
		t.Fatal(err)
	}
	url := "https://github.com/acme/demo/pull/1"
	want := []domain.LadoSelfPRCheck{
		{PRURL: url, Name: "lint", CommitHash: "c1", Status: string(domain.PRCheckPassed), SessionID: mine.ID},
		{PRURL: url, Name: "test", CommitHash: "c1", Status: string(domain.PRCheckFailed), SessionID: mine.ID},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ListLadoSelfPRChecks = %+v, want %+v", got, want)
	}
}
