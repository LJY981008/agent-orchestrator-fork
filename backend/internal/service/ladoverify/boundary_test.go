package ladoverify

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// partReviewRow is the last part review row of a part, in state.
func partReviewRow(part string, round int, state domain.LadoPartReviewState) domain.LadoPartReview {
	return domain.LadoPartReview{
		ID: domain.LadoPartReviewID("lado-part-review-" + part), QueueEntryID: "entry-1", PartID: part,
		Round: round, Attempt: 1, State: state, Model: "claude-haiku-5-5", Effort: "low",
	}
}

// #106: a parts run's integration review waits for every part review,
// passes only when every part and the boundary review approved, and asks the
// developer to confirm a part that merged without an approval.
func TestEvaluateReviewWithPartReviews(t *testing.T) {
	head := strings.Repeat("a", 40)
	now := t0.Add(3 * time.Hour)
	approvedRun := []domain.ReviewRun{reviewRunOn("rv1", head, domain.ReviewRunCompleted, domain.VerdictApproved, now.Add(-time.Hour), domain.ReviewTriggerManual)}
	changesRun := []domain.ReviewRun{reviewRunOn("rv1", head, domain.ReviewRunCompleted, domain.VerdictChangesRequested, now.Add(-time.Hour), domain.ReviewTriggerManual)}
	rounds := []domain.LadoExecutionReview{ladoRoundFor("rv1", head, 1, now.Add(-time.Hour))}
	approved := []domain.LadoPartReview{partReviewRow("api", 2, domain.LadoPartReviewApproved), partReviewRow("core", 1, domain.LadoPartReviewApproved)}
	handedOff := []domain.LadoPartReview{partReviewRow("api", 3, domain.LadoPartReviewHandedOff), partReviewRow("core", 1, domain.LadoPartReviewApproved)}
	failed := []domain.LadoPartReview{partReviewRow("api", 1, domain.LadoPartReviewApproved), partReviewRow("core", 1, domain.LadoPartReviewFailed)}

	cases := []struct {
		name    string
		parts   []domain.LadoPartReview
		rounds  []domain.LadoExecutionReview
		runs    []domain.ReviewRun
		outcome domain.LadoVerifyOutcome
		code    string
		trigger bool
	}{
		{"a part still under review waits and starts nothing", []domain.LadoPartReview{partReviewRow("api", 1, domain.LadoPartReviewRunning), partReviewRow("core", 1, domain.LadoPartReviewApproved)}, nil, nil, domain.LadoVerifyWait, domain.LadoCodeReviewPending, false},
		{"a part asked for changes waits", []domain.LadoPartReview{partReviewRow("api", 1, domain.LadoPartReviewChanges)}, rounds, approvedRun, domain.LadoVerifyWait, domain.LadoCodeReviewPending, false},
		{"a starting part waits", []domain.LadoPartReview{partReviewRow("api", 2, domain.LadoPartReviewStarting)}, rounds, approvedRun, domain.LadoVerifyWait, domain.LadoCodeReviewPending, false},
		{"settled parts start the boundary review", approved, nil, nil, domain.LadoVerifyWait, domain.LadoCodeReviewPending, true},
		{"every approval passes", approved, rounds, approvedRun, domain.LadoVerifyPass, "", false},
		{"a handed-off part asks for a confirmation", handedOff, rounds, approvedRun, domain.LadoVerifyConfirm, domain.LadoCodePartReviewUnapproved, false},
		{"a failed part asks for a confirmation", failed, rounds, approvedRun, domain.LadoVerifyConfirm, domain.LadoCodePartReviewUnapproved, false},
		{"the boundary review's changes fail", failed, rounds, changesRun, domain.LadoVerifyFail, domain.LadoCodeChangesRequested, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			item, action, err := EvaluateReview(ReviewInput{
				Required: true, PRURL: reviewTestPR, HeadSHA: head, Ready: true, Now: now,
				Rounds: c.rounds, Runs: c.runs, Parts: c.parts,
			})
			if err != nil {
				t.Fatal(err)
			}
			if item.Outcome != c.outcome || item.Code != c.code || action.Trigger != c.trigger {
				t.Fatalf("item = %s %q, trigger %v; want %s %q, trigger %v", item.Outcome, item.Code, action.Trigger, c.outcome, c.code, c.trigger)
			}
			details := reviewDetailsOf(t, item)
			if !details.Boundary || len(details.Parts) != len(c.parts) {
				t.Fatalf("details = %+v, want the boundary review and %d parts", details, len(c.parts))
			}
			for i, part := range c.parts {
				want := domain.LadoPartReviewSummary{Part: part.PartID, Round: part.Round, State: string(part.State), Model: "claude-haiku-5-5", Effort: "low"}
				if details.Parts[i] != want {
					t.Errorf("part %d = %+v, want %+v", i, details.Parts[i], want)
				}
			}
		})
	}
}

// #106: a run without part reviews keeps its record as it was: no parts or
// boundary keys in its details, and the same outcome.
func TestEvaluateReviewWithoutPartReviewsKeepsTheDetails(t *testing.T) {
	head := strings.Repeat("a", 40)
	now := t0.Add(3 * time.Hour)
	item, _, err := EvaluateReview(ReviewInput{
		Required: true, PRURL: reviewTestPR, HeadSHA: head, Ready: true, Now: now,
		Rounds:   []domain.LadoExecutionReview{ladoRoundFor("rv1", head, 1, now.Add(-time.Hour))},
		Runs:     []domain.ReviewRun{reviewRunOn("rv1", head, domain.ReviewRunCompleted, domain.VerdictApproved, now.Add(-time.Hour), domain.ReviewTriggerManual)},
		Boundary: BoundaryAgent{Harness: domain.HarnessCodex, Config: domain.AgentConfig{Model: "gpt-5"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if item.Outcome != domain.LadoVerifyPass {
		t.Fatalf("outcome = %s, want pass", item.Outcome)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(item.Details, &keys); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"parts", "boundary"} {
		if _, ok := keys[key]; ok {
			t.Errorf("details %s have %q", item.Details, key)
		}
	}
	if want := `{"rounds":1,"runId":"rv1","verdict":"approved","harness":"claude-code","note":""}`; string(item.Details) != want {
		t.Errorf("details = %s, want %s", item.Details, want)
	}
}

// #106: the boundary review starts with the boundary_review stage's model
// only when the reviewer that runs it, the plan's or else the project's, is
// the harness the value names.
func TestEvaluateReviewBoundaryModel(t *testing.T) {
	head := strings.Repeat("a", 40)
	value := domain.AgentConfig{Model: "claude-opus-5-5", Effort: "high"}
	cases := []struct {
		name     string
		reviewer string
		agent    BoundaryAgent
		harness  domain.ReviewerHarness
		config   domain.AgentConfig
		note     string
	}{
		{"the project's reviewer is the value's harness", "", BoundaryAgent{Harness: domain.HarnessClaudeCode, Config: value, ProjectReviewer: domain.ReviewerClaudeCode}, "", value, ""},
		{"the plan's reviewer is the value's harness", "Claude-Code", BoundaryAgent{Harness: domain.HarnessClaudeCode, Config: value, ProjectReviewer: domain.ReviewerCodex}, domain.ReviewerClaudeCode, value, ""},
		{"the plan's reviewer is another harness", "codex", BoundaryAgent{Harness: domain.HarnessClaudeCode, Config: value, ProjectReviewer: domain.ReviewerClaudeCode}, domain.ReviewerCodex, domain.AgentConfig{}, boundaryModelSkipped},
		{"the project's reviewer is another harness", "", BoundaryAgent{Harness: domain.HarnessClaudeCode, Config: value, ProjectReviewer: domain.ReviewerCodex}, "", domain.AgentConfig{}, boundaryModelSkipped},
		{"no value", "", BoundaryAgent{ProjectReviewer: domain.ReviewerClaudeCode}, "", domain.AgentConfig{}, ""},
		{"an unknown plan reviewer notes both", "nobody", BoundaryAgent{Harness: domain.HarnessClaudeCode, Config: value, ProjectReviewer: domain.ReviewerCodex}, "", domain.AgentConfig{}, "unknown reviewer nobody; AO chose; " + boundaryModelSkipped},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			item, action, err := EvaluateReview(ReviewInput{
				Required: true, Reviewer: c.reviewer, PRURL: reviewTestPR, HeadSHA: head, Ready: true, Now: t0,
				Parts: []domain.LadoPartReview{partReviewRow("core", 1, domain.LadoPartReviewApproved)}, Boundary: c.agent,
			})
			if err != nil {
				t.Fatal(err)
			}
			want := ReviewAction{Trigger: true, Harness: c.harness, Config: c.config}
			if !reflect.DeepEqual(action, want) {
				t.Fatalf("action = %+v, want %+v", action, want)
			}
			if note := reviewDetailsOf(t, item).Note; note != c.note {
				t.Errorf("note = %q, want %q", note, c.note)
			}
		})
	}
}

func TestLastPartReviews(t *testing.T) {
	rows := []domain.LadoPartReview{
		{PartID: "api", Round: 1, Attempt: 1, State: domain.LadoPartReviewChanges},
		{PartID: "api", Round: 2, Attempt: 1, State: domain.LadoPartReviewCancelled},
		{PartID: "api", Round: 2, Attempt: 2, State: domain.LadoPartReviewApproved},
		{PartID: "core", Round: 1, Attempt: 1, State: domain.LadoPartReviewFailed},
	}
	got := LastPartReviews(rows)
	if !reflect.DeepEqual(got, []domain.LadoPartReview{rows[2], rows[3]}) {
		t.Fatalf("last = %+v, want api round 2 attempt 2 and core", got)
	}
}

// boundaryAgents is the boundary_review stage's choice, by execution.
type boundaryAgents struct {
	agent BoundaryAgent
	asked []domain.SessionID
}

func (b *boundaryAgents) BoundaryReviewAgent(_ context.Context, exec domain.LadoExecution) (BoundaryAgent, error) {
	b.asked = append(b.asked, exec.SessionID)
	return b.agent, nil
}

// #106: a pass over a parts run's integration execution reads its part
// reviews, starts the boundary review with the stage's model, asks the
// developer to confirm a handed-off part once the boundary review approved,
// and records once when it first read the verdict. A single worker's
// execution never asks for the stage's model.
func TestTickReviewsAPartsRunsIntegration(t *testing.T) {
	agents := &boundaryAgents{agent: BoundaryAgent{Harness: domain.HarnessClaudeCode, Config: domain.AgentConfig{Model: "claude-opus-5-5", Effort: "high"}, ProjectReviewer: domain.ReviewerClaudeCode}}
	f := newVerifyFixture(t, func(d *Deps) { d.BoundaryReviewer = agents })
	integration := f.addExecution("1", verifyHead1)
	f.store.update(integration.SessionID, func(exec *domain.LadoExecution) {
		exec.Role, exec.QueueEntryID = domain.LadoRoleIntegration, "entry-1"
	})
	f.reads.updatePlan(integration.PlanRevisionID, func(plan *domain.LadoPlan) { plan.ReviewRequired = true })
	single := f.addExecution("2", verifyHead3)
	f.reads.updatePlan(single.PlanRevisionID, func(plan *domain.LadoPlan) { plan.ReviewRequired = true })
	f.store.mu.Lock()
	f.store.partReviews = map[domain.LadoQueueEntryID][]domain.LadoPartReview{"entry-1": {
		partReviewRow("api", 1, domain.LadoPartReviewChanges),
		partReviewRow("api", 2, domain.LadoPartReviewHandedOff),
		partReviewRow("core", 1, domain.LadoPartReviewApproved),
	}}
	f.store.mu.Unlock()

	f.tick()
	want := []verifyTrigger{
		{worker: integration.SessionID, prURL: integration.PR.URL, config: agents.agent.Config},
		{worker: single.SessionID, prURL: single.PR.URL},
	}
	if triggers := f.reviews.triggered(); !slices.Equal(triggers, want) {
		t.Fatalf("triggers = %+v, want %+v", triggers, want)
	}
	if !slices.Equal(agents.asked, []domain.SessionID{integration.SessionID}) {
		t.Fatalf("stage model asked for %v, want only the integration execution", agents.asked)
	}

	verdictAt := f.clock.Now()
	f.reviews.setRuns(integration.SessionID, domain.ReviewRun{ID: "review-run-1", SessionID: integration.SessionID, PRURL: integration.PR.URL, TargetSHA: verifyHead1, Status: domain.ReviewRunCompleted, Verdict: domain.VerdictApproved, CreatedAt: verdictAt})
	f.clock.advance(time.Minute)
	seenAt := f.clock.Now()
	f.tick()
	item := verifyItemOf(t, f.record(integration.SessionID, verifyHead1), domain.LadoVerifyReview)
	if item.Outcome != domain.LadoVerifyConfirm || item.Code != domain.LadoCodePartReviewUnapproved {
		t.Fatalf("review item = %s %q, want confirm part_review_unapproved", item.Outcome, item.Code)
	}
	details := reviewDetailsOf(t, item)
	wantParts := []domain.LadoPartReviewSummary{
		{Part: "api", Round: 2, State: "handed_off", Model: "claude-haiku-5-5", Effort: "low"},
		{Part: "core", Round: 1, State: "approved", Model: "claude-haiku-5-5", Effort: "low"},
	}
	if !details.Boundary || !slices.Equal(details.Parts, wantParts) || details.RunID != "review-run-1" {
		t.Fatalf("details = %+v, want the boundary review's run and the parts %+v", details, wantParts)
	}
	f.clock.advance(time.Minute)
	f.tick()
	rounds := f.store.roundsOf(integration.SessionID)
	if len(rounds) != 1 || !rounds[0].VerdictSeenAt.Equal(seenAt) {
		t.Fatalf("rounds = %+v, want the verdict seen once at %s", rounds, seenAt)
	}
	// The single worker's reviewer gave no verdict: none is seen.
	for _, round := range f.store.roundsOf(single.SessionID) {
		if !round.VerdictSeenAt.IsZero() {
			t.Fatalf("round of the single worker = %+v, want no verdict seen", round)
		}
	}
}
