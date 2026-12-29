// LADO fork: a project's automatic approval of its LADO run workers' routine
// commands (issue #196). LADO answers a run worker's request itself when every
// piece of the command is on the routine list (backend/internal/ladoroutine):
// its own ao commands, reading, building, testing and linting in its
// worktree, writing to its artifact folder, and the extra commands the
// developer added. The project settings show the list, turn it off and edit
// the extra commands, and list what was allowed without asking.
//
// Turning it on or adding a command lets the workers run more without a
// question, so such a change goes only through the desktop main process,
// which names what changes and signs it
// (docs/LJY-PRD/adr/0002-human-presence-approval-channel.md); turning it off
// or removing commands is a plain call. A worker reads the settings when it
// starts or resumes, so a change reaches a running worker at its next start.
import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import type { TFunction } from "i18next";
import type { components } from "../../api/schema";
import {
	LADO_ROUTINE_MAX_EXTRA_COMMAND,
	LADO_ROUTINE_MAX_EXTRA_COMMANDS,
	type LadoPresenceRoutineSettings,
} from "../../shared/lado-presence";
import type { MessageKey } from "../i18n/messages";
import { apiClient } from "./api-client";
import { aoBridge } from "./bridge";
import { LadoApiError, ladoError } from "./lado";
import { ladoErrorText } from "./lado-errors";

export { LADO_ROUTINE_MAX_EXTRA_COMMAND, LADO_ROUTINE_MAX_EXTRA_COMMANDS };

/** The part of the routine list a command matched (domain.LadoRoutineCategory). */
export type LadoRoutineCategory = "ao_self" | "read" | "build_test" | "artifact_write" | "extra";

/** The categories in the order the settings show them (domain.LadoRoutineCategories). */
export const LADO_ROUTINE_CATEGORIES: readonly LadoRoutineCategory[] = ["ao_self", "read", "build_test", "artifact_write", "extra"];

/** The built-in categories: the code's list, which the developer sees but does not edit. */
export const LADO_ROUTINE_BUILT_IN_CATEGORIES: readonly LadoRoutineCategory[] = LADO_ROUTINE_CATEGORIES.filter(
	(category) => category !== "extra",
);

/**
 * A project's routine settings as the daemon shows them
 * (GET /api/v1/lado/projects/{projectId}/routine): whether automatic approval
 * is off, the developer's extra commands, and the settings' hash a change
 * names as baseSha256.
 */
export type LadoRoutineSettings = LadoPresenceRoutineSettings;

/** What a change sets: the whole settings, as the daemon stores them. */
export type LadoRoutineChange = { disabled: boolean; extraCommands: string[] };

/** One request LADO allowed without asking (domain.LadoAutoApproval), its command cut to 2048 bytes. */
export type LadoAutoApproval = Omit<components["schemas"]["LadoAutoApprovalBody"], "category"> & { category: LadoRoutineCategory };

/** How many records the settings list by default, and the most the daemon returns. */
export const LADO_AUTO_APPROVALS_LIMIT = 100;
export const LADO_AUTO_APPROVALS_MAX_LIMIT = 500;
/** How long the daemon keeps the records (domain.LadoAutoApprovalRetentionDays). */
export const LADO_AUTO_APPROVAL_RETENTION_DAYS = 30;

/** Every routine query of a project sits under this key, so a change refreshes them all. */
export const ladoRoutineQueryRoot = ["lado", "routine"] as const;
export const ladoRoutineQueryKey = (projectId: string) => ["lado", "routine", projectId] as const;
export const ladoAutoApprovalsQueryKey = (projectId: string, sessionId: string | undefined, limit: number) =>
	["lado", "routine", projectId, "auto-approvals", sessionId ?? null, limit] as const;

const ROUTINE_PATH = "/api/v1/lado/projects/{projectId}/routine";
const AUTO_APPROVALS_PATH = "/api/v1/lado/projects/{projectId}/auto-approvals";

function unreadable(): LadoApiError {
	return new LadoApiError("The AO daemon's answer about automatic approval could not be read.");
}

function record(value: unknown): Record<string, unknown> | undefined {
	return typeof value === "object" && value !== null && !Array.isArray(value) ? (value as Record<string, unknown>) : undefined;
}

/** The settings in a daemon answer, or undefined when it is not one. */
export function readLadoRoutineSettings(body: unknown): LadoRoutineSettings | undefined {
	const view = record(body);
	if (
		typeof view?.projectId !== "string" ||
		typeof view.disabled !== "boolean" ||
		typeof view.sha256 !== "string" ||
		!Array.isArray(view.extraCommands) ||
		!view.extraCommands.every((command) => typeof command === "string")
	) {
		return undefined;
	}
	return { projectId: view.projectId, disabled: view.disabled, extraCommands: [...(view.extraCommands as string[])], sha256: view.sha256 };
}

/** The records in a daemon answer: its items, newest first as the daemon sends them. */
export function readLadoAutoApprovals(body: unknown): LadoAutoApproval[] | undefined {
	const items = record(body)?.items;
	if (!Array.isArray(items)) return undefined;
	const approvals: LadoAutoApproval[] = [];
	for (const item of items) {
		const entry = record(item);
		if (
			typeof entry?.id !== "number" ||
			typeof entry.sessionId !== "string" ||
			typeof entry.category !== "string" ||
			typeof entry.command !== "string" ||
			typeof entry.createdAt !== "string"
		) {
			return undefined;
		}
		approvals.push({
			id: entry.id,
			projectId: typeof entry.projectId === "string" ? entry.projectId : "",
			sessionId: entry.sessionId,
			harness: typeof entry.harness === "string" ? entry.harness : "",
			category: entry.category as LadoRoutineCategory,
			command: entry.command,
			cwd: typeof entry.cwd === "string" ? entry.cwd : "",
			createdAt: entry.createdAt,
		});
	}
	return approvals;
}

export async function fetchLadoRoutineSettings(projectId: string, signal?: AbortSignal): Promise<LadoRoutineSettings> {
	const { data, error } = await apiClient.GET(ROUTINE_PATH, { params: { path: { projectId } }, signal });
	if (error) throw ladoError(error, "Could not load the automatic approval settings");
	const settings = readLadoRoutineSettings(data);
	if (!settings) throw unreadable();
	return settings;
}

/**
 * Saves the settings with a plain call. Only a change that does not widen
 * them may go this way (ladoRoutineWidens); the daemon refuses the others
 * without the desktop's proof.
 */
export async function updateLadoRoutineSettings(
	projectId: string,
	change: LadoRoutineChange,
	baseSha256: string,
): Promise<LadoRoutineSettings> {
	const { data, error } = await apiClient.PUT(ROUTINE_PATH, {
		params: { path: { projectId } },
		body: { disabled: change.disabled, extraCommands: change.extraCommands, baseSha256 },
	});
	if (error) throw ladoError(error, "Could not change the automatic approval settings");
	const settings = readLadoRoutineSettings(data);
	if (!settings) throw unreadable();
	return settings;
}

/** The project's latest automatic approvals, newest first, of one session when given. */
export async function fetchLadoAutoApprovals(
	projectId: string,
	{ sessionId, limit = LADO_AUTO_APPROVALS_LIMIT }: { sessionId?: string; limit?: number } = {},
	signal?: AbortSignal,
): Promise<LadoAutoApproval[]> {
	const query = { limit: Math.min(Math.max(1, limit), LADO_AUTO_APPROVALS_MAX_LIMIT), ...(sessionId ? { sessionId } : {}) };
	const { data, error } = await apiClient.GET(AUTO_APPROVALS_PATH, { params: { path: { projectId }, query }, signal });
	if (error) throw ladoError(error, "Could not load the automatic approvals");
	const approvals = readLadoAutoApprovals(data);
	if (!approvals) throw unreadable();
	return approvals;
}

/**
 * Whether going from saved to change lets more commands run without a
 * question: turning automatic approval on, or adding a command while it is on
 * (domain.LadoRoutineSettings.Widens). Only such a change needs the desktop's
 * confirmation.
 */
export function ladoRoutineWidens(saved: LadoRoutineChange, change: LadoRoutineChange): boolean {
	if (change.disabled) return false;
	if (saved.disabled) return true;
	return change.extraCommands.some((command) => !saved.extraCommands.includes(command));
}

/**
 * An edited list brought up to settings that changed after the editing
 * started: the edits stay, commands removed elsewhere go and commands added
 * elsewhere come last, so saving again undoes nobody's change.
 */
export function ladoRoutineRebase(draft: readonly string[], base: readonly string[], current: readonly string[]): string[] {
	const kept = draft.filter((command) => current.includes(command) || !base.includes(command));
	return [...kept, ...current.filter((command) => !base.includes(command) && !kept.includes(command))];
}

/** Whether two settings are the same change: on or off, and the same commands in order. */
export function ladoRoutineSameChange(a: LadoRoutineChange, b: LadoRoutineChange): boolean {
	return a.disabled === b.disabled && a.extraCommands.length === b.extraCommands.length && a.extraCommands.every((command, index) => command === b.extraCommands[index]);
}

/**
 * What came of a change: saved (the daemon's view), cancelled in the desktop
 * confirmation (nothing changed), refused or failed with the words to show
 * (and the settings as they are now, when the refusal means they moved on),
 * or not possible here because only the desktop app can widen the list.
 */
export type LadoRoutineOutcome =
	| { status: "changed"; settings: LadoRoutineSettings }
	| { status: "cancelled" }
	| { status: "error"; message: string; code?: string; current?: LadoRoutineSettings }
	| { status: "desktop_only"; message: string };

/**
 * The refusals that mean the settings are not the ones the card read: the
 * hash moved on, a change that was not widening became one, or a widening
 * change no longer is one (main then refuses it without naming a command).
 */
function settingsMovedOn(error: LadoApiError): boolean {
	return (
		error.code === "LADO_ROUTINE_SETTINGS_CHANGED" ||
		error.code === "LADO_PRESENCE_REQUIRED" ||
		(error.code === "LADO_ROUTINE_SETTINGS_INVALID" && !firstProblem(error))
	);
}

/** The first refused command an error names, when it names one. */
function firstProblem(error: LadoApiError): Record<string, unknown> | undefined {
	return Array.isArray(error.details?.problems) ? record(error.details.problems[0]) : undefined;
}

/**
 * Changes a project's routine settings. A widening change goes only through
 * the desktop main process, which reads the settings again, names what
 * changes, asks the developer and signs it; any other change is a plain call
 * against the settings' hash the card read. A saved change replaces the
 * settings query; a refusal because the settings moved on reads them again.
 */
export async function changeLadoRoutineSettings(
	projectId: string,
	saved: LadoRoutineSettings,
	change: LadoRoutineChange,
	{ queryClient, t }: { queryClient: QueryClient; t: TFunction },
): Promise<LadoRoutineOutcome> {
	const queryKey = ladoRoutineQueryKey(projectId);
	const failed = async (error: LadoApiError): Promise<LadoRoutineOutcome> => {
		const outcome = { status: "error" as const, message: ladoRoutineErrorText(t, error), ...(error.code ? { code: error.code } : {}) };
		if (!settingsMovedOn(error)) return outcome;
		await queryClient.invalidateQueries({ queryKey });
		return { ...outcome, current: queryClient.getQueryData<LadoRoutineSettings>(queryKey) };
	};
	if (!ladoRoutineWidens(saved, change)) {
		try {
			const settings = await updateLadoRoutineSettings(projectId, change, saved.sha256);
			queryClient.setQueryData(queryKey, settings);
			return { status: "changed", settings };
		} catch (error) {
			return error instanceof LadoApiError ? failed(error) : { status: "error", message: t("lado.error.unreachable") };
		}
	}
	let result;
	try {
		// The bridge answers null when there is no desktop main process to ask.
		result =
			(await aoBridge.lado?.presence?.changeRoutineSettings?.({
				projectId,
				disabled: change.disabled,
				extraCommands: [...change.extraCommands],
			})) ?? null;
	} catch {
		return { status: "error", message: t("lado.error.unreachable") };
	}
	if (!result) return { status: "desktop_only", message: t("lado.routine.desktopOnly") };
	if (result.status === "cancelled") return result;
	if (result.status === "error") return failed(new LadoApiError(result.message, result.code, result.details));
	queryClient.setQueryData(queryKey, result.settings);
	return { status: "changed", settings: result.settings };
}

/** The reasons the daemon gives for an extra command it refuses (domain.LadoAllowanceProblem*). */
const problemKeys: Record<string, MessageKey> = {
	too_many: "lado.routine.problem.tooMany",
	duplicate: "lado.routine.problem.duplicate",
	empty: "lado.routine.problem.empty",
	required: "lado.routine.problem.empty",
	too_long: "lado.routine.problem.tooLong",
	too_many_words: "lado.routine.problem.command",
	spacing: "lado.routine.problem.command",
	characters: "lado.routine.problem.command",
	control_character: "lado.routine.problem.command",
	denied: "lado.routine.problem.denied",
	interpreter_without_script: "lado.routine.problem.interpreter",
};

/** A refused or failed routine call in the developer's language. */
export function ladoRoutineErrorText(t: TFunction, error: unknown): string {
	if (error instanceof LadoApiError) {
		switch (error.code) {
			case "LADO_ROUTINE_SETTINGS_CHANGED":
				return t("lado.routine.error.changed");
			case "LADO_ROUTINE_SETTINGS_INVALID": {
				const first = firstProblem(error);
				// No command is wrong: main refused a change that no longer allows more.
				if (!first) return t("lado.routine.error.changed");
				const reason = typeof first.reason === "string" ? problemKeys[first.reason] : undefined;
				const index = typeof first.index === "number" ? first.index : -1;
				const why = t(reason ?? "lado.routine.problem.command", { max: LADO_ROUTINE_MAX_EXTRA_COMMANDS, length: LADO_ROUTINE_MAX_EXTRA_COMMAND });
				return index >= 0 && index < LADO_ROUTINE_MAX_EXTRA_COMMANDS && reason !== problemKeys.too_many
					? t("lado.routine.error.invalidLine", { line: index + 1, reason: why })
					: why;
			}
			default:
				break;
		}
	}
	return ladoErrorText(t, error);
}

export function useLadoRoutineSettings(projectId: string) {
	return useQuery({
		queryKey: ladoRoutineQueryKey(projectId),
		queryFn: ({ signal }) => fetchLadoRoutineSettings(projectId, signal),
		enabled: projectId !== "",
		retry: false,
	});
}

export function useLadoAutoApprovals(projectId: string, { sessionId, limit = LADO_AUTO_APPROVALS_LIMIT }: { sessionId?: string; limit?: number } = {}) {
	return useQuery({
		queryKey: ladoAutoApprovalsQueryKey(projectId, sessionId, limit),
		queryFn: ({ signal }) => fetchLadoAutoApprovals(projectId, { sessionId, limit }, signal),
		enabled: projectId !== "",
		retry: false,
	});
}

/**
 * Changes the settings (changeLadoRoutineSettings). The mutation resolves to
 * the outcome, never throws, so the card shows a refusal under the change.
 */
export function useChangeLadoRoutineSettings(projectId: string, t: TFunction) {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: ({ saved, change }: { saved: LadoRoutineSettings; change: LadoRoutineChange }) =>
			changeLadoRoutineSettings(projectId, saved, change, { queryClient, t }),
		retry: false,
	});
}

/**
 * Why LADO did not allow a chat approval by itself, from the approval's
 * detail (ladoRoutineReason and ladoRoutineCategory, set by the Claude and
 * Codex hooks when they sent a run worker's request on to the developer);
 * undefined when the detail has none.
 */
export function ladoRoutineReasonOf(detail: unknown): { reason: string; category?: LadoRoutineCategory } | undefined {
	const view = record(detail);
	const reason = typeof view?.ladoRoutineReason === "string" ? view.ladoRoutineReason.trim() : "";
	if (!reason) return undefined;
	const category = view?.ladoRoutineCategory;
	return {
		reason,
		...(typeof category === "string" && (LADO_ROUTINE_CATEGORIES as readonly string[]).includes(category)
			? { category: category as LadoRoutineCategory }
			: {}),
	};
}

/** The label of each category, for the list, the records and an Ask's reason. */
export const ladoRoutineCategoryKeys = {
	ao_self: "lado.routine.category.ao_self",
	read: "lado.routine.category.read",
	build_test: "lado.routine.category.build_test",
	artifact_write: "lado.routine.category.artifact_write",
	extra: "lado.routine.category.extra",
} as const satisfies Record<LadoRoutineCategory, MessageKey>;

/** What each built-in category takes, as the settings describe it. */
export const ladoRoutineCategoryHintKeys = {
	ao_self: "lado.routine.categoryHint.ao_self",
	read: "lado.routine.categoryHint.read",
	build_test: "lado.routine.categoryHint.build_test",
	artifact_write: "lado.routine.categoryHint.artifact_write",
	extra: "lado.routine.categoryHint.extra",
} as const satisfies Record<LadoRoutineCategory, MessageKey>;

/** A category's label; a category this app does not know shows as itself. */
export function ladoRoutineCategoryText(t: TFunction, category: string): string {
	return category in ladoRoutineCategoryKeys ? t(ladoRoutineCategoryKeys[category as LadoRoutineCategory]) : category;
}
