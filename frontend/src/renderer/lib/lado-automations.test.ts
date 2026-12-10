import { QueryClient } from "@tanstack/react-query";
import type { TFunction } from "i18next";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { apiClient } from "./api-client";
import {
	changeLadoAutomationAllowances,
	fetchLadoAutomationAccess,
	ladoAutomationAccessQueryKey,
	updateLadoAutomationAccess,
	type LadoAutomationAccess,
} from "./lado-automations";

const { changeAutomationAllowancesMock } = vi.hoisted(() => ({ changeAutomationAllowancesMock: vi.fn() }));

vi.mock("./api-client", () => ({
	apiClient: { GET: vi.fn(), PUT: vi.fn(), POST: vi.fn() },
	apiErrorCode: (error: unknown) => (error as { code?: string } | undefined)?.code,
	apiErrorDetails: (error: unknown) => (error as { details?: Record<string, unknown> } | undefined)?.details,
	apiErrorMessage: (error: unknown, fallback: string) => (error as { message?: string } | undefined)?.message ?? fallback,
}));

vi.mock("./bridge", () => ({
	aoBridge: { lado: { presence: { changeAutomationAllowances: changeAutomationAllowancesMock } } },
}));

const get = apiClient.GET as unknown as ReturnType<typeof vi.fn>;
const put = apiClient.PUT as unknown as ReturnType<typeof vi.fn>;
const t = ((key: string) => key) as unknown as TFunction;

const view: LadoAutomationAccess = {
	automationId: "auto-1",
	name: "Morning check",
	projectId: "demo",
	ladoMode: true,
	access: "read_only",
	allowances: [{ kind: "command", value: "psql -X -h db.internal -U readonly app" }],
	allowancesSha256: "a".repeat(64),
};

describe("lado automation access", () => {
	beforeEach(() => {
		vi.clearAllMocks();
	});

	it("reads and changes the access with plain calls", async () => {
		get.mockResolvedValueOnce({ data: view });
		await expect(fetchLadoAutomationAccess("auto-1")).resolves.toEqual(view);
		expect(get).toHaveBeenCalledWith("/api/v1/lado/automations/{automationId}/access", { params: { path: { automationId: "auto-1" } } });

		put.mockResolvedValueOnce({ data: { ...view, access: "writes" } });
		await expect(updateLadoAutomationAccess("auto-1", "writes")).resolves.toMatchObject({ access: "writes" });
		expect(put).toHaveBeenCalledWith("/api/v1/lado/automations/{automationId}/access", {
			params: { path: { automationId: "auto-1" } },
			body: { access: "writes" },
		});
	});

	it("keeps the daemon's code when the access is refused", async () => {
		put.mockResolvedValueOnce({ error: { code: "LADO_AUTOMATION_ACCESS_INVALID", message: "bad access" } });
		await expect(updateLadoAutomationAccess("auto-1", "writes")).rejects.toMatchObject({ code: "LADO_AUTOMATION_ACCESS_INVALID" });
	});
});

describe("changeLadoAutomationAllowances", () => {
	let queryClient: QueryClient;
	beforeEach(() => {
		vi.clearAllMocks();
		queryClient = new QueryClient();
	});

	it("sends only the id and the list to main, never the daemon, and stores the saved view", async () => {
		changeAutomationAllowancesMock.mockResolvedValueOnce({ status: "changed", view });
		const invalidate = vi.spyOn(queryClient, "invalidateQueries");
		const outcome = await changeLadoAutomationAllowances(
			"auto-1",
			[{ kind: "command", value: "psql -X -h db.internal -U readonly app", extra: "dropped" } as never],
			{ queryClient, t },
		);
		expect(outcome).toEqual({ status: "changed", view });
		expect(changeAutomationAllowancesMock).toHaveBeenCalledWith({
			automationId: "auto-1",
			allowances: [{ kind: "command", value: "psql -X -h db.internal -U readonly app" }],
		});
		expect(put).not.toHaveBeenCalled();
		expect(queryClient.getQueryData(ladoAutomationAccessQueryKey("auto-1"))).toEqual(view);
		expect(invalidate).toHaveBeenCalledWith({ queryKey: ladoAutomationAccessQueryKey("auto-1") });
	});

	it("leaves everything as it was when the developer cancels", async () => {
		changeAutomationAllowancesMock.mockResolvedValueOnce({ status: "cancelled" });
		const invalidate = vi.spyOn(queryClient, "invalidateQueries");
		await expect(changeLadoAutomationAllowances("auto-1", [], { queryClient, t })).resolves.toEqual({ status: "cancelled" });
		expect(invalidate).not.toHaveBeenCalled();
		expect(queryClient.getQueryData(ladoAutomationAccessQueryKey("auto-1"))).toBeUndefined();
	});

	it("words a refusal with LADO's error text and reads a list that moved on again", async () => {
		changeAutomationAllowancesMock.mockResolvedValueOnce({ status: "error", code: "LADO_AUTOMATION_ALLOWANCES_CHANGED", message: "changed" });
		const invalidate = vi.spyOn(queryClient, "invalidateQueries");
		await expect(changeLadoAutomationAllowances("auto-1", [], { queryClient, t })).resolves.toEqual({
			status: "error",
			code: "LADO_AUTOMATION_ALLOWANCES_CHANGED",
			message: "lado.error.automationAllowancesChanged",
		});
		expect(invalidate).toHaveBeenCalledWith({ queryKey: ladoAutomationAccessQueryKey("auto-1") });

		changeAutomationAllowancesMock.mockResolvedValueOnce({ status: "error", code: "LADO_AUTOMATION_ALLOWANCES_INVALID", message: "invalid", details: { problems: [] } });
		await expect(changeLadoAutomationAllowances("auto-1", [], { queryClient, t })).resolves.toMatchObject({
			status: "error",
			message: "lado.error.automationAllowancesInvalid",
		});
	});

	it("says only the desktop app can change the list when there is no main process", async () => {
		changeAutomationAllowancesMock.mockResolvedValueOnce(null);
		await expect(changeLadoAutomationAllowances("auto-1", [], { queryClient, t })).resolves.toEqual({
			status: "desktop_only",
			message: "automations.lado.allowancesDesktopOnly",
		});
		expect(put).not.toHaveBeenCalled();
	});

	it("reports a failed bridge call as unreachable", async () => {
		changeAutomationAllowancesMock.mockRejectedValueOnce(new Error("ipc gone"));
		await expect(changeLadoAutomationAllowances("auto-1", [], { queryClient, t })).resolves.toEqual({
			status: "error",
			message: "lado.error.unreachable",
		});
	});
});
