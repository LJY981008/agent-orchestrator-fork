package domain

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

var ladoTurnReasonPrefixes = []string{
	"LadoCode", "LadoWaiting", "LadoBlocked", "LadoFailed", "LadoReview",
	"LadoValidating", "LadoIntegrating", "LadoRunning", "LadoMerge",
}

var ladoTurnScannedTypes = []string{"LadoTaskState", "LadoDBChangeBoardState"}

var ladoTurnNotTaskReasons = map[string]string{
	"no_tests":                         "confirm: Overall leaves it out, the approval shows it (ConfirmCodes)",
	"commit_messages_unclear":          "confirm",
	"rule_block_limit":                 "confirm",
	"outside_plan":                     "confirm",
	"base_moved":                       "confirm",
	"base_deleted":                     "confirm",
	"reflog_off":                       "confirm",
	"already_on_base":                  "confirm",
	"base_advanced":                    "confirm",
	"base_not_default":                 "confirm",
	"unprotected":                      "confirm",
	"protection_unknown":               "confirm",
	"unprotected_gitlab":               "confirm",
	"review_inconclusive":              "confirm",
	"part_review_unapproved":           "confirm",
	"db_change_applied_modified":       "confirm",
	"db_change_unplanned":              "confirm",
	"not_required":                     "pass",
	"none_reported":                    "pass",
	"none_configured":                  "pass",
	"no_local_branch":                  "pass",
	"no_db_changes":                    "pass",
	"completion_released":              "pass",
	"rule_observed":                    "info",
	"part_dependency":                  "a part's own wait inside a running task",
	"part_overlap":                     "a part's own wait inside a running task",
	"completion_check":                 "a part's own wait inside a running task",
	"db_change_pending":                "merge verdict: the task's database change state decides first",
	"model_auto_compact_token_limit":   "Codex setting name (LadoCodexCompactLimitKey), not a reason",
	"AO_LADO_CODEX_AUTO_COMPACT_LIMIT": "Codex environment name (LadoCodexCompactLimitEnv), not a reason",
}

// ladoTurnKnownCodes are the codes the turn tables and the not-a-reason list
// name.
func ladoTurnKnownCodes() map[string]bool {
	known := map[string]bool{}
	for code := range ladoTurnReasons {
		known[code] = true
	}
	for state := range ladoTurnStates {
		known[string(state)] = true
	}
	for state := range ladoTurnNoTurnStates {
		known[string(state)] = true
	}
	for state := range ladoTurnStateRules {
		known[string(state)] = true
	}
	for state := range ladoTurnDBChange {
		known[string(state)] = true
	}
	for code := range ladoTurnNotTaskReasons {
		known[code] = true
	}
	return known
}

// ladoTurnScanCodes reads the reason constants of the domain's lado_*.go
// files: name to value.
func ladoTurnScanCodes(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob("lado_*.go")
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]string{}
	fset := token.NewFileSet()
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range parsed.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			typeName := ""
			for _, spec := range gen.Specs {
				value := spec.(*ast.ValueSpec)
				if value.Type != nil || len(value.Values) > 0 {
					typeName = ""
					if ident, ok := value.Type.(*ast.Ident); ok {
						typeName = ident.Name
					}
				}
				for i, name := range value.Names {
					typed := slices.Contains(ladoTurnScannedTypes, typeName)
					reason := typeName == "" && slices.ContainsFunc(ladoTurnReasonPrefixes, func(p string) bool { return strings.HasPrefix(name.Name, p) })
					if !typed && !reason {
						continue
					}
					if i >= len(value.Values) {
						t.Fatalf("%s: %s has no value of its own", file, name.Name)
					}
					lit, ok := value.Values[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						if typeName == "" {
							continue
						}
						t.Fatalf("%s: %s is not a string literal", file, name.Name)
					}
					text, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					codes[name.Name] = text
				}
			}
		}
	}
	return codes
}

// ladoTurnMissing lists the constants whose value known lacks.
func ladoTurnMissing(codes map[string]string, known map[string]bool) []string {
	var missing []string
	for name, value := range codes {
		if !known[value] {
			missing = append(missing, name+"="+value)
		}
	}
	slices.Sort(missing)
	return missing
}

func TestLadoTaskTurnCoversEveryCode(t *testing.T) {
	codes := ladoTurnScanCodes(t)
	for _, want := range []string{"LadoCodeChecksFailed", "LadoWaitingAccountLimited", "LadoMergeStateUnreadable", "LadoTaskQueued", "LadoDBChangeBoardApplying"} {
		if _, ok := codes[want]; !ok {
			t.Fatalf("scan missed %s; got %d constants", want, len(codes))
		}
	}
	known := ladoTurnKnownCodes()
	if missing := ladoTurnMissing(codes, known); len(missing) > 0 {
		t.Fatalf("reason constants neither in the turn tables nor in the not-a-reason list: %v", missing)
	}
	delete(known, LadoCodeChecksPending)
	if missing := ladoTurnMissing(codes, known); !slices.Equal(missing, []string{"LadoCodeChecksPending=checks_pending"}) {
		t.Fatalf("a table without checks_pending: missing = %v", missing)
	}
	for code := range ladoTurnNotTaskReasons {
		if _, inTable := ladoTurnReasons[code]; inTable {
			t.Errorf("%s is both a task reason and not one", code)
		}
	}
}

var turnNow = time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)

func turnApprovedTask() LadoTask {
	return LadoTask{
		ID: "lado-task-1",
		Plan: LadoTaskPlan{
			Latest:   LadoPlanRevision{ID: "rev-1", SHA256: "plan"},
			Approval: LadoPlanApproval{ID: "approval-1", RevisionID: "rev-1", SHA256: "plan"},
		},
	}
}

func turnEntryTask(set func(*LadoQueueEntry)) LadoTask {
	task := turnApprovedTask()
	task.Queue = LadoQueueEntry{ID: "entry-1", PlanApprovalID: "approval-1"}
	set(&task.Queue)
	return task
}

func turnExecTask(set func(*LadoExecution)) LadoTask {
	task := turnEntryTask(func(e *LadoQueueEntry) { e.DispatchedSessionID = "worker-1" })
	task.Execution = LadoExecution{SessionID: "worker-1", PlanApprovalID: "approval-1", SessionActivity: ActivityActive}
	set(&task.Execution)
	return task
}

func turnOpenPR(e *LadoExecution) {
	e.PR = LadoExecutionPR{URL: "https://example.test/pr/1", HeadSHA: "head-1"}
}

func turnVerified(outcome LadoVerifyOutcome, reason string) func(*LadoExecution) {
	return func(e *LadoExecution) {
		turnOpenPR(e)
		e.Verification = LadoExecutionVerification{HeadSHA: "head-1", Outcome: outcome, Reason: reason}
	}
}

func turnGone(set func(*LadoExecution)) func(*LadoExecution) {
	return func(e *LadoExecution) {
		set(e)
		e.SessionTerminated = true
	}
}

func TestLadoTaskTurnOf(t *testing.T) {
	ready := LadoMergeVerdict{Ready: true, State: LadoTaskIntegrating}
	unreadable := LadoMergeUnreadable()
	cases := []struct {
		name  string
		facts LadoTurnFacts
		state LadoTaskState
		want  LadoTaskTurn
		none  bool
	}{
		{name: "draft", facts: LadoTurnFacts{Task: LadoTask{}}, state: LadoTaskDraft, none: true},
		{name: "draft plan writing", state: LadoTaskDraft,
			facts: LadoTurnFacts{Task: LadoTask{Plan: LadoTaskPlan{Request: LadoPlanRequest{ID: "req-1"}}}},
			want:  LadoTaskTurn{LadoTurnWorker, LadoTurnPlanWriting, LadoUnblockWorkerFinishes, ""}},
		{name: "draft plan request failed", state: LadoTaskDraft,
			facts: LadoTurnFacts{Task: LadoTask{Plan: LadoTaskPlan{Request: LadoPlanRequest{ID: "req-1", FailedAt: turnNow}}}},
			want:  LadoTaskTurn{LadoTurnDeveloper, LadoTurnPlanRequestFailed, LadoUnblockRetryPlan, ""}},
		{name: "draft plan waits for capacity", state: LadoTaskDraft,
			facts: LadoTurnFacts{Task: LadoTask{Plan: LadoTaskPlan{Request: LadoPlanRequest{ID: "req-1", WaitingReason: LadoPlanWaitingCapacity}}}},
			want:  LadoTaskTurn{LadoTurnOtherTask, LadoPlanWaitingCapacity, LadoUnblockOtherTaskFinishes, ""}},
		{name: "draft plan waits for an account", state: LadoTaskDraft,
			facts: LadoTurnFacts{Task: LadoTask{Plan: LadoTaskPlan{Request: LadoPlanRequest{ID: "req-1", WaitingReason: LadoWaitingAccountLimited}}}},
			want:  LadoTaskTurn{LadoTurnAccountLimit, LadoWaitingAccountLimited, LadoUnblockAccountLimitResets, ""}},
		{name: "planned", state: LadoTaskPlanned,
			facts: LadoTurnFacts{Task: LadoTask{Plan: LadoTaskPlan{Latest: LadoPlanRevision{ID: "rev-1"}}}},
			want:  LadoTaskTurn{LadoTurnDeveloper, string(LadoTaskPlanned), LadoUnblockApprovePlan, ""}},
		{name: "planned with its revision's request done", state: LadoTaskPlanned,
			facts: LadoTurnFacts{Task: LadoTask{Plan: LadoTaskPlan{Request: LadoPlanRequest{ID: "req-1"}, Latest: LadoPlanRevision{ID: "rev-1", RequestID: "req-1"}}}},
			want:  LadoTaskTurn{LadoTurnDeveloper, string(LadoTaskPlanned), LadoUnblockApprovePlan, ""}},
		{name: "planned while a changed plan is written", state: LadoTaskPlanned,
			facts: LadoTurnFacts{Task: LadoTask{Plan: LadoTaskPlan{Request: LadoPlanRequest{ID: "req-2"}, Latest: LadoPlanRevision{ID: "rev-1", RequestID: "req-1"}}}},
			want:  LadoTaskTurn{LadoTurnWorker, LadoTurnPlanWriting, LadoUnblockWorkerFinishes, ""}},
		{name: "review required", state: LadoTaskReviewRequired,
			facts: LadoTurnFacts{Task: turnEntryTask(func(e *LadoQueueEntry) { e.ReviewRequiredReason = LadoReviewIssueEdited })},
			want:  LadoTaskTurn{LadoTurnDeveloper, LadoReviewIssueEdited, LadoUnblockReviewAgain, ""}},
		{name: "review required without a queue entry", state: LadoTaskReviewRequired,
			facts: LadoTurnFacts{Task: turnApprovedTask()},
			want:  LadoTaskTurn{LadoTurnDeveloper, LadoReviewApprovedBeforeQueue, LadoUnblockReviewAgain, ""}},
		{name: "blocked", state: LadoTaskBlocked,
			facts: LadoTurnFacts{Task: turnEntryTask(func(e *LadoQueueEntry) { e.BlockedReason = LadoBlockedAgentUnsupported })},
			want:  LadoTaskTurn{LadoTurnDeveloper, LadoBlockedAgentUnsupported, LadoUnblockClearBlock, ""}},
		{name: "queued", state: LadoTaskQueued,
			facts: LadoTurnFacts{Task: turnEntryTask(func(*LadoQueueEntry) {})},
			want:  LadoTaskTurn{LadoTurnLADO, string(LadoTaskQueued), LadoUnblockAutomatic, ""}},
		{name: "queued behind another task", state: LadoTaskQueued,
			facts: LadoTurnFacts{Task: turnEntryTask(func(e *LadoQueueEntry) { e.WaitingReason, e.WaitingDetail = LadoWaitingPathsOverlap, "#123" })},
			want:  LadoTaskTurn{LadoTurnOtherTask, LadoWaitingPathsOverlap, LadoUnblockOtherTaskFinishes, "#123"}},
		{name: "queued at an account limit", state: LadoTaskQueued,
			facts: LadoTurnFacts{Task: turnEntryTask(func(e *LadoQueueEntry) {
				e.WaitingReason, e.WaitingDetail = LadoWaitingAccountLimited, "2026-12-30T10:00:00Z"
			})},
			want: LadoTaskTurn{LadoTurnAccountLimit, LadoWaitingAccountLimited, LadoUnblockAccountLimitResets, "2026-12-30T10:00:00Z"}},
		{name: "queued on low disk", state: LadoTaskQueued,
			facts: LadoTurnFacts{Task: turnEntryTask(func(e *LadoQueueEntry) { e.WaitingReason = LadoWaitingDiskLow })},
			want:  LadoTaskTurn{LadoTurnDeveloper, LadoWaitingDiskLow, LadoUnblockFreeDisk, ""}},
		{name: "queued with LADO mode off", state: LadoTaskQueued,
			facts: LadoTurnFacts{Task: turnEntryTask(func(e *LadoQueueEntry) { e.WaitingReason = LadoWaitingModeOff })},
			want:  LadoTaskTurn{LadoTurnDeveloper, LadoWaitingModeOff, LadoUnblockTurnOnLADO, ""}},
		{name: "queued for a retry", state: LadoTaskQueued,
			facts: LadoTurnFacts{Task: turnEntryTask(func(e *LadoQueueEntry) { e.WaitingReason = LadoWaitingRetry })},
			want:  LadoTaskTurn{LadoTurnLADO, LadoWaitingRetry, LadoUnblockAutomatic, ""}},
		{name: "queued with a code no rule knows", state: LadoTaskQueued,
			facts: LadoTurnFacts{Task: turnEntryTask(func(e *LadoQueueEntry) { e.WaitingReason = "new_wait" })},
			want:  LadoTaskTurn{LadoTurnLADO, "new_wait", LadoUnblockAutomatic, ""}},
		{name: "dispatching", state: LadoTaskDispatching,
			facts: LadoTurnFacts{Task: turnEntryTask(func(e *LadoQueueEntry) { e.LeaseToken, e.LeaseExpiresAt = "lease", turnNow.Add(time.Minute) })},
			want:  LadoTaskTurn{LadoTurnLADO, string(LadoTaskDispatching), LadoUnblockAutomatic, ""}},
		{name: "running", state: LadoTaskRunning,
			facts: LadoTurnFacts{Task: turnExecTask(func(*LadoExecution) {})},
			want:  LadoTaskTurn{LadoTurnWorker, string(LadoTaskRunning), LadoUnblockWorkerFinishes, ""}},
		{name: "running with a reported PR it lacks", state: LadoTaskRunning,
			facts: LadoTurnFacts{Task: turnExecTask(func(e *LadoExecution) { e.ReportedPRs = []LadoReportedPR{{URL: "https://example.test/pr/9"}} })},
			want:  LadoTaskTurn{LadoTurnDeveloper, LadoRunningReportedPRUntracked, LadoUnblockCheckPullRequest, ""}},
		{name: "running parts", state: LadoTaskRunning,
			facts: LadoTurnFacts{Task: turnEntryTask(func(e *LadoQueueEntry) { e.PartsStartedAt = turnNow })},
			want:  LadoTaskTurn{LadoTurnWorker, string(LadoTaskRunning), LadoUnblockWorkerFinishes, ""}},
		{name: "a part escalated its completion check", state: LadoTaskRunning,
			facts: LadoTurnFacts{
				Task:  turnEntryTask(func(e *LadoQueueEntry) { e.PartsStartedAt = turnNow }),
				Parts: []LadoTaskPart{{PartID: "front", WaitingReason: LadoWaitingPartDependency}, {PartID: "api", WaitingReason: LadoWaitingCompletionEscalated}},
			},
			want: LadoTaskTurn{LadoTurnDeveloper, LadoCodeCompletionEscalated, LadoUnblockCheckCompletion, "api"}},
		{name: "validating", state: LadoTaskValidating,
			facts: LadoTurnFacts{Task: turnExecTask(turnOpenPR)},
			want:  LadoTaskTurn{LadoTurnLADO, LadoValidatingVerifying, LadoUnblockAutomatic, ""}},
		{name: "checks pending", state: LadoTaskValidating,
			facts: LadoTurnFacts{Task: turnExecTask(turnVerified(LadoVerifyWait, LadoCodeChecksPending))},
			want:  LadoTaskTurn{LadoTurnCI, LadoCodeChecksPending, LadoUnblockCIFinishes, ""}},
		{name: "review pending", state: LadoTaskValidating,
			facts: LadoTurnFacts{Task: turnExecTask(turnVerified(LadoVerifyWait, LadoCodeReviewPending))},
			want:  LadoTaskTurn{LadoTurnReview, LadoCodeReviewPending, LadoUnblockReviewFinishes, ""}},
		{name: "checks failed", state: LadoTaskValidating,
			facts: LadoTurnFacts{Task: turnExecTask(turnVerified(LadoVerifyFail, LadoCodeChecksFailed))},
			want:  LadoTaskTurn{LadoTurnWorker, LadoCodeChecksFailed, LadoUnblockWorkerFinishes, ""}},
		{name: "checks failed after the worker ended", state: LadoTaskValidating,
			facts: LadoTurnFacts{Task: turnExecTask(turnGone(turnVerified(LadoVerifyFail, LadoCodeChecksFailed)))},
			want:  LadoTaskTurn{LadoTurnDeveloper, LadoCodeChecksFailed, LadoUnblockRestartTask, ""}},
		{name: "completion incomplete after the agent exited", state: LadoTaskValidating,
			facts: LadoTurnFacts{Task: turnExecTask(func(e *LadoExecution) {
				turnVerified(LadoVerifyWait, LadoCodeCompletionIncomplete)(e)
				e.SessionActivity = ActivityExited
			})},
			want: LadoTaskTurn{LadoTurnDeveloper, LadoCodeCompletionIncomplete, LadoUnblockCheckCompletion, ""}},
		{name: "conflict after the worker ended goes to a resolve worker", state: LadoTaskValidating,
			facts: LadoTurnFacts{Task: turnExecTask(turnGone(func(e *LadoExecution) {
				turnOpenPR(e)
				e.PR.Mergeability = MergeConflicting
			}))},
			want: LadoTaskTurn{LadoTurnLADO, LadoValidatingMergeConflict, LadoUnblockAutomatic, ""}},
		{name: "resolving", state: LadoTaskValidating,
			facts: LadoTurnFacts{Task: turnExecTask(turnGone(func(e *LadoExecution) {
				turnOpenPR(e)
				e.Resolve = LadoExecutionResolve{State: LadoResolveResolving}
			}))},
			want: LadoTaskTurn{LadoTurnWorker, LadoValidatingResolving, LadoUnblockWorkerFinishes, ""}},
		{name: "conflict unresolved", state: LadoTaskValidating,
			facts: LadoTurnFacts{Task: turnExecTask(func(e *LadoExecution) {
				turnOpenPR(e)
				e.PR.Mergeability = MergeConflicting
				e.Resolve = LadoExecutionResolve{State: LadoResolveNeedsHuman}
			})},
			want: LadoTaskTurn{LadoTurnDeveloper, LadoValidatingConflictUnresolved, LadoUnblockResolveConflict, ""}},
		{name: "integration pending", state: LadoTaskIntegrationPending,
			facts: LadoTurnFacts{Task: turnExecTask(turnVerified(LadoVerifyPass, ""))},
			want:  LadoTaskTurn{LadoTurnDeveloper, string(LadoTaskIntegrationPending), LadoUnblockApproveIntegration, ""}},
		{name: "integrating and ready to merge", state: LadoTaskIntegrating,
			facts: LadoTurnFacts{Task: turnExecTask(func(e *LadoExecution) { turnOpenPR(e); e.Integration.HeadApproved = true })},
			want:  LadoTaskTurn{LadoTurnDeveloper, string(LadoTaskIntegrating), LadoUnblockMerge, ""}},
		{name: "integrating with a ready verdict", state: LadoTaskIntegrating,
			facts: LadoTurnFacts{Task: turnExecTask(func(e *LadoExecution) { turnOpenPR(e); e.Integration.HeadApproved = true }), Merge: &ready},
			want:  LadoTaskTurn{LadoTurnDeveloper, string(LadoTaskIntegrating), LadoUnblockMerge, ""}},
		{name: "integrating with an unreadable verdict", state: LadoTaskIntegrating,
			facts: LadoTurnFacts{Task: turnExecTask(func(e *LadoExecution) { turnOpenPR(e); e.Integration.HeadApproved = true }), Merge: &unreadable},
			want:  LadoTaskTurn{LadoTurnLADO, LadoMergeStateUnreadable, LadoUnblockAutomatic, ""}},
		{name: "integrating with its status not posted", state: LadoTaskIntegrating,
			facts: LadoTurnFacts{Task: turnExecTask(func(e *LadoExecution) {
				turnOpenPR(e)
				e.Integration = LadoExecutionIntegration{HeadApproved: true, StatusState: LadoIntegrationStatusFailed}
			})},
			want: LadoTaskTurn{LadoTurnLADO, LadoIntegratingStatusNotPosted, LadoUnblockAutomatic, ""}},
		{name: "failed", state: LadoTaskFailed,
			facts: LadoTurnFacts{Task: turnExecTask(func(e *LadoExecution) { e.SessionTerminated = true })},
			want:  LadoTaskTurn{LadoTurnDeveloper, LadoFailedEndedWithoutPR, LadoUnblockRestartTask, ""}},
		{name: "failed entry", state: LadoTaskFailed,
			facts: LadoTurnFacts{Task: turnEntryTask(func(e *LadoQueueEntry) { e.FailedAt = turnNow })},
			want:  LadoTaskTurn{LadoTurnDeveloper, LadoFailedAttemptsExhausted, LadoUnblockRestartTask, ""}},
		{name: "completed", state: LadoTaskCompleted,
			facts: LadoTurnFacts{Task: turnExecTask(func(e *LadoExecution) { turnOpenPR(e); e.PR.Merged = true })}, none: true},
		{name: "completed without approval", state: LadoTaskCompleted,
			facts: LadoTurnFacts{Task: turnExecTask(func(e *LadoExecution) { turnOpenPR(e); e.PR.Merged, e.IntegrationGated = true, true })}, none: true},
		{name: "closed unmerged", state: LadoTaskClosedUnmerged,
			facts: LadoTurnFacts{Task: turnExecTask(func(e *LadoExecution) { turnOpenPR(e); e.PR.Closed = true })}, none: true},
		{name: "cancelled", state: LadoTaskCancelled,
			facts: LadoTurnFacts{Task: LadoTask{CancelledAt: turnNow}, AskOpen: true, DBChange: LadoDBChangeBoardApplyFailed}, none: true},
		{name: "an open question stops the task", state: LadoTaskRunning,
			facts: LadoTurnFacts{Task: turnExecTask(func(*LadoExecution) {}), AskOpen: true, DBChange: LadoDBChangeBoardApplyFailed},
			want:  LadoTaskTurn{LadoTurnDeveloper, LadoTurnAskOpen, LadoUnblockAnswer, ""}},
	}
	seen := map[LadoTaskState]bool{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.facts.Now = turnNow
			if state := tc.facts.Task.StateAt(turnNow); state != tc.state {
				t.Fatalf("state = %s, want %s", state, tc.state)
			}
			seen[tc.state] = true
			got, ok := LadoTaskTurnOf(tc.facts)
			if tc.none {
				if ok {
					t.Fatalf("turn = %+v, want none", got)
				}
				return
			}
			if !ok || got != tc.want {
				t.Fatalf("turn = %+v (%v), want %+v", got, ok, tc.want)
			}
		})
	}
	for _, state := range []LadoTaskState{
		LadoTaskDraft, LadoTaskPlanned, LadoTaskReviewRequired, LadoTaskBlocked, LadoTaskQueued, LadoTaskDispatching,
		LadoTaskRunning, LadoTaskValidating, LadoTaskIntegrationPending, LadoTaskIntegrating, LadoTaskFailed,
		LadoTaskCompleted, LadoTaskCancelled, LadoTaskClosedUnmerged,
	} {
		if !seen[state] {
			t.Errorf("no case for state %s", state)
		}
	}
	if !ladoTurnNoTurnStates[LadoTaskApproved] {
		t.Error("approved, which State never returns, has a turn")
	}
}

func TestLadoTaskTurnDBChange(t *testing.T) {
	want := map[LadoDBChangeBoardState]LadoTaskTurn{
		LadoDBChangeBoardMergedUnapplied:    {LadoTurnDeveloper, "merged_unapplied", LadoUnblockApplyDBChange, ""},
		LadoDBChangeBoardAfterDeployPending: {LadoTurnDeveloper, "after_deploy_pending", LadoUnblockApplyDBChange, ""},
		LadoDBChangeBoardApplyFailed:        {LadoTurnDeveloper, "apply_failed", LadoUnblockCheckDBChange, ""},
		LadoDBChangeBoardMergeFailed:        {LadoTurnDeveloper, "merge_failed", LadoUnblockCheckDBChange, ""},
		LadoDBChangeBoardPreflightBlocked:   {LadoTurnDeveloper, "preflight_blocked", LadoUnblockCheckDBChange, ""},
		LadoDBChangeBoardApplying:           {LadoTurnLADO, "applying", LadoUnblockAutomatic, ""},
		LadoDBChangeBoardApplyWaiting:       {LadoTurnLADO, "apply_waiting", LadoUnblockAutomatic, ""},
	}
	merged := turnExecTask(func(e *LadoExecution) { turnOpenPR(e); e.PR.Merged = true })
	for _, value := range ladoTurnScanCodes(t) {
		state := LadoDBChangeBoardState(value)
		if _, isBoard := ladoTurnDBChange[state]; !isBoard {
			continue
		}
		if _, ok := want[state]; !ok {
			t.Errorf("board state %s has no expected turn", state)
		}
	}
	for state, w := range want {
		got, ok := LadoTaskTurnOf(LadoTurnFacts{Task: merged, Now: turnNow, DBChange: state})
		if !ok || got != w {
			t.Errorf("%s on a merged task: turn = %+v (%v), want %+v", state, got, ok, w)
		}
	}
}

func TestLadoTaskTurnConfirmOnlyRecord(t *testing.T) {
	record := LadoVerification{Items: []LadoVerifyItem{
		{Kind: LadoVerifyRequiredChecks, Outcome: LadoVerifyPass, Code: LadoCodeNoneReported},
		{Kind: LadoVerifyCommands, Outcome: LadoVerifyConfirm, Code: LadoCodeNoTests},
		{Kind: LadoVerifyCommitMessages, Outcome: LadoVerifyInfo, Code: LadoCodeRuleObserved},
		{Kind: LadoVerifyPaths, Outcome: LadoVerifyConfirm, Code: LadoCodeOutsidePlan},
	}}
	outcome, reason := record.Overall()
	if reason != "" {
		t.Fatalf("Overall() reason = %q, want none", reason)
	}
	task := turnExecTask(turnVerified(outcome, reason))
	got, ok := LadoTaskTurnOf(LadoTurnFacts{Task: task, Now: turnNow})
	want := LadoTaskTurn{LadoTurnDeveloper, string(LadoTaskIntegrationPending), LadoUnblockApproveIntegration, ""}
	if !ok || got != want {
		t.Fatalf("turn = %+v (%v), want %+v", got, ok, want)
	}
}

func TestLadoTaskTurnWorkerGone(t *testing.T) {
	cases := []struct {
		name string
		e    LadoRelayExecution
		want string
	}{
		{"live", LadoRelayExecution{SessionActivity: ActivityActive}, ""},
		{"settled", LadoRelayExecution{Execution: LadoExecution{SettledAt: turnNow, TimedOutAt: turnNow, SessionTerminated: true}}, LadoRelayNoWorkerSettled},
		{"timed out", LadoRelayExecution{Execution: LadoExecution{TimedOutAt: turnNow, SessionTerminated: true}}, LadoRelayNoWorkerTimedOut},
		{"ended", LadoRelayExecution{Execution: LadoExecution{SessionTerminated: true}, SessionActivity: ActivityExited}, LadoRelayNoWorkerEnded},
		{"exited", LadoRelayExecution{SessionActivity: ActivityExited}, LadoRelayNoWorkerExited},
	}
	for _, tc := range cases {
		if got := LadoWorkerGone(tc.e); got != tc.want {
			t.Errorf("%s: LadoWorkerGone = %q, want %q", tc.name, got, tc.want)
		}
	}
}
