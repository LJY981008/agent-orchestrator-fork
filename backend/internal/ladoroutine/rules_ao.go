package ladoroutine

import (
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

const aoSelf = domain.LadoRoutineAOSelf

func init() {
	rules["ao"] = ruleAO
}

// aoDenied are the global flags that send an ao command elsewhere.
var aoDenied = map[string]string{
	"--host": "다른 머신·클라우드에서 실행하는 플래그",
	"--org":  "다른 조직으로 보내는 플래그",
}

// aoSpec builds the flag list of one ao command: its own flags plus the
// harmless global ones.
func aoSpec(noArg, withArg []string) flagSpec {
	return flagSpec{
		noArg:   append([]string{"--json", "--dry-run", "-h", "--help"}, noArg...),
		withArg: withArg,
		denied:  aoDenied,
	}
}

var (
	aoReportSpec = aoSpec(
		[]string{"--checkpoint", "--done", "--needs-input", "--stuck"},
		[]string{"--note", "--question", "--artifact", "--pr-created", "--pr-reviewed"},
	)
	aoResolveSpec     = aoSpec(nil, nil)
	aoArtifactSpec    = aoSpec(nil, nil)
	aoSessionGetSpec  = aoSpec([]string{"--transcript"}, []string{"--before", "--cap", "-p", "--project"})
	aoSessionLsSpec   = aoSpec([]string{"-a", "--all", "--include-terminated", "--mine", "-q"}, []string{"--agent", "-p", "--project"})
	aoClaimSpec       = flagSpec{noArg: []string{"--json", "--dry-run", "--no-takeover"}, withArg: []string{"-p", "--project"}, optArg: []string{"--review"}, denied: aoDenied}
	aoPlanSubmitSpec  = aoSpec([]string{"--draft"}, []string{"--request"})
	aoRequestSpec     = aoSpec(nil, []string{"--request"})
	aoPartReviewSpec  = aoSpec(nil, []string{"--request", "--verdict"})
	aoCompletionSpec  = aoSpec(nil, []string{"--check"})
	aoKnowledgeSpec   = aoSpec(nil, []string{"--note", "--base", "--into", "--from", "--superseded-by"})
	aoPreviewSpec     = aoSpec(nil, nil)
	aoRenderSpec      = aoSpec([]string{"--artifact", "--check"}, []string{"--height", "--out", "--title", "--width"})
	aoMediaSpec       = aoSpec([]string{"--artifact"}, []string{"--caption", "--title"})
	aoBrowserSpec     = aoSpec([]string{"--annotate", "--delta", "--full", "--interactive", "--verbose", "--base64"}, []string{"--snapshot", "--steps"})
	aoKnowledgeStdin  = []string{"write", "merge", "archive"}
	aoKnowledgeNoBody = []string{"restore", "confirm"}
)

// aoBrowserDenied are the ao browser commands that always ask: they reach
// the developer's own Chrome and sign-ins, type secrets, or open the
// developer tools.
var aoBrowserDenied = map[string]string{ //nolint:gosec // G101: reasons shown to the developer, not credentials.
	"chrome":      "개발자의 실제 Chrome 을 다룬다",
	"fill-secret": "비밀 값을 입력한다",
	"login":       "로그인 정보를 다룬다",
	"target":      "다른 브라우저 대상으로 바꾼다",
	"devtools":    "개발자 도구를 연다",
}

// aoSubcommandAt reads the global flags before an ao subcommand (args are
// the words after ao): only --dry-run passes. It returns the subcommand's
// index in args, or a reason to ask.
func aoSubcommandAt(args []Word) (int, string) {
	i := 0
	for ; i < len(args) && strings.HasPrefix(args[i].Text, "-"); i++ {
		name, _, _ := strings.Cut(args[i].Text, "=")
		if why, ok := aoDenied[name]; ok {
			return i, deniedReason("ao", name, why)
		}
		if name != "--dry-run" {
			return i, unknownFlag("ao", name)
		}
	}
	if i == len(args) {
		return i, "'ao' 하위 명령이 없음"
	}
	return i, ""
}

// heavyInner reads `ao [--dry-run] lado heavy [--] <command>` (args are the
// words after ao) as ruleAO does and returns <command>; ok is false for any
// other ao command.
func heavyInner(args []Word) (inner []Word, ok bool) {
	i, r := aoSubcommandAt(args)
	if r != "" || i+1 >= len(args) || args[i].Text != "lado" || args[i+1].Text != "heavy" {
		return nil, false
	}
	return heavyCommand(args[i+2:]), true
}

// heavyCommand is the command of `ao lado heavy` (args are the words after
// heavy): an optional "--" ends the wrapper's own words.
func heavyCommand(args []Word) []Word {
	if len(args) > 0 && args[0].Text == "--" {
		return args[1:]
	}
	return args
}

func ruleAO(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
	args := c.args
	i, r := aoSubcommandAt(args)
	if r != "" {
		return aoSelf, r, true
	}
	sub, rest := args[i].Text, args[i+1:]
	path := "ao " + sub
	switch sub {
	case "report":
		r = c.aoReport(rest)
	case "pr":
		r = c.aoSub(path, rest, map[string]func(string, []Word) string{
			"resolve-comments": c.aoNoPaths(aoResolveSpec),
		})
	case "artifact":
		r = c.aoSub(path, rest, map[string]func(string, []Word) string{
			"add": c.aoArtifactAdd,
			"ls":  c.aoNoPaths(aoArtifactSpec),
		})
	case "session":
		r = c.aoSub(path, rest, map[string]func(string, []Word) string{
			"get":      c.aoNoPaths(aoSessionGetSpec),
			"ls":       c.aoNoPaths(aoSessionLsSpec),
			"claim-pr": c.aoClaimPR,
		})
	case "lado":
		if len(rest) > 0 && rest[0].Text == "heavy" {
			return c.aoLadoHeavy(rest[1:])
		}
		r = c.aoLado(rest)
	case "preview":
		r = c.aoPreview(rest)
	case "browser":
		r = c.aoBrowser(rest)
	case "render":
		r = c.aoFileCommand(path, rest, aoRenderSpec)
	case "media":
		r = c.aoFileCommand(path, rest, aoMediaSpec)
	default:
		r = fmt.Sprintf("'%s' 는 자동 허용 목록에 없음", path)
	}
	return aoSelf, r, true
}

// aoLadoHeavy judges `ao lado heavy [--] <command>` (#257) as the command
// it runs in a turn: allowing the wrapper whole would let any command
// through, and a command on the allow list stays allowed when wrapped. The
// wrapper hands its here-document to the command, so the inner judgement
// checks it and the substitution words.
func (c *pieceCtx) aoLadoHeavy(args []Word) (domain.LadoRoutineCategory, string, bool) {
	args = heavyCommand(args)
	if len(args) == 0 {
		return aoSelf, "'ao lado heavy' 는 돌릴 명령 없이 허용하지 않음", true
	}
	inner := Piece{Words: args, Stdin: c.stdin}
	cat, reason := c.j.piece(&inner, c.cwd, c.pipeToAO)
	c.stdinOK, c.substOK = true, true
	return cat, reason, true
}

// aoSub dispatches a command group to its allowed subcommands.
func (c *pieceCtx) aoSub(path string, args []Word, subs map[string]func(string, []Word) string) string {
	if len(args) == 0 || strings.HasPrefix(args[0].Text, "-") {
		return fmt.Sprintf("'%s' 는 하위 명령 없이 허용하지 않음", path)
	}
	f, ok := subs[args[0].Text]
	if !ok {
		return fmt.Sprintf("'%s %s' 는 자동 허용 목록에 없음", path, args[0].Text)
	}
	return f(path+" "+args[0].Text, args[1:])
}

// aoNoPaths allows a command whose arguments are ids, never paths.
func (c *pieceCtx) aoNoPaths(spec flagSpec) func(string, []Word) string {
	return func(path string, args []Word) string {
		_, r := parseFlags(path, args, spec)
		return r
	}
}

// aoReport allows every ao report form. The note and the questions may be
// the "$(cat <<'EOF' ...)" form; an attached artifact path is checked.
func (c *pieceCtx) aoReport(args []Word) string {
	a, r := parseFlags("ao report", args, aoReportSpec)
	if r != "" {
		return r
	}
	for _, f := range a.values("--artifact") {
		if r := c.j.checkPath(f.Value.Text, c.cwd, secretAlways); r != "" {
			return r
		}
	}
	c.substOK = true
	return ""
}

func (c *pieceCtx) aoArtifactAdd(path string, args []Word) string {
	a, r := parseFlags(path, args, aoArtifactSpec)
	if r != "" {
		return r
	}
	if len(a.Pos) == 0 {
		return fmt.Sprintf("'%s' 의 파일이 없음", path)
	}
	return c.j.checkPaths(a.Pos, c.cwd, secretAlways)
}

// aoClaimPR allows a claim that never takes a PR from another session:
// --no-takeover, or --review, which implies it.
func (c *pieceCtx) aoClaimPR(path string, args []Word) string {
	a, r := parseFlags(path, args, aoClaimSpec)
	if r != "" {
		return r
	}
	for _, f := range a.values("--review") {
		if f.HasValue && f.Value.Text != "true" {
			return fmt.Sprintf("'%s --review=%s' 는 다른 세션의 PR 을 가져온다", path, f.Value.Text)
		}
	}
	if !a.has("--no-takeover", "--review") {
		return fmt.Sprintf("'%s' 는 --no-takeover 없이 다른 세션의 PR 을 가져올 수 있어 묻는다", path)
	}
	return ""
}

// aoLado allows the submit commands LADO's instructions give its workers,
// which read their body from a here-document, and the worker's own isolated
// browser (aoLadoBrowser).
func (c *pieceCtx) aoLado(args []Word) string {
	if len(args) == 0 {
		return "'ao lado' 는 하위 명령 없이 허용하지 않음"
	}
	group, rest := args[0].Text, args[1:]
	if group == "browser" {
		return c.aoLadoBrowser(rest)
	}
	path := "ao lado " + group
	sub := ""
	if len(rest) > 0 {
		sub = rest[0].Text
	}
	var spec flagSpec
	switch {
	case group == "plan" && sub == "submit":
		spec = aoPlanSubmitSpec
	case group == "plan" && sub == "critique":
		if len(rest) < 2 || rest[1].Text != "submit" {
			return "'ao lado plan critique' 는 submit 만 허용"
		}
		rest = rest[1:]
		spec = aoRequestSpec
	case group == "part-review" && sub == "submit":
		spec = aoPartReviewSpec
	case group == "completion" && sub == "submit":
		spec = aoCompletionSpec
	case group == "knowledge" && (contains(aoKnowledgeStdin, sub) || contains(aoKnowledgeNoBody, sub)):
		spec = aoKnowledgeSpec
	default:
		return fmt.Sprintf("'%s %s' 는 자동 허용 목록에 없음", path, sub)
	}
	path += " " + sub
	a, r := parseFlags(path, rest[1:], spec)
	if r != "" {
		return r
	}
	if len(a.Pos) > 0 {
		return fmt.Sprintf("'%s' 에 위치 인자는 허용하지 않음", path)
	}
	c.stdinOK = !contains(aoKnowledgeNoBody, sub)
	return ""
}

// aoLadoBrowserCommands are the ao lado browser commands a worker may run:
// looking at a page and using it as a person would. Anything else asks, such
// as setup (downloads a browser), eval and run-code (run any script), upload,
// and state-save (writes the browser's sign-ins).
var aoLadoBrowserCommands = map[string]bool{
	"status": true, "list": true, "open": true, "goto": true, "snapshot": true, "screenshot": true,
	"click": true, "dblclick": true, "hover": true, "fill": true, "type": true, "press": true,
	"select": true, "check": true, "uncheck": true, "console": true, "reload": true,
	"go-back": true, "go-forward": true, "resize": true, "close": true, "close-all": true,
}

// aoLadoBrowserSession is a session name -s= takes (service/ladobrowser).
var aoLadoBrowserSession = regexp.MustCompile(`^[a-z0-9-]{1,16}$`)

// aoLadoBrowser allows a few commands of the session's own isolated browser
// (#189, #210). ladobrowser.CheckArgs is a guard against mistakes, not a
// security boundary, so this reads the words itself and takes only
// -s=<name>, --filename, --full-page, --submit and --headed; a flag it does
// not know, "--" included, asks.
//
// --filename is checked here for every command alike: given once, an
// absolute path, and in the worker's artifact folder after following links.
// A relative path asks because the command runs in the session's browser
// folder, not in the directory this package sees.
func (c *pieceCtx) aoLadoBrowser(args []Word) string {
	const path = "ao lado browser"
	var pos []Word
	var filename *Word
	session := false
	for i := 0; i < len(args); i++ {
		w := args[i]
		flag, value, hasValue := strings.Cut(w.Text, "=")
		switch {
		case w.HeredocSubst:
			return fmt.Sprintf("'%s' 의 인자에 명령 치환은 허용하지 않음", path)
		case !strings.HasPrefix(w.Text, "-"):
			pos = append(pos, w)
		case flag == "-s" && hasValue:
			if session {
				return fmt.Sprintf("'%s -s' 를 두 번 줌", path)
			}
			if !aoLadoBrowserSession.MatchString(value) {
				return fmt.Sprintf("'%s -s=%s' 는 쓸 수 없는 세션 이름", path, value)
			}
			session = true
		case flag == "--filename":
			if filename != nil {
				return fmt.Sprintf("'%s --filename' 을 두 번 줌", path)
			}
			file := Word{Text: value, Quoted: w.Quoted, Expanded: w.Expanded}
			if !hasValue && i+1 < len(args) {
				i++
				file = args[i]
			}
			// Playwright does not take a word that starts a flag as the value.
			if file.Text == "" || strings.HasPrefix(file.Text, "-") {
				return fmt.Sprintf("'%s --filename' 의 값이 없음", path)
			}
			filename = &file
		case w.Text == "--full-page" || w.Text == "--submit" || w.Text == "--headed":
		default:
			return unknownFlag(path, flag)
		}
	}
	if filename != nil {
		if filename.HeredocSubst || filename.Expanded || !filepath.IsAbs(filename.Text) {
			return fmt.Sprintf("'%s --filename %s' 는 절대 경로가 아니라 어디에 쓰는지 모름", path, filename.Text)
		}
		if r := c.j.artifactTarget(filename.Text, c.cwd); r != "" {
			return r
		}
	}
	if len(pos) == 0 {
		return fmt.Sprintf("'%s' 는 하위 명령 없이 허용하지 않음", path)
	}
	sub, rest := pos[0].Text, pos[1:]
	if !aoLadoBrowserCommands[sub] {
		return fmt.Sprintf("'%s %s' 는 자동 허용 목록에 없음", path, sub)
	}
	if sub != "open" && sub != "goto" {
		return ""
	}
	switch {
	case len(rest) > 1:
		return fmt.Sprintf("'%s %s' 의 인자가 너무 많음", path, sub)
	case len(rest) == 1:
		return localPageURL(path+" "+sub, rest[0])
	case sub == "goto":
		return fmt.Sprintf("'%s goto' 의 주소가 없음", path)
	}
	return "" // open without an address shows an empty page.
}

// localPageURL allows the address of a page on this computer that is not the
// AO daemon's own: http or https, no user information, the host exactly
// 127.0.0.1, localhost or ::1. It compares the parsed address, not its text,
// so http://127.0.0.1@evil.com and http://localhost.evil.com ask. While the
// daemon's port is unknown every address asks.
func localPageURL(cmd string, w Word) string {
	outside := fmt.Sprintf("'%s %s' 는 이 컴퓨터의 페이지 주소가 아니라 묻는다", cmd, w.Text)
	if w.Expanded || (!strings.HasPrefix(w.Text, "http://") && !strings.HasPrefix(w.Text, "https://")) {
		return outside
	}
	u, err := url.Parse(w.Text)
	if err != nil || u.User != nil {
		return outside
	}
	switch u.Hostname() {
	case "127.0.0.1", "localhost", "::1":
	default:
		return outside
	}
	port := 80
	if u.Scheme == "https" {
		port = 443
	}
	if p := u.Port(); p != "" {
		if port, err = strconv.Atoi(p); err != nil {
			return outside
		}
	}
	switch daemon := currentDaemonPort(); {
	case daemon == 0:
		return fmt.Sprintf("'%s %s' 가 AO 데몬의 주소인지 알 수 없어 묻는다", cmd, w.Text)
	case port == daemon:
		return fmt.Sprintf("'%s %s' 는 AO 데몬의 주소", cmd, w.Text)
	}
	return ""
}

// aoPreview allows ao preview of a URL or a file in the worktree, and its
// start, status, stop and clear subcommands.
func (c *pieceCtx) aoPreview(args []Word) string {
	a, r := parseFlags("ao preview", args, aoPreviewSpec)
	if r != "" {
		return r
	}
	switch {
	case len(a.Pos) == 0:
		return ""
	case contains([]string{"start", "status", "stop", "clear"}, a.Pos[0].Text):
		if len(a.Pos) > 2 {
			return "'ao preview' 의 인자가 너무 많음"
		}
		return ""
	case len(a.Pos) > 1:
		return "'ao preview' 의 인자가 너무 많음"
	}
	t := a.Pos[0].Text
	if strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://") {
		return ""
	}
	return c.j.checkPath(t, c.cwd, secretAlways)
}

// aoFileCommand allows ao render and ao media of a file in the worktree or
// the artifact folder; render's --out must be in the artifact folder.
func (c *pieceCtx) aoFileCommand(path string, args []Word, spec flagSpec) string {
	a, r := parseFlags(path, args, spec)
	if r != "" {
		return r
	}
	if len(a.Pos) != 1 {
		return fmt.Sprintf("'%s' 는 파일 하나만 허용", path)
	}
	if r := c.j.checkPath(a.Pos[0].Text, c.cwd, secretAlways); r != "" {
		return r
	}
	for _, f := range a.values("--out") {
		if r := c.j.artifactTarget(f.Value.Text, c.cwd); r != "" {
			return r
		}
	}
	return ""
}

// aoBrowser allows the ao browser commands on the session's own browser
// panel, not the developer's Chrome, sign-ins or secrets.
func (c *pieceCtx) aoBrowser(args []Word) string {
	if len(args) == 0 || strings.HasPrefix(args[0].Text, "-") {
		return "'ao browser' 는 하위 명령 없이 허용하지 않음"
	}
	sub := args[0].Text
	if why, ok := aoBrowserDenied[sub]; ok {
		return fmt.Sprintf("'ao browser %s' 는 %s", sub, why)
	}
	a, r := parseFlags("ao browser "+sub, args[1:], aoBrowserSpec)
	if r != "" {
		return r
	}
	for _, w := range a.Pos {
		if localURL(w.Text) {
			return fmt.Sprintf("'ao browser %s %s' 는 로컬 파일을 연다", sub, w.Text)
		}
	}
	switch sub {
	case "screenshot":
		for _, w := range a.Pos {
			if r := c.j.artifactTarget(w.Text, c.cwd); r != "" {
				return r
			}
		}
		return ""
	case "batch":
		if len(a.Pos) > 0 && a.Pos[0].Text != "-" {
			return "'ao browser batch' 의 단계 파일은 내용을 볼 수 없어 묻는다"
		}
		steps := ""
		for _, f := range a.values("--steps") {
			steps += f.Value.Text + "\n"
		}
		if c.stdin != nil {
			steps += c.stdin.Body
			c.stdinOK = true
		}
		return c.browserSteps(steps)
	}
	if !aoBrowserCommands[sub] {
		return fmt.Sprintf("'ao browser %s' 는 자동 허용 목록에 없음", sub)
	}
	return ""
}

// localURL reports a URL that opens a local file in the browser.
func localURL(s string) bool {
	s = strings.ToLower(s)
	return strings.HasPrefix(s, "file:") || strings.HasPrefix(s, "view-source:file:")
}

// aoBrowserCommands are the ao browser commands a worker may run.
var aoBrowserCommands = map[string]bool{
	"act": true, "check": true, "click": true, "console": true, "dblclick": true, "dialog": true,
	"drag": true, "errors": true, "fill": true, "focus": true, "frame": true, "get": true,
	"highlight": true, "hover": true, "network": true, "open": true, "press": true,
	"screenshot": true, "scroll": true, "scrollintoview": true, "select": true, "snapshot": true,
	"status": true, "tab": true, "tabs": true, "type": true, "uncheck": true, "unhighlight": true,
	"wait": true, "batch": true,
}

// browserSteps checks the steps of an ao browser batch, one command line
// each; a JSON array asks since its steps are not read here.
func (c *pieceCtx) browserSteps(steps string) string {
	for _, line := range strings.Split(steps, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			return "'ao browser batch' 의 JSON 단계는 하나씩 보지 않아 묻는다"
		}
		f := strings.Fields(line)
		if why, ok := aoBrowserDenied[f[0]]; ok {
			return fmt.Sprintf("'ao browser batch' 의 '%s' 단계는 %s", f[0], why)
		}
		if !aoBrowserCommands[f[0]] || f[0] == "batch" {
			return fmt.Sprintf("'ao browser batch' 의 '%s' 단계는 자동 허용 목록에 없음", f[0])
		}
		for _, p := range f[1:] {
			p = strings.Trim(p, `"'`)
			if localURL(p) {
				return fmt.Sprintf("'ao browser batch' 의 '%s' 단계는 로컬 파일을 연다", f[0])
			}
			if f[0] == "screenshot" && !strings.HasPrefix(p, "-") {
				if r := c.j.artifactTarget(p, c.cwd); r != "" {
					return r
				}
			}
		}
	}
	return ""
}
