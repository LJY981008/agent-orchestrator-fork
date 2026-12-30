package domain

import "time"

// LADO fork (#280): whose turn a LADO task is, why, and what lets it go on.
// The daemon derives it at read time from facts it already keeps; the task
// card and the "my turn" list read the same verdict.

// LadoTurnOwner is who moves a task on next.
type LadoTurnOwner string

// Turn owners. LADO is Orchestrator itself, working on its own.
const (
	LadoTurnDeveloper    LadoTurnOwner = "developer"
	LadoTurnWorker       LadoTurnOwner = "worker"
	LadoTurnCI           LadoTurnOwner = "ci"
	LadoTurnReview       LadoTurnOwner = "review"
	LadoTurnOtherTask    LadoTurnOwner = "other_task"
	LadoTurnAccountLimit LadoTurnOwner = "account_limit"
	LadoTurnLADO         LadoTurnOwner = "lado"
)

// LadoTurnUnblock is what lets the task go on.
type LadoTurnUnblock string

// Unblock conditions.
const (
	LadoUnblockApprovePlan        LadoTurnUnblock = "approve_plan"
	LadoUnblockRetryPlan          LadoTurnUnblock = "retry_plan"
	LadoUnblockReviewAgain        LadoTurnUnblock = "review_again"
	LadoUnblockClearBlock         LadoTurnUnblock = "clear_block"
	LadoUnblockApproveIntegration LadoTurnUnblock = "approve_integration"
	LadoUnblockMerge              LadoTurnUnblock = "merge"
	LadoUnblockAnswer             LadoTurnUnblock = "answer"
	LadoUnblockRestartTask        LadoTurnUnblock = "restart_task"
	LadoUnblockResolveConflict    LadoTurnUnblock = "resolve_conflict"
	LadoUnblockCheckCompletion    LadoTurnUnblock = "check_completion"
	LadoUnblockAddDBSecret        LadoTurnUnblock = "add_db_secret" //nolint:gosec // G101: an unblock code, not a credential.
	LadoUnblockApplyDBChange      LadoTurnUnblock = "apply_db_change"
	LadoUnblockCheckDBChange      LadoTurnUnblock = "check_db_change"
	LadoUnblockFreeDisk           LadoTurnUnblock = "free_disk"
	LadoUnblockTurnOnLADO         LadoTurnUnblock = "turn_on_lado"
	LadoUnblockCheckPullRequest   LadoTurnUnblock = "check_pull_request"
	LadoUnblockWorkerFinishes     LadoTurnUnblock = "worker_finishes"
	LadoUnblockCIFinishes         LadoTurnUnblock = "ci_finishes"
	LadoUnblockReviewFinishes     LadoTurnUnblock = "review_finishes"
	LadoUnblockOtherTaskFinishes  LadoTurnUnblock = "other_task_finishes"
	LadoUnblockAccountLimitResets LadoTurnUnblock = "account_limit_resets"
	LadoUnblockAutomatic          LadoTurnUnblock = "automatic"
)

// Reasons only a turn gives: a question stops the task, a plan is being
// written, or the plan request failed.
const (
	LadoTurnAskOpen           = "ask_open"
	LadoTurnPlanWriting       = "plan_writing"
	LadoTurnPlanRequestFailed = "plan_request_failed"
)

// LadoMyTurnKind is the kind of a row of the "my turn" list.
type LadoMyTurnKind string

// The kinds of "my turn" rows.
const (
	LadoMyTurnPlanApproval        LadoMyTurnKind = "plan_approval"
	LadoMyTurnPlanBundle          LadoMyTurnKind = "plan_bundle"
	LadoMyTurnIntegrationApproval LadoMyTurnKind = "integration_approval"
	LadoMyTurnMergeRow            LadoMyTurnKind = "merge"
	LadoMyTurnDBChange            LadoMyTurnKind = "db_change"
	LadoMyTurnAsk                 LadoMyTurnKind = "ask"
	LadoMyTurnAttention           LadoMyTurnKind = "attention"
)

// LadoAuditMyTurnHandled records that the developer made a decision from the
// "my turn" list. It is a measurement, never a permission or an approval.
const LadoAuditMyTurnHandled = "my_turn.handled"

// Error codes of the "my turn" handled record.
const (
	LadoMyTurnInvalid  = "LADO_MY_TURN_INVALID"
	LadoMyTurnNotFound = "LADO_MY_TURN_NOT_FOUND"
)

// LadoMyTurnHandled names the decision a "my turn" row led to: Ref is a plan
// revision, a bundle, an execution session or an ask key by Kind, SessionID
// the asking session of an ask.
type LadoMyTurnHandled struct {
	ProjectID ProjectID
	Kind      LadoMyTurnKind
	Ref       string
	SessionID SessionID
}

// Audit subject kinds of the decision records a handled event names.
const (
	LadoMyTurnSubjectPlanApproval        = "plan_approval"
	LadoMyTurnSubjectIntegrationApproval = "integration_approval"
	LadoMyTurnSubjectAskAnswer           = "ask_answer"
	LadoMyTurnSubjectDBChangeRun         = "db_change_run"
)

// LadoMyTurnSubjectKind is the audit subject kind of the decision record a
// handled kind names; false for a kind that has none.
func LadoMyTurnSubjectKind(kind LadoMyTurnKind) (string, bool) {
	switch kind {
	case LadoMyTurnPlanApproval, LadoMyTurnPlanBundle:
		return LadoMyTurnSubjectPlanApproval, true
	case LadoMyTurnIntegrationApproval:
		return LadoMyTurnSubjectIntegrationApproval, true
	case LadoMyTurnAsk:
		return LadoMyTurnSubjectAskAnswer, true
	case LadoMyTurnDBChange:
		return LadoMyTurnSubjectDBChangeRun, true
	}
	return "", false
}

// LadoTaskTurn is whose turn a task is. Reason is the state's reason code,
// or the state itself when it has none; Detail names what it waits on, such
// as another task's issue or when an account limit resets.
type LadoTaskTurn struct {
	Owner   LadoTurnOwner
	Reason  string
	Unblock LadoTurnUnblock
	Detail  string
}

// LadoTurnFacts are what a task's turn is read from besides the task.
// AskOpen says a question stops the task. DBChange is the board state of its
// database changes, empty without any. Parts are its parts' rows. Merge is
// the merge verdict of its current execution; nil reads it from the
// execution alone.
type LadoTurnFacts struct {
	Task     LadoTask
	Now      time.Time
	AskOpen  bool
	DBChange LadoDBChangeBoardState
	Parts    []LadoTaskPart
	Merge    *LadoMergeVerdict
}

type ladoTurnRule struct {
	owner   LadoTurnOwner
	unblock LadoTurnUnblock
}

var (
	ladoTurnDev = func(u LadoTurnUnblock) ladoTurnRule { return ladoTurnRule{LadoTurnDeveloper, u} }
	ladoTurnWkr = ladoTurnRule{LadoTurnWorker, LadoUnblockWorkerFinishes}
	ladoTurnCI  = ladoTurnRule{LadoTurnCI, LadoUnblockCIFinishes}
	ladoTurnRev = ladoTurnRule{LadoTurnReview, LadoUnblockReviewFinishes}
	ladoTurnOth = ladoTurnRule{LadoTurnOtherTask, LadoUnblockOtherTaskFinishes}
	ladoTurnAcc = ladoTurnRule{LadoTurnAccountLimit, LadoUnblockAccountLimitResets}
	ladoTurnLAD = ladoTurnRule{LadoTurnLADO, LadoUnblockAutomatic}
)

// ladoTurnStates is the turn of a state without a reason; a state missing
// here has no turn.
var ladoTurnStates = map[LadoTaskState]ladoTurnRule{
	LadoTaskPlanned:            ladoTurnDev(LadoUnblockApprovePlan),
	LadoTaskIntegrationPending: ladoTurnDev(LadoUnblockApproveIntegration),
	LadoTaskRunning:            ladoTurnWkr,
	LadoTaskQueued:             ladoTurnLAD,
	LadoTaskDispatching:        ladoTurnLAD,
	LadoTaskValidating:         ladoTurnLAD,
	LadoTaskIntegrating:        ladoTurnLAD,
}

// ladoTurnNoTurnStates have no turn: nothing is left to do or wait for.
var ladoTurnNoTurnStates = map[LadoTaskState]bool{
	LadoTaskDraft:          true,
	LadoTaskApproved:       true,
	LadoTaskCompleted:      true,
	LadoTaskCancelled:      true,
	LadoTaskClosedUnmerged: true,
}

// ladoTurnStateRules give every reason of a state the same turn.
var ladoTurnStateRules = map[LadoTaskState]ladoTurnRule{
	LadoTaskReviewRequired: ladoTurnDev(LadoUnblockReviewAgain),
	LadoTaskBlocked:        ladoTurnDev(LadoUnblockClearBlock),
	LadoTaskFailed:         ladoTurnDev(LadoUnblockRestartTask),
}

// ladoTurnReasons is the turn of every other reason code a task shows.
var ladoTurnReasons = map[string]ladoTurnRule{
	LadoReviewRulesChanged:        ladoTurnDev(LadoUnblockReviewAgain),
	LadoReviewIssueEdited:         ladoTurnDev(LadoUnblockReviewAgain),
	LadoReviewPlanSuperseded:      ladoTurnDev(LadoUnblockReviewAgain),
	LadoReviewApprovedBeforeQueue: ladoTurnDev(LadoUnblockReviewAgain),
	LadoReviewPredecessorFailed:   ladoTurnDev(LadoUnblockReviewAgain),
	LadoReviewWaitCycle:           ladoTurnDev(LadoUnblockReviewAgain),
	LadoBlockedSnapshot:           ladoTurnDev(LadoUnblockClearBlock),
	LadoBlockedBaseRefMismatch:    ladoTurnDev(LadoUnblockClearBlock),
	LadoBlockedAgentUnsupported:   ladoTurnDev(LadoUnblockClearBlock),
	LadoFailedAttemptsExhausted:   ladoTurnDev(LadoUnblockRestartTask),
	LadoFailedTimedOut:            ladoTurnDev(LadoUnblockRestartTask),
	LadoFailedEndedWithoutPR:      ladoTurnDev(LadoUnblockRestartTask),

	LadoValidatingConflictUnresolved: ladoTurnDev(LadoUnblockResolveConflict),
	LadoRunningReportedPRUntracked:   ladoTurnDev(LadoUnblockCheckPullRequest),
	LadoCodeCompletionEscalated:      ladoTurnDev(LadoUnblockCheckCompletion),
	LadoCodeDBChangeSecretsMissing:   ladoTurnDev(LadoUnblockAddDBSecret),
	LadoWaitingDiskLow:               ladoTurnDev(LadoUnblockFreeDisk),
	LadoWaitingModeOff:               ladoTurnDev(LadoUnblockTurnOnLADO),
	LadoTurnAskOpen:                  ladoTurnDev(LadoUnblockAnswer),
	LadoTurnPlanRequestFailed:        ladoTurnDev(LadoUnblockRetryPlan),

	LadoTurnPlanWriting:            ladoTurnWkr,
	LadoValidatingPRMissing:        ladoTurnWkr,
	LadoValidatingMergeConflict:    ladoTurnWkr,
	LadoValidatingResolving:        ladoTurnWkr,
	LadoCodeCompletionIncomplete:   ladoTurnWkr,
	LadoCodeWorktreeNotAtHead:      ladoTurnWkr,
	LadoCodeWorktreeChanged:        ladoTurnWkr,
	LadoCodeWorktreeDirty:          ladoTurnWkr,
	LadoCodeWorktreeMissing:        ladoTurnWkr,
	LadoCodeChecksFailed:           ladoTurnWkr,
	LadoCodeCommandsFailed:         ladoTurnWkr,
	LadoCodeCommandTimedOut:        ladoTurnWkr,
	LadoCodeCommitMessagesFailed:   ladoTurnWkr,
	LadoCodeProtectedPath:          ladoTurnWkr,
	LadoCodeBaseOverlap:            ladoTurnWkr,
	LadoCodePRRepoNotInWorkspace:   ladoTurnWkr,
	LadoCodeChangesRequested:       ladoTurnWkr,
	LadoCodeChecksPending:          ladoTurnCI,
	LadoValidatingChecksWithReview: ladoTurnCI,
	LadoCodeReviewPending:          ladoTurnRev,

	LadoWaitingSlotGlobal:   ladoTurnOth,
	LadoWaitingSlotProject:  ladoTurnOth,
	LadoWaitingSlotWorkers:  ladoTurnOth,
	LadoWaitingMemoryTight:  ladoTurnOth,
	LadoWaitingPathsOverlap: ladoTurnOth,
	LadoWaitingPredecessors: ladoTurnOth,
	LadoWaitingRunLive:      ladoTurnOth,
	LadoPlanWaitingCapacity: ladoTurnOth,

	LadoWaitingAccountLimited: ladoTurnAcc,

	LadoValidatingVerifying:        ladoTurnLAD,
	LadoCodeCommandsRunning:        ladoTurnLAD,
	LadoCodeHeadUnavailable:        ladoTurnLAD,
	LadoIntegratingStatusNotPosted: ladoTurnLAD,
	LadoCodeCompletionPending:      ladoTurnLAD,
	LadoCodeCompletionStale:        ladoTurnLAD,
	LadoWaitingRetry:               ladoTurnLAD,
	LadoWaitingIssueUnreadable:     ladoTurnLAD,
	LadoWaitingAgentUnavailable:    ladoTurnLAD,
	LadoMergeStateUnreadable:       ladoTurnLAD,
}

// ladoTurnDBChange is the turn of a task's database changes: a person
// applies or looks into them, or LADO applies them.
var ladoTurnDBChange = map[LadoDBChangeBoardState]ladoTurnRule{
	LadoDBChangeBoardMergedUnapplied:    ladoTurnDev(LadoUnblockApplyDBChange),
	LadoDBChangeBoardAfterDeployPending: ladoTurnDev(LadoUnblockApplyDBChange),
	LadoDBChangeBoardApplyFailed:        ladoTurnDev(LadoUnblockCheckDBChange),
	LadoDBChangeBoardMergeFailed:        ladoTurnDev(LadoUnblockCheckDBChange),
	LadoDBChangeBoardPreflightBlocked:   ladoTurnDev(LadoUnblockCheckDBChange),
	LadoDBChangeBoardApplying:           ladoTurnLAD,
	LadoDBChangeBoardApplyWaiting:       ladoTurnLAD,
}

// ladoTurnGoneUnblock is what a person does once the worker that would
// clear a reason has gone. A conflict or overlap of a gone worker's PR is
// LADO's: a resolve worker takes it (LadoResolveResolving), and the resolve
// worker itself is not the execution's.
var ladoTurnGoneUnblock = map[string]LadoTurnUnblock{
	LadoValidatingPRMissing:      LadoUnblockCheckPullRequest,
	LadoCodePRRepoNotInWorkspace: LadoUnblockCheckPullRequest,
	LadoCodeCompletionIncomplete: LadoUnblockCheckCompletion,
}

var ladoTurnGoneKeeps = map[string]ladoTurnRule{
	LadoValidatingResolving:     ladoTurnWkr,
	LadoValidatingMergeConflict: ladoTurnLAD,
	LadoCodeBaseOverlap:         ladoTurnLAD,
}

// LadoTaskTurnOf is whose turn the task is, false when it has none, in this
// order: a cancelled task has none; a question that stops it is the
// developer's; its database changes decide next, even once it merged; a part
// that escalated its completion check is the developer's; otherwise its
// state and reason decide. A worker's reason becomes the developer's once
// the worker is gone (LadoWorkerGone), and a code no rule knows is LADO's.
func LadoTaskTurnOf(facts LadoTurnFacts) (LadoTaskTurn, bool) {
	task := facts.Task
	now := facts.Now
	if now.IsZero() {
		now = time.Now()
	}
	if !task.CancelledAt.IsZero() {
		return LadoTaskTurn{}, false
	}
	if facts.AskOpen {
		return ladoTurnFrom(ladoTurnReasons[LadoTurnAskOpen], LadoTurnAskOpen, ""), true
	}
	if rule, ok := ladoTurnDBChange[facts.DBChange]; ok {
		return ladoTurnFrom(rule, string(facts.DBChange), ""), true
	}
	for _, part := range facts.Parts {
		if part.WaitingReason == LadoWaitingCompletionEscalated {
			return ladoTurnFrom(ladoTurnReasons[LadoCodeCompletionEscalated], LadoCodeCompletionEscalated, part.PartID), true
		}
	}
	state, reason := task.stateAt(now)
	if ladoTurnNoTurnStates[state] && (state != LadoTaskDraft || task.Plan.Request.ID == "") {
		return LadoTaskTurn{}, false
	}
	if state == LadoTaskDraft || state == LadoTaskPlanned {
		if turn, ok := ladoPlanRequestTurn(task.Plan); ok {
			return turn, true
		}
		if state == LadoTaskDraft {
			return LadoTaskTurn{}, false
		}
	}
	if state == LadoTaskIntegrating && reason == "" {
		return ladoMergeTurn(task, facts.Merge), true
	}
	if reason == "" {
		return ladoTurnFrom(ladoTurnStates[state], string(state), ""), true
	}
	detail := ""
	if state == LadoTaskQueued {
		detail = task.Queue.WaitingDetail
	}
	if rule, ok := ladoTurnStateRules[state]; ok {
		return ladoTurnFrom(rule, reason, detail), true
	}
	rule, ok := ladoTurnReasons[reason]
	if !ok {
		return ladoTurnFrom(ladoTurnLAD, reason, detail), true
	}
	if rule.owner == LadoTurnWorker && ladoTaskWorkerGone(task) {
		if keep, ok := ladoTurnGoneKeeps[reason]; ok {
			rule = keep
		} else if unblock, ok := ladoTurnGoneUnblock[reason]; ok {
			rule = ladoTurnDev(unblock)
		} else {
			rule = ladoTurnDev(LadoUnblockRestartTask)
		}
	}
	return ladoTurnFrom(rule, reason, detail), true
}

// ladoPlanRequestTurn is the turn of a task whose newest plan request has no
// revision yet: it failed, waits for its designer to start, or is written.
func ladoPlanRequestTurn(plan LadoTaskPlan) (LadoTaskTurn, bool) {
	request := plan.Request
	if request.ID == "" || (plan.Latest.ID != "" && plan.Latest.RequestID == request.ID) {
		return LadoTaskTurn{}, false
	}
	if !request.FailedAt.IsZero() {
		return ladoTurnFrom(ladoTurnReasons[LadoTurnPlanRequestFailed], LadoTurnPlanRequestFailed, ""), true
	}
	if request.WaitingReason != "" {
		rule, ok := ladoTurnReasons[request.WaitingReason]
		if !ok {
			rule = ladoTurnLAD
		}
		return ladoTurnFrom(rule, request.WaitingReason, ""), true
	}
	return ladoTurnFrom(ladoTurnReasons[LadoTurnPlanWriting], LadoTurnPlanWriting, ""), true
}

// ladoMergeTurn is the turn of an approved head: the developer's to merge
// once its verdict is ready, LADO's while it is not.
func ladoMergeTurn(task LadoTask, verdict *LadoMergeVerdict) LadoTaskTurn {
	v := LadoMergeVerdict{}
	if verdict != nil {
		v = *verdict
	} else if e, ok := task.CurrentExecution(); ok {
		v = LadoMergeVerdictOf(e, false)
	}
	if v.Ready {
		return ladoTurnFrom(ladoTurnDev(LadoUnblockMerge), string(LadoTaskIntegrating), "")
	}
	reason := v.Reason
	if reason == "" {
		reason = string(LadoTaskIntegrating)
	}
	return ladoTurnFrom(ladoTurnLAD, reason, "")
}

func ladoTaskWorkerGone(task LadoTask) bool {
	e, ok := task.CurrentExecution()
	if !ok {
		return false
	}
	return LadoWorkerGone(LadoRelayExecution{Execution: e, SessionActivity: e.SessionActivity}) != ""
}

func ladoTurnFrom(rule ladoTurnRule, reason, detail string) LadoTaskTurn {
	return LadoTaskTurn{Owner: rule.owner, Reason: reason, Unblock: rule.unblock, Detail: detail}
}

// LadoWorkerGone is why an execution's worker takes no more work, "" while
// it does (LadoRelayNoWorker*). A settled or timed out execution says more
// than its ended session.
func LadoWorkerGone(e LadoRelayExecution) string {
	switch {
	case !e.Execution.SettledAt.IsZero():
		return LadoRelayNoWorkerSettled
	case !e.Execution.TimedOutAt.IsZero():
		return LadoRelayNoWorkerTimedOut
	case e.Execution.SessionTerminated:
		return LadoRelayNoWorkerEnded
	case e.SessionActivity == ActivityExited:
		return LadoRelayNoWorkerExited
	}
	return ""
}
