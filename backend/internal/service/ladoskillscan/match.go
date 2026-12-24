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

// match is how surely an argument or a call names a target.
type match int

const (
	matchNone match = iota
	// matchUnsure names the target or a rival alike: an ambiguous hit.
	matchUnsure
	matchSure
)

// repoSplit splits a skill path into its repository's folder and the path
// inside that repository: "back/.claude/skills/x/SKILL.md" is "back" and
// ".claude/skills/x/SKILL.md". A path of a single repository, or of a
// workspace's parent folder, has no folder ("").
func repoSplit(p string) (repo, rest string) {
	p = cleanPath(p)
	segs := strings.Split(p, "/")
	for i := 0; i+1 < len(segs); i++ {
		if (segs[i] == ".claude" || segs[i] == ".agents") && segs[i+1] == "skills" {
			return strings.Join(segs[:i], "/"), strings.Join(segs[i:], "/")
		}
	}
	return "", p
}

// pathMatches reports whether arg surely names the skill path p of a target
// with no rivals.
func pathMatches(arg, p string) bool {
	return argMatch(arg, p, nil) == matchSure
}

// argMatch reports how arg names the skill path p, given the target's
// rivals. An absolute path that ends in "/" + p is sure, unless it ends in
// a longer rival too ("services/app/..." against "app/..."). A relative
// path equal to p is sure unless a rival ends in it (a parent folder's
// skill against a child's, after "cd back"). A relative path equal to the
// path inside p's repository is sure only with no rivals.
func argMatch(arg, p string, rivals []string) match {
	p = cleanPath(p)
	arg = cleanPath(arg)
	if p == "" || arg == "" || path.IsAbs(p) {
		return matchNone
	}
	if path.IsAbs(arg) {
		if !strings.HasSuffix(arg, "/"+p) {
			return matchNone
		}
		for _, r := range rivals {
			if r = cleanPath(r); len(r) > len(p) && strings.HasSuffix(arg, "/"+r) {
				return matchNone // the rival's own file
			}
		}
		return matchSure
	}
	if arg == p {
		for _, r := range rivals {
			if strings.HasSuffix(cleanPath(r), "/"+p) {
				return matchUnsure
			}
		}
		return matchSure
	}
	if _, rest := repoSplit(p); rest != p && arg == rest {
		if len(rivals) > 0 {
			return matchUnsure
		}
		return matchSure
	}
	return matchNone
}

// fileHits returns the hits of a Read of file: one for each target with a
// path file names, ambiguous when file names a rival's path just as well.
func fileHits(file string, targets []Target, at time.Time) []Hit {
	var out []Hit
	for _, t := range targets {
		best, read := matchNone, ""
		for _, p := range t.Paths {
			if m := argMatch(file, p, t.Rivals); m > best {
				best, read = m, cleanPath(p)
			}
			if best == matchSure {
				break
			}
		}
		if best != matchNone {
			out = append(out, Hit{Name: t.Name, Path: read, How: HowFileRead, At: at, Ambiguous: best == matchUnsure})
		}
	}
	return out
}

// skillFolder is the folder a SKILL.md lives in, the skill's own name.
func skillFolder(p string) string {
	return path.Base(path.Dir(cleanPath(p)))
}

// skillToolHits returns the targets the Skill tool's skill argument names:
// equal to the target's name or to its folder's name. A bare name is a read
// only when the target has no rivals; with rivals the tool may have loaded
// another repository's skill of that name, so the hit is ambiguous.
//
// A name with a repository's folder in front ("back:verify", "back/verify")
// is ambiguous too: no real transcript shows the tool called that way. A
// workspace session Claude Code 2.1.353 started in the parent folder listed
// and called a child folder's skill by its bare name (testdata
// claude_workspace.jsonl), and the only prefixed names in the transcripts
// were plugins' ("anthropic-skills:docs").
func skillToolHits(skill string, targets []Target, at time.Time) []Hit {
	skill = strings.TrimPrefix(strings.TrimSpace(skill), "/")
	if skill == "" {
		return nil
	}
	var out []Hit
	for _, t := range targets {
		p, m := skillToolPath(t, skill)
		if m == matchNone {
			continue
		}
		out = append(out, Hit{Name: t.Name, Path: p, How: HowSkillTool, At: at, Ambiguous: m == matchUnsure})
	}
	return out
}

// skillToolPath returns the path of t a Skill tool call of skill loads, and
// how surely the call names t.
func skillToolPath(t Target, skill string) (string, match) {
	bare := matchSure
	if len(t.Rivals) > 0 {
		bare = matchUnsure
	}
	if p := folderPath(t.Paths, "", skill, false); p != "" {
		return p, bare
	}
	if repo, name, ok := splitRepoSkill(skill); ok {
		if p := folderPath(t.Paths, repo, name, true); p != "" {
			return p, matchUnsure
		}
	}
	if t.Name == skill {
		return loadedPath(t.Paths), bare
	}
	return "", matchNone
}

// folderPath is the path among paths whose skill folder is name, the one
// under .claude first. With byRepo, the path's repository folder must be
// repo, and a path with no repository folder never matches.
func folderPath(paths []string, repo, name string, byRepo bool) string {
	found := ""
	for _, p := range paths {
		if skillFolder(p) != name {
			continue
		}
		if r, _ := repoSplit(p); byRepo && (r == "" || r != repo) {
			continue
		}
		if found == "" || isClaudeSkill(p) {
			found = cleanPath(p)
		}
	}
	return found
}

// splitRepoSkill splits "back:verify" or "back/verify" at its last ":" or
// "/" into a repository's folder and a skill name.
func splitRepoSkill(skill string) (repo, name string, ok bool) {
	i := strings.LastIndexAny(skill, ":/")
	if i <= 0 || i == len(skill)-1 {
		return "", "", false
	}
	return skill[:i], skill[i+1:], true
}

// isClaudeSkill reports whether p lies under its repository's .claude.
func isClaudeSkill(p string) bool {
	_, rest := repoSplit(p)
	return strings.HasPrefix(rest, ".claude/")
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
// ambiguous hit. A read that names a rival's path just as well is
// ambiguous too.
func shellHits(command string, targets []Target, at time.Time) []Hit {
	var out []Hit
	var cmds [][]string
	parsed := false
	for _, t := range targets {
		var named, read string
		best := matchNone
		for _, p := range t.Paths {
			cp := cleanPath(p)
			if cp == "" || !mentions(command, cp, t.Rivals) {
				continue
			}
			if named == "" {
				named = cp
			}
			if !parsed {
				cmds, parsed = simpleCommands(command, 0), true
			}
			if m := readMatch(cmds, cp, t.Rivals); m > best {
				best, read = m, cp
			}
			if best == matchSure {
				break
			}
		}
		switch {
		case best != matchNone:
			out = append(out, Hit{Name: t.Name, Path: read, How: HowShellRead, At: at, Ambiguous: best == matchUnsure})
		case named != "":
			out = append(out, Hit{Name: t.Name, Path: named, How: HowShellRead, At: at, Ambiguous: true})
		}
	}
	return out
}

// mentions reports whether command holds the skill path p, or the path
// inside p's repository where it does not follow another folder's name:
// "cat .claude/skills/x/SKILL.md" mentions "back/.claude/skills/x/SKILL.md",
// "cat front/.claude/skills/x/SKILL.md" does not. A place that is part of a
// longer rival's path is the rival's, not p's.
func mentions(command, p string, rivals []string) bool {
	_, rest := repoSplit(p)
	for from := 0; ; {
		i := strings.Index(command[from:], rest)
		if i < 0 {
			return false
		}
		at := from + i
		from = at + 1
		if inRival(command, at, rest, rivals) {
			continue
		}
		if rest == p || followsOwnFolder(command[:at], p, rest) {
			return true
		}
	}
}

// followsOwnFolder reports whether the text before a place of rest, the
// path inside p's repository, leaves it p's: it ends in p's own folder, in
// no folder at all, or in "./" or "../".
func followsOwnFolder(before, p, rest string) bool {
	if strings.HasSuffix(before, strings.TrimSuffix(p, rest)) || !strings.HasSuffix(before, "/") {
		return true
	}
	before = strings.TrimSuffix(before, "/")
	seg := before[strings.LastIndexAny(before, "/ \t\n'\"=;&|()<>")+1:]
	return seg == "." || seg == ".."
}

// inRival reports whether the place at of needle in command is the tail of
// a longer rival's path written there.
func inRival(command string, at int, needle string, rivals []string) bool {
	for _, r := range rivals {
		r = cleanPath(r)
		if len(r) <= len(needle) || !strings.HasSuffix(r, needle) {
			continue
		}
		if start := at + len(needle) - len(r); start >= 0 && command[start:at+len(needle)] == r {
			return true
		}
	}
	return false
}

// readMatch reports how surely one of cmds is a read command with p among
// its arguments.
func readMatch(cmds [][]string, p string, rivals []string) match {
	best := matchNone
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
			if m := argMatch(a, p, rivals); m > best {
				if best = m; best == matchSure {
					return best
				}
			}
		}
	}
	return best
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
