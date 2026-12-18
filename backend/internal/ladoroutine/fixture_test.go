package ladoroutine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// approvalFixture is testdata/approvals_2026-12.json: the 66 approvals
// LADO workers asked for between 2026-12-01 and 12-16 (#196), redacted.
type approvalFixture struct {
	// Extra are the extra commands each project would list.
	Extra map[string][]string `json:"extra"`
	// Dirs are the folders each project's commands cd into.
	Dirs  map[string][]string `json:"dirs"`
	Cases []approvalCase      `json:"cases"`
}

type approvalCase struct {
	Index   int    `json:"index"`
	Kind    string `json:"kind"`
	Project string `json:"project"`
	Tool    string `json:"tool"`
	Cwd     string `json:"cwd"`
	// Command or Path is the request as the worker sent it.
	Command string `json:"command"`
	Path    string `json:"path"`
	// RawAllow pins Decide's answer for the request as sent.
	RawAllow *bool `json:"rawAllow"`
	// Routine is the routine part of the request in the form a worker
	// following LADO's instructions sends it; empty means the request as
	// sent.
	Routine string `json:"routine"`
	// Expected is "allow" or "ask" for Routine (or the request as sent).
	Expected string `json:"expected"`
	Reason   string `json:"reason"`
}

// The kinds the plan fixes (#196 acceptance): how many approvals of each
// kind there were and whether they must be allowed.
var fixtureKinds = map[string]struct {
	count int
	allow bool
}{
	"ao":             {19, true},
	"build_test":     {16, true},
	"read":           {5, true},
	"ci":             {10, false},
	"cleanup_commit": {6, false},
	"browser_mcp":    {5, false},
	"other":          {5, false},
}

func loadApprovalFixture(t *testing.T) approvalFixture {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "approvals_2026-12.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f approvalFixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// fixtureInput builds the Decide input of one request, with the fixture's
// placeholders filled from d.
func (d testDirs) fixtureInput(f approvalFixture, c approvalCase, command string) Input {
	fill := strings.NewReplacer("{worktree}", d.worktree, "{artifacts}", d.artifacts, "{home}", d.outside+"/home")
	in := Input{
		Tool:        c.Tool,
		Command:     fill.Replace(command),
		Path:        fill.Replace(c.Path),
		Cwd:         d.worktree,
		Worktree:    d.worktree,
		ArtifactDir: d.artifacts,
		Settings:    domain.LadoRoutineSettings{ExtraCommands: f.Extra[c.Project]},
	}
	if c.Tool == "Bash" {
		in.Tool = ToolBash
	}
	if c.Cwd != "" {
		in.Cwd = filepath.Join(d.worktree, c.Cwd)
	}
	return in
}

func TestApprovalFixture(t *testing.T) {
	f := loadApprovalFixture(t)
	d := newTestDirs(t)
	for _, dirs := range f.Dirs {
		for _, dir := range dirs {
			if err := os.MkdirAll(filepath.Join(d.worktree, dir), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}

	counts := map[string]int{}
	rawAsk, afterAsk := 0, 0
	for _, c := range f.Cases {
		counts[c.Kind]++
		kind, ok := fixtureKinds[c.Kind]
		if !ok {
			t.Errorf("case %d: unknown kind %q", c.Index, c.Kind)
			continue
		}
		want := c.Expected == "allow"
		if want != kind.allow || (c.Expected != "allow" && c.Expected != "ask") {
			t.Errorf("case %d (%s): expected %q, the plan fixes allow=%v", c.Index, c.Kind, c.Expected, kind.allow)
		}
		if c.Reason == "" {
			t.Errorf("case %d: no reason", c.Index)
		}

		raw := Decide(d.fixtureInput(f, c, c.Command))
		if !raw.Allow {
			rawAsk++
		}
		if c.RawAllow == nil {
			t.Errorf("case %d: rawAllow is not pinned (Decide says allow=%v %q)", c.Index, raw.Allow, raw.Reason)
		} else if raw.Allow != *c.RawAllow {
			t.Errorf("case %d: request as sent: allow=%v (%s), pinned %v", c.Index, raw.Allow, raw.Reason, *c.RawAllow)
		}

		got := raw
		if c.Routine != "" {
			if c.Tool != "Bash" {
				t.Errorf("case %d: a routine form needs a Bash request", c.Index)
			}
			got = Decide(d.fixtureInput(f, c, c.Routine))
		}
		if !got.Allow {
			afterAsk++
		}
		if got.Allow != want {
			t.Errorf("case %d (%s): allow=%v (%s), want %v", c.Index, c.Kind, got.Allow, got.Reason, want)
		}
	}
	for kind, k := range fixtureKinds {
		if counts[kind] != k.count {
			t.Errorf("kind %s: %d cases, the plan counts %d", kind, counts[kind], k.count)
		}
	}
	if len(f.Cases) != 66 {
		t.Errorf("%d cases, want 66", len(f.Cases))
	}
	// Before #196 every one of the 66 asked; the plan wants at most 26 left.
	if afterAsk > 26 {
		t.Errorf("%d cases still ask, the plan allows at most 26", afterAsk)
	}
	t.Logf("before: 66 ask; as sent: %d ask; routine forms: %d ask", rawAsk, afterAsk)
}
