package domain

// LADO fork: a project's upstream, the repository it was forked from (issue
// #136). One setting serves two things. The commit_messages verification
// leaves out the commits the upstream ref reaches, so a sync PR is judged on
// the fork's own commits (service/ladoverify). The periodic check counts the
// upstream's new commits and the files both sides changed, and opens one sync
// issue and task, or tells the orchestrator (service/ladoupstream).

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// The upstream sync settings' defaults and ranges. An empty remote turns the
// whole setting off; an overlap threshold of 0 does not look at overlaps.
const (
	LadoUpstreamDefaultBranch           = "main"
	LadoUpstreamDefaultIntervalDays     = 7
	LadoUpstreamMinIntervalDays         = 1
	LadoUpstreamMaxIntervalDays         = 30
	LadoUpstreamDefaultCommitThreshold  = 200
	LadoUpstreamMinCommitThreshold      = 1
	LadoUpstreamMaxCommitThreshold      = 100000
	LadoUpstreamDefaultOverlapThreshold = 0
	LadoUpstreamMaxOverlapThreshold     = 10000
	// LadoUpstreamMaxNameLength caps the remote and the branch name.
	LadoUpstreamMaxNameLength = 200
	// LadoUpstreamMaxURLLength caps the stored remote URL.
	LadoUpstreamMaxURLLength = 2048
	// LadoUpstreamOverlapFilesMax caps the overlapping files a sync issue
	// lists.
	LadoUpstreamOverlapFilesMax = 50
)

// LadoAuditUpstreamSyncChanged is the audit action of saved upstream sync
// settings; its subject is the project.
const LadoAuditUpstreamSyncChanged = "upstream_sync.changed"

// Errors of the upstream sync. The services report them under the codes
// named on each.
var (
	// ErrLadoUpstreamSyncInvalid means a refused setting; the error is a
	// *LadoUpstreamSyncInvalidError naming the field.
	// LADO_UPSTREAM_SYNC_INVALID.
	ErrLadoUpstreamSyncInvalid = errors.New("invalid upstream sync settings")
	// ErrLadoUpstreamSyncNotFound means the project is not there, or not a
	// LADO project with one repository. LADO_UPSTREAM_SYNC_NOT_FOUND.
	ErrLadoUpstreamSyncNotFound = errors.New("upstream sync project not found")
	// ErrLadoUpstreamSyncFailed means a check could not read the remotes.
	// LADO_UPSTREAM_SYNC_FAILED.
	ErrLadoUpstreamSyncFailed = errors.New("upstream sync check failed")
)

// LadoUpstreamSyncInvalidError is a refused upstream sync setting. Field
// names the value as the API does, such as "intervalDays". It is
// ErrLadoUpstreamSyncInvalid for errors.Is.
type LadoUpstreamSyncInvalidError struct {
	Field   string
	Message string
}

func (e *LadoUpstreamSyncInvalidError) Error() string {
	return fmt.Sprintf("invalid upstream sync setting %s: %s", e.Field, e.Message)
}

// Unwrap makes the error ErrLadoUpstreamSyncInvalid.
func (e *LadoUpstreamSyncInvalidError) Unwrap() error { return ErrLadoUpstreamSyncInvalid }

func ladoUpstreamInvalid(field, format string, args ...any) error {
	return &LadoUpstreamSyncInvalidError{Field: field, Message: fmt.Sprintf(format, args...)}
}

// LadoUpstreamCheckOutcome is what one periodic check ended in.
type LadoUpstreamCheckOutcome string

// The outcomes of a check.
const (
	// LadoUpstreamUpToDate: the upstream has no commit the fork lacks.
	LadoUpstreamUpToDate LadoUpstreamCheckOutcome = "up_to_date"
	// LadoUpstreamNotified: under the thresholds; the orchestrator was told.
	LadoUpstreamNotified LadoUpstreamCheckOutcome = "notified"
	// LadoUpstreamIssueCreated: over a threshold; a sync issue and task were
	// created.
	LadoUpstreamIssueCreated LadoUpstreamCheckOutcome = "issue_created"
	// LadoUpstreamOpenTask: over a threshold while the sync task is still
	// open; the orchestrator was told.
	LadoUpstreamOpenTask LadoUpstreamCheckOutcome = "open_task"
	// LadoUpstreamCheckError: the check failed; Error says why.
	LadoUpstreamCheckError LadoUpstreamCheckOutcome = "error"
)

// Valid reports whether o is one of the outcomes.
func (o LadoUpstreamCheckOutcome) Valid() bool {
	switch o {
	case LadoUpstreamUpToDate, LadoUpstreamNotified, LadoUpstreamIssueCreated, LadoUpstreamOpenTask, LadoUpstreamCheckError:
		return true
	}
	return false
}

// LadoUpstreamSync is a project's upstream sync setting with the last
// check's result. A project without a stored row has
// DefaultLadoUpstreamSync.
type LadoUpstreamSync struct {
	ProjectID ProjectID `json:"projectId"`
	// Remote is the git remote of the upstream in the project's repository.
	// Empty turns the setting off: no commit is left out and nothing is
	// checked.
	Remote string `json:"remote"`
	// RemoteURL is Remote's URL when the setting was saved, without
	// credentials (LadoUpstreamRemoteURL). The verification leaves upstream
	// commits out only while the remote still has this URL.
	RemoteURL string `json:"remoteUrl"`
	// Branch is the upstream branch: the ref is refs/remotes/<Remote>/<Branch>.
	Branch string `json:"branch"`
	// CheckEnabled turns the periodic check on, every IntervalDays days.
	CheckEnabled bool `json:"checkEnabled"`
	IntervalDays int  `json:"intervalDays"`
	// A check opens a sync issue at CommitThreshold new commits or more, or
	// at OverlapThreshold overlapping files or more when it is above 0.
	CommitThreshold  int `json:"commitThreshold"`
	OverlapThreshold int `json:"overlapThreshold"`
	// SyncTaskID and SyncIssueRef are the sync task a check created last and
	// its issue. They stay whatever the later checks find, until a check
	// creates the next one after that task closed (LadoUpstreamSyncTaskClosed).
	SyncTaskID   LadoTaskID `json:"syncTaskId"`
	SyncIssueRef IssueID    `json:"syncIssueRef"`
	// LastCheck is nil until the first check.
	LastCheck *LadoUpstreamCheck `json:"lastCheck,omitempty"`
	// UpdatedAt is when the settings were saved; zero until they are.
	UpdatedAt time.Time `json:"updatedAt"`
}

// LadoUpstreamCheck is the result of one periodic check.
type LadoUpstreamCheck struct {
	At time.Time `json:"at"`
	// UpstreamSHA and BaseSHA are the upstream branch and the fork's base
	// branch the check compared.
	UpstreamSHA string `json:"upstreamSha"`
	BaseSHA     string `json:"baseSha"`
	// NewCommits are the upstream commits after the merge-base.
	NewCommits int `json:"newCommits"`
	// OverlapFiles is how many files both the upstream and the fork's base
	// changed after the merge-base.
	OverlapFiles int                      `json:"overlapFiles"`
	Outcome      LadoUpstreamCheckOutcome `json:"outcome"`
	// Error is why a check failed, without credentials; empty otherwise.
	Error string `json:"error"`
}

// DefaultLadoUpstreamSync is the setting of a project that never saved one:
// off.
func DefaultLadoUpstreamSync(project ProjectID) LadoUpstreamSync {
	return LadoUpstreamSync{
		ProjectID:        project,
		Branch:           LadoUpstreamDefaultBranch,
		IntervalDays:     LadoUpstreamDefaultIntervalDays,
		CommitThreshold:  LadoUpstreamDefaultCommitThreshold,
		OverlapThreshold: LadoUpstreamDefaultOverlapThreshold,
	}
}

// Enabled reports whether an upstream is set.
func (s LadoUpstreamSync) Enabled() bool { return s.Remote != "" }

// Ref is the remote-tracking ref of the upstream branch, empty while no
// upstream is set.
func (s LadoUpstreamSync) Ref() string {
	if !s.Enabled() {
		return ""
	}
	return LadoUpstreamRef(s.Remote, s.Branch)
}

// LadoUpstreamRef is the remote-tracking ref of a remote's branch.
func LadoUpstreamRef(remote, branch string) string {
	return "refs/remotes/" + remote + "/" + branch
}

// OverThreshold reports whether a check's counts call for a sync issue.
func (s LadoUpstreamSync) OverThreshold(newCommits, overlapFiles int) bool {
	if newCommits <= 0 {
		return false
	}
	return newCommits >= s.CommitThreshold || (s.OverlapThreshold > 0 && overlapFiles >= s.OverlapThreshold)
}

// ValidateLadoUpstreamSync refuses a setting out of range with a
// *LadoUpstreamSyncInvalidError. The remote may be empty, which turns the
// setting off; the other fields must be valid either way. The remote URL must
// carry no credentials: store LadoUpstreamRemoteURL's form.
func ValidateLadoUpstreamSync(s LadoUpstreamSync) error {
	if s.Remote != "" && !LadoUpstreamRefName(s.Remote) {
		return ladoUpstreamInvalid("remote", "%q is not a git remote name", s.Remote)
	}
	if !LadoUpstreamRefName(s.Branch) {
		return ladoUpstreamInvalid("branch", "%q is not a git branch name", s.Branch)
	}
	if len(s.RemoteURL) > LadoUpstreamMaxURLLength || ladoUpstreamHasControl(s.RemoteURL) {
		return ladoUpstreamInvalid("remoteUrl", "the remote URL is too long or has control characters")
	}
	if s.RemoteURL != LadoUpstreamRemoteURL(s.RemoteURL) {
		return ladoUpstreamInvalid("remoteUrl", "the remote URL carries credentials or spaces")
	}
	for _, n := range []struct {
		field    string
		value    int
		min, max int
	}{
		{"intervalDays", s.IntervalDays, LadoUpstreamMinIntervalDays, LadoUpstreamMaxIntervalDays},
		{"commitThreshold", s.CommitThreshold, LadoUpstreamMinCommitThreshold, LadoUpstreamMaxCommitThreshold},
		{"overlapThreshold", s.OverlapThreshold, 0, LadoUpstreamMaxOverlapThreshold},
	} {
		if n.value < n.min || n.value > n.max {
			return ladoUpstreamInvalid(n.field, "must be %d to %d, got %d", n.min, n.max, n.value)
		}
	}
	return nil
}

// LadoUpstreamRefName reports whether name can be a remote or a branch name
// in the upstream ref: what git check-ref-format accepts, and none of the
// characters a refspec or a revision reads specially, nor a backtick.
func LadoUpstreamRefName(name string) bool {
	if name == "" || len(name) > LadoUpstreamMaxNameLength || strings.HasPrefix(name, "-") ||
		strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") || strings.HasSuffix(name, ".") ||
		strings.Contains(name, "..") || strings.Contains(name, "//") || strings.Contains(name, "@{") || name == "@" {
		return false
	}
	for _, r := range name {
		if r <= ' ' || r == 0x7f || r >= utf8.RuneSelf || strings.ContainsRune(":~^?*[\\`", r) {
			return false
		}
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

// ladoUpstreamCredential matches the user information of a URL, where a
// remote can carry a token.
var ladoUpstreamCredential = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^/\s@]*@`)

// LadoUpstreamRemoteURL is a remote URL the way LADO stores and compares it:
// trimmed and without the user information of a URL, which can hold a token.
// An scp-like address (git@host:path) keeps its user, which is not secret.
func LadoUpstreamRemoteURL(raw string) string {
	return ladoUpstreamCredential.ReplaceAllString(strings.TrimSpace(raw), "$1")
}

// LadoUpstreamSameURL reports whether two remote URLs name the same
// repository: equal after LadoUpstreamRemoteURL and without a trailing slash
// or ".git".
func LadoUpstreamSameURL(a, b string) bool {
	norm := func(u string) string {
		u = strings.TrimRight(LadoUpstreamRemoteURL(u), "/")
		return strings.TrimRight(strings.TrimSuffix(u, ".git"), "/")
	}
	na, nb := norm(a), norm(b)
	return na != "" && na == nb
}

// LadoUpstreamSyncTaskClosed reports whether a sync task in state is done
// with: a check may create the next one. A failed task can run again, so it
// counts as open; a task that is gone counts as closed, which the caller
// knows without a state.
func LadoUpstreamSyncTaskClosed(state LadoTaskState) bool {
	switch state {
	case LadoTaskCompleted, LadoTaskCancelled, LadoTaskClosedUnmerged:
		return true
	}
	return false
}

func ladoUpstreamHasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return !utf8.ValidString(s)
}

// ladoUpstreamShortSHA is the first seven characters of a commit id.
func ladoUpstreamShortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// ladoUpstreamCode makes s safe inside a Markdown code span and a table cell:
// one line, without backticks or pipes.
func ladoUpstreamCode(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '`' || r == '|' || unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// The upstream sync notice lines, in Korean and in English (issue #116's
// rule: Korean for ko, English for any other language).
const (
	ladoNoticeUpstreamSync       = "upstream 새 커밋 — %s @%s, %d개, 겹치는 파일 %d개"
	ladoNoticeUpstreamSyncOpen   = ", 동기화 작업 진행 중 %s"
	ladoNoticeUpstreamSyncEn     = "new upstream commits — %s @%s, %d new, %d overlapping files"
	ladoNoticeUpstreamSyncOpenEn = ", sync task open %s"
)

// LadoNoticeUpstreamSyncIn is the line that tells the orchestrator of new
// upstream commits: the remote's branch, the upstream commit, how many new
// commits and overlapping files. openTask names the sync task or issue still
// open, such as "#136"; empty leaves that part out.
func LadoNoticeUpstreamSyncIn(lang LadoResponseLanguage, remote, branch, upstreamSHA string, newCommits, overlapFiles int, openTask string) string {
	format := ladoNoticeText(lang, ladoNoticeUpstreamSync, ladoNoticeUpstreamSyncEn)
	args := []any{ladoUpstreamCode(remote + "/" + branch), ladoUpstreamShortSHA(ladoUpstreamCode(upstreamSHA)), newCommits, overlapFiles}
	if open := ladoUpstreamCode(openTask); open != "" {
		format += ladoNoticeText(lang, ladoNoticeUpstreamSyncOpen, ladoNoticeUpstreamSyncOpenEn)
		args = append(args, open)
	}
	return ladoNoticeLine(format, args...)
}

// LadoUpstreamSyncIssue is what a sync issue reports.
type LadoUpstreamSyncIssue struct {
	Remote    string
	RemoteURL string
	Branch    string
	// BaseRef names the fork's base branch, such as "origin/main".
	BaseRef     string
	UpstreamSHA string
	BaseSHA     string
	// MergeBase may be empty.
	MergeBase  string
	NewCommits int
	// OverlapFiles are every file both sides changed after the merge-base;
	// the body lists the first LadoUpstreamOverlapFilesMax.
	OverlapFiles []string
}

// LadoUpstreamSyncIssueTitleIn is a sync issue's title, in Korean for ko and
// in English for any other lang.
func LadoUpstreamSyncIssueTitleIn(lang LadoResponseLanguage, in LadoUpstreamSyncIssue) string {
	ref := ladoUpstreamCode(in.Remote + "/" + in.Branch)
	sha := ladoUpstreamShortSHA(ladoUpstreamCode(in.UpstreamSHA))
	if ladoNoticeKorean(lang) {
		return fmt.Sprintf("upstream 동기화 — %s 새 커밋 %d개 (@%s)", ref, in.NewCommits, sha)
	}
	return fmt.Sprintf("upstream sync — %d new commits from %s (@%s)", in.NewCommits, ref, sha)
}

// LadoUpstreamSyncIssueBodyIn is a sync issue's body: the pinned commits and
// counts, the overlapping files, the procedure and the merge commit rule. It
// is in Korean for ko and in English for any other lang. The remote URL goes
// in without credentials.
func LadoUpstreamSyncIssueBodyIn(lang LadoResponseLanguage, in LadoUpstreamSyncIssue) string {
	ko := ladoNoticeKorean(lang)
	t := func(k, e string) string {
		if ko {
			return k
		}
		return e
	}
	code := func(s string) string {
		if s = ladoUpstreamCode(s); s == "" {
			return "-"
		}
		return "`" + s + "`"
	}
	var b strings.Builder
	b.WriteString(t("LADO 가 정기 확인에서 upstream 의 새 커밋을 찾아 만든 동기화 이슈입니다.\n\n",
		"LADO's periodic check found new upstream commits and opened this sync issue.\n\n"))
	b.WriteString(t("| 항목 | 값 |\n| --- | --- |\n", "| Item | Value |\n| --- | --- |\n"))
	fmt.Fprintf(&b, "| upstream | %s (%s) |\n", code(in.Remote+"/"+in.Branch), code(LadoUpstreamRemoteURL(in.RemoteURL)))
	fmt.Fprintf(&b, "| %s | %s |\n", t("upstream 커밋", "upstream commit"), code(in.UpstreamSHA))
	fmt.Fprintf(&b, "| %s | %s @ %s |\n", t("포크 base", "fork base"), code(in.BaseRef), code(in.BaseSHA))
	if in.MergeBase != "" {
		fmt.Fprintf(&b, "| merge-base | %s |\n", code(in.MergeBase))
	}
	fmt.Fprintf(&b, "| %s | %d |\n", t("새 커밋", "new commits"), in.NewCommits)
	fmt.Fprintf(&b, "| %s | %d |\n", t("겹치는 파일", "overlapping files"), len(in.OverlapFiles))

	if len(in.OverlapFiles) > 0 {
		b.WriteString(t("\n### 겹치는 파일\n\n", "\n### Overlapping files\n\n"))
		for i, file := range in.OverlapFiles {
			if i == LadoUpstreamOverlapFilesMax {
				fmt.Fprintf(&b, t("- 외 %d개\n", "- and %d more\n"), len(in.OverlapFiles)-i)
				break
			}
			fmt.Fprintf(&b, "- %s\n", code(file))
		}
	}

	b.WriteString(t("\n### 절차\n\n", "\n### Procedure\n\n"))
	b.WriteString(t("`docs/LJY-PRD/upstream-sync.md` 의 \"다음 동기화 절차\"와 `docs/LJY-PRD/TDD.md` §1.4 를 따릅니다.\n\n",
		"Follow \"다음 동기화 절차\" in `docs/LJY-PRD/upstream-sync.md` and `docs/LJY-PRD/TDD.md` §1.4.\n\n"))
	fmt.Fprintf(&b, t("1. 위 upstream 커밋 %s 을 고정해 새 브랜치에서 병합합니다. rebase 나 squash 를 하지 않습니다.\n",
		"1. Merge the upstream commit %s above on a new branch. Do not rebase or squash it.\n"), code(in.UpstreamSHA))
	b.WriteString(t("2. 충돌은 포크의 훅 자리(TDD §1.2)를 지키며 풀고, 프로젝트의 확인 명령을 모두 돌립니다.\n",
		"2. Resolve conflicts keeping the fork's hook lines (TDD §1.2), then run every project check command.\n"))
	b.WriteString(t("3. PR 은 병합 커밋(merge commit)으로 병합합니다. squash 로 병합하면 upstream 이력이 사라집니다. LADO 는 동기화 PR 을 병합 커밋으로 기본 병합하고, 커밋 메시지 검사에서 upstream 커밋을 뺍니다.\n",
		"3. Merge the PR with a merge commit. A squash merge loses the upstream history. LADO merges a sync PR with a merge commit by default and leaves upstream commits out of the commit message check.\n"))
	return b.String()
}
