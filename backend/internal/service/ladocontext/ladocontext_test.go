package ladocontext

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPromptSectionsSplitsAtTopHeadings(t *testing.T) {
	text := "intro line\n\n## Worker Role\n\nDo it.\n\n```md\n## not a heading\n```\n## Project knowledge (LADO)\n\nlead\n### 코드 지도 (map)\n- a\n### 결정 (decision)\n- b\n## Time Zone\nSeoul\n"
	sections := PromptSections(text)
	var headings []string
	for _, s := range sections {
		headings = append(headings, s.Heading)
	}
	want := []string{"", "## Worker Role", KnowledgeHeading, "## Time Zone"}
	if strings.Join(headings, "|") != strings.Join(want, "|") {
		t.Fatalf("headings = %q, want %q", headings, want)
	}
	if got := PromptTotal(sections).Bytes; got != len(text) {
		t.Fatalf("total bytes = %d, want %d", got, len(text))
	}
	if !strings.Contains(sections[1].Heading, "Worker Role") || sections[1].Size.Bytes != len("## Worker Role\n\nDo it.\n\n```md\n## not a heading\n```\n") {
		t.Fatalf("worker role section = %+v", sections[1])
	}
	subs := sections[2].Subsections
	if len(subs) != 3 || subs[0].Heading != "" || subs[1].Heading != "### 코드 지도 (map)" || subs[2].Heading != "### 결정 (decision)" {
		t.Fatalf("knowledge subsections = %+v", subs)
	}
	if sections[1].Subsections != nil {
		t.Fatal("only the knowledge section has subsections")
	}
}

func TestSizeOfCountsCharactersAndEstimate(t *testing.T) {
	s := SizeOf("abcd한글")
	if s.Bytes != 10 || s.Chars != 6 || s.EstTokens != 3 {
		t.Fatalf("size = %+v", s)
	}
}

func TestProjectKey(t *testing.T) {
	if got := ProjectKey("/home/code/.ao/data/worktrees/egm/egm-1696"); got != "-home-code--ao-data-worktrees-egm-egm-1696" {
		t.Fatalf("key = %q", got)
	}
}

const transcriptA = `{"type":"user","timestamp":"2026-12-17T01:00:01Z","message":{"role":"user","content":"hi"}}
{"type":"assistant","timestamp":"2026-12-17T01:00:05Z","message":{"role":"assistant","usage":{"input_tokens":2,"cache_creation_input_tokens":75731,"cache_read_input_tokens":13237,"output_tokens":40}}}
{"type":"assistant","timestamp":"2026-12-17T01:00:09Z","message":{"role":"assistant","usage":{"input_tokens":1,"cache_creation_input_tokens":10,"cache_read_input_tokens":90000,"output_tokens":5}}}
`

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFirstUsageReadsTheFirstAssistantMessage(t *testing.T) {
	u, ok, err := FirstUsage(strings.NewReader("not json\n" + transcriptA))
	if err != nil || !ok {
		t.Fatalf("usage ok=%v err=%v", ok, err)
	}
	if u.FirstCall() != 2+75731+13237 || u.Output != 40 {
		t.Fatalf("usage = %+v", u)
	}
	if _, ok, _ := FirstUsage(strings.NewReader(`{"type":"user"}` + "\n")); ok {
		t.Fatal("a transcript without an assistant message has no usage")
	}
}

func TestPickTranscriptTakesTheSessionIDAmongMany(t *testing.T) {
	dir := t.TempDir()
	created := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
	// An earlier file after the creation time from another session in the
	// same folder, the session's own file and a later restart.
	writeFile(t, filepath.Join(dir, "other.jsonl"), `{"type":"user","timestamp":"2026-12-17T00:59:00Z"}`+"\n")
	writeFile(t, filepath.Join(dir, "early.jsonl"), `{"type":"user","timestamp":"2026-12-17T01:00:00.5Z"}`+"\n")
	writeFile(t, filepath.Join(dir, "own-id.jsonl"), transcriptA)
	writeFile(t, filepath.Join(dir, "later.jsonl"), `{"type":"user","timestamp":"2026-12-17T02:00:00Z"}`+"\n")

	got, err := PickTranscript(dir, "own-id", created)
	if err != nil || !got.Exact || filepath.Base(got.Path) != "own-id.jsonl" {
		t.Fatalf("pick by id = %+v, %v", got, err)
	}
	if _, err := PickTranscript(dir, "missing-id", created); !errors.Is(err, ErrNoTranscript) {
		t.Fatalf("a missing id file must not fall back to time: %v", err)
	}
	if _, err := PickTranscript(dir, "../own-id", created); !errors.Is(err, ErrNoTranscript) {
		t.Fatalf("an id with a path separator = %v", err)
	}

	got, err = PickTranscript(dir, "", created)
	if err != nil || got.Exact || filepath.Base(got.Path) != "early.jsonl" {
		t.Fatalf("pick by time = %+v, %v", got, err)
	}
	if _, err := PickTranscript(dir, "", created.Add(3*time.Hour)); !errors.Is(err, ErrNoTranscript) {
		t.Fatalf("no file after creation = %v", err)
	}
}

func TestReadHomeListsItems(t *testing.T) {
	base := t.TempDir()
	home := t.TempDir()
	cwd := "/work/demo"
	writeFile(t, filepath.Join(base, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Does alpha\n  across lines\n---\nbody\n")
	writeFile(t, filepath.Join(home, "CLAUDE.md"), "# rules\n")
	writeFile(t, filepath.Join(home, "notes.txt"), "x")
	writeFile(t, filepath.Join(home, "rules", "a.md"), "rule a\n")
	writeFile(t, filepath.Join(home, "agents", "team", "helper.md"), "---\ndescription: Helps\n---\n")
	writeFile(t, filepath.Join(home, "commands", "go.md"), "Run the thing\n\nmore\n")
	writeFile(t, filepath.Join(home, "output-styles", "terse.md"), "x")
	writeFile(t, filepath.Join(home, "settings.json"), `{"enabledPlugins":{"p@m":true,"off@m":false},"model":"opus"}`)
	writeFile(t, filepath.Join(home, "settings.local.json"), `{"enabledPlugins":{"q@m":true},"autoMemoryEnabled":false}`)
	writeFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"a":{},"b":{}},"projects":{"/work/demo":{"mcpServers":{"c":{}}}}}`)
	writeFile(t, filepath.Join(home, "projects", ProjectKey("/work/repo"), "memory", "MEMORY.md"), "- memo\n")
	// A linked skills folder, as a LADO home links the base's.
	if err := os.Symlink(filepath.Join(base, "skills"), filepath.Join(home, "skills")); err != nil {
		t.Fatal(err)
	}

	h := ReadHome(home, cwd, "/work/repo")
	if len(h.Markdown) != 1 || h.Markdown[0].Name != "CLAUDE.md" || h.MarkdownBytes != 8 {
		t.Fatalf("markdown = %+v", h.Markdown)
	}
	if h.Rules.Count != 1 || h.RulesBytes != 7 {
		t.Fatalf("rules = %+v %d", h.Rules, h.RulesBytes)
	}
	if h.Skills.Count != 1 || h.Skills.DescriptionBytes != len("Does alpha across lines") {
		t.Fatalf("skills = %+v", h.Skills)
	}
	if h.Agents.Count != 1 || h.Agents.DescriptionBytes != len("Helps") {
		t.Fatalf("agents = %+v", h.Agents)
	}
	if h.Commands.Count != 1 || h.Commands.DescriptionBytes != len("Run the thing") || h.OutputStyles != 1 {
		t.Fatalf("commands = %+v styles=%d", h.Commands, h.OutputStyles)
	}
	if strings.Join(h.EnabledPlugins, ",") != "p@m,q@m" || !h.AutoMemoryOff {
		t.Fatalf("plugins = %v off=%v", h.EnabledPlugins, h.AutoMemoryOff)
	}
	if h.MCPServers != 2 || h.ProjectMCPServers != 1 {
		t.Fatalf("mcp = %d/%d", h.MCPServers, h.ProjectMCPServers)
	}
	if h.Memory == nil || h.Memory.Bytes != 7 {
		t.Fatalf("memory = %+v", h.Memory)
	}

	empty := ReadHome(filepath.Join(home, "missing"), cwd, "")
	if empty.Skills.Count != 0 || empty.Memory != nil || empty.AutoMemoryOff {
		t.Fatalf("missing home = %+v", empty)
	}
}
