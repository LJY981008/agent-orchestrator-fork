package ladosend

import (
	"encoding/json"
	"regexp"
	"strings"
)

const (
	familyChrome = "chrome"
	familyApp    = "app"
)

type element struct {
	role, name, value string
}

type field struct {
	key, name, role, value string
}

type tab struct {
	url, title string
	elements   map[string]element
	fields     []field
	focus      string
}

type pages struct {
	tabs    map[string]*tab
	current map[string]string
}

type stepKind int

const (
	stepOther stepKind = iota
	stepNavigate
	stepInput
	stepClick
	stepKey
	stepFocus
	stepTabNew
	stepTabSelect
	stepGet
)

type step struct {
	kind    stepKind
	family  string
	tab     string
	ref     string
	target  string
	point   string
	value   string
	replace bool
	key     string
	url     string
	get     string
	summary string
	snap    bool
	full    bool
}

func newPages() *pages {
	return &pages{tabs: map[string]*tab{}, current: map[string]string{}}
}

func (p *pages) tabKey(family, id string) string {
	if id != "" {
		return family + ":" + id
	}
	if key, ok := p.current[family]; ok {
		return key
	}
	return family + ":"
}

func (p *pages) tab(key string) *tab {
	t, ok := p.tabs[key]
	if !ok {
		t = &tab{elements: map[string]element{}}
		p.tabs[key] = t
	}
	return t
}

func (p *pages) stepTab(s step) *tab {
	return p.tab(p.tabKey(s.family, s.tab))
}

func (p *pages) setCurrent(family, id string) {
	key := family + ":" + id
	if old := p.tabKey(family, ""); old == family+":" && old != key {
		if t, ok := p.tabs[old]; ok {
			if _, taken := p.tabs[key]; !taken {
				p.tabs[key] = t
			}
			delete(p.tabs, old)
		}
	}
	p.current[family] = key
}

func (t *tab) reset(url string) {
	t.url = url
	t.title = ""
	t.elements = map[string]element{}
	t.fields = nil
	t.focus = ""
}

func (t *tab) input(key, value string, replace bool) {
	for i := range t.fields {
		if t.fields[i].key == key {
			if replace {
				t.fields[i].value = value
			} else {
				t.fields[i].value += value
			}
			return
		}
	}
	f := field{key: key, value: value}
	if el, ok := t.elements[key]; ok {
		f.name, f.role = el.name, el.role
	}
	t.fields = append(t.fields, f)
}

func (t *tab) fieldInfo(f field) (string, string) {
	if f.name != "" || f.role != "" {
		return f.name, f.role
	}
	if el, ok := t.elements[f.key]; ok {
		return el.name, el.role
	}
	if target, ok := strings.CutPrefix(f.key, "act:"); ok {
		return target, ""
	}
	return "", ""
}

func actKey(target string) string {
	return "act:" + target
}

func (t *tab) typed() bool {
	for _, f := range t.fields {
		if strings.TrimSpace(f.value) != "" {
			return true
		}
	}
	return false
}

func (p *pages) apply(s step) {
	t := p.stepTab(s)
	switch s.kind {
	case stepNavigate:
		t.reset(s.url)
	case stepInput:
		key := s.ref
		switch {
		case key != "":
			t.focus = key
		case s.target != "":
			key = actKey(s.target)
			t.focus = key
		default:
			key = t.focus
		}
		t.input(key, s.value, s.replace)
	case stepClick, stepFocus:
		switch {
		case s.ref != "":
			t.focus = s.ref
		case s.target != "":
			t.focus = actKey(s.target)
		case s.point != "":
			t.focus = s.point
		default:
			t.focus = ""
		}
	case stepTabNew:
		nt := p.tab(s.family + ":new")
		nt.reset(s.url)
		p.current[s.family] = s.family + ":new"
	case stepTabSelect:
		p.setCurrent(s.family, s.tab)
	}
}

type finalCheck func(p *pages, s step) bool

func observe(events []toolEvent, isFinal finalCheck) *pages {
	p := newPages()
	for _, e := range events {
		steps, ok := browserSteps(e.name, e.input)
		if !ok {
			continue
		}
		if e.done && stoppedByHook(e.result) {
			continue
		}
		for _, s := range steps {
			final := e.done && isFinal != nil && isFinal(p, s)
			p.apply(s)
			if final {
				t := p.stepTab(s)
				t.fields = nil
				t.focus = ""
			}
		}
		if e.done && len(steps) > 0 {
			p.readResult(steps[0].family, steps, e.result)
		}
	}
	return p
}

func browserSteps(name string, input json.RawMessage) ([]step, bool) {
	if name == "Bash" {
		steps := commandBrowserSteps(commandText(input))
		return steps, len(steps) > 0
	}
	server, tool := splitToolName(name)
	switch {
	case server == "ao" && tool == "browser":
		var in struct {
			Action string   `json:"action"`
			Args   []string `json:"args"`
		}
		if json.Unmarshal(input, &in) != nil {
			return nil, true
		}
		return appSteps(append([]string{in.Action}, in.Args...)), true
	case chromeServer(server):
		return chromeSteps(tool, input), true
	}
	return nil, false
}

func splitToolName(name string) (string, string) {
	rest, ok := strings.CutPrefix(name, "mcp__")
	if !ok {
		return "", name
	}
	server, tool, ok := strings.Cut(rest, "__")
	if !ok {
		return rest, ""
	}
	return server, tool
}

func chromeServer(server string) bool {
	s := strings.ToLower(server)
	return strings.Contains(s, "claude-in-chrome") || strings.Contains(s, "claude_in_chrome")
}

type chromeInput struct {
	Action        string            `json:"action"`
	TabID         json.RawMessage   `json:"tabId"`
	Coordinate    []json.Number     `json:"coordinate"`
	Ref           string            `json:"ref"`
	Text          string            `json:"text"`
	Value         json.RawMessage   `json:"value"`
	URL           string            `json:"url"`
	ActionSummary string            `json:"action_summary"`
	Actions       []chromeBatchItem `json:"actions"`
}

type chromeBatchItem struct {
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

func chromeSteps(tool string, raw json.RawMessage) []step {
	var in chromeInput
	if json.Unmarshal(raw, &in) != nil {
		return nil
	}
	base := step{family: familyChrome, tab: rawID(in.TabID), summary: in.ActionSummary}
	switch tool {
	case "browser_batch":
		var out []step
		for _, item := range in.Actions {
			_, name := splitToolName(item.Name)
			if name == "" {
				name = item.Name
			}
			out = append(out, chromeSteps(name, item.Input)...)
		}
		return out
	case "navigate":
		base.kind, base.url = stepNavigate, in.URL
	case "form_input":
		base.kind, base.ref, base.value, base.replace = stepInput, in.Ref, rawText(in.Value), true
	case "find", "read_page":
		base.snap = true
		base.full = tool == "read_page" && strings.TrimSpace(in.Ref) == ""
	case "tabs_create_mcp":
		base.kind = stepTabNew
	case "computer":
		return chromeComputer(base, in)
	}
	return []step{base}
}

func chromeComputer(base step, in chromeInput) []step {
	point := ""
	if len(in.Coordinate) == 2 {
		point = "@" + in.Coordinate[0].String() + "," + in.Coordinate[1].String()
	}
	switch in.Action {
	case "left_click", "double_click":
		base.kind, base.ref, base.point = stepClick, in.Ref, point
	case "triple_click", "right_click":
		base.kind, base.ref, base.point = stepFocus, in.Ref, point
	case "type":
		base.kind, base.value = stepInput, in.Text
		if strings.Contains(in.Text, "\n") {
			enter := base
			enter.kind, enter.value, enter.key = stepKey, "", "Enter"
			base.value = strings.ReplaceAll(in.Text, "\n", "")
			return []step{base, enter}
		}
	case "key":
		base.kind, base.key = stepKey, in.Text
	}
	return []step{base}
}

func rawID(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return n.String()
	}
	return ""
}

func rawText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return strings.TrimSpace(string(raw))
}

var appValueFlags = map[string]bool{
	"--action": true, "--value": true, "--nth": true, "--expect-url": true, "--expect-text": true,
	"--postcondition-timeout": true, "--steps": true, "--snapshot": true, "--timeout": true,
}

func appSteps(args []string) []step {
	if len(args) == 0 {
		return nil
	}
	action := args[0]
	pos, flags := splitFlags(args[1:])
	arg := func(i int) string {
		if i < len(pos) {
			return pos[i]
		}
		return ""
	}
	s := step{family: familyApp}
	switch action {
	case "batch":
		return appBatch(flags["--steps"])
	case "open", "goto", "navigate":
		s.kind, s.url = stepNavigate, arg(0)
	case "click", "dblclick":
		s.kind, s.ref = stepClick, appRef(arg(0))
	case "focus":
		s.kind, s.ref = stepFocus, appRef(arg(0))
	case "fill", "select":
		s.kind, s.ref, s.value, s.replace = stepInput, appRef(arg(0)), strings.Join(pos[min(1, len(pos)):], " "), true
	case "type":
		s.kind, s.ref, s.value = stepInput, appRef(arg(0)), strings.Join(pos[min(1, len(pos)):], " ")
	case "press":
		s.kind, s.key = stepKey, arg(0)
	case "act":
		s.target, s.summary = strings.Join(pos, " "), strings.Join(pos, " ")
		switch flags["--action"] {
		case "", "click", "dblclick":
			s.kind = stepClick
		case "fill", "type":
			s.kind, s.value, s.replace = stepInput, flags["--value"], flags["--action"] == "fill"
		case "focus":
			s.kind = stepFocus
		}
	case "tab":
		switch arg(0) {
		case "new":
			s.kind, s.url = stepTabNew, arg(1)
		case "select":
			s.kind, s.tab = stepTabSelect, arg(1)
		}
	case "snapshot":
		s.snap = true
		_, delta := flags["--delta"]
		s.full = !delta
	case "get":
		s.kind, s.get = stepGet, arg(0)
	}
	return []step{s}
}

func splitFlags(args []string) ([]string, map[string]string) {
	var pos []string
	flags := map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			pos = append(pos, a)
			continue
		}
		if name, value, ok := strings.Cut(a, "="); ok {
			flags[name] = value
			continue
		}
		if appValueFlags[a] && i+1 < len(args) {
			flags[a] = args[i+1]
			i++
			continue
		}
		flags[a] = ""
	}
	return pos, flags
}

func appRef(ref string) string {
	return strings.TrimPrefix(ref, "@")
}

func appBatch(input string) []step {
	var out []step
	for _, line := range batchLines(input) {
		if len(line) > 2 && line[0] == "ao" && line[1] == "browser" {
			line = line[2:]
		}
		if len(line) > 0 && line[0] != "batch" {
			out = append(out, appSteps(line)...)
		}
	}
	return out
}

func batchLines(input string) [][]string {
	trimmed := strings.TrimSpace(input)
	var lines [][]string
	if strings.HasPrefix(trimmed, "[") {
		var raw []json.RawMessage
		if json.Unmarshal([]byte(trimmed), &raw) != nil {
			return nil
		}
		for _, item := range raw {
			var line string
			if json.Unmarshal(item, &line) == nil {
				lines = append(lines, shellWords(line))
				continue
			}
			var fields []string
			if json.Unmarshal(item, &fields) == nil {
				lines = append(lines, fields)
			}
		}
		return lines
	}
	for line := range strings.SplitSeq(trimmed, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			lines = append(lines, shellWords(line))
		}
	}
	return lines
}

func shellWords(line string) []string {
	var words []string
	var cur strings.Builder
	inWord, escaped := false, false
	var quote rune
	for _, r := range line {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case quote == '\'':
			if r == '\'' {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case quote == '"':
			if r == '"' {
				quote = 0
			} else if r == '\\' {
				escaped = true
			} else {
				cur.WriteRune(r)
			}
		case r == '\\':
			escaped, inWord = true, true
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t' || r == '\r':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words
}

var (
	chromeExecutedRe = regexp.MustCompile(`Executed on tabId: (\d+)`)
	chromeTabRe      = regexp.MustCompile(`tabId (\d+): "(.*)" \("(.*)"\)\s*$`)
	chromeNavRe      = regexp.MustCompile(`^Navigated to (\S+)`)
	chromePageRe     = regexp.MustCompile(`^\s*([A-Za-z][\w-]*)(?: "((?:[^"\\]|\\.)*)")?\s\[(ref_\d+)\](.*)$`)
	chromeFindRe     = regexp.MustCompile(`^\s*(ref_\d+) ([A-Za-z][\w-]*)(?: "((?:[^"\\]|\\.)*)")?(.*)$`)
	chromeValueRe    = regexp.MustCompile(`value="((?:[^"\\]|\\.)*)"`)
	appSnapRe        = regexp.MustCompile(`^\s*- ([a-z][\w-]*)(?: ("(?:[^"\\]|\\.)*"))?(.*?)\[ref=(e\d+)\]`)
	appValueRe       = regexp.MustCompile(`: ("(?:[^"\\]|\\.)*")\s*$`)
	appDeltaRe       = regexp.MustCompile(`^(added|changed|removed) (e\d+)(?: ([a-z][\w-]*) ("(?:[^"\\]|\\.)*"))?\s*$`)
	appActRe         = regexp.MustCompile(`^Element matched; input dispatched: ([a-z][\w-]*) \[ref=(e\d+)\]`)
	appTabsRe        = regexp.MustCompile(`^([* ]) (\S+)\t([^\t]*)\t(\S*)`)
	appTabRe         = regexp.MustCompile(`^Tab (\S+)$`)
)

func (p *pages) readResult(family string, steps []step, result string) {
	if family == familyChrome {
		p.readChrome(steps, result)
		return
	}
	p.readApp(steps, result)
}

func (p *pages) readChrome(steps []step, result string) {
	lines := strings.Split(result, "\n")
	executed := ""
	for _, line := range lines {
		if m := chromeExecutedRe.FindStringSubmatch(line); m != nil {
			executed = m[1]
		}
	}
	if executed == "" {
		executed = steps[len(steps)-1].tab
	}
	if executed != "" {
		if _, ok := p.tabs[familyChrome+":new"]; ok && steps[len(steps)-1].kind == stepTabNew {
			p.tabs[familyChrome+":"+executed] = p.tabs[familyChrome+":new"]
			delete(p.tabs, familyChrome+":new")
		}
		p.current[familyChrome] = familyChrome + ":" + executed
	}
	t := p.tab(p.tabKey(familyChrome, executed))
	if snapFull(steps) {
		t.elements = map[string]element{}
	}
	for _, line := range lines {
		if m := chromeTabRe.FindStringSubmatch(line); m != nil {
			ct := p.tab(familyChrome + ":" + m[1])
			ct.title, ct.url = m[2], m[3]
			continue
		}
		if m := chromeNavRe.FindStringSubmatch(line); m != nil {
			t.url = m[1]
			continue
		}
		if m := chromePageRe.FindStringSubmatch(line); m != nil {
			el := element{role: m[1], name: unquoteName(m[2])}
			if v := chromeValueRe.FindStringSubmatch(m[4]); v != nil {
				el.value = unquoteName(v[1])
			}
			t.elements[m[3]] = el
			continue
		}
		if m := chromeFindRe.FindStringSubmatch(line); m != nil {
			t.elements[m[1]] = element{role: m[2], name: unquoteName(m[3])}
		}
	}
}

func snapFull(steps []step) bool {
	for _, s := range steps {
		if s.full {
			return true
		}
	}
	return false
}

func (p *pages) readApp(steps []step, result string) {
	lines := untrustedFree(result)
	for i, line := range lines {
		if m := appTabRe.FindStringSubmatch(line); m != nil {
			if steps[len(steps)-1].kind == stepTabNew {
				if nt, ok := p.tabs[familyApp+":new"]; ok {
					p.tabs[familyApp+":"+m[1]] = nt
					delete(p.tabs, familyApp+":new")
				}
				p.current[familyApp] = familyApp + ":" + m[1]
			} else {
				p.setCurrent(familyApp, m[1])
			}
			if i+1 < len(lines) && looksURL(lines[i+1]) {
				p.tab(p.tabKey(familyApp, "")).url = strings.TrimSpace(lines[i+1])
			}
		}
	}
	for _, line := range lines {
		if m := appTabsRe.FindStringSubmatch(line); m != nil {
			if m[1] == "*" {
				p.setCurrent(familyApp, m[2])
			}
			at := p.tab(familyApp + ":" + m[2])
			at.title, at.url = m[3], m[4]
		}
	}
	t := p.tab(p.tabKey(familyApp, ""))
	last := steps[len(steps)-1]
	switch {
	case last.kind == stepNavigate && len(steps) == 1:
		for _, line := range lines {
			if looksURL(line) {
				t.url = strings.TrimSpace(line)
			}
		}
	case last.kind == stepGet && len(steps) == 1:
		if value := strings.TrimSpace(strings.Join(lines, " ")); value != "" {
			switch last.get {
			case "title":
				t.title = value
			case "url":
				t.url = value
			}
		}
	}
	if snapFull(steps) || strings.Contains(result, "(full):") {
		t.elements = map[string]element{}
	}
	for i, line := range lines {
		if m := appActRe.FindStringSubmatch(line); m != nil {
			name := ""
			if i+1 < len(lines) {
				name = lines[i+1]
			}
			t.elements[m[2]] = element{role: m[1], name: name}
			if last.target != "" {
				for j := range t.fields {
					if t.fields[j].key == actKey(last.target) {
						t.fields[j] = field{key: m[2], name: name, role: m[1], value: t.fields[j].value}
					}
				}
				if t.focus == actKey(last.target) {
					t.focus = m[2]
				}
			}
			continue
		}
		if m := appDeltaRe.FindStringSubmatch(line); m != nil {
			if m[1] == "removed" {
				delete(t.elements, m[2])
			} else {
				t.elements[m[2]] = element{role: m[3], name: unquoteJSON(m[4])}
			}
			continue
		}
		if m := appSnapRe.FindStringSubmatch(line); m != nil {
			el := element{role: m[1], name: unquoteJSON(m[2])}
			if v := appValueRe.FindStringSubmatch(strings.TrimSpace(m[3])); v != nil {
				el.value = unquoteJSON(v[1])
			}
			t.elements[m[4]] = el
		}
	}
}

func untrustedFree(result string) []string {
	var out []string
	for line := range strings.SplitSeq(result, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "<<<BEGIN UNTRUSTED EXTERNAL CONTENT>>>" || trimmed == "<<<END UNTRUSTED EXTERNAL CONTENT>>>" {
			continue
		}
		out = append(out, strings.TrimRight(line, "\r"))
	}
	return out
}

func looksURL(s string) bool {
	s = strings.TrimSpace(s)
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "file://") || strings.HasPrefix(s, "about:")
}

func unquoteName(s string) string {
	return strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(s)
}

func unquoteJSON(s string) string {
	if s == "" {
		return ""
	}
	var out string
	if json.Unmarshal([]byte(s), &out) == nil {
		return out
	}
	return strings.Trim(s, `"`)
}

var invisibleRunes = strings.NewReplacer(
	"\u200b", "", "\u200c", "", "\u200d", "", "\u200e", "", "\u200f", "",
	"\u202a", "", "\u202b", "", "\u202c", "", "\u202d", "", "\u202e", "",
	"\u2066", "", "\u2067", "", "\u2068", "", "\u2069", "", "\ufeff", "",
	"\u00a0", " ",
)

var (
	shortcutParenRe = regexp.MustCompile(`(?i)[(\[（]\s*(?:ctrl|control|cmd|command|⌘|⌃|⌥|⇧|alt|option|shift|meta|win|enter|return|↵)[^)\]）]*[)\]）]`)
	shortcutTailRe  = regexp.MustCompile(`(?i)\s+(?:(?:ctrl|cmd|⌘|⌃|alt|shift|meta)\s*[+-]?\s*)+(?:enter|return|↵|[a-z0-9])\s*$|[⌘⌃⌥⇧]+\s*[↵⏎a-z0-9]?\s*$`)
	spacesRe        = regexp.MustCompile(`\s+`)
)

func normName(s string) string {
	s = invisibleRunes.Replace(s)
	s = shortcutParenRe.ReplaceAllString(s, " ")
	s = shortcutTailRe.ReplaceAllString(s, "")
	return strings.ToLower(strings.TrimSpace(spacesRe.ReplaceAllString(s, " ")))
}
