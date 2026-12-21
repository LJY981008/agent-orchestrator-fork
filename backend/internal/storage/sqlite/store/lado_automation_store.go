package store

// LADO fork: how an AO automation runs in a project in LADO mode (issue #135).
// The store keeps each automation's access and extra allowances, records each
// automation session's launch with its access and the sha256 of its
// allowances, keeps the report LADO closed each automation run with (#164),
// and lists the failed automation runs LADO tells the orchestrator of.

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
		return domain.LadoAutomationAccessRecord{}, errors.Errorf("read LADO automation access: %w", err)
	}
	allowances, err := decodeLadoAutomationAllowances(row.Allowances)
	if err != nil {
		return domain.LadoAutomationAccessRecord{}, errors.Errorf("read LADO automation access: %w", err)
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
		return nil, errors.Errorf("decode allowances: %w", err)
	}
	if allowances == nil {
		allowances = []domain.LadoAutomationAllowance{}
	}
	return allowances, nil
}

// SetLadoAutomationAccess stores an automation's access with the audit event
// in one transaction and reports whether it changed. The same access as
// stored writes nothing but the proof. Raising the access to worker from
// another stored value needs proof: without it nothing is written and the
// error is domain.ErrLadoAutomationAccessNeedsPresence, decided against the
// value stored in the same transaction, so a request without proof cannot
// undo a concurrent lowering (#164). A given proof is kept in the same
// transaction; one used before is domain.ErrLadoPresenceReplayed. The event's
// time is the change's; an empty action, subject or payload gets
// domain.LadoAuditAutomationAccessChanged, the automation and {"from", "to"}.
func (s *Store) SetLadoAutomationAccess(ctx context.Context, id domain.AutomationID, access domain.LadoAutomationAccess,
	proof *domain.LadoPresenceProof, audit domain.LadoAuditEvent,
) (bool, error) {
	if id == "" {
		return false, errors.New("set LADO automation access: an automation is required")
	}
	if err := access.Validate(); err != nil {
		return false, errors.Errorf("set LADO automation access: %w", err)
	}
	if audit.At.IsZero() {
		return false, errors.New("set LADO automation access: a time is required")
	}
	if proof != nil && proof.Nonce == "" {
		return false, errors.New("set LADO automation access: the presence proof has no nonce")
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
		if access == domain.LadoAutomationWorker && stored.Access != domain.LadoAutomationWorker && proof == nil {
			return domain.ErrLadoAutomationAccessNeedsPresence
		}
		if err := insertLadoPresenceProofIfAny(ctx, q, proof); err != nil {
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
		return false, unwrapLadoAutomationSentinel(err)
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
		return errors.Errorf("set LADO automation allowances: %d invalid allowances, the first %+v", len(problems), problems[0])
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
	for _, sentinel := range []error{
		domain.ErrLadoAutomationAllowancesChanged, domain.ErrLadoPresenceReplayed, domain.ErrLadoAutomationAccessNeedsPresence,
	} {
		if errors.Is(err, sentinel) {
			return sentinel
		}
	}
	return err
}

// RecordLadoAutomationLaunch records an automation session's start with the
// access it started with, read_only or worker; an empty access is read_only.
// A session started again keeps one record, with the latest access, sha256
// and time.
func (s *Store) RecordLadoAutomationLaunch(ctx context.Context, launch domain.LadoAutomationLaunch) error {
	if launch.SessionID == "" || launch.AutomationID == "" {
		return errors.New("record LADO automation launch: a session and an automation are required")
	}
	if launch.Access == "" {
		launch.Access = domain.LadoAutomationReadOnly
	}
	if launch.Access != domain.LadoAutomationReadOnly && launch.Access != domain.LadoAutomationWorker {
		return errors.Errorf("record LADO automation launch: access %q does not start a session", launch.Access)
	}
	if len(launch.AllowancesSHA256) != 64 {
		return errors.Errorf("record LADO automation launch: allowances sha256 %q is not one", launch.AllowancesSHA256)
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
		Access:           string(launch.Access),
		AllowancesSha256: strings.ToLower(launch.AllowancesSHA256),
		LaunchedAt:       launch.LaunchedAt.UTC(),
	}); err != nil {
		return errors.Errorf("record LADO automation launch: %w", err)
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
		return domain.LadoAutomationLaunch{}, false, errors.Errorf("read LADO automation launch: %w", err)
	}
	return domain.LadoAutomationLaunch{
		SessionID:        domain.SessionID(row.SessionID),
		AutomationID:     domain.AutomationID(row.AutomationID),
		Access:           domain.LadoAutomationAccess(row.Access),
		AllowancesSHA256: row.AllowancesSha256,
		LaunchedAt:       row.LaunchedAt.UTC(),
	}, true, nil
}

// LadoAutomationSessionReport returns the newest report a session made at or
// after since, as a run report without its run, automation and settle time;
// false when there is none.
func (s *Store) LadoAutomationSessionReport(ctx context.Context, sessionID domain.SessionID, since time.Time) (domain.LadoAutomationRunReport, bool, error) {
	row, err := s.qr.GetLadoAutomationSessionReport(ctx, gen.GetLadoAutomationSessionReportParams{
		SessionID: string(sessionID),
		Since:     since.UTC(),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LadoAutomationRunReport{}, false, nil
	}
	if err != nil {
		return domain.LadoAutomationRunReport{}, false, errors.Errorf("read LADO automation session report: %w", err)
	}
	return domain.LadoAutomationRunReport{
		SessionID:  sessionID,
		ReportID:   row.ID,
		State:      domain.ReportState(row.State),
		Note:       row.Note,
		ReportedAt: row.CreatedAt.UTC(),
	}, true, nil
}

// RecordLadoAutomationRunReport records the report LADO closed a run with and
// reports whether it wrote it: the first record of a run wins, so a settle
// tried again keeps the report it first closed the run with.
func (s *Store) RecordLadoAutomationRunReport(ctx context.Context, report domain.LadoAutomationRunReport) (bool, error) {
	if report.RunID == "" || report.AutomationID == "" || report.SessionID == "" || report.ReportID == "" {
		return false, errors.New("record LADO automation run report: a run, an automation, a session and a report are required")
	}
	if !domain.LadoAutomationReportClosesRun(report.State) {
		return false, errors.Errorf("record LADO automation run report: state %q does not close a run", report.State)
	}
	if report.ReportedAt.IsZero() || report.SettledAt.IsZero() {
		return false, errors.New("record LADO automation run report: the report and settle times are required")
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return false, err
	}
	defer s.writeMu.Unlock()
	n, err := s.qw.InsertLadoAutomationRunReport(ctx, gen.InsertLadoAutomationRunReportParams{
		RunID:        string(report.RunID),
		AutomationID: string(report.AutomationID),
		SessionID:    string(report.SessionID),
		ReportID:     report.ReportID,
		State:        string(report.State),
		Note:         report.Note,
		ReportedAt:   report.ReportedAt.UTC(),
		SettledAt:    report.SettledAt.UTC(),
	})
	if err != nil {
		return false, errors.Errorf("record LADO automation run report: %w", err)
	}
	return n > 0, nil
}

// ListLadoAutomationRunReports lists an automation's run reports, newest
// settled first, at most limit (at least 1).
func (s *Store) ListLadoAutomationRunReports(ctx context.Context, id domain.AutomationID, limit int) ([]domain.LadoAutomationRunReport, error) {
	rows, err := s.qr.ListLadoAutomationRunReports(ctx, gen.ListLadoAutomationRunReportsParams{
		AutomationID: string(id),
		RowLimit:     int64(max(limit, 1)),
	})
	if err != nil {
		return nil, errors.Errorf("list LADO automation run reports: %w", err)
	}
	out := make([]domain.LadoAutomationRunReport, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.LadoAutomationRunReport{
			RunID:        domain.AutomationRunID(row.RunID),
			AutomationID: domain.AutomationID(row.AutomationID),
			SessionID:    domain.SessionID(row.SessionID),
			ReportID:     row.ReportID,
			State:        domain.ReportState(row.State),
			Note:         row.Note,
			ReportedAt:   row.ReportedAt.UTC(),
			SettledAt:    row.SettledAt.UTC(),
		})
	}
	return out, nil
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
		return nil, errors.Errorf("list LADO automation failure notice facts: %w", err)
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
