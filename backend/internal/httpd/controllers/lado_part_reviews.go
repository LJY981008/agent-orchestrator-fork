package controllers

// LADO fork: part reviews (issue #106, docs/LJY-PRD/TDD.md §5.4). A part
// reviewer submits its verdict through POST
// /api/v1/lado/part-reviews/{reviewId}/submit, and the parts read shows each
// part's last review with its times and its reviewer session's tokens.

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
)

// LadoPartReviewSubmitInput is a part reviewer's verdict, as the queue
// service's SubmitPartReview takes it: the same fields as
// ladoqueue.SubmitPartReviewInput.
type LadoPartReviewSubmitInput struct {
	ReviewID  domain.LadoPartReviewID
	SessionID domain.SessionID
	Verdict   domain.LadoPartReviewVerdict
	Findings  string
}

// LadoPartReviewSubmitter takes a part reviewer's verdict. The queue service
// implements it: it takes the verdict once, from the row's running reviewer
// session, and answers LADO_PART_REVIEW_NOT_FOUND (404),
// LADO_PART_REVIEW_SUBMIT_REFUSED (409) or LADO_PART_REVIEW_INVALID (400).
type LadoPartReviewSubmitter interface {
	SubmitPartReview(ctx context.Context, in LadoPartReviewSubmitInput) (domain.LadoPartReview, error)
}

// LadoPartReviewReader reads a parts run's part reviews and what a reviewer
// session spent, for the parts read. The store implements it.
type LadoPartReviewReader interface {
	LadoPartReviews(ctx context.Context, entry domain.LadoQueueEntryID) ([]domain.LadoPartReview, error)
	LadoSessionUsage(ctx context.Context, id domain.SessionID) (domain.LadoPlanSessionUsage, error)
}

const (
	ladoPartReviewSubmitPath = "/api/v1/lado/part-reviews/{reviewId}/submit"
	// maxLadoPartReviewBody fits the findings cap with room for JSON escapes.
	maxLadoPartReviewBody = 8 * domain.LadoPartReviewFindingsMaxBytes
)

func (c *LadoController) registerPartReviews(r chi.Router) {
	r.Post("/lado/part-reviews/{reviewId}/submit", c.submitPartReview)
}

func (c *LadoController) submitPartReview(w http.ResponseWriter, r *http.Request) {
	if c.PartReviewSubmitter == nil {
		apispec.NotImplemented(w, r, "POST", ladoPartReviewSubmitPath)
		return
	}
	var req SubmitLadoPartReviewRequest
	if !decodeLadoBody(w, r, maxLadoPartReviewBody, &req) {
		return
	}
	verdict := domain.LadoPartReviewVerdict(req.Verdict)
	switch {
	case strings.TrimSpace(req.SessionID) == "":
		envelope.WriteError(w, r, apierr.Invalid("LADO_PART_REVIEW_INVALID", "Name the reviewer session.", nil))
		return
	case !verdict.Valid():
		envelope.WriteError(w, r, apierr.Invalid("LADO_PART_REVIEW_INVALID", "The verdict is approved or changes_requested.", nil))
		return
	case len(req.Findings) > domain.LadoPartReviewFindingsMaxBytes:
		envelope.WriteError(w, r, apierr.Invalid("LADO_PART_REVIEW_INVALID", "The findings are over 64 KiB.", nil))
		return
	}
	review, err := c.PartReviewSubmitter.SubmitPartReview(r.Context(), LadoPartReviewSubmitInput{
		ReviewID:  domain.LadoPartReviewID(chi.URLParam(r, "reviewId")),
		SessionID: domain.SessionID(req.SessionID),
		Verdict:   verdict,
		Findings:  req.Findings,
	})
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoPartReviewResponse(review, domain.LadoPlanSessionUsage{}))
}

// ladoPartReviewResponse is one part review row with its reviewer session's
// usage.
func ladoPartReviewResponse(review domain.LadoPartReview, usage domain.LadoPlanSessionUsage) LadoPartReviewResponse {
	return LadoPartReviewResponse{
		State: string(review.State), Round: review.Round, Attempt: review.Attempt,
		Harness: string(review.Harness), Model: review.Model, Effort: review.Effort,
		PartDoneAt:  ladoOptionalTime(review.PartDoneAt),
		StartedAt:   ladoOptionalTime(review.StartedAt),
		SubmittedAt: ladoOptionalTime(review.SubmittedAt),
		WaitMs:      ladoSpanMs(review.PartDoneAt, review.SubmittedAt),
		ReviewMs:    ladoSpanMs(review.StartedAt, review.SubmittedAt),
		InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens, CostNanos: usage.CostNanos,
		Findings: review.Findings, ReviewerSessionID: string(review.ReviewerSessionID),
	}
}

// ladoSpanMs is from..to in milliseconds; nil while either is unknown or the
// clock went back.
func ladoSpanMs(from, to time.Time) *int64 {
	if from.IsZero() || to.IsZero() || to.Before(from) {
		return nil
	}
	ms := to.Sub(from).Milliseconds()
	return &ms
}

// ladoPartReviewOfPart is one part's last review row and how many rounds its
// review took.
type ladoPartReviewOfPart struct {
	last   domain.LadoPartReview
	rounds int
}

// partReviewsOf reads the run's part reviews by part: each part's last row
// (the store lists them by part, round and attempt) and its rounds. Nil while
// the controller has no reader or the run is not known yet.
func (c *LadoController) partReviewsOf(ctx context.Context, entry domain.LadoQueueEntryID) (map[string]ladoPartReviewOfPart, error) {
	if c.PartReviews == nil || entry == "" {
		return nil, nil
	}
	rows, err := c.PartReviews.LadoPartReviews(ctx, entry)
	if err != nil {
		return nil, apierr.InternalCause("LADO_PART_REVIEWS_LOAD_FAILED", "Failed to load the parts' reviews", err)
	}
	out := make(map[string]ladoPartReviewOfPart, len(rows))
	for _, row := range rows {
		got := out[row.PartID]
		if got.last.ID == "" || row.Round > got.last.Round || (row.Round == got.last.Round && row.Attempt >= got.last.Attempt) {
			got.last = row
		}
		got.rounds = max(got.rounds, row.Round)
		out[row.PartID] = got
	}
	return out, nil
}

// partReviewResponse is a part's last review with its reviewer session's
// tokens.
func (c *LadoController) partReviewResponse(ctx context.Context, review ladoPartReviewOfPart) (*LadoPartReviewResponse, error) {
	var usage domain.LadoPlanSessionUsage
	if review.last.ReviewerSessionID != "" {
		var err error
		usage, err = c.PartReviews.LadoSessionUsage(ctx, review.last.ReviewerSessionID)
		if err != nil {
			return nil, apierr.InternalCause("LADO_PART_REVIEWS_LOAD_FAILED", "Failed to load the parts' reviews", err)
		}
	}
	resp := ladoPartReviewResponse(review.last, usage)
	return &resp, nil
}
