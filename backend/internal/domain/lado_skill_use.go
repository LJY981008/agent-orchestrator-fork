package domain

// LADO fork: whether LADO workers read the skills their plan named, and the
// skill notes they report (issue #236, migrations_lado/0043).
//
// A plan names skills on its steps, `(스킬: <name>)`. LADO reads each worker
// session's transcript and records, per named skill, whether the worker read
// it: a Skill tool call, a read of the skill's SKILL.md, or a shell command
// that reads it. The transcript scans (LadoSkillScan) keep where the reading
// stopped; the read records (LadoSkillReadRecord) keep one row per named
// skill even before it is read, so a skill deleted later still shows what was
// stored. LadoSkillStateOf turns them into read, not_read or unconfirmed. The
// state is shown beside the integration approval and never blocks it: it
// stays out of the verification record and its hash.
//
// Workers report skills that went wrong, skills that should exist and skills
// they read beyond the plan (LadoSkillNote). A note waits until the reporting
// session's PR is merged, then opens in the project's skill card; the
// developer dismisses it or gathers the open ones into one upkeep task, an
// ordinary LADO task. The upkeep task's merge finishes its notes, its
// cancellation opens them again.

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// LadoSkillReadState is whether a worker read a skill its plan named.
type LadoSkillReadState string

// Read states.
const (
	// LadoSkillRead means the transcript shows a successful read.
	LadoSkillRead LadoSkillReadState = "read"
	// LadoSkillNotRead means the transcript was read without a problem and
	// shows no read.
	LadoSkillNotRead LadoSkillReadState = "not_read"
	// LadoSkillUnconfirmed means LADO cannot tell: no transcript was read,
	// reading it had a problem, the skill was not on the project's list, or
	// only a command that may or may not read it names its path.
	LadoSkillUnconfirmed LadoSkillReadState = "unconfirmed"
)

// Valid reports a known read state.
func (s LadoSkillReadState) Valid() bool {
	switch s {
	case LadoSkillRead, LadoSkillNotRead, LadoSkillUnconfirmed:
		return true
	}
	return false
}

// How a read was seen in a transcript (ladoskillscan.Hit.How).
const (
	// LadoSkillHowSkillTool is a Skill tool call that names the skill.
	LadoSkillHowSkillTool = "skill_tool"
	// LadoSkillHowFileRead is a file read tool call on the skill's SKILL.md.
	LadoSkillHowFileRead = "file_read"
	// LadoSkillHowShellRead is a reading shell command (cat, sed, head, ...)
	// on the skill's SKILL.md.
	LadoSkillHowShellRead = "shell_read"
)

// ValidLadoSkillHow reports a known way a read was seen, or "" for none.
func ValidLadoSkillHow(how string) bool {
	switch how {
	case "", LadoSkillHowSkillTool, LadoSkillHowFileRead, LadoSkillHowShellRead:
		return true
	}
	return false
}

// LadoSkillScan is how far LADO read one transcript file of a session.
type LadoSkillScan struct {
	SessionID SessionID
	// SourcePath is the transcript file.
	SourcePath string
	// State is the scanner's resume state as JSON (ladoskillscan.State): the
	// offset and the calls still waiting for their result. Empty stores {}.
	State json.RawMessage
	// Problem says why the transcript could not be judged, such as a file
	// that could not be read or held no tool call LADO understood; "" when
	// there was none. A problem makes the session's unread skills
	// unconfirmed.
	Problem   string
	ScannedAt time.Time
}

// LadoSkillReadRecord is one skill a session was to read, or reported it
// read beyond the plan, and whether it read it.
type LadoSkillReadRecord struct {
	SessionID SessionID
	// Skill is the name the plan or the report wrote.
	Skill string
	// Listed reports that the name was on the project's skill list when the
	// record was last saved.
	Listed bool
	// SkillPath is the SKILL.md the worker read, repository-relative; "" when
	// it read none.
	SkillPath string
	// How is how the read was seen (LadoSkillHowSkillTool, ...); "" when
	// none was.
	How string
	// Ambiguous reports that a command named the skill's path but LADO could
	// not tell whether it read it.
	Ambiguous bool
	// ReadAt is when the first read was seen; zero when none was. Once set it
	// stays: a later scan never clears it.
	ReadAt time.Time
}

// LadoSkillStateOf is a skill's read state from its record and the
// session's transcript scans, in this order: a record with a read is read; no
// record, a name not on the list, an ambiguous command, no scan at all or a
// scan with a problem is unconfirmed; anything else is not_read.
func LadoSkillStateOf(record *LadoSkillReadRecord, scans []LadoSkillScan) LadoSkillReadState {
	if record != nil && !record.ReadAt.IsZero() {
		return LadoSkillRead
	}
	if record == nil || !record.Listed || record.Ambiguous || len(scans) == 0 {
		return LadoSkillUnconfirmed
	}
	for _, scan := range scans {
		if scan.Problem != "" {
			return LadoSkillUnconfirmed
		}
	}
	return LadoSkillNotRead
}

// LadoSkillNoteKind is what a skill note reports.
type LadoSkillNoteKind string

// Note kinds.
const (
	// LadoSkillNoteUpdate is a skill that says something wrong: Wrong is the
	// wrong statement, Right what is true now.
	LadoSkillNoteUpdate LadoSkillNoteKind = "update"
	// LadoSkillNoteCandidate is a skill that should exist: Skill is the
	// proposed name, Wrong the behaviour it would hold, Right empty.
	LadoSkillNoteCandidate LadoSkillNoteKind = "candidate"
	// LadoSkillNoteExtra is a skill the worker read beyond the plan. It stays
	// waiting, is never listed or counted, and only names a skill the skill
	// use block shows.
	LadoSkillNoteExtra LadoSkillNoteKind = "extra"
)

// Valid reports a known kind.
func (k LadoSkillNoteKind) Valid() bool {
	switch k {
	case LadoSkillNoteUpdate, LadoSkillNoteCandidate, LadoSkillNoteExtra:
		return true
	}
	return false
}

// LadoSkillNoteState is where a skill note stands.
type LadoSkillNoteState string

// Note states.
const (
	// LadoSkillNoteWaiting is a note whose session's PR is not merged yet. A
	// newer evidence file of the session replaces its waiting notes.
	LadoSkillNoteWaiting LadoSkillNoteState = "waiting"
	// LadoSkillNoteOpen is a note of a merged PR, listed in the skill card.
	LadoSkillNoteOpen LadoSkillNoteState = "open"
	// LadoSkillNoteAssigned is a note an upkeep task took
	// (AssignedTaskID).
	LadoSkillNoteAssigned LadoSkillNoteState = "assigned"
	// LadoSkillNoteDone is a note whose upkeep task was merged.
	LadoSkillNoteDone LadoSkillNoteState = "done"
	// LadoSkillNoteDismissed is a note the developer closed.
	LadoSkillNoteDismissed LadoSkillNoteState = "dismissed"
	// LadoSkillNoteDropped is a note whose PR was closed or whose task was
	// cancelled before it merged.
	LadoSkillNoteDropped LadoSkillNoteState = "dropped"
)

// Valid reports a known state.
func (s LadoSkillNoteState) Valid() bool {
	switch s {
	case LadoSkillNoteWaiting, LadoSkillNoteOpen, LadoSkillNoteAssigned,
		LadoSkillNoteDone, LadoSkillNoteDismissed, LadoSkillNoteDropped:
		return true
	}
	return false
}

// ladoSkillNoteMoves are the moves a note may make: a merged PR opens a
// waiting note and a closed one drops it; the developer dismisses an open
// note or gives it to an upkeep task; the upkeep task's merge finishes it and
// its cancellation opens it again.
var ladoSkillNoteMoves = map[LadoSkillNoteState][]LadoSkillNoteState{
	LadoSkillNoteWaiting:  {LadoSkillNoteOpen, LadoSkillNoteDropped},
	LadoSkillNoteOpen:     {LadoSkillNoteDismissed, LadoSkillNoteAssigned},
	LadoSkillNoteAssigned: {LadoSkillNoteDone, LadoSkillNoteOpen},
}

// CanMoveTo reports whether a note in state s may move to state to.
func (s LadoSkillNoteState) CanMoveTo(to LadoSkillNoteState) bool {
	return slices.Contains(ladoSkillNoteMoves[s], to)
}

// LadoSkillNoteID identifies a skill note.
type LadoSkillNoteID int64

// LadoSkillNote is one skill note a worker reported. A session has at most
// one note of a kind, repository, skill and wrong statement.
type LadoSkillNote struct {
	ID        LadoSkillNoteID
	ProjectID ProjectID
	// TaskID is the LADO task of the session that reported it.
	TaskID    LadoTaskID
	SessionID SessionID
	Kind      LadoSkillNoteKind
	// Repo is the repository of the skill (#239): "" for a single-repository
	// project and for a workspace note whose repository LADO could not tell,
	// LadoSkillRepoRoot for a workspace's root folder, otherwise the
	// workspace child's folder (WorkspaceRepoRecord.RelativePath).
	Repo string
	// Skill is the skill's name, or the proposed name of a candidate.
	Skill string
	// Wrong is the wrong statement of an update, or what a candidate would
	// cover; "" for an extra read.
	Wrong string
	// Right is what is true now, for an update; "" otherwise.
	Right string
	State LadoSkillNoteState
	// AssignedTaskID is the upkeep task that took the note; "" before.
	AssignedTaskID LadoTaskID
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Validate checks what the store needs of a reported note: its project,
// task, session, a known kind and a skill name.
func (n LadoSkillNote) Validate() error {
	switch {
	case n.ProjectID == "" || n.TaskID == "" || n.SessionID == "":
		return errors.New("a LADO skill note needs a project, a task and a session")
	case !n.Kind.Valid():
		return errors.Errorf("unknown LADO skill note kind %q", n.Kind)
	case strings.TrimSpace(n.Skill) == "":
		return errors.New("a LADO skill note needs a skill name")
	}
	return nil
}

// LadoSkillUse is one named skill of a session as the skill use block shows
// it.
type LadoSkillUse struct {
	Name string
	// Repo is the skill's repository (LadoSkillNote.Repo's values); "" for a
	// single-repository project or a name LADO could not place (#239).
	Repo string
	// Path is the SKILL.md read, or "" when none was.
	Path  string
	State LadoSkillReadState
	// How is how the read was seen; "" when none was.
	How string
	// ReadAt is when it was read; zero when it was not.
	ReadAt time.Time
}

// LadoSkillUseExtra is a skill a session reported reading beyond its plan.
type LadoSkillUseExtra struct {
	Name string
	// Repo is the skill's repository, as LadoSkillUse.Repo (#239).
	Repo  string
	State LadoSkillReadState
}

// LadoSkillUseSession is the skill use of one session of an execution.
type LadoSkillUseSession struct {
	SessionID SessionID
	// Role is the session's role (LadoRoleSingle, LadoRolePart, ...).
	Role string
	// PartID is a part worker's part; "" otherwise.
	PartID string
	// ScannedAt is when its transcript was last read; zero when never.
	ScannedAt time.Time
	// Problem says why its transcript could not be judged; "" when it
	// could.
	Problem string
	Skills  []LadoSkillUse
	Extra   []LadoSkillUseExtra
}

// LadoSkillUseView is the skill use of an execution: every session of the
// same plan approval. It has no session when the plan named no skill and no
// session reported an extra one, and for a workspace project.
type LadoSkillUseView struct {
	Sessions []LadoSkillUseSession
}

// LadoSkillOpenNote is an open note as the skill card lists it.
type LadoSkillOpenNote struct {
	LadoSkillNote
	// IssueRef is the issue of the note's task, such as
	// github:owner/repo#12; "" when it has none.
	IssueRef string
}

// LadoSkillNotesView is a project's skill notes as the skill card shows
// them.
type LadoSkillNotesView struct {
	// Open lists the open notes, oldest first.
	Open []LadoSkillOpenNote
	// Waiting counts the update and candidate notes whose PR is not merged
	// yet.
	Waiting int
	// UpkeepTaskID is the open upkeep task, "" when there is none.
	UpkeepTaskID LadoTaskID
	// Repos is the workspace's notes by repository (#239); empty for a
	// single-repository project, which uses the fields above.
	Repos []LadoSkillNoteRepo
	// Unread are the workspace's repositories whose skills LADO could not
	// read (LadoSkillList.Unread).
	Unread []string
}

// The reasons a workspace repository's notes cannot go to an upkeep task
// (LadoSkillNoteRepo.Blocked).
const (
	// LadoSkillNoteRepoRoot: the workspace's root folder, which has no
	// tracker of its own.
	LadoSkillNoteRepoRoot = "root"
	// LadoSkillNoteRepoNoOrigin: the child has no origin LADO can file an
	// issue in.
	LadoSkillNoteRepoNoOrigin = "no_origin"
	// LadoSkillNoteRepoUnread: LADO could not read the child's skills.
	LadoSkillNoteRepoUnread = "unread"
	// LadoSkillNoteRepoUnknown: the notes name no repository, or one the
	// workspace no longer registers.
	LadoSkillNoteRepoUnknown = "unknown_repo"
)

// LadoSkillNoteRepo is one workspace repository's notes as the skill card
// shows them.
type LadoSkillNoteRepo struct {
	// Repo is the repository, as LadoSkillNote.Repo; "" holds the notes whose
	// repository LADO could not tell.
	Repo string
	// Open and Waiting count the repository's open, and waiting, update and
	// candidate notes.
	Open, Waiting int
	// UpkeepTaskID is the repository's open upkeep task, "" when there is
	// none.
	UpkeepTaskID LadoTaskID
	// Blocked is why the repository's notes cannot go to an upkeep task
	// (LadoSkillNoteRepoRoot, ...); "" when they can.
	Blocked string
}

// LadoSkillUpkeepResult is the upkeep task a request created and how many
// notes it took.
type LadoSkillUpkeepResult struct {
	TaskID LadoTaskID
	Items  int
}

// Errors of the skill notes.
var (
	// ErrLadoSkillUpkeepOpen means the project has an upkeep task that is not
	// finished yet: one at a time.
	ErrLadoSkillUpkeepOpen = errors.New("LADO skill upkeep task is already open")
	// ErrLadoSkillNotesEmpty means the project has no open skill note to
	// gather.
	ErrLadoSkillNotesEmpty = errors.New("LADO project has no open skill note")
	// ErrLadoSkillNoteNotFound means no note of the project has that id, or
	// it is not open.
	ErrLadoSkillNoteNotFound = errors.New("LADO skill note not found")
)
