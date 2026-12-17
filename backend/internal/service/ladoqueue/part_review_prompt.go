package ladoqueue

// The messages of part reviews (#106, docs/LJY-PRD/TDD.md §5.4): the prompt
// of a read-only part reviewer, the findings LADO sends a part worker, the
// reminder of a reviewer that went quiet, and the paragraph of the
// integration worker's prompt about the parts whose review LADO handed to it.
// The submit command has one form everywhere: the reviewer hook (cli) allows
// that form only.

import (
	"fmt"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// partReviewDelimiter ends the findings of the submit command's quoted
// here-document.
const partReviewDelimiter = "LADO_REVIEW_EOF"

// partReviewHandoffHeading heads the integration worker's paragraph about the
// part reviews it settles.
const partReviewHandoffHeading = "## Part review findings to fix (고칠 것)"

// partReviewSubmitCommand is the command a part reviewer submits its verdict
// with, for review id: the hook takes exactly this head line, the findings on
// standard input and the delimiter line.
func partReviewSubmitCommand(id domain.LadoPartReviewID) string {
	return fmt.Sprintf("ao lado part-review submit --request %s --verdict <approved|changes_requested> <<'%s'\n"+
		"<findings: one line per thing to fix, \"- [P1|P2] path:line — what is wrong and what to do\"; empty or a short note when you approve>\n%s",
		id, partReviewDelimiter, partReviewDelimiter)
}

// rangeFolder is the repository folder of a range as the prompts name it,
// "back", or "" for the project's own repository.
func rangeFolder(rg domain.LadoPartReviewRange) string {
	return strings.Trim(rg.Repo, "/")
}

// gitRange is a git command on a range, run in its repository folder.
func gitRange(rg domain.LadoPartReviewRange, command string) string {
	if folder := rangeFolder(rg); folder != "" {
		return fmt.Sprintf("git -C %s %s %s..%s", folder, command, rg.BaseSHA, rg.HeadSHA)
	}
	return fmt.Sprintf("git %s %s..%s", command, rg.BaseSHA, rg.HeadSHA)
}

// changedRanges are the ranges with a commit in them.
func changedRanges(ranges []domain.LadoPartReviewRange) []domain.LadoPartReviewRange {
	var out []domain.LadoPartReviewRange
	for _, rg := range ranges {
		if rg.BaseSHA != rg.HeadSHA {
			out = append(out, rg)
		}
	}
	return out
}

// partReviewerPrompt is the task of a read-only part reviewer: read the
// range of row, the part's change in this round, against the part's steps,
// the plan's contract and the project's rules, and submit one verdict.
// previous are the earlier rounds of the part's review, whose findings the
// part's worker was asked to fix.
func partReviewerPrompt(task domain.LadoTask, in ladotask.RunInput, part domain.LadoTaskPart, row domain.LadoPartReview, previous []domain.LadoPartReview) string {
	plan, _ := domain.ParseLadoPlan([]byte(in.PlanText), domain.LadoPlanExpectations{})
	var b strings.Builder
	fmt.Fprintf(&b, "You are a read-only part reviewer of a plan the developer approved in LADO for %s: %s.\n", task.IssueRef, oneLine(task.Issue.Title))
	fmt.Fprintf(&b, "LADO runs the plan in parts that separate workers build at the same time. The worker of part `%s` (%s) reported done. "+
		"Review its change before LADO merges it into the task's integration branch: only a change you approve merges as it is.\n\n", part.PartID, oneLine(part.Title))

	b.WriteString("## What to read\n\n")
	if row.Round > 1 && len(previous) > 0 {
		fmt.Fprintf(&b, "This is round %d of the part's review. The earlier round asked for the changes listed below and the part's worker committed fixes. "+
			"Read only what changed since the head that round reviewed:\n\n", row.Round)
	} else {
		b.WriteString("The part's change is these commits, which are in the repository's objects already:\n\n")
	}
	changed := changedRanges(row.Ranges)
	for _, rg := range changed {
		if folder := rangeFolder(rg); folder != "" {
			fmt.Fprintf(&b, "- In the repository folder `%s/`: `%s..%s`. Read it with `%s` and `%s`.\n", folder, rg.BaseSHA, rg.HeadSHA, gitRange(rg, "log --oneline"), gitRange(rg, "diff"))
		} else {
			fmt.Fprintf(&b, "- `%s..%s`. Read it with `%s` and `%s`.\n", rg.BaseSHA, rg.HeadSHA, gitRange(rg, "log --oneline"), gitRange(rg, "diff"))
		}
	}
	if len(changed) == 0 {
		b.WriteString("- No commit is in the range: say so in your verdict.\n")
	}
	fmt.Fprintf(&b, "\nThe commits are on the part's branch `%s`. Read a whole file at the range's head with `git show <head>:<path>`; ", part.Branch)
	b.WriteString("read the code around the change that the contract or the change uses, and no more. Do not check out a branch, do not edit, stage or commit anything, and do not run builds, tests or other programs: you only read and judge.\n\n")

	b.WriteString("## What the part had to do\n\n")
	var steps []string
	for _, n := range part.Steps {
		if n >= 1 && n <= len(plan.Steps) {
			steps = append(steps, fmt.Sprintf("- Step %d: %s", n, oneLine(plan.Steps[n-1])))
		}
	}
	if len(steps) > 0 {
		b.WriteString(strings.Join(steps, "\n") + "\n\n")
	}
	if len(part.AffectedPaths) > 0 {
		fmt.Fprintf(&b, "Its paths are %s. A change outside them is a finding unless the steps cannot be done without it.\n\n", pathList(part.AffectedPaths))
	}
	if contract := planContract(plan.Body); contract != "" {
		clipped, cut := clipContract(contract, partContractMaxBytes)
		b.WriteString("Other parts build against the plan's contract at the same time, so the part must build its side exactly as written: the same names, fields, types, messages and errors.\n\n<contract>\n")
		b.WriteString(clipped)
		b.WriteString("\n</contract>\n")
		if cut {
			fmt.Fprintf(&b, "(The contract was cut at %d bytes: read the whole contract section in the plan below.)\n", partContractMaxBytes)
		}
		b.WriteString("\n")
	}

	b.WriteString("## What to look for\n\n")
	b.WriteString("- bugs: wrong behaviour, missed cases, broken error handling, races, data loss;\n")
	b.WriteString("- the contract: names, fields, types or messages that differ from it, or a side the part should not have built;\n")
	b.WriteString("- the steps: something a step asks for that is missing or done differently, and tests the change needs but lacks;\n")
	b.WriteString("- the project's rules and instructions you were given, such as its commit, migration and generated-file rules.\n\n")
	b.WriteString("Ask for changes only for what must be fixed before the part merges (P1) or clearly should be (P2). Leave matters of taste out.\n\n")

	if prior := priorFindings(previous); prior != "" {
		b.WriteString("## Findings of the earlier rounds\n\n")
		b.WriteString("Check that each is fixed in the range above. Repeat a finding only when it is still not fixed.\n\n")
		b.WriteString(prior)
		b.WriteString("\n")
	}

	b.WriteString("## Your verdict\n\n")
	b.WriteString("When you are done, submit one verdict with this command, exactly in this form, and then stop:\n\n```\n")
	b.WriteString(partReviewSubmitCommand(row.ID))
	b.WriteString("\n```\n\n")
	b.WriteString("Use `approved` when nothing must change, and `changes_requested` with at least one finding otherwise. LADO takes one verdict: ")
	b.WriteString("on changes_requested it sends your findings to the part's worker and reviews its fixes in a new round. Do not write knowledge notes, and do not report with `ao report`.\n\n")

	b.WriteString(planSection(in))
	return b.String()
}

// priorFindings lists the findings of the earlier rounds that asked for
// changes.
func priorFindings(previous []domain.LadoPartReview) string {
	var b strings.Builder
	for _, row := range previous {
		if strings.TrimSpace(row.Findings) == "" || (row.State != domain.LadoPartReviewChanges && row.State != domain.LadoPartReviewHandedOff) {
			continue
		}
		fmt.Fprintf(&b, "Round %d:\n\n%s\n\n", row.Round, strings.TrimSpace(row.Findings))
	}
	return b.String()
}

// partReviewFixMessage is what LADO sends a part's worker when its reviewer
// asks for changes: the findings, and that a new done report after the fixes
// starts the next round.
func partReviewFixMessage(part domain.LadoTaskPart, row domain.LadoPartReview) string {
	var b strings.Builder
	fmt.Fprintf(&b, "LADO's reviewer of part `%s` read your change and asks for changes (round %d). Your part does not merge until they are fixed.\n\n", part.PartID, row.Round)
	b.WriteString("Findings:\n\n")
	b.WriteString(strings.TrimSpace(row.Findings))
	b.WriteString("\n\n")
	fmt.Fprintf(&b, "Fix each finding on your branch `%s`, keeping to your part's steps and paths, run the build and the tests that cover the fixes, and commit. ", part.Branch)
	b.WriteString("When a finding is wrong, leave the code as it is and say why in your report. Do not push and do not open a pull request. ")
	b.WriteString("Then run `ao report --done --note \"<what you fixed, and any finding you left and why>\"` again: LADO's reviewer then reads only what you committed since.\n")
	return b.String()
}

// partReviewReminder reminds a part reviewer whose turn ended without a
// verdict to submit one.
func partReviewReminder(row domain.LadoPartReview) string {
	return "LADO still waits for your verdict on this part. Submit it now with this command, exactly in this form:\n\n```\n" +
		partReviewSubmitCommand(row.ID) + "\n```\n"
}

// partReviewHandoff is a part whose review did not end approved: the
// integration worker fixes what its reviewer asked for, and the boundary
// review reads what no part reviewer read.
type partReviewHandoff struct {
	part  string
	state domain.LadoPartReviewState
	round int
	// findings are the reviewer's findings LADO handed over; "" for a
	// failed review.
	findings string
	// unreviewed are the ranges no part reviewer approved.
	unreviewed []domain.LadoPartReviewRange
}

// partReviewHandoffParagraph is the integration worker's paragraph about the
// parts whose review LADO handed to it or whose reviewer failed; "" when
// every part's review was approved or the run had none.
func partReviewHandoffParagraph(handoffs []partReviewHandoff) string {
	if len(handoffs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(partReviewHandoffHeading + "\n\n")
	b.WriteString("LADO's part reviewers read each part before it merged. These parts merged without their reviewer's approval, so they are yours to settle before you open the pull request:\n\n")
	for _, h := range handoffs {
		switch h.state {
		case domain.LadoPartReviewHandedOff:
			fmt.Fprintf(&b, "### Part `%s`: its reviewer asked for changes in round %d that its worker did not finish\n\n", h.part, h.round)
		default:
			fmt.Fprintf(&b, "### Part `%s`: its reviewer did not finish round %d\n\n", h.part, h.round)
		}
		if findings := strings.TrimSpace(h.findings); findings != "" {
			b.WriteString("The reviewer's findings, as it wrote them:\n\n")
			b.WriteString(findings)
			b.WriteString("\n\n")
		}
		if len(h.unreviewed) > 0 {
			b.WriteString("No reviewer approved these commits; review them yourself:\n\n")
			for _, rg := range h.unreviewed {
				if folder := rangeFolder(rg); folder != "" {
					fmt.Fprintf(&b, "- `%s/`: `%s..%s` (`%s`)\n", folder, rg.BaseSHA, rg.HeadSHA, gitRange(rg, "diff"))
				} else {
					fmt.Fprintf(&b, "- `%s..%s` (`%s`)\n", rg.BaseSHA, rg.HeadSHA, gitRange(rg, "diff"))
				}
			}
			b.WriteString("\n")
		}
	}
	b.WriteString("Fix every finding that holds and every problem you find in those commits, and commit the fixes. In the pull request description, list each finding with what you did about it; a finding you leave needs its reason.\n\n")
	return b.String()
}
