// LADO fork: how a session whose LADO run cannot merge yet names its state and reason (issue #267).
import type { TFunction } from "i18next";
import { ladoReasonText } from "../../lib/lado-errors";
import type { WorkspaceSession } from "../../types/workspace";
import { ladoRunStatus, type LadoRunState } from "./lado-task-status";

export type LadoMergeHold = { label: string; detail: string; text: string };

const runStates: readonly string[] = ["validating", "integration_pending", "integrating", "completed", "closed_unmerged"];

function holdReasonText(t: TFunction, reason: string | undefined): string {
	switch (reason) {
		case "db_change_pending":
			return t("lado.reason.db_change_pending");
		case "merge_state_unreadable":
			return t("lado.reason.merge_state_unreadable");
		default:
			return ladoReasonText(t, reason);
	}
}

export function ladoMergeHold(merge: WorkspaceSession["ladoMerge"], t: TFunction): LadoMergeHold | undefined {
	if (!merge || merge.ready) return undefined;
	const label = runStates.includes(merge.state)
		? ladoRunStatus(merge.state as LadoRunState, merge.reason, t).label
		: t(merge.state === "failed" ? "lado.task.state.failed" : "lado.task.state.running");
	const detail = holdReasonText(t, merge.reason);
	return { label, detail, text: detail ? `${label} · ${detail}` : label };
}
