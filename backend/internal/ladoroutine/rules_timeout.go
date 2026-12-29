package ladoroutine

import (
	"fmt"
	"regexp"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// The rules table refers to ruleTimeout, which judges through judge.piece,
// which reads the table: registering it in the map literal would be an
// initialization cycle.
func init() {
	rules["timeout"] = ruleTimeout
}

// maxTimeoutDepth is how many timeout wrappers one command may nest: each
// one is read and its command judged again, so the nesting is bounded.
const maxTimeoutDepth = 4

// timeoutSpec are the GNU coreutils timeout options. The first positional
// ends them, as it does for timeout itself.
var timeoutSpec = flagSpec{
	noArg:            []string{"--foreground", "--preserve-status", "-v", "--verbose"},
	withArg:          []string{"-s", "--signal", "-k", "--kill-after"},
	stopAtPositional: true,
}

var (
	// timeoutDuration is a number with an optional s, m, h or d unit.
	timeoutDuration = regexp.MustCompile(`^\d+(\.\d+)?[smhd]?$`)
	// timeoutSignal is a signal name or number: KILL, SIGTERM, 9, RTMIN+1.
	timeoutSignal = regexp.MustCompile(`^[A-Za-z0-9+-]+$`)
)

// timeoutInner reads the options and the duration of
// `timeout [option]... <duration> <command>` (args are the words after
// timeout) and returns the command's words, or a reason to ask. It is strict
// because the command it returns is judged in its place: an option it does
// not know, a duration that is not a plain number, or a value with a
// variable or a substitution asks. Only the GNU form is read; Windows'
// `timeout /t 5` waits rather than limiting a command, and asks.
func timeoutInner(args []Word) ([]Word, string) {
	a, r := parseFlags("timeout", args, timeoutSpec)
	if r != "" {
		return nil, r
	}
	for _, f := range a.Flags {
		if !f.HasValue {
			continue
		}
		v := f.Value
		if r := timeoutValue("timeout "+f.Name, v); r != "" {
			return nil, r
		}
		pattern := timeoutDuration
		if f.Name == "-s" || f.Name == "--signal" {
			pattern = timeoutSignal
		}
		if !pattern.MatchString(v.Text) {
			return nil, fmt.Sprintf("'timeout %s %s' 는 알 수 없는 값", f.Name, v.Text)
		}
	}
	if len(a.Pos) == 0 {
		return nil, "'timeout' 은 시간과 돌릴 명령 없이 허용하지 않음"
	}
	d := a.Pos[0]
	if r := timeoutValue("timeout", d); r != "" {
		return nil, r
	}
	if !timeoutDuration.MatchString(d.Text) {
		return nil, fmt.Sprintf("'timeout %s' 의 시간은 숫자와 s·m·h·d 단위만 허용", d.Text)
	}
	if len(a.Pos) == 1 {
		return nil, "'timeout' 은 돌릴 명령 없이 허용하지 않음"
	}
	return a.Pos[1:], ""
}

// timeoutValue refuses a variable or a here-document substitution in a
// value of timeout: the substitution's body would read as plain text.
func timeoutValue(what string, w Word) string {
	switch {
	case w.HeredocSubst:
		return fmt.Sprintf("'%s' 의 값에 명령 치환은 허용하지 않음", what)
	case w.Expanded:
		return fmt.Sprintf("'%s' 의 값에 변수는 허용하지 않음", what)
	}
	return ""
}

// ruleTimeout judges `timeout <duration> <command>` (#263) as the command
// it runs: allowing timeout whole would let any command through, and a
// command on the allow list stays allowed with a time limit. Every refusal
// is known: an extra command cannot start with timeout
// (domain.ladoAllowanceDeniedCommands), and the inner judgement already
// checks the extra commands.
func ruleTimeout(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
	if c.j.timeoutDepth >= maxTimeoutDepth {
		return "", fmt.Sprintf("'timeout' 을 %d겹 넘게 겹친 명령은 판정하지 않음", maxTimeoutDepth), true
	}
	inner, r := timeoutInner(c.args)
	if r != "" {
		return "", r, true
	}
	head := inner[0]
	switch {
	case head.Text == "cd":
		return "", "'timeout' 은 셸 내장 명령 cd 를 실행할 수 없음", true
	case !head.Expanded && !head.HeredocSubst && assignName.MatchString(head.Text):
		return "", fmt.Sprintf("'timeout' 뒤의 '%s' 는 변수 대입이 아니라 프로그램 이름", head.Text), true
	}
	c.j.timeoutDepth++
	defer func() { c.j.timeoutDepth-- }()
	p := Piece{Words: inner, Stdin: c.stdin}
	cat, reason := c.j.piece(&p, c.cwd, c.pipeToAO)
	// The inner judgement checked the here-document and the substitutions.
	c.stdinOK, c.substOK = true, true
	return cat, reason, true
}

// pipesToAO reports whether a command that reads a pipe is an ao command
// once its timeout and `ao lado heavy` wrappers are taken off: the command
// that reads the here-document of the piece before it. It reads the
// wrappers as their rules do, so it never calls ao a command the rules judge
// as another.
func pipesToAO(words []Word) bool {
	depth := 0
	for len(words) > 0 {
		switch words[0].Text {
		case "timeout":
			if depth >= maxTimeoutDepth {
				return false
			}
			inner, r := timeoutInner(words[1:])
			if r != "" {
				return false
			}
			words, depth = inner, depth+1
		case "ao":
			inner, ok := heavyInner(words[1:])
			if !ok {
				return true
			}
			words = inner
		default:
			return false
		}
	}
	return false
}
