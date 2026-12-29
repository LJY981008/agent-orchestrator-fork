package ladoqueue

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladoroutine"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// ladoHeavyHead is the command that takes a heavy run turn (#257).
const ladoHeavyHead = "ao lado heavy"

// heavyInnerAsks are the heavy run forms whose inner command ladoroutine
// does not allow on its own: `timeout` has no rule there, so the wrapped
// form only has to give the inner command's answer.
var heavyInnerAsks = map[string]bool{
	`ao lado heavy -- timeout 600 go test ./...`: true,
}

// promptAOCommand finds an ao command the prompts quote in backticks.
var promptAOCommand = regexp.MustCompile("`(ao [^`]*)`")

// promptAOWord is a subcommand or flag word of a quoted ao command.
var promptAOWord = regexp.MustCompile(`^-{0,2}[a-z][a-z-]*$`)

// promptAOHead is the part of a quoted ao command before its first
// placeholder or quoted value: the command and flags a worker copies.
func promptAOHead(cmd string) string {
	var head []string
	for _, w := range strings.Fields(cmd) {
		if !promptAOWord.MatchString(w) {
			break
		}
		head = append(head, w)
	}
	return strings.Join(head, " ")
}

// routinePromptCommands are the ao commands the LADO prompts of this
// package tell a worker to run, each in a form a worker sends: by the head
// promptAOHead finds in the prompt text. Every head the prompts quote must
// be here (#196), so a new instruction cannot ask for approval unnoticed.
func routinePromptCommands(artifacts string) map[string][]string {
	review := strings.NewReplacer(
		"<approved|changes_requested>", "changes_requested",
		"<the findings: one line or more per thing to fix, \"- [P1|P2] path:line — what is wrong\"; when approved, leave it empty or write a short note>",
		"- [P1] backend/a.go:12 — the error is dropped\n- [P2] backend/b.go:3 — \"x\" is unused",
	).Replace(ladotask.PartReviewSubmitCommand("lpr-1"))
	return map[string][]string{
		"ao report": {
			`ao report --checkpoint --note "first part merged; the second starts"`,
		},
		"ao report --done": {
			`ao report --done --note "one paragraph"`,
			`ao report --done --note "fixed" --question "Should the cache also key on locale?" --question "Keep the old flag?"`,
			`ao report --done --pr-created https://github.com/o/r/pull/12 --artifact ` + artifacts + `/lado/verify/after.png --note "done"`,
			`ao report --done --pr-reviewed https://github.com/o/r/pull/12 --note "reviewed" 2>&1 | tail -3`,
		},
		"ao report --done --note": {
			`ao report --done --note "changed backend/a.go and its test; go test ./internal/... passes"`,
		},
		"ao report --needs-input": {
			`ao report --needs-input --note "Which number should the migration use?"`,
		},
		"ao report --needs-input --note": {
			// The Ask form: a note over several lines inside the quotes.
			"ao report --needs-input --note \"Should the cache key include the locale?\n" +
				"Options: yes (one entry per locale) / no (one shared entry)\n" +
				"Recommendation: yes, the pages differ by locale.\n" +
				"If no answer: the work waits.\n" +
				"Background: the pages differ by locale.\"",
		},
		"ao report --stuck --note": {
			`ao report --stuck --note "https://github.com/o/r/pull/12 PRRT_kwDOabc: resolve-comments failed: 403"`,
		},
		"ao report --checkpoint --note": {
			`ao report --checkpoint --note "PRRT_kwDOabc: the reviewer's change would break the API"`,
		},
		"ao pr resolve-comments": {
			`ao pr resolve-comments 12 PRRT_kwDOabc PRRT_kwDOdef`,
			`ao pr resolve-comments 12`,
		},
		"ao lado part-review submit": {review},
		"ao lado knowledge write --base": {
			"ao lado knowledge write --note area-map --base 4 <<'LADO_NOTE_EOF'\n---\ntitle: one line\nkind: map\nsources:\n  - path: backend/a.go\n---\n\nThe note.\nLADO_NOTE_EOF",
			"ao lado knowledge write --note new-map <<'LADO_NOTE_EOF'\n---\ntitle: one line\nkind: map\n---\n\nThe note.\nLADO_NOTE_EOF",
		},
		"ao lado knowledge merge --into": {
			"ao lado knowledge merge --into area-map --base 4 --from part-a-map@2 --from part-b-map@1 <<'LADO_NOTE_EOF'\n---\ntitle: one line\nkind: map\n---\n\nThe merged note.\nLADO_NOTE_EOF",
		},
		"ao lado knowledge archive --superseded-by": {
			"ao lado knowledge archive --note old-map --base 2 --superseded-by area-map <<'LADO_NOTE_EOF'\nThe area note now covers it.\nLADO_NOTE_EOF",
		},
		"ao artifact add": {
			`ao artifact add ` + artifacts + `/lado/verify/test-log.md`,
			`mkdir -p ` + artifacts + `/lado/verify && ao artifact add ` + artifacts + `/lado/verify/test-log.md 2>&1 | tail -2`,
		},
		// #257: the wrapped command is judged as the command inside it
		// (ladoroutine, the cli part), so these get the inner command's
		// answer rather than ao_self.
		ladoHeavyHead: {
			`ao lado heavy -- go test ./...`,
			`cd backend && ao lado heavy -- go test ./...`,
			`ao lado heavy -- timeout 600 go test ./...`,
			`ao lado heavy -- npx vitest run`,
		},
		"ao lado browser": {
			`ao lado browser snapshot`,
			`ao lado browser click e3`,
			`ao lado browser screenshot --filename ` + artifacts + `/lado/verify/after.png`,
			`ao lado browser screenshot --full-page --filename=` + artifacts + `/lado/verify/after.png`,
		},
	}
}

func TestPromptAOCommandsAreRoutine(t *testing.T) {
	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	heads := map[string]bool{}
	for _, path := range sources {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range promptAOCommand.FindAllStringSubmatch(string(raw), -1) {
			heads[promptAOHead(m[1])] = true
		}
	}
	if len(heads) < 10 {
		t.Fatalf("found only %d ao commands in the prompts; the scan is broken", len(heads))
	}

	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	worktree, artifacts := filepath.Join(root, "wt"), filepath.Join(root, "artifacts", "sess-1")
	// backend is the folder the heavy run forms cd into.
	for _, dir := range []string{filepath.Join(worktree, "backend"), filepath.Join(artifacts, "lado", "verify")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	commands := routinePromptCommands(artifacts)

	sorted := make([]string, 0, len(heads))
	for head := range heads {
		sorted = append(sorted, head)
	}
	sort.Strings(sorted)
	for _, head := range sorted {
		if len(commands[head]) == 0 {
			t.Errorf("the prompts quote %q: add the forms a worker sends to routinePromptCommands", head)
		}
	}
	decide := func(cmd string) ladoroutine.Decision {
		return ladoroutine.Decide(ladoroutine.Input{
			Command:     cmd,
			Worktree:    worktree,
			ArtifactDir: artifacts,
		})
	}
	// Until the cli part of #257 teaches ladoroutine `ao lado heavy`, the
	// wrapped forms ask; the probe leaves the wrapped forms out then, and
	// checks them once it allows a wrapped read-only command. The inner
	// commands are checked either way.
	heavyKnown := decide(ladoHeavyHead + " -- git status").Allow
	for head, forms := range commands {
		for _, cmd := range forms {
			d := decide(cmd)
			if head == ladoHeavyHead {
				inner := strings.Replace(cmd, ladoHeavyHead+" -- ", "", 1)
				want := decide(inner)
				if !want.Allow && !heavyInnerAsks[cmd] {
					t.Errorf("%s: the inner command %q asks: %s", head, inner, want.Reason)
				}
				if !heavyKnown {
					t.Logf("ladoroutine does not know %q yet; %q itself is not checked", ladoHeavyHead, cmd)
					continue
				}
				if d.Allow != want.Allow || d.Category != want.Category {
					t.Errorf("%s: %q = allow %v as %q, want the inner command's allow %v as %q", head, cmd, d.Allow, d.Category, want.Allow, want.Category)
				}
				continue
			}
			if !d.Allow {
				t.Errorf("%s: %q asks: %s", head, cmd, d.Reason)
			} else if d.Category != domain.LadoRoutineAOSelf && d.Category != domain.LadoRoutineArtifactWrite {
				t.Errorf("%s: %q allowed as %q, want ao_self", head, cmd, d.Category)
			}
		}
	}
}

// A note piped in from a quoted here-document is the same as one written
// after the command.
func TestPromptAOHeredocPipe(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	worktree := filepath.Join(root, "wt")
	if err := os.MkdirAll(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := "cat <<'LADO_NOTE_EOF' | ao lado knowledge write --note area-map --base 4\n---\ntitle: x\n---\nbody\nLADO_NOTE_EOF"
	if d := ladoroutine.Decide(ladoroutine.Input{Command: cmd, Worktree: worktree}); !d.Allow {
		t.Fatalf("%q asks: %s", cmd, d.Reason)
	}
}
