// LADO fork: approval bundles an orchestrator proposes and the developer
// approves from the chat card (#141, docs/LJY-PRD/adr/0021-approval-bundles.md).
// Reading and dismissing go to the daemon; approving goes through the desktop
// app's main process, which reads every hash it signs from the daemon itself.
import { useQuery } from "@tanstack/react-query";
import type { components } from "../../api/schema";
import { ladoBundleWaits, type LadoPresenceBundleItemChoice } from "../../shared/lado-presence";
import { apiClient } from "./api-client";
import { aoBridge } from "./bridge";
import { LadoApiError, ladoError } from "./lado";

export type LadoBundle = components["schemas"]["LadoApprovalBundleResponse"];
export type LadoBundleItem = components["schemas"]["LadoApprovalBundleItemResponse"];
export type LadoBundleApproval = components["schemas"]["LadoApprovalBundleApproveResponse"];

/** What the developer approves: the items kept at their stages and the waits released. */
export type LadoBundleChoice = { items: LadoPresenceBundleItemChoice[]; dropWaits: string[] };

export const ladoBundlesQueryKey = (sessionId: string) => ["lado", "bundles", sessionId] as const;

// An open proposal is polled often so the card follows the orchestrator; with
// none, rarely, to notice a new one.
export const LADO_BUNDLE_POLL_OPEN_MS = 2500;
export const LADO_BUNDLE_POLL_IDLE_MS = 15_000;

/** An orchestrator's open proposals and those decided in the last day, newest first. */
export async function fetchLadoBundles(sessionId: string): Promise<LadoBundle[]> {
	const { data, error } = await apiClient.GET("/api/v1/lado/approval-bundles", { params: { query: { sessionId } } });
	if (error) throw ladoError(error, "Could not load the approval bundles");
	return data?.bundles ?? [];
}

export async function dismissLadoBundle(bundleId: string): Promise<LadoBundle> {
	const { data, error } = await apiClient.POST("/api/v1/lado/approval-bundles/{bundleId}/dismiss", { params: { path: { bundleId } } });
	if (error) throw ladoError(error, "Could not dismiss the approval bundle");
	return data;
}

/**
 * Approves the items the developer kept. Resolves to null when the developer
 * cancelled the desktop confirmation; nothing was approved then. Without the
 * desktop app (the web dev build) it reads each item's hashes itself and
 * posts unsigned, which a daemon that requires presence refuses.
 */
export async function approveLadoBundle(bundleId: string, choice: LadoBundleChoice): Promise<LadoBundleApproval | null> {
	const result = (await aoBridge.lado?.presence?.approveBundle({ bundleId, items: choice.items, dropWaits: choice.dropWaits })) ?? null;
	if (result) {
		if (result.status === "cancelled") return null;
		if (result.status === "error") throw new LadoApiError(result.message, result.code, result.details);
		return result.approval;
	}
	const items = [];
	for (const item of choice.items) {
		const plan = await apiClient.GET("/api/v1/lado/plans/{revisionId}", { params: { path: { revisionId: item.revisionId } } });
		if (plan.error || !plan.data) throw ladoError(plan.error, "Could not read a plan of the bundle");
		const effective = await apiClient.GET("/api/v1/lado/effective", { params: { query: { taskId: plan.data.task.id } } });
		if (effective.error || !effective.data) throw ladoError(effective.error, "Could not read a task's rules");
		items.push({
			revisionId: item.revisionId,
			sha256: plan.data.revision.sha256,
			policySha256: effective.data.snapshotSha256,
			stage: item.stage,
		});
	}
	const { data, error } = await apiClient.POST("/api/v1/lado/approval-bundles/{bundleId}/approve", {
		params: { path: { bundleId } },
		body: { items, dropWaits: choice.dropWaits },
	});
	if (error) throw ladoError(error, "Could not approve the approval bundle");
	return data;
}

/** The bundles of an orchestrator, polled while the card is shown. */
export function useLadoBundles(sessionId: string, enabled: boolean) {
	return useQuery({
		queryKey: ladoBundlesQueryKey(sessionId),
		queryFn: () => fetchLadoBundles(sessionId),
		enabled,
		refetchInterval: (state) =>
			(state.state.data ?? []).some((bundle) => bundle.state === "proposed") ? LADO_BUNDLE_POLL_OPEN_MS : LADO_BUNDLE_POLL_IDLE_MS,
	});
}

/** The newest open proposal, the one the card shows. */
export function openLadoBundle(bundles: readonly LadoBundle[] | undefined): LadoBundle | undefined {
	return bundles?.find((bundle) => bundle.state === "proposed");
}

/**
 * The tasks each kept item waits for, the daemon's rule: the after tasks and
 * every task of an earlier stage of the whole bundle, left out or not, minus
 * the released waits.
 */
export function ladoBundleItemWaits(bundle: LadoBundle, choice: LadoBundleChoice): Map<string, string[]> {
	const waits = ladoBundleWaits(
		bundle.items,
		bundle.after.map((task) => task.taskId),
		choice.items,
		choice.dropWaits,
	);
	return new Map(choice.items.map((item, i) => [item.revisionId, waits[i] ?? []]));
}

/**
 * The waits the developer may release: every task a kept item would wait for
 * with nothing released, the after tasks first. Releasing one is explicit.
 */
export function ladoBundleReleasableWaits(bundle: LadoBundle, items: readonly LadoPresenceBundleItemChoice[]): string[] {
	const all = ladoBundleWaits(
		bundle.items,
		bundle.after.map((task) => task.taskId),
		items,
		[],
	);
	const out: string[] = [];
	for (const waits of all) for (const task of waits) if (!out.includes(task)) out.push(task);
	return out;
}

/**
 * The choice the card starts from: every item that may be approved now at
 * its proposed stage, except one whose issue changed since its plan, which
 * the developer must include on purpose.
 */
export function ladoBundleDefaultChoice(bundle: LadoBundle): LadoBundleChoice {
	return {
		items: bundle.items
			.filter((item) => item.current && item.approvable && !item.issueChanged)
			.map((item) => ({ revisionId: item.revisionId, stage: item.stage })),
		dropWaits: [],
	};
}
