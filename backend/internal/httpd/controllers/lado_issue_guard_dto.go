package controllers

// LADO fork: DTOs of the issue write check the hook of a LADO orchestrator
// asks before it lets a command write to an issue (issue #134). The hook's
// own structs in internal/cli match these JSON names by hand.

// CheckLadoIssueWriteRequest describes a command that is about to comment on
// an issue or edit its title or body.
type CheckLadoIssueWriteRequest struct {
	SessionID string `json:"sessionId" description:"The session that runs the command (AO_SESSION_ID)."`
	Provider  string `json:"provider" enum:"github,gitlab" description:"The issue's tracker."`
	Repo      string `json:"repo,omitempty" description:"The issue's repository, owner/repo on GitHub or group/project on GitLab; omitted when the command names none and the folder's origin does not either, and then any repository's issue of the number counts."`
	Number    int    `json:"number" minimum:"1" description:"The issue number."`
	Action    string `json:"action" enum:"comment,edit" description:"comment adds a comment; edit changes the title or the body."`
}

// LadoIssueWriteCheckResponse says whether LADO refuses the write.
type LadoIssueWriteCheckResponse struct {
	Blocked  bool   `json:"blocked" description:"The issue belongs to a task of the session's LADO project with a plan revision or a plan request waiting for one: the write would keep the plan from being approved."`
	TaskID   string `json:"taskId,omitempty" description:"The task whose plan pinned the issue, when blocked."`
	Issue    string `json:"issue,omitempty" description:"The canonical issue id, when blocked."`
	Revision int    `json:"revision,omitempty" description:"The task's latest plan revision number; omitted while its first plan is still being written."`
	Message  string `json:"message,omitempty" description:"Why LADO refuses the write and what to do instead, when blocked."`
}
