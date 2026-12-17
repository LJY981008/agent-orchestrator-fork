package ladopolicy_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
)

// fullInput resolves task-a with a bit of everything: the built-ins with the
// Korean commit rule on, a rule proj-a forces on, a rule that is off, Claude
// Code, AO instructions for workers and for the orchestrator, and local setup
// (fullSetup).
func fullInput(t *testing.T) ladopolicy.Input {
	t.Helper()
	rules := seeded()
	ruleIn(t, rules, domain.LadoRuleKoreanCommits).Global = domain.LadoBindingOn
	style := promptRule("team.style", "Small commits", "Keep each commit to one change.", 1)
	style.Overrides = []domain.LadoRuleBinding{projectBinding(projectA, domain.LadoBindingForceOn), projectBinding(projectB, domain.LadoBindingForceOff)}
	idle := promptRule("team.idle", "Draft rule", "Not used yet.", 2)
	return ladopolicy.Input{
		Rules:     append(rules, style, idle),
		ProjectID: projectA,
		TaskID:    taskA,
		Agent:     claudeCode,
		AORules: []ladopolicy.AORule{
			{Kind: ladopolicy.AORuleWorkerInstructions, SHA256: hexSHA256("Use pnpm."), Chars: 9},
			{Kind: ladopolicy.AORuleWorkerInstructionsFile, Path: "docs/agents.md", SHA256: hexSHA256("Run make test."), Chars: 14},
			{Kind: ladopolicy.AORuleOrchestratorInstructions, SHA256: hexSHA256("Plan first."), Chars: 11},
		},
		AOBuild: "1.0.0",
		Setup:   fullSetup(),
	}
}

// fullSetup is local setup of every shape for a Claude Code task-a: on items
// from each scope, an off item, an enabledPlugins setting with its installed
// plugins, two conflicts and an accepted warning.
func fullSetup() ladopolicy.SetupResolution {
	claude := domain.LadoSetupToolClaudeCode
	global := ladopolicy.Source{Scope: domain.LadoScopeGlobal, State: domain.LadoBindingOn}
	return ladopolicy.SetupResolution{
		Items: []ladopolicy.SetupItemState{
			{ItemID: "setup-claude-md", Tool: claude, Kind: domain.LadoSetupKindInstructions, Name: "CLAUDE.md",
				VersionID: "setup-claude-md-2", Version: 2, SHA256: hexSHA256("Be brief."), On: true, Source: global,
				Global: domain.LadoBindingOn, Project: domain.LadoBindingInherit, Task: domain.LadoBindingInherit},
			{ItemID: "setup-hooks", Tool: claude, Kind: domain.LadoSetupKindSetting, Name: "hooks",
				VersionID: "setup-hooks-1", Version: 1, SHA256: hexSHA256(`{"Stop":[]}`), On: true,
				Source: ladopolicy.Source{Scope: domain.LadoScopeProject, ScopeID: string(projectA), State: domain.LadoBindingForceOn},
				Global: domain.LadoBindingOff, Project: domain.LadoBindingForceOn, Task: domain.LadoBindingInherit},
			{ItemID: "setup-permissions", Tool: claude, Kind: domain.LadoSetupKindSetting, Name: "permissions",
				VersionID: "setup-permissions-1", Version: 1, SHA256: hexSHA256(`{"deny":["Bash(git push:*)"]}`), On: true, Source: global,
				Global: domain.LadoBindingOn, Project: domain.LadoBindingInherit, Task: domain.LadoBindingInherit},
			{ItemID: "setup-plugins", Tool: claude, Kind: domain.LadoSetupKindSetting, Name: "enabledPlugins",
				VersionID: "setup-plugins-1", Version: 1, SHA256: hexSHA256(`{"review@market":true}`), On: true,
				Source: ladopolicy.Source{Scope: domain.LadoScopeTask, ScopeID: string(taskA), State: domain.LadoBindingForceOn},
				Global: domain.LadoBindingOff, Project: domain.LadoBindingInherit, Task: domain.LadoBindingForceOn,
				InstalledSHA256: hexSHA256("review 1.2.0")},
			{ItemID: "setup-review", Tool: claude, Kind: domain.LadoSetupKindSkill, Name: "review",
				VersionID: "setup-review-1", Version: 1, SHA256: hexSHA256("review skill"),
				Source: ladopolicy.Source{Scope: domain.LadoScopeProject, ScopeID: string(projectA), State: domain.LadoBindingForceOff},
				Global: domain.LadoBindingOn, Project: domain.LadoBindingForceOff, Task: domain.LadoBindingInherit},
		},
		Problems: []domain.LadoPolicyProblem{
			{Code: "LADO_SETUP_HOOK_SHARES_AO_EVENT", Severity: info, Details: map[string]string{"item": "setup-hooks", "event": "Stop"}},
			{Code: "LADO_SETUP_HOOK_SHARES_AO_EVENT", Severity: info, Details: map[string]string{"item": "setup-hooks", "event": "SessionStart"}},
		},
		Accepted: []ladopolicy.AcceptedConflict{
			{Code: "LADO_SETUP_DENIES_GIT", ItemID: "setup-permissions", Detail: "Bash(git push:*)", AcceptanceID: "lado-acceptance-1"},
		},
		AOSystemSHA256: hexSHA256("ao system"),
	}
}

func TestSnapshotIsDeterministic(t *testing.T) {
	first := ladopolicy.Resolve(fullInput(t))
	second := ladopolicy.Resolve(fullInput(t))
	if !bytes.Equal(first.JSON, second.JSON) || first.SHA256 != second.SHA256 {
		t.Fatalf("two resolutions of one input differ:\n%s\n%s", first.JSON, second.JSON)
	}
	if sum := sha256.Sum256(first.JSON); first.SHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("SHA256 %s is not the sha256 of JSON", first.SHA256)
	}

	// The order rules, bindings and AO instructions arrive in does not matter.
	shuffled := fullInput(t)
	slices.Reverse(shuffled.Rules)
	slices.Reverse(ruleIn(t, shuffled.Rules, "team.style").Overrides)
	slices.Reverse(shuffled.AORules)
	slices.Reverse(shuffled.Setup.Items)
	slices.Reverse(shuffled.Setup.Problems)
	shuffled.Setup.Accepted = append(shuffled.Setup.Accepted,
		ladopolicy.AcceptedConflict{Code: "LADO_SETUP_DENIES_GIT", ItemID: "setup-permissions", Detail: "Bash(gh:*)", AcceptanceID: "lado-acceptance-2"})
	slices.Reverse(shuffled.Setup.Accepted)
	sorted := fullInput(t)
	sorted.Setup.Accepted = append(sorted.Setup.Accepted, shuffled.Setup.Accepted[0])
	if got, want := ladopolicy.Resolve(shuffled), ladopolicy.Resolve(sorted); !bytes.Equal(got.JSON, want.JSON) {
		t.Errorf("shuffled setup gives other bytes:\n%s\nwant\n%s", got.JSON, want.JSON)
	}
	shuffled.Setup.Accepted = shuffled.Setup.Accepted[1:]
	if got := ladopolicy.Resolve(shuffled); !bytes.Equal(got.JSON, first.JSON) {
		t.Errorf("shuffled input gives other bytes:\n%s\nwant\n%s", got.JSON, first.JSON)
	}

	// Empty lists encode as [], never as null.
	empty := ladopolicy.Resolve(ladopolicy.Input{ProjectID: projectA})
	for _, field := range []string{`"rules":[]`, `"aoRules":[]`, `"setup":[]`, `"aoSystem":{"sha256":""}`, `"acceptedConflicts":[]`, `"workflowGates":[]`, `"validators":[]`, `"capabilities":[]`} {
		if !bytes.Contains(empty.JSON, []byte(field)) {
			t.Errorf("no %s in %s", field, empty.JSON)
		}
	}
	quiet := ladopolicy.Resolve(ladopolicy.Input{Rules: seeded(), ProjectID: projectA})
	if !bytes.Contains(quiet.JSON, []byte(`"problems":[]`)) {
		t.Errorf(`no "problems":[] in %s`, quiet.JSON)
	}
	for _, r := range []ladopolicy.Resolution{first, empty, quiet} {
		if bytes.Contains(r.JSON, []byte("null")) {
			t.Errorf("null in %s", r.JSON)
		}
	}

	// One line without a trailing newline, with HTML characters as they are,
	// that decodes back into the content.
	markup := promptRule("team.markup", "Markup", "Write <b> & </b> as they are.", 3)
	markup.Global = domain.LadoBindingOn
	r := ladopolicy.Resolve(taskInput(append(seeded(), markup), claudeCode))
	if bytes.IndexByte(r.JSON, '\n') >= 0 {
		t.Errorf("a newline in %q", r.JSON)
	}
	if !bytes.Contains(r.JSON, []byte("Write <b> & </b> as they are.")) {
		t.Errorf("HTML characters were escaped: %s", r.JSON)
	}
	var decoded ladopolicy.SnapshotContent
	if err := json.Unmarshal(r.JSON, &decoded); err != nil || !reflect.DeepEqual(decoded, r.Content) {
		t.Errorf("JSON decodes to %+v (err %v), want %+v", decoded, err, r.Content)
	}
}

// protectedGlobsLine ends the protected paths' section of the worker's text
// when the seeded globs apply.
const protectedGlobsLine = "Protected paths: `.github/**`, `.gitlab-ci.yml`, `.gitlab/**`, `**/CLAUDE.md`, `**/AGENTS.md`, `.claude/**`, `.codex/**`, `.mcp.json`, `.ao/**`"

// TestSnapshotFormatIsLadoPolicy5 pins the lado-policy/5 bytes: a change to a
// field, its name or its place needs a new format name. The agent's effort
// comes between its model and permission mode, the stages right after the
// agent with the part and boundary reviews after resolve, and the validators
// right after the workflow gates. Where the stage values came from stays
// out; the boundary review keeps its harness.
func TestSnapshotFormatIsLadoPolicy5(t *testing.T) {
	in := fullInput(t)
	in.Agent.Effort = "high"
	in.Agent.Stages = ladopolicy.AgentStages{
		PartReview:     domain.LadoStageResolved{Harness: domain.HarnessClaudeCode, Model: "haiku", Source: domain.LadoStageFromGlobal},
		Integration:    domain.LadoStageResolved{Harness: domain.HarnessClaudeCode, Model: "sonnet", Effort: "low", Source: domain.LadoStageFromProject},
		BoundaryReview: domain.LadoStageResolved{Harness: domain.HarnessCodex, Model: "gpt-5.1-codex", Effort: "high", Source: domain.LadoStageFromProject},
		Resolve:        domain.LadoStageResolved{Harness: domain.HarnessClaudeCode, Model: "opus", Effort: "high", Source: domain.LadoStageFromExecutionStage},
	}
	shas := []string{}
	for _, rule := range in.Rules {
		shas = append(shas, "<"+string(rule.ID)+">", rule.Version.SHA256)
	}
	for _, item := range in.Setup.Items {
		shas = append(shas, "<"+string(item.ItemID)+">", item.SHA256)
	}
	want := strings.NewReplacer(append(shas, "<Use pnpm.>", hexSHA256("Use pnpm."), "<Run make test.>", hexSHA256("Run make test."),
		"<korean>", koreanCommitsInstruction, "<no direct write>", noDirectWriteInstruction, "<integration>", integrationApprovalInstruction,
		"<protected>", protectedPathsInstruction, "<protected globs>", protectedGlobsLine, "<tests>", testsMustPassInstruction,
		"<korean config>", koreanCommitsConfig, "<protected config>", protectedPathsConfig,
		"<installed>", hexSHA256("review 1.2.0"), "<ao system>", hexSHA256("ao system"))...).Replace(`{
		"compiler": "lado-policy/5",
		"aoBuild": "1.0.0",
		"projectId": "proj-a",
		"taskId": "task-a",
		"agent": {"harness": "claude-code", "model": "opus", "effort": "high", "permissionMode": "auto"},
		"stages": {"integration": {"model": "sonnet", "effort": "low"}, "resolve": {"model": "opus", "effort": "high"},
			"part_review": {"model": "haiku", "effort": ""}, "boundary_review": {"harness": "codex", "model": "gpt-5.1-codex", "effort": "high"}},
		"permissionCeiling": "auto",
		"rules": [
			{"ruleId": "agent.permission.ceiling", "versionId": "ver-agent.permission.ceiling-1", "version": 1, "sha256": "<agent.permission.ceiling>",
			 "name": "Permission ceiling", "protected": true, "enforcement": ["tool_policy"], "strength": "prevents",
			 "source": {"scope": "global", "scopeId": "", "state": "on"}},
			{"ruleId": "git.commit.message.korean", "versionId": "ver-git.commit.message.korean-1", "version": 1, "sha256": "<git.commit.message.korean>",
			 "name": "Commit messages in Korean", "protected": false, "enforcement": ["prompt", "validator"], "strength": "detects",
			 "source": {"scope": "global", "scopeId": "", "state": "on"}},
			{"ruleId": "git.protected_branch.no_direct_write", "versionId": "ver-git.protected_branch.no_direct_write-1", "version": 1, "sha256": "<git.protected_branch.no_direct_write>",
			 "name": "No direct writes to the base branch", "protected": true, "enforcement": ["workflow_gate", "prompt"], "strength": "prevents",
			 "source": {"scope": "global", "scopeId": "", "state": "on"}},
			{"ruleId": "integration.approval.required", "versionId": "ver-integration.approval.required-1", "version": 1, "sha256": "<integration.approval.required>",
			 "name": "Integration approval required", "protected": true, "enforcement": ["workflow_gate", "prompt"], "strength": "prevents",
			 "source": {"scope": "global", "scopeId": "", "state": "on"}},
			{"ruleId": "paths.protected", "versionId": "ver-paths.protected-1", "version": 1, "sha256": "<paths.protected>",
			 "name": "Protected paths", "protected": true, "enforcement": ["validator", "prompt"], "strength": "detects",
			 "source": {"scope": "global", "scopeId": "", "state": "on"}},
			{"ruleId": "plan.approval.required", "versionId": "ver-plan.approval.required-1", "version": 1, "sha256": "<plan.approval.required>",
			 "name": "Plan approval required", "protected": true, "enforcement": ["workflow_gate"], "strength": "prevents",
			 "source": {"scope": "global", "scopeId": "", "state": "on"}},
			{"ruleId": "setup.change.requires_presence", "versionId": "ver-setup.change.requires_presence-1", "version": 1, "sha256": "<setup.change.requires_presence>",
			 "name": "Local setup changes need the desktop app's confirmation", "protected": true, "enforcement": ["workflow_gate"], "strength": "prevents",
			 "source": {"scope": "global", "scopeId": "", "state": "on"}},
			{"ruleId": "test.command.must_pass", "versionId": "ver-test.command.must_pass-1", "version": 1, "sha256": "<test.command.must_pass>",
			 "name": "Tests must pass", "protected": true, "enforcement": ["validator", "prompt"], "strength": "detects",
			 "source": {"scope": "global", "scopeId": "", "state": "on"}},
			{"ruleId": "team.style", "versionId": "ver-team.style-1", "version": 1, "sha256": "<team.style>",
			 "name": "Small commits", "protected": false, "enforcement": ["prompt"], "strength": "advisory",
			 "source": {"scope": "project", "scopeId": "proj-a", "state": "force_on"}}
		],
		"aoRules": [
			{"kind": "worker_instructions", "path": "", "sha256": "<Use pnpm.>"},
			{"kind": "worker_instructions_file", "path": "docs/agents.md", "sha256": "<Run make test.>"}
		],
		"setup": [
			{"itemId": "setup-claude-md", "tool": "claude-code", "kind": "instructions", "name": "CLAUDE.md",
			 "versionId": "setup-claude-md-2", "version": 2, "sha256": "<setup-claude-md>",
			 "source": {"scope": "global", "scopeId": "", "state": "on"}},
			{"itemId": "setup-plugins", "tool": "claude-code", "kind": "setting", "name": "enabledPlugins",
			 "versionId": "setup-plugins-1", "version": 1, "sha256": "<setup-plugins>",
			 "source": {"scope": "task", "scopeId": "task-a", "state": "force_on"}, "installedSha256": "<installed>"},
			{"itemId": "setup-hooks", "tool": "claude-code", "kind": "setting", "name": "hooks",
			 "versionId": "setup-hooks-1", "version": 1, "sha256": "<setup-hooks>",
			 "source": {"scope": "project", "scopeId": "proj-a", "state": "force_on"}},
			{"itemId": "setup-permissions", "tool": "claude-code", "kind": "setting", "name": "permissions",
			 "versionId": "setup-permissions-1", "version": 1, "sha256": "<setup-permissions>",
			 "source": {"scope": "global", "scopeId": "", "state": "on"}}
		],
		"aoSystem": {"sha256": "<ao system>"},
		"acceptedConflicts": [
			{"code": "LADO_SETUP_DENIES_GIT", "itemId": "setup-permissions", "detail": "Bash(git push:*)", "acceptanceId": "lado-acceptance-1"}
		],
		"prompt": "## LADO rules\n\nThe developer approved these rules for this run. Follow them together with the project rules above.\n\n### Commit messages in Korean\n\n<korean>\n\n### No direct writes to the base branch\n\n<no direct write>\n\n### Integration approval required\n\n<integration>\n\n### Protected paths\n\n<protected>\n<protected globs>\n\n### Tests must pass\n\n<tests>\n\n### Small commits\n\nKeep each commit to one change.",
		"workflowGates": ["git.protected_branch.no_direct_write", "integration.approval.required", "plan.approval.required", "setup.change.requires_presence"],
		"validators": [
			{"ruleId": "git.commit.message.korean", "kind": "commit_message_locale", "config": <korean config>},
			{"ruleId": "paths.protected", "kind": "protected_paths", "config": <protected config>},
			{"ruleId": "test.command.must_pass", "kind": "checks_must_pass", "config": {}}
		],
		"capabilities": [{"class": "prompt", "status": "supported"}, {"class": "permission_mode", "status": "supported"}],
		"problems": [
			{"code": "LADO_SETUP_HOOK_SHARES_AO_EVENT", "severity": "info", "details": {"event": "SessionStart", "item": "setup-hooks"}},
			{"code": "LADO_SETUP_HOOK_SHARES_AO_EVENT", "severity": "info", "details": {"event": "Stop", "item": "setup-hooks"}}
		]
	}`)
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(want)); err != nil {
		t.Fatal(err)
	}
	r := ladopolicy.Resolve(in)
	if !bytes.Equal(r.JSON, compact.Bytes()) {
		t.Errorf("snapshot\n%s\nwant\n%s", r.JSON, compact.Bytes())
	}
	if ladopolicy.Compiler != "lado-policy/5" {
		t.Errorf("Compiler = %q", ladopolicy.Compiler)
	}
	wantRules := []domain.LadoPolicySnapshotRule{
		{RuleID: domain.LadoRulePermissionCeiling, VersionID: "ver-agent.permission.ceiling-1"},
		{RuleID: domain.LadoRuleKoreanCommits, VersionID: "ver-git.commit.message.korean-1"},
		{RuleID: domain.LadoRuleNoDirectWrite, VersionID: "ver-git.protected_branch.no_direct_write-1"},
		{RuleID: domain.LadoRuleIntegrationApproval, VersionID: "ver-integration.approval.required-1"},
		{RuleID: domain.LadoRuleProtectedPaths, VersionID: "ver-paths.protected-1"},
		{RuleID: domain.LadoRulePlanApproval, VersionID: "ver-plan.approval.required-1"},
		{RuleID: domain.LadoRuleSetupPresence, VersionID: "ver-setup.change.requires_presence-1"},
		{RuleID: domain.LadoRuleTestsMustPass, VersionID: "ver-test.command.must_pass-1"},
		{RuleID: "team.style", VersionID: "ver-team.style-1"},
	}
	if got := r.SnapshotRules(); !reflect.DeepEqual(got, wantRules) {
		t.Errorf("SnapshotRules() = %+v, want %+v", got, wantRules)
	}
	wantSetup := []domain.LadoSetupItemVersionID{"setup-claude-md-2", "setup-plugins-1", "setup-hooks-1", "setup-permissions-1"}
	if got := r.SnapshotSetup(); !reflect.DeepEqual(got, wantSetup) {
		t.Errorf("SnapshotSetup() = %v, want the on items' versions %v", got, wantSetup)
	}
	if r.Blocking() {
		t.Errorf("Blocking() with problems %+v", r.Problems)
	}
	if !reflect.DeepEqual(r.Setup, in.Setup) {
		t.Errorf("Resolution.Setup = %+v, want the input's %+v", r.Setup, in.Setup)
	}
}

func TestSnapshotHashFollowsWhatApplies(t *testing.T) {
	base := ladopolicy.Resolve(fullInput(t)).SHA256
	newVersion := func(t *testing.T, in *ladopolicy.Input, id domain.LadoRuleID, instruction string) {
		t.Helper()
		rule := ruleIn(t, in.Rules, id)
		content := rule.Version.Content
		content.Instruction = instruction
		*rule = withContent(*rule, content)
	}
	cases := []struct {
		name   string
		change func(t *testing.T, in *ladopolicy.Input)
		same   bool
	}{
		{
			name:   "a new version of an off rule leaves it",
			change: func(t *testing.T, in *ladopolicy.Input) { newVersion(t, in, "team.idle", "Now it says more.") },
			same:   true,
		},
		{
			name: "archiving an off rule leaves it",
			change: func(t *testing.T, in *ladopolicy.Input) {
				ruleIn(t, in.Rules, "team.idle").ArchivedAt = seededAt.Add(1)
			},
			same: true,
		},
		{
			name:   "orchestrator instructions are not part of it",
			change: func(t *testing.T, in *ladopolicy.Input) { in.AORules[2].SHA256 = hexSHA256("Plan twice.") },
			same:   true,
		},
		{
			name:   "where the agent choice came from is not part of it",
			change: func(t *testing.T, in *ladopolicy.Input) { in.Agent.Source = "project" },
			same:   true,
		},
		{
			name:   "a new instruction of an on rule changes it",
			change: func(t *testing.T, in *ladopolicy.Input) { newVersion(t, in, "team.style", "Keep commits small.") },
		},
		{
			name: "the binding an on rule comes from changes it",
			change: func(t *testing.T, in *ladopolicy.Input) {
				korean := ruleIn(t, in.Rules, domain.LadoRuleKoreanCommits)
				korean.Global = domain.LadoBindingOff
				korean.Overrides = []domain.LadoRuleBinding{taskBinding(taskA, domain.LadoBindingForceOn)}
			},
		},
		{
			name:   "another agent changes it",
			change: func(t *testing.T, in *ladopolicy.Input) { in.Agent.Harness = domain.HarnessCodex },
		},
		{
			name:   "another model changes it",
			change: func(t *testing.T, in *ladopolicy.Input) { in.Agent.Model = "gpt-5.2-codex" },
		},
		{
			name:   "another effort changes it",
			change: func(t *testing.T, in *ladopolicy.Input) { in.Agent.Effort = "max" },
		},
		{
			name: "another integration model changes it",
			change: func(t *testing.T, in *ladopolicy.Input) {
				in.Agent.Stages.Integration = domain.LadoStageResolved{Harness: domain.HarnessClaudeCode, Model: "sonnet", Source: domain.LadoStageFromGlobal}
			},
		},
		{
			name: "another resolve effort changes it",
			change: func(t *testing.T, in *ladopolicy.Input) {
				in.Agent.Stages.Resolve = domain.LadoStageResolved{Harness: domain.HarnessClaudeCode, Model: "opus", Effort: "low", Source: domain.LadoStageFromProject}
			},
		},
		{
			name: "another part review model changes it",
			change: func(t *testing.T, in *ladopolicy.Input) {
				in.Agent.Stages.PartReview = domain.LadoStageResolved{Harness: domain.HarnessClaudeCode, Model: "haiku", Source: domain.LadoStageFromGlobal}
			},
		},
		{
			name: "a boundary review model changes it",
			change: func(t *testing.T, in *ladopolicy.Input) {
				in.Agent.Stages.BoundaryReview = domain.LadoStageResolved{Harness: domain.HarnessCodex, Model: "gpt-5.1-codex", Source: domain.LadoStageFromProject}
			},
		},
		{
			// Without a model the boundary review is AO's reviewer default,
			// whatever harness that reviewer runs.
			name: "the reviewer harness of AO's reviewer default is not part of it",
			change: func(t *testing.T, in *ladopolicy.Input) {
				in.Agent.Stages.BoundaryReview = domain.LadoStageResolved{Harness: domain.HarnessCodex, Source: domain.LadoStageFromReviewer}
			},
			same: true,
		},
		{
			name: "where a stage's value came from is not part of it",
			change: func(t *testing.T, in *ladopolicy.Input) {
				in.Agent.Stages.Integration.Source = domain.LadoStageFromGlobal
				in.Agent.Stages.Resolve.Source = domain.LadoStageFromProject
			},
			same: true,
		},
		{
			name:   "changed AO worker instructions change it",
			change: func(t *testing.T, in *ladopolicy.Input) { in.AORules[0].SHA256 = hexSHA256("Use npm.") },
		},
		{
			name:   "another AO build changes it",
			change: func(t *testing.T, in *ladopolicy.Input) { in.AOBuild = "1.0.1" },
		},
		{
			name:   "a lower plan ceiling changes it",
			change: func(t *testing.T, in *ladopolicy.Input) { in.PlanCeiling = domain.PermissionModeAcceptEdits },
		},
		{
			name: "a new version of an off setup item leaves it",
			change: func(t *testing.T, in *ladopolicy.Input) {
				in.Setup.Items[4].VersionID, in.Setup.Items[4].Version, in.Setup.Items[4].SHA256 = "setup-review-2", 2, hexSHA256("review skill 2")
			},
			same: true,
		},
		{
			name:   "where an item's Global state comes from leaves it while a nearer binding decides",
			change: func(t *testing.T, in *ladopolicy.Input) { in.Setup.Items[1].Global = domain.LadoBindingOn },
			same:   true,
		},
		{
			name: "a new version of an on setup item changes it",
			change: func(t *testing.T, in *ladopolicy.Input) {
				in.Setup.Items[0].VersionID, in.Setup.Items[0].Version, in.Setup.Items[0].SHA256 = "setup-claude-md-3", 3, hexSHA256("Be briefer.")
			},
		},
		{
			name: "the binding an on setup item comes from changes it",
			change: func(t *testing.T, in *ladopolicy.Input) {
				in.Setup.Items[0].Source = ladopolicy.Source{Scope: domain.LadoScopeProject, ScopeID: string(projectA), State: domain.LadoBindingForceOn}
			},
		},
		{
			name:   "turning a setup item off changes it",
			change: func(t *testing.T, in *ladopolicy.Input) { in.Setup.Items[0].On = false },
		},
		{
			name: "other installed plugins change it",
			change: func(t *testing.T, in *ladopolicy.Input) {
				in.Setup.Items[3].InstalledSHA256 = hexSHA256("review 1.3.0")
			},
		},
		{
			name:   "another AO system layer changes it",
			change: func(t *testing.T, in *ladopolicy.Input) { in.Setup.AOSystemSHA256 = hexSHA256("ao system 2") },
		},
		{
			name:   "an accepted warning changes it",
			change: func(t *testing.T, in *ladopolicy.Input) { in.Setup.Accepted = nil },
		},
		{
			name:   "a setup conflict changes it",
			change: func(t *testing.T, in *ladopolicy.Input) { in.Setup.Problems = in.Setup.Problems[:1] },
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := fullInput(t)
			c.change(t, &in)
			got := ladopolicy.Resolve(in).SHA256
			if (got == base) != c.same {
				t.Errorf("sha256 %s, base %s; want same = %v", got, base, c.same)
			}
		})
	}
}

func TestPromptText(t *testing.T) {
	golden := strings.Replace(`## LADO rules

The developer approved these rules for this run. Follow them together with the project rules above.

### Commit messages in Korean

Write Git commit subjects and bodies primarily in Korean. Conventional Commit prefixes such as feat, fix, docs, refactor, test and chore may stay in English.

### No direct writes to the base branch

Never push to, reset or update the base branch, locally or on the remote; work only on your own branch and open a pull request.

### Integration approval required

Never merge your pull request or ask anyone to merge it; the developer approves the integration in LADO.

### Protected paths

Do not change protected paths unless the approved plan names them.
<protected globs>

### Tests must pass

Before you push, run the project's tests and checks; LADO runs the project's check commands and reads the required CI checks on your pull request's head.

### Tests before commits

Run the unit tests before each commit.
Fix what fails before you commit.`, "<protected globs>", protectedGlobsLine, 1)

	rules := seeded()
	ruleIn(t, rules, domain.LadoRuleKoreanCommits).Global = domain.LadoBindingOn
	tests := promptRule("team.tests", "Tests before commits", "Run the unit tests before each commit.\nFix what fails before you commit.", 1)
	tests.Global = domain.LadoBindingOn
	// Newest first: the text follows creation order, not input order.
	r := ladopolicy.Resolve(taskInput(append([]domain.LadoRule{tests}, rules...), claudeCode))
	if r.Prompt != golden {
		t.Errorf("prompt\n%q\nwant\n%q", r.Prompt, golden)
	}
	if r.Content.Prompt != r.Prompt {
		t.Errorf("snapshot prompt %q, want %q", r.Content.Prompt, r.Prompt)
	}

	if got := ladopolicy.Resolve(taskInput(withoutPromptRules(seeded()), claudeCode)).Prompt; got != "" {
		t.Errorf("prompt %q without prompt rules, want empty", got)
	}

	// Off rules, rules without prompt enforcement and rules without an
	// instruction give no section.
	off := promptRule("team.off", "Off", "Off rule.", 1)
	validator := withContent(domain.LadoRule{ID: "team.validator", Global: domain.LadoBindingOn, CreatedAt: seededAt}, domain.LadoRuleContent{
		Name: "Checked", Instruction: "Checked after the run.", Enforcement: []domain.LadoEnforcement{domain.LadoEnforcementValidator},
	})
	blank := promptRule("team.blank", "Blank", "   ", 2)
	blank.Global = domain.LadoBindingOn
	if got := ladopolicy.Resolve(taskInput(append(withoutPromptRules(seeded()), off, validator, blank), claudeCode)).Prompt; got != "" {
		t.Errorf("prompt %q, want empty", got)
	}

	// A rule name is one heading line.
	split := promptRule("team.split", "Tests\nbefore  commits", "Run them.", 1)
	split.Global = domain.LadoBindingOn
	if got := ladopolicy.Resolve(taskInput([]domain.LadoRule{split}, claudeCode)).Prompt; !strings.HasSuffix(got, "\n\n### Tests before commits\n\nRun them.") {
		t.Errorf("prompt %q, want one heading line", got)
	}
}

// TestProtectedPathsPromptListsGlobs checks that the worker's text ends the
// protected paths' section with the globs of the version that applies, and
// that no other section gets the line.
func TestProtectedPathsPromptListsGlobs(t *testing.T) {
	const section = "### Protected paths\n\n" + protectedPathsInstruction + "\n"
	r := ladopolicy.Resolve(taskInput(seeded(), claudeCode))
	if want := section + protectedGlobsLine + "\n\n### Tests must pass\n\n"; !strings.Contains(r.Prompt, want) {
		t.Errorf("prompt\n%s\nwant it to hold\n%s", r.Prompt, want)
	}
	if n := strings.Count(r.Prompt, "Protected paths: "); n != 1 {
		t.Errorf("%d lines of protected paths, want 1:\n%s", n, r.Prompt)
	}
	if r.Content.Prompt != r.Prompt {
		t.Errorf("snapshot prompt %q, want the worker's text %q", r.Content.Prompt, r.Prompt)
	}

	// After a change the worker reads the new globs, in the order they were
	// set.
	rules := seeded()
	paths := ruleIn(t, rules, domain.LadoRuleProtectedPaths)
	content := paths.Version.Content
	content.Config = json.RawMessage(`{"globs":["infra/**","Makefile","docs/*.md"]}`)
	*paths = withContent(*paths, content)
	r = ladopolicy.Resolve(taskInput(rules, claudeCode))
	if want := section + "Protected paths: `infra/**`, `Makefile`, `docs/*.md`\n\n### Tests must pass"; !strings.Contains(r.Prompt, want) {
		t.Errorf("prompt\n%s\nwant it to hold\n%s", r.Prompt, want)
	}
	if strings.Contains(r.Prompt, ".github/**") {
		t.Errorf("the seeded globs are still in the prompt:\n%s", r.Prompt)
	}

	// A version without globs ends with its instruction.
	content.Config = json.RawMessage(`{}`)
	*paths = withContent(*paths, content)
	r = ladopolicy.Resolve(taskInput(rules, claudeCode))
	if want := "### Protected paths\n\n" + protectedPathsInstruction + "\n\n### Tests must pass"; !strings.Contains(r.Prompt, want) || strings.Contains(r.Prompt, "Protected paths: ") {
		t.Errorf("prompt\n%s\nwant the section without a line of globs", r.Prompt)
	}
}

// TestValidatorsFollowTheOnRules checks the snapshot's validators: one per on
// rule with validator enforcement, in rule order, with its version's config.
// The two protected gates always give theirs; the Korean commit rule gives
// one only while it is on and its version has validator enforcement.
func TestValidatorsFollowTheOnRules(t *testing.T) {
	type validator struct {
		RuleID domain.LadoRuleID
		Kind   ladopolicy.ValidatorKind
		Config string
	}
	validators := func(list []ladopolicy.SnapshotValidator) []validator {
		got := []validator{}
		for _, v := range list {
			got = append(got, validator{v.RuleID, v.Kind, string(v.Config)})
		}
		return got
	}
	paths := validator{domain.LadoRuleProtectedPaths, ladopolicy.ValidatorProtectedPaths, protectedPathsConfig}
	checks := validator{domain.LadoRuleTestsMustPass, ladopolicy.ValidatorChecksMustPass, `{}`}
	korean := func(config string) validator {
		return validator{domain.LadoRuleKoreanCommits, ladopolicy.ValidatorCommitMessageLocale, config}
	}
	setKorean := func(t *testing.T, rules []domain.LadoRule, change func(*domain.LadoRuleContent)) {
		t.Helper()
		rule := ruleIn(t, rules, domain.LadoRuleKoreanCommits)
		content := rule.Version.Content
		change(&content)
		*rule = withContent(*rule, content)
	}
	cases := []struct {
		name  string
		rules func(t *testing.T) []domain.LadoRule
		// project resolves for the project instead of task-a.
		project bool
		want    []validator
	}{
		{
			name:  "the Korean rule is off at first",
			rules: func(*testing.T) []domain.LadoRule { return seeded() },
			want:  []validator{paths, checks},
		},
		{
			name: "an on Korean rule adds its validator with its config",
			rules: func(t *testing.T) []domain.LadoRule {
				rules := seeded()
				ruleIn(t, rules, domain.LadoRuleKoreanCommits).Global = domain.LadoBindingOn
				return rules
			},
			want: []validator{korean(koreanCommitsConfig), paths, checks},
		},
		{
			name: "a project resolves the same validators",
			rules: func(t *testing.T) []domain.LadoRule {
				rules := seeded()
				ruleIn(t, rules, domain.LadoRuleKoreanCommits).Global = domain.LadoBindingOn
				return rules
			},
			project: true,
			want:    []validator{korean(koreanCommitsConfig), paths, checks},
		},
		{
			name: "the task's force_off leaves it out",
			rules: func(t *testing.T) []domain.LadoRule {
				rules := seeded()
				rule := ruleIn(t, rules, domain.LadoRuleKoreanCommits)
				rule.Global = domain.LadoBindingOn
				rule.Overrides = []domain.LadoRuleBinding{taskBinding(taskA, domain.LadoBindingForceOff)}
				return rules
			},
			want: []validator{paths, checks},
		},
		{
			name: "the config is the version's as it is",
			rules: func(t *testing.T) []domain.LadoRule {
				rules := seeded()
				ruleIn(t, rules, domain.LadoRuleKoreanCommits).Global = domain.LadoBindingOn
				setKorean(t, rules, func(c *domain.LadoRuleContent) {
					c.Config = json.RawMessage(`{"language": "ko", "allowPrefixes": ["feat"]}`)
				})
				return rules
			},
			want: []validator{korean(`{"language":"ko","allowPrefixes":["feat"]}`), paths, checks},
		},
		{
			name: "a validator version without settings checks with the defaults",
			rules: func(t *testing.T) []domain.LadoRule {
				rules := seeded()
				ruleIn(t, rules, domain.LadoRuleKoreanCommits).Global = domain.LadoBindingOn
				setKorean(t, rules, func(c *domain.LadoRuleContent) { c.Config = nil })
				return rules
			},
			want: []validator{korean(koreanCommitsConfig), paths, checks},
		},
		{
			name: "a Korean rule the developer edited before step 8 has no validator",
			rules: func(t *testing.T) []domain.LadoRule {
				rules := seeded()
				ruleIn(t, rules, domain.LadoRuleKoreanCommits).Global = domain.LadoBindingOn
				setKorean(t, rules, func(c *domain.LadoRuleContent) {
					c.Instruction = "커밋 메시지는 한국어로 쓴다."
					c.Enforcement = []domain.LadoEnforcement{domain.LadoEnforcementPrompt}
					c.Config = nil
				})
				return rules
			},
			want: []validator{paths, checks},
		},
		{
			name: "changed protected paths are the validator's config",
			rules: func(t *testing.T) []domain.LadoRule {
				rules := seeded()
				rule := ruleIn(t, rules, domain.LadoRuleProtectedPaths)
				content := rule.Version.Content
				content.Config = json.RawMessage(`{"globs":["infra/**"]}`)
				*rule = withContent(*rule, content)
				return rules
			},
			want: []validator{{domain.LadoRuleProtectedPaths, ladopolicy.ValidatorProtectedPaths, `{"globs":["infra/**"]}`}, checks},
		},
		{
			name: "a rule LADO has no validator for gives none",
			rules: func(*testing.T) []domain.LadoRule {
				own := withContent(domain.LadoRule{ID: "team.checked", Global: domain.LadoBindingOn, CreatedAt: seededAt}, domain.LadoRuleContent{
					Name: "Checked", Instruction: "Checked after the run.", Enforcement: []domain.LadoEnforcement{domain.LadoEnforcementValidator},
				})
				return append(seeded(), own)
			},
			want: []validator{paths, checks},
		},
		{
			name:  "without rules there are none",
			rules: func(*testing.T) []domain.LadoRule { return nil },
			want:  []validator{},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := taskInput(c.rules(t), claudeCode)
			if c.project {
				in.TaskID = ""
			}
			r := ladopolicy.Resolve(in)
			if got := validators(r.Content.Validators); !reflect.DeepEqual(got, c.want) {
				t.Errorf("validators %+v, want %+v", got, c.want)
			}
			// The validators are part of the snapshot's bytes.
			var decoded ladopolicy.SnapshotContent
			if err := json.Unmarshal(r.JSON, &decoded); err != nil || !reflect.DeepEqual(validators(decoded.Validators), c.want) {
				t.Errorf("decoded validators %+v (err %v), want %+v", decoded.Validators, err, c.want)
			}
		})
	}
}

// StageAgent gives each worker its stage's model and effort; a
// lado-policy/3 snapshot, which has no effort or stages, gives the agent's
// model with no effort, as such executions spawned, and a lado-policy/4 one,
// which has no part or boundary review, gives the part reviewer the agent's
// pair and the boundary review AO's reviewer default.
func TestSnapshotStageAgent(t *testing.T) {
	v5 := ladopolicy.SnapshotContent{
		Agent: ladopolicy.SnapshotAgent{Harness: domain.HarnessClaudeCode, Model: "opus", Effort: "high"},
		Stages: ladopolicy.SnapshotStages{
			Integration:    ladopolicy.SnapshotStageAgent{Model: "sonnet", Effort: "low"},
			Resolve:        ladopolicy.SnapshotStageAgent{Model: "haiku"},
			PartReview:     ladopolicy.SnapshotStageAgent{Model: "haiku", Effort: "medium"},
			BoundaryReview: ladopolicy.SnapshotReviewStageAgent{Harness: domain.HarnessCodex, Model: "gpt-5.1-codex", Effort: "high"},
		},
	}
	var v4, v3 ladopolicy.SnapshotContent
	if err := json.Unmarshal([]byte(`{"compiler":"lado-policy/4","agent":{"harness":"claude-code","model":"opus","effort":"high","permissionMode":"auto"},`+
		`"stages":{"integration":{"model":"sonnet","effort":"low"},"resolve":{"model":"","effort":""}}}`), &v4); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"compiler":"lado-policy/3","agent":{"harness":"claude-code","model":"opus","permissionMode":"auto"}}`), &v3); err != nil {
		t.Fatal(err)
	}
	opus := ladopolicy.SnapshotStageAgent{Model: "opus"}
	opusHigh := ladopolicy.SnapshotStageAgent{Model: "opus", Effort: "high"}
	cases := []struct {
		name    string
		content ladopolicy.SnapshotContent
		stage   domain.LadoStage
		want    ladopolicy.SnapshotStageAgent
	}{
		{"execution", v5, domain.LadoStageExecution, opusHigh},
		{"part review", v5, domain.LadoStagePartReview, ladopolicy.SnapshotStageAgent{Model: "haiku", Effort: "medium"}},
		{"integration", v5, domain.LadoStageIntegration, ladopolicy.SnapshotStageAgent{Model: "sonnet", Effort: "low"}},
		{"boundary review", v5, domain.LadoStageBoundaryReview, ladopolicy.SnapshotStageAgent{Model: "gpt-5.1-codex", Effort: "high"}},
		{"resolve without an effort", v5, domain.LadoStageResolve, ladopolicy.SnapshotStageAgent{Model: "haiku"}},
		{"unknown stage", v5, "review", opusHigh},
		{"lado-policy/4 part review", v4, domain.LadoStagePartReview, opusHigh},
		{"lado-policy/4 integration", v4, domain.LadoStageIntegration, ladopolicy.SnapshotStageAgent{Model: "sonnet", Effort: "low"}},
		{"lado-policy/4 resolve", v4, domain.LadoStageResolve, opusHigh},
		{"lado-policy/4 boundary review", v4, domain.LadoStageBoundaryReview, ladopolicy.SnapshotStageAgent{}},
		{"lado-policy/3 execution", v3, domain.LadoStageExecution, opus},
		{"lado-policy/3 part review", v3, domain.LadoStagePartReview, opus},
		{"lado-policy/3 integration", v3, domain.LadoStageIntegration, opus},
		{"lado-policy/3 resolve", v3, domain.LadoStageResolve, opus},
		{"lado-policy/3 boundary review", v3, domain.LadoStageBoundaryReview, ladopolicy.SnapshotStageAgent{}},
	}
	for _, c := range cases {
		if got := c.content.StageAgent(c.stage); got != c.want {
			t.Errorf("%s: StageAgent(%s) = %+v, want %+v", c.name, c.stage, got, c.want)
		}
	}
	if got, want := v5.BoundaryReviewAgent(), v5.Stages.BoundaryReview; got != want {
		t.Errorf("BoundaryReviewAgent() = %+v, want %+v", got, want)
	}
	for name, content := range map[string]ladopolicy.SnapshotContent{"lado-policy/4": v4, "lado-policy/3": v3} {
		if got := content.BoundaryReviewAgent(); got != (ladopolicy.SnapshotReviewStageAgent{}) {
			t.Errorf("%s BoundaryReviewAgent() = %+v, want AO's reviewer default", name, got)
		}
	}
	// A harness without a model is no value: AO's reviewer default.
	stray := v5
	stray.Stages.BoundaryReview = ladopolicy.SnapshotReviewStageAgent{Harness: domain.HarnessCodex}
	if got := stray.BoundaryReviewAgent(); got != (ladopolicy.SnapshotReviewStageAgent{}) {
		t.Errorf("BoundaryReviewAgent() of a harness alone = %+v", got)
	}
}

// An observe rule (#124) carries "operation":"observe" in its rule entry and
// in its validator. A protected rule and a prompt-only rule carry none even
// when asked to observe, and a snapshot of enforce rules has no operation
// key at all, so its bytes are lado-policy/4's.
func TestSnapshotCarriesObserveOperation(t *testing.T) {
	observe := func(t *testing.T, rules []domain.LadoRule, id domain.LadoRuleID) {
		t.Helper()
		rule := ruleIn(t, rules, id)
		content := rule.Version.Content
		content.Operation = domain.LadoRuleObserve
		*rule = withContent(*rule, content)
	}
	rules := seeded()
	ruleIn(t, rules, domain.LadoRuleKoreanCommits).Global = domain.LadoBindingOn
	enforced := ladopolicy.Resolve(taskInput(slices.Clone(rules), claudeCode))
	if bytes.Contains(enforced.JSON, []byte(`"operation"`)) {
		t.Fatalf("a snapshot of enforce rules has an operation: %s", enforced.JSON)
	}

	observe(t, rules, domain.LadoRuleKoreanCommits)
	// A protected rule keeps enforcing: the version may say observe, the
	// snapshot does not.
	protected := ruleIn(t, rules, domain.LadoRuleProtectedPaths)
	protected.Version.Content.Operation = domain.LadoRuleObserve
	prompt := withContent(domain.LadoRule{ID: "team.prompt", Global: domain.LadoBindingOn, CreatedAt: seededAt}, domain.LadoRuleContent{
		Name: "Prompt", Instruction: "Say hello.", Enforcement: []domain.LadoEnforcement{domain.LadoEnforcementPrompt}, Operation: domain.LadoRuleObserve,
	})
	r := ladopolicy.Resolve(taskInput(append(rules, prompt), claudeCode))
	if got := bytes.Count(r.JSON, []byte(`"operation":"observe"`)); got != 2 {
		t.Fatalf("observe operations in the snapshot = %d, want the Korean rule's entry and validator: %s", got, r.JSON)
	}
	var decoded ladopolicy.SnapshotContent
	if err := json.Unmarshal(r.JSON, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, rule := range decoded.Rules {
		want := domain.LadoRuleOperation("")
		if rule.RuleID == domain.LadoRuleKoreanCommits {
			want = domain.LadoRuleObserve
		}
		if rule.Operation != want {
			t.Errorf("rule %s operation = %q, want %q", rule.RuleID, rule.Operation, want)
		}
	}
	for _, v := range decoded.Validators {
		want := domain.LadoRuleOperation("")
		if v.RuleID == domain.LadoRuleKoreanCommits {
			want = domain.LadoRuleObserve
		}
		if v.Operation != want {
			t.Errorf("validator %s operation = %q, want %q", v.RuleID, v.Operation, want)
		}
	}
	if !slices.ContainsFunc(decoded.Rules, func(rule ladopolicy.SnapshotRule) bool { return rule.RuleID == "team.prompt" }) {
		t.Error("the prompt rule is not in the snapshot")
	}
	// The entry's operation sits at its end, after the source.
	if !bytes.Contains(r.JSON, []byte(`"state":"on"},"operation":"observe"}`)) {
		t.Errorf("the rule's operation is not its last field: %s", r.JSON)
	}
}
