package store

// LADO fork: the records service/ladodecision measures decisions from (issue
// #280). Every read is of records LADO and AO already keep.

import (
	"context"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladodecision"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// ListLadoDecisionPlanApprovals returns the plan approvals made in [from, to)
// with their revision and approval bundle.
func (s *Store) ListLadoDecisionPlanApprovals(ctx context.Context, from, to time.Time) ([]ladodecision.PlanApproval, error) {
	rows, err := s.qr.ListLadoDecisionPlanApprovals(ctx, gen.ListLadoDecisionPlanApprovalsParams{FromAt: from.UTC(), ToAt: to.UTC()})
	if err != nil {
		return nil, errors.Errorf("list the LADO decision plan approvals: %w", err)
	}
	out := make([]ladodecision.PlanApproval, len(rows))
	for i, row := range rows {
		out[i] = ladodecision.PlanApproval{
			ID:                row.ID,
			ProjectID:         domain.ProjectID(row.ProjectID),
			ApprovedAt:        row.ApprovedAt.UTC(),
			RevisionCreatedAt: row.RevisionCreatedAt.UTC(),
			BundleID:          row.BundleID,
		}
	}
	return out, nil
}

// ListLadoDecisionIntegrationApprovals returns the integration approvals made
// in [from, to) with the time each execution was verified.
func (s *Store) ListLadoDecisionIntegrationApprovals(ctx context.Context, from, to time.Time) ([]ladodecision.IntegrationApproval, error) {
	rows, err := s.qr.ListLadoDecisionIntegrationApprovals(ctx, gen.ListLadoDecisionIntegrationApprovalsParams{FromAt: from.UTC(), ToAt: to.UTC()})
	if err != nil {
		return nil, errors.Errorf("list the LADO decision integration approvals: %w", err)
	}
	out := make([]ladodecision.IntegrationApproval, len(rows))
	for i, row := range rows {
		out[i] = ladodecision.IntegrationApproval{
			ID:         row.ID,
			ProjectID:  domain.ProjectID(row.ProjectID),
			ApprovedAt: row.ApprovedAt.UTC(),
			VerifiedAt: ladoTimeFromNull(row.VerifiedAt),
		}
	}
	return out, nil
}

// ListLadoDecisionAskAnswers returns, oldest first, every Ask record before
// to of the questions answered in [from, to).
func (s *Store) ListLadoDecisionAskAnswers(ctx context.Context, from, to time.Time) ([]ladodecision.AskAnswer, error) {
	rows, err := s.qr.ListLadoDecisionAskAnswers(ctx, gen.ListLadoDecisionAskAnswersParams{FromAt: from.UTC(), ToAt: to.UTC()})
	if err != nil {
		return nil, errors.Errorf("list the LADO decision ask answers: %w", err)
	}
	out := make([]ladodecision.AskAnswer, len(rows))
	for i, row := range rows {
		out[i] = ladodecision.AskAnswer{
			ID:        row.ID,
			ProjectID: domain.ProjectID(row.ProjectID),
			SessionID: domain.SessionID(row.SessionID),
			AskKey:    row.AskKey,
			Kind:      domain.LadoAskKind(row.Kind),
			Outcome:   domain.LadoAskOutcome(row.Outcome),
			CreatedAt: row.CreatedAt.UTC(),
		}
	}
	return out, nil
}

// ListLadoDecisionNeedsInputReports returns the sessions' needs_input reports
// before to, oldest first.
func (s *Store) ListLadoDecisionNeedsInputReports(ctx context.Context, sessions []domain.SessionID, to time.Time) ([]ladodecision.NeedsInputReport, error) {
	if len(sessions) == 0 {
		return nil, nil
	}
	rows, err := s.qr.ListLadoDecisionNeedsInputReports(ctx, gen.ListLadoDecisionNeedsInputReportsParams{SessionIds: ladoMetricsIDs(sessions), ToAt: to.UTC()})
	if err != nil {
		return nil, errors.Errorf("list the LADO decision needs_input reports: %w", err)
	}
	out := make([]ladodecision.NeedsInputReport, len(rows))
	for i, row := range rows {
		out[i] = ladodecision.NeedsInputReport{SessionID: domain.SessionID(row.SessionID), Note: row.Note, CreatedAt: row.CreatedAt.UTC()}
	}
	return out, nil
}

// ListLadoDecisionChatRequests returns the chat activities of the sessions
// that carry one of the request ids, oldest first.
func (s *Store) ListLadoDecisionChatRequests(ctx context.Context, sessions []domain.SessionID, requestIDs []string) ([]ladodecision.ChatRequest, error) {
	if len(sessions) == 0 || len(requestIDs) == 0 {
		return nil, nil
	}
	ids := make([]*domain.SessionID, len(sessions))
	for i := range sessions {
		ids[i] = &sessions[i]
	}
	rows, err := s.qr.ListLadoDecisionChatRequests(ctx, gen.ListLadoDecisionChatRequestsParams{SessionIds: ids, RequestIds: requestIDs})
	if err != nil {
		return nil, errors.Errorf("list the LADO decision chat requests: %w", err)
	}
	out := make([]ladodecision.ChatRequest, 0, len(rows))
	for _, row := range rows {
		if row.SessionID == nil {
			continue
		}
		out = append(out, ladodecision.ChatRequest{SessionID: *row.SessionID, RequestID: row.RequestID, CreatedAt: row.CreatedAt.UTC()})
	}
	return out, nil
}

// ListLadoDecisionReportQuestions returns the report questions with the ids.
func (s *Store) ListLadoDecisionReportQuestions(ctx context.Context, ids []string) ([]ladodecision.ReportQuestion, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := s.qr.ListLadoDecisionReportQuestions(ctx, ids)
	if err != nil {
		return nil, errors.Errorf("list the LADO decision report questions: %w", err)
	}
	out := make([]ladodecision.ReportQuestion, len(rows))
	for i, row := range rows {
		out[i] = ladodecision.ReportQuestion{ID: row.ID, CreatedAt: row.CreatedAt.UTC()}
	}
	return out, nil
}

// ListLadoDecisionDBChangeRequests returns the DB change applies confirmed in
// [from, to) with their run and the time their presence proof was used.
func (s *Store) ListLadoDecisionDBChangeRequests(ctx context.Context, from, to time.Time) ([]ladodecision.DBChangeRequest, error) {
	rows, err := s.qr.ListLadoDecisionDBChangeRequests(ctx, gen.ListLadoDecisionDBChangeRequestsParams{FromAt: from.UTC(), ToAt: to.UTC()})
	if err != nil {
		return nil, errors.Errorf("list the LADO decision DB change requests: %w", err)
	}
	out := make([]ladodecision.DBChangeRequest, len(rows))
	for i, row := range rows {
		out[i] = ladodecision.DBChangeRequest{
			At:           row.At.UTC(),
			RunID:        row.RunID,
			ProjectID:    domain.ProjectID(row.ProjectID),
			RunCreatedAt: row.RunCreatedAt.UTC(),
			UsedAt:       ladoTimeFromNull(row.UsedAt),
		}
	}
	return out, nil
}

// ListLadoDecisionHandled returns the my_turn.handled records written at or
// after from.
func (s *Store) ListLadoDecisionHandled(ctx context.Context, from time.Time) ([]ladodecision.Handled, error) {
	rows, err := s.qr.ListLadoDecisionHandled(ctx, from.UTC())
	if err != nil {
		return nil, errors.Errorf("list the LADO decision handled records: %w", err)
	}
	out := make([]ladodecision.Handled, len(rows))
	for i, row := range rows {
		out[i] = ladodecision.Handled{SubjectKind: row.SubjectKind, SubjectID: row.SubjectID}
	}
	return out, nil
}

// ListLadoDecisionUserMessages returns the messages people wrote in the
// session and project chats of LADO mode projects in [from, to), leaving out
// Ask answers, each cut to its first 400 characters.
func (s *Store) ListLadoDecisionUserMessages(ctx context.Context, from, to time.Time) ([]ladodecision.UserMessage, error) {
	heads := domain.LadoAskAnswerHeads()
	rows, err := s.qr.ListLadoDecisionUserMessages(ctx, gen.ListLadoDecisionUserMessagesParams{
		AskAnswerPattern: heads[0] + "%", AskAnswerPatternEn: heads[1] + "%", FromAt: from.UTC(), ToAt: to.UTC(),
	})
	if err != nil {
		return nil, errors.Errorf("list the LADO decision user messages: %w", err)
	}
	out := make([]ladodecision.UserMessage, len(rows))
	for i, row := range rows {
		out[i] = ladodecision.UserMessage{CreatedAt: row.CreatedAt.UTC(), Text: row.Text}
	}
	return out, nil
}
