package controllers

// LADO fork: the bodies of the skill-use and skill-note routes (issue #236,
// lado_skills.go).

import "time"

// LadoSkillNoteIDParam names a skill note in the path.
type LadoSkillNoteIDParam struct {
	NoteID int64 `path:"noteId" minimum:"1" description:"Skill note id."`
}

// LadoSkillUseResponse is whether the workers of one plan approval read the
// skills their plan named, one entry per session. Sessions is empty when no
// session has a named or an extra skill, and for a workspace project.
type LadoSkillUseResponse struct {
	Sessions []LadoSkillUseSessionBody `json:"sessions"`
}

// LadoSkillUseSessionBody is one worker session's skill use.
type LadoSkillUseSessionBody struct {
	SessionID string `json:"sessionId"`
	// Role is the session's part in the run: empty for a run of one worker.
	Role   string `json:"role" enum:",part,merge,integration" description:"Empty for a run of one worker; part, merge or integration otherwise."`
	PartID string `json:"partId,omitempty"`
	// ScannedAt is when LADO last read the session's transcript; omitted
	// before the first scan.
	ScannedAt *time.Time `json:"scannedAt,omitempty"`
	// Problem says why the transcript could not be read whole; omitted when
	// it could.
	Problem string `json:"problem,omitempty"`
	// Skills are the skills the plan named for the session.
	Skills []LadoSkillUseSkillBody `json:"skills"`
	// Extra are the skills the worker reported reading beyond them.
	Extra []LadoSkillUseExtraBody `json:"extra"`
}

// LadoSkillUseSkillBody is one named skill and whether the worker read it.
type LadoSkillUseSkillBody struct {
	Name string `json:"name"`
	// Repo is the skill's repository in a workspace project: "." for the
	// root folder, otherwise the child's folder; omitted in a
	// single-repository project and for a name LADO could not place (#239).
	Repo string `json:"repo,omitempty"`
	// Path is the file the worker read; omitted when it read none.
	Path  string `json:"path,omitempty"`
	State string `json:"state" enum:"read,not_read,unconfirmed"`
	// How is the way the worker read it; omitted when it read none.
	How    string     `json:"how,omitempty" enum:"skill_tool,file_read,shell_read"`
	ReadAt *time.Time `json:"readAt,omitempty"`
}

// LadoSkillUseExtraBody is a skill the worker reported reading that the plan
// did not name.
type LadoSkillUseExtraBody struct {
	Name string `json:"name"`
	// Repo is the skill's repository, as LadoSkillUseSkillBody.Repo.
	Repo  string `json:"repo,omitempty"`
	State string `json:"state" enum:"read,not_read,unconfirmed"`
}

// LadoSkillNotesResponse is a project's open skill notes, the number still
// waiting for their PR to be approved, and the open upkeep task, if any.
type LadoSkillNotesResponse struct {
	Open    []LadoSkillNoteBody `json:"open"`
	Waiting int                 `json:"waiting"`
	// UpkeepTaskID is the open upkeep task; omitted when there is none.
	UpkeepTaskID string `json:"upkeepTaskId,omitempty"`
	// Repos are a workspace project's notes by repository, in folder order
	// with the notes of no repository last; omitted for a single-repository
	// project (#239).
	Repos []LadoSkillNoteRepoBody `json:"repos,omitempty"`
	// Unread are the workspace's repositories whose skills LADO could not
	// read; omitted when there are none.
	Unread []string `json:"unread,omitempty"`
}

// LadoSkillNoteRepoBody is one workspace repository's skill notes.
type LadoSkillNoteRepoBody struct {
	// Repo is the repository: "." for the root folder, otherwise the
	// child's folder; "" holds the notes whose repository LADO could not
	// tell.
	Repo string `json:"repo"`
	// Open and Waiting count the repository's open, and waiting, notes.
	Open    int `json:"open"`
	Waiting int `json:"waiting"`
	// UpkeepTaskID is the repository's open upkeep task; omitted when there
	// is none.
	UpkeepTaskID string `json:"upkeepTaskId,omitempty"`
	// Blocked is why the repository's notes cannot go to an upkeep task;
	// omitted when they can.
	Blocked string `json:"blocked,omitempty" enum:"root,no_origin,unread,unknown_repo"`
}

// LadoSkillNoteBody is one open skill note: a skill to fix (update) or a
// skill to make (candidate).
type LadoSkillNoteBody struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind" enum:"update,candidate"`
	// Repo is the note's repository in a workspace project, as
	// LadoSkillNoteRepoBody.Repo; omitted when there is none (#239).
	Repo string `json:"repo,omitempty"`
	// Skill is the skill to fix, or the proposed name of a new one.
	Skill string `json:"skill"`
	// Wrong is what the skill says wrongly, or what a new skill would cover.
	Wrong string `json:"wrong"`
	// Right is what it should say; omitted for a candidate.
	Right string `json:"right,omitempty"`
	// TaskID is the LADO task whose worker reported the note.
	TaskID string `json:"taskId"`
	// IssueRef is that task's issue; omitted when it has none.
	IssueRef  string    `json:"issueRef,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// LadoSkillUpkeepRequest names the workspace repository whose open notes
// the upkeep task takes (#239). A single-repository project sends no body,
// or no repo.
type LadoSkillUpkeepRequest struct {
	// Repo is the workspace child's folder; required for a workspace
	// project (400 LADO_SKILL_REPO_REQUIRED without it).
	Repo string `json:"repo,omitempty"`
}

// LadoSkillUpkeepResponse is the upkeep task made from the open notes.
type LadoSkillUpkeepResponse struct {
	TaskID string `json:"taskId"`
	// Items is how many notes the task took.
	Items int `json:"items"`
}
