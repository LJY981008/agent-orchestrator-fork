package ladoverify

import (
	"context"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// boundarySource is LADO's store as the boundary section reads it.
type boundarySource struct {
	execs    map[domain.SessionID]domain.LadoExecution
	reviews  []domain.LadoPartReview
	parts    []domain.LadoTaskPart
	repos    map[string][]domain.LadoTaskPartRepo
	runRepos []domain.LadoPartRunRepo
	rounds   []domain.LadoExecutionReview
	runs     []domain.ReviewRun
}

func (s *boundarySource) LadoExecution(_ context.Context, id domain.SessionID) (domain.LadoExecution, bool, error) {
	exec, ok := s.execs[id]
	return exec, ok, nil
}

func (s *boundarySource) LadoPartReviews(context.Context, domain.LadoQueueEntryID) ([]domain.LadoPartReview, error) {
	return s.reviews, nil
}

func (s *boundarySource) LadoTaskParts(context.Context, domain.LadoQueueEntryID) ([]domain.LadoTaskPart, error) {
	return s.parts, nil
}

func (s *boundarySource) LadoTaskPartRepos(context.Context, domain.LadoQueueEntryID) (map[string][]domain.LadoTaskPartRepo, error) {
	return s.repos, nil
}

func (s *boundarySource) LadoPartRunRepos(context.Context, domain.LadoQueueEntryID) ([]domain.LadoPartRunRepo, error) {
	return s.runRepos, nil
}

func (s *boundarySource) ListLadoExecutionReviews(context.Context, domain.SessionID) ([]domain.LadoExecutionReview, error) {
	return s.rounds, nil
}

func (s *boundarySource) ListReviewRunsBySession(context.Context, domain.SessionID) ([]domain.ReviewRun, error) {
	return s.runs, nil
}

// sha is a 40-character commit made of c.
func sha(c string) string { return strings.Repeat(c, 40) }

// #106: the boundary reviewer of a parts run's integration worker learns
// which part ranges were approved, which were not and what the integration
// worker took over, the merges and the integration worker's commits, what to
// check where the parts join, and after a LADO round that asked for changes
// to review only what changed since.
func TestBoundaryReviewerSection(t *testing.T) {
	ctx := context.Background()
	const prURL = "https://github.com/acme/demo/pull/9"
	rng := func(base, head string) []domain.LadoPartReviewRange {
		return []domain.LadoPartReviewRange{{BaseSHA: sha(base), HeadSHA: sha(head)}}
	}
	row := func(part string, round, attempt int, state domain.LadoPartReviewState, r []domain.LadoPartReviewRange, findings string) domain.LadoPartReview {
		return domain.LadoPartReview{PartID: part, Round: round, Attempt: attempt, State: state, Ranges: r, Findings: findings}
	}
	src := &boundarySource{
		execs: map[domain.SessionID]domain.LadoExecution{
			"int-1":    {SessionID: "int-1", QueueEntryID: "entry-1", Role: domain.LadoRoleIntegration, StartSHA: sha("9"), PR: domain.LadoExecutionPR{URL: prURL, HeadSHA: sha("f")}},
			"single-1": {SessionID: "single-1", QueueEntryID: "entry-2", PR: domain.LadoExecutionPR{URL: prURL, HeadSHA: sha("f")}},
		},
		parts: []domain.LadoTaskPart{{PartID: "ui", Position: 3}, {PartID: "core", Position: 0}, {PartID: "api", Position: 1}, {PartID: "queue", Position: 2}},
		reviews: []domain.LadoPartReview{
			row("api", 1, 1, domain.LadoPartReviewChanges, rng("1", "2"), "- [P1] api.go:3 — wrong code"),
			row("api", 2, 1, domain.LadoPartReviewApproved, rng("2", "3"), ""),
			row("core", 1, 1, domain.LadoPartReviewChanges, rng("0", "4"), "- [P1] store.go:9 — missing index"),
			row("core", 2, 1, domain.LadoPartReviewChanges, rng("4", "5"), "- [P2] store.go:12 — wrong order"),
			row("core", 2, 2, domain.LadoPartReviewHandedOff, rng("4", "5"), ""),
			row("queue", 1, 1, domain.LadoPartReviewChanges, rng("6", "7"), "- [P1] queue.go:1 — leak"),
			row("queue", 2, 1, domain.LadoPartReviewCancelled, rng("7", "8"), ""),
			row("queue", 2, 2, domain.LadoPartReviewFailed, rng("7", "8"), ""),
		},
		repos: map[string][]domain.LadoTaskPartRepo{
			"api":   {{StartSHA: sha("1"), MergeFromSHA: sha("a"), MergeTipSHA: sha("3"), MergedSHA: sha("b")}},
			"core":  {{StartSHA: sha("0"), MergeFromSHA: sha("0"), MergeTipSHA: sha("6"), MergedSHA: sha("a")}},
			"queue": {{StartSHA: sha("6"), MergeFromSHA: sha("b"), MergeTipSHA: sha("8"), MergedSHA: sha("c")}},
			"ui":    {{StartSHA: sha("c"), MergeTipSHA: sha("c"), MergedSHA: sha("c")}},
		},
		runRepos: []domain.LadoPartRunRepo{{Position: 0, BaseSHA: sha("0"), HeadSHA: sha("c")}},
		rounds: []domain.LadoExecutionReview{
			{ReviewRunID: "rv1", HeadSHA: sha("d"), Round: 1},
			{ReviewRunID: "rv2", HeadSHA: sha("e"), Round: 2},
		},
		runs: []domain.ReviewRun{
			{ID: "rv1", PRURL: prURL, TargetSHA: sha("d"), Verdict: domain.VerdictApproved},
			{ID: "rv2", PRURL: prURL, TargetSHA: sha("e"), Verdict: domain.VerdictChangesRequested},
		},
	}
	got, err := BoundaryReviewerSection(ctx, src, "int-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"## Boundary review (LADO parts run)",
		"- `core`: handed off in round 2; the integration worker took over the findings below. Reviewed with findings: `" + sha("0") + ".." + sha("5") + "`. Not reviewed: `" + sha("5") + ".." + sha("6") + "`. Check that the findings were fixed.\n  > - [P2] store.go:12 — wrong order\n",
		"- `api`: approved in round 2. Approved, do not read again: `" + sha("1") + ".." + sha("3") + "`.",
		"- `queue`: the part reviewer failed in round 2. Not reviewed, read it whole: `" + sha("7") + ".." + sha("8") + "`. Reviewed in earlier rounds, with findings the part worker fixed: `" + sha("6") + ".." + sha("7") + "`.",
		"- `ui`: no part review",
		"- Merge of `api`: `" + sha("b") + "` (the part's tip `" + sha("3") + "` onto `" + sha("a") + "`).",
		"- The integration worker's commits: `" + sha("9") + ".." + sha("f") + "`.",
		"Shared types and contracts", "Migration numbers", "APIs and schema", "Wiring", "Docs",
		"### Re-review\n\n- The last LADO review round of " + prURL + " asked for changes at `" + sha("e") + "`. Review only `" + sha("e") + ".." + sha("f") + "` and the review threads still unresolved",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("section lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Merge of `ui`") || strings.Contains(got, "missing index") {
		t.Errorf("section names the empty part's merge or a fixed finding:\n%s", got)
	}
	// The parts come in their positions.
	if strings.Index(got, "`core`:") > strings.Index(got, "`api`:") || strings.Index(got, "`queue`:") > strings.Index(got, "`ui`:") {
		t.Errorf("parts out of order:\n%s", got)
	}

	// The last round approved: no re-review.
	src.runs[1].Verdict = domain.VerdictApproved
	if got, _ := BoundaryReviewerSection(ctx, src, "int-1"); strings.Contains(got, "Re-review") {
		t.Errorf("an approved round asks for a re-review:\n%s", got)
	}
	// A round on the head the reviewer reviews now does not hide the last
	// round on an earlier head.
	src.runs[1].Verdict = domain.VerdictChangesRequested
	src.rounds = append(src.rounds, domain.LadoExecutionReview{ReviewRunID: "rv3", HeadSHA: sha("f"), Round: 3})
	src.runs = append(src.runs, domain.ReviewRun{ID: "rv3", PRURL: prURL, TargetSHA: sha("f"), Status: domain.ReviewRunRunning})
	if got, _ := BoundaryReviewerSection(ctx, src, "int-1"); !strings.Contains(got, "Review only `"+sha("e")+".."+sha("f")+"`") {
		t.Errorf("the round on the current head hid the re-review:\n%s", got)
	}

	// Another worker, an unknown session and a parts run without part
	// reviews get no section.
	for _, worker := range []domain.SessionID{"single-1", "unknown"} {
		if got, err := BoundaryReviewerSection(ctx, src, worker); got != "" || err != nil {
			t.Errorf("%s: section = %q, %v; want none", worker, got, err)
		}
	}
	src.reviews = nil
	if got, err := BoundaryReviewerSection(ctx, src, "int-1"); got != "" || err != nil {
		t.Errorf("without part reviews: section = %q, %v; want none", got, err)
	}
}

// Findings longer than the cap are cut, on a whole character.
func TestQuoteFindingsCuts(t *testing.T) {
	got := quoteFindings(strings.Repeat("가", boundaryFindingsMax))
	if !strings.HasSuffix(got, "  > [cut; the integration worker has the whole findings]\n") || len(got) > boundaryFindingsMax+200 {
		t.Fatalf("quote has %d bytes and ends %q", len(got), got[len(got)-60:])
	}
	if !strings.HasPrefix(got, "  > 가") || strings.Contains(got, "\uFFFD") {
		t.Fatalf("quote is not whole characters")
	}
}
