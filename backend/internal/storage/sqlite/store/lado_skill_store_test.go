package store_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func TestSaveLadoSkillScanKeepsTheFirstRead(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	first := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	scan := domain.LadoSkillScan{SessionID: "w-1", SourcePath: "/t/w-1.jsonl", State: json.RawMessage(`{"offset":10}`), ScannedAt: first}
	reads := []domain.LadoSkillReadRecord{
		{SessionID: "w-1", Skill: "verify", Listed: true, SkillPath: ".claude/skills/verify/SKILL.md", How: domain.LadoSkillHowFileRead, ReadAt: first},
		{SessionID: "w-1", Skill: "bug-triage", Listed: true, SkillPath: "ignored", How: domain.LadoSkillHowSkillTool},
		{SessionID: "w-1", Skill: "pr-description", Listed: true, Ambiguous: true},
	}
	if err := s.SaveLadoSkillScan(ctx, scan, reads); err != nil {
		t.Fatalf("save: %v", err)
	}

	// A later scan: verify is seen again without a read, bug-triage is read
	// now, pr-description is no longer ambiguous, the list lost verify.
	later := first.Add(time.Hour)
	scan.State, scan.ScannedAt, scan.Problem = json.RawMessage(`{"offset":42}`), later, "transcript cut"
	if err := s.SaveLadoSkillScan(ctx, scan, []domain.LadoSkillReadRecord{
		{SessionID: "w-1", Skill: "verify", Listed: false},
		{SessionID: "w-1", Skill: "bug-triage", Listed: true, SkillPath: ".claude/skills/bug-triage/SKILL.md", How: domain.LadoSkillHowSkillTool, ReadAt: later},
		{SessionID: "w-1", Skill: "pr-description", Listed: true},
	}); err != nil {
		t.Fatalf("save again: %v", err)
	}

	scans, err := s.LadoSkillScans(ctx, "w-1")
	if err != nil || len(scans) != 1 {
		t.Fatalf("scans = %+v (%v), want one", scans, err)
	}
	if got := scans[0]; string(got.State) != `{"offset":42}` || !got.ScannedAt.Equal(later) || got.Problem != "transcript cut" {
		t.Fatalf("scan = %+v, want the later one", got)
	}
	got, err := s.LadoSkillReads(ctx, "w-1")
	if err != nil {
		t.Fatalf("reads: %v", err)
	}
	want := []domain.LadoSkillReadRecord{
		{SessionID: "w-1", Skill: "bug-triage", Listed: true, SkillPath: ".claude/skills/bug-triage/SKILL.md", How: domain.LadoSkillHowSkillTool, ReadAt: later},
		{SessionID: "w-1", Skill: "pr-description", Listed: true, Ambiguous: true},
		{SessionID: "w-1", Skill: "verify", Listed: false, SkillPath: ".claude/skills/verify/SKILL.md", How: domain.LadoSkillHowFileRead, ReadAt: first},
	}
	if len(got) != len(want) {
		t.Fatalf("reads = %+v, want %+v", got, want)
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.SessionID != w.SessionID || g.Skill != w.Skill || g.Listed != w.Listed || g.SkillPath != w.SkillPath ||
			g.How != w.How || g.Ambiguous != w.Ambiguous || !g.ReadAt.Equal(w.ReadAt) {
			t.Errorf("read %d = %+v, want %+v", i, g, w)
		}
	}
	if other, err := s.LadoSkillReads(ctx, "w-2"); err != nil || len(other) != 0 {
		t.Fatalf("reads of another session = %+v (%v), want none", other, err)
	}
}

func TestSaveLadoSkillScanWithoutTranscript(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	if err := s.SaveLadoSkillScan(ctx, domain.LadoSkillScan{SessionID: "w-1"}, []domain.LadoSkillReadRecord{
		{SessionID: "w-1", Skill: "verify", Listed: true},
	}); err != nil {
		t.Fatalf("save: %v", err)
	}
	scans, _ := s.LadoSkillScans(ctx, "w-1")
	reads, _ := s.LadoSkillReads(ctx, "w-1")
	if len(scans) != 0 || len(reads) != 1 {
		t.Fatalf("scans %+v reads %+v, want no scan and one read", scans, reads)
	}
	if state := domain.LadoSkillStateOf(&reads[0], scans); state != domain.LadoSkillUnconfirmed {
		t.Fatalf("state without a scan = %q, want unconfirmed", state)
	}
}

func TestSaveLadoSkillScanRejects(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	now := time.Now()
	for name, c := range map[string]struct {
		scan  domain.LadoSkillScan
		reads []domain.LadoSkillReadRecord
	}{
		"no session":       {scan: domain.LadoSkillScan{SourcePath: "/t", ScannedAt: now}},
		"no scan time":     {scan: domain.LadoSkillScan{SessionID: "w", SourcePath: "/t"}},
		"a state array":    {scan: domain.LadoSkillScan{SessionID: "w", SourcePath: "/t", State: json.RawMessage(`[]`), ScannedAt: now}},
		"a broken state":   {scan: domain.LadoSkillScan{SessionID: "w", SourcePath: "/t", State: json.RawMessage(`{`), ScannedAt: now}},
		"another session":  {scan: domain.LadoSkillScan{SessionID: "w"}, reads: []domain.LadoSkillReadRecord{{SessionID: "x", Skill: "a"}}},
		"no skill":         {scan: domain.LadoSkillScan{SessionID: "w"}, reads: []domain.LadoSkillReadRecord{{SessionID: "w", Skill: " "}}},
		"an unknown way":   {scan: domain.LadoSkillScan{SessionID: "w"}, reads: []domain.LadoSkillReadRecord{{SessionID: "w", Skill: "a", How: "grep"}}},
		"half a bad batch": {scan: domain.LadoSkillScan{SessionID: "w"}, reads: []domain.LadoSkillReadRecord{{SessionID: "w", Skill: "a"}, {SessionID: "w", Skill: ""}}},
	} {
		if err := s.SaveLadoSkillScan(ctx, c.scan, c.reads); err == nil {
			t.Errorf("%s: saved", name)
		}
	}
	if reads, _ := s.LadoSkillReads(ctx, "w"); len(reads) != 0 {
		t.Fatalf("a rejected save stored %+v", reads)
	}
	// An empty state of a scan is stored as an empty object.
	if err := s.SaveLadoSkillScan(ctx, domain.LadoSkillScan{SessionID: "w", SourcePath: "/t", ScannedAt: now}, nil); err != nil {
		t.Fatalf("save an empty state: %v", err)
	}
	if scans, _ := s.LadoSkillScans(ctx, "w"); len(scans) != 1 || string(scans[0].State) != "{}" {
		t.Fatalf("scans = %+v, want one with {}", scans)
	}
}

func ladoSkillNote(kind domain.LadoSkillNoteKind, skill, wrong, right string) domain.LadoSkillNote {
	return domain.LadoSkillNote{ProjectID: "p", TaskID: "task-1", SessionID: "w-1", Kind: kind, Skill: skill, Wrong: wrong, Right: right}
}

func TestReplaceLadoSkillNotesReplacesOnlyWaiting(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	created := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	update := ladoSkillNote(domain.LadoSkillNoteUpdate, "verify", "says port 3000", "port 5173")
	update.CreatedAt = created
	candidate := ladoSkillNote(domain.LadoSkillNoteCandidate, "release-flow", "how a release is cut", "")
	candidate.CreatedAt = created.Add(time.Minute)
	extra := ladoSkillNote(domain.LadoSkillNoteExtra, "bug-triage", "", "")
	if err := s.ReplaceLadoSkillNotes(ctx, "w-1", []domain.LadoSkillNote{update, candidate, extra}); err != nil {
		t.Fatalf("replace: %v", err)
	}
	notes, err := s.LadoSkillNotesOfSession(ctx, "w-1")
	if err != nil || len(notes) != 3 {
		t.Fatalf("notes = %+v (%v), want three", notes, err)
	}
	for _, n := range notes {
		if n.State != domain.LadoSkillNoteWaiting || n.AssignedTaskID != "" || n.ID == 0 || n.CreatedAt.IsZero() || !n.UpdatedAt.Equal(n.CreatedAt) {
			t.Errorf("note = %+v, want a new waiting one", n)
		}
	}
	if notes[0].Skill != "verify" || notes[0].Right != "port 5173" || !notes[0].CreatedAt.Equal(created) {
		t.Fatalf("first note = %+v, want the update", notes[0])
	}

	// Open the update; the PR is edited, the session now reports a changed
	// candidate and the update again.
	if n, err := s.MoveLadoSkillNotes(ctx, []domain.LadoSkillNoteID{notes[0].ID}, domain.LadoSkillNoteWaiting, domain.LadoSkillNoteOpen, ""); err != nil || n != 1 {
		t.Fatalf("open = %d (%v), want 1", n, err)
	}
	changed := ladoSkillNote(domain.LadoSkillNoteCandidate, "release-flow", "how a release is cut and tagged", "")
	if err := s.ReplaceLadoSkillNotes(ctx, "w-1", []domain.LadoSkillNote{update, changed}); err != nil {
		t.Fatalf("replace again: %v", err)
	}
	notes, _ = s.LadoSkillNotesOfSession(ctx, "w-1")
	if len(notes) != 2 {
		t.Fatalf("notes = %+v, want the open update and the changed candidate", notes)
	}
	if notes[0].Skill != "verify" || notes[0].State != domain.LadoSkillNoteOpen {
		t.Errorf("first = %+v, want the open update kept once", notes[0])
	}
	if notes[1].Wrong != "how a release is cut and tagged" || notes[1].State != domain.LadoSkillNoteWaiting {
		t.Errorf("second = %+v, want the changed candidate waiting", notes[1])
	}

	// No notes drop the waiting ones only.
	if err := s.ReplaceLadoSkillNotes(ctx, "w-1", nil); err != nil {
		t.Fatalf("replace with none: %v", err)
	}
	if notes, _ = s.LadoSkillNotesOfSession(ctx, "w-1"); len(notes) != 1 || notes[0].State != domain.LadoSkillNoteOpen {
		t.Fatalf("notes = %+v, want the open one", notes)
	}
}

func TestReplaceLadoSkillNotesRejects(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	good := ladoSkillNote(domain.LadoSkillNoteUpdate, "verify", "a", "b")
	if err := s.ReplaceLadoSkillNotes(ctx, "w-1", []domain.LadoSkillNote{good}); err != nil {
		t.Fatalf("replace: %v", err)
	}
	other := good
	other.SessionID = "w-2"
	unknown := good
	unknown.Kind = "fix"
	noSkill := good
	noSkill.Skill = " "
	for name, notes := range map[string][]domain.LadoSkillNote{
		"another session": {other},
		"an unknown kind": {good, unknown},
		"no skill":        {noSkill},
	} {
		if err := s.ReplaceLadoSkillNotes(ctx, "w-1", notes); err == nil {
			t.Errorf("%s: replaced", name)
		}
	}
	if err := s.ReplaceLadoSkillNotes(ctx, "", nil); err == nil {
		t.Error("no session: replaced")
	}
	if notes, _ := s.LadoSkillNotesOfSession(ctx, "w-1"); len(notes) != 1 {
		t.Fatalf("a rejected replace changed the notes: %+v", notes)
	}
}

func TestLadoSkillNotesListsUnfinishedOfTheProject(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	base := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	var notes []domain.LadoSkillNote
	for i, skill := range []string{"a", "b", "c", "d", "e"} {
		n := ladoSkillNote(domain.LadoSkillNoteUpdate, skill, "wrong", "right")
		n.CreatedAt = base.Add(time.Duration(i) * time.Minute)
		notes = append(notes, n)
	}
	extra := ladoSkillNote(domain.LadoSkillNoteExtra, "z", "", "")
	extra.CreatedAt = base
	if err := s.ReplaceLadoSkillNotes(ctx, "w-1", append(notes, extra)); err != nil {
		t.Fatalf("replace: %v", err)
	}
	elsewhere := ladoSkillNote(domain.LadoSkillNoteCandidate, "x", "y", "")
	elsewhere.ProjectID, elsewhere.SessionID = "q", "w-9"
	if err := s.ReplaceLadoSkillNotes(ctx, "w-9", []domain.LadoSkillNote{elsewhere}); err != nil {
		t.Fatalf("replace elsewhere: %v", err)
	}
	stored, _ := s.LadoSkillNotesOfSession(ctx, "w-1")
	id := map[string]domain.LadoSkillNoteID{}
	for _, n := range stored {
		id[n.Skill] = n.ID
	}
	move := func(skill string, from, to domain.LadoSkillNoteState, task domain.LadoTaskID) {
		t.Helper()
		if n, err := s.MoveLadoSkillNotes(ctx, []domain.LadoSkillNoteID{id[skill]}, from, to, task); err != nil || n != 1 {
			t.Fatalf("move %s %s→%s = %d (%v)", skill, from, to, n, err)
		}
	}
	// a waits, b is open, c is assigned, d is dismissed, e is dropped.
	move("b", domain.LadoSkillNoteWaiting, domain.LadoSkillNoteOpen, "")
	move("c", domain.LadoSkillNoteWaiting, domain.LadoSkillNoteOpen, "")
	move("c", domain.LadoSkillNoteOpen, domain.LadoSkillNoteAssigned, "upkeep-1")
	move("d", domain.LadoSkillNoteWaiting, domain.LadoSkillNoteOpen, "")
	move("d", domain.LadoSkillNoteOpen, domain.LadoSkillNoteDismissed, "")
	move("e", domain.LadoSkillNoteWaiting, domain.LadoSkillNoteDropped, "")

	listed, err := s.LadoSkillNotes(ctx, "p")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var got []string
	for _, n := range listed {
		got = append(got, n.Skill+":"+string(n.State))
	}
	want := []string{"a:waiting", "b:open", "c:assigned"}
	if len(got) != len(want) {
		t.Fatalf("listed = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("listed = %v, want %v", got, want)
		}
	}
	if listed[2].AssignedTaskID != "upkeep-1" {
		t.Fatalf("assigned note = %+v, want upkeep-1", listed[2])
	}
}

func TestMoveLadoSkillNotes(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	if err := s.ReplaceLadoSkillNotes(ctx, "w-1", []domain.LadoSkillNote{
		ladoSkillNote(domain.LadoSkillNoteUpdate, "a", "w", "r"),
		ladoSkillNote(domain.LadoSkillNoteUpdate, "b", "w", "r"),
		ladoSkillNote(domain.LadoSkillNoteCandidate, "c", "w", ""),
	}); err != nil {
		t.Fatalf("replace: %v", err)
	}
	stored, _ := s.LadoSkillNotesOfSession(ctx, "w-1")
	a, b, c := stored[0].ID, stored[1].ID, stored[2].ID

	// Only notes in from move; an unknown id counts nothing.
	if n, err := s.MoveLadoSkillNotes(ctx, []domain.LadoSkillNoteID{a, b}, domain.LadoSkillNoteWaiting, domain.LadoSkillNoteOpen, ""); err != nil || n != 2 {
		t.Fatalf("open a, b = %d (%v), want 2", n, err)
	}
	if n, err := s.MoveLadoSkillNotes(ctx, []domain.LadoSkillNoteID{a, b, c, 9999}, domain.LadoSkillNoteOpen, domain.LadoSkillNoteAssigned, "upkeep-1"); err != nil || n != 2 {
		t.Fatalf("assign = %d (%v), want 2 (c still waits)", n, err)
	}
	stored, _ = s.LadoSkillNotesOfSession(ctx, "w-1")
	if stored[0].AssignedTaskID != "upkeep-1" || stored[1].AssignedTaskID != "upkeep-1" || stored[2].State != domain.LadoSkillNoteWaiting {
		t.Fatalf("after assign = %+v", stored)
	}
	// Done keeps the task; back to open clears it.
	if n, err := s.MoveLadoSkillNotes(ctx, []domain.LadoSkillNoteID{a}, domain.LadoSkillNoteAssigned, domain.LadoSkillNoteDone, ""); err != nil || n != 1 {
		t.Fatalf("done = %d (%v)", n, err)
	}
	if n, err := s.MoveLadoSkillNotes(ctx, []domain.LadoSkillNoteID{b}, domain.LadoSkillNoteAssigned, domain.LadoSkillNoteOpen, ""); err != nil || n != 1 {
		t.Fatalf("reopen = %d (%v)", n, err)
	}
	stored, _ = s.LadoSkillNotesOfSession(ctx, "w-1")
	if stored[0].State != domain.LadoSkillNoteDone || stored[0].AssignedTaskID != "upkeep-1" {
		t.Errorf("done note = %+v, want the task kept", stored[0])
	}
	if stored[1].State != domain.LadoSkillNoteOpen || stored[1].AssignedTaskID != "" {
		t.Errorf("reopened note = %+v, want no task", stored[1])
	}
	// A move the domain does not allow, or assigning without a task, is refused.
	for name, tc := range map[string]struct {
		from, to domain.LadoSkillNoteState
		task     domain.LadoTaskID
	}{
		"done to open":         {domain.LadoSkillNoteDone, domain.LadoSkillNoteOpen, ""},
		"waiting to assigned":  {domain.LadoSkillNoteWaiting, domain.LadoSkillNoteAssigned, "upkeep-1"},
		"assign without task":  {domain.LadoSkillNoteOpen, domain.LadoSkillNoteAssigned, ""},
		"an unknown state":     {"closed", domain.LadoSkillNoteOpen, ""},
		"dismissed to waiting": {domain.LadoSkillNoteDismissed, domain.LadoSkillNoteWaiting, ""},
	} {
		if n, err := s.MoveLadoSkillNotes(ctx, []domain.LadoSkillNoteID{a, b, c}, tc.from, tc.to, tc.task); err == nil {
			t.Errorf("%s: moved %d", name, n)
		}
	}
	if n, err := s.MoveLadoSkillNotes(ctx, nil, domain.LadoSkillNoteWaiting, domain.LadoSkillNoteOpen, ""); err != nil || n != 0 {
		t.Fatalf("no ids = %d (%v)", n, err)
	}
}
