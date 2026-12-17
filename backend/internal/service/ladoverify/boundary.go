package ladoverify

// LADO fork: the review item of a parts run (#106, docs/LJY-PRD/TDD.md
// §8.5). In a parts run whose plan requires review, each part's change was
// reviewed before it merged (ladoqueue's part reviews), and AO's review of
// the integration PR is the boundary review. The review item of the
// integration execution waits for every part's review to settle, then reads
// AO's review as before; an approval with a part that merged without one
// (handed_off, failed) goes to the developer as part_review_unapproved. The
// boundary review's model is the boundary_review stage's (#103), when the
// reviewer that runs it is that stage's harness.

import (
	"context"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// boundaryModelSkipped is the note of a boundary review whose stage model
// names another harness than the reviewer that runs it.
const boundaryModelSkipped = "boundary model skipped"

// BoundaryAgent is the boundary_review stage's choice for an execution.
type BoundaryAgent struct {
	// Harness is the harness the boundary_review value names; "" without a
	// value.
	Harness domain.AgentHarness
	// Config is that value's model and effort.
	Config domain.AgentConfig
	// ProjectReviewer is the project's reviewer harness
	// (ProjectConfig.ResolveReviewerHarness of the worker's harness), which
	// runs the review when the plan names no reviewer.
	ProjectReviewer domain.ReviewerHarness
}

// set reports whether the stage has a value.
func (a BoundaryAgent) set() bool {
	return a.Harness != "" || a.Config.Model != "" || a.Config.Effort != ""
}

// BoundaryReviewer reads the boundary_review stage's choice for an
// execution: the approved snapshot's value and the project's reviewer.
type BoundaryReviewer interface {
	BoundaryReviewAgent(ctx context.Context, exec domain.LadoExecution) (BoundaryAgent, error)
}

// boundaryConfig is the model and effort a boundary review round starts
// with. planHarness is the plan's reviewer (planReviewer), which AO uses
// when it names one; else the project's reviewer runs the review. The
// stage's value goes only to the harness it names: for another reviewer, or
// a value without a model, the round starts without one, and skipped says
// so when the stage had a value.
func boundaryConfig(planHarness domain.ReviewerHarness, agent BoundaryAgent) (config domain.AgentConfig, skipped bool) {
	reviewer := planHarness
	if reviewer == "" {
		reviewer = agent.ProjectReviewer
	}
	if agent.Config.Model == "" || reviewer == "" || string(reviewer) != string(agent.Harness) {
		return domain.AgentConfig{}, agent.set()
	}
	return agent.Config, false
}

// LastPartReviews returns each part's last part review row, in the order of
// rows: the rows of one parts run in part, round and attempt order
// (store LadoPartReviews).
func LastPartReviews(rows []domain.LadoPartReview) []domain.LadoPartReview {
	var last []domain.LadoPartReview
	index := map[string]int{}
	for _, row := range rows {
		if i, ok := index[row.PartID]; ok {
			last[i] = row
			continue
		}
		index[row.PartID] = len(last)
		last = append(last, row)
	}
	return last
}

// partReviewSummaries are the part reviews as the review item's details
// name them.
func partReviewSummaries(parts []domain.LadoPartReview) []domain.LadoPartReviewSummary {
	summaries := make([]domain.LadoPartReviewSummary, len(parts))
	for i, part := range parts {
		summaries[i] = domain.LadoPartReviewSummary{Part: part.PartID, Round: part.Round, State: string(part.State), Model: part.Model, Effort: part.Effort}
	}
	return summaries
}

// partReviewsSettled reports whether every part's review settled, and
// whether every one approved.
func partReviewsSettled(parts []domain.LadoPartReview) (settled, approved bool) {
	settled, approved = true, true
	for _, part := range parts {
		if !part.State.Settled() {
			settled = false
		}
		if !part.State.Approved() {
			approved = false
		}
	}
	return settled, approved
}

// joinNote adds a note to the details' note.
func joinNote(note, more string) string {
	if note = strings.TrimSpace(note); note == "" {
		return more
	}
	return note + "; " + more
}
