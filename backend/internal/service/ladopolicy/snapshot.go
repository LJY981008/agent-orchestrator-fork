package ladopolicy

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// Compiler names the snapshot format. SnapshotContent's fields, their JSON
// names and their order are the format: changing any of them needs a new
// name. Adding a field that is omitted when empty at the end of a struct
// keeps the bytes of every existing snapshot, so it keeps the name (#124
// operation).
const Compiler = "lado-policy/5"

// SnapshotContent is what applied to one approval (docs/LJY-PRD/HARNESS.md
// §8): the on rules with the binding behind each, the AO worker
// instructions, the on setup items of the agent's tool with the binding
// behind each, the AO system layer, the accepted setup warnings, the worker's
// rule text, the workflow gates and the validators of the on rules, the agent
// with its model, effort and permission mode, the models of the part
// reviewer, integration, boundary review and resolve workers, and the
// problems found. Lists are never nil, so
// they encode as [].
type SnapshotContent struct {
	Compiler  string            `json:"compiler"`
	AOBuild   string            `json:"aoBuild"`
	ProjectID domain.ProjectID  `json:"projectId"`
	TaskID    domain.LadoTaskID `json:"taskId"`
	Agent     SnapshotAgent     `json:"agent"`
	// Stages are the models of the workers that follow an execution;
	// lado-policy/3 snapshots have none and lado-policy/4 ones no part or
	// boundary review: StageAgent falls back to Agent for them, and
	// BoundaryReviewAgent gives AO's reviewer default.
	Stages            SnapshotStages        `json:"stages"`
	PermissionCeiling domain.PermissionMode `json:"permissionCeiling"`
	Rules             []SnapshotRule        `json:"rules"`
	AORules           []SnapshotAORule      `json:"aoRules"`
	// Setup are the on items of the agent tool's local setup.
	Setup             []SnapshotSetupItem        `json:"setup"`
	AOSystem          SnapshotAOSystem           `json:"aoSystem"`
	AcceptedConflicts []SnapshotAcceptedConflict `json:"acceptedConflicts"`
	Prompt            string                     `json:"prompt"`
	// WorkflowGates are the on rules the daemon enforces as gates.
	WorkflowGates []domain.LadoRuleID `json:"workflowGates"`
	// Validators are the checks LADO runs on an execution's pull request for
	// the on rules with validator enforcement, in rule order.
	Validators   []SnapshotValidator        `json:"validators"`
	Capabilities []SnapshotCapability       `json:"capabilities"`
	Problems     []domain.LadoPolicyProblem `json:"problems"`
}

// SnapshotAgent is the agent that runs the task, the model and effort its
// executions pass (empty passes none, so AO picks) and the permission mode
// it runs with.
type SnapshotAgent struct {
	Harness        domain.AgentHarness   `json:"harness"`
	Model          string                `json:"model"`
	Effort         string                `json:"effort"`
	PermissionMode domain.PermissionMode `json:"permissionMode"`
}

// SnapshotStages are the models of the workers that follow an execution, on
// the agent's harness, and of the boundary review, on the harness of AO's
// reviewer. Where the values came from is left out, so a setting that gives
// the same value asks for no new approval.
type SnapshotStages struct {
	Integration SnapshotStageAgent `json:"integration"`
	Resolve     SnapshotStageAgent `json:"resolve"`
	// PartReview is the part reviewer's (lado-policy/5).
	PartReview SnapshotStageAgent `json:"part_review"`
	// BoundaryReview is the boundary review's: AO's review of the
	// integration PR of a run in parts (lado-policy/5). Empty without a
	// setting, so AO's reviewer runs with its own model.
	BoundaryReview SnapshotReviewStageAgent `json:"boundary_review"`
}

// SnapshotStageAgent is one stage's model and effort; an empty effort passes
// none.
type SnapshotStageAgent struct {
	Model  string `json:"model"`
	Effort string `json:"effort"`
}

// SnapshotReviewStageAgent is the boundary review's value: the harness it
// names, its model and its effort. All empty is AO's reviewer default.
type SnapshotReviewStageAgent struct {
	Harness domain.AgentHarness `json:"harness"`
	Model   string              `json:"model"`
	Effort  string              `json:"effort"`
}

// StageAgent returns the model and effort a worker of stage spawns with
// under the snapshot: the agent's for an execution (a single execution, a
// part or a part merge), the stage's own for the part review, integration
// and resolve. A stage without a model, as in a lado-policy/3 snapshot or a
// lado-policy/4 one's part review, takes the agent's, whose effort a
// lado-policy/3 snapshot leaves empty, so it spawns as before. The boundary
// review gives its own value only (BoundaryReviewAgent), without the
// harness. An unknown stage takes the agent's.
func (c SnapshotContent) StageAgent(stage domain.LadoStage) SnapshotStageAgent {
	agent := SnapshotStageAgent{Model: c.Agent.Model, Effort: c.Agent.Effort}
	var own SnapshotStageAgent
	switch stage {
	case domain.LadoStagePartReview:
		own = c.Stages.PartReview
	case domain.LadoStageIntegration:
		own = c.Stages.Integration
	case domain.LadoStageBoundaryReview:
		boundary := c.BoundaryReviewAgent()
		return SnapshotStageAgent{Model: boundary.Model, Effort: boundary.Effort}
	case domain.LadoStageResolve:
		own = c.Stages.Resolve
	default:
		return agent
	}
	if own.Model == "" {
		return agent
	}
	return own
}

// BoundaryReviewAgent returns the boundary review's value under the snapshot:
// the setting's harness, model and effort, or the zero value without one, as
// in every snapshot before lado-policy/5, so AO's reviewer picks its own
// model. It never falls back to the agent: the boundary review runs AO's
// reviewer, which may be another harness.
func (c SnapshotContent) BoundaryReviewAgent() SnapshotReviewStageAgent {
	if c.Stages.BoundaryReview.Model == "" {
		return SnapshotReviewStageAgent{}
	}
	return c.Stages.BoundaryReview
}

// SnapshotRule is one on rule: the version that applied and why it applied.
type SnapshotRule struct {
	RuleID      domain.LadoRuleID        `json:"ruleId"`
	VersionID   domain.LadoRuleVersionID `json:"versionId"`
	Version     int                      `json:"version"`
	SHA256      string                   `json:"sha256"`
	Name        string                   `json:"name"`
	Protected   bool                     `json:"protected"`
	Enforcement []domain.LadoEnforcement `json:"enforcement"`
	Strength    domain.LadoStrength      `json:"strength"`
	Source      SnapshotSource           `json:"source"`
	// Operation is observe for a rule that only records what its validator,
	// tool policy or workflow gate would block (#124); empty means enforce.
	Operation domain.LadoRuleOperation `json:"operation,omitempty"`
}

// SnapshotSource is the binding behind a SnapshotRule.
type SnapshotSource struct {
	Scope   domain.LadoRuleScope    `json:"scope"`
	ScopeID string                  `json:"scopeId"`
	State   domain.LadoBindingState `json:"state"`
}

// SnapshotAORule is one AO worker instruction. SHA256 is empty for a file
// that was not read.
type SnapshotAORule struct {
	Kind   AORuleKind `json:"kind"`
	Path   string     `json:"path"`
	SHA256 string     `json:"sha256"`
}

// SnapshotSetupItem is one on setup item: the version that applied and why
// it applied. InstalledSHA256 is set for an enabledPlugins setting only
// (SetupItemState).
type SnapshotSetupItem struct {
	ItemID          domain.LadoSetupItemID        `json:"itemId"`
	Tool            domain.LadoSetupTool          `json:"tool"`
	Kind            domain.LadoSetupKind          `json:"kind"`
	Name            string                        `json:"name"`
	VersionID       domain.LadoSetupItemVersionID `json:"versionId"`
	Version         int                           `json:"version"`
	SHA256          string                        `json:"sha256"`
	Source          SnapshotSource                `json:"source"`
	InstalledSHA256 string                        `json:"installedSha256,omitempty"`
}

// SnapshotAOSystem is the AO system layer: what AO adds to every session.
// SHA256 is empty when LADO resolved no local setup.
type SnapshotAOSystem struct {
	SHA256 string `json:"sha256"`
}

// SnapshotAcceptedConflict is a setup conflict warning the developer
// accepted, which left the problems.
type SnapshotAcceptedConflict struct {
	Code         string                          `json:"code"`
	ItemID       domain.LadoSetupItemID          `json:"itemId"`
	Detail       string                          `json:"detail"`
	AcceptanceID domain.LadoConflictAcceptanceID `json:"acceptanceId"`
}

// ValidatorKind is a check LADO runs on an execution's pull request
// (docs/LJY-PRD/HARNESS.md §6, §14).
type ValidatorKind string

// Validator kinds, each of one built-in rule.
const (
	// ValidatorChecksMustPass reads the required CI checks and runs the
	// project's check commands on the head (test.command.must_pass). Its
	// config is {}.
	ValidatorChecksMustPass ValidatorKind = "checks_must_pass"
	// ValidatorProtectedPaths refuses a changed path that a protected glob
	// matches unless the approved plan names it (paths.protected). Its
	// config is a domain.LadoProtectedPathsConfig.
	ValidatorProtectedPaths ValidatorKind = "protected_paths"
	// ValidatorCommitMessageLocale judges the language of the commit
	// messages and the PR title (git.commit.message.korean). Its config is a
	// domain.LadoCommitLocaleConfig.
	ValidatorCommitMessageLocale ValidatorKind = "commit_message_locale"
)

// SnapshotValidator is the validator of one on rule: its kind and the config
// it runs with, as raw JSON.
type SnapshotValidator struct {
	RuleID domain.LadoRuleID `json:"ruleId"`
	Kind   ValidatorKind     `json:"kind"`
	Config json.RawMessage   `json:"config"`
	// Operation is the rule's: observe, or empty for enforce (#124).
	Operation domain.LadoRuleOperation `json:"operation,omitempty"`
}

// SnapshotCapability is what the agent can do about one class the rules
// need.
type SnapshotCapability struct {
	Class  CapabilityClass  `json:"class"`
	Status CapabilityStatus `json:"status"`
}

// snapshotContent builds the snapshot of r. Only on rules, on setup items and
// the worker kinds of AO instructions go in; the orchestrator's do not reach
// workers.
func snapshotContent(in Input, r Resolution) SnapshotContent {
	setup, accepted := snapshotSetup(in.Setup)
	c := SnapshotContent{
		Compiler:  Compiler,
		AOBuild:   in.AOBuild,
		ProjectID: in.ProjectID,
		TaskID:    in.TaskID,
		Agent:     SnapshotAgent{Harness: in.Agent.Harness, Model: in.Agent.Model, Effort: in.Agent.Effort, PermissionMode: r.Mode},
		Stages: SnapshotStages{
			Integration:    SnapshotStageAgent{Model: in.Agent.Stages.Integration.Model, Effort: in.Agent.Stages.Integration.Effort},
			Resolve:        SnapshotStageAgent{Model: in.Agent.Stages.Resolve.Model, Effort: in.Agent.Stages.Resolve.Effort},
			PartReview:     SnapshotStageAgent{Model: in.Agent.Stages.PartReview.Model, Effort: in.Agent.Stages.PartReview.Effort},
			BoundaryReview: snapshotReviewStage(in.Agent.Stages.BoundaryReview),
		},
		PermissionCeiling: r.Ceiling,
		Rules:             []SnapshotRule{},
		AORules:           []SnapshotAORule{},
		Setup:             setup,
		AOSystem:          SnapshotAOSystem{SHA256: in.Setup.AOSystemSHA256},
		AcceptedConflicts: accepted,
		Prompt:            r.Prompt,
		WorkflowGates:     []domain.LadoRuleID{},
		Validators:        []SnapshotValidator{},
		Capabilities:      []SnapshotCapability{},
		Problems:          r.Problems,
	}
	for _, e := range r.Entries {
		if !e.On {
			continue
		}
		content := e.Rule.Version.Content.Normalize()
		operation := snapshotOperation(content, e.Rule.Protected)
		c.Rules = append(c.Rules, SnapshotRule{
			RuleID:      e.Rule.ID,
			VersionID:   e.Rule.Version.ID,
			Version:     e.Rule.Version.Number,
			SHA256:      e.Rule.Version.SHA256,
			Name:        content.Name,
			Protected:   e.Rule.Protected,
			Enforcement: content.Enforcement,
			Strength:    content.Strength(),
			Source:      SnapshotSource{Scope: e.Source.Scope, ScopeID: e.Source.ScopeID, State: e.Source.State},
			Operation:   operation,
		})
		if content.Has(domain.LadoEnforcementWorkflowGate) {
			c.WorkflowGates = append(c.WorkflowGates, e.Rule.ID)
		}
		if content.Has(domain.LadoEnforcementValidator) {
			if v, ok := snapshotValidator(e.Rule.ID, content); ok {
				v.Operation = operation
				c.Validators = append(c.Validators, v)
			}
		}
	}
	for _, rule := range in.AORules {
		if rule.Kind == AORuleWorkerInstructions || rule.Kind == AORuleWorkerInstructionsFile {
			c.AORules = append(c.AORules, SnapshotAORule{Kind: rule.Kind, Path: rule.Path, SHA256: rule.SHA256})
		}
	}
	slices.SortStableFunc(c.AORules, func(a, b SnapshotAORule) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Path, b.Path))
	})
	for _, capability := range r.Capabilities {
		c.Capabilities = append(c.Capabilities, SnapshotCapability(capability))
	}
	return c
}

// snapshotReviewStage is the boundary review's final value as the snapshot
// keeps it: empty without a model, so AO's reviewer default names no harness.
func snapshotReviewStage(r domain.LadoStageResolved) SnapshotReviewStageAgent {
	if r.Model == "" {
		return SnapshotReviewStageAgent{}
	}
	return SnapshotReviewStageAgent{Harness: r.Harness, Model: r.Model, Effort: r.Effort}
}

// snapshotOperation is the operation a snapshot records for a rule of the
// normalized content: observe when the rule observes and the mode applies to
// it, else empty, which is enforce and keeps the snapshot's bytes.
func snapshotOperation(content domain.LadoRuleContent, protected bool) domain.LadoRuleOperation {
	if content.EffectiveOperation() == domain.LadoRuleObserve && content.OperationApplies(protected) {
		return domain.LadoRuleObserve
	}
	return ""
}

// snapshotValidator returns the validator of the on rule id, whose
// normalized content has validator enforcement. LADO has validators for three
// built-in rules; any other rule gives none.
func snapshotValidator(id domain.LadoRuleID, content domain.LadoRuleContent) (SnapshotValidator, bool) {
	v := SnapshotValidator{RuleID: id, Config: content.Config}
	switch id {
	case domain.LadoRuleTestsMustPass:
		v.Kind, v.Config = ValidatorChecksMustPass, json.RawMessage("{}")
	case domain.LadoRuleProtectedPaths:
		v.Kind = ValidatorProtectedPaths
	case domain.LadoRuleKoreanCommits:
		v.Kind = ValidatorCommitMessageLocale
		// A version without settings checks with the defaults.
		if string(v.Config) == "{}" {
			v.Config = configJSON(domain.DefaultLadoCommitLocaleConfig())
		}
	default:
		return SnapshotValidator{}, false
	}
	return v, true
}

// encodeCanonical returns the snapshot's canonical bytes: the fields in
// declaration order, HTML characters as they are, no trailing newline.
func encodeCanonical(c SnapshotContent) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	// The content holds only strings, numbers, booleans, string maps and
	// validator configs, which are normalized rule configs and so valid JSON:
	// it cannot fail to encode.
	_ = enc.Encode(c)
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
}
