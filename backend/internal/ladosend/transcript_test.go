package ladosend

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeLog struct {
	lines []string
	agent string
}

func (l *fakeLog) record(kind string, block map[string]any) {
	rec := map[string]any{
		"type":    kind,
		"message": map[string]any{"role": kind, "content": []any{block}},
	}
	if l.agent != "" {
		rec["isSidechain"] = true
		rec["agentId"] = l.agent
	}
	data, err := json.Marshal(rec)
	if err != nil {
		panic(err)
	}
	l.lines = append(l.lines, string(data))
}

func (l *fakeLog) use(id, name string, input any) {
	l.record("assistant", map[string]any{"type": "tool_use", "id": id, "name": name, "input": input})
}

func (l *fakeLog) result(id, text string) {
	l.record("user", map[string]any{
		"type": "tool_result", "tool_use_id": id,
		"content": []any{map[string]any{"type": "text", "text": text}},
	})
}

func (l *fakeLog) call(id, name string, input any, text string) {
	l.use(id, name, input)
	l.result(id, text)
}

func (l *fakeLog) text() string {
	return strings.Join(l.lines, "\n") + "\n"
}

func (l *fakeLog) write(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte(l.text()), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func (l *fakeLog) pages(t *testing.T) *pages {
	t.Helper()
	return observe(parseToolEvents([]byte(l.text()), l.agent), nil)
}

const (
	chromeTool = "mcp__claude-in-chrome__"
	appBrowser = "mcp__ao__browser"
)

func chromeContext(id, title, url string) string {
	return "\n\nTab Context:\n- Executed on tabId: " + id + "\n- Available tabs:\n  • tabId " + id + `: "` + title + `" ("` + url + `")`
}

func untrusted(text string) string {
	return "<<<BEGIN UNTRUSTED EXTERNAL CONTENT>>>\n" + text + "\n<<<END UNTRUSTED EXTERNAL CONTENT>>>"
}

func fieldValues(t *tab) map[string]string {
	out := map[string]string{}
	for _, f := range t.fields {
		name, _ := t.fieldInfo(f)
		out[name] = f.value
	}
	return out
}

func TestObserveChromeShapes(t *testing.T) {
	var l fakeLog
	ctx := chromeContext("7", "새 메일 - 예시메일", "https://mail.example.com/compose")
	l.call("t1", chromeTool+"navigate", map[string]any{"url": "https://mail.example.com/compose", "tabId": 7},
		"Navigated to https://mail.example.com/compose"+ctx)
	l.call("t2", chromeTool+"read_page", map[string]any{"tabId": 7, "filter": "interactive"},
		"form [ref_1]\n  textbox \"받는 사람\" [ref_3] type=\"text\"\n  textbox \"제목\" [ref_4] value=\"안녕하세요\"\n  textbox \"본문\" [ref_5]\n  button \"보내기 \u202a(Ctrl-Enter)\u202c\" [ref_9] type=\"button\"\n  link \"보낸편지함\" [ref_10] href=\"/sent\"\n  generic [ref_11]\nViewport: 1280x800"+ctx)
	l.call("t3", chromeTool+"form_input", map[string]any{"ref": "ref_3", "value": "buyer@example.com", "tabId": "7"}, "Set value"+ctx)
	l.call("t4", chromeTool+"computer", map[string]any{"action": "left_click", "ref": "ref_5", "tabId": 7}, "Clicked"+ctx)
	l.call("t5", chromeTool+"computer", map[string]any{"action": "type", "text": "주문하신 상품이 발송되었습니다.", "tabId": 7}, "Typed"+ctx)
	l.call("t6", chromeTool+"find", map[string]any{"query": "send", "tabId": 7},
		"2 elements share words with the query\nref_12 button \"답장 보내기\"\nref_13 combobox \"받는 사람 선택\" (hidden)"+ctx)
	l.call("t7", chromeTool+"browser_batch", map[string]any{"actions": []any{
		map[string]any{"name": "computer", "input": map[string]any{"action": "left_click", "coordinate": []int{410, 220}, "tabId": 7}},
		map[string]any{"name": "computer", "input": map[string]any{"action": "type", "text": " 감사합니다.", "tabId": 7}},
	}}, "[computer:left_click] Clicked at (410, 220)\n[computer:type] Typed"+ctx)

	p := l.pages(t)
	tb := p.tabs["chrome:7"]
	if tb == nil {
		t.Fatalf("no chrome tab 7: %v", p.tabs)
	}
	if tb.url != "https://mail.example.com/compose" || tb.title != "새 메일 - 예시메일" {
		t.Fatalf("tab page = %q %q", tb.title, tb.url)
	}
	wantEl := map[string]element{
		"ref_3":  {role: "textbox", name: "받는 사람"},
		"ref_4":  {role: "textbox", name: "제목", value: "안녕하세요"},
		"ref_9":  {role: "button", name: "보내기 \u202a(Ctrl-Enter)\u202c"},
		"ref_10": {role: "link", name: "보낸편지함"},
		"ref_11": {role: "generic"},
		"ref_12": {role: "button", name: "답장 보내기"},
		"ref_13": {role: "combobox", name: "받는 사람 선택"},
	}
	for ref, want := range wantEl {
		if got := tb.elements[ref]; got != want {
			t.Errorf("%s = %+v, want %+v", ref, got, want)
		}
	}
	got := fieldValues(tb)
	want := map[string]string{"받는 사람": "buyer@example.com", "본문": "주문하신 상품이 발송되었습니다.", "": " 감사합니다."}
	if len(got) != len(want) {
		t.Fatalf("fields = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("field %q = %q, want %q", k, got[k], v)
		}
	}
	if tb.focus != "@410,220" {
		t.Errorf("focus = %q", tb.focus)
	}

	l.call("t8", chromeTool+"navigate", map[string]any{"url": "https://shop.example.com/orders/1001", "tabId": 7},
		"Navigated to https://shop.example.com/orders/1001"+chromeContext("7", "주문 1001", "https://shop.example.com/orders/1001"))
	tb = l.pages(t).tabs["chrome:7"]
	if len(tb.fields) != 0 || len(tb.elements) != 0 || tb.title != "주문 1001" {
		t.Fatalf("navigation kept the old page: %+v", tb)
	}
}

func TestObserveChromeTypeNewlineIsEnter(t *testing.T) {
	steps := chromeSteps("computer", json.RawMessage(`{"action":"type","text":"안녕하세요\n","tabId":3}`))
	if len(steps) != 2 || steps[0].kind != stepInput || steps[0].value != "안녕하세요" || steps[1].kind != stepKey || steps[1].key != "Enter" {
		t.Fatalf("steps = %+v", steps)
	}
}

func TestObserveAppShapes(t *testing.T) {
	var l fakeLog
	l.call("a1", appBrowser, map[string]any{"action": "open", "args": []string{"https://mail.example.com/compose"}},
		untrusted("https://mail.example.com/compose"))
	l.call("a2", appBrowser, map[string]any{"action": "tabs"},
		untrusted("* t2\t새 메일 - 예시메일\thttps://mail.example.com/compose\n  t1\t받은편지함\thttps://mail.example.com/inbox"))
	l.call("a3", appBrowser, map[string]any{"action": "snapshot", "args": []string{"--interactive"}},
		untrusted("- form [ref=e1]\n  - textbox \"받는 사람\" [ref=e3]\n  - textbox \"제목\": \"문의 답변\" [ref=e4]\n  - textbox \"본문 \\\"내용\\\"\" [focused] [ref=e5]\n  - button \"Send\" [ref=e9]\n  - button [ref=e10]"))
	l.call("a4", appBrowser, map[string]any{"action": "fill", "args": []string{"e3", "buyer@example.com"}}, "Browser fill completed.")
	l.call("a5", appBrowser, map[string]any{"action": "act", "args": []string{"본문 칸", "--action", "fill", "--value", "곧 보내 드리겠습니다."}},
		"Element matched; input dispatched: textbox [ref=e5]\n"+untrusted("본문 \"내용\""))
	l.call("a6", appBrowser, map[string]any{"action": "batch", "args": []string{"--steps", "ao browser click e4\ntype e4 ' (재문의)'\nfocus e5"}},
		"[1] ok: click e4\n[2] ok: type e4 \" (재문의)\"\n[3] ok: focus e5\nBatch completed: 3/3 steps ok (12 ms).")
	l.call("a7", appBrowser, map[string]any{"action": "snapshot", "args": []string{"--delta"}},
		"Snapshot delta from revision 1 to 2 (apply to the revision 1 tree, or rerun with --delta --full):\n"+untrusted("added e12 button \"예약 보내기\"\nremoved e10"))

	p := l.pages(t)
	tb := p.tabs["app:t2"]
	if tb == nil || p.current[familyApp] != "app:t2" {
		t.Fatalf("current app tab = %q, tabs %v", p.current[familyApp], p.tabs)
	}
	if tb.url != "https://mail.example.com/compose" || tb.title != "새 메일 - 예시메일" {
		t.Fatalf("tab page = %q %q", tb.title, tb.url)
	}
	wantEl := map[string]element{
		"e3":  {role: "textbox", name: "받는 사람"},
		"e4":  {role: "textbox", name: "제목", value: "문의 답변"},
		"e5":  {role: "textbox", name: "본문 \"내용\""},
		"e9":  {role: "button", name: "Send"},
		"e12": {role: "button", name: "예약 보내기"},
	}
	for ref, want := range wantEl {
		if got := tb.elements[ref]; got != want {
			t.Errorf("%s = %+v, want %+v", ref, got, want)
		}
	}
	if _, ok := tb.elements["e10"]; ok {
		t.Errorf("removed e10 is still there")
	}
	got := fieldValues(tb)
	want := map[string]string{"받는 사람": "buyer@example.com", "본문 \"내용\"": "곧 보내 드리겠습니다.", "제목": " (재문의)"}
	if len(got) != len(want) {
		t.Fatalf("fields = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("field %q = %q, want %q", k, got[k], v)
		}
	}
	if tb.focus != "e5" {
		t.Errorf("focus = %q", tb.focus)
	}
}

func TestObserveAppBatchJSON(t *testing.T) {
	steps := appSteps([]string{"batch", "--steps", `["fill e2 'a b'", ["press", "Enter"]]`})
	if len(steps) != 2 || steps[0].kind != stepInput || steps[0].ref != "e2" || steps[0].value != "a b" || steps[1].key != "Enter" {
		t.Fatalf("steps = %+v", steps)
	}
}

func TestObserveSkipsCallsStoppedByHook(t *testing.T) {
	var l fakeLog
	ctx := chromeContext("4", "새 메일", "https://mail.example.com/compose")
	l.call("t1", chromeTool+"form_input", map[string]any{"ref": "ref_2", "value": "본문", "tabId": 4}, "Set"+ctx)
	l.call("t2", chromeTool+"computer", map[string]any{"action": "left_click", "ref": "ref_9", "tabId": 4},
		"PreToolUse:mcp__claude-in-chrome__computer hook error: "+DenyPrefix+" 허락을 기다립니다.")
	l.call("t3", chromeTool+"computer", map[string]any{"action": "left_click", "ref": "ref_9", "tabId": 4}, "Clicked"+ctx)
	clearsOn := func(_ *pages, s step) bool { return s.kind == stepClick && s.ref == "ref_9" }

	events := parseToolEvents([]byte(l.text()), "")
	if tb := observe(events[:2], clearsOn).tabs["chrome:4"]; len(tb.fields) != 1 {
		t.Fatalf("a denied click cleared the inputs: %+v", tb.fields)
	}
	if tb := observe(events, clearsOn).tabs["chrome:4"]; len(tb.fields) != 0 {
		t.Fatalf("a final that ran kept the inputs: %+v", tb.fields)
	}
}

func TestParseToolEventsSubagent(t *testing.T) {
	main := fakeLog{}
	main.call("m1", "Read", map[string]any{"file_path": "/tmp/a"}, "main")
	sub := fakeLog{agent: "a1b2"}
	sub.call("s1", "Read", map[string]any{"file_path": "/tmp/b"}, "sub")
	other := fakeLog{agent: "c3d4"}
	other.call("o1", "Read", map[string]any{"file_path": "/tmp/c"}, "other")
	data := []byte(main.text() + sub.text() + other.text())

	if got := parseToolEvents(data, ""); len(got) != 1 || got[0].id != "m1" || got[0].result != "main" {
		t.Fatalf("main events = %+v", got)
	}
	if got := parseToolEvents([]byte(sub.text()+other.text()), "a1b2"); len(got) != 1 || got[0].id != "s1" {
		t.Fatalf("subagent events = %+v", got)
	}
	if got := parseToolEvents([]byte(main.text()), "a1b2"); len(got) != 1 || got[0].id != "m1" {
		t.Fatalf("subagent events without agentId = %+v", got)
	}
}

func TestReadTailKeepsWholeLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.jsonl")
	body := strings.Repeat("x", 100) + "\n" + "second\nthird\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := readTail(context.Background(), path, 16)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "second\nthird\n" {
		t.Fatalf("tail = %q", data)
	}
	if transcriptTailBytes != 8<<20 {
		t.Fatalf("tail limit = %d", transcriptTailBytes)
	}
}

func TestLoadToolEventsWaitsForPreviousResult(t *testing.T) {
	var l fakeLog
	l.use("t1", chromeTool+"form_input", map[string]any{"ref": "ref_2", "value": "안녕", "tabId": 4})
	l.use("t2", chromeTool+"computer", map[string]any{"action": "key", "text": "Return", "tabId": 4})
	path := l.write(t)
	go func() {
		time.Sleep(150 * time.Millisecond)
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		late := fakeLog{}
		late.result("t1", "Set")
		_, _ = f.WriteString(late.text())
		_ = f.Close()
	}()
	call := Call{ToolName: chromeTool + "computer", TranscriptPath: path, ToolUseID: "t2"}
	start := time.Now()
	events, err := loadToolEvents(context.Background(), call)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || !events[0].done || events[0].result != "Set" {
		t.Fatalf("events = %+v", events)
	}
	if time.Since(start) > resultWait {
		t.Fatalf("waited %v", time.Since(start))
	}
}

func TestLoadToolEventsGivesUpAfterWait(t *testing.T) {
	var l fakeLog
	l.use("t1", chromeTool+"form_input", map[string]any{"ref": "ref_2", "value": "안녕"})
	call := Call{ToolName: chromeTool + "computer", TranscriptPath: l.write(t), ToolInput: json.RawMessage(`{"action":"key","text":"Return"}`)}
	start := time.Now()
	events, err := loadToolEvents(context.Background(), call)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].done {
		t.Fatalf("events = %+v", events)
	}
	if waited := time.Since(start); waited < resultWait || waited > resultWait+500*time.Millisecond {
		t.Fatalf("waited %v", waited)
	}
}

func TestLoadToolEventsDropsCurrentCallWithoutID(t *testing.T) {
	var l fakeLog
	l.call("t1", chromeTool+"form_input", map[string]any{"ref": "ref_2", "value": "안녕"}, "Set")
	l.use("t2", chromeTool+"computer", map[string]any{"action": "key", "text": "Return"})
	call := Call{ToolName: chromeTool + "computer", TranscriptPath: l.write(t), ToolInput: json.RawMessage(`{"text": "Return", "action": "key"}`)}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	events, err := loadToolEvents(ctx, call)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].id != "t1" {
		t.Fatalf("events = %+v", events)
	}
}

func TestLoadToolEventsStopsAtDeadline(t *testing.T) {
	var l fakeLog
	l.use("t1", chromeTool+"form_input", map[string]any{"ref": "ref_2", "value": "안녕"})
	call := Call{ToolName: chromeTool + "computer", TranscriptPath: l.write(t), ToolUseID: "t9"}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := loadToolEvents(ctx, call)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 400*time.Millisecond {
		t.Fatalf("ran past the deadline: %v", time.Since(start))
	}
}

func TestLoadToolEventsMissingTranscript(t *testing.T) {
	for _, path := range []string{"", filepath.Join(t.TempDir(), "missing.jsonl")} {
		if _, err := loadToolEvents(context.Background(), Call{TranscriptPath: path}); err == nil {
			t.Errorf("path %q: no error", path)
		}
	}
}

func TestNormName(t *testing.T) {
	cases := map[string]string{
		"보내기 \u202a(Ctrl-Enter)\u202c": "보내기",
		"Send \u200e(⌘Enter)":          "send",
		"Send ⌘↵":                      "send",
		"  답장\u00a0 보내기 ":              "답장 보내기",
		"Send message (Ctrl+Enter)":    "send message",
		"Issue refund":                 "issue refund",
		"\ufeff환불하기":                   "환불하기",
	}
	for in, want := range cases {
		if got := normName(in); got != want {
			t.Errorf("normName(%q) = %q, want %q", in, got, want)
		}
	}
}
