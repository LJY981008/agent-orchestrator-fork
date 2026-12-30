package ladosend

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

var ladoSlackTools = map[string]bool{
	"slack_send_message": true, "slack_read_channel": true, "slack_read_thread": true, "lado_draft_status": true,
}

var (
	toolSendVerbs  = []string{"send", "reply", "forward", "post"}
	toolSendNouns  = []string{"mail", "email", "emails", "gmail", "message", "messages", "msg", "sms", "chat", "dm", "draft", "drafts"}
	toolPassWords  = []string{"get", "list", "search", "read", "preview", "cancel"}
	toolRefund     = []string{"refund", "refunds"}
	toolToKeys     = []string{"to", "recipient", "recipients", "email", "emails", "address", "channel", "channel_id", "chat_id", "conversation_id", "phone", "phone_number", "user", "user_id"}
	toolRefundKeys = []string{"order", "order_id", "charge", "charge_id", "payment", "payment_intent", "payment_id", "transaction_id", "capture_id"}
)

func judgeTool(call Call) Verdict {
	server, tool := splitToolName(call.ToolName)
	if server == "" || server == "ao" || ladoSlackTools[tool] && !strings.HasPrefix(server, "claude_ai_") {
		return Verdict{Outcome: OutcomePass}
	}
	toolWords := nameWords(tool)
	allWords := append(nameWords(server), toolWords...)
	refund := anyWord(toolWords, toolRefund...)
	send := anyWord(toolWords, toolSendVerbs...) && anyWord(allWords, toolSendNouns...)
	if anyWord(toolWords, toolPassWords...) || !refund && !send {
		return Verdict{Outcome: OutcomePass}
	}
	a := Action{Kind: KindMessage, Via: ViaTool, Place: call.ToolName, Content: compactJSON(call.ToolInput)}
	keys := toolToKeys
	verb := "메시지를 보내는"
	if refund {
		a.Kind, keys, verb = KindRefund, slices.Concat(toolRefundKeys, toolToKeys), "환불하는"
	}
	a.To = inputValue(call.ToolInput, keys)
	a.ToKnown = a.To != ""
	return Verdict{
		Outcome: OutcomeFinal,
		Reason:  DenyPrefix + " 도구 " + call.ToolName + " 는 " + verb + " 동작이라 개발자의 허락이 필요합니다.",
		Actions: []Action{a},
	}
}

func nameWords(name string) []string {
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out = append(out, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	runes := []rune(name)
	for i, r := range runes {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
		case unicode.IsUpper(r) && i > 0 && (unicode.IsLower(runes[i-1]) || i+1 < len(runes) && unicode.IsLower(runes[i+1]) && unicode.IsUpper(runes[i-1])):
			flush()
			cur = append(cur, r)
		default:
			cur = append(cur, r)
		}
	}
	flush()
	return out
}

func anyWord(list []string, set ...string) bool {
	for _, w := range list {
		for _, s := range set {
			if w == s {
				return true
			}
		}
	}
	return false
}

func compactJSON(raw json.RawMessage) string {
	var buf bytes.Buffer
	if json.Compact(&buf, raw) != nil {
		return string(raw)
	}
	return buf.String()
}

func inputValue(raw json.RawMessage, keys []string) string {
	var in map[string]any
	if json.Unmarshal(raw, &in) != nil {
		return ""
	}
	lower := make(map[string]any, len(in))
	for k, v := range in {
		lower[strings.ToLower(k)] = v
	}
	var out []string
	for _, k := range keys {
		if v, ok := lower[k]; ok {
			if s := valueText(v); s != "" {
				out = append(out, s)
			}
		}
	}
	return strings.Join(out, ", ")
}

func valueText(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case []any:
		parts := make([]string, 0, len(x))
		for _, item := range x {
			if s := valueText(item); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		for _, k := range []string{"email", "address", "id", "name"} {
			if s := valueText(x[k]); s != "" {
				return s
			}
		}
		return ""
	case nil:
		return ""
	default:
		return fmt.Sprint(x)
	}
}
