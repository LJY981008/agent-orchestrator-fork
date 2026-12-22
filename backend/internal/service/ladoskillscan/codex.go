package ladoskillscan

// Codex rollouts (checked against real rollouts of codex-cli 0.10x-0.12x).
// Codex has no skill tool; it reads a SKILL.md with a shell command. A
// command is written in one of these shapes:
//
//   - a response_item function_call ("exec_command" with a "cmd" string, or
//     the older "shell" with a "command" array) and, later, its
//     function_call_output, whose output starts with "Process exited with
//     code N" (or "Exit code: N", or is the older JSON
//     {"output":...,"metadata":{"exit_code":N}});
//   - an event_msg exec_command_end with the command and its exit_code;
//   - an event_msg item_completed whose item is a CommandExecution with the
//     command and its exit_code (the app-server's shape).
//
// The last two carry the outcome with the command. When an exec_command_end
// settles a call still pending from its function_call, the later output is
// no longer pending and is skipped.

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

var codexCallMarkers = [][]byte{
	[]byte(`"type":"function_call"`),
	[]byte(`"type":"custom_tool_call"`),
	[]byte(`"type":"local_shell_call"`),
	[]byte(`"type":"exec_command_end"`),
	[]byte(`"type":"CommandExecution"`),
}

type codexRecord struct {
	Timestamp string       `json:"timestamp"`
	Type      string       `json:"type"`
	Payload   codexPayload `json:"payload"`
}

type codexPayload struct {
	Type      string          `json:"type"`
	Name      string          `json:"name"`
	Arguments string          `json:"arguments"`
	CallID    string          `json:"call_id"`
	Output    json.RawMessage `json:"output"`
	Command   json.RawMessage `json:"command"`
	ExitCode  *int            `json:"exit_code"`
	Action    struct {
		Command json.RawMessage `json:"command"`
	} `json:"action"`
	Item struct {
		Type     string          `json:"type"`
		Command  json.RawMessage `json:"command"`
		ExitCode *int            `json:"exit_code"`
	} `json:"item"`
}

func (s *scanner) codexLine(line []byte) {
	for _, m := range codexCallMarkers {
		if bytes.Contains(line, m) {
			s.state.ToolCalls++
			break
		}
	}
	if !s.interesting(line) {
		return
	}
	var rec codexRecord
	if json.Unmarshal(line, &rec) != nil {
		return
	}
	at := recordTime(rec.Timestamp)
	p := rec.Payload
	switch {
	case rec.Type == "response_item" && p.Type == "function_call":
		var args struct {
			Cmd     json.RawMessage `json:"cmd"`
			Command json.RawMessage `json:"command"`
		}
		if json.Unmarshal([]byte(p.Arguments), &args) != nil {
			return
		}
		command, ok := codexCommand(args.Cmd)
		if !ok {
			command, ok = codexCommand(args.Command)
		}
		if ok {
			s.call(p.CallID, shellHits(command, s.targets, at))
		}
	case rec.Type == "response_item" && p.Type == "local_shell_call":
		if command, ok := codexCommand(p.Action.Command); ok {
			s.call(p.CallID, shellHits(command, s.targets, at))
		}
	case rec.Type == "response_item" && (p.Type == "function_call_output" || p.Type == "local_shell_call_output"):
		s.result(p.CallID, exitOutcome(outputExitCode(p.Output)), at)
	case rec.Type == "event_msg" && p.Type == "exec_command_end":
		if s.result(p.CallID, exitOutcome(p.ExitCode), at) {
			return
		}
		if command, ok := codexCommand(p.Command); ok {
			s.settle(shellHits(command, s.targets, at), exitOutcome(p.ExitCode), at)
		}
	case rec.Type == "event_msg" && p.Type == "item_completed" && p.Item.Type == "CommandExecution":
		if command, ok := codexCommand(p.Item.Command); ok {
			s.settle(shellHits(command, s.targets, at), exitOutcome(p.Item.ExitCode), at)
		}
	}
}

// codexCommand reads a command given as a string, or as an argv array. An
// argv that runs a shell with -c is that shell's script; any other argv is
// its words joined by spaces.
func codexCommand(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, text != ""
	}
	var argv []string
	if json.Unmarshal(raw, &argv) != nil || len(argv) == 0 {
		return "", false
	}
	if n := len(argv); n >= 3 && shells[baseName(argv[0])] && strings.HasPrefix(argv[n-2], "-") && strings.HasSuffix(argv[n-2], "c") {
		return argv[n-1], true
	}
	for i, a := range argv {
		if strings.ContainsAny(a, " \t'\"") {
			argv[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	return strings.Join(argv, " "), true
}

func baseName(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

func exitOutcome(code *int) resultOutcome {
	switch {
	case code == nil:
		return resultUnknown
	case *code == 0:
		return resultSucceeded
	default:
		return resultFailed
	}
}

var outputExitLine = regexp.MustCompile(`(?m)^(?:Process exited with code|Exit code:) (-?\d+)\s*$`)

// outputExitCode reads a function_call_output's exit code: from the header
// above "Output:", or from the older JSON output's metadata. Nil when the
// output does not tell, such as a command still running or one the sandbox
// refused.
func outputExitCode(raw json.RawMessage) *int {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		text = string(raw)
	}
	var wrapped struct {
		Metadata struct {
			ExitCode *int `json:"exit_code"`
		} `json:"metadata"`
	}
	if strings.HasPrefix(strings.TrimSpace(text), "{") && json.Unmarshal([]byte(text), &wrapped) == nil {
		return wrapped.Metadata.ExitCode
	}
	head := text
	if i := strings.Index(head, "\nOutput:"); i >= 0 {
		head = head[:i]
	}
	m := outputExitLine.FindStringSubmatch(head)
	if m == nil {
		return nil
	}
	code, err := strconv.Atoi(m[1])
	if err != nil {
		return nil
	}
	return &code
}
