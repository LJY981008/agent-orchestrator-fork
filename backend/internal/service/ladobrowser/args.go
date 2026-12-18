package ladobrowser

import (
	"regexp"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// ErrRefused is what CheckArgs wraps for every refused argument.
var ErrRefused = errors.New("the LADO browser refuses this")

// forbiddenCommands reach past the session: attach joins another browser,
// kill-all kills every Playwright daemon on the computer, show opens a
// dashboard on a TCP port, and the two installs download outside the LADO
// tools folder (ao lado browser setup installs).
var forbiddenCommands = map[string]bool{
	"attach":          true,
	"kill-all":        true,
	"show":            true,
	"install":         true,
	"install-browser": true,
}

// forbiddenFlags point the browser at a profile, extension, endpoint,
// browser or config the session does not own.
var forbiddenFlags = map[string]bool{
	"profile":    true,
	"persistent": true,
	"extension":  true,
	"cdp":        true,
	"endpoint":   true,
	"browser":    true,
	"config":     true,
}

// booleanFlags are Playwright 1.60.0's boolean options (help.json
// booleanOptions and program.js booleanOptions): they never take the next
// argument as their value.
var booleanFlags = map[string]bool{
	"all": true, "annotate": true, "boxes": true, "clear": true, "dry-run": true,
	"force": true, "full-page": true, "headed": true, "help": true, "hide": true,
	"httpOnly": true, "json": true, "kill": true, "list": true, "no-shell": true,
	"only-shell": true, "persistent": true, "raw": true, "secure": true,
	"static": true, "submit": true, "version": true, "with-deps": true,
}

var (
	sessionNamePattern = regexp.MustCompile(`^[a-z0-9-]{1,16}$`)
	// dashLike is minimist's test for an argument that starts a flag and so
	// is not taken as the previous flag's value.
	dashLike = regexp.MustCompile(`^(-|--)[^-]`)
)

// CheckArgs refuses Playwright CLI arguments that reach past the session's
// own browser. It reads args as Playwright's minimist does: everything after
// the first "--" is positional, "--flag=value" and "--flag value" are the
// same flag, and the command is the first positional. It refuses the
// forbidden commands and flags (also as --no-flag), a session name outside
// [a-z0-9-]{1,16} given as -s, -s=, --session or --session=, more than one
// session name, and single-dash arguments other than -s, -h and -v before
// "--" (put a negative number after "--"). It is a guard against reaching
// the user's own browser by mistake, not a security boundary (TDD #189).
func CheckArgs(args []string) error {
	flagArgs, rest := args, []string(nil)
	for i, a := range args {
		if a == "--" {
			flagArgs, rest = args[:i], args[i+1:]
			break
		}
	}
	var positionals, sessions []string
	for i := 0; i < len(flagArgs); i++ {
		a := flagArgs[i]
		switch {
		case strings.HasPrefix(a, "--"):
			body := a[2:]
			if key, value, ok := strings.Cut(body, "="); ok {
				if key == "" {
					return refused("the argument %q", a)
				}
				if err := checkFlag(key); err != nil {
					return err
				}
				if key == "session" {
					sessions = append(sessions, value)
				}
				continue
			}
			if neg, ok := strings.CutPrefix(body, "no-"); ok && neg != "" {
				if err := checkFlag(neg); err != nil {
					return err
				}
				if neg == "session" {
					return refused("the flag %q", a)
				}
			}
			if err := checkFlag(body); err != nil {
				return err
			}
			value, took := nextValue(flagArgs, i, body)
			if took {
				i++
			}
			if body == "session" {
				if !took {
					return refused("--session without a name")
				}
				sessions = append(sessions, value)
			}
		case a == "-":
			positionals = append(positionals, a)
		case strings.HasPrefix(a, "-"):
			switch {
			case a == "-s":
				value, took := nextValue(flagArgs, i, "s")
				if !took {
					return refused("-s without a name")
				}
				i++
				sessions = append(sessions, value)
			case strings.HasPrefix(a, "-s="):
				sessions = append(sessions, strings.TrimPrefix(a, "-s="))
			case a == "-h" || a == "-v":
				if _, took := nextValue(flagArgs, i, a[1:]); took {
					i++
				}
			default:
				return refused("the argument %q: before \"--\" only -s, -h and -v take a single dash (put a negative number after \"--\")", a)
			}
		default:
			positionals = append(positionals, a)
		}
	}
	positionals = append(positionals, rest...)
	if len(positionals) > 0 && forbiddenCommands[positionals[0]] {
		return refused("the command %q", positionals[0])
	}
	if len(sessions) > 1 {
		return refused("more than one session name")
	}
	for _, s := range sessions {
		if !sessionNamePattern.MatchString(s) {
			return refused("the session name %q: use 1 to %d of a-z, 0-9 and '-'", s, MaxSessionName)
		}
	}
	return nil
}

// nextValue is the value minimist gives flag key at args[i]: the next
// argument when it does not start a flag and key is not boolean, or a
// following "true" or "false".
func nextValue(args []string, i int, key string) (string, bool) {
	if i+1 >= len(args) {
		return "", false
	}
	next := args[i+1]
	if !dashLike.MatchString(next) && !booleanFlags[key] {
		return next, true
	}
	if next == "true" || next == "false" {
		return next, true
	}
	return "", false
}

func checkFlag(key string) error {
	if forbiddenFlags[strings.ToLower(key)] {
		return refused("the flag --%s", key)
	}
	return nil
}

func refused(format string, args ...any) error {
	return errors.Errorf("%w: "+format, append([]any{ErrRefused}, args...)...)
}
