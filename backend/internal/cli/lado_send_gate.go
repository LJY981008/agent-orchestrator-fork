package cli

// LADO fork (#282): the send gate. A LADO session's Claude Code PreToolUse
// hook asks ladosend.Judge whether a tool call is the last step of sending a
// message or making a refund. Only a final call reaches the daemon, which
// answers whether the developer allowed exactly that action. A final call is
// refused whenever the answer is not an allow: the daemon failed, answered
// late, or the deadline left no time to ask. A payload the hook cannot read
// passes, as Claude Code's own hook failures do.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladosend"
)

// The send gate's share of the pre-tool-use deadline: reading the transcript
// and waiting for the last result, asking the daemon, and the time kept back
// to write the refusal.
var (
	ladoSendReadBudget   = 1500 * time.Millisecond
	ladoSendDaemonBudget = 3 * time.Second
	ladoSendDenyReserve  = 300 * time.Millisecond
)

// ladoSendGateEnvs are the launch marks of the sessions the gate guards: the
// same marks claudecode's ladoGuardEnvs installs the matcherless PreToolUse
// hook for.
var ladoSendGateEnvs = []string{
	domain.LadoPlanWorkerEnv,
	domain.LadoWorkerEnv,
	domain.LadoReadOnlyAutomationEnv,
	domain.LadoWorkerAutomationEnv,
	domain.LadoOrchestratorEnv,
}

// Daemon decisions of POST /api/v1/lado/send-checks.
const (
	ladoSendDecisionAllow    = "allow"
	ladoSendDecisionAsk      = "ask"
	ladoSendDecisionDeclined = "declined"
)

// ladoSendItem mirrors the daemon's SendItem.
type ladoSendItem struct {
	Kind    string `json:"kind"`
	Via     string `json:"via"`
	Place   string `json:"place"`
	Page    string `json:"page"`
	To      string `json:"to"`
	ToKnown bool   `json:"toKnown"`
	Content string `json:"content"`
	Summary string `json:"summary"`
}

// ladoSendCheckRequest mirrors the request body of POST /lado/send-checks.
type ladoSendCheckRequest struct {
	SessionID string         `json:"sessionId"`
	ToolUseID string         `json:"toolUseId"`
	Items     []ladoSendItem `json:"items"`
}

// ladoSendCheckResponse mirrors the daemon's answer.
type ladoSendCheckResponse struct {
	Decision string `json:"decision"`
	PermitID string `json:"permitId"`
	Reason   string `json:"reason"`
}

func ladoSendGateSession() bool {
	for _, mark := range ladoSendGateEnvs {
		if strings.TrimSpace(os.Getenv(mark)) == "1" {
			return true
		}
	}
	return false
}

// ladoHookHold keeps what the LADO blocks before the gate write for one
// pre-tool-use, so the gate can see an earlier answer and replace an allow
// with its refusal. It writes nothing of its own until release.
type ladoHookHold struct {
	c    *commandContext
	out  io.Writer
	buf  bytes.Buffer
	held bool
}

// holdLadoHookOutput starts holding the hook's output when the send gate
// will judge this event.
func (c *commandContext) holdLadoHookOutput(agent, event string) *ladoHookHold {
	h := &ladoHookHold{c: c}
	if domain.AgentHarness(agent) != domain.HarnessClaudeCode || event != "pre-tool-use" || !ladoSendGateSession() {
		return h
	}
	h.out, h.held = c.deps.Out, true
	c.deps.Out = &h.buf
	return h
}

// release writes what was held and gives the hook its output back.
func (h *ladoHookHold) release() {
	if !h.held {
		return
	}
	h.held = false
	h.c.deps.Out = h.out
	_, _ = h.out.Write(h.buf.Bytes())
}

// answerLadoSendGate refuses a held pre-tool-use the gate does not let
// through, unless an earlier LADO block already refused it.
func (c *commandContext) answerLadoSendGate(ctx context.Context, agent, event, sessionID string, payload []byte, hold *ladoHookHold) (bool, error) {
	if !hold.held {
		return false, nil
	}
	defer hold.release()
	if ladoHookOutputDenies(hold.buf.Bytes()) {
		return false, nil
	}
	reason := c.ladoSendGateReason(ctx, agent, event, sessionID, payload)
	if reason == "" {
		return false, nil
	}
	hold.buf.Reset()
	return ladoWriteHookDeny(&hold.buf, event, reason)
}

// ladoHookOutputDenies reports whether held output already answers the call
// with a refusal, or cannot be read and so must not get a second answer.
func ladoHookOutputDenies(out []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var res claudePreToolUseHookOutput
		err := dec.Decode(&res)
		if errors.Is(err, io.EOF) {
			return false
		}
		if err != nil || res.HookSpecificOutput.PermissionDecision == "deny" {
			return true
		}
	}
}

// ladoSendGateReason returns why the call is refused, or "" to let it
// through.
func (c *commandContext) ladoSendGateReason(ctx context.Context, agent, event, sessionID string, payload []byte) string {
	var p struct {
		ToolName       string          `json:"tool_name"`
		TranscriptPath string          `json:"transcript_path"`
		AgentID        string          `json:"agent_id"`
		ToolUseID      string          `json:"tool_use_id"`
		ToolInput      json.RawMessage `json:"tool_input"`
	}
	if json.Unmarshal(normalizeHookPayload(payload), &p) != nil || strings.TrimSpace(p.ToolName) == "" {
		return ""
	}
	call := ladosend.Call{ToolName: p.ToolName, TranscriptPath: p.TranscriptPath, AgentID: p.AgentID, ToolUseID: p.ToolUseID, ToolInput: p.ToolInput}
	judgeCtx, budget := ctx, ladoSendBudget(ctx, ladoSendReadBudget)
	if budget <= 0 {
		// No time to read the transcript: a call judged from its input alone still is.
		call.TranscriptPath = ""
		judgeCtx = context.WithoutCancel(ctx)
	}
	judgeCtx, cancel := context.WithTimeout(judgeCtx, max(budget, ladoSendDenyReserve))
	verdict, err := ladosend.Judge(judgeCtx, call)
	cancel()
	if err != nil {
		c.reportHookFailure(agent, event, sessionID, fmt.Errorf("lado send gate: %w", err))
		return ladosend.DenyPrefix + " 이 클릭이나 키 입력이 메시지를 보내거나 환불하는 동작인지 대화 기록으로 판정하지 못해 막았습니다(" + err.Error() + "). " +
			"Chrome 은 read_page 나 find, 앱 안 브라우저는 snapshot 으로 요소를 다시 읽고 ref 번호로 다시 해 주세요."
	}
	switch verdict.Outcome {
	case ladosend.OutcomeReread:
		return verdict.Reason
	case ladosend.OutcomeFinal:
		return c.ladoSendFinalReason(ctx, agent, event, sessionID, p.ToolUseID, verdict)
	}
	return ""
}

// ladoSendFinalReason asks the daemon whether the developer allowed a final
// call's actions, and returns why it is refused, or "" when it is allowed.
func (c *commandContext) ladoSendFinalReason(ctx context.Context, agent, event, sessionID, toolUseID string, verdict ladosend.Verdict) string {
	budget := ladoSendBudget(ctx, ladoSendDaemonBudget)
	if budget <= 0 {
		return verdict.Reason + " 허락을 확인할 시간이 남지 않아 막았습니다. 같은 동작을 한 번 더 해 주세요."
	}
	items := make([]ladoSendItem, 0, len(verdict.Actions))
	for _, a := range verdict.Actions {
		items = append(items, ladoSendItem{Kind: a.Kind, Via: a.Via, Place: a.Place, Page: a.Page, To: a.To, ToKnown: a.ToKnown, Content: a.Content, Summary: a.Summary})
	}
	checkCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	var res ladoSendCheckResponse
	if err := c.postJSON(checkCtx, "lado/send-checks", ladoSendCheckRequest{SessionID: sessionID, ToolUseID: toolUseID, Items: items}, &res); err != nil {
		c.reportHookFailure(agent, event, sessionID, fmt.Errorf("lado send check: %w", err))
		return verdict.Reason + " Orchestrator 데몬에서 허락을 확인하지 못해 막았습니다(" + err.Error() + "). 다른 길로 보내지 말고 잠시 뒤 같은 동작을 다시 해 주세요."
	}
	note := ""
	if why := strings.TrimSpace(res.Reason); why != "" {
		note = " " + why
	}
	switch res.Decision {
	case ladoSendDecisionAllow:
		return ""
	case ladoSendDecisionDeclined:
		return verdict.Reason + " 개발자가 이 건을 거절했습니다(허락 요청 " + res.PermitID + ")." + note + " 다시 하지 마세요."
	case ladoSendDecisionAsk:
		return verdict.Reason + " 허락 요청 " + res.PermitID + " 를 만들었습니다." + note +
			" 개발자가 Orchestrator 의 허락 카드(채팅 입력칸 위나 Ask 탭)에서 허락하면 알림이 옵니다. 그때 같은 동작을 그대로 다시 하세요." +
			" 기다리는 동안 다른 도구, 좌표 클릭, 스크립트 같은 다른 길로 보내지 마세요." +
			" 보낼 것이 여러 건이면 `ao lado permit request` 에 표준 입력으로 {\"items\":[...]} 를 넘겨 한 번에 허락을 받으세요."
	}
	return verdict.Reason + " 데몬이 알 수 없는 답(" + res.Decision + ")을 주어 막았습니다." + note
}

// ladoSendBudget is limit, or less when the hook's deadline keeps back
// ladoSendDenyReserve for the refusal.
func ladoSendBudget(ctx context.Context, limit time.Duration) time.Duration {
	deadline, ok := ctx.Deadline()
	if !ok {
		return limit
	}
	return min(limit, time.Until(deadline)-ladoSendDenyReserve)
}
