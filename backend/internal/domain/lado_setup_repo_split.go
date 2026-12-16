package domain

// LADO fork: project setup items and the repository harness split (issue
// #119). A split moves a project's working-method harness out of its
// repository: settings keys, skills, agents and commands become LADO items
// the project owns, root instruction files become blocks of the project's
// instructions (agentRules, orchestratorRules), and .mcp.json servers become
// the project's AO connectors. Nothing of it is created before the cleanup
// task's PR merged; a revert puts the files back with another task.

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// LadoSetupProjectItemAllowed reports whether a project can own an item of
// the tool and kind: only Claude Code settings keys, skills, agents and
// commands. Instructions move to the project's instructions and MCP servers
// to its connectors, which reach its sessions already.
func LadoSetupProjectItemAllowed(tool LadoSetupTool, kind LadoSetupKind) bool {
	return tool == LadoSetupToolClaudeCode && slices.Contains([]LadoSetupKind{
		LadoSetupKindSetting, LadoSetupKindSkill, LadoSetupKindAgent, LadoSetupKindCommand,
	}, kind)
}

// LadoSetupMergedSettingKeys are the Claude settings keys whose global and
// project items both stay: a session of the owning project gets the global
// value with the project's merged into it (arrays joined without repeats,
// objects key by key with the project's value winning, hooks event by
// event). Every other key of a project item takes the place of the global
// one there.
var LadoSetupMergedSettingKeys = []string{"hooks", "permissions", "env", "enabledPlugins", "extraKnownMarketplaces"}

// LadoSetupIsMergedSetting reports whether an item of the tool, kind and name
// is a merged Claude settings key (LadoSetupMergedSettingKeys).
func LadoSetupIsMergedSetting(tool LadoSetupTool, kind LadoSetupKind, name string) bool {
	return tool == LadoSetupToolClaudeCode && kind == LadoSetupKindSetting && slices.Contains(LadoSetupMergedSettingKeys, name)
}

// ErrLadoSetupProjectItemKind means a project cannot own an item of that
// tool and kind (LadoSetupProjectItemAllowed).
var ErrLadoSetupProjectItemKind = errors.New("a project setup item is a Claude Code setting, skill, agent or command")

// ErrLadoSetupProjectItemScope means a binding names a scope outside the
// project that owns the item.
var ErrLadoSetupProjectItemScope = errors.New("a project setup item binds only in its project")

// ValidateOwner refuses a project item of a tool and kind a project cannot
// own. A global item is never refused.
func (i LadoSetupItem) ValidateOwner() error {
	if i.ProjectID != "" && !LadoSetupProjectItemAllowed(i.Tool, i.Kind) {
		return errors.Errorf("%w: got %s %s", ErrLadoSetupProjectItemKind, i.Tool, i.Kind)
	}
	return nil
}

// ValidateBinding refuses a binding of a project item outside its project:
// the Global scope, another project, or a task of another project.
// taskProject is the project of the task a Task binding names. A global
// item's bindings are never refused here.
func (i LadoSetupItem) ValidateBinding(b LadoSetupBinding, taskProject ProjectID) error {
	if i.ProjectID == "" {
		return nil
	}
	switch b.Scope {
	case LadoScopeProject:
		if ProjectID(b.ScopeID) == i.ProjectID {
			return nil
		}
	case LadoScopeTask:
		if taskProject == i.ProjectID {
			return nil
		}
	}
	return errors.Errorf("%w: the item belongs to project %s, the binding is %s %q", ErrLadoSetupProjectItemScope, i.ProjectID, b.Scope, b.ScopeID)
}

// LadoSetupRepoSplitID identifies a repository harness split.
type LadoSetupRepoSplitID string

// LadoSetupRepoSplitState is where a split stands.
type LadoSetupRepoSplitState string

// Split states. A project has at most one split pending_merge or reverting.
const (
	// LadoSetupRepoSplitPendingMerge waits for the cleanup task, whose PR
	// removes the moved files from the repository, to complete. Nothing is
	// created yet.
	LadoSetupRepoSplitPendingMerge LadoSetupRepoSplitState = "pending_merge"
	// LadoSetupRepoSplitActive has its items, instruction blocks and
	// connectors created.
	LadoSetupRepoSplitActive LadoSetupRepoSplitState = "active"
	// LadoSetupRepoSplitReverting waits for the revert task, whose PR puts
	// the files back. The moved setup is still delivered.
	LadoSetupRepoSplitReverting LadoSetupRepoSplitState = "reverting"
	// LadoSetupRepoSplitReverted ended with its revert: the items are
	// deleted, the blocks and connectors removed.
	LadoSetupRepoSplitReverted LadoSetupRepoSplitState = "reverted"
	// LadoSetupRepoSplitAbandoned ended before it was activated, for its
	// AbandonReason. Nothing was created.
	LadoSetupRepoSplitAbandoned LadoSetupRepoSplitState = "abandoned"
)

// Valid reports whether s is a split state.
func (s LadoSetupRepoSplitState) Valid() bool {
	switch s {
	case LadoSetupRepoSplitPendingMerge, LadoSetupRepoSplitActive, LadoSetupRepoSplitReverting,
		LadoSetupRepoSplitReverted, LadoSetupRepoSplitAbandoned:
		return true
	}
	return false
}

// Open reports whether a split in state s holds its project's one open
// split: pending_merge or reverting.
func (s LadoSetupRepoSplitState) Open() bool {
	return s == LadoSetupRepoSplitPendingMerge || s == LadoSetupRepoSplitReverting
}

// LadoSetupRepoSplitAbandonReason says why a split ended before it was
// activated.
type LadoSetupRepoSplitAbandonReason string

// Abandon reasons.
const (
	// LadoSetupRepoSplitTaskCancelled is a cleanup task that was cancelled.
	LadoSetupRepoSplitTaskCancelled LadoSetupRepoSplitAbandonReason = "task_cancelled"
	// LadoSetupRepoSplitTaskClosedUnmerged is a cleanup task whose PR closed
	// without merging.
	LadoSetupRepoSplitTaskClosedUnmerged LadoSetupRepoSplitAbandonReason = "task_closed_unmerged"
	// LadoSetupRepoSplitTaskMissing is a split whose cleanup task was never
	// recorded, as when the daemon stopped between the approval and the
	// task's creation.
	LadoSetupRepoSplitTaskMissing LadoSetupRepoSplitAbandonReason = "task_missing"
	// LadoSetupRepoSplitDiscarded is a split without a cleanup task that the
	// developer discarded.
	LadoSetupRepoSplitDiscarded LadoSetupRepoSplitAbandonReason = "discarded"
)

// Valid reports whether r is an abandon reason.
func (r LadoSetupRepoSplitAbandonReason) Valid() bool {
	switch r {
	case LadoSetupRepoSplitTaskCancelled, LadoSetupRepoSplitTaskClosedUnmerged,
		LadoSetupRepoSplitTaskMissing, LadoSetupRepoSplitDiscarded:
		return true
	}
	return false
}

// NeedsNoTask reports whether a split is abandoned for r only while it has no
// cleanup task: missing or discarded.
func (r LadoSetupRepoSplitAbandonReason) NeedsNoTask() bool {
	return r == LadoSetupRepoSplitTaskMissing || r == LadoSetupRepoSplitDiscarded
}

// LadoSetupRepoSplitTarget is where a split entry moves.
type LadoSetupRepoSplitTarget string

// Split targets.
const (
	// LadoSetupRepoSplitTargetItem is a LADO item the project owns: a key of
	// .claude/settings.json, or an entry of .claude/skills, agents or
	// commands.
	LadoSetupRepoSplitTargetItem LadoSetupRepoSplitTarget = "item"
	// LadoSetupRepoSplitTargetInstructions is a block of the project's
	// instructions: a root CLAUDE.md or AGENTS.md.
	LadoSetupRepoSplitTargetInstructions LadoSetupRepoSplitTarget = "instructions"
	// LadoSetupRepoSplitTargetConnector is an AO connector of the project: a
	// server of .mcp.json.
	LadoSetupRepoSplitTargetConnector LadoSetupRepoSplitTarget = "connector"
)

// Valid reports whether t is a split target.
func (t LadoSetupRepoSplitTarget) Valid() bool {
	return t == LadoSetupRepoSplitTargetItem || t == LadoSetupRepoSplitTargetInstructions || t == LadoSetupRepoSplitTargetConnector
}

// LadoSetupInstructionTarget names the project instructions a moved
// instruction file goes to.
type LadoSetupInstructionTarget string

// Instruction targets.
const (
	// LadoSetupInstructionWorker is the project's agentRules, which workers,
	// plan workers included, get.
	LadoSetupInstructionWorker LadoSetupInstructionTarget = "worker"
	// LadoSetupInstructionOrchestrator is the project's orchestratorRules.
	LadoSetupInstructionOrchestrator LadoSetupInstructionTarget = "orchestrator"
	// LadoSetupInstructionBoth is both, the default: the repository file was
	// read by every session in the repository.
	LadoSetupInstructionBoth LadoSetupInstructionTarget = "both"
)

// Valid reports whether t is an instruction target.
func (t LadoSetupInstructionTarget) Valid() bool {
	return t == LadoSetupInstructionWorker || t == LadoSetupInstructionOrchestrator || t == LadoSetupInstructionBoth
}

// Worker reports whether the target includes the project's agentRules.
func (t LadoSetupInstructionTarget) Worker() bool {
	return t == LadoSetupInstructionWorker || t == LadoSetupInstructionBoth
}

// Orchestrator reports whether the target includes the project's
// orchestratorRules.
func (t LadoSetupInstructionTarget) Orchestrator() bool {
	return t == LadoSetupInstructionOrchestrator || t == LadoSetupInstructionBoth
}

// LadoSetupRepoSplitEntryState is where one moved entry stands.
type LadoSetupRepoSplitEntryState string

// Entry states.
const (
	// LadoSetupRepoSplitEntryPending is not created yet.
	LadoSetupRepoSplitEntryPending LadoSetupRepoSplitEntryState = "pending"
	// LadoSetupRepoSplitEntryActive was created when its split was activated.
	LadoSetupRepoSplitEntryActive LadoSetupRepoSplitEntryState = "active"
	// LadoSetupRepoSplitEntrySkipped is a connector that failed its check
	// when the split was activated (SkipReason). It was never created; the
	// rest of the split was.
	LadoSetupRepoSplitEntrySkipped LadoSetupRepoSplitEntryState = "skipped"
	// LadoSetupRepoSplitEntryReverted was removed by its split's revert.
	LadoSetupRepoSplitEntryReverted LadoSetupRepoSplitEntryState = "reverted"
)

// Valid reports whether s is an entry state.
func (s LadoSetupRepoSplitEntryState) Valid() bool {
	switch s {
	case LadoSetupRepoSplitEntryPending, LadoSetupRepoSplitEntryActive, LadoSetupRepoSplitEntrySkipped, LadoSetupRepoSplitEntryReverted:
		return true
	}
	return false
}

// LadoSetupRepoSplitProposal is what the split preview proposes for an
// entry of the repository's harness.
type LadoSetupRepoSplitProposal string

// Proposals.
const (
	// LadoSetupRepoSplitMove proposes moving the entry to LADO: it is how
	// the developer works, not a fact of the project.
	LadoSetupRepoSplitMove LadoSetupRepoSplitProposal = "move"
	// LadoSetupRepoSplitKeep proposes keeping it in the repository.
	LadoSetupRepoSplitKeep LadoSetupRepoSplitProposal = "keep"
	// LadoSetupRepoSplitDecide leaves it to the developer.
	LadoSetupRepoSplitDecide LadoSetupRepoSplitProposal = "decide"
)

// Valid reports whether p is a proposal.
func (p LadoSetupRepoSplitProposal) Valid() bool {
	return p == LadoSetupRepoSplitMove || p == LadoSetupRepoSplitKeep || p == LadoSetupRepoSplitDecide
}

// LadoSetupRepoSplitReason says why the preview proposes what it does, or
// why an entry cannot move. The codes are stable strings, sent to the
// renderer, which shows them in the developer's language.
type LadoSetupRepoSplitReason string

// Reasons for a move.
const (
	// LadoSetupRepoSplitReasonSessionSetting is a settings key that sets up
	// the session, such as model or effortLevel.
	LadoSetupRepoSplitReasonSessionSetting LadoSetupRepoSplitReason = "session_setting"
	// LadoSetupRepoSplitReasonWorkflowHook is hooks that use no repository
	// path and run more than formatters.
	LadoSetupRepoSplitReasonWorkflowHook LadoSetupRepoSplitReason = "workflow_hook"
	// LadoSetupRepoSplitReasonRoleAgent is an agent of a general role, such as
	// a reviewer or a planner.
	LadoSetupRepoSplitReasonRoleAgent LadoSetupRepoSplitReason = "role_agent"
	// LadoSetupRepoSplitReasonHarnessSkill is a skill or command of the way
	// of working, such as a workflow, a chain or a review.
	LadoSetupRepoSplitReasonHarnessSkill LadoSetupRepoSplitReason = "harness_skill"
	// LadoSetupRepoSplitReasonConnector is an .mcp.json server that passes the
	// connector checks and needs no values.
	LadoSetupRepoSplitReasonConnector LadoSetupRepoSplitReason = "connector"
)

// Reasons to keep.
const (
	// LadoSetupRepoSplitReasonFormatterHook is hooks that only run
	// formatters: the code's format is a fact of the project that the
	// developer's colleagues and CI use too.
	LadoSetupRepoSplitReasonFormatterHook LadoSetupRepoSplitReason = "formatter_hook"
	// LadoSetupRepoSplitReasonRepoKnowledge is a skill or agent whose text
	// points at the repository's folders: knowledge of the project.
	LadoSetupRepoSplitReasonRepoKnowledge LadoSetupRepoSplitReason = "repo_knowledge"
	// LadoSetupRepoSplitReasonNestedInstructions is a CLAUDE.md or AGENTS.md
	// below the repository's root.
	LadoSetupRepoSplitReasonNestedInstructions LadoSetupRepoSplitReason = "nested_instructions"
	// LadoSetupRepoSplitReasonNoTUIPath is .codex/ and .agents/skills/
	// content, which no LADO item delivers.
	LadoSetupRepoSplitReasonNoTUIPath LadoSetupRepoSplitReason = "no_tui_path"
)

// Reasons to decide.
const (
	// LadoSetupRepoSplitReasonRootInstructions is a root CLAUDE.md or
	// AGENTS.md, which usually mixes facts and the way of working.
	LadoSetupRepoSplitReasonRootInstructions LadoSetupRepoSplitReason = "root_instructions"
	// LadoSetupRepoSplitReasonMergedSetting is permissions, env,
	// enabledPlugins or extraKnownMarketplaces.
	LadoSetupRepoSplitReasonMergedSetting LadoSetupRepoSplitReason = "merged_setting"
	// LadoSetupRepoSplitReasonMixedHook is hooks that run formatters and
	// other commands.
	LadoSetupRepoSplitReasonMixedHook LadoSetupRepoSplitReason = "mixed_hook"
	// LadoSetupRepoSplitReasonUnknownName is a skill, agent or command whose
	// name does not tell.
	LadoSetupRepoSplitReasonUnknownName LadoSetupRepoSplitReason = "unknown_name"
	// LadoSetupRepoSplitReasonOtherSetting is any other settings key.
	LadoSetupRepoSplitReasonOtherSetting LadoSetupRepoSplitReason = "other_setting"
)

// Reasons an entry cannot move (LadoSetupRepoSplitReason.BlocksMove).
const (
	// LadoSetupRepoSplitReasonRepoRelativePath uses $CLAUDE_PROJECT_DIR, ./
	// or a path relative to the repository, which breaks outside it.
	LadoSetupRepoSplitReasonRepoRelativePath LadoSetupRepoSplitReason = "repo_relative_path"
	// LadoSetupRepoSplitReasonLiteralCredentials holds what looks like a
	// secret value. It is only warned about.
	LadoSetupRepoSplitReasonLiteralCredentials LadoSetupRepoSplitReason = "literal_credentials" //nolint:gosec // G101: a reason code, not a credential.
	// LadoSetupRepoSplitReasonNeedsConnectorValues is a server with ${VAR}
	// values, which the Connectors screen's import asks for.
	LadoSetupRepoSplitReasonNeedsConnectorValues LadoSetupRepoSplitReason = "needs_connector_values"
	// LadoSetupRepoSplitReasonConnectorUnsupported is a server the connector
	// checks refuse: its transport (such as sse), a remote http:// URL or its
	// name.
	LadoSetupRepoSplitReasonConnectorUnsupported LadoSetupRepoSplitReason = "connector_unsupported"
	// LadoSetupRepoSplitReasonConnectorKeyTaken is a server whose connector
	// key another connector, global or of any project, holds.
	LadoSetupRepoSplitReasonConnectorKeyTaken LadoSetupRepoSplitReason = "connector_key_taken"
	// LadoSetupRepoSplitReasonAORulesFile is the file the project's
	// agentRulesFile or orchestratorRulesFile names; AO reads it from the
	// repository.
	LadoSetupRepoSplitReasonAORulesFile LadoSetupRepoSplitReason = "ao_rules_file"
	// LadoSetupRepoSplitReasonLoginKey is a settings key that picks a login
	// or a key (LadoSetupClaudeLoginKeys).
	LadoSetupRepoSplitReasonLoginKey LadoSetupRepoSplitReason = "login_key"
	// LadoSetupRepoSplitReasonProviderLoginEnv is an env key that turns on a
	// cloud provider's login (LadoSetupIsClaudeProviderSwitchOn).
	LadoSetupRepoSplitReasonProviderLoginEnv LadoSetupRepoSplitReason = "provider_login_env"
	// LadoSetupRepoSplitReasonSymlink is a symbolic link, or a folder that
	// holds one.
	LadoSetupRepoSplitReasonSymlink LadoSetupRepoSplitReason = "symlink"
	// LadoSetupRepoSplitReasonUnreadable is content LADO could not read as
	// setup.
	LadoSetupRepoSplitReasonUnreadable LadoSetupRepoSplitReason = "unreadable"
	// LadoSetupRepoSplitReasonAlreadyManaged is an entry whose tool, kind and
	// name a live item of the project holds already.
	LadoSetupRepoSplitReasonAlreadyManaged LadoSetupRepoSplitReason = "already_managed"
)

// ladoSetupRepoSplitBlockingReasons are the reasons an entry cannot move.
var ladoSetupRepoSplitBlockingReasons = []LadoSetupRepoSplitReason{
	LadoSetupRepoSplitReasonRepoRelativePath, LadoSetupRepoSplitReasonLiteralCredentials,
	LadoSetupRepoSplitReasonNeedsConnectorValues, LadoSetupRepoSplitReasonConnectorUnsupported,
	LadoSetupRepoSplitReasonConnectorKeyTaken, LadoSetupRepoSplitReasonAORulesFile,
	LadoSetupRepoSplitReasonLoginKey, LadoSetupRepoSplitReasonProviderLoginEnv,
	LadoSetupRepoSplitReasonSymlink, LadoSetupRepoSplitReasonUnreadable,
	LadoSetupRepoSplitReasonAlreadyManaged,
}

// BlocksMove reports whether an entry with reason r cannot move: choosing it
// is refused (LADO_SETUP_SPLIT_NOT_MOVABLE).
func (r LadoSetupRepoSplitReason) BlocksMove() bool {
	return slices.Contains(ladoSetupRepoSplitBlockingReasons, r)
}

// Valid reports whether r is a reason code.
func (r LadoSetupRepoSplitReason) Valid() bool {
	switch r {
	case LadoSetupRepoSplitReasonSessionSetting, LadoSetupRepoSplitReasonWorkflowHook, LadoSetupRepoSplitReasonRoleAgent,
		LadoSetupRepoSplitReasonHarnessSkill, LadoSetupRepoSplitReasonConnector,
		LadoSetupRepoSplitReasonFormatterHook, LadoSetupRepoSplitReasonRepoKnowledge,
		LadoSetupRepoSplitReasonNestedInstructions, LadoSetupRepoSplitReasonNoTUIPath,
		LadoSetupRepoSplitReasonRootInstructions, LadoSetupRepoSplitReasonMergedSetting,
		LadoSetupRepoSplitReasonMixedHook, LadoSetupRepoSplitReasonUnknownName, LadoSetupRepoSplitReasonOtherSetting:
		return true
	}
	return r.BlocksMove()
}

// LadoSetupRepoSplitWarning is a warning the split preview shows about an
// entry or the whole split. The codes are stable strings, as reasons are.
type LadoSetupRepoSplitWarning string

// Warnings.
const (
	// LadoSetupRepoSplitWarnConnectorKeyRenamed is a server whose connector
	// key differs from its name: permissions rules mcp__<name>__* no longer
	// match its tools.
	LadoSetupRepoSplitWarnConnectorKeyRenamed LadoSetupRepoSplitWarning = "connector_key_renamed"
	// LadoSetupRepoSplitWarnInstructionsAllHarnesses is an instruction file
	// that one tool read (CLAUDE.md Claude Code, AGENTS.md Codex) and that
	// the project's instructions give every harness.
	LadoSetupRepoSplitWarnInstructionsAllHarnesses LadoSetupRepoSplitWarning = "instructions_all_harnesses"
	// LadoSetupRepoSplitWarnHeadDiffers is a main checkout whose HEAD is not
	// the base commit the split reads.
	LadoSetupRepoSplitWarnHeadDiffers LadoSetupRepoSplitWarning = "head_differs"
	// LadoSetupRepoSplitWarnCredentials is content that looks like it holds
	// a secret.
	LadoSetupRepoSplitWarnCredentials LadoSetupRepoSplitWarning = "literal_credentials" //nolint:gosec // G101: a warning code, not a credential.
)

// LadoSetupRepoSplit is one repository harness split of a project. Times are
// zero where the column is NULL.
type LadoSetupRepoSplit struct {
	ID        LadoSetupRepoSplitID
	ProjectID ProjectID
	State     LadoSetupRepoSplitState
	// AbandonReason says why an abandoned split ended; it is empty otherwise.
	AbandonReason LadoSetupRepoSplitAbandonReason
	// TaskID is the cleanup task, empty until it is recorded. RevertTaskID
	// is the revert task of the latest revert, empty before one.
	TaskID       LadoTaskID
	RevertTaskID LadoTaskID
	// BaseRef and BaseCommit are the remote default branch and the commit the
	// split read the repository at.
	BaseRef    string
	BaseCommit string
	// PlanSHA256 is the sha256 of the plan the approval's presence proof
	// signed (LadoSetupRepoSplitPlan.SHA256), and ProofNonce that proof's.
	PlanSHA256 string
	ProofNonce string
	// OS is the GOOS the split was approved on, and Actor who approved it.
	OS    string
	Actor string
	// Error is the last error of the loop that drives the split, empty once
	// a step succeeds.
	Error             string
	CreatedAt         time.Time
	ActivatedAt       time.Time
	RevertRequestedAt time.Time
	// EndedAt is when it was reverted or abandoned.
	EndedAt   time.Time
	UpdatedAt time.Time
}

// ErrLadoSetupRepoSplitInvalid means a split or one of its entries cannot be
// stored.
var ErrLadoSetupRepoSplitInvalid = errors.New("invalid repository split")

// ErrLadoSetupRepoSplitPending means the project has a split pending_merge or
// reverting already (LADO_SETUP_SPLIT_PENDING).
var ErrLadoSetupRepoSplitPending = errors.New("the project has a repository split waiting for its task")

// ErrLadoSetupRepoSplitState means the split does not exist or is not in the
// state the change needs (LADO_SETUP_SPLIT_STATE).
var ErrLadoSetupRepoSplitState = errors.New("the repository split is not in a state that allows the change")

// Validate refuses a split that cannot be stored.
func (s LadoSetupRepoSplit) Validate() error {
	switch {
	case s.ID == "":
		return errors.Errorf("%w: no id", ErrLadoSetupRepoSplitInvalid)
	case s.ProjectID == "":
		return errors.Errorf("%w: no project", ErrLadoSetupRepoSplitInvalid)
	case !s.State.Valid():
		return errors.Errorf("%w: unknown state %q", ErrLadoSetupRepoSplitInvalid, s.State)
	case (s.State == LadoSetupRepoSplitAbandoned) != (s.AbandonReason != ""):
		return errors.Errorf("%w: state %s with abandon reason %q", ErrLadoSetupRepoSplitInvalid, s.State, s.AbandonReason)
	case s.AbandonReason != "" && !s.AbandonReason.Valid():
		return errors.Errorf("%w: unknown abandon reason %q", ErrLadoSetupRepoSplitInvalid, s.AbandonReason)
	case !ladoSetupValidCommit(s.BaseCommit):
		return errors.Errorf("%w: base commit %q is not a full lowercase hex commit id", ErrLadoSetupRepoSplitInvalid, s.BaseCommit)
	case !ladoSetupValidSum(s.PlanSHA256):
		return errors.Errorf("%w: plan sha256 %q", ErrLadoSetupRepoSplitInvalid, s.PlanSHA256)
	case s.OS == "" || s.Actor == "":
		return errors.Errorf("%w: no OS or actor", ErrLadoSetupRepoSplitInvalid)
	case s.CreatedAt.IsZero():
		return errors.Errorf("%w: no creation time", ErrLadoSetupRepoSplitInvalid)
	}
	return nil
}

// ladoSetupValidCommit reports whether c is a full git commit id: 40 (SHA-1)
// or 64 (SHA-256) lowercase hex digits.
func ladoSetupValidCommit(c string) bool {
	return (len(c) == 40 || len(c) == 64) && strings.Trim(c, "0123456789abcdef") == ""
}

// LadoSetupRepoSplitEntry is one entry a split moves. Kept entries are not
// stored; the plan's hash covers them.
type LadoSetupRepoSplitEntry struct {
	SplitID  LadoSetupRepoSplitID
	Position int
	Target   LadoSetupRepoSplitTarget
	// Tool, Kind and Name are the item the entry is, or for an instruction
	// file and a server what it would be: kind instructions with the file's
	// name, kind mcp_server with the server's name.
	Tool LadoSetupTool
	Kind LadoSetupKind
	Name string
	// RepoPath is the file or folder in the repository, relative to its root
	// with slashes; Key is the settings key or server name in that file,
	// empty for a whole file or folder.
	RepoPath string
	Key      string
	// OriginalSHA256 is the sha256 of the entry as the repository holds it at
	// the base commit: the file's bytes, the folder's tree, or the key's JSON
	// value as written. The cleanup task checks it before it removes the
	// entry.
	OriginalSHA256 string
	// ContentKind, ContentSHA256, Size and Executable describe the content
	// the split stored as a blob: the version 1 of an item, the text of an
	// instruction block, or the server's JSON definition.
	ContentKind   LadoSetupContentKind
	ContentSHA256 string
	Size          int64
	Executable    bool
	// InstructionTarget is where an instruction file goes; empty for other
	// targets.
	InstructionTarget LadoSetupInstructionTarget
	// ConnectorKey is the connector key a server becomes; empty for other
	// targets.
	ConnectorKey string
	State        LadoSetupRepoSplitEntryState
	// SkipReason says why a skipped connector was not created.
	SkipReason LadoSetupRepoSplitReason
	// ItemID is the item an activated item entry created. ConnectorID is the
	// connector a connector entry created, recorded as soon as it exists.
	ItemID      LadoSetupItemID
	ConnectorID string
	// RulesBeforeSHA256 and RulesAfterSHA256 are the project's instructions
	// before and after an instruction entry's block was added
	// (LadoProjectRulesSHA256).
	RulesBeforeSHA256 string
	RulesAfterSHA256  string
}

// Validate refuses an entry that cannot be stored.
func (e LadoSetupRepoSplitEntry) Validate() error {
	bad := func(format string, args ...any) error {
		return errors.Errorf("%w: entry %d: "+format, append([]any{ErrLadoSetupRepoSplitInvalid, e.Position}, args...)...)
	}
	switch {
	case e.Position < 0:
		return bad("negative position")
	case e.Tool != LadoSetupToolClaudeCode && e.Tool != LadoSetupToolCodex:
		return bad("unknown tool %q", e.Tool)
	case e.Name == "":
		return bad("no name")
	case !ladoSetupValidPath(e.RepoPath):
		return bad("repository path %q is not a clean relative path with slashes", e.RepoPath)
	case !ladoSetupValidSum(e.OriginalSHA256) || !ladoSetupValidSum(e.ContentSHA256):
		return bad("sha256 is not 64 lowercase hex digits")
	case e.ContentKind != LadoSetupContentFile && e.ContentKind != LadoSetupContentJSON && e.ContentKind != LadoSetupContentTree:
		return bad("unknown content kind %q", e.ContentKind)
	case e.Size < 0:
		return bad("negative size")
	case !e.State.Valid():
		return bad("unknown state %q", e.State)
	case (e.State == LadoSetupRepoSplitEntrySkipped) != (e.SkipReason != ""):
		return bad("state %s with skip reason %q", e.State, e.SkipReason)
	case e.SkipReason != "" && !e.SkipReason.Valid():
		return bad("unknown skip reason %q", e.SkipReason)
	case e.ItemID != "" && e.Target != LadoSetupRepoSplitTargetItem:
		return bad("an item id on a %s entry", e.Target)
	case e.ConnectorID != "" && e.Target != LadoSetupRepoSplitTargetConnector:
		return bad("a connector id on a %s entry", e.Target)
	case (e.RulesBeforeSHA256 != "" || e.RulesAfterSHA256 != "") && e.Target != LadoSetupRepoSplitTargetInstructions:
		return bad("instruction hashes on a %s entry", e.Target)
	case e.RulesBeforeSHA256 != "" && !ladoSetupValidSum(e.RulesBeforeSHA256),
		e.RulesAfterSHA256 != "" && !ladoSetupValidSum(e.RulesAfterSHA256):
		return bad("instruction hash is not 64 lowercase hex digits")
	}
	switch e.Target {
	case LadoSetupRepoSplitTargetItem:
		if !LadoSetupProjectItemAllowed(e.Tool, e.Kind) {
			return bad("%w: got %s %s", ErrLadoSetupProjectItemKind, e.Tool, e.Kind)
		}
		if e.InstructionTarget != "" || e.ConnectorKey != "" {
			return bad("an item entry has no instruction target or connector key")
		}
	case LadoSetupRepoSplitTargetInstructions:
		if e.Kind != LadoSetupKindInstructions || !e.InstructionTarget.Valid() || e.ConnectorKey != "" {
			return bad("an instructions entry is kind instructions with a valid instruction target, got %s %q", e.Kind, e.InstructionTarget)
		}
	case LadoSetupRepoSplitTargetConnector:
		if e.Kind != LadoSetupKindMCPServer || e.ConnectorKey == "" || e.InstructionTarget != "" {
			return bad("a connector entry is kind mcp_server with a connector key")
		}
	default:
		return bad("unknown target %q", e.Target)
	}
	if e.State == LadoSetupRepoSplitEntrySkipped && e.Target != LadoSetupRepoSplitTargetConnector {
		return bad("only a connector entry is skipped")
	}
	return nil
}

// LadoProjectRulesSHA256 is the hex sha256 of a project's instructions: the
// canonical JSON {"agentRules":…,"orchestratorRules":…}.
func LadoProjectRulesSHA256(agentRules, orchestratorRules string) string {
	data, _ := ladoCanonicalJSON(struct {
		AgentRules        string `json:"agentRules"`
		OrchestratorRules string `json:"orchestratorRules"`
	}{agentRules, orchestratorRules})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// LadoSetupRepoSplitPlanFormat names the canonical form of a split plan.
// Changing the form changes every plan hash, so it changes the format.
const LadoSetupRepoSplitPlanFormat = "lado-setup-repo-split/1"

// LadoSetupRepoSplitPlan is what the developer approves: every entry the
// preview listed with the action chosen for it, at one base commit of one
// project on one OS. Its SHA256 is the subject of the approval's presence
// proof (LadoPresenceSetupRepoSplit).
type LadoSetupRepoSplitPlan struct {
	Project    ProjectID
	OS         string
	BaseCommit string
	Entries    []LadoSetupRepoSplitPlanEntry
}

// LadoSetupRepoSplitAction is what an approval does with one entry.
type LadoSetupRepoSplitAction string

// Split actions.
const (
	LadoSetupRepoSplitActionMove LadoSetupRepoSplitAction = "move"
	LadoSetupRepoSplitActionKeep LadoSetupRepoSplitAction = "keep"
)

// LadoSetupRepoSplitPlanEntry is one entry of a split plan.
type LadoSetupRepoSplitPlanEntry struct {
	Tool              LadoSetupTool              `json:"tool"`
	Kind              LadoSetupKind              `json:"kind"`
	Name              string                     `json:"name"`
	RepoPath          string                     `json:"repoPath"`
	Key               string                     `json:"key"`
	SHA256            string                     `json:"sha256"`
	Target            LadoSetupRepoSplitTarget   `json:"target"`
	InstructionTarget LadoSetupInstructionTarget `json:"instructionTarget"`
	ConnectorKey      string                     `json:"connectorKey"`
	Action            LadoSetupRepoSplitAction   `json:"action"`
}

// CanonicalJSON is the plan's hashed form: {"format","project","os",
// "baseCommit","entries"} with the entries sorted by repository path, key,
// tool, kind and name, fields in declaration order and HTML characters left
// as they are. It refuses an entry listed twice (one repository path and
// key), an unknown action or target, an instruction target on anything but
// a moved instruction file, a moved instruction file without one, and a
// sha256 that is not 64 lowercase hex digits.
func (p LadoSetupRepoSplitPlan) CanonicalJSON() ([]byte, error) {
	if p.Project == "" || p.OS == "" || !ladoSetupValidCommit(p.BaseCommit) {
		return nil, errors.Errorf("%w: a plan names its project, OS and full base commit", ErrLadoSetupRepoSplitInvalid)
	}
	entries := append([]LadoSetupRepoSplitPlanEntry{}, p.Entries...)
	slices.SortFunc(entries, func(a, b LadoSetupRepoSplitPlanEntry) int {
		for _, c := range [][2]string{{a.RepoPath, b.RepoPath}, {a.Key, b.Key}, {string(a.Tool), string(b.Tool)}, {string(a.Kind), string(b.Kind)}, {a.Name, b.Name}} {
			if n := strings.Compare(c[0], c[1]); n != 0 {
				return n
			}
		}
		return 0
	})
	for i, e := range entries {
		if i > 0 && entries[i-1].RepoPath == e.RepoPath && entries[i-1].Key == e.Key {
			return nil, errors.Errorf("%w: %s#%s is listed twice", ErrLadoSetupRepoSplitInvalid, e.RepoPath, e.Key)
		}
		if err := e.validate(); err != nil {
			return nil, err
		}
	}
	return ladoCanonicalJSON(struct {
		Format     string                        `json:"format"`
		Project    ProjectID                     `json:"project"`
		OS         string                        `json:"os"`
		BaseCommit string                        `json:"baseCommit"`
		Entries    []LadoSetupRepoSplitPlanEntry `json:"entries"`
	}{LadoSetupRepoSplitPlanFormat, p.Project, p.OS, p.BaseCommit, entries})
}

// SHA256 returns the hex sha256 of the plan's canonical JSON.
func (p LadoSetupRepoSplitPlan) SHA256() (string, error) {
	data, err := p.CanonicalJSON()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func (e LadoSetupRepoSplitPlanEntry) validate() error {
	bad := func(format string, args ...any) error {
		return errors.Errorf("%w: plan entry %s#%s: "+format, append([]any{ErrLadoSetupRepoSplitInvalid, e.RepoPath, e.Key}, args...)...)
	}
	switch {
	case !ladoSetupValidPath(e.RepoPath):
		return bad("repository path is not a clean relative path with slashes")
	case e.Name == "" || e.Tool == "" || e.Kind == "":
		return bad("no tool, kind or name")
	case !ladoSetupValidSum(e.SHA256):
		return bad("sha256 is not 64 lowercase hex digits")
	case !e.Target.Valid():
		return bad("unknown target %q", e.Target)
	case e.Action != LadoSetupRepoSplitActionMove && e.Action != LadoSetupRepoSplitActionKeep:
		return bad("unknown action %q", e.Action)
	case (e.Target == LadoSetupRepoSplitTargetConnector) != (e.ConnectorKey != ""):
		return bad("a connector key goes with a connector target only")
	}
	movedInstructions := e.Action == LadoSetupRepoSplitActionMove && e.Target == LadoSetupRepoSplitTargetInstructions
	if movedInstructions != (e.InstructionTarget != "") || (movedInstructions && !e.InstructionTarget.Valid()) {
		return bad("an instruction target goes with a moved instruction file only, got %q", e.InstructionTarget)
	}
	return nil
}

// Repository split instruction blocks. A moved instruction file is one block
// of the project's instructions, between a begin and an end marker that name
// the split and the file:
//
//	<!-- lado:repo-split <split id> <repository path> begin -->
//	<the file's text>
//	<!-- lado:repo-split <split id> <repository path> end -->
//
// A block is appended after the text that is there, which stays byte for
// byte, with a blank line between, and a revert removes only the blocks.
const ladoRepoSplitMarker = "<!-- lado:repo-split "

// ErrLadoRepoSplitBlockInvalid means a split id or repository path cannot be
// written in a block marker: it is empty, or holds white space or "-->".
var ErrLadoRepoSplitBlockInvalid = errors.New("invalid repository split block marker")

// LadoRepoSplitInstructionBlockRef is one block found in a project's
// instructions. rules[Start:End] is the block, from its begin marker to the
// end of its end marker, without a line break after it. Text is the moved
// file's text without its last line break.
type LadoRepoSplitInstructionBlockRef struct {
	SplitID  LadoSetupRepoSplitID
	RepoPath string
	Text     string
	Start    int
	End      int
}

func ladoRepoSplitMarkerToken(s string) bool {
	return s != "" && !strings.Contains(s, "-->") && strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) < 0
}

func ladoRepoSplitMarkerLine(splitID LadoSetupRepoSplitID, repoPath, edge string) string {
	return ladoRepoSplitMarker + string(splitID) + " " + repoPath + " " + edge + " -->"
}

// LadoRepoSplitInstructionBlock returns the block of a moved instruction
// file: its begin marker, its text ending in a line break, and its end
// marker without one.
func LadoRepoSplitInstructionBlock(splitID LadoSetupRepoSplitID, repoPath, text string) (string, error) {
	if !ladoRepoSplitMarkerToken(string(splitID)) || !ladoRepoSplitMarkerToken(repoPath) {
		return "", errors.Errorf("%w: split %q, path %q", ErrLadoRepoSplitBlockInvalid, splitID, repoPath)
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return ladoRepoSplitMarkerLine(splitID, repoPath, "begin") + "\n" + text + ladoRepoSplitMarkerLine(splitID, repoPath, "end"), nil
}

// LadoRepoSplitInstructionBlocks finds every complete block in rules, in
// order. A begin marker without its end marker is not a block.
func LadoRepoSplitInstructionBlocks(rules string) []LadoRepoSplitInstructionBlockRef {
	type line struct {
		start, end int // end excludes the line break
		text       string
	}
	var lines []line
	for start := 0; start < len(rules); {
		end := strings.IndexByte(rules[start:], '\n')
		next := len(rules)
		if end < 0 {
			end = len(rules)
		} else {
			end += start
			next = end + 1
		}
		lines = append(lines, line{start, end, strings.TrimSuffix(rules[start:end], "\r")})
		start = next
	}
	var blocks []LadoRepoSplitInstructionBlockRef
	for i := 0; i < len(lines); i++ {
		id, path, ok := parseLadoRepoSplitMarker(lines[i].text, "begin")
		if !ok {
			continue
		}
		endLine := ladoRepoSplitMarkerLine(LadoSetupRepoSplitID(id), path, "end")
		for j := i + 1; j < len(lines); j++ {
			if lines[j].text != endLine {
				continue
			}
			text := ""
			if j > i+1 {
				text = strings.TrimSuffix(rules[lines[i+1].start:lines[j].start], "\n")
				text = strings.TrimSuffix(text, "\r")
			}
			blocks = append(blocks, LadoRepoSplitInstructionBlockRef{
				SplitID: LadoSetupRepoSplitID(id), RepoPath: path, Text: text,
				Start: lines[i].start, End: lines[j].end,
			})
			i = j
			break
		}
	}
	return blocks
}

func parseLadoRepoSplitMarker(line, edge string) (string, string, bool) {
	rest, ok := strings.CutPrefix(line, ladoRepoSplitMarker)
	if !ok {
		return "", "", false
	}
	rest, ok = strings.CutSuffix(rest, " "+edge+" -->")
	if !ok {
		return "", "", false
	}
	id, path, ok := strings.Cut(rest, " ")
	if !ok || !ladoRepoSplitMarkerToken(id) || !ladoRepoSplitMarkerToken(path) {
		return "", "", false
	}
	return id, path, true
}

// LadoRepoSplitHasInstructionBlock reports whether rules hold the block of
// the split's file.
func LadoRepoSplitHasInstructionBlock(rules string, splitID LadoSetupRepoSplitID, repoPath string) bool {
	for _, b := range LadoRepoSplitInstructionBlocks(rules) {
		if b.SplitID == splitID && b.RepoPath == repoPath {
			return true
		}
	}
	return false
}

// LadoRepoSplitAppendInstructionBlock appends the block of the split's file
// to rules, after a blank line when rules are not empty. Rules that hold the
// block already are returned as they are, with false; the text that is there
// is never changed.
func LadoRepoSplitAppendInstructionBlock(rules string, splitID LadoSetupRepoSplitID, repoPath, text string) (string, bool, error) {
	block, err := LadoRepoSplitInstructionBlock(splitID, repoPath, text)
	if err != nil {
		return "", false, err
	}
	if LadoRepoSplitHasInstructionBlock(rules, splitID, repoPath) {
		return rules, false, nil
	}
	if rules == "" {
		return block, true, nil
	}
	return rules + "\n\n" + block, true, nil
}

// LadoRepoSplitRemoveInstructionBlocks removes every block of the split from
// rules with the blank line LadoRepoSplitAppendInstructionBlock put before
// it, and returns the rules and how many blocks it removed. Removing what
// was appended gives the rules back byte for byte.
func LadoRepoSplitRemoveInstructionBlocks(rules string, splitID LadoSetupRepoSplitID) (string, int) {
	blocks := LadoRepoSplitInstructionBlocks(rules)
	removed := 0
	for i := len(blocks) - 1; i >= 0; i-- {
		b := blocks[i]
		if b.SplitID != splitID {
			continue
		}
		start, end := b.Start, b.End
		switch {
		case start >= 2 && rules[start-2:start] == "\n\n":
			start -= 2
		case start == 0 && strings.HasPrefix(rules[end:], "\n\n"):
			end += 2
		}
		rules = rules[:start] + rules[end:]
		removed++
	}
	return rules, removed
}

// Audit actions of repository splits, with the subject kind
// LadoAuditSubjectSetupRepoSplit and the split id as subject.
const (
	LadoAuditSubjectSetupRepoSplit = "setup_repo_split"

	LadoAuditSetupRepoSplitApproved        = "setup.repo_split_approved"
	LadoAuditSetupRepoSplitActivated       = "setup.repo_split_activated"
	LadoAuditSetupRepoSplitAbandoned       = "setup.repo_split_abandoned"
	LadoAuditSetupRepoSplitEntrySkipped    = "setup.repo_split_entry_skipped"
	LadoAuditSetupRepoSplitRevertRequested = "setup.repo_split_revert_requested"
	LadoAuditSetupRepoSplitRevertCancelled = "setup.repo_split_revert_cancelled"
	LadoAuditSetupRepoSplitReverted        = "setup.repo_split_reverted"
)
