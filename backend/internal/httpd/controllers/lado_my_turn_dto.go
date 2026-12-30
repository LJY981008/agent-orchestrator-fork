package controllers

import "time"

// LadoTaskTurnResponse says whose turn a task waits on and what moves it on.
type LadoTaskTurnResponse struct {
	Owner   string `json:"owner" enum:"developer,worker,ci,review,other_task,account_limit,lado" description:"Who moves the task on next."`
	Reason  string `json:"reason" description:"The code the turn rests on: the task's stateReason or queue waiting reason, ask_open while one of its workers asks a blocking question, plan_writing or plan_request_failed for a plan request, a DB change board state, or the task state when it has no reason. For the app to translate."`
	Unblock string `json:"unblock" enum:"approve_plan,retry_plan,review_again,clear_block,approve_integration,merge,answer,restart_task,resolve_conflict,check_completion,add_db_secret,apply_db_change,check_db_change,free_disk,turn_on_lado,check_pull_request,worker_finishes,ci_finishes,review_finishes,other_task_finishes,account_limit_resets,automatic" description:"What moves the task on."`
	Detail  string `json:"detail,omitempty" description:"What the turn waits on, such as the issue of the task it waits for."`
}

// LadoMyTurnResponse lists the decisions that wait on the developer across
// every LADO project.
type LadoMyTurnResponse struct {
	Items          []LadoMyTurnItem            `json:"items" description:"Blocking items first, the longest waiting first; questions that do not stop a worker last."`
	FailedProjects []LadoMyTurnProjectResponse `json:"failedProjects" description:"LADO projects whose items could not be read."`
}

// LadoMyTurnItem is one decision that waits on the developer.
type LadoMyTurnItem struct {
	ID                    string               `json:"id" description:"<kind>:<projectId>:<ref>, stable while the item waits."`
	Kind                  string               `json:"kind" enum:"plan_approval,plan_bundle,integration_approval,merge,db_change,ask,attention"`
	Ref                   string               `json:"ref" description:"The plan revision id, the bundle id, the execution session id, the ask key, or the task id for attention."`
	ProjectID             string               `json:"projectId"`
	ProjectName           string               `json:"projectName"`
	TaskID                string               `json:"taskId,omitempty"`
	SessionID             string               `json:"sessionId,omitempty"`
	Issue                 int                  `json:"issue"`
	Title                 string               `json:"title"`
	Turn                  LadoTaskTurnResponse `json:"turn"`
	WaitingSince          time.Time            `json:"waitingSince"`
	Blocking              bool                 `json:"blocking" description:"False for a question that does not stop its worker."`
	Ask                   *LadoAskResponse     `json:"ask,omitempty" description:"The question of an ask item."`
	BundleID              string               `json:"bundleId,omitempty"`
	OrchestratorSessionID string               `json:"orchestratorSessionId,omitempty"`
}

// LadoMyTurnProjectResponse names a LADO project.
type LadoMyTurnProjectResponse struct {
	ProjectID   string `json:"projectId"`
	ProjectName string `json:"projectName"`
}

// LadoMyTurnHandledRequest records that the developer handled an item.
type LadoMyTurnHandledRequest struct {
	ProjectID string `json:"projectId"`
	Kind      string `json:"kind" enum:"plan_approval,plan_bundle,integration_approval,ask,db_change"`
	Ref       string `json:"ref"`
	SessionID string `json:"sessionId,omitempty" description:"The asking session; required for an ask."`
}
