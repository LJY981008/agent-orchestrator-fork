package domain

// LADO fork: approval bundles (issue #141,
// docs/LJY-PRD/adr/0021-approval-bundles.md). An orchestrator proposes a set
// of plan revisions in stages; the developer approves the ones they keep with
// one presence proof from the chat card, and a revision of stage k starts
// only after the tasks of the bundle's earlier stages and of its after list
// merged.

import (
	"fmt"
	"slices"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// LadoApprovalBundleID identifies an approval bundle.
type LadoApprovalBundleID string

// LadoApprovalBundleState is where a bundle stands.
type LadoApprovalBundleState string

// Bundle states. A proposal stays proposed until the developer approves or
// dismisses it, or the same orchestrator proposes again (superseded).
const (
	LadoApprovalBundleProposed   LadoApprovalBundleState = "proposed"
	LadoApprovalBundleApproved   LadoApprovalBundleState = "approved"
	LadoApprovalBundleDismissed  LadoApprovalBundleState = "dismissed"
	LadoApprovalBundleSuperseded LadoApprovalBundleState = "superseded"
)

// Bundle limits.
const (
	// LadoApprovalBundleMaxItems caps the revisions of one bundle, and so
	// the approvals one presence proof signs.
	LadoApprovalBundleMaxItems = 20
	// LadoApprovalBundleMaxNoteRunes caps the orchestrator's note.
	LadoApprovalBundleMaxNoteRunes = 2000
	// LadoApprovalBundleMaxAfter caps the tasks a bundle waits for besides
	// its own.
	LadoApprovalBundleMaxAfter = 20
)

// LadoApprovalBundle is one proposal of revisions to approve together.
type LadoApprovalBundle struct {
	ID        LadoApprovalBundleID
	ProjectID ProjectID
	// OrchestratorSessionID is the orchestrator that proposed it, as the
	// caller named it (ADR 0021: the same limit as relays).
	OrchestratorSessionID SessionID
	Note                  string
	// After are tasks outside the bundle that every approved item waits
	// for, such as ones already running.
	After        []LadoTaskID
	State        LadoApprovalBundleState
	SupersededBy LadoApprovalBundleID
	CreatedAt    time.Time
	// DecidedAt is when it was approved, dismissed or superseded.
	DecidedAt  time.Time
	ProofNonce string
	Items      []LadoApprovalBundleItem
	// SupersededCount is how many earlier proposals this one replaced;
	// filled on reads.
	SupersededCount int
}

// LadoApprovalBundleItem is one revision of a bundle at its stage. The
// revision and sha256 are pinned when the bundle is proposed.
type LadoApprovalBundleItem struct {
	BundleID       LadoApprovalBundleID
	Position       int
	TaskID         LadoTaskID
	RevisionID     LadoPlanRevisionID
	RevisionSHA256 string
	// Stage starts at 1. An item of stage k waits for the tasks of every
	// item of an earlier stage.
	Stage int
	// ApprovalID is the approval the bundle's approval made of this item;
	// empty for an item the developer left out.
	ApprovalID LadoPlanApprovalID
}

// LadoApprovalBundleChoice is one item the developer approves, at the stage
// they chose.
type LadoApprovalBundleChoice struct {
	RevisionID LadoPlanRevisionID
	Stage      int
}

// LadoBundleItemApproval is one approval a bundle's approval writes: the
// item at Position, its approval, rule snapshot, queue entry and plan.approved
// audit event, and the tasks it waits for.
type LadoBundleItemApproval struct {
	Position int
	Approval LadoPlanApproval
	Snapshot LadoPolicySnapshot
	Entry    LadoQueueEntry
	Event    LadoAuditEvent
	Waits    []LadoTaskID
}

// Error codes of approval bundles.
const (
	LadoBundleNotFound             = "LADO_BUNDLE_NOT_FOUND"
	LadoBundleInvalid              = "LADO_BUNDLE_INVALID"
	LadoBundleEmpty                = "LADO_BUNDLE_EMPTY"
	LadoBundleTooMany              = "LADO_BUNDLE_TOO_MANY"
	LadoBundleNoteTooLong          = "LADO_BUNDLE_NOTE_TOO_LONG"
	LadoBundleStageInvalid         = "LADO_BUNDLE_STAGE_INVALID"
	LadoBundleDuplicateTask        = "LADO_BUNDLE_DUPLICATE_TASK"
	LadoBundleNotProposed          = "LADO_BUNDLE_NOT_PROPOSED"
	LadoBundleItemUnknown          = "LADO_BUNDLE_ITEM_UNKNOWN"
	LadoBundleWaitUnknown          = "LADO_BUNDLE_WAIT_UNKNOWN"
	LadoBundleWaitTaskInvalid      = "LADO_BUNDLE_WAIT_TASK_INVALID"
	LadoBundleWaitCycle            = "LADO_BUNDLE_WAIT_CYCLE"
	LadoBundleNotOrchestrator      = "LADO_BUNDLE_NOT_ORCHESTRATOR"
	LadoBundleTerminalOrchestrator = "LADO_BUNDLE_TERMINAL_ORCHESTRATOR"
	LadoBundleNotLadoProject       = "LADO_BUNDLE_NOT_LADO_PROJECT"
	LadoBundleTaskNotApprovable    = "LADO_BUNDLE_TASK_NOT_APPROVABLE"
	LadoBundleTaskNotFound         = "LADO_BUNDLE_TASK_NOT_FOUND"
	LadoBundleTaskAmbiguous        = "LADO_BUNDLE_TASK_AMBIGUOUS"
	LadoBundleLoadFailed           = "LADO_BUNDLE_LOAD_FAILED"
	LadoBundleSaveFailed           = "LADO_BUNDLE_SAVE_FAILED"
	LadoBundleApproveFailed        = "LADO_BUNDLE_APPROVE_FAILED"
)

// Audit actions of approval bundles.
const (
	LadoBundleAuditProposed   = "plan.bundle_proposed"
	LadoBundleAuditSuperseded = "plan.bundle_superseded"
	LadoBundleAuditApproved   = "plan.bundle_approved"
	LadoBundleAuditDismissed  = "plan.bundle_dismissed"
)

// ErrLadoBundleNotProposed means the bundle was approved, dismissed or
// superseded already.
var ErrLadoBundleNotProposed = errors.New("the approval bundle is no longer a proposal")

// ErrLadoBundleWaitCycle means approving would make tasks wait for each other
// through the waits of approvals already given.
var ErrLadoBundleWaitCycle = errors.New("the approval bundle's waits would form a cycle")

// LadoApprovalBundleItemsError is a bundle's items breaking a rule, with the
// error code the API answers with.
type LadoApprovalBundleItemsError struct {
	Code    string
	Message string
}

func (e *LadoApprovalBundleItemsError) Error() string { return e.Message }

// ValidateLadoApprovalBundleItems checks a proposal's items: at least one, at
// most LadoApprovalBundleMaxItems, stages from 1 without an empty one, and no
// task twice.
func ValidateLadoApprovalBundleItems(items []LadoApprovalBundleItem) error {
	switch {
	case len(items) == 0:
		return &LadoApprovalBundleItemsError{Code: LadoBundleEmpty, Message: "Name at least one task to approve."}
	case len(items) > LadoApprovalBundleMaxItems:
		return &LadoApprovalBundleItemsError{Code: LadoBundleTooMany,
			Message: fmt.Sprintf("A bundle holds at most %d tasks.", LadoApprovalBundleMaxItems)}
	}
	seen := map[LadoTaskID]bool{}
	stages := map[int]bool{}
	top := 0
	for _, item := range items {
		if item.Stage < 1 || item.Stage > LadoApprovalBundleMaxItems {
			return &LadoApprovalBundleItemsError{Code: LadoBundleStageInvalid,
				Message: fmt.Sprintf("Stages are numbered from 1 to %d.", LadoApprovalBundleMaxItems)}
		}
		if item.TaskID == "" {
			return &LadoApprovalBundleItemsError{Code: LadoBundleInvalid, Message: "Every item needs a task."}
		}
		if seen[item.TaskID] {
			return &LadoApprovalBundleItemsError{Code: LadoBundleDuplicateTask,
				Message: fmt.Sprintf("Task %s appears more than once.", item.TaskID)}
		}
		seen[item.TaskID] = true
		stages[item.Stage] = true
		top = max(top, item.Stage)
	}
	for stage := 1; stage <= top; stage++ {
		if !stages[stage] {
			return &LadoApprovalBundleItemsError{Code: LadoBundleStageInvalid,
				Message: fmt.Sprintf("Stage %d has no task; number the stages without a gap.", stage)}
		}
	}
	return nil
}

// LadoApprovalBundleWaits returns, for each item the developer approves, the
// tasks it waits for: the bundle's after tasks and the tasks of every bundle
// item of an earlier stage, approved or not, without the item's own task,
// less dropWaits (decision 3 of the #141 plan). An item left out, or one that
// cannot be approved, still holds the later stages back; only the developer
// naming its task in dropWaits lets them go. Stages are the developer's
// choices for the approved items and the bundle's for the others. The result
// follows approve's order; each list is after first, then by stage and
// position, without duplicates. A choice naming no item of items gets no
// waits.
func LadoApprovalBundleWaits(items []LadoApprovalBundleItem, after []LadoTaskID, approve []LadoApprovalBundleChoice, dropWaits []LadoTaskID) [][]LadoTaskID {
	chosen := make(map[LadoPlanRevisionID]int, len(approve))
	for _, c := range approve {
		chosen[c.RevisionID] = c.Stage
	}
	type staged struct {
		task     LadoTaskID
		stage    int
		position int
	}
	all := make([]staged, 0, len(items))
	taskOf := make(map[LadoPlanRevisionID]LadoTaskID, len(items))
	for _, item := range items {
		stage := item.Stage
		if s, ok := chosen[item.RevisionID]; ok {
			stage = s
		}
		all = append(all, staged{task: item.TaskID, stage: stage, position: item.Position})
		taskOf[item.RevisionID] = item.TaskID
	}
	slices.SortStableFunc(all, func(a, b staged) int {
		if a.stage != b.stage {
			return a.stage - b.stage
		}
		return a.position - b.position
	})
	out := make([][]LadoTaskID, len(approve))
	for i, c := range approve {
		self, ok := taskOf[c.RevisionID]
		if !ok {
			out[i] = []LadoTaskID{}
			continue
		}
		waits := []LadoTaskID{}
		add := func(task LadoTaskID) {
			if task == "" || task == self || slices.Contains(dropWaits, task) || slices.Contains(waits, task) {
				return
			}
			waits = append(waits, task)
		}
		for _, task := range after {
			add(task)
		}
		for _, other := range all {
			if other.stage < c.Stage {
				add(other.task)
			}
		}
		out[i] = waits
	}
	return out
}

// LadoBundleWaitReaches reports whether following the waits of valid
// approvals from start reaches a task of targets, the walk that refuses wait
// cycles (decision 5 of the #141 plan). waitsOf returns the tasks one task's
// valid approval waits for. Each task is visited once. It returns the path
// from the first start task to the target it reached, or nil.
func LadoBundleWaitReaches(start []LadoTaskID, targets map[LadoTaskID]bool, waitsOf func(LadoTaskID) ([]LadoTaskID, error)) ([]LadoTaskID, error) {
	visited := map[LadoTaskID]bool{}
	type step struct {
		task LadoTaskID
		path []LadoTaskID
	}
	queue := make([]step, 0, len(start))
	for _, task := range start {
		queue = append(queue, step{task: task, path: []LadoTaskID{task}})
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if targets[cur.task] {
			return cur.path, nil
		}
		if visited[cur.task] {
			continue
		}
		visited[cur.task] = true
		next, err := waitsOf(cur.task)
		if err != nil {
			return nil, err
		}
		for _, task := range next {
			if !visited[task] {
				queue = append(queue, step{task: task, path: append(slices.Clone(cur.path), task)})
			}
		}
	}
	return nil, nil
}
