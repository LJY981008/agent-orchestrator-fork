package domain

// LADO fork: the fails of verification items per PR head (issue #126,
// docs/LJY-PRD/TDD.md §5.13), and the first-parent commits after a merge the
// review metrics read.
//
// lado_verifications keeps one record per execution and head and rewrites it
// at every computation, so a fail a later wait or pass replaced on the same
// head leaves no trace there. The verification loop keeps a fail row per
// (execution, head, item) instead: opened when the item first fails on the
// head, cleared when the item later passes, needs a confirmation or turns to
// info on the same head. A wait neither opens nor clears a row.

import (
	"slices"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// LadoVerifyItemFail is one fail of a verification item on one PR head of an
// execution. ClearedAt is nil while the fail is open; ClearedOutcome is the
// outcome that cleared it, empty while it is open. An execution, head and
// kind have at most one open row; a fail after the clearing opens a new row.
type LadoVerifyItemFail struct {
	ID                 string
	ExecutionSessionID SessionID
	PRURL              string
	HeadSHA            string
	Kind               LadoVerifyKind
	// Code is the item's fail code when the row opened.
	Code           string
	FailedAt       time.Time
	ClearedAt      *time.Time
	ClearedOutcome LadoVerifyOutcome
}

// Open reports whether the fail is not cleared yet.
func (f LadoVerifyItemFail) Open() bool {
	return f.ClearedAt == nil
}

// LadoVerifyFailClears reports whether an item outcome on the head of an open
// fail clears that fail: pass, confirm and info do; fail and wait do not.
func LadoVerifyFailClears(outcome LadoVerifyOutcome) bool {
	switch outcome {
	case LadoVerifyPass, LadoVerifyConfirm, LadoVerifyInfo:
		return true
	default:
		return false
	}
}

// ValidateOpen checks a fail about to be opened: an execution, a head, a
// known item kind and a fail time, and no clearing.
func (f LadoVerifyItemFail) ValidateOpen() error {
	switch {
	case f.ExecutionSessionID == "" || f.HeadSHA == "":
		return errors.New("LADO verify item fail: an execution and a head are required")
	case !LadoVerifyKnownKind(f.Kind):
		return errors.Errorf("LADO verify item fail: unknown verification item %q", f.Kind)
	case f.FailedAt.IsZero():
		return errors.New("LADO verify item fail: a fail time is required")
	case f.ClearedAt != nil || f.ClearedOutcome != "":
		return errors.New("LADO verify item fail: a new fail is open")
	}
	return nil
}

// LadoVerifyKnownKind reports whether kind is one of LadoVerifyKinds or an
// optional item (LadoVerifyDBChanges, LadoVerifyCompletion).
func LadoVerifyKnownKind(kind LadoVerifyKind) bool {
	return kind == LadoVerifyDBChanges || kind == LadoVerifyCompletion || slices.Contains(LadoVerifyKinds(), kind)
}

// LadoDatedCommit is one first-parent commit after a merge: its id, its
// committer time and its whole message.
type LadoDatedCommit struct {
	SHA     string
	Time    time.Time
	Message string
}

// LadoMergedCommits is what the review metrics read after one merge commit
// on a base: the base ref read (for example origin/main), its tip and the
// tip's committer time, and the first-parent commits from the merge
// (excluded) to the tip, oldest first. The base is the local remote-tracking
// ref as last fetched: nothing after TipAt is seen.
type LadoMergedCommits struct {
	BaseRef string
	TipSHA  string
	TipAt   time.Time
	Commits []LadoDatedCommit
}
