// LADO fork: how the app reads a project's repository harness split (#119,
// docs/LJY-PRD/HARNESS.md §9): the proposals in the order the dialog groups
// them, the classification's reasons and warnings in words, where an entry
// goes, what the cleanup changes in the repository, and a split's state.
import type { TFunction } from "i18next";
import type { MessageKey } from "../../../i18n/messages";
import type {
	LadoSetupRepoSplit,
	LadoSetupRepoSplitCandidate,
	LadoSetupRepoSplitChoice,
	LadoSetupRepoSplitInstructionTarget,
} from "../../../lib/lado-setup";

export type LadoRepoSplitProposal = LadoSetupRepoSplitCandidate["proposal"];

/** The dialog's groups: what LADO proposes to move, what needs a decision, what stays. */
export const ladoRepoSplitProposals: readonly LadoRepoSplitProposal[] = ["move", "decide", "keep"];

export const ladoRepoSplitProposalKeys: Record<LadoRepoSplitProposal, MessageKey> = {
	move: "lado.setup.repoSplit.group.move",
	decide: "lado.setup.repoSplit.group.decide",
	keep: "lado.setup.repoSplit.group.keep",
};

// The classification's reasons (backend/internal/domain/lado_setup_repo_split.go).
const reasonKeys: Partial<Record<string, MessageKey>> = {
	session_setting: "lado.setup.repoSplit.reason.sessionSetting",
	workflow_hook: "lado.setup.repoSplit.reason.workflowHook",
	role_agent: "lado.setup.repoSplit.reason.roleAgent",
	harness_skill: "lado.setup.repoSplit.reason.harnessSkill",
	connector: "lado.setup.repoSplit.reason.connector",
	formatter_hook: "lado.setup.repoSplit.reason.formatterHook",
	repo_knowledge: "lado.setup.repoSplit.reason.repoKnowledge",
	nested_instructions: "lado.setup.repoSplit.reason.nestedInstructions",
	no_tui_path: "lado.setup.repoSplit.reason.noTuiPath",
	root_instructions: "lado.setup.repoSplit.reason.rootInstructions",
	merged_setting: "lado.setup.repoSplit.reason.mergedSetting",
	mixed_hook: "lado.setup.repoSplit.reason.mixedHook",
	unknown_name: "lado.setup.repoSplit.reason.unknownName",
	other_setting: "lado.setup.repoSplit.reason.otherSetting",
	repo_relative_path: "lado.setup.repoSplit.reason.repoRelativePath",
	literal_credentials: "lado.setup.repoSplit.reason.literalCredentials",
	needs_connector_values: "lado.setup.repoSplit.reason.needsConnectorValues",
	connector_unsupported: "lado.setup.repoSplit.reason.connectorUnsupported",
	connector_key_taken: "lado.setup.repoSplit.reason.connectorKeyTaken",
	ao_rules_file: "lado.setup.repoSplit.reason.aoRulesFile",
	login_key: "lado.setup.repoSplit.reason.loginKey",
	provider_login_env: "lado.setup.repoSplit.reason.providerLoginEnv",
	symlink: "lado.setup.repoSplit.reason.symlink",
	unreadable: "lado.setup.repoSplit.reason.unreadable",
	already_managed: "lado.setup.repoSplit.reason.alreadyManaged",
};

/** A reason in words; a code from a newer daemon shows as it is. */
export function ladoRepoSplitReasonText(t: TFunction, reason: string): string {
	const key = reasonKeys[reason];
	return key ? t(key) : reason;
}

const warningKeys: Partial<Record<string, MessageKey>> = {
	connector_key_renamed: "lado.setup.repoSplit.warning.connectorKeyRenamed",
	instructions_all_harnesses: "lado.setup.repoSplit.warning.instructionsAllHarnesses",
	head_differs: "lado.setup.repoSplit.warning.headDiffers",
	literal_credentials: "lado.setup.repoSplit.warning.literalCredentials",
};

export function ladoRepoSplitWarningText(t: TFunction, code: string): string {
	const key = warningKeys[code];
	return key ? t(key) : code;
}

export const ladoRepoSplitInstructionTargets: readonly LadoSetupRepoSplitInstructionTarget[] = ["both", "worker", "orchestrator"];

export const ladoRepoSplitInstructionTargetKeys: Record<LadoSetupRepoSplitInstructionTarget, MessageKey> = {
	worker: "lado.setup.repoSplit.target.worker",
	orchestrator: "lado.setup.repoSplit.target.orchestrator",
	both: "lado.setup.repoSplit.target.both",
};

/** Where a moved entry goes: a LADO item of the project, the project's instructions, or a project connector with its key. */
export function ladoRepoSplitDestination(t: TFunction, entry: Pick<LadoSetupRepoSplitCandidate, "target" | "connectorKey">): string {
	switch (entry.target) {
		case "instructions":
			return t("lado.setup.repoSplit.to.instructions");
		case "connector":
			return t("lado.setup.repoSplit.to.connector", { key: entry.connectorKey });
		default:
			return t("lado.setup.repoSplit.to.item");
	}
}

/** An entry's identity, as the daemon names a choice. */
export function ladoRepoSplitEntryKey(entry: { tool: string; kind: string; name: string }): string {
	return `${entry.tool}/${entry.kind}/${entry.name}`;
}

/** The entry's place in the repository: the file, with the key or server in it. */
export function ladoRepoSplitPlace(entry: { repoPath: string; key: string }): string {
	return entry.key ? `${entry.repoPath} · ${entry.key}` : entry.repoPath;
}

/**
 * What the cleanup's pull request changes for the entries that move, as the
 * daemon plans it: a whole file or folder is deleted, a key or a server is
 * removed from its file.
 */
export function ladoRepoSplitRepoChanges(moved: readonly Pick<LadoSetupRepoSplitCandidate, "repoPath" | "key">[]): {
	deletePaths: string[];
	editKeys: { path: string; key: string }[];
} {
	const deletePaths: string[] = [];
	const editKeys: { path: string; key: string }[] = [];
	for (const entry of moved) {
		if (entry.key) editKeys.push({ path: entry.repoPath, key: entry.key });
		else if (!deletePaths.includes(entry.repoPath)) deletePaths.push(entry.repoPath);
	}
	return { deletePaths, editKeys };
}

/** A split that holds the project: one waits for its cleanup or is being put back. */
export function ladoRepoSplitOpen(split: Pick<LadoSetupRepoSplit, "state">): boolean {
	return split.state === "pending_merge" || split.state === "reverting";
}

/**
 * The splits the project's card shows, newest first: every split still in
 * play (waiting, active or being put back), and the newest one if it ended,
 * so the developer sees how the last attempt finished.
 */
export function ladoRepoSplitsShown(splits: readonly LadoSetupRepoSplit[]): LadoSetupRepoSplit[] {
	const live = splits.filter((split) => split.state === "pending_merge" || split.state === "active" || split.state === "reverting");
	const newest = splits[0];
	if (newest && !live.includes(newest)) return [newest, ...live];
	return live;
}

export type LadoRepoSplitStatus =
	| "waiting"
	| "taskFailed"
	| "noTask"
	| "active"
	| "reverting"
	| "revertFailed"
	| "reverted"
	| "abandoned";

/** A split's state as the card says it; a failed cleanup task keeps the split waiting. */
export function ladoRepoSplitStatus(split: Pick<LadoSetupRepoSplit, "state" | "taskId" | "taskState" | "revertTaskState">): LadoRepoSplitStatus {
	switch (split.state) {
		case "pending_merge":
			if (!split.taskId) return "noTask";
			return split.taskState === "failed" ? "taskFailed" : "waiting";
		case "active":
			return "active";
		case "reverting":
			return split.revertTaskState === "failed" ? "revertFailed" : "reverting";
		case "reverted":
			return "reverted";
		default:
			return "abandoned";
	}
}

export const ladoRepoSplitStatusKeys: Record<LadoRepoSplitStatus, MessageKey> = {
	waiting: "lado.setup.repoSplit.state.waiting",
	taskFailed: "lado.setup.repoSplit.state.taskFailed",
	noTask: "lado.setup.repoSplit.state.noTask",
	active: "lado.setup.repoSplit.state.active",
	reverting: "lado.setup.repoSplit.state.reverting",
	revertFailed: "lado.setup.repoSplit.state.revertFailed",
	reverted: "lado.setup.repoSplit.state.reverted",
	abandoned: "lado.setup.repoSplit.state.abandoned",
};

const abandonKeys: Partial<Record<string, MessageKey>> = {
	task_cancelled: "lado.setup.repoSplit.abandon.taskCancelled",
	task_closed_unmerged: "lado.setup.repoSplit.abandon.taskClosedUnmerged",
	task_missing: "lado.setup.repoSplit.abandon.taskMissing",
	discarded: "lado.setup.repoSplit.abandon.discarded",
};

/** Why an abandoned split ended, in words. */
export function ladoRepoSplitAbandonText(t: TFunction, reason: string): string {
	const key = abandonKeys[reason];
	return key ? t(key) : reason;
}

/**
 * The choices an approval sends: the entries chosen to move, an instruction
 * file with where it goes. What is not named stays in the repository.
 */
export function ladoRepoSplitChoices(
	entries: readonly LadoSetupRepoSplitCandidate[],
	chosen: (entry: LadoSetupRepoSplitCandidate) => { move: boolean; instructionTarget: LadoSetupRepoSplitInstructionTarget },
): LadoSetupRepoSplitChoice[] {
	return entries
		.filter((entry) => entry.movable && chosen(entry).move)
		.map((entry) => ({
			tool: entry.tool,
			kind: entry.kind,
			name: entry.name,
			action: "move" as const,
			...(entry.target === "instructions" ? { instructionTarget: chosen(entry).instructionTarget } : {}),
		}));
}
