// LADO fork: a project's repository harness split as the daemon sends it
// (#119), for the split dialog, card and section tests.
import type { LadoPresenceRepoSplit } from "../../../../shared/lado-presence";
import type {
	LadoSetupRepoSplit,
	LadoSetupRepoSplitCandidate,
	LadoSetupRepoSplitPreview,
	LadoSetupRepoSplitRevertPreview,
	LadoSetupRepoSplitViewEntry,
} from "../../../lib/lado-setup";

export const SPLIT_SHA = "b".repeat(64);

export function splitCandidate(
	fields: Partial<LadoSetupRepoSplitCandidate> & Pick<LadoSetupRepoSplitCandidate, "name" | "kind" | "proposal" | "reason">,
): LadoSetupRepoSplitCandidate {
	return {
		connectorKey: "",
		key: "",
		movable: true,
		repoPath: fields.name,
		sha256: SPLIT_SHA,
		size: 10,
		target: "item",
		tool: "claude-code",
		warnings: [],
		...fields,
	};
}

export function splitView(fields: Partial<LadoSetupRepoSplit> & Pick<LadoSetupRepoSplit, "id" | "state">): LadoSetupRepoSplit {
	return {
		abandonReason: "",
		actor: "human",
		baseCommit: "c".repeat(40),
		baseRef: "origin/main",
		createdAt: "2026-12-16T01:00:00Z",
		entries: [],
		error: "",
		instructionsMissing: false,
		issueUrl: "",
		os: "linux",
		planSha256: SPLIT_SHA,
		projectId: "demo",
		revertIssueUrl: "",
		revertTaskId: "",
		revertTaskState: "",
		stillInRepo: [],
		taskId: "task-1",
		taskState: "running",
		...fields,
	};
}

export function splitViewEntry(
	fields: Partial<LadoSetupRepoSplitViewEntry> & Pick<LadoSetupRepoSplitViewEntry, "position" | "name" | "kind" | "target">,
): LadoSetupRepoSplitViewEntry {
	return {
		connectorId: "",
		connectorKey: "",
		content: "",
		contentSha256: SPLIT_SHA,
		entryState: "active",
		instructionTarget: "",
		itemId: "",
		key: "",
		repoPath: fields.name,
		sha256: SPLIT_SHA,
		size: 10,
		skipReason: "",
		tool: "claude-code",
		truncated: false,
		...fields,
	};
}

/** A preview of the demo project, ready for an approval unless fields say otherwise. */
export function splitPreview(fields: Partial<LadoSetupRepoSplitPreview> = {}): LadoSetupRepoSplitPreview {
	return {
		baseCommit: "c".repeat(40),
		baseRef: "origin/main",
		entries: [],
		headDiffers: false,
		ladoMode: true,
		os: "linux",
		osVerified: true,
		projectId: "demo",
		repositoryConnected: true,
		splits: [],
		...fields,
	};
}

export function revertPreview(fields: Partial<LadoSetupRepoSplitRevertPreview> = {}): LadoSetupRepoSplitRevertPreview {
	return { applied: false, changedCount: 0, entries: [], splitId: "split-1", taskWarnings: [], ...fields };
}

/** A split as the desktop app's main process answers with it. */
export function presenceSplit(id: string, state: string): LadoPresenceRepoSplit {
	return { id, projectId: "demo", state, createdAt: "2026-12-16T01:00:00Z", entries: [] };
}
