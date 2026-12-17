package domain

// LADO fork: self-watch (issue #170). LADO collects the problems AO and LADO
// themselves run into from five sources: the daemon's slog records (and HTTP
// 5xx), LADO failures, CI flakes, worker reports and automation failures. It
// keys them by fingerprint into incidents. An incident that reaches its
// level's minimum count is queued for a read-only analysis session, which
// reports cause candidates with evidence; LADO then files an issue and a LADO
// task in the self-watch repository and, within caps, requests a plan. One
// project at most has it on; it is off by default.
//
// The analysis session's client request id, its report command and the
// report grammar live here once: the worker gate, the session's hook, the
// instructions it reads and the CLI all take them from this file.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// LadoSelfWatchSource is where a self-watch event came from.
type LadoSelfWatchSource string

// The self-watch sources.
const (
	// LadoSelfSourceDaemonLog: the daemon's slog records at WARN or above and
	// its 'http request' records with a 5xx status.
	LadoSelfSourceDaemonLog LadoSelfWatchSource = "daemon_log"
	// LadoSelfSourceLadoFailure: failed plan workers and critics (not the
	// developer's cancellations) and the execution.timed_out and part.failed
	// audit events.
	LadoSelfSourceLadoFailure LadoSelfWatchSource = "lado_failure"
	// LadoSelfSourceCIFlake: a check of an open PR that failed and then
	// passed on the same commit.
	LadoSelfSourceCIFlake LadoSelfWatchSource = "ci_flake"
	// LadoSelfSourceWorkerReport: stuck and needs_input reports matching
	// LadoSelfReportMatches, account limits and stalls.
	LadoSelfSourceWorkerReport LadoSelfWatchSource = "worker_report"
	// LadoSelfSourceAutomation: failed automation runs.
	LadoSelfSourceAutomation LadoSelfWatchSource = "automation"
)

var ladoSelfWatchSources = []LadoSelfWatchSource{
	LadoSelfSourceDaemonLog, LadoSelfSourceLadoFailure, LadoSelfSourceCIFlake,
	LadoSelfSourceWorkerReport, LadoSelfSourceAutomation,
}

// LadoSelfWatchSources returns every source, in the order the app lists
// them.
func LadoSelfWatchSources() []LadoSelfWatchSource { return slices.Clone(ladoSelfWatchSources) }

// Valid reports whether s is one of the sources.
func (s LadoSelfWatchSource) Valid() bool { return slices.Contains(ladoSelfWatchSources, s) }

// LadoSelfEventLevel is how serious a self-watch event is.
type LadoSelfEventLevel string

// The event levels.
const (
	LadoSelfLevelError LadoSelfEventLevel = "error"
	LadoSelfLevelWarn  LadoSelfEventLevel = "warn"
)

// Valid reports whether l is error or warn.
func (l LadoSelfEventLevel) Valid() bool { return l == LadoSelfLevelError || l == LadoSelfLevelWarn }

// LadoSelfWatchLogKey is the slog key of the self mark: a record, or a
// logger's attributes, carrying slog.Bool(LadoSelfWatchLogKey, true) is
// self-watch's own and never becomes an event, so its warnings make no
// incident of their own.
const LadoSelfWatchLogKey = "lado_selfwatch"

// The defaults and bounds of the settings.
const (
	LadoSelfDefaultErrorMinCount          = 3
	LadoSelfDefaultWarnMinCount           = 20
	LadoSelfDefaultDailyIssueCap          = 3
	LadoSelfDefaultAutoPlan               = false
	LadoSelfDefaultAutoPlanDailyCap       = 2
	LadoSelfDefaultAnalysisDailyCap       = 3
	LadoSelfDefaultAnalysisTimeoutMinutes = 30

	LadoSelfMaxErrorMinCount          = 1000
	LadoSelfMaxWarnMinCount           = 10000
	LadoSelfMaxDailyIssueCap          = 20
	LadoSelfMaxAutoPlanDailyCap       = 20
	LadoSelfMaxAnalysisDailyCap       = 20
	LadoSelfMinAnalysisTimeoutMinutes = 5
	LadoSelfMaxAnalysisTimeoutMinutes = 120
	LadoSelfMaxRedactTerms            = 50
	LadoSelfMinRedactTermRunes        = 2
	LadoSelfMaxRedactTermRunes        = 100
)

// Limits of what an incident keeps and how often it is analyzed.
const (
	// LadoSelfEventDetailMaxBytes caps an event's evidence line.
	LadoSelfEventDetailMaxBytes = 1 << 10
	// LadoSelfIncidentMaxSamples, LadoSelfIncidentMaxSessions and
	// LadoSelfIncidentMaxTasks cap what an incident keeps of its occurrences.
	LadoSelfIncidentMaxSamples  = 5
	LadoSelfIncidentMaxSessions = 20
	LadoSelfIncidentMaxTasks    = 20
	// LadoSelfAnalysisMaxAttempts is how often one cycle of an incident is
	// analyzed at most.
	LadoSelfAnalysisMaxAttempts = 2
	// LadoSelfReportBodyMaxBytes caps a report's Markdown body.
	LadoSelfReportBodyMaxBytes = 32 << 10
)

// LadoSelfWatchSettings are the self-watch settings of a project.
type LadoSelfWatchSettings struct {
	ProjectID ProjectID
	Enabled   bool
	// Sources are the sources that are on; the default is all five.
	Sources []LadoSelfWatchSource
	// Repository is the canonical id of the repository the issues go to; ''
	// is the project's single repository.
	Repository string
	// ErrorMinCount and WarnMinCount are how often an error or a warning
	// incident must be seen in a cycle before it is analyzed.
	ErrorMinCount int
	WarnMinCount  int
	// DailyIssueCap caps the issues of the last 24 hours.
	DailyIssueCap int
	// AutoPlan requests a plan for a filed issue's task, at most
	// AutoPlanDailyCap times in the last 24 hours.
	AutoPlan         bool
	AutoPlanDailyCap int
	// AnalysisDailyCap caps the analyses started in the last 24 hours, and
	// AnalysisTimeoutMinutes one analysis.
	AnalysisDailyCap       int
	AnalysisTimeoutMinutes int
	// RedactTerms are words, such as a company name, every issue hides.
	RedactTerms []string
	// Cursors is how far each probed source was read; the server keeps it.
	Cursors   map[LadoSelfWatchSource]time.Time
	UpdatedAt time.Time
}

// DefaultLadoSelfWatchSettings are a project's settings before the developer
// saves any: off, every source, the project's repository.
func DefaultLadoSelfWatchSettings(project ProjectID) LadoSelfWatchSettings {
	return LadoSelfWatchSettings{
		ProjectID:              project,
		Sources:                LadoSelfWatchSources(),
		ErrorMinCount:          LadoSelfDefaultErrorMinCount,
		WarnMinCount:           LadoSelfDefaultWarnMinCount,
		DailyIssueCap:          LadoSelfDefaultDailyIssueCap,
		AutoPlan:               LadoSelfDefaultAutoPlan,
		AutoPlanDailyCap:       LadoSelfDefaultAutoPlanDailyCap,
		AnalysisDailyCap:       LadoSelfDefaultAnalysisDailyCap,
		AnalysisTimeoutMinutes: LadoSelfDefaultAnalysisTimeoutMinutes,
		RedactTerms:            []string{},
		Cursors:                map[LadoSelfWatchSource]time.Time{},
	}
}

// SourceOn reports whether source is on in s.
func (s LadoSelfWatchSettings) SourceOn(source LadoSelfWatchSource) bool {
	return slices.Contains(s.Sources, source)
}

// MinCount is how often an incident of level must be seen in a cycle before
// it is analyzed: WarnMinCount for a warning, ErrorMinCount otherwise.
func (s LadoSelfWatchSettings) MinCount(level LadoSelfEventLevel) int {
	if level == LadoSelfLevelWarn {
		return s.WarnMinCount
	}
	return s.ErrorMinCount
}

// AnalysisTimeout is AnalysisTimeoutMinutes as a duration.
func (s LadoSelfWatchSettings) AnalysisTimeout() time.Duration {
	return time.Duration(s.AnalysisTimeoutMinutes) * time.Minute
}

// LadoSelfWatchInput is the settings as the developer sets them.
type LadoSelfWatchInput struct {
	Enabled                bool
	Sources                []LadoSelfWatchSource
	Repository             string
	ErrorMinCount          int
	WarnMinCount           int
	DailyIssueCap          int
	AutoPlan               bool
	AutoPlanDailyCap       int
	AnalysisDailyCap       int
	AnalysisTimeoutMinutes int
	RedactTerms            []string
}

// LadoSelfWatchInvalidError is a refused settings input or analysis report.
// Field names the value, such as "sources[1]", "redactTerms[0]",
// "duplicate_of" or "body".
type LadoSelfWatchInvalidError struct {
	Field   string
	Message string
}

func (e *LadoSelfWatchInvalidError) Error() string {
	return fmt.Sprintf("invalid self-watch %s: %s", e.Field, e.Message)
}

func ladoSelfInvalid(field, format string, args ...any) error {
	return &LadoSelfWatchInvalidError{Field: field, Message: fmt.Sprintf(format, args...)}
}

// ValidateLadoSelfWatchInput checks a settings input before it is saved. It
// returns a *LadoSelfWatchInvalidError naming the first refused value.
// Whether the repository is one of the project's is checked where the list is
// known.
func ValidateLadoSelfWatchInput(in LadoSelfWatchInput) error {
	seen := map[LadoSelfWatchSource]bool{}
	for i, s := range in.Sources {
		field := "sources[" + strconv.Itoa(i) + "]"
		if !s.Valid() {
			return ladoSelfInvalid(field, "출처 %q 는 없습니다", string(s))
		}
		if seen[s] {
			return ladoSelfInvalid(field, "출처 %s 가 두 번 있습니다", string(s))
		}
		seen[s] = true
	}
	if !ladoLogValidRepository(in.Repository) {
		return ladoSelfInvalid("repository", "저장소 id 가 올바르지 않습니다")
	}
	for _, r := range []struct {
		field    string
		value    int
		min, max int
	}{
		{"errorMinCount", in.ErrorMinCount, 1, LadoSelfMaxErrorMinCount},
		{"warnMinCount", in.WarnMinCount, 1, LadoSelfMaxWarnMinCount},
		{"dailyIssueCap", in.DailyIssueCap, 1, LadoSelfMaxDailyIssueCap},
		{"autoPlanDailyCap", in.AutoPlanDailyCap, 1, LadoSelfMaxAutoPlanDailyCap},
		{"analysisDailyCap", in.AnalysisDailyCap, 1, LadoSelfMaxAnalysisDailyCap},
		{"analysisTimeoutMinutes", in.AnalysisTimeoutMinutes, LadoSelfMinAnalysisTimeoutMinutes, LadoSelfMaxAnalysisTimeoutMinutes},
	} {
		if r.value < r.min || r.value > r.max {
			return ladoSelfInvalid(r.field, "%d–%d 사이여야 합니다", r.min, r.max)
		}
	}
	if len(in.RedactTerms) > LadoSelfMaxRedactTerms {
		return ladoSelfInvalid("redactTerms", "가릴 용어는 %d개까지입니다", LadoSelfMaxRedactTerms)
	}
	terms := map[string]bool{}
	for i, term := range in.RedactTerms {
		field := "redactTerms[" + strconv.Itoa(i) + "]"
		n := utf8.RuneCountInString(term)
		switch {
		case ladoLogHasControl(term):
			return ladoSelfInvalid(field, "제어 문자는 쓸 수 없습니다")
		case strings.TrimSpace(term) != term:
			return ladoSelfInvalid(field, "앞뒤 공백 없이 적어 주세요")
		case n < LadoSelfMinRedactTermRunes || n > LadoSelfMaxRedactTermRunes:
			return ladoSelfInvalid(field, "%d–%d자여야 합니다", LadoSelfMinRedactTermRunes, LadoSelfMaxRedactTermRunes)
		}
		key := strings.ToLower(term)
		if terms[key] {
			return ladoSelfInvalid(field, "같은 용어가 이미 있습니다")
		}
		terms[key] = true
	}
	return nil
}

// LadoSelfEvent is one occurrence a self-watch source saw.
type LadoSelfEvent struct {
	Source LadoSelfWatchSource
	Level  LadoSelfEventLevel
	// Key is "<table>:<row key>" for a probed row, so a row read twice at the
	// cursor's time is counted once; it is "" for a slog event.
	Key string
	// Kind is the fingerprint key: the slog message, 'http 5xx <method>
	// <path>', a failure code or a check name.
	Kind string
	// Location is the component or table.
	Location string
	// Detail is one evidence line, at most LadoSelfEventDetailMaxBytes.
	Detail    string
	ProjectID ProjectID
	SessionID SessionID
	TaskID    LadoTaskID
	At        time.Time
}

// ladoSelfReportTerms are the words of a stuck or needs_input report that
// self-watch counts: refusals by hooks, permissions and classifiers, and
// limits.
var ladoSelfReportTerms = []string{
	"hook", "pretooluse", "permission", "classifier", "denied", "refused",
	"not allowed", "usage limit", "rate limit",
}

// LadoSelfReportMatches reports whether a worker's stuck or needs_input
// report note names a refusal or a limit, ignoring case: hook, PreToolUse,
// permission, classifier, denied, refused, not allowed, usage limit or rate
// limit. Other reports are the work's own business and are not counted.
func LadoSelfReportMatches(note string) bool {
	note = strings.ToLower(note)
	for _, term := range ladoSelfReportTerms {
		if strings.Contains(note, term) {
			return true
		}
	}
	return false
}

// LadoSelfIncidentID identifies a stored incident.
type LadoSelfIncidentID int64

// String is the id in decimal.
func (id LadoSelfIncidentID) String() string { return strconv.FormatInt(int64(id), 10) }

// LadoSelfIncidentState is where an incident is in its cycle.
type LadoSelfIncidentState string

// The incident states.
const (
	// LadoSelfIncidentCollecting: counting, below the minimum.
	LadoSelfIncidentCollecting LadoSelfIncidentState = "collecting"
	// LadoSelfIncidentQueued: waiting for an analysis session.
	LadoSelfIncidentQueued LadoSelfIncidentState = "queued"
	// LadoSelfIncidentAnalyzing: an analysis session runs.
	LadoSelfIncidentAnalyzing LadoSelfIncidentState = "analyzing"
	// LadoSelfIncidentAnalyzed: a report came, or the last attempt failed.
	LadoSelfIncidentAnalyzed LadoSelfIncidentState = "analyzed"
	// LadoSelfIncidentFiled: LADO made a task for it, with its issue or
	// waiting for the issue ref.
	LadoSelfIncidentFiled LadoSelfIncidentState = "filed"
	// LadoSelfIncidentLinked: the analysis found an open issue it repeats.
	LadoSelfIncidentLinked LadoSelfIncidentState = "linked"
	// LadoSelfIncidentHeld: a cap, a failed create or the LADO mode holds it.
	LadoSelfIncidentHeld LadoSelfIncidentState = "held"
)

var ladoSelfIncidentStates = []LadoSelfIncidentState{
	LadoSelfIncidentCollecting, LadoSelfIncidentQueued, LadoSelfIncidentAnalyzing, LadoSelfIncidentAnalyzed,
	LadoSelfIncidentFiled, LadoSelfIncidentLinked, LadoSelfIncidentHeld,
}

// LadoSelfIncidentStates returns every state, in cycle order.
func LadoSelfIncidentStates() []LadoSelfIncidentState { return slices.Clone(ladoSelfIncidentStates) }

// Valid reports whether s is one of the states.
func (s LadoSelfIncidentState) Valid() bool { return slices.Contains(ladoSelfIncidentStates, s) }

// LadoSelfHold is why a held incident waits.
type LadoSelfHold string

// The hold reasons.
const (
	LadoSelfHoldNone         LadoSelfHold = ""
	LadoSelfHoldIssueCap     LadoSelfHold = "issue_cap"
	LadoSelfHoldAnalysisCap  LadoSelfHold = "analysis_cap"
	LadoSelfHoldCreateFailed LadoSelfHold = "create_failed"
	LadoSelfHoldModeOff      LadoSelfHold = "mode_off"
)

// Valid reports whether h is one of the hold reasons, the empty one too.
func (h LadoSelfHold) Valid() bool {
	switch h {
	case LadoSelfHoldNone, LadoSelfHoldIssueCap, LadoSelfHoldAnalysisCap, LadoSelfHoldCreateFailed, LadoSelfHoldModeOff:
		return true
	}
	return false
}

// The failure codes of an analysis attempt.
const (
	LadoSelfAnalysisTimedOut           = "timed_out"
	LadoSelfAnalysisEndedWithoutReport = "ended_without_report"
	LadoSelfAnalysisNoReport           = "no_report"
	LadoSelfAnalysisSpawnFailed        = "spawn_failed"
	LadoSelfAnalysisAgentUnsupported   = "agent_unsupported"
	LadoSelfAnalysisDisabled           = "disabled"
	LadoSelfAnalysisModeOff            = "mode_off"
)

// LadoSelfIncident is one fingerprint of the self-watch project and what
// LADO counted and did of it.
type LadoSelfIncident struct {
	ID          LadoSelfIncidentID
	ProjectID   ProjectID
	Fingerprint string
	Source      LadoSelfWatchSource
	Level       LadoSelfEventLevel
	Kind        string
	Location    string
	// Samples are evidence lines, at most LadoSelfIncidentMaxSamples.
	Samples []string
	// Count is every occurrence, CycleCount those since the cycle started.
	Count          int
	CycleCount     int
	FirstSeenAt    time.Time
	LastSeenAt     time.Time
	CycleStartedAt time.Time
	// AffectedSessions and AffectedTasks are capped at
	// LadoSelfIncidentMaxSessions and LadoSelfIncidentMaxTasks.
	AffectedSessions []SessionID
	AffectedTasks    []LadoTaskID
	State            LadoSelfIncidentState
	Held             LadoSelfHold
	HeldAt           time.Time
	// AnalysisAttempts counts the analyses of the cycle.
	AnalysisAttempts   int
	AnalysisSessionID  SessionID
	AnalysisStartedAt  time.Time
	AnalysisFinishedAt time.Time
	// DuplicateCandidates are the issue refs the analysis instructions
	// listed: the issues of open LADO tasks and the open issues without a
	// card. A report's duplicate_of must be one of them.
	DuplicateCandidates []IssueID
	// Analysis is the report's body; AnalysisFailure the last failure code.
	Analysis          string
	DuplicateOf       IssueID
	UpstreamCandidate bool
	AnalysisFailure   string
	// TaskID is the task LADO made; IssueRef its issue, empty while the task
	// waits for one. PreviousIssueRef is the issue of the cycle before.
	TaskID           LadoTaskID
	IssueRef         IssueID
	PreviousIssueRef IssueID
	// LinkedTaskID is the live task of DuplicateOf; empty for an issue
	// without a card.
	LinkedTaskID        LadoTaskID
	IssueCreatedAt      time.Time
	AutoPlanRequestedAt time.Time
	AutoPlanHeld        LadoLogAutoPlanHold
	Ignored             bool
	IgnoredAt           time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// LadoSelfOccurrenceDelta is what the collector adds to one fingerprint in a
// batch.
type LadoSelfOccurrenceDelta struct {
	Project     ProjectID
	Fingerprint string
	Source      LadoSelfWatchSource
	Level       LadoSelfEventLevel
	Kind        string
	Location    string
	Delta       int
	FirstSeen   time.Time
	LastSeen    time.Time
	Samples     []string
	Sessions    []SessionID
	Tasks       []LadoTaskID
}

// LadoSelfAnalysisReport is what an analysis session reports.
type LadoSelfAnalysisReport struct {
	Incident LadoSelfIncidentID
	// DuplicateOf is the open issue the incident repeats; empty for none.
	DuplicateOf       IssueID
	UpstreamCandidate bool
	// Body is the Markdown after the front matter, with a non-empty
	// "## 원인 후보" section.
	Body string
}

// LadoSelfAnalysisQueue is what the analysis loop reads: the settings of the
// self-watch project and its queued and running incidents.
type LadoSelfAnalysisQueue struct {
	Settings LadoSelfWatchSettings
	Queued   []LadoSelfIncident
	Running  []LadoSelfIncident
}

// LadoSelfWatchToday counts what self-watch did in the last 24 hours.
type LadoSelfWatchToday struct {
	Issues   int
	Plans    int
	Analyses int
}

// LadoSelfWatchView is a project's self-watch as the app shows it.
type LadoSelfWatchView struct {
	Settings LadoSelfWatchSettings
	LadoMode bool
	// TakenBy is the other project that has self-watch on; empty when none
	// does.
	TakenBy   ProjectID
	Today     LadoSelfWatchToday
	Incidents []LadoSelfIncident
}

// LadoSelfPRCheck is one CI check of an open PR the ci_flake source reads.
type LadoSelfPRCheck struct {
	PRURL      string
	Name       string
	CommitHash string
	Status     string
	SessionID  SessionID
	TaskID     LadoTaskID
}

// LadoSelfIssueInput is the issue self-watch asks a task to be made with.
type LadoSelfIssueInput struct {
	ProjectID  ProjectID
	Repository string
	Title      string
	Body       string
}

// The errors of the self-watch store.
var (
	// ErrLadoSelfWatchTaken: another project already has self-watch on.
	ErrLadoSelfWatchTaken = errors.New("LADO self-watch is on in another project")
	// ErrLadoSelfIncidentNotFound: no such incident.
	ErrLadoSelfIncidentNotFound = errors.New("LADO self-watch incident not found")
	// ErrLadoSelfIncidentChanged: the incident is not in a state the change
	// takes.
	ErrLadoSelfIncidentChanged = errors.New("LADO self-watch incident changed")
)

// ladoSelfClientRequestPrefix starts the client request id of every analysis
// session.
const ladoSelfClientRequestPrefix = "lado:selfwatch/"

// LadoSelfAnalystEnv marks an analysis session's launch environment, beside
// LadoPlanWorkerEnv: AO's hook command then answers its tool calls with the
// analyst's decision, which allows the read commands and the report command
// only.
const LadoSelfAnalystEnv = "AO_LADO_SELF_ANALYST"

// LadoSelfAnalystClientRequestID is the client request id of one analysis
// session: "lado:selfwatch/<project>/<incident>/<attempt>". Each attempt has
// its own, because AO keeps a request id that failed unusable.
func LadoSelfAnalystClientRequestID(project ProjectID, id LadoSelfIncidentID, attempt int) string {
	return ladoSelfClientRequestPrefix + string(project) + "/" + id.String() + "/" + strconv.Itoa(attempt)
}

// ParseLadoSelfAnalystClientRequestID reads back an id
// LadoSelfAnalystClientRequestID made. It accepts only that exact form: a
// project id without a slash, an incident id and an attempt in decimal from 1
// without a sign or leading zeros.
func ParseLadoSelfAnalystClientRequestID(s string) (ProjectID, LadoSelfIncidentID, int, bool) {
	rest, ok := strings.CutPrefix(s, ladoSelfClientRequestPrefix)
	if !ok {
		return "", 0, 0, false
	}
	fields := strings.Split(rest, "/")
	if len(fields) != 3 || !ladoGardenIDPart.MatchString(fields[0]) {
		return "", 0, 0, false
	}
	id, ok := ladoSelfIncidentNumber(fields[1])
	if !ok {
		return "", 0, 0, false
	}
	attempt, err := strconv.Atoi(fields[2])
	if err != nil || attempt < 1 || strconv.Itoa(attempt) != fields[2] {
		return "", 0, 0, false
	}
	return ProjectID(fields[0]), id, attempt, true
}

// ladoSelfIncidentNumber reads an incident id in decimal from 1 without a
// sign or leading zeros.
func ladoSelfIncidentNumber(s string) (LadoSelfIncidentID, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 1 || strconv.FormatInt(n, 10) != s {
		return 0, false
	}
	return LadoSelfIncidentID(n), true
}

// IsLadoSelfAnalystClientRequestID reports whether s names an analysis
// session.
func IsLadoSelfAnalystClientRequestID(s string) bool {
	_, _, _, ok := ParseLadoSelfAnalystClientRequestID(s)
	return ok
}

// LadoSelfAnalystHash is the client request hash of an analysis spawn: the
// hex sha256 of its client request id under a label of its own, so no plan
// worker's, gardener's or judge's hash is an analyst's. The worker gate
// grants the spawn only with it.
func LadoSelfAnalystHash(clientRequestID string) string {
	sum := sha256.Sum256([]byte("lado-self-analyst\n" + clientRequestID))
	return hex.EncodeToString(sum[:])
}

// LadoSelfHeredocDelimiter is the here-document delimiter the analyst's
// instructions use. The hook takes any [A-Za-z_][A-Za-z0-9_]*.
const LadoSelfHeredocDelimiter = "LADO_SELF_EOF"

// ladoSelfReportHead matches the first line of the report command: group 1
// is the command, group 2 the incident id, group 3 the single-quoted
// delimiter. The report follows up to the delimiter line.
var ladoSelfReportHead = regexp.MustCompile(`^(ao lado selfwatch report --incident ([1-9][0-9]{0,18}))` +
	ladoKnowledgeHeredocPattern)

// LadoSelfReportCommandUsage is the report command's form with a
// placeholder.
func LadoSelfReportCommandUsage() string {
	return "ao lado selfwatch report --incident <id> <<'" + LadoSelfHeredocDelimiter + "'"
}

// LadoSelfReportCommandExample is a whole report command as an analyst runs
// it for incident id, with the report's form as its body and the delimiter
// once, on the last line. It matches LadoSelfReportCommandMatches, so the
// analyst's hook takes it and the CLI parses it.
func LadoSelfReportCommandExample(id LadoSelfIncidentID) string {
	end := LadoSelfHeredocDelimiter
	return "ao lado selfwatch report --incident " + id.String() + " <<'" + end + "'\n" +
		"---\n" +
		"incident: " + id.String() + "\n" +
		"duplicate_of: none\n" +
		"upstream_candidate: false\n" +
		"---\n" +
		"## 원인 후보\n" +
		"1. <원인> — 근거: `path/to/file.go:123`, 로그 줄 \"<…>\"\n" +
		"## 영향\n" +
		"<무엇이 어떻게 막히는지>\n" +
		"## 확인 방법\n" +
		"<원인을 확인하거나 고친 뒤 확인하는 방법>\n" +
		end
}

// LadoSelfReportCommandMatches reports whether command, as an analyst's Bash
// tool runs it, is the report command: a first line matching the head
// followed by a body whose delimiter line comes once, last. It returns the
// incident id. A carriage return is refused: the shell would not end a
// here-document at "EOF\r".
func LadoSelfReportCommandMatches(command string) (LadoSelfIncidentID, bool) {
	if strings.ContainsRune(command, '\r') {
		return 0, false
	}
	lines := strings.Split(command, "\n")
	if len(lines) < 2 {
		return 0, false
	}
	match := ladoSelfReportHead.FindStringSubmatch(lines[0])
	if len(match) < 4 || lines[len(lines)-1] != match[3] || slices.Contains(lines[1:len(lines)-1], match[3]) {
		return 0, false
	}
	id, ok := ladoSelfIncidentNumber(match[2])
	if !ok {
		return 0, false
	}
	return id, true
}

// ladoSelfCauseHeading is the section a report must fill.
const ladoSelfCauseHeading = "## 원인 후보"

// ladoSelfReportFront is a report's front matter. Pointers tell a missing
// key from a zero value.
type ladoSelfReportFront struct {
	Incident          *int64  `yaml:"incident"`
	DuplicateOf       *string `yaml:"duplicate_of"`
	UpstreamCandidate *bool   `yaml:"upstream_candidate"`
}

// ParseLadoSelfAnalysisReport reads a report an analysis session sends:
//
//	---
//	incident: <id>
//	duplicate_of: <an issue ref of the instructions' candidates, or none>
//	upstream_candidate: <true or false>
//	---
//	## 원인 후보
//	1. <cause> — 근거: `path/to/file.go:123`, 로그 줄 "<…>"
//	## 영향
//	## 확인 방법
//
// The three keys are required and no other key is taken. duplicate_of is
// "none" or a canonical issue ref; whether it is one of the incident's
// candidates is checked where they are known. The body is at most
// LadoSelfReportBodyMaxBytes and must have a non-empty "## 원인 후보"
// section. A refusal is a *LadoSelfWatchInvalidError naming the field.
func ParseLadoSelfAnalysisReport(content string) (LadoSelfAnalysisReport, error) {
	if !utf8.ValidString(content) {
		return LadoSelfAnalysisReport{}, ladoSelfInvalid("content", "보고서는 UTF-8 텍스트여야 합니다")
	}
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.TrimLeft(content, "\n")
	rest, ok := strings.CutPrefix(content, "---\n")
	if !ok {
		return LadoSelfAnalysisReport{}, ladoSelfInvalid("content", "보고서는 --- 로 감싼 머리말로 시작해야 합니다")
	}
	front, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		front, ok = strings.CutSuffix(rest, "\n---")
		if !ok {
			return LadoSelfAnalysisReport{}, ladoSelfInvalid("content", "머리말을 닫는 --- 줄이 없습니다")
		}
		body = ""
	}
	var f ladoSelfReportFront
	dec := yaml.NewDecoder(bytes.NewReader([]byte(front)))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return LadoSelfAnalysisReport{}, ladoSelfInvalid("content", "머리말은 incident·duplicate_of·upstream_candidate 의 YAML 이어야 합니다: %v", err)
	}
	r := LadoSelfAnalysisReport{}
	switch {
	case f.Incident == nil || *f.Incident < 1:
		return LadoSelfAnalysisReport{}, ladoSelfInvalid("incident", "incident 에 사건 id 를 적어 주세요")
	case f.DuplicateOf == nil:
		return LadoSelfAnalysisReport{}, ladoSelfInvalid("duplicate_of", "duplicate_of 에 이슈 ref 나 none 을 적어 주세요")
	case f.UpstreamCandidate == nil:
		return LadoSelfAnalysisReport{}, ladoSelfInvalid("upstream_candidate", "upstream_candidate 에 true 나 false 를 적어 주세요")
	}
	r.Incident = LadoSelfIncidentID(*f.Incident)
	r.UpstreamCandidate = *f.UpstreamCandidate
	if dup := strings.TrimSpace(*f.DuplicateOf); dup != "" && !strings.EqualFold(dup, "none") {
		if _, err := ParseLadoIssueRef(IssueID(dup)); err != nil {
			return LadoSelfAnalysisReport{}, ladoSelfInvalid("duplicate_of", "%q 는 이슈 ref 가 아닙니다", dup)
		}
		r.DuplicateOf = IssueID(dup)
	}
	body = strings.TrimSpace(body)
	switch {
	case len(body) > LadoSelfReportBodyMaxBytes:
		return LadoSelfAnalysisReport{}, ladoSelfInvalid("body", "본문은 %d바이트까지입니다", LadoSelfReportBodyMaxBytes)
	case !ladoSelfHasCauses(body):
		return LadoSelfAnalysisReport{}, ladoSelfInvalid("body", "본문에 내용이 있는 %s 절이 있어야 합니다", ladoSelfCauseHeading)
	}
	r.Body = body
	return r, nil
}

// ladoSelfHasCauses reports whether body has a "## 원인 후보" heading
// followed, before the next heading of level 1 or 2, by a non-blank line.
func ladoSelfHasCauses(body string) bool {
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		if strings.TrimRight(line, " \t") != ladoSelfCauseHeading {
			continue
		}
		for _, next := range lines[i+1:] {
			trimmed := strings.TrimSpace(next)
			if strings.HasPrefix(trimmed, "# ") || strings.HasPrefix(trimmed, "## ") {
				break
			}
			if trimmed != "" {
				return true
			}
		}
		return false
	}
	return false
}

// The self-watch notice lines, in Korean and in English (#116). The kind
// comes from logs, so it is cleaned to one line without backticks and cut.
const (
	ladoNoticeSelfIncident      = "자가 개선 이슈 — #%d (%s, %d회, %s)"
	ladoNoticeSelfLinked        = "자가 개선 중복 — #%d 에 연결 (%s, %d회)"
	ladoNoticeSelfCap           = "자가 개선 상한 — 하루 이슈 상한 %d개에 닿아 사건을 보류합니다"
	ladoNoticeSelfAnalysisCap   = "자가 개선 상한 — 하루 분석 상한 %d번에 닿아 사건을 보류합니다"
	ladoNoticeSelfIncidentEn    = "self-watch issue — #%d (%s, seen %dx, %s)"
	ladoNoticeSelfLinkedEn      = "self-watch duplicate — linked to #%d (%s, seen %dx)"
	ladoNoticeSelfCapEn         = "self-watch cap — reached the daily cap of %d issues, holding incidents"
	ladoNoticeSelfAnalysisCapEn = "self-watch cap — reached the daily cap of %d analyses, holding incidents"
	ladoSelfNoticeKindRunes     = 80
)

// LadoNoticeSelfIncidentIn is the line for a filed incident's issue: its
// kind, how often it was seen in the cycle and what became of the plan
// request (the Korean LadoLogPlan* text). It is in Korean for ko and in
// English for any other lang.
func LadoNoticeSelfIncidentIn(lang LadoResponseLanguage, issue int, kind string, count int, plan string) string {
	return ladoNoticeLine(ladoNoticeText(lang, ladoNoticeSelfIncident, ladoNoticeSelfIncidentEn),
		issue, ladoSelfNoticeKind(lang, kind), count, ladoLogNoticePlan(lang, plan))
}

// LadoNoticeSelfLinkedTo is the line for an incident the analysis linked to
// an open issue instead of filing a new one.
func LadoNoticeSelfLinkedTo(lang LadoResponseLanguage, issue int, kind string, count int) string {
	return ladoNoticeLine(ladoNoticeText(lang, ladoNoticeSelfLinked, ladoNoticeSelfLinkedEn),
		issue, ladoSelfNoticeKind(lang, kind), count)
}

// LadoNoticeSelfCapIn is the line for the daily issue cap reached.
func LadoNoticeSelfCapIn(lang LadoResponseLanguage, issueCap int) string {
	return ladoNoticeLine(ladoNoticeText(lang, ladoNoticeSelfCap, ladoNoticeSelfCapEn), issueCap)
}

// LadoNoticeSelfAnalysisCapIn is the line for the daily analysis cap
// reached.
func LadoNoticeSelfAnalysisCapIn(lang LadoResponseLanguage, analysisCap int) string {
	return ladoNoticeLine(ladoNoticeText(lang, ladoNoticeSelfAnalysisCap, ladoNoticeSelfAnalysisCapEn), analysisCap)
}

// ladoSelfNoticeKind makes a kind one line without backticks, cut to
// ladoSelfNoticeKindRunes. An empty kind is "오류", or "error" in English.
func ladoSelfNoticeKind(lang LadoResponseLanguage, kind string) string {
	kind = ladoLogNoticeText(kind)
	if utf8.RuneCountInString(kind) > ladoSelfNoticeKindRunes {
		kind = string([]rune(kind)[:ladoSelfNoticeKindRunes-1]) + "…"
	}
	if kind == "" {
		return ladoNoticeText(lang, "오류", "error")
	}
	return kind
}
