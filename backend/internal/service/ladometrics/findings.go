package ladometrics

// The priorities of the AO review's inline comments. The upstream reviewer
// (review/prompt.go) starts every inline comment with [P0], [P1] or [P2] and
// keeps optional suggestions out of the inline comments; a comment without a
// tag comes from a review before that rule or from a human reviewer.

import (
	"strconv"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// Priority is the tag of a review comment.
type Priority string

// Priorities.
const (
	PriorityP0       Priority = "p0"
	PriorityP1       Priority = "p1"
	PriorityP2       Priority = "p2"
	PriorityUntagged Priority = "untagged"
)

// CommentSummary counts the review's inline comments by priority.
type CommentSummary struct {
	P0       int
	P1       int
	P2       int
	Untagged int
	// Approximate is true when GitLab comments were counted: GitLab keeps no
	// review id, so the first comment of every thread is counted, including
	// threads a person opened.
	Approximate bool
}

// parsePriority reads the priority tag a comment starts with, past leading
// spaces and Markdown emphasis or code marks (*, _, `), ignoring case.
func parsePriority(body string) Priority {
	rest := strings.TrimLeft(body, " \t\r\n*_`")
	if len(rest) < 4 || rest[0] != '[' || rest[3] != ']' || (rest[1] != 'P' && rest[1] != 'p') {
		return PriorityUntagged
	}
	switch rest[2] {
	case '0':
		return PriorityP0
	case '1':
		return PriorityP1
	case '2':
		return PriorityP2
	}
	return PriorityUntagged
}

func (c *CommentSummary) add(p Priority) {
	switch p {
	case PriorityP0:
		c.P0++
	case PriorityP1:
		c.P1++
	case PriorityP2:
		c.P2++
	default:
		c.Untagged++
	}
}

// classifyComments counts the review comments of the executions' PRs. A
// comment with a provider review id counts when the id is one of the AO
// review runs of that PR (GitHub): worker replies and other people's
// comments are left out. A comment without one counts only on a GitLab PR,
// as the first comment (smallest numeric id) of its thread.
func classifyComments(f facts) CommentSummary {
	reviews := map[string]map[string]bool{}
	for _, run := range f.runs {
		if run.GithubReviewID == "" || run.PRURL == "" {
			continue
		}
		if reviews[run.PRURL] == nil {
			reviews[run.PRURL] = map[string]bool{}
		}
		reviews[run.PRURL][run.GithubReviewID] = true
	}
	gitlab := map[string]bool{}
	for _, pr := range f.prs {
		if isGitLab(pr.Provider, pr.URL) {
			gitlab[pr.URL] = true
		}
	}
	for _, run := range f.runs {
		if isGitLab("", run.PRURL) {
			gitlab[run.PRURL] = true
		}
	}

	var out CommentSummary
	type threadKey struct{ pr, thread string }
	firsts := map[threadKey]domain.LadoMetricsPRComment{}
	var order []threadKey
	for _, comment := range f.comments {
		if comment.ReviewID != "" {
			if reviews[comment.PRURL][comment.ReviewID] {
				out.add(parsePriority(comment.Body))
			}
			continue
		}
		if !gitlab[comment.PRURL] {
			continue
		}
		key := threadKey{comment.PRURL, comment.ThreadID}
		if comment.ThreadID == "" {
			key.thread = "comment:" + comment.CommentID
		}
		first, ok := firsts[key]
		if !ok {
			order = append(order, key)
		}
		if !ok || commentIDLess(comment.CommentID, first.CommentID) {
			firsts[key] = comment
		}
	}
	for _, key := range order {
		out.add(parsePriority(firsts[key].Body))
		out.Approximate = true
	}
	return out
}

// commentIDLess orders comment ids numerically, falling back to text order
// for ids that are not numbers.
func commentIDLess(a, b string) bool {
	x, errA := strconv.ParseInt(a, 10, 64)
	y, errB := strconv.ParseInt(b, 10, 64)
	if errA == nil && errB == nil {
		return x < y
	}
	return a < b
}

// isGitLab reports whether a PR is a GitLab merge request, by its provider
// or, when that is unknown, by its URL.
func isGitLab(provider, url string) bool {
	if provider != "" {
		return strings.EqualFold(provider, "gitlab")
	}
	return strings.Contains(url, "/-/merge_requests/")
}
