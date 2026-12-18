package ladobrowser

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallSkillWritesTheEmbeddedCopy(t *testing.T) {
	data := t.TempDir()
	p := filepath.Join(data, "lado", "skills", "lado-browser", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := InstallSkill(data); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, Skill()) || len(got) == 0 {
		t.Fatalf("installed skill differs from the embedded copy")
	}
	entries, _ := os.ReadDir(filepath.Dir(p))
	if len(entries) != 1 {
		t.Fatalf("skill folder holds %d entries, want only SKILL.md", len(entries))
	}
	if err := InstallSkill(""); err == nil {
		t.Fatal("InstallSkill with no data folder succeeded")
	}
}

func TestSkillStaysShortAndNamesTheSandbox(t *testing.T) {
	text := string(Skill())
	front, body, ok := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---\n")
	if !ok || !strings.HasPrefix(text, "---\n") {
		t.Fatal("SKILL.md has no front matter")
	}
	var desc string
	for _, line := range strings.Split(front, "\n") {
		if v, ok := strings.CutPrefix(line, "description: "); ok {
			desc = v
		}
	}
	if !strings.Contains(front, "name: lado-browser") {
		t.Errorf("front matter does not name lado-browser")
	}
	if desc == "" || len(desc) > 200 {
		t.Errorf("description is %d characters, want 1 to 200", len(desc))
	}
	if n := strings.Count(strings.TrimRight(body, "\n"), "\n") + 1; n > 120 {
		t.Errorf("body is %d lines, want at most 120", n)
	}
	for _, want := range []string{
		"Sandboxed Codex",
		"Write the verify run as\n`status: none` with that reason.",
		"ao lado browser setup",
		"ao lado browser status",
		"ao lado browser open",
		"ao lado browser snapshot",
		"ao lado browser screenshot --filename <artifact dir>/lado/verify/",
		"ao lado browser console error",
		"ao lado browser close",
		"ao artifact add",
		"verify skill",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("SKILL.md does not say %q", want)
		}
	}
}
