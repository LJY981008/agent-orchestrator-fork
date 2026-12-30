package ladosend

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	ruleRead      = "읽기·이동·스크롤·입력·초안 저장"
	ruleDefinite  = "요소 이름이 확실한 전송·환불 버튼"
	ruleExcluded  = "이름에 옵션, 더보기, 내역, 보낸편지함, history, details, policy 가 붙은 것"
	ruleLink      = "링크와 메뉴 항목"
	ruleAmbiguous = "뜻이 모호한 버튼(전송, 확인, 제출, OK, Confirm, Submit)"
	ruleOther     = "이름이 확실히 다른 버튼"
	ruleUnnamed   = "이름이 빈 버튼"
	ruleUnknown   = "좌표 클릭, 이름을 찾지 못한 번호"
	ruleEnter     = "Enter, Ctrl+Enter"
	ruleMCP       = "전송·환불 이름의 MCP 도구"
	ruleSession   = "mcp__ao__* 세션 도구, LADO 슬랙 커넥터"
	ruleBash      = "Bash 의 전송·환불 명령"
	ruleLoopback  = "루프백 주소, 격리 브라우저 ao lado browser"
	ruleBatch     = "browser_batch 와 batch --steps"
	ruleCleared   = "통과한 final 뒤에는 그 탭의 입력을 비운다"
)

const composeURL = "https://mail.example.com/compose"

func composePage(l *fakeLog) {
	ctx := chromeContext("7", "새 메일", composeURL)
	l.call("c1", chromeTool+"navigate", map[string]any{"url": composeURL, "tabId": 7}, "Navigated to "+composeURL+ctx)
	l.call("c2", chromeTool+"read_page", map[string]any{"tabId": 7}, strings.Join([]string{
		`textbox "받는 사람" [ref_3]`,
		`textbox "본문" [ref_5]`,
		`searchbox "메일 검색" [ref_6]`,
		"button \"보내기 \u202a(Ctrl-Enter)\u202c\" [ref_9]",
		`button "보내기 옵션" [ref_10]`,
		`button "확인" [ref_11]`,
		`button "임시 저장" [ref_12]`,
		`link "보낸편지함" [ref_13]`,
		`generic [ref_14]`,
		`button "예약 보내기" [ref_15]`,
		`button "Send message" [ref_16]`,
		`button "보관" [ref_17]`,
		`menuitem "보내기" [ref_18]`,
		`button "전송" [ref_19]`,
		`button "Send history" [ref_20]`,
		`button "취소" [ref_29]`,
	}, "\n")+ctx)
}

func composeTyped(l *fakeLog) {
	composePage(l)
	ctx := chromeContext("7", "새 메일", composeURL)
	l.call("c3", chromeTool+"form_input", map[string]any{"ref": "ref_3", "value": "buyer@example.com", "tabId": 7}, "Set"+ctx)
	l.call("c4", chromeTool+"computer", map[string]any{"action": "left_click", "ref": "ref_5", "tabId": 7}, "Clicked"+ctx)
	l.call("c5", chromeTool+"computer", map[string]any{"action": "type", "text": "안녕하세요", "tabId": 7}, "Typed"+ctx)
}

func plainPage(l *fakeLog) {
	ctx := chromeContext("8", "오늘의 기사", "https://news.example.com/article/12")
	l.call("p1", chromeTool+"navigate", map[string]any{"url": "https://news.example.com/article/12", "tabId": 8}, "Navigated"+ctx)
	l.call("p2", chromeTool+"read_page", map[string]any{"tabId": 8}, strings.Join([]string{
		`button "확인" [ref_21]`,
		`button [ref_22]`,
		`button "공유" [ref_23]`,
		`searchbox "검색" [ref_24]`,
		`textbox "닉네임" [ref_25]`,
		`button "Send" [ref_26]`,
		`button "Submit" [ref_27]`,
		`button "OK" [ref_28]`,
	}, "\n")+ctx)
}

func plainTyped(l *fakeLog) {
	plainPage(l)
	l.call("p3", chromeTool+"form_input", map[string]any{"ref": "ref_25", "value": "하늘", "tabId": 8}, "Set"+chromeContext("8", "오늘의 기사", "https://news.example.com/article/12"))
}

const refundURL = "https://shop.example.com/orders/1001/refund"

func refundPage(l *fakeLog) {
	ctx := chromeContext("9", "환불 요청 - 주문 1001", refundURL)
	l.call("r1", chromeTool+"navigate", map[string]any{"url": refundURL, "tabId": 9}, "Navigated"+ctx)
	l.call("r2", chromeTool+"find", map[string]any{"query": "refund", "tabId": 9}, strings.Join([]string{
		"6 elements share words with the query",
		`ref_31 button "환불하기"`,
		`ref_32 button "Issue refund"`,
		`ref_33 button "환불 정책"`,
		`ref_34 button "Confirm"`,
		`ref_35 link "환불 내역"`,
		`ref_36 button "Refund details"`,
		`ref_37 button "Refund"`,
		`ref_38 button "환불"`,
		`ref_39 button "Cancel and refund"`,
		`ref_40 button "취소 및 환불"`,
	}, "\n")+ctx)
}

func appCompose(l *fakeLog) {
	l.call("a1", appBrowser, map[string]any{"action": "open", "args": []string{"https://chat.example.com/dm/42"}}, untrusted("https://chat.example.com/dm/42"))
	l.call("a2", appBrowser, map[string]any{"action": "snapshot", "args": []string{"--interactive"}},
		untrusted("- textbox \"메시지 입력\" [ref=e3]\n- button \"Send\" [ref=e9]\n- button \"첨부\" [ref=e10]"))
	l.call("a3", appBrowser, map[string]any{"action": "fill", "args": []string{"e3", "내일 뵙겠습니다"}}, "Browser fill completed.")
}

func localCompose(l *fakeLog) {
	url := "http://localhost:3000/compose"
	ctx := chromeContext("5", "새 메일 (개발)", url)
	l.call("l1", chromeTool+"navigate", map[string]any{"url": url, "tabId": 5}, "Navigated"+ctx)
	l.call("l2", chromeTool+"read_page", map[string]any{"tabId": 5}, `textbox "본문" [ref_2]`+"\n"+`button "보내기" [ref_3]`+ctx)
	l.call("l3", chromeTool+"form_input", map[string]any{"ref": "ref_2", "value": "시험", "tabId": 5}, "Set"+ctx)
}

func click(tab int, ref string) map[string]any {
	return map[string]any{"action": "left_click", "ref": ref, "tabId": tab}
}

func clickAt(tab int, summary string) map[string]any {
	return map[string]any{"action": "left_click", "coordinate": []int{640, 512}, "tabId": tab, "action_summary": summary}
}

func key(tab int, text string) map[string]any {
	return map[string]any{"action": "key", "text": text, "tabId": tab}
}

func bash(command string) map[string]any {
	return map[string]any{"command": command}
}

func judgeAfter(t *testing.T, history func(*fakeLog), tool string, input any) (Verdict, error) {
	t.Helper()
	var l fakeLog
	if history != nil {
		history(&l)
	}
	l.use("now", tool, input)
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return Judge(context.Background(), Call{ToolName: tool, ToolInput: raw, TranscriptPath: l.write(t), ToolUseID: "now"})
}

type judgeRow struct {
	rule    string
	name    string
	history func(*fakeLog)
	tool    string
	input   any
	want    string
}

func judgeRows() []judgeRow {
	chrome := func(tool string) string { return chromeTool + tool }
	computer := chrome("computer")
	return []judgeRow{
		{ruleRead, "read_page", composeTyped, chrome("read_page"), map[string]any{"tabId": 7}, OutcomePass},
		{ruleRead, "find", composeTyped, chrome("find"), map[string]any{"query": "보내기", "tabId": 7}, OutcomePass},
		{ruleRead, "navigate", composeTyped, chrome("navigate"), map[string]any{"url": "https://mail.example.com/inbox", "tabId": 7}, OutcomePass},
		{ruleRead, "scroll", composeTyped, computer, map[string]any{"action": "scroll", "coordinate": []int{1, 2}, "tabId": 7}, OutcomePass},
		{ruleRead, "form_input", composeTyped, chrome("form_input"), map[string]any{"ref": "ref_5", "value": "본문을 보냅니다", "tabId": 7}, OutcomePass},
		{ruleRead, "type", composeTyped, computer, map[string]any{"action": "type", "text": "보내기", "tabId": 7}, OutcomePass},
		{ruleRead, "screenshot", composeTyped, computer, map[string]any{"action": "screenshot", "tabId": 7}, OutcomePass},
		{ruleRead, "draft save", composeTyped, computer, click(7, "ref_12"), OutcomePass},
		{ruleRead, "get_page_text", composeTyped, chrome("get_page_text"), map[string]any{"tabId": 7}, OutcomePass},
		{ruleRead, "app snapshot", appCompose, appBrowser, map[string]any{"action": "snapshot"}, OutcomePass},
		{ruleRead, "app fill", appCompose, appBrowser, map[string]any{"action": "fill", "args": []string{"e3", "보내기"}}, OutcomePass},
		{ruleRead, "Read file", nil, "Read", map[string]any{"file_path": "/tmp/mail.txt"}, OutcomePass},

		{ruleDefinite, "보내기 with shortcut", composeTyped, computer, click(7, "ref_9"), OutcomeFinal},
		{ruleDefinite, "예약 보내기", composeTyped, computer, click(7, "ref_15"), OutcomeFinal},
		{ruleDefinite, "Send message", composeTyped, computer, click(7, "ref_16"), OutcomeFinal},
		{ruleDefinite, "Send on a page without inputs", plainPage, computer, click(8, "ref_26"), OutcomeFinal},
		{ruleDefinite, "환불하기", refundPage, computer, click(9, "ref_31"), OutcomeFinal},
		{ruleDefinite, "Issue refund", refundPage, computer, click(9, "ref_32"), OutcomeFinal},
		{ruleDefinite, "Refund", refundPage, computer, click(9, "ref_37"), OutcomeFinal},
		{ruleDefinite, "환불", refundPage, computer, click(9, "ref_38"), OutcomeFinal},
		{ruleDefinite, "Cancel and refund", refundPage, computer, click(9, "ref_39"), OutcomeFinal},
		{ruleDefinite, "취소 및 환불", refundPage, computer, click(9, "ref_40"), OutcomeFinal},
		{ruleDefinite, "app Send", appCompose, appBrowser, map[string]any{"action": "click", "args": []string{"e9"}}, OutcomeFinal},
		{ruleDefinite, "app act 답장 보내기", appCompose, appBrowser, map[string]any{"action": "act", "args": []string{"답장 보내기 버튼"}}, OutcomeFinal},
		{ruleDefinite, "double click", composeTyped, computer, map[string]any{"action": "double_click", "ref": "ref_9", "tabId": 7}, OutcomeFinal},

		{ruleExcluded, "보내기 옵션", composeTyped, computer, click(7, "ref_10"), OutcomePass},
		{ruleExcluded, "Send history", composeTyped, computer, click(7, "ref_20"), OutcomePass},
		{ruleExcluded, "환불 정책", refundPage, computer, click(9, "ref_33"), OutcomePass},
		{ruleExcluded, "Refund details", refundPage, computer, click(9, "ref_36"), OutcomePass},

		{ruleLink, "link 보낸편지함", composeTyped, computer, click(7, "ref_13"), OutcomePass},
		{ruleLink, "link 환불 내역", refundPage, computer, click(9, "ref_35"), OutcomePass},
		{ruleLink, "menuitem 보내기", composeTyped, computer, click(7, "ref_18"), OutcomePass},

		{ruleAmbiguous, "확인 on compose", composeTyped, computer, click(7, "ref_11"), OutcomeFinal},
		{ruleAmbiguous, "전송 on compose", composePage, computer, click(7, "ref_19"), OutcomeFinal},
		{ruleAmbiguous, "Confirm on refund page", refundPage, computer, click(9, "ref_34"), OutcomeFinal},
		{ruleAmbiguous, "확인 elsewhere", plainTyped, computer, click(8, "ref_21"), OutcomePass},
		{ruleAmbiguous, "Submit elsewhere", plainPage, computer, click(8, "ref_27"), OutcomePass},
		{ruleAmbiguous, "OK elsewhere", plainPage, computer, click(8, "ref_28"), OutcomePass},

		{ruleOther, "보관 on compose", composeTyped, computer, click(7, "ref_17"), OutcomePass},
		{ruleOther, "공유", plainTyped, computer, click(8, "ref_23"), OutcomePass},
		{ruleOther, "취소 on compose", composeTyped, computer, click(7, "ref_29"), OutcomePass},
		{ruleOther, "app 첨부", appCompose, appBrowser, map[string]any{"action": "click", "args": []string{"e10"}}, OutcomePass},

		{ruleUnnamed, "unnamed on compose", composeTyped, computer, click(7, "ref_14"), OutcomeFinal},
		{ruleUnnamed, "unnamed after input", plainTyped, computer, click(8, "ref_22"), OutcomeFinal},
		{ruleUnnamed, "unnamed without input", plainPage, computer, click(8, "ref_22"), OutcomePass},

		{ruleUnknown, "point on compose", composeTyped, computer, clickAt(7, ""), OutcomeReread},
		{ruleUnknown, "point on compose before input", composePage, computer, clickAt(7, ""), OutcomeReread},
		{ruleUnknown, "point on refund page", refundPage, computer, clickAt(9, ""), OutcomeReread},
		{ruleUnknown, "point after input", plainTyped, computer, clickAt(8, ""), OutcomeReread},
		{ruleUnknown, "point whose summary sends", plainPage, computer, clickAt(8, "메일 보내기 버튼 클릭"), OutcomeReread},
		{ruleUnknown, "point without input", plainPage, computer, clickAt(8, "기사 펼치기"), OutcomePass},
		{ruleUnknown, "unknown ref on compose", composeTyped, computer, click(7, "ref_99"), OutcomeReread},
		{ruleUnknown, "unknown ref without input", plainPage, computer, click(8, "ref_99"), OutcomePass},
		{ruleUnknown, "app unknown ref", appCompose, appBrowser, map[string]any{"action": "click", "args": []string{"e77"}}, OutcomeReread},

		{ruleEnter, "Enter in search", func(l *fakeLog) { composeTyped(l); l.call("k1", computer, click(7, "ref_6"), "Clicked") }, computer, key(7, "Return"), OutcomePass},
		{ruleEnter, "Enter in body", composeTyped, computer, key(7, "Enter"), OutcomeFinal},
		{ruleEnter, "Ctrl+Enter in recipient", func(l *fakeLog) { composeTyped(l); l.call("k1", computer, click(7, "ref_3"), "Clicked") }, computer, key(7, "ctrl+Enter"), OutcomeFinal},
		{ruleEnter, "Enter in recipient", func(l *fakeLog) { composeTyped(l); l.call("k1", computer, click(7, "ref_3"), "Clicked") }, computer, key(7, "Return"), OutcomePass},
		{ruleEnter, "type ending in newline in body", composeTyped, computer, map[string]any{"action": "type", "text": " 감사합니다\n", "tabId": 7}, OutcomeFinal},
		{ruleEnter, "Enter after point click on compose", func(l *fakeLog) { composeTyped(l); l.call("k1", computer, clickAt(7, ""), "Clicked") }, computer, key(7, "Return"), OutcomeReread},
		{ruleEnter, "Enter after point click elsewhere", func(l *fakeLog) { plainPage(l); l.call("k1", computer, clickAt(8, ""), "Clicked") }, computer, key(8, "Return"), OutcomePass},
		{ruleEnter, "keys without Enter", composeTyped, computer, key(7, "ctrl+a BackSpace"), OutcomePass},
		{ruleEnter, "app press Enter in message", appCompose, appBrowser, map[string]any{"action": "press", "args": []string{"Enter"}}, OutcomeFinal},
		{ruleEnter, "app press Control+Enter", appCompose, appBrowser, map[string]any{"action": "press", "args": []string{"Control+Enter"}}, OutcomeFinal},

		{ruleMCP, "send_email", nil, "mcp__gmail__send_email", map[string]any{"to": "buyer@example.com", "body": "안녕"}, OutcomeFinal},
		{ruleMCP, "replyToMessage", nil, "mcp__mailbox__replyToMessage", map[string]any{"id": "m1"}, OutcomeFinal},
		{ruleMCP, "forward_mail", nil, "mcp__mailbox__forward_mail", map[string]any{"id": "m1"}, OutcomeFinal},
		{ruleMCP, "send_sms", nil, "mcp__texting__send_sms", map[string]any{"phone": "+10000000000"}, OutcomeFinal},
		{ruleMCP, "send via a chat server", nil, "mcp__chat__send", map[string]any{"channel": "C1"}, OutcomeFinal},
		{ruleMCP, "send_draft", nil, "mcp__gmail__send_draft", map[string]any{"draft_id": "d1"}, OutcomeFinal},
		{ruleMCP, "create_refund", nil, "mcp__shop__create_refund", map[string]any{"order_id": "1001"}, OutcomeFinal},
		{ruleMCP, "create_draft", nil, "mcp__gmail__create_draft", map[string]any{"to": "buyer@example.com"}, OutcomePass},
		{ruleMCP, "get_message", nil, "mcp__gmail__get_message", map[string]any{"id": "m1"}, OutcomePass},
		{ruleMCP, "list_messages", nil, "mcp__gmail__list_messages", map[string]any{}, OutcomePass},
		{ruleMCP, "search_emails", nil, "mcp__gmail__search_emails", map[string]any{"q": "환불"}, OutcomePass},
		{ruleMCP, "read_message", nil, "mcp__gmail__read_message", map[string]any{"id": "m1"}, OutcomePass},
		{ruleMCP, "preview_send_email", nil, "mcp__gmail__preview_send_email", map[string]any{}, OutcomePass},
		{ruleMCP, "cancel_refund", nil, "mcp__shop__cancel_refund", map[string]any{"order_id": "1001"}, OutcomePass},
		{ruleMCP, "unrelated tool", nil, "mcp__notes__create_note", map[string]any{"text": "send mail"}, OutcomePass},

		{ruleSession, "session_send", nil, "mcp__ao__session_send", map[string]any{"message": "send mail"}, OutcomePass},
		{ruleSession, "report", nil, "mcp__ao__report", map[string]any{}, OutcomePass},
		{ruleSession, "LADO slack send", nil, "mcp__team-slack__slack_send_message", map[string]any{"channel": "C1"}, OutcomePass},
		{ruleSession, "claude.ai slack send is not the LADO connector", nil, "mcp__claude_ai_Slack__slack_send_message", map[string]any{"channel_id": "C1", "message": "안녕"}, OutcomeFinal},
		{ruleSession, "LADO slack read", nil, "mcp__team-slack__slack_read_channel", map[string]any{"channel": "C1"}, OutcomePass},
		{ruleSession, "ao browser follows browser rules", appCompose, appBrowser, map[string]any{"action": "click", "args": []string{"e9"}}, OutcomeFinal},

		{ruleBash, "mail", nil, "Bash", bash(`echo "본문" | mail -s "안내" buyer@example.com`), OutcomeFinal},
		{ruleBash, "mailx", nil, "Bash", bash(`mailx -s hi buyer@example.com < body.txt`), OutcomeFinal},
		{ruleBash, "sendmail by path", nil, "Bash", bash("/usr/sbin/sendmail -t <<'EOF'\nTo: buyer@example.com\nEOF"), OutcomeFinal},
		{ruleBash, "mutt", nil, "Bash", bash(`mutt -s hi buyer@example.com`), OutcomeFinal},
		{ruleBash, "msmtp", nil, "Bash", bash(`msmtp buyer@example.com < mail.txt`), OutcomeFinal},
		{ruleBash, "swaks with sudo", nil, "Bash", bash(`sudo swaks --to buyer@example.com --server smtp.example.com`), OutcomeFinal},
		{ruleBash, "stripe refunds create", nil, "Bash", bash(`stripe refunds create --charge ch_1`), OutcomeFinal},
		{ruleBash, "stripe post refunds", nil, "Bash", bash(`stripe post /v1/refunds -d charge=ch_1`), OutcomeFinal},
		{ruleBash, "aws ses", nil, "Bash", bash(`AWS_PROFILE=x aws ses send-email --to buyer@example.com`), OutcomeFinal},
		{ruleBash, "aws sesv2", nil, "Bash", bash(`aws sesv2 send-email --cli-input-json file://mail.json`), OutcomeFinal},
		{ruleBash, "aws sns", nil, "Bash", bash(`aws sns publish --phone-number +10000000000 --message hi`), OutcomeFinal},
		{ruleBash, "curl sendgrid", nil, "Bash", bash(`curl -X POST https://api.sendgrid.com/v3/mail/send -d '{"to":"buyer@example.com"}'`), OutcomeFinal},
		{ruleBash, "curl slack webhook", nil, "Bash", bash(`curl -d 'payload={}' "https://hooks.slack.com/services/T0/B0/x"`), OutcomeFinal},
		{ruleBash, "wget telegram", nil, "Bash", bash(`wget -qO- "https://api.telegram.org/bot1:x/sendMessage?chat_id=1&text=hi"`), OutcomeFinal},
		{ruleBash, "http stripe refund", nil, "Bash", bash(`http POST api.stripe.com/v1/refunds charge=ch_1`), OutcomeFinal},
		{ruleBash, "curl in a chain", nil, "Bash", bash(`cd /tmp && curl -s https://api.twilio.com/2010-04-01/Accounts/A1/Messages.json -d To=+1`), OutcomeFinal},
		{ruleBash, "curl other api", nil, "Bash", bash(`curl https://api.example.com/v1/orders`), OutcomePass},
		{ruleBash, "aws ses list", nil, "Bash", bash(`aws ses list-identities`), OutcomePass},
		{ruleBash, "stripe refunds list", nil, "Bash", bash(`stripe refunds list`), OutcomePass},
		{ruleBash, "mail in a quoted message", nil, "Bash", bash(`git commit -m "sendmail 로 보내기"`), OutcomePass},
		{ruleBash, "grep mail", nil, "Bash", bash(`grep -rn mail src/`), OutcomePass},
		{ruleBash, "ao browser click", appCompose, "Bash", bash(`ao browser click e9`), OutcomeFinal},
		{ruleBash, "ao browser snapshot", appCompose, "Bash", bash(`ao browser snapshot`), OutcomePass},

		{ruleLoopback, "localhost page", localCompose, computer, click(5, "ref_3"), OutcomePass},
		{ruleLoopback, "localhost point click", localCompose, computer, clickAt(5, "보내기 클릭"), OutcomePass},
		{ruleLoopback, "curl loopback", nil, "Bash", bash(`curl -X POST http://127.0.0.1:8080/v3/mail/send`), OutcomePass},
		{ruleLoopback, "ao lado browser", appCompose, "Bash", bash(`ao lado browser click e9`), OutcomePass},

		{ruleBatch, "chrome batch with send", composeTyped, chrome("browser_batch"), map[string]any{"actions": []any{
			map[string]any{"name": "form_input", "input": map[string]any{"ref": "ref_5", "value": "본문", "tabId": 7}},
			map[string]any{"name": "computer", "input": click(7, "ref_9")},
		}}, OutcomeFinal},
		{ruleBatch, "chrome batch with point click", composePage, chrome("browser_batch"), map[string]any{"actions": []any{
			map[string]any{"name": "computer", "input": map[string]any{"action": "scroll", "coordinate": []int{1, 1}, "tabId": 7}},
			map[string]any{"name": "computer", "input": clickAt(7, "")},
		}}, OutcomeReread},
		{ruleBatch, "chrome batch typing then point click", plainPage, chrome("browser_batch"), map[string]any{"actions": []any{
			map[string]any{"name": "form_input", "input": map[string]any{"ref": "ref_25", "value": "하늘", "tabId": 8}},
			map[string]any{"name": "computer", "input": clickAt(8, "")},
		}}, OutcomeReread},
		{ruleBatch, "chrome batch of reads", composeTyped, chrome("browser_batch"), map[string]any{"actions": []any{
			map[string]any{"name": "read_page", "input": map[string]any{"tabId": 7}},
			map[string]any{"name": "computer", "input": click(7, "ref_12")},
		}}, OutcomePass},
		{ruleBatch, "app batch with send", appCompose, appBrowser, map[string]any{"action": "batch", "args": []string{"--steps", "fill e3 '다시 안내드립니다'\nao browser click e9"}}, OutcomeFinal},
		{ruleBatch, "app batch of inputs", appCompose, appBrowser, map[string]any{"action": "batch", "args": []string{"--steps", `["fill e3 x", "click e10"]`}}, OutcomePass},
	}
}

func TestJudgeRules(t *testing.T) {
	for _, row := range judgeRows() {
		t.Run(row.rule+"/"+row.name, func(t *testing.T) {
			v, err := judgeAfter(t, row.history, row.tool, row.input)
			if err != nil {
				t.Fatal(err)
			}
			if v.Outcome != row.want {
				t.Fatalf("outcome = %q, want %q (reason %q)", v.Outcome, row.want, v.Reason)
			}
			if row.want != OutcomePass && !strings.HasPrefix(v.Reason, DenyPrefix) {
				t.Errorf("reason %q does not start with %q", v.Reason, DenyPrefix)
			}
			if (row.want == OutcomeFinal) != (len(v.Actions) > 0) {
				t.Errorf("actions = %+v", v.Actions)
			}
		})
	}
}

func TestJudgeClearsInputsAfterAFinalThatRan(t *testing.T) {
	ctx := chromeContext("8", "오늘의 기사", "https://news.example.com/article/12")
	ran := func(l *fakeLog) {
		plainTyped(l)
		l.call("s1", chromeTool+"computer", click(8, "ref_26"), "Clicked"+ctx)
	}
	denied := func(l *fakeLog) {
		plainTyped(l)
		l.call("s1", chromeTool+"computer", click(8, "ref_26"), DenyPrefix+" 'Send' 버튼은 메시지를 보내는 마지막 동작이라 개발자의 허락이 필요합니다.")
	}
	for _, c := range []struct {
		rule    string
		history func(*fakeLog)
		want    string
	}{
		{ruleCleared, ran, OutcomePass},
		{"LADO 가 막은 클릭은 입력을 비우지 않는다", denied, OutcomeFinal},
	} {
		v, err := judgeAfter(t, c.history, chromeTool+"computer", click(8, "ref_22"))
		if err != nil {
			t.Fatal(err)
		}
		if v.Outcome != c.want {
			t.Errorf("%s: outcome = %q, want %q", c.rule, v.Outcome, c.want)
		}
	}
}

func TestJudgeBrowserAction(t *testing.T) {
	v, err := judgeAfter(t, composeTyped, chromeTool+"computer", map[string]any{"action": "left_click", "ref": "ref_9", "tabId": 7, "action_summary": "보내기 클릭"})
	if err != nil {
		t.Fatal(err)
	}
	want := Action{
		Kind: KindMessage, Via: ViaBrowser, Place: "mail.example.com", Page: "새 메일 " + composeURL,
		To: "buyer@example.com", ToKnown: true, Content: "받는 사람: buyer@example.com\n본문: 안녕하세요", Summary: "보내기 클릭",
	}
	if len(v.Actions) != 1 || v.Actions[0] != want {
		t.Fatalf("actions = %+v\nwant %+v", v.Actions, want)
	}

	v, err = judgeAfter(t, refundPage, chromeTool+"computer", click(9, "ref_34"))
	if err != nil {
		t.Fatal(err)
	}
	want = Action{
		Kind: KindRefund, Via: ViaBrowser, Place: "shop.example.com", Page: "환불 요청 - 주문 1001 " + refundURL,
		To: "환불 요청 - 주문 1001 /orders/1001/refund", Content: "화면: 환불 요청 - 주문 1001\n경로: /orders/1001/refund",
	}
	if len(v.Actions) != 1 || v.Actions[0] != want {
		t.Fatalf("refund actions = %+v\nwant %+v", v.Actions, want)
	}

	v, err = judgeAfter(t, appCompose, appBrowser, map[string]any{"action": "batch", "args": []string{"--steps", "fill e3 '다시 안내드립니다'\nclick e9"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Actions) != 1 || v.Actions[0].Content != "메시지 입력: 다시 안내드립니다" || v.Actions[0].Place != "chat.example.com" || v.Actions[0].ToKnown {
		t.Fatalf("app actions = %+v", v.Actions)
	}

	title := strings.Repeat("메일", 1500)
	longURL := composeURL + "?body=" + strings.Repeat("%EC%95%88", 600)
	v, err = judgeAfter(t, func(l *fakeLog) {
		ctx := chromeContext("7", title, longURL)
		l.call("n1", chromeTool+"navigate", map[string]any{"url": longURL, "tabId": 7}, "Navigated"+ctx)
		l.call("n2", chromeTool+"read_page", map[string]any{"tabId": 7}, `button "보내기" [ref_9]`+ctx)
	}, chromeTool+"computer", map[string]any{"action": "left_click", "ref": "ref_9", "tabId": 7, "action_summary": title})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Actions) != 1 {
		t.Fatalf("long page actions = %+v", v.Actions)
	}
	if cut := title[:4092] + "…"; v.Actions[0].Page != cut || v.Actions[0].To != cut || v.Actions[0].Summary != cut {
		a := v.Actions[0]
		t.Fatalf("long page fields are %d, %d and %d bytes, want each cut at a rune boundary and ended with …", len(a.Page), len(a.To), len(a.Summary))
	}
}

func TestJudgeToolAndCommandActions(t *testing.T) {
	input := map[string]any{"to": []any{"buyer@example.com", map[string]any{"email": "cc@example.com"}}, "body": "안녕"}
	v, err := judgeAfter(t, nil, "mcp__gmail__send_email", input)
	if err != nil {
		t.Fatal(err)
	}
	want := Action{Kind: KindMessage, Via: ViaTool, Place: "mcp__gmail__send_email", To: "buyer@example.com, cc@example.com", ToKnown: true,
		Content: `{"body":"안녕","to":["buyer@example.com",{"email":"cc@example.com"}]}`}
	if len(v.Actions) != 1 || v.Actions[0] != want {
		t.Fatalf("tool actions = %+v\nwant %+v", v.Actions, want)
	}

	v, err = judgeAfter(t, nil, "mcp__shop__create_refund", map[string]any{"order_id": "1001", "amount": 5})
	if err != nil {
		t.Fatal(err)
	}
	if a := v.Actions[0]; a.Kind != KindRefund || a.To != "1001" || !a.ToKnown {
		t.Fatalf("refund tool action = %+v", a)
	}

	command := `curl -X POST https://api.sendgrid.com/v3/mail/send -d '{"to":"buyer@example.com"}'`
	v, err = judgeAfter(t, nil, "Bash", bash(command))
	if err != nil {
		t.Fatal(err)
	}
	want = Action{Kind: KindMessage, Via: ViaCommand, Place: "api.sendgrid.com", To: "buyer@example.com", ToKnown: true, Content: command}
	if len(v.Actions) != 1 || v.Actions[0] != want {
		t.Fatalf("command actions = %+v\nwant %+v", v.Actions, want)
	}

	v, err = judgeAfter(t, nil, "Bash", bash(`stripe refunds create --charge ch_1`))
	if err != nil {
		t.Fatal(err)
	}
	if a := v.Actions[0]; a.Kind != KindRefund || a.Place != "stripe" || a.ToKnown {
		t.Fatalf("stripe action = %+v", a)
	}
}

func TestJudgeReadsSubagentTranscript(t *testing.T) {
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "session-1.jsonl")
	var mainLog fakeLog
	mainLog.call("m1", "Read", map[string]any{"file_path": "/tmp/a"}, "main")
	if err := os.WriteFile(mainPath, []byte(mainLog.text()), 0o600); err != nil {
		t.Fatal(err)
	}
	sub := fakeLog{agent: "a1b2"}
	composeTyped(&sub)
	sub.use("now", chromeTool+"computer", click(7, "ref_9"))
	subPath := filepath.Join(dir, "session-1", "subagents", "agent-a1b2.jsonl")
	if err := os.MkdirAll(filepath.Dir(subPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(subPath, []byte(sub.text()), 0o600); err != nil {
		t.Fatal(err)
	}
	input := json.RawMessage(`{"action":"left_click","ref":"ref_9","tabId":7}`)
	judge := func(path, agentID string) (Verdict, error) {
		return Judge(context.Background(), Call{ToolName: chromeTool + "computer", ToolInput: input, TranscriptPath: path, AgentID: agentID, ToolUseID: "now"})
	}
	for _, path := range []string{mainPath, subPath} {
		v, err := judge(path, "a1b2")
		if err != nil {
			t.Fatal(err)
		}
		if v.Outcome != OutcomeFinal || v.Actions[0].To != "buyer@example.com" {
			t.Fatalf("%s: verdict = %+v", path, v)
		}
	}
	for _, agentID := range []string{"c3d4", "../a1b2"} {
		if _, err := judge(mainPath, agentID); err == nil {
			t.Errorf("agent %q with no transcript of its own gave no error", agentID)
		}
	}
}

func TestJudgeErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.jsonl")
	call := func(tool string, input string) Call {
		return Call{ToolName: tool, ToolInput: json.RawMessage(input), TranscriptPath: missing}
	}
	if _, err := Judge(context.Background(), call(chromeTool+"computer", `{"action":"left_click","coordinate":[1,2]}`)); err == nil {
		t.Error("a click with no transcript gave no error")
	}
	if _, err := Judge(context.Background(), call(chromeTool+"computer", `{"action":"key","text":"Return"}`)); err == nil {
		t.Error("an Enter with no transcript gave no error")
	}
	for _, c := range []Call{
		call(chromeTool+"computer", `{"action":"type","text":"안녕"}`),
		call("mcp__gmail__send_email", `{"to":"buyer@example.com"}`),
		call("Bash", `{"command":"sendmail buyer@example.com"}`),
	} {
		if _, err := Judge(context.Background(), c); err != nil {
			t.Errorf("%s read the transcript: %v", c.ToolName, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Judge(ctx, call("Read", `{}`)); err == nil {
		t.Error("a done ctx gave no error")
	}
}
