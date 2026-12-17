package controllers

// LADO fork: DTOs of LADO self-watch (issue #170). LADO watches its own
// failures, groups them into incidents, has a read-only session analyse an
// incident and files it as an issue on the project. No response carries an
// incident's samples or analysis text: the issue has them, with the
// project's redact terms applied.

import "time"

// LadoSelfIncidentIDParam names one self-watch incident of a project.
type LadoSelfIncidentIDParam struct {
	ProjectID  string `path:"projectId" description:"Project the incident belongs to."`
	IncidentID int64  `path:"incidentId" minimum:"1" description:"Self-watch incident id."`
}

// LadoSelfReportIncidentIDParam names the incident an analysis session
// reports on. The route has no project: the incident and the calling
// session tell it.
type LadoSelfReportIncidentIDParam struct {
	IncidentID int64 `path:"incidentId" minimum:"1" description:"Self-watch incident id the analysis is for."`
}

// UpdateLadoSelfWatchRequest is a project's whole self-watch settings.
type UpdateLadoSelfWatchRequest struct {
	Enabled                bool     `json:"enabled" description:"Watch LADO's own failures for this project. Only one project can have it on."`
	Sources                []string `json:"sources" items.enum:"daemon_log,lado_failure,ci_flake,worker_report,automation" description:"Where LADO looks for failures; each at most once."`
	Repository             string   `json:"repository" description:"Canonical id of the repository the issues go to; empty when the project has one repository."`
	ErrorMinCount          int      `json:"errorMinCount" minimum:"1" maximum:"1000" description:"Occurrences of an error in a cycle before it is analysed."`
	WarnMinCount           int      `json:"warnMinCount" minimum:"1" maximum:"10000" description:"Occurrences of a warning in a cycle before it is analysed."`
	DailyIssueCap          int      `json:"dailyIssueCap" minimum:"1" maximum:"20" description:"Issues filed in the last 24 hours at most."`
	AutoPlan               bool     `json:"autoPlan" description:"Request a plan for a filed incident's task."`
	AutoPlanDailyCap       int      `json:"autoPlanDailyCap" minimum:"1" maximum:"20" description:"Automatic plan requests in the last 24 hours at most."`
	AnalysisDailyCap       int      `json:"analysisDailyCap" minimum:"1" maximum:"20" description:"Analysis sessions started in the last 24 hours at most."`
	AnalysisTimeoutMinutes int      `json:"analysisTimeoutMinutes" minimum:"5" maximum:"120" description:"Minutes an analysis session may run before LADO stops it."`
	RedactTerms            []string `json:"redactTerms" description:"Terms LADO replaces in issues, besides secrets: at most 50, each 2 to 100 characters without control characters."`
}

// SetLadoSelfIncidentIgnoredRequest ignores an incident or takes it back.
type SetLadoSelfIncidentIgnoredRequest struct {
	Ignored bool `json:"ignored" description:"An ignored incident counts occurrences but is never analysed or filed."`
}

// SubmitLadoSelfAnalysisReportRequest is an analysis session's report.
type SubmitLadoSelfAnalysisReportRequest struct {
	SessionID string `json:"sessionId" description:"The analysis session sending the report; it must be the incident's running analysis."`
	Content   string `json:"content" description:"The report: front matter (incident, duplicate_of, upstream_candidate) and a body of at most 32 KiB with a non-empty '## 원인 후보' section."`
}

// LadoSelfWatchSettingsResponse is a project's self-watch settings.
type LadoSelfWatchSettingsResponse struct {
	Enabled                bool       `json:"enabled"`
	Sources                []string   `json:"sources" items.enum:"daemon_log,lado_failure,ci_flake,worker_report,automation"`
	Repository             string     `json:"repository" description:"Canonical id of the repository the issues go to; empty when the project has one repository."`
	ErrorMinCount          int        `json:"errorMinCount" minimum:"1" maximum:"1000"`
	WarnMinCount           int        `json:"warnMinCount" minimum:"1" maximum:"10000"`
	DailyIssueCap          int        `json:"dailyIssueCap" minimum:"1" maximum:"20"`
	AutoPlan               bool       `json:"autoPlan"`
	AutoPlanDailyCap       int        `json:"autoPlanDailyCap" minimum:"1" maximum:"20"`
	AnalysisDailyCap       int        `json:"analysisDailyCap" minimum:"1" maximum:"20"`
	AnalysisTimeoutMinutes int        `json:"analysisTimeoutMinutes" minimum:"5" maximum:"120"`
	RedactTerms            []string   `json:"redactTerms"`
	UpdatedAt              *time.Time `json:"updatedAt,omitempty" nullable:"false" description:"When the settings were last saved; omitted before they were."`
}

// LadoSelfWatchTodayResponse counts what self-watch did in the last 24
// hours, against its caps.
type LadoSelfWatchTodayResponse struct {
	Issues   int `json:"issues" minimum:"0" description:"Issues filed."`
	Plans    int `json:"plans" minimum:"0" description:"Automatic plan requests."`
	Analyses int `json:"analyses" minimum:"0" description:"Analysis sessions started."`
}

// LadoSelfIncidentResponse is one group of the same failure. Times not yet
// reached are omitted.
type LadoSelfIncidentResponse struct {
	ID          int64     `json:"id" minimum:"1"`
	Source      string    `json:"source" enum:"daemon_log,lado_failure,ci_flake,worker_report,automation"`
	Level       string    `json:"level" enum:"error,warn"`
	Kind        string    `json:"kind" description:"What failed: a log message, an HTTP 5xx route, a failure code or a check name."`
	Location    string    `json:"location" description:"The component or table the failure is in."`
	Count       int       `json:"count" minimum:"0" description:"Occurrences in all."`
	CycleCount  int       `json:"cycleCount" minimum:"0" description:"Occurrences in the current cycle, which the minimum counts compare to."`
	FirstSeenAt time.Time `json:"firstSeenAt"`
	LastSeenAt  time.Time `json:"lastSeenAt"`
	// State: collecting counts occurrences, queued waits for an analysis,
	// analyzing has a session running, analyzed has a report, filed opened
	// an issue, linked joined an open issue, held is stopped by Held.
	State             string `json:"state" enum:"collecting,queued,analyzing,analyzed,filed,linked,held"`
	Held              string `json:"held,omitempty" enum:"issue_cap,analysis_cap,create_failed,mode_off" description:"Why the incident is held; omitted when it is not."`
	AnalysisAttempts  int    `json:"analysisAttempts" minimum:"0"`
	AnalysisSessionID string `json:"analysisSessionId,omitempty" description:"The incident's latest analysis session."`
	AnalysisFailure   string `json:"analysisFailure,omitempty" description:"Why the latest analysis ended without a report, such as timed_out."`
	UpstreamCandidate bool   `json:"upstreamCandidate" description:"The analysis judged the failure to come from upstream AO code."`
	TaskID            string `json:"taskId,omitempty" description:"The LADO task of the filed issue."`
	IssueRef          string `json:"issueRef,omitempty" description:"The issue filed for the incident."`
	PreviousIssueRef  string `json:"previousIssueRef,omitempty" description:"The issue of an earlier cycle, closed before the failure came back."`
	LinkedTaskID      string `json:"linkedTaskId,omitempty" description:"The open task a linked incident joined."`
	DuplicateOf       string `json:"duplicateOf,omitempty" description:"The open issue the analysis found the incident to repeat."`
	// AutoPlanRequestedAt is when LADO requested the filed task's plan.
	AutoPlanRequestedAt *time.Time `json:"autoPlanRequestedAt,omitempty" nullable:"false"`
	AutoPlanHeld        string     `json:"autoPlanHeld,omitempty" enum:"cap,min_count,off,failed" description:"Why no plan was requested for the filed task; omitted when one was or none was due."`
	Ignored             bool       `json:"ignored"`
	AffectedSessions    []string   `json:"affectedSessions" description:"Sessions the failure touched, at most 20."`
	AffectedTasks       []string   `json:"affectedTasks" description:"LADO tasks the failure touched, at most 20."`
}

// LadoSelfWatchResponse is a project's self-watch with its incidents.
type LadoSelfWatchResponse struct {
	ProjectID string                        `json:"projectId"`
	LadoMode  bool                          `json:"ladoMode" description:"The project's LADO mode; self-watch files issues only while it is on."`
	TakenBy   string                        `json:"takenBy,omitempty" description:"Another project that has self-watch on; omitted when none has."`
	Settings  LadoSelfWatchSettingsResponse `json:"settings"`
	Today     LadoSelfWatchTodayResponse    `json:"today"`
	Incidents []LadoSelfIncidentResponse    `json:"incidents"`
}
