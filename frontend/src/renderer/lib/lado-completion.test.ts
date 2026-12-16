import { beforeEach, describe, expect, it, vi } from "vitest";
import { apiClient } from "./api-client";
import { aoBridge } from "./bridge";
import { LadoApiError } from "./lado";
import {
	ladoCompletionAcceptable,
	ladoCompletionCheckCost,
	ladoCompletionRatable,
	ladoSameCompletionSettings,
	type LadoCompletionCheck,
	updateLadoCompletionSettings,
} from "./lado-completion";

const check = (change: Partial<LadoCompletionCheck>) => ({ mode: "enforce", state: "incomplete", result: "incomplete", judgeSessions: [], ...change }) as LadoCompletionCheck;

// LADO fork: the completion check (issue #122).
describe("lado-completion", () => {
	beforeEach(() => {
		vi.restoreAllMocks();
	});

	it("offers acceptance only for an enforce check that is incomplete or stopped for the developer", () => {
		expect(ladoCompletionAcceptable(check({}))).toBe(true);
		expect(ladoCompletionAcceptable(check({ state: "escalated" }))).toBe(true);
		expect(ladoCompletionAcceptable(check({ mode: "observe" }))).toBe(false);
		expect(ladoCompletionAcceptable(check({ state: "complete" }))).toBe(false);
		expect(ladoCompletionAcceptable(check({ state: "accepted" }))).toBe(false);
	});

	it("rates only a judged verdict", () => {
		expect(ladoCompletionRatable(check({ result: "complete" }))).toBe(true);
		expect(ladoCompletionRatable(check({ result: "incomplete" }))).toBe(true);
		expect(ladoCompletionRatable(check({ result: undefined, state: "judging" }))).toBe(false);
	});

	it("adds up the judge sessions' costs the usage knows, and has none without one", () => {
		const costs = new Map([
			["demo-9", 100],
			["demo-10", 50],
		]);
		expect(ladoCompletionCheckCost(check({ judgeSessions: ["demo-9", "demo-10", "gone"] }), costs)).toBe(150);
		expect(ladoCompletionCheckCost(check({ judgeSessions: ["gone"] }), costs)).toBeUndefined();
		expect(ladoCompletionCheckCost(check({ judgeSessions: [] }), costs)).toBeUndefined();
	});

	it("compares the three settings a change sends", () => {
		expect(ladoSameCompletionSettings({ mode: "observe", parts: false, maxChecks: 5 }, { mode: "observe", parts: false, maxChecks: 5 })).toBe(true);
		expect(ladoSameCompletionSettings({ mode: "observe", parts: false, maxChecks: 5 }, { mode: "observe", parts: true, maxChecks: 5 })).toBe(false);
	});

	it("changes the settings through the desktop app, and straight at the daemon without one", async () => {
		const confirm = vi.spyOn(aoBridge.lado.presence, "changeCompletionSettings");
		const put = vi.spyOn(apiClient, "PUT");
		const input = { mode: "enforce", parts: false, maxChecks: 5 } as const;

		confirm.mockResolvedValueOnce({ status: "cancelled" });
		await expect(updateLadoCompletionSettings(input)).resolves.toBeNull();
		confirm.mockResolvedValueOnce({ status: "changed", settings: { ...input, modeSince: "2026-12-16T00:00:00Z" } });
		await expect(updateLadoCompletionSettings(input)).resolves.toMatchObject({ mode: "enforce" });
		confirm.mockResolvedValueOnce({ status: "error", code: "LADO_PRESENCE_REQUIRED", message: "no" });
		await expect(updateLadoCompletionSettings(input)).rejects.toBeInstanceOf(LadoApiError);
		expect(put).not.toHaveBeenCalled();

		// A browser has no desktop main process to ask.
		confirm.mockResolvedValueOnce(null);
		put.mockResolvedValueOnce({ data: { ...input, modeSince: "x", observationDue: false }, error: undefined } as never);
		await expect(updateLadoCompletionSettings(input)).resolves.toMatchObject({ mode: "enforce" });
		expect(put).toHaveBeenCalledWith("/api/v1/lado/completion-settings", { body: input });
	});
});
