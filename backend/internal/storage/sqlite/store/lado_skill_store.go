package store

// LADO fork: whether LADO workers read the skills their plan named, and the
// skill notes they report (issue #236, migrations_lado/0043,
// domain/lado_skill_use.go).
//
// The transcript scans and the read records are saved together, so a read
// is never stored without the offset past it. A read, once stored, stays:
// a later save never clears its time. The notes of a session are replaced
// while they wait for its PR; after that they only move from one state to
// another (domain.LadoSkillNoteState.CanMoveTo).

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// LadoSkillScans lists a session's transcript scans by file path.
func (s *Store) LadoSkillScans(ctx context.Context, session domain.SessionID) ([]domain.LadoSkillScan, error) {
	rows, err := s.qr.ListLadoSkillScans(ctx, string(session))
	if err != nil {
		return nil, errors.Errorf("list LADO skill scans: %w", err)
	}
	out := make([]domain.LadoSkillScan, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.LadoSkillScan{
			SessionID:  domain.SessionID(row.SessionID),
			SourcePath: row.SourcePath,
			State:      json.RawMessage(row.StateJson),
			Problem:    row.Problem,
			ScannedAt:  row.ScannedAt.UTC(),
		})
	}
	return out, nil
}

// SaveLadoSkillScan stores a transcript scan and the session's read records
// in one transaction. A scan without a source path stores the records only,
// as for a session whose transcript LADO did not find; its SessionID still
// names the session. Every record must be of that session.
//
// A record replaces whether the skill is listed. Its read, file and way are
// kept only while none is stored: the first read stays, and a record without
// a read never clears one. An ambiguous command, once stored, stays. A record
// without a read stores no file and no way.
func (s *Store) SaveLadoSkillScan(ctx context.Context, scan domain.LadoSkillScan, reads []domain.LadoSkillReadRecord) error {
	if scan.SessionID == "" {
		return errors.New("save LADO skill scan: a session is required")
	}
	state := strings.TrimSpace(string(scan.State))
	if scan.SourcePath != "" {
		if scan.ScannedAt.IsZero() {
			return errors.New("save LADO skill scan: a scan time is required")
		}
		if state == "" {
			state = "{}"
		}
		var object map[string]json.RawMessage
		if err := json.Unmarshal([]byte(state), &object); err != nil || object == nil {
			return errors.Errorf("save LADO skill scan: the state is not a JSON object: %v", err)
		}
	}
	for _, read := range reads {
		switch {
		case read.SessionID != scan.SessionID:
			return errors.Errorf("save LADO skill scan: a read record of session %q in a scan of %q", read.SessionID, scan.SessionID)
		case strings.TrimSpace(read.Skill) == "":
			return errors.New("save LADO skill scan: a read record needs a skill name")
		case !domain.ValidLadoSkillHow(read.How):
			return errors.Errorf("save LADO skill scan: unknown way %q of reading %q", read.How, read.Skill)
		}
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	return s.inTx(ctx, "save LADO skill scan", func(q *gen.Queries) error {
		if scan.SourcePath != "" {
			if err := q.UpsertLadoSkillScan(ctx, gen.UpsertLadoSkillScanParams{
				SessionID:  string(scan.SessionID),
				SourcePath: scan.SourcePath,
				StateJson:  state,
				Problem:    scan.Problem,
				ScannedAt:  scan.ScannedAt.UTC(),
			}); err != nil {
				return err
			}
		}
		for _, read := range reads {
			path, how := read.SkillPath, read.How
			if read.ReadAt.IsZero() {
				path, how = "", ""
			}
			if err := q.UpsertLadoSkillRead(ctx, gen.UpsertLadoSkillReadParams{
				SessionID: string(read.SessionID),
				Skill:     read.Skill,
				Listed:    ladoBool(read.Listed),
				SkillPath: path,
				How:       how,
				Ambiguous: ladoBool(read.Ambiguous),
				ReadAt:    ladoNullTime(read.ReadAt),
			}); err != nil {
				return errors.Errorf("save the read record of %q: %w", read.Skill, err)
			}
		}
		return nil
	})
}

// LadoSkillReads lists a session's read records by skill name.
func (s *Store) LadoSkillReads(ctx context.Context, session domain.SessionID) ([]domain.LadoSkillReadRecord, error) {
	rows, err := s.qr.ListLadoSkillReads(ctx, string(session))
	if err != nil {
		return nil, errors.Errorf("list LADO skill reads: %w", err)
	}
	out := make([]domain.LadoSkillReadRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.LadoSkillReadRecord{
			SessionID: domain.SessionID(row.SessionID),
			Skill:     row.Skill,
			Listed:    row.Listed != 0,
			SkillPath: row.SkillPath,
			How:       row.How,
			Ambiguous: row.Ambiguous != 0,
			ReadAt:    ladoTimeFromNull(row.ReadAt),
		})
	}
	return out, nil
}

// ReplaceLadoSkillNotes replaces a session's waiting notes with notes, in
// one transaction: the notes that moved on (open, assigned, finished) stay,
// and a new note the session already has in any state is not added again.
// Each note must be of session and pass domain.LadoSkillNote.Validate; its ID,
// State and AssignedTaskID are ignored, it is stored waiting, and a zero
// CreatedAt is now. No notes deletes the waiting ones.
func (s *Store) ReplaceLadoSkillNotes(ctx context.Context, session domain.SessionID, notes []domain.LadoSkillNote) error {
	if session == "" {
		return errors.New("replace LADO skill notes: a session is required")
	}
	for _, note := range notes {
		if note.SessionID != session {
			return errors.Errorf("replace LADO skill notes: a note of session %q among the notes of %q", note.SessionID, session)
		}
		if err := note.Validate(); err != nil {
			return errors.Errorf("replace LADO skill notes: %w", err)
		}
	}
	now := time.Now()
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	return s.inTx(ctx, "replace LADO skill notes", func(q *gen.Queries) error {
		if err := q.DeleteWaitingLadoSkillNotes(ctx, string(session)); err != nil {
			return err
		}
		for _, note := range notes {
			created := note.CreatedAt
			if created.IsZero() {
				created = now
			}
			if _, err := q.InsertLadoSkillNote(ctx, gen.InsertLadoSkillNoteParams{
				ProjectID: string(note.ProjectID),
				TaskID:    string(note.TaskID),
				SessionID: string(note.SessionID),
				Kind:      string(note.Kind),
				Repo:      note.Repo,
				Skill:     note.Skill,
				Wrong:     note.Wrong,
				RightText: note.Right,
				CreatedAt: created.UTC(),
			}); err != nil {
				return errors.Errorf("add the %s note of %q: %w", note.Kind, note.Skill, err)
			}
		}
		return nil
	})
}

// LadoSkillNotes lists a project's update and candidate notes that are not
// finished (waiting, open or assigned), oldest first. Extra reads are not
// listed: LadoSkillNotesOfSession has them.
func (s *Store) LadoSkillNotes(ctx context.Context, project domain.ProjectID) ([]domain.LadoSkillNote, error) {
	rows, err := s.qr.ListLadoSkillNotesByProject(ctx, string(project))
	if err != nil {
		return nil, errors.Errorf("list LADO skill notes: %w", err)
	}
	return ladoSkillNotes(rows), nil
}

// LadoSkillNotesOfSession lists every note of a session, of every kind and
// state, oldest first.
func (s *Store) LadoSkillNotesOfSession(ctx context.Context, session domain.SessionID) ([]domain.LadoSkillNote, error) {
	rows, err := s.qr.ListLadoSkillNotesBySession(ctx, string(session))
	if err != nil {
		return nil, errors.Errorf("list LADO skill notes of a session: %w", err)
	}
	return ladoSkillNotes(rows), nil
}

// MoveLadoSkillNotes moves the notes ids that are in state from to state to,
// in one transaction, and returns how many moved; a note in another state, or
// unknown, stays as it is. The move must be one domain.LadoSkillNoteState
// allows. Moving to assigned needs assignedTask and records it; moving back
// to open clears it; any other move keeps it.
func (s *Store) MoveLadoSkillNotes(ctx context.Context, ids []domain.LadoSkillNoteID, from, to domain.LadoSkillNoteState,
	assignedTask domain.LadoTaskID,
) (int, error) {
	if !from.CanMoveTo(to) {
		return 0, errors.Errorf("move LADO skill notes: a note cannot move from %q to %q", from, to)
	}
	var assigned sql.NullString
	switch to {
	case domain.LadoSkillNoteAssigned:
		if assignedTask == "" {
			return 0, errors.New("move LADO skill notes: assigning notes needs the upkeep task")
		}
		assigned = sql.NullString{String: string(assignedTask), Valid: true}
	case domain.LadoSkillNoteOpen:
		assigned = sql.NullString{String: "", Valid: true}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	now := time.Now().UTC()
	if err := s.writeMu.LockContext(ctx); err != nil {
		return 0, err
	}
	defer s.writeMu.Unlock()
	moved := 0
	err := s.inTx(ctx, "move LADO skill notes", func(q *gen.Queries) error {
		for _, id := range ids {
			n, err := q.MoveLadoSkillNote(ctx, gen.MoveLadoSkillNoteParams{
				ToState: string(to), AssignedTaskID: assigned, UpdatedAt: now, ID: int64(id), FromState: string(from),
			})
			if err != nil {
				return err
			}
			moved += int(n)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return moved, nil
}

func ladoSkillNotes(rows []gen.LadoSkillNote) []domain.LadoSkillNote {
	out := make([]domain.LadoSkillNote, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.LadoSkillNote{
			ID:             domain.LadoSkillNoteID(row.ID),
			ProjectID:      domain.ProjectID(row.ProjectID),
			TaskID:         domain.LadoTaskID(row.TaskID),
			SessionID:      domain.SessionID(row.SessionID),
			Kind:           domain.LadoSkillNoteKind(row.Kind),
			Repo:           row.Repo,
			Skill:          row.Skill,
			Wrong:          row.Wrong,
			Right:          row.RightText,
			State:          domain.LadoSkillNoteState(row.State),
			AssignedTaskID: domain.LadoTaskID(row.AssignedTaskID),
			CreatedAt:      row.CreatedAt.UTC(),
			UpdatedAt:      row.UpdatedAt.UTC(),
		})
	}
	return out
}
