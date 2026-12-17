package controllers

// LADO fork: DTOs of part reviews (issue #106, docs/LJY-PRD/TDD.md §5.4).

import "time"

// LadoPartReviewIDParam names one part review row in the path.
type LadoPartReviewIDParam struct {
	ReviewID string `path:"reviewId" description:"LADO part review id: one reviewer attempt of one round of one part."`
}

// SubmitLadoPartReviewRequest is a part reviewer's verdict on its range.
type SubmitLadoPartReviewRequest struct {
	SessionID string `json:"sessionId" description:"The part reviewer's own session; LADO takes the verdict only from the review's running reviewer session."`
	Verdict   string `json:"verdict" enum:"approved,changes_requested"`
	Findings  string `json:"findings" description:"The reviewer's findings as it wrote them, at most 64 KiB; changes_requested needs them, approved may leave them empty."`
}

// LadoPartReviewResponse is one part review row: where it is, the model it
// ran with, its times and what its reviewer session spent.
type LadoPartReviewResponse struct {
	State             string     `json:"state" enum:"starting,running,approved,changes_requested,handed_off,failed,cancelled" description:"starting while LADO spawns the reviewer; running once its session is linked; approved or changes_requested once it submitted; handed_off when the integration worker fixes the findings (the part worker ended or the rounds ran out); failed when the reviewer used up its attempts; cancelled when the run ended or a failed attempt gave way to the next."`
	Round             int        `json:"round" description:"The review round, from 1; a round after the first reads only what changed since the round before."`
	Attempt           int        `json:"attempt" description:"The reviewer attempt within the round, from 1."`
	Harness           string     `json:"harness"`
	Model             string     `json:"model" description:"The model the reviewer ran with; empty for the harness's default."`
	Effort            string     `json:"effort" description:"The effort the reviewer ran with; empty for the harness's default."`
	PartDoneAt        *time.Time `json:"partDoneAt,omitempty" description:"When the part worker reported done for this round."`
	StartedAt         *time.Time `json:"startedAt,omitempty" description:"When the reviewer session was linked."`
	SubmittedAt       *time.Time `json:"submittedAt,omitempty" description:"When the reviewer submitted its verdict."`
	WaitMs            *int64     `json:"waitMs,omitempty" description:"From the part's done report to the verdict: how long the part waited for its review; omitted until the verdict."`
	ReviewMs          *int64     `json:"reviewMs,omitempty" description:"From the reviewer session's start to its verdict; omitted until the verdict."`
	InputTokens       int64      `json:"inputTokens" description:"The reviewer session's input, as AO counts it: cache reads and writes included."`
	OutputTokens      int64      `json:"outputTokens"`
	CostNanos         *int64     `json:"costNanos,omitempty" description:"AO's cost estimate of the reviewer session in nano dollars; omitted when AO priced none of its events."`
	Findings          string     `json:"findings,omitempty" description:"The reviewer's findings as it submitted them."`
	ReviewerSessionID string     `json:"reviewerSessionId,omitempty" description:"The reviewer session; omitted while LADO spawns it."`
}
