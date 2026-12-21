package domain

import "time"

// LadoFinishedWorker is a part or merge worker that still runs although its
// newest report is done, with what decides whether LADO may close it (#216).
// Every fact comes from the store, so a daemon that restarted decides the
// same.
type LadoFinishedWorker struct {
	SessionID      SessionID
	TaskID         LadoTaskID
	PlanApprovalID LadoPlanApprovalID
	// Role is LadoRolePart or LadoRoleMerge.
	Role string
	// PartID is empty for a resolve worker, which merges a PR's base.
	PartID string
	// PartState, PartSessionID and PartMergeSessionID are the part's now, and
	// empty when the worker has no part.
	PartState          LadoPartState
	PartSessionID      SessionID
	PartMergeSessionID SessionID
	// Resolve is true while a PR resolve names this session as its newest
	// worker; ResolveState and ResolveAttempts are then the resolve's.
	Resolve         bool
	ResolveState    LadoResolveState
	ResolveAttempts int
	// FirstDoneAt is when the worker first reported done.
	FirstDoneAt time.Time
	Activity    ActivityState
	// CleanupGeneration rises when a terminated session is opened again.
	CleanupGeneration int64
	// LatestUserPromptAt and LatestInteractionAt are when a person and when
	// another session last wrote to the worker, zero when none did. What LADO
	// itself sends raises neither.
	LatestUserPromptAt  time.Time
	LatestInteractionAt time.Time
}

// MayClose reports whether LADO may close the worker: LADO has no more use
// for it, nobody took it up after it first reported done, and it rests.
// closing says that LADO already decided to close it and failed, which is
// the only thing that tells a done part's worker apart from one whose part
// still waits for its review.
//
// The times are compared with the first done report, not the newest: a
// person who gave the worker more to do keeps it after it reports done again.
func (w LadoFinishedWorker) MayClose(closing bool) bool {
	return w.released(closing) && !w.takenUp() && w.rests()
}

// released reports whether LADO no longer uses the worker.
func (w LadoFinishedWorker) released(closing bool) bool {
	switch {
	case w.Role == LadoRolePart:
		if w.PartSessionID != "" && w.PartSessionID != w.SessionID {
			return true
		}
		switch w.PartState {
		case LadoPartMerging, LadoPartConflict, LadoPartMerged:
			return true
		case LadoPartWaiting:
			// Its attempt failed: the part waits for a new worker, which may
			// itself wait for this one's slot.
			return true
		case LadoPartDone:
			return closing
		}
		// A failed part keeps its worker: a person may look into it.
		return false
	case w.Role == LadoRoleMerge && w.PartID != "":
		// A conflict without a merge worker is one whose worker's attempt
		// failed: the next one may wait for this one's slot. A new worker is
		// never seen here before the part names it, for one transaction
		// writes both.
		return w.PartState == LadoPartMerged ||
			(w.PartMergeSessionID != w.SessionID && (w.PartMergeSessionID != "" || w.PartState == LadoPartConflict))
	case w.Role == LadoRoleMerge:
		return !w.Resolve || w.ResolveState == LadoResolveNone ||
			(w.ResolveState == LadoResolveNeedsHuman && w.ResolveAttempts >= LadoMaxResolveAttempts)
	}
	return false
}

// takenUp reports whether a person or an orchestrator opened the worker
// again or wrote to it since it first reported done.
func (w LadoFinishedWorker) takenUp() bool {
	since := func(at time.Time) bool { return !at.IsZero() && !at.Before(w.FirstDoneAt) }
	return w.CleanupGeneration > 0 || since(w.LatestUserPromptAt) || since(w.LatestInteractionAt)
}

// rests reports whether the worker's agent neither works nor waits for a
// decision.
func (w LadoFinishedWorker) rests() bool {
	switch w.Activity {
	case ActivityIdle, ActivityWaitingInput, ActivityExited:
		return true
	}
	return false
}
