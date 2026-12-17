package ladoverify

// LADO fork: the boundary reviewer's section (#106, docs/LJY-PRD/TDD.md
// §8.5). AO's reviewer of a parts run's integration PR gets, in its system
// prompt, what the part reviews already covered and what they did not: the
// ranges each part's reviewer approved, which it does not read again, the
// ranges no part reviewer approved and the findings the integration worker
// took over, the merge commits and the integration worker's own commits, and
// what to check where the parts join. After a LADO round that asked for
// changes it reviews only what changed since and the unresolved threads.
// The section reads only LADO's store, so the daemon installs it with the
// reviewer section before the verification loop exists.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// boundaryFindingsMax caps the findings of one part the section quotes; the
// integration worker's prompt has them whole.
const boundaryFindingsMax = 8 << 10

// BoundarySectionSource is what the boundary reviewer's section reads in
// LADO's store (*store.Store).
type BoundarySectionSource interface {
	LadoExecution(ctx context.Context, sessionID domain.SessionID) (domain.LadoExecution, bool, error)
	LadoPartReviews(ctx context.Context, entry domain.LadoQueueEntryID) ([]domain.LadoPartReview, error)
	LadoTaskParts(ctx context.Context, entryID domain.LadoQueueEntryID) ([]domain.LadoTaskPart, error)
	LadoTaskPartRepos(ctx context.Context, entryID domain.LadoQueueEntryID) (map[string][]domain.LadoTaskPartRepo, error)
	LadoPartRunRepos(ctx context.Context, entryID domain.LadoQueueEntryID) ([]domain.LadoPartRunRepo, error)
	ListLadoExecutionReviews(ctx context.Context, session domain.SessionID) ([]domain.LadoExecutionReview, error)
	ListReviewRunsBySession(ctx context.Context, id domain.SessionID) ([]domain.ReviewRun, error)
}

// BoundaryReviewerSection is the section of the system prompt of AO's
// reviewer of worker when worker is the integration execution of a parts run
// with part reviews, and "" for any other worker.
func BoundaryReviewerSection(ctx context.Context, src BoundarySectionSource, worker domain.SessionID) (string, error) {
	exec, ok, err := src.LadoExecution(ctx, worker)
	if err != nil {
		return "", errors.Errorf("read the execution of %s: %w", worker, err)
	}
	if !ok || exec.Role != domain.LadoRoleIntegration || exec.QueueEntryID == "" {
		return "", nil
	}
	entry := exec.QueueEntryID
	rows, err := src.LadoPartReviews(ctx, entry)
	if err != nil {
		return "", errors.Errorf("read the part reviews: %w", err)
	}
	if len(rows) == 0 {
		return "", nil
	}
	parts, err := src.LadoTaskParts(ctx, entry)
	if err != nil {
		return "", errors.Errorf("read the parts: %w", err)
	}
	partRepos, err := src.LadoTaskPartRepos(ctx, entry)
	if err != nil {
		return "", errors.Errorf("read the parts' merges: %w", err)
	}
	runRepos, err := src.LadoPartRunRepos(ctx, entry)
	if err != nil {
		return "", errors.Errorf("read the parts run's repositories: %w", err)
	}
	rounds, err := src.ListLadoExecutionReviews(ctx, worker)
	if err != nil {
		return "", errors.Errorf("read the review rounds: %w", err)
	}
	var runs []domain.ReviewRun
	if len(rounds) > 0 {
		if runs, err = src.ListReviewRunsBySession(ctx, worker); err != nil {
			return "", errors.Errorf("read the review runs: %w", err)
		}
	}

	var b strings.Builder
	b.WriteString("## Boundary review (LADO parts run)\n\n")
	b.WriteString("This pull request joins the parts of a LADO parts run. Before LADO merged each part into the integration branch, a part reviewer reviewed that part's change against the plan's part and contract. Review where the parts join and what the integration worker changed; do not review again a range a part reviewer approved.\n")
	b.WriteString("\n### Part reviews\n\n")
	b.WriteString(partReviewLines(parts, rows, partRepos))
	b.WriteString("\n### Merges and the integration worker's commits\n\n")
	b.WriteString(mergeLines(parts, partRepos, exec, runRepos))
	b.WriteString("\n### What to check where the parts join\n\n")
	b.WriteString(boundaryChecklist)
	if again := reReviewLines(exec, rounds, runs); again != "" {
		b.WriteString("\n### Re-review\n\n")
		b.WriteString(again)
	}
	return strings.TrimRight(b.String(), "\n") + "\n", nil
}

// boundaryChecklist is what the boundary review checks.
const boundaryChecklist = `- Shared types and contracts: every side of a type, interface, function signature or message that one part defines and another uses agrees on names, fields, JSON tags and meaning.
- Migration numbers: no two migrations share a number, none is skipped, and the up and down steps match the queries and code that use them.
- APIs and schema: routes, request and response bodies, error codes and the OpenAPI schema and generated client types agree with the controllers and their callers.
- Wiring: what one part built is registered, injected and started where the daemon, the server and the screens use it, with nothing left unwired or wired twice.
- Docs: the design docs and READMEs describe what the parts built together.
- The integration worker's commits and the merge commits, which no part reviewer read, and the ranges below that no part reviewer approved.
`

// partReviewLines says, part by part in the run's order, what the part
// reviews covered.
func partReviewLines(parts []domain.LadoTaskPart, rows []domain.LadoPartReview, repos map[string][]domain.LadoTaskPartRepo) string {
	byPart := map[string][]domain.LadoPartReview{}
	for _, row := range rows {
		byPart[row.PartID] = append(byPart[row.PartID], row)
	}
	order := partOrder(parts, rows)
	var b strings.Builder
	for _, part := range order {
		reviews := byPart[part]
		if len(reviews) == 0 {
			fmt.Fprintf(&b, "- `%s`: no part review (the part changed nothing, or merged before part reviews).\n", part)
			continue
		}
		last := reviews[len(reviews)-1]
		reviewed := reviewedRanges(reviews)
		switch last.State {
		case domain.LadoPartReviewApproved:
			fmt.Fprintf(&b, "- `%s`: approved in round %d. Approved, do not read again: %s.\n", part, last.Round, rangeList(reviewed))
		case domain.LadoPartReviewHandedOff:
			fmt.Fprintf(&b, "- `%s`: handed off in round %d; the integration worker took over the findings below. Reviewed with findings: %s.", part, last.Round, rangeList(reviewed))
			if open := openRanges(last.Ranges, repos[part], true); len(open) > 0 {
				fmt.Fprintf(&b, " Not reviewed: %s.", rangeList(open))
			}
			b.WriteString(" Check that the findings were fixed.\n")
			if findings := handedOffFindings(reviews); findings != "" {
				b.WriteString(quoteFindings(findings))
			}
		case domain.LadoPartReviewFailed:
			fmt.Fprintf(&b, "- `%s`: the part reviewer failed in round %d. Not reviewed, read it whole: %s.", part, last.Round, rangeList(openRanges(last.Ranges, repos[part], false)))
			if earlier := reviewedRanges(earlierRounds(reviews, last.Round)); len(earlier) > 0 {
				fmt.Fprintf(&b, " Reviewed in earlier rounds, with findings the part worker fixed: %s.", rangeList(earlier))
			}
			b.WriteString("\n")
		default:
			fmt.Fprintf(&b, "- `%s`: the part review is %s in round %d; treat the part as not reviewed: %s.\n", part, last.State, last.Round, rangeList(reviewed))
		}
	}
	return b.String()
}

// partOrder is the run's parts in position order, then any part only the
// reviews name.
func partOrder(parts []domain.LadoTaskPart, rows []domain.LadoPartReview) []string {
	sorted := slices.Clone(parts)
	slices.SortStableFunc(sorted, func(a, b domain.LadoTaskPart) int { return a.Position - b.Position })
	var order []string
	for _, part := range sorted {
		order = append(order, part.PartID)
	}
	for _, row := range rows {
		if !slices.Contains(order, row.PartID) {
			order = append(order, row.PartID)
		}
	}
	return order
}

// reviewedRanges joins the ranges of rows by repository: from the first
// row's base to the last row's head.
func reviewedRanges(rows []domain.LadoPartReview) []domain.LadoPartReviewRange {
	var joined []domain.LadoPartReviewRange
	for _, row := range rows {
		for _, r := range row.Ranges {
			i := slices.IndexFunc(joined, func(j domain.LadoPartReviewRange) bool { return j.Repo == r.Repo })
			if i < 0 {
				joined = append(joined, r)
				continue
			}
			joined[i].HeadSHA = r.HeadSHA
		}
	}
	return joined
}

// earlierRounds are the rows of the rounds before round.
func earlierRounds(rows []domain.LadoPartReview, round int) []domain.LadoPartReview {
	var earlier []domain.LadoPartReview
	for _, row := range rows {
		if row.Round < round {
			earlier = append(earlier, row)
		}
	}
	return earlier
}

// openRanges are the ranges of the last row no reviewer approved, up to the
// tip LADO merged: from the reviewed head after a handed-off review
// (fromHead), else from the row's base. A repository whose merged tip is
// the reviewed head has none after a handed-off review.
func openRanges(ranges []domain.LadoPartReviewRange, repos []domain.LadoTaskPartRepo, fromHead bool) []domain.LadoPartReviewRange {
	var open []domain.LadoPartReviewRange
	for _, r := range ranges {
		tip := r.HeadSHA
		for _, repo := range repos {
			if repo.Relative == r.Repo && repo.MergeTipSHA != "" {
				tip = repo.MergeTipSHA
			}
		}
		base := r.BaseSHA
		if fromHead {
			if tip == r.HeadSHA {
				continue
			}
			base = r.HeadSHA
		}
		open = append(open, domain.LadoPartReviewRange{Repo: r.Repo, BaseSHA: base, HeadSHA: tip})
	}
	return open
}

// handedOffFindings are the findings the integration worker took over: the
// last row's, else those of the last row of its round that has any.
func handedOffFindings(rows []domain.LadoPartReview) string {
	last := rows[len(rows)-1]
	if strings.TrimSpace(last.Findings) != "" {
		return last.Findings
	}
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].Round == last.Round && strings.TrimSpace(rows[i].Findings) != "" {
			return rows[i].Findings
		}
	}
	return ""
}

// quoteFindings quotes findings under a part's line, cut at
// boundaryFindingsMax.
func quoteFindings(findings string) string {
	findings = strings.TrimSpace(findings)
	cut := false
	if len(findings) > boundaryFindingsMax {
		findings = strings.ToValidUTF8(findings[:boundaryFindingsMax], "")
		cut = true
	}
	var b strings.Builder
	for _, line := range strings.Split(findings, "\n") {
		b.WriteString("  > " + line + "\n")
	}
	if cut {
		b.WriteString("  > [cut; the integration worker has the whole findings]\n")
	}
	return b.String()
}

// rangeList writes ranges as git ranges, each with its repository folder in
// a workspace.
func rangeList(ranges []domain.LadoPartReviewRange) string {
	if len(ranges) == 0 {
		return "no recorded range"
	}
	out := make([]string, len(ranges))
	for i, r := range ranges {
		out[i] = repoRange(r.Repo, r.BaseSHA, r.HeadSHA)
	}
	return strings.Join(out, ", ")
}

// repoRange is base..head, with its repository folder when there is one.
func repoRange(repo, base, head string) string {
	text := "`" + base + ".." + head + "`"
	if repo != "" {
		text += " in `" + repo + "`"
	}
	return text
}

// mergeLines names the merge commits of the parts and the integration
// worker's commits, from the head it started on to the PR's head.
func mergeLines(parts []domain.LadoTaskPart, repos map[string][]domain.LadoTaskPartRepo, exec domain.LadoExecution, runRepos []domain.LadoPartRunRepo) string {
	var b strings.Builder
	for _, part := range partOrder(parts, nil) {
		for _, repo := range repos[part] {
			if repo.MergedSHA == "" || repo.Empty() {
				continue
			}
			fmt.Fprintf(&b, "- Merge of `%s`: `%s` (the part's tip `%s` onto `%s`)", part, repo.MergedSHA, repo.MergeTipSHA, repo.MergeFromSHA)
			if repo.Relative != "" {
				fmt.Fprintf(&b, " in `%s`", repo.Relative)
			}
			b.WriteString(".\n")
		}
	}
	for _, line := range integrationRanges(exec, runRepos) {
		b.WriteString("- The integration worker's commits: " + line + ".\n")
	}
	if b.Len() == 0 {
		b.WriteString("- LADO recorded no merge.\n")
	}
	return b.String()
}

// integrationRanges are, by repository, the integration worker's start..the
// PR's head. The worker started each repository's integration branch where
// LADO's last merge left it; a single repository's start is the
// execution's own.
func integrationRanges(exec domain.LadoExecution, runRepos []domain.LadoPartRunRepo) []string {
	prs := exec.TrackedPRs()
	headOf := func(repo string) string {
		for _, pr := range prs {
			if pr.Repo == repo || len(prs) == 1 && len(runRepos) <= 1 {
				return pr.PR.HeadSHA
			}
		}
		return ""
	}
	if len(runRepos) == 0 {
		if exec.StartSHA == "" || exec.PR.HeadSHA == "" {
			return nil
		}
		return []string{repoRange("", exec.StartSHA, exec.PR.HeadSHA)}
	}
	var lines []string
	for _, repo := range runRepos {
		start := repo.HeadSHA
		if repo.Position == 0 && exec.StartSHA != "" {
			start = exec.StartSHA
		}
		head := headOf(repo.Relative)
		if start == "" || head == "" {
			continue
		}
		lines = append(lines, repoRange(repo.Relative, start, head))
	}
	return lines
}

// reReviewLines says, for each PR of the execution whose last LADO round on
// an earlier head asked for changes, to review only what changed since that
// head and the review threads still unresolved.
func reReviewLines(exec domain.LadoExecution, rounds []domain.LadoExecutionReview, runs []domain.ReviewRun) string {
	byID := make(map[string]domain.ReviewRun, len(runs))
	for _, run := range runs {
		byID[run.ID] = run
	}
	prs := exec.TrackedPRs()
	var b strings.Builder
	for _, pr := range prs {
		head := pr.PR.HeadSHA
		if head == "" {
			continue
		}
		var last *domain.LadoExecutionReview
		var lastRun domain.ReviewRun
		for i, round := range rounds {
			run, ok := byID[round.ReviewRunID]
			if !ok || run.PRURL != pr.PR.URL || round.HeadSHA == "" || round.HeadSHA == head {
				continue
			}
			if last == nil || round.Round > last.Round {
				last, lastRun = &rounds[i], run
			}
		}
		if last == nil || lastRun.Verdict != domain.VerdictChangesRequested {
			continue
		}
		fmt.Fprintf(&b, "- The last LADO review round of %s asked for changes at `%s`. Review only `%s..%s` and the review threads still unresolved; the rest was reviewed.\n",
			pr.PR.URL, last.HeadSHA, last.HeadSHA, head)
	}
	return b.String()
}
