package controllers

// LADO fork: DTOs of a project's review and verification metrics (issue
// #126, docs/LJY-PRD/TDD.md §5.11). Times are RFC 3339, durations whole
// milliseconds, multipliers and shares numbers rounded to two decimals.

import "time"

// LadoReviewMetricsQuery selects the project and the period of the metrics.
type LadoReviewMetricsQuery struct {
	ProjectID string `path:"projectId" description:"Project whose metrics are computed."`
	Days      int    `query:"days,omitempty" minimum:"1" maximum:"3650" description:"How many days back the executions started. Defaults to 90."`
}

// LadoReviewMetricsResponse is a project's review and verification metrics
// over a period, computed at read time from the records LADO keeps.
type LadoReviewMetricsResponse struct {
	ProjectID  string    `json:"projectId"`
	Days       int       `json:"days"`
	Since      time.Time `json:"since" description:"The start of the period: executions that started from then on count."`
	ComputedAt time.Time `json:"computedAt"`
	Truncated  bool      `json:"truncated" description:"The period has more executions, parts runs or workers than the bounds (500, 500, 2000); the metrics read the newest of them."`
	// SameHeadSince is null while the project has no fail row.
	SameHeadSince     *time.Time                             `json:"sameHeadSince" description:"When LADO first recorded a verification item failing on a head; same head fails and their clearing are known only from then on. null while there is none."`
	Merged            LadoReviewMetricsMergedResponse        `json:"merged"`
	BeforeIntegration LadoReviewMetricsBeforeIntegrationBody `json:"beforeIntegration"`
	Review            LadoReviewMetricsReviewResponse        `json:"review"`
	Verify            []LadoReviewMetricsVerifyKindResponse  `json:"verify" description:"One row per verification item, in item order with database changes last."`
	Parallel          LadoReviewMetricsParallelResponse      `json:"parallel"`
}

// LadoReviewMetricsMergedResponse is what happened to the merged PRs after
// their merge: reverted, followed by a fix, clean, or unknown.
type LadoReviewMetricsMergedResponse struct {
	Total         int                                   `json:"total"`
	Reverted      int                                   `json:"reverted"`
	FollowedByFix int                                   `json:"followedByFix"`
	Clean         int                                   `json:"clean"`
	Unknown       int                                   `json:"unknown" description:"PRs without a merge commit, or whose base could not be read."`
	Bases         []LadoReviewMetricsBaseResponse       `json:"bases" description:"The base refs read, without a fetch: commits after their tip time are not seen."`
	Items         []LadoReviewMetricsMergedItemResponse `json:"items" description:"At most 20 reverted, fixed or unknown PRs: reverts first, then fixes, then unknowns, newest merge first."`
}

// LadoReviewMetricsBaseResponse is one base ref read.
type LadoReviewMetricsBaseResponse struct {
	Repo   string    `json:"repo,omitempty" description:"The repository of the PRs whose base this is."`
	Ref    string    `json:"ref"`
	TipSHA string    `json:"tipSha"`
	TipAt  time.Time `json:"tipAt"`
}

// LadoReviewMetricsMergedItemResponse is one merged PR that was reverted,
// fixed or could not be read.
type LadoReviewMetricsMergedItemResponse struct {
	TaskID    string    `json:"taskId"`
	IssueRef  string    `json:"issueRef,omitempty"`
	PRURL     string    `json:"prUrl"`
	PRNumber  int       `json:"prNumber"`
	Repo      string    `json:"repo,omitempty"`
	Kind      string    `json:"kind" enum:"revert,fix,unknown"`
	CommitSHA string    `json:"commitSha,omitempty" description:"The revert or fix commit; omitted for an unknown PR."`
	Subject   string    `json:"subject,omitempty" description:"The commit's effective subject: a merge commit's first body line."`
	Reason    string    `json:"reason,omitempty" enum:"no_commit_reader,no_merge_commit,read_failed" description:"Why the PR is unknown."`
	MergedAt  time.Time `json:"mergedAt"`
}

// LadoReviewMetricsBeforeIntegrationBody counts the period's executions and
// how the developer turned them back before an integration approval.
type LadoReviewMetricsBeforeIntegrationBody struct {
	Executions int `json:"executions"`
	Approved   int `json:"approved"`
	Merged     int `json:"merged"`
	Rejected   int `json:"rejected" description:"Settled closed without a merge, or the task was cancelled before a merge."`
	Replanned  int `json:"replanned" description:"The task was queued again with another plan revision after the execution started, and the execution did not merge."`
	Relayed    int `json:"relayed" description:"An orchestrator instruction reached a worker of the task before the integration approval."`
}

// LadoReviewMetricsReviewResponse is what AO reviews asking for changes led
// to, and the priorities of the review's inline comments.
type LadoReviewMetricsReviewResponse struct {
	ChangesRequested int                               `json:"changesRequested"`
	FollowedByPush   int                               `json:"followedByPush" description:"Review runs asking for changes after which LADO first saw another head of the PR; the first-seen time is approximate."`
	ApprovedAfter    int                               `json:"approvedAfter" description:"Of those, the runs an approving review followed."`
	Comments         LadoReviewMetricsCommentsResponse `json:"comments"`
}

// LadoReviewMetricsCommentsResponse counts the review's inline comments by
// the priority tag the AO reviewer puts first.
type LadoReviewMetricsCommentsResponse struct {
	P0          int  `json:"p0"`
	P1          int  `json:"p1"`
	P2          int  `json:"p2"`
	Untagged    int  `json:"untagged"`
	Approximate bool `json:"approximate" description:"Some comments carry no review id (GitLab): the first comment of each thread counted, which includes threads people opened."`
}

// LadoReviewMetricsVerifyKindResponse is how one verification item's blocks
// ended.
type LadoReviewMetricsVerifyKindResponse struct {
	Kind            string `json:"kind" enum:"required_checks,commands,commit_messages,paths,base_branch,protection,review,evidence,db_changes"`
	Blocked         int    `json:"blocked"`
	Fixed           int    `json:"fixed" description:"Another head of the PR passed."`
	SameHead        int    `json:"sameHead" description:"The same head passed again on a rerun: commands, required checks and review only, counted as false positives."`
	ResolvedOffCode int    `json:"resolvedOffCode" description:"The same head passed after a change outside the code: a PR title, a plan, a rule, the base."`
	Overridden      int    `json:"overridden" description:"Still blocking when the PR merged."`
	Abandoned       int    `json:"abandoned" description:"Still blocking when the PR closed or the task was cancelled."`
	Open            int    `json:"open"`
}

// LadoReviewMetricsParallelResponse is the parallel efficiency of the
// period's parts runs.
type LadoReviewMetricsParallelResponse struct {
	PartRuns                int                                    `json:"partRuns"`
	CompleteRuns            int                                    `json:"completeRuns" description:"Parts runs whose parts all merged with known start, done and merge times."`
	MedianWallMs            int64                                  `json:"medianWallMs" description:"From the parts start to the last part's merge."`
	MedianWorkMs            int64                                  `json:"medianWorkMs" description:"The sum of each part's time from its start to its first done report."`
	MedianMultiplier        float64                                `json:"medianMultiplier" description:"Work over wall."`
	MedianPartsShare        float64                                `json:"medianPartsShare" description:"The parts phase's share of the whole execution, to the first integration approval."`
	MedianOverallMultiplier float64                                `json:"medianOverallMultiplier"`
	ByPhases                []LadoReviewMetricsPhaseBucketResponse `json:"byPhases" description:"One row per phase count: 1, 2, 3 and 4+."`
	Serial                  LadoReviewMetricsSerialResponse        `json:"serial"`
	PerPart                 LadoReviewMetricsPerPartResponse       `json:"perPart"`
	Overlap                 LadoReviewMetricsOverlapResponse       `json:"overlap"`
	Concurrency             LadoReviewMetricsConcurrencyResponse   `json:"concurrency"`
}

// LadoReviewMetricsPhaseBucketResponse is the complete runs with one number
// of phases.
type LadoReviewMetricsPhaseBucketResponse struct {
	Phases           string  `json:"phases" enum:"1,2,3,4+"`
	Runs             int     `json:"runs"`
	MedianParts      int     `json:"medianParts"`
	MedianWallMs     int64   `json:"medianWallMs"`
	MedianMultiplier float64 `json:"medianMultiplier"`
}

// LadoReviewMetricsSpanResponse is the median of a span and how many spans
// it is of.
type LadoReviewMetricsSpanResponse struct {
	Count    int   `json:"count"`
	MedianMs int64 `json:"medianMs"`
}

// LadoReviewMetricsSerialResponse is the integration execution's serial
// spans, without estimated times.
type LadoReviewMetricsSerialResponse struct {
	IntegrationToPR    LadoReviewMetricsSpanResponse `json:"integrationToPr"`
	PRToVerified       LadoReviewMetricsSpanResponse `json:"prToVerified"`
	VerifiedToApproval LadoReviewMetricsSpanResponse `json:"verifiedToApproval"`
}

// LadoReviewMetricsPerPartResponse is the fixed cost each part pays.
type LadoReviewMetricsPerPartResponse struct {
	SpawnToFirstSignal LadoReviewMetricsSpanResponse `json:"spawnToFirstSignal"`
	DoneToMerged       LadoReviewMetricsSpanResponse `json:"doneToMerged"`
}

// LadoReviewMetricsOverlapResponse is what overlaps cost.
type LadoReviewMetricsOverlapResponse struct {
	ApprovalsRevoked  int `json:"approvalsRevoked" description:"Integration approvals revoked for a base overlap."`
	SiblingsRevoked   int `json:"siblingsRevoked" description:"Integration approvals revoked because a sibling PR changed."`
	BaseOverlapBlocks int `json:"baseOverlapBlocks"`
	WaitingTasksNow   int `json:"waitingTasksNow" description:"The current state only: LADO keeps no history of overlap waits."`
	WaitingPartsNow   int `json:"waitingPartsNow" description:"The current state only."`
}

// LadoReviewMetricsConcurrencyResponse is how many workers ran at once,
// without resolve workers.
type LadoReviewMetricsConcurrencyResponse struct {
	AvgWorkers  float64 `json:"avgWorkers"`
	PeakWorkers int     `json:"peakWorkers"`
	Workers     int     `json:"workers"`
	UnknownEnd  int     `json:"unknownEnd" description:"Ended workers whose end LADO could not tell; counted here and nowhere else."`
}
