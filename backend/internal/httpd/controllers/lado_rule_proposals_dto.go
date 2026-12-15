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
	State     string `query:"state,omitempty" enum:"pending,approved,rejected,stale" description:"Only proposals in this state; all states without it."`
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
	MaxRunsPerDay   int                                    `json:"maxRunsPerDay" description:"The most runs that called the agent in 24 hours, scheduled and by hand together. Each run makes at most 4 calls."`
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
	Kind       string `json:"kind" enum:"review_comment,verify_failure"`
	SignalKey  string `json:"signalKey" description:"review:<prUrl>#<commentId> or verify:<prUrl>:<kind>:<name>."`
	TaskID     string `json:"taskId"`
	PRURL      string `json:"prUrl"`
	URL        string `json:"url,omitempty" description:"The review comment's link; omitted for a verification failure."`
	File       string `json:"file,omitempty" description:"The file an inline review comment sits on."`
	Line       int    `json:"line,omitempty"`
	VerifyKind string `json:"verifyKind,omitempty" description:"A failure's verification item kind, such as commands or required_checks."`
	VerifyName string `json:"verifyName,omitempty" description:"A failure's check, command or code."`
	Excerpt    string `json:"excerpt" description:"The comment or failure text, at most 600 characters."`
}

// LadoRuleCritiqueResponse is one critique's verdict on a proposal.
type LadoRuleCritiqueResponse struct {
	Lens    string `json:"lens" enum:"prevents,false_positive,checkable" description:"prevents: would the rule have stopped the cited mistakes; false_positive: would it flag ordinary changes; checkable: does a diff show it was kept, and is it new."`
	Verdict string `json:"verdict" enum:"hold,refute"`
	Reason  string `json:"reason"`
}

// LadoRuleProposalResponse is one rule change proposal.
type LadoRuleProposalResponse struct {
	ID             string                     `json:"id"`
	ProjectID      string                     `json:"projectId" description:"The project the evidence came from; empty for a retire proposal, which is global."`
	Kind           string                     `json:"kind" enum:"add,retire" description:"add: approving creates a prompt rule; retire: approving archives the target rule."`
	State          string                     `json:"state" enum:"pending,approved,rejected,stale" description:"Only a pending proposal can be decided. stale: the target rule of a retire proposal changed."`
	Key            string                     `json:"key" description:"Names the rule the proposal is about; a rejected key is not proposed again."`
	Scope          string                     `json:"scope" enum:"project,global" description:"Where approving starts the rule: project forces it on in scopeId's project, global turns it on everywhere. The developer may change it when approving."`
	ScopeID        string                     `json:"scopeId"`
	Name           string                     `json:"name"`
	Category       string                     `json:"category"`
	Instruction    string                     `json:"instruction" description:"The rule's text for workers; the target rule's text for a retire proposal."`
	Enforcement    string                     `json:"enforcement" enum:"prompt" description:"A proposed rule is advice in the workers' instructions."`
	TargetRuleID   string                     `json:"targetRuleId,omitempty" description:"The rule a retire proposal archives."`
	TargetVersion  int                        `json:"targetVersion,omitempty" description:"The target rule's version the retire proposal was made from."`
	Evidence       []LadoRuleEvidenceResponse `json:"evidence"`
	Critiques      []LadoRuleCritiqueResponse `json:"critiques"`
	RelatedRules   []string                   `json:"relatedRules" description:"Existing rules the proposal relates to."`
	RunID          string                     `json:"runId,omitempty" description:"The run that made the proposal; omitted for a retire proposal."`
	CreatedAt      time.Time                  `json:"createdAt"`
	DecidedAt      *time.Time                 `json:"decidedAt,omitempty"`
	DecidedActor   string                     `json:"decidedActor,omitempty"`
	DecisionReason string                     `json:"decisionReason,omitempty" description:"The developer's reason for a rejection."`
	RuleID         string                     `json:"ruleId,omitempty" description:"The rule an approval created or archived."`
	// The view's fields, read again on every list.
	ImpactProject        *LadoRuleImpactResponse `json:"impactProject,omitempty" description:"A pending add proposal approved in the project scope would reach this."`
	ImpactGlobal         *LadoRuleImpactResponse `json:"impactGlobal,omitempty" description:"A pending add proposal approved in the global scope, or a pending retire proposal approved, would reach this."`
	TargetCurrentVersion int                     `json:"targetCurrentVersion,omitempty" description:"A retire proposal's target rule's version now; omitted when the rule is gone."`
	TargetName           string                  `json:"targetName,omitempty"`
	TargetInstruction    string                  `json:"targetInstruction,omitempty"`
	TargetLastHitAt      *time.Time              `json:"targetLastHitAt,omitempty" description:"When a run last saw signals about the target rule; omitted when never."`
}

// LadoRuleProposalListResponse lists proposals, newest first.
type LadoRuleProposalListResponse struct {
	Proposals []LadoRuleProposalResponse `json:"proposals"`
}

// ApproveLadoRuleProposalRequest approves a pending proposal. A field left out
// keeps the proposal's; the texts apply to add proposals only.
type ApproveLadoRuleProposalRequest struct {
	Name        *string `json:"name,omitempty" nullable:"false" maxLength:"120"`
	Category    *string `json:"category,omitempty" nullable:"false" maxLength:"40"`
	Instruction *string `json:"instruction,omitempty" nullable:"false" maxLength:"2000"`
	Scope       string  `json:"scope,omitempty" enum:"project,global" description:"project starts the rule in the proposal's project only; global everywhere."`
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
	Lens   string `json:"lens,omitempty" enum:"prevents,false_positive,checkable" description:"The critique that refuted it; omitted when the run refused it before the critiques."`
	Reason string `json:"reason" description:"The critique's reason, or without a lens one of duplicate_key, no_signals, unknown_signal, too_few_tasks, invalid_text, over_limit."`
}

// LadoRuleProposalRunResponse is one run over one project's signals.
type LadoRuleProposalRunResponse struct {
	ID         string                             `json:"id"`
	ProjectID  string                             `json:"projectId"`
	Trigger    string                             `json:"trigger" enum:"schedule,manual"`
	State      string                             `json:"state" enum:"running,done,nothing_to_do,failed" description:"Read again while running."`
	Reason     string                             `json:"reason,omitempty" description:"too_few_prs: no signal repeats in two different tasks; no_new_signals: a scheduled run found the signals of the last judged run; agent_unsupported: the plan stage's agent is neither Claude Code nor Codex; interrupted: the daemon stopped during the run."`
	Calls      int                                `json:"calls" description:"Agent calls, at most 4."`
	Signals    int                                `json:"signals" description:"Signals read, without those earlier proposals cite."`
	PRs        int                                `json:"prs"`
	Candidates int                                `json:"candidates"`
	Proposed   int                                `json:"proposed"`
	Refuted    []LadoRuleRefutedCandidateResponse `json:"refuted"`
	Error      string                             `json:"error,omitempty" description:"Why a failed run failed."`
	StartedAt  time.Time                          `json:"startedAt"`
	FinishedAt *time.Time                         `json:"finishedAt,omitempty" description:"Omitted while running."`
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
	}
	for _, e := range p.Evidence {
		resp.Evidence = append(resp.Evidence, LadoRuleEvidenceResponse{
			Kind: string(e.Kind), SignalKey: e.SignalKey, TaskID: string(e.TaskID), PRURL: e.PRURL, URL: e.URL,
			File: e.File, Line: e.Line, VerifyKind: string(e.VerifyKind), VerifyName: e.VerifyName, Excerpt: e.Excerpt,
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
		Reason: run.Reason, Calls: run.Calls, Signals: run.Signals, PRs: run.PRs, Candidates: run.Candidates,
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
