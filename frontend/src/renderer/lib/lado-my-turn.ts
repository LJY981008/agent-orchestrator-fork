// LADO fork: the My turn page (issue #280): every LADO project's decisions
// that wait for the developer, in one list the daemon builds and orders. The
// shapes mirror the daemon's JSON until the generated schema carries them.
import type { Mutation } from "@tanstack/react-query";
import { apiClient } from "./api-client";
import { ladoError } from "./lado";
import type { LadoAsk } from "./lado-asks";

export type LadoTurnOwner = "developer" | "worker" | "ci" | "review" | "other_task" | "account_limit" | "lado";

export type LadoTurnUnblock =
	| "approve_plan"
	| "retry_plan"
	| "review_again"
	| "clear_block"
	| "approve_integration"
	| "merge"
	| "answer"
	| "restart_task"
	| "resolve_conflict"
	| "check_completion"
	| "add_db_secret"
	| "apply_db_change"
	| "check_db_change"
	| "free_disk"
	| "turn_on_lado"
	| "check_pull_request"
	| "worker_finishes"
	| "ci_finishes"
	| "review_finishes"
	| "other_task_finishes"
	| "account_limit_resets"
	| "automatic";

/** Whose turn a task is, why, and what moves it on. */
export type LadoTaskTurn = { owner: LadoTurnOwner; reason: string; unblock: LadoTurnUnblock; detail: string };

export type LadoMyTurnKind = "plan_approval" | "plan_bundle" | "integration_approval" | "merge" | "db_change" | "ask" | "attention";

/** The kinds a decision on the page reports as handled there. */
export type LadoMyTurnHandledKind = Exclude<LadoMyTurnKind, "merge" | "attention">;

export type LadoMyTurnItem = {
	id: string;
	kind: LadoMyTurnKind;
	ref: string;
	projectId: string;
	projectName: string;
	taskId?: string;
	sessionId?: string;
	issue: number;
	title: string;
	turn: LadoTaskTurn;
	waitingSince: string;
	blocking: boolean;
	ask?: LadoAsk;
	bundleId?: string;
	orchestratorSessionId?: string;
};

export type LadoMyTurnResponse = {
	items: LadoMyTurnItem[];
	failedProjects: { projectId: string; projectName: string }[];
};

export type LadoMyTurnHandled = { projectId: string; kind: LadoMyTurnHandledKind; ref: string; sessionId?: string };

export const ladoMyTurnQueryKey = ["lado", "my-turn"] as const;

/** How often the page and the sidebar count read the list again; a new question raises no event. */
export const LADO_MY_TURN_REFRESH_MS = 10_000;

type LooseResult = { data?: unknown; error?: unknown };
type LooseClient = {
	GET(path: string, init?: { signal?: AbortSignal }): Promise<LooseResult>;
	POST(path: string, init: { body: unknown }): Promise<LooseResult>;
};
const client = apiClient as unknown as LooseClient;

export async function fetchLadoMyTurn(signal?: AbortSignal): Promise<LadoMyTurnResponse> {
	const { data, error } = await client.GET("/api/v1/lado/my-turn", { signal });
	if (error) throw ladoError(error, "Could not load your turn");
	const response = data as Partial<LadoMyTurnResponse> | undefined;
	return {
		items: Array.isArray(response?.items) ? response.items : [],
		failedProjects: Array.isArray(response?.failedProjects) ? response.failedProjects : [],
	};
}

/** Records that a decision was made on the page; only measured, so a failure is dropped. */
export async function sendLadoMyTurnHandled(handled: LadoMyTurnHandled): Promise<void> {
	try {
		await client.POST("/api/v1/lado/my-turn/handled", { body: handled });
	} catch {
		// The decision stands either way.
	}
}

/** The decision mutations' keys: the kind and project, and the ref when the hook knows it. */
export const ladoDecisionMutationKey = (kind: LadoMyTurnHandledKind, projectId: string, ref?: string) =>
	ref === undefined ? (["lado", "decision", kind, projectId] as const) : (["lado", "decision", kind, projectId, ref] as const);

type DecisionMutation = Pick<Mutation<unknown, unknown, unknown, unknown>, "options" | "state">;

function record(value: unknown): Record<string, unknown> | undefined {
	return typeof value === "object" && value !== null ? (value as Record<string, unknown>) : undefined;
}

function text(value: unknown): string | undefined {
	return typeof value === "string" && value ? value : undefined;
}

/**
 * The page item a decision that succeeded decided, and the handled record for
 * it; null for a cancelled confirmation, another mutation, or an item not on
 * the page. A bundle's approval carries no key: its { id, sent } names it.
 */
export function ladoHandledItem(
	mutation: DecisionMutation,
	data: unknown,
	items: readonly LadoMyTurnItem[],
): { item: LadoMyTurnItem; handled: LadoMyTurnHandled } | null {
	if (data === null || data === undefined) return null;
	const key = mutation.options.mutationKey;
	const variables = record(mutation.state.variables);
	let kind: LadoMyTurnHandledKind | undefined;
	let ref: string | undefined;
	let sessionId: string | undefined;
	let projectId: string | undefined;
	if (Array.isArray(key) && key[0] === "lado" && key[1] === "decision") {
		kind = key[2] as LadoMyTurnHandledKind;
		projectId = text(key[3]);
		ref = text(key[4]);
		if (kind === "plan_approval") ref = text(variables?.revisionId);
		if (kind === "ask") {
			ref = text(variables?.key);
			sessionId = text(variables?.sessionId);
		}
	} else if (text(variables?.id) && record(variables?.sent)) {
		kind = "plan_bundle";
		ref = text(variables?.id);
	}
	if (!kind || !ref) return null;
	const item = items.find(
		(candidate) =>
			candidate.kind === kind &&
			candidate.ref === ref &&
			(projectId === undefined || candidate.projectId === projectId) &&
			(kind !== "ask" || candidate.sessionId === sessionId || candidate.ask?.sessionId === sessionId),
	);
	if (!item) return null;
	return { item, handled: { projectId: item.projectId, kind, ref, ...(sessionId ? { sessionId } : {}) } };
}
