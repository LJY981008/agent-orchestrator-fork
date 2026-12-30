package domain

// LADO fork: the failure case of a rule proposal (issue #278). A run writes
// each repeated failure as a case (what was asked, what was done, what was
// right) and picks the strongest means that would have stopped it. Only an
// instruction for workers becomes a rule; every other means becomes an
// issue draft the developer files.

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// LadoRuleMeans is how a proposal would stop a failure.
type LadoRuleMeans string

// The means, strongest first.
const (
	LadoRuleMeansToolGate      LadoRuleMeans = "tool_gate"
	LadoRuleMeansStopCheck     LadoRuleMeans = "stop_check"
	LadoRuleMeansWorkflowCheck LadoRuleMeans = "workflow_check"
	LadoRuleMeansToolChange    LadoRuleMeans = "tool_change"
	LadoRuleMeansSkill         LadoRuleMeans = "skill"
	LadoRuleMeansInstruction   LadoRuleMeans = "instruction"
)

// LadoRuleMeansOrder lists the means strongest first.
func LadoRuleMeansOrder() []LadoRuleMeans {
	return []LadoRuleMeans{
		LadoRuleMeansToolGate, LadoRuleMeansStopCheck, LadoRuleMeansWorkflowCheck,
		LadoRuleMeansToolChange, LadoRuleMeansSkill, LadoRuleMeansInstruction,
	}
}

// Valid reports whether m is one of the six means.
func (m LadoRuleMeans) Valid() bool {
	return slices.Contains(LadoRuleMeansOrder(), m)
}

// NeedsCheck reports whether the means decides on an input, so its proposal
// must say what the check reads, decides, blocks and allows.
func (m LadoRuleMeans) NeedsCheck() bool {
	return m == LadoRuleMeansToolGate || m == LadoRuleMeansStopCheck || m == LadoRuleMeansWorkflowCheck
}

// Stronger lists the means stronger than m, strongest first; none for an
// unknown means.
func (m LadoRuleMeans) Stronger() []LadoRuleMeans {
	order := LadoRuleMeansOrder()
	i := slices.Index(order, m)
	if i < 0 {
		return nil
	}
	return order[:i]
}

// LadoRuleMeansGuide tells a draft and its critiques what each means can see
// and which checks LADO has now. The model does not read the code; the
// issue's plan checks the means against it.
func LadoRuleMeansGuide() string {
	return `Means, strongest first. Pick the strongest one that would have stopped the case.
1. tool_gate: a hook that runs before a tool call. It sees the tool name, the command string and the session role; it does not see the inside of a script file or the content of an answer. LADO has: the push guard (no push to the base branch, no merge commands), the issue write guard of the orchestrator, the heavy-run turn guard, the worker automation guard, the read-only reviewer's submit check, the send and refund permit gate, and the routine-command allow list.
2. stop_check: a check before an answer ends. It sees the text of the last answer. LADO has none yet; it would have to be built.
3. workflow_check: a check of the plan, the verification or the integration approval, a test or a lint. It sees the plan, the diff, the PR and the check results. LADO has: plan submit checks, the verification of each PR head (the plan's test commands, required checks, a dirty worktree, verify run evidence), migration number reservations, the part review and the completion check (observe only).
4. tool_change: a change to a tool, a screen or a default that removes the path to the mistake.
5. skill: a project skill. It cannot block and works only when an agent reads it.
6. instruction: a sentence in the instructions. It cannot block.
Only an instruction for workers becomes a rule; every other choice becomes an issue a developer files.`
}

// The roles a proposal is for.
const (
	LadoRuleRoleWorker       = "worker"
	LadoRuleRoleOrchestrator = "orchestrator"
	LadoRuleRolePlanner      = "planner"
	LadoRuleRoleOther        = "other"
)

// ValidLadoRuleRole reports whether role is one of the four roles.
func ValidLadoRuleRole(role string) bool {
	switch role {
	case LadoRuleRoleWorker, LadoRuleRoleOrchestrator, LadoRuleRolePlanner, LadoRuleRoleOther:
		return true
	}
	return false
}

// LadoRuleFailureCase is one failure: what was asked, what was done instead,
// and what would have been right.
type LadoRuleFailureCase struct {
	Asked string `json:"asked"`
	Did   string `json:"did"`
	Right string `json:"right"`
}

// Empty reports whether no field is set.
func (c LadoRuleFailureCase) Empty() bool {
	return c == LadoRuleFailureCase{}
}

func (c LadoRuleFailureCase) trimmed() LadoRuleFailureCase {
	return LadoRuleFailureCase{Asked: strings.TrimSpace(c.Asked), Did: strings.TrimSpace(c.Did), Right: strings.TrimSpace(c.Right)}
}

// LadoRuleCheck is what a check reads (Input), what it decides (Decides), a
// made-up example it must block (Blocks), and a similar made-up example it
// must let through (Allows).
type LadoRuleCheck struct {
	Input   string `json:"input"`
	Decides string `json:"decides"`
	Blocks  string `json:"blocks"`
	Allows  string `json:"allows"`
}

// Empty reports whether no field is set.
func (c LadoRuleCheck) Empty() bool {
	return c == LadoRuleCheck{}
}

func (c LadoRuleCheck) trimmed() LadoRuleCheck {
	return LadoRuleCheck{
		Input: strings.TrimSpace(c.Input), Decides: strings.TrimSpace(c.Decides),
		Blocks: strings.TrimSpace(c.Blocks), Allows: strings.TrimSpace(c.Allows),
	}
}

// LadoRuleRuledOut is why a stronger means would not stop the case.
type LadoRuleRuledOut struct {
	Means LadoRuleMeans `json:"means"`
	Why   string        `json:"why"`
}

// LadoRuleIssueDraft is the issue an issue proposal would file.
type LadoRuleIssueDraft struct {
	Title string   `json:"title"`
	Body  string   `json:"body"`
	Links []string `json:"links"`
}

// LadoRuleIssueInput is what the task service files an approved issue
// proposal's issue from. Title and Body are the developer's edits; empty
// ones take the draft's. Repository is the canonical id of a workspace
// project's repository.
type LadoRuleIssueInput struct {
	ProjectID  ProjectID
	Repository string
	Language   LadoResponseLanguage
	Proposal   LadoRuleProposal
	Title      string
	Body       string
}

// The filing states of an issue proposal, the values of the skill proposals'
// LadoSkillProposalFilingState. A proposal of another kind has none.
const (
	LadoRuleFilingNone        = ""
	LadoRuleFilingFiling      = "filing"
	LadoRuleFilingFiled       = "filed"
	LadoRuleFilingUnconfirmed = "unconfirmed"
	LadoRuleFilingInterrupted = "interrupted"
)

// ValidLadoRuleFilingState reports whether s is a filing state.
func ValidLadoRuleFilingState(s string) bool {
	switch s {
	case LadoRuleFilingNone, LadoRuleFilingFiling, LadoRuleFilingFiled, LadoRuleFilingUnconfirmed, LadoRuleFilingInterrupted:
		return true
	}
	return false
}

// The reasons a candidate's case is refused, as stored in
// LadoRuleRefutedCandidate.Reason with an empty lens.
const (
	// LadoRuleRefusedInvalidCase: the role, the means, the case, the change
	// or the check is missing or unknown.
	LadoRuleRefusedInvalidCase = "invalid_case"
	// LadoRuleRefusedMeansUnjustified: a means stronger than the chosen one
	// has no reason it would not work.
	LadoRuleRefusedMeansUnjustified = "means_unjustified"
	// LadoRuleRefusedInstructionFailed: an instruction cites a signal the
	// draft named a violation of an active rule.
	LadoRuleRefusedInstructionFailed = "instruction_failed"
	// LadoRuleRefusedQuotesCorrection: a text the model wrote repeats a cited
	// correction for LadoRuleQuoteRunes characters.
	LadoRuleRefusedQuotesCorrection = "quotes_correction"
)

// The reasons a proposal is superseded, as stored in its DecisionReason.
const (
	LadoRuleSupersededReplaced          = "replaced"
	LadoRuleSupersededRefuted           = "refuted"
	LadoRuleSupersededRejudgeUnanswered = "rejudge_unanswered"
)

// Limits of the corrections a run reads.
const (
	// LadoRuleCorrectionMinRunes and LadoRuleCorrectionMaxRunes bound the
	// message a correction is read from; its excerpt is cut to
	// LadoRuleEvidenceExcerptMax.
	LadoRuleCorrectionMinRunes = 6
	LadoRuleCorrectionMaxRunes = 4000
	// LadoRuleQuoteRunes is how many characters in a row a written text may
	// not share with a cited correction.
	LadoRuleQuoteRunes = 20
	// LadoRuleMinDays is how many different days the corrections a candidate
	// cites must come from, unless they come from LadoRuleMinTasks tasks.
	LadoRuleMinDays = 2
)

// LadoRuleCorrectionSignalKey is the signal key of a developer's message.
func LadoRuleCorrectionSignalKey(messageID string) string {
	return "correction:" + messageID
}

// ValidateLadoRuleCase checks a candidate's case and means; the reason of a
// refusal is read with LadoRuleCandidateRefusal. The role and the means must
// be known and the case complete. A means other than instruction needs the
// change, and a check means all four fields of its check. Every means
// stronger than the chosen one needs a reason it would not work.
func ValidateLadoRuleCase(c LadoRuleCandidate) error {
	refuse := func(reason, format string, args ...any) error {
		return errors.Errorf("%w", &LadoRuleCandidateError{Reason: reason, Detail: fmt.Sprintf(format, args...)})
	}
	role := strings.TrimSpace(c.Role)
	fc := c.Case.trimmed()
	check := c.Check.trimmed()
	switch {
	case !ValidLadoRuleRole(role):
		return refuse(LadoRuleRefusedInvalidCase, "role %q is unknown", c.Role)
	case !c.Means.Valid():
		return refuse(LadoRuleRefusedInvalidCase, "means %q is unknown", c.Means)
	case fc.Asked == "" || fc.Did == "" || fc.Right == "":
		return refuse(LadoRuleRefusedInvalidCase, "the case needs what was asked, what was done and what was right")
	case c.Means != LadoRuleMeansInstruction && strings.TrimSpace(c.Change) == "":
		return refuse(LadoRuleRefusedInvalidCase, "means %s needs the change", c.Means)
	case c.Means.NeedsCheck() && (check.Input == "" || check.Decides == "" || check.Blocks == "" || check.Allows == ""):
		return refuse(LadoRuleRefusedInvalidCase, "means %s needs the check's input, decision, blocked and allowed examples", c.Means)
	}
	for _, stronger := range c.Means.Stronger() {
		if !slices.ContainsFunc(c.RuledOut, func(r LadoRuleRuledOut) bool {
			return r.Means == stronger && strings.TrimSpace(r.Why) != ""
		}) {
			return refuse(LadoRuleRefusedMeansUnjustified, "no reason why %s would not work", stronger)
		}
	}
	return nil
}

// LadoRuleCaseKind is the kind of proposal a case becomes: add for an
// instruction for workers, issue for everything else.
func LadoRuleCaseKind(c LadoRuleCandidate) LadoRuleProposalKind {
	if c.Means == LadoRuleMeansInstruction && strings.TrimSpace(c.Role) == LadoRuleRoleWorker {
		return LadoRuleProposalAdd
	}
	return LadoRuleProposalIssue
}

// LadoRuleQuotesCorrection reports whether text shares LadoRuleQuoteRunes
// characters in a row with one of the corrections. Runs of white space count
// as one space on both sides.
func LadoRuleQuotesCorrection(text string, corrections []string) bool {
	text = ladoRuleFoldSpace(text)
	if utf8.RuneCountInString(text) < LadoRuleQuoteRunes {
		return false
	}
	for _, correction := range corrections {
		runes := []rune(ladoRuleFoldSpace(correction))
		for i := 0; i+LadoRuleQuoteRunes <= len(runes); i++ {
			if strings.Contains(text, string(runes[i:i+LadoRuleQuoteRunes])) {
				return true
			}
		}
	}
	return false
}

func ladoRuleFoldSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// ladoRuleCorrectionDay is the day of a correction in the daemon's time zone.
func ladoRuleCorrectionDay(at *time.Time) string {
	if at == nil || at.IsZero() {
		return ""
	}
	return at.In(time.Local).Format(time.DateOnly)
}
