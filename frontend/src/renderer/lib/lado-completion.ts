// LADO fork: the completion check (issue #122). Before a worker's done counts,
// a separate model judges it against the plan's conditions (W1 every change
// committed, S<n> steps, A<n> acceptance criteria, T<n> test commands). The
// settings pick the mode (off, observe by default, enforce), whether parts are
// judged too and how many verdicts a session gets before LADO stops for a
// human; the stats show how the checks did since the mode last changed, so
// the developer can decide after the observation period whether to enforce.
// Every settings change and accepting a session's work weaken the gate, so in
// the desktop app the main process asks the developer and signs the request.
// Rating a verdict feeds only the stats and needs no confirmation.
import type { components } from "../../api/schema";
import { apiClient } from "./api-client";
import { aoBridge } from "./bridge";
import { LadoApiError, ladoError } from "./lado";

export type LadoCompletionSettings = components["schemas"]["LadoCompletionSettingsResponse"];
export type LadoCompletionMode = LadoCompletionSettings["mode"];
export type LadoCompletionStats = components["schemas"]["LadoCompletionStatsResponse"];
export type LadoCompletionCheck = components["schemas"]["LadoCompletionCheckResponse"];
export type LadoCompletionCheckState = LadoCompletionCheck["state"];
export type LadoCompletionEscalation = NonNullable<LadoCompletionCheck["escalation"]>;
export type LadoCompletionRating = NonNullable<LadoCompletionCheck["rating"]>;
export type LadoCompletionConditionKind = components["schemas"]["LadoCompletionConditionResponse"]["kind"];

/** The three fields a change sends; the daemon moves modeSince itself when the mode changes. */
export type LadoCompletionSettingsInput = Pick<LadoCompletionSettings, "mode" | "parts" | "maxChecks">;

/** The modes in the order the settings menu offers them. */
export const LADO_COMPLETION_MODES: readonly LadoCompletionMode[] = ["off", "observe", "enforce"];
/** The verdicts a session gets before LADO stops for a human: 1 to 10 (domain.LadoCompletionMaxChecksMin/Max). */
export const LADO_COMPLETION_MAX_CHECKS: readonly number[] = Array.from({ length: 10 }, (_, index) => index + 1);
/** The states that wait for, or are in, a judgement; an open view reads again while one shows. */
export const LADO_COMPLETION_OPEN_STATES: readonly LadoCompletionCheckState[] = ["waiting", "judging"];
/** How often an open view reads a task's checks while one waits or is judged. */
export const LADO_COMPLETION_REFRESH_MS = 15_000;

/** The settings and the stats share this prefix; a settings change refreshes both. */
export const ladoCompletionQueryRoot = ["lado", "completion"] as const;
export const ladoCompletionSettingsQueryKey = [...ladoCompletionQueryRoot, "settings"] as const;
export const ladoCompletionStatsQueryKey = [...ladoCompletionQueryRoot, "stats"] as const;
/** Under the task view's key, so LADO's task events refresh a task's checks as well. */
export const ladoTaskCompletionChecksQueryKey = (taskId: string) => ["lado", "task", taskId, "completion-checks"] as const;

export async function fetchLadoCompletionSettings(): Promise<LadoCompletionSettings> {
	const { data, error } = await apiClient.GET("/api/v1/lado/completion-settings");
	if (error) throw ladoError(error, "Could not read the completion check settings");
	return data;
}

/** The stats since the settings' modeSince. */
export async function fetchLadoCompletionStats(): Promise<LadoCompletionStats> {
	const { data, error } = await apiClient.GET("/api/v1/lado/completion-stats");
	if (error) throw ladoError(error, "Could not read the completion check stats");
	return data;
}

/** A task's checks, in the order they started. */
export async function fetchLadoTaskCompletionChecks(taskId: string): Promise<LadoCompletionCheck[]> {
	const { data, error } = await apiClient.GET("/api/v1/lado/tasks/{taskId}/completion-checks", {
		params: { path: { taskId } },
	});
	if (error) throw ladoError(error, "Could not read the task's completion checks");
	return data.checks;
}

/** Whether two settings hold the same three values. */
export function ladoSameCompletionSettings(a: LadoCompletionSettingsInput, b: LadoCompletionSettingsInput): boolean {
	return a.mode === b.mode && a.parts === b.parts && a.maxChecks === b.maxChecks;
}

/**
 * Replaces the completion settings. In the desktop app the main process
 * names what changes, asks the developer and signs the change; null means the
 * developer cancelled and nothing changed. The answer leaves out the fields
 * main does not read (observationDue, observationEndsAt), so the caller reads
 * the settings again. In a browser the call goes to the daemon directly,
 * which accepts it only in development (AO_LADO_DEV_PRESENCE=1).
 */
export async function updateLadoCompletionSettings(input: LadoCompletionSettingsInput): Promise<LadoCompletionSettingsInput | null> {
	const body = { mode: input.mode, parts: input.parts, maxChecks: input.maxChecks };
	// The bridge answers null when there is no desktop main process to ask.
	const result = (await aoBridge.lado?.presence?.changeCompletionSettings?.(body)) ?? null;
	if (result) {
		if (result.status === "cancelled") return null;
		if (result.status === "error") throw new LadoApiError(result.message, result.code, result.details);
		return result.settings;
	}
	const { data, error } = await apiClient.PUT("/api/v1/lado/completion-settings", { body });
	if (error) throw ladoError(error, "Could not change the completion check settings");
	return data;
}

/** Whether the developer may accept the session's work from this check: an enforce check that is incomplete or stopped for a human. */
export function ladoCompletionAcceptable(check: LadoCompletionCheck): boolean {
	return check.mode === "enforce" && (check.state === "incomplete" || check.state === "escalated");
}

/**
 * Accepts the work of the check's session without a passed check. The
 * desktop app names what the judge found missing and asks first; null means
 * the developer cancelled. In a browser the daemon accepts it only in
 * development.
 */
export async function acceptLadoCompletionCheck(taskId: string, checkId: string): Promise<boolean> {
	const result = (await aoBridge.lado?.presence?.acceptCompletion?.({ taskId, checkId })) ?? null;
	if (result) {
		if (result.status === "cancelled") return false;
		if (result.status === "error") throw new LadoApiError(result.message, result.code, result.details);
		return true;
	}
	const { error } = await apiClient.POST("/api/v1/lado/completion-checks/{checkId}/accept", {
		params: { path: { checkId } },
	});
	if (error) throw ladoError(error, "Could not accept the work");
	return true;
}

/** Rates a verdict for the stats. */
export async function rateLadoCompletionCheck(checkId: string, rating: LadoCompletionRating): Promise<LadoCompletionCheck> {
	const { data, error } = await apiClient.POST("/api/v1/lado/completion-checks/{checkId}/rating", {
		params: { path: { checkId } },
		body: { rating },
	});
	if (error) throw ladoError(error, "Could not rate the verdict");
	return data;
}

/** Whether the verdict may be rated: a judged check, complete or incomplete. */
export function ladoCompletionRatable(check: LadoCompletionCheck): boolean {
	return check.result === "complete" || check.result === "incomplete";
}

/** The judge sessions' cost together, from the task's usage rows; undefined when none of them has one. */
export function ladoCompletionCheckCost(
	check: Pick<LadoCompletionCheck, "judgeSessions">,
	costBySession: ReadonlyMap<string, number>,
): number | undefined {
	let total: number | undefined;
	for (const sessionId of check.judgeSessions) {
		const cost = costBySession.get(sessionId);
		if (cost !== undefined) total = (total ?? 0) + cost;
	}
	return total;
}
