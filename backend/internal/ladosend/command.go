package ladosend

import (
	"context"
	"encoding/json"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
)

var mailPrograms = map[string]bool{"mail": true, "mailx": true, "sendmail": true, "mutt": true, "msmtp": true, "swaks": true}

var httpPrograms = map[string]bool{"curl": true, "wget": true, "http": true, "https": true, "xh": true, "xhs": true, "httpie": true}

var commandPrefixes = map[string]bool{
	"sudo": true, "env": true, "command": true, "nohup": true, "time": true, "exec": true, "nice": true,
	"builtin": true, "then": true, "do": true, "else": true, "if": true, "while": true, "until": true, "!": true, "{": true,
}

type endpoint struct {
	host, path, kind string
}

var sendEndpoints = []endpoint{
	{"api.sendgrid.com", "/mail/send", KindMessage},
	{"api.mailgun.net", "/messages", KindMessage},
	{"api.eu.mailgun.net", "/messages", KindMessage},
	{"api.postmarkapp.com", "/email", KindMessage},
	{"api.resend.com", "/emails", KindMessage},
	{"api.brevo.com", "/smtp/email", KindMessage},
	{"mandrillapp.com", "/messages/send", KindMessage},
	{"slack.com", "/api/chat.postmessage", KindMessage},
	{"slack.com", "/api/chat.schedulemessage", KindMessage},
	{"hooks.slack.com", "/", KindMessage},
	{"api.telegram.org", "/send", KindMessage},
	{"api.twilio.com", "/messages", KindMessage},
	{"gmail.googleapis.com", "/send", KindMessage},
	{"graph.microsoft.com", "/sendmail", KindMessage},
	{"discord.com", "/api/webhooks", KindMessage},
	{"discordapp.com", "/api/webhooks", KindMessage},
	{"api.stripe.com", "/v1/refunds", KindRefund},
	{"paypal.com", "/refund", KindRefund},
}

var emailRe = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)

func judgeCommand(ctx context.Context, call Call) (Verdict, error) {
	command := commandText(call.ToolInput)
	var actions []Action
	for _, seg := range shellSegments(command) {
		if a, ok := commandAction(command, seg); ok {
			actions = append(actions, a)
		}
	}
	v := Verdict{Outcome: OutcomePass}
	if len(actions) > 0 {
		v = Verdict{Outcome: OutcomeFinal, Actions: actions,
			Reason: DenyPrefix + " 명령 " + actions[0].Place + " 은 메시지를 보내거나 환불하는 동작이라 개발자의 허락이 필요합니다."}
		if actions[0].Kind == KindRefund {
			v.Reason = DenyPrefix + " 명령 " + actions[0].Place + " 은 환불하는 동작이라 개발자의 허락이 필요합니다."
		}
	}
	steps := commandBrowserSteps(command)
	if len(steps) == 0 {
		return v, nil
	}
	bv, err := judgeBrowser(ctx, call, steps)
	if err != nil {
		return Verdict{}, err
	}
	switch {
	case bv.Outcome == OutcomeReread:
		return bv, nil
	case bv.Outcome == OutcomeFinal && v.Outcome == OutcomeFinal:
		v.Actions = append(v.Actions, bv.Actions...)
	case bv.Outcome == OutcomeFinal:
		v = bv
	}
	return v, nil
}

func commandText(raw json.RawMessage) string {
	var in struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal(raw, &in)
	return in.Command
}

func commandAction(command string, seg []string) (Action, bool) {
	prog, args := segmentProgram(seg)
	a := Action{Kind: KindMessage, Via: ViaCommand, Place: prog, Content: command}
	switch {
	case mailPrograms[prog]:
	case prog == "stripe" && stripeRefund(args):
		a.Kind = KindRefund
	case prog == "aws" && awsSend(args) != "":
		a.Place = awsSend(args)
	case httpPrograms[prog]:
		host, kind, ok := httpEndpoint(args)
		if !ok {
			return Action{}, false
		}
		a.Place, a.Kind = host, kind
	default:
		return Action{}, false
	}
	a.To, a.ToKnown = commandRecipients(seg)
	return a, true
}

func segmentProgram(seg []string) (string, []string) {
	i := 0
	for i < len(seg) {
		w := seg[i]
		switch {
		case commandPrefixes[w]:
			i++
			for i < len(seg) && strings.HasPrefix(seg[i], "-") {
				i++
			}
		case assignment(w):
			i++
		default:
			return strings.ToLower(filepath.Base(w)), seg[i+1:]
		}
	}
	return "", nil
}

func envNameRune(i int, r rune) bool {
	return r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || i > 0 && r >= '0' && r <= '9'
}

func assignment(w string) bool {
	name, _, ok := strings.Cut(w, "=")
	if !ok || name == "" {
		return false
	}
	for i, r := range name {
		if !envNameRune(i, r) {
			return false
		}
	}
	return true
}

func stripeRefund(args []string) bool {
	lower := strings.ToLower(strings.Join(args, " "))
	return anyWord(args, "refunds") && anyWord(args, "create") || anyWord(args, "post") && strings.Contains(lower, "/v1/refunds")
}

func awsSend(args []string) string {
	for i, w := range args {
		if i+1 >= len(args) {
			break
		}
		next := args[i+1]
		if (w == "ses" || w == "sesv2") && strings.HasPrefix(next, "send-") {
			return "aws " + w
		}
		if w == "sns" && next == "publish" {
			return "aws sns"
		}
	}
	return ""
}

func httpEndpoint(args []string) (string, string, bool) {
	for _, arg := range args {
		hasScheme := strings.Contains(arg, "://")
		if strings.HasPrefix(arg, "-") || !hasScheme && strings.ContainsAny(arg, " \t{}=") {
			continue
		}
		raw := arg
		if !hasScheme {
			raw = "https://" + raw
		}
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" || loopbackHost(u.Hostname()) {
			continue
		}
		host := strings.ToLower(u.Hostname())
		path := strings.ToLower(u.Path)
		for _, e := range sendEndpoints {
			if (host == e.host || strings.HasSuffix(host, "."+e.host)) && strings.Contains(path, e.path) {
				return host, e.kind, true
			}
		}
	}
	return "", "", false
}

func commandRecipients(seg []string) (string, bool) {
	seen := map[string]bool{}
	var out []string
	for _, w := range seg {
		for _, m := range emailRe.FindAllString(w, -1) {
			if !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}
	return strings.Join(out, ", "), len(out) > 0
}

func commandBrowserSteps(command string) []step {
	var steps []step
	for _, seg := range shellSegments(command) {
		prog, args := segmentProgram(seg)
		if prog != "ao" {
			continue
		}
		for len(args) > 0 && strings.HasPrefix(args[0], "-") {
			args = args[1:]
		}
		if len(args) > 1 && args[0] == "browser" {
			steps = append(steps, appSteps(args[1:])...)
		}
	}
	return steps
}

func shellSegments(command string) [][]string {
	var segs [][]string
	var words []string
	var cur strings.Builder
	inWord, escaped, comment := false, false, false
	var quote rune
	endWord := func() {
		if inWord {
			words = append(words, cur.String())
			cur.Reset()
			inWord = false
		}
	}
	endSeg := func() {
		endWord()
		if len(words) > 0 {
			segs = append(segs, words)
			words = nil
		}
	}
	for _, r := range command {
		switch {
		case comment:
			if r == '\n' {
				comment = false
				endSeg()
			}
		case escaped:
			if r != '\n' {
				cur.WriteRune(r)
			}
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
			} else {
				cur.WriteRune(r)
			}
		case r == '\\':
			escaped, inWord = true, true
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == '#' && !inWord:
			comment = true
		case strings.ContainsRune(";&|\n()`", r):
			endSeg()
		case r == ' ' || r == '\t' || r == '\r':
			endWord()
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	endSeg()
	return segs
}
