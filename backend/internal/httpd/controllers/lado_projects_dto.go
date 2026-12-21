package controllers

// LADO fork: DTOs for LADO's project settings routes (docs/LJY-PRD/TDD.md §13).
// They live here rather than in dto.go to keep LADO out of upstream's hotspot.

// LadoProjectIDParam names the project in /api/v1/lado/projects routes.
type LadoProjectIDParam struct {
	ProjectID string `path:"projectId" description:"Project whose LADO settings are read or changed."`
}

// LadoCheckCommandBody is one of a project's check commands
// (docs/LJY-PRD/TDD.md §8.2).
type LadoCheckCommandBody struct {
	Name    string `json:"name" minLength:"1" maxLength:"40" pattern:"^[A-Za-z0-9][A-Za-z0-9 ._-]*$" description:"Unique within the project; evidence names a command by it."`
	Command string `json:"command" minLength:"1" maxLength:"2000" description:"One line, run with sh -c (cmd /d /s /c on Windows) in the execution's worktree, outside any agent sandbox."`
}

// LadoProjectSettingsResponse is a project's LADO settings.
type LadoProjectSettingsResponse struct {
	ProjectID              string                        `json:"projectId"`
	LadoMode               bool                          `json:"ladoMode" description:"Whether the project's workers are under LADO's worker gate."`
	MaxConcurrent          int                           `json:"maxConcurrent" description:"How many tasks run at once in the project, 1 to 8; a task split into parts counts once."`
	CheckCommands          []LadoCheckCommandBody        `json:"checkCommands" description:"The commands LADO runs, in order, on each head of an execution's PR."`
	CheckCommandsSHA256    string                        `json:"checkCommandsSha256" description:"The hash of the check commands, which a change sends back as checkCommandsBase."`
	CheckTimeoutMinutes    int                           `json:"checkTimeoutMinutes" description:"Each check command's time limit in minutes, 5 to 120."`
	OverlapWait            bool                          `json:"overlapWait" description:"Hold a task while a live run of another task of the project may touch the same files."`
	OverlapIgnore          []string                      `json:"overlapIgnore" description:"The globs whose overlap does not hold work back, between tasks and between a task's parts."`
	OverlapIgnoreIsDefault bool                          `json:"overlapIgnoreIsDefault" description:"overlapIgnore is LADO's default list."`
	ReviewStart            string                        `json:"reviewStart" enum:"with_checks,after_checks" description:"When LADO starts its AO review round on a PR head: with_checks (the default) waits only for the commit message and path checks and runs the review alongside the required CI checks and the check commands; after_checks waits until every check passes."`
	OrchestratorAutoClear  LadoOrchestratorAutoClearBody `json:"orchestratorAutoClear" description:"When the project's orchestrator chat writes the project memo and clears itself before a human message (#186)."`
	BrowserRoles           LadoBrowserRolesBody          `json:"browserRoles" description:"Which of the project's execution workers may open the isolated browser (#193)."`
}

// LadoBrowserRolesBody is which execution workers of a project may open the
// isolated browser, `ao lado browser` (#189, #193). A read-only role, such as
// planning and review, never has it and has no field here.
type LadoBrowserRolesBody struct {
	Single      bool `json:"single" description:"Whether workers that run a whole task have the browser; on by default."`
	Part        bool `json:"part" description:"Whether workers of one part of a task have the browser; on by default."`
	Integration bool `json:"integration" description:"Whether workers that put a task's parts together have the browser; on by default."`
}

// LadoOrchestratorAutoClearBody is when a LADO-mode project's Claude
// orchestrator chat writes the project memo, clears itself and sends a human
// message as the first message of the new conversation: when it is on, the
// chat has been idle for longer than idleMinutes since its last turn and its
// context holds more than contextTokens tokens (#186).
type LadoOrchestratorAutoClearBody struct {
	Enabled       bool  `json:"enabled" description:"Whether the orchestrator chat clears itself; on by default."`
	IdleMinutes   int   `json:"idleMinutes" minimum:"5" maximum:"1440" description:"How long the chat must have been idle since its last turn, in minutes; 60 by default."`
	ContextTokens int64 `json:"contextTokens" minimum:"10000" maximum:"2000000" description:"How many context tokens the chat must hold; 80000 by default."`
}

// UpdateLadoProjectSettingsRequest changes a project's LADO settings. It
// needs at least one field; an omitted field keeps its value.
type UpdateLadoProjectSettingsRequest struct {
	LadoMode              *bool                          `json:"ladoMode,omitempty" description:"Put the project's workers under LADO's worker gate. Turning it on refuses while tracker intake is on; turning it off needs a human-presence proof, and queued work then waits while running workers go on."`
	MaxConcurrent         *int                           `json:"maxConcurrent,omitempty" minimum:"1" maximum:"8" description:"How many executions run at once in the project. It changes without a presence proof."`
	CheckCommands         *[]LadoCheckCommandBody        `json:"checkCommands,omitempty" maxItems:"10" description:"Replace the check commands, 0 to 10. A change needs a human-presence proof, because the daemon runs them outside any agent sandbox, and checkCommandsBase; an invalid list refuses with LADO_CHECK_COMMANDS_INVALID and its index, field and reason (a command with a control character, such as a line break, or a bidirectional control also with its position and the character as U+XXXX); a list that moved on since checkCommandsBase refuses with 409 LADO_CHECK_COMMANDS_CHANGED and the current checkCommandsSha256."`
	CheckCommandsBase     string                         `json:"checkCommandsBase,omitempty" description:"The checkCommandsSha256 of the list the change starts from; a change of checkCommands needs it."`
	CheckTimeoutMinutes   *int                           `json:"checkTimeoutMinutes,omitempty" minimum:"5" maximum:"120" description:"Each check command's time limit in minutes. It changes without a presence proof."`
	OverlapWait           *bool                          `json:"overlapWait,omitempty" description:"Hold a task while a live run of another task of the project may touch the same files. It changes without a presence proof."`
	OverlapIgnore         *[]string                      `json:"overlapIgnore,omitempty" maxItems:"50" description:"Replace the globs whose overlap does not hold work back; an invalid glob refuses with LADO_OVERLAP_IGNORE_INVALID. It changes without a presence proof."`
	OverlapIgnoreDefaults bool                           `json:"overlapIgnoreDefaults,omitempty" description:"Go back to LADO's default list of globs whose overlap does not count."`
	ReviewStart           *string                        `json:"reviewStart,omitempty" enum:"with_checks,after_checks" description:"When LADO starts its AO review round on a PR head: with_checks or after_checks. Another value refuses with LADO_REVIEW_START_INVALID. It changes without a presence proof."`
	OrchestratorAutoClear *LadoOrchestratorAutoClearBody `json:"orchestratorAutoClear,omitempty" description:"When the project's orchestrator chat writes the project memo and clears itself before a human message; all three fields are required. Limits out of range refuse with LADO_ORCHESTRATOR_AUTO_CLEAR_INVALID. It changes without a presence proof."`
	BrowserRoles          *LadoBrowserRolesBody          `json:"browserRoles,omitempty" description:"Which of the project's execution workers may open the isolated browser; all three fields are required, and a missing one refuses with LADO_BROWSER_ROLES_INVALID. A change either way needs a human-presence proof. It applies in full to runs dispatched after it."`
}
