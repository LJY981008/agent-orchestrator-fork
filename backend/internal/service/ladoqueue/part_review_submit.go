package ladoqueue

// A part reviewer's verdict (#106, docs/LJY-PRD/TDD.md §5.4): the reviewer
// submits once, through `ao lado part-review submit`, and LADO's API passes
// it here. The verdict only records; the dispatcher's next pass, which it
// wakes, stops the reviewer and acts on it.

import (
	"context"
	"fmt"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// The errors of a part reviewer's submission. A store failure is a plain
// error, which the API answers with its own internal error.
const (
	CodePartReviewNotFound      = "LADO_PART_REVIEW_NOT_FOUND"
	CodePartReviewSubmitRefused = "LADO_PART_REVIEW_SUBMIT_REFUSED"
	CodePartReviewInvalid       = "LADO_PART_REVIEW_INVALID"
)

// SubmitPartReviewInput is a part reviewer's submission.
type SubmitPartReviewInput struct {
	ReviewID domain.LadoPartReviewID
	// SessionID is the session that submits, which must be the row's
	// running reviewer.
	SessionID domain.SessionID
	Verdict   domain.LadoPartReviewVerdict
	// Findings are what the reviewer asks to fix; a request for changes
	// needs some.
	Findings string
}

// SubmitPartReview records a part reviewer's verdict, once: only the running
// reviewer of the row may submit, with one of the two verdicts and findings
// within LadoPartReviewFindingsMaxBytes. It wakes the dispatcher and returns
// the row as recorded.
func (s *Service) SubmitPartReview(ctx context.Context, in SubmitPartReviewInput) (domain.LadoPartReview, error) {
	row, ok, err := s.deps.Store.LadoPartReview(ctx, in.ReviewID)
	if err != nil {
		return domain.LadoPartReview{}, errors.Errorf("read part review %s: %w", in.ReviewID, err)
	}
	if !ok {
		return domain.LadoPartReview{}, apierr.NotFound(CodePartReviewNotFound, "No part review has this id.")
	}
	switch {
	case !in.Verdict.Valid():
		return domain.LadoPartReview{}, apierr.Invalid(CodePartReviewInvalid, "The verdict must be approved or changes_requested.", nil)
	case len(in.Findings) > domain.LadoPartReviewFindingsMaxBytes:
		return domain.LadoPartReview{}, apierr.Invalid(CodePartReviewInvalid,
			fmt.Sprintf("The findings exceed %d bytes.", domain.LadoPartReviewFindingsMaxBytes), nil)
	case in.Verdict == domain.LadoPartReviewVerdictChangesRequested && strings.TrimSpace(in.Findings) == "":
		return domain.LadoPartReview{}, apierr.Invalid(CodePartReviewInvalid, "A request for changes needs its findings.", nil)
	}
	if row.State != domain.LadoPartReviewRunning || in.SessionID == "" || row.ReviewerSessionID != in.SessionID {
		return domain.LadoPartReview{}, partReviewRefused(row)
	}
	to := domain.LadoPartReviewApproved
	if in.Verdict == domain.LadoPartReviewVerdictChangesRequested {
		to = domain.LadoPartReviewChanges
	}
	now := s.deps.Clock().UTC()
	recorded, err := s.deps.Store.SetLadoPartReviewState(ctx, row.ID, []domain.LadoPartReviewState{domain.LadoPartReviewRunning}, to,
		strings.TrimSpace(in.Findings), "", now)
	if err != nil {
		return domain.LadoPartReview{}, errors.Errorf("record the verdict of part review %s: %w", row.ID, err)
	}
	if !recorded {
		return domain.LadoPartReview{}, partReviewRefused(row)
	}
	stored, ok, err := s.deps.Store.LadoPartReview(ctx, row.ID)
	if err != nil || !ok {
		return domain.LadoPartReview{}, errors.Errorf("read part review %s after its verdict: found %v: %w", row.ID, ok, err)
	}
	payload := map[string]any{
		"task": stored.TaskID, "part": stored.PartID, "review": stored.ID, "round": stored.Round, "attempt": stored.Attempt, "state": stored.State,
		"stage": string(domain.LadoStagePartReview), "harness": stored.Harness, "model": stored.Model, "effort": stored.Effort,
		"waitMs": stored.SubmittedAt.Sub(stored.PartDoneAt).Milliseconds(), "findingsBytes": len(stored.Findings),
	}
	if !stored.StartedAt.IsZero() {
		payload["reviewMs"] = stored.SubmittedAt.Sub(stored.StartedAt).Milliseconds()
	}
	s.appendAudit(ctx, s.audit("part_review.finished", stored.QueueEntryID, payload))
	s.deps.Log.Info("LADO recorded a part reviewer's verdict", "task", stored.TaskID, "part", stored.PartID, "round", stored.Round, "verdict", stored.State)
	s.Wake()
	return stored, nil
}

// partReviewRefused is the error of a submission the row does not take: it
// is not running, or another session submits.
func partReviewRefused(row domain.LadoPartReview) error {
	return apierr.Conflict(CodePartReviewSubmitRefused, "Only this part review's running reviewer can submit its verdict, once.",
		map[string]any{"state": string(row.State)})
}
