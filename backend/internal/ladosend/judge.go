package ladosend

import (
	"context"
	"net"
	"net/url"
	"sort"
	"strings"
	"unicode/utf8"
)

// Judge sorts one tool call into pass, reread or final. It returns an error
// only when ctx is done or when it could not read the transcript it needs to
// judge a browser click or Enter.
func Judge(ctx context.Context, call Call) (Verdict, error) {
	v, err := judge(ctx, call)
	for i := range v.Actions {
		a := &v.Actions[i]
		a.Place, a.Page, a.To, a.Summary = clipField(a.Place), clipField(a.Page), clipField(a.To), clipField(a.Summary)
	}
	return v, err
}

// maxFieldBytes matches the daemon's limit on place, page, to and summary.
const maxFieldBytes = 4 << 10

// clipField ends a cut field with "…" so its cut tail never reads as a whole
// recipient token.
func clipField(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	if len(s) <= maxFieldBytes {
		return s
	}
	i := maxFieldBytes - len("…")
	for !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i] + "…"
}

func judge(ctx context.Context, call Call) (Verdict, error) {
	if err := ctx.Err(); err != nil {
		return Verdict{}, err
	}
	if call.ToolName == "Bash" {
		return judgeCommand(ctx, call)
	}
	if steps, ok := browserSteps(call.ToolName, call.ToolInput); ok {
		return judgeBrowser(ctx, call, steps)
	}
	return judgeTool(call), nil
}

type decision struct {
	outcome string
	reason  string
	action  *Action
}

func judgeBrowser(ctx context.Context, call Call, steps []step) (Verdict, error) {
	if !needsPage(steps) {
		return Verdict{Outcome: OutcomePass}, nil
	}
	events, err := loadToolEvents(ctx, call)
	if err != nil {
		return Verdict{}, err
	}
	p := observe(events, func(p *pages, s step) bool { return classify(p, s).outcome == OutcomeFinal })
	decisions := make([]decision, 0, len(steps))
	for _, s := range steps {
		d := classify(p, s)
		p.apply(s)
		if d.outcome == OutcomeFinal {
			t := p.stepTab(s)
			t.fields, t.focus = nil, ""
		}
		decisions = append(decisions, d)
	}
	return combine(decisions), nil
}

func needsPage(steps []step) bool {
	for _, s := range steps {
		if s.kind == stepClick || s.kind == stepKey && pressesEnter(s.key) {
			return true
		}
	}
	return false
}

func combine(decisions []decision) Verdict {
	v := Verdict{Outcome: OutcomePass}
	for _, d := range decisions {
		if d.outcome == OutcomeReread {
			return Verdict{Outcome: OutcomeReread, Reason: d.reason}
		}
		if d.outcome == OutcomeFinal {
			if v.Outcome != OutcomeFinal {
				v.Outcome, v.Reason = OutcomeFinal, d.reason
			}
			v.Actions = append(v.Actions, *d.action)
		}
	}
	return v
}

func classify(p *pages, s step) decision {
	pass := decision{outcome: OutcomePass}
	t := p.stepTab(s)
	if loopbackURL(t.url) {
		return pass
	}
	switch s.kind {
	case stepClick:
		return classifyClick(t, s)
	case stepKey:
		return classifyKey(t, s)
	}
	return pass
}

func classifyClick(t *tab, s step) decision {
	if s.ref != "" {
		if el, ok := t.elements[s.ref]; ok {
			return classifyElement(t, s, el.role, el.name)
		}
		return unknownTarget(t, s, "번호 "+s.ref+" 의 요소 이름을 대화 기록에서 찾지 못했습니다")
	}
	if s.target != "" {
		return classifyElement(t, s, "", actName(s.target))
	}
	return unknownTarget(t, s, "좌표 클릭은 무엇을 누르는지 알 수 없습니다")
}

func classifyElement(t *tab, s step, role, rawName string) decision {
	pass := decision{outcome: OutcomePass}
	name := normName(rawName)
	if passRoles[role] || excludedName(name) {
		return pass
	}
	switch {
	case name == "":
		if t.typed() || composeScreen(t) || refundScreen(t) {
			return finalDecision(t, s, refundScreen(t), "이름 없는 버튼")
		}
	case definiteName(name):
		return finalDecision(t, s, refundName(name) || refundScreen(t) && !sendName(name), "'"+rawName+"' 버튼")
	case ambiguousName(name):
		if hasRecipientOrMessage(t) || refundScreen(t) {
			return finalDecision(t, s, refundScreen(t) && !hasRecipientOrMessage(t), "'"+rawName+"' 버튼")
		}
	}
	return pass
}

func classifyKey(t *tab, s step) decision {
	pass := decision{outcome: OutcomePass}
	if !pressesEnter(s.key) {
		return pass
	}
	name, role, known := focusInfo(t)
	if !known {
		return unknownTarget(t, s, "Enter 를 누를 칸을 알 수 없습니다")
	}
	switch {
	case searchField(name, role):
		return pass
	case messageField(name, role):
		return finalDecision(t, s, false, "'"+name+"' 칸의 Enter")
	case pressesModEnter(s.key) && composeScreen(t):
		return finalDecision(t, s, false, "작성 화면의 Ctrl+Enter")
	}
	return pass
}

func unknownTarget(t *tab, s step, why string) decision {
	if t.typed() || composeScreen(t) || refundScreen(t) || summarySends(s.summary) {
		return decision{outcome: OutcomeReread, reason: DenyPrefix + " " + why + ". 이 화면은 메시지를 보내거나 환불하는 화면일 수 있어 그대로 실행할 수 없습니다. " +
			"Chrome 은 read_page 나 find, 앱 안 브라우저는 snapshot 으로 요소를 다시 읽고 ref 번호로 다시 해 주세요."}
	}
	return decision{outcome: OutcomePass}
}

func finalDecision(t *tab, s step, refund bool, what string) decision {
	a := browserAction(t, s, refund)
	verb := "메시지를 보내는"
	if refund {
		verb = "환불하는"
	}
	particle := "는"
	if strings.HasSuffix(what, "버튼") {
		particle = "은"
	}
	return decision{
		outcome: OutcomeFinal,
		reason:  DenyPrefix + " " + what + particle + " " + verb + " 마지막 동작이라 개발자의 허락이 필요합니다.",
		action:  &a,
	}
}

func browserAction(t *tab, s step, refund bool) Action {
	a := Action{Kind: KindMessage, Via: ViaBrowser, Place: "unknown", Summary: s.summary}
	if refund {
		a.Kind = KindRefund
	}
	u, _ := url.Parse(t.url)
	if u != nil && u.Hostname() != "" {
		a.Place = strings.ToLower(u.Hostname())
	}
	path := ""
	if u != nil {
		path = u.EscapedPath()
	}
	a.Page = strings.TrimSpace(t.title + " " + t.url)
	var to, lines []string
	for _, f := range t.fields {
		name, role := t.fieldInfo(f)
		if strings.TrimSpace(f.value) == "" {
			continue
		}
		if recipientField(normName(name), role) {
			to = append(to, strings.TrimSpace(f.value))
		}
		lines = append(lines, fieldLabel(name)+": "+f.value)
	}
	if len(lines) == 0 {
		lines, to = presetValues(t)
	}
	if refund {
		lines = append(lines, "화면: "+t.title, "경로: "+path)
	}
	a.Content = strings.Join(lines, "\n")
	if len(to) > 0 {
		a.To, a.ToKnown = strings.Join(to, ", "), true
	} else {
		a.To = strings.TrimSpace(t.title + " " + path)
	}
	return a
}

func presetValues(t *tab) ([]string, []string) {
	refs := make([]string, 0, len(t.elements))
	for ref, el := range t.elements {
		if el.value != "" && textRoles[el.role] {
			refs = append(refs, ref)
		}
	}
	sort.Strings(refs)
	lines := make([]string, 0, len(refs))
	var to []string
	for _, ref := range refs {
		el := t.elements[ref]
		if recipientField(normName(el.name), el.role) {
			to = append(to, el.value)
		}
		lines = append(lines, fieldLabel(el.name)+": "+el.value)
	}
	return lines, to
}

func fieldLabel(name string) string {
	if name = strings.TrimSpace(invisibleRunes.Replace(name)); name != "" {
		return name
	}
	return "입력칸"
}

func focusInfo(t *tab) (string, string, bool) {
	if t.focus == "" || strings.HasPrefix(t.focus, "@") {
		return "", "", false
	}
	if el, ok := t.elements[t.focus]; ok {
		return normName(el.name), el.role, true
	}
	if target, ok := strings.CutPrefix(t.focus, "act:"); ok {
		return normName(target), "", true
	}
	return "", "", false
}

var passRoles = map[string]bool{
	"link": true, "menuitem": true, "menuitemcheckbox": true, "menuitemradio": true, "option": true,
	"tab": true, "treeitem": true, "textbox": true, "searchbox": true, "combobox": true, "checkbox": true,
	"radio": true, "switch": true, "slider": true, "spinbutton": true, "listbox": true, "heading": true,
}

var textRoles = map[string]bool{"textbox": true, "generic": true, "": true, "combobox": true}

var (
	excludedWords = []string{"옵션", "더보기", "내역", "보낸편지함", "보낸 편지함", "정책"}
	excludedEn    = []string{"history", "details", "detail", "policy", "options", "option"}
	ambiguousSet  = map[string]bool{"전송": true, "전송하기": true, "확인": true, "제출": true, "제출하기": true, "ok": true, "confirm": true, "submit": true}
)

func words(name string) []string {
	return strings.FieldsFunc(name, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r <= 0x7f
	})
}

func hasWord(name string, set ...string) bool {
	for _, w := range words(name) {
		for _, s := range set {
			if w == s {
				return true
			}
		}
	}
	return false
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func excludedName(name string) bool {
	return containsAny(name, excludedWords...) || hasWord(name, excludedEn...)
}

func sendName(name string) bool {
	return containsAny(name, "보내기", "발송") || hasWord(name, "send")
}

func refundName(name string) bool {
	return strings.Contains(name, "환불") || hasWord(name, "refund", "refunds")
}

func definiteName(name string) bool {
	return sendName(name) || refundName(name)
}

func ambiguousName(name string) bool {
	return ambiguousSet[name] || strings.Contains(name, "전송")
}

func actName(target string) string {
	name := normName(target)
	for _, cut := range []string{" 버튼", "버튼", " button"} {
		name = strings.TrimSuffix(name, cut)
	}
	for _, cut := range []string{"click ", "the "} {
		name = strings.TrimPrefix(name, cut)
	}
	return strings.TrimSpace(name)
}

func recipientField(name, role string) bool {
	if !textRoles[role] {
		return false
	}
	return containsAny(name, "받는 사람", "받는사람", "받는 분", "수신자", "수신인", "recipient") ||
		name == "to" || strings.HasPrefix(name, "to ") || strings.HasPrefix(name, "to:")
}

func searchField(name, role string) bool {
	return role == "searchbox" || containsAny(name, "검색", "search", "찾기", "find", "query", "filter", "필터", "조회")
}

func messageField(name, role string) bool {
	if !textRoles[role] || searchField(name, role) {
		return false
	}
	return containsAny(name, "메시지", "메세지", "본문", "내용", "답장", "message", "body", "reply", "채팅", "chat")
}

func hasRecipientOrMessage(t *tab) bool {
	for _, el := range t.elements {
		n := normName(el.name)
		if recipientField(n, el.role) || messageField(n, el.role) {
			return true
		}
	}
	for _, f := range t.fields {
		name, role := t.fieldInfo(f)
		n := normName(name)
		if recipientField(n, role) || messageField(n, role) {
			return true
		}
	}
	return false
}

func composeScreen(t *tab) bool {
	if hasRecipientOrMessage(t) {
		return true
	}
	page := strings.ToLower(t.title + " " + t.url)
	return containsAny(page, "compose", "메일 쓰기", "메일쓰기", "새 메시지", "새 메일", "new message", "답장 쓰기", "메시지 보내기", "reply")
}

func refundScreen(t *tab) bool {
	page := strings.ToLower(t.title + " " + t.url)
	return strings.Contains(page, "환불") || strings.Contains(page, "refund")
}

func summarySends(summary string) bool {
	s := strings.ToLower(summary)
	return containsAny(s, "보내", "전송", "발송", "환불", "답장", "send", "refund", "reply", "submit", "제출")
}

func keyParts(key string) [][]string {
	var out [][]string
	for combo := range strings.FieldsSeq(strings.ToLower(key)) {
		out = append(out, strings.Split(combo, "+"))
	}
	return out
}

func pressesEnter(key string) bool {
	for _, parts := range keyParts(key) {
		switch parts[len(parts)-1] {
		case "enter", "return", "kp_enter", "numpadenter":
			return true
		}
	}
	return false
}

func pressesModEnter(key string) bool {
	for _, parts := range keyParts(key) {
		if len(parts) < 2 || !pressesEnter(parts[len(parts)-1]) {
			continue
		}
		for _, m := range parts[:len(parts)-1] {
			switch m {
			case "ctrl", "control", "cmd", "command", "meta", "super":
				return true
			}
		}
	}
	return false
}

func loopbackURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return loopbackHost(u.Hostname())
}

func loopbackHost(host string) bool {
	host = strings.ToLower(strings.Trim(host, "[]"))
	if host == "" {
		return false
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}
