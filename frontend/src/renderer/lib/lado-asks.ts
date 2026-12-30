// LADO fork: the inspector's Ask tab (issue #129,
// docs/LJY-PRD/adr/0019-ask-list.md). A local LADO project's workers ask the
// developer through `ao report --needs-input` and their chat's approval and
// input requests; the daemon works out which of those are still open, and the
// tab answers them in place. An answer goes the way the app's composer goes,
// and the daemon answers every call with the project's list afterwards.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { components } from "../../api/schema";
import { toActivity } from "../hooks/useConversation";
import { useLadoMode } from "../hooks/useLado";
import type { OrchestratorChildView } from "../hooks/useOrchestratorChildren";
import type { ConversationActivity } from "../types/conversation";
import { toAgentProvider, toSessionActivity, toSessionStatus, type WorkspaceSession } from "../types/workspace";
import { apiClient } from "./api-client";
import { ladoError } from "./lado";
import { ladoDecisionMutationKey, ladoMyTurnQueryKey } from "./lado-my-turn";

export type LadoAskList = components["schemas"]["LadoAskListResponse"];
export type LadoAskWorker = components["schemas"]["LadoAskWorkerResponse"];
export type LadoAsk = components["schemas"]["LadoAskResponse"];
export type LadoAskClosed = components["schemas"]["LadoAskClosedResponse"];
export type LadoAskCounts = components["schemas"]["LadoAskCountsResponse"];
export type LadoAskAnswer = components["schemas"]["AnswerLadoAskRequest"];
export type LadoAskResolve = components["schemas"]["ResolveLadoAskRequest"];

/** Every Ask query starts with this, so an answer refreshes the list and the counts at once. */
export const ladoAsksQueryRoot = ["lado", "asks"] as const;
export const ladoAsksQueryKey = (projectId: string) => ["lado", "asks", "project", projectId] as const;
export const ladoAskCountsQueryKey = ["lado", "asks", "counts"] as const;

/** How often the open tab reads its list again, as upstream's Workers list does. */
export const LADO_ASKS_REFRESH_MS = 5_000;
/** How often the counts behind the tab and the sidebar badge are read again. */
export const LADO_ASK_COUNTS_REFRESH_MS = 10_000;

export async function fetchLadoAsks(projectId: string, signal?: AbortSignal): Promise<LadoAskList> {
	const { data, error } = await apiClient.GET("/api/v1/lado/projects/{projectId}/asks", {
		params: { path: { projectId } },
		signal,
	});
	if (error) throw ladoError(error, "Could not load the questions");
	return data;
}

export async function fetchLadoAskCounts(signal?: AbortSignal): Promise<LadoAskCounts> {
	const { data, error } = await apiClient.GET("/api/v1/lado/asks/counts", { signal });
	if (error) throw ladoError(error, "Could not count the questions");
	return data;
}

/** Answers one open question; resolves to the project's list after it. */
export async function answerLadoAsk(body: LadoAskAnswer): Promise<LadoAskList> {
	const { data, error } = await apiClient.POST("/api/v1/lado/asks/answer", { body });
	if (error) throw ladoError(error, "Could not answer the question");
	return data;
}

/** Moves one open question to resolved without sending anything. */
export async function resolveLadoAsk(body: LadoAskResolve): Promise<LadoAskList> {
	const { data, error } = await apiClient.POST("/api/v1/lado/asks/resolve", { body });
	if (error) throw ladoError(error, "Could not resolve the question");
	return data;
}

/** A project's Ask list, read again every 5 seconds while `enabled`. */
export function useLadoAsks(projectId: string, enabled: boolean) {
	return useQuery({
		queryKey: ladoAsksQueryKey(projectId),
		queryFn: ({ signal }) => fetchLadoAsks(projectId, signal),
		enabled: enabled && projectId !== "",
		refetchInterval: enabled ? LADO_ASKS_REFRESH_MS : false,
		retry: false,
	});
}

/** The open questions of every LADO mode project, read again every 10 seconds. */
export function useLadoAskCounts(enabled: boolean) {
	return useQuery({
		queryKey: ladoAskCountsQueryKey,
		queryFn: ({ signal }) => fetchLadoAskCounts(signal),
		enabled,
		refetchInterval: enabled ? LADO_ASK_COUNTS_REFRESH_MS : false,
		retry: false,
	});
}

/**
 * One project's open questions in the counts; 0 when it has none, or when the
 * answer is not a count list (an older daemon, a preview), so the sidebar
 * never breaks on it.
 */
export function ladoAskOpenCount(counts: LadoAskCounts | undefined, projectId: string): number {
	return projectCount(counts, projectId, "open");
}

/**
 * One project's questions of done reports waiting for an answer (#191), apart
 * from the open ones: the work does not wait for them. 0 as ladoAskOpenCount
 * reads it, and for a daemon that does not count them yet.
 */
export function ladoAskNonBlockingCount(counts: LadoAskCounts | undefined, projectId: string): number {
	return projectCount(counts, projectId, "nonBlocking");
}

function projectCount(counts: LadoAskCounts | undefined, projectId: string, field: "open" | "nonBlocking"): number {
	const projects = Array.isArray(counts?.projects) ? counts.projects : [];
	const value = projects.find((project) => project.projectId === projectId)?.[field];
	return typeof value === "number" ? value : 0;
}

/**
 * The questions workers added to their done reports (#191), oldest first;
 * none from a daemon that does not list them yet or a preview.
 */
export function ladoAskNonBlocking(list: LadoAskList | undefined): LadoAsk[] {
	return Array.isArray(list?.nonBlocking) ? list.nonBlocking : [];
}

function useLadoAskMutation<T>(projectId: string, call: (body: T) => Promise<LadoAskList>, mutationKey?: readonly unknown[]) {
	const queryClient = useQueryClient();
	return useMutation({
		mutationKey,
		mutationFn: call,
		onSuccess: (list) => {
			queryClient.setQueryData(ladoAsksQueryKey(projectId), list);
			void queryClient.invalidateQueries({ queryKey: ladoAsksQueryRoot });
			void queryClient.invalidateQueries({ queryKey: ladoMyTurnQueryKey });
		},
	});
}

export function useAnswerLadoAsk(projectId: string) {
	return useLadoAskMutation(projectId, answerLadoAsk, ladoDecisionMutationKey("ask", projectId));
}

export function useResolveLadoAsk(projectId: string) {
	return useLadoAskMutation(projectId, resolveLadoAsk);
}

/** The answer a needs-input or done report question recommends; empty when it recommends none. */
export function ladoAskRecommendation(ask: LadoAsk): string {
	const recommendation = (ask as { recommendation?: unknown }).recommendation;
	return typeof recommendation === "string" ? recommendation.trim() : "";
}

/**
 * Whether a session's inspector offers the Ask tab, and its project's open
 * questions: only a local session (no remote host, not cloud) of a project in
 * LADO mode.
 */
export function useLadoAskTab(session: WorkspaceSession | undefined, hostId: string | undefined): { available: boolean; count: number } {
	const local = session !== undefined && !hostId && !session.hostId && !session.cloud;
	const projectId = local ? session.workspaceId : undefined;
	const available = useLadoMode(projectId);
	const counts = useLadoAskCounts(available);
	return { available, count: available && projectId ? ladoAskOpenCount(counts.data, projectId) : 0 };
}

/** A chat request's pending activity, in the shape the chat's approval and input components take. */
export function ladoAskActivity(ask: LadoAsk): ConversationActivity | undefined {
	return ask.activity ? toActivity(ask.activity) : undefined;
}

/**
 * The project's LADO workers as upstream's Workers list takes them. A worker
 * the workspace query knows keeps that session's status, activity, pull
 * requests, branch and agent; otherwise the Ask list's own facts stand in. A
 * worker with an open question is waiting on the developer, so its status is
 * needs_input and the list puts it under Needs you.
 */
export function toLadoWorkerChildren(list: LadoAskList | undefined, sessions: readonly WorkspaceSession[]): OrchestratorChildView[] {
	if (!list) return [];
	const byId = new Map(sessions.map((session) => [session.id, session]));
	const asking = new Set(list.open.map((ask) => ask.sessionId));
	return list.workers.map((worker) => {
		const session = byId.get(worker.sessionId);
		const isTerminated = session?.isTerminated ?? worker.isTerminated;
		const status = session ? session.status : toSessionStatus(undefined, isTerminated);
		return {
			id: worker.sessionId,
			title: session?.title || worker.displayName || worker.sessionId,
			provider: session?.provider ?? toAgentProvider(worker.harness),
			status: asking.has(worker.sessionId) && !isTerminated ? "needs_input" : status,
			activity: session?.activity ?? toSessionActivity({ state: worker.activity, lastActivityAt: worker.updatedAt }) ?? null,
			isTerminated,
			updatedAt: session?.updatedAt ?? worker.updatedAt,
			prs: session?.prs ?? [],
			branch: session?.branch ?? "",
		};
	});
}
