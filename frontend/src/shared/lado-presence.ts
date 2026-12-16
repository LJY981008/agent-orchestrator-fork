// LADO human-presence approvals shared by Electron main, preload and the
// renderer (docs/LJY-PRD/adr/0002-human-presence-approval-channel.md). The
// renderer names the plan revision, the rule and mode or protected paths, the
// project and its mode or check commands, the setup entries to adopt, the
// adoption to restore, the setup change, the run whose integration to
// approve, the Claude in Chrome setting, or a repository's production
// database change settings and a pull request's SQL to apply (#97), or an
// automation's extra allowances (#135) or raising its access to worker
// (#164), or an approval bundle's items and released waits (#141), or a
// project's repository harness entries to move to LADO and a split to put
// back (#119), and nothing else.
// Main reads the subject from the daemon, asks the human in a native dialog,
// and signs the request itself, so the renderer never holds the key.
import type { components } from "../api/schema";

export const LADO_PRESENCE_APPROVE_PLAN_CHANNEL = "lado:presence:approvePlan";
export const LADO_PRESENCE_CHANGE_RULE_CHANNEL = "lado:presence:changeRule";
export const LADO_PRESENCE_SET_LADO_MODE_CHANNEL = "lado:presence:setLadoMode";
export const LADO_PRESENCE_ADOPT_SETUP_CHANNEL = "lado:presence:adoptSetup";
export const LADO_PRESENCE_RESTORE_SETUP_CHANNEL = "lado:presence:restoreSetup";
export const LADO_PRESENCE_CHANGE_SETUP_CHANNEL = "lado:presence:changeSetup";
export const LADO_PRESENCE_APPROVE_INTEGRATION_CHANNEL = "lado:presence:approveIntegration";
export const LADO_PRESENCE_CHANGE_PROJECT_CHECKS_CHANNEL = "lado:presence:changeProjectChecks";
export const LADO_PRESENCE_CHANGE_CLAUDE_CHROME_CHANNEL = "lado:presence:changeClaudeChrome";
export const LADO_PRESENCE_CHANGE_DB_CHANGES_CHANNEL = "lado:presence:changeDbChanges";
export const LADO_PRESENCE_APPLY_DB_CHANGES_CHANNEL = "lado:presence:applyDbChanges";
export const LADO_PRESENCE_CHANGE_AUTOMATION_ALLOWANCES_CHANNEL = "lado:presence:changeAutomationAllowances";
export const LADO_PRESENCE_CHANGE_AUTOMATION_ACCESS_CHANNEL = "lado:presence:changeAutomationAccess";
export const LADO_PRESENCE_APPROVE_BUNDLE_CHANNEL = "lado:presence:approveBundle";
export const LADO_PRESENCE_SPLIT_REPO_SETUP_CHANNEL = "lado:presence:splitRepoSetup";
export const LADO_PRESENCE_REVERT_REPO_SPLIT_CHANNEL = "lado:presence:revertRepoSplit";

/**
 * acceptIssueChanges asks main to approve while accepting the issue's changes
 * since the plan (#134). Main reads the issue's current snapshot hash from the
 * daemon itself and signs that one. expectedIssueSnapshotSha256 is the hash of
 * the issue the developer saw in the task view: main never signs it, and
 * refuses with LADO_ISSUE_CHANGED_AGAIN when the issue no longer reads so, so a
 * change that arrived after the developer looked is never accepted unseen.
 */
export type LadoPresenceApproveRequest = {
	revisionId: string;
	acceptIssueChanges?: boolean;
	expectedIssueSnapshotSha256?: string;
};

export type LadoPresenceApproval = components["schemas"]["LadoPlanApprovalResponse"];

/** code and details come from the daemon's error envelope when it answered with one. */
export type LadoPresenceFailure = { status: "error"; code?: string; message: string; details?: Record<string, unknown> };

export type LadoPresenceApproveResult =
	| { status: "approved"; approval: LadoPresenceApproval }
	| { status: "cancelled" }
	| LadoPresenceFailure;

export type LadoCeilingMode = components["schemas"]["LadoRuleCeiling"]["mode"];

/** The permission ceiling's modes, lowest first; "default" is never a ceiling. */
export const LADO_CEILING_MODES: readonly LadoCeilingMode[] = ["accept-edits", "auto", "bypass-permissions"];

/** The protected paths' globs, which only the paths.protected rule has. */
export type LadoPresenceRulePaths = components["schemas"]["LadoRulePaths"];

/**
 * Only the permission ceiling's mode and the protected paths need the human;
 * every other rule change does not.
 */
export type LadoPresenceRuleChangeRequest =
	| { ruleId: string; ceiling: { mode: LadoCeilingMode } }
	| { ruleId: string; paths: LadoPresenceRulePaths };

export type LadoPresenceRule = components["schemas"]["LadoRuleResponse"];

export type LadoPresenceRuleChangeResult =
	| { status: "changed"; rule: LadoPresenceRule }
	| { status: "cancelled" }
	| LadoPresenceFailure;

/**
 * Only turning LADO mode off needs the human: main refuses ladoMode true,
 * which the renderer sends to the daemon itself.
 */
export type LadoPresenceModeRequest = { projectId: string; ladoMode: boolean };

export type LadoPresenceProjectSettings = components["schemas"]["LadoProjectSettingsResponse"];

export type LadoPresenceModeResult =
	| { status: "changed"; settings: LadoPresenceProjectSettings }
	| { status: "cancelled" }
	| LadoPresenceFailure;

/** An inventory entry to adopt, and whether it moves or stays where it is. */
export type LadoPresenceSetupEntry = components["schemas"]["LadoSetupAdoptEntryRequest"];

/** Main previews the adoption of these entries itself and signs that plan. */
export type LadoPresenceAdoptSetupRequest = { entries: LadoPresenceSetupEntry[] };

export type LadoPresenceSetupAdoption = components["schemas"]["LadoSetupAdoptResponse"];

export type LadoPresenceAdoptSetupResult =
	| { status: "adopted"; adoption: LadoPresenceSetupAdoption }
	| { status: "cancelled" }
	| LadoPresenceFailure;

export type LadoPresenceRestoreSetupRequest = { adoptionId: string };

export type LadoPresenceSetupRestore = components["schemas"]["LadoSetupRestoreResponse"];

export type LadoPresenceRestoreSetupResult =
	| { status: "restored"; restore: LadoPresenceSetupRestore }
	| { status: "cancelled" }
	| LadoPresenceFailure;

/**
 * A setup change that can need the human: creating, editing or deleting an
 * item, setting where it applies, or keeping its drift. The body is the
 * route's request without dryRun, and empty for a delete; main checks the
 * route and the fields, previews the change itself and signs exactly this
 * request.
 */
export type LadoPresenceSetupChangeRequest = {
	method: "POST" | "PATCH" | "DELETE" | "PUT";
	path: string;
	body: Record<string, unknown>;
};

export type LadoPresenceSetupChange = components["schemas"]["LadoSetupChangeResponse"];

export type LadoPresenceSetupChangeResult =
	| { status: "changed"; change: LadoPresenceSetupChange }
	| { status: "cancelled" }
	| LadoPresenceFailure;

/**
 * The run whose pull request head to approve for integration. Main reads the
 * run, sends the dry run itself and signs what that dry run verified. A
 * workspace task with an open pull request in each of several repositories
 * (#64) approves them all at once: one dry run, one confirmation listing
 * each, one signed request naming each head in prs.
 */
export type LadoPresenceIntegrationRequest = { sessionId: string };

export type LadoPresenceIntegration = components["schemas"]["LadoIntegrationApproveResponse"];

export type LadoPresenceIntegrationResult =
	| { status: "approved"; integration: LadoPresenceIntegration }
	| { status: "cancelled" }
	| LadoPresenceFailure;

export type LadoPresenceCheckCommand = components["schemas"]["LadoCheckCommandBody"];

/**
 * The project's check commands as they should be, in order. The daemon runs
 * them outside any agent sandbox, so changing them needs the human; the time
 * limit does not.
 */
export type LadoPresenceChecksRequest = { projectId: string; commands: LadoPresenceCheckCommand[] };

export type LadoPresenceChecksResult = LadoPresenceModeResult;

/**
 * The Claude in Chrome setting as it should be (issue #40). Turning either
 * part on lets agents control the Chrome the developer is signed in to, so it
 * needs the human; turning parts off does not, and the renderer sends that to
 * the daemon itself.
 */
export type LadoPresenceClaudeChromeRequest = { chatSessions: boolean; ladoWorkers: boolean };

export type LadoPresenceClaudeChromeSettings = components["schemas"]["LadoClaudeChromeSettingsResponse"];

export type LadoPresenceClaudeChromeResult =
	| { status: "changed"; settings: LadoPresenceClaudeChromeSettings }
	| { status: "cancelled" }
	| LadoPresenceFailure;

/**
 * One repository's production database change settings as they should be
 * (#97, docs/LJY-PRD/adr/0013-db-changes-with-integration-approval.md): the
 * command runs outside any agent sandbox with the secrets against the
 * production database, so every change needs the human. Main reads the
 * settings from the daemon, names only what changes, never shows a secret's
 * value, and signs the change against the settings it read. secrets.set holds
 * new values by name and secrets.remove the names whose stored values go.
 */
export type LadoPresenceDbChangesRequest = {
	projectId: string;
	repo: string;
	enabled: boolean;
	paths: string[];
	command: string;
	timeoutMinutes: number;
	secretNames: string[];
	secrets?: { set?: Record<string, string>; remove?: string[] };
};

export type LadoPresenceDbChangeSettings = components["schemas"]["LadoDBChangeSettingsResponse"];

export type LadoPresenceDbChangesResult =
	| { status: "changed"; settings: LadoPresenceDbChangeSettings }
	| { status: "cancelled" }
	| LadoPresenceFailure;

export type LadoPresenceDbChangePhase = components["schemas"]["LadoDBChangeFileRefBody"]["phase"];

/**
 * A pull request's SQL of one phase to apply by hand: a retry after a failed
 * or held pre-merge run, the pre-merge SQL of a pull request merged outside
 * LADO, or the after-deploy SQL. Main reads the run's database changes from
 * the daemon, names the head and each file with whether it runs, and signs
 * the files it read.
 */
export type LadoPresenceApplyDbChangesRequest = { sessionId: string; prUrl: string; phase: LadoPresenceDbChangePhase };

export type LadoPresenceDbChangeRun = components["schemas"]["LadoDBChangeRunResponse"];

export type LadoPresenceApplyDbChangesResult =
	| { status: "queued"; run: LadoPresenceDbChangeRun }
	| { status: "cancelled" }
	| LadoPresenceFailure;

/** The kinds of an automation's extra allowance (#135): a command's words, an HTTP GET URL prefix, or one Claude tool. */
export const LADO_AUTOMATION_ALLOWANCE_KINDS = ["command", "http_get", "tool"] as const;

export type LadoPresenceAutomationAllowanceKind = (typeof LADO_AUTOMATION_ALLOWANCE_KINDS)[number];

/** One extra allowance of a LADO mode project's read-only automation. */
export type LadoPresenceAutomationAllowance = { kind: LadoPresenceAutomationAllowanceKind; value: string };

/**
 * An automation's extra allowances as they should be, in order (#135). Its
 * read-only sessions run these without the fixed whitelist, so every change
 * needs the human. Main reads the list from the daemon, names what is added
 * and removed, and signs the list against the one it read.
 */
export type LadoPresenceAutomationAllowancesRequest = {
	automationId: string;
	allowances: LadoPresenceAutomationAllowance[];
};

/**
 * The daemon's view of an automation's LADO access, from
 * GET /api/v1/lado/automations/{automationId}/access.
 */
export type LadoPresenceAutomationAccess = {
	automationId: string;
	name: string;
	projectId: string;
	ladoMode: boolean;
	access: "read_only" | "worker" | "writes";
	allowances: LadoPresenceAutomationAllowance[];
	allowancesSha256: string;
};

export type LadoPresenceAutomationAllowancesResult =
	| { status: "changed"; view: LadoPresenceAutomationAccess }
	| { status: "cancelled" }
	| LadoPresenceFailure;

/**
 * Raising an automation's access to worker (#164). Its LADO mode sessions
 * then run up to the project's permission ceiling without an allowance list,
 * so only the human may raise it; lowering the access needs no proof and
 * goes through the plain API. Main reads the automation from the daemon,
 * warns what the sessions may and may not do, and signs the change.
 */
export type LadoPresenceAutomationAccessRequest = { automationId: string; access: "worker" };

export type LadoPresenceAutomationAccessResult =
	| { status: "changed"; view: LadoPresenceAutomationAccess }
	| { status: "cancelled" }
	| LadoPresenceFailure;

/**
 * Approving an approval bundle an orchestrator proposed (#141). The renderer
 * names the bundle, the items the developer keeps with the stage chosen for
 * each, and the waits the developer releases; nothing else crosses. Main
 * checks the choice is a subset of the bundle as the daemon reads it, reads
 * each item's plan and rules hashes from the daemon itself, shows each item's
 * waits, and signs one approval of all of them.
 */
export type LadoPresenceBundleItemChoice = { revisionId: string; stage: number };

export type LadoPresenceApproveBundleRequest = {
	bundleId: string;
	items: LadoPresenceBundleItemChoice[];
	dropWaits: string[];
};

export type LadoPresenceBundleApproval = components["schemas"]["LadoApprovalBundleApproveResponse"];

export type LadoPresenceApproveBundleResult =
	| { status: "approved"; approval: LadoPresenceBundleApproval }
	| { status: "cancelled" }
	| LadoPresenceFailure;

/** An item of a bundle as the waits rule reads it. */
export type LadoBundleWaitItem = { taskId: string; revisionId: string; stage: number; position: number };

/**
 * The tasks each approved item waits for, the daemon's rule
 * (domain.LadoApprovalBundleWaits): the after tasks, then the tasks of every
 * item of the whole bundle at an earlier stage, left out or not, ordered by
 * stage and position, without the item's own task, the released waits and
 * repeats. A chosen stage moves an approved item; an item left out keeps the
 * bundle's stage. Main shows these in the confirmation and the card on each
 * item.
 */
export function ladoBundleWaits(
	items: readonly LadoBundleWaitItem[],
	after: readonly string[],
	approve: readonly LadoPresenceBundleItemChoice[],
	dropWaits: readonly string[],
): string[][] {
	const chosen = new Map(approve.map((choice) => [choice.revisionId, choice.stage]));
	const all = items
		.map((item) => ({ taskId: item.taskId, stage: chosen.get(item.revisionId) ?? item.stage, position: item.position }))
		.sort((a, b) => a.stage - b.stage || a.position - b.position);
	const taskOf = new Map(items.map((item) => [item.revisionId, item.taskId]));
	return approve.map((choice) => {
		const self = taskOf.get(choice.revisionId);
		if (self === undefined) return [];
		const waits: string[] = [];
		const add = (task: string) => {
			if (task === "" || task === self || dropWaits.includes(task) || waits.includes(task)) return;
			waits.push(task);
		};
		for (const task of after) add(task);
		for (const other of all) if (other.stage < choice.stage) add(other.taskId);
		return waits;
	});
}

/** Where a moved instructions file goes in the project's instructions (#119). */
export const LADO_REPO_SPLIT_INSTRUCTION_TARGETS = ["worker", "orchestrator", "both"] as const;

export type LadoRepoSplitInstructionTarget = (typeof LADO_REPO_SPLIT_INSTRUCTION_TARGETS)[number];

/**
 * One repository harness entry and whether it moves to LADO or stays in the
 * repository (#119). instructionTarget names where a moved root CLAUDE.md or
 * AGENTS.md goes; the daemon takes both when it is left out.
 */
export type LadoPresenceRepoSplitEntry = {
	tool: "claude-code" | "codex";
	kind: string;
	name: string;
	action: "move" | "keep";
	instructionTarget?: LadoRepoSplitInstructionTarget;
};

/**
 * Splitting a project's repository harness (#119): the renderer names the
 * project and the entries with their actions; nothing else crosses. Main
 * previews the split itself (POST …/setup/repo-splits with dryRun), does not
 * ask about one the daemon would refuse, names what moves where, and signs
 * the plan hash it previewed (presence action setup.repo_split).
 */
export type LadoPresenceSplitRepoSetupRequest = { projectId: string; entries: LadoPresenceRepoSplitEntry[] };

/** One entry of a split as the daemon records it (RepoSplitView.entries). */
export type LadoPresenceRepoSplitViewEntry = {
	position: number;
	target: "item" | "instructions" | "connector";
	entryState: string;
	skipReason?: string;
	tool: string;
	kind: string;
	name: string;
	repoPath: string;
	key: string;
	sha256: string;
	instructionTarget?: string;
	connectorKey?: string;
	itemId?: string;
	connectorId?: string;
	content?: string;
	truncated?: boolean;
};

/** A split as the daemon shows it (GET /lado/setup/repo-splits/{splitId}). */
export type LadoPresenceRepoSplit = {
	id: string;
	projectId: string;
	state: string;
	abandonReason?: string;
	createdAt: string;
	activatedAt?: string;
	endedAt?: string;
	taskId?: string;
	taskState?: string;
	issueUrl?: string;
	revertTaskId?: string;
	revertTaskState?: string;
	revertIssueUrl?: string;
	error?: string;
	instructionsMissing?: boolean;
	entries: LadoPresenceRepoSplitViewEntry[];
	stillInRepo?: string[];
};

export type LadoPresenceSplitRepoSetupResult =
	| { status: "split"; split: LadoPresenceRepoSplit }
	| { status: "cancelled" }
	| LadoPresenceFailure;

/**
 * Putting a split back in the repository (#119): the split id is all the
 * renderer gives. Main sends the revert's dry run, refuses one whose changed
 * content looks like a secret, names how many entries changed in LADO since
 * the move, and signs the split (presence action setup.repo_split_revert).
 */
export type LadoPresenceRevertRepoSplitRequest = { splitId: string };

export type LadoPresenceRevertRepoSplitResult =
	| { status: "reverting"; split: LadoPresenceRepoSplit }
	| { status: "cancelled" }
	| LadoPresenceFailure;
