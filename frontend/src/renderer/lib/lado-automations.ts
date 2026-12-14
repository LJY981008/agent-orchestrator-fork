// LADO fork: how an automation runs in a LADO mode project (issue #135). Its
// access says how LADO mode starts it: read-only (the default), with worker
// access up to the project's permission ceiling (#164), or not at all
// (writes: it changes code, so it belongs in a LADO task). Its extra
// allowances are the commands, HTTP GET URL prefixes and tools its read-only
// sessions may also run. Lowering the access is a plain call; raising it to
// worker and changing the allowances go only through the desktop main
// process, which shows what changes and signs the request
// (docs/LJY-PRD/adr/0002-human-presence-approval-channel.md). The renderer
// never sends those to the daemon itself.
import type { QueryClient } from "@tanstack/react-query";
import type { TFunction } from "i18next";
import type { components } from "../../api/schema";
import { LADO_AUTOMATION_ALLOWANCE_KINDS as ALLOWANCE_KINDS } from "../../shared/lado-presence";
import { apiClient } from "./api-client";
import { aoBridge } from "./bridge";
import { LadoApiError, ladoError } from "./lado";
import { ladoErrorText } from "./lado-errors";

export type LadoAutomationAccess = components["schemas"]["LadoAutomationAccessResponse"];
export type LadoAutomationAccessValue = LadoAutomationAccess["access"];
export type LadoAutomationAllowance = components["schemas"]["LadoAutomationAllowanceBody"];
export type LadoAutomationAllowanceKind = LadoAutomationAllowance["kind"];
/** The report a LADO mode automation's session made that closed its run (#164). */
export type LadoAutomationRunReport = components["schemas"]["LadoAutomationRunReportBody"];

/** The kinds in the order the editor offers them, the ones main accepts (shared/lado-presence.ts). */
export const LADO_AUTOMATION_ALLOWANCE_KINDS: readonly LadoAutomationAllowanceKind[] = ALLOWANCE_KINDS;
/** The most allowances the daemon keeps for one automation (domain.ValidateLadoAutomationAllowances). */
export const LADO_AUTOMATION_MAX_ALLOWANCES = 20;
/** What an automation without a row runs as. */
export const LADO_AUTOMATION_DEFAULT_ACCESS: LadoAutomationAccessValue = "read_only";

/** Every LADO automation query starts with this root. */
export const ladoAutomationsQueryRoot = ["lado", "automations"] as const;
export const ladoAutomationAccessQueryKey = (automationId: string) => ["lado", "automations", automationId, "access"] as const;
export const ladoAutomationRunReportsQueryKey = (automationId: string) => ["lado", "automations", automationId, "run-reports"] as const;
/** As many run reports as the details panel lists runs (useAutomationRuns). */
export const LADO_AUTOMATION_RUN_REPORTS_LIMIT = 100;

/** An automation's access and extra allowances; one never set reads read_only with none. */
export async function fetchLadoAutomationAccess(automationId: string): Promise<LadoAutomationAccess> {
	const { data, error } = await apiClient.GET("/api/v1/lado/automations/{automationId}/access", {
		params: { path: { automationId } },
	});
	if (error) throw ladoError(error, "Could not load the automation's LADO run mode");
	return data;
}

/**
 * Changes an automation's access with a plain call. Only lowering it may go
 * this way: read_only and writes take no permission the automation lacked,
 * while the daemon refuses worker without the desktop's proof.
 */
export async function updateLadoAutomationAccess(automationId: string, access: LadoAutomationAccessValue): Promise<LadoAutomationAccess> {
	const { data, error } = await apiClient.PUT("/api/v1/lado/automations/{automationId}/access", {
		params: { path: { automationId } },
		body: { access },
	});
	if (error) throw ladoError(error, "Could not change the automation's LADO run mode");
	return data;
}

/**
 * What came of changing the access: saved (the daemon's view), cancelled in
 * the desktop confirmation (nothing changed), refused or failed with the words
 * to show, or not possible here because only the desktop app can raise it to
 * worker.
 */
export type LadoAutomationAccessOutcome =
	| { status: "changed"; view: LadoAutomationAccess }
	| { status: "cancelled" }
	| { status: "error"; message: string; code?: string }
	| { status: "desktop_only"; message: string };

/**
 * Changes an automation's access. Worker goes only through the desktop main
 * process, which reads the automation again, warns what its sessions may do,
 * asks the developer and signs the change; any other value is a plain call.
 * A saved access replaces the automation's access query.
 */
export async function changeLadoAutomationAccess(
	automationId: string,
	access: LadoAutomationAccessValue,
	{ queryClient, t }: { queryClient: QueryClient; t: TFunction },
): Promise<LadoAutomationAccessOutcome> {
	const queryKey = ladoAutomationAccessQueryKey(automationId);
	if (access !== "worker") {
		try {
			const view = await updateLadoAutomationAccess(automationId, access);
			queryClient.setQueryData(queryKey, view);
			return { status: "changed", view };
		} catch (error) {
			const code = error instanceof LadoApiError ? error.code : undefined;
			return { status: "error", message: ladoErrorText(t, error), ...(code ? { code } : {}) };
		}
	}
	let result;
	try {
		// The bridge answers null when there is no desktop main process to ask.
		result = (await aoBridge.lado?.presence?.changeAutomationAccess?.({ automationId, access: "worker" })) ?? null;
	} catch {
		return { status: "error", message: t("lado.error.unreachable") };
	}
	if (!result) return { status: "desktop_only", message: t("automations.lado.accessDesktopOnly") };
	if (result.status === "cancelled") return result;
	if (result.status === "error") {
		const error = new LadoApiError(result.message, result.code, result.details);
		return { status: "error", message: ladoErrorText(t, error), ...(result.code ? { code: result.code } : {}) };
	}
	queryClient.setQueryData(queryKey, result.view);
	return { status: "changed", view: result.view };
}

/** The reports that closed the automation's latest runs, newest first (#164). */
export async function fetchLadoAutomationRunReports(
	automationId: string,
	limit = LADO_AUTOMATION_RUN_REPORTS_LIMIT,
): Promise<LadoAutomationRunReport[]> {
	const { data, error } = await apiClient.GET("/api/v1/lado/automations/{automationId}/run-reports", {
		params: { path: { automationId }, query: { limit } },
	});
	if (error) throw ladoError(error, "Could not load the automation's run reports");
	return data.items;
}

/**
 * What came of changing the allowances: saved (the daemon's view), cancelled
 * in the desktop confirmation (nothing changed), refused or failed with the
 * words to show, or not possible here because only the desktop app can
 * confirm the change.
 */
export type LadoAutomationAllowancesOutcome =
	| { status: "changed"; view: LadoAutomationAccess }
	| { status: "cancelled" }
	| { status: "error"; message: string; code?: string }
	| { status: "desktop_only"; message: string };

/**
 * Replaces an automation's extra allowances through the desktop main process,
 * which reads the list again, names what is added and removed, asks the
 * developer and signs the list. A saved list refreshes the automation's access
 * query, and so does a list that moved on since the editor read it.
 */
export async function changeLadoAutomationAllowances(
	automationId: string,
	allowances: readonly LadoAutomationAllowance[],
	{ queryClient, t }: { queryClient: QueryClient; t: TFunction },
): Promise<LadoAutomationAllowancesOutcome> {
	const queryKey = ladoAutomationAccessQueryKey(automationId);
	let result;
	try {
		// The bridge answers null when there is no desktop main process to ask.
		result =
			(await aoBridge.lado?.presence?.changeAutomationAllowances?.({
				automationId,
				allowances: allowances.map((entry) => ({ kind: entry.kind, value: entry.value })),
			})) ?? null;
	} catch {
		return { status: "error", message: t("lado.error.unreachable") };
	}
	if (!result) return { status: "desktop_only", message: t("automations.lado.allowancesDesktopOnly") };
	if (result.status === "cancelled") return result;
	if (result.status === "error") {
		if (result.code === "LADO_AUTOMATION_ALLOWANCES_CHANGED") void queryClient.invalidateQueries({ queryKey });
		const error = new LadoApiError(result.message, result.code, result.details);
		return { status: "error", message: ladoErrorText(t, error), ...(result.code ? { code: result.code } : {}) };
	}
	queryClient.setQueryData(queryKey, result.view);
	void queryClient.invalidateQueries({ queryKey });
	return { status: "changed", view: result.view };
}
