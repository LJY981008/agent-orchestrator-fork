package store

// LADO fork: the completion check (issue #122, domain.LadoCompletionCheck).
// The store keeps the checks and the one row of completion settings, and
// reads a session's newest done report. Each write may append audit events
// in its own transaction; they are appended only when the write changed a
// row.

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// CreateLadoCompletionCheck stores c, a check domain.NewLadoCompletionCheck
// made, as waiting, and appends audit. When the execution and report have a
// check already it writes nothing and returns that check with created false.
func (s *Store) CreateLadoCompletionCheck(ctx context.Context, c domain.LadoCompletionCheck, audit ...domain.LadoAuditEvent) (domain.LadoCompletionCheck, bool, error) {
	if !c.ID.Valid() || c.TaskID == "" || c.ExecutionSessionID == "" || c.ReportID == "" || c.ReportedAt.IsZero() || c.CreatedAt.IsZero() {
		return domain.LadoCompletionCheck{}, false, errors.New("create LADO completion check: an id, a task, a session, a report and the times are required")
	}
	if c.Mode != domain.LadoCompletionObserve && c.Mode != domain.LadoCompletionEnforce {
		return domain.LadoCompletionCheck{}, false, errors.Errorf("create LADO completion check: mode %q", c.Mode)
	}
	heads, err := ladoCompletionJSON(c.Heads, map[string]string{})
	if err != nil {
		return domain.LadoCompletionCheck{}, false, errors.Errorf("create LADO completion check: %w", err)
	}
	dirty, err := ladoCompletionJSON(c.Dirty, []string{})
	if err != nil {
		return domain.LadoCompletionCheck{}, false, errors.Errorf("create LADO completion check: %w", err)
	}
	conditions, err := ladoCompletionJSON(c.Conditions, []domain.LadoCompletionCondition{})
	if err != nil {
		return domain.LadoCompletionCheck{}, false, errors.Errorf("create LADO completion check: %w", err)
	}
	var created bool
	err = s.ladoCompletionTx(ctx, "create LADO completion check", func(q *gen.Queries) error {
		n, err := q.InsertLadoCompletionCheck(ctx, gen.InsertLadoCompletionCheckParams{
			ID:                 string(c.ID),
			TaskID:             string(c.TaskID),
			ExecutionSessionID: string(c.ExecutionSessionID),
			ReportID:           c.ReportID,
			ReportedAt:         c.ReportedAt.UTC(),
			Mode:               string(c.Mode),
			Role:               c.Role,
			PartID:             c.PartID,
			HeadsJson:          heads,
			DirtyJson:          dirty,
			ConditionsJson:     conditions,
			CreatedAt:          c.CreatedAt.UTC(),
		})
		if err != nil || n == 0 {
			return err
		}
		created = true
		return appendLadoAuditEventsTx(ctx, q, audit)
	})
	if err != nil {
		return domain.LadoCompletionCheck{}, false, err
	}
	stored, found, err := s.LadoCompletionCheckByReport(ctx, c.ExecutionSessionID, c.ReportID)
	if err != nil {
		return domain.LadoCompletionCheck{}, false, err
	}
	if !found {
		return domain.LadoCompletionCheck{}, false, errors.Errorf("create LADO completion check %s: not found after the write", c.ID)
	}
	return stored, created, nil
}

// LadoCompletionCheck returns a check; false when there is none.
func (s *Store) LadoCompletionCheck(ctx context.Context, id domain.LadoCompletionCheckID) (domain.LadoCompletionCheck, bool, error) {
	row, err := s.qr.GetLadoCompletionCheck(ctx, string(id))
	return ladoCompletionCheckRead(row, err, "read LADO completion check "+string(id))
}

// LadoCompletionCheckByReport returns the check of an execution's report;
// false when there is none.
func (s *Store) LadoCompletionCheckByReport(ctx context.Context, sessionID domain.SessionID, reportID string) (domain.LadoCompletionCheck, bool, error) {
	row, err := s.qr.GetLadoCompletionCheckByReport(ctx, gen.GetLadoCompletionCheckByReportParams{
		ExecutionSessionID: string(sessionID), ReportID: reportID,
	})
	return ladoCompletionCheckRead(row, err, "read the LADO completion check of report "+reportID)
}

// StartLadoCompletionJudge starts the next judge attempt of a waiting or
// judging check whose attempts are still attempts: the check becomes
// judging, its attempts one more, its model and effort the attempt's, and
// its first start time at unless it has one. It reports false, writing
// nothing, when the check moved on or another start came first.
func (s *Store) StartLadoCompletionJudge(ctx context.Context, id domain.LadoCompletionCheckID, attempts int, model, effort string, at time.Time, audit ...domain.LadoAuditEvent) (bool, error) {
	if at.IsZero() {
		return false, errors.New("start LADO completion judge: time is required")
	}
	return s.ladoCompletionWrite(ctx, "start LADO completion judge", audit, func(q *gen.Queries) (int64, error) {
		return q.StartLadoCompletionJudge(ctx, gen.StartLadoCompletionJudgeParams{
			JudgeModel: model, JudgeEffort: effort, StartedAt: ladoNullTime(at), ID: string(id), Attempts: int64(attempts),
		})
	})
}

// RecordLadoCompletionJudgeSession records the session of a judging check's
// attempt, once: the newest judge session and one more of its judge
// sessions. It reports false when the check is not judging that attempt or
// the attempt has a session already.
func (s *Store) RecordLadoCompletionJudgeSession(ctx context.Context, id domain.LadoCompletionCheckID, attempt int, sessionID domain.SessionID, audit ...domain.LadoAuditEvent) (bool, error) {
	if sessionID == "" {
		return false, errors.New("record LADO completion judge session: a session is required")
	}
	return s.ladoCompletionWrite(ctx, "record LADO completion judge session", audit, func(q *gen.Queries) (int64, error) {
		return q.RecordLadoCompletionJudgeSession(ctx, gen.RecordLadoCompletionJudgeSessionParams{
			SessionID: string(sessionID), ID: string(id), Attempt: int64(attempt),
		})
	})
}

// RecordLadoCompletionVerdict records the verdict of a judging check at at,
// with the state it leads to: complete, incomplete, or escalated with its
// escalation. It reports false when the check is not judging.
func (s *Store) RecordLadoCompletionVerdict(ctx context.Context, id domain.LadoCompletionCheckID, v domain.LadoCompletionVerdict, state domain.LadoCompletionState, escalation domain.LadoCompletionEscalation, at time.Time, audit ...domain.LadoAuditEvent) (bool, error) {
	switch {
	case at.IsZero():
		return false, errors.New("record LADO completion verdict: time is required")
	case !v.Result.Valid():
		return false, errors.Errorf("record LADO completion verdict: result %q", v.Result)
	case state != domain.LadoCompletionComplete && state != domain.LadoCompletionIncomplete && state != domain.LadoCompletionEscalated:
		return false, errors.Errorf("record LADO completion verdict: state %q", state)
	case (state == domain.LadoCompletionEscalated) != (escalation != ""):
		return false, errors.Errorf("record LADO completion verdict: state %s with escalation %q", state, escalation)
	case escalation != "" && !escalation.Valid():
		return false, errors.Errorf("record LADO completion verdict: escalation %q", escalation)
	}
	missing, err := ladoCompletionJSON(v.Missing, []domain.LadoCompletionMissing{})
	if err != nil {
		return false, errors.Errorf("record LADO completion verdict: %w", err)
	}
	return s.ladoCompletionWrite(ctx, "record LADO completion verdict", audit, func(q *gen.Queries) (int64, error) {
		return q.RecordLadoCompletionVerdict(ctx, gen.RecordLadoCompletionVerdictParams{
			State: string(state), Result: string(v.Result), Summary: v.Summary, MissingJson: missing,
			Escalation: string(escalation), JudgedAt: ladoNullTime(at), ID: string(id),
		})
	})
}

// SetLadoCompletionCheckState moves a check in state from to state to, as a
// failed judge (judge_failed, or escalated with judge_failed), an
// escalation or an acceptance does, with the escalation it has then: an
// escalated check names one, an accepted check may keep it, any other has
// none. A non-zero judgedAt sets the judgement time. It reports false when
// the check is no longer in from.
func (s *Store) SetLadoCompletionCheckState(ctx context.Context, id domain.LadoCompletionCheckID, from, to domain.LadoCompletionState, escalation domain.LadoCompletionEscalation, judgedAt time.Time, audit ...domain.LadoAuditEvent) (bool, error) {
	switch {
	case !from.Valid() || !to.Valid():
		return false, errors.Errorf("set LADO completion check state: %q to %q", from, to)
	case escalation != "" && !escalation.Valid():
		return false, errors.Errorf("set LADO completion check state: escalation %q", escalation)
	case to == domain.LadoCompletionEscalated && escalation == "":
		return false, errors.New("set LADO completion check state: an escalated check names its escalation")
	case to != domain.LadoCompletionEscalated && to != domain.LadoCompletionAccepted && escalation != "":
		return false, errors.Errorf("set LADO completion check state: a %s check has no escalation", to)
	}
	var judged sql.NullTime
	if !judgedAt.IsZero() {
		judged = ladoNullTime(judgedAt)
	}
	return s.ladoCompletionWrite(ctx, "set LADO completion check state", audit, func(q *gen.Queries) (int64, error) {
		return q.SetLadoCompletionCheckState(ctx, gen.SetLadoCompletionCheckStateParams{
			ToState: string(to), Escalation: string(escalation), JudgedAt: judged, ID: string(id), FromState: string(from),
		})
	})
}

// RateLadoCompletionCheck records the developer's rating of a judged check
// at at; a new rating replaces the old one. It reports false for a check
// without a verdict or none at all.
func (s *Store) RateLadoCompletionCheck(ctx context.Context, id domain.LadoCompletionCheckID, rating domain.LadoCompletionRating, at time.Time, audit ...domain.LadoAuditEvent) (bool, error) {
	switch {
	case !rating.Valid():
		return false, errors.Errorf("rate LADO completion check: rating %q", rating)
	case at.IsZero():
		return false, errors.New("rate LADO completion check: time is required")
	}
	return s.ladoCompletionWrite(ctx, "rate LADO completion check", audit, func(q *gen.Queries) (int64, error) {
		return q.RateLadoCompletionCheck(ctx, gen.RateLadoCompletionCheckParams{Rating: string(rating), RatedAt: ladoNullTime(at), ID: string(id)})
	})
}

// LadoCompletionChecksByTask returns a task's checks in the order they
// started.
func (s *Store) LadoCompletionChecksByTask(ctx context.Context, taskID domain.LadoTaskID) ([]domain.LadoCompletionCheck, error) {
	rows, err := s.qr.ListLadoCompletionChecksByTask(ctx, string(taskID))
	return ladoCompletionChecksRead(rows, err, "list the LADO completion checks of task "+string(taskID))
}

// LadoCompletionChecksBySession returns an execution's checks in the order
// they started.
func (s *Store) LadoCompletionChecksBySession(ctx context.Context, sessionID domain.SessionID) ([]domain.LadoCompletionCheck, error) {
	rows, err := s.qr.ListLadoCompletionChecksBySession(ctx, string(sessionID))
	return ladoCompletionChecksRead(rows, err, "list the LADO completion checks of session "+string(sessionID))
}

// LadoCompletionChecksSince returns the checks created in [since, until),
// in the order they started; a zero until has no end.
func (s *Store) LadoCompletionChecksSince(ctx context.Context, since, until time.Time) ([]domain.LadoCompletionCheck, error) {
	if until.IsZero() {
		until = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
	}
	rows, err := s.qr.ListLadoCompletionChecksSince(ctx, gen.ListLadoCompletionChecksSinceParams{Since: since.UTC(), Until: until.UTC()})
	return ladoCompletionChecksRead(rows, err, "list the LADO completion checks of a period")
}

// OpenLadoCompletionChecks returns the checks that wait for or are in their
// judgement, oldest first.
func (s *Store) OpenLadoCompletionChecks(ctx context.Context) ([]domain.LadoCompletionCheck, error) {
	rows, err := s.qr.ListOpenLadoCompletionChecks(ctx)
	return ladoCompletionChecksRead(rows, err, "list the open LADO completion checks")
}

// LadoCompletionSettings returns the completion settings, or
// domain.DefaultLadoCompletionSettings while none are stored.
func (s *Store) LadoCompletionSettings(ctx context.Context) (domain.LadoCompletionSettings, error) {
	row, err := s.qr.GetLadoCompletionSettings(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.DefaultLadoCompletionSettings(), nil
	}
	if err != nil {
		return domain.LadoCompletionSettings{}, errors.Errorf("read LADO completion settings: %w", err)
	}
	return domain.LadoCompletionSettings{
		Mode:      domain.LadoCompletionMode(row.Mode),
		Parts:     row.Parts != 0,
		MaxChecks: int(row.MaxChecks),
		ModeSince: row.ModeSince.UTC(),
	}, nil
}

// SetLadoCompletionSettings stores next at at, with audit, and returns the
// settings as stored: ModeSince becomes at when the mode changes and stays
// otherwise (domain.LadoCompletionSettings.Change). Settings that fail
// Validate are refused with domain.ErrLadoCompletionSettingsInvalid.
func (s *Store) SetLadoCompletionSettings(ctx context.Context, next domain.LadoCompletionSettings, at time.Time, audit ...domain.LadoAuditEvent) (domain.LadoCompletionSettings, error) {
	if err := next.Validate(); err != nil {
		return domain.LadoCompletionSettings{}, err
	}
	if at.IsZero() {
		return domain.LadoCompletionSettings{}, errors.New("set LADO completion settings: time is required")
	}
	var stored domain.LadoCompletionSettings
	err := s.ladoCompletionTx(ctx, "set LADO completion settings", func(q *gen.Queries) error {
		current := domain.DefaultLadoCompletionSettings()
		row, err := q.GetLadoCompletionSettings(ctx)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			current.Mode = "" // no row yet: the first write sets ModeSince
		case err != nil:
			return err
		default:
			current.Mode, current.ModeSince = domain.LadoCompletionMode(row.Mode), row.ModeSince.UTC()
		}
		stored = current.Change(next, at.UTC())
		if err := q.UpsertLadoCompletionSettings(ctx, gen.UpsertLadoCompletionSettingsParams{
			Mode:      string(stored.Mode),
			Parts:     ladoBool(stored.Parts),
			MaxChecks: int64(stored.MaxChecks),
			ModeSince: stored.ModeSince.UTC(),
			UpdatedAt: at.UTC(),
		}); err != nil {
			return err
		}
		return appendLadoAuditEventsTx(ctx, q, audit)
	})
	if err != nil {
		return domain.LadoCompletionSettings{}, err
	}
	return stored, nil
}

// LatestLadoDoneReport returns the id and time of a session's newest done
// report; false while it reported none.
func (s *Store) LatestLadoDoneReport(ctx context.Context, sessionID domain.SessionID) (domain.LadoCompletionDone, bool, error) {
	row, err := s.qr.LatestLadoDoneReport(ctx, string(sessionID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LadoCompletionDone{}, false, nil
	}
	if err != nil {
		return domain.LadoCompletionDone{}, false, errors.Errorf("read the newest done report of session %s: %w", sessionID, err)
	}
	return domain.LadoCompletionDone{ReportID: row.ID, At: row.CreatedAt.UTC()}, true, nil
}

// UseLadoPresenceProof stores a presence proof as used, once: a completion
// acceptance or a settings change records the proof that allowed it before
// it writes, so the proof cannot be used again (ADR 0002). A used nonce
// returns domain.ErrLadoPresenceReplayed and writes nothing.
func (s *Store) UseLadoPresenceProof(ctx context.Context, proof domain.LadoPresenceProof) error {
	if proof.Nonce == "" || proof.Action == "" || proof.UsedAt.IsZero() {
		return errors.New("use LADO presence proof: a nonce, an action and a time are required")
	}
	err := s.ladoCompletionTx(ctx, "use LADO presence proof", func(q *gen.Queries) error {
		return insertLadoPresenceProof(ctx, q, proof)
	})
	return unwrapLadoSentinel(err)
}

// ladoCompletionTx runs fn in a write transaction under the write lock.
func (s *Store) ladoCompletionTx(ctx context.Context, what string, fn func(*gen.Queries) error) error {
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	return s.inTx(ctx, what, fn)
}

// ladoCompletionWrite runs one conditional update and, when it changed a
// row, appends audit in the same transaction. It reports whether a row
// changed.
func (s *Store) ladoCompletionWrite(ctx context.Context, what string, audit []domain.LadoAuditEvent, update func(*gen.Queries) (int64, error)) (bool, error) {
	var changed bool
	err := s.ladoCompletionTx(ctx, what, func(q *gen.Queries) error {
		n, err := update(q)
		if err != nil || n == 0 {
			return err
		}
		changed = true
		return appendLadoAuditEventsTx(ctx, q, audit)
	})
	return changed, err
}

// appendLadoAuditEventsTx appends each event in order.
func appendLadoAuditEventsTx(ctx context.Context, q *gen.Queries, events []domain.LadoAuditEvent) error {
	for _, ev := range events {
		if _, err := appendLadoAuditEventTx(ctx, q, ev); err != nil {
			return err
		}
	}
	return nil
}

// ladoCompletionJSON encodes v, or empty when v is nil.
func ladoCompletionJSON[T any](v, empty T) (string, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	if string(data) == "null" {
		data, err = json.Marshal(empty)
	}
	return string(data), err
}

func ladoCompletionCheckRead(row gen.LadoCompletionCheck, err error, what string) (domain.LadoCompletionCheck, bool, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LadoCompletionCheck{}, false, nil
	}
	if err != nil {
		return domain.LadoCompletionCheck{}, false, errors.Errorf("%s: %w", what, err)
	}
	check, err := ladoCompletionCheckFromGen(row)
	if err != nil {
		return domain.LadoCompletionCheck{}, false, errors.Errorf("%s: %w", what, err)
	}
	return check, true, nil
}

func ladoCompletionChecksRead(rows []gen.LadoCompletionCheck, err error, what string) ([]domain.LadoCompletionCheck, error) {
	if err != nil {
		return nil, errors.Errorf("%s: %w", what, err)
	}
	checks := make([]domain.LadoCompletionCheck, 0, len(rows))
	for _, row := range rows {
		check, err := ladoCompletionCheckFromGen(row)
		if err != nil {
			return nil, errors.Errorf("%s: %w", what, err)
		}
		checks = append(checks, check)
	}
	return checks, nil
}

func ladoCompletionCheckFromGen(row gen.LadoCompletionCheck) (domain.LadoCompletionCheck, error) {
	c := domain.LadoCompletionCheck{
		ID:                 domain.LadoCompletionCheckID(row.ID),
		TaskID:             domain.LadoTaskID(row.TaskID),
		ExecutionSessionID: domain.SessionID(row.ExecutionSessionID),
		ReportID:           row.ReportID,
		ReportedAt:         row.ReportedAt.UTC(),
		Mode:               domain.LadoCompletionMode(row.Mode),
		Role:               row.Role,
		PartID:             row.PartID,
		State:              domain.LadoCompletionState(row.State),
		Result:             domain.LadoCompletionResult(row.Result),
		Summary:            row.Summary,
		Escalation:         domain.LadoCompletionEscalation(row.Escalation),
		JudgeSessionID:     domain.SessionID(row.JudgeSessionID),
		JudgeModel:         row.JudgeModel,
		JudgeEffort:        row.JudgeEffort,
		Attempts:           int(row.JudgeAttempts),
		Rating:             domain.LadoCompletionRating(row.Rating),
		CreatedAt:          row.CreatedAt.UTC(),
		Heads:              map[string]string{},
		Dirty:              []string{},
		Conditions:         []domain.LadoCompletionCondition{},
		Missing:            []domain.LadoCompletionMissing{},
		JudgeSessions:      []domain.SessionID{},
	}
	if row.StartedAt.Valid {
		c.StartedAt = row.StartedAt.Time.UTC()
	}
	if row.JudgedAt.Valid {
		c.JudgedAt = row.JudgedAt.Time.UTC()
	}
	for _, field := range []struct {
		name string
		raw  string
		into any
	}{
		{"heads", row.HeadsJson, &c.Heads},
		{"dirty", row.DirtyJson, &c.Dirty},
		{"conditions", row.ConditionsJson, &c.Conditions},
		{"missing", row.MissingJson, &c.Missing},
		{"judge sessions", row.JudgeSessionsJson, &c.JudgeSessions},
	} {
		if err := json.Unmarshal([]byte(field.raw), field.into); err != nil {
			return domain.LadoCompletionCheck{}, errors.Errorf("read the %s of check %s: %w", field.name, row.ID, err)
		}
	}
	return c, nil
}
