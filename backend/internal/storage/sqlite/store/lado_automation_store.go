package store

// LADO fork: how an AO automation runs in a project in LADO mode (issue #135).
// The store keeps each automation's access and extra allowances, records each
// read-only automation session's launch with the sha256 of its allowances, and
// lists the failed automation runs LADO tells the orchestrator of.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// ladoAutomationSubjectKind is the audit subject kind of an automation.
const ladoAutomationSubjectKind = "automation"

// LadoAutomationAccess returns an automation's LADO settings. An automation
// without a row is read_only with no extra allowances.
func (s *Store) LadoAutomationAccess(ctx context.Context, id domain.AutomationID) (domain.LadoAutomationAccessRecord, error) {
	return ladoAutomationAccessTx(ctx, s.qr, id)
}

func ladoAutomationAccessTx(ctx context.Context, q *gen.Queries, id domain.AutomationID) (domain.LadoAutomationAccessRecord, error) {
	row, err := q.GetLadoAutomationAccess(ctx, string(id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LadoAutomationAccessRecord{
			AutomationID: id,
			Access:       domain.LadoAutomationReadOnly,
			Allowances:   []domain.LadoAutomationAllowance{},
		}, nil
	}
	if err != nil {
		return domain.LadoAutomationAccessRecord{}, fmt.Errorf("read LADO automation access: %w", err)
	}
	allowances, err := decodeLadoAutomationAllowances(row.Allowances)
	if err != nil {
		return domain.LadoAutomationAccessRecord{}, fmt.Errorf("read LADO automation access: %w", err)
	}
	return domain.LadoAutomationAccessRecord{
		AutomationID: id,
		Access:       domain.LadoAutomationAccess(row.Access),
		Allowances:   allowances,
	}, nil
}

func decodeLadoAutomationAllowances(text string) ([]domain.LadoAutomationAllowance, error) {
	var allowances []domain.LadoAutomationAllowance
	if err := json.Unmarshal([]byte(text), &allowances); err != nil {
		return nil, fmt.Errorf("decode allowances: %w", err)
	}
	if allowances == nil {
		allowances = []domain.LadoAutomationAllowance{}
	}
	return allowances, nil
}

// SetLadoAutomationAccess stores an automation's access with the audit event
// in one transaction and reports whether it changed. The same access as
// stored writes nothing. The event's time is the change's; an empty action,
// subject or payload gets domain.LadoAuditAutomationAccessChanged, the
// automation and {"from", "to"}.
func (s *Store) SetLadoAutomationAccess(ctx context.Context, id domain.AutomationID, access domain.LadoAutomationAccess, audit domain.LadoAuditEvent) (bool, error) {
	if id == "" {
		return false, errors.New("set LADO automation access: an automation is required")
	}
	if err := access.Validate(); err != nil {
		return false, fmt.Errorf("set LADO automation access: %w", err)
	}
	if audit.At.IsZero() {
		return false, errors.New("set LADO automation access: a time is required")
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return false, err
	}
	defer s.writeMu.Unlock()
	changed := false
	err := s.inTx(ctx, "set LADO automation access", func(q *gen.Queries) error {
		stored, err := ladoAutomationAccessTx(ctx, q, id)
		if err != nil {
			return err
		}
		if stored.Access == access {
			return nil
		}
		if err := q.UpsertLadoAutomationAccess(ctx, gen.UpsertLadoAutomationAccessParams{
			AutomationID: string(id),
			Access:       string(access),
			UpdatedAt:    audit.At.UTC(),
		}); err != nil {
			return err
		}
		if len(audit.Payload) == 0 {
			payload, err := json.Marshal(map[string]string{"from": string(stored.Access), "to": string(access)})
			if err != nil {
				return err
			}
			audit.Payload = payload
		}
		if _, err := appendLadoAuditEventTx(ctx, q, ladoAutomationAudit(audit, id, domain.LadoAuditAutomationAccessChanged)); err != nil {
			return err
		}
		changed = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return changed, nil
}

// SetLadoAutomationAllowances stores an automation's extra allowances in one
// transaction with the presence proof that allowed the change and the audit
// event. The stored list must still hash to baseSHA256
// (domain.LadoAutomationAllowancesSHA256), else nothing is kept and the error
// is domain.ErrLadoAutomationAllowancesChanged; a proof used before is
// domain.ErrLadoPresenceReplayed. A list domain.ValidateLadoAutomationAllowances
// refuses is refused. now is the change's time, and the event's when it has
// none; an empty action or subject gets
// domain.LadoAuditAutomationAllowancesChanged and the automation. The access
// stays as it is.
func (s *Store) SetLadoAutomationAllowances(ctx context.Context, id domain.AutomationID, list []domain.LadoAutomationAllowance,
	baseSHA256 string, proof domain.LadoPresenceProof, audit domain.LadoAuditEvent, now time.Time,
) error {
	if id == "" {
		return errors.New("set LADO automation allowances: an automation is required")
	}
	if now.IsZero() {
		return errors.New("set LADO automation allowances: a time is required")
	}
	if proof.Nonce == "" {
		return errors.New("set LADO automation allowances: a presence proof is required")
	}
	if problems := domain.ValidateLadoAutomationAllowances(list); len(problems) > 0 {
		return fmt.Errorf("set LADO automation allowances: %d invalid allowances, the first %+v", len(problems), problems[0])
	}
	if audit.At.IsZero() {
		audit.At = now
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	err := s.inTx(ctx, "set LADO automation allowances", func(q *gen.Queries) error {
		stored, err := ladoAutomationAccessTx(ctx, q, id)
		if err != nil {
			return err
		}
		if !strings.EqualFold(baseSHA256, domain.LadoAutomationAllowancesSHA256(stored.Allowances)) {
			return domain.ErrLadoAutomationAllowancesChanged
		}
		if err := insertLadoPresenceProof(ctx, q, proof); err != nil {
			return err
		}
		if err := q.UpsertLadoAutomationAllowances(ctx, gen.UpsertLadoAutomationAllowancesParams{
			AutomationID: string(id),
			Allowances:   domain.LadoAutomationAllowancesJSON(list),
			UpdatedAt:    now.UTC(),
		}); err != nil {
			return err
		}
		_, err = appendLadoAuditEventTx(ctx, q, ladoAutomationAudit(audit, id, domain.LadoAuditAutomationAllowancesChanged))
		return err
	})
	return unwrapLadoAutomationSentinel(err)
}

func ladoAutomationAudit(audit domain.LadoAuditEvent, id domain.AutomationID, action string) domain.LadoAuditEvent {
	if audit.Action == "" {
		audit.Action = action
	}
	if audit.SubjectKind == "" {
		audit.SubjectKind = ladoAutomationSubjectKind
	}
	if audit.SubjectID == "" {
		audit.SubjectID = string(id)
	}
	return audit
}

func unwrapLadoAutomationSentinel(err error) error {
	for _, sentinel := range []error{domain.ErrLadoAutomationAllowancesChanged, domain.ErrLadoPresenceReplayed} {
		if errors.Is(err, sentinel) {
			return sentinel
		}
	}
	return err
}

// RecordLadoAutomationLaunch records a read-only automation session's start.
// A session started again keeps one record, with the latest sha256 and time.
func (s *Store) RecordLadoAutomationLaunch(ctx context.Context, launch domain.LadoAutomationLaunch) error {
	if launch.SessionID == "" || launch.AutomationID == "" {
		return errors.New("record LADO automation launch: a session and an automation are required")
	}
	if len(launch.AllowancesSHA256) != 64 {
		return fmt.Errorf("record LADO automation launch: allowances sha256 %q is not one", launch.AllowancesSHA256)
	}
	if launch.LaunchedAt.IsZero() {
		return errors.New("record LADO automation launch: a time is required")
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	if err := s.qw.UpsertLadoAutomationLaunch(ctx, gen.UpsertLadoAutomationLaunchParams{
		SessionID:        string(launch.SessionID),
		AutomationID:     string(launch.AutomationID),
		AllowancesSha256: strings.ToLower(launch.AllowancesSHA256),
		LaunchedAt:       launch.LaunchedAt.UTC(),
	}); err != nil {
		return fmt.Errorf("record LADO automation launch: %w", err)
	}
	return nil
}

// LadoAutomationLaunch returns a session's launch record; false when the
// session has none.
func (s *Store) LadoAutomationLaunch(ctx context.Context, sessionID domain.SessionID) (domain.LadoAutomationLaunch, bool, error) {
	row, err := s.qr.GetLadoAutomationLaunch(ctx, string(sessionID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LadoAutomationLaunch{}, false, nil
	}
	if err != nil {
		return domain.LadoAutomationLaunch{}, false, fmt.Errorf("read LADO automation launch: %w", err)
	}
	return domain.LadoAutomationLaunch{
		SessionID:        domain.SessionID(row.SessionID),
		AutomationID:     domain.AutomationID(row.AutomationID),
		AllowancesSHA256: row.AllowancesSha256,
		LaunchedAt:       row.LaunchedAt.UTC(),
	}, true, nil
}

// ListLadoAutomationFailureNoticeFacts lists the failed runs of automations
// of projects in LADO mode that finished at or after since, oldest first,
// without the runs a newer occurrence superseded
// (domain.AutomationSupersededMessage).
func (s *Store) ListLadoAutomationFailureNoticeFacts(ctx context.Context, since time.Time) ([]domain.LadoAutomationFailureNoticeFact, error) {
	rows, err := s.qr.ListLadoAutomationFailureNoticeFacts(ctx, gen.ListLadoAutomationFailureNoticeFactsParams{
		Since:             ladoNullTime(since),
		SupersededMessage: sql.NullString{String: domain.AutomationSupersededMessage, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("list LADO automation failure notice facts: %w", err)
	}
	facts := make([]domain.LadoAutomationFailureNoticeFact, 0, len(rows))
	for _, row := range rows {
		fact := domain.LadoAutomationFailureNoticeFact{
			RunID:          row.ID,
			AutomationID:   row.AutomationID,
			AutomationName: row.DisplayName,
			ErrorMessage:   row.ErrorMessage,
			FinishedAt:     ladoTimeFromNull(row.FinishedAt),
		}
		if row.ProjectID != nil {
			fact.ProjectID = *row.ProjectID
		}
		facts = append(facts, fact)
	}
	return facts, nil
}
