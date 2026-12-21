package ladoroutine

import (
	"regexp"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// Word is one shell word of a command after quote removal.
type Word struct {
	// Text is the word's value. A safe variable ($AO_SESSION_ID,
	// $AO_PROJECT_ID, $?) stays in it as written.
	Text string
	// Quoted is set when any part of the word was quoted or escaped.
	Quoted bool
	// Expanded is set when the word holds a safe variable.
	Expanded bool
	// HeredocSubst is set when the word holds the body of a
	// "$(cat <<'EOF' ... EOF)" substitution inside double quotes, the form
	// LADO's instructions give for a multi-line ao report note. Only the
	// ao_self rules accept such a word.
	HeredocSubst bool
}

// Heredoc is a here-document a piece reads, always with a quoted delimiter so
// its body is data, not shell.
type Heredoc struct {
	Delim string
	Body  string
}

// Piece is one simple command of a command line.
type Piece struct {
	// Env are the NAME=value words before the command.
	Env []Word
	// Words are the command and its arguments.
	Words []Word
	// Redirects are the harmless redirects it has: 2>&1 and >/dev/null forms.
	Redirects []string
	// Stdin is its here-document, if any.
	Stdin *Heredoc
	// Op is the operator after it: "&&", "||", ";", "|", "\n" or "" at the
	// end.
	Op string
}

// SplitError says why a command could not be split safely.
type SplitError struct {
	Reason string
}

func (e *SplitError) Error() string { return e.Reason }

func splitErr(reason string) error {
	return errors.Errorf("%w", &SplitError{Reason: reason})
}

// safeVars are the variables a command may expand: they hold an id, never a
// path or shell text.
var safeVars = map[string]bool{"AO_SESSION_ID": true, "AO_PROJECT_ID": true}

// heredocSubst is the start of "$(cat <<'EOF'" right after the "$".
var heredocSubst = regexp.MustCompile(`^\(cat\s+<<-?\s*(?:'([A-Za-z_][A-Za-z0-9_]*)'|"([A-Za-z_][A-Za-z0-9_]*)")[ \t]*\n`)

// assignName matches the NAME= start of an assignment word.
var assignName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// SplitCommand splits a shell command line into its simple commands. It
// knows quotes, escapes, line continuations, comments and the operators &&,
// ||, ;, | and newline, and never splits inside quotes. It fails, so the
// command goes to the developer, on anything it cannot judge safely: command
// substitution, backticks, process substitution, subshells and groups,
// background jobs, variables other than the safe ones, unquoted glob or
// brace characters and leading ~, redirects other than 2>&1 and >/dev/null,
// and here-documents without a quoted delimiter. A here-document with a
// quoted delimiter is kept as the piece's Stdin; the rules decide whether
// the command may read one.
func SplitCommand(command string) ([]Piece, error) {
	s := &splitter{src: command}
	return s.run()
}

type splitter struct {
	src     string
	i       int
	pieces  []Piece
	cur     Piece
	pending []*Heredoc
}

func (s *splitter) run() ([]Piece, error) {
	for s.i < len(s.src) {
		c := s.src[s.i]
		switch {
		case c == ' ' || c == '\t' || c == '\r':
			s.i++
		case c == '\\' && s.i+1 < len(s.src) && s.src[s.i+1] == '\n':
			s.i += 2
		case c == '#':
			for s.i < len(s.src) && s.src[s.i] != '\n' {
				s.i++
			}
		case c == '\n':
			s.i++
			if err := s.readHeredocs(); err != nil {
				return nil, err
			}
			if err := s.endPiece("\n"); err != nil {
				return nil, err
			}
		case c == ';':
			if strings.HasPrefix(s.src[s.i:], ";;") {
				return nil, splitErr("';;' 는 판정하지 않음")
			}
			s.i++
			if err := s.endPiece(";"); err != nil {
				return nil, err
			}
		case c == '&':
			switch {
			case strings.HasPrefix(s.src[s.i:], "&&"):
				s.i += 2
				if err := s.endPiece("&&"); err != nil {
					return nil, err
				}
			case strings.HasPrefix(s.src[s.i:], "&>"):
				if err := s.redirect(""); err != nil {
					return nil, err
				}
			default:
				return nil, splitErr("'&' 로 뒤에서 도는 명령은 판정하지 않음")
			}
		case c == '|':
			switch {
			case strings.HasPrefix(s.src[s.i:], "||"):
				s.i += 2
				if err := s.endPiece("||"); err != nil {
					return nil, err
				}
			case strings.HasPrefix(s.src[s.i:], "|&"):
				return nil, splitErr("'|&' 는 판정하지 않음")
			default:
				s.i++
				if err := s.endPiece("|"); err != nil {
					return nil, err
				}
			}
		case c == '>' || c == '<':
			if err := s.redirect(""); err != nil {
				return nil, err
			}
		case c == '(' || c == ')':
			return nil, splitErr("서브셸 '( )' 은 판정하지 않음")
		default:
			w, err := s.readWord()
			if err != nil {
				return nil, err
			}
			if s.i < len(s.src) && (s.src[s.i] == '>' || s.src[s.i] == '<') && !w.Quoted && isDigits(w.Text) {
				if err := s.redirect(w.Text); err != nil {
					return nil, err
				}
				continue
			}
			s.addWord(w)
		}
	}
	if len(s.pending) > 0 {
		return nil, splitErr("here-document 의 끝 줄이 없음")
	}
	if err := s.endPiece(""); err != nil {
		return nil, err
	}
	if len(s.pieces) == 0 {
		return nil, splitErr("빈 명령")
	}
	last := s.pieces[len(s.pieces)-1].Op
	if last == "&&" || last == "||" || last == "|" {
		return nil, splitErr("명령이 연산자로 끝남")
	}
	return s.pieces, nil
}

func (s *splitter) addWord(w Word) {
	if len(s.cur.Words) == 0 && !w.Expanded && !w.HeredocSubst && assignName.MatchString(w.Text) && !strings.HasPrefix(w.Text, "=") {
		// An unquoted NAME= start: the quote check is on the name only, the
		// value may be quoted.
		s.cur.Env = append(s.cur.Env, w)
		return
	}
	s.cur.Words = append(s.cur.Words, w)
}

func (s *splitter) endPiece(op string) error {
	empty := len(s.cur.Words) == 0 && len(s.cur.Env) == 0
	if empty {
		if len(s.cur.Redirects) > 0 || s.cur.Stdin != nil {
			return splitErr("명령 없는 리다이렉트")
		}
		switch op {
		case "\n":
			// A blank line, or "a &&\n b" where the newline continues the
			// list.
			return nil
		case "":
			// The end; run rejects a trailing operator.
			return nil
		}
		return splitErr("'" + op + "' 앞에 명령이 없음")
	}
	s.cur.Op = op
	s.pieces = append(s.pieces, s.cur)
	s.cur = Piece{}
	return nil
}

// redirect reads a redirect operator at s.i, after an optional fd number.
func (s *splitter) redirect(fd string) error {
	rest := s.src[s.i:]
	switch {
	case strings.HasPrefix(rest, "<<<"):
		return splitErr("'<<<' 입력은 판정하지 않음")
	case strings.HasPrefix(rest, "<<"):
		if fd != "" {
			return splitErr("fd 를 붙인 here-document 는 판정하지 않음")
		}
		return s.heredoc()
	case strings.HasPrefix(rest, "<"):
		return splitErr("'<' 로 파일을 읽는 리다이렉트는 판정하지 않음")
	}
	var op string
	switch {
	case strings.HasPrefix(rest, "&>>"):
		op = "&>>"
	case strings.HasPrefix(rest, "&>"):
		op = "&>"
	case strings.HasPrefix(rest, ">>"):
		op = ">>"
	case strings.HasPrefix(rest, ">&"):
		op = ">&"
	case strings.HasPrefix(rest, ">|"):
		return splitErr("'>|' 리다이렉트는 판정하지 않음")
	default:
		op = ">"
	}
	if fd != "" && fd != "1" && fd != "2" {
		return splitErr("fd " + fd + " 리다이렉트는 판정하지 않음")
	}
	if op[0] == '&' && fd != "" {
		return splitErr("리다이렉트 모양을 판정할 수 없음")
	}
	s.i += len(op)
	if op == ">&" {
		if s.i < len(s.src) && (s.src[s.i] == '1' || s.src[s.i] == '2') &&
			(s.i+1 == len(s.src) || isBreak(s.src[s.i+1])) {
			target := s.src[s.i : s.i+1]
			s.i++
			s.cur.Redirects = append(s.cur.Redirects, fd+">&"+target)
			return nil
		}
		return splitErr("'>&' 는 1·2 로만 허용")
	}
	for s.i < len(s.src) && (s.src[s.i] == ' ' || s.src[s.i] == '\t') {
		s.i++
	}
	if s.i >= len(s.src) || isBreak(s.src[s.i]) {
		return splitErr("리다이렉트 대상이 없음")
	}
	w, err := s.readWord()
	if err != nil {
		return err
	}
	if w.Text != "/dev/null" || w.Expanded {
		return splitErr("'" + fd + op + "' 로 파일에 쓰는 리다이렉트는 묻는다 (/dev/null 만 허용)")
	}
	s.cur.Redirects = append(s.cur.Redirects, fd+op+"/dev/null")
	return nil
}

// heredoc reads "<<'DELIM'" or "<<-'DELIM'" at s.i; the body follows the
// current line.
func (s *splitter) heredoc() error {
	s.i += 2
	strip := false
	if s.i < len(s.src) && s.src[s.i] == '-' {
		strip = true
		s.i++
	}
	for s.i < len(s.src) && (s.src[s.i] == ' ' || s.src[s.i] == '\t') {
		s.i++
	}
	if s.i >= len(s.src) {
		return splitErr("here-document 구분자가 없음")
	}
	q := s.src[s.i]
	if q != '\'' && q != '"' {
		return splitErr("따옴표 없는 here-document 구분자는 본문을 셸로 펼쳐 묻는다")
	}
	end := strings.IndexByte(s.src[s.i+1:], q)
	if end <= 0 {
		return splitErr("here-document 구분자를 읽을 수 없음")
	}
	delim := s.src[s.i+1 : s.i+1+end]
	if !validDelim(delim) {
		return splitErr("here-document 구분자 모양을 판정할 수 없음")
	}
	s.i += end + 2
	if s.i < len(s.src) && !isBreak(s.src[s.i]) {
		return splitErr("here-document 구분자 뒤에 글자가 붙음")
	}
	if s.cur.Stdin != nil {
		return splitErr("here-document 가 둘")
	}
	h := &Heredoc{Delim: delim}
	if strip {
		h.Delim = "\t" + delim // marker, fixed in readHeredocs
	}
	s.cur.Stdin = h
	s.pending = append(s.pending, h)
	return nil
}

// readHeredocs reads the bodies of the here-documents opened on the line
// that just ended, s.i being the start of the next line.
func (s *splitter) readHeredocs() error {
	for _, h := range s.pending {
		strip := strings.HasPrefix(h.Delim, "\t")
		h.Delim = strings.TrimPrefix(h.Delim, "\t")
		var body []string
		found := false
		for s.i < len(s.src) {
			end := strings.IndexByte(s.src[s.i:], '\n')
			var line string
			if end < 0 {
				line = s.src[s.i:]
				s.i = len(s.src)
			} else {
				line = s.src[s.i : s.i+end]
				s.i += end + 1
			}
			cmp := line
			if strip {
				cmp = strings.TrimLeft(line, "\t")
			}
			if cmp == h.Delim {
				found = true
				break
			}
			body = append(body, line)
		}
		if !found {
			return splitErr("here-document 의 끝 줄 '" + h.Delim + "' 이 없음")
		}
		h.Body = strings.Join(body, "\n")
	}
	s.pending = nil
	return nil
}

func validDelim(d string) bool {
	if d == "" || len(d) > 64 {
		return false
	}
	for _, r := range d {
		if r != '_' && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// isBreak reports a character that ends an unquoted word.
func isBreak(c byte) bool {
	switch c {
	case ' ', '\t', '\r', '\n', ';', '&', '|', '<', '>', '(', ')':
		return true
	}
	return false
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// readWord reads one word at s.i.
func (s *splitter) readWord() (Word, error) {
	var w Word
	var b strings.Builder
	start := true // at a place where ~ would expand
	for s.i < len(s.src) {
		c := s.src[s.i]
		if isBreak(c) {
			break
		}
		switch c {
		case '\\':
			if s.i+1 >= len(s.src) {
				return w, splitErr("명령이 '\\' 로 끝남")
			}
			if s.src[s.i+1] == '\n' {
				s.i += 2
				continue
			}
			b.WriteByte(s.src[s.i+1])
			w.Quoted = true
			s.i += 2
		case '\'':
			end := strings.IndexByte(s.src[s.i+1:], '\'')
			if end < 0 {
				return w, splitErr("닫히지 않은 작은따옴표")
			}
			b.WriteString(s.src[s.i+1 : s.i+1+end])
			w.Quoted = true
			s.i += end + 2
		case '"':
			if err := s.readDouble(&w, &b); err != nil {
				return w, err
			}
		case '$':
			if err := s.readDollar(&w, &b, false); err != nil {
				return w, err
			}
		case '`':
			return w, splitErr("백틱 명령 치환은 판정하지 않음")
		case '*', '?', '[', '{':
			return w, splitErr("따옴표 없는 '" + string(c) + "' 는 글롭·중괄호 펼침이라 묻는다")
		case '~':
			if start {
				return w, splitErr("따옴표 없는 '~' 는 홈 폴더로 펼쳐져 묻는다")
			}
			b.WriteByte(c)
			s.i++
		default:
			b.WriteByte(c)
			s.i++
		}
		start = c == '=' || c == ':'
	}
	w.Text = b.String()
	return w, nil
}

// readDouble reads a double-quoted part at s.i.
func (s *splitter) readDouble(w *Word, b *strings.Builder) error {
	w.Quoted = true
	s.i++
	for s.i < len(s.src) {
		c := s.src[s.i]
		switch c {
		case '"':
			s.i++
			return nil
		case '\\':
			if s.i+1 >= len(s.src) {
				return splitErr("닫히지 않은 큰따옴표")
			}
			n := s.src[s.i+1]
			switch n {
			case '$', '`', '"', '\\':
				b.WriteByte(n)
			case '\n':
			default:
				b.WriteByte('\\')
				b.WriteByte(n)
			}
			s.i += 2
		case '$':
			if err := s.readDollar(w, b, true); err != nil {
				return err
			}
		case '`':
			return splitErr("백틱 명령 치환은 판정하지 않음")
		default:
			b.WriteByte(c)
			s.i++
		}
	}
	return splitErr("닫히지 않은 큰따옴표")
}

// readDollar reads a "$" at s.i.
func (s *splitter) readDollar(w *Word, b *strings.Builder, inDouble bool) error {
	rest := s.src[s.i+1:]
	switch {
	case strings.HasPrefix(rest, "(("):
		return splitErr("산술 펼침 '$((' 은 판정하지 않음")
	case strings.HasPrefix(rest, "("):
		if inDouble {
			if ok, err := s.readHeredocSubst(w, b); ok || err != nil {
				return err
			}
		}
		return splitErr("명령 치환 '$(...)' 은 판정하지 않음")
	case strings.HasPrefix(rest, "'"), strings.HasPrefix(rest, "\""):
		return splitErr("'$'...'' 꼴 따옴표는 판정하지 않음")
	case strings.HasPrefix(rest, "?"):
		b.WriteString("$?")
		w.Expanded = true
		s.i += 2
		return nil
	case strings.HasPrefix(rest, "{"):
		end := strings.IndexByte(rest, '}')
		if end < 0 || !safeVars[rest[1:end]] {
			return splitErr("변수 펼침 '${...}' 은 AO_SESSION_ID·AO_PROJECT_ID 만 허용")
		}
		b.WriteString("$" + rest[1:end])
		w.Expanded = true
		s.i += end + 2
		return nil
	}
	n := 0
	for n < len(rest) && (rest[n] == '_' || rest[n] >= 'A' && rest[n] <= 'Z' || rest[n] >= 'a' && rest[n] <= 'z' || n > 0 && rest[n] >= '0' && rest[n] <= '9') {
		n++
	}
	if n == 0 {
		if rest != "" && !isBreak(rest[0]) && rest[0] != '"' {
			return splitErr("특수 변수 '$" + rest[:1] + "' 는 판정하지 않음")
		}
		b.WriteByte('$')
		s.i++
		return nil
	}
	name := rest[:n]
	if !safeVars[name] {
		return splitErr("변수 펼침 '$" + name + "' 은 AO_SESSION_ID·AO_PROJECT_ID 만 허용")
	}
	b.WriteString("$" + name)
	w.Expanded = true
	s.i += n + 1
	return nil
}

// readHeredocSubst reads "$(cat <<'EOF'\n...\nEOF\n)" inside double quotes.
// It returns false, nil when the text has another shape.
func (s *splitter) readHeredocSubst(w *Word, b *strings.Builder) (bool, error) {
	rest := s.src[s.i+1:]
	m := heredocSubst.FindStringSubmatch(rest)
	if m == nil {
		return false, nil
	}
	delim := m[1] + m[2]
	strip := strings.Contains(m[0], "<<-")
	body := rest[len(m[0]):]
	lines := strings.SplitAfter(body, "\n")
	consumed := len(m[0])
	var text []string
	for _, line := range lines {
		consumed += len(line)
		trimmed := strings.TrimSuffix(line, "\n")
		cmp := trimmed
		if strip {
			cmp = strings.TrimLeft(trimmed, "\t")
		}
		if cmp == delim {
			after := s.src[s.i+1+consumed:]
			k := 0
			for k < len(after) && (after[k] == ' ' || after[k] == '\t' || after[k] == '\n') {
				k++
			}
			if k >= len(after) || after[k] != ')' {
				return false, splitErr("'$(cat <<' 치환이 here-document 뒤에서 닫히지 않음")
			}
			b.WriteString(strings.Join(text, "\n"))
			w.HeredocSubst = true
			s.i += 1 + consumed + k + 1
			return true, nil
		}
		text = append(text, trimmed)
	}
	return false, splitErr("'$(cat <<' 치환의 끝 줄 '" + delim + "' 이 없음")
}
