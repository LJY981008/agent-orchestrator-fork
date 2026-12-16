package domain

// LADO fork: the facts the review and verification metrics of a project are
// computed from (issue #126, docs/LJY-PRD/TDD.md §5.11). The store reads
// them from the records LADO and AO already keep; service/ladometrics derives
// the metrics from them at request time. Nothing here is stored.

import (
	"encoding/json"
	"time"
)

// LadoMetricsExecution is one top-level execution of a project's task (an
// empty role or integration) with what the metrics read of its task, its
// queue entry's plan revision and its settlement.
type LadoMetricsExecution struct {
	SessionID    SessionID
	TaskID       LadoTaskID
	QueueEntryID LadoQueueEntryID
	Role         string
	// RevisionID is the plan revision the execution's queue entry was
	// approved at.
	RevisionID LadoPlanRevisionID
	IssueRef   IssueID
	IssueRepo  string
	// TaskCancelledAt is when the task was cancelled; zero while it is not.
	TaskCancelledAt time.Time
	StartedAt       time.Time
	BaseRemote      string
	BaseBranch      string
	// SettledAt is zero while the execution is not settled.
	SettledAt      time.Time
	SettledPRURL   string
	SettledPRState string
}

// LadoMetricsTaskRevision is one queue entry of a task: when it was queued
// and the plan revision its approval approved. A task re-planned after a run
// started has an entry of another revision queued later.
type LadoMetricsTaskRevision struct {
	TaskID     LadoTaskID
	EntryID    LadoQueueEntryID
	RevisionID LadoPlanRevisionID
	EnqueuedAt time.Time
}

// LadoMetricsPR is one PR of an execution as the metrics count it: a tracked
// PR (#64) that was not replaced, or, for an execution that tracks none, the
// session's newest PR. A replaced tracked PR is left out: its execution went
// on with another PR, so it was neither rejected nor abandoned.
type LadoMetricsPR struct {
	SessionID SessionID
	URL       string
	Number    int
	Title     string
	State     PRState
	// MergeCommitSHA is empty while the provider did not report one.
	MergeCommitSHA string
	// MergedAt is zero while the provider did not report the merge time.
	MergedAt     time.Time
	TargetBranch string
	Provider     string
	Host         string
	Repo         string
	// Tracked tells a tracked PR from the session's newest one; Position is
	// the tracked PR's merge order.
	Tracked  bool
	Position int
	// SettledPRState is how LADO settled the PR: merged, closed or empty.
	SettledPRState string
}

// LadoMetricsVerification is the last verification record of an execution's
// head with the time LADO first saw the head: the first command run on it,
// else its first recorded fail, else the record's computation time (which
// every recomputation overwrites, so the time is an approximation).
type LadoMetricsVerification struct {
	SessionID   SessionID
	HeadSHA     string
	PRURL       string
	Outcome     LadoVerifyOutcome
	Items       []LadoVerifyItem
	ComputedAt  time.Time
	FirstSeenAt time.Time
}

// LadoMetricsReviewRun is one AO review run of an execution's session.
type LadoMetricsReviewRun struct {
	ID        string
	SessionID SessionID
	PRURL     string
	TargetSHA string
	Status    ReviewRunStatus
	// Verdict is empty for a run that ended without one (cancelled,
	// superseded or failed).
	Verdict        ReviewVerdict
	GithubReviewID string
	CreatedAt      time.Time
}

// LadoMetricsRelay is one orchestrator instruction relayed to a worker of a
// task and delivered.
type LadoMetricsRelay struct {
	ID              string
	TaskID          LadoTaskID
	WorkerSessionID SessionID
	WorkerRole      string
	PartID          string
	CreatedAt       time.Time
	DeliveredAt     time.Time
}

// LadoMetricsAuditEvent is one integration.approved or integration.revoked
// audit event of an execution. The metrics read approvals and revocations
// here because a renewed approval (RenewLadoIntegrationApproval) overwrites
// the approved and revoked times of its row.
type LadoMetricsAuditEvent struct {
	ID        int64
	SessionID SessionID
	Action    string
	At        time.Time
	Payload   json.RawMessage
}

// LadoMetricsPRComment is one comment AO keeps for a PR. ReviewID is the
// provider review the comment belongs to, empty where the provider gives
// none (GitLab).
type LadoMetricsPRComment struct {
	PRURL     string
	CommentID string
	ThreadID  string
	ReviewID  string
	Author    string
	Body      string
	IsBot     bool
	CreatedAt time.Time
}

// LadoMetricsPartRun is one parts run of a project's task: its queue entry,
// when its parts started and its parts.
type LadoMetricsPartRun struct {
	QueueEntryID   LadoQueueEntryID
	TaskID         LadoTaskID
	PartsStartedAt time.Time
	Parts          []LadoMetricsPart
}

// LadoMetricsPart is one part of a parts run as it stands: its phase, state,
// last worker session and when its row last changed (for a merged part,
// about when it merged).
type LadoMetricsPart struct {
	PartID    string
	Phase     int
	State     string
	SessionID SessionID
	UpdatedAt time.Time
}

// LadoMetricsWorker is one execution of any role of a project's task with
// the times the parallel efficiency reads: its session's creation and first
// signal, its first done report, the verification loop's times (with their
// estimated marks), its first integration approval and its last activity.
// A zero time is one LADO does not know.
type LadoMetricsWorker struct {
	SessionID    SessionID
	TaskID       LadoTaskID
	QueueEntryID LadoQueueEntryID
	Role         string
	PartID       string
	StartedAt    time.Time
	SettledAt    time.Time
	SettledState string
	// SessionFound is false when the session row is gone; SessionTerminated
	// tells an ended session from a live one.
	SessionFound      bool
	SessionTerminated bool
	SessionCreatedAt  time.Time
	FirstSignalAt     time.Time
	FirstDoneAt       time.Time
	PRSeenAt          time.Time
	PRSeenEstimated   bool
	VerifiedAt        time.Time
	VerifiedEstimated bool
	FirstApprovedAt   time.Time
	LastActivityAt    time.Time
}

// LadoMetricsPartEvent is one audit event of a parts run: parts.started,
// part.dispatched, part.merged or integration.dispatched, with the part it
// names (empty for the run's own events).
type LadoMetricsPartEvent struct {
	QueueEntryID LadoQueueEntryID
	At           time.Time
	Action       string
	Part         string
}

// LadoMetricsOverlap counts what overlaps cost a project: the integration
// approvals revoked since a time by reason (domain.LadoCodeBaseOverlap,
// LadoIntegrationSiblingRevoked), and what waits for an overlap now: open
// queue entries waiting for another task's files (LadoWaitingPathsOverlap)
// and parts of running parts runs waiting for a sibling part's files
// (LadoWaitingPartOverlap). There is no record of past waits.
type LadoMetricsOverlap struct {
	RevokedByReason map[string]int
	WaitingTasksNow int
	WaitingPartsNow int
}
