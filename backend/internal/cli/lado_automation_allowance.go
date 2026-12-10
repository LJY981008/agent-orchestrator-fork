package cli

// LADO fork (#135, plan revision 2): the extra allowances of a read-only
// automation session. The developer confirms them in the desktop app; the
// session manager hands the session the list it starts with in
// domain.LadoAutomationAllowancesEnv. The hook reads it again through
// domain.ParseLadoAutomationAllowancesEnv, so an item put into the
// environment by hand passes the same checks as a stored one, and consults it
// only for a call the fixed whitelist refused:
//
//   - command: the pipeline's first command starts with the item's words
//     exactly, and the commands after it are head, tail, wc or grep;
//   - http_get: the first command is curl -q with only safe options and one
//     URL under the item's URL prefix (same scheme, host and port, the path
//     below the prefix at a separator, no dot segments, no encoded dots or
//     slashes), so only a GET goes out, nothing is written and no redirect
//     is followed;
//   - tool: the tool's name equals the item.
//
// NotebookEdit and Write, Edit and MultiEdit outside the artifact folder never
// pass through an allowance.

import (
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// ladoAutomationNeverAllowed are tools no extra allowance opens, whatever the
// environment holds.
var ladoAutomationNeverAllowed = []string{"NotebookEdit", "Write", "Edit", "MultiEdit", "Bash"}

// ladoAutomationAllowances is the list the session started with, checked
// again.
func ladoAutomationAllowances() []domain.LadoAutomationAllowance {
	return domain.ParseLadoAutomationAllowancesEnv(os.Getenv(domain.LadoAutomationAllowancesEnv))
}

// ladoAutomationAllowanceDecision reports whether one of the allowances
// admits the call.
func ladoAutomationAllowanceDecision(call ladoReadOnlyAutomationCall, list []domain.LadoAutomationAllowance) bool {
	if len(list) == 0 {
		return false
	}
	if call.ToolName != "Bash" {
		if call.ToolName == "" || slices.Contains(ladoAutomationNeverAllowed, call.ToolName) {
			return false
		}
		return slices.Contains(list, domain.LadoAutomationAllowance{Kind: domain.LadoAllowanceTool, Value: call.ToolName})
	}
	segments, ok := shellPipeline(strings.TrimSuffix(strings.TrimSpace(call.ToolInput.Command), "\n"))
	if !ok || len(segments) == 0 || !ladoAutomationFilters(segments[1:]) {
		return false
	}
	for _, item := range list {
		switch item.Kind {
		case domain.LadoAllowanceCommand:
			if ladoAutomationCommandAllowed(segments[0], item.Value) {
				return true
			}
		case domain.LadoAllowanceHTTPGet:
			if ladoAutomationHTTPGetAllowed(segments[0], item.Value) {
				return true
			}
		}
	}
	return false
}

// ladoAutomationCommandAllowed reports whether words start with the command
// allowance's words exactly.
func ladoAutomationCommandAllowed(words []string, value string) bool {
	prefix := domain.LadoAutomationCommandWords(value)
	return len(prefix) > 0 && len(words) >= len(prefix) && slices.Equal(words[:len(prefix)], prefix)
}

// ladoCurlFlags are the curl options without a value an http_get allowance
// admits; ladoCurlShortFlags the letters a bundle such as -fsS may hold.
var (
	ladoCurlFlags      = []string{"--silent", "--show-error", "--fail", "--fail-with-body", "--include", "--compressed"}
	ladoCurlShortFlags = "sSfi"
	ladoCurlNumber     = regexp.MustCompile(`^\d+(\.\d+)?$`)
	// ladoCurlURL is the characters a requested URL may have: no braces or
	// brackets, which curl expands into more URLs, no backslash and no
	// space.
	ladoCurlURL = regexp.MustCompile(`^[A-Za-z0-9._~:/?#%@!&*+,;=-]+$`)
)

// ladoCurlDeniedHeaders are header names that would change the method or the
// host a server sees.
var ladoCurlDeniedHeaders = []string{"x-http-method-override", "x-method-override", "x-http-method", "host"}

// ladoAutomationHTTPGetAllowed reports whether words are a curl GET of one URL
// under the http_get allowance's prefix: curl, then -q so no ~/.curlrc adds
// options, then only the safe options and exactly one URL.
func ladoAutomationHTTPGetAllowed(words []string, prefix string) bool {
	if len(words) < 3 || words[0] != "curl" || words[1] != "-q" {
		return false
	}
	target := ""
	for i := 2; i < len(words); i++ {
		arg := words[i]
		switch {
		case slices.Contains(ladoCurlFlags, arg):
		case len(arg) > 1 && arg[0] == '-' && arg[1] != '-' && strings.Trim(arg[1:], ladoCurlShortFlags) == "":
		case arg == "-H" || arg == "--header":
			i++
			if i >= len(words) || !ladoCurlHeaderAllowed(words[i]) {
				return false
			}
		case arg == "-m" || arg == "--max-time" || arg == "--connect-timeout":
			i++
			if i >= len(words) || !ladoCurlNumber.MatchString(words[i]) {
				return false
			}
		case strings.HasPrefix(arg, "-"):
			return false
		default:
			if target != "" {
				return false
			}
			target = arg
		}
	}
	return target != "" && ladoURLUnderPrefix(target, prefix)
}

// ladoCurlHeaderAllowed reports whether a -H value is a plain header: a name
// and a colon or semicolon, not a file to read headers from (@file), and not
// a header that changes the method or the host.
func ladoCurlHeaderAllowed(header string) bool {
	if strings.HasPrefix(header, "@") {
		return false
	}
	end := strings.IndexAny(header, ":;")
	if end <= 0 {
		return false
	}
	name := strings.TrimSpace(header[:end])
	if name == "" {
		return false
	}
	for _, denied := range ladoCurlDeniedHeaders {
		if strings.EqualFold(name, denied) {
			return false
		}
	}
	return true
}

// ladoURLUnderPrefix reports whether target is under the URL prefix: same
// scheme, host and port, no user information, and a path that has the
// prefix's path as a prefix at a separator, with no dot segment and no
// encoded dot or slash in any case.
func ladoURLUnderPrefix(target, prefix string) bool {
	if !ladoCurlURL.MatchString(target) {
		return false
	}
	want, err := url.Parse(prefix)
	if err != nil {
		return false
	}
	got, err := url.Parse(target)
	if err != nil || got.User != nil || got.Opaque != "" || got.Hostname() == "" {
		return false
	}
	if got.Scheme != want.Scheme || !strings.EqualFold(got.Hostname(), want.Hostname()) || ladoURLPort(got) != ladoURLPort(want) {
		return false
	}
	path := got.EscapedPath()
	lower := strings.ToLower(path)
	if strings.Contains(lower, "%2e") || strings.Contains(lower, "%2f") ||
		domain.LadoURLHasDotSegment(path) || domain.LadoURLHasDotSegment(got.Path) {
		return false
	}
	base := want.EscapedPath()
	if base == "" {
		base = "/"
	}
	if path == "" {
		path = "/"
	}
	switch {
	case path == base:
		return true
	case strings.HasSuffix(base, "/"):
		return strings.HasPrefix(path, base)
	}
	return strings.HasPrefix(path, base+"/")
}

// ladoURLPort is a URL's port, the scheme's default when it names none.
func ladoURLPort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	switch u.Scheme {
	case "http":
		return "80"
	case "https":
		return "443"
	}
	return ""
}

// ladoAutomationAllowancesDescription describes the extra allowances for a
// refused call's message, an http_get one in the curl -q form the hook takes.
func ladoAutomationAllowancesDescription(list []domain.LadoAutomationAllowance) string {
	if len(list) == 0 {
		return " The developer allowed no extra commands or tools for this automation."
	}
	var b strings.Builder
	b.WriteString(" Extra allowances the developer confirmed for this automation:")
	for _, item := range list {
		switch item.Kind {
		case domain.LadoAllowanceCommand:
			b.WriteString("\n- command: " + item.Value + " ... (any further arguments, optionally piped into head, tail, wc or grep)")
		case domain.LadoAllowanceHTTPGet:
			b.WriteString("\n- HTTP GET: curl -q [-sSfi] [--compressed] [-H 'Name: value'] [-m <seconds>] '" + item.Value + "...' " +
				"(one URL under this prefix; no other options, no -X, -d, -o or -L)")
		case domain.LadoAllowanceTool:
			b.WriteString("\n- tool: " + item.Value)
		}
	}
	return b.String()
}
