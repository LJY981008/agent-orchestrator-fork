package ladoskillscan

import (
	"path"
	"slices"
	"strings"
	"time"
)

// readCommands are the commands whose path arguments count as a read.
var readCommands = map[string]bool{
	"cat": true, "sed": true, "head": true, "tail": true, "bat": true, "nl": true, "less": true,
}

// shells are the commands whose -c argument is read again as a command.
var shells = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true}

// lineMarkers are the byte strings a line must hold to be decoded, besides a
// pending call's id: the file names of the targets' paths, and for Claude
// the Skill tool's name.
func lineMarkers(kind Kind, targets []Target) [][]byte {
	var names []string
	for _, t := range targets {
		for _, p := range t.Paths {
			if base := path.Base(cleanPath(p)); base != "." && base != "/" && !slices.Contains(names, base) {
				names = append(names, base)
			}
		}
	}
	var out [][]byte
	for _, n := range names {
		out = append(out, []byte(n))
	}
	if kind == KindClaude {
		out = append(out, []byte(`"Skill"`))
	}
	return out
}

func cleanPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	return path.Clean(p)
}

// pathMatches reports whether arg names the repository-relative skill path
// p: an absolute path that ends in "/" + p, or a relative path equal to p.
func pathMatches(arg, p string) bool {
	p = cleanPath(p)
	arg = cleanPath(arg)
	if p == "" || arg == "" || path.IsAbs(p) {
		return false
	}
	if path.IsAbs(arg) {
		return strings.HasSuffix(arg, "/"+p)
	}
	return arg == p
}

// fileHits returns a hit for each target with a path file matches.
func fileHits(file, how string, targets []Target, at time.Time) []Hit {
	var out []Hit
	for _, t := range targets {
		for _, p := range t.Paths {
			if pathMatches(file, p) {
				out = append(out, Hit{Name: t.Name, Path: cleanPath(p), How: how, At: at})
				break
			}
		}
	}
	return out
}

// skillFolder is the folder a SKILL.md lives in, the skill's own name.
func skillFolder(p string) string {
	return path.Base(path.Dir(cleanPath(p)))
}

// skillToolHits returns the targets the Skill tool's skill argument names:
// equal to the target's name or to its folder's name.
func skillToolHits(skill string, targets []Target, at time.Time) []Hit {
	skill = strings.TrimPrefix(strings.TrimSpace(skill), "/")
	if skill == "" {
		return nil
	}
	var out []Hit
	for _, t := range targets {
		byFolder := ""
		for _, p := range t.Paths {
			if skillFolder(p) == skill && (byFolder == "" || isClaudeSkill(p)) {
				byFolder = cleanPath(p)
			}
		}
		if byFolder == "" && t.Name != skill {
			continue
		}
		p := byFolder
		if p == "" {
			p = loadedPath(t.Paths)
		}
		out = append(out, Hit{Name: t.Name, Path: p, How: HowSkillTool, At: at})
	}
	return out
}

func isClaudeSkill(p string) bool {
	return strings.HasPrefix(cleanPath(p), ".claude/")
}

// loadedPath is the path Claude Code's Skill tool loads among paths: the one
// under .claude, else the first.
func loadedPath(paths []string) string {
	for _, p := range paths {
		if isClaudeSkill(p) {
			return cleanPath(p)
		}
	}
	if len(paths) > 0 {
		return cleanPath(paths[0])
	}
	return ""
}

// shellHits returns, for each target whose path the shell command holds, a
// read when a read command takes the path as an argument, or else an
// ambiguous hit.
func shellHits(command string, targets []Target, at time.Time) []Hit {
	var out []Hit
	var cmds [][]string
	parsed := false
	for _, t := range targets {
		var named, read string
		for _, p := range t.Paths {
			cp := cleanPath(p)
			if cp == "" || !strings.Contains(command, cp) {
				continue
			}
			if named == "" {
				named = cp
			}
			if !parsed {
				cmds, parsed = simpleCommands(command, 0), true
			}
			if readsPath(cmds, cp) {
				read = cp
				break
			}
		}
		switch {
		case read != "":
			out = append(out, Hit{Name: t.Name, Path: read, How: HowShellRead, At: at})
		case named != "":
			out = append(out, Hit{Name: t.Name, Path: named, How: HowShellRead, At: at, Ambiguous: true})
		}
	}
	return out
}

// readsPath reports whether one of cmds is a read command with p among its
// arguments.
func readsPath(cmds [][]string, p string) bool {
	for _, words := range cmds {
		name, args := commandName(words)
		if !readCommands[name] {
			continue
		}
		if name == "sed" && slices.ContainsFunc(args, isInPlace) {
			continue // sed -i edits the file
		}
		skip := false
		for _, a := range args {
			if skip {
				skip = false
				continue
			}
			if a == ">" || a == ">>" {
				skip = true // the next word is written, not read
				continue
			}
			if pathMatches(a, p) {
				return true
			}
		}
	}
	return false
}

func isInPlace(arg string) bool {
	return arg == "--in-place" || strings.HasPrefix(arg, "--in-place=") ||
		(strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && strings.Contains(arg, "i"))
}

// commandName returns a simple command's program name, past variable
// assignments and env/command/time wrappers, and its arguments.
func commandName(words []string) (string, []string) {
	for i, w := range words {
		if strings.Contains(w, "=") && !strings.HasPrefix(w, "-") && !strings.Contains(w, "/") {
			continue // FOO=bar
		}
		switch w {
		case "env", "command", "time", "exec", "nohup":
			continue
		}
		return path.Base(w), words[i+1:]
	}
	return "", nil
}

// maxShellDepth bounds how often "bash -c" is read again.
const maxShellDepth = 3

// simpleCommands splits a shell command line into its simple commands' words.
// It knows quotes, backslashes and the separators ; & | && || newline and
// parentheses; redirections are words of their own. A "sh -c <script>"
// command adds the commands of its script too.
func simpleCommands(line string, depth int) [][]string {
	var (
		out     [][]string
		words   []string
		cur     strings.Builder
		inWord  bool
		quote   rune
		escaped bool
	)
	flushWord := func() {
		if inWord {
			words = append(words, cur.String())
			cur.Reset()
			inWord = false
		}
	}
	flushCmd := func() {
		flushWord()
		if len(words) > 0 {
			out = append(out, words)
			if depth < maxShellDepth {
				if name, args := commandName(words); shells[name] {
					for i, a := range args {
						if strings.HasPrefix(a, "-") && strings.HasSuffix(a, "c") && i+1 < len(args) {
							out = append(out, simpleCommands(args[i+1], depth+1)...)
							break
						}
					}
				}
			}
			words = nil
		}
	}
	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case escaped:
			cur.WriteRune(r)
			inWord, escaped = true, false
		case quote != 0:
			if r == quote {
				quote = 0
			} else if r == '\\' && quote == '"' && i+1 < len(runes) && strings.ContainsRune(`"\$`+"`", runes[i+1]) {
				i++
				cur.WriteRune(runes[i])
			} else {
				cur.WriteRune(r)
			}
		case r == '\\':
			escaped = true
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t':
			flushWord()
		case r == '\n' || r == ';' || r == '&' || r == '|' || r == '(' || r == ')':
			flushCmd()
		case r == '>' || r == '<':
			flushWord()
			op := string(r)
			if r == '>' && i+1 < len(runes) && runes[i+1] == '>' {
				op, i = ">>", i+1
			}
			words = append(words, op)
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	flushCmd()
	return out
}
