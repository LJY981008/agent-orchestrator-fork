package domain

// LADO fork: routine commands of LADO execution workers (issue #196). A LADO
// execution worker asks the developer before a command it runs all the time:
// its own ao reports and submissions, reading, building, testing and linting
// in its worktree, writing to its artifact folder. LADO answers such a
// request "allow once" itself when every piece of the command is on the
// routine list (backend/internal/ladoroutine) and records it; anything else
// still reaches the developer.
//
// The developer sees the list in the project settings and may turn it off or
// add commands of their own (ExtraCommands, a command prefix each, checked
// like the extra commands of a read-only automation, #135). An extra command
// matches a form the built-in list does not take, such as `npm run e2e` or
// `npx vitest` without `run`; it does not pass a refusal of the built-in
// list, such as a flag that runs or writes (`go test -exec`), a path outside
// the worktree or a secret file. Turning it on or
// adding a command widens what runs without a question and needs the desktop
// app's presence confirmation (LadoPresenceRoutineSettings); turning it off or
// removing a command needs none. A worker gets the settings in the
// AO_LADO_ROUTINE environment variable when it starts or resumes, so a change
// reaches a running worker at its next start.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// LadoRoutineEnv is the environment variable that carries a LADO execution
// worker's routine settings (ladoroutine.EncodeLaunch). It is set only for
// execution workers whose project has the routine list on, and removed from
// every other session.
const LadoRoutineEnv = "AO_LADO_ROUTINE"

// LadoRoutineCategory is the part of the routine list a command matched.
type LadoRoutineCategory string

// Routine categories.
const (
	// LadoRoutineAOSelf is the worker's own ao commands: reports, LADO
	// submissions, its session and PR lookups, artifacts, the browser panel and
	// its own isolated browser on local pages.
	LadoRoutineAOSelf LadoRoutineCategory = "ao_self"
	// LadoRoutineRead is reading in the worktree.
	LadoRoutineRead LadoRoutineCategory = "read"
	// LadoRoutineBuildTest is building, testing and linting in the worktree.
	LadoRoutineBuildTest LadoRoutineCategory = "build_test"
	// LadoRoutineArtifactWrite is writing into the worker's artifact folder.
	LadoRoutineArtifactWrite LadoRoutineCategory = "artifact_write"
	// LadoRoutineExtra is a command the developer added (ExtraCommands).
	LadoRoutineExtra LadoRoutineCategory = "extra"
)

// LadoRoutineCategories lists the categories in the order the settings show
// them.
var LadoRoutineCategories = []LadoRoutineCategory{
	LadoRoutineAOSelf, LadoRoutineRead, LadoRoutineBuildTest, LadoRoutineArtifactWrite, LadoRoutineExtra,
}

// Valid reports a known category.
func (c LadoRoutineCategory) Valid() bool {
	return slices.Contains(LadoRoutineCategories, c)
}

// Routine limits.
const (
	// LadoRoutineMaxExtraCommands is how many commands the developer may add.
	LadoRoutineMaxExtraCommands = 20
	// LadoAutoApprovalCommandMaxLen caps the command an auto-approval record
	// keeps, in bytes, cut at a character boundary.
	LadoAutoApprovalCommandMaxLen = 2048
	// LadoAutoApprovalRetentionDays is how long auto-approval records are
	// kept; the daemon deletes older ones once a day.
	LadoAutoApprovalRetentionDays = 30
	// LadoAutoApprovalRetention is LadoAutoApprovalRetentionDays as a duration.
	LadoAutoApprovalRetention = LadoAutoApprovalRetentionDays * 24 * time.Hour
)

// LadoAuditRoutineSettingsChanged is the audit action of a change to a
// project's routine settings.
const LadoAuditRoutineSettingsChanged = "routine.settings_changed"

// ErrLadoRoutineSettingsChanged means the stored settings no longer hash to
// the base the change was made against.
var ErrLadoRoutineSettingsChanged = errors.New("the project's routine settings changed since they were read")

// ErrLadoRoutineSettingsNeedsPresence means a change widens the stored
// settings (Widens) and came without a presence proof.
var ErrLadoRoutineSettingsNeedsPresence = errors.New("a change that widens the routine settings needs a presence proof")

// LadoRoutineSettings is a project's routine list settings. The zero value is
// the default: the list on, no extra commands.
type LadoRoutineSettings struct {
	// Disabled turns automatic approval off for the project's workers.
	Disabled bool `json:"disabled"`
	// ExtraCommands are command prefixes the developer added, matched word by
	// word against the start of a command; the rest of the command still
	// passes the path and flag checks.
	ExtraCommands []string `json:"extraCommands"`
}

// Normalized returns s with a non-nil ExtraCommands.
func (s LadoRoutineSettings) Normalized() LadoRoutineSettings {
	if s.ExtraCommands == nil {
		s.ExtraCommands = []string{}
	}
	return s
}

// Validate checks the extra commands: at most LadoRoutineMaxExtraCommands, no
// command twice, each a valid command prefix by the rules of a read-only
// automation's extra commands (#135): plain words, no shell, no git, ao, curl
// or file-changing command first, an interpreter only with its script. No
// problems means the settings may be stored. Values are taken as given; the
// caller trims them.
func (s LadoRoutineSettings) Validate() []LadoAutomationAllowanceProblem {
	var problems []LadoAutomationAllowanceProblem
	if len(s.ExtraCommands) > LadoRoutineMaxExtraCommands {
		problems = append(problems, LadoAutomationAllowanceProblem{Index: -1, Reason: LadoAllowanceProblemTooMany})
	}
	seen := make(map[string]bool, len(s.ExtraCommands))
	for i, command := range s.ExtraCommands {
		reason := LadoAllowanceProblemEmpty
		if command != "" {
			reason = validateLadoAllowanceCommand(command)
		}
		if reason != "" {
			problems = append(problems, LadoAutomationAllowanceProblem{Index: i, Field: "value", Reason: reason})
			continue
		}
		if seen[command] {
			problems = append(problems, LadoAutomationAllowanceProblem{Index: i, Field: "value", Reason: LadoAllowanceProblemDuplicate})
			continue
		}
		seen[command] = true
	}
	return problems
}

// JSON is the settings' canonical JSON, as stored: disabled, then the extra
// commands in order, "[]" for none.
func (s LadoRoutineSettings) JSON() string {
	// Only a bool and strings: Marshal cannot fail.
	b, _ := json.Marshal(s.Normalized())
	return string(b)
}

// SHA256 is the hex sha256 of the settings' canonical JSON, the base a change
// is made against.
func (s LadoRoutineSettings) SHA256() string {
	sum := sha256.Sum256([]byte(s.JSON()))
	return hex.EncodeToString(sum[:])
}

// Widens reports whether going from prev to s lets more commands run without
// a question: turning the list on, or adding a command prev did not have
// while the list is on. Only such a change needs the presence confirmation.
func (s LadoRoutineSettings) Widens(prev LadoRoutineSettings) bool {
	if s.Disabled {
		return false
	}
	if prev.Disabled {
		return true
	}
	for _, command := range s.ExtraCommands {
		if !slices.Contains(prev.ExtraCommands, command) {
			return true
		}
	}
	return false
}

// LadoRoutineSettingsSubject is the presence subject of a settings change
// (LadoPresenceRoutineSettings): "project=<id>;sha256=<SHA256 of the new
// settings>". The desktop signs the same string.
func LadoRoutineSettingsSubject(projectID ProjectID, s LadoRoutineSettings) string {
	return "project=" + string(projectID) + ";sha256=" + s.SHA256()
}

// LadoAutoApproval records one request LADO allowed without asking. Records
// outlive their session and are deleted after LadoAutoApprovalRetention.
type LadoAutoApproval struct {
	// ID is the store's id, 0 before the record is stored.
	ID        int64               `json:"id"`
	ProjectID ProjectID           `json:"projectId"`
	SessionID SessionID           `json:"sessionId"`
	Harness   AgentHarness        `json:"harness"`
	Category  LadoRoutineCategory `json:"category"`
	// Command is the command, or the tool and its path for a tool call,
	// cut to LadoAutoApprovalCommandMaxLen (ClipLadoAutoApprovalCommand).
	Command   string    `json:"command"`
	Cwd       string    `json:"cwd"`
	CreatedAt time.Time `json:"createdAt"`
}

// ClipLadoAutoApprovalCommand cuts command to at most
// LadoAutoApprovalCommandMaxLen bytes without splitting a character.
func ClipLadoAutoApprovalCommand(command string) string {
	if len(command) <= LadoAutoApprovalCommandMaxLen {
		return command
	}
	cut := LadoAutoApprovalCommandMaxLen
	for cut > 0 && !utf8.RuneStart(command[cut]) {
		cut--
	}
	return command[:cut]
}
