package ladometrics

// What followed LADO's merged PRs on their base: a revert, a quick fix, or
// nothing (the control group). The commits read are the first-parent commits
// from the PR's merge commit to the base's remote-tracking tip, as last
// fetched (docs/LJY-PRD/TDD.md §5.13). First parents only: after the upstream
// sync merges, upstream's commits reach main through second parents, and an
// upstream "fix(x): ... (#N)" would otherwise read as a fix of this fork's
// PR #N.

import (
	"context"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// FixWindow is how long after a merge a fix commit counts as following it.
const FixWindow = 14 * 24 * time.Hour

// MaxMergedItems is how many reverted, fixed or unknown PRs the metrics list.
const MaxMergedItems = 20

// MergedKind is what followed a merged PR.
type MergedKind string

// Merged kinds.
const (
	MergedReverted MergedKind = "revert"
	MergedFixed    MergedKind = "fix"
	MergedClean    MergedKind = "clean"
	MergedUnknown  MergedKind = "unknown"
)

// Reasons a merged PR is unknown.
const (
	// ReasonNoCommitReader: the daemon runs without a commit reader.
	ReasonNoCommitReader = "no_commit_reader"
	// ReasonNoMergeCommit: the provider reported no merge commit.
	ReasonNoMergeCommit = "no_merge_commit"
	// ReasonReadFailed: the commits after the merge could not be read (the
	// repository folder or the base ref is gone, or the merge commit is not
	// on the base).
	ReasonReadFailed = "read_failed"
)

// MergedSummary is what followed the period's merged PRs.
type MergedSummary struct {
	Total         int
	Reverted      int
	FollowedByFix int
	Clean         int
	Unknown       int
	// Bases are the base refs read, one per repository and ref: nothing on
	// them after TipAt is seen.
	Bases []MergedBase
	// Items are at most MaxMergedItems reverted, fixed or unknown PRs:
	// reverts first, then fixes, then unknowns, newest merge first.
	Items []MergedItem
}

// MergedBase is one base ref read.
type MergedBase struct {
	Repo   string
	Ref    string
	TipSHA string
	TipAt  time.Time
}

// MergedItem is one merged PR that was reverted, fixed or could not be read.
type MergedItem struct {
	TaskID   domain.LadoTaskID
	IssueRef domain.IssueID
	PRURL    string
	PRNumber int
	Repo     string
	Kind     MergedKind
	// CommitSHA and Subject are the revert or fix commit and its effective
	// subject; empty for an unknown PR.
	CommitSHA string
	Subject   string
	// Reason says why the PR is unknown.
	Reason   string
	MergedAt time.Time
}

// mergedPR is what classifyMerged reads of a merged PR.
type mergedPR struct {
	Number   int
	Title    string
	URL      string
	Repo     string
	GitLab   bool
	MergeSHA string
	MergedAt time.Time
	// IssueNumber is the task's issue when it is in the PR's repository, 0
	// otherwise.
	IssueNumber int
}

// verdict is what classifyMerged decided and the commit that decided it.
type verdict struct {
	Kind    MergedKind
	Commit  string
	Subject string
}

// summarizeMerged reads what followed each merged PR of the executions.
func (s *Service) summarizeMerged(ctx context.Context, f facts) MergedSummary {
	var out MergedSummary
	tasks := map[domain.SessionID]domain.LadoMetricsExecution{}
	for _, exec := range f.executions {
		tasks[exec.SessionID] = exec
	}
	type baseKey struct{ repo, ref, tip string }
	seenBase := map[baseKey]bool{}
	seenPR := map[string]bool{}
	var items []MergedItem
	for _, pr := range f.prs {
		if !prMerged(pr) || seenPR[pr.URL] {
			continue
		}
		seenPR[pr.URL] = true
		exec := tasks[pr.SessionID]
		out.Total++
		item := MergedItem{TaskID: exec.TaskID, IssueRef: exec.IssueRef, PRURL: pr.URL, PRNumber: pr.Number, Repo: pr.Repo, MergedAt: pr.MergedAt}
		if item.MergedAt.IsZero() {
			item.MergedAt = exec.SettledAt
		}

		switch {
		case s.deps.Commits == nil:
			item.Kind, item.Reason = MergedUnknown, ReasonNoCommitReader
		case pr.MergeCommitSHA == "":
			item.Kind, item.Reason = MergedUnknown, ReasonNoMergeCommit
		default:
			target := pr.TargetBranch
			if target == "" {
				target = exec.BaseBranch
			}
			commits, err := s.deps.Commits.CommitsAfterMerge(ctx, pr.SessionID, pr.URL, pr.MergeCommitSHA, target)
			if err != nil {
				s.deps.Log.Warn("LADO could not read the commits after a merge for its metrics",
					"session", pr.SessionID, "pr", pr.URL, "merge", pr.MergeCommitSHA, "err", err)
				item.Kind, item.Reason = MergedUnknown, ReasonReadFailed
				break
			}
			key := baseKey{pr.Repo, commits.BaseRef, commits.TipSHA}
			if !seenBase[key] {
				seenBase[key] = true
				out.Bases = append(out.Bases, MergedBase{Repo: pr.Repo, Ref: commits.BaseRef, TipSHA: commits.TipSHA, TipAt: commits.TipAt})
			}
			v := classifyMerged(mergedPR{
				Number: pr.Number, Title: pr.Title, URL: pr.URL, Repo: pr.Repo,
				GitLab: isGitLab(pr.Provider, pr.URL), MergeSHA: pr.MergeCommitSHA, MergedAt: item.MergedAt,
				IssueNumber: issueNumberIn(exec, pr),
			}, commits.Commits)
			item.Kind, item.CommitSHA, item.Subject = v.Kind, v.Commit, v.Subject
		}

		switch item.Kind {
		case MergedReverted:
			out.Reverted++
		case MergedFixed:
			out.FollowedByFix++
		case MergedClean:
			out.Clean++
			continue
		default:
			out.Unknown++
		}
		items = append(items, item)
	}
	rank := map[MergedKind]int{MergedReverted: 0, MergedFixed: 1, MergedUnknown: 2}
	sort.SliceStable(items, func(i, j int) bool {
		if rank[items[i].Kind] != rank[items[j].Kind] {
			return rank[items[i].Kind] < rank[items[j].Kind]
		}
		return items[i].MergedAt.After(items[j].MergedAt)
	})
	if len(items) > MaxMergedItems {
		items = items[:MaxMergedItems]
	}
	out.Items = items
	return out
}

// issueNumberIn returns the number of the execution's task issue when the
// issue is in the PR's repository, 0 otherwise.
func issueNumberIn(exec domain.LadoMetricsExecution, pr domain.LadoMetricsPR) int {
	if exec.IssueRef == "" {
		return 0
	}
	id, err := domain.ParseLadoIssueRef(exec.IssueRef)
	if err != nil {
		return 0
	}
	if !strings.EqualFold(string(id.Provider), pr.Provider) && pr.Provider != "" {
		return 0
	}
	hash := strings.LastIndexByte(id.Native, '#')
	if hash < 0 || !strings.EqualFold(id.Native[:hash], pr.Repo) {
		return 0
	}
	n, err := strconv.Atoi(id.Native[hash+1:])
	if err != nil {
		return 0
	}
	return n
}

var (
	mergePRSubject    = regexp.MustCompile(`^Merge pull request #\d+ from `)
	revertCommitRE    = regexp.MustCompile(`(?i)This reverts commit ([0-9a-f]{7,64})\b`)
	revertsGitHubRE   = regexp.MustCompile(`(?m)\bReverts\s+(?:([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+))?#(\d+)\b`)
	revertsGitLabRE   = regexp.MustCompile(`(?i)This reverts merge request !(\d+)\b`)
	revertTitleTailRE = regexp.MustCompile(`^(.*)" \([#!]\d+\)$`)
	conventionalFixRE = regexp.MustCompile(`(?i)^fix(\([^)]*\))?!?:`)
	referenceNumberRE = regexp.MustCompile(`([#!])(\d+)`)
)

// effectiveSubject is a commit's subject line, except for a merge commit of a
// PR ("Merge pull request #K from ..." on GitHub, "Merge branch ..." on
// GitLab), whose subject names only the branch: its effective subject is the
// first non-empty line of its body, which holds the PR's title.
func effectiveSubject(message string) string {
	lines := strings.Split(strings.ReplaceAll(message, "\r\n", "\n"), "\n")
	subject := strings.TrimSpace(lines[0])
	if !mergePRSubject.MatchString(subject) && !strings.HasPrefix(subject, "Merge branch ") {
		return subject
	}
	for _, line := range lines[1:] {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return subject
}

// classifyMerged decides what followed a merged PR from the first-parent
// commits after its merge, oldest first. A revert anywhere wins; else the
// first fix within FixWindow; else the PR is clean. A PR without a merge
// commit is unknown.
func classifyMerged(pr mergedPR, commits []domain.LadoDatedCommit) verdict {
	if pr.MergeSHA == "" {
		return verdict{Kind: MergedUnknown}
	}
	for _, commit := range commits {
		if reverts(pr, commit.Message) {
			return verdict{Kind: MergedReverted, Commit: commit.SHA, Subject: effectiveSubject(commit.Message)}
		}
	}
	for _, commit := range commits {
		if !pr.MergedAt.IsZero() && commit.Time.After(pr.MergedAt.Add(FixWindow)) {
			continue
		}
		subject := effectiveSubject(commit.Message)
		if conventionalFixRE.MatchString(subject) && refersTo(pr, commit.Message) {
			return verdict{Kind: MergedFixed, Commit: commit.SHA, Subject: subject}
		}
	}
	return verdict{Kind: MergedClean}
}

// reverts reports whether a commit message reverts the PR:
//
//	R1 "This reverts commit <hex>" where the hex (7 to 64 digits) starts the
//	   merge commit's id;
//	R2 GitHub "Reverts <owner>/<repo>#N" for the PR's repository or
//	   "Reverts #N", GitLab "This reverts merge request !N";
//	R3 an effective subject `Revert "<T>"` where T is the PR's title, or the
//	   title followed by " (#N)" (GitLab " (!N)"), and nothing after the
//	   closing quote but one " (#K)" or " (!K)".
func reverts(pr mergedPR, message string) bool {
	merge := strings.ToLower(pr.MergeSHA)
	for _, m := range revertCommitRE.FindAllStringSubmatch(message, -1) {
		hex := strings.ToLower(m[1])
		if len(hex) <= len(merge) && strings.HasPrefix(merge, hex) {
			return true
		}
	}
	if pr.GitLab {
		for _, m := range revertsGitLabRE.FindAllStringSubmatch(message, -1) {
			if m[1] == strconv.Itoa(pr.Number) {
				return true
			}
		}
	} else {
		for _, m := range revertsGitHubRE.FindAllStringSubmatch(message, -1) {
			if m[2] == strconv.Itoa(pr.Number) && (m[1] == "" || strings.EqualFold(m[1], pr.Repo)) {
				return true
			}
		}
	}
	return revertsTitle(pr, effectiveSubject(message))
}

// revertsTitle is R3.
func revertsTitle(pr mergedPR, subject string) bool {
	const prefix = `Revert "`
	if pr.Title == "" || !strings.HasPrefix(subject, prefix) {
		return false
	}
	rest := subject[len(prefix):]
	var reverted string
	if m := revertTitleTailRE.FindStringSubmatch(rest); m != nil {
		reverted = m[1]
	} else if strings.HasSuffix(rest, `"`) {
		reverted = rest[:len(rest)-1]
	} else {
		return false
	}
	mark := "#"
	if pr.GitLab {
		mark = "!"
	}
	return reverted == pr.Title || reverted == pr.Title+" ("+mark+strconv.Itoa(pr.Number)+")"
}

// refersTo reports whether a commit message points at the PR (#N on GitHub,
// !N on GitLab, or its URL) or at the task's issue #I in the PR's
// repository. A number followed by another digit is another number.
func refersTo(pr mergedPR, message string) bool {
	if pr.URL != "" && strings.Contains(message, pr.URL) {
		return true
	}
	prMark := "#"
	if pr.GitLab {
		prMark = "!"
	}
	for _, m := range referenceNumberRE.FindAllStringSubmatch(message, -1) {
		n, err := strconv.Atoi(m[2])
		if err != nil {
			continue
		}
		if m[1] == prMark && n == pr.Number && pr.Number > 0 {
			return true
		}
		if m[1] == "#" && n == pr.IssueNumber && pr.IssueNumber > 0 {
			return true
		}
	}
	return false
}
