package domain

// LADO fork: the completion check (issue #122,
// docs/LJY-PRD/adr/0023-completion-check.md). When a worker reports done, a
// separate read-only judge session reads the head the daemon recorded and
// says whether the plan's conditions are met. In the observe mode (the
// default) LADO only records the verdict; in the enforce mode an incomplete
// verdict goes back to the worker and a gate holds the part merge and the
// integration approval until a check passes, escalating to a human after
// LadoCompletionSameReasonLimit verdicts of the same missing conditions, the
// settings' maximum checks or a judge that failed twice.
//
// Everything the judge loop, the part gate, the verification item, the
// judge's hook and the API agree on lives here once: the modes and the rule
// that a run's checks are enforce only when the run started under enforce,
// the conditions, the check record, the verdict, the gate, the judge's
// client request id and submit grammar, and the observation stats.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// LadoCompletionMode is how LADO runs completion checks.
type LadoCompletionMode string

// Completion modes. Off starts no check. Observe judges and records only:
// no message to the worker, no gate, no verification item, no alert.
// Enforce sends an incomplete verdict back to the worker, gates the run and
// escalates. A check records observe or enforce, never off.
const (
	LadoCompletionOff     LadoCompletionMode = "off"
	LadoCompletionObserve LadoCompletionMode = "observe"
	LadoCompletionEnforce LadoCompletionMode = "enforce"
)

// LadoCompletionModes lists the modes in the order the app offers them.
var LadoCompletionModes = []LadoCompletionMode{LadoCompletionOff, LadoCompletionObserve, LadoCompletionEnforce}

// Valid reports whether m is one of LadoCompletionModes.
func (m LadoCompletionMode) Valid() bool { return slices.Contains(LadoCompletionModes, m) }

// Bounds and limits of completion checks.
const (
	// LadoCompletionMaxChecksDefault, Min and Max bound the settings'
	// MaxChecks: how many verdicts a session gets after its last escalation
	// before the next incomplete verdict escalates (max_checks).
	LadoCompletionMaxChecksDefault = 5
	LadoCompletionMaxChecksMin     = 1
	LadoCompletionMaxChecksMax     = 10
	// LadoCompletionObservation is how long the observe mode runs before
	// LADO asks the developer, once per ModeSince, whether to enforce.
	LadoCompletionObservation = 14 * 24 * time.Hour
	// LadoCompletionSameReasonLimit is how many incomplete verdicts in a
	// row with the same missing conditions escalate (same_reason): the
	// worker could not fix them, so a human decides.
	LadoCompletionSameReasonLimit = 3
	// LadoCompletionJudgeTimeout is how long one judge attempt may take.
	LadoCompletionJudgeTimeout = 20 * time.Minute
	// LadoCompletionJudgeAttempts is how many judge sessions a check starts
	// before it fails (judge_failed).
	LadoCompletionJudgeAttempts = 2
	// LadoCompletionMaxDirty is how many uncommitted paths a check keeps,
	// the first in byte order.
	LadoCompletionMaxDirty = 200
)

// LadoCompletionSettings are the completion settings, one row for every
// project.
type LadoCompletionSettings struct {
	Mode LadoCompletionMode `json:"mode"`
	// Parts judges each part's done as well, not only single and
	// integration executions.
	Parts bool `json:"parts"`
	// MaxChecks caps the verdicts of a session's window (max_checks).
	MaxChecks int `json:"maxChecks"`
	// ModeSince is when the mode last changed: an execution is enforced only
	// when it started at or after it, and the observation period counts
	// from it.
	ModeSince time.Time `json:"modeSince"`
}

// ErrLadoCompletionSettingsInvalid means settings with an unknown mode or a
// MaxChecks out of bounds. LADO_COMPLETION_SETTINGS_INVALID.
var ErrLadoCompletionSettingsInvalid = errors.New("invalid LADO completion settings")

// DefaultLadoCompletionSettings are the settings before the developer
// changes them: observe, parts off, 5 checks. The migration stores them
// with ModeSince at its own time.
func DefaultLadoCompletionSettings() LadoCompletionSettings {
	return LadoCompletionSettings{Mode: LadoCompletionObserve, MaxChecks: LadoCompletionMaxChecksDefault}
}

// Validate checks the mode and MaxChecks.
func (s LadoCompletionSettings) Validate() error {
	if !s.Mode.Valid() {
		return errors.Errorf("%w: unknown mode %q", ErrLadoCompletionSettingsInvalid, s.Mode)
	}
	if s.MaxChecks < LadoCompletionMaxChecksMin || s.MaxChecks > LadoCompletionMaxChecksMax {
		return errors.Errorf("%w: maxChecks is %d to %d", ErrLadoCompletionSettingsInvalid,
			LadoCompletionMaxChecksMin, LadoCompletionMaxChecksMax)
	}
	return nil
}

// Change returns next as it is stored over s at now: ModeSince becomes now
// when the mode changes and stays s's otherwise. next's own ModeSince is
// ignored.
func (s LadoCompletionSettings) Change(next LadoCompletionSettings, now time.Time) LadoCompletionSettings {
	next.ModeSince = s.ModeSince
	if next.Mode != s.Mode {
		next.ModeSince = now
	}
	return next
}

// ObservationDue reports whether the observe mode has run
// LadoCompletionObservation since ModeSince: LADO then asks the developer,
// once for this ModeSince, whether to enforce. It never changes the mode.
func (s LadoCompletionSettings) ObservationDue(now time.Time) bool {
	return s.Mode == LadoCompletionObserve && !s.ModeSince.IsZero() && !now.Before(s.ModeSince.Add(LadoCompletionObservation))
}

// LadoCompletionSettingsSubject is the presence subject of a settings change
// (LadoPresenceCompletionSettings): "mode=<mode>;parts=<true|false>;maxChecks=<n>"
// of the new settings. The desktop signs the same string.
func LadoCompletionSettingsSubject(s LadoCompletionSettings) string {
	return "mode=" + string(s.Mode) + ";parts=" + strconv.FormatBool(s.Parts) + ";maxChecks=" + strconv.Itoa(s.MaxChecks)
}

// LadoCompletionJudgedRole reports whether an execution of role gets
// completion checks under s: single and integration executions whenever the
// mode is not off, parts only with s.Parts, merge and resolve workers never.
func LadoCompletionJudgedRole(s LadoCompletionSettings, role string) bool {
	if s.Mode == LadoCompletionOff || !s.Mode.Valid() {
		return false
	}
	switch role {
	case LadoRoleSingle, LadoRoleIntegration:
		return true
	case LadoRolePart:
		return s.Parts
	}
	return false
}

// LadoCompletionEnforced reports whether exec is enforced now: the mode is
// enforce, exec started at or after ModeSince, it is no multi-repository
// run (#64; its checks stay observe in this version) and, for a part, parts
// are judged. A run that started before the switch to enforce stays
// observe, and a run stops being enforced when the mode is lowered, enforce
// restarts after it began or, for a part, parts are no longer judged (the
// gate then releases it, LadoCompletionGateOf). The judge loop, the part
// gate, the verification item and the stall watch all ask this one rule.
func LadoCompletionEnforced(s LadoCompletionSettings, exec LadoExecution, multiRepo bool) bool {
	if exec.Role == LadoRolePart && !s.Parts {
		return false
	}
	return s.Mode == LadoCompletionEnforce && !exec.StartedAt.IsZero() && !exec.StartedAt.Before(s.ModeSince) && !multiRepo
}

// LadoCompletionCheckMode is the mode a new check of exec records: enforce
// when LadoCompletionEnforced, observe otherwise, and "" when the mode is
// off and no check starts.
func LadoCompletionCheckMode(s LadoCompletionSettings, exec LadoExecution, multiRepo bool) LadoCompletionMode {
	switch {
	case s.Mode == LadoCompletionOff || !s.Mode.Valid():
		return ""
	case LadoCompletionEnforced(s, exec, multiRepo):
		return LadoCompletionEnforce
	}
	return LadoCompletionObserve
}

// LadoCompletionConditionKind is what a condition asks for.
type LadoCompletionConditionKind string

// Condition kinds: W1 the commit condition, S<n> a plan step, A<n> an
// acceptance criterion and T<n> a test command, numbered as the plan lists
// them from 1.
const (
	LadoCompletionConditionCommit     LadoCompletionConditionKind = "commit"
	LadoCompletionConditionStep       LadoCompletionConditionKind = "step"
	LadoCompletionConditionAcceptance LadoCompletionConditionKind = "acceptance"
	LadoCompletionConditionTest       LadoCompletionConditionKind = "test"
)

// LadoCompletionCommitConditionID is the id of the commit condition every
// check has.
const LadoCompletionCommitConditionID = "W1"

// ladoCompletionCommitText is the commit condition's text.
const ladoCompletionCommitText = "Every change of the work is committed on the recorded head: the worker's folder had no uncommitted change or untracked file when it reported done."

// LadoCompletionCondition is one condition a judge checks.
type LadoCompletionCondition struct {
	ID   string                      `json:"id"`
	Kind LadoCompletionConditionKind `json:"kind"`
	Text string                      `json:"text"`
}

// ErrLadoCompletionNotJudged means a role or part LADO does not judge: a
// merge or resolve worker, or a part the plan does not name.
var ErrLadoCompletionNotJudged = errors.New("LADO does not judge this execution")

// LadoCompletionConditions returns the conditions of an execution of role:
// W1 and every step, acceptance criterion and test command for a single or
// an integration execution (the integration worker's head is the task's
// final result, the parts' work included), W1 and the part's steps for a
// part. A merge worker, a resolve worker or an unknown part gives
// ErrLadoCompletionNotJudged.
func LadoCompletionConditions(plan LadoPlan, role, partID string) ([]LadoCompletionCondition, error) {
	conditions := []LadoCompletionCondition{{ID: LadoCompletionCommitConditionID, Kind: LadoCompletionConditionCommit, Text: ladoCompletionCommitText}}
	add := func(prefix string, kind LadoCompletionConditionKind, n int, text string) {
		conditions = append(conditions, LadoCompletionCondition{ID: prefix + strconv.Itoa(n), Kind: kind, Text: strings.TrimSpace(text)})
	}
	switch role {
	case LadoRoleSingle, LadoRoleIntegration:
		for i, step := range plan.Steps {
			add("S", LadoCompletionConditionStep, i+1, step)
		}
		for i, criterion := range plan.AcceptanceCriteria {
			add("A", LadoCompletionConditionAcceptance, i+1, criterion)
		}
		for i, command := range plan.TestCommands {
			add("T", LadoCompletionConditionTest, i+1, command)
		}
	case LadoRolePart:
		i := slices.IndexFunc(plan.Parts, func(p LadoPlanPart) bool { return p.ID == partID })
		if i < 0 {
			return nil, errors.Errorf("%w: the plan names no part %q", ErrLadoCompletionNotJudged, partID)
		}
		steps := slices.Clone(plan.Parts[i].Steps)
		slices.Sort(steps)
		for _, n := range slices.Compact(steps) {
			if n < 1 || n > len(plan.Steps) {
				return nil, errors.Errorf("%w: part %s names step %d of %d", ErrLadoCompletionNotJudged, partID, n, len(plan.Steps))
			}
			add("S", LadoCompletionConditionStep, n, plan.Steps[n-1])
		}
	default:
		return nil, errors.Errorf("%w: role %q", ErrLadoCompletionNotJudged, role)
	}
	return conditions, nil
}

// ladoCompletionConditionID is the form of a condition id.
var ladoCompletionConditionID = regexp.MustCompile(`^(W1|[SAT][1-9][0-9]{0,3})$`)

// ValidLadoCompletionConditionID reports whether id has a condition id's
// form.
func ValidLadoCompletionConditionID(id string) bool { return ladoCompletionConditionID.MatchString(id) }

// LadoCompletionCheckID identifies a completion check.
type LadoCompletionCheckID string

// LadoCompletionCheckIDPrefix starts a check id: "lado-completion-<id>".
const LadoCompletionCheckIDPrefix = "lado-completion-"

// ladoCompletionIDPart is a check id: no slash, so a judge's client request
// id splits back.
var ladoCompletionIDPart = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// Valid reports whether id can name a check.
func (id LadoCompletionCheckID) Valid() bool { return ladoCompletionIDPart.MatchString(string(id)) }

// LadoCompletionState is where a check stands.
type LadoCompletionState string

// Check states. A check waits for its judge, is judging while a judge
// session runs, then is complete or incomplete by the verdict. An observe
// check whose judges failed LadoCompletionJudgeAttempts times is
// judge_failed; an enforce check that stops for a human is escalated (with
// its LadoCompletionEscalation), and accepted once a human accepted the
// session's work.
const (
	LadoCompletionWaiting     LadoCompletionState = "waiting"
	LadoCompletionJudging     LadoCompletionState = "judging"
	LadoCompletionComplete    LadoCompletionState = "complete"
	LadoCompletionIncomplete  LadoCompletionState = "incomplete"
	LadoCompletionJudgeFailed LadoCompletionState = "judge_failed"
	LadoCompletionEscalated   LadoCompletionState = "escalated"
	LadoCompletionAccepted    LadoCompletionState = "accepted"
)

// LadoCompletionStates lists the states.
var LadoCompletionStates = []LadoCompletionState{LadoCompletionWaiting, LadoCompletionJudging, LadoCompletionComplete,
	LadoCompletionIncomplete, LadoCompletionJudgeFailed, LadoCompletionEscalated, LadoCompletionAccepted}

// Valid reports whether s is one of LadoCompletionStates.
func (s LadoCompletionState) Valid() bool { return slices.Contains(LadoCompletionStates, s) }

// Open reports whether the check still waits for a verdict.
func (s LadoCompletionState) Open() bool {
	return s == LadoCompletionWaiting || s == LadoCompletionJudging
}

// LadoCompletionResult is a verdict's result.
type LadoCompletionResult string

// Verdict results.
const (
	LadoCompletionResultComplete   LadoCompletionResult = "complete"
	LadoCompletionResultIncomplete LadoCompletionResult = "incomplete"
)

// Valid reports whether r is complete or incomplete.
func (r LadoCompletionResult) Valid() bool {
	return r == LadoCompletionResultComplete || r == LadoCompletionResultIncomplete
}

// LadoCompletionRating is the developer's rating of a verdict, for the
// observation stats only.
type LadoCompletionRating string

// Ratings: none yet, the developer agrees, or disagrees.
const (
	LadoCompletionUnrated  LadoCompletionRating = ""
	LadoCompletionAgree    LadoCompletionRating = "agree"
	LadoCompletionDisagree LadoCompletionRating = "disagree"
)

// Valid reports whether r is a rating a request may set: agree or
// disagree.
func (r LadoCompletionRating) Valid() bool {
	return r == LadoCompletionAgree || r == LadoCompletionDisagree
}

// LadoCompletionEscalation is why an enforce check stopped for a human.
type LadoCompletionEscalation string

// Escalation reasons.
const (
	// LadoCompletionSameReason: LadoCompletionSameReasonLimit incomplete
	// verdicts in a row found the same conditions missing.
	LadoCompletionSameReason LadoCompletionEscalation = "same_reason"
	// LadoCompletionMaxChecksReached: the window reached the settings'
	// MaxChecks verdicts.
	LadoCompletionMaxChecksReached LadoCompletionEscalation = "max_checks"
	// LadoCompletionJudgeFailedEscalation: the check's judges failed
	// LadoCompletionJudgeAttempts times.
	LadoCompletionJudgeFailedEscalation LadoCompletionEscalation = "judge_failed"
)

// LadoCompletionEscalations lists the reasons.
var LadoCompletionEscalations = []LadoCompletionEscalation{LadoCompletionSameReason, LadoCompletionMaxChecksReached,
	LadoCompletionJudgeFailedEscalation}

// Valid reports whether e is one of LadoCompletionEscalations.
func (e LadoCompletionEscalation) Valid() bool { return slices.Contains(LadoCompletionEscalations, e) }

// AlertValue is e as the Value of a completion_escalated alert: its
// 1-based position in LadoCompletionEscalations, 0 when unknown.
func (e LadoCompletionEscalation) AlertValue() int64 {
	return int64(slices.Index(LadoCompletionEscalations, e) + 1)
}

// LadoCompletionEscalationFromAlertValue reads AlertValue back; "" when
// unknown.
func LadoCompletionEscalationFromAlertValue(v int64) LadoCompletionEscalation {
	if v < 1 || v > int64(len(LadoCompletionEscalations)) {
		return ""
	}
	return LadoCompletionEscalations[v-1]
}

// text is e as the alert line shows it in lang.
func (e LadoCompletionEscalation) text(lang LadoResponseLanguage) string {
	korean := ladoNoticeKorean(lang)
	switch e {
	case LadoCompletionSameReason:
		if korean {
			return fmt.Sprintf("같은 이유 %d번", LadoCompletionSameReasonLimit)
		}
		return fmt.Sprintf("the same reason %d times", LadoCompletionSameReasonLimit)
	case LadoCompletionMaxChecksReached:
		if korean {
			return "판정 상한"
		}
		return "the check limit"
	case LadoCompletionJudgeFailedEscalation:
		if korean {
			return "판정 실패"
		}
		return "the judge failed"
	}
	if korean {
		return "알 수 없는 이유"
	}
	return "unknown reason"
}

// LadoCompletionMissing is one condition a verdict found missing, with why.
type LadoCompletionMissing struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// LadoCompletionCheck is one check of one done report of an execution:
// the facts the daemon recorded when the check started (the heads, the
// uncommitted paths, the conditions) and what became of it.
type LadoCompletionCheck struct {
	ID                 LadoCompletionCheckID
	TaskID             LadoTaskID
	ExecutionSessionID SessionID
	// ReportID and ReportedAt are the done report the check judges.
	ReportID   string
	ReportedAt time.Time
	// Mode is observe or enforce, fixed when the check starts
	// (LadoCompletionCheckMode).
	Mode LadoCompletionMode
	// Role and PartID are the execution's (LadoRole*).
	Role   string
	PartID string
	// Heads are the commits the worker's repositories were at, by their
	// slash-separated folder under the project's; "" for a single
	// repository.
	Heads map[string]string
	// Dirty are the uncommitted and untracked paths the worker's folder had,
	// sorted, at most LadoCompletionMaxDirty, each "<repo>/<path>" in a
	// multi-repository folder.
	Dirty      []string
	Conditions []LadoCompletionCondition
	State      LadoCompletionState
	// Result, Summary and Missing are the verdict, empty until judged.
	Result  LadoCompletionResult
	Summary string
	Missing []LadoCompletionMissing
	// Escalation is why an escalated check stopped.
	Escalation LadoCompletionEscalation
	// JudgeSessionID is the newest judge session, JudgeSessions every
	// attempt's in order; JudgeModel and JudgeEffort what the newest ran
	// with; Attempts counts the judge sessions started.
	JudgeSessionID SessionID
	JudgeSessions  []SessionID
	JudgeModel     string
	JudgeEffort    string
	Attempts       int
	Rating         LadoCompletionRating
	// CreatedAt is when the check started, StartedAt when its first judge
	// started, JudgedAt when the verdict (or the failure) was recorded.
	CreatedAt time.Time
	StartedAt time.Time
	JudgedAt  time.Time
}

// MissingIDs returns the ids of the verdict's missing conditions, sorted.
func (c LadoCompletionCheck) MissingIDs() []string {
	ids := make([]string, 0, len(c.Missing))
	for _, m := range c.Missing {
		ids = append(ids, m.ID)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// Judged reports whether the check has a verdict.
func (c LadoCompletionCheck) Judged() bool { return c.Result != "" }

// LadoCompletionCheckInput is what a new check is made of.
type LadoCompletionCheckInput struct {
	ID                 LadoCompletionCheckID
	TaskID             LadoTaskID
	ExecutionSessionID SessionID
	ReportID           string
	ReportedAt         time.Time
	Mode               LadoCompletionMode
	Role               string
	PartID             string
	// Plan gives the conditions (LadoCompletionConditions).
	Plan  LadoPlan
	Heads map[string]string
	Dirty []string
	Now   time.Time
}

// ErrLadoCompletionCheckInvalid means a check that cannot start: a missing
// id, task, session or report, a mode other than observe or enforce, no
// head, a head that is no commit id, or a role LADO does not judge.
var ErrLadoCompletionCheckInvalid = errors.New("invalid LADO completion check")

// ladoCommitID is a full commit id, sha1 or sha256.
var ladoCommitID = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// NewLadoCompletionCheck makes a waiting check of one done report: the
// conditions of the execution's role from the plan, the heads and the
// uncommitted paths the caller read from the worker's folder, sorted and
// capped. The judge loop and the part gate both make checks with it.
func NewLadoCompletionCheck(in LadoCompletionCheckInput) (LadoCompletionCheck, error) {
	switch {
	case !in.ID.Valid():
		return LadoCompletionCheck{}, errors.Errorf("%w: id %q", ErrLadoCompletionCheckInvalid, in.ID)
	case in.TaskID == "" || in.ExecutionSessionID == "" || strings.TrimSpace(in.ReportID) == "":
		return LadoCompletionCheck{}, errors.Errorf("%w: a check needs a task, a session and a report", ErrLadoCompletionCheckInvalid)
	case in.Mode != LadoCompletionObserve && in.Mode != LadoCompletionEnforce:
		return LadoCompletionCheck{}, errors.Errorf("%w: mode %q", ErrLadoCompletionCheckInvalid, in.Mode)
	case len(in.Heads) == 0:
		return LadoCompletionCheck{}, errors.Errorf("%w: a check needs a head", ErrLadoCompletionCheckInvalid)
	}
	heads := make(map[string]string, len(in.Heads))
	for repo, sha := range in.Heads {
		if !ladoCommitID.MatchString(sha) {
			return LadoCompletionCheck{}, errors.Errorf("%w: head %q of %q is no commit id", ErrLadoCompletionCheckInvalid, sha, repo)
		}
		heads[repo] = sha
	}
	conditions, err := LadoCompletionConditions(in.Plan, in.Role, in.PartID)
	if err != nil {
		return LadoCompletionCheck{}, errors.Errorf("%w: %w", ErrLadoCompletionCheckInvalid, err)
	}
	dirty := slices.Clone(in.Dirty)
	slices.Sort(dirty)
	dirty = slices.Compact(dirty)
	if len(dirty) > LadoCompletionMaxDirty {
		dirty = dirty[:LadoCompletionMaxDirty]
	}
	partID := in.PartID
	if in.Role != LadoRolePart {
		partID = ""
	}
	return LadoCompletionCheck{
		ID:                 in.ID,
		TaskID:             in.TaskID,
		ExecutionSessionID: in.ExecutionSessionID,
		ReportID:           in.ReportID,
		ReportedAt:         in.ReportedAt.UTC(),
		Mode:               in.Mode,
		Role:               in.Role,
		PartID:             partID,
		Heads:              heads,
		Dirty:              ladoOrEmpty(dirty),
		Conditions:         conditions,
		State:              LadoCompletionWaiting,
		Missing:            []LadoCompletionMissing{},
		JudgeSessions:      []SessionID{},
		CreatedAt:          in.Now.UTC(),
	}, nil
}

// Limits of a verdict.
const (
	LadoCompletionVerdictMaxBytes        = 64 << 10
	LadoCompletionVerdictSummaryMaxRunes = 1000
	LadoCompletionVerdictReasonMaxRunes  = 500
)

// LadoCompletionVerdict is what a judge submits.
type LadoCompletionVerdict struct {
	Result LadoCompletionResult `json:"result"`
	// Summary is one paragraph: what the head does and does not do.
	Summary string `json:"summary"`
	// Missing are the conditions not met, each with why; empty for complete.
	Missing []LadoCompletionMissing `json:"missing"`
}

// ErrLadoCompletionVerdictInvalid means a verdict LADO refuses: unknown
// fields, an unknown result, a condition id the check does not have or
// twice, a complete verdict with missing conditions, an incomplete one
// without, or a text over its limit. LADO_COMPLETION_VERDICT_INVALID.
var ErrLadoCompletionVerdictInvalid = errors.New("invalid LADO completion verdict")

// ParseLadoCompletionVerdict reads a verdict the judge sends as JSON on
// standard input and checks it against the check's conditions
// (ValidateLadoCompletionVerdict). The verdict comes back trimmed, its
// missing conditions in the check's order.
func ParseLadoCompletionVerdict(content []byte, conditions []LadoCompletionCondition) (LadoCompletionVerdict, error) {
	switch {
	case len(content) > LadoCompletionVerdictMaxBytes:
		return LadoCompletionVerdict{}, errors.Errorf("%w: a verdict is at most %d bytes", ErrLadoCompletionVerdictInvalid, LadoCompletionVerdictMaxBytes)
	case !utf8.Valid(content):
		return LadoCompletionVerdict{}, errors.Errorf("%w: a verdict is UTF-8 text", ErrLadoCompletionVerdictInvalid)
	}
	dec := json.NewDecoder(strings.NewReader(string(content)))
	dec.DisallowUnknownFields()
	var v LadoCompletionVerdict
	if err := dec.Decode(&v); err != nil {
		return LadoCompletionVerdict{}, errors.Errorf("%w: not a JSON verdict of result, summary and missing: %w", ErrLadoCompletionVerdictInvalid, err)
	}
	if dec.More() {
		return LadoCompletionVerdict{}, errors.Errorf("%w: a verdict is one JSON object", ErrLadoCompletionVerdictInvalid)
	}
	return NormalizeLadoCompletionVerdict(v, conditions)
}

// NormalizeLadoCompletionVerdict trims v, orders its missing conditions as
// conditions lists them and checks it (ValidateLadoCompletionVerdict).
func NormalizeLadoCompletionVerdict(v LadoCompletionVerdict, conditions []LadoCompletionCondition) (LadoCompletionVerdict, error) {
	v.Summary = strings.TrimSpace(v.Summary)
	missing := make([]LadoCompletionMissing, len(v.Missing))
	for i, m := range v.Missing {
		missing[i] = LadoCompletionMissing{ID: strings.TrimSpace(m.ID), Reason: strings.TrimSpace(m.Reason)}
	}
	v.Missing = missing
	if err := ValidateLadoCompletionVerdict(v, conditions); err != nil {
		return LadoCompletionVerdict{}, err
	}
	order := func(id string) int {
		return slices.IndexFunc(conditions, func(c LadoCompletionCondition) bool { return c.ID == id })
	}
	slices.SortStableFunc(v.Missing, func(a, b LadoCompletionMissing) int { return order(a.ID) - order(b.ID) })
	return v, nil
}

// ValidateLadoCompletionVerdict checks a verdict against the check's
// conditions: a known result, a summary of 1 to
// LadoCompletionVerdictSummaryMaxRunes characters, missing conditions only
// for incomplete and at least one then, each a condition of the check once,
// with a reason of 1 to LadoCompletionVerdictReasonMaxRunes characters.
func ValidateLadoCompletionVerdict(v LadoCompletionVerdict, conditions []LadoCompletionCondition) error {
	fail := func(format string, args ...any) error {
		return errors.Errorf("%w: "+format, append([]any{ErrLadoCompletionVerdictInvalid}, args...)...)
	}
	switch {
	case !v.Result.Valid():
		return fail("result is complete or incomplete, not %q", v.Result)
	case v.Summary == "":
		return fail("a verdict needs a summary")
	case utf8.RuneCountInString(v.Summary) > LadoCompletionVerdictSummaryMaxRunes:
		return fail("a summary is at most %d characters", LadoCompletionVerdictSummaryMaxRunes)
	case !ladoCompletionPlainText(v.Summary):
		return fail("a summary cannot hold control characters")
	case v.Result == LadoCompletionResultComplete && len(v.Missing) > 0:
		return fail("a complete verdict lists no missing condition")
	case v.Result == LadoCompletionResultIncomplete && len(v.Missing) == 0:
		return fail("an incomplete verdict lists the missing conditions")
	}
	seen := make(map[string]bool, len(v.Missing))
	for i, m := range v.Missing {
		known := slices.ContainsFunc(conditions, func(c LadoCompletionCondition) bool { return c.ID == m.ID })
		switch {
		case !known:
			return fail("missing[%d]: the check has no condition %q", i, m.ID)
		case seen[m.ID]:
			return fail("missing[%d]: %s is listed twice", i, m.ID)
		case m.Reason == "":
			return fail("missing[%d]: %s needs a reason", i, m.ID)
		case utf8.RuneCountInString(m.Reason) > LadoCompletionVerdictReasonMaxRunes:
			return fail("missing[%d]: a reason is at most %d characters", i, LadoCompletionVerdictReasonMaxRunes)
		case !ladoCompletionPlainText(m.Reason):
			return fail("missing[%d]: a reason cannot hold control characters", i)
		}
		seen[m.ID] = true
	}
	return nil
}

// ladoCompletionPlainText reports whether s has no control character but a
// line break or a tab.
func ladoCompletionPlainText(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) < 0
}

// LadoCompletionWindow returns a session's enforce checks after its newest
// escalated one, in check order: the checks same_reason and max_checks
// count. A new done after an escalation is judged again, and the limits
// start over.
func LadoCompletionWindow(checks []LadoCompletionCheck) []LadoCompletionCheck {
	ordered := sortLadoCompletionChecks(checks)
	start := 0
	for i, c := range ordered {
		if c.State == LadoCompletionEscalated {
			start = i + 1
		}
	}
	var window []LadoCompletionCheck
	for _, c := range ordered[start:] {
		if c.Mode == LadoCompletionEnforce {
			window = append(window, c)
		}
	}
	return window
}

// LadoCompletionEscalationOf returns the escalation a session reaches once
// its newest check was judged incomplete, "" when none: same_reason when the
// window's newest LadoCompletionSameReasonLimit verdicts are all incomplete
// with the same missing conditions, else max_checks when the window holds
// maxChecks verdicts. A session whose newest check is not an incomplete
// enforce check reaches none. judge_failed is the judge loop's to decide.
func LadoCompletionEscalationOf(checks []LadoCompletionCheck, maxChecks int) LadoCompletionEscalation {
	window := LadoCompletionWindow(checks)
	var judged []LadoCompletionCheck
	for _, c := range window {
		if c.Judged() {
			judged = append(judged, c)
		}
	}
	if len(judged) == 0 {
		return ""
	}
	newest := judged[len(judged)-1]
	ordered := sortLadoCompletionChecks(checks)
	if last := ordered[len(ordered)-1]; last.ID != newest.ID || newest.Result != LadoCompletionResultIncomplete {
		return ""
	}
	if n := len(judged); n >= LadoCompletionSameReasonLimit {
		same := true
		want := newest.MissingIDs()
		for _, c := range judged[n-LadoCompletionSameReasonLimit:] {
			if c.Result != LadoCompletionResultIncomplete || !slices.Equal(c.MissingIDs(), want) {
				same = false
				break
			}
		}
		if same {
			return LadoCompletionSameReason
		}
	}
	if len(judged) >= maxChecks {
		return LadoCompletionMaxChecksReached
	}
	return ""
}

// LadoCompletionEscalationCount is how many of a session's checks escalated:
// the Level of its next completion_escalated alert is one more.
func LadoCompletionEscalationCount(checks []LadoCompletionCheck) int {
	n := 0
	for _, c := range checks {
		if c.State == LadoCompletionEscalated {
			n++
		}
	}
	return n
}

// LadoCompletionSessionAccepted reports whether a human accepted the
// session's work: one of its checks is accepted. The judge loop then starts
// no more checks of the session, and the gate lets it through.
func LadoCompletionSessionAccepted(checks []LadoCompletionCheck) bool {
	return slices.ContainsFunc(checks, func(c LadoCompletionCheck) bool { return c.State == LadoCompletionAccepted })
}

// sortLadoCompletionChecks returns checks in the order they started, by
// creation time and id.
func sortLadoCompletionChecks(checks []LadoCompletionCheck) []LadoCompletionCheck {
	ordered := slices.Clone(checks)
	slices.SortStableFunc(ordered, func(a, b LadoCompletionCheck) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(string(a.ID), string(b.ID))
	})
	return ordered
}

// LadoCompletionDone is a session's newest done report: its id and time,
// zero while the session reported none.
type LadoCompletionDone struct {
	ReportID string
	At       time.Time
}

// LadoCompletionGateOutcome is what the gate says.
type LadoCompletionGateOutcome string

// Gate outcomes: the run may go on (the part merges, the verification item
// passes), it waits, or its checks escalated and wait for a human.
const (
	LadoCompletionGatePass      LadoCompletionGateOutcome = "pass"
	LadoCompletionGateWait      LadoCompletionGateOutcome = "wait"
	LadoCompletionGateEscalated LadoCompletionGateOutcome = "escalated"
)

// LadoCompletionGate is the enforce gate of one session.
type LadoCompletionGate struct {
	Outcome LadoCompletionGateOutcome
	// Code is the verification code (LadoCodeCompletion*): "" for a plain
	// pass, completion_released for a released one.
	Code string
	// Check is the check that decided: the accepted one, else the newest;
	// HasCheck is false when the session has none.
	Check    LadoCompletionCheck
	HasCheck bool
	// Applies is false for a session that is not enforced and never had an
	// enforce check: no gate holds it and no verification item is added.
	Applies bool
	// Accepted says a human accepted the session's work.
	Accepted bool
	// Released says the session had enforce checks but is no longer
	// enforced, and its gate, which did not pass, lets it through.
	Released bool
}

// LadoCompletionGateOf is the enforce gate of a session from its checks,
// its newest done report and whether it is enforced now
// (LadoCompletionEnforced). headOK says whether a passing check's heads
// still hold: for a part, the branch tip LADO merges is the checked head;
// for a single or integration execution, the checked head is an ancestor of
// the PR head. A nil headOK holds every head.
//
// An accepted session passes. Otherwise the newest check decides, when it
// judges the newest done: complete passes if its heads hold and waits as
// stale if not, escalated is escalated, anything else waits (pending, or
// incomplete). No done yet, or a done without its check yet, waits as
// pending.
//
// A session that is not enforced now but had enforce checks (the mode was
// lowered, or enforce restarted after the run began) is released: a gate
// that passes stays the same pass, so its verification hash and approval
// stay, and any other passes as completion_released. A session that is not
// enforced and never had an enforce check passes and the gate does not
// apply.
func LadoCompletionGateOf(checks []LadoCompletionCheck, done LadoCompletionDone, enforced bool, headOK func(heads map[string]string) bool) LadoCompletionGate {
	hadEnforce := slices.ContainsFunc(checks, func(c LadoCompletionCheck) bool { return c.Mode == LadoCompletionEnforce })
	if !enforced && !hadEnforce {
		return LadoCompletionGate{Outcome: LadoCompletionGatePass}
	}
	gate := ladoCompletionNormalGate(checks, done, headOK)
	gate.Applies = true
	if enforced || gate.Outcome == LadoCompletionGatePass {
		return gate
	}
	gate.Outcome, gate.Code, gate.Released = LadoCompletionGatePass, LadoCodeCompletionReleased, true
	return gate
}

// ladoCompletionNormalGate is the gate of an enforced session.
func ladoCompletionNormalGate(checks []LadoCompletionCheck, done LadoCompletionDone, headOK func(map[string]string) bool) LadoCompletionGate {
	ordered := sortLadoCompletionChecks(checks)
	for i := len(ordered) - 1; i >= 0; i-- {
		if ordered[i].State == LadoCompletionAccepted {
			return LadoCompletionGate{Outcome: LadoCompletionGatePass, Check: ordered[i], HasCheck: true, Accepted: true}
		}
	}
	gate := LadoCompletionGate{Outcome: LadoCompletionGateWait, Code: LadoCodeCompletionPending}
	if len(ordered) == 0 {
		return gate
	}
	gate.Check, gate.HasCheck = ordered[len(ordered)-1], true
	if done.ReportID == "" || gate.Check.ReportID != done.ReportID {
		return gate
	}
	switch gate.Check.State {
	case LadoCompletionComplete:
		if headOK == nil || headOK(gate.Check.Heads) {
			gate.Outcome, gate.Code = LadoCompletionGatePass, ""
		} else {
			gate.Code = LadoCodeCompletionStale
		}
	case LadoCompletionIncomplete:
		gate.Code = LadoCodeCompletionIncomplete
	case LadoCompletionEscalated:
		gate.Outcome, gate.Code = LadoCompletionGateEscalated, LadoCodeCompletionEscalated
	}
	return gate
}

// VerifyItem is the gate as the completion verification item: pass (with
// completion_released when released), wait with its code, or fail as
// completion_escalated. The details name the deciding check, its
// escalation and its missing conditions.
func (g LadoCompletionGate) VerifyItem() (LadoVerifyItem, error) {
	details := LadoCompletionDetails{}
	if g.HasCheck {
		details.CheckID, details.Escalation, details.Missing = g.Check.ID, g.Check.Escalation, g.Check.MissingIDs()
	}
	switch g.Outcome {
	case LadoCompletionGatePass:
		return NewLadoVerifyItem(LadoVerifyCompletion, LadoVerifyPass, g.Code, details)
	case LadoCompletionGateWait:
		return NewLadoVerifyItem(LadoVerifyCompletion, LadoVerifyWait, g.Code, details)
	case LadoCompletionGateEscalated:
		return NewLadoVerifyItem(LadoVerifyCompletion, LadoVerifyFail, LadoCodeCompletionEscalated, details)
	}
	return LadoVerifyItem{}, errors.Errorf("unknown completion gate outcome %q", g.Outcome)
}

// ladoJudgeClientRequestPrefix starts the client request id of every
// completion judge session.
const ladoJudgeClientRequestPrefix = "lado:judge/"

// LadoCompletionJudgeEnv marks a judge's launch environment, beside
// LadoPlanWorkerEnv: AO's hook command then answers its tool calls with the
// judge's decision, which allows the read commands and the submit command
// only.
const LadoCompletionJudgeEnv = "AO_LADO_COMPLETION_JUDGE"

// LadoJudgeClientRequestID is the client request id of one judge session:
// "lado:judge/<check>/<attempt>". Each attempt has its own, because AO keeps
// a request id that failed unusable.
func LadoJudgeClientRequestID(check LadoCompletionCheckID, attempt int) string {
	return ladoJudgeClientRequestPrefix + string(check) + "/" + strconv.Itoa(attempt)
}

// ParseLadoJudgeClientRequestID reads back an id LadoJudgeClientRequestID
// made. It accepts only that exact form.
func ParseLadoJudgeClientRequestID(s string) (LadoCompletionCheckID, int, bool) {
	rest, ok := strings.CutPrefix(s, ladoJudgeClientRequestPrefix)
	if !ok {
		return "", 0, false
	}
	check, number, ok := strings.Cut(rest, "/")
	if !ok || !LadoCompletionCheckID(check).Valid() {
		return "", 0, false
	}
	attempt, err := strconv.Atoi(number)
	if err != nil || attempt < 1 || strconv.Itoa(attempt) != number {
		return "", 0, false
	}
	return LadoCompletionCheckID(check), attempt, true
}

// IsLadoJudgeClientRequestID reports whether s names a judge session.
func IsLadoJudgeClientRequestID(s string) bool {
	_, _, ok := ParseLadoJudgeClientRequestID(s)
	return ok
}

// LadoCompletionJudgeHash is the client request hash of a judge spawn: the
// hex sha256 of its client request id under a label of its own, so no plan
// worker's or gardener's hash is a judge's. The worker gate grants the
// spawn only with it.
func LadoCompletionJudgeHash(clientRequestID string) string {
	sum := sha256.Sum256([]byte("lado-completion-judge\n" + clientRequestID))
	return hex.EncodeToString(sum[:])
}

// LadoCompletionHeredocDelimiter is the here-document delimiter the judge's
// instructions use. The hook takes any [A-Za-z_][A-Za-z0-9_]*.
const LadoCompletionHeredocDelimiter = "LADO_VERDICT_EOF"

// ladoCompletionSubmitHead matches the first line of the submit command:
// group 1 is the command, group 2 the check id, group 3 the single-quoted
// delimiter. The verdict JSON follows up to the delimiter line.
var ladoCompletionSubmitHead = regexp.MustCompile(`^(ao lado completion submit --check ([A-Za-z0-9][A-Za-z0-9._-]{0,127}))` +
	ladoKnowledgeHeredocPattern)

// LadoCompletionSubmitHead returns the grammar of the submit command's first
// line (see ladoCompletionSubmitHead).
func LadoCompletionSubmitHead() *regexp.Regexp { return ladoCompletionSubmitHead }

// LadoCompletionSubmitUsage is the submit command's form with placeholders.
func LadoCompletionSubmitUsage() string {
	return "ao lado completion submit --check <check id> <<'" + LadoCompletionHeredocDelimiter + "'   (standard input: the verdict JSON)"
}

// LadoCompletionSubmitExample is a whole submit command as a judge runs it
// for check, with a verdict of result: an incomplete one lists one missing
// step. It matches LadoCompletionSubmitMatches, so the judge's hook takes it
// and the CLI parses it.
func LadoCompletionSubmitExample(check LadoCompletionCheckID, result LadoCompletionResult) string {
	end := LadoCompletionHeredocDelimiter
	body := "{\n" +
		"  \"result\": \"complete\",\n" +
		"  \"summary\": \"<one paragraph: what the recorded head does, with the files and commits you read>\",\n" +
		"  \"missing\": []\n" +
		"}\n"
	if result == LadoCompletionResultIncomplete {
		body = "{\n" +
			"  \"result\": \"incomplete\",\n" +
			"  \"summary\": \"<one paragraph: what the recorded head does and does not do>\",\n" +
			"  \"missing\": [\n" +
			"    {\"id\": \"S2\", \"reason\": \"<what is missing, with the file or commit you read>\"}\n" +
			"  ]\n" +
			"}\n"
	}
	return "ao lado completion submit --check " + string(check) + " <<'" + end + "'\n" + body + end
}

// LadoCompletionSubmitMatches reports whether command, as a judge's Bash
// tool runs it, is the submit command: a first line matching
// LadoCompletionSubmitHead followed by a body whose delimiter line comes
// once, last. It returns the check id. A carriage return is refused: the
// shell would not end a here-document at "EOF\r".
func LadoCompletionSubmitMatches(command string) (LadoCompletionCheckID, bool) {
	if strings.ContainsRune(command, '\r') {
		return "", false
	}
	lines := strings.Split(command, "\n")
	if len(lines) < 2 {
		return "", false
	}
	match := ladoCompletionSubmitHead.FindStringSubmatch(lines[0])
	if len(match) < 4 || lines[len(lines)-1] != match[3] || slices.Contains(lines[1:len(lines)-1], match[3]) {
		return "", false
	}
	return LadoCompletionCheckID(match[2]), true
}

// Audit actions of completion checks (#122). The subject is the check.
const (
	LadoCompletionAuditCheckStarted    = "completion.check_started"
	LadoCompletionAuditJudgeSpawned    = "completion.judge_spawned"
	LadoCompletionAuditVerdict         = "completion.verdict"
	LadoCompletionAuditFeedbackSent    = "completion.feedback_sent"
	LadoCompletionAuditEscalated       = "completion.escalated"
	LadoCompletionAuditAccepted        = "completion.accepted"
	LadoCompletionAuditRated           = "completion.rated"
	LadoCompletionAuditReleased        = "completion.released"
	LadoCompletionAuditSettingsChanged = "completion.settings_changed"
)

// LadoCompletionAuditSubjectKind is the audit subject kind of a check;
// settings changes use LadoCompletionAuditSettingsSubject.
const (
	LadoCompletionAuditSubjectKind     = "completion_check"
	LadoCompletionAuditSettingsSubject = "completion_settings"
)

// LadoCompletionStats are the observation stats of the checks started in a
// period: how many were judged, how, how the developer rated them, how long
// the judges took and what they cost.
type LadoCompletionStats struct {
	Since time.Time
	Until time.Time
	// Checks counts the checks, Judged those with a verdict, Complete and
	// Incomplete by verdict.
	Checks     int
	Judged     int
	Complete   int
	Incomplete int
	// ByState counts the checks by state.
	ByState map[LadoCompletionState]int
	// Agree and Disagree count the rated verdicts. IncompleteAgree counts
	// the incomplete verdicts the developer agreed with: what the checks
	// really caught. IncompleteUnrated counts those not rated yet.
	Agree              int
	Disagree           int
	IncompleteAgree    int
	IncompleteDisagree int
	IncompleteUnrated  int
	// JudgeMedian and JudgeMax are over the judged checks, from the first
	// judge's start to the verdict.
	JudgeMedian time.Duration
	JudgeMax    time.Duration
	// CostNanos adds up the checks with a known cost, PricedChecks counts
	// them, and CostAverageNanos is their mean.
	CostNanos        int64
	PricedChecks     int
	CostAverageNanos int64
}

// LadoCompletionStatsOf computes the stats of the checks created in
// [since, until); a zero until has no end. costNanos gives a check's judge
// sessions' estimated cost together; a check it lacks has no known cost.
func LadoCompletionStatsOf(since, until time.Time, checks []LadoCompletionCheck, costNanos map[LadoCompletionCheckID]int64) LadoCompletionStats {
	stats := LadoCompletionStats{Since: since, Until: until, ByState: map[LadoCompletionState]int{}}
	var durations []time.Duration
	for _, c := range checks {
		if c.CreatedAt.Before(since) || (!until.IsZero() && !c.CreatedAt.Before(until)) {
			continue
		}
		stats.Checks++
		stats.ByState[c.State]++
		switch c.Rating {
		case LadoCompletionAgree:
			stats.Agree++
		case LadoCompletionDisagree:
			stats.Disagree++
		}
		if cost, ok := costNanos[c.ID]; ok {
			stats.CostNanos += cost
			stats.PricedChecks++
		}
		if !c.Judged() {
			continue
		}
		stats.Judged++
		if c.Result == LadoCompletionResultComplete {
			stats.Complete++
		} else {
			stats.Incomplete++
			switch c.Rating {
			case LadoCompletionAgree:
				stats.IncompleteAgree++
			case LadoCompletionDisagree:
				stats.IncompleteDisagree++
			default:
				stats.IncompleteUnrated++
			}
		}
		if !c.StartedAt.IsZero() && !c.JudgedAt.IsZero() && !c.JudgedAt.Before(c.StartedAt) {
			durations = append(durations, c.JudgedAt.Sub(c.StartedAt))
		}
	}
	if len(durations) > 0 {
		stats.JudgeMedian, stats.JudgeMax = medianLado(durations), slices.Max(durations)
	}
	if stats.PricedChecks > 0 {
		stats.CostAverageNanos = stats.CostNanos / int64(stats.PricedChecks)
	}
	return stats
}

// The observation notice lines (#122), after LadoNoticePrefix.
const (
	ladoNoticeCompletionObserved   = "완료 판정 관찰 %d일 지남 — 판정 %d건, incomplete %d건. Settings › Runs 에서 통계를 보고 강제로 바꿀지 정하세요"
	ladoNoticeCompletionObservedEn = "completion checks observed for %d days — %d judged, %d incomplete. See the stats in Settings › Runs and decide whether to enforce them"
)

// LadoNoticeCompletionObservedIn is the orchestrator line LADO sends once
// per ModeSince when the observe mode has run LadoCompletionObservation:
// the judged and incomplete checks since, and where to decide. It is in
// Korean for ko and in English for any other lang.
func LadoNoticeCompletionObservedIn(lang LadoResponseLanguage, judged, incomplete int) string {
	days := int(LadoCompletionObservation / (24 * time.Hour))
	return ladoNoticeLine(ladoNoticeText(lang, ladoNoticeCompletionObserved, ladoNoticeCompletionObservedEn), days, judged, incomplete)
}
