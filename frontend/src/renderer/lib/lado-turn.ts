// LADO fork: whose turn a task is, why, and what moves it on (issue #280), in
// the developer's language. The daemon decides the turn once; the board's
// cards, the session line and the My turn page only name it.
import type { TFunction } from "i18next";
import type { MessageKey } from "../i18n/messages";
import type { LadoTask } from "./lado";
import { ladoPlanWaitingText, ladoReasonText } from "./lado-errors";
import type { LadoTaskTurn, LadoTurnOwner, LadoTurnUnblock } from "./lado-my-turn";

type LadoTurnKey = Extract<MessageKey, `lado.turn.${string}`>;

const ownerKeys: Record<LadoTurnOwner, LadoTurnKey> = {
	developer: "lado.turn.owner.developer",
	worker: "lado.turn.owner.worker",
	ci: "lado.turn.owner.ci",
	review: "lado.turn.owner.review",
	other_task: "lado.turn.owner.other_task",
	account_limit: "lado.turn.owner.account_limit",
	lado: "lado.turn.owner.lado",
};

const unblockKeys: Record<LadoTurnUnblock, LadoTurnKey> = {
	approve_plan: "lado.turn.unblock.approve_plan",
	retry_plan: "lado.turn.unblock.retry_plan",
	review_again: "lado.turn.unblock.review_again",
	clear_block: "lado.turn.unblock.clear_block",
	approve_integration: "lado.turn.unblock.approve_integration",
	merge: "lado.turn.unblock.merge",
	answer: "lado.turn.unblock.answer",
	restart_task: "lado.turn.unblock.restart_task",
	resolve_conflict: "lado.turn.unblock.resolve_conflict",
	check_completion: "lado.turn.unblock.check_completion",
	add_db_secret: "lado.turn.unblock.add_db_secret",
	apply_db_change: "lado.turn.unblock.apply_db_change",
	check_db_change: "lado.turn.unblock.check_db_change",
	free_disk: "lado.turn.unblock.free_disk",
	turn_on_lado: "lado.turn.unblock.turn_on_lado",
	check_pull_request: "lado.turn.unblock.check_pull_request",
	worker_finishes: "lado.turn.unblock.worker_finishes",
	ci_finishes: "lado.turn.unblock.ci_finishes",
	review_finishes: "lado.turn.unblock.review_finishes",
	other_task_finishes: "lado.turn.unblock.other_task_finishes",
	account_limit_resets: "lado.turn.unblock.account_limit_resets",
	automatic: "lado.turn.unblock.automatic",
};

// The turn's own reasons, and the states and database change states a turn
// names when the task has no reason code.
const reasonKeys: Partial<Record<string, MessageKey>> = {
	ask_open: "lado.turn.reason.ask_open",
	plan_writing: "lado.turn.reason.plan_writing",
	plan_request_failed: "lado.turn.reason.plan_request_failed",
	draft: "lado.task.state.draft",
	planned: "lado.task.state.planned",
	approved: "lado.task.state.approved",
	review_required: "lado.task.state.reviewRequired",
	blocked: "lado.task.state.blocked",
	queued: "lado.task.state.queued",
	dispatching: "lado.task.state.dispatching",
	running: "lado.task.state.running",
	failed: "lado.task.state.failed",
	validating: "lado.task.state.validating",
	integration_pending: "lado.task.state.integrationPending",
	integrating: "lado.task.state.integrating",
	completed: "lado.task.state.completed",
	closed_unmerged: "lado.task.state.closedUnmerged",
	apply_waiting: "lado.card.db.apply_waiting",
	applying: "lado.card.db.applying",
	apply_failed: "lado.card.db.apply_failed",
	preflight_blocked: "lado.card.db.preflight_blocked",
	merge_failed: "lado.card.db.merge_failed",
	after_deploy_pending: "lado.card.db.after_deploy_pending",
	merged_unapplied: "lado.card.db.merged_unapplied",
};

export function ladoTurnOwnerText(t: TFunction, owner: LadoTurnOwner): string {
	const key = (ownerKeys as Partial<Record<string, LadoTurnKey>>)[owner];
	return key ? t(key) : owner;
}

export function ladoTurnUnblockText(t: TFunction, unblock: LadoTurnUnblock): string {
	const key = (unblockKeys as Partial<Record<string, LadoTurnKey>>)[unblock];
	return key ? t(key) : unblock;
}

/** The turn's reason: a task reason code, a turn's own reason, a state, or a plan request's wait. */
export function ladoTurnReasonText(t: TFunction, reason: string): string {
	if (!reason) return "";
	const key = reasonKeys[reason];
	if (key) return t(key);
	const known = ladoReasonText(t, reason);
	if (known !== reason) return known;
	return ladoPlanWaitingText(t, reason);
}

/** The turn the daemon gave a task; undefined for no turn, or a daemon that does not send one. */
export function ladoTaskTurn(task: LadoTask | undefined): LadoTaskTurn | undefined {
	const turn = (task as { turn?: Partial<LadoTaskTurn> } | undefined)?.turn;
	if (!turn || typeof turn.owner !== "string" || typeof turn.unblock !== "string") return undefined;
	return { owner: turn.owner, reason: turn.reason ?? "", unblock: turn.unblock, detail: turn.detail ?? "" };
}

/** Whether a turn says more than "the worker is at it": a running task's plain worker turn shows nothing. */
export function ladoTurnShown(turn: LadoTaskTurn | undefined): turn is LadoTaskTurn {
	if (!turn) return false;
	return !(turn.owner === "worker" && turn.unblock === "worker_finishes" && (turn.reason === "" || turn.reason === "running"));
}

/** One line for a turn, the same on the card, the session line and the My turn page; a reason the place already shows is left out. */
export function ladoTurnLine(t: TFunction, turn: LadoTaskTurn, shown: readonly (string | null | undefined)[] = []): string {
	const reason = ladoTurnReasonText(t, turn.reason);
	const repeated = reason !== "" && shown.some((text) => !!text && text.includes(reason));
	return [ladoTurnOwnerText(t, turn.owner), repeated ? "" : reason, ladoTurnUnblockText(t, turn.unblock), turn.detail]
		.filter(Boolean)
		.join(" · ");
}
