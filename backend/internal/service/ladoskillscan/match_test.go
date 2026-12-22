package ladoskillscan

import (
	"testing"
	"time"
)

func TestPathMatches(t *testing.T) {
	const p = ".claude/skills/verify/SKILL.md"
	cases := []struct {
		arg  string
		want bool
	}{
		{p, true},
		{"./" + p, true},
		{"/home/u/wt/" + p, true},
		{"/home/u/wt/./" + p, true},
		{"/" + p, true},
		{"x" + p, false},
		{"/home/u/wt/x" + p, false},
		{"wt/" + p, false},
		{"../wt/" + p, false},
		{".claude/skills/verify", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := pathMatches(tc.arg, p); got != tc.want {
			t.Errorf("pathMatches(%q) = %v, want %v", tc.arg, got, tc.want)
		}
	}
}

func TestShellHits(t *testing.T) {
	const p = ".claude/skills/verify/SKILL.md"
	cases := []struct {
		command string
		want    string // "", "read" or "ambiguous"
	}{
		{"cat " + p, "read"},
		{"cat ./" + p, "read"},
		{"sed -n '1,120p' /home/u/wt/" + p, "read"},
		{"head -n 50 " + p, "read"},
		{"tail -20 " + p, "read"},
		{"bat --plain " + p, "read"},
		{"nl -ba " + p + " | sed -n '1,80p'", "read"},
		{"less " + p, "read"},
		{"/usr/bin/cat " + p, "read"},
		{"LC_ALL=C cat " + p, "read"},
		{"env FOO=1 cat " + p, "read"},
		{"cd /home/u/wt && cat " + p + " 2>/dev/null", "read"},
		{"cat < " + p, "read"},
		{"cat '" + p + "'", "read"},
		{`cat "` + p + `"`, "read"},
		{"cat .claude/skills/other/SKILL.md " + p, "read"},
		{`bash -lc "cat ` + p + `"`, "read"},
		{"(cat " + p + ")", "read"},
		{"grep -n LADO " + p, "ambiguous"},
		{"wc -l " + p, "ambiguous"},
		{"sed -i 's/a/b/' " + p, "ambiguous"},
		{"cat notes.md > " + p, "ambiguous"},
		{"cat ../wt/" + p, "ambiguous"},
		{"python3 tool.py --file=" + p, "ambiguous"},
		{"echo 'do not cat " + p + "'", "ambiguous"},
		{"cat .claude/skills/other/SKILL.md", ""},
		{"ls .claude/skills", ""},
	}
	for _, tc := range cases {
		hits := shellHits(tc.command, []Target{target("verify")}, time.Time{})
		got := ""
		switch {
		case len(hits) > 1:
			got = "several"
		case len(hits) == 1 && hits[0].Ambiguous:
			got = "ambiguous"
		case len(hits) == 1:
			got = "read"
		}
		if got != tc.want {
			t.Errorf("shellHits(%q) = %s (%+v), want %q", tc.command, got, hits, tc.want)
		}
		if len(hits) == 1 && (hits[0].Name != "verify" || hits[0].How != HowShellRead || hits[0].Path != p) {
			t.Errorf("shellHits(%q) = %+v, want verify by shell_read at %s", tc.command, hits[0], p)
		}
	}
}

// One command can read two skills, and a skill kept in both .claude/skills
// and .agents/skills is read through either path.
func TestShellHitsSeveralTargetsAndPaths(t *testing.T) {
	both := Target{Name: "verify", Paths: []string{".claude/skills/verify/SKILL.md", ".agents/skills/verify/SKILL.md"}}
	tgts := []Target{both, target("bug-triage")}
	hits := shellHits("cat .agents/skills/verify/SKILL.md .claude/skills/bug-triage/SKILL.md", tgts, time.Time{})
	got := hitSummary(hits)
	want := map[string]string{
		"verify":     "shell_read .agents/skills/verify/SKILL.md",
		"bug-triage": "shell_read .claude/skills/bug-triage/SKILL.md",
	}
	if len(got) != len(want) || got["verify"] != want["verify"] || got["bug-triage"] != want["bug-triage"] {
		t.Fatalf("hits = %v, want %v", got, want)
	}
	// The read through one path wins over the other path's mere mention.
	hits = shellHits("grep x .claude/skills/verify/SKILL.md; cat .agents/skills/verify/SKILL.md", []Target{both}, time.Time{})
	if got := hitSummary(hits)["verify"]; got != "shell_read .agents/skills/verify/SKILL.md" {
		t.Fatalf("hit = %q, want the cat of the .agents path", got)
	}
}

func TestFileHitsBothPaths(t *testing.T) {
	both := Target{Name: "verify", Paths: []string{".claude/skills/verify/SKILL.md", ".agents/skills/verify/SKILL.md"}}
	for _, file := range []string{"/wt/.claude/skills/verify/SKILL.md", "/wt/.agents/skills/verify/SKILL.md", ".agents/skills/verify/SKILL.md"} {
		hits := fileHits(file, HowFileRead, []Target{both}, time.Time{})
		if len(hits) != 1 || hits[0].Name != "verify" || hits[0].How != HowFileRead {
			t.Errorf("fileHits(%q) = %+v, want verify", file, hits)
		}
	}
	if hits := fileHits("/wt/.claude/skills/verify/README.md", HowFileRead, []Target{both}, time.Time{}); len(hits) != 0 {
		t.Errorf("a README counted as the skill: %+v", hits)
	}
}

func TestSkillToolHits(t *testing.T) {
	both := Target{Name: "verify", Paths: []string{".agents/skills/verify/SKILL.md", ".claude/skills/verify/SKILL.md"}}
	renamed := Target{Name: "PR description", Paths: []string{".agents/skills/pr-description/SKILL.md"}}
	noPath := Target{Name: "lone"}
	tgts := []Target{both, renamed, noPath}
	cases := []struct {
		skill, name, path string
	}{
		{"verify", "verify", ".claude/skills/verify/SKILL.md"},
		{"/verify", "verify", ".claude/skills/verify/SKILL.md"},
		{"pr-description", "PR description", ".agents/skills/pr-description/SKILL.md"},
		{"PR description", "PR description", ".agents/skills/pr-description/SKILL.md"},
		{"lone", "lone", ""},
		{"verify-extra", "", ""},
		{"plugin:verify", "", ""},
		{"", "", ""},
	}
	for _, tc := range cases {
		hits := skillToolHits(tc.skill, tgts, time.Time{})
		if tc.name == "" {
			if len(hits) != 0 {
				t.Errorf("skillToolHits(%q) = %+v, want none", tc.skill, hits)
			}
			continue
		}
		if len(hits) != 1 || hits[0].Name != tc.name || hits[0].Path != tc.path || hits[0].How != HowSkillTool {
			t.Errorf("skillToolHits(%q) = %+v, want %s at %q", tc.skill, hits, tc.name, tc.path)
		}
	}
}

func TestCodexCommand(t *testing.T) {
	cases := []struct {
		raw, want string
		ok        bool
	}{
		{`"cat a"`, "cat a", true},
		{`["bash","-lc","cat a && echo"]`, "cat a && echo", true},
		{`["/bin/zsh","-c","cat a"]`, "cat a", true},
		{`["cat","a b"]`, "cat 'a b'", true},
		{`[]`, "", false},
		{`""`, "", false},
		{``, "", false},
		{`{"x":1}`, "", false},
	}
	for _, tc := range cases {
		got, ok := codexCommand([]byte(tc.raw))
		if got != tc.want || ok != tc.ok {
			t.Errorf("codexCommand(%s) = %q, %v; want %q, %v", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

func TestOutputExitCode(t *testing.T) {
	cases := []struct {
		raw  string
		want int // -1 for none
	}{
		{`"Chunk ID: 1\nWall time: 0.1 seconds\nProcess exited with code 0\nOutput:\nx"`, 0},
		{`"Chunk ID: 1\nProcess exited with code 127\nOutput:\nnode: not found"`, 127},
		{`"Exit code: 0\nWall time: 0 seconds\nOutput:\nSuccess."`, 0},
		{`"{\"output\":\"x\",\"metadata\":{\"exit_code\":2}}"`, 2},
		{`"Chunk ID: 1\nProcess running with session ID 7\nOutput:\n"`, -1},
		{`"Chunk ID: 1\nOutput:\nProcess exited with code 0\n"`, -1},
		{`"aborted by user"`, -1},
	}
	for _, tc := range cases {
		code := outputExitCode([]byte(tc.raw))
		got := -1
		if code != nil {
			got = *code
		}
		if got != tc.want {
			t.Errorf("outputExitCode(%s) = %d, want %d", tc.raw, got, tc.want)
		}
	}
}
