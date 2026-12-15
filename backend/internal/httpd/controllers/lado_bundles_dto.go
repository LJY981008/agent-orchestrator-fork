package controllers

// LADO fork: DTOs of approval bundles (issue #141,
// docs/LJY-PRD/adr/0021-approval-bundles.md). Times are RFC 3339.

import "time"

// LadoApprovalBundleIDParam is the approval bundle path parameter.
type LadoApprovalBundleIDParam struct {
	BundleID string `path:"bundleId" description:"Approval bundle id (lado-bundle-…)."`
}

// ListLadoApprovalBundlesQuery names the orchestrator whose bundles to list.
type ListLadoApprovalBundlesQuery struct {
	SessionID string `query:"sessionId" description:"The orchestrator session whose bundles to list."`
}

// CreateLadoApprovalBundleRequest is an orchestrator's proposal of an
// approval bundle. Proposing approves and queues nothing.
type CreateLadoApprovalBundleRequest struct {
	SessionID string     `json:"sessionId" description:"The orchestrator proposing (AO_SESSION_ID); it must be a live Chat orchestrator of a project in LADO mode."`
	Stages    [][]string `json:"stages" description:"The tasks of each stage, stage 1 first: task ids (lado-task-…), issue numbers (#141 or 141) or canonical issue ids of the orchestrator's project. A task of stage k starts only after every task of the earlier stages merged. At most 20 tasks."`
	After     []string   `json:"after,omitempty" description:"Tasks outside the bundle, such as ones already running, that every task of the bundle waits for. At most 20."`
	Note      string     `json:"note,omitempty" description:"Why this order, at most 2000 characters; the approval card shows it."`
}

// ApproveLadoApprovalBundleRequest is the developer's approval of a bundle,
// signed by the desktop app.
type ApproveLadoApprovalBundleRequest struct {
	Items     []ApproveLadoApprovalBundleItemRequest `json:"items" description:"The items the developer keeps, each an item of the bundle at most once."`
	DropWaits []string                               `json:"dropWaits,omitempty" description:"Task ids the developer stops waiting for: after tasks or tasks of the bundle. Every other wait stays, even one on an item left out."`
}

// ApproveLadoApprovalBundleItemRequest is one item the developer approves,
// with the hashes the desktop app read from the daemon.
type ApproveLadoApprovalBundleItemRequest struct {
	RevisionID   string `json:"revisionId"`
	SHA256       string `json:"sha256" description:"The revision's sha256 as the plan read answered it."`
	PolicySHA256 string `json:"policySha256" description:"The project's effective rules sha256 as the effective read answered it."`
	Stage        int    `json:"stage" minimum:"1" maximum:"20" description:"The stage the developer chose for the item."`
}

// LadoApprovalBundleTaskResponse is a task a bundle waits for from outside.
type LadoApprovalBundleTaskResponse struct {
	TaskID string `json:"taskId"`
	Issue  string `json:"issue,omitempty" description:"The task's canonical issue id."`
	Title  string `json:"title,omitempty"`
	State  string `json:"state,omitempty" description:"The task's derived state, as a task read answers it."`
}

// LadoApprovalBundleItemResponse is one item of a bundle with what the card
// shows of it.
type LadoApprovalBundleItemResponse struct {
	Position       int    `json:"position"`
	Stage          int    `json:"stage"`
	TaskID         string `json:"taskId"`
	Issue          string `json:"issue,omitempty" description:"The task's canonical issue id."`
	Title          string `json:"title,omitempty"`
	TaskState      string `json:"taskState,omitempty" description:"The task's derived state, as a task read answers it."`
	RevisionID     string `json:"revisionId" description:"The plan revision the proposal pinned."`
	RevisionNumber int    `json:"revisionNumber"`
	SHA256         string `json:"sha256" description:"The pinned revision's sha256."`
	Risk           string `json:"risk,omitempty" description:"The plan's risk level (low, medium or high)."`
	Parts          int    `json:"parts" description:"How many parts the plan splits into; 0 for one worker."`
	IssueChanged   bool   `json:"issueChanged" description:"The issue reads otherwise than the plan expects; approving the item anyway sends the task back to review when it would start."`
	Current        bool   `json:"current" description:"The pinned revision is still the task's latest."`
	Approvable     bool   `json:"approvable" description:"The item may be approved now."`
	ApprovalID     string `json:"approvalId,omitempty" description:"The approval an approved bundle gave the item; omitted for an item the developer left out."`
}

// LadoApprovalBundleResponse is an approval bundle.
type LadoApprovalBundleResponse struct {
	ID                    string                           `json:"id"`
	ProjectID             string                           `json:"projectId"`
	OrchestratorSessionID string                           `json:"orchestratorSessionId" description:"The orchestrator that proposed it, as it named itself."`
	State                 string                           `json:"state" enum:"proposed,approved,dismissed,superseded"`
	Note                  string                           `json:"note,omitempty"`
	SupersededBy          string                           `json:"supersededBy,omitempty" description:"The newer proposal of the same orchestrator that replaced it."`
	SupersededCount       int                              `json:"supersededCount" description:"How many earlier proposals of the orchestrator this one replaced."`
	After                 []LadoApprovalBundleTaskResponse `json:"after"`
	Items                 []LadoApprovalBundleItemResponse `json:"items"`
	CreatedAt             time.Time                        `json:"createdAt"`
	DecidedAt             *time.Time                       `json:"decidedAt,omitempty" description:"When it was approved, dismissed or replaced."`
}

// LadoApprovalBundleListResponse is an orchestrator's open proposals and the
// ones decided in the last 24 hours, newest first.
type LadoApprovalBundleListResponse struct {
	Bundles []LadoApprovalBundleResponse `json:"bundles"`
}

// LadoApprovalBundleApprovalResponse is the approval one item received.
type LadoApprovalBundleApprovalResponse struct {
	RevisionID string   `json:"revisionId"`
	TaskID     string   `json:"taskId"`
	ApprovalID string   `json:"approvalId"`
	WaitsFor   []string `json:"waitsFor" description:"The tasks that must merge before the task starts."`
}

// LadoApprovalBundleApproveResponse is an approved bundle and the approvals
// of its items.
type LadoApprovalBundleApproveResponse struct {
	Bundle    LadoApprovalBundleResponse           `json:"bundle"`
	Approvals []LadoApprovalBundleApprovalResponse `json:"approvals"`
}
