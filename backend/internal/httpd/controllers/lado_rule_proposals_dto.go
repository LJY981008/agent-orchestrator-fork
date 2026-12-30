package controllers

// LADO fork: DTOs of the rule change proposals (issue #125, HAR-006 in
// docs/LJY-PRD/HARNESS.md §8). Times are RFC 3339 in UTC.

import (
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// LadoRuleProposalIDParam names a proposal in the path.
type LadoRuleProposalIDParam struct {
	ProposalID string `path:"proposalId" description:"Rule proposal id."`
}

// ListLadoRuleProposalsQuery narrows the proposal list.
type ListLadoRuleProposalsQuery struct {
	State     string `query:"state,omitempty" enum:"pending,approved,rejected,stale,superseded" description:"Only proposals in this state; all states without it."`
	ProjectID string `query:"projectId,omitempty" description:"Only the proposals of this project; retire proposals are global and have none. Every project without it."`
}

// ListLadoRuleProposalRunsQuery narrows the run list.
type ListLadoRuleProposalRunsQuery struct {
	ProjectID string `query:"projectId,omitempty" description:"Only the runs over this project; every project without it."`
}

// LadoRuleProposalRangeResponse is the range a setting may take.
type LadoRuleProposalRangeResponse struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// LadoRuleProposalSettingsRangesResponse are the ranges of the settings, for
// the app's form.
type LadoRuleProposalSettingsRangesResponse struct {
	IntervalHours   LadoRuleProposalRangeResponse `json:"intervalHours"`
	WindowDays      LadoRuleProposalRangeResponse `json:"windowDays"`
	MaxCandidates   LadoRuleProposalRangeResponse `json:"maxCandidates"`
	MaxInputKiB     LadoRuleProposalRangeResponse `json:"maxInputKiB"`
	MaxRunsPerDay   LadoRuleProposalRangeResponse `json:"maxRunsPerDay"`
	RetireAfterDays LadoRuleProposalRangeResponse `json:"retireAfterDays"`
}

// LadoRuleProposalSettingsResponse are the daemon-wide settings of proposal
// runs.
type LadoRuleProposalSettingsResponse struct {
	Enabled         bool                                   `json:"enabled" description:"The scheduled runs are on; off by default. A run by hand works either way."`
	IntervalHours   int                                    `json:"intervalHours" description:"Hours between two scheduled runs of one project."`
	WindowDays      int                                    `json:"windowDays" description:"A run reads the PRs whose latest verification is this many days old or newer."`
	MaxCandidates   int                                    `json:"maxCandidates" description:"The most rule drafts one run keeps."`
	MaxInputKiB     int                                    `json:"maxInputKiB" description:"The most signals one run hands the agent, in KiB."`
	MaxRunsPerDay   int                                    `json:"maxRunsPerDay" description:"The most runs that called the agent in 24 hours, scheduled and by hand together. Each run makes at most 5 calls."`
	RetireAfterDays int                                    `json:"retireAfterDays" description:"A user rule becomes a retire candidate when its latest version, the last signals about it and the first enabling are all older than this."`
	EnabledAt       *time.Time                             `json:"enabledAt,omitempty" description:"When the scheduled runs were first turned on; omitted until then."`
	Ranges          LadoRuleProposalSettingsRangesResponse `json:"ranges"`
}

// UpdateLadoRuleProposalSettingsRequest replaces the settings. The service
// sets enabledAt the first time they are turned on.
type UpdateLadoRuleProposalSettingsRequest struct {
	Enabled         bool `json:"enabled"`
	IntervalHours   int  `json:"intervalHours" minimum:"24" maximum:"720"`
	WindowDays      int  `json:"windowDays" minimum:"7" maximum:"180"`
	MaxCandidates   int  `json:"maxCandidates" minimum:"1" maximum:"10"`
	MaxInputKiB     int  `json:"maxInputKiB" minimum:"8" maximum:"128"`
	MaxRunsPerDay   int  `json:"maxRunsPerDay" minimum:"1" maximum:"50"`
	RetireAfterDays int  `json:"retireAfterDays" minimum:"30" maximum:"365"`
}

// LadoRuleEvidenceResponse is one signal a proposal cites.
type LadoRuleEvidenceResponse struct {
	Kind       string     `json:"kind" enum:"review_comment,verify_failure,correction"`
	SignalKey  string     `json:"signalKey" description:"review:<prUrl>#<commentId>, verify:<prUrl>:<kind>:<name> or correction:<messageId>."`
	TaskID     string     `json:"taskId" description:"Empty for a correction in a chat that belongs to no task."`
	PRURL      string     `json:"prUrl" description:"Empty for a correction."`
	OccurredAt *time.Time `json:"occurredAt,omitempty" description:"When the developer wrote a correction; omitted for the other kinds."`
	URL        string     `json:"url,omitempty" description:"The review comment's link; omitted for a verification failure."`
	File       string     `json:"file,omitempty" description:"The file an inline review comment sits on."`
	Line       int        `json:"line,omitempty"`
	VerifyKind string     `json:"verifyKind,omitempty" description:"A failure's verification item kind, such as commands or required_checks."`
	VerifyName string     `json:"verifyName,omitempty" description:"A failure's check, command or code."`
	Excerpt    string     `json:"excerpt" description:"The comment or failure text, at most 600 characters."`
}

// LadoRuleCritiqueResponse is one critique's verdict on a proposal.
type LadoRuleCritiqueResponse struct {
	Lens    string `json:"lens" enum:"prevents,false_positive,checkable,strongest" description:"prevents: would the rule have stopped the cited mistakes; false_positive: would it flag ordinary changes; checkable: does a diff show it was kept, and is it new; strongest: is no stronger means able to stop the case."`
	Verdict string `json:"verdict" enum:"hold,refute"`
	Reason  string `json:"reason"`
}

// LadoRuleFailureCaseResponse is the failure a proposal comes from: what was
// asked, what was done, and what was right.
type LadoRuleFailureCaseResponse struct {
	Asked string `json:"asked"`
	Did   string `json:"did"`
	Right string `json:"right"`
}

// LadoRuleCheckResponse is what a check would read and decide, with an
// invented example it blocks and a similar one it lets through.
type LadoRuleCheckResponse struct {
	Input   string `json:"input"`
	Decides string `json:"decides"`
	Blocks  string `json:"blocks"`
	Allows  string `json:"allows"`
}

// LadoRuleRuledOutResponse is a stronger means the proposal left out, and why.
type LadoRuleRuledOutResponse struct {
	Means string `json:"means" enum:"tool_gate,stop_check,workflow_check,tool_change,skill,instruction"`
	Why   string `json:"why"`
}

// LadoRuleIssueDraftResponse is the issue a pending issue proposal would file.
type LadoRuleIssueDraftResponse struct {
	Title string   `json:"title"`
	Body  string   `json:"body"`
	Links []string `json:"links"`
}

// LadoRuleFilingResponse is how far an approved issue proposal's issue got.
type LadoRuleFilingResponse struct {
	State           string     `json:"state" enum:"filing,filed,unconfirmed,interrupted" description:"filing: LADO is creating the issue; filed: the issue and its task exist; unconfirmed: whether the issue exists is not known; interrupted: the daemon stopped while filing, so the developer retries or rejects it."`
	TaskID          string     `json:"taskId,omitempty"`
	IssueRef        string     `json:"issueRef,omitempty"`
	PlanRequestedAt *time.Time `json:"planRequestedAt,omitempty" description:"When LADO last asked for the task's plan; omitted when never."`
	PlanError       string     `json:"planError,omitempty" description:"Why the last plan request failed."`
	ClosedAt        *time.Time `json:"closedAt,omitempty" description:"When the task ended or was deleted, which frees the key."`
}

// LadoRuleProposalResponse is one rule change proposal.
type LadoRuleProposalResponse struct {
	ID             string                       `json:"id"`
	ProjectID      string                       `json:"projectId" description:"The project the evidence came from; empty for a retire proposal, which is global."`
	Kind           string                       `json:"kind" enum:"add,retire,issue" description:"add: approving creates a prompt rule; retire: approving archives the target rule; issue: approving files an issue that changes the code."`
	State          string                       `json:"state" enum:"pending,approved,rejected,stale,superseded" description:"Only a pending proposal can be decided. stale: the target rule of a retire proposal changed; superseded: a later judgement replaced or refuted it."`
	Key            string                       `json:"key" description:"Names the rule the proposal is about; a rejected key is not proposed again."`
	Scope          string                       `json:"scope" enum:"project,global" description:"Where approving starts the rule: project forces it on in scopeId's project, global turns it on everywhere. The developer may change it when approving."`
	ScopeID        string                       `json:"scopeId"`
	Name           string                       `json:"name"`
	Category       string                       `json:"category"`
	Instruction    string                       `json:"instruction" description:"The rule's text for workers; the target rule's text for a retire proposal."`
	Enforcement    string                       `json:"enforcement" description:"prompt: a proposed rule is advice in the workers' instructions; empty for an issue proposal."`
	TargetRuleID   string                       `json:"targetRuleId,omitempty" description:"The rule a retire proposal archives."`
	TargetVersion  int                          `json:"targetVersion,omitempty" description:"The target rule's version the retire proposal was made from."`
	Evidence       []LadoRuleEvidenceResponse   `json:"evidence"`
	Critiques      []LadoRuleCritiqueResponse   `json:"critiques"`
	RelatedRules   []string                     `json:"relatedRules" description:"Existing rules the proposal relates to."`
	RunID          string                       `json:"runId,omitempty" description:"The run that made the proposal; omitted for a retire proposal."`
	CreatedAt      time.Time                    `json:"createdAt"`
	DecidedAt      *time.Time                   `json:"decidedAt,omitempty"`
	DecidedActor   string                       `json:"decidedActor,omitempty"`
	DecisionReason string                       `json:"decisionReason,omitempty" description:"The developer's reason for a rejection."`
	RuleID         string                       `json:"ruleId,omitempty" description:"The rule an approval created or archived."`
	Role           string                       `json:"role" description:"Whose failure the case is: worker, orchestrator, planner or other; empty for a proposal made before cases."`
	FailureCase    *LadoRuleFailureCaseResponse `json:"failureCase,omitempty" description:"Omitted for a proposal made before cases."`
	Means          string                       `json:"means,omitempty" enum:"tool_gate,stop_check,workflow_check,tool_change,skill,instruction" description:"The means the proposal chose; omitted for a proposal made before means, which needs judging again."`
	Change         string                       `json:"change,omitempty" description:"What the means changes; the instruction is the change of the instruction means."`
	Check          *LadoRuleCheckResponse       `json:"check,omitempty" description:"What the check reads and decides, for tool_gate, stop_check and workflow_check."`
	RuledOut       []LadoRuleRuledOutResponse   `json:"ruledOut" description:"The stronger means left out, and why."`
	NeedsRejudge   bool                         `json:"needsRejudge" description:"A pending add proposal without a means, which the next run judges again."`
	Filing         *LadoRuleFilingResponse      `json:"filing,omitempty" description:"An approved issue proposal's issue; omitted otherwise."`
	// The view's fields, read again on every list.
	ImpactProject        *LadoRuleImpactResponse     `json:"impactProject,omitempty" description:"A pending add proposal approved in the project scope would reach this."`
	ImpactGlobal         *LadoRuleImpactResponse     `json:"impactGlobal,omitempty" description:"A pending add proposal approved in the global scope, or a pending retire proposal approved, would reach this."`
	TargetCurrentVersion int                         `json:"targetCurrentVersion,omitempty" description:"A retire proposal's target rule's version now; omitted when the rule is gone."`
	TargetName           string                      `json:"targetName,omitempty"`
	TargetInstruction    string                      `json:"targetInstruction,omitempty"`
	TargetLastHitAt      *time.Time                  `json:"targetLastHitAt,omitempty" description:"When a run last saw signals about the target rule; omitted when never."`
	IssueDraft           *LadoRuleIssueDraftResponse `json:"issueDraft,omitempty" description:"The issue a pending issue proposal would file."`
	RecurrenceOf         string                      `json:"recurrenceOf,omitempty" description:"The latest closed issue proposal of the same key: the case came back after it was dealt with."`
}

// LadoRuleProposalListResponse lists proposals, newest first.
type LadoRuleProposalListResponse struct {
	Proposals []LadoRuleProposalResponse `json:"proposals"`
}

// LadoRuleIssueApprovalRequest is the issue the developer approves an issue
// proposal with.
type LadoRuleIssueApprovalRequest struct {
	Title      string `json:"title"`
	Body       string `json:"body"`
	ProjectID  string `json:"projectId,omitempty" description:"The project the issue goes to; the proposal's without it."`
	Repository string `json:"repository,omitempty" description:"The canonical id of the repository the issue goes to; a project with several repositories needs it."`
}

// ApproveLadoRuleProposalRequest approves a pending proposal. A field left out
// keeps the proposal's; the texts apply to add proposals only, and issue to
// issue proposals only.
type ApproveLadoRuleProposalRequest struct {
	Name        *string                       `json:"name,omitempty" nullable:"false" maxLength:"120"`
	Category    *string                       `json:"category,omitempty" nullable:"false" maxLength:"40"`
	Instruction *string                       `json:"instruction,omitempty" nullable:"false" maxLength:"2000"`
	Scope       string                        `json:"scope,omitempty" enum:"project,global" description:"project starts the rule in the proposal's project only; global everywhere."`
	Issue       *LadoRuleIssueApprovalRequest `json:"issue,omitempty" description:"The issue an issue proposal files, as the developer saw it."`
	Retry       bool                          `json:"retry,omitempty" description:"Files an interrupted issue proposal's issue again."`
}

// RejectLadoRuleProposalRequest rejects a pending proposal.
type RejectLadoRuleProposalRequest struct {
	Reason string `json:"reason" maxLength:"500" description:"Why; later runs see it, so they do not propose the same rule again."`
}

// RequestLadoRuleProposalRunRequest starts a run over one project.
type RequestLadoRuleProposalRunRequest struct {
	ProjectID string `json:"projectId" minLength:"1" description:"A LADO mode project."`
}

// LadoRuleRefutedCandidateResponse is a candidate a run dropped.
type LadoRuleRefutedCandidateResponse struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Lens   string `json:"lens,omitempty" enum:"prevents,false_positive,checkable,strongest" description:"The critique that refuted it; omitted when the run refused it before the critiques."`
	Reason string `json:"reason" description:"The critique's reason, or without a lens one of duplicate_key, no_signals, unknown_signal, too_few_tasks, invalid_text, over_limit, invalid_case, means_unjustified, instruction_failed, quotes_correction."`
}

// LadoRuleProposalRunResponse is one run over one project's signals.
type LadoRuleProposalRunResponse struct {
	ID                string                             `json:"id"`
	ProjectID         string                             `json:"projectId"`
	Trigger           string                             `json:"trigger" enum:"schedule,manual"`
	State             string                             `json:"state" enum:"running,done,nothing_to_do,failed" description:"Read again while running."`
	Reason            string                             `json:"reason,omitempty" description:"too_few_prs: no signal repeats in two different tasks; no_new_signals: a scheduled run found the signals of the last judged run; agent_unsupported: the plan stage's agent is neither Claude Code nor Codex; interrupted: the daemon stopped during the run."`
	Calls             int                                `json:"calls" description:"Agent calls, at most 5."`
	Signals           int                                `json:"signals" description:"Signals read, without those earlier proposals cite."`
	SkippedSignals    int                                `json:"skippedSignals" description:"Signals left out of the agent's input for its size."`
	CorrectionSignals *int                               `json:"correctionSignals,omitempty" description:"Corrections the developer wrote in chats that the run read; omitted when it read none, as when the conversation notice was not delivered yet."`
	Rejudged          int                                `json:"rejudged" description:"Pending proposals made before means that the run judged again."`
	PRs               int                                `json:"prs"`
	Candidates        int                                `json:"candidates"`
	Proposed          int                                `json:"proposed"`
	Refuted           []LadoRuleRefutedCandidateResponse `json:"refuted"`
	Error             string                             `json:"error,omitempty" description:"Why a failed run failed."`
	StartedAt         time.Time                          `json:"startedAt"`
	FinishedAt        *time.Time                         `json:"finishedAt,omitempty" description:"Omitted while running."`
}

// LadoRuleProposalRunListResponse lists runs, newest first.
type LadoRuleProposalRunListResponse struct {
	Runs []LadoRuleProposalRunResponse `json:"runs"`
}

func ladoRuleProposalSettingsResponse(s domain.LadoRuleProposalSettings) LadoRuleProposalSettingsResponse {
	return LadoRuleProposalSettingsResponse{
		Enabled:         s.Enabled,
		IntervalHours:   s.IntervalHours,
		WindowDays:      s.WindowDays,
		MaxCandidates:   s.MaxCandidates,
		MaxInputKiB:     s.MaxInputKiB,
		MaxRunsPerDay:   s.MaxRunsPerDay,
		RetireAfterDays: s.RetireAfterDays,
		EnabledAt:       ladoRuleProposalTime(s.EnabledAt),
		Ranges: LadoRuleProposalSettingsRangesResponse{
			IntervalHours:   LadoRuleProposalRangeResponse{domain.LadoRuleProposalIntervalHoursMin, domain.LadoRuleProposalIntervalHoursMax},
			WindowDays:      LadoRuleProposalRangeResponse{domain.LadoRuleProposalWindowDaysMin, domain.LadoRuleProposalWindowDaysMax},
			MaxCandidates:   LadoRuleProposalRangeResponse{domain.LadoRuleProposalMaxCandidatesMin, domain.LadoRuleProposalMaxCandidatesMax},
			MaxInputKiB:     LadoRuleProposalRangeResponse{domain.LadoRuleProposalMaxInputKiBMin, domain.LadoRuleProposalMaxInputKiBMax},
			MaxRunsPerDay:   LadoRuleProposalRangeResponse{domain.LadoRuleProposalMaxRunsPerDayMin, domain.LadoRuleProposalMaxRunsPerDayMax},
			RetireAfterDays: LadoRuleProposalRangeResponse{domain.LadoRuleProposalRetireAfterDaysMin, domain.LadoRuleProposalRetireAfterDaysMax},
		},
	}
}

func ladoRuleProposalResponse(v domain.LadoRuleProposalView) LadoRuleProposalResponse {
	p := v.LadoRuleProposal
	resp := LadoRuleProposalResponse{
		ID:                   string(p.ID),
		ProjectID:            string(p.ProjectID),
		Kind:                 string(p.Kind),
		State:                string(p.State),
		Key:                  p.Key,
		Scope:                string(p.Scope),
		ScopeID:              p.ScopeID,
		Name:                 p.Name,
		Category:             p.Category,
		Instruction:          p.Instruction,
		Enforcement:          string(p.Enforcement),
		TargetRuleID:         string(p.TargetRuleID),
		TargetVersion:        p.TargetVersion,
		Evidence:             make([]LadoRuleEvidenceResponse, 0, len(p.Evidence)),
		Critiques:            make([]LadoRuleCritiqueResponse, 0, len(p.Critiques)),
		RelatedRules:         make([]string, 0, len(p.RelatedRules)),
		RunID:                string(p.RunID),
		CreatedAt:            p.CreatedAt.UTC(),
		DecidedAt:            ladoRuleProposalTime(p.DecidedAt),
		DecidedActor:         p.DecidedActor,
		DecisionReason:       p.DecisionReason,
		RuleID:               string(p.RuleID),
		ImpactProject:        ladoRuleProposalImpactResponse(v.ImpactProject),
		ImpactGlobal:         ladoRuleProposalImpactResponse(v.ImpactGlobal),
		TargetCurrentVersion: v.TargetCurrentVersion,
		TargetName:           v.TargetName,
		TargetInstruction:    v.TargetInstruction,
		TargetLastHitAt:      ladoRuleProposalTime(v.TargetLastHitAt),
		Role:                 p.Role,
		Means:                string(p.Means),
		Change:               p.Change,
		RuledOut:             make([]LadoRuleRuledOutResponse, 0, len(p.RuledOut)),
		NeedsRejudge:         p.NeedsRejudge(),
		RecurrenceOf:         string(v.RecurrenceOf),
	}
	if p.Case != (domain.LadoRuleFailureCase{}) {
		resp.FailureCase = &LadoRuleFailureCaseResponse{Asked: p.Case.Asked, Did: p.Case.Did, Right: p.Case.Right}
	}
	if p.Check != (domain.LadoRuleCheck{}) {
		resp.Check = &LadoRuleCheckResponse{Input: p.Check.Input, Decides: p.Check.Decides, Blocks: p.Check.Blocks, Allows: p.Check.Allows}
	}
	for _, r := range p.RuledOut {
		resp.RuledOut = append(resp.RuledOut, LadoRuleRuledOutResponse{Means: string(r.Means), Why: r.Why})
	}
	if p.FilingState != domain.LadoRuleFilingNone {
		resp.Filing = &LadoRuleFilingResponse{
			State: p.FilingState, TaskID: string(p.TaskID), IssueRef: p.IssueRef,
			PlanRequestedAt: ladoRuleProposalTime(p.PlanRequestedAt), PlanError: p.PlanError,
			ClosedAt: ladoRuleProposalTime(p.ClosedAt),
		}
	}
	if d := v.IssueDraft; d != nil {
		resp.IssueDraft = &LadoRuleIssueDraftResponse{Title: d.Title, Body: d.Body, Links: append(make([]string, 0, len(d.Links)), d.Links...)}
	}
	for _, e := range p.Evidence {
		resp.Evidence = append(resp.Evidence, LadoRuleEvidenceResponse{
			Kind: string(e.Kind), SignalKey: e.SignalKey, TaskID: string(e.TaskID), PRURL: e.PRURL, URL: e.URL,
			File: e.File, Line: e.Line, VerifyKind: string(e.VerifyKind), VerifyName: e.VerifyName, Excerpt: e.Excerpt,
			OccurredAt: ladoRuleProposalTime(e.OccurredAt),
		})
	}
	for _, c := range p.Critiques {
		resp.Critiques = append(resp.Critiques, LadoRuleCritiqueResponse{Lens: string(c.Lens), Verdict: string(c.Verdict), Reason: c.Reason})
	}
	for _, id := range p.RelatedRules {
		resp.RelatedRules = append(resp.RelatedRules, string(id))
	}
	return resp
}

func ladoRuleProposalImpactResponse(impact *domain.LadoRuleProposalImpact) *LadoRuleImpactResponse {
	if impact == nil {
		return nil
	}
	resp := &LadoRuleImpactResponse{
		Projects: make([]LadoImpactProjectResponse, 0, len(impact.Projects)),
		Tasks:    make([]LadoImpactTaskResponse, 0, len(impact.Tasks)),
	}
	for _, p := range impact.Projects {
		resp.Projects = append(resp.Projects, LadoImpactProjectResponse{ID: string(p.ID), Name: p.Name})
	}
	for _, t := range impact.Tasks {
		resp.Tasks = append(resp.Tasks, LadoImpactTaskResponse{ID: string(t.ID), ProjectID: string(t.ProjectID), Title: t.Title, IssueRef: string(t.IssueRef)})
	}
	return resp
}

func ladoRuleProposalRunResponse(run domain.LadoRuleProposalRun) LadoRuleProposalRunResponse {
	resp := LadoRuleProposalRunResponse{
		ID: string(run.ID), ProjectID: string(run.ProjectID), Trigger: string(run.Trigger), State: string(run.State),
		Reason: run.Reason, Calls: run.Calls, Signals: run.Signals, SkippedSignals: run.SkippedSignals,
		CorrectionSignals: run.Corrections, Rejudged: run.Rejudged, PRs: run.PRs, Candidates: run.Candidates,
		Proposed: run.Proposed, Refuted: make([]LadoRuleRefutedCandidateResponse, 0, len(run.Refuted)),
		Error: run.Error, StartedAt: run.StartedAt.UTC(), FinishedAt: ladoRuleProposalTime(run.FinishedAt),
	}
	for _, r := range run.Refuted {
		resp.Refuted = append(resp.Refuted, LadoRuleRefutedCandidateResponse{Key: r.Key, Name: r.Name, Lens: string(r.Lens), Reason: r.Reason})
	}
	return resp
}

// ladoRuleProposalTime is an optional time in UTC.
func ladoRuleProposalTime(at *time.Time) *time.Time {
	if at == nil || at.IsZero() {
		return nil
	}
	utc := at.UTC()
	return &utc
}
