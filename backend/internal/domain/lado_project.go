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
	UpdatedAt   time.Time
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
