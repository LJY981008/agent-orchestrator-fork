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
	Name  string `json:"name"`
	State string `json:"state" enum:"read,not_read,unconfirmed"`
}

// LadoSkillNotesResponse is a project's open skill notes, the number still
// waiting for their PR to be approved, and the open upkeep task, if any.
type LadoSkillNotesResponse struct {
	Open    []LadoSkillNoteBody `json:"open"`
	Waiting int                 `json:"waiting"`
	// UpkeepTaskID is the open upkeep task; omitted when there is none.
	UpkeepTaskID string `json:"upkeepTaskId,omitempty"`
}

// LadoSkillNoteBody is one open skill note: a skill to fix (update) or a
// skill to make (candidate).
type LadoSkillNoteBody struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind" enum:"update,candidate"`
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

// LadoSkillUpkeepResponse is the upkeep task made from the open notes.
type LadoSkillUpkeepResponse struct {
	TaskID string `json:"taskId"`
	// Items is how many notes the task took.
	Items int `json:"items"`
}
