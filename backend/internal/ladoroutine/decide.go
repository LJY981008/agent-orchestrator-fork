// Package ladoroutine decides whether a LADO execution worker's tool request
// is one of the routine commands it runs all the time (its own ao commands,
// reads, builds, tests and lints in its worktree, writes to its artifact
// folder) and so needs no approval (#196). Everything it does not know asks:
// the decision falls to the developer whenever a command is ambiguous.
//
// The list lives here, in code, and the tests pin it. A project can turn the
// auto-approval off or add extra commands (domain.LadoRoutineSettings); an
// extra command gets the same flag and path checks.
package ladoroutine

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// MaxCommandBytes bounds the command Decide splits; a longer one asks.
const MaxCommandBytes = 256 << 10

// Tool names of the requests Decide knows. An empty Tool is a command.
const (
	ToolBash      = "Bash"
	ToolWrite     = "Write"
	ToolEdit      = "Edit"
	ToolMultiEdit = "MultiEdit"
)

// fileWriteTools write the file at Input.Path.
var fileWriteTools = map[string]bool{ToolWrite: true, ToolEdit: true, ToolMultiEdit: true}

// AOMCPTools are the ao MCP tools a worker may call without approval: its
// report and reads of its own session, PR and reviews.
var AOMCPTools = []string{"mcp__ao__report", "mcp__ao__pr_status", "mcp__ao__session_get", "mcp__ao__review_list"}

// AllowedEnv are the NAME=value prefixes a command may carry. They change
// output or the build target, never which program runs or what it loads.
var AllowedEnv = []string{"CI", "NO_COLOR", "FORCE_COLOR", "LANG", "LC_ALL", "TZ", "GOTOOLCHAIN", "GOOS", "GOARCH", "CGO_ENABLED", "NODE_ENV"}

// Input is one request to decide.
type Input struct {
	// Tool is the tool name: "" or ToolBash for a command, ToolWrite,
	// ToolEdit, ToolMultiEdit for a file write, an AOMCPTools name, or any
	// other tool, which asks.
	Tool string
	// Command is the shell command of a command request.
	Command string
	// Path is the file a file write tool writes.
	Path string
	// Cwd is where the command runs; empty means Worktree.
	Cwd string
	// Worktree is the worker's worktree, an absolute path.
	Worktree string
	// ArtifactDir is the worker's artifact folder, an absolute path; empty
	// means the worker has none and artifact writes ask.
	ArtifactDir string
	// Settings are the project's routine settings.
	Settings domain.LadoRoutineSettings
}

// Decision is Decide's answer.
type Decision struct {
	// Allow says the request runs without approval.
	Allow bool
	// Category is the list the request matched when Allow, or the list the
	// command belongs to when known, else empty.
	Category domain.LadoRoutineCategory
	// Reason says, for the developer, why the request was not allowed.
	Reason string
}

func allow(c domain.LadoRoutineCategory) Decision { return Decision{Allow: true, Category: c} }

func askf(c domain.LadoRoutineCategory, format string, args ...any) Decision {
	return Decision{Category: c, Reason: fmt.Sprintf(format, args...)}
}

// Decide decides one request. It never fails: anything it cannot judge asks
// with a reason.
func Decide(in Input) Decision {
	if in.Settings.Disabled {
		return askf("", "이 프로젝트는 자동 허용을 껐음")
	}
	switch {
	case in.Tool == "" || in.Tool == ToolBash:
		return decideCommand(in)
	case fileWriteTools[in.Tool]:
		return decideFileWrite(in)
	case contains(AOMCPTools, in.Tool):
		return allow(domain.LadoRoutineAOSelf)
	}
	return askf("", "도구 '%s' 는 자동 허용 목록에 없음", in.Tool)
}

// judge holds the resolved folders of one decision.
type judge struct {
	worktree  string
	artifacts string
	extras    [][]string
	// timeoutDepth is how many timeout wrappers the piece being judged is
	// inside (ruleTimeout).
	timeoutDepth int
}

func newJudge(in Input) (*judge, string) {
	if !filepath.IsAbs(in.Worktree) {
		return nil, "워크트리 경로를 모름"
	}
	wt, ok := resolvePath(in.Worktree, "/")
	if !ok || wt == "" {
		return nil, "워크트리 폴더가 없음"
	}
	j := &judge{worktree: wt}
	if in.ArtifactDir != "" && filepath.IsAbs(in.ArtifactDir) {
		j.artifacts, _ = resolvePath(in.ArtifactDir, "/")
	}
	for _, c := range in.Settings.Normalized().ExtraCommands {
		if f := strings.Fields(c); len(f) > 0 {
			j.extras = append(j.extras, f)
		}
	}
	return j, ""
}

func decideFileWrite(in Input) Decision {
	c := domain.LadoRoutineArtifactWrite
	j, reason := newJudge(in)
	if reason != "" {
		return askf(c, "%s", reason)
	}
	if strings.TrimSpace(in.Path) == "" {
		return askf(c, "쓸 파일 경로가 없음")
	}
	if r := j.artifactTarget(in.Path, j.worktree); r != "" {
		return askf(c, "%s", r)
	}
	return allow(c)
}

// artifactTarget checks a path a command or tool writes: it must be in the
// artifact folder after resolving links, outside its version history, and
// not look like a secret.
func (j *judge) artifactTarget(p, cwd string) string {
	if j.artifacts == "" {
		return "산출물 폴더를 모름"
	}
	r, _ := resolvePath(p, cwd)
	if r == "" {
		return fmt.Sprintf("'%s' 는 끊어진 심볼릭 링크", p)
	}
	if !within(r, j.artifacts) {
		return fmt.Sprintf("'%s' 는 산출물 폴더 밖이라 쓰기를 묻는다", p)
	}
	if within(r, filepath.Join(j.artifacts, ".versions")) {
		return fmt.Sprintf("'%s' 는 산출물 버전 기록 폴더", p)
	}
	if secretPath(p, r) {
		return fmt.Sprintf("'%s' 는 비밀 파일 이름", p)
	}
	return ""
}

// secretMode says when a path argument gets the secret check.
type secretMode int

const (
	// secretNever: the command shows names only (ls, find).
	secretNever secretMode = iota
	// secretIfExists: the command may read the file (build tools).
	secretIfExists
	// secretAlways: the command reads the file (cat, grep).
	secretAlways
)

// checkPath checks a path argument: inside the worktree or the artifact
// folder after resolving links, and not a secret per mode. It returns the
// reason to ask, or "".
func (j *judge) checkPath(p, cwd string, mode secretMode) string {
	if p == "" || p == "-" || p == "/dev/null" {
		return ""
	}
	r, exists := resolvePath(p, cwd)
	if r == "" {
		return fmt.Sprintf("'%s' 는 끊어진 심볼릭 링크라 가리키는 곳을 모름", p)
	}
	if !within(r, j.worktree) && !within(r, j.artifacts) {
		return fmt.Sprintf("'%s' 는 워크트리·산출물 폴더 밖 (심볼릭 링크를 따라간 뒤)", p)
	}
	switch mode {
	case secretAlways:
		if secretPath(p, r) {
			return fmt.Sprintf("'%s' 는 비밀 파일로 보여 읽기를 묻는다", p)
		}
	case secretIfExists:
		if exists && secretPath(p, r) {
			return fmt.Sprintf("'%s' 는 비밀 파일로 보여 읽기를 묻는다", p)
		}
	}
	return ""
}

func (j *judge) checkPaths(words []Word, cwd string, mode secretMode) string {
	for _, w := range words {
		if r := j.checkPath(w.Text, cwd, mode); r != "" {
			return r
		}
	}
	return ""
}

// categoryRank orders categories for a compound command: the decision
// reports the strongest one.
var categoryRank = map[domain.LadoRoutineCategory]int{
	domain.LadoRoutineRead:          1,
	domain.LadoRoutineAOSelf:        2,
	domain.LadoRoutineBuildTest:     3,
	domain.LadoRoutineArtifactWrite: 4,
	domain.LadoRoutineExtra:         5,
}

func decideCommand(in Input) Decision {
	j, reason := newJudge(in)
	if reason != "" {
		return askf("", "%s", reason)
	}
	cwd := j.worktree
	start := in.Worktree
	if in.Cwd != "" {
		if !filepath.IsAbs(in.Cwd) {
			return askf("", "작업 폴더가 절대 경로가 아님")
		}
		c, ok := resolvePath(in.Cwd, "/")
		if !ok || !within(c, j.worktree) {
			return askf("", "작업 폴더가 워크트리 밖")
		}
		cwd = c
		start = in.Cwd
	}
	linked := filepath.Clean(start) != cwd
	if strings.TrimSpace(in.Command) == "" {
		return askf("", "빈 명령")
	}
	if len(in.Command) > MaxCommandBytes {
		return askf("", "명령이 너무 길어 판정하지 않음")
	}
	pieces, err := SplitCommand(in.Command)
	if err != nil {
		return askf("", "명령을 안전하게 나눌 수 없음: %s", err.Error())
	}
	var best domain.LadoRoutineCategory
	for i := range pieces {
		p := &pieces[i]
		if isCd(p) {
			if r := cdRuns(pieces, i); r != "" {
				return askf("", "%s", r)
			}
			next, viaLink, r := j.cd(p, cwd, linked)
			if r != "" {
				return askf("", "%s", r)
			}
			cwd, linked = next, viaLink
			continue
		}
		pipeToAO := p.Op == "|" && i+1 < len(pieces) && pipesToAO(pieces[i+1].Words)
		c, r := j.piece(p, cwd, pipeToAO)
		if r != "" {
			return askf(c, "%s", r)
		}
		if categoryRank[c] > categoryRank[best] {
			best = c
		}
	}
	if best == "" {
		best = domain.LadoRoutineRead
	}
	return allow(best)
}

func isCd(p *Piece) bool {
	return len(p.Words) > 0 && p.Words[0].Text == "cd" && !p.Words[0].Quoted
}

// cdRuns checks that the pieces after the cd at i run only in its folder. A
// cd that starts a list always runs. One after "&&" may be skipped, so
// everything after it must be skipped with it: "&&" and pipes to the end. One
// after "||", or in a pipe, leaves the folder unknown.
func cdRuns(pieces []Piece, i int) string {
	before := ""
	if i > 0 {
		before = pieces[i-1].Op
	}
	if before == "|" || before == "||" || pieces[i].Op == "|" || pieces[i].Op == "||" {
		return "파이프·'||' 와 섞인 cd 는 작업 폴더를 알 수 없음"
	}
	if before != "&&" {
		return ""
	}
	for _, p := range pieces[i:] {
		if p.Op != "&&" && p.Op != "|" && p.Op != "" {
			return "'&&' 뒤의 cd 는 실행되지 않을 수 있어, 그 뒤가 끝까지 '&&' 로 이어질 때만 작업 폴더를 알 수 있음"
		}
	}
	return ""
}

// cd checks "cd DIR": an existing folder in the worktree. linked says the
// shell's $PWD may name cwd through a symbolic link; the shell takes ".."
// from $PWD, not from the real folder, so the two together ask. It returns
// the real folder and linked for the pieces after it.
func (j *judge) cd(p *Piece, cwd string, linked bool) (string, bool, string) {
	if len(p.Env) > 0 || len(p.Redirects) > 0 || p.Stdin != nil {
		return "", false, "cd 에 변수·리다이렉트가 붙음"
	}
	if len(p.Words) != 2 || p.Words[1].Expanded || strings.HasPrefix(p.Words[1].Text, "-") {
		return "", false, "cd 는 폴더 하나만 허용"
	}
	dir := p.Words[1].Text
	r, exists := resolvePath(dir, cwd)
	if r == "" || !exists || !within(r, j.worktree) || !isDir(r) {
		return "", false, fmt.Sprintf("cd '%s' 는 워크트리 안의 있는 폴더가 아님", dir)
	}
	if secretPath(r) {
		return "", false, fmt.Sprintf("cd '%s' 는 비밀 폴더로 보임", dir)
	}
	if filepath.IsAbs(dir) {
		linked = filepath.Clean(dir) != r
	} else {
		linked = linked || filepath.Join(cwd, dir) != r
	}
	if linked && contains(strings.Split(filepath.ToSlash(dir), "/"), "..") {
		return "", false, fmt.Sprintf("심볼릭 링크를 거친 cd '%s' 는 셸이 '..' 를 다르게 읽어 작업 폴더를 알 수 없음", dir)
	}
	return r, linked, ""
}

// pieceCtx is one simple command being judged.
type pieceCtx struct {
	j    *judge
	name string
	args []Word
	cwd  string
	// stdin is the piece's here-document; a rule that reads one as data
	// sets stdinOK.
	stdin   *Heredoc
	stdinOK bool
	// pipeToAO is set when the piece pipes its output to an ao command,
	// out of its timeout and ao lado heavy wrappers (pipesToAO).
	pipeToAO bool
	// substOK is set by a rule that takes a "$(cat <<'EOF' ...)" word as
	// data (ao report's note).
	substOK bool
}

// rule judges a command's arguments. It returns the category and "" to
// allow, or a reason to ask. known=false means the built-in list does not
// take this form (an unknown subcommand, a script or mode off the list) and
// the project's extra commands may still match it; a reason with
// known=false is what the developer sees when no extra command matches.
// known=true with a reason is a refusal no extra command passes: a denied
// flag, a path outside the worktree, a secret file.
type rule func(c *pieceCtx) (cat domain.LadoRoutineCategory, reason string, known bool)

// dangerReasons name why some well-known commands always ask.
var dangerReasons = map[string]string{
	"rm":      "되돌릴 수 없는 삭제",
	"rmdir":   "삭제",
	"mv":      "파일 옮기기·덮어쓰기",
	"curl":    "외부로 보내기·받기",
	"wget":    "외부에서 받기",
	"ssh":     "원격 접속",
	"scp":     "원격 복사",
	"rsync":   "원격·파일 복사",
	"psql":    "DB 접속(운영 DB 쓰기 가능)",
	"mysql":   "DB 접속(운영 DB 쓰기 가능)",
	"sqlite3": "DB 쓰기 가능",
	"docker":  "컨테이너·운영 환경 조작",
	"kubectl": "운영 환경 조작",
	"sudo":    "권한 올리기",
	"eval":    "임의 셸 실행",
	"env":     "임의 명령 실행",
	"xargs":   "임의 명령 실행",
	"bash":    "임의 셸 실행",
	"sh":      "임의 셸 실행",
	"zsh":     "임의 셸 실행",
	"python":  "임의 코드 실행",
	"python3": "임의 코드 실행",
	"node":    "임의 코드 실행",
	"gh":      "GitHub 쓰기 가능",
	"glab":    "GitLab 쓰기 가능",
}

// piece judges one simple command in cwd.
func (j *judge) piece(p *Piece, cwd string, pipeToAO bool) (domain.LadoRoutineCategory, string) {
	for _, e := range p.Env {
		name, _, _ := strings.Cut(e.Text, "=")
		if !contains(AllowedEnv, name) {
			return "", fmt.Sprintf("환경 변수 '%s' 앞붙이는 허용 목록 밖 (실행할 프로그램·설정을 바꿀 수 있음)", name)
		}
	}
	if len(p.Words) == 0 {
		return "", "변수 대입만 있는 조각은 셸 상태를 바꿔 묻는다"
	}
	head := p.Words[0]
	if head.Expanded || head.HeredocSubst {
		return "", "명령 이름이 변수"
	}
	c := &pieceCtx{j: j, name: head.Text, args: p.Words[1:], cwd: cwd, stdin: p.Stdin, pipeToAO: pipeToAO}
	offList := ""
	if r, ok := rules[head.Text]; ok && !strings.Contains(head.Text, "/") {
		cat, reason, known := r(c)
		if known {
			if reason != "" {
				return cat, reason
			}
			return cat, c.finish()
		}
		offList = reason
		// The rule may have marked what it read; the extra commands judge
		// afresh.
		*c = pieceCtx{j: j, name: head.Text, args: p.Words[1:], cwd: cwd, stdin: p.Stdin, pipeToAO: pipeToAO}
	}
	// Not a built-in form: the project's extra commands.
	if cat, reason, matched := j.extra(c, p.Words); matched {
		if reason != "" {
			return cat, reason
		}
		return cat, c.finish()
	}
	if offList != "" {
		return "", offList
	}
	if why, ok := dangerReasons[domain.LadoCommandName(head.Text)]; ok {
		return "", fmt.Sprintf("'%s' 는 %s 라 묻는다", head.Text, why)
	}
	if _, ok := rules[head.Text]; ok {
		return "", fmt.Sprintf("'%s' 의 이 모양은 자동 허용 목록에 없음", strings.Join(wordTexts(p.Words, 2), " "))
	}
	return "", fmt.Sprintf("'%s' 는 자동 허용 목록에 없음", head.Text)
}

// finish checks what the rule did not take: a here-document and
// substitution words.
func (c *pieceCtx) finish() string {
	if c.stdin != nil && !c.stdinOK {
		return fmt.Sprintf("'%s' 에 here-document 입력은 허용하지 않음", c.name)
	}
	if !c.substOK {
		for _, w := range c.args {
			if w.HeredocSubst {
				return "'$(cat <<...)' 치환은 ao report 의 글에서만 허용"
			}
		}
	}
	return ""
}

func wordTexts(ws []Word, n int) []string {
	var out []string
	for i, w := range ws {
		if i >= n {
			break
		}
		out = append(out, w.Text)
	}
	return out
}

// genericDenied are flags an extra command may not carry: they write files
// or run other programs in most tools.
var genericDenied = []string{"-o", "--output", "--out", "--outfile", "--output-file", "--outputFile", "-i", "--in-place", "-w", "--write", "--exec", "-exec", "--config", "--rcfile", "--init-script", "-I", "--include-path"}

// extra matches the project's extra commands: the command's words start with
// the extra command's words, and the rest pass the generic checks.
func (j *judge) extra(c *pieceCtx, words []Word) (domain.LadoRoutineCategory, string, bool) {
	cat := domain.LadoRoutineExtra
	for _, e := range j.extras {
		if len(words) < len(e) {
			continue
		}
		match := true
		for i, ew := range e {
			if words[i].Expanded || words[i].HeredocSubst || words[i].Text != ew {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		return cat, j.checkToolArgs(words[len(e):], c.cwd), true
	}
	return "", "", false
}
