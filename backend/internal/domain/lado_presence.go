package domain

import (
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// LadoPresenceProof is a human-presence proof as LADO records it once used
// (docs/LJY-PRD/adr/0002-human-presence-approval-channel.md). Each nonce is
// stored once, so a proof cannot be replayed, also not after a restart.
type LadoPresenceProof struct {
	Nonce string
	// Action and SubjectID say what the proof was used for, such as
	// LadoPresencePlanApprove and a revision id.
	Action    string
	SubjectID string
	// Dev marks an action taken without presence because the daemon runs with
	// AO_LADO_DEV_PRESENCE=1, for the renderer in a browser during
	// development.
	Dev       bool
	ExpiresAt time.Time
	UsedAt    time.Time
}

// Actions that need human presence. LadoPresenceRuleChange is a change to
// a protected rule's settings, such as the permission ceiling's mode or the
// protected paths. The setup actions sign an adoption plan's sha256
// (LadoPresenceSetupAdopt), an adoption id (LadoPresenceSetupRestore), and
// the sha256 of a setup change that can run code or widen access
// (LadoPresenceSetupChange, LadoSetupNeedsPresence).
// LadoPresenceIntegrationApprove approves the integration of one PR head,
// its subject "<session>@<head>", and LadoPresenceCheckCommands changes a
// project's check commands, which the daemon runs outside any agent
// sandbox. LadoPresenceClaudeChromeOn turns Claude in Chrome on for a group
// of sessions; its subject names the settings turned on.
// LadoPresenceDBChanges changes one repository's production database change
// settings or secrets, its subject "<project>:<repo>"
// (LadoDBChangeSettingsSubject), and LadoPresenceDBChangeApply applies a PR
// head's SQL files of one phase, or retries them, its subject
// "<session>@<head>:<phase>" (LadoDBChangeApplySubject, #97).
// LadoPresenceAutomationAllowances changes the extra commands and tools a
// read-only automation session of a project in LADO mode may use, its subject
// the automation id (#135). LadoPresenceAutomationAccess raises an
// automation's access to worker, its subject the automation id (#164).
// LadoPresenceBundleApprove approves the items the developer kept of an
// orchestrator's approval bundle, its subject the bundle id (#141).
// LadoPresenceSetupRepoSplit approves a repository harness split, its
// subject the split plan's sha256 (LadoSetupRepoSplitPlan.SHA256), and
// LadoPresenceSetupRepoSplitRevert asks for its revert, its subject the
// split id (#119).
// LadoPresenceCompletionAccept accepts the work of a session whose enforce
// completion checks did not pass, its subject the check id, and
// LadoPresenceCompletionSettings changes the completion settings (mode,
// parts, maximum checks), its subject LadoCompletionSettingsSubject of the
// new settings (#122). LadoPresenceRoutineSettings widens a project's
// routine auto-approval settings, turning it on or adding extra commands, its
// subject LadoRoutineSettingsSubject of the new settings (#196); narrowing
// needs none.
// LadoPresenceBrowserRoles changes which execution workers of a project may
// open the isolated browser, on or off, its subject the project id (#193).
// LadoPresenceConnectorAccess changes which sessions receive a connector and
// which Slack channels each project may read, its subject
// LadoConnectorAccessSubject of the new setting, and LadoPresenceSlackSend
// approves one Slack message draft, its subject "<draftId>:<sha256>" (#253).
// LadoPresenceSendPermit allows a blocked or declared message send or
// refund, its subject "<permitId>:<sha256>" (LadoSendPermitSubject, #282).
const (
	LadoPresencePlanApprove          = "plan.approve"
	LadoPresenceModeOff              = "project.lado_mode_off"
	LadoPresenceRuleChange           = "rule.protected_change"
	LadoPresenceSetupAdopt           = "setup.adopt"
	LadoPresenceSetupRestore         = "setup.restore"
	LadoPresenceSetupChange          = "setup.change"
	LadoPresenceIntegrationApprove   = "integration.approve"
	LadoPresenceCheckCommands        = "project.check_commands"
	LadoPresenceClaudeChromeOn       = "claude_chrome.on"
	LadoPresenceDBChanges            = "project.db_changes"
	LadoPresenceDBChangeApply        = "db_change.apply"
	LadoPresenceAutomationAllowances = "automation.allowances"
	LadoPresenceAutomationAccess     = "automation.access"
	LadoPresenceBundleApprove        = "plan.bundle_approve"
	LadoPresenceSetupRepoSplit       = "setup.repo_split"
	LadoPresenceSetupRepoSplitRevert = "setup.repo_split_revert"
	LadoPresenceCompletionAccept     = "completion.accept"
	LadoPresenceCompletionSettings   = "completion.settings"
	LadoPresenceRoutineSettings      = "project.routine_settings"
	LadoPresenceBrowserRoles         = "project.browser_roles"
	LadoPresenceConnectorAccess      = "connector.access"
	LadoPresenceSlackSend            = "slack.send"
	LadoPresenceSendPermit           = "send.permit"
)

// LadoConnectorAccessSubject is the subject of a LadoPresenceConnectorAccess
// proof: the connector and the sha256 of its new access setting (#253).
func LadoConnectorAccessSubject(connectorID, sha256 string) string {
	return "connector=" + connectorID + ";sha256=" + sha256
}

// LadoSlackSendSubject is the subject of a LadoPresenceSlackSend proof: the
// draft and the sha256 of the message it sends (#253).
func LadoSlackSendSubject(draftID, sha256 string) string {
	return draftID + ":" + sha256
}

// LadoSendPermitSubject is the subject of a LadoPresenceSendPermit proof:
// the permit and the sha256 of the items it allows (#282).
func LadoSendPermitSubject(permitID, sha256 string) string {
	return permitID + ":" + sha256
}

// ErrLadoPresenceReplayed means the proof's nonce was already used.
var ErrLadoPresenceReplayed = errors.New("the presence proof was already used")

// ErrLadoPlanSuperseded means a newer revision replaced the one being
// approved, or its bytes changed.
var ErrLadoPlanSuperseded = errors.New("the plan revision is no longer the task's latest")
