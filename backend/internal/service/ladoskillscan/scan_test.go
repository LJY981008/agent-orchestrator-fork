package ladoskillscan

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func target(name string, paths ...string) Target {
	if len(paths) == 0 {
		paths = []string{".claude/skills/" + name + "/SKILL.md"}
	}
	return Target{Name: name, Paths: paths}
}

func targets(names ...string) []Target {
	out := make([]Target, 0, len(names))
	for _, n := range names {
		out = append(out, target(n))
	}
	return out
}

// hitSummary is "name how path [ambiguous]" for each hit, sorted by name.
func hitSummary(hits []Hit) map[string]string {
	out := map[string]string{}
	for _, h := range hits {
		s := h.How + " " + h.Path
		if h.Ambiguous {
			s += " ambiguous"
		}
		if _, dup := out[h.Name]; dup {
			out[h.Name] = "DUPLICATE"
			continue
		}
		out[h.Name] = s
	}
	return out
}

func scanFile(t *testing.T, file string, kind Kind, tgts []Target, prev State) ([]Hit, State) {
	t.Helper()
	hits, next, err := Scan(context.Background(), file, kind, tgts, prev)
	if err != nil {
		t.Fatalf("Scan(%s): %v", file, err)
	}
	return hits, next
}

func fileSize(t *testing.T, file string) int64 {
	t.Helper()
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

func writeFile(t *testing.T, file, content string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func appendFile(t *testing.T, file, content string) {
	t.Helper()
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
}

// testdataLines returns the lines of a testdata file, each with its newline.
func testdataLines(t *testing.T, name string) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.SplitAfter(strings.TrimSuffix(string(raw), "\n"), "\n")
}

var claudeTargets = append(targets(
	"verify", "bug-triage", "ao-desktop-dev", "missing", "failing",
	"sidechain-only", "blob-only", "grep-only", "prose-only", "never",
), target("pr-description", ".claude/skills/pr-description/SKILL.md", ".agents/skills/pr-description/SKILL.md"))

func TestClaudeTranscript(t *testing.T) {
	file := filepath.Join("testdata", "claude.jsonl")
	hits, next := scanFile(t, file, KindClaude, claudeTargets, State{})
	want := map[string]string{
		"verify":         "skill_tool .claude/skills/verify/SKILL.md",
		"pr-description": "file_read .agents/skills/pr-description/SKILL.md",
		"bug-triage":     "shell_read .claude/skills/bug-triage/SKILL.md",
		"ao-desktop-dev": "shell_read .claude/skills/ao-desktop-dev/SKILL.md",
		"grep-only":      "shell_read .claude/skills/grep-only/SKILL.md ambiguous",
	}
	if got := hitSummary(hits); !reflect.DeepEqual(got, want) {
		t.Fatalf("hits = %v\nwant %v", got, want)
	}
	if next.Offset != fileSize(t, file) {
		t.Fatalf("offset = %d, want the file's size %d", next.Offset, fileSize(t, file))
	}
	if len(next.Pending) != 0 {
		t.Fatalf("pending = %+v, want none: every call had its result", next.Pending)
	}
	// Seven tool calls in the main chain; the sidechain's and the request
	// blobs' are not counted.
	if next.ToolCalls != 7 {
		t.Fatalf("tool calls = %d, want 7", next.ToolCalls)
	}
	for _, h := range hits {
		if h.At.IsZero() {
			t.Fatalf("hit %+v has no time", h)
		}
	}
	if verify := hits[0]; verify.Name != "verify" || !verify.At.Equal(time.Date(2026, 12, 1, 11, 0, 4, 0, time.UTC)) {
		t.Fatalf("first hit = %+v, want verify at its result's time", verify)
	}
}

var codexTargets = append(targets(
	"verify", "bug-triage", "ao-desktop-dev", "item-ok", "item-fail", "end-ok", "running", "prose",
), target("pr-description", ".claude/skills/pr-description/SKILL.md", ".agents/skills/pr-description/SKILL.md"))

func TestCodexRollout(t *testing.T) {
	file := filepath.Join("testdata", "codex.jsonl")
	hits, next := scanFile(t, file, KindCodex, codexTargets, State{})
	want := map[string]string{
		"verify":         "shell_read .claude/skills/verify/SKILL.md",
		"bug-triage":     "shell_read .claude/skills/bug-triage/SKILL.md ambiguous",
		"ao-desktop-dev": "shell_read .claude/skills/ao-desktop-dev/SKILL.md",
		"item-ok":        "shell_read .claude/skills/item-ok/SKILL.md",
		"end-ok":         "shell_read .claude/skills/end-ok/SKILL.md",
		"running":        "shell_read .claude/skills/running/SKILL.md ambiguous",
	}
	if got := hitSummary(hits); !reflect.DeepEqual(got, want) {
		t.Fatalf("hits = %v\nwant %v", got, want)
	}
	if next.Offset != fileSize(t, file) || len(next.Pending) != 0 {
		t.Fatalf("next = %+v, want the whole file read and nothing pending", next)
	}
	if next.ToolCalls != 8 {
		t.Fatalf("tool calls = %d, want 8", next.ToolCalls)
	}
}

func TestEmptyTargetsFindNothing(t *testing.T) {
	for _, kind := range []Kind{KindClaude, KindCodex} {
		hits, next := scanFile(t, filepath.Join("testdata", string(kind)+".jsonl"), kind, nil, State{})
		if len(hits) != 0 || len(next.Pending) != 0 || next.ToolCalls == 0 {
			t.Fatalf("%s: hits %+v next %+v, want no hit but the calls counted", kind, hits, next)
		}
	}
}

// The call and its result land in two passes: the call waits as pending, and
// the result in the next pass makes it a read. The same holds for a failed
// result, which settles the call without a read.
func TestCallAndResultInTwoPasses(t *testing.T) {
	cases := []struct {
		kind        Kind
		file        string
		call, reply int // indexes into the testdata lines
		tgt         string
		want        string
	}{
		{KindClaude, "claude.jsonl", 3, 4, "verify", "skill_tool .claude/skills/verify/SKILL.md"},
		{KindClaude, "claude.jsonl", 8, 9, "ao-desktop-dev", "shell_read .claude/skills/ao-desktop-dev/SKILL.md"},
		{KindClaude, "claude.jsonl", 12, 13, "failing", ""},
		{KindCodex, "codex.jsonl", 3, 4, "verify", "shell_read .claude/skills/verify/SKILL.md"},
		{KindCodex, "codex.jsonl", 5, 6, "pr-description", ""},
	}
	for _, tc := range cases {
		t.Run(string(tc.kind)+"/"+tc.tgt, func(t *testing.T) {
			lines := testdataLines(t, tc.file)
			file := filepath.Join(t.TempDir(), "session.jsonl")
			writeFile(t, file, lines[tc.call])
			tgts := []Target{target(tc.tgt, ".claude/skills/"+tc.tgt+"/SKILL.md", ".agents/skills/"+tc.tgt+"/SKILL.md")}
			hits, st := scanFile(t, file, tc.kind, tgts, State{})
			if len(hits) != 0 || len(st.Pending) != 1 {
				t.Fatalf("first pass: hits %+v pending %+v, want the call pending", hits, st.Pending)
			}
			// The state survives a JSON round trip, as the caller stores it.
			raw, err := json.Marshal(st)
			if err != nil {
				t.Fatal(err)
			}
			var stored State
			if err := json.Unmarshal(raw, &stored); err != nil {
				t.Fatal(err)
			}
			appendFile(t, file, lines[tc.reply])
			hits, st = scanFile(t, file, tc.kind, tgts, stored)
			got := strings.Replace(hitSummary(hits)[tc.tgt], ".agents/", ".claude/", 1)
			if got != tc.want || len(st.Pending) != 0 {
				t.Fatalf("second pass: hit %q pending %+v, want %q and nothing pending", got, st.Pending, tc.want)
			}
		})
	}
}

// A line still being written is left for the next pass.
func TestPartialLastLineIsReadNextPass(t *testing.T) {
	lines := testdataLines(t, "claude.jsonl")
	call, reply := lines[3], lines[4]
	file := filepath.Join(t.TempDir(), "session.jsonl")
	half := len(reply) / 2
	writeFile(t, file, call+reply[:half])
	tgts := targets("verify")
	hits, st := scanFile(t, file, KindClaude, tgts, State{})
	if len(hits) != 0 || st.Offset != int64(len(call)) {
		t.Fatalf("first pass: hits %+v offset %d, want none and the offset after the call (%d)", hits, st.Offset, len(call))
	}
	appendFile(t, file, reply[half:])
	hits, st = scanFile(t, file, KindClaude, tgts, st)
	if len(hits) != 1 || hits[0].Name != "verify" || st.Offset != int64(len(call)+len(reply)) {
		t.Fatalf("second pass: hits %+v offset %d, want verify and the whole file", hits, st.Offset)
	}
	// Nothing new: no hit and the same state.
	again, st2 := scanFile(t, file, KindClaude, tgts, st)
	if len(again) != 0 || !reflect.DeepEqual(st2, st) {
		t.Fatalf("third pass: hits %+v state %+v, want none and %+v", again, st2, st)
	}
}

// A file shorter than the offset was replaced: it is read from its start,
// and the old pending calls are dropped.
func TestShrunkFileIsReadFromStart(t *testing.T) {
	lines := testdataLines(t, "claude.jsonl")
	file := filepath.Join(t.TempDir(), "session.jsonl")
	writeFile(t, file, strings.Join(lines, ""))
	_, st := scanFile(t, file, KindClaude, claudeTargets, State{})
	st.Pending = []PendingCall{{ID: "toolu_old", Hits: []Hit{{Name: "verify", How: HowSkillTool}}}}
	writeFile(t, file, lines[3]+lines[4])
	hits, next := scanFile(t, file, KindClaude, claudeTargets, st)
	if got := hitSummary(hits); got["verify"] != "skill_tool .claude/skills/verify/SKILL.md" || len(got) != 1 {
		t.Fatalf("hits after the file shrank = %v, want verify read again", got)
	}
	if next.Offset != fileSize(t, file) || len(next.Pending) != 0 || next.ToolCalls != 1 {
		t.Fatalf("next = %+v, want the new file read from its start", next)
	}
}

func TestPendingKeepsTheNewest200(t *testing.T) {
	var b strings.Builder
	for i := range 205 {
		fmt.Fprintf(&b, `{"type":"assistant","isSidechain":false,"timestamp":"2026-12-01T11:00:00Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_%03d","name":"Skill","input":{"skill":"verify"}}]}}`+"\n", i)
	}
	file := filepath.Join(t.TempDir(), "session.jsonl")
	writeFile(t, file, b.String())
	tgts := targets("verify")
	_, st := scanFile(t, file, KindClaude, tgts, State{})
	if len(st.Pending) != maxPending || st.Pending[0].ID != "toolu_005" || st.Pending[maxPending-1].ID != "toolu_204" {
		t.Fatalf("pending = %d calls from %s, want %d from toolu_005", len(st.Pending), st.Pending[0].ID, maxPending)
	}
	appendFile(t, file, `{"type":"user","timestamp":"2026-12-01T11:00:01Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_001","content":"Launching skill: verify"}]}}`+"\n")
	hits, st := scanFile(t, file, KindClaude, tgts, st)
	if len(hits) != 0 {
		t.Fatalf("a dropped call's result made hits %+v", hits)
	}
	appendFile(t, file, `{"type":"user","timestamp":"2026-12-01T11:00:02Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_204","content":"Launching skill: verify"}]}}`+"\n")
	hits, st = scanFile(t, file, KindClaude, tgts, st)
	if len(hits) != 1 || len(st.Pending) != maxPending-1 {
		t.Fatalf("hits %+v pending %d, want one read and %d pending", hits, len(st.Pending), maxPending-1)
	}
}

func TestOnePassReadsAtMostTheLimit(t *testing.T) {
	old := maxReadPerPass
	t.Cleanup(func() { maxReadPerPass = old })
	lines := testdataLines(t, "claude.jsonl")
	file := filepath.Join(t.TempDir(), "session.jsonl")
	huge := `{"type":"assistant","message":{"content":"` + strings.Repeat("x", 4096) + `"}}` + "\n"
	writeFile(t, file, lines[3]+huge+lines[4])
	maxReadPerPass = int64(len(lines[3]) + 10)
	tgts := targets("verify")
	var st State
	var all []Hit
	// The line longer than the limit is skipped a limit at a time.
	for pass := 0; pass < 50 && st.Offset < fileSize(t, file); pass++ {
		hits, next := scanFile(t, file, KindClaude, tgts, st)
		if next.Offset == st.Offset || next.Offset-st.Offset > maxReadPerPass {
			t.Fatalf("pass %d read %d bytes, want 1 to %d", pass, next.Offset-st.Offset, maxReadPerPass)
		}
		all = append(all, hits...)
		st = next
	}
	if st.Offset != fileSize(t, file) || len(all) != 1 || all[0].Name != "verify" {
		t.Fatalf("after the passes: offset %d of %d, hits %+v", st.Offset, fileSize(t, file), all)
	}
}

func TestCancelledContextKeepsPrev(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	prev := State{Offset: 0, ToolCalls: 3}
	_, next, err := Scan(ctx, filepath.Join("testdata", "claude.jsonl"), KindClaude, claudeTargets, prev)
	if err == nil || !reflect.DeepEqual(next, prev) {
		t.Fatalf("err %v next %+v, want the context's error and prev", err, next)
	}
}

func TestUnknownKindIsAnError(t *testing.T) {
	if _, _, err := Scan(context.Background(), filepath.Join("testdata", "claude.jsonl"), Kind("opencode"), nil, State{}); err == nil {
		t.Fatal("an unknown kind scanned without an error")
	}
}

// Of several reads of one target in a pass, the sure one wins over an
// ambiguous one, whichever came first.
func TestSureReadWinsOverAmbiguous(t *testing.T) {
	file := filepath.Join(t.TempDir(), "session.jsonl")
	writeFile(t, file, strings.Join([]string{
		`{"type":"assistant","timestamp":"2026-12-01T11:00:00Z","message":{"content":[{"type":"tool_use","id":"a","name":"Bash","input":{"command":"wc -l .claude/skills/verify/SKILL.md"}}]}}`,
		`{"type":"user","timestamp":"2026-12-01T11:00:01Z","message":{"content":[{"type":"tool_result","tool_use_id":"a","content":"10"}]}}`,
		`{"type":"assistant","timestamp":"2026-12-01T11:00:02Z","message":{"content":[{"type":"tool_use","id":"b","name":"Read","input":{"file_path":".claude/skills/verify/SKILL.md"}}]}}`,
		`{"type":"user","timestamp":"2026-12-01T11:00:03Z","message":{"content":[{"type":"tool_result","tool_use_id":"b","content":"---"}]}}`,
	}, "\n")+"\n")
	hits, _ := scanFile(t, file, KindClaude, targets("verify"), State{})
	if got := hitSummary(hits); got["verify"] != "file_read .claude/skills/verify/SKILL.md" {
		t.Fatalf("hits = %v, want the Read", got)
	}
}
