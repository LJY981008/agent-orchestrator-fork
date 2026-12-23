package controllers

// LADO fork: the bodies of the skill proposal routes (issue #237,
// lado_skill_proposals.go). Fields are the domain's in camelCase; a zero time
// is left out. Times are RFC 3339 in UTC. specgen names the schemas without
// the Body and Response endings where the plan's contract does:
// LadoSkillProposal, LadoSkillProposalRun, LadoSkillProposalSettings and
// LadoSkillSignal.

import "time"

// LadoSkillProposalIDParam names a skill proposal in the path.
type LadoSkillProposalIDParam struct {
	ProposalID string `path:"proposalId" description:"Skill proposal id; a proposal of another project is 404."`
}

// LadoSkillProposalsResponse is what a project's skill proposal card shows.
type LadoSkillProposalsResponse struct {
	Supported bool                              `json:"supported" description:"False for a project whose skills LADO cannot list (a scratch or archived project); runs end with LADO_SKILL_PROPOSAL_UNSUPPORTED."`
	Settings  LadoSkillProposalSettingsResponse `json:"settings"`
	Proposals []LadoSkillProposalResponse       `json:"proposals" description:"Pending first, then the latest decided; at most 50."`
	Runs      []LadoSkillProposalRunResponse    `json:"runs" description:"The latest runs, newest first; at most 10."`
}

// LadoSkillProposalSettingsResponse are one project's settings of skill
// proposal runs; the defaults (off) until they are saved.
type LadoSkillProposalSettingsResponse struct {
	ProjectID     string     `json:"projectId"`
	Enabled       bool       `json:"enabled" description:"The scheduled runs are on; off by default. A run by hand works either way."`
	WindowDays    int        `json:"windowDays" minimum:"30" maximum:"180" description:"A run reads the merged tasks and notes of this many days."`
	MinTasks      int        `json:"minTasks" minimum:"3" maximum:"20" description:"The fewest merged tasks of a folder group."`
	MinReports    int        `json:"minReports" minimum:"2" maximum:"20" description:"The fewest open update notes of one skill, and the fewest tasks that report the same candidate name."`
	MinNotes      int        `json:"minNotes" minimum:"1" maximum:"20" description:"The fewest knowledge notes of a folder group without a candidate note."`
	MaxProposals  int        `json:"maxProposals" minimum:"1" maximum:"5" description:"The most new proposals of one run."`
	IntervalHours int        `json:"intervalHours" minimum:"6" maximum:"720" description:"Hours between two scheduled runs of the project."`
	MaxRunsPerDay int        `json:"maxRunsPerDay" minimum:"1" maximum:"6" description:"The most runs in 24 hours that called the agent, scheduled and by hand together. Each run makes at most 2 calls."`
	MaxInputKiB   int        `json:"maxInputKiB" minimum:"16" maximum:"256" description:"The most signals one run hands the agent, in KiB."`
	UpdatedAt     *time.Time `json:"updatedAt,omitempty" description:"When the settings were last saved; omitted for the defaults."`
}

// LadoSkillProposalSettingsRequest replaces a project's settings: every
// setting but the project and the time.
type LadoSkillProposalSettingsRequest struct {
	Enabled       bool `json:"enabled"`
	WindowDays    int  `json:"windowDays" minimum:"30" maximum:"180"`
	MinTasks      int  `json:"minTasks" minimum:"3" maximum:"20"`
	MinReports    int  `json:"minReports" minimum:"2" maximum:"20"`
	MinNotes      int  `json:"minNotes" minimum:"1" maximum:"20"`
	MaxProposals  int  `json:"maxProposals" minimum:"1" maximum:"5"`
	IntervalHours int  `json:"intervalHours" minimum:"6" maximum:"720"`
	MaxRunsPerDay int  `json:"maxRunsPerDay" minimum:"1" maximum:"6"`
	MaxInputKiB   int  `json:"maxInputKiB" minimum:"16" maximum:"256"`
}

// LadoSkillSignalBody is one signal a proposal cites.
type LadoSkillSignalBody struct {
	Kind  string `json:"kind" enum:"task,note,knowledge"`
	Ref   string `json:"ref" description:"The task id, the skill note id in decimal, or the knowledge note slug."`
	Title string `json:"title,omitempty"`
}

// LadoSkillProposalResponse is one proposal to make or fix a project skill.
// The group's signals are counted, not listed.
type LadoSkillProposalResponse struct {
	ID              string                `json:"id"`
	ProjectID       string                `json:"projectId"`
	RunID           string                `json:"runId"`
	Kind            string                `json:"kind" enum:"create,update"`
	State           string                `json:"state" enum:"pending,approved,rejected,stale"`
	TargetKey       string                `json:"targetKey" description:"update:<skill>, create:<first folder> or create-name:<name>; in a workspace prefixed with repo:<repository>:, the folder relative to that repository."`
	Skill           string                `json:"skill" description:"The skill to fix, or the name of the new one."`
	Repo            string                `json:"repo,omitempty" description:"In a workspace, the child folder whose skill this is and where an approval files its issue; omitted for a project of one repository."`
	OtherRepos      []string              `json:"otherRepos,omitempty" description:"In a workspace, the other child folders the feature's tasks changed, sorted; omitted when there are none."`
	Title           string                `json:"title"`
	Feature         string                `json:"feature"`
	Reason          string                `json:"reason"`
	Outline         []string              `json:"outline" description:"What the skill should hold; for update, the items to fix."`
	Folders         []string              `json:"folders" description:"The group's folders, relative to the repository root (in a workspace, to the workspace root, so each starts with its child folder); empty for an update or a name group."`
	Evidence        []LadoSkillSignalBody `json:"evidence" description:"The signals the agent cited."`
	SignalCount     int                   `json:"signalCount" description:"How many signals the group had; an approval assigns its skill notes to the task."`
	RejectReason    string                `json:"rejectReason,omitempty"`
	FilingState     string                `json:"filingState,omitempty" enum:"filing,filed,unconfirmed,interrupted" description:"How far an approval got with its issue; omitted before approval. interrupted waits for the developer to retry or reject it."`
	TaskID          string                `json:"taskId,omitempty" description:"The task an approval made; omitted without one."`
	IssueRef        string                `json:"issueRef,omitempty"`
	PlanRequestedAt *time.Time            `json:"planRequestedAt,omitempty"`
	PlanAttempts    int                   `json:"planAttempts" description:"How many plan requests LADO made for the task; it stops after 6."`
	PlanError       string                `json:"planError,omitempty"`
	CreatedAt       time.Time             `json:"createdAt"`
	DecidedAt       *time.Time            `json:"decidedAt,omitempty"`
	DecidedBy       string                `json:"decidedBy,omitempty"`
}

// LadoSkillProposalRunResponse is one run over a project's signals.
type LadoSkillProposalRunResponse struct {
	ID            string     `json:"id"`
	ProjectID     string     `json:"projectId"`
	Trigger       string     `json:"trigger" enum:"schedule,manual"`
	State         string     `json:"state" enum:"running,done,nothing_to_do,failed"`
	Reason        string     `json:"reason,omitempty" description:"below_threshold, no_new_signals, all_held, agent_unsupported, interrupted, or a summary of a failed run's error."`
	SignalsSHA256 string     `json:"signalsSha256,omitempty"`
	Truncated     bool       `json:"truncated" description:"The project had more than 500 merged task records in the window; the run read only the newest."`
	Groups        int        `json:"groups" description:"How many groups reached the thresholds."`
	Calls         int        `json:"calls" description:"How many agent calls the run made, at most 2."`
	Proposed      int        `json:"proposed" description:"How many proposals the run stored."`
	StartedAt     time.Time  `json:"startedAt"`
	FinishedAt    *time.Time `json:"finishedAt,omitempty" description:"Omitted while the run is running."`
}

// LadoSkillProposalApproveRequest approves a proposal. The body is optional.
type LadoSkillProposalApproveRequest struct {
	Retry bool `json:"retry,omitempty" description:"Retry an interrupted approval: it joins the task the proposal's notes were assigned to, or files a new issue when they are all still open. Without it an interrupted proposal is 409 LADO_SKILL_PROPOSAL_INTERRUPTED."`
}

// LadoSkillProposalRejectRequest rejects a proposal.
type LadoSkillProposalRejectRequest struct {
	Reason string `json:"reason" maxLength:"500" description:"Why; may be empty."`
}
