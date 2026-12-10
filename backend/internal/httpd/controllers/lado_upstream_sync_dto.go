package controllers

// LADO fork: DTOs of a project's upstream sync (issue #136). Times are
// RFC 3339.

import (
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// LadoUpstreamSyncResponse is a project's upstream sync setting with the
// last check's result.
type LadoUpstreamSyncResponse struct {
	ProjectID string `json:"projectId"`
	Remote    string `json:"remote" description:"The git remote of the upstream in the project's repository; empty while the setting is off, which leaves no commit out and checks nothing."`
	RemoteURL string `json:"remoteUrl" description:"The remote's URL when the setting was saved, without credentials. commit_messages leaves upstream commits out only while the remote still has this URL."`
	Branch    string `json:"branch" description:"The upstream branch."`
	Ref       string `json:"ref" description:"The upstream's remote-tracking ref, refs/remotes/<remote>/<branch>; empty while the setting is off."`
	// The periodic check.
	CheckEnabled     bool `json:"checkEnabled" description:"The periodic check runs every intervalDays days; a check can run by hand either way."`
	IntervalDays     int  `json:"intervalDays"`
	CommitThreshold  int  `json:"commitThreshold" description:"A check opens a sync issue and task at this many new upstream commits or more."`
	OverlapThreshold int  `json:"overlapThreshold" description:"A check opens a sync issue and task at this many overlapping files or more; 0 does not look at overlaps."`
	// The limits the app's form shows.
	MinIntervalDays     int `json:"minIntervalDays"`
	MaxIntervalDays     int `json:"maxIntervalDays"`
	MinCommitThreshold  int `json:"minCommitThreshold"`
	MaxCommitThreshold  int `json:"maxCommitThreshold"`
	MaxOverlapThreshold int `json:"maxOverlapThreshold"`
	// The sync task a check created last.
	SyncTaskID   string                     `json:"syncTaskId,omitempty" description:"The LADO task of the sync issue a check created last; a check creates the next one only after it closed. Omitted until a check created one."`
	SyncIssueRef string                     `json:"syncIssueRef,omitempty" description:"That task's issue, such as github:owner/name#12; omitted without one."`
	LastCheck    *LadoUpstreamCheckResponse `json:"lastCheck,omitempty" description:"The last check's result; omitted until the first check."`
	UpdatedAt    *time.Time                 `json:"updatedAt,omitempty" description:"When the setting was saved; omitted while it is the defaults."`
}

// LadoUpstreamCheckResponse is the result of one check.
type LadoUpstreamCheckResponse struct {
	At           time.Time `json:"at"`
	UpstreamSHA  string    `json:"upstreamSha" description:"The upstream branch's commit the check compared; empty when it could not be read."`
	BaseSHA      string    `json:"baseSha" description:"The fork's base branch's commit the check compared."`
	NewCommits   int       `json:"newCommits" description:"The upstream commits after the merge-base."`
	OverlapFiles int       `json:"overlapFiles" description:"How many files both the upstream and the fork's base changed after the merge-base."`
	Outcome      string    `json:"outcome" enum:"up_to_date,notified,issue_created,open_task,error" description:"up_to_date: no new upstream commit; notified: under the thresholds, the orchestrator was told; issue_created: over a threshold, a sync issue and task were created; open_task: over a threshold while the sync task is still open, the orchestrator was told; error: the check failed."`
	Error        string    `json:"error,omitempty" description:"Why the check failed, without credentials; omitted otherwise."`
}

// UpdateLadoUpstreamSyncRequest replaces a project's upstream sync setting.
// LADO pins the remote's URL when it saves; the sync task and the last check
// stay as they are.
type UpdateLadoUpstreamSyncRequest struct {
	Remote           string `json:"remote" maxLength:"200" description:"The git remote of the upstream; empty turns the setting off. It must exist in the project's repository with another URL than the base remote's."`
	Branch           string `json:"branch" minLength:"1" maxLength:"200" description:"The upstream branch, such as main."`
	CheckEnabled     bool   `json:"checkEnabled"`
	IntervalDays     int    `json:"intervalDays" minimum:"1" maximum:"30"`
	CommitThreshold  int    `json:"commitThreshold" minimum:"1" maximum:"100000"`
	OverlapThreshold int    `json:"overlapThreshold" minimum:"0" maximum:"10000" description:"0 does not look at overlaps."`
}

func ladoUpstreamSyncResponse(s domain.LadoUpstreamSync) LadoUpstreamSyncResponse {
	resp := LadoUpstreamSyncResponse{
		ProjectID:           string(s.ProjectID),
		Remote:              s.Remote,
		RemoteURL:           s.RemoteURL,
		Branch:              s.Branch,
		Ref:                 s.Ref(),
		CheckEnabled:        s.CheckEnabled,
		IntervalDays:        s.IntervalDays,
		CommitThreshold:     s.CommitThreshold,
		OverlapThreshold:    s.OverlapThreshold,
		MinIntervalDays:     domain.LadoUpstreamMinIntervalDays,
		MaxIntervalDays:     domain.LadoUpstreamMaxIntervalDays,
		MinCommitThreshold:  domain.LadoUpstreamMinCommitThreshold,
		MaxCommitThreshold:  domain.LadoUpstreamMaxCommitThreshold,
		MaxOverlapThreshold: domain.LadoUpstreamMaxOverlapThreshold,
		SyncTaskID:          string(s.SyncTaskID),
		SyncIssueRef:        string(s.SyncIssueRef),
		UpdatedAt:           ladoOptionalUTC(s.UpdatedAt),
	}
	if c := s.LastCheck; c != nil {
		resp.LastCheck = &LadoUpstreamCheckResponse{
			At: c.At.UTC(), UpstreamSHA: c.UpstreamSHA, BaseSHA: c.BaseSHA,
			NewCommits: c.NewCommits, OverlapFiles: c.OverlapFiles,
			Outcome: string(c.Outcome), Error: c.Error,
		}
	}
	return resp
}
