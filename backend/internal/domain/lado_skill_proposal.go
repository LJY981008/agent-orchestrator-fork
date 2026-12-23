package domain

// LADO fork: skill proposals (issue #237, a follow-up of #236). A periodic run
// groups what LADO already holds for a project (merged tasks by the folders
// their plans changed, the skill notes workers reported, the knowledge notes
// whose sources sit in those folders), sends only the groups above the
// thresholds to an agent, and keeps what survives a critique as a pending
// proposal to make or fix a project skill. Nothing changes until the
// developer approves one: then LADO files an issue in the project's
// repository and requests its plan. This file holds every contract the store,
// the service, the API and the app share. Times are UTC.

import (
	"fmt"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// LadoSkillProposalID identifies a skill proposal.
type LadoSkillProposalID string

// LadoSkillProposalRunID identifies one skill proposal run.
type LadoSkillProposalRunID string

// LadoSkillProposalKind is what a proposal would do to the project's skills.
// The group decides it, not the agent.
type LadoSkillProposalKind string

// The kinds of proposal.
const (
	// LadoSkillProposalCreate makes a new skill for a feature.
	LadoSkillProposalCreate LadoSkillProposalKind = "create"
	// LadoSkillProposalUpdate fixes the wrong items of an existing skill.
	LadoSkillProposalUpdate LadoSkillProposalKind = "update"
)

// Valid reports whether k is create or update.
func (k LadoSkillProposalKind) Valid() bool {
	return k == LadoSkillProposalCreate || k == LadoSkillProposalUpdate
}

// LadoSkillProposalState is where a proposal stands. Only a pending proposal
// is decided; an approved one goes on through its filing state.
type LadoSkillProposalState string

// The states of a proposal.
const (
	LadoSkillProposalPending  LadoSkillProposalState = "pending"
	LadoSkillProposalApproved LadoSkillProposalState = "approved"
	LadoSkillProposalRejected LadoSkillProposalState = "rejected"
	// LadoSkillProposalStale is a proposal whose skill notes changed (one is
	// no longer open) before it was decided, or an interrupted approval whose
	// notes went elsewhere. Its signals do not count as used.
	LadoSkillProposalStale LadoSkillProposalState = "stale"
)

// Valid reports whether s is one of the four states.
func (s LadoSkillProposalState) Valid() bool {
	switch s {
	case LadoSkillProposalPending, LadoSkillProposalApproved, LadoSkillProposalRejected, LadoSkillProposalStale:
		return true
	}
	return false
}

// LadoSkillProposalFilingState is how far an approval got with its issue.
// It is empty until the proposal is approved.
type LadoSkillProposalFilingState string

// The filing states of an approved proposal.
const (
	// LadoSkillProposalFilingNone: not approved yet.
	LadoSkillProposalFilingNone LadoSkillProposalFilingState = ""
	// LadoSkillProposalFiling: the approval is making the issue now.
	LadoSkillProposalFiling LadoSkillProposalFilingState = "filing"
	// LadoSkillProposalFiled: the task and its issue exist.
	LadoSkillProposalFiled LadoSkillProposalFilingState = "filed"
	// LadoSkillProposalUnconfirmed: the task exists but the tracker did not
	// confirm its issue; the task's own recovery links it, and LADO never
	// makes a second issue on its own.
	LadoSkillProposalUnconfirmed LadoSkillProposalFilingState = "unconfirmed"
	// LadoSkillProposalInterrupted: the daemon stopped while filing, or the
	// task of an unconfirmed filing went away. The developer retries or
	// rejects it.
	LadoSkillProposalInterrupted LadoSkillProposalFilingState = "interrupted"
)

// Valid reports whether f is one of the filing states, the empty one among
// them.
func (f LadoSkillProposalFilingState) Valid() bool {
	switch f {
	case LadoSkillProposalFilingNone, LadoSkillProposalFiling, LadoSkillProposalFiled,
		LadoSkillProposalUnconfirmed, LadoSkillProposalInterrupted:
		return true
	}
	return false
}

// LadoSkillProposalRunTrigger is what started a run.
type LadoSkillProposalRunTrigger string

// The triggers of a run.
const (
	LadoSkillProposalRunSchedule LadoSkillProposalRunTrigger = "schedule"
	LadoSkillProposalRunManual   LadoSkillProposalRunTrigger = "manual"
)

// Valid reports whether t is schedule or manual.
func (t LadoSkillProposalRunTrigger) Valid() bool {
	return t == LadoSkillProposalRunSchedule || t == LadoSkillProposalRunManual
}

// LadoSkillProposalRunState is where a run stands.
type LadoSkillProposalRunState string

// The states of a run.
const (
	LadoSkillProposalRunRunning     LadoSkillProposalRunState = "running"
	LadoSkillProposalRunDone        LadoSkillProposalRunState = "done"
	LadoSkillProposalRunNothingToDo LadoSkillProposalRunState = "nothing_to_do"
	LadoSkillProposalRunFailed      LadoSkillProposalRunState = "failed"
)

// Valid reports whether s is one of the four run states.
func (s LadoSkillProposalRunState) Valid() bool {
	switch s {
	case LadoSkillProposalRunRunning, LadoSkillProposalRunDone, LadoSkillProposalRunNothingToDo, LadoSkillProposalRunFailed:
		return true
	}
	return false
}

// Judged reports whether a run in state s counts as a judgment of its
// signals: done or nothing to do. A failed run does not.
func (s LadoSkillProposalRunState) Judged() bool {
	return s == LadoSkillProposalRunDone || s == LadoSkillProposalRunNothingToDo
}

// The reasons a run ended without calling the agent, or with nothing new.
// Any other reason of a failed run is a summary of its error.
const (
	// LadoSkillProposalReasonBelowThreshold: no group reached the thresholds.
	LadoSkillProposalReasonBelowThreshold = "below_threshold"
	// LadoSkillProposalReasonNoNewSignals: a scheduled run found the same
	// signals the last judged run did.
	LadoSkillProposalReasonNoNewSignals = "no_new_signals"
	// LadoSkillProposalReasonAllHeld: every group above the thresholds has a
	// pending proposal, or an approved one whose task is still open.
	LadoSkillProposalReasonAllHeld = "all_held"
	// LadoSkillProposalReasonAgentUnsupported: the plan stage's agent is
	// neither claude-code nor codex.
	LadoSkillProposalReasonAgentUnsupported = "agent_unsupported"
	// LadoSkillProposalReasonInterrupted: the daemon stopped while the run
	// was running.
	LadoSkillProposalReasonInterrupted = "interrupted"
)

// LadoSkillSignalKind is what one signal of a group is.
type LadoSkillSignalKind string

// The kinds of signal.
const (
	// LadoSkillSignalTask is a merged task; Ref is its task id.
	LadoSkillSignalTask LadoSkillSignalKind = "task"
	// LadoSkillSignalNote is a skill note (#236); Ref is its id in decimal.
	LadoSkillSignalNote LadoSkillSignalKind = "note"
	// LadoSkillSignalKnowledge is a knowledge note; Ref is its slug.
	LadoSkillSignalKnowledge LadoSkillSignalKind = "knowledge"
)

// Valid reports whether k is task, note or knowledge.
func (k LadoSkillSignalKind) Valid() bool {
	switch k {
	case LadoSkillSignalTask, LadoSkillSignalNote, LadoSkillSignalKnowledge:
		return true
	}
	return false
}

// LadoSkillSignal is one signal of a group: a merged task, a skill note or a
// knowledge note. Only its reference and title are kept, never a note's body.
type LadoSkillSignal struct {
	Kind LadoSkillSignalKind `json:"kind"`
	// Ref is the task id, the skill note id in decimal, or the knowledge slug.
	Ref   string `json:"ref"`
	Title string `json:"title,omitempty"`
}

// Key is the signal as the agent cites it: "<kind>:<ref>", such as "note:12".
func (s LadoSkillSignal) Key() string {
	return string(s.Kind) + ":" + s.Ref
}

// The ranges and defaults of the settings.
const (
	LadoSkillProposalWindowDaysMin    = 30
	LadoSkillProposalWindowDaysMax    = 180
	LadoSkillProposalWindowDaysDef    = 90
	LadoSkillProposalMinTasksMin      = 3
	LadoSkillProposalMinTasksMax      = 20
	LadoSkillProposalMinTasksDef      = 4
	LadoSkillProposalMinReportsMin    = 2
	LadoSkillProposalMinReportsMax    = 20
	LadoSkillProposalMinReportsDef    = 3
	LadoSkillProposalMinNotesMin      = 1
	LadoSkillProposalMinNotesMax      = 20
	LadoSkillProposalMinNotesDef      = 3
	LadoSkillProposalMaxProposalsMin  = 1
	LadoSkillProposalMaxProposalsMax  = 5
	LadoSkillProposalMaxProposalsDef  = 2
	LadoSkillProposalIntervalHoursMin = 6
	LadoSkillProposalIntervalHoursMax = 720
	LadoSkillProposalIntervalHoursDef = 24
	LadoSkillProposalMaxRunsPerDayMin = 1
	LadoSkillProposalMaxRunsPerDayMax = 6
	LadoSkillProposalMaxRunsPerDayDef = 2
	LadoSkillProposalMaxInputKiBMin   = 16
	LadoSkillProposalMaxInputKiBMax   = 256
	LadoSkillProposalMaxInputKiBDef   = 64
)

// The fixed limits of runs, proposals and the view.
const (
	// LadoSkillProposalCallsPerRun is the most agent calls of one run: one
	// draft and one critique.
	LadoSkillProposalCallsPerRun = 2
	// LadoSkillProposalExecutionMax is the most merged task records one run
	// reads (the newest); a run that had more is truncated.
	LadoSkillProposalExecutionMax = 500
	// LadoSkillProposalNotesPerGroup is the most skill notes of one group,
	// the newest.
	LadoSkillProposalNotesPerGroup = 50
	// LadoSkillProposalViewProposals is the most proposals the view holds.
	LadoSkillProposalViewProposals = 50
	// LadoSkillProposalViewRuns is the most runs the view holds.
	LadoSkillProposalViewRuns = 10
	// LadoSkillProposalPlanAttemptsMax is how many times LADO requests the
	// plan of an approved proposal's task before it shows the error.
	LadoSkillProposalPlanAttemptsMax = 6
	// The text limits of a proposal, in characters.
	LadoSkillProposalTitleMax       = 120
	LadoSkillProposalReasonMax      = 600
	LadoSkillProposalOutlineMax     = 12
	LadoSkillProposalOutlineItemMax = 300
	// LadoSkillProposalRejectReasonMax is the most characters of a reject
	// reason.
	LadoSkillProposalRejectReasonMax = 500
)

// The prefixes of a proposal's TargetKey: "update:<skill>",
// "create:<first folder>" and "create-name:<name>". A workspace proposal's
// key starts with "repo:<folder>:" before them (#239).
const (
	LadoSkillProposalTargetUpdate     = "update:"
	LadoSkillProposalTargetCreate     = "create:"
	LadoSkillProposalTargetCreateName = "create-name:"
	LadoSkillProposalTargetRepo       = "repo:"
)

// LadoSkillProposalRepoTarget is a proposal's TargetKey for the repository
// repo (#239): key as it is for a single-repository project (repo ""), and
// "repo:<repo>:<key>" for a workspace child.
func LadoSkillProposalRepoTarget(repo, key string) string {
	if repo == "" {
		return key
	}
	return LadoSkillProposalTargetRepo + repo + ":" + key
}

// LadoSkillProposalSettings are one project's settings of skill proposal
// runs. A project without a stored row has the defaults: off.
type LadoSkillProposalSettings struct {
	ProjectID ProjectID
	// Enabled governs the scheduled runs only; a run by hand works either way.
	Enabled bool
	// WindowDays is how many days back a run reads merged tasks and notes.
	WindowDays int
	// MinTasks is the fewest merged tasks of a folder group.
	MinTasks int
	// MinReports is the fewest open update notes of one skill, and the fewest
	// tasks that report the same candidate name.
	MinReports int
	// MinNotes is the fewest knowledge notes of a folder group that has no
	// candidate note.
	MinNotes int
	// MaxProposals is the most new proposals of one run.
	MaxProposals int
	// IntervalHours is the time between two scheduled runs of the project.
	IntervalHours int
	// MaxRunsPerDay is the most runs in 24 hours that called the agent,
	// scheduled and by hand together.
	MaxRunsPerDay int
	// MaxInputKiB is the most signals one run hands the agent, in KiB.
	MaxInputKiB int
	// UpdatedAt is when the settings were last saved; zero for the defaults.
	UpdatedAt time.Time
}

// DefaultLadoSkillProposalSettings are the settings of project without a
// stored row: off, with the default thresholds and limits.
func DefaultLadoSkillProposalSettings(project ProjectID) LadoSkillProposalSettings {
	return LadoSkillProposalSettings{
		ProjectID:     project,
		WindowDays:    LadoSkillProposalWindowDaysDef,
		MinTasks:      LadoSkillProposalMinTasksDef,
		MinReports:    LadoSkillProposalMinReportsDef,
		MinNotes:      LadoSkillProposalMinNotesDef,
		MaxProposals:  LadoSkillProposalMaxProposalsDef,
		IntervalHours: LadoSkillProposalIntervalHoursDef,
		MaxRunsPerDay: LadoSkillProposalMaxRunsPerDayDef,
		MaxInputKiB:   LadoSkillProposalMaxInputKiBDef,
	}
}

// Validate refuses settings without a project, or with a value out of range,
// with ErrLadoSkillProposalSettings. The message names the field.
func (s LadoSkillProposalSettings) Validate() error {
	if strings.TrimSpace(string(s.ProjectID)) == "" {
		return errors.Errorf("%w: projectId is required", ErrLadoSkillProposalSettings)
	}
	for _, field := range []struct {
		name          string
		value, lo, hi int
	}{
		{"windowDays", s.WindowDays, LadoSkillProposalWindowDaysMin, LadoSkillProposalWindowDaysMax},
		{"minTasks", s.MinTasks, LadoSkillProposalMinTasksMin, LadoSkillProposalMinTasksMax},
		{"minReports", s.MinReports, LadoSkillProposalMinReportsMin, LadoSkillProposalMinReportsMax},
		{"minNotes", s.MinNotes, LadoSkillProposalMinNotesMin, LadoSkillProposalMinNotesMax},
		{"maxProposals", s.MaxProposals, LadoSkillProposalMaxProposalsMin, LadoSkillProposalMaxProposalsMax},
		{"intervalHours", s.IntervalHours, LadoSkillProposalIntervalHoursMin, LadoSkillProposalIntervalHoursMax},
		{"maxRunsPerDay", s.MaxRunsPerDay, LadoSkillProposalMaxRunsPerDayMin, LadoSkillProposalMaxRunsPerDayMax},
		{"maxInputKiB", s.MaxInputKiB, LadoSkillProposalMaxInputKiBMin, LadoSkillProposalMaxInputKiBMax},
	} {
		if field.value < field.lo || field.value > field.hi {
			return errors.Errorf("%w: %s must be %d to %d, got %d", ErrLadoSkillProposalSettings,
				field.name, field.lo, field.hi, field.value)
		}
	}
	return nil
}

// LadoSkillProposal is one proposal to make or fix a project skill.
type LadoSkillProposal struct {
	ID        LadoSkillProposalID
	ProjectID ProjectID
	RunID     LadoSkillProposalRunID
	Kind      LadoSkillProposalKind
	State     LadoSkillProposalState
	// TargetKey names what the proposal is about, so later runs hold a
	// target with a pending proposal: "update:<skill>", "create:<first
	// folder>" or "create-name:<name>", after "repo:<folder>:" in a
	// workspace (LadoSkillProposalRepoTarget).
	TargetKey string
	// Repo is the repository the proposal's issue goes to (#239): "" for a
	// single-repository project, otherwise a workspace child's folder
	// (WorkspaceRepoRecord.RelativePath). A workspace proposal never targets
	// the root folder.
	Repo string
	// OtherRepos are the other workspace children the feature spans, sorted;
	// empty for a single-repository project. Their skills only point at the
	// proposal's skill in Repo.
	OtherRepos []string
	// Skill is the skill to fix (update) or the name of the new one (create).
	Skill   string
	Title   string
	Feature string
	Reason  string
	// Outline is what the skill should hold; for update, the items to fix.
	Outline []string
	// Folders are the group's folders, relative to the repository root, or
	// in a workspace to the root folder, with the child's folder in front;
	// empty for an update or a name group.
	Folders []string
	// Evidence are the signals the agent cited.
	Evidence []LadoSkillSignal
	// Signals are every signal of the group. An approval assigns every note
	// among them to the task, and a later run does not count them again for
	// the same target once the proposal is approved or rejected.
	Signals      []LadoSkillSignal
	RejectReason string
	FilingState  LadoSkillProposalFilingState
	// TaskID is the task an approval made; empty without one.
	TaskID LadoTaskID
	// IssueRef is the issue of that task, once the tracker confirmed it.
	IssueRef string
	// PlanRequestedAt is when LADO requested the task's plan; zero before.
	PlanRequestedAt time.Time
	// PlanAttempts counts the plan requests LADO made, failed ones among them.
	PlanAttempts int
	// PlanError is the last plan request's error; empty when it worked.
	PlanError string
	CreatedAt time.Time
	// DecidedAt and DecidedBy are zero and empty while the proposal is
	// pending.
	DecidedAt time.Time
	DecidedBy string
}

// LadoSkillProposalRun is one run over a project's signals.
type LadoSkillProposalRun struct {
	ID        LadoSkillProposalRunID
	ProjectID ProjectID
	Trigger   LadoSkillProposalRunTrigger
	State     LadoSkillProposalRunState
	// Reason is one of the LadoSkillProposalReason values, or a summary of a
	// failed run's error; empty for a run that made proposals.
	Reason string
	// SignalsSHA256 is the hash of the groups above the thresholds: their
	// targets and signal references.
	SignalsSHA256 string
	// Truncated reports that the project had more than
	// LadoSkillProposalExecutionMax merged task records in the window and the
	// run read only the newest.
	Truncated bool
	// Groups is how many groups reached the thresholds.
	Groups int
	// Calls is how many agent calls the run made.
	Calls int
	// Proposed is how many proposals the run stored.
	Proposed  int
	StartedAt time.Time
	// FinishedAt is zero while the run is running.
	FinishedAt time.Time
}

// LadoSkillProposalDecision moves a proposal from one state and filing state
// to another, only when it is still in the first (a compare-and-swap).
type LadoSkillProposalDecision struct {
	ID         LadoSkillProposalID
	From       LadoSkillProposalState
	FromFiling LadoSkillProposalFilingState
	To         LadoSkillProposalState
	Filing     LadoSkillProposalFilingState
	Actor      string
	// Reason is a reject reason; empty otherwise.
	Reason string
	At     time.Time
}

// LadoSkillProposalsView is what a project's skill proposal card shows.
type LadoSkillProposalsView struct {
	// Supported is false for a project whose skills LADO cannot list (a
	// workspace with several repositories, a scratch or archived project).
	Supported bool
	Settings  LadoSkillProposalSettings
	// Proposals are the pending ones first, then the latest decided, at most
	// LadoSkillProposalViewProposals.
	Proposals []LadoSkillProposal
	// Runs are the latest runs, at most LadoSkillProposalViewRuns.
	Runs []LadoSkillProposalRun
}

// The API error codes of skill proposals. LADO_SKILL_UPKEEP_OPEN, for an open
// upkeep task, is the skill note routes' code (#236).
const (
	LadoSkillProposalSettingsInvalidCode = "LADO_SKILL_PROPOSAL_SETTINGS_INVALID"
	LadoSkillProposalNotFoundCode        = "LADO_SKILL_PROPOSAL_NOT_FOUND"
	LadoSkillProposalDecidedCode         = "LADO_SKILL_PROPOSAL_DECIDED"
	LadoSkillProposalStaleCode           = "LADO_SKILL_PROPOSAL_STALE"
	LadoSkillProposalInterruptedCode     = "LADO_SKILL_PROPOSAL_INTERRUPTED"
	LadoSkillProposalDailyLimitCode      = "LADO_SKILL_PROPOSAL_DAILY_LIMIT"
	LadoSkillProposalUnsupportedCode     = "LADO_SKILL_PROPOSAL_UNSUPPORTED"
	LadoSkillProposalFailedCode          = "LADO_SKILL_PROPOSAL_FAILED"
)

// Errors of skill proposals. Each names the API code the routes write it
// under. An open upkeep task is ErrLadoSkillUpkeepOpen (LADO_SKILL_UPKEEP_OPEN).
var (
	// ErrLadoSkillProposalSettings: a setting is out of range.
	// LADO_SKILL_PROPOSAL_SETTINGS_INVALID (400).
	ErrLadoSkillProposalSettings = errors.New("invalid skill proposal settings")
	// ErrLadoSkillProposalNotFound: the project has no proposal with the id.
	// LADO_SKILL_PROPOSAL_NOT_FOUND (404).
	ErrLadoSkillProposalNotFound = errors.New("skill proposal not found")
	// ErrLadoSkillProposalDecided: the proposal is no longer pending (or, for
	// a retry, no longer interrupted). LADO_SKILL_PROPOSAL_DECIDED (409).
	ErrLadoSkillProposalDecided = errors.New("the skill proposal is already decided")
	// ErrLadoSkillProposalStale: the proposal's skill notes changed, so it
	// was closed. LADO_SKILL_PROPOSAL_STALE (409).
	ErrLadoSkillProposalStale = errors.New("the skill proposal's notes changed")
	// ErrLadoSkillProposalInterrupted: an interrupted approval was approved
	// without retry. LADO_SKILL_PROPOSAL_INTERRUPTED (409).
	ErrLadoSkillProposalInterrupted = errors.New("the skill proposal's approval was interrupted; retry or reject it")
	// ErrLadoSkillProposalDailyLimit: the runs of the last 24 hours that
	// called the agent reached maxRunsPerDay. LADO_SKILL_PROPOSAL_DAILY_LIMIT
	// (409).
	ErrLadoSkillProposalDailyLimit = errors.New("the daily limit of skill proposal runs is reached")
	// ErrLadoSkillProposalUnsupported: LADO cannot list the project's skills.
	// LADO_SKILL_PROPOSAL_UNSUPPORTED (409).
	ErrLadoSkillProposalUnsupported = errors.New("skill proposals are not supported for this project")
)

const (
	ladoNoticeSkillProposed   = "스킬 제안 %d개 — 프로젝트 설정의 스킬 제안에서 승인하거나 거절"
	ladoNoticeSkillProposedEn = "%d skill proposal(s) — approve or reject them in the project's skill proposals"
)

// LadoNoticeSkillProposedIn is the orchestrator line LADO sends once per run
// that stored proposals: how many, then their titles on one line. It is in
// Korean for ko and in English for any other lang, at most
// LadoNoticeMaxRunes.
func LadoNoticeSkillProposedIn(lang LadoResponseLanguage, count int, titles []string) string {
	names := make([]string, 0, len(titles))
	for _, title := range titles {
		if title = strings.Join(strings.Fields(title), " "); title != "" {
			names = append(names, fmt.Sprintf("%q", title))
		}
	}
	format := ladoNoticeText(lang, ladoNoticeSkillProposed, ladoNoticeSkillProposedEn)
	if len(names) == 0 {
		return ladoNoticeLine(format, count)
	}
	return ladoNoticeLine(format+": %s", count, strings.Join(names, ", "))
}
