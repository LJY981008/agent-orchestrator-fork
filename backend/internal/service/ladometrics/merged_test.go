package ladometrics

import (
	"context"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

const mergeSHA = "4f2a9c0d1e2b3a4c5d6e7f8091a2b3c4d5e6f708"

func dated(sha string, days float64, message string) domain.LadoDatedCommit {
	return domain.LadoDatedCommit{SHA: sha, Time: at(0).Add(time.Duration(days * float64(24*time.Hour))), Message: message}
}

func TestClassifyMerged(t *testing.T) {
	github := mergedPR{
		Number: 118, Title: "feat(x): y (#116)", URL: "https://github.com/owner/repo/pull/118",
		Repo: "owner/repo", MergeSHA: mergeSHA, MergedAt: at(0), IssueNumber: 116,
	}
	gitlab := mergedPR{
		Number: 12, Title: "feat(x): y", URL: "https://gitlab.example.com/g/repo/-/merge_requests/12",
		Repo: "g/repo", GitLab: true, MergeSHA: mergeSHA, MergedAt: at(0),
	}
	for _, tc := range []struct {
		name    string
		pr      mergedPR
		message string
		days    float64
		want    MergedKind
	}{
		{"R1 reverts the merge commit by a 7-digit prefix", github, "Revert something\n\nThis reverts commit " + mergeSHA[:7] + ".", 1, MergedReverted},
		{"R1 reverts the merge commit by its full id", github, "Revert x\n\nThis reverts commit " + mergeSHA + ".", 1, MergedReverted},
		{"R1 of another commit", github, "Revert x\n\nThis reverts commit 0123456789abcdef.", 1, MergedClean},
		{"R3 the title and the revert PR's number", github, `Revert "feat(x): y (#116)" (#120)`, 1, MergedReverted},
		{"R3 the title with the PR's number", github, `Revert "feat(x): y (#116) (#118)"`, 1, MergedReverted},
		{"R3 a shorter title", github, `Revert "feat(x): y"`, 1, MergedClean},
		{"R3 text after the tail", github, `Revert "feat(x): y (#116)" (#120) again`, 1, MergedClean},
		{"R2 Reverts owner/repo#N", github, "Revert stuff\n\nReverts owner/repo#118", 1, MergedReverted},
		{"R2 Reverts #N", github, "Revert stuff\n\nReverts #118", 1, MergedReverted},
		{"R2 Reverts another repository", github, "Revert stuff\n\nReverts other/repo#118", 1, MergedClean},
		{"R2 Reverts #N0", github, "Revert stuff\n\nReverts #1180", 1, MergedClean},
		{"R2 GitLab merge request", gitlab, "Revert \"x\"\n\nThis reverts merge request !12", 1, MergedReverted},
		{"R2 GitLab another merge request", gitlab, "Revert \"x\"\n\nThis reverts merge request !120", 1, MergedClean},
		{"R3 GitLab title with !N", gitlab, `Revert "feat(x): y (!12)"`, 1, MergedReverted},
		{"R3 in a merge commit's body", github, "Merge pull request #121 from a/b\n\nRevert \"feat(x): y (#116)\"", 1, MergedReverted},
		{"R3 in a GitLab merge commit's body", gitlab, "Merge branch 'revert-x' into 'main'\n\nRevert \"feat(x): y\"\n\nSee merge request g/repo!13", 1, MergedReverted},
		{"a fix within 14 days naming the PR", github, "fix(x): handle nil (#130)\n\nFollow-up to #118.", 3, MergedFixed},
		{"a fix naming the task's issue", github, "fix: crash on empty list\n\nRefs #116", 3, MergedFixed},
		{"a fix naming the PR's URL", github, "fix!: x\n\nsee https://github.com/owner/repo/pull/118", 3, MergedFixed},
		{"a fix in a merge commit's body", github, "Merge pull request #131 from a/fix\n\nFix(x): y for #118", 3, MergedFixed},
		{"a GitLab fix naming the merge request", gitlab, "fix(x): z\n\nafter !12", 3, MergedFixed},
		{"a fix 15 days later", github, "fix(x): handle nil #118", 15, MergedClean},
		{"a feat naming the PR", github, "feat: more #118", 3, MergedClean},
		{"a fix naming #N0", github, "fix(x): y #1180", 3, MergedClean},
		{"a fix naming nothing", github, "fix(x): y (#130)", 3, MergedClean},
		{"a GitLab fix naming #N is an issue, not the merge request", gitlab, "fix(x): z #12", 3, MergedClean},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyMerged(tc.pr, []domain.LadoDatedCommit{dated("c1", tc.days, tc.message)})
			if got.Kind != tc.want {
				t.Fatalf("classifyMerged(%q) = %+v, want %s", tc.message, got, tc.want)
			}
			if got.Kind != MergedClean && got.Commit != "c1" {
				t.Fatalf("commit = %q", got.Commit)
			}
		})
	}

	t.Run("a revert wins over an earlier fix", func(t *testing.T) {
		got := classifyMerged(github, []domain.LadoDatedCommit{
			dated("fix", 1, "fix: y #118"),
			dated("revert", 20, `Revert "feat(x): y (#116)"`),
		})
		if got.Kind != MergedReverted || got.Commit != "revert" || got.Subject != `Revert "feat(x): y (#116)"` {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("no merge commit is unknown", func(t *testing.T) {
		pr := github
		pr.MergeSHA = ""
		if got := classifyMerged(pr, nil); got.Kind != MergedUnknown {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("no commits is clean", func(t *testing.T) {
		if got := classifyMerged(github, nil); got.Kind != MergedClean {
			t.Fatalf("got %+v", got)
		}
	})
}

func TestEffectiveSubject(t *testing.T) {
	for message, want := range map[string]string{
		"feat: x\n\nbody": "feat: x",
		"Merge pull request #133 from a/b\n\n\nfix: sync (#9)": "fix: sync (#9)",
		"Merge pull request #133 from a/b":                     "Merge pull request #133 from a/b",
		"Merge branch 'x' into 'main'\r\n\r\nfeat: y":          "feat: y",
		"Merge remote-tracking branch 'upstream/main'":         "Merge remote-tracking branch 'upstream/main'",
	} {
		if got := effectiveSubject(message); got != want {
			t.Errorf("effectiveSubject(%q) = %q, want %q", message, got, want)
		}
	}
}

func TestSummarizeMerged(t *testing.T) {
	store := newFakeStore()
	exec := execution("s", 0)
	exec.IssueRef = "github:acme/app#7"
	exec.SettledAt = at(60)
	other := execution("o", 0)
	store.executions = []domain.LadoMetricsExecution{exec, other}

	reverted := pullRequest("s", "https://github.com/acme/app/pull/1", 1, domain.PRStateMerged)
	reverted.MergeCommitSHA, reverted.MergedAt = "aaaaaaa1", at(10)
	fixed := pullRequest("s", "https://github.com/acme/app/pull/2", 2, domain.PRStateMerged)
	fixed.MergeCommitSHA, fixed.TargetBranch = "bbbbbbb2", "" // the execution's base branch
	clean := pullRequest("o", "https://github.com/acme/app/pull/3", 3, domain.PRStateOpen)
	clean.SettledPRState, clean.MergeCommitSHA, clean.MergedAt = "merged", "ccccccc3", at(30)
	noMerge := pullRequest("o", "https://github.com/acme/app/pull/4", 4, domain.PRStateMerged)
	open := pullRequest("o", "https://github.com/acme/app/pull/5", 5, domain.PRStateOpen)
	store.prs = []domain.LadoMetricsPR{reverted, fixed, clean, noMerge, open}

	tip := domain.LadoMergedCommits{BaseRef: "origin/main", TipSHA: "tip", TipAt: at(500)}
	withCommits := func(commits ...domain.LadoDatedCommit) domain.LadoMergedCommits {
		out := tip
		out.Commits = commits
		return out
	}
	commits := &fakeCommits{byMerge: map[string]domain.LadoMergedCommits{
		"aaaaaaa1": withCommits(domain.LadoDatedCommit{SHA: "r1", Time: at(20), Message: "Revert x\n\nThis reverts commit aaaaaaa1."}),
		// The fix names the task's issue #7; the merge time is the
		// settlement's since the provider gave none.
		"bbbbbbb2": withCommits(domain.LadoDatedCommit{SHA: "f1", Time: at(70), Message: "fix(y): z\n\nfor #7"}),
		"ccccccc3": withCommits(),
	}}
	got, err := newService(store, commits).ProjectMetrics(context.Background(), "proj", 30)
	if err != nil {
		t.Fatal(err)
	}
	m := got.Merged
	if m.Total != 4 || m.Reverted != 1 || m.FollowedByFix != 1 || m.Clean != 1 || m.Unknown != 1 {
		t.Fatalf("merged = %+v", m)
	}
	if len(m.Bases) != 1 || m.Bases[0] != (MergedBase{Repo: "acme/app", Ref: "origin/main", TipSHA: "tip", TipAt: at(500)}) {
		t.Fatalf("bases = %+v", m.Bases)
	}
	if len(m.Items) != 3 || m.Items[0].Kind != MergedReverted || m.Items[0].CommitSHA != "r1" ||
		m.Items[1].Kind != MergedFixed || m.Items[1].Subject != "fix(y): z" || !m.Items[1].MergedAt.Equal(at(60)) ||
		m.Items[2].Kind != MergedUnknown || m.Items[2].Reason != ReasonNoMergeCommit || m.Items[2].PRNumber != 4 {
		t.Fatalf("items = %+v", m.Items)
	}
	if m.Items[0].TaskID != exec.TaskID || m.Items[0].IssueRef != exec.IssueRef || m.Items[0].PRURL != reverted.URL {
		t.Fatalf("item = %+v", m.Items[0])
	}
	if len(commits.calls) != 3 || commits.calls[1] != "bbbbbbb2@main" {
		t.Fatalf("calls = %v", commits.calls)
	}
}

func TestSummarizeMergedWithoutCommitsOrOnReadFailure(t *testing.T) {
	store := newFakeStore()
	store.executions = []domain.LadoMetricsExecution{execution("s", 0)}
	pr := pullRequest("s", "https://github.com/acme/app/pull/1", 1, domain.PRStateMerged)
	pr.MergeCommitSHA = "aaaaaaa1"
	store.prs = []domain.LadoMetricsPR{pr}

	got, err := newService(store, nil).ProjectMetrics(context.Background(), "proj", 30)
	if err != nil {
		t.Fatal(err)
	}
	if got.Merged.Unknown != 1 || got.Merged.Items[0].Reason != ReasonNoCommitReader || len(got.Merged.Bases) != 0 {
		t.Fatalf("without a reader = %+v", got.Merged)
	}

	got, err = newService(store, &fakeCommits{err: errors.New("no such ref")}).ProjectMetrics(context.Background(), "proj", 30)
	if err != nil {
		t.Fatal(err)
	}
	if got.Merged.Unknown != 1 || got.Merged.Items[0].Reason != ReasonReadFailed {
		t.Fatalf("on a read failure = %+v", got.Merged)
	}
}

func TestSummarizeMergedListsAtMostTwentyItems(t *testing.T) {
	store := newFakeStore()
	store.executions = []domain.LadoMetricsExecution{execution("s", 0)}
	for i := range MaxMergedItems + 5 {
		pr := pullRequest("s", "https://github.com/acme/app/pull/"+time.Duration(i).String(), i+1, domain.PRStateMerged)
		store.prs = append(store.prs, pr)
	}
	got, err := newService(store, nil).ProjectMetrics(context.Background(), "proj", 30)
	if err != nil {
		t.Fatal(err)
	}
	if got.Merged.Total != MaxMergedItems+5 || got.Merged.Unknown != MaxMergedItems+5 || len(got.Merged.Items) != MaxMergedItems {
		t.Fatalf("merged = %d total, %d unknown, %d items", got.Merged.Total, got.Merged.Unknown, len(got.Merged.Items))
	}
}
