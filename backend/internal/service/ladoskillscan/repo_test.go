package ladoskillscan

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The skill paths of a workspace project (#239): the "back" and "front"
// repositories both keep a "verify" skill, and the parent folder one too.
const (
	backVerify   = "back/.claude/skills/verify/SKILL.md"
	frontVerify  = "front/.claude/skills/verify/SKILL.md"
	rootVerify   = ".claude/skills/verify/SKILL.md"
	appVerify    = "app/.claude/skills/verify/SKILL.md"
	svcAppVerify = "services/app/.claude/skills/verify/SKILL.md"
)

func TestRepoSplit(t *testing.T) {
	cases := []struct{ p, repo, rest string }{
		{backVerify, "back", rootVerify},
		{svcAppVerify, "services/app", rootVerify},
		{"back/.agents/skills/verify/SKILL.md", "back", ".agents/skills/verify/SKILL.md"},
		{rootVerify, "", rootVerify},
		{"./back/.claude/skills/verify/SKILL.md", "back", rootVerify},
		{"back/docs/SKILL.md", "", "back/docs/SKILL.md"},
	}
	for _, tc := range cases {
		if repo, rest := repoSplit(tc.p); repo != tc.repo || rest != tc.rest {
			t.Errorf("repoSplit(%q) = %q, %q; want %q, %q", tc.p, repo, rest, tc.repo, tc.rest)
		}
	}
}

func TestArgMatchRepos(t *testing.T) {
	cases := []struct {
		arg, p string
		rivals []string
		want   match
	}{
		// The path with its repository's folder is the repository's.
		{backVerify, backVerify, []string{frontVerify}, matchSure},
		{"./" + backVerify, backVerify, []string{frontVerify}, matchSure},
		{"/wt/" + backVerify, backVerify, []string{frontVerify}, matchSure},
		{"/wt/" + frontVerify, backVerify, []string{frontVerify}, matchNone},
		{frontVerify, backVerify, []string{frontVerify}, matchNone},
		// The path inside the repository is the repository's only with no
		// rival.
		{rootVerify, backVerify, nil, matchSure},
		{"./" + rootVerify, backVerify, nil, matchSure},
		{rootVerify, backVerify, []string{frontVerify}, matchUnsure},
		{rootVerify, backVerify, []string{rootVerify}, matchUnsure},
		{"/wt/" + rootVerify, backVerify, nil, matchNone},
		// The parent folder's skill: a relative path may be a child's after
		// a cd, an absolute one under a child folder is the child's.
		{rootVerify, rootVerify, []string{backVerify}, matchUnsure},
		{rootVerify, rootVerify, []string{"back/.agents/skills/verify/SKILL.md"}, matchSure},
		{"/wt/" + rootVerify, rootVerify, []string{backVerify}, matchSure},
		{"/wt/" + backVerify, rootVerify, []string{backVerify}, matchNone},
		// Of two folders that end alike, the longer is the file's.
		{"/wt/" + svcAppVerify, appVerify, []string{svcAppVerify}, matchNone},
		{"/wt/" + appVerify, appVerify, []string{svcAppVerify}, matchSure},
		{"/wt/" + svcAppVerify, svcAppVerify, []string{appVerify}, matchSure},
		{appVerify, appVerify, []string{svcAppVerify}, matchUnsure},
	}
	for _, tc := range cases {
		if got := argMatch(tc.arg, tc.p, tc.rivals); got != tc.want {
			t.Errorf("argMatch(%q, %q, %q) = %d, want %d", tc.arg, tc.p, tc.rivals, got, tc.want)
		}
	}
}

// shellOutcome is "" (no hit), "read", "ambiguous" or "several".
func shellOutcome(hits []Hit) string {
	switch {
	case len(hits) > 1:
		return "several"
	case len(hits) == 1 && hits[0].Ambiguous:
		return "ambiguous"
	case len(hits) == 1:
		return "read"
	}
	return ""
}

func TestShellHitsRepos(t *testing.T) {
	withRival := Target{Name: "verify", Paths: []string{backVerify}, Rivals: []string{frontVerify}}
	alone := Target{Name: "verify", Paths: []string{backVerify}}
	root := Target{Name: "./verify", Paths: []string{rootVerify}, Rivals: []string{backVerify}}
	cases := []struct {
		command string
		tgt     Target
		want    string
	}{
		{"cat " + backVerify, withRival, "read"},
		{"sed -n '1,80p' /home/u/wt/" + backVerify, withRival, "read"},
		{"cd back && cat " + rootVerify, withRival, "ambiguous"},
		{"cd back && cat " + rootVerify, alone, "read"},
		{"cd back && cat ./" + rootVerify, alone, "read"},
		{"cat " + frontVerify, withRival, ""},
		{"cat " + frontVerify, alone, ""},
		{"cat /home/u/wt/" + frontVerify, withRival, ""},
		{"grep -n x " + backVerify, withRival, "ambiguous"},
		{"cd back && grep -n x " + rootVerify, alone, "ambiguous"},
		{"cat " + frontVerify + " " + backVerify, withRival, "read"},
		{"cat " + rootVerify + "; cat " + backVerify, withRival, "read"},
		// The parent folder's own skill.
		{"cat " + rootVerify, root, "ambiguous"},
		{"cat /home/u/wt/" + rootVerify, root, "read"},
		{"cat " + backVerify, root, ""},
		{"cat /home/u/wt/" + backVerify, root, ""},
	}
	for _, tc := range cases {
		hits := shellHits(tc.command, []Target{tc.tgt}, time.Time{})
		if got := shellOutcome(hits); got != tc.want {
			t.Errorf("shellHits(%q, %+v) = %s (%+v), want %q", tc.command, tc.tgt, got, hits, tc.want)
		}
		if len(hits) == 1 && hits[0].Path != tc.tgt.Paths[0] {
			t.Errorf("shellHits(%q) path = %q, want the target's %q", tc.command, hits[0].Path, tc.tgt.Paths[0])
		}
	}
}

func TestFileHitsRepos(t *testing.T) {
	both := []string{backVerify, "back/.agents/skills/verify/SKILL.md"}
	withRival := Target{Name: "verify", Paths: both, Rivals: []string{frontVerify}}
	alone := Target{Name: "verify", Paths: both}
	cases := []struct {
		file string
		tgt  Target
		want string
	}{
		{"/wt/" + backVerify, withRival, "read"},
		{"/wt/back/.agents/skills/verify/SKILL.md", withRival, "read"},
		{backVerify, withRival, "read"},
		{rootVerify, withRival, "ambiguous"},
		{rootVerify, alone, "read"},
		{"/wt/" + frontVerify, withRival, ""},
	}
	for _, tc := range cases {
		hits := fileHits(tc.file, []Target{tc.tgt}, time.Time{})
		if got := shellOutcome(hits); got != tc.want {
			t.Errorf("fileHits(%q) = %s (%+v), want %q", tc.file, got, hits, tc.want)
		}
	}
}

// A Skill tool call by the bare name is a read only with no rival. A name
// with a folder in front is ambiguous: no real transcript shows that form
// (see TestClaudeWorkspaceTranscript).
func TestSkillToolHitsRepos(t *testing.T) {
	both := []string{"back/.agents/skills/verify/SKILL.md", backVerify}
	withRival := Target{Name: "verify", Paths: both, Rivals: []string{frontVerify}}
	alone := Target{Name: "verify", Paths: both}
	named := Target{Name: "back/verify", Paths: both, Rivals: []string{frontVerify}}
	cases := []struct {
		skill string
		tgt   Target
		want  string
	}{
		{"verify", withRival, "ambiguous"},
		{"/verify", withRival, "ambiguous"},
		{"verify", alone, "read"},
		{"verify", named, "ambiguous"},
		{"back:verify", withRival, "ambiguous"},
		{"back:verify", alone, "ambiguous"},
		{"back/verify", alone, "ambiguous"},
		{"back/verify", named, "ambiguous"},
		{"front:verify", withRival, ""},
		{"front/verify", alone, ""},
		{"back:check", alone, ""},
		{"back:", alone, ""},
		{":verify", alone, ""},
	}
	for _, tc := range cases {
		hits := skillToolHits(tc.skill, []Target{tc.tgt}, time.Time{})
		if got := shellOutcome(hits); got != tc.want {
			t.Errorf("skillToolHits(%q, %+v) = %s (%+v), want %q", tc.skill, tc.tgt, got, hits, tc.want)
		}
		// The tool loads the .claude copy of the repository.
		if len(hits) == 1 && (hits[0].Path != backVerify || hits[0].How != HowSkillTool) {
			t.Errorf("skillToolHits(%q) = %+v, want the skill tool at %s", tc.skill, hits[0], backVerify)
		}
	}
	// A single repository's paths have no folder: a prefixed name never
	// matches them, as before (#236).
	single := target("verify")
	for _, skill := range []string{"plugin:verify", "back:verify", "back/verify"} {
		if hits := skillToolHits(skill, []Target{single}, time.Time{}); len(hits) != 0 {
			t.Errorf("skillToolHits(%q) on a single repository = %+v, want none", skill, hits)
		}
	}
}

// testdata/claude_workspace.jsonl holds three lines of a real Claude Code
// 2.1.353 transcript, cut down and renamed (the project's folders, the
// skill, ids and the session): a workspace session started in the parent
// folder, whose skill listing showed a child folder's skill by its bare
// name, called it as {"skill":"verify"}, and got "Launching skill: verify".
// Across all the transcripts on the machine this was written on, no Skill
// call named a skill with a repository's folder in front ("back:verify");
// the only prefixed names were plugins'. So the bare call is checked
// against the real line, and the prefixed form stays ambiguous.
func TestClaudeWorkspaceTranscript(t *testing.T) {
	file := filepath.Join("testdata", "claude_workspace.jsonl")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"name":"Skill","input":{"skill":"verify"}`) || strings.Contains(string(raw), `"skill":"back:`) {
		t.Fatal("the testdata no longer holds the real bare-name call alone")
	}
	cases := []struct {
		name string
		tgt  Target
		want map[string]string
	}{
		{
			"with a rival", Target{Name: "verify", Paths: []string{backVerify}, Rivals: []string{frontVerify}},
			map[string]string{"verify": "skill_tool " + backVerify + " ambiguous"},
		},
		{
			"alone", Target{Name: "verify", Paths: []string{backVerify}},
			map[string]string{"verify": "skill_tool " + backVerify},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits, next := scanFile(t, file, KindClaude, []Target{tc.tgt}, State{})
			if got := hitSummary(hits); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("hits = %v, want %v", got, tc.want)
			}
			if next.ToolCalls != 1 || len(next.Pending) != 0 {
				t.Fatalf("next = %+v, want one call settled", next)
			}
			if !hits[0].At.Equal(time.Date(2026, 12, 21, 8, 6, 23, 779e6, time.UTC)) {
				t.Fatalf("hit at %v, want the result's time", hits[0].At)
			}
		})
	}
}

// A call by the prefixed form, built by hand since no real transcript has
// one, is an unconfirmed read of that repository's skill and no read of the
// other repository's.
func TestPrefixedSkillCallIsAmbiguous(t *testing.T) {
	file := filepath.Join(t.TempDir(), "session.jsonl")
	writeFile(t, file, strings.Join([]string{
		`{"type":"assistant","isSidechain":false,"timestamp":"2026-12-21T08:06:23Z","message":{"content":[{"type":"tool_use","id":"toolu_p","name":"Skill","input":{"skill":"back:verify"}}]}}`,
		`{"type":"user","isSidechain":false,"timestamp":"2026-12-21T08:06:24Z","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_p","content":"Launching skill: back:verify"}]}}`,
	}, "\n")+"\n")
	tgts := []Target{
		{Name: "back/verify", Paths: []string{backVerify}, Rivals: []string{frontVerify}},
		{Name: "front/verify", Paths: []string{frontVerify}, Rivals: []string{backVerify}},
	}
	hits, _ := scanFile(t, file, KindClaude, tgts, State{})
	want := map[string]string{"back/verify": "skill_tool " + backVerify + " ambiguous"}
	if got := hitSummary(hits); !reflect.DeepEqual(got, want) {
		t.Fatalf("hits = %v, want %v", got, want)
	}
}

// A Codex shell read through the repository's folder is the repository's;
// through the path inside it, ambiguous when a rival exists.
func TestCodexReadsRepos(t *testing.T) {
	file := filepath.Join(t.TempDir(), "rollout.jsonl")
	writeFile(t, file, strings.Join([]string{
		`{"timestamp":"2026-12-21T08:00:00Z","type":"event_msg","payload":{"type":"exec_command_end","call_id":"c1","command":["bash","-lc","cat back/.claude/skills/verify/SKILL.md"],"exit_code":0}}`,
		`{"timestamp":"2026-12-21T08:00:01Z","type":"event_msg","payload":{"type":"exec_command_end","call_id":"c2","command":["bash","-lc","cd front && cat .claude/skills/check/SKILL.md"],"exit_code":0}}`,
	}, "\n")+"\n")
	tgts := []Target{
		{Name: "verify", Paths: []string{backVerify}, Rivals: []string{frontVerify}},
		{Name: "check", Paths: []string{"front/.claude/skills/check/SKILL.md"}, Rivals: []string{"back/.claude/skills/check/SKILL.md"}},
	}
	hits, _ := scanFile(t, file, KindCodex, tgts, State{})
	want := map[string]string{
		"verify": "shell_read " + backVerify,
		"check":  "shell_read front/.claude/skills/check/SKILL.md ambiguous",
	}
	if got := hitSummary(hits); !reflect.DeepEqual(got, want) {
		t.Fatalf("hits = %v, want %v", got, want)
	}
}
