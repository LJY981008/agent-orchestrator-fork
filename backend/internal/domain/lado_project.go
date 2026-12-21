package domain

import "time"

// LadoProjectSettings are LADO's own settings for one project
// (docs/LJY-PRD/TDD.md §4.2). They live in lado_project_settings, not in
// projects.config, because AO replaces that JSON as a whole. A project without
// stored settings has LADO mode off.
type LadoProjectSettings struct {
	ProjectID ProjectID
	// LadoMode puts the project's workers under the worker gate (TDD §6).
	LadoMode bool
	// MaxConcurrent caps the executions that run at once in the project:
	// LadoDefaultProjectMaxConcurrent until it sets one.
	MaxConcurrent int
	// CheckCommands are the commands LADO runs on each PR head in the
	// execution's worktree (docs/LJY-PRD/TDD.md §8.2), at most
	// LadoCheckCommandsMax, and CheckTimeoutMinutes the time limit of each,
	// LadoCheckTimeoutMin to LadoCheckTimeoutMax (LadoCheckTimeoutDefault
	// until it sets one).
	CheckCommands       []LadoCheckCommand
	CheckTimeoutMinutes int
	// OverlapWait holds a task back while a live run of another task of the
	// project may touch the same files (docs/LJY-PRD/TDD.md §5.4), and
	// OverlapIgnore lists the globs whose overlap does not count; nil means
	// LadoDefaultOverlapIgnore. New projects have OverlapWait off (#101);
	// a project that turned it on keeps it.
	OverlapWait   bool
	OverlapIgnore []string
	// ReviewStart is when LADO starts its AO review round on a PR head
	// (#107, docs/LJY-PRD/TDD.md §8.5): with the checks (the default) or
	// after them. Empty reads as LadoReviewStartWithChecks.
	ReviewStart LadoReviewStart
	// OrchestratorAutoClear is when the project's orchestrator chat writes
	// the project memo and clears itself before a human message (#186).
	OrchestratorAutoClear LadoOrchestratorAutoClear
	// BrowserRoles is which execution workers may open the isolated browser
	// (#193). The zero value leaves it on for all three roles.
	BrowserRoles LadoBrowserRoles
	UpdatedAt    time.Time
}

// LadoOrchestratorAutoClear says when a LADO-mode project's orchestrator
// chat clears itself before a human message (#186, docs/LJY-PRD/TDD.md
// "Orchestrator auto clear"): when it is on, the chat has been idle for
// longer than IdleMinutes since its last turn and its context holds more
// than ContextTokens tokens.
type LadoOrchestratorAutoClear struct {
	Enabled       bool
	IdleMinutes   int
	ContextTokens int64
}

// The orchestrator auto clear's defaults and ranges; the table's CHECKs
// match (migrations_lado/0038).
const (
	LadoOrchestratorAutoClearDefaultIdleMinutes   = 60
	LadoOrchestratorAutoClearMinIdleMinutes       = 5
	LadoOrchestratorAutoClearMaxIdleMinutes       = 1440
	LadoOrchestratorAutoClearDefaultContextTokens = 80000
	LadoOrchestratorAutoClearMinContextTokens     = 10000
	LadoOrchestratorAutoClearMaxContextTokens     = 2000000
)

// DefaultLadoOrchestratorAutoClear is the setting of a project that has not
// changed it: on, 60 minutes and 80,000 tokens.
func DefaultLadoOrchestratorAutoClear() LadoOrchestratorAutoClear {
	return LadoOrchestratorAutoClear{
		Enabled:       true,
		IdleMinutes:   LadoOrchestratorAutoClearDefaultIdleMinutes,
		ContextTokens: LadoOrchestratorAutoClearDefaultContextTokens,
	}
}

// Valid says both limits are inside their ranges. The limits must be valid
// even while the setting is off, so turning it on keeps a usable value.
func (a LadoOrchestratorAutoClear) Valid() bool {
	return a.IdleMinutes >= LadoOrchestratorAutoClearMinIdleMinutes &&
		a.IdleMinutes <= LadoOrchestratorAutoClearMaxIdleMinutes &&
		a.ContextTokens >= LadoOrchestratorAutoClearMinContextTokens &&
		a.ContextTokens <= LadoOrchestratorAutoClearMaxContextTokens
}

// LadoReviewStart is when LADO starts its AO review round on a PR head
// (#107). With LadoReviewStartWithChecks it waits only for the commit
// message and path checks and runs the review alongside the required CI
// checks and the check commands; with LadoReviewStartAfterChecks it waits
// for every check to pass first, as before #107.
type LadoReviewStart string

// The review starts.
const (
	// LadoReviewStartWithChecks starts the review alongside the CI and the
	// check commands; the default.
	LadoReviewStartWithChecks LadoReviewStart = "with_checks"
	// LadoReviewStartAfterChecks starts the review once every check passed.
	LadoReviewStartAfterChecks LadoReviewStart = "after_checks"
)

// Valid says the value is one of the review starts.
func (s LadoReviewStart) Valid() bool {
	return s == LadoReviewStartWithChecks || s == LadoReviewStartAfterChecks
}

// OrDefault reads an empty or unknown value as LadoReviewStartWithChecks.
func (s LadoReviewStart) OrDefault() LadoReviewStart {
	if s == LadoReviewStartAfterChecks {
		return s
	}
	return LadoReviewStartWithChecks
}

// OverlapIgnoreOrDefault returns the project's ignore globs, or the defaults
// while it set none.
func (s LadoProjectSettings) OverlapIgnoreOrDefault() []string {
	if s.OverlapIgnore == nil {
		return LadoDefaultOverlapIgnore
	}
	return s.OverlapIgnore
}
