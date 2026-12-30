// LADO fork: plan approval, permission ceiling and protected path changes,
// turning LADO mode off, changing a project's check commands, adopting,
// restoring and changing local setup, approving a run's integration,
// turning Claude in Chrome on, and changing a repository's production
// database change settings or applying a pull request's SQL by hand (#97),
// or changing an automation's extra allowances (#135) or raising its access
// to worker (#164), or splitting a project's repository harness and putting
// it back (#119), or accepting a session's work without a passed
// completion check and changing the completion settings (#122), or letting a
// project's run workers run more routine commands without asking (#196),
// or changing which sessions get a connector and which Slack channels they
// may use, or sending one Slack message draft (#253), or allowing a send
// or refund the gate stopped (#282),
// through the human at the desktop app
// (docs/LJY-PRD/adr/0002-human-presence-approval-channel.md).
// Any local process can call the daemon's loopback API, so these must come
// from here. The renderer names a plan revision, the ceiling and a mode or the
// protected paths, a project, setup entries, an adoption, a setup change or a
// run; main reads the subject from the daemon itself, so the renderer cannot
// misstate it, shows a native confirmation naming it, and on confirm signs
// and sends the request.
// An approval also signs the hash of the rules that apply to the task right
// now. The key is derived in memory from the per-launch desktop token and
// never leaves main.
// backend/internal/service/ladopresence verifies the proof, and both sides
// test the same fixed vector.
import { createHash, createHmac, randomBytes as cryptoRandomBytes } from "node:crypto";
import type { BaseWindow, Dialog, IpcMain, IpcMainInvokeEvent, MessageBoxOptions, WebContents } from "electron";
import {
	LADO_AUTOMATION_ALLOWANCE_KINDS,
	LADO_COMPLETION_ESCALATIONS,
	LADO_COMPLETION_MAX_CHECKS_MAX,
	LADO_COMPLETION_MAX_CHECKS_MIN,
	LADO_COMPLETION_MODES,
	LADO_CEILING_MODES,
	LADO_PRESENCE_ACCEPT_COMPLETION_CHANNEL,
	LADO_PRESENCE_ADOPT_SETUP_CHANNEL,
	LADO_PRESENCE_APPLY_DB_CHANGES_CHANNEL,
	LADO_PRESENCE_APPROVE_BUNDLE_CHANNEL,
	LADO_PRESENCE_APPROVE_INTEGRATION_CHANNEL,
	LADO_PRESENCE_APPROVE_PLAN_CHANNEL,
	LADO_PRESENCE_APPROVE_SEND_PERMIT_CHANNEL,
	LADO_PRESENCE_APPROVE_SLACK_DRAFT_CHANNEL,
	LADO_PRESENCE_CHANGE_AUTOMATION_ACCESS_CHANNEL,
	LADO_PRESENCE_CHANGE_AUTOMATION_ALLOWANCES_CHANNEL,
	LADO_PRESENCE_CHANGE_BROWSER_ROLES_CHANNEL,
	LADO_PRESENCE_CHANGE_CLAUDE_CHROME_CHANNEL,
	LADO_PRESENCE_CHANGE_COMPLETION_SETTINGS_CHANNEL,
	LADO_PRESENCE_CHANGE_CONNECTOR_ACCESS_CHANNEL,
	LADO_PRESENCE_CHANGE_DB_CHANGES_CHANNEL,
	LADO_PRESENCE_CHANGE_PROJECT_CHECKS_CHANNEL,
	LADO_PRESENCE_CHANGE_ROUTINE_SETTINGS_CHANNEL,
	LADO_PRESENCE_CHANGE_RULE_CHANNEL,
	LADO_PRESENCE_CHANGE_SETUP_CHANNEL,
	LADO_PRESENCE_RESTORE_SETUP_CHANNEL,
	LADO_PRESENCE_REVERT_REPO_SPLIT_CHANNEL,
	LADO_PRESENCE_SET_LADO_MODE_CHANNEL,
	LADO_PRESENCE_SPLIT_REPO_SETUP_CHANNEL,
	LADO_REPO_SPLIT_INSTRUCTION_TARGETS,
	LADO_ROUTINE_MAX_EXTRA_COMMAND,
	LADO_ROUTINE_MAX_EXTRA_COMMANDS,
	LADO_RULE_OPERATIONS,
	ladoBundleWaits,
	type LadoCeilingMode,
	type LadoCompletionMode,
	type LadoPresenceAcceptCompletionResult,
	type LadoPresenceBrowserRoles,
	type LadoPresenceBrowserRolesResult,
	type LadoPresenceCompletionCheck,
	type LadoPresenceCompletionSettings,
	type LadoPresenceCompletionSettingsResult,
	type LadoPresenceAdoptSetupResult,
	type LadoPresenceApplyDbChangesResult,
	type LadoPresenceApproval,
	type LadoPresenceApproveBundleRequest,
	type LadoPresenceApproveBundleResult,
	type LadoPresenceApproveResult,
	type LadoPresenceAutomationAccess,
	type LadoPresenceAutomationAccessResult,
	type LadoPresenceAutomationAllowance,
	type LadoPresenceAutomationAllowanceKind,
	type LadoPresenceAutomationAllowancesResult,
	type LadoPresenceBundleApproval,
	type LadoPresenceBundleItemChoice,
	type LadoPresenceCheckCommand,
	type LadoPresenceChecksResult,
	type LadoPresenceClaudeChromeResult,
	type LadoPresenceClaudeChromeSettings,
	type LadoPresenceConnectorAccess,
	type LadoPresenceConnectorAccessResult,
	type LadoPresenceDbChangePhase,
	type LadoPresenceDbChangeRun,
	type LadoPresenceDbChangeSettings,
	type LadoPresenceDbChangesRequest,
	type LadoPresenceDbChangesResult,
	type LadoPresenceFailure,
	type LadoPresenceIntegration,
	type LadoPresenceIntegrationResult,
	type LadoPresenceModeResult,
	type LadoPresenceProjectSettings,
	type LadoPresenceRepoSplit,
	type LadoPresenceRepoSplitEntry,
	type LadoPresenceRestoreSetupResult,
	type LadoPresenceRevertRepoSplitResult,
	type LadoPresenceRoutineSettings,
	type LadoPresenceRoutineSettingsResult,
	type LadoPresenceRule,
	type LadoPresenceRuleChangeResult,
	type LadoPresenceSetupAdoption,
	type LadoPresenceSetupChange,
	type LadoPresenceSetupChangeResult,
	type LadoPresenceSetupEntry,
	type LadoPresenceSetupRestore,
	type LadoPresenceSendPermit,
	type LadoPresenceSendPermitResult,
	type LadoPresenceSlackDraft,
	type LadoPresenceSlackDraftResult,
	type LadoPresenceSplitRepoSetupResult,
	type LadoRepoSplitInstructionTarget,
	type LadoRuleOperation,
} from "../shared/lado-presence";
import type { components } from "../api/schema";
import type { AppLocale } from "../shared/ui-locale";
// Main's own catalog: the dialog's words never come from the renderer.
import { trayCatalogs, type TrayMessageKey } from "./tray-catalog.generated";

export const LADO_PRESENCE_HEADER = "X-LADO-Presence";

// Separates the presence key from the desktop token and starts every signed message.
const KEY_LABEL = "lado-presence-v1";
// The daemon accepts a proof that expires at most 120 s ahead.
const PROOF_LIFETIME_SECONDS = 60;
const REQUEST_TIMEOUT_MS = 10_000;
// An adoption's preview scans the tools' folders and every project, and the
// adoption and the restore copy and remove files: they get longer.
const SETUP_TIMEOUT_MS = 120_000;
// An integration's dry run and approval fetch the base branch (at most 30 s)
// and read the remote branch rules.
const INTEGRATION_TIMEOUT_MS = 60_000;
const REVISION_ID = /^[A-Za-z0-9_-]{1,128}$/;
// Setup items, adoptions and tasks have uuid-like ids, as plan revisions do.
const SETUP_ID = REVISION_ID;
// AO's project id alphabet (backend/internal/service/project), within a
// folder name's length; AO also refuses "..".
const PROJECT_ID = /^[A-Za-z0-9][A-Za-z0-9._-]{0,254}$/;
// AO's session ids take the project's prefix and the same alphabet.
const SESSION_ID = PROJECT_ID;
const SHA256_HEX = /^[0-9a-f]{64}$/;
// An approval bundle id (#141) and a task id, as the daemon writes them.
const BUNDLE_ID = /^lado-bundle-[A-Za-z0-9_-]{1,128}$/;
const TASK_ID = /^[A-Za-z0-9_-]{1,128}$/;
const MAX_BUNDLE_ITEMS = 20;
// The after tasks (at most 20) and the bundle's own tasks (at most 20).
const MAX_BUNDLE_WAITS = 40;
// The rules whose change needs the human (docs/LJY-PRD/HARNESS.md §14).
const CEILING_RULE_ID = "agent.permission.ceiling";
const PROTECTED_PATHS_RULE_ID = "paths.protected";
// A rule id as the daemon writes them: built-in dotted names and generated ids.
const RULE_ID = PROJECT_ID;
// The daemon's limits (backend/internal/domain): globs of the protected
// paths, and the check commands with their names and commands in characters.
const MAX_PROTECTED_PATHS = 50;
const MAX_CHECK_COMMANDS = 10;
const MAX_CHECK_NAME = 40;
const MAX_CHECK_COMMAND = 2000;
const CHECK_NAME = /^[A-Za-z0-9][A-Za-z0-9 ._-]*$/;
// Line breaks or direction overrides in an issue title or a project name
// could fake the dialog's other lines.
const UNSAFE_TEXT = /[\u0000-\u001f\u007f-\u009f\u061c\u200e\u200f\u2028\u2029\u202a-\u202e\u2066-\u2069]+/g;
// One such character, for refusing a value outright.
const UNSAFE_CHAR = new RegExp(UNSAFE_TEXT.source);
const SETUP_ADOPTIONS_PATH = "/api/v1/lado/setup/adoptions";
const SETUP_REPO_SPLITS_PATH = "/api/v1/lado/setup/repo-splits";
const CLAUDE_CHROME_PATH = "/api/v1/lado/claude-chrome";
const COMPLETION_SETTINGS_PATH = "/api/v1/lado/completion-settings";
// domain.LadoCompletionCheckID: no slash, so it is one path segment.
const COMPLETION_CHECK_ID = /^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/;
// The states an enforce check can be accepted from: the daemon refuses the others.
const COMPLETION_ACCEPTABLE_STATES: readonly unknown[] = ["incomplete", "escalated"];
// The missing conditions a confirmation names; the rest are counted.
const MAX_COMPLETION_MISSING_SHOWN = 10;
const MAX_COMPLETION_CONDITION_ID = 16;
const SETUP_ITEMS_PATH = "/api/v1/lado/setup/items";
const SETUP_BINDINGS_PATH = "/api/v1/lado/setup/bindings";
const SETUP_ITEM_PATH = /^\/api\/v1\/lado\/setup\/items\/([A-Za-z0-9_-]{1,128})$/;
const SETUP_DRIFT_PATH = /^\/api\/v1\/lado\/setup\/items\/([A-Za-z0-9_-]{1,128})\/drift$/;
// Far above the entries of a large setup; the daemon reads a 1 MiB request.
const MAX_SETUP_ENTRIES = 500;
const MAX_SETUP_NAME = 1024;
// The daemon reads a setup change of at most 8 MiB.
const MAX_SETUP_CHANGE_BYTES = 8 << 20;
// A command, or a setting left in place, that names a moved file adoption
// cannot rewrite: the daemon refuses the adoption, so main does not ask.
const SETUP_UNMOVABLE: Partial<Record<string, string>> = {
	LADO_SETUP_HOOK_PATH_MOVED:
		"A command names a file that would move, and LADO cannot rewrite it. Move the setting that holds it too, or keep the file in place.",
	LADO_SETUP_PATH_USED_IN_PLACE: "A setting left in place names a file that would move. Move that setting too, or keep the file in place.",
};
// The daemon answered, but not as main reads it; a request it sent can still
// have been made.
const ANSWER_UNREADABLE = "LADO_PRESENCE_ANSWER_UNREADABLE";
// How much of a change's content its confirmation quotes, in characters.
// A check command is not cut: the dialog shows all it runs.
const MAX_CONTENT_EXCERPT = 300;
// A check command is one line (S2 of #15): a control character, such as a
// line break or a tab, or a direction control would make the dialog show
// other text than the shell runs. The daemon refuses them as well.
const COMMAND_CONTROL = /[\u0000-\u001f\u007f-\u009f\u2028\u2029]/u;
const COMMAND_BIDI = /[\u061c\u200e\u200f\u202a-\u202e\u2066-\u2069]/u;
// How many paths, commits or entries an integration's confirmation names for
// each thing to confirm, and how much of each.
const MAX_EXAMPLES = 3;
const MAX_EXAMPLE_CHARS = 120;
// The daemon's limits of a repository's production database change settings
// (backend/internal/domain/lado_db_change.go, ladodbchange.SecretValueMax).
const MAX_DB_PATHS = 10;
const MAX_DB_COMMAND = 2000;
const MAX_DB_TIMEOUT_MINUTES = 120;
const DB_DEFAULT_TIMEOUT_MINUTES = 10;
const MAX_DB_SECRETS = 10;
const MAX_DB_SECRET_VALUE_BYTES = 8 << 10;
const MAX_DB_TEXT = 1024;
const DB_SECRET_NAME = /^[A-Z_][A-Z0-9_]{0,63}$/;
const DB_PHASES: readonly LadoPresenceDbChangePhase[] = ["pre_merge", "after_deploy"];
// A run the developer may start again: it waits for the button, failed, or
// its merge failed (domain.LadoDBChangeRunState.Retryable).
const DB_RETRYABLE_RUN_STATES: readonly unknown[] = ["awaiting_human", "failed", "merge_failed"];
// How many SQL files a confirmation names, how many of an integration's it
// quotes and how many of each one's first lines.
const MAX_DB_FILES_SHOWN = 20;
const MAX_DB_EXCERPT_FILES = 5;
const MAX_DB_EXCERPT_LINES = 3;
// A project's or task's binding: it follows the wider scope, or forces the item.
const SCOPED_BINDING_STATES: readonly unknown[] = ["inherit", "force_on", "force_off"];
// An automation's extra allowances (#135), as the daemon bounds them.
const MAX_AUTOMATION_ALLOWANCES = 20;
const MAX_AUTOMATION_ALLOWANCE_VALUE = 512;
const MAX_AUTOMATION_NAME = 120;
// How many connectors a repository split's confirmation names one by one;
// each is a server sessions start, so the dialog names each up to a .mcp.json
// far larger than any real one.
const MAX_SPLIT_CONNECTORS_SHOWN = 30;
// LADO fork (#253): a connector's uuid, or its key, which its routes also take.
const CONNECTOR_ID = /^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/;
// The daemon's bounds of a connector's allowed Slack channels
// (backend/internal/service/connectors/lado_access.go): a channel ID starts
// with C or G (a DM's D never passes), and a name is one short line.
const SLACK_CHANNEL_ID = /^[CG][A-Z0-9]{2,31}$/;
const MAX_ACCESS_PROJECTS = 100;
const MAX_CHANNELS_PER_PROJECT = 50;
const MAX_SLACK_CHANNEL_NAME = 80;
// How many channel changes a connector access confirmation names one by one.
const MAX_ACCESS_CHANGES_SHOWN = 30;
// A Slack draft id as the daemon makes them.
const SLACK_DRAFT_ID = /^draft_[0-9a-f]{24}$/;
// A Linux message box does not scroll: a draft longer than this many lines or
// characters shows its first part, its length and where the whole is.
const MAX_DRAFT_LINES_SHOWN = 20;
const MAX_DRAFT_CHARS_SHOWN = 1200;
const SLACK_DRAFT_STATES: readonly unknown[] = ["pending", "sending", "sent", "failed", "unknown", "declined", "expired"];
// A send permit id (#282): one path segment.
const SEND_PERMIT_ID = /^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/;
const SEND_PERMIT_STATUSES: readonly unknown[] = ["pending", "approved", "used", "declined"];
// Only a waiting permit or one the developer declined can be allowed.
const SEND_PERMIT_APPROVABLE: readonly unknown[] = ["pending", "declined"];
const SEND_ITEM_KINDS: readonly unknown[] = ["message", "refund"];
const SEND_ITEM_VIAS: readonly unknown[] = ["browser", "tool", "command"];
// A permit's items the dialog names one by one, and how much of each one's
// content it quotes when it names several.
const MAX_SEND_ITEMS_SHOWN = 5;
const MAX_SEND_ITEM_LINES_SHOWN = 6;
const MAX_SEND_ITEM_CHARS_SHOWN = 300;
// How many changed entries a revert's confirmation names one by one.
const MAX_REVERT_CHANGED_SHOWN = 10;
const SETUP_TOOLS = ["claude-code", "codex"] as const;
const SETUP_KINDS = [
	"instructions",
	"setting",
	"skill",
	"agent",
	"command",
	"output_style",
	"hook_script",
	"mcp_server",
] as const;

type Failure = LadoPresenceFailure;
// The dialogs' words, and the setup kinds and part review states as the renderer names them.
type PresenceMessageKey = Extract<
	TrayMessageKey,
	`lado.presence.${string}` | `lado.setup.kind.${string}` | `lado.protection.part.${string}` | `lado.partReview.state.${string}`
>;
type Translate = (key: PresenceMessageKey, vars?: Record<string, string | number>) => string;
type IssueChangesSubject = {
	sha256: string;
	titleChanged: boolean;
	bodyChanged: boolean;
	commentsAdded: number;
	commentsEdited: number;
	commentsRemoved: number;
};
type DaemonAnswer = { ok: true; body: unknown } | { ok: false; failure: Failure };
type PlanSubject = {
	taskId: string;
	title: string;
	issue: string;
	revision: number;
	sha256: string;
	valid: boolean;
	latest: boolean;
};
// What the task's rules give right now, from LadoEffectiveResponse.
type RulesSubject = { sha256: string; on: number; ceiling: LadoCeilingMode; blocking: number };
type BundleItem = {
	position: number;
	stage: number;
	taskId: string;
	revisionId: string;
	sha256: string;
	issue: string;
	risk: string;
	issueChanged: boolean;
};
type BundleTask = { taskId: string; issue: string };
type BundleSubject = { id: string; state: string; supersededCount: number; items: BundleItem[]; after: BundleTask[] };
// The permission ceiling as the daemon has it, from LadoRuleDetailResponse.
type CeilingSubject = { rule: LadoPresenceRule; version: number; mode: LadoCeilingMode | null };
type SetupTool = (typeof SETUP_TOOLS)[number];
type SetupKind = (typeof SETUP_KINDS)[number];
// What the adoption's preview moves and what holds it back, from
// LadoSetupAdoptionPreviewResponse.
type AdoptionSubject = {
	sha256: string;
	moved: Record<SetupTool, number>;
	kept: number;
	blocking: number;
	// The first command or setting that names a moved file adoption cannot
	// rewrite, with its details.
	unmovable: { code: string; details: Record<string, unknown> } | null;
	os: string;
	unverified: unknown[];
	sessions: unknown[];
	processes: unknown[];
};
// The adoption a restore puts back and what holds the restore back now, from
// LadoSetupAdoptionDetailResponse.
type RestoreSubject = {
	items: number;
	createdAt: string;
	restored: boolean;
	backupReadable: boolean;
	sessions: unknown[];
	processes: unknown[];
};
// A setup change main confirms: its route, the body it sends, and the item
// or binding it names.
type SetupChange = {
	op: "create" | "edit" | "delete" | "binding" | "drift_keep";
	method: "POST" | "PATCH" | "DELETE" | "PUT";
	path: string;
	body: Record<string, unknown>;
	// The item an edit, a delete, a binding or a drift keep changes.
	itemId?: string;
};
// What the change's preview names, from LadoSetupChangeResponse: the item,
// the daemon's own form of the content it sets as one line, and the blocking
// conflicts it adds.
// What a repository split's dry run moves where and what holds it back, from
// the dry run of POST /lado/projects/{projectId}/setup/repo-splits (#119).
type RepoSplitSubject = {
	sha256: string;
	os: string;
	osVerified: boolean;
	ladoMode: boolean;
	repositoryConnected: boolean;
	pending: boolean;
	items: number;
	kept: number;
	instructions: { repoPath: string; instructionTarget: LadoRepoSplitInstructionTarget }[];
	connectors: { name: string; key: string }[];
	deletePaths: number;
	editKeys: number;
	warnings: number;
	// The first entry the daemon says cannot move, with its details.
	notMovable: Record<string, unknown> | null;
};
// One entry a revert's dry run names, from the dry run of
// POST /lado/setup/repo-splits/{splitId}/revert.
type RevertEntry = {
	target: string;
	name: string;
	repoPath: string;
	key: string;
	originalSha256: string;
	currentSha256: string;
	changed: boolean;
	secretSuspected: boolean;
};
type ChangeSubject = {
	sha256: string;
	needsPresence: boolean;
	tool: SetupTool;
	kind: SetupKind;
	name: string;
	content: string;
	blocking: number;
};

// The protected paths as the daemon has them, from LadoRuleResponse.
type PathsSubject = { rule: LadoPresenceRule; version: number; globs: string[] };
// A rule's operation mode and what it observed while observing (#124).
type OperationSubject = { rule: LadoPresenceRule; version: number; mode: LadoRuleOperation; name: string; runs: number; heads: number };
// One open pull request an integration approval names, from
// LadoExecutionResponse: repo is its repository's folder under the
// workspace's, empty for a single-repository project, and approved says its
// current head has an approval that holds.
type IntegrationPR = { number: number; url: string; headSha: string; branch: string; repo: string; approved: boolean };
// The run an integration approval names: its task's title and its open pull
// requests in merge order, none when it has no open pull request.
type IntegrationRun = { title: string; prs: IntegrationPR[] };
type VerifyItem = { kind: string; outcome: string; code: string; details: Record<string, unknown> };
// One SQL file a head's db_changes item names, from its details.files.
type DbFileRef = { path: string; blobSha: string; phase: LadoPresenceDbChangePhase };
// The first lines of each SQL file an integration's confirmation quotes, by
// pull request and blob.
type DbExcerpts = Map<string, string[]>;

// LADO fork: the planned skills not read and not confirmed read across a
// run's sessions (#236), each once, cleaned to one line.
type SkillUseNames = { notRead: string[]; unconfirmed: string[] };
// One repository's production database change settings as the daemon has
// them, from LadoDBChangeRepoSettingsResponse.
type DbRepoSettings = {
	repo: string;
	name: string;
	enabled: boolean;
	paths: string[];
	command: string;
	timeoutMinutes: number;
	secretNames: string[];
	storedSecretNames: string[];
	sha256: string;
};
// A settings change as main checked it.
type DbSettingsChange = Omit<LadoPresenceDbChangesRequest, "projectId" | "secrets"> & {
	secrets: { set: Record<string, string>; remove: string[] };
};
// One file of a pull request's database changes, from LadoDBChangeFileResponse.
type DbFileView = DbFileRef & { status: string };
// One run of a pull request's database changes, from LadoDBChangeRunResponse.
type DbRunView = { headSha: string; kind: string; trigger: string; state: string };
// A pull request's database changes at its current head, from LadoDBChangePRResponse.
type DbPRView = { prUrl: string; headSha: string; repo: string; files: DbFileView[]; runs: DbRunView[] };
// What the integration's dry run verified and the approval signs, from
// LadoIntegrationApproveResponse; reasons are the codes that hold it back.
type VerifiedSubject = {
	prUrl: string;
	headSha: string;
	sha256: string;
	outcome: "pass" | "wait" | "fail" | "confirm";
	confirm: string[];
	reasons: string[];
	items: VerifyItem[];
};

const MODE_KEYS: Record<LadoCeilingMode, PresenceMessageKey> = {
	"accept-edits": "lado.presence.mode.acceptEdits",
	auto: "lado.presence.mode.auto",
	"bypass-permissions": "lado.presence.mode.bypassPermissions",
};

const OPERATION_KEYS: Record<LadoRuleOperation, PresenceMessageKey> = {
	observe: "lado.presence.operation.observe",
	enforce: "lado.presence.operation.enforce",
};

// Product names stay as they are in every language.
const COMPLETION_MODE_KEYS: Record<LadoCompletionMode, PresenceMessageKey> = {
	off: "lado.presence.completionSettings.modeOff",
	observe: "lado.presence.completionSettings.modeObserve",
	enforce: "lado.presence.completionSettings.modeEnforce",
};

const COMPLETION_ESCALATION_KEYS: Record<(typeof LADO_COMPLETION_ESCALATIONS)[number], PresenceMessageKey> = {
	same_reason: "lado.presence.completionAccept.sameReason",
	max_checks: "lado.presence.completionAccept.maxChecks",
	judge_failed: "lado.presence.completionAccept.judgeFailed",
};

const SETUP_TOOL_NAMES: Record<SetupTool, string> = { "claude-code": "Claude Code", codex: "Codex" };

const REPO_SPLIT_TARGET_KEYS: Record<LadoRepoSplitInstructionTarget, PresenceMessageKey> = {
	worker: "lado.presence.repoSplitTargetWorker",
	orchestrator: "lado.presence.repoSplitTargetOrchestrator",
	both: "lado.presence.repoSplitTargetBoth",
};

const ALLOWANCE_KIND_KEYS: Record<LadoPresenceAutomationAllowanceKind, PresenceMessageKey> = {
	command: "lado.presence.automationAllowances.kindCommand",
	http_get: "lado.presence.automationAllowances.kindHttpGet",
	tool: "lado.presence.automationAllowances.kindTool",
};

const SETUP_KIND_KEYS: Record<SetupKind, PresenceMessageKey> = {
	instructions: "lado.setup.kind.instructions",
	setting: "lado.setup.kind.setting",
	skill: "lado.setup.kind.skill",
	agent: "lado.setup.kind.agent",
	command: "lado.setup.kind.command",
	output_style: "lado.setup.kind.outputStyle",
	hook_script: "lado.setup.kind.hookScript",
	mcp_server: "lado.setup.kind.mcpServer",
};

export type LadoPresenceDeps = {
	ipcMain: Pick<IpcMain, "handle">;
	dialog: Pick<Dialog, "showMessageBox">;
	/** Node fetch in the app: the daemon refuses Electron net.fetch, which sends browser metadata without an Origin. */
	fetch: (url: string, init: RequestInit) => Promise<Response>;
	/** The per-launch desktop token the daemon received over stdin. */
	token: () => string;
	/** http://127.0.0.1:<port> while the daemon is ready, else null. */
	daemonBaseUrl: () => string | null;
	/** The window the confirmation attaches to, when there is one. */
	parentWindow: () => BaseWindow | null;
	/** The UI language, read for each confirmation. */
	locale: () => AppLocale | Promise<AppLocale>;
	/** Only the app's own shell may ask for an approval. */
	isTrustedSender: (sender: WebContents) => boolean;
	/** Milliseconds since the epoch. */
	now?: () => number;
	randomBytes?: (size: number) => Uint8Array;
};

/** key = HMAC-SHA256(desktop token, "lado-presence-v1"). */
export function ladoPresenceKey(token: string): Buffer {
	return createHmac("sha256", token).update(KEY_LABEL).digest();
}

/**
 * The X-LADO-Presence value for one request, v1.<nonce>.<expires>.<mac>,
 * where mac covers the method, the escaped path, the body's sha256, the
 * nonce and the expiry. body must be the exact bytes sent.
 */
export function signLadoPresence(
	key: Uint8Array,
	method: string,
	path: string,
	body: string | Uint8Array,
	nonce: string,
	expiresUnixSeconds: number,
): string {
	const expires = String(expiresUnixSeconds);
	const bodySha = createHash("sha256").update(body).digest("hex");
	const mac = createHmac("sha256", key)
		.update(`${KEY_LABEL}\n${method}\n${path}\n${bodySha}\n${nonce}\n${expires}`)
		.digest("base64url");
	return `v1.${nonce}.${expires}.${mac}`;
}

export function registerLadoPresenceIpc(deps: LadoPresenceDeps): void {
	const handle = (
		channel: string,
		run: (deps: LadoPresenceDeps, sender: WebContents, input: unknown) => Promise<unknown>,
		failed: string,
	) =>
		deps.ipcMain.handle(channel, async (event: IpcMainInvokeEvent, input: unknown) => {
			try {
				return await run(deps, event.sender, input);
			} catch (error) {
				// Nothing throws across IPC: the renderer always gets a result to show.
				return failure(undefined, error instanceof Error && error.message ? error.message : failed);
			}
		});
	handle(LADO_PRESENCE_APPROVE_PLAN_CHANNEL, approvePlan, "The approval failed.");
	handle(LADO_PRESENCE_CHANGE_RULE_CHANNEL, changeRule, "The rule change failed.");
	handle(LADO_PRESENCE_SET_LADO_MODE_CHANNEL, setLadoMode, "Turning LADO mode off failed.");
	handle(LADO_PRESENCE_ADOPT_SETUP_CHANNEL, adoptSetup, "The adoption failed.");
	handle(LADO_PRESENCE_RESTORE_SETUP_CHANNEL, restoreSetup, "The restore failed.");
	handle(LADO_PRESENCE_CHANGE_SETUP_CHANNEL, changeSetup, "The setup change failed.");
	handle(LADO_PRESENCE_APPROVE_INTEGRATION_CHANNEL, approveIntegration, "The integration approval failed.");
	handle(LADO_PRESENCE_CHANGE_PROJECT_CHECKS_CHANNEL, changeProjectChecks, "The check commands change failed.");
	handle(LADO_PRESENCE_CHANGE_BROWSER_ROLES_CHANNEL, changeBrowserRoles, "The worker browser change failed.");
	handle(LADO_PRESENCE_CHANGE_CLAUDE_CHROME_CHANNEL, changeClaudeChrome, "Turning on Claude in Chrome failed.");
	handle(LADO_PRESENCE_CHANGE_DB_CHANGES_CHANNEL, changeDbChanges, "The database change settings change failed.");
	handle(LADO_PRESENCE_APPLY_DB_CHANGES_CHANNEL, applyDbChanges, "Applying the database changes failed.");
	handle(LADO_PRESENCE_CHANGE_AUTOMATION_ALLOWANCES_CHANNEL, changeAutomationAllowances, "The automation's allowances change failed.");
	handle(LADO_PRESENCE_CHANGE_AUTOMATION_ACCESS_CHANNEL, changeAutomationAccess, "The automation's access change failed.");
	handle(LADO_PRESENCE_APPROVE_BUNDLE_CHANNEL, approveBundle, "The bundle approval failed.");
	handle(LADO_PRESENCE_SPLIT_REPO_SETUP_CHANNEL, splitRepoSetup, "The repository harness split failed.");
	handle(LADO_PRESENCE_REVERT_REPO_SPLIT_CHANNEL, revertRepoSplit, "Putting the harness back failed.");
	handle(LADO_PRESENCE_ACCEPT_COMPLETION_CHANNEL, acceptCompletion, "Accepting the work failed.");
	handle(LADO_PRESENCE_CHANGE_COMPLETION_SETTINGS_CHANNEL, changeCompletionSettings, "The completion settings change failed.");
	handle(LADO_PRESENCE_CHANGE_ROUTINE_SETTINGS_CHANNEL, changeRoutineSettings, "The automatic approval settings change failed.");
	handle(LADO_PRESENCE_CHANGE_CONNECTOR_ACCESS_CHANNEL, changeConnectorAccess, "The connector's access change failed.");
	handle(LADO_PRESENCE_APPROVE_SLACK_DRAFT_CHANNEL, approveSlackDraft, "Approving the Slack message failed.");
	handle(LADO_PRESENCE_APPROVE_SEND_PERMIT_CHANNEL, approveSendPermit, "Allowing the send failed.");
}

async function approvePlan(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceApproveResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can ask for an approval.");
	}
	// The revision id, whether to accept the issue's changes and the hash of
	// the issue the developer saw are all the renderer gives; anything else it
	// sends is ignored, and main signs no hash of the renderer's.
	const revisionId = record(input)?.revisionId;
	const acceptIssueChanges = record(input)?.acceptIssueChanges === true;
	const expectedIssueSha256 = record(input)?.expectedIssueSnapshotSha256;
	if (typeof revisionId !== "string" || !REVISION_ID.test(revisionId)) {
		return failure("LADO_PLAN_REVISION_ID_INVALID", "Invalid plan revision id.");
	}
	if (acceptIssueChanges && (typeof expectedIssueSha256 !== "string" || !SHA256_HEX.test(expectedIssueSha256))) {
		return failure("LADO_ISSUE_SNAPSHOT_SHA_INVALID", "Name the issue snapshot whose changes you reviewed.");
	}
	const planPath = `/api/v1/lado/plans/${encodeURIComponent(revisionId)}`;
	const read = await callDaemon(deps, planPath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const plan = planSubject(read.body, revisionId);
	if (!plan) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this plan could not be read.");
	// The daemon refuses these as well, in this order; asking the human first
	// would only waste a confirmation.
	if (!plan.latest) {
		return failure("LADO_PLAN_SUPERSEDED", "A newer version of this plan exists. Review the latest plan and approve that one.");
	}
	if (!plan.valid) {
		return failure("LADO_PLAN_INVALID", "This plan has problems and cannot be approved. Ask for changes first.");
	}
	// The approval binds the rules as they apply to the task now; the daemon
	// refuses it when they changed before it arrives.
	const effectivePath = `/api/v1/lado/effective?taskId=${encodeURIComponent(plan.taskId)}`;
	const effective = await callDaemon(deps, effectivePath, { method: "GET", headers: { accept: "application/json" } });
	if (!effective.ok) return effective.failure;
	const rules = rulesSubject(effective.body, plan.taskId);
	if (!rules) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this task's rules could not be read.");
	// Accepting the issue's changes (#134) binds the issue as the daemon reads
	// it now, never a hash from the renderer. When nothing changed there is
	// nothing to accept, and the approval is an ordinary one. An issue that no
	// longer reads as the one the developer reviewed is refused before the
	// confirmation: its new changes were never shown, only counted.
	let issue: IssueChangesSubject | null = null;
	if (acceptIssueChanges) {
		const viewPath = `/api/v1/lado/tasks/${encodeURIComponent(plan.taskId)}`;
		const view = await callDaemon(deps, viewPath, { method: "GET", headers: { accept: "application/json" } });
		if (!view.ok) return view.failure;
		const read = issueChangesSubject(view.body, plan.taskId);
		if (read === "unreadable") return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this task could not be read.");
		if (read === "no-snapshot") {
			return failure("LADO_ISSUE_READ_FAILED", "The issue could not be read, so its changes cannot be accepted. Try again later.");
		}
		if (read && read.sha256 !== expectedIssueSha256) {
			return failure(
				"LADO_ISSUE_CHANGED_AGAIN",
				"The issue changed again after you reviewed its changes. Open the task again and review what changed.",
			);
		}
		issue = read;
	}
	const t = await translator(deps);
	const detail = [
		t("lado.presence.approveDetail", {
			task: plan.title,
			issue: plan.issue,
			revision: plan.revision,
			sha: plan.sha256.slice(0, 12),
		}),
		...(issue ? [t("lado.presence.ignoreIssueChanges", { changes: issueChangeLines(t, issue), sha: issue.sha256.slice(0, 12) })] : []),
		[
			t("lado.presence.approveRules", { on: rules.on, ceiling: t(MODE_KEYS[rules.ceiling]), sha: rules.sha256.slice(0, 12) }),
			...(rules.blocking > 0 ? [t("lado.presence.approveRulesBlocking", { blocking: rules.blocking })] : []),
		].join("\n"),
	].join("\n\n");
	const approveLabel = issue ? t("lado.presence.approveIgnoring") : t("lado.presence.approve");
	if (!(await confirm(deps, t, t("lado.presence.approveTitle"), detail, approveLabel))) {
		return { status: "cancelled" };
	}

	const approvePath = `${planPath}/approve`;
	// The daemon checks the proof against exactly these bytes, so the accepted
	// issue hash is signed with the plan and rule hashes.
	const body = JSON.stringify({
		sha256: plan.sha256,
		policySha256: rules.sha256,
		...(issue ? { acceptIssueSnapshotSha256: issue.sha256 } : {}),
	});
	const sent = await callDaemon(deps, approvePath, signed(deps, "POST", approvePath, body));
	if (!sent.ok) return sent.failure;
	const approval = record(sent.body);
	if (!approval) return failure(ANSWER_UNREADABLE, "The approval was sent, but the AO daemon's answer could not be read.");
	return { status: "approved", approval: approval as LadoPresenceApproval };
}

async function changeRule(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceRuleChangeResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can change a rule.");
	}
	// The rule id and the mode or the globs are all the renderer gives;
	// anything else it sends is ignored.
	const request = record(input);
	const ruleId = request?.ruleId;
	// A rule's operation mode (#124) before the ceiling and the paths: an
	// operation never changes either of them.
	if (request?.operation !== undefined) return changeOperation(deps, ruleId, record(request.operation)?.mode);
	if (ruleId === PROTECTED_PATHS_RULE_ID) return changeProtectedPaths(deps, record(request?.paths)?.globs);
	const mode = record(request?.ceiling)?.mode;
	if (ruleId !== CEILING_RULE_ID) {
		return failure("LADO_RULE_CEILING_INVALID", "Only the permission ceiling's mode and the protected paths change here.");
	}
	if (!isCeilingMode(mode)) {
		return failure("LADO_RULE_CEILING_INVALID", "Choose accept-edits, auto or bypass-permissions as the permission ceiling.");
	}
	const rulePath = `/api/v1/lado/rules/${encodeURIComponent(ruleId)}`;
	const read = await callDaemon(deps, rulePath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const rule = record(record(read.body)?.rule);
	if (rule?.id !== CEILING_RULE_ID || rule.protected !== true) {
		return failure("LADO_RULE_CEILING_INVALID", "The AO daemon does not have this rule as the protected permission ceiling.");
	}
	const ceiling = ceilingSubject(rule);
	if (!ceiling) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this rule could not be read.");
	// Nothing would change, so there is nothing to confirm.
	if (ceiling.mode === mode) return { status: "changed", rule: ceiling.rule };
	const t = await translator(deps);
	const detail = t("lado.presence.ceilingChangeDetail", {
		// A ceiling without a valid mode blocks every task; setting one repairs it.
		from: ceiling.mode ? t(MODE_KEYS[ceiling.mode]) : "—",
		to: t(MODE_KEYS[mode]),
	});
	if (!(await confirm(deps, t, t("lado.presence.ruleChangeTitle"), detail, t("lado.presence.change")))) {
		return { status: "cancelled" };
	}

	// The daemon checks the proof against exactly these bytes.
	const body = JSON.stringify({ baseVersion: ceiling.version, ceiling: { mode } });
	const sent = await callDaemon(deps, rulePath, signed(deps, "PATCH", rulePath, body));
	if (!sent.ok) return sent.failure;
	const changed = record(record(sent.body)?.rule);
	if (!changed) return failure(ANSWER_UNREADABLE, "The change was sent, but the AO daemon's answer could not be read.");
	return { status: "changed", rule: changed as LadoPresenceRule };
}

// A rule's operation mode (#124): observe records what the rule would have
// blocked without blocking, enforce blocks. Either way changes what the rule
// lets through, so only the human may change it. Main reads the rule, checks
// that it has an operation mode (only unprotected validator, tool policy and
// workflow gate rules do), names the change with what the rule observed and
// that the tasks it applies to need a new approval, then signs exactly the
// base version and the mode.
async function changeOperation(deps: LadoPresenceDeps, ruleId: unknown, mode: unknown): Promise<LadoPresenceRuleChangeResult> {
	if (typeof ruleId !== "string" || !RULE_ID.test(ruleId)) {
		return failure("LADO_RULE_OPERATION_INVALID", "Name the rule whose operation mode to change.");
	}
	if (!isRuleOperation(mode)) return failure("LADO_RULE_OPERATION_INVALID", "Choose observe or enforce as the rule's operation mode.");
	const rulePath = `/api/v1/lado/rules/${encodeURIComponent(ruleId)}`;
	const read = await callDaemon(deps, rulePath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const rule = record(record(read.body)?.rule);
	if (!rule || rule.id !== ruleId) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this rule could not be read.");
	// A rule without an operation mode, or a protected one, always enforces.
	if (rule.protected === true || rule.operation === undefined) {
		return failure("LADO_RULE_OPERATION_INVALID", "This rule has no operation mode to change.");
	}
	const current = operationSubject(rule);
	if (!current) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this rule could not be read.");
	// Nothing would change, so there is nothing to confirm.
	if (current.mode === mode) return { status: "changed", rule: current.rule };
	const t = await translator(deps);
	const detail = [
		t("lado.presence.operationChangeDetail", {
			rule: excerpt(current.name, MAX_EXAMPLE_CHARS) || ruleId,
			from: t(OPERATION_KEYS[current.mode]),
			to: t(OPERATION_KEYS[mode]),
		}),
		t("lado.presence.operationObserved", { runs: current.runs, heads: current.heads }),
		t("lado.presence.operationReapprove"),
	].join("\n\n");
	if (!(await confirm(deps, t, t("lado.presence.ruleChangeTitle"), detail, t("lado.presence.change")))) {
		return { status: "cancelled" };
	}

	// The daemon checks the proof against exactly these bytes.
	const body = JSON.stringify({ baseVersion: current.version, operation: { mode } });
	const sent = await callDaemon(deps, rulePath, signed(deps, "PATCH", rulePath, body));
	if (!sent.ok) return sent.failure;
	const changed = record(record(sent.body)?.rule);
	if (!changed) return failure(ANSWER_UNREADABLE, "The change was sent, but the AO daemon's answer could not be read.");
	return { status: "changed", rule: changed as LadoPresenceRule };
}

// The protected paths keep workers away from CI, agent instructions and
// LADO's own files unless the approved plan names them, so only the human may
// change them. Main reads the rule, names the globs added and removed, then
// signs the change.
async function changeProtectedPaths(deps: LadoPresenceDeps, value: unknown): Promise<LadoPresenceRuleChangeResult> {
	const globs = protectedGlobs(value);
	if (!globs.ok) {
		return failure("LADO_PROTECTED_PATHS_INVALID", "Give 1 to 50 protected paths, each a relative path or pattern.", globs.details);
	}
	const rulePath = `/api/v1/lado/rules/${encodeURIComponent(PROTECTED_PATHS_RULE_ID)}`;
	const read = await callDaemon(deps, rulePath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const rule = record(record(read.body)?.rule);
	if (rule?.id !== PROTECTED_PATHS_RULE_ID || rule.protected !== true) {
		return failure("LADO_PROTECTED_PATHS_INVALID", "The AO daemon does not have this rule as the protected paths.", {
			rule: PROTECTED_PATHS_RULE_ID,
		});
	}
	const current = pathsSubject(rule);
	if (!current) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this rule could not be read.");
	// Nothing would change, so there is nothing to confirm.
	if (current.globs.join("\0") === globs.globs.join("\0")) return { status: "changed", rule: current.rule };
	const added = globs.globs.filter((glob) => !current.globs.includes(glob));
	const removed = current.globs.filter((glob) => !globs.globs.includes(glob));
	const t = await translator(deps);
	// One line per glob, each whole: a removal weakens the protection, so
	// none may hide behind a cut (review of #31).
	const detail = [
		[
			...added.map((glob) => t("lado.presence.paths.added", { globs: glob })),
			...removed.map((glob) => t("lado.presence.paths.removed", { globs: glob })),
		].join("\n"),
		t("lado.presence.paths.detail"),
	]
		.filter(Boolean)
		.join("\n\n");
	if (!(await confirm(deps, t, t("lado.presence.paths.title"), detail, t("lado.presence.change")))) {
		return { status: "cancelled" };
	}

	// The daemon checks the proof against exactly these bytes.
	const body = JSON.stringify({ baseVersion: current.version, paths: { globs: globs.globs } });
	const sent = await callDaemon(deps, rulePath, signed(deps, "PATCH", rulePath, body));
	if (!sent.ok) return sent.failure;
	const changed = record(record(sent.body)?.rule);
	if (!changed) return failure(ANSWER_UNREADABLE, "The change was sent, but the AO daemon's answer could not be read.");
	return { status: "changed", rule: changed as LadoPresenceRule };
}

// Turning LADO mode off lets the project's workers start without an approved
// plan, so only the human may do it. Turning it on needs no confirmation: the
// renderer sends that to the daemon itself, and this channel refuses it.
async function setLadoMode(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceModeResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can turn LADO mode off.");
	}
	// The project id and the mode are all the renderer gives; anything else it sends is ignored.
	const request = record(input);
	const projectId = request?.projectId;
	if (typeof projectId !== "string" || !PROJECT_ID.test(projectId) || projectId.includes("..")) {
		return failure("LADO_PROJECT_ID_INVALID", "Invalid project id.");
	}
	if (request?.ladoMode !== false) {
		return failure("LADO_MODE_CHANGE_INVALID", "Only turning LADO mode off is confirmed here. Turn it on from the app.");
	}
	const settingsPath = `/api/v1/lado/projects/${encodeURIComponent(projectId)}/settings`;
	const read = await callDaemon(deps, settingsPath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const settings = projectSettings(read.body, projectId);
	if (!settings) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this project's LADO settings could not be read.");
	// Nothing would change, so there is nothing to confirm.
	if (!settings.ladoMode) return { status: "changed", settings };
	const projectPath = `/api/v1/projects/${encodeURIComponent(projectId)}`;
	const project = await callDaemon(deps, projectPath, { method: "GET", headers: { accept: "application/json" } });
	if (!project.ok) return project.failure;
	const name = projectName(project.body, projectId);
	if (name === null) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this project could not be read.");
	const t = await translator(deps);
	const title = t("lado.presence.modeOffTitle", { project: name });
	if (!(await confirm(deps, t, title, t("lado.presence.modeOffDetail", { id: projectId }), t("lado.presence.turnOff")))) {
		return { status: "cancelled" };
	}

	// The daemon checks the proof against exactly these bytes.
	const body = JSON.stringify({ ladoMode: false });
	const sent = await callDaemon(deps, settingsPath, signed(deps, "PUT", settingsPath, body));
	if (!sent.ok) return sent.failure;
	const changed = projectSettings(sent.body, projectId);
	if (!changed) return failure(ANSWER_UNREADABLE, "LADO mode was turned off, but the AO daemon's answer could not be read.");
	return { status: "changed", settings: changed };
}

// Adoption backs up the developer's own setup, then removes it from the
// tools' folders, so only the human may start it. Main previews the entries
// itself, does not ask about an adoption the daemon would refuse, names what
// moves and what stays, then signs the plan it previewed.
async function adoptSetup(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceAdoptSetupResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can adopt local setup.");
	}
	// The entries are all the renderer gives; anything else it sends is ignored.
	const entries = setupEntries(record(input)?.entries);
	if (!entries) {
		return failure(
			"LADO_SETUP_ADOPTION_INVALID",
			`Choose 1 to ${MAX_SETUP_ENTRIES} entries to adopt, each with its tool, kind, name and action.`,
		);
	}
	const preview = await callDaemon(
		deps,
		SETUP_ADOPTIONS_PATH,
		jsonRequest("POST", JSON.stringify({ entries, dryRun: true })),
		SETUP_TIMEOUT_MS,
	);
	if (!preview.ok) return preview.failure;
	const plan = adoptionSubject(preview.body, entries);
	if (!plan) return failure(ANSWER_UNREADABLE, "The AO daemon's preview of this adoption could not be read.");
	// The daemon refuses these as well, in this order; asking the human first
	// would only waste a confirmation. Other blocking conflicts do not hold the
	// adoption back: the same setup left in place has them too, and once it is
	// adopted the app can turn it off or fix it.
	if (plan.moved["claude-code"] + plan.moved.codex === 0) {
		return failure("LADO_SETUP_ADOPTION_INVALID", "Choose at least one entry to move.");
	}
	if (plan.unmovable) {
		return failure(plan.unmovable.code, SETUP_UNMOVABLE[plan.unmovable.code] ?? "", plan.unmovable.details);
	}
	if (plan.unverified.length > 0) {
		return failure(
			"LADO_SETUP_OS_UNVERIFIED",
			"Adoption is not available on this OS yet: LADO has not checked that sessions get the adopted setup here.",
			{ os: plan.os, tools: plan.unverified },
		);
	}
	if (plan.sessions.length > 0 || plan.processes.length > 0) {
		return failure(
			"LADO_SETUP_TOOL_RUNNING",
			"Close the Claude Code and Codex sessions and programs listed, then adopt again.",
			{ sessions: plan.sessions, processes: plan.processes },
		);
	}
	const t = await translator(deps);
	const detail = [
		t("lado.presence.setupAdoptDetail", {
			claude: plan.moved["claude-code"],
			codex: plan.moved.codex,
			kept: plan.kept,
			sha: plan.sha256.slice(0, 12),
		}),
		...(plan.blocking > 0 ? [t("lado.presence.setupAdoptBlocking", { blocking: plan.blocking })] : []),
	].join("\n\n");
	if (!(await confirm(deps, t, t("lado.presence.setupAdoptTitle"), detail, t("lado.presence.setupAdopt")))) {
		return { status: "cancelled" };
	}

	// The daemon previews the same entries again and adopts them only when
	// they still hash to this plan; it checks the proof against these bytes.
	const body = JSON.stringify({ entries, planSha256: plan.sha256 });
	const sent = await callDaemon(deps, SETUP_ADOPTIONS_PATH, signed(deps, "POST", SETUP_ADOPTIONS_PATH, body), SETUP_TIMEOUT_MS);
	if (!sent.ok) return sent.failure;
	const adoption = record(sent.body);
	if (adoption?.applied !== true) return failure(ANSWER_UNREADABLE, "The adoption was sent, but the AO daemon's answer could not be read.");
	return { status: "adopted", adoption: adoption as LadoPresenceSetupAdoption };
}

// Restore writes the adoption's originals back into the tools' folders, so
// only the human may start it. Main reads the adoption, does not ask while
// the tools it puts back are running, and names when the adoption ran and
// how many items go back.
async function restoreSetup(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceRestoreSetupResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can restore local setup.");
	}
	// The adoption id is all the renderer gives; anything else it sends is ignored.
	const adoptionId = record(input)?.adoptionId;
	if (typeof adoptionId !== "string" || !SETUP_ID.test(adoptionId)) {
		return failure("LADO_SETUP_ADOPTION_ID_INVALID", "Invalid adoption id.");
	}
	const adoptionPath = `${SETUP_ADOPTIONS_PATH}/${encodeURIComponent(adoptionId)}`;
	const read = await callDaemon(deps, adoptionPath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const adoption = restoreSubject(read.body, adoptionId);
	if (!adoption) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this adoption could not be read.");
	// The daemon refuses these as well; asking the human first would only
	// waste a confirmation.
	if (adoption.restored) {
		return failure("LADO_SETUP_ALREADY_RESTORED", "This adoption was restored before.", { adoption: adoptionId });
	}
	if (!adoption.backupReadable) {
		return failure(
			"LADO_SETUP_RESTORE_FAILED",
			"LADO cannot read this adoption's backup as it was written, so it restores nothing.",
			{ adoption: adoptionId, stage: "manifest" },
		);
	}
	if (adoption.sessions.length > 0 || adoption.processes.length > 0) {
		return failure(
			"LADO_SETUP_TOOL_RUNNING",
			"Close the Claude Code and Codex sessions and programs listed, then restore again.",
			{ sessions: adoption.sessions, processes: adoption.processes },
		);
	}
	const locale = await deps.locale();
	const t = translate(locale);
	const detail = t("lado.presence.setupRestoreDetail", { when: formatTime(locale, adoption.createdAt), count: adoption.items });
	if (!(await confirm(deps, t, t("lado.presence.setupRestoreTitle"), detail, t("lado.presence.setupRestore")))) {
		return { status: "cancelled" };
	}

	// The daemon checks the proof against exactly these bytes: none.
	const restorePath = `${adoptionPath}/restore`;
	const sent = await callDaemon(deps, restorePath, signed(deps, "POST", restorePath, ""), SETUP_TIMEOUT_MS);
	if (!sent.ok) return sent.failure;
	const restore = record(sent.body);
	if (restore?.adoptionId !== adoptionId || restore.applied !== true) {
		return failure(ANSWER_UNREADABLE, "The restore was sent, but the AO daemon's answer could not be read.");
	}
	return { status: "restored", restore: restore as LadoPresenceSetupRestore };
}

// Every change to an item that can run commands or widen access (creating,
// editing or deleting it, setting where it applies, keeping its drift) needs
// the human. Main checks the route and the body, previews the change itself,
// names the item, what the change does, the content it sets and the blocking
// conflicts it adds, then signs exactly the request the renderer named, and
// only when its own preview says the change needs that.
async function changeSetup(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceSetupChangeResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can change local setup.");
	}
	// The route, the method and the body's fields are all the renderer gives.
	const change = setupChange(input);
	if (!change) {
		return failure(
			"LADO_SETUP_CHANGE_INVALID",
			"Only creating, editing or deleting a setup item, setting where it applies and keeping its drift are confirmed here.",
		);
	}
	// A delete sends no body, and the daemon checks the proof against none.
	const body = change.op === "delete" ? "" : JSON.stringify(change.body);
	if (new TextEncoder().encode(body).length > MAX_SETUP_CHANGE_BYTES) {
		return failure("LADO_SETUP_CONTENT_INVALID", "This content is too large for a setup item.", {
			reason: "too_large",
			limit: MAX_SETUP_CHANGE_BYTES,
		});
	}
	const preview =
		change.op === "delete"
			? await callDaemon(deps, `${change.path}?dryRun=true`, { method: "DELETE", headers: { accept: "application/json" } }, SETUP_TIMEOUT_MS)
			: await callDaemon(deps, change.path, jsonRequest(change.method, JSON.stringify({ ...change.body, dryRun: true })), SETUP_TIMEOUT_MS);
	if (!preview.ok) return preview.failure;
	const subject = changeSubject(preview.body, change);
	if (!subject) return failure(ANSWER_UNREADABLE, "The AO daemon's preview of this change could not be read.");
	let init = jsonRequest(change.method, body);
	// The daemon makes a change that needs no confirmation without one, as it
	// would from the renderer; main signs only what the human confirmed.
	if (subject.needsPresence) {
		// Inheriting names what the wider scope turns the item to.
		let inheritsOn = false;
		if (change.op === "binding" && change.body.state === "inherit") {
			const inherited = await inheritedState(deps, change);
			if (!inherited.ok) return inherited.failure;
			inheritsOn = inherited.on;
		}
		const t = await translator(deps);
		const detail = [
			t("lado.presence.setupChangeDetail", {
				item: `${SETUP_TOOL_NAMES[subject.tool]} · ${t(SETUP_KIND_KEYS[subject.kind])} · ${subject.name}`,
				change: changeLine(t, change, inheritsOn),
				sha: subject.sha256.slice(0, 12),
			}),
			...(subject.content ? [t("lado.presence.setupChangeContent", { content: subject.content })] : []),
			...(subject.blocking > 0 ? [t("lado.presence.setupChangeBlocking", { blocking: subject.blocking })] : []),
		].join("\n\n");
		if (!(await confirm(deps, t, t("lado.presence.setupChangeTitle"), detail, t("lado.presence.change")))) {
			return { status: "cancelled" };
		}
		init = signed(deps, change.method, change.path, body);
	}

	const sent = await callDaemon(deps, change.path, init, SETUP_TIMEOUT_MS);
	if (!sent.ok) return sent.failure;
	const changed = record(sent.body);
	if (changed?.applied !== true) return failure(ANSWER_UNREADABLE, "The change was sent, but the AO daemon's answer could not be read.");
	return { status: "changed", change: changed as LadoPresenceSetupChange };
}

// Splitting a project's repository harness (#119) turns LADO project items,
// project instructions and project connectors on for the project's sessions
// once the cleanup pull request merges, so only the human may approve it.
// Main previews the split itself, does not ask about one the daemon would
// refuse, names what moves where and how much leaves the repository, then
// signs the plan it previewed.
async function splitRepoSetup(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceSplitRepoSetupResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can split a repository harness.");
	}
	// The project id and the entries are all the renderer gives; anything else it sends is ignored.
	const request = record(input);
	const projectId = request?.projectId;
	if (typeof projectId !== "string" || !PROJECT_ID.test(projectId) || projectId.includes("..")) {
		return failure("LADO_PROJECT_ID_INVALID", "Invalid project id.");
	}
	const entries = repoSplitEntries(request?.entries);
	if (!entries) {
		return failure(
			"LADO_SETUP_SPLIT_INVALID",
			`Choose 1 to ${MAX_SETUP_ENTRIES} entries, each with its tool, kind, name and action, and for instructions where they go.`,
		);
	}
	const splitsPath = `/api/v1/lado/projects/${encodeURIComponent(projectId)}/setup/repo-splits`;
	const preview = await callDaemon(deps, splitsPath, jsonRequest("POST", JSON.stringify({ entries, dryRun: true })), SETUP_TIMEOUT_MS);
	if (!preview.ok) return preview.failure;
	const plan = repoSplitSubject(preview.body);
	if (!plan) return failure(ANSWER_UNREADABLE, "The AO daemon's preview of this split could not be read.");
	// The daemon refuses these as well, before it reads a proof; asking the
	// human first would only waste a confirmation.
	if (!plan.ladoMode) return failure("LADO_MODE_OFF", "This project is not in LADO mode.");
	if (!plan.repositoryConnected) {
		return failure("LADO_REPOSITORY_NOT_CONNECTED", "Connect this project's repository to LADO first.");
	}
	if (!plan.osVerified) {
		return failure(
			"LADO_SETUP_OS_UNVERIFIED",
			"Moving a repository harness is not available on this OS yet: LADO has not checked that sessions get the managed setup here.",
			{ os: plan.os },
		);
	}
	if (plan.pending) {
		return failure(
			"LADO_SETUP_SPLIT_PENDING",
			"This project already has a split waiting for its pull request or being put back. Finish or discard it first.",
		);
	}
	if (plan.notMovable) {
		return failure("LADO_SETUP_SPLIT_NOT_MOVABLE", "An entry chosen to move cannot move to LADO.", plan.notMovable);
	}
	if (plan.items + plan.instructions.length + plan.connectors.length === 0) {
		return failure("LADO_SETUP_SPLIT_INVALID", "Choose at least one entry to move.");
	}
	const t = await translator(deps);
	const shown = plan.connectors.slice(0, MAX_SPLIT_CONNECTORS_SHOWN);
	const moves = [
		...plan.instructions.map((entry) =>
			t("lado.presence.repoSplitInstruction", {
				path: excerpt(entry.repoPath, MAX_EXAMPLE_CHARS),
				target: t(REPO_SPLIT_TARGET_KEYS[entry.instructionTarget]),
			}),
		),
		...shown.map((connector) =>
			t("lado.presence.repoSplitConnector", {
				name: excerpt(connector.name, MAX_EXAMPLE_CHARS),
				key: excerpt(connector.key, MAX_EXAMPLE_CHARS),
			}),
		),
		...(plan.connectors.length > shown.length
			? [t("lado.presence.repoSplitMoreConnectors", { count: plan.connectors.length - shown.length })]
			: []),
	];
	const detail = [
		t("lado.presence.repoSplitDetail", {
			project: projectId,
			items: plan.items,
			kept: plan.kept,
			deletePaths: plan.deletePaths,
			editKeys: plan.editKeys,
			sha: plan.sha256.slice(0, 12),
		}),
		...(moves.length > 0 ? [moves.join("\n")] : []),
		...(plan.warnings > 0 ? [t("lado.presence.repoSplitWarnings", { count: plan.warnings })] : []),
		t("lado.presence.repoSplitNote"),
	].join("\n\n");
	if (!(await confirm(deps, t, t("lado.presence.repoSplitTitle"), detail, t("lado.presence.repoSplitApprove")))) {
		return { status: "cancelled" };
	}

	// The daemon reads the repository again and records the split only when
	// the same entries still hash to this plan; it checks the proof against
	// these bytes.
	const body = JSON.stringify({ entries, planSha256: plan.sha256 });
	const sent = await callDaemon(deps, splitsPath, signed(deps, "POST", splitsPath, body), SETUP_TIMEOUT_MS);
	if (!sent.ok) return sent.failure;
	const split = repoSplitView(sent.body, projectId);
	if (!split) return failure(ANSWER_UNREADABLE, "The split was sent, but the AO daemon's answer could not be read.");
	return { status: "split", split };
}

// Putting a split back creates a task whose pull request writes the moved
// entries into the repository again, with what LADO changed since the move,
// and its completion takes the items, the instructions block and the
// connectors away. Main sends the revert's dry run itself, does not ask when
// a changed entry looks like it holds a secret the commit would publish,
// names how many entries changed since the move, then signs the split.
async function revertRepoSplit(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceRevertRepoSplitResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can put a harness back.");
	}
	// The split id is all the renderer gives; anything else it sends is ignored.
	const splitId = record(input)?.splitId;
	if (typeof splitId !== "string" || !SETUP_ID.test(splitId)) {
		return failure("LADO_SETUP_SPLIT_ID_INVALID", "Invalid split id.");
	}
	const revertPath = `${SETUP_REPO_SPLITS_PATH}/${encodeURIComponent(splitId)}/revert`;
	const preview = await callDaemon(deps, revertPath, jsonRequest("POST", JSON.stringify({ dryRun: true })), SETUP_TIMEOUT_MS);
	if (!preview.ok) return preview.failure;
	const entries = revertEntries(preview.body, splitId);
	if (!entries) return failure(ANSWER_UNREADABLE, "The AO daemon's preview of this revert could not be read.");
	// The changed content goes into the pull request's commit: the daemon
	// refuses one that looks like a secret, so main does not ask.
	const secrets = entries.filter((entry) => entry.secretSuspected);
	if (secrets.length > 0) {
		return failure(
			"LADO_SETUP_SPLIT_REVERT_SECRET",
			"A changed entry looks like it holds a secret, which the pull request would publish. Remove the value in LADO, then put the harness back again.",
			{ entries: secrets.map(({ target, name, repoPath, key }) => ({ target, name, repoPath, key })) },
		);
	}
	const changed = entries.filter((entry) => entry.changed);
	const shown = changed.slice(0, MAX_REVERT_CHANGED_SHOWN);
	const t = await translator(deps);
	const detail = [
		t("lado.presence.repoSplitRevertDetail", { count: entries.length, changed: changed.length, split: splitId }),
		...(shown.length > 0
			? [
					[
						...shown.map((entry) =>
							t("lado.presence.repoSplitRevertChanged", {
								// A setting or a server names its key in the file it came from.
								name: excerpt(entry.key ? `${entry.repoPath || entry.name} (${entry.key})` : entry.repoPath || entry.name, MAX_EXAMPLE_CHARS),
								from: entry.originalSha256.slice(0, 12),
								to: entry.currentSha256.slice(0, 12),
							}),
						),
						...(changed.length > shown.length
							? [t("lado.presence.repoSplitRevertMoreChanged", { count: changed.length - shown.length })]
							: []),
					].join("\n"),
				]
			: []),
		t("lado.presence.repoSplitRevertNote"),
	].join("\n\n");
	if (!(await confirm(deps, t, t("lado.presence.repoSplitRevertTitle"), detail, t("lado.presence.repoSplitRevert")))) {
		return { status: "cancelled" };
	}

	// The proof binds the split through its path; the daemon checks it
	// against exactly these bytes.
	const body = "{}";
	const sent = await callDaemon(deps, revertPath, signed(deps, "POST", revertPath, body), SETUP_TIMEOUT_MS);
	if (!sent.ok) return sent.failure;
	const split = repoSplitView(sent.body);
	if (!split || split.id !== splitId) {
		return failure(ANSWER_UNREADABLE, "The revert was sent, but the AO daemon's answer could not be read.");
	}
	return { status: "reverting", split };
}

// Approving a head's integration lets its pull request merge
// (docs/LJY-PRD/TDD.md §7.1), so only the human may do it. Main reads the run
// and sends the dry run itself, does not ask while LADO still verifies the
// head or a check failed, names the pull request, the head and what needs
// confirming, then signs exactly what the dry run verified.
async function approveIntegration(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceIntegrationResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can approve an integration.");
	}
	// The session id is all the renderer gives; anything else it sends is ignored.
	const sessionId = record(input)?.sessionId;
	if (typeof sessionId !== "string" || !SESSION_ID.test(sessionId) || sessionId.includes("..")) {
		return failure("LADO_SESSION_ID_INVALID", "Invalid session id.");
	}
	const executionPath = `/api/v1/lado/executions/${encodeURIComponent(sessionId)}`;
	const read = await callDaemon(deps, executionPath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const run = integrationRun(read.body, sessionId);
	if (!run) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this run could not be read.");
	// The daemon refuses these as well; asking the human first would only
	// waste a confirmation.
	if (run.prs.length === 0) return failure("LADO_EXECUTION_NO_PR", "This run has no open pull request to integrate.", { sessionId });
	const approvePath = `${executionPath}/integration-approve`;
	if (run.prs.length > 1) return approveIntegrations(deps, sessionId, run, approvePath);
	const pr = run.prs[0]!;
	if (!pr.headSha) {
		return failure("LADO_INTEGRATION_NOT_READY", "LADO has not verified this pull request's head yet.", { reasons: ["verifying"] });
	}
	if (pr.approved) {
		return failure("LADO_INTEGRATION_ALREADY_APPROVED", "The integration of this head is approved already.");
	}
	// The dry run reads the live head, the remote rules and the base branch
	// again and verifies the head as the approval would.
	const preview = await callDaemon(
		deps,
		approvePath,
		jsonRequest("POST", JSON.stringify({ prUrl: pr.url, headSha: pr.headSha, dryRun: true })),
		INTEGRATION_TIMEOUT_MS,
	);
	if (!preview.ok) return preview.failure;
	const verified = verifiedSubject(preview.body, pr);
	if (!verified) return failure(ANSWER_UNREADABLE, "The AO daemon's dry run of this approval could not be read.");
	if (verified.outcome === "wait" || verified.outcome === "fail") {
		return failure("LADO_INTEGRATION_NOT_READY", "LADO is still verifying this head, or a check on it failed.", {
			reasons: verified.reasons,
		});
	}
	const excerpts = await dbExcerpts(deps, sessionId, [verified]);
	const skills = await skillUse(deps, sessionId);
	const t = await translator(deps);
	const title = t("lado.presence.integration.title", { number: pr.number, branch: pr.branch || "—" });
	const detail = integrationDetail(t, run.title, skillUseLines(t, skills), verified, excerpts);
	if (!(await confirm(deps, t, title, detail, t("lado.presence.integration.approve")))) {
		return { status: "cancelled" };
	}

	// The daemon reads the head and verifies it again, and approves only when
	// the head, the verification's hash and what needs confirming still match
	// these bytes; it checks the proof against them.
	const body = JSON.stringify({
		prUrl: verified.prUrl,
		headSha: verified.headSha,
		verificationSha256: verified.sha256,
		acknowledge: verified.confirm,
	});
	const sent = await callDaemon(deps, approvePath, signed(deps, "POST", approvePath, body), INTEGRATION_TIMEOUT_MS);
	if (!sent.ok) return sent.failure;
	const integration = record(sent.body);
	if (!record(integration?.approval)) {
		return failure(ANSWER_UNREADABLE, "The approval was sent, but the AO daemon's answer could not be read.");
	}
	return { status: "approved", integration: integration as LadoPresenceIntegration };
}

// A task that opened a pull request in each of several repositories (#64) is
// approved as one: main sends one dry run naming every open pull request,
// lists them all in one confirmation, then signs one request naming each head
// with what its dry run verified. The daemon refuses the approval unless it
// names exactly the open pull requests it tracks.
async function approveIntegrations(
	deps: LadoPresenceDeps,
	sessionId: string,
	run: IntegrationRun,
	approvePath: string,
): Promise<LadoPresenceIntegrationResult> {
	if (run.prs.some((pr) => !pr.headSha)) {
		return failure("LADO_INTEGRATION_NOT_READY", "LADO has not verified the head of each pull request yet.", { reasons: ["verifying"] });
	}
	if (run.prs.every((pr) => pr.approved)) {
		return failure("LADO_INTEGRATION_ALREADY_APPROVED", "The integration of these heads is approved already.");
	}
	const preview = await callDaemon(
		deps,
		approvePath,
		jsonRequest("POST", JSON.stringify({ prs: run.prs.map((pr) => ({ prUrl: pr.url, headSha: pr.headSha })), dryRun: true })),
		INTEGRATION_TIMEOUT_MS,
	);
	if (!preview.ok) return preview.failure;
	const verified = verifiedSubjects(preview.body, run.prs);
	if (!verified) return failure(ANSWER_UNREADABLE, "The AO daemon's dry run of this approval could not be read.");
	const held = verified.filter((one) => one.outcome === "wait" || one.outcome === "fail");
	if (held.length > 0) {
		return failure("LADO_INTEGRATION_NOT_READY", "LADO is still verifying a head, or a check on one failed.", {
			reasons: [...new Set(held.flatMap((one) => one.reasons))],
		});
	}
	const excerpts = await dbExcerpts(deps, sessionId, verified);
	const skills = await skillUse(deps, sessionId);
	const t = await translator(deps);
	const title = t("lado.presence.integration.titleMany", { count: run.prs.length });
	const detail = integrationsDetail(t, run, skillUseLines(t, skills), verified, excerpts);
	if (!(await confirm(deps, t, title, detail, t("lado.presence.integration.approve")))) {
		return { status: "cancelled" };
	}

	// Each head with its record's hash and the codes confirmed, in merge
	// order, the heads approved already too: the daemon leaves those as they
	// are.
	const body = JSON.stringify({
		prs: verified.map((one) => ({
			prUrl: one.prUrl,
			headSha: one.headSha,
			verificationSha256: one.sha256,
			acknowledge: one.confirm,
		})),
	});
	const sent = await callDaemon(deps, approvePath, signed(deps, "POST", approvePath, body), INTEGRATION_TIMEOUT_MS);
	if (!sent.ok) return sent.failure;
	const integration = record(sent.body);
	const prs = integration?.prs;
	if (!Array.isArray(prs) || prs.length !== verified.length || !prs.every((pr) => record(record(pr)?.approval))) {
		return failure(ANSWER_UNREADABLE, "The approval was sent, but the AO daemon's answer could not be read.");
	}
	return { status: "approved", integration: integration as LadoPresenceIntegration };
}

// A project's check commands run in every run's worktree outside any agent
// sandbox, so only the human may change them. Main reads the project's
// settings, names the commands added, changed and removed, then signs a
// settings change that holds only the commands; the time limit needs no
// confirmation and the renderer sends it itself.
async function changeProjectChecks(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceChecksResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can change the check commands.");
	}
	// The project id and the commands are all the renderer gives; anything else it sends is ignored.
	const request = record(input);
	const projectId = request?.projectId;
	if (typeof projectId !== "string" || !PROJECT_ID.test(projectId) || projectId.includes("..")) {
		return failure("LADO_PROJECT_ID_INVALID", "Invalid project id.");
	}
	const commands = checkCommands(request?.commands);
	if (!commands.ok) {
		return failure(
			"LADO_CHECK_COMMANDS_INVALID",
			"Give at most 10 check commands, each with a unique name and a command.",
			commands.details,
		);
	}
	const settingsPath = `/api/v1/lado/projects/${encodeURIComponent(projectId)}/settings`;
	const read = await callDaemon(deps, settingsPath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const settings = projectSettings(read.body, projectId);
	const current = settings ? checkCommands(settings.checkCommands) : null;
	if (!settings || !current?.ok) {
		return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this project's LADO settings could not be read.");
	}
	// Nothing would change, so there is nothing to confirm.
	if (JSON.stringify(current.commands) === JSON.stringify(commands.commands)) return { status: "changed", settings };
	const t = await translator(deps);
	const detail = [
		checkChangeLines(t, current.commands, commands.commands).join("\n"),
		t("lado.presence.checks.detail", { id: projectId }),
	].join("\n\n");
	if (!(await confirm(deps, t, t("lado.presence.checks.title"), detail, t("lado.presence.change")))) {
		return { status: "cancelled" };
	}

	// The daemon checks the proof against exactly these bytes, and refuses the
	// change when the list is no longer the one this dialog compared with.
	const body = JSON.stringify({ checkCommands: commands.commands, checkCommandsBase: settings.checkCommandsSha256 });
	const sent = await callDaemon(deps, settingsPath, signed(deps, "PUT", settingsPath, body));
	if (!sent.ok) return sent.failure;
	const changed = projectSettings(sent.body, projectId);
	if (!changed) return failure(ANSWER_UNREADABLE, "The check commands were changed, but the AO daemon's answer could not be read.");
	return { status: "changed", settings: changed };
}

const BROWSER_ROLES = ["single", "part", "integration"] as const;

// Which execution workers get the isolated browser (#193) decides what LADO's
// unattended workers can do, so only the human may change it, whether a role
// turns on or off. Main reads the project's settings, names the roles that
// turn on and off, then signs a settings change that holds only the roles.
async function changeBrowserRoles(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceBrowserRolesResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can change the worker browser.");
	}
	// The project id and the three switches are all the renderer gives; anything else it sends is ignored.
	const request = record(input);
	const projectId = request?.projectId;
	if (typeof projectId !== "string" || !PROJECT_ID.test(projectId) || projectId.includes("..")) {
		return failure("LADO_PROJECT_ID_INVALID", "Invalid project id.");
	}
	const roles = browserRoles(request);
	if (!roles) return failure("LADO_BROWSER_ROLES_INVALID", "Send single, part and integration.");
	const settingsPath = `/api/v1/lado/projects/${encodeURIComponent(projectId)}/settings`;
	const read = await callDaemon(deps, settingsPath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const settings = projectSettings(read.body, projectId);
	const current = browserRoles(record(settings?.browserRoles));
	if (!settings || !current) {
		return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this project's LADO settings could not be read.");
	}
	const changed = BROWSER_ROLES.filter((role) => roles[role] !== current[role]);
	// Nothing would change, so there is nothing to confirm.
	if (changed.length === 0) return { status: "changed", settings };
	const t = await translator(deps);
	const names = (on: boolean) =>
		changed
			.filter((role) => roles[role] === on)
			.map((role) => t(`lado.presence.browserRoles.${role}`))
			.join(", ");
	const turningOn = names(true);
	const turningOff = names(false);
	const lines = [
		...(turningOn ? [t("lado.presence.browserRoles.turnOn", { names: turningOn })] : []),
		...(turningOff ? [t("lado.presence.browserRoles.turnOff", { names: turningOff })] : []),
	];
	const detail = [lines.join("\n"), t("lado.presence.browserRoles.detail", { id: projectId })].join("\n\n");
	if (!(await confirm(deps, t, t("lado.presence.browserRoles.title"), detail, t("lado.presence.change")))) {
		return { status: "cancelled" };
	}

	// The daemon checks the proof against exactly these bytes.
	const body = JSON.stringify({ browserRoles: roles });
	const sent = await callDaemon(deps, settingsPath, signed(deps, "PUT", settingsPath, body));
	if (!sent.ok) return sent.failure;
	const saved = projectSettings(sent.body, projectId);
	if (!saved) return failure(ANSWER_UNREADABLE, "The worker browser was changed, but the AO daemon's answer could not be read.");
	return { status: "changed", settings: saved };
}

// Claude in Chrome lets agents control the Chrome the developer is signed in
// to (issue #40), and any local process can call the daemon, so only the
// human may turn it on. Main reads the setting from the daemon, names what
// turns on, then signs the whole setting. Turning parts off needs no
// confirmation: the renderer sends that to the daemon itself, and when
// nothing turns on this channel sends nothing.
async function changeClaudeChrome(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceClaudeChromeResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can turn on Claude in Chrome.");
	}
	// The two switches are all the renderer gives; anything else it sends is ignored.
	const request = record(input);
	const chatSessions = request?.chatSessions;
	const ladoWorkers = request?.ladoWorkers;
	if (typeof chatSessions !== "boolean" || typeof ladoWorkers !== "boolean") {
		return failure("LADO_CLAUDE_CHROME_INVALID", "Send chatSessions and ladoWorkers.");
	}
	const read = await callDaemon(deps, CLAUDE_CHROME_PATH, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const settings = claudeChromeSettings(read.body);
	if (!settings) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about the Claude in Chrome setting could not be read.");
	const turningOn: PresenceMessageKey[] = [];
	if (chatSessions && !settings.chatSessions) turningOn.push("lado.presence.claudeChromeChatSessions");
	if (ladoWorkers && !settings.ladoWorkers) turningOn.push("lado.presence.claudeChromeLadoWorkers");
	// Nothing turns on, so there is nothing to confirm.
	if (turningOn.length === 0) return { status: "changed", settings };
	const t = await translator(deps);
	const detail = [...turningOn.map((key) => t(key)), t("lado.presence.claudeChromeDetail")].join("\n\n");
	if (!(await confirm(deps, t, t("lado.presence.claudeChromeTitle"), detail, t("lado.presence.claudeChromeTurnOn")))) {
		return { status: "cancelled" };
	}

	// The daemon checks the proof against exactly these bytes.
	const body = JSON.stringify({ chatSessions, ladoWorkers });
	const sent = await callDaemon(deps, CLAUDE_CHROME_PATH, signed(deps, "PUT", CLAUDE_CHROME_PATH, body));
	if (!sent.ok) return sent.failure;
	const changed = claudeChromeSettings(sent.body);
	if (!changed) return failure(ANSWER_UNREADABLE, "Claude in Chrome was turned on, but the AO daemon's answer could not be read.");
	return { status: "changed", settings: changed };
}

// Accepting a session's work lets it merge and reach integration approval
// without a passed completion check (#122, presence action
// completion.accept), so only the human may do it. The renderer names the
// task and the check; main reads the check from the task's checks itself,
// does not ask about one the daemon would refuse, names what the judge found
// missing or why LADO stopped, then signs the accept route of that check.
async function acceptCompletion(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceAcceptCompletionResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can accept a session's work.");
	}
	// The task and the check are all the renderer gives; anything else it sends is ignored.
	const request = record(input);
	const taskId = request?.taskId;
	const checkId = request?.checkId;
	if (typeof taskId !== "string" || !TASK_ID.test(taskId)) return failure("LADO_TASK_ID_INVALID", "Invalid task id.");
	if (typeof checkId !== "string" || !COMPLETION_CHECK_ID.test(checkId)) {
		return failure("LADO_COMPLETION_CHECK_ID_INVALID", "Invalid completion check id.");
	}
	const checksPath = `/api/v1/lado/tasks/${encodeURIComponent(taskId)}/completion-checks`;
	const read = await callDaemon(deps, checksPath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const list = record(read.body)?.checks;
	if (!Array.isArray(list)) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this task's completion checks could not be read.");
	const found = list.find((entry) => record(entry)?.id === checkId);
	if (found === undefined) {
		return failure("LADO_COMPLETION_CHECK_NOT_FOUND", "This task has no such completion check.", { checkId });
	}
	const check = completionCheck(found, checkId, taskId);
	if (!check) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this completion check could not be read.");
	// The daemon refuses these as well; asking the human first would only
	// waste a confirmation.
	if (check.mode !== "enforce" || !COMPLETION_ACCEPTABLE_STATES.includes(check.state)) {
		return failure("LADO_COMPLETION_ACCEPT_REFUSED", "Only an enforce check that is incomplete or stopped for you can be accepted.", {
			checkId,
			mode: check.mode,
			state: check.state,
		});
	}
	const t = await translator(deps);
	const head = [t("lado.presence.completionAccept.task", { task: taskId })];
	if (check.partId) head.push(t("lado.presence.completionAccept.part", { part: oneLine(check.partId) }));
	const blocks = [head.join("\n")];
	const escalation = check.state === "escalated" && check.escalation ? COMPLETION_ESCALATION_KEYS[check.escalation] : undefined;
	if (escalation) blocks.push(t(escalation));
	if (check.missing.length > 0) {
		const shown = check.missing.slice(0, MAX_COMPLETION_MISSING_SHOWN);
		blocks.push(
			[
				t("lado.presence.completionAccept.incomplete"),
				...shown.map((missing) =>
					t("lado.presence.completionAccept.missing", {
						id: excerpt(missing.id, MAX_COMPLETION_CONDITION_ID),
						reason: excerpt(missing.reason),
					}),
				),
				...(check.missing.length > shown.length
					? [t("lado.presence.completionAccept.moreMissing", { count: check.missing.length - shown.length })]
					: []),
			].join("\n"),
		);
	}
	blocks.push(t("lado.presence.completionAccept.warning"));
	if (
		!(await confirm(deps, t, t("lado.presence.completionAccept.title"), blocks.join("\n\n"), t("lado.presence.completionAccept.confirm")))
	) {
		return { status: "cancelled" };
	}

	// The proof binds the check through its path; the daemon checks it
	// against exactly these bytes.
	const acceptPath = `/api/v1/lado/completion-checks/${encodeURIComponent(checkId)}/accept`;
	const body = "{}";
	const sent = await callDaemon(deps, acceptPath, signed(deps, "POST", acceptPath, body));
	if (!sent.ok) return sent.failure;
	const accepted = completionCheck(sent.body, checkId, taskId);
	if (!accepted) return failure(ANSWER_UNREADABLE, "The work was accepted, but the AO daemon's answer could not be read.");
	return { status: "accepted", check: accepted };
}

// The completion settings decide how far LADO holds back a worker that
// stops early (#122, presence action completion.settings), so every change
// needs the human, in either direction. Main reads the settings from the
// daemon, names what changes and what a mode change does to running work,
// then signs exactly the three fields; the daemon moves modeSince itself.
async function changeCompletionSettings(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceCompletionSettingsResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can change the completion settings.");
	}
	// The three settings are all the renderer gives; anything else it sends is ignored.
	const request = record(input);
	const mode = request?.mode;
	const parts = request?.parts;
	const maxChecks = request?.maxChecks;
	if (!isCompletionMode(mode) || typeof parts !== "boolean" || !isCompletionMaxChecks(maxChecks)) {
		return failure(
			"LADO_COMPLETION_SETTINGS_INVALID",
			`Send a mode (${LADO_COMPLETION_MODES.join(", ")}), parts and maxChecks from ${LADO_COMPLETION_MAX_CHECKS_MIN} to ${LADO_COMPLETION_MAX_CHECKS_MAX}.`,
		);
	}
	const read = await callDaemon(deps, COMPLETION_SETTINGS_PATH, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const current = completionSettings(read.body);
	if (!current) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about the completion settings could not be read.");
	// Nothing changes, so there is nothing to confirm.
	if (current.mode === mode && current.parts === parts && current.maxChecks === maxChecks) {
		return { status: "changed", settings: current };
	}
	const t = await translator(deps);
	const changes: string[] = [];
	if (current.mode !== mode) {
		changes.push(
			t("lado.presence.completionSettings.mode", {
				from: t(COMPLETION_MODE_KEYS[current.mode]),
				to: t(COMPLETION_MODE_KEYS[mode]),
			}),
		);
	}
	if (current.parts !== parts) {
		changes.push(t(parts ? "lado.presence.completionSettings.partsOn" : "lado.presence.completionSettings.partsOff"));
	}
	if (current.maxChecks !== maxChecks) {
		changes.push(t("lado.presence.completionSettings.maxChecks", { from: current.maxChecks, to: maxChecks }));
	}
	// What the mode change does to the work that runs now and later.
	const notes: string[] = [];
	if (current.mode !== mode) {
		if (current.mode === "enforce") notes.push(t("lado.presence.completionSettings.releaseNote"));
		if (mode === "enforce") notes.push(t("lado.presence.completionSettings.enforceNote"));
		if (mode === "observe" && current.mode === "off") notes.push(t("lado.presence.completionSettings.observeNote"));
		if (mode === "off") notes.push(t("lado.presence.completionSettings.offNote"));
	}
	const detail = [changes.join("\n"), ...notes, t("lado.presence.completionSettings.detail")].join("\n\n");
	if (!(await confirm(deps, t, t("lado.presence.completionSettings.title"), detail, t("lado.presence.completionSettings.confirm")))) {
		return { status: "cancelled" };
	}

	// The daemon checks the proof against exactly these bytes, and its
	// subject is domain.LadoCompletionSettingsSubject of these settings.
	const body = JSON.stringify({ mode, parts, maxChecks });
	const sent = await callDaemon(deps, COMPLETION_SETTINGS_PATH, signed(deps, "PUT", COMPLETION_SETTINGS_PATH, body));
	if (!sent.ok) return sent.failure;
	const changed = completionSettings(sent.body);
	if (!changed) return failure(ANSWER_UNREADABLE, "The completion settings were changed, but the AO daemon's answer could not be read.");
	return { status: "changed", settings: changed };
}

// A repository's production database change settings name a command that
// runs outside any agent sandbox with secrets against the production
// database (#97), so only the human may change them. Main reads the settings
// from the daemon, names only what changes, never shows a secret's value,
// then signs the change against the settings it read.
async function changeDbChanges(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceDbChangesResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can change the database change settings.");
	}
	// These fields are all the renderer gives; anything else it sends is ignored.
	const request = record(input);
	const projectId = request?.projectId;
	if (typeof projectId !== "string" || !PROJECT_ID.test(projectId) || projectId.includes("..")) {
		return failure("LADO_PROJECT_ID_INVALID", "Invalid project id.");
	}
	const change = dbSettingsChange(request);
	if (!change.ok) {
		return failure("LADO_DB_CHANGE_INVALID", "The database change settings are not valid.", { problems: [change.problem] });
	}
	const settingsPath = `/api/v1/lado/projects/${encodeURIComponent(projectId)}/db-changes/settings`;
	const read = await callDaemon(deps, settingsPath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const settings = dbChangeSettings(read.body, projectId);
	if (!settings) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this project's database change settings could not be read.");
	const current = settings.repositories.find((repo) => repo.repo === change.change.repo);
	if (!current) {
		return failure("LADO_DB_CHANGE_INVALID", "This project has no such repository.", { problems: [{ field: "repo", reason: "invalid" }] });
	}
	const t = await translator(deps);
	const lines = dbSettingsLines(t, current, change.change);
	// Nothing would change, so there is nothing to confirm.
	if (lines.length === 0) return { status: "changed", settings: settings.response };
	const title = t("lado.presence.dbChanges.title", { repo: current.name || current.repo || projectId });
	const detail = [lines.join("\n"), t("lado.presence.dbChanges.detail", { id: projectId })].join("\n\n");
	if (!(await confirm(deps, t, title, detail, t("lado.presence.change")))) {
		return { status: "cancelled" };
	}

	// The daemon checks the proof against exactly these bytes, and refuses the
	// change when the settings are no longer the ones this dialog compared with.
	const { secrets, ...fields } = change.change;
	const body = JSON.stringify({
		...fields,
		...(Object.keys(secrets.set).length > 0 || secrets.remove.length > 0
			? {
					secrets: {
						...(Object.keys(secrets.set).length > 0 ? { set: secrets.set } : {}),
						...(secrets.remove.length > 0 ? { remove: secrets.remove } : {}),
					},
				}
			: {}),
		base: current.sha256,
	});
	// Turning the settings on fetches the default branch to record its SQL files.
	const sent = await callDaemon(deps, settingsPath, signed(deps, "PUT", settingsPath, body), INTEGRATION_TIMEOUT_MS);
	if (!sent.ok) return sent.failure;
	const changed = dbChangeSettings(sent.body, projectId);
	if (!changed) return failure(ANSWER_UNREADABLE, "The settings were changed, but the AO daemon's answer could not be read.");
	return { status: "changed", settings: changed.response };
}

// Applying a pull request's SQL by hand runs it against the production
// database (#97), so only the human may start it: a retry of a failed or held
// pre-merge run, the pre-merge SQL of a pull request merged outside LADO, or
// the after-deploy SQL. Main reads the run's database changes from the
// daemon, names the head and each file with whether it runs, warns about a
// file whose command was interrupted, then signs the files it read.
async function applyDbChanges(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceApplyDbChangesResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can apply database changes.");
	}
	// The session, the pull request and the phase are all the renderer gives;
	// anything else it sends is ignored.
	const request = record(input);
	const { sessionId, prUrl, phase } = request ?? {};
	if (typeof sessionId !== "string" || !SESSION_ID.test(sessionId) || sessionId.includes("..")) {
		return failure("LADO_SESSION_ID_INVALID", "Invalid session id.");
	}
	if (typeof prUrl !== "string" || prUrl === "" || prUrl.length > MAX_DB_TEXT || UNSAFE_CHAR.test(prUrl) || !isDbPhase(phase)) {
		return failure("LADO_DB_CHANGE_INVALID", "Name the pull request and pre_merge or after_deploy.");
	}
	const changesPath = `/api/v1/lado/executions/${encodeURIComponent(sessionId)}/db-changes`;
	const read = await callDaemon(deps, changesPath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const prs = dbExecutionPRs(read.body, sessionId);
	if (!prs) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this run's database changes could not be read.");
	const pr = prs.find((one) => one.prUrl === prUrl);
	const files = pr?.headSha ? pr.files.filter((file) => file.phase === phase) : [];
	if (!pr || files.length === 0) {
		return failure("LADO_DB_CHANGE_NOT_FOUND", "LADO knows no SQL of this phase at this pull request's head.", { prUrl, phase });
	}
	const run = pr.runs.find((one) => one.kind === phase && one.headSha === pr.headSha);
	// The daemon refuses these as well; asking the human first would only
	// waste a confirmation.
	if ((run && !DB_RETRYABLE_RUN_STATES.includes(run.state)) || files.some((file) => file.status === "applying")) {
		return failure("LADO_DB_CHANGE_RUN_STATE", "LADO is applying this SQL now, or applied it already.", { state: run?.state ?? "applying" });
	}
	// Without a run, only a merged pull request's SQL can be applied by hand.
	const trigger = run?.trigger ?? (phase === "after_deploy" ? "after_merge" : "merged_unapplied");
	const pending = files.filter((file) => file.status !== "applied");
	const mergeOnly = pending.length === 0 && (run?.state === "merge_failed" || trigger === "approval");
	if (pending.length === 0 && !mergeOnly) {
		return failure("LADO_DB_CHANGE_RUN_STATE", "Every SQL file of this head is applied already.", { state: run?.state ?? "" });
	}
	const t = await translator(deps);
	const title = t(
		trigger === "approval"
			? "lado.presence.dbApply.titleApproval"
			: trigger === "after_merge"
				? "lado.presence.dbApply.titleAfterDeploy"
				: "lado.presence.dbApply.titleMerged",
	);
	if (!(await confirm(deps, t, title, dbApplyDetail(t, pr, files, trigger, mergeOnly), t("lado.presence.dbApply.apply")))) {
		return { status: "cancelled" };
	}

	// Every file of the phase at the head, in path order: the daemon skips
	// those applied already and refuses files that are not the head's.
	const body = JSON.stringify({
		prUrl: pr.prUrl,
		headSha: pr.headSha,
		phase,
		files: files.map((file) => ({ path: file.path, blobSha: file.blobSha, phase: file.phase })),
	});
	const applyPath = `${changesPath}/apply`;
	const sent = await callDaemon(deps, applyPath, signed(deps, "POST", applyPath, body), INTEGRATION_TIMEOUT_MS);
	if (!sent.ok) return sent.failure;
	const queued = record(sent.body);
	if (typeof queued?.id !== "string" || queued.prUrl !== pr.prUrl || typeof queued.state !== "string") {
		return failure(ANSWER_UNREADABLE, "The request was sent, but the AO daemon's answer could not be read.");
	}
	return { status: "queued", run: queued as LadoPresenceDbChangeRun };
}

// A LADO mode project's read-only automation runs its extra allowances
// without the fixed whitelist (#135), and any local process can call the
// daemon, so only the human may change them. Main reads the automation's
// list from the daemon, names each allowance added and removed with a
// warning about what an allowance allows, then signs the list against the
// one it read. Removing allowances asks too: one way to change the list.
async function changeAutomationAllowances(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceAutomationAllowancesResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can change an automation's allowances.");
	}
	// The automation and its allowances are all the renderer gives; anything
	// else it sends, in the request or in an allowance, is ignored.
	const request = record(input);
	const automationId = request?.automationId;
	if (typeof automationId !== "string" || !PROJECT_ID.test(automationId) || automationId.includes("..")) {
		return failure("LADO_AUTOMATION_ID_INVALID", "Invalid automation id.");
	}
	const allowances = automationAllowances(request?.allowances);
	if (!allowances.ok) {
		return failure(
			"LADO_AUTOMATION_ALLOWANCES_INVALID",
			"Give at most 20 allowances, each a command, http_get or tool with a value of at most 512 characters.",
			{ problems: [allowances.problem] },
		);
	}
	const automationPath = `/api/v1/lado/automations/${encodeURIComponent(automationId)}`;
	const accessPath = `${automationPath}/access`;
	const read = await callDaemon(deps, accessPath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const view = automationAccess(read.body, automationId);
	if (!view) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this automation could not be read.");
	const key = (allowance: LadoPresenceAutomationAllowance) => `${allowance.kind}\0${allowance.value}`;
	const before = new Set(view.allowances.map(key));
	const after = new Set(allowances.allowances.map(key));
	const added = allowances.allowances.filter((allowance) => !before.has(key(allowance)));
	const removed = view.allowances.filter((allowance) => !after.has(key(allowance)));
	// Nothing is added or removed, so there is nothing to confirm.
	if (added.length === 0 && removed.length === 0) return { status: "changed", view };
	const t = await translator(deps);
	const line = (template: PresenceMessageKey, allowance: LadoPresenceAutomationAllowance) =>
		t(template, { kind: t(ALLOWANCE_KIND_KEYS[allowance.kind]), value: excerpt(allowance.value, MAX_AUTOMATION_ALLOWANCE_VALUE) });
	const lines = [
		...added.map((allowance) => line("lado.presence.automationAllowances.added", allowance)),
		...removed.map((allowance) => line("lado.presence.automationAllowances.removed", allowance)),
	];
	const blocks = [
		lines.join("\n"),
		t("lado.presence.automationAllowances.detail", { project: excerpt(view.projectId, MAX_AUTOMATION_NAME), id: automationId }),
		// What an allowance lets the sessions do needs saying only when one is added.
		...(added.length > 0 ? [t("lado.presence.automationAllowances.warning")] : []),
	];
	const title = t("lado.presence.automationAllowances.title", { name: excerpt(view.name, MAX_AUTOMATION_NAME) || automationId });
	if (!(await confirm(deps, t, title, blocks.join("\n\n"), t("lado.presence.change")))) {
		return { status: "cancelled" };
	}

	// The daemon checks the proof against exactly these bytes, and refuses the
	// change when the list is no longer the one this dialog compared with.
	const allowancesPath = `${automationPath}/allowances`;
	const body = JSON.stringify({ allowances: allowances.allowances, allowancesBase: view.allowancesSha256 });
	const sent = await callDaemon(deps, allowancesPath, signed(deps, "PUT", allowancesPath, body));
	if (!sent.ok) return sent.failure;
	const changed = automationAccess(sent.body, automationId);
	if (!changed) return failure(ANSWER_UNREADABLE, "The allowances were changed, but the AO daemon's answer could not be read.");
	return { status: "changed", view: changed };
}

// A project's LADO run workers run the built-in routine commands and the
// extra commands the developer added without asking (#196), and any local
// process can call the daemon, so only the human may let them run more: turn
// automatic approval on or add a command. Main reads the project's settings
// from the daemon, names what changes with a warning, then signs the change
// against the settings' hash it read. A change that lets the workers run
// nothing more (domain.LadoRoutineSettings.Widens) needs no proof and is
// refused here; one that adds and removes names both.
async function changeRoutineSettings(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceRoutineSettingsResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can change the automatic approval settings.");
	}
	// The project, whether it is off and the extra commands are all the
	// renderer gives; anything else it sends is ignored.
	const request = record(input);
	const projectId = request?.projectId;
	if (typeof projectId !== "string" || !PROJECT_ID.test(projectId) || projectId.includes("..")) {
		return failure("LADO_PROJECT_ID_INVALID", "Invalid project id.");
	}
	const disabled = request?.disabled;
	const commands = routineExtraCommands(request?.extraCommands);
	if (typeof disabled !== "boolean" || !commands.ok) {
		return failure(
			"LADO_ROUTINE_SETTINGS_INVALID",
			`Say whether automatic approval is off, and give at most ${LADO_ROUTINE_MAX_EXTRA_COMMANDS} extra commands, each one line of at most ${LADO_ROUTINE_MAX_EXTRA_COMMAND} characters.`,
			commands.ok ? null : { problems: [commands.problem] },
		);
	}
	const routinePath = `/api/v1/lado/projects/${encodeURIComponent(projectId)}/routine`;
	const read = await callDaemon(deps, routinePath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const current = routineSettings(read.body, projectId);
	if (!current) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this project's automatic approval could not be read.");
	const before = new Set(current.extraCommands);
	const after = new Set(commands.commands);
	const added = commands.commands.filter((command) => !before.has(command));
	const removed = current.extraCommands.filter((command) => !after.has(command));
	const turnsOn = current.disabled && !disabled;
	// Nothing is turned or added or removed, so there is nothing to confirm.
	if (current.disabled === disabled && added.length === 0 && removed.length === 0) return { status: "changed", settings: current };
	if (disabled || (!turnsOn && added.length === 0)) {
		return failure("LADO_ROUTINE_SETTINGS_INVALID", "Only a change that lets the workers run more needs the desktop app.");
	}
	const t = await translator(deps);
	const command = (key: PresenceMessageKey, value: string) => t(key, { command: excerpt(value, LADO_ROUTINE_MAX_EXTRA_COMMAND) });
	const lines = [
		...(turnsOn ? [t("lado.presence.routineSettings.turnOn")] : []),
		...added.map((value) => command("lado.presence.routineSettings.added", value)),
		...removed.map((value) => command("lado.presence.routineSettings.removed", value)),
		// Turning it on brings back the commands already in the list: name them too.
		...(turnsOn ? commands.commands.filter((value) => before.has(value)).map((value) => command("lado.presence.routineSettings.kept", value)) : []),
	];
	const blocks = [
		lines.join("\n"),
		t("lado.presence.routineSettings.detail", { project: projectId }),
		t("lado.presence.routineSettings.warning"),
	];
	if (!(await confirm(deps, t, t("lado.presence.routineSettings.title"), blocks.join("\n\n"), t("lado.presence.change")))) {
		return { status: "cancelled" };
	}

	// The daemon checks the proof against exactly these bytes, and refuses the
	// change when the settings are no longer the ones this dialog compared with.
	const body = JSON.stringify({
		disabled,
		extraCommands: commands.commands,
		baseSha256: current.sha256,
	} satisfies components["schemas"]["UpdateLadoRoutineSettingsRequest"]);
	const sent = await callDaemon(deps, routinePath, signed(deps, "PUT", routinePath, body));
	if (!sent.ok) return sent.failure;
	const changed = routineSettings(sent.body, projectId);
	if (!changed) return failure(ANSWER_UNREADABLE, "The settings were changed, but the AO daemon's answer could not be read.");
	return { status: "changed", settings: changed };
}

// LADO fork (#253): which sessions get a connector, and which Slack channels
// each project's sessions may read and send to, decide what an agent can do
// with the developer's sign-in, and any local process can call the daemon, so
// only the human may change them. Every change, narrowing too, comes here:
// one path cannot mistake a widening for a narrowing. Main reads the
// connector's access from the daemon, names each change, then signs the
// change against the access hash it read.
async function changeConnectorAccess(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceConnectorAccessResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can change a connector's access.");
	}
	// The connector, the receivers and the channels are all the renderer
	// gives; anything else it sends is ignored.
	const request = record(input);
	const connectorId = request?.connectorId;
	if (typeof connectorId !== "string" || !CONNECTOR_ID.test(connectorId)) {
		return failure("CONNECTOR_ID_INVALID", "Invalid connector id.");
	}
	const receivers = request?.receivers;
	if (receivers !== "orchestrator" && receivers !== "all") {
		return failure("INVALID_CONNECTOR_RECEIVERS", "The receiving sessions must be orchestrator or all.");
	}
	const channels = accessChannels(request?.channels);
	if (!channels.ok) {
		return failure(
			"INVALID_CONNECTOR_CHANNELS",
			`Give at most ${MAX_CHANNELS_PER_PROJECT} channels for each of at most ${MAX_ACCESS_PROJECTS} projects; a channel ID starts with C or G, and a name is one line of at most ${MAX_SLACK_CHANNEL_NAME} characters.`,
			{ problems: [channels.problem] },
		);
	}
	const accessPath = `/api/v1/lado/connectors/${encodeURIComponent(connectorId)}/access`;
	const read = await callDaemon(deps, accessPath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const current = connectorAccess(read.body);
	if (!current) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this connector's access could not be read.");
	const before = current.channels ?? {};
	if (!current.slack && Object.keys(channels.channels).length > 0) {
		return failure("INVALID_CONNECTOR_CHANNELS", "Only a Slack connector has channels.");
	}
	const changes = channelChanges(before, channels.channels);
	// Nothing changes, so there is nothing to confirm.
	if (current.receivers === receivers && changes.length === 0) return { status: "changed", access: current };

	const t = await translator(deps);
	const lines: string[] = [];
	if (current.receivers !== receivers) {
		lines.push(t(receivers === "all" ? "lado.presence.connectorAccess.receiversAll" : "lado.presence.connectorAccess.receiversOrchestrator"));
	}
	for (const change of changes.slice(0, MAX_ACCESS_CHANGES_SHOWN)) {
		const vars = { project: oneLine(change.project), channel: channelLabel(change.channel) };
		lines.push(
			t(
				change.kind === "added"
					? "lado.presence.connectorAccess.channelAdded"
					: change.kind === "removed"
						? "lado.presence.connectorAccess.channelRemoved"
						: "lado.presence.connectorAccess.channelRenamed",
				vars,
			),
		);
	}
	if (changes.length > MAX_ACCESS_CHANGES_SHOWN) {
		lines.push(t("lado.presence.connectorAccess.moreChanges", { count: changes.length - MAX_ACCESS_CHANGES_SHOWN }));
	}
	const about = [t("lado.presence.connectorAccess.connector", { name: excerpt(current.name, 120) })];
	if (current.slack) {
		about.push(
			current.identity
				? t("lado.presence.connectorAccess.identity", {
						workspace: slackName(current.identity.teamName, current.identity.teamId),
						user: slackName(current.identity.userName, current.identity.userId),
					})
				: t("lado.presence.connectorAccess.noIdentity"),
		);
	}
	const blocks = [
		lines.join("\n"),
		about.join("\n"),
		t(current.slack ? "lado.presence.connectorAccess.warningSlack" : "lado.presence.connectorAccess.warning"),
	];
	if (!(await confirm(deps, t, t("lado.presence.connectorAccess.title"), blocks.join("\n\n"), t("lado.presence.change")))) {
		return { status: "cancelled" };
	}

	// The daemon checks the proof against exactly these bytes, and refuses the
	// change when the access is no longer the one this dialog compared with.
	const body = JSON.stringify({
		receivers,
		channels: channels.channels,
		baseSha256: current.sha256,
	} satisfies components["schemas"]["UpdateLadoConnectorAccessRequest"]);
	const sent = await callDaemon(deps, accessPath, signed(deps, "PUT", accessPath, body));
	if (!sent.ok) return sent.failure;
	const changed = connectorAccess(sent.body);
	if (!changed || changed.connectorId !== current.connectorId) {
		return failure(ANSWER_UNREADABLE, "The access was changed, but the AO daemon's answer could not be read.");
	}
	return { status: "changed", access: changed };
}

// LADO fork (#253): a Slack message goes out under the developer's name to
// people outside, and an agent's send only made a draft, so only the human
// may send it. The chat card shows the whole draft; main reads the draft
// again from the daemon, refuses without a dialog when it is not the one the
// card showed, names the workspace, the user, the channel, the thread and the
// text, then signs the approval of the draft's hash. The daemon sends it once.
async function approveSlackDraft(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceSlackDraftResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can approve a Slack message.");
	}
	const request = record(input);
	const draftId = request?.draftId;
	const shown = request?.sha256;
	if (typeof draftId !== "string" || !SLACK_DRAFT_ID.test(draftId)) {
		return failure("SLACK_DRAFT_ID_INVALID", "Invalid Slack draft id.");
	}
	if (typeof shown !== "string" || !SHA256_HEX.test(shown)) {
		return failure("SLACK_DRAFT_SHA256_INVALID", "Name the draft's sha256 as the card showed it.");
	}
	const draftPath = `/api/v1/lado/connectors/slack/drafts/${draftId}`;
	const read = await callDaemon(deps, draftPath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const draft = slackDraft(record(read.body)?.draft, draftId);
	if (!draft) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this Slack draft could not be read.");
	// The card showed another text, or another channel or sign-in: never
	// confirm what the developer did not see.
	if (draft.sha256 !== shown) {
		return failure("SLACK_DRAFT_CHANGED", "The draft is not the one the chat card shows. Look at it again.");
	}
	if (draft.state !== "pending") {
		return failure("SLACK_DRAFT_NOT_PENDING", "The draft is no longer waiting for approval.", { state: draft.state });
	}

	const t = await translator(deps);
	const about = [
		t("lado.presence.slackDraft.workspace", { workspace: slackName(draft.identity.teamName, draft.identity.teamId) }),
		t("lado.presence.slackDraft.user", { user: slackName(draft.identity.userName, draft.identity.userId) }),
		t("lado.presence.slackDraft.channel", { channel: channelLabel(draft.channel) }),
		draft.thread
			? t("lado.presence.slackDraft.thread", { thread: excerpt(draft.thread, 40) })
			: t("lado.presence.slackDraft.newMessage"),
		t("lado.presence.slackDraft.connector", { name: excerpt(draft.connectorName, 120) }),
	];
	const blocks = [about.join("\n"), draftExcerpt(t, draft.text), t("lado.presence.slackDraft.warning")];
	if (!(await confirm(deps, t, t("lado.presence.slackDraft.title"), blocks.join("\n\n"), t("lado.presence.slackDraft.confirm")))) {
		return { status: "cancelled" };
	}

	// The proof names exactly this path and body, and the daemon binds it to
	// the stored draft's hash: the full text's, whatever the dialog cut.
	const approvePath = `${draftPath}/approve`;
	const body = JSON.stringify({ sha256: draft.sha256 } satisfies components["schemas"]["ApproveLadoSlackDraftRequest"]);
	const sent = await callDaemon(deps, approvePath, signed(deps, "POST", approvePath, body));
	if (!sent.ok) return sent.failure;
	const approved = slackDraft(record(sent.body)?.draft, draftId);
	if (!approved) return failure(ANSWER_UNREADABLE, "The message was approved, but the AO daemon's answer could not be read.");
	return { status: "approved", draft: approved };
}

// LADO fork (#282): a message send or refund cannot be taken back, and the
// gate let it run only with a permit the human allowed, so only the human may
// allow one. Main reads the permit again from the daemon, refuses without a
// dialog when it is not the one the card showed or no longer waits, names
// where, to whom and what each item does from that read alone, then signs
// the approval of the permit's hash.
async function approveSendPermit(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceSendPermitResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can allow a send.");
	}
	const request = record(input);
	const permitId = request?.permitId;
	const shown = request?.sha256;
	if (typeof permitId !== "string" || !SEND_PERMIT_ID.test(permitId)) {
		return failure("SEND_PERMIT_ID_INVALID", "Invalid send permit id.");
	}
	if (typeof shown !== "string" || !SHA256_HEX.test(shown)) {
		return failure("SEND_PERMIT_SHA256_INVALID", "Name the permit's sha256 as the card showed it.");
	}
	const permitPath = `/api/v1/lado/send-permits/${permitId}`;
	const read = await callDaemon(deps, permitPath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const permit = sendPermit(record(read.body)?.permit, permitId);
	if (!permit) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this send permit could not be read.");
	if (permit.sha256 !== shown) {
		return failure("SEND_PERMIT_CHANGED", "The permit is not the one the card shows. Look at it again.");
	}
	if (!SEND_PERMIT_APPROVABLE.includes(permit.status)) {
		return failure("SEND_PERMIT_NOT_WAITING", "The permit is no longer waiting for a decision.", { status: permit.status });
	}

	const t = await translator(deps);
	const many = permit.items.length > 1;
	const title = many
		? t("lado.presence.sendPermit.titleMany", {
				count: permit.items.length,
				messages: permit.items.filter((item) => item.kind === "message").length,
				refunds: permit.items.filter((item) => item.kind === "refund").length,
			})
		: permit.items[0]!.kind === "refund"
			? t("lado.presence.sendPermit.titleRefund")
			: t("lado.presence.sendPermit.titleMessage");
	const blocks = permit.items.slice(0, MAX_SEND_ITEMS_SHOWN).map((item, index) => {
		const place = item.page ? `${excerpt(item.place, 120)} — ${excerpt(item.page, 160)}` : excerpt(item.place, 120);
		const about = [
			t("lado.presence.sendPermit.place", { place }),
			item.toKnown
				? t("lado.presence.sendPermit.to", { to: excerpt(item.to, 200) })
				: t("lado.presence.sendPermit.toUnknown", { to: excerpt(item.to, 200) }),
		];
		const content = many
			? sendContentExcerpt(t, item.content, MAX_SEND_ITEM_LINES_SHOWN, MAX_SEND_ITEM_CHARS_SHOWN)
			: sendContentExcerpt(t, item.content, MAX_DRAFT_LINES_SHOWN, MAX_DRAFT_CHARS_SHOWN);
		return [`${many ? `${index + 1}. ` : ""}${about.join("\n")}`, content].filter(Boolean).join("\n");
	});
	if (permit.items.length > MAX_SEND_ITEMS_SHOWN) {
		blocks.push(t("lado.presence.sendPermit.more", { count: permit.items.length - MAX_SEND_ITEMS_SHOWN }));
	}
	blocks.push(t("lado.presence.sendPermit.warning"));
	if (!(await confirm(deps, t, title, blocks.join("\n\n"), t("lado.presence.sendPermit.confirm")))) {
		return { status: "cancelled" };
	}

	// The proof names exactly this path and body, and the daemon binds it to
	// the stored permit's hash: the full items', whatever the dialog cut.
	const approvePath = `${permitPath}/approve`;
	const body = JSON.stringify({ sha256: permit.sha256 });
	const sent = await callDaemon(deps, approvePath, signed(deps, "POST", approvePath, body));
	if (!sent.ok) return sent.failure;
	const approved = sendPermit(record(sent.body)?.permit, permitId);
	if (!approved) return failure(ANSWER_UNREADABLE, "The send was allowed, but the AO daemon's answer could not be read.");
	return { status: "approved", permit: approved };
}

// A LADO mode automation with worker access runs its Claude Code sessions up
// to the project's permission ceiling without an allowance list (#164), and
// any local process can call the daemon, so only the human may raise it.
// Main reads the automation from the daemon, warns what its sessions may do
// and what the hook does not block, then signs the change. Lowering the
// access needs no proof and does not come here.
async function changeAutomationAccess(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceAutomationAccessResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can change an automation's access.");
	}
	// The automation is all the renderer names, and worker the only access
	// this channel raises to; anything else it sends is ignored.
	const request = record(input);
	const automationId = request?.automationId;
	if (typeof automationId !== "string" || !PROJECT_ID.test(automationId) || automationId.includes("..")) {
		return failure("LADO_AUTOMATION_ID_INVALID", "Invalid automation id.");
	}
	if (request?.access !== "worker") {
		return failure("LADO_AUTOMATION_ACCESS_INVALID", "Only raising the access to worker needs the desktop app.");
	}
	const accessPath = `/api/v1/lado/automations/${encodeURIComponent(automationId)}/access`;
	const read = await callDaemon(deps, accessPath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const view = automationAccess(read.body, automationId);
	if (!view) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this automation could not be read.");
	// Already worker: nothing is raised, so there is nothing to confirm.
	if (view.access === "worker") return { status: "changed", view };
	const t = await translator(deps);
	const blocks = [
		t("lado.presence.automationAccess.detail", { project: excerpt(view.projectId, MAX_AUTOMATION_NAME), id: automationId }),
		t("lado.presence.automationAccess.warning"),
	];
	const title = t("lado.presence.automationAccess.title", { name: excerpt(view.name, MAX_AUTOMATION_NAME) || automationId });
	if (!(await confirm(deps, t, title, blocks.join("\n\n"), t("lado.presence.automationAccess.confirm")))) {
		return { status: "cancelled" };
	}

	// The daemon checks the proof against exactly these bytes, and checks
	// again in its transaction whether the stored access is already worker.
	const body = JSON.stringify({ access: "worker" });
	const sent = await callDaemon(deps, accessPath, signed(deps, "PUT", accessPath, body));
	if (!sent.ok) return sent.failure;
	const changed = automationAccess(sent.body, automationId);
	if (!changed) return failure(ANSWER_UNREADABLE, "The access was changed, but the AO daemon's answer could not be read.");
	return { status: "changed", view: changed };
}

// An approval bundle an orchestrator proposed (#141): the renderer names the
// bundle, the items the developer keeps with their stages and the waits the
// developer releases. Main reads the bundle from the daemon and refuses a
// choice outside it before asking, reads each item's plan and rules hashes
// from the daemon itself (the renderer's are never signed), shows each
// item's waits over the whole bundle, and signs one approval of all of them.
async function approveBundle(
	deps: LadoPresenceDeps,
	sender: WebContents,
	input: unknown,
): Promise<LadoPresenceApproveBundleResult> {
	if (!deps.isTrustedSender(sender)) {
		return failure("LADO_PRESENCE_UNTRUSTED_SENDER", "Only the AO app window can ask for an approval.");
	}
	const request = bundleRequest(input);
	if (!request) return failure("LADO_BUNDLE_INVALID", "Invalid approval bundle choice.");
	const bundlePath = `/api/v1/lado/approval-bundles/${encodeURIComponent(request.bundleId)}`;
	const read = await callDaemon(deps, bundlePath, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read.failure;
	const bundle = bundleSubject(read.body, request.bundleId);
	if (!bundle) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about this bundle could not be read.");
	if (bundle.state !== "proposed") {
		return failure("LADO_BUNDLE_NOT_PROPOSED", "This bundle was already approved, dismissed or replaced by a newer proposal.");
	}
	// The renderer may only keep, move and release what the bundle names: it
	// can add no item and release no wait of its own.
	const byRevision = new Map(bundle.items.map((item) => [item.revisionId, item]));
	for (const choice of request.items) {
		if (!byRevision.has(choice.revisionId)) {
			return failure("LADO_BUNDLE_ITEM_UNKNOWN", "Approve only the bundle's own items, each once.", { revisionId: choice.revisionId });
		}
	}
	const known = new Set([...bundle.after.map((task) => task.taskId), ...bundle.items.map((item) => item.taskId)]);
	for (const task of request.dropWaits) {
		if (!known.has(task)) return failure("LADO_BUNDLE_WAIT_UNKNOWN", "Release only the waits the bundle names.", { taskId: task });
	}
	const subjects: { choice: LadoPresenceBundleItemChoice; item: BundleItem; plan: PlanSubject; rules: RulesSubject }[] = [];
	for (const choice of request.items) {
		const item = byRevision.get(choice.revisionId) as BundleItem;
		const planRead = await callDaemon(deps, `/api/v1/lado/plans/${encodeURIComponent(choice.revisionId)}`, {
			method: "GET",
			headers: { accept: "application/json" },
		});
		if (!planRead.ok) return planRead.failure;
		const plan = planSubject(planRead.body, choice.revisionId);
		if (!plan || plan.taskId !== item.taskId || plan.sha256 !== item.sha256) {
			return failure(ANSWER_UNREADABLE, "The AO daemon's answer about a plan of this bundle could not be read.", { revisionId: choice.revisionId });
		}
		if (!plan.latest) {
			return failure("LADO_PLAN_SUPERSEDED", "A newer version of a plan in this bundle exists. Ask the orchestrator to propose again.", {
				revisionId: choice.revisionId,
				taskId: item.taskId,
			});
		}
		if (!plan.valid) {
			return failure("LADO_PLAN_INVALID", "A plan in this bundle has problems and cannot be approved.", {
				revisionId: choice.revisionId,
				taskId: item.taskId,
			});
		}
		const effective = await callDaemon(deps, `/api/v1/lado/effective?taskId=${encodeURIComponent(item.taskId)}`, {
			method: "GET",
			headers: { accept: "application/json" },
		});
		if (!effective.ok) return effective.failure;
		const rules = rulesSubject(effective.body, item.taskId);
		if (!rules) return failure(ANSWER_UNREADABLE, "The AO daemon's answer about a task's rules could not be read.", { taskId: item.taskId });
		subjects.push({ choice, item, plan, rules });
	}
	const waits = ladoBundleWaits(bundle.items, bundle.after.map((task) => task.taskId), request.items, request.dropWaits);
	const t = await translator(deps);
	const chosen = subjects.map((subject, i) => ({
		item: subject.item,
		stage: subject.choice.stage,
		sha256: subject.plan.sha256,
		rules: subject.rules,
		waits: waits[i] ?? [],
	}));
	const detail = bundleConfirmDetail(t, bundle, chosen, request.dropWaits);
	const count = subjects.length;
	if (!(await confirm(deps, t, t("lado.presence.bundle.title", { count }), detail, t("lado.presence.bundle.approve", { count })))) {
		return { status: "cancelled" };
	}

	const approvePath = `${bundlePath}/approve`;
	// The daemon checks the proof against exactly these bytes: the hashes it
	// answered main, the stages and releases the developer confirmed.
	const body = JSON.stringify({
		items: subjects.map((subject) => ({
			revisionId: subject.choice.revisionId,
			sha256: subject.plan.sha256,
			policySha256: subject.rules.sha256,
			stage: subject.choice.stage,
		})),
		dropWaits: request.dropWaits,
	});
	const sent = await callDaemon(deps, approvePath, signed(deps, "POST", approvePath, body));
	if (!sent.ok) return sent.failure;
	const approval = record(sent.body);
	if (!approval || !record(approval.bundle) || !Array.isArray(approval.approvals)) {
		return failure(ANSWER_UNREADABLE, "The approval was sent, but the AO daemon's answer could not be read.");
	}
	return { status: "approved", approval: approval as LadoPresenceBundleApproval };
}

// The renderer's choice: a bundle id, 1 to 20 items each once with a stage
// from 1 to 20, and at most 40 released waits. Anything else it sends is
// ignored.
function bundleRequest(input: unknown): LadoPresenceApproveBundleRequest | null {
	const value = record(input);
	const bundleId = value?.bundleId;
	const items = value?.items;
	const dropWaits = value?.dropWaits ?? [];
	if (typeof bundleId !== "string" || !BUNDLE_ID.test(bundleId) || !Array.isArray(items) || !Array.isArray(dropWaits)) return null;
	if (items.length === 0 || items.length > MAX_BUNDLE_ITEMS || dropWaits.length > MAX_BUNDLE_WAITS) return null;
	const choices: LadoPresenceBundleItemChoice[] = [];
	for (const raw of items) {
		const item = record(raw);
		const revisionId = item?.revisionId;
		const stage = item?.stage;
		if (typeof revisionId !== "string" || !REVISION_ID.test(revisionId)) return null;
		if (typeof stage !== "number" || !Number.isInteger(stage) || stage < 1 || stage > MAX_BUNDLE_ITEMS) return null;
		if (choices.some((choice) => choice.revisionId === revisionId)) return null;
		choices.push({ revisionId, stage });
	}
	const drops: string[] = [];
	for (const task of dropWaits) {
		if (typeof task !== "string" || !TASK_ID.test(task)) return null;
		if (!drops.includes(task)) drops.push(task);
	}
	return { bundleId, items: choices, dropWaits: drops };
}

// The bundle as the confirmation and the subset checks read it, from
// LadoApprovalBundleResponse.
function bundleSubject(body: unknown, bundleId: string): BundleSubject | null {
	const bundle = record(body);
	if (!bundle || bundle.id !== bundleId || typeof bundle.state !== "string" || !Array.isArray(bundle.items) || !Array.isArray(bundle.after)) {
		return null;
	}
	const items: BundleItem[] = [];
	for (const raw of bundle.items) {
		const item = record(raw);
		const { position, stage, taskId, revisionId, sha256, risk, issueChanged } = item ?? {};
		if (
			typeof position !== "number" ||
			typeof stage !== "number" ||
			typeof taskId !== "string" ||
			taskId === "" ||
			typeof revisionId !== "string" ||
			typeof sha256 !== "string" ||
			!SHA256_HEX.test(sha256)
		) {
			return null;
		}
		items.push({
			position,
			stage,
			taskId,
			revisionId,
			sha256,
			issue: oneLine(text(item?.issue) ?? ""),
			risk: oneLine(typeof risk === "string" ? risk : ""),
			issueChanged: issueChanged === true,
		});
	}
	const after: BundleTask[] = [];
	for (const raw of bundle.after) {
		const task = record(raw);
		if (typeof task?.taskId !== "string" || task.taskId === "") return null;
		after.push({ taskId: task.taskId, issue: oneLine(text(task.issue) ?? "") });
	}
	const supersededCount = typeof bundle.supersededCount === "number" ? bundle.supersededCount : 0;
	return { id: bundleId, state: bundle.state, supersededCount, items, after };
}

// A task the confirmation names: its issue, or its id without one.
function bundleTaskLabels(bundle: BundleSubject): (taskId: string) => string {
	const issues = new Map<string, string>();
	for (const task of [...bundle.after, ...bundle.items]) if (task.issue) issues.set(task.taskId, task.issue);
	return (taskId) => issues.get(taskId) ?? oneLine(taskId);
}

// The bundle confirmation's summary (#177). Electron's GTK message box grows
// with its detail and does not scroll, so the detail stays short enough for
// the buttons to stay on screen: lines are filled to BUNDLE_LINE_COLUMNS,
// and the tests count the rows with the same width. What the approval signs
// is shortened but never cut: every item with its stage and plan hash, the
// rules hash of every item, every released wait, and every task the rules
// block. Titles, revisions and whole hashes stay on the chat card.
export const BUNDLE_LINE_COLUMNS = 50;
// More stage groups than this are packed several to a line.
const MAX_BUNDLE_STAGE_LINES = 8;
// The derived lists (changed issues, high risks) name this many tasks.
const MAX_BUNDLE_LIST_LABELS = 3;
const BUNDLE_SHA_CHARS = 8;
const BUNDLE_MAIN_RULES_SHA_CHARS = 12;
const BUNDLE_LINE_INDENT = "  ";
const ISSUE_REF = /^(.+)#(\d+)$/;

// An item the developer approves, at the stage they chose, with the hashes
// main read from the daemon and its waits from ladoBundleWaits.
type BundleConfirmItem = { item: BundleItem; stage: number; sha256: string; rules: RulesSubject; waits: string[] };

// The columns a line takes in a message box: CJK and Hangul take two.
export function displayColumns(value: string): number {
	let columns = 0;
	for (const char of value) {
		const code = char.codePointAt(0) ?? 0;
		const wide =
			(code >= 0x1100 && code <= 0x115f) ||
			(code >= 0x2e80 && code <= 0xa4cf) ||
			(code >= 0xac00 && code <= 0xd7a3) ||
			(code >= 0xf900 && code <= 0xfaff) ||
			(code >= 0xfe30 && code <= 0xfe4f) ||
			(code >= 0xff00 && code <= 0xff60) ||
			(code >= 0xffe0 && code <= 0xffe6);
		columns += wide ? 2 : 1;
	}
	return columns;
}

// Fragments joined by separator after head on the first line, breaking at a
// fragment's edge before a line would pass BUNDLE_LINE_COLUMNS. A fragment
// wider than that takes a line of its own; none is cut.
function fillLine(head: string, fragments: readonly string[], separator: string, indent: string): string {
	const lines: string[] = [];
	const between = displayColumns(separator);
	// A line that breaks ends in the separator's mark (a comma), so a
	// fragment fits only with room for that mark after it.
	const mark = separator.trimEnd();
	const after = (i: number) => (i < fragments.length - 1 ? displayColumns(mark) : 0);
	let line = "";
	let width = displayColumns(head.slice(head.lastIndexOf("\n") + 1));
	for (const [i, fragment] of fragments.entries()) {
		const columns = displayColumns(fragment);
		if (line === "") {
			line = fragment;
			width += columns;
		} else if (width + between + columns + after(i) <= BUNDLE_LINE_COLUMNS) {
			line += separator + fragment;
			width += between + columns;
		} else {
			lines.push(line + mark);
			line = indent + fragment;
			width = displayColumns(line);
		}
	}
	lines.push(line);
	return lines.join("\n");
}

// A line whose {{items}} come last, filled from the head the key renders.
function filled(
	t: Translate,
	key: PresenceMessageKey,
	vars: Record<string, string | number>,
	fragments: readonly string[],
	separator: string,
	indent = BUNDLE_LINE_INDENT,
): string {
	const head = t(key, { ...vars, items: "" });
	return t(key, { ...vars, items: fillLine(head, fragments, separator, indent) });
}

// Short issue labels when every issue of the bundle is <prefix>#<n>: "#12"
// under one prefix, "back#12" when each prefix ends in its own name. The
// prefixes are then named once; otherwise each label is the whole ref.
function bundleShortLabels(bundle: BundleSubject): { label: (taskId: string) => string; prefixes: string[] } {
	const full = bundleTaskLabels(bundle);
	const tasks = [...bundle.after, ...bundle.items].filter((task) => task.issue !== "");
	const refs = tasks.map((task) => ISSUE_REF.exec(task.issue));
	if (refs.length === 0 || refs.some((ref) => ref === null)) return { label: full, prefixes: [] };
	const prefixes = [...new Set(refs.map((ref) => (ref as RegExpExecArray)[1]))];
	const names = prefixes.map((prefix) => prefix.split(/[/:]/).pop() ?? "");
	const named = prefixes.length > 1;
	if (named && (names.some((name) => name === "") || new Set(names).size !== names.length)) return { label: full, prefixes: [] };
	const short = new Map<string, string>();
	tasks.forEach((task, i) => {
		const ref = refs[i] as RegExpExecArray;
		short.set(task.taskId, `${named ? names[prefixes.indexOf(ref[1])] : ""}#${ref[2]}`);
	});
	return { label: (taskId) => short.get(taskId) ?? full(taskId), prefixes };
}

// The first few labels of a list and how many more there are.
function someLabels(t: Translate, labels: readonly string[]): string {
	const shown = labels.slice(0, MAX_BUNDLE_LIST_LABELS).join(", ");
	return labels.length > MAX_BUNDLE_LIST_LABELS ? `${shown} ${t("lado.presence.bundle.more", { count: labels.length - MAX_BUNDLE_LIST_LABELS })}` : shown;
}

function bundleConfirmDetail(
	t: Translate,
	bundle: BundleSubject,
	approved: readonly BundleConfirmItem[],
	dropWaits: readonly string[],
): string {
	const { label, prefixes } = bundleShortLabels(bundle);
	const order = [...approved].sort((a, b) => a.stage - b.stage || a.item.position - b.item.position);
	const dropped = new Set(dropWaits);
	const sections: string[] = [];
	if (bundle.supersededCount > 0) sections.push(t("lado.presence.bundle.superseded", { count: bundle.supersededCount }));

	// The rules snapshot most items read is named once; an item reading
	// another snapshot carries its hash after a slash.
	const rulesCount = new Map<string, number>();
	for (const one of order) rulesCount.set(one.rules.sha256, (rulesCount.get(one.rules.sha256) ?? 0) + 1);
	let mainRules = order[0].rules;
	for (const one of order) if ((rulesCount.get(one.rules.sha256) ?? 0) > (rulesCount.get(mainRules.sha256) ?? 0)) mainRules = one.rules;

	// The stages, each item with its plan hash.
	const fragment = (one: BundleConfirmItem) =>
		`${label(one.item.taskId)} ${one.sha256.slice(0, BUNDLE_SHA_CHARS)}` +
		(one.rules.sha256 === mainRules.sha256 ? "" : `/${one.rules.sha256.slice(0, BUNDLE_SHA_CHARS)}`);
	const stages = new Map<number, BundleConfirmItem[]>();
	for (const one of order) stages.set(one.stage, [...(stages.get(one.stage) ?? []), one]);
	const stageLines: string[] = [];
	if (prefixes.length > 0) {
		stageLines.push(filled(t, "lado.presence.bundle.issuePrefix", {}, prefixes, ", "));
	}
	if (stages.size <= MAX_BUNDLE_STAGE_LINES) {
		for (const [stage, items] of stages) {
			stageLines.push(filled(t, "lado.presence.bundle.stage", { stage, count: items.length }, items.map(fragment), ", "));
		}
	} else {
		const packed = [...stages].map(([stage, items]) => t("lado.presence.bundle.stagePacked", { stage, items: items.map(fragment).join(", ") }));
		stageLines.push(fillLine("", packed, " · ", ""));
	}
	sections.push(stageLines.join("\n"));

	// The waits by the stage rule the footer states, then the facts.
	const facts: string[] = [];
	const outside = [...new Set(bundle.after.map((task) => task.taskId))].filter((task) => task !== "" && !dropped.has(task));
	if (outside.length > 0) facts.push(filled(t, "lado.presence.bundle.waitsOutside", {}, outside.map(label), ", "));
	const approvedRevisions = new Set(order.map((one) => one.item.revisionId));
	const lastStage = Math.max(...order.map((one) => one.stage));
	const leftOut = bundle.items
		.filter((item) => !approvedRevisions.has(item.revisionId) && item.taskId !== "" && !dropped.has(item.taskId) && item.stage < lastStage)
		.sort((a, b) => a.stage - b.stage || a.position - b.position);
	if (leftOut.length > 0) {
		const byStage = new Map<number, string[]>();
		for (const item of leftOut) byStage.set(item.stage, [...(byStage.get(item.stage) ?? []), label(item.taskId)]);
		const groups = [...byStage].map(([stage, labels]) => t("lado.presence.bundle.stage", { stage, count: labels.length, items: labels.join(", ") }));
		facts.push(filled(t, "lado.presence.bundle.waitsLeftOut", {}, groups, " · "));
	}
	if (dropWaits.length > 0) {
		const head = t("lado.presence.bundle.released", { tasks: "" });
		facts.push(t("lado.presence.bundle.released", { tasks: fillLine(head, dropWaits.map(label), ", ", BUNDLE_LINE_INDENT) }));
	}
	// An item whose waits the rule above does not give (a task twice in the
	// bundle, an item waiting for itself) gets its own line, so the summary
	// never says other than ladoBundleWaits.
	const everyStage = [
		...order.map((one) => ({ taskId: one.item.taskId, stage: one.stage })),
		...bundle.items.filter((item) => !approvedRevisions.has(item.revisionId)).map((item) => ({ taskId: item.taskId, stage: item.stage })),
	];
	for (const one of order) {
		const ruled = new Set([...outside, ...everyStage.filter((other) => other.stage < one.stage && other.taskId !== "").map((other) => other.taskId)]);
		for (const task of dropped) ruled.delete(task);
		const actual = new Set(one.waits);
		if (ruled.size !== actual.size || [...ruled].some((task) => !actual.has(task))) {
			facts.push(
				filled(t, "lado.presence.bundle.waitsItem", { task: label(one.item.taskId) }, one.waits.length > 0 ? one.waits.map(label) : ["—"], ", "),
			);
		}
	}
	const changed = order.filter((one) => one.item.issueChanged).map((one) => label(one.item.taskId));
	if (changed.length > 0) facts.push(t("lado.presence.bundle.issuesChanged", { count: changed.length, tasks: someLabels(t, changed) }));
	const risks = new Map<string, string[]>();
	for (const one of order) {
		const risk = one.item.risk || "—";
		risks.set(risk, [...(risks.get(risk) ?? []), label(one.item.taskId)]);
	}
	const known = ["high", "medium", "low"];
	const riskOrder = [...known.filter((risk) => risks.has(risk)), ...[...risks.keys()].filter((risk) => !known.includes(risk)).sort()];
	const riskParts = riskOrder.map((risk) => {
		const labels = risks.get(risk) ?? [];
		return risk === "high" ? `${risk}: ${labels.length} (${someLabels(t, labels)})` : `${risk}: ${labels.length}`;
	});
	facts.push(filled(t, "lado.presence.bundle.risks", {}, riskParts, " · "));
	sections.push(facts.join("\n"));

	// The rules: the main snapshot, the others in one line, and every task
	// its rules block.
	const rulesLines = [
		t("lado.presence.bundle.rulesMain", {
			sha: mainRules.sha256.slice(0, BUNDLE_MAIN_RULES_SHA_CHARS),
			count: rulesCount.get(mainRules.sha256) ?? 0,
			on: mainRules.on,
			ceiling: t(MODE_KEYS[mainRules.ceiling]),
		}),
	];
	const others = [...new Map(order.filter((one) => one.rules.sha256 !== mainRules.sha256).map((one) => [one.rules.sha256, one.rules])).values()];
	if (others.length > 0) {
		const low = Math.min(...others.map((one) => one.on));
		const high = Math.max(...others.map((one) => one.on));
		rulesLines.push(
			t("lado.presence.bundle.rulesOther", {
				count: others.length,
				on: low === high ? String(low) : `${low}–${high}`,
				ceilings: [...new Set(others.map((one) => t(MODE_KEYS[one.ceiling])))].join(", "),
			}),
		);
	}
	const blocked = order.filter((one) => one.rules.blocking > 0).map((one) => `${label(one.item.taskId)} (${one.rules.blocking})`);
	if (blocked.length > 0) rulesLines.push(filled(t, "lado.presence.bundle.rulesBlocking", {}, blocked, ", "));
	sections.push(rulesLines.join("\n"));

	sections.push(t("lado.presence.bundle.footer"));
	return sections.join("\n\n");
}

// A request carrying a fresh proof. Signed after the confirmation, which can
// stay open longer than a proof lives.
function signed(deps: LadoPresenceDeps, method: string, path: string, body: string): RequestInit {
	const random = deps.randomBytes ?? ((size: number) => cryptoRandomBytes(size));
	const nonce = Buffer.from(random(16)).toString("base64url");
	const expires = Math.floor((deps.now ?? Date.now)() / 1000) + PROOF_LIFETIME_SECONDS;
	const proof = signLadoPresence(ladoPresenceKey(deps.token()), method, path, body, nonce, expires);
	return { method, headers: { "content-type": "application/json", [LADO_PRESENCE_HEADER]: proof }, body };
}

// A request without a proof: a preview, or a change that needs none.
function jsonRequest(method: string, body: string): RequestInit {
	return { method, headers: { "content-type": "application/json" }, body };
}

// Main's catalog in the current language, read for each confirmation.
async function translator(deps: LadoPresenceDeps): Promise<Translate> {
	return translate(await deps.locale());
}

function translate(locale: AppLocale): Translate {
	const catalog = trayCatalogs[locale] ?? trayCatalogs.en;
	return (key, vars) => format(catalog[key] ?? trayCatalogs.en[key], vars);
}

// A time as the app's language writes it, in this computer's time zone.
function formatTime(locale: AppLocale, iso: string): string {
	const date = new Date(iso);
	if (Number.isNaN(date.getTime())) return oneLine(iso);
	try {
		return new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(date);
	} catch {
		return date.toISOString();
	}
}

async function confirm(
	deps: LadoPresenceDeps,
	t: Translate,
	message: string,
	detail: string,
	confirmLabel: string,
): Promise<boolean> {
	const options: MessageBoxOptions = {
		type: "question",
		message,
		detail,
		buttons: [t("lado.presence.cancel"), confirmLabel],
		defaultId: 0,
		cancelId: 0,
		noLink: true,
	};
	const parent = deps.parentWindow();
	const { response } = parent
		? await deps.dialog.showMessageBox(parent, options)
		: await deps.dialog.showMessageBox(options);
	return response === 1;
}

// The daemon base URL is read for each call, so a daemon restarted while the
// confirmation was open still gets the approval.
async function callDaemon(
	deps: LadoPresenceDeps,
	path: string,
	init: RequestInit,
	timeoutMs = REQUEST_TIMEOUT_MS,
): Promise<DaemonAnswer> {
	const base = deps.daemonBaseUrl();
	if (!base) return { ok: false, failure: failure("SERVICE_UNAVAILABLE", "The AO daemon is not ready.") };
	let response: Response;
	try {
		response = await deps.fetch(`${base}${path}`, { ...init, signal: AbortSignal.timeout(timeoutMs) });
	} catch {
		return { ok: false, failure: failure("SERVICE_UNAVAILABLE", "The AO daemon could not be reached.") };
	}
	const body: unknown = await response.json().catch(() => undefined);
	if (response.ok) return { ok: true, body };
	// The daemon's error envelope: { error, code, message, requestId?, details? }.
	const envelope = record(body);
	return {
		ok: false,
		failure: failure(
			text(envelope?.code),
			text(envelope?.message) ?? `The AO daemon answered HTTP ${response.status}.`,
			record(envelope?.details),
		),
	};
}

// What the dialog names and the approval binds to, from LadoPlanResponse.
function planSubject(body: unknown, revisionId: string): PlanSubject | null {
	const plan = record(body);
	const task = record(plan?.task);
	const issue = record(task?.issue);
	const revision = record(plan?.revision);
	if (!plan || !task || !issue || !revision) return null;
	const { latest } = plan;
	const { title, ref } = issue;
	const { id, number: revisionNumber, sha256, valid, taskId } = revision;
	if (
		id !== revisionId ||
		typeof task.id !== "string" ||
		task.id === "" ||
		taskId !== task.id ||
		typeof title !== "string" ||
		typeof ref !== "string" ||
		typeof revisionNumber !== "number" ||
		typeof sha256 !== "string" ||
		!SHA256_HEX.test(sha256) ||
		typeof valid !== "boolean" ||
		typeof latest !== "boolean"
	) {
		return null;
	}
	return { taskId: task.id, title: oneLine(title), issue: oneLine(ref), revision: revisionNumber, sha256, valid, latest };
}

// Whether the task's issue changed since its plan, from LadoTaskViewResponse
// (#134): the current snapshot's hash and what changed, or no-snapshot when
// it changed but the daemon could not read the tracker.
function issueChangesSubject(body: unknown, taskId: string): IssueChangesSubject | null | "no-snapshot" | "unreadable" {
	const view = record(body);
	const changed = view?.issueChangedSincePlan;
	if (record(view?.task)?.id !== taskId || typeof changed !== "boolean") return "unreadable";
	if (!changed) return null;
	const sha256 = view?.issueSnapshotSha256;
	if (typeof sha256 !== "string" || sha256 === "") return "no-snapshot";
	if (!SHA256_HEX.test(sha256)) return "unreadable";
	const changes = record(view?.issueChanges);
	return {
		sha256,
		titleChanged: changes?.titleChanged === true,
		bodyChanged: changes?.bodyChanged === true,
		commentsAdded: recordList(changes?.commentsAdded).length,
		commentsEdited: recordList(changes?.commentsEdited).length,
		commentsRemoved: recordList(changes?.commentsRemoved).length,
	};
}

// What changed in the issue, one line each, as the confirmation names it.
function issueChangeLines(t: Translate, issue: IssueChangesSubject): string {
	const lines = [
		...(issue.titleChanged ? [t("lado.presence.issueChanges.title")] : []),
		...(issue.bodyChanged ? [t("lado.presence.issueChanges.body")] : []),
		...(issue.commentsAdded + issue.commentsEdited + issue.commentsRemoved > 0
			? [
					t("lado.presence.issueChanges.comments", {
						added: issue.commentsAdded,
						edited: issue.commentsEdited,
						removed: issue.commentsRemoved,
					}),
				]
			: []),
	];
	// The daemon says the issue changed but not how: the hash still names it.
	return lines.length > 0 ? lines.join("\n") : "—";
}

// The rule snapshot's hash and what the dialog says about it.
function rulesSubject(body: unknown, taskId: string): RulesSubject | null {
	const effective = record(body);
	const rules = effective?.rules;
	const problems = effective?.problems;
	const sha256 = effective?.snapshotSha256;
	const ceiling = effective?.permissionCeiling;
	if (
		effective?.taskId !== taskId ||
		typeof sha256 !== "string" ||
		!SHA256_HEX.test(sha256) ||
		!isCeilingMode(ceiling) ||
		!Array.isArray(rules) ||
		!Array.isArray(problems)
	) {
		return null;
	}
	return {
		sha256,
		on: rules.filter((rule) => record(rule)?.on === true).length,
		ceiling,
		blocking: problems.filter((problem) => record(problem)?.severity === "blocking").length,
	};
}

// The project's LADO settings, from LadoProjectSettingsResponse.
function projectSettings(body: unknown, projectId: string): LadoPresenceProjectSettings | null {
	const settings = record(body);
	if (
		settings?.projectId !== projectId ||
		typeof settings.ladoMode !== "boolean" ||
		typeof settings.maxConcurrent !== "number"
	) {
		return null;
	}
	return settings as LadoPresenceProjectSettings;
}

// The three worker browser switches, from a request or the daemon's settings (#193).
function browserRoles(value: Record<string, unknown> | null): LadoPresenceBrowserRoles | null {
	const { single, part, integration } = value ?? {};
	if (typeof single !== "boolean" || typeof part !== "boolean" || typeof integration !== "boolean") return null;
	return { single, part, integration };
}

// The Claude in Chrome setting, from LadoClaudeChromeSettingsResponse.
function claudeChromeSettings(body: unknown): LadoPresenceClaudeChromeSettings | null {
	const settings = record(body);
	if (typeof settings?.chatSessions !== "boolean" || typeof settings.ladoWorkers !== "boolean") return null;
	return { chatSessions: settings.chatSessions, ladoWorkers: settings.ladoWorkers };
}

// The completion settings as the daemon answers them (#122).
function completionSettings(body: unknown): LadoPresenceCompletionSettings | null {
	const settings = record(body);
	if (!isCompletionMode(settings?.mode) || typeof settings.parts !== "boolean" || !isCompletionMaxChecks(settings.maxChecks)) {
		return null;
	}
	if (typeof settings.modeSince !== "string") return null;
	return { mode: settings.mode, parts: settings.parts, maxChecks: settings.maxChecks, modeSince: settings.modeSince };
}

// A completion check of the task as the daemon answers it (#122): the daemon's
// whole record, once the fields the confirmation names read right.
function completionCheck(body: unknown, checkId: string, taskId: string): LadoPresenceCompletionCheck | null {
	const check = record(body);
	if (check?.id !== checkId || check.taskId !== taskId) return null;
	if (check.mode !== "observe" && check.mode !== "enforce") return null;
	if (typeof check.state !== "string" || typeof check.role !== "string") return null;
	if (check.partId !== undefined && typeof check.partId !== "string") return null;
	const escalation = check.escalation;
	if (escalation !== undefined && escalation !== "" && !(LADO_COMPLETION_ESCALATIONS as readonly unknown[]).includes(escalation)) {
		return null;
	}
	// A check not judged yet may leave missing out.
	const missing = check.missing ?? [];
	if (!Array.isArray(missing)) return null;
	for (const entry of missing) {
		const item = record(entry);
		if (typeof item?.id !== "string" || typeof item.reason !== "string") return null;
	}
	return { ...check, missing } as LadoPresenceCompletionCheck;
}

function isCompletionMode(value: unknown): value is LadoCompletionMode {
	return typeof value === "string" && (LADO_COMPLETION_MODES as readonly string[]).includes(value);
}

function isCompletionMaxChecks(value: unknown): value is number {
	return (
		typeof value === "number" &&
		Number.isInteger(value) &&
		value >= LADO_COMPLETION_MAX_CHECKS_MIN &&
		value <= LADO_COMPLETION_MAX_CHECKS_MAX
	);
}

// The name the dialog shows, from ProjectGetResponse; a project without one
// shows its id.
function projectName(body: unknown, projectId: string): string | null {
	const project = record(record(body)?.project);
	if (project?.id !== projectId || typeof project.name !== "string") return null;
	return oneLine(project.name) || projectId;
}

// The change's base version and current mode; a missing mode reads as null.
function ceilingSubject(rule: Record<string, unknown>): CeilingSubject | null {
	const { version } = rule;
	if (typeof version !== "number" || !Number.isSafeInteger(version) || version < 1) return null;
	const mode = record(rule.ceiling)?.mode;
	return { rule: rule as LadoPresenceRule, version, mode: isCeilingMode(mode) ? mode : null };
}

// The entries to adopt, each with exactly its tool, kind, name and action;
// null when any is not one the daemon takes.
function setupEntries(value: unknown): LadoPresenceSetupEntry[] | null {
	if (!Array.isArray(value) || value.length === 0 || value.length > MAX_SETUP_ENTRIES) return null;
	const entries: LadoPresenceSetupEntry[] = [];
	for (const item of value) {
		const entry = setupEntry(item);
		if (!entry) return null;
		entries.push(entry);
	}
	return entries;
}

function setupEntry(value: unknown): LadoPresenceSetupEntry | null {
	const entry = record(value);
	const tool = entry?.tool;
	const kind = entry?.kind;
	const name = entry?.name;
	const action = entry?.action;
	if (!isSetupTool(tool) || !isSetupKind(kind) || !isSetupName(name) || (action !== "move" && action !== "keep")) return null;
	return { tool, kind, name, action };
}

function setupEntryKey(entry: LadoPresenceSetupEntry): string {
	return `${entry.tool}\0${entry.kind}\0${entry.name}`;
}

// The entries of a repository split, each with exactly its tool, kind, name,
// action and, when given, instructions' target; null when any is not one the
// daemon takes.
function repoSplitEntries(value: unknown): LadoPresenceRepoSplitEntry[] | null {
	if (!Array.isArray(value) || value.length === 0 || value.length > MAX_SETUP_ENTRIES) return null;
	const entries: LadoPresenceRepoSplitEntry[] = [];
	for (const item of value) {
		const entry = setupEntry(item);
		const target = record(item)?.instructionTarget;
		if (!entry || (target !== undefined && !isInstructionTarget(target))) return null;
		entries.push(target === undefined ? entry : { ...entry, instructionTarget: target });
	}
	return entries;
}

// A count the daemon sends as a number or as the list it counts.
function count(value: unknown): number | null {
	if (Array.isArray(value)) return value.length;
	return typeof value === "number" && Number.isSafeInteger(value) && value >= 0 ? value : null;
}

// The split's dry run (#119). pending is whether the project has a split
// waiting for its pull request or being put back: true, or that split.
function repoSplitSubject(body: unknown): RepoSplitSubject | null {
	const plan = record(body);
	const sha256 = plan?.planSha256;
	const items = count(plan?.items);
	const kept = count(plan?.kept);
	const instructions = plan?.instructions;
	const connectors = plan?.connectors;
	const deletePaths = plan?.deletePaths;
	const editKeys = plan?.editKeys;
	const conflicts = plan?.conflicts ?? [];
	const warnings = plan?.warnings ?? [];
	if (
		!plan ||
		typeof sha256 !== "string" ||
		!SHA256_HEX.test(sha256) ||
		typeof plan.os !== "string" ||
		typeof plan.osVerified !== "boolean" ||
		typeof plan.ladoMode !== "boolean" ||
		typeof plan.repositoryConnected !== "boolean" ||
		items === null ||
		kept === null ||
		!Array.isArray(instructions) ||
		!Array.isArray(connectors) ||
		!Array.isArray(deletePaths) ||
		!Array.isArray(editKeys) ||
		!Array.isArray(conflicts) ||
		!Array.isArray(warnings)
	) {
		return null;
	}
	const moved: RepoSplitSubject["instructions"] = [];
	for (const value of instructions) {
		const entry = record(value);
		const target = entry?.instructionTarget;
		if (typeof entry?.repoPath !== "string" || entry.repoPath === "" || !isInstructionTarget(target)) return null;
		moved.push({ repoPath: entry.repoPath, instructionTarget: target });
	}
	const servers: RepoSplitSubject["connectors"] = [];
	for (const value of connectors) {
		const connector = record(value);
		if (typeof connector?.name !== "string" || typeof connector.key !== "string" || connector.key === "") return null;
		servers.push({ name: connector.name, key: connector.key });
	}
	let notMovable: Record<string, unknown> | null = null;
	for (const value of conflicts) {
		const conflict = record(value);
		if (conflict?.code === "LADO_SETUP_SPLIT_NOT_MOVABLE") notMovable ??= record(conflict.details) ?? {};
	}
	const pending = plan.pending;
	return {
		sha256,
		os: plan.os,
		osVerified: plan.osVerified,
		ladoMode: plan.ladoMode,
		repositoryConnected: plan.repositoryConnected,
		pending: pending === true || record(pending) !== null || (typeof pending === "string" && pending !== ""),
		items,
		kept,
		instructions: moved,
		connectors: servers,
		deletePaths: deletePaths.length,
		editKeys: editKeys.length,
		warnings: warnings.length,
		notMovable,
	};
}

// The entries a revert's dry run names; null unless it is this split's and
// each entry says whether it changed and whether it looks like a secret.
function revertEntries(body: unknown, splitId: string): RevertEntry[] | null {
	const preview = record(body);
	const entries = preview?.entries;
	if (preview?.splitId !== splitId || !Array.isArray(entries)) return null;
	const read: RevertEntry[] = [];
	for (const value of entries) {
		const entry = record(value);
		if (
			!entry ||
			typeof entry.changed !== "boolean" ||
			typeof entry.secretSuspected !== "boolean" ||
			typeof entry.originalSha256 !== "string" ||
			typeof entry.currentSha256 !== "string"
		) {
			return null;
		}
		read.push({
			target: typeof entry.target === "string" ? entry.target : "",
			name: typeof entry.name === "string" ? entry.name : "",
			repoPath: typeof entry.repoPath === "string" ? entry.repoPath : "",
			key: typeof entry.key === "string" ? entry.key : "",
			originalSha256: entry.originalSha256,
			currentSha256: entry.currentSha256,
			changed: entry.changed,
			secretSuspected: entry.secretSuspected,
		});
	}
	return read;
}

// The split an applied split or revert answers with, { applied: true, split }.
function repoSplitView(body: unknown, projectId?: string): LadoPresenceRepoSplit | null {
	const answer = record(body);
	const split = record(answer?.split);
	if (
		answer?.applied !== true ||
		!split ||
		typeof split.id !== "string" ||
		split.id === "" ||
		typeof split.state !== "string" ||
		!Array.isArray(split.entries) ||
		(projectId !== undefined && split.projectId !== projectId)
	) {
		return null;
	}
	return split as LadoPresenceRepoSplit;
}

function isInstructionTarget(value: unknown): value is LadoRepoSplitInstructionTarget {
	return typeof value === "string" && (LADO_REPO_SPLIT_INSTRUCTION_TARGETS as readonly string[]).includes(value);
}

// The adoption's preview: it must name exactly the entries asked for, each
// with its action, and hash them.
function adoptionSubject(body: unknown, entries: readonly LadoPresenceSetupEntry[]): AdoptionSubject | null {
	const preview = record(record(body)?.preview);
	const preconditions = record(preview?.preconditions);
	const sha256 = preview?.planSha256;
	const previewed = preview?.entries;
	const conflicts = preview?.conflicts;
	if (
		!preconditions ||
		typeof sha256 !== "string" ||
		!SHA256_HEX.test(sha256) ||
		!Array.isArray(previewed) ||
		previewed.length !== entries.length ||
		!Array.isArray(conflicts) ||
		typeof preconditions.os !== "string" ||
		!Array.isArray(preconditions.unverified) ||
		!Array.isArray(preconditions.sessions) ||
		!Array.isArray(preconditions.processes)
	) {
		return null;
	}
	const asked = new Map(entries.map((entry) => [setupEntryKey(entry), entry.action]));
	const seen = new Set<string>();
	const moved: Record<SetupTool, number> = { "claude-code": 0, codex: 0 };
	let kept = 0;
	for (const value of previewed) {
		const entry = setupEntry(value);
		const key = entry ? setupEntryKey(entry) : "";
		if (!entry || seen.has(key) || asked.get(key) !== entry.action) return null;
		seen.add(key);
		if (entry.action === "move") moved[entry.tool] += 1;
		else kept += 1;
	}
	let blocking = 0;
	let unmovable: AdoptionSubject["unmovable"] = null;
	for (const value of conflicts) {
		const conflict = record(value);
		if (typeof conflict?.code !== "string" || typeof conflict.severity !== "string") return null;
		if (SETUP_UNMOVABLE[conflict.code]) unmovable ??= { code: conflict.code, details: record(conflict.details) ?? {} };
		else if (conflict.severity === "blocking") blocking += 1;
	}
	return {
		sha256,
		moved,
		kept,
		blocking,
		unmovable,
		os: preconditions.os,
		unverified: preconditions.unverified,
		sessions: preconditions.sessions,
		processes: preconditions.processes,
	};
}

// The adoption a restore names, from LadoSetupAdoptionDetailResponse. An
// adoption interrupted before it recorded its items puts back the originals
// its backup moved. The daemon leaves out the preconditions once nothing can
// be restored.
function restoreSubject(body: unknown, adoptionId: string): RestoreSubject | null {
	const detail = record(body);
	const adoption = record(detail?.adoption);
	const items = detail?.items;
	const backup = detail?.backup;
	const restoredAt = adoption?.restoredAt;
	const createdAt = adoption?.createdAt;
	const preconditions = detail?.preconditions === undefined ? {} : record(detail.preconditions);
	const sessions = preconditions?.sessions ?? [];
	const processes = preconditions?.processes ?? [];
	if (
		adoption?.id !== adoptionId ||
		typeof createdAt !== "string" ||
		!Array.isArray(items) ||
		!Array.isArray(backup) ||
		typeof detail?.backupReadable !== "boolean" ||
		(restoredAt !== undefined && restoredAt !== null && typeof restoredAt !== "string") ||
		!Array.isArray(sessions) ||
		!Array.isArray(processes)
	) {
		return null;
	}
	return {
		items: items.length || backup.filter((entry) => record(entry)?.action === "move").length,
		createdAt,
		restored: typeof restoredAt === "string" && restoredAt !== "",
		backupReadable: detail.backupReadable,
		sessions,
		processes,
	};
}

// The setup change the renderer names: one of the routes whose change can
// need the human, with exactly that route's fields. Reverting drift and
// accepting or revoking a warning never need the human, so they are not taken
// here.
function setupChange(input: unknown): SetupChange | null {
	const request = record(input);
	const body = record(request?.body);
	const method = request?.method;
	const path = request?.path;
	if (!body || typeof path !== "string") return null;
	if (method === "POST" && path === SETUP_ITEMS_PATH) {
		const fields = onlyFields(body, ["tool", "kind", "name", "content"]);
		if (!fields || !isSetupTool(fields.tool) || !isSetupKind(fields.kind) || !isSetupName(fields.name) || !isJSONValue(fields.content)) {
			return null;
		}
		return { op: "create", method, path, body: fields };
	}
	const edited = SETUP_ITEM_PATH.exec(path)?.[1];
	if (method === "PATCH" && edited) {
		const fields = onlyFields(body, ["baseVersion", "content"]);
		if (!fields || !isVersion(fields.baseVersion) || !isJSONValue(fields.content)) return null;
		return { op: "edit", method, path, body: fields, itemId: edited };
	}
	if (method === "DELETE" && edited) {
		if (!onlyFields(body, [])) return null;
		return { op: "delete", method, path, body: {}, itemId: edited };
	}
	if (method === "PUT" && path === SETUP_BINDINGS_PATH) {
		const fields = onlyFields(body, ["itemId", "scope", "scopeId", "state"]);
		if (!fields || typeof fields.itemId !== "string" || !SETUP_ID.test(fields.itemId) || !isBinding(fields)) return null;
		return { op: "binding", method, path, body: fields, itemId: fields.itemId };
	}
	const drifted = SETUP_DRIFT_PATH.exec(path)?.[1];
	if (method === "POST" && drifted) {
		const fields = onlyFields(body, ["action", "sha256"]);
		if (!fields || fields.action !== "keep" || typeof fields.sha256 !== "string" || !SHA256_HEX.test(fields.sha256)) return null;
		return { op: "drift_keep", method, path, body: fields, itemId: drifted };
	}
	return null;
}

// The body's fields in the given order; null when it has any other.
function onlyFields(body: Record<string, unknown>, names: readonly string[]): Record<string, unknown> | null {
	if (Object.keys(body).some((name) => !names.includes(name))) return null;
	const fields: Record<string, unknown> = {};
	for (const name of names) if (body[name] !== undefined) fields[name] = body[name];
	return fields;
}

// A binding the daemon takes: on or off at Global; inherit, force_on or
// force_off for a project's or task's id.
function isBinding(binding: Record<string, unknown>): boolean {
	const { scope, scopeId = "", state } = binding;
	if (typeof scopeId !== "string") return false;
	switch (scope) {
		case "global":
			return (state === "on" || state === "off") && scopeId === "";
		case "project":
			return SCOPED_BINDING_STATES.includes(state) && PROJECT_ID.test(scopeId) && !scopeId.includes("..");
		case "task":
			return SCOPED_BINDING_STATES.includes(state) && SETUP_ID.test(scopeId);
		default:
			return false;
	}
}

// Whether inheriting turns the item on, from LadoSetupItemListResponse: a
// project follows Global, and a task follows its project, which can follow
// Global in turn.
async function inheritedState(
	deps: LadoPresenceDeps,
	change: SetupChange,
): Promise<{ ok: true; on: boolean } | { ok: false; failure: Failure }> {
	const task = change.body.scope === "task";
	const path = `${SETUP_ITEMS_PATH}?${task ? "taskId" : "projectId"}=${encodeURIComponent(String(change.body.scopeId))}`;
	const read = await callDaemon(deps, path, { method: "GET", headers: { accept: "application/json" } });
	if (!read.ok) return read;
	const items = record(read.body)?.items;
	const item = Array.isArray(items) ? items.map(record).find((value) => value?.itemId === change.itemId) : undefined;
	const global = item?.global;
	const project = item?.project;
	if ((global !== "on" && global !== "off") || (task && !SCOPED_BINDING_STATES.includes(project))) {
		return { ok: false, failure: failure(ANSWER_UNREADABLE, "The AO daemon's answer about where this item applies could not be read.") };
	}
	if (task && project !== "inherit") return { ok: true, on: project === "force_on" };
	return { ok: true, on: global === "on" };
}

// The preview of the change: about the item the request names, by the op the
// route makes, and hashed.
function changeSubject(body: unknown, change: SetupChange): ChangeSubject | null {
	const result = record(body);
	const item = record(result?.item);
	const sha256 = result?.changeSha256;
	const needsPresence = result?.needsPresence;
	const tool = item?.tool;
	const kind = item?.kind;
	const name = item?.name;
	const text = record(result?.after)?.text;
	const added = result?.conflictsAdded;
	if (
		!Array.isArray(added) ||
		result?.op !== change.op ||
		result.applied !== false ||
		typeof sha256 !== "string" ||
		!SHA256_HEX.test(sha256) ||
		typeof needsPresence !== "boolean" ||
		!isSetupTool(tool) ||
		!isSetupKind(kind) ||
		typeof name !== "string"
	) {
		return null;
	}
	const named =
		change.op === "create"
			? tool === change.body.tool && kind === change.body.kind && name === change.body.name
			: item?.id === change.itemId;
	if (!named) return null;
	return {
		sha256,
		needsPresence,
		tool,
		kind,
		name: oneLine(name),
		content: typeof text === "string" ? excerpt(text) : "",
		blocking: added.filter((conflict) => record(conflict)?.severity === "blocking").length,
	};
}

// A rule's operation mode, name, base version and what it observed, from
// LadoRuleResponse (#124); a count the daemon left out reads as 0.
function operationSubject(rule: Record<string, unknown>): OperationSubject | null {
	const { version, operation, name } = rule;
	if (!isVersion(version) || !isRuleOperation(operation)) return null;
	return {
		rule: rule as LadoPresenceRule,
		version,
		mode: operation,
		name: typeof name === "string" ? name : "",
		runs: observedCount(rule.observedRuns),
		heads: observedCount(rule.observedHeads),
	};
}

function observedCount(value: unknown): number {
	return typeof value === "number" && Number.isSafeInteger(value) && value >= 0 ? value : 0;
}

function isRuleOperation(value: unknown): value is LadoRuleOperation {
	return typeof value === "string" && (LADO_RULE_OPERATIONS as readonly string[]).includes(value);
}

// The protected paths' globs and the change's base version, from the rule's
// LadoRuleResponse; a rule without paths has none yet.
function pathsSubject(rule: Record<string, unknown>): PathsSubject | null {
	const { version } = rule;
	if (!isVersion(version)) return null;
	const globs = rule.paths === undefined ? [] : record(rule.paths)?.globs;
	if (!isStringList(globs)) return null;
	return { rule: rule as LadoPresenceRule, version, globs };
}

// The globs as the daemon keeps them: trimmed, 1 to 50 of them. A glob with
// a control or direction character could fake the dialog's other lines, and
// the daemon refuses it as no path anyway. The details are the daemon's.
function protectedGlobs(value: unknown): { ok: true; globs: string[] } | { ok: false; details: { index: number; reason: string } } {
	if (!Array.isArray(value) || value.length === 0) return { ok: false, details: { index: 0, reason: "required" } };
	if (value.length > MAX_PROTECTED_PATHS) return { ok: false, details: { index: MAX_PROTECTED_PATHS, reason: "too_many" } };
	const globs: string[] = [];
	for (const [index, glob] of value.entries()) {
		if (typeof glob !== "string" || glob.trim() === "") return { ok: false, details: { index, reason: "required" } };
		if (UNSAFE_CHAR.test(glob)) return { ok: false, details: { index, reason: "invalid" } };
		globs.push(glob.trim());
	}
	return { ok: true, globs };
}

// The commands as the daemon takes them (backend/internal/domain
// ValidateLadoCheckCommands), each with exactly its name and command, or the
// first problem with the details the daemon would send.
type CheckCommandProblem = { index: number; field: string; reason: string; position?: number; character?: string };

function checkCommands(value: unknown): { ok: true; commands: LadoPresenceCheckCommand[] } | { ok: false; details: CheckCommandProblem } {
	if (!Array.isArray(value)) return { ok: false, details: { index: 0, field: "", reason: "invalid" } };
	if (value.length > MAX_CHECK_COMMANDS) return { ok: false, details: { index: MAX_CHECK_COMMANDS, field: "", reason: "too_many" } };
	const commands: LadoPresenceCheckCommand[] = [];
	for (const [index, item] of value.entries()) {
		const entry = record(item);
		const { name, command } = entry ?? {};
		const problem = (field: string, reason: string) => ({ ok: false as const, details: { index, field, reason } });
		if (typeof name !== "string" || name === "") return problem("name", "required");
		if (Array.from(name).length > MAX_CHECK_NAME) return problem("name", "too_long");
		if (!CHECK_NAME.test(name)) return problem("name", "invalid");
		if (commands.some((earlier) => earlier.name.toLowerCase() === name.toLowerCase())) return problem("name", "duplicate");
		if (typeof command !== "string" || command.trim() === "") return problem("command", "required");
		const characters = Array.from(command);
		if (characters.length > MAX_CHECK_COMMAND) return problem("command", "too_long");
		const at = characters.findIndex((character) => COMMAND_CONTROL.test(character) || COMMAND_BIDI.test(character));
		if (at >= 0) {
			const character = characters[at] ?? "";
			const reason = COMMAND_BIDI.test(character) ? "bidi_control" : "control_character";
			const codePoint = `U+${(character.codePointAt(0) ?? 0).toString(16).toUpperCase().padStart(4, "0")}`;
			return { ok: false, details: { index, field: "command", reason, position: at + 1, character: codePoint } };
		}
		commands.push({ name, command });
	}
	return { ok: true, commands };
}

// What a change of the check commands does: one line for each command added
// or changed, with all the command runs as it runs it (checkCommands refused
// the characters that could fake a line), one for each removed, and the
// order they run in when that changes.
function checkChangeLines(
	t: Translate,
	from: readonly LadoPresenceCheckCommand[],
	to: readonly LadoPresenceCheckCommand[],
): string[] {
	const before = new Map(from.map((entry) => [entry.name, entry.command]));
	const after = new Set(to.map((entry) => entry.name));
	const lines: string[] = [];
	for (const { name, command } of to) {
		const old = before.get(name);
		if (old === undefined) lines.push(t("lado.presence.checks.added", { name, command }));
		else if (old !== command) lines.push(t("lado.presence.checks.changed", { name, command }));
	}
	for (const { name } of from) if (!after.has(name)) lines.push(t("lado.presence.checks.removed", { name }));
	const kept = to.filter((entry) => before.has(entry.name)).map((entry) => entry.name);
	const was = from.filter((entry) => after.has(entry.name)).map((entry) => entry.name);
	if (kept.join("\0") !== was.join("\0")) {
		lines.push(t("lado.presence.checks.order", { names: to.map((entry) => entry.name).join(", ") }));
	}
	return lines;
}

// The run an integration names, from LadoExecutionResponse: its task's title
// and its open pull requests, each with whether its head is approved
// already. A run that tracks several pull requests (#64) lists them in
// trackedPrs; an older daemon sends its one PR alone. A merged or closed pull
// request has nothing left to integrate.
function integrationRun(body: unknown, sessionId: string): IntegrationRun | null {
	const run = record(body);
	const task = record(run?.task);
	if (run?.sessionId !== sessionId || typeof task?.title !== "string") return null;
	const title = oneLine(task.title);
	if (run.trackedPrs !== undefined) {
		if (!Array.isArray(run.trackedPrs)) return null;
		const tracked: (IntegrationPR & { position: number; open: boolean })[] = [];
		for (const value of run.trackedPrs) {
			const entry = record(value);
			const parsed = entry ? integrationPR(entry) : null;
			const integration = record(entry?.integration);
			const { position, repo } = entry ?? {};
			if (!parsed || typeof position !== "number" || typeof repo !== "string" || typeof integration?.headApproved !== "boolean") return null;
			tracked.push({ ...parsed.pr, repo: oneLine(repo), approved: integration.headApproved, position, open: parsed.open });
		}
		tracked.sort((a, b) => a.position - b.position);
		const prs = tracked.filter((pr) => pr.open).map(({ position: _position, open: _open, ...pr }) => pr);
		return { title, prs };
	}
	const pr = run.pr === undefined ? null : record(run.pr);
	const integration = run.integration === undefined ? null : record(run.integration);
	if ((run.pr !== undefined && !pr) || (run.integration !== undefined && typeof integration?.headSha !== "string")) return null;
	const approvedHead = typeof integration?.headSha === "string" ? integration.headSha.toLowerCase() : "";
	if (!pr) return { title, prs: [] };
	const parsed = integrationPR(pr);
	if (!parsed) return null;
	if (!parsed.open) return { title, prs: [] };
	return { title, prs: [{ ...parsed.pr, approved: approvedHead !== "" && approvedHead === parsed.pr.headSha }] };
}

// One pull request of a run, from LadoExecutionPRResponse or
// LadoExecutionTrackedPRResponse, and whether it is still open.
function integrationPR(pr: Record<string, unknown>): { pr: Omit<IntegrationPR, "approved">; open: boolean } | null {
	const { number, url, merged, closed, headSha = "", targetBranch = "" } = pr;
	if (
		typeof number !== "number" ||
		typeof url !== "string" ||
		url === "" ||
		typeof merged !== "boolean" ||
		typeof closed !== "boolean" ||
		typeof headSha !== "string" ||
		typeof targetBranch !== "string"
	) {
		return null;
	}
	return { pr: { number, url, headSha: headSha.toLowerCase(), branch: oneLine(targetBranch), repo: "" }, open: !merged && !closed };
}

// The dry run of several pull requests, from LadoIntegrationApproveResponse's
// prs: one verification for each pull request asked for, in their order.
function verifiedSubjects(body: unknown, prs: readonly IntegrationPR[]): VerifiedSubject[] | null {
	const answers = record(body)?.prs;
	if (!Array.isArray(answers) || answers.length !== prs.length) return null;
	const verified: VerifiedSubject[] = [];
	for (const pr of prs) {
		const matching = answers.filter((answer) => record(answer)?.prUrl === pr.url);
		if (matching.length !== 1) return null;
		const one = verifiedSubject(matching[0], pr);
		if (!one) return null;
		verified.push(one);
	}
	return verified;
}

// The dry run's verification, from LadoIntegrationApproveResponse: about the
// pull request and head asked for, hashed, with its items in order and the
// codes to acknowledge.
function verifiedSubject(body: unknown, pr: { url: string; headSha: string }): VerifiedSubject | null {
	const answer = record(body);
	const verification = record(answer?.verification);
	const sha256 = answer?.verificationSha256;
	const confirmed = answer?.confirm;
	const items = verification?.items;
	const outcome = verification?.outcome;
	const headSha = verification?.headSha;
	if (
		!verification ||
		typeof sha256 !== "string" ||
		!SHA256_HEX.test(sha256) ||
		!isStringList(confirmed) ||
		!Array.isArray(items) ||
		verification.prUrl !== pr.url ||
		typeof headSha !== "string" ||
		headSha.toLowerCase() !== pr.headSha ||
		(outcome !== "pass" && outcome !== "wait" && outcome !== "fail" && outcome !== "confirm")
	) {
		return null;
	}
	const parsed: VerifyItem[] = [];
	for (const value of items) {
		const item = record(value);
		if (typeof item?.kind !== "string" || typeof item.outcome !== "string") return null;
		parsed.push({ kind: item.kind, outcome: item.outcome, code: text(item.code) ?? "", details: record(item.details) ?? {} });
	}
	// What holds the approval back, in the items' order, as the daemon names it.
	const held = parsed.filter((item) => item.outcome === "wait" || item.outcome === "fail").map((item) => item.code || "verifying");
	const reasons = held.length > 0 ? [...new Set(held)] : [text(verification.reason) ?? "verifying"];
	return { prUrl: pr.url, headSha, sha256, outcome, confirm: confirmed, reasons, items: parsed };
}

// The integration's confirmation: the task, the planned skills not read
// (#236), the head, how many items passed, one line for each thing to
// confirm, and what happens next. Each line is cleaned on its own.
function integrationDetail(t: Translate, task: string, skills: readonly string[], verified: VerifiedSubject, excerpts: DbExcerpts): string {
	const lines = [t("lado.presence.integration.task", { task }), ...skills, ...headLines(t, verified, excerpts)];
	return [lines.join("\n"), nextLines(t, [verified], false)].join("\n\n");
}

// The confirmation of a task's pull requests approved together: the task
// with the planned skills not read (#236), one line for the run, then each
// pull request with its repository, target, head and what to confirm about
// it, then what happens next.
function integrationsDetail(
	t: Translate,
	run: IntegrationRun,
	skills: readonly string[],
	verified: readonly VerifiedSubject[],
	excerpts: DbExcerpts,
): string {
	const blocks = [[t("lado.presence.integration.task", { task: run.title }), ...skills].join("\n")];
	verified.forEach((one, index) => {
		const pr = run.prs[index]!;
		blocks.push(
			[
				t("lado.presence.integration.prLine", {
					number: pr.number,
					repo: excerpt(pr.repo, MAX_EXAMPLE_CHARS) || "—",
					branch: excerpt(pr.branch, MAX_EXAMPLE_CHARS) || "—",
				}),
				...headLines(t, one, excerpts),
				...(pr.approved ? [t("lado.presence.integration.approvedAlready")] : []),
			].join("\n"),
		);
	});
	return [...blocks, nextLines(t, verified, true)].join("\n\n");
}

// The head, how many of its items passed, the SQL files the approval signs
// with their phase and first lines, and one line for each to confirm.
function headLines(t: Translate, verified: VerifiedSubject, excerpts: DbExcerpts): string[] {
	const counted = verified.items.filter((item) => item.outcome !== "info");
	return [
		t("lado.presence.integration.head", { head: verified.headSha.slice(0, 12) }),
		t("lado.presence.integration.passed", {
			passed: counted.filter((item) => item.outcome === "pass").length,
			total: counted.length,
		}),
		...dbFileLines(t, verified, excerpts),
		...runEvidenceLine(t, verified),
		...verified.items.filter((item) => item.outcome === "confirm").map((item) => confirmLine(t, item)),
	];
}

// LADO fork: the run evidence the worker reported for the head (#123), from
// the evidence item's details.run, in one line marked as the worker's
// report. The worker's words are cut to one cleaned line. A record from
// before LADO read it, or a state LADO does not name, gets no line; it is
// information only and holds nothing back.
function runEvidenceLine(t: Translate, verified: VerifiedSubject): string[] {
	const run = record(verified.items.find((item) => item.kind === "evidence")?.details.run);
	if (!run) return [];
	const words = (value: unknown) => (typeof value === "string" ? excerpt(value, MAX_EXAMPLE_CHARS) : "");
	const count = (value: unknown) => (Array.isArray(value) ? value.length : 0);
	const reason = words(run.reason);
	switch (run.state) {
		case "present":
			return [
				t("lado.presence.integration.runEvidencePresent", {
					skill: words(run.skill) || "—",
					steps: count(run.steps),
					artifacts: count(run.artifacts),
				}),
			];
		case "none":
			return [reason ? t("lado.presence.integration.runEvidenceNoneReason", { reason }) : t("lado.presence.integration.runEvidenceNone")];
		case "not_applicable":
			return [
				reason
					? t("lado.presence.integration.runEvidenceNotApplicableReason", { reason })
					: t("lado.presence.integration.runEvidenceNotApplicable"),
			];
		default:
			return [];
	}
}

// The SQL files a head's db_changes item names (#97), each with its phase and
// up to three of its first lines; the approval signs their blobs.
function dbFileLines(t: Translate, verified: VerifiedSubject, excerpts: DbExcerpts): string[] {
	const files = dbFiles(verified);
	const lines: string[] = [];
	for (const file of files.slice(0, MAX_DB_FILES_SHOWN)) {
		const key = file.phase === "after_deploy" ? "lado.presence.integration.dbFileAfterDeploy" : "lado.presence.integration.dbFilePreMerge";
		lines.push(t(key, { path: excerpt(file.path, MAX_EXAMPLE_CHARS) }));
		for (const line of excerpts.get(dbExcerptKey(verified.prUrl, file.blobSha)) ?? []) lines.push(`    ${line}`);
	}
	if (files.length > MAX_DB_FILES_SHOWN) lines.push(t("lado.presence.integration.dbMore", { count: files.length - MAX_DB_FILES_SHOWN }));
	return lines;
}

// The SQL files of a head's db_changes item, in the item's order (paths in
// byte order); none when the head's repository has no settings on.
function dbFiles(verified: VerifiedSubject): DbFileRef[] {
	const item = verified.items.find((one) => one.kind === "db_changes");
	return item ? dbFileRefs(item.details.files) : [];
}

function dbFileRefs(value: unknown): DbFileRef[] {
	const files: DbFileRef[] = [];
	for (const entry of recordList(value)) {
		const { path, blobSha, phase } = entry;
		if (typeof path === "string" && path !== "" && typeof blobSha === "string" && blobSha !== "" && isDbPhase(phase)) {
			files.push({ path, blobSha, phase });
		}
	}
	return files;
}

function dbExcerptKey(prUrl: string, blobSha: string): string {
	return `${prUrl}\n${blobSha}`;
}

// The first lines of the first SQL files the heads name, read from the
// daemon by their blobs, so the confirmation quotes what the approval signs.
// A file the daemon does not serve is named without its lines.
async function dbExcerpts(deps: LadoPresenceDeps, sessionId: string, verified: readonly VerifiedSubject[]): Promise<DbExcerpts> {
	const excerpts: DbExcerpts = new Map();
	const wanted = verified
		.flatMap((one) => dbFiles(one).slice(0, MAX_DB_FILES_SHOWN).map((file) => ({ prUrl: one.prUrl, file })))
		.slice(0, MAX_DB_EXCERPT_FILES);
	for (const { prUrl, file } of wanted) {
		const query = new URLSearchParams({ prUrl, blobSha: file.blobSha });
		const path = `/api/v1/lado/executions/${encodeURIComponent(sessionId)}/db-changes/file?${query.toString()}`;
		const read = await callDaemon(deps, path, { method: "GET", headers: { accept: "application/json" } });
		const content = read.ok ? record(read.body) : null;
		if (content?.blobSha !== file.blobSha || typeof content.content !== "string") continue;
		const lines = content.content
			.split(/\r?\n/)
			.map((line) => excerpt(line, MAX_EXAMPLE_CHARS))
			.filter((line) => line !== "")
			.slice(0, MAX_DB_EXCERPT_LINES);
		excerpts.set(dbExcerptKey(prUrl, file.blobSha), lines);
	}
	return excerpts;
}

// LADO fork: the planned skills the run's sessions did not read, and those
// LADO could not confirm they read (#236), from the skill-use answer, which
// names every session of the run's plan approval: parts and the integration
// worker too. A skill read in one session and not in another counts as not
// read. Skills a worker read beyond the plan are not named; the run's
// verification block shows them. Null when the daemon did not answer or its
// answer could not be read: the line says so, and the approval goes on.
async function skillUse(deps: LadoPresenceDeps, sessionId: string): Promise<SkillUseNames | null> {
	const path = `/api/v1/lado/executions/${encodeURIComponent(sessionId)}/skill-use`;
	const read = await callDaemon(deps, path, { method: "GET", headers: { accept: "application/json" } });
	const sessions = read.ok ? record(read.body)?.sessions : undefined;
	if (!Array.isArray(sessions)) return null;
	const notRead = new Set<string>();
	const unconfirmed = new Set<string>();
	for (const session of sessions) {
		const skills = record(session)?.skills;
		if (skills !== undefined && skills !== null && !Array.isArray(skills)) return null;
		for (const skill of recordList(skills)) {
			const name = typeof skill.name === "string" ? excerpt(skill.name, MAX_EXAMPLE_CHARS) : "";
			if (name === "") continue;
			if (skill.state === "not_read") notRead.add(name);
			else if (skill.state === "unconfirmed") unconfirmed.add(name);
		}
	}
	return { notRead: [...notRead], unconfirmed: [...unconfirmed].filter((name) => !notRead.has(name)) };
}

// The skills' one line in the confirmation; none when every planned skill
// was read or the plan named none. The dialog is short on Linux, so a run
// gets one line however many skills it names: up to three names of each
// kind, then how many more.
function skillUseLines(t: Translate, use: SkillUseNames | null): string[] {
	if (!use) return [t("lado.presence.integration.skillsLoadFailed")];
	const names = (values: readonly string[]) => {
		const shown = values.slice(0, MAX_EXAMPLES).join(", ");
		return values.length > MAX_EXAMPLES ? t("lado.presence.integration.skillsMore", { names: shown, more: values.length - MAX_EXAMPLES }) : shown;
	};
	if (use.notRead.length > 0 && use.unconfirmed.length > 0) {
		return [
			t("lado.presence.integration.skillsNotReadAndUnconfirmed", { notRead: names(use.notRead), unconfirmed: names(use.unconfirmed) }),
		];
	}
	if (use.notRead.length > 0) return [t("lado.presence.integration.skillsNotRead", { names: names(use.notRead) })];
	if (use.unconfirmed.length > 0) return [t("lado.presence.integration.skillsUnconfirmed", { names: names(use.unconfirmed) })];
	return [];
}

// What happens next. LADO posts its status on GitHub and GitLab (#21); a
// record from before that names GitLab's protection unprotected_gitlab, and
// such a head gets no status. A branch whose rules do not require the status
// lets a pull request merge without the approval, which LADO only notices.
//
// A head with pre-merge SQL makes the approval apply it and LADO merge the
// run's pull requests itself (ADR 0013, #97); after-deploy SQL waits for the
// developer's button after the merge.
function nextLines(t: Translate, verified: readonly VerifiedSubject[], many: boolean): string {
	const protections = verified.map((one) => one.items.find((item) => item.kind === "protection"));
	// Rules LADO could not read may well protect the branch (U4 of #15).
	const unprotected = protections.some((protection) => protection?.code === "unprotected" || protection?.code === "unprotected_gitlab");
	const posts = protections.some((protection) => protection?.code !== "unprotected_gitlab");
	const files = verified.flatMap(dbFiles);
	const preMerge = files.some((file) => file.phase === "pre_merge");
	const afterDeploy = files.some((file) => file.phase === "after_deploy");
	const status = preMerge
		? [t(many ? "lado.presence.integration.nextDbChangesMany" : "lado.presence.integration.nextDbChanges")]
		: posts
			? [t(many ? "lado.presence.integration.nextStatusMany" : "lado.presence.integration.nextStatus")]
			: [];
	const next = [
		...status,
		...(afterDeploy ? [t("lado.presence.integration.nextAfterDeploy")] : []),
		...(unprotected ? [t(many ? "lado.presence.integration.nextUnprotectedMany" : "lado.presence.integration.nextUnprotected")] : []),
	];
	return next.join(" ");
}

// One thing to confirm, with how many there are and up to three examples.
function confirmLine(t: Translate, item: VerifyItem): string {
	const { details } = item;
	switch (item.code) {
		case "outside_plan": {
			const paths = stringList(details.outsidePlan);
			const count = typeof details.outsideCount === "number" ? details.outsideCount : paths.length;
			return t("lado.presence.integration.outsidePlan", { count, examples: examples(paths, count) });
		}
		case "commit_messages_unclear": {
			const commits = recordList(details.commits)
				.filter((commit) => commit.result === "unclear" || commit.result === "body_unclear")
				.map((commit) => `${String(commit.sha ?? "").slice(0, 7)} ${String(commit.subject ?? "")}`);
			const title = record(details.prTitle);
			if (title?.result === "unclear") commits.push(t("lado.presence.integration.prTitle", { title: String(title.text ?? "") }));
			return t("lado.presence.integration.commitsUnclear", { count: commits.length, examples: examples(commits, commits.length) });
		}
		case "base_moved": {
			const moved = recordList(details.moved).map((entry) => `${String(entry.commit ?? "").slice(0, 7)} ${String(entry.subject ?? "")}`);
			return t("lado.presence.integration.baseMoved", { count: moved.length, examples: examples(moved, moved.length) });
		}
		case "reflog_off":
			return t("lado.presence.integration.reflogOff", { branch: excerpt(String(details.branch ?? ""), MAX_EXAMPLE_CHARS) });
		case "already_on_base":
			return t("lado.presence.integration.alreadyOnBase", { branch: excerpt(String(details.branch ?? ""), MAX_EXAMPLE_CHARS) });
		case "base_deleted":
			return t("lado.presence.integration.baseDeleted", {
				branch: excerpt(String(details.branch ?? ""), MAX_EXAMPLE_CHARS),
				commit: excerpt(String(details.dispatchCommit ?? ""), MAX_EXAMPLE_CHARS).slice(0, 7),
			});
		case "base_advanced":
			return t("lado.presence.integration.baseAdvanced", {
				branch: excerpt(String(details.branch ?? ""), MAX_EXAMPLE_CHARS),
				commit: excerpt(String(details.advancedTip ?? ""), MAX_EXAMPLE_CHARS).slice(0, 7),
			});
		case "base_not_default": {
			// The PR is in another repository than its issue (#59).
			const branch = excerpt(String(details.branch ?? ""), MAX_EXAMPLE_CHARS);
			return t("lado.presence.integration.baseNotDefault", {
				branch,
				dispatchBranch: excerpt(String(details.dispatchBranch ?? ""), MAX_EXAMPLE_CHARS) || branch,
				defaultBranch: excerpt(String(details.defaultBranch ?? ""), MAX_EXAMPLE_CHARS),
			});
		}
		case "unprotected": {
			// The parts by name, as the run panel names them (U1 of #15).
			const missing = stringList(details.missing);
			const line = t("lado.presence.integration.unprotected", {
				count: missing.length,
				examples: examples(
					missing.map((part) => protectionPart(t, part)),
					missing.length,
				),
			});
			// A check from one app only cannot be LADO's status (Q3 of #15).
			return missing.includes(ANY_SOURCE_PART) ? `${line}\n${t("lado.presence.integration.anySource")}` : line;
		}
		case "protection_unknown":
			return t("lado.presence.integration.protectionUnknown", {
				error: excerpt(String(details.error || details.errorClass || ""), MAX_EXAMPLE_CHARS),
			});
		case "unprotected_gitlab":
			return t("lado.presence.integration.unprotectedGitlab");
		case "review_inconclusive":
			return t("lado.presence.integration.reviewInconclusive", { count: typeof details.rounds === "number" ? details.rounds : 0 });
		case "part_review_unapproved": {
			// Parts merged without their reviewer's approval: the integration
			// worker fixed the findings, or the reviewer failed (#106).
			const parts = recordList(details.parts).flatMap((entry) => {
				const state = PART_REVIEW_STATES[String(entry.state ?? "")];
				return state ? [`${String(entry.part ?? "")} (${t(state)})`] : [];
			});
			return t("lado.presence.integration.partReviewUnapproved", { count: parts.length, examples: examples(parts, parts.length) });
		}
		case "no_tests":
			return t("lado.presence.integration.noTests");
		case "db_change_applied_modified": {
			// An applied SQL file the head changes or deletes (#97).
			const paths = recordList(details.modified).map((entry) => String(entry.path ?? ""));
			return t("lado.presence.integration.dbAppliedModified", { count: paths.length, examples: examples(paths, paths.length) });
		}
		case "db_change_unplanned":
			return t("lado.presence.integration.dbUnplanned");
		case "rule_block_limit":
			// A rule blocked the run's pull request again after the worker was
			// asked to fix it, so the developer decides (#124).
			return t("lado.presence.integration.ruleBlockLimit", {
				limit: typeof details.blockLimit === "number" && Number.isSafeInteger(details.blockLimit) ? details.blockLimit : 0,
			});
		default:
			// A code from a newer daemon still names what is acknowledged.
			return t("lado.presence.integration.otherCode", { code: excerpt(item.code, MAX_EXAMPLE_CHARS) });
	}
}

// The states of a part merged without its reviewer's approval (#106).
const PART_REVIEW_STATES: Partial<Record<string, PresenceMessageKey>> = {
	handed_off: "lado.partReview.state.handedOff",
	failed: "lado.partReview.state.failed",
};

// What a base branch's rules lack, as the daemon names it (ladoverify
// MissingProtection), by the words the app shows it with.
const ANY_SOURCE_PART = "required_status_checks:lado/integration:any_source";
const PROTECTION_PARTS: Partial<Record<string, PresenceMessageKey>> = {
	pull_request: "lado.protection.part.pullRequest",
	"required_status_checks:lado/integration": "lado.protection.part.integrationCheck",
	[ANY_SOURCE_PART]: "lado.protection.part.integrationCheckSource",
	non_fast_forward: "lado.protection.part.nonFastForward",
	deletion: "lado.protection.part.deletion",
	// A GitLab base branch's protection and project settings (#21).
	protected_branch: "lado.protection.part.protectedBranch",
	push_access: "lado.protection.part.pushAccess",
	force_push: "lado.protection.part.forcePush",
	pipeline_must_succeed: "lado.protection.part.pipelineMustSucceed",
	skipped_pipeline: "lado.protection.part.skippedPipeline",
	integration_status: "lado.protection.part.integrationStatus",
};

// A part from a newer daemon reads as the daemon names it.
function protectionPart(t: Translate, part: string): string {
	const key = PROTECTION_PARTS[part];
	return key ? t(key) : part;
}

// Up to three values as one line, each cleaned on its own; "…" says more exist.
function examples(values: readonly string[], count: number): string {
	const shown = values.slice(0, MAX_EXAMPLES).map((value) => excerpt(value, MAX_EXAMPLE_CHARS));
	return count > shown.length ? `${shown.join(", ")}, …` : shown.join(", ");
}

// A settings change the renderer asks for, checked as the daemon checks it
// where the dialog depends on it: the lists' sizes, one line of a command
// and of each path, the secret names' form, and values that are one line.
function dbSettingsChange(
	request: Record<string, unknown> | null,
): { ok: true; change: DbSettingsChange } | { ok: false; problem: { field: string; reason: string } } {
	const bad = (field: string, reason = "invalid") => ({ ok: false as const, problem: { field, reason } });
	const { repo, enabled, paths, command, timeoutMinutes = 0, secretNames, secrets } = request ?? {};
	if (typeof repo !== "string" || repo.length > MAX_DB_TEXT || UNSAFE_CHAR.test(repo)) return bad("repo");
	if (typeof enabled !== "boolean") return bad("enabled");
	if (!isStringList(paths)) return bad("paths");
	if (paths.length > MAX_DB_PATHS) return bad("paths", "too_many");
	const pathAt = paths.findIndex((path) => path === "" || path.length > MAX_DB_TEXT || UNSAFE_CHAR.test(path));
	if (pathAt >= 0) return bad(`paths[${pathAt}]`);
	if (typeof command !== "string") return bad("command");
	const line = command.trim();
	if (Array.from(line).length > MAX_DB_COMMAND) return bad("command", "too_long");
	if (COMMAND_CONTROL.test(line)) return bad("command", "control");
	if (COMMAND_BIDI.test(line)) return bad("command", "bidi");
	if (typeof timeoutMinutes !== "number" || !Number.isInteger(timeoutMinutes) || timeoutMinutes < 0 || timeoutMinutes > MAX_DB_TIMEOUT_MINUTES) {
		return bad("timeoutMinutes", "out_of_range");
	}
	if (!isStringList(secretNames)) return bad("secretNames");
	if (secretNames.length > MAX_DB_SECRETS) return bad("secretNames", "too_many");
	const nameAt = secretNames.findIndex((name) => !DB_SECRET_NAME.test(name));
	if (nameAt >= 0) return bad(`secretNames[${nameAt}]`);
	const update = secrets === undefined ? {} : record(secrets);
	if (!update) return bad("secrets");
	const set = update.set === undefined ? {} : record(update.set);
	const remove = update.remove === undefined ? [] : update.remove;
	if (!set) return bad("secrets.set");
	if (!isStringList(remove) || remove.some((name) => !DB_SECRET_NAME.test(name))) return bad("secrets.remove");
	const values: Record<string, string> = {};
	for (const name of Object.keys(set).sort()) {
		const value = set[name];
		const field = `secrets.set.${name}`;
		if (!secretNames.includes(name) || remove.includes(name)) return bad(field);
		if (typeof value !== "string" || value === "") return bad(field, "required");
		if (Buffer.byteLength(value, "utf8") > MAX_DB_SECRET_VALUE_BYTES) return bad(field, "too_long");
		if (/[\u0000\r\n]/.test(value)) return bad(field, "control");
		values[name] = value;
	}
	return {
		ok: true,
		change: {
			repo,
			enabled,
			paths: [...paths],
			command: line,
			timeoutMinutes,
			secretNames: [...secretNames],
			secrets: { set: values, remove: [...new Set(remove)] },
		},
	};
}

// What a settings change changes, one line each, in the settings' order; a
// secret's value is never named, only that it is set. None when nothing
// changes.
function dbSettingsLines(t: Translate, current: DbRepoSettings, next: DbSettingsChange): string[] {
	const lines: string[] = [];
	const list = (values: readonly string[]) => (values.length > 0 ? values.map((value) => excerpt(value, MAX_EXAMPLE_CHARS)).join(", ") : "—");
	const pathsChanged = !sameList(current.paths, next.paths);
	if (next.enabled && !current.enabled) lines.push(t("lado.presence.dbChanges.turnOn"));
	if (!next.enabled && current.enabled) lines.push(t("lado.presence.dbChanges.turnOff"));
	if (pathsChanged) lines.push(t("lado.presence.dbChanges.paths", { from: list(current.paths), to: list(next.paths) }));
	if (current.command !== next.command) {
		// The command is not cut: the dialog shows all it runs.
		lines.push(t("lado.presence.dbChanges.command", { from: oneLine(current.command) || "—", to: next.command || "—" }));
	}
	const minutes = (value: number) => value || DB_DEFAULT_TIMEOUT_MINUTES;
	if (minutes(current.timeoutMinutes) !== minutes(next.timeoutMinutes)) {
		lines.push(t("lado.presence.dbChanges.timeout", { from: minutes(current.timeoutMinutes), to: minutes(next.timeoutMinutes) }));
	}
	const added = next.secretNames.filter((name) => !current.secretNames.includes(name));
	const dropped = current.secretNames.filter((name) => !next.secretNames.includes(name));
	if (added.length > 0) lines.push(t("lado.presence.dbChanges.secretNamesAdded", { names: list(added) }));
	if (dropped.length > 0) lines.push(t("lado.presence.dbChanges.secretNamesRemoved", { names: list(dropped) }));
	const set = Object.keys(next.secrets.set);
	if (set.length > 0) lines.push(t("lado.presence.dbChanges.secretsSet", { names: list(set) }));
	const removed = next.secrets.remove.filter((name) => current.storedSecretNames.includes(name) && !dropped.includes(name));
	if (removed.length > 0) lines.push(t("lado.presence.dbChanges.secretsRemoved", { names: list(removed) }));
	// Turning on, or changing the paths while on, records the default
	// branch's matching files as applied.
	if (next.enabled && (!current.enabled || pathsChanged)) lines.push(t("lado.presence.dbChanges.baseline"));
	return lines;
}

// The confirmation of applying a pull request's SQL: the pull request, its
// repository and head, each file with whether it runs, and what happens next.
function dbApplyDetail(t: Translate, pr: DbPRView, files: readonly DbFileView[], trigger: string, mergeOnly: boolean): string {
	const head = [
		t("lado.presence.dbApply.pr", { url: excerpt(pr.prUrl, MAX_DB_TEXT) }),
		...(pr.repo ? [t("lado.presence.dbApply.repo", { repo: excerpt(pr.repo, MAX_EXAMPLE_CHARS) })] : []),
		t("lado.presence.integration.head", { head: pr.headSha.slice(0, 12) }),
	];
	const lines = files.slice(0, MAX_DB_FILES_SHOWN).map((file) => {
		const path = excerpt(file.path, MAX_EXAMPLE_CHARS);
		switch (file.status) {
			case "applied":
				return t("lado.presence.dbApply.fileApplied", { path });
			case "failed":
				return t("lado.presence.dbApply.fileFailed", { path });
			case "interrupted":
				return t("lado.presence.dbApply.fileInterrupted", { path });
			default:
				return t("lado.presence.dbApply.fileRuns", { path });
		}
	});
	if (files.length > MAX_DB_FILES_SHOWN) lines.push(t("lado.presence.integration.dbMore", { count: files.length - MAX_DB_FILES_SHOWN }));
	const next = mergeOnly
		? t("lado.presence.dbApply.nextMergeOnly")
		: trigger === "approval"
			? t("lado.presence.dbApply.nextApproval")
			: trigger === "after_merge"
				? t("lado.presence.dbApply.nextAfterDeploy")
				: t("lado.presence.dbApply.nextMerged");
	const blocks = [head.join("\n"), lines.join("\n"), next];
	// Whether an interrupted command took effect is unknown (#97 decision 7).
	if (files.some((file) => file.status === "interrupted")) blocks.push(t("lado.presence.dbApply.interruptedWarning"));
	return blocks.join("\n\n");
}

// The project's production database change settings, from
// LadoDBChangeSettingsResponse: the response to hand the renderer and each
// repository's settings as the dialog compares them.
function dbChangeSettings(body: unknown, projectId: string): { response: LadoPresenceDbChangeSettings; repositories: DbRepoSettings[] } | null {
	const settings = record(body);
	if (settings?.projectId !== projectId || typeof settings.sha256 !== "string" || !Array.isArray(settings.repositories)) return null;
	const repositories: DbRepoSettings[] = [];
	for (const value of settings.repositories) {
		const repo = record(value);
		if (
			typeof repo?.repo !== "string" ||
			typeof repo.name !== "string" ||
			typeof repo.enabled !== "boolean" ||
			!isStringList(repo.paths) ||
			typeof repo.command !== "string" ||
			typeof repo.timeoutMinutes !== "number" ||
			!isStringList(repo.secretNames) ||
			!isStringList(repo.storedSecretNames) ||
			typeof repo.sha256 !== "string"
		) {
			return null;
		}
		repositories.push({
			repo: repo.repo,
			name: oneLine(repo.name),
			enabled: repo.enabled,
			paths: repo.paths,
			command: repo.command,
			timeoutMinutes: repo.timeoutMinutes,
			secretNames: repo.secretNames,
			storedSecretNames: repo.storedSecretNames,
			sha256: repo.sha256,
		});
	}
	return { response: settings as LadoPresenceDbChangeSettings, repositories };
}

// A run's pull requests with database changes, from LadoDBChangeExecutionResponse.
function dbExecutionPRs(body: unknown, sessionId: string): DbPRView[] | null {
	const view = record(body);
	if (view?.sessionId !== sessionId || !Array.isArray(view.prs)) return null;
	const prs: DbPRView[] = [];
	for (const value of view.prs) {
		const pr = record(value);
		const { prUrl, headSha, repo = "", files, runs } = pr ?? {};
		if (typeof prUrl !== "string" || typeof headSha !== "string" || typeof repo !== "string" || !Array.isArray(files) || !Array.isArray(runs)) {
			return null;
		}
		const fileViews: DbFileView[] = [];
		for (const entry of files) {
			const file = record(entry);
			const [ref] = dbFileRefs([file]);
			if (!ref || typeof file?.status !== "string") return null;
			fileViews.push({ ...ref, status: file.status });
		}
		const runViews: DbRunView[] = [];
		for (const entry of runs) {
			const run = record(entry);
			const { headSha: runHead, kind, trigger, state } = run ?? {};
			if (typeof runHead !== "string" || typeof kind !== "string" || typeof trigger !== "string" || typeof state !== "string") return null;
			runViews.push({ headSha: runHead.toLowerCase(), kind, trigger, state });
		}
		prs.push({ prUrl, headSha: headSha.toLowerCase(), repo: oneLine(repo), files: fileViews, runs: runViews });
	}
	return prs;
}

// The allowances the renderer asks for, checked where the dialog depends on
// them: the list's size, each kind, and each value as one line of at most 512
// characters, trimmed as the daemon trims it and not repeated. The daemon
// checks each value's form itself.
function automationAllowances(
	value: unknown,
): { ok: true; allowances: LadoPresenceAutomationAllowance[] } | { ok: false; problem: { index: number; field: string; reason: string } } {
	if (!Array.isArray(value)) return { ok: false, problem: { index: 0, field: "", reason: "invalid" } };
	if (value.length > MAX_AUTOMATION_ALLOWANCES) {
		return { ok: false, problem: { index: MAX_AUTOMATION_ALLOWANCES, field: "", reason: "too_many" } };
	}
	const allowances: LadoPresenceAutomationAllowance[] = [];
	for (const [index, item] of value.entries()) {
		const problem = (field: string, reason: string) => ({ ok: false as const, problem: { index, field, reason } });
		const entry = record(item);
		if (!entry) return problem("", "invalid");
		if (!isAllowanceKind(entry.kind)) return problem("kind", "invalid");
		if (typeof entry.value !== "string") return problem("value", "invalid");
		const text = entry.value.trim();
		if (text === "") return problem("value", "required");
		if (Array.from(text).length > MAX_AUTOMATION_ALLOWANCE_VALUE) return problem("value", "too_long");
		if (UNSAFE_CHAR.test(text)) return problem("value", "control_character");
		if (allowances.some((earlier) => earlier.kind === entry.kind && earlier.value === text)) return problem("value", "duplicate");
		allowances.push({ kind: entry.kind, value: text });
	}
	return { ok: true, allowances };
}

// The extra routine commands the renderer asks for (#196), checked where the
// dialog depends on them: the list's size, and each command as one line of at
// most 512 characters, trimmed as the daemon trims it and not repeated. The
// daemon checks each command's form itself.
function routineExtraCommands(
	value: unknown,
): { ok: true; commands: string[] } | { ok: false; problem: { index: number; reason: string } } {
	if (!Array.isArray(value)) return { ok: false, problem: { index: 0, reason: "invalid" } };
	if (value.length > LADO_ROUTINE_MAX_EXTRA_COMMANDS) {
		return { ok: false, problem: { index: LADO_ROUTINE_MAX_EXTRA_COMMANDS, reason: "too_many" } };
	}
	const commands: string[] = [];
	for (const [index, item] of value.entries()) {
		const problem = (reason: string) => ({ ok: false as const, problem: { index, reason } });
		if (typeof item !== "string") return problem("invalid");
		const text = item.trim();
		if (text === "") return problem("required");
		if (Array.from(text).length > LADO_ROUTINE_MAX_EXTRA_COMMAND) return problem("too_long");
		if (UNSAFE_CHAR.test(text)) return problem("control_character");
		if (commands.includes(text)) return problem("duplicate");
		commands.push(text);
	}
	return { ok: true, commands };
}

// A project's automatic approval settings, from the daemon's routine view.
function routineSettings(body: unknown, projectId: string): LadoPresenceRoutineSettings | null {
	const view = record(body);
	if (
		view?.projectId !== projectId ||
		typeof view.disabled !== "boolean" ||
		typeof view.sha256 !== "string" ||
		!SHA256_HEX.test(view.sha256) ||
		!Array.isArray(view.extraCommands) ||
		!view.extraCommands.every((command) => typeof command === "string")
	) {
		return null;
	}
	return { projectId, disabled: view.disabled, extraCommands: [...(view.extraCommands as string[])], sha256: view.sha256 };
}

// LADO fork (#253): the allowed channels the renderer asks for, checked as the
// daemon checks them: projects by AO's id alphabet, channel IDs that start
// with C or G, names trimmed of a leading # as one short line, no ID twice in
// a project. A project without channels is left out.
type ChannelMap = Record<string, components["schemas"]["LadoSlackChannel"][]>;
function accessChannels(
	value: unknown,
): { ok: true; channels: ChannelMap } | { ok: false; problem: { project: string; index: number; reason: string } } {
	const map = value === undefined || value === null ? {} : record(value);
	if (!map) return { ok: false, problem: { project: "", index: 0, reason: "invalid" } };
	const projects = Object.keys(map).sort();
	if (projects.length > MAX_ACCESS_PROJECTS) return { ok: false, problem: { project: "", index: 0, reason: "too_many_projects" } };
	const channels: ChannelMap = {};
	for (const project of projects) {
		const problem = (index: number, reason: string) => ({ ok: false as const, problem: { project, index, reason } });
		if (!PROJECT_ID.test(project) || project.includes("..") || project.length > 128) return problem(0, "project");
		const list = map[project];
		if (!Array.isArray(list)) return problem(0, "invalid");
		if (list.length > MAX_CHANNELS_PER_PROJECT) return problem(MAX_CHANNELS_PER_PROJECT, "too_many");
		const cleaned: components["schemas"]["LadoSlackChannel"][] = [];
		for (const [index, item] of list.entries()) {
			const channel = record(item);
			const id = typeof channel?.id === "string" ? channel.id.trim() : "";
			if (!SLACK_CHANNEL_ID.test(id)) return problem(index, "id");
			if (cleaned.some((earlier) => earlier.id === id)) return problem(index, "duplicate");
			const rawName = channel?.name ?? "";
			if (typeof rawName !== "string") return problem(index, "name");
			const name = rawName.trim().replace(/^#/, "");
			if (Array.from(name).length > MAX_SLACK_CHANNEL_NAME || UNSAFE_CHAR.test(name)) return problem(index, "name");
			cleaned.push(name ? { id, name } : { id });
		}
		if (cleaned.length === 0) continue;
		cleaned.sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
		channels[project] = cleaned;
	}
	return { ok: true, channels };
}

type ChannelChange = { kind: "added" | "removed" | "renamed"; project: string; channel: components["schemas"]["LadoSlackChannel"] };

// What a channel setting adds, removes and renames, project by project.
function channelChanges(before: ChannelMap, after: ChannelMap): ChannelChange[] {
	const changes: ChannelChange[] = [];
	const projects = [...new Set([...Object.keys(before), ...Object.keys(after)])].sort();
	for (const project of projects) {
		const old = new Map((before[project] ?? []).map((channel) => [channel.id, channel.name ?? ""]));
		const next = new Map((after[project] ?? []).map((channel) => [channel.id, channel.name ?? ""]));
		for (const channel of after[project] ?? []) {
			if (!old.has(channel.id)) changes.push({ kind: "added", project, channel });
			else if (old.get(channel.id) !== (channel.name ?? "")) changes.push({ kind: "renamed", project, channel });
		}
		for (const channel of before[project] ?? []) {
			if (!next.has(channel.id)) changes.push({ kind: "removed", project, channel });
		}
	}
	return changes;
}

// "#name (ID)", or the ID alone, as one line.
function channelLabel(channel: { id: string; name?: string }): string {
	const name = channel.name ? oneLine(channel.name).slice(0, MAX_SLACK_CHANNEL_NAME) : "";
	return name ? `#${name} (${oneLine(channel.id)})` : oneLine(channel.id);
}

// A Slack workspace or user as "name (ID)", or the ID alone, as one line.
function slackName(name: string | undefined, id: string): string {
	const shown = name ? excerpt(name, 80) : "";
	return shown ? `${shown} (${oneLine(id)})` : oneLine(id);
}

function isSlackChannel(value: unknown): value is components["schemas"]["LadoSlackChannel"] {
	const channel = record(value);
	return typeof channel?.id === "string" && (channel.name === undefined || typeof channel.name === "string");
}

function isSlackIdentity(value: unknown): value is components["schemas"]["LadoSlackIdentity"] {
	const identity = record(value);
	return (
		typeof identity?.teamId === "string" &&
		identity.teamId !== "" &&
		typeof identity.userId === "string" &&
		identity.userId !== "" &&
		(identity.teamName === undefined || typeof identity.teamName === "string") &&
		(identity.userName === undefined || typeof identity.userName === "string")
	);
}

// A connector's access, from the daemon's access view.
function connectorAccess(body: unknown): LadoPresenceConnectorAccess | null {
	const view = record(body);
	const channels = view?.channels;
	if (
		typeof view?.connectorId !== "string" ||
		typeof view.name !== "string" ||
		(view.receivers !== "orchestrator" && view.receivers !== "all") ||
		typeof view.slack !== "boolean" ||
		typeof view.sha256 !== "string" ||
		!SHA256_HEX.test(view.sha256) ||
		!Array.isArray(view.blocked) ||
		(view.identity !== undefined && !isSlackIdentity(view.identity)) ||
		(channels !== null &&
			channels !== undefined &&
			!(record(channels) && Object.values(channels as object).every((list) => Array.isArray(list) && list.every(isSlackChannel))))
	) {
		return null;
	}
	return { ...(view as LadoPresenceConnectorAccess), channels: (channels as ChannelMap | null | undefined) ?? {} };
}

// A Slack draft, from the daemon's draft envelope.
function slackDraft(value: unknown, draftId: string): LadoPresenceSlackDraft | null {
	const draft = record(value);
	if (
		draft?.id !== draftId ||
		!SLACK_DRAFT_STATES.includes(draft.state) ||
		typeof draft.sha256 !== "string" ||
		!SHA256_HEX.test(draft.sha256) ||
		typeof draft.text !== "string" ||
		typeof draft.connectorId !== "string" ||
		typeof draft.connectorName !== "string" ||
		typeof draft.sessionId !== "string" ||
		typeof draft.projectId !== "string" ||
		!isSlackChannel(draft.channel) ||
		!isSlackIdentity(draft.identity) ||
		(draft.thread !== undefined && typeof draft.thread !== "string")
	) {
		return null;
	}
	return draft as LadoPresenceSlackDraft;
}

// The draft's text as the dialog shows it, with its whole size when cut.
function draftExcerpt(t: Translate, text: string): string {
	const head = textHead(text, MAX_DRAFT_LINES_SHOWN, MAX_DRAFT_CHARS_SHOWN);
	if (!head.cut) return head.shown;
	return `${head.shown}\n${t("lado.presence.slackDraft.truncated", { lines: head.lines, chars: head.chars })}`;
}

// A send item's content as the dialog shows it, each line quoted so that no
// field's value can pass for the dialog's own lines, with its whole size when cut.
function sendContentExcerpt(t: Translate, text: string, maxLines: number, maxChars: number): string {
	if (text === "") return "";
	const head = textHead(text, maxLines, maxChars);
	const quoted = head.shown
		.split("\n")
		.map((line) => `> ${line}`)
		.join("\n");
	if (!head.cut) return quoted;
	return `${quoted}\n${t("lado.presence.sendPermit.truncated", { lines: head.lines, chars: head.chars })}`;
}

// A text as a message box shows it: each line with what could fake other
// lines taken out, and the first part only when the whole would not fit a
// box that does not scroll. lines and chars count the whole text.
function textHead(text: string, maxLines: number, maxChars: number): { shown: string; cut: boolean; lines: number; chars: number } {
	const lines = text.split("\n").map((line) => line.replace(/\t/g, "    ").replace(UNSAFE_TEXT, ""));
	let chars = 0;
	const shown: string[] = [];
	for (const line of lines) {
		if (shown.length >= maxLines || chars >= maxChars) break;
		const room = maxChars - chars;
		const characters = Array.from(line);
		shown.push(characters.length > room ? `${characters.slice(0, room).join("")}…` : line);
		chars += Math.min(characters.length, room);
	}
	const cut = shown.length < lines.length || chars < Array.from(lines.join("")).length;
	return { shown: shown.join("\n"), cut, lines: lines.length, chars: Array.from(text).length };
}

// A send permit, from the daemon's permit envelope.
function sendPermit(value: unknown, permitId: string): LadoPresenceSendPermit | null {
	const permit = record(value);
	if (
		permit?.id !== permitId ||
		!SEND_PERMIT_STATUSES.includes(permit.status) ||
		(permit.source !== "blocked" && permit.source !== "declared") ||
		typeof permit.sha256 !== "string" ||
		!SHA256_HEX.test(permit.sha256) ||
		typeof permit.sessionId !== "string" ||
		typeof permit.projectId !== "string" ||
		typeof permit.createdAt !== "string" ||
		!Array.isArray(permit.items) ||
		permit.items.length === 0 ||
		!permit.items.every(isSendItem)
	) {
		return null;
	}
	return permit as LadoPresenceSendPermit;
}

function isSendItem(value: unknown): boolean {
	const item = record(value);
	return (
		SEND_ITEM_KINDS.includes(item?.kind) &&
		SEND_ITEM_VIAS.includes(item?.via) &&
		typeof item?.place === "string" &&
		typeof item.page === "string" &&
		typeof item.to === "string" &&
		typeof item.toKnown === "boolean" &&
		typeof item.content === "string" &&
		typeof item.summary === "string" &&
		typeof item.used === "boolean"
	);
}

// An automation's LADO access, from the daemon's access view.
function automationAccess(body: unknown, automationId: string): LadoPresenceAutomationAccess | null {
	const view = record(body);
	if (
		view?.automationId !== automationId ||
		typeof view.name !== "string" ||
		typeof view.projectId !== "string" ||
		typeof view.ladoMode !== "boolean" ||
		(view.access !== "read_only" && view.access !== "worker" && view.access !== "writes") ||
		typeof view.allowancesSha256 !== "string" ||
		!SHA256_HEX.test(view.allowancesSha256) ||
		!Array.isArray(view.allowances)
	) {
		return null;
	}
	const allowances: LadoPresenceAutomationAllowance[] = [];
	for (const item of view.allowances) {
		const entry = record(item);
		if (!isAllowanceKind(entry?.kind) || typeof entry?.value !== "string") return null;
		allowances.push({ kind: entry.kind, value: entry.value });
	}
	return {
		automationId,
		name: view.name,
		projectId: view.projectId,
		ladoMode: view.ladoMode,
		access: view.access,
		allowances,
		allowancesSha256: view.allowancesSha256,
	};
}

function isAllowanceKind(value: unknown): value is LadoPresenceAutomationAllowanceKind {
	return typeof value === "string" && (LADO_AUTOMATION_ALLOWANCE_KINDS as readonly string[]).includes(value);
}

function isDbPhase(value: unknown): value is LadoPresenceDbChangePhase {
	return typeof value === "string" && (DB_PHASES as readonly string[]).includes(value);
}

function sameList(a: readonly string[], b: readonly string[]): boolean {
	return a.length === b.length && a.every((value, index) => value === b[index]);
}

function isStringList(value: unknown): value is string[] {
	return Array.isArray(value) && value.every((item) => typeof item === "string");
}

function stringList(value: unknown): string[] {
	return Array.isArray(value) ? value.filter((item): item is string => typeof item === "string") : [];
}

function recordList(value: unknown): Record<string, unknown>[] {
	return Array.isArray(value) ? value.map(record).filter((item): item is Record<string, unknown> => item !== null) : [];
}

// What the change does, as the dialog names it; inheritsOn is what an
// inherit binding turns the item to.
function changeLine(t: Translate, change: SetupChange, inheritsOn: boolean): string {
	switch (change.op) {
		case "create":
			return t("lado.presence.setupChangeCreate");
		case "edit":
			return t("lado.presence.setupChangeEdit");
		case "delete":
			return t("lado.presence.setupChangeDelete");
		case "drift_keep":
			return t("lado.presence.setupChangeKeepDrift");
		case "binding": {
			const { scope, state } = change.body;
			const id = String(change.body.scopeId ?? "");
			if (scope === "global") return t(state === "on" ? "lado.presence.setupChangeOnGlobal" : "lado.presence.setupChangeOffGlobal");
			const task = scope === "task";
			if (state === "force_on") return t(task ? "lado.presence.setupChangeOnTask" : "lado.presence.setupChangeOnProject", { id });
			if (state === "force_off") return t(task ? "lado.presence.setupChangeOffTask" : "lado.presence.setupChangeOffProject", { id });
			if (task) return t(inheritsOn ? "lado.presence.setupChangeInheritTaskOn" : "lado.presence.setupChangeInheritTaskOff", { id });
			return t(inheritsOn ? "lado.presence.setupChangeInheritProjectOn" : "lado.presence.setupChangeInheritProjectOff", { id });
		}
	}
}

// Content as one line of at most max characters: control and direction
// characters could fake the dialog's other lines.
function excerpt(value: string, max = MAX_CONTENT_EXCERPT): string {
	const characters = Array.from(value.replace(UNSAFE_TEXT, " ").replace(/\s+/g, " ").trim());
	return characters.length > max ? `${characters.slice(0, max).join("")}…` : characters.join("");
}

function isSetupTool(value: unknown): value is SetupTool {
	return typeof value === "string" && (SETUP_TOOLS as readonly string[]).includes(value);
}

function isSetupKind(value: unknown): value is SetupKind {
	return typeof value === "string" && (SETUP_KINDS as readonly string[]).includes(value);
}

function isSetupName(value: unknown): value is string {
	return typeof value === "string" && value !== "" && value.length <= MAX_SETUP_NAME;
}

function isVersion(value: unknown): value is number {
	return typeof value === "number" && Number.isSafeInteger(value) && value >= 1;
}

// Content is one JSON value: the text, or a setting's or a server's value.
function isJSONValue(value: unknown): boolean {
	if (value === undefined) return false;
	try {
		return JSON.stringify(value) !== undefined;
	} catch {
		return false;
	}
}

function isCeilingMode(value: unknown): value is LadoCeilingMode {
	return typeof value === "string" && (LADO_CEILING_MODES as readonly string[]).includes(value);
}

// tray.ts's {{var}} formatting, which it does not export.
function format(template: string, vars?: Record<string, string | number>): string {
	return vars ? template.replace(/\{\{(\w+)\}\}/g, (match, name: string) => String(vars[name] ?? match)) : template;
}

function oneLine(value: string): string {
	return value.replace(UNSAFE_TEXT, " ").trim();
}

function failure(code: string | undefined, message: string, details?: Record<string, unknown> | null): Failure {
	return { status: "error", ...(code ? { code } : {}), message, ...(details ? { details } : {}) };
}

function record(value: unknown): Record<string, unknown> | null {
	return typeof value === "object" && value !== null && !Array.isArray(value) ? (value as Record<string, unknown>) : null;
}

function text(value: unknown): string | undefined {
	return typeof value === "string" && value !== "" ? value : undefined;
}
