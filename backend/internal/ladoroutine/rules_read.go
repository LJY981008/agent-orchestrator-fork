package ladoroutine

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

const read = domain.LadoRoutineRead

// fileReader is a rule for a command that reads the files it is given.
func fileReader(spec flagSpec, mode secretMode) rule {
	return func(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
		a, r := parseFlags(c.name, c.args, spec)
		if r != "" {
			return read, r, true
		}
		return read, c.j.checkPaths(a.Pos, c.cwd, mode), true
	}
}

var (
	catSpec  = flagSpec{noArg: []string{"-n", "-b", "-A", "-v", "-e", "-t", "-s", "-E", "-T", "--number", "--show-all"}}
	headSpec = flagSpec{noArg: []string{"-q", "-v", "--quiet", "--silent", "--verbose"}, withArg: []string{"-n", "-c", "--lines", "--bytes"}, numeric: true}
	wcSpec   = flagSpec{noArg: []string{"-l", "-w", "-c", "-m", "-L", "--lines", "--words", "--bytes", "--chars"}}
	lsSpec   = flagSpec{noArg: []string{"-l", "-a", "-A", "-h", "-R", "-1", "-t", "-r", "-S", "-d", "-F", "-i", "-s", "-p", "--all", "--almost-all", "--human-readable"}}
	statSpec = flagSpec{noArg: []string{"-t", "--terse"}, withArg: []string{"-c", "--format", "--printf"}}
	fileSpec = flagSpec{noArg: []string{"-b", "-i", "--brief", "--mime"}}
	sortSpec = flagSpec{
		noArg:   []string{"-n", "-r", "-u", "-h", "-V", "-f", "-b", "-s", "-g", "-M", "-z", "--numeric-sort", "--reverse", "--unique"},
		withArg: []string{"-k", "-t", "--key", "--field-separator"},
		denied: map[string]string{
			"-o": "결과를 파일에 쓰는 플래그", "--output": "결과를 파일에 쓰는 플래그",
			"-T": "임시 파일 폴더를 바꾸는 플래그", "--temporary-directory": "임시 파일 폴더를 바꾸는 플래그",
			"--compress-program": "다른 프로그램을 실행하는 플래그", "--files0-from": "파일 목록을 읽는 플래그",
		},
	}
	uniqSpec = flagSpec{noArg: []string{"-c", "-d", "-u", "-i", "--count", "--repeated", "--unique", "--ignore-case"}, withArg: []string{"-f", "-s", "-w"}}
)

func init() {
	// cat may print a here-document: data to stdout.
	rules["cat"] = withStdin(fileReader(catSpec, secretAlways))
	rules["head"] = fileReader(headSpec, secretAlways)
	rules["tail"] = fileReader(headSpec, secretAlways)
	rules["wc"] = fileReader(wcSpec, secretAlways)
	rules["ls"] = fileReader(lsSpec, secretNever)
	rules["stat"] = fileReader(statSpec, secretNever)
	rules["file"] = fileReader(fileSpec, secretNever)
	rules["sort"] = fileReader(sortSpec, secretAlways)
	rules["uniq"] = ruleUniq
	rules["echo"] = ruleEcho
	rules["pwd"] = rulePwd
	rules["find"] = ruleFind
	rules["rg"] = ruleRg
	rules["grep"] = ruleGrep
	rules["sed"] = ruleSed
	rules["jq"] = ruleJq
	rules["git"] = ruleGit
}

// withStdin lets cat read a here-document only when it pipes the text to an
// ao command: "cat <<'EOF' | ao lado knowledge write ...".
func withStdin(r rule) rule {
	return func(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
		c.stdinOK = c.pipeToAO
		return r(c)
	}
}

func ruleUniq(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
	a, r := parseFlags(c.name, c.args, uniqSpec)
	if r != "" {
		return read, r, true
	}
	if len(a.Pos) > 1 {
		return read, "'uniq' 의 둘째 인자는 결과를 쓰는 파일이라 묻는다", true
	}
	return read, c.j.checkPaths(a.Pos, c.cwd, secretAlways), true
}

func ruleEcho(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
	return read, "", true
}

func rulePwd(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
	if len(c.args) > 0 {
		return read, "'pwd' 에 인자가 붙음", true
	}
	return read, "", true
}

// find

var findNoArg = []string{
	"-print", "-print0", "-prune", "-o", "-or", "-a", "-and", "-not", "!", "(", ")", ",",
	"-empty", "-true", "-false", "-readable", "-writable", "-executable", "-depth", "-xdev", "-mount", "-quit", "-ls",
}

var findWithArg = []string{
	"-name", "-iname", "-path", "-ipath", "-wholename", "-iwholename", "-type", "-xtype", "-maxdepth", "-mindepth",
	"-size", "-mtime", "-mmin", "-atime", "-amin", "-ctime", "-cmin", "-regex", "-iregex", "-regextype",
	"-perm", "-user", "-group", "-uid", "-gid", "-links", "-printf", "-newer", "-anewer", "-cnewer", "-samefile",
}

var findDenied = map[string]string{
	"-exec": "다른 명령을 실행하는 플래그", "-execdir": "다른 명령을 실행하는 플래그",
	"-ok": "다른 명령을 실행하는 플래그", "-okdir": "다른 명령을 실행하는 플래그",
	"-delete": "파일을 지우는 플래그",
	"-fprint": "파일에 쓰는 플래그", "-fprint0": "파일에 쓰는 플래그", "-fprintf": "파일에 쓰는 플래그", "-fls": "파일에 쓰는 플래그",
	"-L": "심볼릭 링크를 따라가는 플래그", "-follow": "심볼릭 링크를 따라가는 플래그",
}

func ruleFind(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
	i := 0
	var starts []Word
	for ; i < len(c.args); i++ {
		t := c.args[i].Text
		if strings.HasPrefix(t, "-") || t == "!" || t == "(" {
			break
		}
		starts = append(starts, c.args[i])
	}
	if r := c.j.checkPaths(starts, c.cwd, secretNever); r != "" {
		return read, r, true
	}
	for ; i < len(c.args); i++ {
		t := c.args[i].Text
		if why, ok := findDenied[t]; ok {
			return read, deniedReason("find", t, why), true
		}
		switch {
		case contains(findNoArg, t):
		case contains(findWithArg, t):
			if i+1 >= len(c.args) {
				return read, fmt.Sprintf("'find %s' 의 값이 없음", t), true
			}
			i++
			switch t {
			case "-newer", "-anewer", "-cnewer", "-samefile":
				if r := c.j.checkPath(c.args[i].Text, c.cwd, secretNever); r != "" {
					return read, r, true
				}
			}
		default:
			return read, fmt.Sprintf("'find %s' 는 허용 목록에 없는 식", t), true
		}
	}
	return read, "", true
}

// rg and grep: the first positional is the pattern, unless a pattern flag
// gave it; a pattern is never a path (C11).

var rgSpec = flagSpec{
	noArg: []string{
		"-n", "-N", "-i", "-S", "-s", "-l", "-c", "-w", "-x", "-F", "-v", "-o", "-H", "-I", "-U", "-P", "-q", "-a", "-0",
		"--count", "--count-matches", "--files", "--files-with-matches", "--files-without-match", "--only-matching",
		"--no-heading", "--heading", "--with-filename", "--no-filename", "--line-number", "--no-line-number",
		"--column", "--no-column", "--multiline", "--pcre2", "--json", "--vimgrep", "--quiet", "--ignore-case",
		"--smart-case", "--case-sensitive", "--word-regexp", "--line-regexp", "--fixed-strings", "--invert-match",
		"--text", "--stats", "--trim", "--null", "--no-messages", "--no-config", "--sort-files",
	},
	withArg: []string{
		"-e", "-g", "-t", "-T", "-A", "-B", "-C", "-m", "-d", "-M", "-f",
		"--regexp", "--glob", "--iglob", "--type", "--type-not", "--after-context", "--before-context", "--context",
		"--max-count", "--max-depth", "--max-columns", "--max-filesize", "--sort", "--sortr", "--color", "--file",
	},
	denied: map[string]string{
		"--pre": "검색 전에 다른 프로그램을 실행하는 플래그", "--pre-glob": "검색 전에 다른 프로그램을 실행하는 플래그",
		"--hidden": "숨김 파일(.env 등)까지 읽어 비밀이 섞일 수 있는 플래그",
		"-u":       "무시 규칙·숨김 파일을 끄는 플래그", "--unrestricted": "무시 규칙·숨김 파일을 끄는 플래그",
		"--no-ignore": "무시 규칙을 꺼 비밀 파일까지 읽는 플래그", "--no-ignore-vcs": "무시 규칙을 꺼 비밀 파일까지 읽는 플래그",
		"--no-ignore-parent": "무시 규칙을 끄는 플래그", "--no-ignore-dot": "무시 규칙을 끄는 플래그",
		"--no-ignore-global": "무시 규칙을 끄는 플래그", "--no-ignore-files": "무시 규칙을 끄는 플래그",
		"--no-ignore-exclude": "무시 규칙을 끄는 플래그", "--ignore-file": "무시 규칙 파일을 읽는 플래그",
		"-L": "심볼릭 링크를 따라가는 플래그", "--follow": "심볼릭 링크를 따라가는 플래그",
		"-z": "압축 파일을 다른 프로그램으로 푸는 플래그", "--search-zip": "압축 파일을 다른 프로그램으로 푸는 플래그",
	},
}

var grepSpec = flagSpec{
	noArg: []string{
		"-n", "-i", "-l", "-L", "-c", "-v", "-w", "-x", "-o", "-h", "-H", "-E", "-F", "-G", "-P", "-s", "-q", "-a", "-I", "-b", "-T", "-Z", "-z",
		"--line-number", "--ignore-case", "--files-with-matches", "--files-without-match", "--count", "--invert-match",
		"--word-regexp", "--line-regexp", "--only-matching", "--no-filename", "--with-filename", "--extended-regexp",
		"--fixed-strings", "--basic-regexp", "--perl-regexp", "--no-messages", "--quiet", "--silent", "--text",
	},
	withArg: []string{"-e", "-f", "-m", "-A", "-B", "-C", "--regexp", "--file", "--max-count", "--after-context", "--before-context", "--context", "--color", "--colour", "--label"},
	denied: map[string]string{
		"-r": "폴더를 재귀로 읽어 비밀 파일이 섞일 수 있는 플래그", "-R": "폴더를 재귀로 읽고 링크를 따라가는 플래그",
		"--recursive": "폴더를 재귀로 읽는 플래그", "--dereference-recursive": "폴더를 재귀로 읽고 링크를 따라가는 플래그",
		"-d": "폴더 읽기 방식을 바꾸는 플래그", "--directories": "폴더 읽기 방식을 바꾸는 플래그",
		"-D": "장치 읽기 방식을 바꾸는 플래그", "--devices": "장치 읽기 방식을 바꾸는 플래그",
	},
}

// rgIncludes checks rg's file filters. A filter that includes files also
// brings back the hidden and ignored ones it matches: -g '.env', and just as
// well -g '*.ts' or -t ts for .env.ts. So only filters that leave files out
// pass, unless rg prints names only (--files).
func rgIncludes(a parsedArgs) string {
	if a.has("--files") {
		return ""
	}
	for _, f := range a.Flags {
		switch f.Name {
		case "-g", "--glob", "--iglob":
			if !strings.HasPrefix(f.Value.Text, "!") {
				return fmt.Sprintf("'rg %s %s' 는 숨김·무시된 파일(.env 등)까지 읽을 수 있음 (제외 glob '!…' 만 허용)", f.Name, clip(f.Value.Text, 80))
			}
		case "-t", "--type":
			return fmt.Sprintf("'rg %s %s' 는 그 종류의 숨김 파일(.env.ts 등)까지 읽을 수 있음", f.Name, clip(f.Value.Text, 80))
		}
	}
	return ""
}

// searcher judges rg, grep and their pattern files.
func searcher(spec flagSpec, files string) rule {
	return func(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
		a, r := parseFlags(c.name, c.args, spec)
		if r != "" {
			return read, r, true
		}
		if c.name == "rg" {
			if r := rgIncludes(a); r != "" {
				return read, r, true
			}
		}
		for _, f := range a.values("-f", "--file") {
			// rg reads "-f=FILE" as FILE, grep as "=FILE": check both.
			for _, p := range []string{f.Value.Text, strings.TrimPrefix(f.Value.Text, "=")} {
				if r := c.j.checkPath(p, c.cwd, secretAlways); r != "" {
					return read, r, true
				}
			}
		}
		pos := a.Pos
		if !a.has("-e", "--regexp", "-f", "--file") && (files == "" || !a.has(files)) {
			if len(pos) == 0 {
				return read, fmt.Sprintf("'%s' 의 검색 패턴이 없음", c.name), true
			}
			pos = pos[1:]
		}
		return read, c.j.checkPaths(pos, c.cwd, secretAlways), true
	}
}

var (
	ruleRg   = searcher(rgSpec, "--files")
	ruleGrep = searcher(grepSpec, "")
)

// sed: only -n with address+p scripts, so it prints and never writes or
// runs anything (no w, e, s///e, -i).

var sedSpec = flagSpec{
	noArg:   []string{"-n", "-E", "-r", "-s", "-u", "-z", "--quiet", "--silent", "--regexp-extended", "--separate", "--unbuffered", "--null-data"},
	withArg: []string{"-e", "--expression"},
	denied: map[string]string{
		"-i": "파일을 고쳐 쓰는 플래그", "--in-place": "파일을 고쳐 쓰는 플래그",
		"-f": "스크립트 파일을 읽는 플래그", "--file": "스크립트 파일을 읽는 플래그",
	},
}

func ruleSed(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
	a, r := parseFlags(c.name, c.args, sedSpec)
	if r != "" {
		return read, r, true
	}
	if !a.has("-n", "--quiet", "--silent") {
		return read, "'sed' 는 -n 과 주소+p 스크립트만 허용 (그 밖의 sed 는 파일을 쓰거나 명령을 실행할 수 있음)", true
	}
	var scripts []string
	pos := a.Pos
	if e := a.values("-e", "--expression"); len(e) > 0 {
		for _, f := range e {
			scripts = append(scripts, f.Value.Text)
		}
	} else {
		if len(pos) == 0 {
			return read, "'sed' 스크립트가 없음", true
		}
		scripts = append(scripts, pos[0].Text)
		pos = pos[1:]
	}
	for _, s := range scripts {
		if !sedPrintOnly(s) {
			return read, fmt.Sprintf("sed 스크립트 '%s' 는 주소+p 모양이 아님 (w·e·s 등 쓰기·실행 명령은 묻는다)", clip(s, 80)), true
		}
	}
	return read, c.j.checkPaths(pos, c.cwd, secretAlways), true
}

// sedPrintOnly reports a script made only of "[addr[,addr]][!]p" commands
// separated by ";" or newlines.
func sedPrintOnly(s string) bool {
	i := 0
	n := 0
	skip := func() {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == ';' || s[i] == '\n') {
			i++
		}
	}
	for {
		skip()
		if i >= len(s) {
			return n > 0
		}
		if !sedAddr(s, &i, false) {
			return false
		}
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i < len(s) && s[i] == ',' {
			i++
			for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
				i++
			}
			if !sedAddr(s, &i, true) {
				return false
			}
		}
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i < len(s) && s[i] == '!' {
			i++
		}
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) || s[i] != 'p' {
			return false
		}
		i++
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i < len(s) && s[i] != ';' && s[i] != '\n' {
			return false
		}
		n++
	}
}

// sedAddr reads an optional address at *i: N, N~M, $, /re/[I]; and, as the
// second address, +N or ~N.
func sedAddr(s string, i *int, second bool) bool {
	if *i >= len(s) {
		return true
	}
	switch c := s[*i]; {
	case c >= '0' && c <= '9':
		for *i < len(s) && s[*i] >= '0' && s[*i] <= '9' {
			*i++
		}
		if *i < len(s) && s[*i] == '~' {
			*i++
			return sedDigits(s, i)
		}
		return true
	case c == '$':
		*i++
		return true
	case (c == '+' || c == '~') && second:
		*i++
		return sedDigits(s, i)
	case c == '/':
		*i++
		bracket := false
		for *i < len(s) {
			switch s[*i] {
			case '\\':
				if *i+1 >= len(s) || s[*i+1] == '\n' {
					return false
				}
				*i += 2
				continue
			case '[':
				bracket = true
			case ']':
				bracket = false
			case '\n':
				return false
			case '/':
				if bracket {
					// Whether "/" ends the address inside brackets depends
					// on the sed; do not guess.
					return false
				}
				*i++
				if *i < len(s) && (s[*i] == 'I' || s[*i] == 'M') {
					*i++
				}
				return true
			}
			*i++
		}
		return false
	}
	return true
}

func sedDigits(s string, i *int) bool {
	start := *i
	for *i < len(s) && s[*i] >= '0' && s[*i] <= '9' {
		*i++
	}
	return *i > start
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// jq

var jqSpec = flagSpec{
	noArg:   []string{"-r", "-c", "-e", "-s", "-S", "-j", "-n", "-M", "-C", "-a", "--raw-output", "--compact-output", "--slurp", "--sort-keys", "--tab", "--exit-status", "--null-input", "--join-output", "--ascii-output", "--monochrome-output"},
	withArg: []string{"--indent"},
	denied: map[string]string{
		"--slurpfile": "다른 파일을 읽는 플래그", "--rawfile": "다른 파일을 읽는 플래그",
		"-f": "필터 파일을 읽는 플래그", "--from-file": "필터 파일을 읽는 플래그",
		"-L": "모듈을 읽는 플래그",
	},
}

// jqReaches matches the words with which a jq filter reads something other
// than its input: the environment (env, $ENV) and module files (import,
// include, modulemeta). It matches them anywhere, also in a string or as a
// field name (.env): telling those apart needs jq's parser, and asking once
// too often is the safe side.
var jqReaches = regexp.MustCompile(`(?:^|[^A-Za-z_])(env|ENV|import|include|modulemeta)(?:$|[^A-Za-z0-9_])`)

func ruleJq(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
	a, r := parseFlags(c.name, c.args, jqSpec)
	if r != "" {
		return read, r, true
	}
	pos := a.Pos
	if len(pos) > 0 {
		if m := jqReaches.FindStringSubmatch(pos[0].Text); m != nil {
			return read, fmt.Sprintf("jq 필터의 '%s' 는 환경 변수나 다른 파일을 읽을 수 있음", m[1]), true
		}
		pos = pos[1:] // the filter
	}
	return read, c.j.checkPaths(pos, c.cwd, secretAlways), true
}

// git: read-only subcommands only.

var gitLogNoArg = []string{
	"--oneline", "--graph", "--decorate", "--no-decorate", "--stat", "--shortstat", "--numstat", "--name-only", "--name-status",
	"--no-merges", "--merges", "--first-parent", "--all", "--reverse", "-p", "--patch", "--no-patch", "-s", "--abbrev-commit",
	"--no-color", "--color", "--follow", "--left-right", "--cherry-pick", "--topo-order", "--date-order", "-q", "--quiet",
	"--full-history", "--summary", "--raw", "-w", "--ignore-all-space", "--word-diff", "--no-renames", "-M", "--no-ext-diff",
}

var gitLogWithArg = []string{
	"-n", "--max-count", "--since", "--after", "--until", "--before", "--author", "--committer", "--grep",
	"--format", "--pretty", "--date", "--skip", "-U", "--unified", "--diff-filter", "-L",
}

var gitDiffDenied = map[string]string{
	"--output":              "결과를 파일에 쓰는 플래그",
	"--ext-diff":            "외부 diff 프로그램을 실행하는 플래그",
	"--textconv":            "변환 프로그램을 실행하는 플래그",
	"--no-index":            "저장소 밖 파일을 비교하는 플래그",
	"--open-files-in-pager": "다른 프로그램을 여는 플래그",
}

var gitSpecs = map[string]flagSpec{
	"status": {
		noArg:  []string{"-s", "--short", "-b", "--branch", "--long", "--show-stash", "-z", "--ignored", "--no-renames"},
		optArg: []string{"--porcelain", "-u", "--untracked-files", "--ignore-submodules"},
	},
	"log":  {noArg: gitLogNoArg, withArg: gitLogWithArg, numeric: true, denied: gitDiffDenied},
	"show": {noArg: gitLogNoArg, withArg: gitLogWithArg, denied: gitDiffDenied},
	"diff": {
		noArg:   append([]string{"--cached", "--staged", "--check", "--exit-code", "--minimal", "--histogram", "-R", "--merge-base"}, gitLogNoArg...),
		withArg: []string{"-U", "--unified", "--diff-filter", "--stat-width", "--relative"},
		optArg:  []string{"--dirstat"},
		denied:  gitDiffDenied,
	},
	"ls-files": {noArg: []string{"-m", "-o", "-c", "-d", "-s", "-z", "--others", "--modified", "--cached", "--deleted", "--stage", "--exclude-standard", "--full-name", "--error-unmatch", "--directory", "--no-empty-directory"}},
	"ls-tree":  {noArg: []string{"-r", "-t", "-d", "-l", "-z", "--name-only", "--name-status", "--full-name", "--full-tree", "--long"}},
	"blame":    {noArg: []string{"-s", "-e", "-w", "-l", "-t", "-p", "-c", "-f", "-n", "--porcelain", "--line-porcelain", "--show-name", "--show-number"}, withArg: []string{"-L"}},
	"rev-parse": {
		noArg:  []string{"--abbrev-ref", "--verify", "--show-toplevel", "--git-dir", "--is-inside-work-tree", "--symbolic-full-name", "-q", "--quiet", "--git-common-dir", "--show-prefix", "--absolute-git-dir", "--show-cdup"},
		optArg: []string{"--short"},
	},
	"grep": {
		noArg: []string{
			"-n", "-i", "-l", "-L", "-c", "-v", "-w", "-h", "-H", "-E", "-F", "-G", "-P", "-I", "-o", "-q", "-z",
			"--cached", "--and", "--or", "--not", "--all-match", "--line-number", "--ignore-case", "--files-with-matches",
			"--name-only", "--files-without-match", "--count", "--invert-match", "--word-regexp", "--extended-regexp",
			"--fixed-strings", "--perl-regexp", "--full-name", "--break", "--heading", "--column", "--quiet",
		},
		withArg: []string{"-e", "-f", "-A", "-B", "-C", "-m", "--max-depth", "--max-count", "--context", "--after-context", "--before-context"},
		denied: map[string]string{
			"-O": "검색 결과를 다른 프로그램으로 여는 플래그", "--open-files-in-pager": "검색 결과를 다른 프로그램으로 여는 플래그",
			"--no-index": "저장소 밖·무시된 파일까지 읽는 플래그", "--untracked": "추적하지 않는 파일까지 읽는 플래그",
			"--no-exclude-standard": "무시된 파일까지 읽는 플래그",
		},
	},
	"branch": {noArg: []string{"--show-current", "--list", "-a", "-r", "-v", "--all", "--remotes", "--verbose", "--no-color"}},
}

func ruleGit(c *pieceCtx) (domain.LadoRoutineCategory, string, bool) {
	cwd := c.cwd
	args := c.args
	for len(args) > 0 && strings.HasPrefix(args[0].Text, "-") {
		switch t := args[0].Text; t {
		case "-C":
			if len(args) < 2 {
				return read, "'git -C' 의 폴더가 없음", true
			}
			r, exists := resolvePath(args[1].Text, cwd)
			if r == "" || !exists || !within(r, c.j.worktree) {
				return read, fmt.Sprintf("'git -C %s' 는 워크트리 안의 있는 폴더가 아님", args[1].Text), true
			}
			cwd = r
			args = args[2:]
		case "--no-pager", "-P":
			args = args[1:]
		default:
			return read, fmt.Sprintf("git 전역 옵션 '%s' 는 설정·실행 경로를 바꿀 수 있어 묻는다", t), true
		}
	}
	if len(args) == 0 {
		return read, "git 하위 명령이 없음", true
	}
	sub := args[0].Text
	spec, ok := gitSpecs[sub]
	if !ok {
		return read, fmt.Sprintf("'git %s' 는 자동 허용 목록에 없음 (읽기 전용 git 명령만 허용)", sub), true
	}
	name := "git " + sub
	a, r := parseFlags(name, args[1:], spec)
	if r != "" {
		return read, r, true
	}
	j := c.j
	switch sub {
	case "status", "ls-files":
		return read, j.checkPaths(a.Pos, cwd, secretNever), true
	case "ls-tree":
		pos := a.Pos
		if len(pos) > 0 {
			pos = pos[1:] // the tree-ish
		}
		return read, j.checkPaths(pos, cwd, secretNever), true
	case "rev-parse":
		return read, "", true
	case "branch":
		if len(a.Pos) > 0 && !a.has("--list") {
			return read, "'git branch' 에 이름을 주면 브랜치를 만든다 (--list 일 때만 허용)", true
		}
		return read, "", true
	case "show":
		for _, w := range a.Pos {
			if _, path, ok := strings.Cut(w.Text, ":"); ok {
				if secretPath(path) {
					return read, fmt.Sprintf("'%s' 는 비밀 파일로 보여 읽기를 묻는다", w.Text), true
				}
				continue
			}
			if r := j.checkPath(w.Text, cwd, secretAlways); r != "" {
				return read, r, true
			}
		}
		return read, "", true
	case "grep":
		for _, f := range a.values("-f") {
			if r := j.checkPath(f.Value.Text, cwd, secretAlways); r != "" {
				return read, r, true
			}
		}
		pos := a.Pos
		if !a.has("-e", "-f") {
			if len(pos) == 0 || a.DashDash == 0 {
				return read, "'git grep' 의 검색 패턴이 없음", true
			}
			pos = pos[1:]
		}
		return read, j.checkPaths(pos, cwd, secretAlways), true
	}
	// log, diff, blame: revisions and paths.
	return read, j.checkPaths(a.Pos, cwd, secretAlways), true
}
