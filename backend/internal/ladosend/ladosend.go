package ladosend

import "encoding/json"

// Call is one tool call as Claude Code's PreToolUse hook gives it.
type Call struct {
	ToolName, TranscriptPath, AgentID, ToolUseID string
	ToolInput                                    json.RawMessage
}

// Action is one message or refund a call would make.
type Action struct {
	Kind    string
	Via     string
	Place   string
	Page    string
	To      string
	ToKnown bool
	Content string
	Summary string
}

// Verdict is what Judge decides for a call.
type Verdict struct {
	Outcome string
	Reason  string
	Actions []Action
}

// Verdict outcomes.
const (
	OutcomePass   = "pass"
	OutcomeReread = "reread"
	OutcomeFinal  = "final"
)

// Action kinds.
const (
	KindMessage = "message"
	KindRefund  = "refund"
)

// Action routes.
const (
	ViaBrowser = "browser"
	ViaTool    = "tool"
	ViaCommand = "command"
)

// DenyPrefix starts every reason the send gate denies a call with, so a later
// read of the transcript knows the call did not run.
const DenyPrefix = "LADO 전송 확인:"
