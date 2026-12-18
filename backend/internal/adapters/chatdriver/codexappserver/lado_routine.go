package codexappserver

// LADO fork (issue #196): a LADO execution worker's routine commands run
// without asking. The session manager puts AO_LADO_WORKER and
// AO_LADO_ROUTINE on the launch environment of an execution worker only;
// the driver reads them off the environment the app-server starts with
// (ladoRoutineCarrier) and handleServerRequest asks ladoRoutineCheck before
// it parks an approval for a person. A command the routine list allows is
// answered with the request's own one-time approval and recorded
// (ladoroutine.Record); every other request goes to the person as before,
// its detail carrying why it was not allowed (ladoRoutineReason,
// ladoRoutineCategory). With no policy set (Driver.SetLadoRoutine) or no
// marks on the environment nothing changes.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/chatdriver/codexappserver/codexproto"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladoroutine"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// Detail keys of an approval the routine list did not allow.
const (
	ladoRoutineReasonKey   = "ladoRoutineReason"
	ladoRoutineCategoryKey = "ladoRoutineCategory"
)

// LadoRoutinePolicy reads a session's launch environment and says whether
// the session is a LADO execution worker whose routine commands run without
// asking. The registry passes ladoroutine.ForLaunch.
type LadoRoutinePolicy func(env map[string]string) (ladoroutine.Launch, bool)

// SetLadoRoutine sets the routine policy of the conversations the driver
// opens from now on. nil, the default, sends every approval to a person.
func (d *Driver) SetLadoRoutine(policy LadoRoutinePolicy) { d.ladoRoutine = policy }

// ladoRoutineGate is what one conversation decides with.
type ladoRoutineGate struct {
	launch    ladoroutine.Launch
	worktree  string
	sessionID domain.SessionID
	projectID domain.ProjectID
}

// ladoRoutineCarrier reads the launch environments of one connect: the
// configured one first, then the one prepared for a new app-server, which
// is the one the app-server really runs with and so wins.
type ladoRoutineCarrier struct {
	policy    LadoRoutinePolicy
	worktree  string
	sessionID domain.SessionID

	mu   sync.Mutex
	gate *ladoRoutineGate
}

func newLadoRoutineCarrier(policy LadoRoutinePolicy, sessionID domain.SessionID, worktree string) *ladoRoutineCarrier {
	if policy == nil {
		return nil
	}
	return &ladoRoutineCarrier{policy: policy, worktree: worktree, sessionID: sessionID}
}

// observe reads env and returns it unchanged. A nil env says nothing and
// leaves what an earlier one said.
func (c *ladoRoutineCarrier) observe(env map[string]string) map[string]string {
	if c == nil || env == nil {
		return env
	}
	var gate *ladoRoutineGate
	if launch, ok := c.policy(env); ok {
		sessionID := c.sessionID
		if sessionID == "" {
			sessionID = domain.SessionID(env["AO_SESSION_ID"])
		}
		gate = &ladoRoutineGate{
			launch: launch, worktree: c.worktree,
			sessionID: sessionID, projectID: domain.ProjectID(env["AO_PROJECT_ID"]),
		}
	}
	c.mu.Lock()
	c.gate = gate
	c.mu.Unlock()
	return env
}

// wrap returns prepare with what it returns observed.
func (c *ladoRoutineCarrier) wrap(prepare func(context.Context) (map[string]string, error)) func(context.Context) (map[string]string, error) {
	if c == nil || prepare == nil {
		return prepare
	}
	return func(ctx context.Context) (map[string]string, error) {
		env, err := prepare(ctx)
		if err != nil {
			return nil, err
		}
		return c.observe(env), nil
	}
}

func (c *ladoRoutineCarrier) result() *ladoRoutineGate {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gate
}

// ladoRoutineSlot holds a conversation's gate. A reconnected host may replay
// a parked request before the driver sets the gate, so it is atomic; such a
// request goes to a person.
type ladoRoutineSlot struct {
	p atomic.Pointer[ladoRoutineGate]
}

func (s *ladoRoutineSlot) set(g *ladoRoutineGate) { s.p.Store(g) }
func (s *ladoRoutineSlot) get() *ladoRoutineGate  { return s.p.Load() }

// ladoCommandApproval is the part of a command approval request the routine
// check reads, beyond approvalPayload.
type ladoCommandApproval struct {
	Command                         string          `json:"command"`
	Cwd                             string          `json:"cwd"`
	Reason                          string          `json:"reason"`
	EnvironmentID                   string          `json:"environmentId"`
	NetworkApprovalContext          json.RawMessage `json:"networkApprovalContext"`
	ProposedNetworkPolicyAmendments json.RawMessage `json:"proposedNetworkPolicyAmendments"`
}

// ladoRoutineOutcome is the routine check's answer for one request.
type ladoRoutineOutcome struct {
	// allow is the offered one-time approval to answer with; nil sends the
	// request to a person.
	allow *ports.ChatDecisionOption
	// command, cwd and category are recorded with an allowed request.
	command, cwd string
	category     domain.LadoRoutineCategory
	// reason says, for a request sent to a person, why it was not allowed.
	reason string
}

// ladoRoutineCheck decides one approval request of the conversation. It
// returns nil when the conversation is no LADO execution worker, and then
// nothing changes. A read-only conversation never gets here with a gate,
// and is checked again to make sure.
func (c *conversation) ladoRoutineCheck(method string, params json.RawMessage, tool *toolApproval, offered []ports.ChatDecisionOption) *ladoRoutineOutcome {
	gate := c.ladoRoutine.get()
	if gate == nil || c.readOnly {
		return nil
	}
	if tool != nil {
		name := tool.ServerName
		if name == "" {
			name = "?"
		}
		return &ladoRoutineOutcome{reason: fmt.Sprintf("MCP 서버 '%s' 의 도구 승인은 자동 허용 목록에 없음", name)}
	}
	switch method {
	case codexproto.MethodItemCommandExecutionRequestApproval:
		return ladoRoutineCommand(gate, params, offered)
	case codexproto.MethodItemFileChangeRequestApproval:
		var p struct {
			GrantRoot string `json:"grantRoot"`
		}
		_ = json.Unmarshal(params, &p)
		if p.GrantRoot != "" {
			return &ladoRoutineOutcome{reason: fmt.Sprintf("'%s' 아래 쓰기 권한을 세션 내내 달라는 요청은 늘 사람이 정함", p.GrantRoot)}
		}
		return &ladoRoutineOutcome{reason: "Codex 파일 변경 요청은 바뀔 경로를 알 수 없어 자동 허용하지 않음"}
	case codexproto.MethodItemPermissionsRequestApproval:
		return &ladoRoutineOutcome{reason: "권한을 넓히는 요청은 늘 사람이 정함"}
	}
	return &ladoRoutineOutcome{reason: "자동 허용 목록이 모르는 승인 요청"}
}

// ladoRoutineCommand decides a command approval: anything that widens the
// sandbox or the network goes to a person; the rest is the command, without
// Codex's shell wrapper, decided by the routine list.
func ladoRoutineCommand(gate *ladoRoutineGate, params json.RawMessage, offered []ports.ChatDecisionOption) *ladoRoutineOutcome {
	var p ladoCommandApproval
	if err := json.Unmarshal(params, &p); err != nil {
		return &ladoRoutineOutcome{reason: "승인 요청을 읽을 수 없음"}
	}
	switch {
	case present(p.NetworkApprovalContext):
		var nc codexproto.NetworkApprovalContext
		_ = json.Unmarshal(p.NetworkApprovalContext, &nc)
		return &ladoRoutineOutcome{reason: fmt.Sprintf("네트워크 접근 요청(%s)은 늘 사람이 정함", networkTarget(nc))}
	case present(p.ProposedNetworkPolicyAmendments):
		return &ladoRoutineOutcome{reason: "네트워크 정책을 바꾸자는 제안이 붙은 요청은 늘 사람이 정함"}
	case strings.TrimSpace(p.Reason) != "":
		return &ladoRoutineOutcome{reason: fmt.Sprintf("샌드박스 밖 실행 요청(이유: %s)은 늘 사람이 정함", oneLine(p.Reason))}
	case p.EnvironmentID != "":
		return &ladoRoutineOutcome{reason: fmt.Sprintf("다른 실행 환경(%s)의 명령은 자동 허용하지 않음", p.EnvironmentID)}
	case strings.TrimSpace(p.Command) == "":
		return &ladoRoutineOutcome{reason: "실행할 명령이 없음"}
	}
	command := p.Command
	if inner, ok := ladoroutine.UnwrapShell(command); ok {
		command = inner
	}
	d := gate.launch.Decide(ladoroutine.Input{Command: command, Cwd: p.Cwd, Worktree: gate.worktree})
	out := &ladoRoutineOutcome{command: command, cwd: p.Cwd, category: d.Category, reason: d.Reason}
	if !d.Allow {
		if out.reason == "" {
			out.reason = "자동 허용 목록에 없는 명령"
		}
		return out
	}
	for i := range offered {
		if offered[i].Kind == ports.ChatDecisionAllowOnce {
			out.allow, out.reason = &offered[i], ""
			return out
		}
	}
	out.reason = "이 요청에 '이번만 허용' 선택지가 없어 자동 허용하지 않음"
	return out
}

// present reports whether a JSON field is there and not null or empty.
func present(raw json.RawMessage) bool {
	switch strings.TrimSpace(string(raw)) {
	case "", "null", "[]", "{}":
		return false
	}
	return true
}

func networkTarget(nc codexproto.NetworkApprovalContext) string {
	switch {
	case nc.Host != "" && nc.Protocol != "":
		return string(nc.Protocol) + " " + nc.Host
	case nc.Host != "":
		return nc.Host
	}
	return "호스트 모름"
}

// oneLine keeps a provider's reason to one short line.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return s
}

// record stores an allowed request; a failure never blocks it.
func (o *ladoRoutineOutcome) record(ctx context.Context, gate *ladoRoutineGate) {
	if gate == nil {
		return
	}
	cwd := o.cwd
	if cwd == "" {
		cwd = gate.worktree
	}
	ladoroutine.Record(ctx, domain.LadoAutoApproval{
		ProjectID: gate.projectID, SessionID: gate.sessionID, Harness: domain.HarnessCodex,
		Category: o.category, Command: o.command, Cwd: cwd,
	})
}

// withLadoRoutineReason adds why the request was not allowed to an
// approval's detail, which it returns. A detail that is no JSON object is
// left alone.
func withLadoRoutineReason(detail []byte, o *ladoRoutineOutcome) []byte {
	if o == nil || o.reason == "" {
		return detail
	}
	fields := map[string]any{}
	if len(detail) > 0 {
		if err := json.Unmarshal(detail, &fields); err != nil || fields == nil {
			return detail
		}
	}
	fields[ladoRoutineReasonKey] = o.reason
	if o.category != "" {
		fields[ladoRoutineCategoryKey] = string(o.category)
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return detail
	}
	return encoded
}
