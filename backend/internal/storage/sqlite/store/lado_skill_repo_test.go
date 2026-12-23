package store_test

import (
	"context"
	"database/sql"
	"reflect"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// ladoSkillRepoTables are the tables 0045 changes; the migrate test compares
// their rows by hand.
var ladoSkillRepoTables = []string{"lado_skill_notes", "lado_skill_proposals"}

// ladoSkillNoteRows renders the notes' columns that were there before 0045.
func ladoSkillNoteRows(t *testing.T, raw *sql.DB) string {
	t.Helper()
	rows, err := raw.Query(`SELECT project_id, task_id, session_id, kind, skill, wrong, right_text, state,
		assigned_task_id, created_at, updated_at FROM lado_skill_notes ORDER BY id`)
	if err != nil {
		t.Fatalf("read notes: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out strings.Builder
	for rows.Next() {
		var project, task, session, kind, skill, wrong, right, state, assigned, created, updated string
		if err := rows.Scan(&project, &task, &session, &kind, &skill, &wrong, &right, &state, &assigned, &created, &updated); err != nil {
			t.Fatal(err)
		}
		out.WriteString(strings.Join([]string{project, task, session, kind, skill, wrong, right, state, assigned, created, updated}, "|"))
		out.WriteString("\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// ladoSkillProposalRows renders the proposals' columns that were there
// before 0045.
func ladoSkillProposalRows(t *testing.T, raw *sql.DB) string {
	t.Helper()
	rows, err := raw.Query(`SELECT id, project_id, kind, state, target_key, skill, folders_json, outline_json,
		signals_json, created_at FROM lado_skill_proposals ORDER BY id`)
	if err != nil {
		t.Fatalf("read proposals: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out strings.Builder
	for rows.Next() {
		var id, project, kind, state, target, skill, folders, outline, signals, created string
		if err := rows.Scan(&id, &project, &kind, &state, &target, &skill, &folders, &outline, &signals, &created); err != nil {
			t.Fatal(err)
		}
		out.WriteString(strings.Join([]string{id, project, kind, state, target, skill, folders, outline, signals, created}, "|"))
		out.WriteString("\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// ladoSkillNoteIDs lists the notes' ids in order.
func ladoSkillNoteIDs(t *testing.T, raw *sql.DB) []int64 {
	t.Helper()
	rows, err := raw.Query(`SELECT id FROM lado_skill_notes ORDER BY id`)
	if err != nil {
		t.Fatalf("read note ids: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return ids
}

// 0045 keeps every note, read and proposal of a database at 0044, reads
// them with an empty repository, keeps the note id sequence, and lets a
// session hold the same note in two repositories. Down keeps the oldest of
// such notes, and up works again.
func TestLadoMigrateSkillRepos(t *testing.T) {
	ctx := context.Background()
	s, raw := openLadoQueueStore(t)
	provider := ladoSkillProvider(t, raw)
	if _, err := provider.DownTo(ctx, 44); err != nil {
		t.Fatalf("down to 0044: %v", err)
	}
	const note = `INSERT INTO lado_skill_notes (project_id, task_id, session_id, kind, skill, wrong, right_text, state, assigned_task_id, created_at, updated_at)
		VALUES ('p', 't', 'w-1', ?, ?, ?, ?, ?, ?, '2026-12-01 09:00:00', '2026-12-01 09:05:00')`
	for _, args := range [][]any{
		{"update", "verify", "the port is 3000", "the port is 5173", "open", ""},
		{"candidate", "release-flow", "how a release is cut", "", "assigned", "task-9"},
		{"extra", "bug-triage", "", "", "waiting", ""},
	} {
		if _, err := raw.ExecContext(ctx, note, args...); err != nil {
			t.Fatalf("insert note %v: %v", args, err)
		}
	}
	// The last note is gone, so the sequence is ahead of the highest id.
	if _, err := raw.ExecContext(ctx, `DELETE FROM lado_skill_notes WHERE skill = 'bug-triage'`); err != nil {
		t.Fatalf("delete note: %v", err)
	}
	for _, statement := range []string{
		`INSERT INTO lado_skill_reads (session_id, skill, listed, skill_path, how, read_at)
			VALUES ('w-1', 'verify', 1, '.claude/skills/verify/SKILL.md', 'skill_tool', '2026-12-01 09:01:00')`,
		`INSERT INTO lado_skill_proposals (id, project_id, kind, state, target_key, skill, folders_json, created_at)
			VALUES ('sp-1', 'p', 'update', 'pending', 'update:verify', 'verify', '["backend"]', '2026-12-01 10:00:00')`,
	} {
		if _, err := raw.ExecContext(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	before := ladoTableSnapshot(t, raw, ladoSkillRepoTables)
	if !strings.Contains(before, "SKILL.md") {
		t.Fatalf("the snapshot misses the read written at 0044:\n%s", before)
	}
	notesBefore := ladoSkillNoteRows(t, raw)
	idsBefore := ladoSkillNoteIDs(t, raw)
	proposalBefore := ladoSkillProposalRows(t, raw)

	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up from 0044: %v", err)
	}
	if after := ladoTableSnapshot(t, raw, ladoSkillRepoTables); after != before {
		t.Fatalf("0045 changed other rows:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if got := ladoSkillNoteRows(t, raw); got != notesBefore {
		t.Fatalf("notes after 0045:\n%s\nwant:\n%s", got, notesBefore)
	}
	if got := ladoSkillNoteIDs(t, raw); !reflect.DeepEqual(got, idsBefore) {
		t.Fatalf("note ids after 0045 = %v, want %v", got, idsBefore)
	}
	notes, err := s.LadoSkillNotesOfSession(ctx, "w-1")
	if err != nil || len(notes) != 2 {
		t.Fatalf("notes after 0045 = %+v (%v), want the two", notes, err)
	}
	for _, n := range notes {
		if n.Repo != "" {
			t.Errorf("note %d repo = %q, want empty", n.ID, n.Repo)
		}
	}
	if notes[1].State != domain.LadoSkillNoteAssigned || notes[1].AssignedTaskID != "task-9" {
		t.Errorf("assigned note = %+v, want it kept assigned", notes[1])
	}
	reads, err := s.LadoSkillReads(ctx, "w-1")
	if err != nil || len(reads) != 1 || reads[0].SkillPath != ".claude/skills/verify/SKILL.md" {
		t.Fatalf("reads after 0045 = %+v (%v), want the one read", reads, err)
	}
	proposal := mustLadoSkillProposal(t, s, "sp-1")
	if proposal.Repo != "" || proposal.OtherRepos != nil {
		t.Fatalf("proposal after 0045 = repo %q other %v, want empty", proposal.Repo, proposal.OtherRepos)
	}
	if !reflect.DeepEqual(proposal.Folders, []string{"backend"}) || proposal.TargetKey != "update:verify" {
		t.Fatalf("proposal after 0045 = %+v, want the one written at 0044", proposal)
	}
	if got := ladoSkillProposalRows(t, raw); got != proposalBefore {
		t.Fatalf("proposals after 0045:\n%s\nwant:\n%s", got, proposalBefore)
	}
	var otherRepos string
	if err := raw.QueryRow(`SELECT other_repos FROM lado_skill_proposals WHERE id = 'sp-1'`).Scan(&otherRepos); err != nil || otherRepos != "[]" {
		t.Fatalf("other_repos = %q (%v), want []", otherRepos, err)
	}
	var indexes int
	if err := raw.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'lado_skill_notes_by_project'`).Scan(&indexes); err != nil || indexes != 1 {
		t.Fatalf("project index after 0045: %d (%v), want it", indexes, err)
	}

	// The same note in two repositories is two notes; twice in one is not.
	const repoNote = `INSERT INTO lado_skill_notes (project_id, task_id, session_id, kind, repo, skill, wrong, created_at, updated_at)
		VALUES ('p', 't', 'w-1', 'update', ?, 'verify', 'the port is 3000', '2026-12-02 09:00:00', '2026-12-02 09:00:00')`
	for _, repo := range []string{"back", "front"} {
		if _, err := raw.ExecContext(ctx, repoNote, repo); err != nil {
			t.Fatalf("insert the note in %s: %v", repo, err)
		}
	}
	if _, err := raw.ExecContext(ctx, repoNote, "back"); err == nil {
		t.Fatal("the same note twice in back was accepted")
	}
	if _, err := raw.ExecContext(ctx, `UPDATE lado_skill_proposals SET other_repos = '{}' WHERE id = 'sp-1'`); err == nil {
		t.Fatal("other_repos that are an object were accepted")
	}
	// The deleted note's id is not given again.
	ids := ladoSkillNoteIDs(t, raw)
	if got := ids[len(ids)-2]; got != 4 {
		t.Fatalf("the first note after 0045 has id %d, want 4 (ids %v)", got, ids)
	}

	// Down keeps the oldest of the notes that differ only in their
	// repository, drops the proposal columns, and up works again.
	if _, err := provider.DownTo(ctx, 44); err != nil {
		t.Fatalf("down to 0044: %v", err)
	}
	if got := ladoSkillNoteIDs(t, raw); !reflect.DeepEqual(got, idsBefore) {
		t.Fatalf("note ids after down = %v, want %v", got, idsBefore)
	}
	if got := ladoSkillNoteRows(t, raw); got != notesBefore {
		t.Fatalf("notes after down:\n%s\nwant:\n%s", got, notesBefore)
	}
	var columns int
	if err := raw.QueryRow(`SELECT count(*) FROM pragma_table_info('lado_skill_proposals') WHERE name IN ('repo', 'other_repos')`).Scan(&columns); err != nil || columns != 0 {
		t.Fatalf("proposal repository columns after down: %d (%v), want none", columns, err)
	}
	if got := ladoSkillProposalRows(t, raw); got != proposalBefore {
		t.Fatalf("proposals after down:\n%s\nwant:\n%s", got, proposalBefore)
	}
	if after := ladoTableSnapshot(t, raw, ladoSkillRepoTables); after != before {
		t.Fatalf("0045 down changed other rows:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if _, err := raw.ExecContext(ctx, repoNote, "back"); err != nil {
		t.Fatalf("insert the note in back after up again: %v", err)
	}
	ids = ladoSkillNoteIDs(t, raw)
	if got := ids[len(ids)-1]; got <= 5 {
		t.Fatalf("the note after up again has id %d, want past the ids given before down (%v)", got, ids)
	}
}

// A session's same note in two repositories is stored twice and read back
// with its repository; the same note in one repository is stored once.
func TestReplaceLadoSkillNotesKeepsRepos(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	back := ladoSkillNote(domain.LadoSkillNoteUpdate, "verify", "says port 3000", "port 5173")
	back.Repo = "back"
	front := back
	front.Repo = "front"
	none := back
	none.Repo = ""
	if err := s.ReplaceLadoSkillNotes(ctx, "w-1", []domain.LadoSkillNote{back, front, back, none}); err != nil {
		t.Fatalf("replace: %v", err)
	}
	notes, err := s.LadoSkillNotesOfSession(ctx, "w-1")
	if err != nil || len(notes) != 3 {
		t.Fatalf("notes = %+v (%v), want three", notes, err)
	}
	var repos []string
	for _, n := range notes {
		repos = append(repos, n.Repo)
	}
	if !reflect.DeepEqual(repos, []string{"back", "front", ""}) {
		t.Fatalf("note repos = %q, want back, front and empty", repos)
	}
	// Open the back note; reporting it again does not add it, and the
	// waiting ones are replaced.
	if n, err := s.MoveLadoSkillNotes(ctx, []domain.LadoSkillNoteID{notes[0].ID}, domain.LadoSkillNoteWaiting, domain.LadoSkillNoteOpen, ""); err != nil || n != 1 {
		t.Fatalf("open = %d (%v), want 1", n, err)
	}
	if err := s.ReplaceLadoSkillNotes(ctx, "w-1", []domain.LadoSkillNote{back, front}); err != nil {
		t.Fatalf("replace again: %v", err)
	}
	notes, _ = s.LadoSkillNotesOfSession(ctx, "w-1")
	if len(notes) != 2 || notes[0].Repo != "back" || notes[0].State != domain.LadoSkillNoteOpen ||
		notes[1].Repo != "front" || notes[1].State != domain.LadoSkillNoteWaiting {
		t.Fatalf("notes = %+v, want the open back note and the waiting front note", notes)
	}
	project, err := s.LadoSkillNotes(ctx, "p")
	if err != nil || len(project) != 2 || project[0].Repo != "back" || project[1].Repo != "front" {
		t.Fatalf("project notes = %+v (%v), want the two with their repositories", project, err)
	}
}

// A proposal's repository and other repositories are stored and read back.
func TestLadoSkillProposalRepos(t *testing.T) {
	s := newTestStore(t)
	want := ladoSkillProposalFixture("sp-1", "mer", domain.LadoSkillProposalRepoTarget("back", "update:verify"))
	want.Repo = "back"
	want.OtherRepos = []string{"front", "services/api"}
	mustCreateLadoSkillProposal(t, s, want)
	got := mustLadoSkillProposal(t, s, "sp-1")
	want.State = domain.LadoSkillProposalPending
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("read back:\n got %+v\nwant %+v", got, want)
	}
	if got.TargetKey != "repo:back:update:verify" {
		t.Fatalf("target = %q, want the repository prefix", got.TargetKey)
	}
	// The same skill in another repository is another target.
	other := ladoSkillProposalFixture("sp-2", "mer", domain.LadoSkillProposalRepoTarget("front", "update:verify"))
	other.Repo = "front"
	mustCreateLadoSkillProposal(t, s, other)
	if got := mustLadoSkillProposal(t, s, "sp-2"); got.Repo != "front" || got.OtherRepos != nil {
		t.Fatalf("second proposal = repo %q other %v, want front and none", got.Repo, got.OtherRepos)
	}
}
