package domain

// LADO fork: the one-line headline of a chat approval (issue #192). A worker
// usually writes why it runs a command (Claude's Bash `description`, Codex's
// `reason`), but an approval's Summary is the raw command or a generic line.
// The headline puts that purpose first; without one it derives a short line
// from the tool's kind and target (programs and host of a command, a file
// path, a host, an MCP tool). The Ask list builds a chat approval's Question
// as the headline, a blank line and the original command, so its records keep
// both. The renderer applies the same rules (lib/lado-approval-headline.ts);
// testdata/lado_approval_headline_cases.json pins both sides.

import (
	"encoding/json"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// LadoApprovalHeadlineSource is where a headline's words come from.
type LadoApprovalHeadlineSource string

// Headline sources.
const (
	// LadoApprovalHeadlineReason is the approval's own reason (Codex).
	LadoApprovalHeadlineReason LadoApprovalHeadlineSource = "reason"
	// LadoApprovalHeadlinePurpose is the purpose the worker wrote in the
	// tool input (Claude's `description`).
	LadoApprovalHeadlinePurpose LadoApprovalHeadlineSource = "purpose"
	// LadoApprovalHeadlineDerived is a line made from the tool's kind and
	// target.
	LadoApprovalHeadlineDerived LadoApprovalHeadlineSource = "derived"
	// LadoApprovalHeadlineNone has no headline: the Summary stays as it is.
	LadoApprovalHeadlineNone LadoApprovalHeadlineSource = ""
)

// LadoApprovalToolKind is what an approved tool does.
type LadoApprovalToolKind string

// Tool kinds.
const (
	LadoApprovalToolCommand LadoApprovalToolKind = "command"
	LadoApprovalToolEdit    LadoApprovalToolKind = "edit"
	LadoApprovalToolRead    LadoApprovalToolKind = "read"
	LadoApprovalToolFetch   LadoApprovalToolKind = "fetch"
	LadoApprovalToolMCP     LadoApprovalToolKind = "mcp"
	LadoApprovalToolOther   LadoApprovalToolKind = "other"
)

// Headline limits, in runes.
const (
	// ladoApprovalPurposeMaxRunes caps a purpose line.
	ladoApprovalPurposeMaxRunes = 120
	// ladoApprovalMCPArgMaxRunes caps the argument an MCP target shows.
	ladoApprovalMCPArgMaxRunes = 60
	// ladoApprovalMaxPrograms is how many programs a command target names.
	ladoApprovalMaxPrograms = 3
)

// Codex approval methods the headline reads.
const (
	ladoCodexCommandApproval    = "item/commandExecution/requestApproval"
	ladoCodexFileChangeApproval = "item/fileChange/requestApproval"
)

// LadoApprovalHeadline is the headline of a chat approval.
type LadoApprovalHeadline struct {
	Source  LadoApprovalHeadlineSource `json:"source"`
	Kind    LadoApprovalToolKind       `json:"kind"`
	Target  string                     `json:"target"`
	Purpose string                     `json:"purpose"`
}

// approvalDetail is an approval's Detail read as a JSON object.
type approvalDetail struct {
	detail map[string]any
	input  map[string]any
}

// readApprovalDetail parses detail; anything but a JSON object is empty, and
// so is an input that is not an object (a capped one has no wanted keys).
func readApprovalDetail(detail []byte) approvalDetail {
	var d approvalDetail
	if len(detail) > 0 {
		var parsed any
		if json.Unmarshal(detail, &parsed) == nil {
			d.detail, _ = parsed.(map[string]any)
		}
	}
	if d.detail == nil {
		d.detail = map[string]any{}
	}
	d.input, _ = d.detail["input"].(map[string]any)
	if d.input == nil {
		d.input = map[string]any{}
	}
	return d
}

// text is m[key] when it is a string that is not blank, else "".
func approvalText(m map[string]any, key string) string {
	s, _ := m[key].(string)
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return s
}

// firstApprovalText is the first of keys that approvalText finds in m.
func firstApprovalText(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if s := approvalText(m, key); s != "" {
			return s
		}
	}
	return ""
}

// LadoApprovalHeadlineOf works out the headline of an approval from its
// Summary and Detail.
func LadoApprovalHeadlineOf(summary string, detail []byte) LadoApprovalHeadline {
	d := readApprovalDetail(detail)
	toolName := firstApprovalText(d.detail, "toolName", "providerToolName")
	toolKind := approvalText(d.detail, "toolKind")
	method := approvalText(d.detail, "method")

	h := LadoApprovalHeadline{Kind: LadoApprovalToolOther}
	commandByTool := toolKind == "execute" || toolName == "Bash" || method == ladoCodexCommandApproval
	switch {
	case strings.HasPrefix(toolName, "mcp__"):
		h.Kind = LadoApprovalToolMCP
	case commandByTool || (toolName == "" && toolKind == "" && approvalText(d.detail, "command") != ""):
		h.Kind = LadoApprovalToolCommand
	case toolKind == "edit" || toolKind == "delete" || toolKind == "move" ||
		toolName == "Edit" || toolName == "Write" || toolName == "MultiEdit" || toolName == "NotebookEdit" ||
		method == ladoCodexFileChangeApproval:
		h.Kind = LadoApprovalToolEdit
	case toolKind == "read" || toolKind == "search" || toolName == "Read" || toolName == "Grep" || toolName == "Glob":
		h.Kind = LadoApprovalToolRead
	case toolKind == "fetch" || toolName == "WebFetch" || toolName == "WebSearch":
		h.Kind = LadoApprovalToolFetch
	}

	if reason := approvalText(d.detail, "reason"); reason != "" {
		h.Source, h.Purpose = LadoApprovalHeadlineReason, approvalLine(reason, ladoApprovalPurposeMaxRunes)
	} else if purpose := approvalText(d.input, "description"); purpose != "" {
		h.Source, h.Purpose = LadoApprovalHeadlinePurpose, approvalLine(purpose, ladoApprovalPurposeMaxRunes)
	}

	switch h.Kind {
	case LadoApprovalToolCommand:
		raw := firstApprovalText(d.input, "command")
		if raw == "" {
			raw = approvalText(d.detail, "command")
		}
		if raw == "" && commandByTool {
			raw = summary
		}
		h.Target = commandTarget(raw)
	case LadoApprovalToolEdit, LadoApprovalToolRead:
		h.Target = firstApprovalText(d.input, "file_path", "notebook_path", "path", "pattern")
	case LadoApprovalToolFetch:
		h.Target = urlHost(approvalText(d.input, "url"))
		if h.Target == "" {
			h.Target = approvalText(d.input, "query")
		}
	case LadoApprovalToolMCP:
		h.Target = mcpTarget(toolName, d.input)
	}

	if h.Source == LadoApprovalHeadlineNone && strings.TrimSpace(h.Target) != "" {
		h.Source = LadoApprovalHeadlineDerived
	}
	return h
}

// approvalLine is the first line of s, trimmed and cut to limit runes with "…".
func approvalLine(s string, limit int) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	line = strings.TrimSpace(line)
	if utf8.RuneCountInString(line) > limit {
		line = string([]rune(line)[:limit-1]) + "…"
	}
	return line
}

// commandSeparators split a command into the parts that each run a program.
var commandSeparators = regexp.MustCompile(`\|\||&&|[|;\n]`)

// envAssignment is a leading NAME=value of a command part.
var envAssignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// commandURL is the first http(s) URL of a command, up to a space or quote.
var commandURL = regexp.MustCompile("https?://[^\\s\"'`<>]+")

// commandTarget names the programs of raw, at most ladoApprovalMaxPrograms of
// them with " +N" for the rest, and the host of its first URL.
func commandTarget(raw string) string {
	var programs []string
	seen := map[string]bool{}
	for _, part := range commandSeparators.Split(raw, -1) {
		name := ""
		for _, word := range strings.Fields(part) {
			if word == "sudo" || word == "env" || envAssignment.MatchString(word) {
				continue
			}
			name = path.Base(word)
			break
		}
		if name == "" || name == "." || name == "/" || seen[name] {
			continue
		}
		seen[name] = true
		programs = append(programs, name)
	}
	target := strings.Join(programs[:min(len(programs), ladoApprovalMaxPrograms)], ", ")
	if extra := len(programs) - ladoApprovalMaxPrograms; extra > 0 {
		target += " +" + strconv.Itoa(extra)
	}
	if host := urlHost(commandURL.FindString(raw)); host != "" {
		if target == "" {
			return host
		}
		target += " · " + host
	}
	return target
}

// urlHost is the host name of an http(s) URL in lower case, without a port
// or IPv6 brackets, "" when s is not one. Lower case matches the renderer,
// whose URL parser folds the host's case.
func urlHost(s string) string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// mcpTarget is "<server>/<tool>" of an mcp__<server>__<tool> name, with the
// first query, url, path or text argument after " — ".
func mcpTarget(toolName string, input map[string]any) string {
	rest := strings.TrimPrefix(toolName, "mcp__")
	target := rest
	if server, tool, ok := strings.Cut(rest, "__"); ok {
		target = server + "/" + tool
	}
	if arg := firstApprovalText(input, "query", "url", "path", "text"); arg != "" {
		target += " — " + approvalLine(arg, ladoApprovalMCPArgMaxRunes)
	}
	return target
}

// LadoApprovalHeadlineText is the headline's line in lang: the purpose as the
// worker wrote it, a kind label and the target for a derived one, and "" for
// none. It is in Korean for ko and in English for any other lang.
func LadoApprovalHeadlineText(lang LadoResponseLanguage, h LadoApprovalHeadline) string {
	switch h.Source {
	case LadoApprovalHeadlineReason, LadoApprovalHeadlinePurpose:
		return h.Purpose
	case LadoApprovalHeadlineDerived:
		var ko, en string
		switch h.Kind {
		case LadoApprovalToolCommand:
			ko, en = "명령 실행", "Run"
		case LadoApprovalToolEdit:
			ko, en = "파일 변경", "Edit"
		case LadoApprovalToolRead:
			ko, en = "파일 읽기", "Read"
		case LadoApprovalToolFetch:
			ko, en = "웹 가져오기", "Fetch"
		case LadoApprovalToolMCP:
			ko, en = "MCP 도구", "MCP"
		default:
			return ""
		}
		return ladoNoticeText(lang, ko, en) + ": " + h.Target
	}
	return ""
}

// LadoApprovalOriginal is the original command of an approval as the worker
// asked it: the tool input's command, Codex's raw command, the detail's
// command or else the Summary.
func LadoApprovalOriginal(summary string, detail []byte) string {
	d := readApprovalDetail(detail)
	if s := approvalText(d.input, "command"); s != "" {
		return s
	}
	if s := firstApprovalText(d.detail, "rawCommand", "command"); s != "" {
		return s
	}
	return summary
}

// LadoApprovalQuestion is the Ask list's Question of a chat approval: the
// headline line, a blank line and the original command, or the Summary as
// it is when the approval has no headline.
func LadoApprovalQuestion(lang LadoResponseLanguage, summary string, detail []byte) string {
	text := LadoApprovalHeadlineText(lang, LadoApprovalHeadlineOf(summary, detail))
	if text == "" {
		return summary
	}
	return text + "\n\n" + LadoApprovalOriginal(summary, detail)
}
