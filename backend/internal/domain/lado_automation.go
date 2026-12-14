package domain

// LADO fork: AO automations in projects in LADO mode (issue #135). A project in
// LADO mode starts an automation only as a read-only worker session, much like
// a plan worker: it may read the repository and run read-only git and gh
// commands, write its output to the session's artifact folder, and run the
// extra commands and tools the developer allowed for that automation through
// the desktop app's presence confirmation (docs/LJY-PRD/adr/0002). An
// automation whose access is writes is refused there.
//
// The access and the extra allowances live in LADO's own table, not in AO's
// automations table, so an upstream sync never conflicts on them; no row means
// read_only with no extra allowances. Each read-only automation session's
// launch is recorded with the sha256 of the allowances it was given, so a
// later run continues only a session started with LADO's marks and the
// current allowances.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// LadoAutomationAccess says whether an automation may change code. In a
// project in LADO mode only a read-only automation starts.
type LadoAutomationAccess string

// Automation access values.
const (
	// LadoAutomationReadOnly is the default, also for an automation without
	// a row: the session runs read-only.
	LadoAutomationReadOnly LadoAutomationAccess = "read_only"
	// LadoAutomationWorker runs the session with the permissions of a LADO
	// execution worker: the project rules' permission ceiling and no
	// allowance list, but a hook that refuses pushing, opening or merging
	// PRs, claiming PRs and starting or messaging other sessions (#164).
	// Raising an automation to it needs the desktop app's presence proof.
	LadoAutomationWorker LadoAutomationAccess = "worker"
	// LadoAutomationWrites marks an automation that changes code. LADO mode
	// refuses to start it; such work goes through a LADO task.
	LadoAutomationWrites LadoAutomationAccess = "writes"
)

// Validate reports an access value LADO does not know.
func (a LadoAutomationAccess) Validate() error {
	switch a {
	case LadoAutomationReadOnly, LadoAutomationWorker, LadoAutomationWrites:
		return nil
	}
	return errors.Errorf("unknown LADO automation access %q", string(a))
}

// ErrLadoAutomationAccessNeedsPresence means a change raises an automation
// to LadoAutomationWorker without a presence proof. The store decides it in
// the same transaction as the write, against the stored value.
var ErrLadoAutomationAccessNeedsPresence = errors.New("raising an automation to worker access needs a presence proof")

// LadoAutomationRefusedCode is the API error code of an automation session
// LADO mode refuses to start; details.reason holds one of the
// LadoAutomationRefused* reasons. The scheduler records such a run as failed
// instead of retrying it.
const LadoAutomationRefusedCode = "LADO_AUTOMATION_REFUSED"

// Reasons LADO mode refuses an automation session.
const (
	// LadoAutomationRefusedWrites: the automation's access is writes.
	LadoAutomationRefusedWrites = "writes"
	// LadoAutomationRefusedOrchestrator: the automation starts an
	// orchestrator, which cannot run read-only.
	LadoAutomationRefusedOrchestrator = "orchestrator"
	// LadoAutomationRefusedHarness: the session's harness is not Claude Code,
	// whose hook enforces the read-only rules.
	LadoAutomationRefusedHarness = "harness"
	// LadoAutomationRefusedUnknown: the spawn names no automation.
	LadoAutomationRefusedUnknown = "unknown_automation"
)

// The launch environment of a read-only automation session. It also carries
// LadoPlanWorkerEnv, so the hook takes the read-only path; these marks select
// the automation's rules on it.
const (
	// LadoReadOnlyAutomationEnv marks, with the value "1", a read-only
	// automation session of a project in LADO mode.
	LadoReadOnlyAutomationEnv = "AO_LADO_READONLY_AUTOMATION"
	// LadoAutomationArtifactDirEnv is the session's artifact folder, the only
	// place the session may write files.
	LadoAutomationArtifactDirEnv = "AO_LADO_AUTOMATION_ARTIFACT_DIR"
	// LadoAutomationAllowancesEnv holds the automation's extra allowances as
	// a JSON list when the session started ("[]" for none). The hook checks
	// it again with ParseLadoAutomationAllowancesEnv.
	LadoAutomationAllowancesEnv = "AO_LADO_AUTOMATION_ALLOWANCES"
)

// LadoWorkerAutomationEnv marks, with the value "1", a worker automation
// session of a project in LADO mode (#164). Such a session carries none of
// the read-only marks; the hook refuses only what
// LadoWorkerAutomationDisallowedTools and the guard name.
const LadoWorkerAutomationEnv = "AO_LADO_WORKER_AUTOMATION"

// LadoWorkerAutomationDisallowedTools are refused outright in a Chat worker
// automation session, as a second line behind the hook: pushing, opening or
// merging PRs and MRs, starting or messaging sessions, claiming or merging
// PRs, and AO's MCP tools that can do the same.
var LadoWorkerAutomationDisallowedTools = []string{
	"Bash(git push:*)",
	"Bash(gh pr create:*)",
	"Bash(gh pr merge:*)",
	"Bash(glab mr create:*)",
	"Bash(glab mr merge:*)",
	"Bash(ao spawn:*)",
	"Bash(ao send:*)",
	"Bash(ao session claim-pr:*)",
	"Bash(ao pr merge:*)",
	"mcp__ao__call",
	"mcp__ao__session_spawn",
	"mcp__ao__session_send",
	"mcp__ao__pr_claim",
	"mcp__ao__automation_create",
	"mcp__ao__automation_update",
}

// LadoWorkerAutomationAOTools are AO's MCP tools a worker automation session
// may use: reporting, rendering and posting media, and reading sessions and
// PR status. The hook refuses every other mcp__ao__ tool.
var LadoWorkerAutomationAOTools = []string{
	"mcp__ao__report",
	"mcp__ao__html_preview",
	"mcp__ao__html_render",
	"mcp__ao__media_post",
	"mcp__ao__session_get",
	"mcp__ao__session_list",
	"mcp__ao__session_read",
	"mcp__ao__pr_status",
	"mcp__ao__capabilities",
}

// LadoWorkerAutomationAOCommands are the first words of the ao CLI commands a
// worker automation session may run; the hook refuses every other ao command.
var LadoWorkerAutomationAOCommands = []string{"report", "artifact", "render", "media", "preview", "browser"}

// LadoAutomationRunReport is the report LADO closed an automation run with
// (#164): the newest done, stuck or needs_input report the run's session
// made during the run. It is recorded once per run.
type LadoAutomationRunReport struct {
	RunID        AutomationRunID
	AutomationID AutomationID
	SessionID    SessionID
	ReportID     string
	State        ReportState
	Note         string
	ReportedAt   time.Time
	SettledAt    time.Time
}

// LadoAutomationReportClosesRun reports whether a report in this state closes
// a LADO automation run: done completes it, stuck and needs_input fail it. A
// checkpoint leaves the run open.
func LadoAutomationReportClosesRun(state ReportState) bool {
	switch state {
	case ReportDone, ReportStuck, ReportNeedsInput:
		return true
	}
	return false
}

// LadoAutomationReportedFailure is the error message of a run LADO closed on
// a stuck or needs_input report: the state and the note's first line.
func LadoAutomationReportedFailure(state ReportState, note string) string {
	line := strings.TrimSpace(note)
	if i := strings.IndexAny(line, "\r\n"); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	const maxNote = 500
	if r := []rune(line); len(r) > maxNote {
		line = string(r[:maxNote]) + "…"
	}
	if line == "" {
		return "LADO automation reported " + string(state)
	}
	return "LADO automation reported " + string(state) + ": " + line
}

// LadoReadOnlyAutomationAllowedTools are the tools a Claude Code read-only
// automation session runs without asking: reading and searching, and the
// read-only git and gh commands. Write, Edit and MultiEdit are not refused
// here: the hook decides them by path and admits only the artifact folder.
var LadoReadOnlyAutomationAllowedTools = []string{
	"Read",
	"Grep",
	"Glob",
	"LS",
	"TodoWrite",
	"Bash(git log:*)",
	"Bash(git show:*)",
	"Bash(git diff:*)",
	"Bash(git status:*)",
	"Bash(git ls-files:*)",
	"Bash(git ls-tree:*)",
	"Bash(gh issue view:*)",
	"Bash(gh pr view:*)",
	"Bash(gh pr diff:*)",
}

// LadoReadOnlyAutomationDisallowedTools are refused outright, as a second line
// behind the hook decision: notebooks, committing and pushing, PRs, and
// starting or messaging sessions.
var LadoReadOnlyAutomationDisallowedTools = []string{
	"NotebookEdit",
	"Bash(git commit:*)",
	"Bash(git push:*)",
	"Bash(gh pr create:*)",
	"Bash(gh pr merge:*)",
	"Bash(ao spawn:*)",
	"Bash(ao send:*)",
}

// IsLadoAutomationWorker reports whether rec is an AO automation run's worker
// that is none of LADO's own sessions. In a project in LADO mode such a
// session is a read-only automation session: the gate, the standing
// instructions and the launch marks all decide with this.
func IsLadoAutomationWorker(rec SessionRecord) bool {
	return rec.AutomationRunID != nil && *rec.AutomationRunID != "" && rec.Kind == KindWorker &&
		rec.ProjectID != "" && !IsLadoWorkerClientRequestID(rec.ClientRequestID)
}

// AutomationSupersededMessage is the error message upstream's
// SupersedePendingAutomationRuns writes on a pending run a newer scheduled
// occurrence replaced (queries/automations.sql). LADO leaves such runs out of
// its notices.
const AutomationSupersededMessage = "Superseded by a newer scheduled occurrence"

// Audit actions of the automation settings.
const (
	LadoAuditAutomationAccessChanged     = "automation.access_changed"
	LadoAuditAutomationAllowancesChanged = "automation.allowances_changed"
)

// ErrLadoAutomationAllowancesChanged means the stored allowances no longer
// hash to the base the change was made against.
var ErrLadoAutomationAllowancesChanged = errors.New("the automation's allowances changed since they were read")

// LadoAutomationAllowanceKind is what an extra allowance admits.
type LadoAutomationAllowanceKind string

// Allowance kinds.
const (
	// LadoAllowanceCommand admits a Bash command whose words start with the
	// value's words exactly, with any further arguments, optionally piped
	// into head, tail, wc or grep.
	LadoAllowanceCommand LadoAutomationAllowanceKind = "command"
	// LadoAllowanceHTTPGet admits a curl GET (curl -q with safe options) of
	// one URL under the value's URL prefix.
	LadoAllowanceHTTPGet LadoAutomationAllowanceKind = "http_get"
	// LadoAllowanceTool admits one Claude tool by its exact name.
	LadoAllowanceTool LadoAutomationAllowanceKind = "tool"
)

// Allowance limits.
const (
	// LadoAutomationMaxAllowances is how many extra allowances an automation
	// has at most.
	LadoAutomationMaxAllowances = 20
	// LadoAllowanceCommandMaxLen and LadoAllowanceCommandMaxWords cap a
	// command prefix.
	LadoAllowanceCommandMaxLen   = 256
	LadoAllowanceCommandMaxWords = 16
	// LadoAllowanceHTTPGetMaxLen caps a URL prefix.
	LadoAllowanceHTTPGetMaxLen = 512
	// LadoAllowanceToolMaxLen caps a tool name.
	LadoAllowanceToolMaxLen = 128
)

// LadoAutomationAllowance is one extra command, URL prefix or tool a
// read-only automation session may use.
type LadoAutomationAllowance struct {
	Kind  LadoAutomationAllowanceKind `json:"kind"`
	Value string                      `json:"value"`
}

// LadoAutomationAccessRecord is an automation's LADO settings: its access and
// its extra allowances, never nil.
type LadoAutomationAccessRecord struct {
	AutomationID AutomationID
	Access       LadoAutomationAccess
	Allowances   []LadoAutomationAllowance
}

// LadoAutomationLaunch records the start of a read-only automation session
// with the sha256 of the allowances it was given
// (LadoAutomationAllowancesSHA256). Only a session with a launch whose sha256
// matches the current allowances is continued.
type LadoAutomationLaunch struct {
	SessionID    SessionID
	AutomationID AutomationID
	// Access is the access the session started with: read_only or worker.
	// Records written before #164 read as read_only.
	Access           LadoAutomationAccess
	AllowancesSHA256 string
	LaunchedAt       time.Time
}

// LadoAutomationAllowanceProblem is one reason ValidateLadoAutomationAllowances
// refuses a list. Index is the item's position, or -1 for the list itself;
// Field is "kind", "value" or "" for the list.
type LadoAutomationAllowanceProblem struct {
	Index  int    `json:"index"`
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

// Problem reasons.
const (
	LadoAllowanceProblemTooMany     = "too_many"
	LadoAllowanceProblemDuplicate   = "duplicate"
	LadoAllowanceProblemKind        = "unknown_kind"
	LadoAllowanceProblemEmpty       = "empty"
	LadoAllowanceProblemTooLong     = "too_long"
	LadoAllowanceProblemTooManyWord = "too_many_words"
	LadoAllowanceProblemSpacing     = "spacing"
	LadoAllowanceProblemCharacters  = "characters"
	LadoAllowanceProblemDenied      = "denied"
	LadoAllowanceProblemInterpreter = "interpreter_without_script"
	LadoAllowanceProblemURL         = "invalid_url"
	LadoAllowanceProblemScheme      = "scheme"
	LadoAllowanceProblemHost        = "host"
	LadoAllowanceProblemUserinfo    = "userinfo"
	LadoAllowanceProblemQuery       = "query"
	LadoAllowanceProblemFragment    = "fragment"
	LadoAllowanceProblemDotSegment  = "dot_segment"
	LadoAllowanceProblemEncoded     = "encoded_dot_or_slash"
)

// ladoAllowanceCommandWord is the characters a command prefix's word may
// have: no quotes, no $, no globs, nothing else a shell reads.
var ladoAllowanceCommandWord = regexp.MustCompile(`^[A-Za-z0-9._/:=@%+,-]+$`)

// ladoAllowanceURLChars is the characters a URL prefix may have.
var ladoAllowanceURLChars = regexp.MustCompile(`^[A-Za-z0-9._~:/%@!+,;=\[\]-]+$`)

// ladoAllowanceToolName is a tool name: no wildcard.
var ladoAllowanceToolName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// ladoAllowanceDeniedCommands are first words a command allowance may not
// have: shells and wrappers, tools with fixed rules of their own, curl and
// wget (http_get instead) and basic commands that change files.
var ladoAllowanceDeniedCommands = []string{
	"sh", "bash", "zsh", "dash", "ksh", "fish", "pwsh", "powershell", "cmd",
	"env", "sudo", "su", "doas", "xargs", "nohup", "timeout", "nice", "exec",
	"eval", "command", "builtin", "time",
	"git", "gh", "glab", "ao", "claude", "codex",
	"curl", "wget",
	"rm", "rmdir", "mv", "cp", "tee", "dd", "touch", "mkdir", "chmod", "chown",
	"ln", "truncate", "install", "rsync", "scp", "sed", "awk",
}

// ladoAllowanceInterpreters run a script only when the second word is one.
var ladoAllowanceInterpreters = []string{"python", "python3", "node", "deno", "bun", "ruby", "perl", "php"}

// ladoAllowanceDeniedTools are tools no allowance opens: Bash goes through
// command allowances, the writing tools follow the fixed rules, and the
// agent tools could start other work.
var ladoAllowanceDeniedTools = []string{"Bash", "Write", "Edit", "MultiEdit", "NotebookEdit", "Task", "Agent", "KillShell"}

// ladoAllowanceDeniedToolPrefix starts AO's MCP tools, which can start
// sessions and automations.
const ladoAllowanceDeniedToolPrefix = "mcp__ao__"

// ValidateLadoAutomationAllowances checks a list of extra allowances: at most
// LadoAutomationMaxAllowances, no item twice, each item valid for its kind
// (issue #135, decision 11). Values are taken as given; the caller trims
// them. No problems means the list may be stored.
func ValidateLadoAutomationAllowances(list []LadoAutomationAllowance) []LadoAutomationAllowanceProblem {
	var problems []LadoAutomationAllowanceProblem
	if len(list) > LadoAutomationMaxAllowances {
		problems = append(problems, LadoAutomationAllowanceProblem{Index: -1, Reason: LadoAllowanceProblemTooMany})
	}
	seen := make(map[LadoAutomationAllowance]bool, len(list))
	for i, item := range list {
		if field, reason := validateLadoAutomationAllowance(item); reason != "" {
			problems = append(problems, LadoAutomationAllowanceProblem{Index: i, Field: field, Reason: reason})
			continue
		}
		if seen[item] {
			problems = append(problems, LadoAutomationAllowanceProblem{Index: i, Field: "value", Reason: LadoAllowanceProblemDuplicate})
			continue
		}
		seen[item] = true
	}
	return problems
}

// ParseLadoAutomationAllowancesEnv reads a LadoAutomationAllowancesEnv value
// and keeps only the items that pass the same checks as a stored list, the
// first of each repeat, at most LadoAutomationMaxAllowances. Text that is not
// a JSON list reads as no allowances. The result is never nil.
func ParseLadoAutomationAllowancesEnv(text string) []LadoAutomationAllowance {
	var raw []LadoAutomationAllowance
	if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &raw); err != nil {
		return []LadoAutomationAllowance{}
	}
	out := make([]LadoAutomationAllowance, 0, len(raw))
	seen := make(map[LadoAutomationAllowance]bool, len(raw))
	for _, item := range raw {
		if len(out) == LadoAutomationMaxAllowances {
			break
		}
		if _, reason := validateLadoAutomationAllowance(item); reason != "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

// LadoAutomationAllowancesSHA256 is the hex sha256 of the list's canonical
// JSON, as stored: kind then value per item, in order. An empty or nil list
// hashes "[]".
func LadoAutomationAllowancesSHA256(list []LadoAutomationAllowance) string {
	sum := sha256.Sum256([]byte(LadoAutomationAllowancesJSON(list)))
	return hex.EncodeToString(sum[:])
}

// LadoAutomationAllowancesJSON is the list's canonical JSON, "[]" for none:
// the stored form and the LadoAutomationAllowancesEnv value.
func LadoAutomationAllowancesJSON(list []LadoAutomationAllowance) string {
	if len(list) == 0 {
		return "[]"
	}
	// Only strings: Marshal cannot fail.
	b, _ := json.Marshal(list)
	return string(b)
}

// LadoAutomationCommandWords splits a command allowance into its words.
func LadoAutomationCommandWords(value string) []string {
	return strings.Fields(value)
}

func validateLadoAutomationAllowance(item LadoAutomationAllowance) (field, reason string) {
	if item.Value == "" {
		if !validLadoAllowanceKind(item.Kind) {
			return "kind", LadoAllowanceProblemKind
		}
		return "value", LadoAllowanceProblemEmpty
	}
	switch item.Kind {
	case LadoAllowanceCommand:
		return "value", validateLadoAllowanceCommand(item.Value)
	case LadoAllowanceHTTPGet:
		return "value", validateLadoAllowanceHTTPGet(item.Value)
	case LadoAllowanceTool:
		return "value", validateLadoAllowanceTool(item.Value)
	}
	return "kind", LadoAllowanceProblemKind
}

func validLadoAllowanceKind(kind LadoAutomationAllowanceKind) bool {
	return kind == LadoAllowanceCommand || kind == LadoAllowanceHTTPGet || kind == LadoAllowanceTool
}

func validateLadoAllowanceCommand(value string) string {
	if len(value) > LadoAllowanceCommandMaxLen {
		return LadoAllowanceProblemTooLong
	}
	words := LadoAutomationCommandWords(value)
	if len(words) > LadoAllowanceCommandMaxWords {
		return LadoAllowanceProblemTooManyWord
	}
	if strings.Join(words, " ") != value {
		return LadoAllowanceProblemSpacing
	}
	for _, word := range words {
		if !ladoAllowanceCommandWord.MatchString(word) {
			return LadoAllowanceProblemCharacters
		}
	}
	if strings.HasPrefix(words[0], "-") {
		return LadoAllowanceProblemCharacters
	}
	name := LadoCommandName(words[0])
	if slices.Contains(ladoAllowanceDeniedCommands, name) {
		return LadoAllowanceProblemDenied
	}
	if ladoAllowanceInterpreter(name) && (len(words) < 2 || strings.HasPrefix(words[1], "-")) {
		return LadoAllowanceProblemInterpreter
	}
	return ""
}

// LadoCommandName is a command word's name as the allowance rules compare it:
// without a directory, without a trailing ".exe", in lower case.
func LadoCommandName(word string) string {
	if i := strings.LastIndexAny(word, `/\`); i >= 0 {
		word = word[i+1:]
	}
	word = strings.ToLower(word)
	return strings.TrimSuffix(word, ".exe")
}

// ladoAllowanceInterpreter reports a script interpreter, also a versioned
// python such as python3.12.
func ladoAllowanceInterpreter(name string) bool {
	if slices.Contains(ladoAllowanceInterpreters, name) {
		return true
	}
	rest, ok := strings.CutPrefix(name, "python")
	return ok && rest != "" && strings.Trim(rest, "0123456789.") == ""
}

func validateLadoAllowanceHTTPGet(value string) string {
	if len(value) > LadoAllowanceHTTPGetMaxLen {
		return LadoAllowanceProblemTooLong
	}
	if strings.ContainsAny(value, "?") {
		return LadoAllowanceProblemQuery
	}
	if strings.ContainsAny(value, "#") {
		return LadoAllowanceProblemFragment
	}
	if !ladoAllowanceURLChars.MatchString(value) {
		return LadoAllowanceProblemCharacters
	}
	lower := strings.ToLower(value)
	if strings.Contains(lower, "%2e") || strings.Contains(lower, "%2f") {
		return LadoAllowanceProblemEncoded
	}
	u, err := url.Parse(value)
	if err != nil {
		return LadoAllowanceProblemURL
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return LadoAllowanceProblemScheme
	}
	if u.User != nil {
		return LadoAllowanceProblemUserinfo
	}
	if u.Opaque != "" || u.Hostname() == "" {
		return LadoAllowanceProblemHost
	}
	if LadoURLHasDotSegment(u.EscapedPath()) {
		return LadoAllowanceProblemDotSegment
	}
	return ""
}

// LadoURLHasDotSegment reports a "." or ".." segment in a URL path.
func LadoURLHasDotSegment(path string) bool {
	for _, segment := range strings.Split(path, "/") {
		if segment == "." || segment == ".." {
			return true
		}
	}
	return false
}

func validateLadoAllowanceTool(value string) string {
	if len(value) > LadoAllowanceToolMaxLen {
		return LadoAllowanceProblemTooLong
	}
	if !ladoAllowanceToolName.MatchString(value) {
		return LadoAllowanceProblemCharacters
	}
	for _, denied := range ladoAllowanceDeniedTools {
		if strings.EqualFold(value, denied) {
			return LadoAllowanceProblemDenied
		}
	}
	if strings.HasPrefix(strings.ToLower(value), ladoAllowanceDeniedToolPrefix) {
		return LadoAllowanceProblemDenied
	}
	return ""
}

// LadoAutomationFailureNoticeFact is a failed run of an automation of a
// project in LADO mode a notice may tell of; runs a newer occurrence
// superseded are never one.
type LadoAutomationFailureNoticeFact struct {
	RunID          AutomationRunID
	AutomationID   AutomationID
	AutomationName string
	ProjectID      ProjectID
	ErrorMessage   string
	FinishedAt     time.Time
}

const (
	ladoNoticeAutomationFailed   = "자동화 %q 실패: %s"
	ladoNoticeAutomationFailedEn = "automation %q failed: %s"
)

// LadoNoticeAutomationFailedIn is the line for a failed automation run, with
// its name and the run's error message on one line. It is in Korean for ko
// and in English for any other lang (#116).
func LadoNoticeAutomationFailedIn(lang LadoResponseLanguage, name, reason string) string {
	reason = strings.Join(strings.Fields(reason), " ")
	if reason == "" {
		reason = ladoNoticeText(lang, ladoNoticeReasonUnknown, ladoNoticeReasonUnknownEn)
	}
	return ladoNoticeLine(ladoNoticeText(lang, ladoNoticeAutomationFailed, ladoNoticeAutomationFailedEn),
		strings.Join(strings.Fields(name), " "), reason)
}
