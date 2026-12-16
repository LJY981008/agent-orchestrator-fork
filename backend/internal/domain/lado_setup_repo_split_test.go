package domain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func TestLadoSetupProjectItemOwner(t *testing.T) {
	for _, tc := range []struct {
		tool domain.LadoSetupTool
		kind domain.LadoSetupKind
		want bool
	}{
		{domain.LadoSetupToolClaudeCode, domain.LadoSetupKindSetting, true},
		{domain.LadoSetupToolClaudeCode, domain.LadoSetupKindSkill, true},
		{domain.LadoSetupToolClaudeCode, domain.LadoSetupKindAgent, true},
		{domain.LadoSetupToolClaudeCode, domain.LadoSetupKindCommand, true},
		{domain.LadoSetupToolClaudeCode, domain.LadoSetupKindInstructions, false},
		{domain.LadoSetupToolClaudeCode, domain.LadoSetupKindMCPServer, false},
		{domain.LadoSetupToolClaudeCode, domain.LadoSetupKindHookScript, false},
		{domain.LadoSetupToolCodex, domain.LadoSetupKindSkill, false},
	} {
		if got := domain.LadoSetupProjectItemAllowed(tc.tool, tc.kind); got != tc.want {
			t.Errorf("LadoSetupProjectItemAllowed(%s, %s) = %v, want %v", tc.tool, tc.kind, got, tc.want)
		}
		item := domain.LadoSetupItem{Tool: tc.tool, Kind: tc.kind, Name: "x", ProjectID: "p"}
		if err := item.ValidateOwner(); (err == nil) != tc.want || (err != nil && !errors.Is(err, domain.ErrLadoSetupProjectItemKind)) {
			t.Errorf("ValidateOwner(%s %s) = %v", tc.tool, tc.kind, err)
		}
		item.ProjectID = ""
		if err := item.ValidateOwner(); err != nil {
			t.Errorf("a global %s %s was refused: %v", tc.tool, tc.kind, err)
		}
	}
}

func TestLadoSetupProjectItemBinding(t *testing.T) {
	item := domain.LadoSetupItem{Tool: domain.LadoSetupToolClaudeCode, Kind: domain.LadoSetupKindAgent, Name: "reviewer", ProjectID: "p"}
	for _, tc := range []struct {
		name        string
		binding     domain.LadoSetupBinding
		taskProject domain.ProjectID
		ok          bool
	}{
		{"its project", domain.LadoSetupBinding{Scope: domain.LadoScopeProject, ScopeID: "p"}, "", true},
		{"a task of its project", domain.LadoSetupBinding{Scope: domain.LadoScopeTask, ScopeID: "t"}, "p", true},
		{"global", domain.LadoSetupBinding{Scope: domain.LadoScopeGlobal}, "", false},
		{"another project", domain.LadoSetupBinding{Scope: domain.LadoScopeProject, ScopeID: "q"}, "", false},
		{"a task of another project", domain.LadoSetupBinding{Scope: domain.LadoScopeTask, ScopeID: "t"}, "q", false},
	} {
		err := item.ValidateBinding(tc.binding, tc.taskProject)
		if tc.ok != (err == nil) || (err != nil && !errors.Is(err, domain.ErrLadoSetupProjectItemScope)) {
			t.Errorf("%s: ValidateBinding = %v, want ok %v", tc.name, err, tc.ok)
		}
	}
	global := item
	global.ProjectID = ""
	if err := global.ValidateBinding(domain.LadoSetupBinding{Scope: domain.LadoScopeGlobal}, ""); err != nil {
		t.Errorf("a global item's Global binding was refused: %v", err)
	}
}

func TestLadoSetupMergedSettings(t *testing.T) {
	for _, name := range []string{"hooks", "permissions", "env", "enabledPlugins", "extraKnownMarketplaces"} {
		if !domain.LadoSetupIsMergedSetting(domain.LadoSetupToolClaudeCode, domain.LadoSetupKindSetting, name) {
			t.Errorf("%s is not merged", name)
		}
	}
	for _, tc := range []struct {
		tool domain.LadoSetupTool
		kind domain.LadoSetupKind
		name string
	}{
		{domain.LadoSetupToolClaudeCode, domain.LadoSetupKindSetting, "model"},
		{domain.LadoSetupToolClaudeCode, domain.LadoSetupKindSkill, "hooks"},
		{domain.LadoSetupToolCodex, domain.LadoSetupKindSetting, "env"},
	} {
		if domain.LadoSetupIsMergedSetting(tc.tool, tc.kind, tc.name) {
			t.Errorf("%s %s %s is merged", tc.tool, tc.kind, tc.name)
		}
	}
}

func TestLadoRepoSplitInstructionBlocks(t *testing.T) {
	const split = domain.LadoSetupRepoSplitID("split-1")
	for _, original := range []string{"", "Use small commits.", "Use small commits.\n", "a\n\n\nb\r\n"} {
		withA, added, err := domain.LadoRepoSplitAppendInstructionBlock(original, split, "CLAUDE.md", "# Flow\n\nPlan first.\n")
		if err != nil || !added {
			t.Fatalf("append to %q: added %v, err %v", original, added, err)
		}
		if !strings.HasPrefix(withA, original) {
			t.Fatalf("append changed the text that was there: %q", withA)
		}
		again, added, err := domain.LadoRepoSplitAppendInstructionBlock(withA, split, "CLAUDE.md", "other text")
		if err != nil || added || again != withA {
			t.Fatalf("second append: added %v, err %v, changed %v", added, err, again != withA)
		}
		withB, _, err := domain.LadoRepoSplitAppendInstructionBlock(withA, split, "AGENTS.md", "codex rules")
		if err != nil {
			t.Fatal(err)
		}
		withOther, _, err := domain.LadoRepoSplitAppendInstructionBlock(withB, "split-2", "CLAUDE.md", "later")
		if err != nil {
			t.Fatal(err)
		}
		blocks := domain.LadoRepoSplitInstructionBlocks(withOther)
		if len(blocks) != 3 {
			t.Fatalf("%q: found %d blocks, want 3", withOther, len(blocks))
		}
		if b := blocks[0]; b.SplitID != split || b.RepoPath != "CLAUDE.md" || b.Text != "# Flow\n\nPlan first." {
			t.Errorf("first block = %+v", b)
		}
		if got := withOther[blocks[1].Start:blocks[1].End]; !strings.HasPrefix(got, "<!-- lado:repo-split split-1 AGENTS.md begin -->\n") ||
			!strings.HasSuffix(got, "\n<!-- lado:repo-split split-1 AGENTS.md end -->") {
			t.Errorf("second block = %q", got)
		}
		if !domain.LadoRepoSplitHasInstructionBlock(withOther, "split-2", "CLAUDE.md") || domain.LadoRepoSplitHasInstructionBlock(withOther, "split-2", "AGENTS.md") {
			t.Error("HasInstructionBlock does not match the split and path")
		}
		rest, n := domain.LadoRepoSplitRemoveInstructionBlocks(withOther, split)
		if n != 2 {
			t.Fatalf("removed %d blocks, want 2", n)
		}
		onlyOther, _, _ := domain.LadoRepoSplitAppendInstructionBlock(original, "split-2", "CLAUDE.md", "later")
		if rest != onlyOther {
			t.Errorf("after removing split-1 = %q, want %q", rest, onlyOther)
		}
		if back, _ := domain.LadoRepoSplitRemoveInstructionBlocks(rest, "split-2"); back != original {
			t.Errorf("after removing every block = %q, want %q", back, original)
		}
	}
	// A begin marker without its end, and a marker with another split's end,
	// are no blocks.
	for _, rules := range []string{
		"<!-- lado:repo-split s CLAUDE.md begin -->\ntext",
		"<!-- lado:repo-split s CLAUDE.md begin -->\ntext\n<!-- lado:repo-split t CLAUDE.md end -->",
	} {
		if got := domain.LadoRepoSplitInstructionBlocks(rules); len(got) != 0 {
			t.Errorf("%q: found %+v", rules, got)
		}
	}
	// An empty text is a block of its own; CRLF lines are read.
	block, err := domain.LadoRepoSplitInstructionBlock("s", "CLAUDE.md", "")
	if err != nil {
		t.Fatal(err)
	}
	crlf := strings.ReplaceAll(block, "\n", "\r\n")
	for _, rules := range []string{block, crlf} {
		if got := domain.LadoRepoSplitInstructionBlocks(rules); len(got) != 1 || got[0].Text != "" {
			t.Errorf("%q: found %+v", rules, got)
		}
	}
	for _, bad := range [][2]string{{"", "CLAUDE.md"}, {"s", ""}, {"s p", "CLAUDE.md"}, {"s", "a b.md"}, {"s", "x-->.md"}} {
		if _, err := domain.LadoRepoSplitInstructionBlock(domain.LadoSetupRepoSplitID(bad[0]), bad[1], "t"); !errors.Is(err, domain.ErrLadoRepoSplitBlockInvalid) {
			t.Errorf("block %q %q: err = %v", bad[0], bad[1], err)
		}
	}
}

func ladoSplitPlan() domain.LadoSetupRepoSplitPlan {
	return domain.LadoSetupRepoSplitPlan{
		Project:    "p",
		OS:         "linux",
		BaseCommit: strings.Repeat("c", 40),
		Entries: []domain.LadoSetupRepoSplitPlanEntry{
			{Tool: "claude-code", Kind: "mcp_server", Name: "github", RepoPath: ".mcp.json", Key: "github", SHA256: ladoSetupSum("gh"),
				Target: domain.LadoSetupRepoSplitTargetConnector, ConnectorKey: "github", Action: domain.LadoSetupRepoSplitActionMove},
			{Tool: "claude-code", Kind: "setting", Name: "model", RepoPath: ".claude/settings.json", Key: "model", SHA256: ladoSetupSum(`"opus"`),
				Target: domain.LadoSetupRepoSplitTargetItem, Action: domain.LadoSetupRepoSplitActionMove},
			{Tool: "claude-code", Kind: "instructions", Name: "CLAUDE.md", RepoPath: "CLAUDE.md", SHA256: ladoSetupSum("<b>rules</b>"),
				Target: domain.LadoSetupRepoSplitTargetInstructions, InstructionTarget: domain.LadoSetupInstructionBoth, Action: domain.LadoSetupRepoSplitActionMove},
			{Tool: "claude-code", Kind: "agent", Name: "domain.md", RepoPath: ".claude/agents/domain.md", SHA256: ladoSetupSum("agent"),
				Target: domain.LadoSetupRepoSplitTargetItem, Action: domain.LadoSetupRepoSplitActionKeep},
		},
	}
}

func TestLadoSetupRepoSplitPlanIsCanonical(t *testing.T) {
	plan := ladoSplitPlan()
	data, err := plan.CanonicalJSON()
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.HasPrefix(text, `{"format":"lado-setup-repo-split/1","project":"p","os":"linux","baseCommit":"`+strings.Repeat("c", 40)+`","entries":[{"tool":"claude-code","kind":"agent"`) {
		t.Errorf("canonical JSON = %s", text)
	}
	order := []string{`"repoPath":".claude/agents/domain.md"`, `"repoPath":".claude/settings.json"`, `"repoPath":".mcp.json"`, `"repoPath":"CLAUDE.md"`}
	last := -1
	for _, want := range order {
		at := strings.Index(text, want)
		if at <= last {
			t.Fatalf("entries are not sorted by repository path: %s", text)
		}
		last = at
	}
	if strings.Contains(text, `<`) {
		t.Error("HTML characters were escaped")
	}
	sum, err := plan.SHA256()
	if err != nil || len(sum) != 64 {
		t.Fatalf("SHA256 = %q, %v", sum, err)
	}
	// The order of the entries does not change the hash, their content does.
	reversed := plan
	reversed.Entries = append([]domain.LadoSetupRepoSplitPlanEntry{}, plan.Entries...)
	for i, j := 0, len(reversed.Entries)-1; i < j; i, j = i+1, j-1 {
		reversed.Entries[i], reversed.Entries[j] = reversed.Entries[j], reversed.Entries[i]
	}
	if other, _ := reversed.SHA256(); other != sum {
		t.Error("the order of the entries changed the hash")
	}
	if plan.Entries[0].Kind != "mcp_server" {
		t.Error("CanonicalJSON sorted the caller's slice")
	}
	changed := ladoSplitPlan()
	changed.Entries[2].InstructionTarget = domain.LadoSetupInstructionWorker
	if other, _ := changed.SHA256(); other == sum {
		t.Error("another instruction target kept the hash")
	}
}

func TestLadoSetupRepoSplitPlanRefuses(t *testing.T) {
	for name, edit := range map[string]func(*domain.LadoSetupRepoSplitPlan){
		"no project":              func(p *domain.LadoSetupRepoSplitPlan) { p.Project = "" },
		"a short base commit":     func(p *domain.LadoSetupRepoSplitPlan) { p.BaseCommit = "abc" },
		"an entry listed twice":   func(p *domain.LadoSetupRepoSplitPlan) { p.Entries = append(p.Entries, p.Entries[1]) },
		"an unknown action":       func(p *domain.LadoSetupRepoSplitPlan) { p.Entries[1].Action = "decide" },
		"an unknown target":       func(p *domain.LadoSetupRepoSplitPlan) { p.Entries[1].Target = "rules" },
		"a bad sha256":            func(p *domain.LadoSetupRepoSplitPlan) { p.Entries[1].SHA256 = "x" },
		"a path out of the repo":  func(p *domain.LadoSetupRepoSplitPlan) { p.Entries[1].RepoPath = "../x" },
		"a connector without key": func(p *domain.LadoSetupRepoSplitPlan) { p.Entries[0].ConnectorKey = "" },
		"a key on an item":        func(p *domain.LadoSetupRepoSplitPlan) { p.Entries[1].ConnectorKey = "k" },
		"moved instructions without a target": func(p *domain.LadoSetupRepoSplitPlan) {
			p.Entries[2].InstructionTarget = ""
		},
		"an instruction target on an item": func(p *domain.LadoSetupRepoSplitPlan) {
			p.Entries[1].InstructionTarget = domain.LadoSetupInstructionBoth
		},
		"kept instructions with a target": func(p *domain.LadoSetupRepoSplitPlan) {
			p.Entries[2].Action = domain.LadoSetupRepoSplitActionKeep
		},
	} {
		plan := ladoSplitPlan()
		edit(&plan)
		if _, err := plan.SHA256(); !errors.Is(err, domain.ErrLadoSetupRepoSplitInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func validLadoSplit() domain.LadoSetupRepoSplit {
	return domain.LadoSetupRepoSplit{
		ID: "split", ProjectID: "p", State: domain.LadoSetupRepoSplitPendingMerge,
		BaseCommit: strings.Repeat("a", 40), PlanSHA256: strings.Repeat("b", 64),
		OS: "linux", Actor: "human", CreatedAt: time.Unix(1, 0),
	}
}

func validLadoSplitEntry(target domain.LadoSetupRepoSplitTarget) domain.LadoSetupRepoSplitEntry {
	e := domain.LadoSetupRepoSplitEntry{
		Target: target, Tool: domain.LadoSetupToolClaudeCode, Name: "x", RepoPath: ".claude/settings.json",
		OriginalSHA256: strings.Repeat("a", 64), ContentSHA256: strings.Repeat("b", 64),
		ContentKind: domain.LadoSetupContentJSON, State: domain.LadoSetupRepoSplitEntryPending,
	}
	switch target {
	case domain.LadoSetupRepoSplitTargetItem:
		e.Kind = domain.LadoSetupKindSetting
	case domain.LadoSetupRepoSplitTargetInstructions:
		e.Kind, e.RepoPath, e.InstructionTarget = domain.LadoSetupKindInstructions, "CLAUDE.md", domain.LadoSetupInstructionBoth
	case domain.LadoSetupRepoSplitTargetConnector:
		e.Kind, e.RepoPath, e.ConnectorKey = domain.LadoSetupKindMCPServer, ".mcp.json", "x"
	}
	return e
}

func TestLadoSetupRepoSplitValidate(t *testing.T) {
	if err := validLadoSplit().Validate(); err != nil {
		t.Fatalf("valid split: %v", err)
	}
	abandoned := validLadoSplit()
	abandoned.State, abandoned.AbandonReason = domain.LadoSetupRepoSplitAbandoned, domain.LadoSetupRepoSplitDiscarded
	if err := abandoned.Validate(); err != nil {
		t.Fatalf("abandoned split: %v", err)
	}
	for name, edit := range map[string]func(*domain.LadoSetupRepoSplit){
		"no id":                    func(s *domain.LadoSetupRepoSplit) { s.ID = "" },
		"no project":               func(s *domain.LadoSetupRepoSplit) { s.ProjectID = "" },
		"an unknown state":         func(s *domain.LadoSetupRepoSplit) { s.State = "merged" },
		"abandoned without reason": func(s *domain.LadoSetupRepoSplit) { s.State = domain.LadoSetupRepoSplitAbandoned },
		"a reason while pending":   func(s *domain.LadoSetupRepoSplit) { s.AbandonReason = domain.LadoSetupRepoSplitDiscarded },
		"a short base commit":      func(s *domain.LadoSetupRepoSplit) { s.BaseCommit = "abc" },
		"a bad plan hash":          func(s *domain.LadoSetupRepoSplit) { s.PlanSHA256 = "x" },
		"no actor":                 func(s *domain.LadoSetupRepoSplit) { s.Actor = "" },
		"no creation time":         func(s *domain.LadoSetupRepoSplit) { s.CreatedAt = time.Time{} },
	} {
		s := validLadoSplit()
		edit(&s)
		if err := s.Validate(); !errors.Is(err, domain.ErrLadoSetupRepoSplitInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}

	for _, target := range []domain.LadoSetupRepoSplitTarget{
		domain.LadoSetupRepoSplitTargetItem, domain.LadoSetupRepoSplitTargetInstructions, domain.LadoSetupRepoSplitTargetConnector,
	} {
		if err := validLadoSplitEntry(target).Validate(); err != nil {
			t.Errorf("valid %s entry: %v", target, err)
		}
	}
	skipped := validLadoSplitEntry(domain.LadoSetupRepoSplitTargetConnector)
	skipped.State, skipped.SkipReason = domain.LadoSetupRepoSplitEntrySkipped, domain.LadoSetupRepoSplitReasonConnectorKeyTaken
	if err := skipped.Validate(); err != nil {
		t.Errorf("skipped connector: %v", err)
	}
	for name, tc := range map[string]struct {
		target domain.LadoSetupRepoSplitTarget
		edit   func(*domain.LadoSetupRepoSplitEntry)
	}{
		"a project mcp item": {domain.LadoSetupRepoSplitTargetItem, func(e *domain.LadoSetupRepoSplitEntry) { e.Kind = domain.LadoSetupKindMCPServer }},
		"a codex item":       {domain.LadoSetupRepoSplitTargetItem, func(e *domain.LadoSetupRepoSplitEntry) { e.Tool = domain.LadoSetupToolCodex }},
		"a skipped item": {domain.LadoSetupRepoSplitTargetItem, func(e *domain.LadoSetupRepoSplitEntry) {
			e.State, e.SkipReason = domain.LadoSetupRepoSplitEntrySkipped, domain.LadoSetupRepoSplitReasonConnectorKeyTaken
		}},
		"skipped without reason": {domain.LadoSetupRepoSplitTargetConnector, func(e *domain.LadoSetupRepoSplitEntry) { e.State = domain.LadoSetupRepoSplitEntrySkipped }},
		"an unknown reason": {domain.LadoSetupRepoSplitTargetConnector, func(e *domain.LadoSetupRepoSplitEntry) {
			e.State, e.SkipReason = domain.LadoSetupRepoSplitEntrySkipped, "nope"
		}},
		"instructions without target": {domain.LadoSetupRepoSplitTargetInstructions, func(e *domain.LadoSetupRepoSplitEntry) { e.InstructionTarget = "" }},
		"a connector without key":     {domain.LadoSetupRepoSplitTargetConnector, func(e *domain.LadoSetupRepoSplitEntry) { e.ConnectorKey = "" }},
		"a connector id on an item":   {domain.LadoSetupRepoSplitTargetItem, func(e *domain.LadoSetupRepoSplitEntry) { e.ConnectorID = "c" }},
		"an item id on a connector":   {domain.LadoSetupRepoSplitTargetConnector, func(e *domain.LadoSetupRepoSplitEntry) { e.ItemID = "i" }},
		"rules hashes on an item": {domain.LadoSetupRepoSplitTargetItem, func(e *domain.LadoSetupRepoSplitEntry) {
			e.RulesAfterSHA256 = strings.Repeat("c", 64)
		}},
		"an absolute path": {domain.LadoSetupRepoSplitTargetItem, func(e *domain.LadoSetupRepoSplitEntry) { e.RepoPath = "/etc/x" }},
		"a bad sha256":     {domain.LadoSetupRepoSplitTargetItem, func(e *domain.LadoSetupRepoSplitEntry) { e.ContentSHA256 = "x" }},
	} {
		e := validLadoSplitEntry(tc.target)
		tc.edit(&e)
		if err := e.Validate(); !errors.Is(err, domain.ErrLadoSetupRepoSplitInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestLadoSetupRepoSplitCodes(t *testing.T) {
	for _, r := range []domain.LadoSetupRepoSplitReason{
		domain.LadoSetupRepoSplitReasonRepoRelativePath, domain.LadoSetupRepoSplitReasonLiteralCredentials,
		domain.LadoSetupRepoSplitReasonNeedsConnectorValues, domain.LadoSetupRepoSplitReasonConnectorUnsupported,
		domain.LadoSetupRepoSplitReasonConnectorKeyTaken, domain.LadoSetupRepoSplitReasonAORulesFile,
		domain.LadoSetupRepoSplitReasonAlreadyManaged,
	} {
		if !r.BlocksMove() || !r.Valid() {
			t.Errorf("%s does not block a move", r)
		}
	}
	for _, r := range []domain.LadoSetupRepoSplitReason{
		domain.LadoSetupRepoSplitReasonSessionSetting, domain.LadoSetupRepoSplitReasonFormatterHook,
		domain.LadoSetupRepoSplitReasonRootInstructions, domain.LadoSetupRepoSplitReasonConnector,
	} {
		if r.BlocksMove() || !r.Valid() {
			t.Errorf("%s blocks a move or is unknown", r)
		}
	}
	if domain.LadoSetupRepoSplitReason("nope").Valid() {
		t.Error("an unknown reason is valid")
	}
	if !domain.LadoSetupRepoSplitPendingMerge.Open() || !domain.LadoSetupRepoSplitReverting.Open() || domain.LadoSetupRepoSplitActive.Open() {
		t.Error("Open does not hold pending_merge and reverting only")
	}
	if !domain.LadoSetupRepoSplitDiscarded.NeedsNoTask() || domain.LadoSetupRepoSplitTaskCancelled.NeedsNoTask() {
		t.Error("NeedsNoTask")
	}
	if !domain.LadoSetupInstructionBoth.Worker() || !domain.LadoSetupInstructionBoth.Orchestrator() ||
		domain.LadoSetupInstructionWorker.Orchestrator() || domain.LadoSetupInstructionOrchestrator.Worker() {
		t.Error("instruction targets")
	}
	if a, b := domain.LadoProjectRulesSHA256("a", "b"), domain.LadoProjectRulesSHA256("ab", ""); a == b || len(a) != 64 {
		t.Error("LadoProjectRulesSHA256 does not tell the two rules apart")
	}
}
