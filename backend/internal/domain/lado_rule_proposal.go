package domain

// LADO fork: rule change proposals (issue #125, HAR-006 in
// docs/LJY-PRD/HARNESS.md §8). A periodic run reads what LADO already holds
// for a project (human review comments on the PRs it verified, failed
// verification items, plan change notes, corrections in chat), asks an agent
// for drafts that pick a means for each failure case, lets four critiques try
// to refute each, and keeps what survives as a pending proposal. A rule or an
// issue exists only after the developer approves one. This file
// holds every contract the store, the service, the API and the app share.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// LadoRuleProposalID identifies a rule change proposal.
type LadoRuleProposalID string

// LadoRuleProposalRunID identifies one proposal run.
type LadoRuleProposalRunID string

// LadoRuleProposalKind is what a proposal would do to the rules.
type LadoRuleProposalKind string

// The kinds of proposal.
const (
	// LadoRuleProposalAdd creates a new prompt rule.
	LadoRuleProposalAdd LadoRuleProposalKind = "add"
	// LadoRuleProposalRetire archives a user rule that has not been needed
	// for a long time.
	LadoRuleProposalRetire LadoRuleProposalKind = "retire"
	// LadoRuleProposalIssue files an issue to build its means (#278).
	LadoRuleProposalIssue LadoRuleProposalKind = "issue"
)

// LadoRuleProposalState is where a proposal stands. Only a pending proposal
// can be decided; the other states are final.
type LadoRuleProposalState string

// The states of a proposal.
const (
	LadoRuleProposalPending  LadoRuleProposalState = "pending"
	LadoRuleProposalApproved LadoRuleProposalState = "approved"
	LadoRuleProposalRejected LadoRuleProposalState = "rejected"
	// LadoRuleProposalStale is a retire proposal whose target rule changed
	// after it was made.
	LadoRuleProposalStale LadoRuleProposalState = "stale"
	// LadoRuleProposalSuperseded is a proposal a run judged again and
	// replaced or closed, with one of the LadoRuleSuperseded reasons.
	LadoRuleProposalSuperseded LadoRuleProposalState = "superseded"
)

// Valid reports whether s is one of the five states.
func (s LadoRuleProposalState) Valid() bool {
	switch s {
	case LadoRuleProposalPending, LadoRuleProposalApproved, LadoRuleProposalRejected, LadoRuleProposalStale, LadoRuleProposalSuperseded:
		return true
	}
	return false
}

// LadoRuleEvidenceKind is the kind of signal a piece of evidence is.
type LadoRuleEvidenceKind string

// The kinds of evidence.
const (
	// LadoRuleEvidenceReviewComment is the first comment of a human review
	// thread on a PR LADO verified.
	LadoRuleEvidenceReviewComment LadoRuleEvidenceKind = "review_comment"
	// LadoRuleEvidenceVerifyFailure is a failed verification item of such a
	// PR, named by its kind and its check, command or code.
	LadoRuleEvidenceVerifyFailure LadoRuleEvidenceKind = "verify_failure"
	// LadoRuleEvidenceCorrection is a message the developer wrote in a chat
	// of the project, signal key LadoRuleCorrectionSignalKey.
	LadoRuleEvidenceCorrection LadoRuleEvidenceKind = "correction"
)

// LadoRuleCritiqueLens is the question one critique asks of every candidate.
type LadoRuleCritiqueLens string

// The four critique lenses. A candidate survives only when all four hold.
const (
	// LadoRuleLensPrevents asks whether the rule would have stopped the
	// mistakes it cites.
	LadoRuleLensPrevents LadoRuleCritiqueLens = "prevents"
	// LadoRuleLensFalsePositive asks whether the rule would flag ordinary
	// changes or constrain them for nothing.
	LadoRuleLensFalsePositive LadoRuleCritiqueLens = "false_positive"
	// LadoRuleLensCheckable asks whether a diff shows that the rule was kept,
	// and whether it repeats an existing rule or a rejected proposal.
	LadoRuleLensCheckable LadoRuleCritiqueLens = "checkable"
	// LadoRuleLensStrongest asks whether a stronger means could stop the
	// cited case (#278).
	LadoRuleLensStrongest LadoRuleCritiqueLens = "strongest"
)

// LadoRuleCritiqueLenses are the lenses in the order the critiques run.
func LadoRuleCritiqueLenses() []LadoRuleCritiqueLens {
	return []LadoRuleCritiqueLens{LadoRuleLensStrongest, LadoRuleLensPrevents, LadoRuleLensFalsePositive, LadoRuleLensCheckable}
}

// LadoRuleCritiqueVerdict is what one critique decided about a candidate.
type LadoRuleCritiqueVerdict string

// The verdicts. A missing verdict counts as a refutation.
const (
	LadoRuleVerdictHold   LadoRuleCritiqueVerdict = "hold"
	LadoRuleVerdictRefute LadoRuleCritiqueVerdict = "refute"
)

// LadoRuleProposalRunTrigger is what started a run.
type LadoRuleProposalRunTrigger string

// The triggers of a run.
const (
	LadoRuleRunSchedule LadoRuleProposalRunTrigger = "schedule"
	LadoRuleRunManual   LadoRuleProposalRunTrigger = "manual"
)

// LadoRuleProposalRunState is where a run stands.
type LadoRuleProposalRunState string

// The states of a run. done and nothing_to_do are the judged states: their
// SignalsSHA256 is what a scheduled run compares its signals with.
const (
	LadoRuleRunRunning     LadoRuleProposalRunState = "running"
	LadoRuleRunDone        LadoRuleProposalRunState = "done"
	LadoRuleRunNothingToDo LadoRuleProposalRunState = "nothing_to_do"
	LadoRuleRunFailed      LadoRuleProposalRunState = "failed"
)

// Judged reports whether the run finished with a judgement of its signals.
func (s LadoRuleProposalRunState) Judged() bool {
	return s == LadoRuleRunDone || s == LadoRuleRunNothingToDo
}

// The reasons a run stores with its state.
const (
	// LadoRuleRunReasonTooFewPRs: no inline review comment, and no failure of
	// one (verifyKind, verifyName), appears in two different tasks.
	LadoRuleRunReasonTooFewPRs = "too_few_prs"
	// LadoRuleRunReasonNoNewSignals: a scheduled run found the same signals
	// as the project's last judged run.
	LadoRuleRunReasonNoNewSignals = "no_new_signals"
	// LadoRuleRunReasonAgentUnsupported: the plan stage's agent is neither
	// Claude Code nor Codex.
	LadoRuleRunReasonAgentUnsupported = "agent_unsupported"
	// LadoRuleRunReasonInterrupted: the daemon stopped while the run was
	// running.
	LadoRuleRunReasonInterrupted = "interrupted"
)

// The reasons a candidate is refused outside the critiques, as stored in
// LadoRuleRefutedCandidate.Reason with an empty lens.
const (
	// LadoRuleRefusedDuplicateKey: a pending or rejected proposal, or an
	// approved one whose rule is still active, holds the key.
	LadoRuleRefusedDuplicateKey = "duplicate_key"
	// LadoRuleRefusedNoSignals: the candidate cites no signal.
	LadoRuleRefusedNoSignals = "no_signals"
	// LadoRuleRefusedUnknownSignal: the candidate cites a signal that is not
	// in the run's work list.
	LadoRuleRefusedUnknownSignal = "unknown_signal"
	// LadoRuleRefusedTooFewTasks: no kind of the cited evidence comes from
	// two different tasks.
	LadoRuleRefusedTooFewTasks = "too_few_tasks"
	// LadoRuleRefusedInvalidText: the key, name, category or instruction is
	// empty or too long.
	LadoRuleRefusedInvalidText = "invalid_text"
	// LadoRuleRefusedOverLimit: the run already has maxCandidates candidates.
	LadoRuleRefusedOverLimit = "over_limit"
)

// Limits of a proposal's texts, in characters.
const (
	// LadoRuleProposalKeyMax bounds a normalized add key;
	// LadoRuleProposalStoredKeyMax any stored key, a retire key included.
	LadoRuleProposalKeyMax         = 64
	LadoRuleProposalStoredKeyMax   = 200
	LadoRuleProposalNameMax        = 120
	LadoRuleProposalCategoryMax    = 40
	LadoRuleProposalInstructionMax = 2000
	LadoRuleEvidenceExcerptMax     = 600
	LadoRuleCritiqueReasonMax      = 600
	LadoRuleDecisionReasonMax      = 500
	// LadoRuleProposalSummaryMax is how much of an earlier proposal's
	// instruction a draft prompt quotes.
	LadoRuleProposalSummaryMax = 300
)

// Limits of a run.
const (
	// LadoRuleProposalCallsPerRun is the most agent calls of one run: one
	// draft and one critique per lens.
	LadoRuleProposalCallsPerRun = 5
	// LadoRuleProposalCallTimeout bounds each call.
	LadoRuleProposalCallTimeout = 10 * time.Minute
	// LadoRuleProposalListMax is the most proposals or runs a list returns.
	LadoRuleProposalListMax = 200
	// LadoRuleMinTasks is how many different tasks one kind of evidence must
	// come from.
	LadoRuleMinTasks = 2
)

// LadoAuditSubjectRuleProposal is the audit subject kind of a proposal.
const LadoAuditSubjectRuleProposal = "rule_proposal"

// The audit actions of a proposal.
const (
	LadoAuditRuleProposalCreated  = "rule_proposal.created"
	LadoAuditRuleProposalApproved = "rule_proposal.approved"
	LadoAuditRuleProposalRejected = "rule_proposal.rejected"
	LadoAuditRuleProposalStale    = "rule_proposal.stale"
	// LadoAuditRuleProposalSuperseded: a run judged the proposal again.
	LadoAuditRuleProposalSuperseded = "rule_proposal.superseded"
	// LadoAuditRuleProposalReopened: an approval whose issue was not made
	// went back to pending.
	LadoAuditRuleProposalReopened = "rule_proposal.reopened"
	// LadoAuditRuleProposalClosed: the task of an issue proposal ended.
	LadoAuditRuleProposalClosed = "rule_proposal.closed"
)

// The API error codes of proposals.
const (
	LadoRuleProposalNotFoundCode        = "LADO_RULE_PROPOSAL_NOT_FOUND"
	LadoRuleProposalDecidedCode         = "LADO_RULE_PROPOSAL_DECIDED"
	LadoRuleProposalStaleCode           = "LADO_RULE_PROPOSAL_STALE"
	LadoRuleProposalInvalidCode         = "LADO_RULE_PROPOSAL_INVALID"
	LadoRuleProposalLimitCode           = "LADO_RULE_PROPOSAL_LIMIT"
	LadoRuleProposalSettingsInvalidCode = "LADO_RULE_PROPOSAL_SETTINGS_INVALID"
)

// Errors of proposals. Each names the API code a service reports it under.
var (
	// ErrLadoRuleProposalNotFound: no proposal has the id.
	// LADO_RULE_PROPOSAL_NOT_FOUND.
	ErrLadoRuleProposalNotFound = errors.New("rule proposal not found")
	// ErrLadoRuleProposalDecided: the proposal is no longer pending.
	// LADO_RULE_PROPOSAL_DECIDED.
	ErrLadoRuleProposalDecided = errors.New("the rule proposal is already decided")
	// ErrLadoRuleProposalStale: the target rule of a retire proposal changed.
	// LADO_RULE_PROPOSAL_STALE.
	ErrLadoRuleProposalStale = errors.New("the rule proposal's target rule changed")
	// ErrLadoRuleProposalInvalid: a proposal, candidate or decision is not
	// well formed. LADO_RULE_PROPOSAL_INVALID.
	ErrLadoRuleProposalInvalid = errors.New("invalid rule proposal")
	// ErrLadoRuleProposalLimit: the runs of the last 24 hours reached
	// maxRunsPerDay. LADO_RULE_PROPOSAL_LIMIT.
	ErrLadoRuleProposalLimit = errors.New("the daily limit of rule proposal runs is reached")
	// ErrLadoRuleProposalSettingsInvalid: a setting is out of range.
	// LADO_RULE_PROPOSAL_SETTINGS_INVALID.
	ErrLadoRuleProposalSettingsInvalid = errors.New("invalid rule proposal settings")
	// ErrLadoRuleProposalDuplicateKey: a pending or rejected proposal of the
	// project, or an approved issue proposal whose task has not ended, holds
	// the key already.
	ErrLadoRuleProposalDuplicateKey = errors.New("a rule proposal with this key exists")
)

// LadoRuleProposal is one rule change proposal (HARNESS.md §8 write contract
// 3, RuleChangeProposal).
type LadoRuleProposal struct {
	ID LadoRuleProposalID `json:"id"`
	// ProjectID is the project the evidence came from; empty for a retire
	// proposal, which is global.
	ProjectID ProjectID             `json:"projectId"`
	Kind      LadoRuleProposalKind  `json:"kind"`
	State     LadoRuleProposalState `json:"state"`
	// Key names the rule a proposal is about, so a later run can tell a
	// proposal it repeats: a NormalizeLadoRuleProposalKey value for add, and
	// LadoRuleRetireKey for retire.
	Key string `json:"key"`
	// Scope is project (ScopeID the project) or global (ScopeID empty). The
	// developer may change it when approving.
	Scope       LadoRuleScope   `json:"scope"`
	ScopeID     string          `json:"scopeId"`
	Name        string          `json:"name"`
	Category    string          `json:"category"`
	Instruction string          `json:"instruction"`
	Enforcement LadoEnforcement `json:"enforcement"`
	// TargetRuleID and TargetVersion are the rule a retire proposal archives
	// and the version it was made from.
	TargetRuleID  LadoRuleID         `json:"targetRuleId,omitempty"`
	TargetVersion int                `json:"targetVersion,omitempty"`
	Evidence      []LadoRuleEvidence `json:"evidence"`
	Critiques     []LadoRuleCritique `json:"critiques"`
	RelatedRules  []LadoRuleID       `json:"relatedRules"`
	// RunID is the run that made the proposal; empty for a retire proposal.
	RunID     LadoRuleProposalRunID `json:"runId,omitempty"`
	CreatedAt time.Time             `json:"createdAt"`
	// DecidedAt, DecidedActor and DecisionReason are set when the proposal
	// left pending.
	DecidedAt      *time.Time `json:"decidedAt,omitempty"`
	DecidedActor   string     `json:"decidedActor,omitempty"`
	DecisionReason string     `json:"decisionReason,omitempty"`
	// RuleID is the rule an approval created or archived.
	RuleID LadoRuleID `json:"ruleId,omitempty"`
	// Role is the role the case is about; empty before #278.
	Role string `json:"role,omitempty"`
	// Case, Means, Change, Check and RuledOut are the failure case and how
	// to stop it (lado_rule_case.go). An empty Means is a proposal made
	// before #278.
	Case     LadoRuleFailureCase `json:"case"`
	Means    LadoRuleMeans       `json:"means,omitempty"`
	Change   string              `json:"change,omitempty"`
	Check    LadoRuleCheck       `json:"check"`
	RuledOut []LadoRuleRuledOut  `json:"ruledOut"`
	// FilingState, TaskID, IssueRef, PlanRequestedAt, PlanAttempts and
	// PlanError are an approved issue proposal's issue and plan request, as
	// for a skill proposal.
	FilingState     string     `json:"filingState,omitempty"`
	TaskID          LadoTaskID `json:"taskId,omitempty"`
	IssueRef        string     `json:"issueRef,omitempty"`
	PlanRequestedAt *time.Time `json:"planRequestedAt,omitempty"`
	PlanAttempts    int        `json:"planAttempts,omitempty"`
	PlanError       string     `json:"planError,omitempty"`
	// ClosedAt is when the task of an approved issue proposal ended; until
	// then the proposal holds its key.
	ClosedAt *time.Time `json:"closedAt,omitempty"`
	// RejudgeAttempts counts the runs that judged the proposal again and got
	// no answer about it.
	RejudgeAttempts int `json:"rejudgeAttempts,omitempty"`
}

// NeedsRejudge reports whether a run must judge the proposal again: a
// pending add proposal made before #278, without a means.
func (p LadoRuleProposal) NeedsRejudge() bool {
	return p.State == LadoRuleProposalPending && p.Kind == LadoRuleProposalAdd && p.Means == ""
}

// HoldsKey reports whether the proposal keeps its key from a new proposal of
// the project: pending or rejected, or an approved issue proposal whose task
// has not ended.
func (p LadoRuleProposal) HoldsKey() bool {
	switch p.State {
	case LadoRuleProposalPending, LadoRuleProposalRejected:
		return true
	case LadoRuleProposalApproved:
		return p.Kind == LadoRuleProposalIssue && p.ClosedAt == nil
	}
	return false
}

// Validate refuses a proposal the store cannot keep: an unknown kind, state,
// scope, role, means or filing state, an enforcement other than prompt (none
// for an issue proposal), an empty key or name, texts over their limits, an
// add proposal without a project or instruction, an add proposal with a
// means other than an instruction for workers, an issue proposal without a
// project or means, a retire proposal without a target, a filing state or
// close time outside an issue proposal, a close time before approval, or a
// project scope without its project.
func (p LadoRuleProposal) Validate() error {
	invalid := func(format string, args ...any) error {
		return errors.Errorf("%w: "+format, append([]any{ErrLadoRuleProposalInvalid}, args...)...)
	}
	wantEnforcement := LadoEnforcementPrompt
	if p.Kind == LadoRuleProposalIssue {
		wantEnforcement = ""
	}
	switch {
	case p.Kind != LadoRuleProposalAdd && p.Kind != LadoRuleProposalRetire && p.Kind != LadoRuleProposalIssue:
		return invalid("unknown kind %q", p.Kind)
	case !p.State.Valid():
		return invalid("unknown state %q", p.State)
	case p.Key == "" || utf8.RuneCountInString(p.Key) > LadoRuleProposalStoredKeyMax:
		return invalid("key %q is empty or too long", p.Key)
	case p.Enforcement != wantEnforcement:
		return invalid("enforcement %q is not %q", p.Enforcement, wantEnforcement)
	case p.Role != "" && !ValidLadoRuleRole(p.Role):
		return invalid("unknown role %q", p.Role)
	case p.Means != "" && !p.Means.Valid():
		return invalid("unknown means %q", p.Means)
	case !ValidLadoRuleFilingState(p.FilingState):
		return invalid("unknown filing state %q", p.FilingState)
	case p.Kind != LadoRuleProposalIssue && (p.FilingState != "" || p.ClosedAt != nil):
		return invalid("only an issue proposal has a filing state or a close time")
	case p.ClosedAt != nil && p.State != LadoRuleProposalApproved:
		return invalid("only an approved proposal is closed")
	case p.PlanAttempts < 0 || p.RejudgeAttempts < 0:
		return invalid("a count is negative")
	case strings.TrimSpace(p.Name) == "" || utf8.RuneCountInString(p.Name) > LadoRuleProposalNameMax:
		return invalid("name is empty or longer than %d characters", LadoRuleProposalNameMax)
	case utf8.RuneCountInString(p.Category) > LadoRuleProposalCategoryMax:
		return invalid("category is longer than %d characters", LadoRuleProposalCategoryMax)
	case utf8.RuneCountInString(p.Instruction) > LadoRuleProposalInstructionMax:
		return invalid("instruction is longer than %d characters", LadoRuleProposalInstructionMax)
	}
	switch p.Scope {
	case LadoScopeGlobal:
		if p.ScopeID != "" {
			return invalid("a global scope has no scope id")
		}
	case LadoScopeProject:
		if p.ScopeID == "" {
			return invalid("a project scope needs its project")
		}
	default:
		return invalid("scope %q is neither project nor global", p.Scope)
	}
	switch p.Kind {
	case LadoRuleProposalAdd:
		if p.ProjectID == "" || strings.TrimSpace(p.Instruction) == "" {
			return invalid("an add proposal needs its project and an instruction")
		}
		if p.Means != "" && (p.Means != LadoRuleMeansInstruction || p.Role != LadoRuleRoleWorker) {
			return invalid("an add proposal is an instruction for workers, not %s for %q", p.Means, p.Role)
		}
	case LadoRuleProposalIssue:
		if p.ProjectID == "" || p.Means == "" {
			return invalid("an issue proposal needs its project and a means")
		}
		if p.Means == LadoRuleMeansInstruction && p.Role == LadoRuleRoleWorker {
			return invalid("an instruction for workers is an add proposal")
		}
	case LadoRuleProposalRetire:
		if p.TargetRuleID == "" || p.TargetVersion < 1 {
			return invalid("a retire proposal needs its target rule and version")
		}
	}
	return nil
}

// LadoRuleEvidence is one signal a proposal cites. A run's work list is made
// of the same values, one per signal.
type LadoRuleEvidence struct {
	Kind LadoRuleEvidenceKind `json:"kind"`
	// SignalKey is LadoRuleReviewSignalKey or LadoRuleVerifySignalKey.
	SignalKey string     `json:"signalKey"`
	TaskID    LadoTaskID `json:"taskId"`
	PRURL     string     `json:"prUrl"`
	// URL links the review comment; empty for a verification failure.
	URL string `json:"url,omitempty"`
	// File and Line are where an inline review comment sits.
	File string `json:"file,omitempty"`
	Line int    `json:"line,omitempty"`
	// VerifyKind and VerifyName are a failure's verification item kind and
	// its check, command or code.
	VerifyKind LadoVerifyKind `json:"verifyKind,omitempty"`
	VerifyName string         `json:"verifyName,omitempty"`
	// Excerpt is the comment or failure text, at most
	// LadoRuleEvidenceExcerptMax characters.
	Excerpt string `json:"excerpt"`
	// OccurredAt is when a correction was written; nil for other kinds.
	OccurredAt *time.Time `json:"occurredAt,omitempty"`
}

// Inline reports whether the evidence is a review comment on a file.
func (e LadoRuleEvidence) Inline() bool {
	return e.Kind == LadoRuleEvidenceReviewComment && e.File != ""
}

// LadoRuleCritique is one critique's verdict on a proposal.
type LadoRuleCritique struct {
	Lens    LadoRuleCritiqueLens    `json:"lens"`
	Verdict LadoRuleCritiqueVerdict `json:"verdict"`
	Reason  string                  `json:"reason"`
}

// LadoRuleRefutedCandidate is a candidate a run dropped, with the lens that
// refuted it, or an empty lens and one of the LadoRuleRefused reasons.
type LadoRuleRefutedCandidate struct {
	Key    string               `json:"key"`
	Name   string               `json:"name"`
	Lens   LadoRuleCritiqueLens `json:"lens,omitempty"`
	Reason string               `json:"reason"`
}

// LadoRuleProposalRun is one run over one project's signals.
type LadoRuleProposalRun struct {
	ID        LadoRuleProposalRunID      `json:"id"`
	ProjectID ProjectID                  `json:"projectId"`
	Trigger   LadoRuleProposalRunTrigger `json:"trigger"`
	State     LadoRuleProposalRunState   `json:"state"`
	// Reason is one of the LadoRuleRunReason values, or empty.
	Reason string `json:"reason,omitempty"`
	// Calls counts the agent calls, at most LadoRuleProposalCallsPerRun.
	Calls int `json:"calls"`
	// Signals counts the signals left once those an earlier proposal cites
	// are taken out, and SignalsSHA256 is LadoRuleSignalsSHA256 of their keys.
	Signals       int    `json:"signals"`
	SignalsSHA256 string `json:"signalsSha256,omitempty"`
	// PRs counts the PRs read, Candidates the drafts, and Proposed the
	// proposals stored.
	PRs        int                        `json:"prs"`
	Candidates int                        `json:"candidates"`
	Proposed   int                        `json:"proposed"`
	Refuted    []LadoRuleRefutedCandidate `json:"refuted"`
	// SkippedSignals counts the signals left out of the agent's input for
	// its size; Rejudged the proposals the run judged again.
	SkippedSignals int `json:"skippedSignals"`
	Rejudged       int `json:"rejudged"`
	// Corrections counts the corrections read; nil when the run read no
	// chats.
	Corrections *int `json:"corrections,omitempty"`
	// Error is the message of a failed run.
	Error      string     `json:"error,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

// The ranges and defaults of the settings.
const (
	LadoRuleProposalIntervalHoursMin   = 24
	LadoRuleProposalIntervalHoursMax   = 720
	LadoRuleProposalIntervalHoursDef   = 168
	LadoRuleProposalWindowDaysMin      = 7
	LadoRuleProposalWindowDaysMax      = 180
	LadoRuleProposalWindowDaysDef      = 60
	LadoRuleProposalMaxCandidatesMin   = 1
	LadoRuleProposalMaxCandidatesMax   = 10
	LadoRuleProposalMaxCandidatesDef   = 3
	LadoRuleProposalMaxInputKiBMin     = 8
	LadoRuleProposalMaxInputKiBMax     = 128
	LadoRuleProposalMaxInputKiBDef     = 48
	LadoRuleProposalMaxRunsPerDayMin   = 1
	LadoRuleProposalMaxRunsPerDayMax   = 50
	LadoRuleProposalMaxRunsPerDayDef   = 5
	LadoRuleProposalRetireAfterDaysMin = 30
	LadoRuleProposalRetireAfterDaysMax = 365
	LadoRuleProposalRetireAfterDaysDef = 120
)

// LadoRuleProposalSettings are the daemon-wide settings of proposal runs.
type LadoRuleProposalSettings struct {
	// Enabled governs the scheduled runs only; a run by hand works either way.
	Enabled         bool `json:"enabled"`
	IntervalHours   int  `json:"intervalHours"`
	WindowDays      int  `json:"windowDays"`
	MaxCandidates   int  `json:"maxCandidates"`
	MaxInputKiB     int  `json:"maxInputKiB"`
	MaxRunsPerDay   int  `json:"maxRunsPerDay"`
	RetireAfterDays int  `json:"retireAfterDays"`
	// EnabledAt is when the runs were first turned on; a rule is not a retire
	// candidate before RetireAfterDays have passed since.
	EnabledAt *time.Time `json:"enabledAt,omitempty"`
}

// DefaultLadoRuleProposalSettings are the settings without a stored row: off.
func DefaultLadoRuleProposalSettings() LadoRuleProposalSettings {
	return LadoRuleProposalSettings{
		IntervalHours:   LadoRuleProposalIntervalHoursDef,
		WindowDays:      LadoRuleProposalWindowDaysDef,
		MaxCandidates:   LadoRuleProposalMaxCandidatesDef,
		MaxInputKiB:     LadoRuleProposalMaxInputKiBDef,
		MaxRunsPerDay:   LadoRuleProposalMaxRunsPerDayDef,
		RetireAfterDays: LadoRuleProposalRetireAfterDaysDef,
	}
}

// UnmarshalJSON reads settings, giving a missing field its default.
func (s *LadoRuleProposalSettings) UnmarshalJSON(data []byte) error {
	type plain LadoRuleProposalSettings
	settings := plain(DefaultLadoRuleProposalSettings())
	if err := json.Unmarshal(data, &settings); err != nil {
		return errors.Errorf("%w: %v", ErrLadoRuleProposalSettingsInvalid, err)
	}
	*s = LadoRuleProposalSettings(settings)
	return nil
}

// Validate refuses a setting out of range with
// ErrLadoRuleProposalSettingsInvalid.
func (s LadoRuleProposalSettings) Validate() error {
	for _, field := range []struct {
		name          string
		value, lo, hi int
	}{
		{"intervalHours", s.IntervalHours, LadoRuleProposalIntervalHoursMin, LadoRuleProposalIntervalHoursMax},
		{"windowDays", s.WindowDays, LadoRuleProposalWindowDaysMin, LadoRuleProposalWindowDaysMax},
		{"maxCandidates", s.MaxCandidates, LadoRuleProposalMaxCandidatesMin, LadoRuleProposalMaxCandidatesMax},
		{"maxInputKiB", s.MaxInputKiB, LadoRuleProposalMaxInputKiBMin, LadoRuleProposalMaxInputKiBMax},
		{"maxRunsPerDay", s.MaxRunsPerDay, LadoRuleProposalMaxRunsPerDayMin, LadoRuleProposalMaxRunsPerDayMax},
		{"retireAfterDays", s.RetireAfterDays, LadoRuleProposalRetireAfterDaysMin, LadoRuleProposalRetireAfterDaysMax},
	} {
		if field.value < field.lo || field.value > field.hi {
			return errors.Errorf("%w: %s must be %d to %d, got %d", ErrLadoRuleProposalSettingsInvalid,
				field.name, field.lo, field.hi, field.value)
		}
	}
	return nil
}

// LadoRuleProposalFilter narrows a proposal list. Empty fields match all.
type LadoRuleProposalFilter struct {
	State     LadoRuleProposalState
	ProjectID ProjectID
	// Limit is at most LadoRuleProposalListMax; 0 means that much.
	Limit int
	// All reads every matching proposal, past LadoRuleProposalListMax. The
	// service's own checks use it (cited signals, taken keys, open retire
	// keys), so an old proposal is never missed; the API's list never does.
	All bool
}

// LadoRuleProposalTransition moves a pending proposal to a final state.
type LadoRuleProposalTransition struct {
	ID LadoRuleProposalID
	// To is approved, rejected or stale.
	To     LadoRuleProposalState
	Actor  string
	Reason string
	// RuleID is the rule an approval created or archived.
	RuleID LadoRuleID
	At     time.Time
	// Payload is the audit event's payload; empty gives a default one.
	Payload json.RawMessage
}

// LadoRuleHit is when an earlier run last saw signals about a user rule.
type LadoRuleHit struct {
	RuleID    LadoRuleID `json:"ruleId"`
	LastHitAt time.Time  `json:"lastHitAt"`
	HitCount  int        `json:"hitCount"`
}

// LadoRuleImpactProject is a LADO project a rule change reaches.
type LadoRuleImpactProject struct {
	ID   ProjectID `json:"id"`
	Name string    `json:"name"`
}

// LadoRuleImpactTask is an approved task a rule change would send back to
// review.
type LadoRuleImpactTask struct {
	ID        LadoTaskID `json:"id"`
	ProjectID ProjectID  `json:"projectId"`
	Title     string     `json:"title"`
	IssueRef  IssueID    `json:"issueRef"`
}

// LadoRuleProposalImpact is what approving a proposal in one scope would
// reach, from the rule service's dry run.
type LadoRuleProposalImpact struct {
	Projects []LadoRuleImpactProject `json:"projects"`
	Tasks    []LadoRuleImpactTask    `json:"tasks"`
}

// LadoRuleProposalView is a proposal as the app shows it.
type LadoRuleProposalView struct {
	LadoRuleProposal
	// ImpactProject and ImpactGlobal are a pending add proposal's impact in
	// the project scope and in the global scope; nil otherwise. A pending
	// retire proposal's archive impact is ImpactGlobal.
	ImpactProject *LadoRuleProposalImpact `json:"impactProject,omitempty"`
	ImpactGlobal  *LadoRuleProposalImpact `json:"impactGlobal,omitempty"`
	// TargetCurrentVersion, TargetName and TargetInstruction are a retire
	// proposal's target rule as it is now; the version is 0 when the rule
	// is gone.
	TargetCurrentVersion int    `json:"targetCurrentVersion,omitempty"`
	TargetName           string `json:"targetName,omitempty"`
	TargetInstruction    string `json:"targetInstruction,omitempty"`
	// TargetLastHitAt is when signals about the target rule were last seen;
	// nil when never.
	TargetLastHitAt *time.Time `json:"targetLastHitAt,omitempty"`
	// IssueDraft is the issue a pending issue proposal would file.
	IssueDraft *LadoRuleIssueDraft `json:"issueDraft,omitempty"`
	// RecurrenceOf is the latest closed issue proposal of the same key.
	RecurrenceOf LadoRuleProposalID `json:"recurrenceOf,omitempty"`
}

// LadoRuleProposalApproval is what the developer changes when approving. A
// nil text and an empty scope keep the proposal's.
type LadoRuleProposalApproval struct {
	Name        *string       `json:"name,omitempty"`
	Category    *string       `json:"category,omitempty"`
	Instruction *string       `json:"instruction,omitempty"`
	Scope       LadoRuleScope `json:"scope,omitempty"`
	// Issue is the issue an issue proposal files, as the developer saw it.
	Issue *LadoRuleIssueApproval `json:"issue,omitempty"`
	// Retry files an interrupted approval's issue again.
	Retry bool `json:"retry,omitempty"`
}

// LadoRuleIssueApproval is the issue the developer approved: its title and
// body, and the project and repository it is filed in (empty: the
// proposal's project and its repository).
type LadoRuleIssueApproval struct {
	Title      string    `json:"title"`
	Body       string    `json:"body"`
	ProjectID  ProjectID `json:"projectId,omitempty"`
	Repository string    `json:"repository,omitempty"`
}

// LadoRuleProposalFilingDecision moves a proposal from one state and filing
// state to another, only when it is still in the first (a compare-and-swap),
// as LadoSkillProposalDecision does.
type LadoRuleProposalFilingDecision struct {
	ID         LadoRuleProposalID
	From       LadoRuleProposalState
	FromFiling string
	To         LadoRuleProposalState
	Filing     string
	Actor      string
	// Reason is a reject reason; empty otherwise.
	Reason string
	At     time.Time
}

// LadoRuleConversationMessage is a message the developer wrote in a chat of
// a project: a user message from a human, not sent by another session, not
// a continuation, and not an answer the Ask list sent. TaskID is the task of
// the worker session the chat belongs to; empty for the orchestrator.
type LadoRuleConversationMessage struct {
	ID             string
	ConversationID string
	SessionID      SessionID
	TaskID         LadoTaskID
	Text           string
	CreatedAt      time.Time
}

// Validate refuses a scope other than project or global.
func (a LadoRuleProposalApproval) Validate() error {
	switch a.Scope {
	case "", LadoScopeProject, LadoScopeGlobal:
		return nil
	}
	return errors.Errorf("%w: scope %q is neither project nor global", ErrLadoRuleProposalInvalid, a.Scope)
}

// LadoRuleReviewSignalKey is the signal key of a review comment.
func LadoRuleReviewSignalKey(prURL, commentID string) string {
	return "review:" + prURL + "#" + commentID
}

// LadoRuleVerifySignalKey is the signal key of a failed verification item.
func LadoRuleVerifySignalKey(prURL string, kind LadoVerifyKind, name string) string {
	return "verify:" + prURL + ":" + string(kind) + ":" + name
}

// LadoRuleRetireKey is the key of a retire proposal for one rule version.
func LadoRuleRetireKey(rule LadoRuleID, version int) string {
	return "retire:" + string(rule) + ":v" + strconv.Itoa(version)
}

// LadoRuleProposalRuleID is the id of the rule approving an add proposal
// creates, so a retried approval finds the rule it made.
func LadoRuleProposalRuleID(id LadoRuleProposalID) LadoRuleID {
	return LadoRuleID("lado-rule-from-" + string(id))
}

// LadoRuleSignalsSHA256 hashes a set of signal keys: sorted, without
// duplicates, one per line. Any order of the same set gives the same hash.
func LadoRuleSignalsSHA256(keys []string) string {
	sorted := slices.Clone(keys)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	sum := sha256.Sum256([]byte(strings.Join(sorted, "\n")))
	return hex.EncodeToString(sum[:])
}

// NormalizeLadoRuleProposalKey makes a key lower-case kebab: every run of
// characters other than a-z and 0-9 becomes one hyphen, with none at either
// end, cut to LadoRuleProposalKeyMax characters. It is empty when nothing is
// left.
func NormalizeLadoRuleProposalKey(key string) string {
	var b strings.Builder
	hyphen := false
	for _, r := range strings.ToLower(key) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if hyphen && b.Len() > 0 {
				b.WriteByte('-')
			}
			hyphen = false
			b.WriteRune(r)
			continue
		}
		hyphen = true
	}
	out := b.String()
	if len(out) > LadoRuleProposalKeyMax {
		out = strings.TrimRight(out[:LadoRuleProposalKeyMax], "-")
	}
	return out
}

// ClipLadoRuleText trims s and cuts it to at most limit characters, ending a
// cut text with "…".
func ClipLadoRuleText(s string, limit int) string {
	s = strings.TrimSpace(s)
	if limit <= 0 || utf8.RuneCountInString(s) <= limit {
		return s
	}
	runes := []rune(s)
	return strings.TrimSpace(string(runes[:limit-1])) + "…"
}

// LadoRuleCandidate is one rule draft an agent wrote, as the draft prompt
// asks for it.
type LadoRuleCandidate struct {
	Key          string       `json:"key"`
	Name         string       `json:"name"`
	Category     string       `json:"category"`
	Instruction  string       `json:"instruction"`
	Rationale    string       `json:"rationale"`
	Signals      []string     `json:"signals"`
	RelatedRules []LadoRuleID `json:"relatedRules"`
	// Role, Case, Means, Change, Check and RuledOut are the failure case and
	// how to stop it, checked by ValidateLadoRuleCase.
	Role     string              `json:"role"`
	Case     LadoRuleFailureCase `json:"case"`
	Means    LadoRuleMeans       `json:"means"`
	Change   string              `json:"change"`
	Check    LadoRuleCheck       `json:"check"`
	RuledOut []LadoRuleRuledOut  `json:"ruledOut"`
	// Rejudges is the pending proposal this candidate judges again.
	Rejudges LadoRuleProposalID `json:"rejudges"`
}

// LadoRuleCandidateError is why ValidateLadoRuleCandidate refused a
// candidate; Reason is one of the LadoRuleRefused values. It matches
// ErrLadoRuleProposalInvalid.
type LadoRuleCandidateError struct {
	Reason string
	Detail string
}

func (e *LadoRuleCandidateError) Error() string {
	if e.Detail == "" {
		return ErrLadoRuleProposalInvalid.Error() + ": " + e.Reason
	}
	return ErrLadoRuleProposalInvalid.Error() + ": " + e.Reason + ": " + e.Detail
}

// Unwrap makes the error match ErrLadoRuleProposalInvalid.
func (e *LadoRuleCandidateError) Unwrap() error { return ErrLadoRuleProposalInvalid }

// LadoRuleCandidateRefusal returns the reason of a LadoRuleCandidateError in
// err, or "" when there is none.
func LadoRuleCandidateRefusal(err error) string {
	var refused *LadoRuleCandidateError
	if errors.As(err, &refused) {
		return refused.Reason
	}
	return ""
}

// ValidateLadoRuleCandidate checks a draft against the run's work list, one
// entry per signal, and returns it normalized with the evidence it cites, in
// the order it cites them. The key is normalized and the texts trimmed; the
// key and name must not be empty, nor the instruction unless the means is
// other than an instruction, and no text may pass its limit. Every cited
// signal must be in the work list. The evidence must repeat: the inline
// review comments it cites (a review comment without a file does not
// count), or its failures of one (verifyKind, verifyName), must come from
// LadoRuleMinTasks different tasks, or its corrections from that many tasks
// or LadoRuleMinDays days. Each group counts on its own; mixed kinds never
// add up, and the PRs of one task count once.
func ValidateLadoRuleCandidate(c LadoRuleCandidate, work []LadoRuleEvidence) (LadoRuleCandidate, []LadoRuleEvidence, error) {
	refuse := func(reason, format string, args ...any) error {
		detail := ""
		if format != "" {
			detail = fmt.Sprintf(format, args...)
		}
		return errors.Errorf("%w", &LadoRuleCandidateError{Reason: reason, Detail: detail})
	}
	c.Key = NormalizeLadoRuleProposalKey(c.Key)
	c.Name = strings.TrimSpace(c.Name)
	c.Category = strings.TrimSpace(c.Category)
	c.Instruction = strings.TrimSpace(c.Instruction)
	c.Rationale = strings.TrimSpace(c.Rationale)
	c.Role = strings.TrimSpace(c.Role)
	c.Means = LadoRuleMeans(strings.TrimSpace(string(c.Means)))
	c.Change = strings.TrimSpace(c.Change)
	c.Case = c.Case.trimmed()
	c.Check = c.Check.trimmed()
	c.Rejudges = LadoRuleProposalID(strings.TrimSpace(string(c.Rejudges)))
	ruledOut := make([]LadoRuleRuledOut, 0, len(c.RuledOut))
	for _, r := range c.RuledOut {
		r.Means = LadoRuleMeans(strings.TrimSpace(string(r.Means)))
		if r.Why = strings.TrimSpace(r.Why); r.Means != "" || r.Why != "" {
			ruledOut = append(ruledOut, r)
		}
	}
	c.RuledOut = ruledOut
	needsInstruction := c.Means == "" || c.Means == LadoRuleMeansInstruction
	switch {
	case c.Key == "":
		return c, nil, refuse(LadoRuleRefusedInvalidText, "the key is empty")
	case c.Name == "" || utf8.RuneCountInString(c.Name) > LadoRuleProposalNameMax:
		return c, nil, refuse(LadoRuleRefusedInvalidText, "the name is empty or longer than %d characters", LadoRuleProposalNameMax)
	case utf8.RuneCountInString(c.Category) > LadoRuleProposalCategoryMax:
		return c, nil, refuse(LadoRuleRefusedInvalidText, "the category is longer than %d characters", LadoRuleProposalCategoryMax)
	case (needsInstruction && c.Instruction == "") || utf8.RuneCountInString(c.Instruction) > LadoRuleProposalInstructionMax:
		return c, nil, refuse(LadoRuleRefusedInvalidText, "the instruction is empty or longer than %d characters", LadoRuleProposalInstructionMax)
	}
	byKey := make(map[string]LadoRuleEvidence, len(work))
	for _, e := range work {
		byKey[e.SignalKey] = e
	}
	var (
		cited    []string
		evidence []LadoRuleEvidence
	)
	for _, key := range c.Signals {
		key = strings.TrimSpace(key)
		if key == "" || slices.Contains(cited, key) {
			continue
		}
		e, ok := byKey[key]
		if !ok {
			return c, nil, refuse(LadoRuleRefusedUnknownSignal, "%q is not in the work list", key)
		}
		cited = append(cited, key)
		evidence = append(evidence, e)
	}
	if len(evidence) == 0 {
		return c, nil, refuse(LadoRuleRefusedNoSignals, "")
	}
	c.Signals = cited
	related := make([]LadoRuleID, 0, len(c.RelatedRules))
	for _, id := range c.RelatedRules {
		if id = LadoRuleID(strings.TrimSpace(string(id))); id != "" && !slices.Contains(related, id) {
			related = append(related, id)
		}
	}
	c.RelatedRules = related
	if !ladoRuleEvidenceRepeats(evidence) {
		return c, nil, refuse(LadoRuleRefusedTooFewTasks,
			"no kind of the cited evidence comes from %d different tasks", LadoRuleMinTasks)
	}
	return c, evidence, nil
}

// LadoRuleSignalsRepeat reports whether a work list holds anything a
// candidate could cite: inline review comments from LadoRuleMinTasks
// different tasks, or failures of one (verifyKind, verifyName) from that many.
// A run that finds nothing calls no agent.
func LadoRuleSignalsRepeat(work []LadoRuleEvidence) bool {
	return ladoRuleEvidenceRepeats(work)
}

// ladoRuleEvidenceRepeats counts the tasks of each evidence group: the inline
// review comments, the failures of each (verifyKind, verifyName), and the
// corrections, which also repeat on LadoRuleMinDays local days.
func ladoRuleEvidenceRepeats(evidence []LadoRuleEvidence) bool {
	correctionDays := map[string]bool{}
	type group struct {
		kind       LadoRuleEvidenceKind
		verifyKind LadoVerifyKind
		verifyName string
	}
	tasks := map[group]map[LadoTaskID]bool{}
	for _, e := range evidence {
		var g group
		switch {
		case e.Kind == LadoRuleEvidenceCorrection:
			if day := ladoRuleCorrectionDay(e.OccurredAt); day != "" {
				correctionDays[day] = true
				if len(correctionDays) >= LadoRuleMinDays {
					return true
				}
			}
			g = group{kind: LadoRuleEvidenceCorrection}
		case e.Inline():
			g = group{kind: LadoRuleEvidenceReviewComment}
		case e.Kind == LadoRuleEvidenceVerifyFailure && e.VerifyKind != "" && e.VerifyName != "":
			g = group{kind: LadoRuleEvidenceVerifyFailure, verifyKind: e.VerifyKind, verifyName: e.VerifyName}
		default:
			continue
		}
		if e.TaskID == "" {
			continue
		}
		if tasks[g] == nil {
			tasks[g] = map[LadoTaskID]bool{}
		}
		tasks[g][e.TaskID] = true
		if len(tasks[g]) >= LadoRuleMinTasks {
			return true
		}
	}
	return false
}

// LadoRuleMaterials are what the store holds for one project's run.
type LadoRuleMaterials struct {
	// PRs are the PRs LADO verified whose latest verification is in the
	// window, oldest verification first.
	PRs []LadoRuleMaterialPR
	// Comments are the first comment of each human review thread on those
	// PRs, and every human comment without a thread.
	Comments []LadoRuleMaterialComment
	// Failures are the failed verification records of those PRs.
	Failures []LadoRuleMaterialFailure
	// PlanNotes are the developer's non-empty plan change notes of the
	// project's tasks in the window.
	PlanNotes []LadoRuleMaterialNote
}

// LadoRuleMaterialPR is one PR LADO verified, with its task.
type LadoRuleMaterialPR struct {
	PRURL     string
	TaskID    LadoTaskID
	ProjectID ProjectID
	// LastVerifiedAt is the latest computed_at of its verifications.
	LastVerifiedAt time.Time
}

// LadoRuleMaterialComment is one review comment of a PR in the set.
type LadoRuleMaterialComment struct {
	PRURL     string
	TaskID    LadoTaskID
	CommentID string
	ThreadID  string
	Author    string
	File      string
	Line      int
	Body      string
	URL       string
	Resolved  bool
	CreatedAt time.Time
}

// LadoRuleMaterialFailure is one failed verification record of a PR in the
// set; Content is its content_json, a LadoVerification's content.
type LadoRuleMaterialFailure struct {
	PRURL      string
	TaskID     LadoTaskID
	HeadSHA    string
	Content    json.RawMessage
	ComputedAt time.Time
}

// LadoRuleMaterialNote is one plan change note.
type LadoRuleMaterialNote struct {
	TaskID      LadoTaskID
	Note        string
	RequestedAt time.Time
}
