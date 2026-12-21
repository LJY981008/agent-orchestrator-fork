package ladoroutine

import (
	"fmt"
	"strings"
)

// flagSpec is the flag allow-list of one command. A flag it does not name is
// unknown, and an unknown flag sends the command to the developer.
type flagSpec struct {
	// noArg are flags without a value: "-n", "--count".
	noArg []string
	// withArg are flags that take a value, as the next word, after "=" or,
	// for a short flag, attached: "-n5".
	withArg []string
	// optArg are flags whose value is optional and only given after "=" or
	// attached: "--porcelain=v2", "-uno".
	optArg []string
	// denied are flags that always ask, with the reason.
	denied map[string]string
	// numeric accepts "-N" (head -3, git log -20).
	numeric bool
	// goStyle reads every flag as one name with one dash or two, as the go
	// tool does: "-run", "--run", "-run=X".
	goStyle bool
	// stopAtPositional ends flag parsing at the first positional, so the
	// rest are positionals (a subcommand's arguments).
	stopAtPositional bool
}

type parsedFlag struct {
	Name     string
	Value    Word
	HasValue bool
}

type parsedArgs struct {
	Flags []parsedFlag
	Pos   []Word
	// DashDash is the index in Pos of the first positional after "--", or
	// -1.
	DashDash int
}

func (a parsedArgs) has(names ...string) bool {
	for _, f := range a.Flags {
		for _, n := range names {
			if f.Name == n {
				return true
			}
		}
	}
	return false
}

func (a parsedArgs) values(names ...string) []parsedFlag {
	var out []parsedFlag
	for _, f := range a.Flags {
		for _, n := range names {
			if f.Name == n {
				out = append(out, f)
			}
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// parseFlags reads words against spec. It returns a reason when a flag is
// denied, unknown or lacks its value.
func parseFlags(cmd string, words []Word, spec flagSpec) (parsedArgs, string) {
	out := parsedArgs{DashDash: -1}
	rest := false
	for i := 0; i < len(words); i++ {
		w := words[i]
		t := w.Text
		if rest || w.HeredocSubst || t == "-" || !strings.HasPrefix(t, "-") {
			out.Pos = append(out.Pos, w)
			if spec.stopAtPositional {
				rest = true
			}
			continue
		}
		if t == "--" {
			rest = true
			out.DashDash = len(out.Pos)
			continue
		}
		if spec.numeric && isDigits(t[1:]) {
			out.Flags = append(out.Flags, parsedFlag{Name: "-N", Value: Word{Text: t[1:]}, HasValue: true})
			continue
		}
		long := strings.HasPrefix(t, "--") || spec.goStyle
		if long {
			name, val, hasEq := strings.Cut(t, "=")
			if spec.goStyle && strings.HasPrefix(name, "--") {
				name = name[1:]
			}
			if reason, ok := spec.denied[name]; ok {
				return out, deniedReason(cmd, name, reason)
			}
			switch {
			case contains(spec.withArg, name):
				if hasEq {
					out.Flags = append(out.Flags, parsedFlag{Name: name, Value: Word{Text: val, Quoted: w.Quoted, Expanded: w.Expanded}, HasValue: true})
					continue
				}
				if i+1 >= len(words) {
					return out, fmt.Sprintf("'%s %s' 의 값이 없음", cmd, name)
				}
				i++
				out.Flags = append(out.Flags, parsedFlag{Name: name, Value: words[i], HasValue: true})
			case contains(spec.optArg, name):
				f := parsedFlag{Name: name}
				if hasEq {
					f.Value, f.HasValue = Word{Text: val, Quoted: w.Quoted}, true
				}
				out.Flags = append(out.Flags, f)
			case contains(spec.noArg, name) && !hasEq:
				out.Flags = append(out.Flags, parsedFlag{Name: name})
			default:
				return out, unknownFlag(cmd, name)
			}
			continue
		}
		// A cluster of short flags: "-oE", "-n5", "-uno".
		for k := 1; k < len(t); k++ {
			name := "-" + t[k:k+1]
			if reason, ok := spec.denied[name]; ok {
				return out, deniedReason(cmd, name, reason)
			}
			switch {
			case contains(spec.withArg, name):
				if k+1 < len(t) {
					out.Flags = append(out.Flags, parsedFlag{Name: name, Value: Word{Text: t[k+1:], Quoted: w.Quoted}, HasValue: true})
				} else {
					if i+1 >= len(words) {
						return out, fmt.Sprintf("'%s %s' 의 값이 없음", cmd, name)
					}
					i++
					out.Flags = append(out.Flags, parsedFlag{Name: name, Value: words[i], HasValue: true})
				}
				k = len(t)
			case contains(spec.optArg, name):
				f := parsedFlag{Name: name}
				if k+1 < len(t) {
					f.Value, f.HasValue = Word{Text: t[k+1:], Quoted: w.Quoted}, true
				}
				out.Flags = append(out.Flags, f)
				k = len(t)
			case contains(spec.noArg, name):
				out.Flags = append(out.Flags, parsedFlag{Name: name})
			default:
				return out, unknownFlag(cmd, name)
			}
		}
	}
	return out, ""
}

func deniedReason(cmd, flag, reason string) string {
	return fmt.Sprintf("'%s %s' 는 %s", cmd, flag, reason)
}

func unknownFlag(cmd, flag string) string {
	return fmt.Sprintf("'%s %s' 는 허용 목록에 없는 플래그", cmd, flag)
}
