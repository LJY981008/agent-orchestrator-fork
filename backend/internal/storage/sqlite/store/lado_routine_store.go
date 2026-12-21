package store

// LADO fork: routine commands of LADO execution workers (issue #196,
// migrations_lado/0041). A project's routine list settings, changed against
// the sha256 of the settings the change was made from, and the records of
// the requests LADO allowed without asking.
//
// The records name their project and session without a foreign key, so they
// outlive both; PruneLadoAutoApprovals deletes them after
// domain.LadoAutoApprovalRetention.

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

// ladoRoutineSubjectKind is the audit subject kind of a routine settings
// change: the subject is the project.
const ladoRoutineSubjectKind = "project"

// GetLadoRoutineSettings reads a project's routine settings. A project that
// never saved any has the default, the zero value: the list on, no extra
// commands. ExtraCommands is never nil.
func (s *Store) GetLadoRoutineSettings(ctx context.Context, project domain.ProjectID) (domain.LadoRoutineSettings, error) {
	settings, err := getLadoRoutineSettingsTx(ctx, s.qr, project)
	if err != nil {
		return domain.LadoRoutineSettings{}, errors.Errorf("read LADO routine settings: %w", err)
	}
	return settings, nil
}

// ladoRoutineSettingsReader is the one query getLadoRoutineSettingsTx needs,
// so it reads through the store's reader or a write transaction.
type ladoRoutineSettingsReader interface {
	GetLadoRoutineSettings(ctx context.Context, projectID string) (gen.LadoRoutineSetting, error)
}

func getLadoRoutineSettingsTx(ctx context.Context, q ladoRoutineSettingsReader, project domain.ProjectID) (domain.LadoRoutineSettings, error) {
	row, err := q.GetLadoRoutineSettings(ctx, string(project))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LadoRoutineSettings{}.Normalized(), nil
	}
	if err != nil {
		return domain.LadoRoutineSettings{}, err
	}
	var extra []string
	if err := json.Unmarshal([]byte(row.ExtraCommandsJson), &extra); err != nil {
		return domain.LadoRoutineSettings{}, errors.Errorf("decode the extra commands of project %s: %w", project, err)
	}
	return domain.LadoRoutineSettings{Disabled: row.Disabled != 0, ExtraCommands: extra}.Normalized(), nil
}

// PutLadoRoutineSettings stores a project's routine settings with the
// presence proof that allowed the change, when there is one, and the audit
// event, in one transaction, and reports whether the settings changed.
//
// The stored settings (the default when the project saved none) must still
// hash to baseSHA256 (domain.LadoRoutineSettings.SHA256, any case), else
// nothing is kept and the error is domain.ErrLadoRoutineSettingsChanged. A
// change that widens the stored settings (domain.LadoRoutineSettings.Widens)
// needs a proof: the caller decides that against the settings it read, which
// the base hash makes the stored ones, and the store refuses a widening
// change without one all the same with
// domain.ErrLadoRoutineSettingsNeedsPresence. A proof used before is
// domain.ErrLadoPresenceReplayed. Settings Validate refuses are refused. The
// same settings as stored write nothing but the proof.
//
// The event's time is the change's and is required; an empty action, subject
// or payload gets domain.LadoAuditRoutineSettingsChanged, the project and
// {"from", "to"} with both settings.
func (s *Store) PutLadoRoutineSettings(ctx context.Context, project domain.ProjectID, settings domain.LadoRoutineSettings,
	baseSHA256 string, proof *domain.LadoPresenceProof, audit domain.LadoAuditEvent,
) (bool, error) {
	if project == "" {
		return false, errors.New("save LADO routine settings: a project is required")
	}
	if audit.At.IsZero() {
		return false, errors.New("save LADO routine settings: a time is required")
	}
	if proof != nil && proof.Nonce == "" {
		return false, errors.New("save LADO routine settings: the presence proof has no nonce")
	}
	settings = settings.Normalized()
	if problems := settings.Validate(); len(problems) > 0 {
		return false, errors.Errorf("save LADO routine settings: %d invalid extra commands, the first %+v", len(problems), problems[0])
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return false, err
	}
	defer s.writeMu.Unlock()
	changed := false
	err := s.inTx(ctx, "save LADO routine settings", func(q *gen.Queries) error {
		stored, err := getLadoRoutineSettingsTx(ctx, q, project)
		if err != nil {
			return err
		}
		if !strings.EqualFold(baseSHA256, stored.SHA256()) {
			return domain.ErrLadoRoutineSettingsChanged
		}
		if proof == nil && settings.Widens(stored) {
			return domain.ErrLadoRoutineSettingsNeedsPresence
		}
		if err := insertLadoPresenceProofIfAny(ctx, q, proof); err != nil {
			return err
		}
		if settings.SHA256() == stored.SHA256() {
			return nil
		}
		extra, err := json.Marshal(settings.ExtraCommands)
		if err != nil {
			return err
		}
		if err := q.UpsertLadoRoutineSettings(ctx, gen.UpsertLadoRoutineSettingsParams{
			ProjectID:         string(project),
			Disabled:          ladoBool(settings.Disabled),
			ExtraCommandsJson: string(extra),
			UpdatedAt:         audit.At.UTC(),
		}); err != nil {
			return err
		}
		if len(audit.Payload) == 0 {
			payload, err := json.Marshal(map[string]domain.LadoRoutineSettings{"from": stored, "to": settings})
			if err != nil {
				return err
			}
			audit.Payload = payload
		}
		if audit.Action == "" {
			audit.Action = domain.LadoAuditRoutineSettingsChanged
		}
		if audit.SubjectKind == "" {
			audit.SubjectKind = ladoRoutineSubjectKind
		}
		if audit.SubjectID == "" {
			audit.SubjectID = string(project)
		}
		if _, err := appendLadoAuditEventTx(ctx, q, audit); err != nil {
			return err
		}
		changed = true
		return nil
	})
	if err != nil {
		for _, sentinel := range []error{
			domain.ErrLadoRoutineSettingsChanged, domain.ErrLadoRoutineSettingsNeedsPresence, domain.ErrLadoPresenceReplayed,
		} {
			if errors.Is(err, sentinel) {
				return false, sentinel
			}
		}
		return false, err
	}
	return changed, nil
}

// InsertLadoAutoApproval stores one auto-approval and returns its id. The
// command is cut to domain.LadoAutoApprovalCommandMaxLen bytes; a zero
// CreatedAt is stored as now.
func (s *Store) InsertLadoAutoApproval(ctx context.Context, a domain.LadoAutoApproval) (int64, error) {
	if a.ProjectID == "" || a.SessionID == "" {
		return 0, errors.New("record LADO auto-approval: a project and a session are required")
	}
	if !a.Category.Valid() {
		return 0, errors.Errorf("record LADO auto-approval: unknown category %q", a.Category)
	}
	created := a.CreatedAt
	if created.IsZero() {
		created = time.Now()
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return 0, err
	}
	defer s.writeMu.Unlock()
	id, err := s.qw.InsertLadoAutoApproval(ctx, gen.InsertLadoAutoApprovalParams{
		ProjectID: string(a.ProjectID),
		SessionID: string(a.SessionID),
		Harness:   string(a.Harness),
		Category:  string(a.Category),
		Command:   domain.ClipLadoAutoApprovalCommand(a.Command),
		Cwd:       a.Cwd,
		CreatedAt: created.UTC(),
	})
	if err != nil {
		return 0, errors.Errorf("record LADO auto-approval: %w", err)
	}
	return id, nil
}

// RecordLadoAutoApproval stores one auto-approval; it makes the store a
// ladoroutine.Sink.
func (s *Store) RecordLadoAutoApproval(ctx context.Context, a domain.LadoAutoApproval) error {
	_, err := s.InsertLadoAutoApproval(ctx, a)
	return err
}

// ListLadoAutoApprovals lists a project's auto-approvals, the newest first,
// at most limit of them; a non-empty session keeps that session's only.
// limit must be positive; the caller caps it.
func (s *Store) ListLadoAutoApprovals(ctx context.Context, project domain.ProjectID, session domain.SessionID, limit int) ([]domain.LadoAutoApproval, error) {
	if project == "" {
		return nil, errors.New("list LADO auto-approvals: a project is required")
	}
	if limit <= 0 {
		return nil, errors.Errorf("list LADO auto-approvals: limit %d is not positive", limit)
	}
	var (
		rows []gen.LadoAutoApproval
		err  error
	)
	if session == "" {
		rows, err = s.qr.ListLadoAutoApprovalsByProject(ctx, gen.ListLadoAutoApprovalsByProjectParams{
			ProjectID: string(project), RowLimit: int64(limit),
		})
	} else {
		rows, err = s.qr.ListLadoAutoApprovalsBySession(ctx, gen.ListLadoAutoApprovalsBySessionParams{
			SessionID: string(session), ProjectID: string(project), RowLimit: int64(limit),
		})
	}
	if err != nil {
		return nil, errors.Errorf("list LADO auto-approvals: %w", err)
	}
	out := make([]domain.LadoAutoApproval, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.LadoAutoApproval{
			ID:        row.ID,
			ProjectID: domain.ProjectID(row.ProjectID),
			SessionID: domain.SessionID(row.SessionID),
			Harness:   domain.AgentHarness(row.Harness),
			Category:  domain.LadoRoutineCategory(row.Category),
			Command:   row.Command,
			Cwd:       row.Cwd,
			CreatedAt: row.CreatedAt.UTC(),
		})
	}
	return out, nil
}

// PruneLadoAutoApprovals deletes the auto-approvals older than
// domain.LadoAutoApprovalRetention at now and returns how many it deleted.
// The daemon calls it once a day.
func (s *Store) PruneLadoAutoApprovals(ctx context.Context, now time.Time) (int64, error) {
	if now.IsZero() {
		return 0, errors.New("prune LADO auto-approvals: a time is required")
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return 0, err
	}
	defer s.writeMu.Unlock()
	n, err := s.qw.PruneLadoAutoApprovals(ctx, now.Add(-domain.LadoAutoApprovalRetention).UTC())
	if err != nil {
		return 0, errors.Errorf("prune LADO auto-approvals: %w", err)
	}
	return n, nil
}
