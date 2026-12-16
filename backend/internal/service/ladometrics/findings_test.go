package ladometrics

import (
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func TestParsePriority(t *testing.T) {
	for body, want := range map[string]Priority{
		"**[P1]** missing nil check": PriorityP1,
		"[p2] rename this":           PriorityP2,
		"[P0] data loss":             PriorityP0,
		"  _`[P2]`_ spaced":          PriorityP2,
		"\n[P1] after a newline":     PriorityP1,
		"missing nil check":          PriorityUntagged,
		"[P3] not a priority":        PriorityUntagged,
		"[Nit] style":                PriorityUntagged,
		"text then [P1] is untagged": PriorityUntagged,
		"":                           PriorityUntagged,
		"[P1":                        PriorityUntagged,
	} {
		if got := parsePriority(body); got != want {
			t.Errorf("parsePriority(%q) = %s, want %s", body, got, want)
		}
	}
}

func comment(pr, id, thread, review, body string) domain.LadoMetricsPRComment {
	return domain.LadoMetricsPRComment{PRURL: pr, CommentID: id, ThreadID: thread, ReviewID: review, Body: body, CreatedAt: at(1)}
}

func TestClassifyCommentsGitHub(t *testing.T) {
	f := facts{
		prs: []domain.LadoMetricsPR{pullRequest("s", prA, 1, domain.PRStateOpen)},
		runs: []domain.LadoMetricsReviewRun{
			{ID: "r1", SessionID: "s", PRURL: prA, Verdict: domain.VerdictChangesRequested, GithubReviewID: "900"},
		},
		comments: []domain.LadoMetricsPRComment{
			comment(prA, "1", "t1", "900", "**[P1]** missing check"),
			comment(prA, "2", "t2", "900", "[p2] naming"),
			comment(prA, "3", "t3", "900", "[P0] data loss"),
			comment(prA, "4", "t4", "900", "no tag here"),
			// A worker reply has no review id; another review is a person's.
			comment(prA, "5", "t1", "", "[P0] fixed in abc"),
			comment(prA, "6", "t6", "901", "[P0] a person's review"),
		},
	}
	got := classifyComments(f)
	want := CommentSummary{P0: 1, P1: 1, P2: 1, Untagged: 1}
	if got != want {
		t.Fatalf("comments = %+v, want %+v", got, want)
	}
}

func TestClassifyCommentsGitLabCountsThreadFirsts(t *testing.T) {
	mr := "https://gitlab.example.com/group/app/-/merge_requests/3"
	pr := pullRequest("s", mr, 3, domain.PRStateOpen)
	pr.Provider = "gitlab"
	f := facts{
		prs: []domain.LadoMetricsPR{pr},
		comments: []domain.LadoMetricsPRComment{
			comment(mr, "10", "d1", "", "reply in thread d1"),
			comment(mr, "9", "d1", "", "[P1] first in d1"),
			comment(mr, "100", "d2", "", "[P2] first in d2"),
			comment(mr, "11", "d2", "", "untagged first in d2 by number"),
			comment(mr, "12", "", "", "[P0] a lone note"),
		},
	}
	got := classifyComments(f)
	want := CommentSummary{P0: 1, P1: 1, Untagged: 1, Approximate: true}
	if got != want {
		t.Fatalf("comments = %+v, want %+v", got, want)
	}

	// A GitLab run whose PR is not among the PRs is recognized by its URL.
	f = facts{
		runs:     []domain.LadoMetricsReviewRun{{ID: "r", SessionID: "s", PRURL: mr}},
		comments: []domain.LadoMetricsPRComment{comment(mr, "1", "d1", "", "[P2] x")},
	}
	if got := classifyComments(f); got != (CommentSummary{P2: 1, Approximate: true}) {
		t.Fatalf("comments by URL = %+v", got)
	}
}

func TestClassifyCommentsNoneIsNotApproximate(t *testing.T) {
	if got := classifyComments(facts{prs: []domain.LadoMetricsPR{pullRequest("s", prA, 1, domain.PRStateOpen)}}); got != (CommentSummary{}) {
		t.Fatalf("comments = %+v", got)
	}
}
