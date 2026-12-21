import { QueryClient } from "@tanstack/react-query";
import type { TFunction } from "i18next";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { apiClient } from "./api-client";
import { LadoApiError } from "./lado";
import {
	changeLadoRoutineSettings,
	fetchLadoAutoApprovals,
	fetchLadoRoutineSettings,
	ladoRoutineErrorText,
	ladoRoutineQueryKey,
	ladoRoutineReasonOf,
	ladoRoutineRebase,
	ladoRoutineWidens,
	updateLadoRoutineSettings,
	type LadoRoutineSettings,
} from "./lado-routine";

const { changeRoutineSettingsMock, bridge } = vi.hoisted(() => {
	const changeRoutineSettingsMock = vi.fn();
	return { changeRoutineSettingsMock, bridge: { lado: { presence: { changeRoutineSettings: changeRoutineSettingsMock } } } };
});

vi.mock("./api-client", () => ({
	apiClient: { GET: vi.fn(), PUT: vi.fn(), POST: vi.fn() },
	apiErrorCode: (error: unknown) => (error as { code?: string } | undefined)?.code,
	apiErrorDetails: (error: unknown) => (error as { details?: Record<string, unknown> } | undefined)?.details,
	apiErrorMessage: (error: unknown, fallback: string) => (error as { message?: string } | undefined)?.message ?? fallback,
}));

vi.mock("./bridge", () => ({ aoBridge: bridge }));

const get = apiClient.GET as unknown as ReturnType<typeof vi.fn>;
const put = apiClient.PUT as unknown as ReturnType<typeof vi.fn>;
const t = ((key: string, options?: Record<string, unknown>) => (options ? `${key} ${JSON.stringify(options)}` : key)) as unknown as TFunction;

const ROUTINE = "/api/v1/lado/projects/{projectId}/routine";
const saved: LadoRoutineSettings = { projectId: "demo", disabled: false, extraCommands: ["make lint"], sha256: "a".repeat(64) };

describe("lado routine calls", () => {
	beforeEach(() => {
		vi.clearAllMocks();
	});

	it("reads and saves the settings against the hash it read", async () => {
		get.mockResolvedValueOnce({ data: saved });
		await expect(fetchLadoRoutineSettings("demo")).resolves.toEqual(saved);
		expect(get).toHaveBeenCalledWith(ROUTINE, { params: { path: { projectId: "demo" } }, signal: undefined });

		put.mockResolvedValueOnce({ data: { ...saved, extraCommands: [], sha256: "b".repeat(64) } });
		await expect(updateLadoRoutineSettings("demo", { disabled: false, extraCommands: [] }, saved.sha256)).resolves.toMatchObject({ extraCommands: [] });
		expect(put).toHaveBeenCalledWith(ROUTINE, {
			params: { path: { projectId: "demo" } },
			body: { disabled: false, extraCommands: [], baseSha256: saved.sha256 },
		});
	});

	it("refuses an answer that is not the settings", async () => {
		get.mockResolvedValueOnce({ data: { projectId: "demo", disabled: "no" } });
		await expect(fetchLadoRoutineSettings("demo")).rejects.toBeInstanceOf(LadoApiError);
	});

	it("reads the auto-approval records with the session and a limit the daemon accepts", async () => {
		const item = {
			id: 7,
			projectId: "demo",
			sessionId: "demo-3",
			harness: "claude-code",
			category: "build_test",
			command: "npm test",
			cwd: "/w",
			createdAt: "2026-12-18T01:00:00Z",
		};
		get.mockResolvedValueOnce({ data: { items: [item] } });
		await expect(fetchLadoAutoApprovals("demo", { sessionId: "demo-3", limit: 9999 })).resolves.toEqual([item]);
		expect(get).toHaveBeenCalledWith("/api/v1/lado/projects/{projectId}/auto-approvals", {
			params: { path: { projectId: "demo" }, query: { limit: 500, sessionId: "demo-3" } },
			signal: undefined,
		});

		get.mockResolvedValueOnce({ data: { items: [] } });
		await expect(fetchLadoAutoApprovals("demo")).resolves.toEqual([]);
		expect(get).toHaveBeenLastCalledWith("/api/v1/lado/projects/{projectId}/auto-approvals", {
			params: { path: { projectId: "demo" }, query: { limit: 100 } },
			signal: undefined,
		});

		// The records come in items, never as a bare list.
		get.mockResolvedValueOnce({ data: [item] });
		await expect(fetchLadoAutoApprovals("demo")).rejects.toBeInstanceOf(LadoApiError);
	});
});

describe("ladoRoutineWidens", () => {
	it("widens only when it turns the list on or adds a command while it is on", () => {
		const on = { disabled: false, extraCommands: ["make lint"] };
		const off = { disabled: true, extraCommands: ["make lint"] };
		expect(ladoRoutineWidens(off, on)).toBe(true);
		expect(ladoRoutineWidens(on, { disabled: false, extraCommands: ["make lint", "make check"] })).toBe(true);
		expect(ladoRoutineWidens(on, off)).toBe(false);
		expect(ladoRoutineWidens(on, { disabled: false, extraCommands: [] })).toBe(false);
		expect(ladoRoutineWidens(off, { disabled: true, extraCommands: ["make lint", "make check"] })).toBe(false);
	});

	it("brings an edited list up to settings changed elsewhere, without undoing either change", () => {
		// The draft added "c" and removed "b"; meanwhile "a" went and "d" came.
		expect(ladoRoutineRebase(["a", "c"], ["a", "b"], ["b", "d"])).toEqual(["c", "d"]);
		expect(ladoRoutineRebase(["a", "c"], ["a"], ["a", "c"])).toEqual(["a", "c"]);
	});
});

describe("changeLadoRoutineSettings", () => {
	let queryClient: QueryClient;
	beforeEach(() => {
		vi.clearAllMocks();
		queryClient = new QueryClient();
	});

	it("widens only through the desktop confirmation and stores the saved settings", async () => {
		const changed = { ...saved, extraCommands: ["make lint", "make check"], sha256: "c".repeat(64) };
		changeRoutineSettingsMock.mockResolvedValueOnce({ status: "changed", settings: changed });
		const outcome = await changeLadoRoutineSettings("demo", saved, { disabled: false, extraCommands: ["make lint", "make check"] }, { queryClient, t });
		expect(outcome).toEqual({ status: "changed", settings: changed });
		expect(changeRoutineSettingsMock).toHaveBeenCalledWith({ projectId: "demo", disabled: false, extraCommands: ["make lint", "make check"] });
		expect(put).not.toHaveBeenCalled();
		expect(queryClient.getQueryData(ladoRoutineQueryKey("demo"))).toEqual(changed);
	});

	it("narrows with a plain call, without the desktop", async () => {
		const changed = { ...saved, disabled: true, sha256: "d".repeat(64) };
		put.mockResolvedValueOnce({ data: changed });
		const outcome = await changeLadoRoutineSettings("demo", saved, { disabled: true, extraCommands: ["make lint"] }, { queryClient, t });
		expect(outcome).toEqual({ status: "changed", settings: changed });
		expect(changeRoutineSettingsMock).not.toHaveBeenCalled();
		expect(queryClient.getQueryData(ladoRoutineQueryKey("demo"))).toEqual(changed);
	});

	it("says a widening change needs the desktop app when there is no main process", async () => {
		changeRoutineSettingsMock.mockResolvedValueOnce(null);
		const outcome = await changeLadoRoutineSettings("demo", { ...saved, disabled: true }, { disabled: false, extraCommands: [] }, { queryClient, t });
		expect(outcome).toEqual({ status: "desktop_only", message: "lado.routine.desktopOnly" });
		expect(put).not.toHaveBeenCalled();
	});

	it("passes a cancelled confirmation through and changes nothing", async () => {
		changeRoutineSettingsMock.mockResolvedValueOnce({ status: "cancelled" });
		const outcome = await changeLadoRoutineSettings("demo", { ...saved, disabled: true }, { disabled: false, extraCommands: [] }, { queryClient, t });
		expect(outcome).toEqual({ status: "cancelled" });
		expect(queryClient.getQueryData(ladoRoutineQueryKey("demo"))).toBeUndefined();
	});

	it("refreshes the settings when they changed since the card read them", async () => {
		const invalidate = vi.spyOn(queryClient, "invalidateQueries");
		put.mockResolvedValueOnce({ error: { code: "LADO_ROUTINE_SETTINGS_CHANGED", message: "changed" } });
		const outcome = await changeLadoRoutineSettings("demo", saved, { disabled: true, extraCommands: [] }, { queryClient, t });
		expect(outcome).toEqual({ status: "error", code: "LADO_ROUTINE_SETTINGS_CHANGED", message: "lado.routine.error.changed" });
		expect(invalidate).toHaveBeenCalledWith({ queryKey: ladoRoutineQueryKey("demo") });
	});

	it("reads the settings again when a refusal means they moved on, and hands them back", async () => {
		const now = { ...saved, disabled: true, sha256: "e".repeat(64) };
		const invalidate = vi.spyOn(queryClient, "invalidateQueries").mockImplementation(async () => {
			queryClient.setQueryData(ladoRoutineQueryKey("demo"), now);
		});
		put.mockResolvedValueOnce({ error: { code: "LADO_PRESENCE_REQUIRED", message: "proof" } });
		await expect(changeLadoRoutineSettings("demo", saved, { disabled: false, extraCommands: [] }, { queryClient, t })).resolves.toMatchObject({
			status: "error",
			code: "LADO_PRESENCE_REQUIRED",
			current: now,
		});

		// Main refuses a change that no longer widens, without naming a command.
		changeRoutineSettingsMock.mockResolvedValueOnce({ status: "error", code: "LADO_ROUTINE_SETTINGS_INVALID", message: "not wider" });
		await expect(
			changeLadoRoutineSettings("demo", saved, { disabled: false, extraCommands: ["make lint", "make check"] }, { queryClient, t }),
		).resolves.toMatchObject({ status: "error", message: "lado.routine.error.changed", current: now });
		expect(invalidate).toHaveBeenCalledTimes(2);
	});

	it("names the refused line from the desktop's answer", async () => {
		changeRoutineSettingsMock.mockResolvedValueOnce({
			status: "error",
			code: "LADO_ROUTINE_SETTINGS_INVALID",
			message: "bad",
			details: { problems: [{ index: 1, field: "value", reason: "denied" }] },
		});
		const outcome = await changeLadoRoutineSettings("demo", saved, { disabled: false, extraCommands: ["make lint", "git push"] }, { queryClient, t });
		expect(outcome).toMatchObject({ status: "error", code: "LADO_ROUTINE_SETTINGS_INVALID" });
		expect(outcome.status === "error" && outcome.message).toContain("lado.routine.error.invalidLine");
		expect(outcome.status === "error" && outcome.message).toContain('"line":2');
	});
});

describe("ladoRoutineErrorText", () => {
	it("does not name a line for a list that is too long", () => {
		const error = new LadoApiError("bad", "LADO_ROUTINE_SETTINGS_INVALID", { problems: [{ index: -1, reason: "too_many" }] });
		expect(ladoRoutineErrorText(t, error)).toMatch(/^lado\.routine\.problem\.tooMany/);
	});
});

describe("ladoRoutineReasonOf", () => {
	it("reads the reason and a known category from an approval's detail", () => {
		expect(ladoRoutineReasonOf({ ladoRoutineReason: " 되돌릴 수 없는 삭제 ", ladoRoutineCategory: "build_test" })).toEqual({
			reason: "되돌릴 수 없는 삭제",
			category: "build_test",
		});
		expect(ladoRoutineReasonOf({ ladoRoutineReason: "목록 밖 명령", ladoRoutineCategory: "other" })).toEqual({ reason: "목록 밖 명령" });
		expect(ladoRoutineReasonOf({ command: "npm test" })).toBeUndefined();
		expect(ladoRoutineReasonOf(undefined)).toBeUndefined();
	});
});
