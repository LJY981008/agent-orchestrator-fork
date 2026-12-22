package store

// LADO fork: self-watch probes (issue #170). The failures LADO already keeps
// in its tables, read as self-watch events from a time on, the same time
// included, so the collector can move a cursor and drop the keys it saw at
// the cursor's time. Every event is an error. Key is "<table>:<row key>",
// unique per failure; Kind is the failure code, the audit action, the report
// state or the head of the automation error. The check runner's error and
// timed_out runs and lado_verifications are not read here (issue #125 reads
// them), and neither is a table whose only time is not the failure's.

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// The kinds of the probe events whose table has no code of its own.
const (
	ladoSelfKindPlanDelivery   = "plan_delivery_failed"
	ladoSelfKindCritiqueFailed = "plan_critique_failed"
	ladoSelfKindAccountLimited = "account_limited"
	ladoSelfKindStalled        = "stalled"
	ladoSelfKindAutomation     = "automation_failed"

	// ladoSelfAutomationKindRunes caps the head of an automation error used
	// as its kind.
	ladoSelfAutomationKindRunes = 80
)

// LadoSelfProbeEvents reads up to limit failures of one probe source, of
// every project, at or after from, in (At, Key) order. The sources are
// lado_failure (failed plan requests but the developer's replacements, failed
// plan critiques, execution.timed_out and part.failed audit events),
// worker_report (stuck and needs_input reports, all of them, and account
// limits and stalls of LADO sessions) and automation (failed automation runs).
func (s *Store) LadoSelfProbeEvents(ctx context.Context, source domain.LadoSelfWatchSource, from time.Time, limit int) ([]domain.LadoSelfEvent, error) {
	if limit <= 0 {
		return []domain.LadoSelfEvent{}, nil
	}
	from = from.UTC()
	var reads []func() ([]domain.LadoSelfEvent, error)
	switch source {
	case domain.LadoSelfSourceLadoFailure:
		reads = append(reads,
			func() ([]domain.LadoSelfEvent, error) { return s.ladoSelfPlanRequestEvents(ctx, from, limit) },
			func() ([]domain.LadoSelfEvent, error) { return s.ladoSelfCritiqueEvents(ctx, from, limit) },
			func() ([]domain.LadoSelfEvent, error) { return s.ladoSelfAuditEvents(ctx, from, limit) },
		)
	case domain.LadoSelfSourceWorkerReport:
		reads = append(reads,
			func() ([]domain.LadoSelfEvent, error) { return s.ladoSelfReportEvents(ctx, from, limit) },
			func() ([]domain.LadoSelfEvent, error) { return s.ladoSelfAccountLimitEvents(ctx, from, limit) },
			func() ([]domain.LadoSelfEvent, error) { return s.ladoSelfStallEvents(ctx, from, limit) },
		)
	case domain.LadoSelfSourceAutomation:
		reads = append(reads, func() ([]domain.LadoSelfEvent, error) { return s.ladoSelfAutomationEvents(ctx, from, limit) })
	default:
		return nil, errors.Errorf("read LADO self-watch probe: %q is not a probe source", source)
	}
	out := []domain.LadoSelfEvent{}
	for _, read := range reads {
		events, err := read()
		if err != nil {
			return nil, errors.Errorf("read LADO self-watch probe %s: %w", source, err)
		}
		out = append(out, events...)
	}
	sortLadoSelfEvents(out)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// ListLadoSelfPRChecks lists the checks of the open and draft PRs of a
// project's sessions, by PR, check name and commit, with the LADO task the
// session runs when it runs one.
func (s *Store) ListLadoSelfPRChecks(ctx context.Context, project domain.ProjectID) ([]domain.LadoSelfPRCheck, error) {
	rows, err := s.qr.ListLadoSelfPRChecks(ctx, &project)
	if err != nil {
		return nil, errors.Errorf("list LADO self-watch PR checks: %w", err)
	}
	out := make([]domain.LadoSelfPRCheck, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.LadoSelfPRCheck{
			PRURL:      row.PRURL,
			Name:       row.Name,
			CommitHash: row.CommitHash,
			Status:     string(row.Status),
			SessionID:  row.SessionID,
			TaskID:     domain.LadoTaskID(row.TaskID),
		})
	}
	return out, nil
}

func (s *Store) ladoSelfPlanRequestEvents(ctx context.Context, from time.Time, limit int) ([]domain.LadoSelfEvent, error) {
	rows, err := s.qr.ListLadoSelfFailedPlanRequests(ctx, gen.ListLadoSelfFailedPlanRequestsParams{
		FromAt: ladoSelfSince(from), RowLimit: int64(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.LadoSelfEvent, 0, len(rows))
	for _, row := range rows {
		kind := row.FailureCode
		if kind == "" {
			kind = ladoSelfKindPlanDelivery
		}
		out = append(out, ladoSelfProbeEvent(domain.LadoSelfSourceLadoFailure, "lado_plan_requests", row.ID,
			kind, row.DeliveryError, row.ProjectID, row.SessionID, row.TaskID, ladoTimeFromNull(row.FailedAt)))
	}
	return out, nil
}

func (s *Store) ladoSelfCritiqueEvents(ctx context.Context, from time.Time, limit int) ([]domain.LadoSelfEvent, error) {
	rows, err := s.qr.ListLadoSelfFailedPlanCritiques(ctx, gen.ListLadoSelfFailedPlanCritiquesParams{
		FromAt: ladoSelfSince(from), RowLimit: int64(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.LadoSelfEvent, 0, len(rows))
	for _, row := range rows {
		out = append(out, ladoSelfProbeEvent(domain.LadoSelfSourceLadoFailure, "lado_plan_critiques", row.ID,
			ladoSelfKindCritiqueFailed, row.FailureReason, row.ProjectID, row.SessionID, row.TaskID,
			ladoTimeFromNull(row.FinishedAt)))
	}
	return out, nil
}

// ladoSelfAuditPayload is the part of the execution.timed_out and part.failed
// audit payloads a probe event carries.
type ladoSelfAuditPayload struct {
	Task     string `json:"task"`
	Session  string `json:"session"`
	Part     string `json:"part"`
	Reason   string `json:"reason"`
	Deadline string `json:"deadline"`
}

func (s *Store) ladoSelfAuditEvents(ctx context.Context, from time.Time, limit int) ([]domain.LadoSelfEvent, error) {
	rows, err := s.qr.ListLadoSelfFailureAuditEvents(ctx, gen.ListLadoSelfFailureAuditEventsParams{
		FromAt: from, RowLimit: int64(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.LadoSelfEvent, 0, len(rows))
	for _, row := range rows {
		var payload ladoSelfAuditPayload
		// A payload that does not parse still names a failure; it only
		// carries less.
		_ = json.Unmarshal([]byte(row.PayloadJson), &payload)
		session := payload.Session
		if session == "" && row.SubjectKind == "execution" {
			session = row.SubjectID
		}
		task := row.TaskID
		if task == "" {
			task = payload.Task
		}
		var detail string
		switch {
		case payload.Part != "" && payload.Reason != "":
			detail = "part " + payload.Part + ": " + payload.Reason
		case payload.Part != "":
			detail = "part " + payload.Part
		case payload.Reason != "":
			detail = payload.Reason
		case payload.Deadline != "":
			detail = "deadline " + payload.Deadline
		}
		out = append(out, ladoSelfProbeEvent(domain.LadoSelfSourceLadoFailure, "lado_audit_events", strconv.FormatInt(row.ID, 10),
			row.Action, detail, row.ProjectID, session, task, row.At))
	}
	return out, nil
}

func (s *Store) ladoSelfReportEvents(ctx context.Context, from time.Time, limit int) ([]domain.LadoSelfEvent, error) {
	rows, err := s.qr.ListLadoSelfWorkerReports(ctx, gen.ListLadoSelfWorkerReportsParams{
		FromAt: from, RowLimit: int64(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.LadoSelfEvent, 0, len(rows))
	for _, row := range rows {
		out = append(out, ladoSelfProbeEvent(domain.LadoSelfSourceWorkerReport, "reports", row.ID,
			"report:"+row.State, row.Note, row.ProjectID, row.SessionID, row.TaskID, row.CreatedAt))
	}
	return out, nil
}

func (s *Store) ladoSelfAccountLimitEvents(ctx context.Context, from time.Time, limit int) ([]domain.LadoSelfEvent, error) {
	rows, err := s.qr.ListLadoSelfAccountLimits(ctx, gen.ListLadoSelfAccountLimitsParams{
		FromAt: ladoSelfSince(from), RowLimit: int64(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.LadoSelfEvent, 0, len(rows))
	for _, row := range rows {
		at := ladoTimeFromNull(row.LimitSeenAt)
		detail := ""
		if reset := ladoTimeFromNull(row.LimitResetAt); !reset.IsZero() {
			detail = "resets at " + reset.Format(time.RFC3339)
		}
		out = append(out, ladoSelfProbeEvent(domain.LadoSelfSourceWorkerReport, "lado_session_watch",
			ladoSelfWatchRowKey(row.SessionID, "limited", at), ladoSelfKindAccountLimited, detail,
			row.ProjectID, row.SessionID, row.TaskID, at))
	}
	return out, nil
}

func (s *Store) ladoSelfStallEvents(ctx context.Context, from time.Time, limit int) ([]domain.LadoSelfEvent, error) {
	rows, err := s.qr.ListLadoSelfStalls(ctx, gen.ListLadoSelfStallsParams{
		FromAt: ladoSelfSince(from), RowLimit: int64(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.LadoSelfEvent, 0, len(rows))
	for _, row := range rows {
		at := ladoTimeFromNull(row.StalledAt)
		out = append(out, ladoSelfProbeEvent(domain.LadoSelfSourceWorkerReport, "lado_session_watch",
			ladoSelfWatchRowKey(row.SessionID, "stalled", at), ladoSelfKindStalled,
			"stall "+strconv.FormatInt(row.Stalls, 10), row.ProjectID, row.SessionID, row.TaskID, at))
	}
	return out, nil
}

func (s *Store) ladoSelfAutomationEvents(ctx context.Context, from time.Time, limit int) ([]domain.LadoSelfEvent, error) {
	rows, err := s.qr.ListLadoSelfFailedAutomationRuns(ctx, gen.ListLadoSelfFailedAutomationRunsParams{
		FromAt: ladoSelfSince(from), RowLimit: int64(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.LadoSelfEvent, 0, len(rows))
	for _, row := range rows {
		message := strings.TrimSpace(row.ErrorMessage.String)
		kind := ladoSelfAutomationKind(message)
		detail := row.DisplayName
		if message != "" {
			detail += ": " + message
		}
		session := ""
		if row.SessionID != nil {
			session = string(*row.SessionID)
		}
		out = append(out, ladoSelfProbeEvent(domain.LadoSelfSourceAutomation, "automation_runs", string(row.ID),
			kind, detail, row.ProjectID, session, "", ladoTimeFromNull(row.FinishedAt)))
	}
	return out, nil
}

// ladoSelfProbeEvent builds one probe event: an error whose location is its
// table and whose key is "<table>:<row key>".
func ladoSelfProbeEvent(source domain.LadoSelfWatchSource, table, rowKey, kind, detail, project, session, task string, at time.Time) domain.LadoSelfEvent {
	return domain.LadoSelfEvent{
		Source:    source,
		Level:     domain.LadoSelfLevelError,
		Key:       table + ":" + rowKey,
		Kind:      kind,
		Location:  table,
		Detail:    ladoSelfClip(detail, domain.LadoSelfEventDetailMaxBytes),
		ProjectID: domain.ProjectID(project),
		SessionID: domain.SessionID(session),
		TaskID:    domain.LadoTaskID(task),
		At:        at.UTC(),
	}
}

// ladoSelfWatchRowKey keys a session-watch failure by session, kind and
// time: the row is the session's, and a later limit or stall moves its time.
func ladoSelfWatchRowKey(session, what string, at time.Time) string {
	return session + "/" + what + "/" + at.UTC().Format(time.RFC3339Nano)
}

// ladoSelfAutomationKind is the first line of an automation error, cut to
// ladoSelfAutomationKindRunes runes, or automation_failed for none.
func ladoSelfAutomationKind(message string) string {
	line, _, _ := strings.Cut(message, "\n")
	line = strings.TrimSpace(line)
	if line == "" {
		return ladoSelfKindAutomation
	}
	if utf8.RuneCountInString(line) > ladoSelfAutomationKindRunes {
		line = string([]rune(line)[:ladoSelfAutomationKindRunes])
	}
	return line
}

// ladoSelfClip cuts s to at most n bytes on a rune boundary.
func ladoSelfClip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// sortLadoSelfEvents orders events by time, then key.
func sortLadoSelfEvents(events []domain.LadoSelfEvent) {
	slices.SortStableFunc(events, func(a, b domain.LadoSelfEvent) int {
		if c := a.At.Compare(b.At); c != 0 {
			return c
		}
		return strings.Compare(a.Key, b.Key)
	})
}
