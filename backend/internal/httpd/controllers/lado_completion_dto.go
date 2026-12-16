package controllers

// LADO fork: DTOs of the completion checks (issue #122,
// docs/LJY-PRD/adr/0016-completion-check.md). Times are RFC 3339 in UTC,
// durations whole milliseconds and costs AO's estimates at API prices in
// nanodollars.

import "time"

// LadoCompletionCheckIDParam names one completion check.
type LadoCompletionCheckIDParam struct {
	CheckID string `path:"checkId" description:"The completion check id."`
}

// LadoCompletionSettingsResponse is the completion settings.
type LadoCompletionSettingsResponse struct {
	Mode              string     `json:"mode" enum:"off,observe,enforce" description:"off judges nothing; observe (the default) judges each done report and only records the verdict; enforce also sends what is missing back to the worker and holds the session's merge and integration approval until a check passes."`
	Parts             bool       `json:"parts" description:"Judge the done report of each part of a parts run too. Off by default: only single and integration runs are judged."`
	MaxChecks         int        `json:"maxChecks" minimum:"1" maximum:"10" description:"How many enforce verdicts a session gets after its last escalation before LADO stops and asks a human."`
	ModeSince         time.Time  `json:"modeSince" description:"When the mode last changed. A run is enforced only when it started at or after it, and the observation period counts from it."`
	ObservationEndsAt *time.Time `json:"observationEndsAt,omitempty" description:"In observe mode, when the observation period ends (modeSince plus 14 days); omitted otherwise."`
	ObservationDue    bool       `json:"observationDue" description:"The observe mode has run its observation period: time to look at the stats and decide whether to enforce. LADO never changes the mode itself."`
}

// UpdateLadoCompletionSettingsRequest replaces the completion settings. Every
// change needs a human-presence proof from the AO desktop app (action
// completion.settings, subject mode=<mode>;parts=<true|false>;maxChecks=<n>).
type UpdateLadoCompletionSettingsRequest struct {
	Mode      *string `json:"mode" enum:"off,observe,enforce"`
	Parts     *bool   `json:"parts"`
	MaxChecks *int    `json:"maxChecks" minimum:"1" maximum:"10"`
}

// LadoCompletionConditionResponse is one condition a check judges.
type LadoCompletionConditionResponse struct {
	ID   string `json:"id" description:"W1 (every change committed), S<n> (plan step), A<n> (acceptance criterion) or T<n> (test command)."`
	Kind string `json:"kind" enum:"commit,step,acceptance,test"`
	Text string `json:"text"`
}

// LadoCompletionMissingResponse is a condition the judge found not met.
type LadoCompletionMissingResponse struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// LadoCompletionHeadResponse is the commit one of the worker's repositories
// was at when the check started.
type LadoCompletionHeadResponse struct {
	Repo string `json:"repo" description:"The repository's folder under the workspace project; empty for a single repository."`
	SHA  string `json:"sha"`
}

// LadoCompletionCheckResponse is one completion check of one done report.
type LadoCompletionCheckResponse struct {
	ID                 string                            `json:"id"`
	TaskID             string                            `json:"taskId"`
	ExecutionSessionID string                            `json:"executionSessionId" description:"The worker session whose done report the check judges."`
	ReportID           string                            `json:"reportId"`
	ReportedAt         time.Time                         `json:"reportedAt"`
	Mode               string                            `json:"mode" enum:"observe,enforce" description:"Fixed when the check started: enforce only for a run that started under enforce and is not a multi-repository run."`
	Role               string                            `json:"role" enum:"single,part,integration"`
	PartID             string                            `json:"partId,omitempty"`
	Heads              []LadoCompletionHeadResponse      `json:"heads" description:"The commit each of the worker's repositories was at, by repository folder."`
	Dirty              []string                          `json:"dirty" description:"The uncommitted and untracked paths the worker's folder had, at most 200."`
	Conditions         []LadoCompletionConditionResponse `json:"conditions"`
	State              string                            `json:"state" enum:"waiting,judging,complete,incomplete,judge_failed,escalated,accepted" description:"waiting for a judge; judging while one runs; complete or incomplete by the verdict; judge_failed when the judges of an observe check failed; escalated when an enforce check stopped for a human; accepted when the developer accepted the session's work."`
	Result             string                            `json:"result,omitempty" enum:"complete,incomplete" description:"The verdict; omitted until judged."`
	Summary            string                            `json:"summary,omitempty"`
	Missing            []LadoCompletionMissingResponse   `json:"missing" description:"The conditions the verdict found not met."`
	Escalation         string                            `json:"escalation,omitempty" enum:"same_reason,max_checks,judge_failed" description:"Why an escalated check stopped: the same conditions missing three times in a row, the settings' maxChecks verdicts, or the judges failing twice."`
	JudgeSessionID     string                            `json:"judgeSessionId,omitempty" description:"The newest judge session."`
	JudgeSessions      []string                          `json:"judgeSessions" description:"Every judge attempt's session, in order."`
	JudgeModel         string                            `json:"judgeModel,omitempty"`
	JudgeEffort        string                            `json:"judgeEffort,omitempty"`
	Attempts           int                               `json:"attempts"`
	Rating             string                            `json:"rating,omitempty" enum:"agree,disagree" description:"The developer's rating of the verdict; omitted when not rated."`
	CreatedAt          time.Time                         `json:"createdAt"`
	StartedAt          *time.Time                        `json:"startedAt,omitempty" description:"When the first judge started."`
	JudgedAt           *time.Time                        `json:"judgedAt,omitempty" description:"When the verdict or the failure was recorded."`
	JudgeMs            int64                             `json:"judgeMs,omitempty" description:"From the first judge's start to the verdict."`
}

// LadoCompletionCheckListResponse is a task's completion checks in the order
// they started.
type LadoCompletionCheckListResponse struct {
	Checks []LadoCompletionCheckResponse `json:"checks"`
}

// SubmitLadoCompletionVerdictRequest is a judge's verdict, which
// `ao lado completion submit` sends.
type SubmitLadoCompletionVerdictRequest struct {
	SessionID string `json:"sessionId" description:"The judge session that submits; it must be the check's judge."`
	Content   string `json:"content" description:"The verdict JSON as the judge piped it in: {\"result\":\"complete|incomplete\",\"summary\":...,\"missing\":[{\"id\":...,\"reason\":...}]}."`
}

// AcceptLadoCompletionCheckRequest is the empty body of an acceptance; the
// check is in the path and the human-presence proof in its header.
type AcceptLadoCompletionCheckRequest struct{}

// RateLadoCompletionCheckRequest is the developer's rating of a verdict.
type RateLadoCompletionCheckRequest struct {
	Rating string `json:"rating" enum:"agree,disagree"`
}

// LadoCompletionStatsQuery picks the period of the stats.
type LadoCompletionStatsQuery struct {
	Since string `query:"since,omitempty" description:"RFC 3339 start of the period; the settings' modeSince when omitted."`
}

// LadoCompletionStateCountResponse counts the checks in one state.
type LadoCompletionStateCountResponse struct {
	State string `json:"state" enum:"waiting,judging,complete,incomplete,judge_failed,escalated,accepted"`
	Count int    `json:"count"`
}

// LadoCompletionStatsResponse is the observation stats of the checks started
// since then.
type LadoCompletionStatsResponse struct {
	Since              time.Time                          `json:"since"`
	Checks             int                                `json:"checks"`
	Judged             int                                `json:"judged"`
	Complete           int                                `json:"complete"`
	Incomplete         int                                `json:"incomplete"`
	ByState            []LadoCompletionStateCountResponse `json:"byState" description:"Every state, in a fixed order."`
	Agree              int                                `json:"agree"`
	Disagree           int                                `json:"disagree"`
	IncompleteAgree    int                                `json:"incompleteAgree" description:"Incomplete verdicts the developer agreed with: what the checks really caught."`
	IncompleteDisagree int                                `json:"incompleteDisagree"`
	IncompleteUnrated  int                                `json:"incompleteUnrated"`
	JudgeMedianMs      int64                              `json:"judgeMedianMs"`
	JudgeMaxMs         int64                              `json:"judgeMaxMs"`
	CostNanos          int64                              `json:"costNanos" description:"The judge sessions' estimated cost together, over the checks with a known cost."`
	PricedChecks       int                                `json:"pricedChecks"`
	CostAverageNanos   int64                              `json:"costAverageNanos"`
}
