import { QueryClient } from "@tanstack/react-query";
import type { TFunction } from "i18next";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { apiClient } from "./api-client";
import {
	changeLadoAutomationAccess,
	changeLadoAutomationAllowances,
	fetchLadoAutomationAccess,
	fetchLadoAutomationRunReports,
	ladoAutomationAccessQueryKey,
	updateLadoAutomationAccess,
	type LadoAutomationAccess,
} from "./lado-automations";

const { changeAutomationAllowancesMock, changeAutomationAccessMock, bridge } = vi.hoisted(() => {
	const changeAutomationAllowancesMock = vi.fn();
	const changeAutomationAccessMock = vi.fn();
	return {
		changeAutomationAllowancesMock,
		changeAutomationAccessMock,
		bridge: { lado: { presence: { changeAutomationAllowances: changeAutomationAllowancesMock, changeAutomationAccess: changeAutomationAccessMock } } },
	};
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

// LADO fork (#164): worker access goes only through the desktop's confirmation.
describe("changeLadoAutomationAccess", () => {
	let queryClient: QueryClient;
	beforeEach(() => {
		vi.clearAllMocks();
		queryClient = new QueryClient();
	});

	it("raises to worker only through main, never the daemon, and stores the saved view", async () => {
		const worker = { ...view, access: "worker" as const };
		changeAutomationAccessMock.mockResolvedValueOnce({ status: "changed", view: worker });
		await expect(changeLadoAutomationAccess("auto-1", "worker", { queryClient, t })).resolves.toEqual({ status: "changed", view: worker });
		expect(changeAutomationAccessMock).toHaveBeenCalledWith({ automationId: "auto-1", access: "worker" });
		expect(put).not.toHaveBeenCalled();
		expect(queryClient.getQueryData(ladoAutomationAccessQueryKey("auto-1"))).toEqual(worker);
	});

	it("says only the desktop app can raise it when there is no bridge, and changes nothing when cancelled", async () => {
		changeAutomationAccessMock.mockResolvedValueOnce(null);
		await expect(changeLadoAutomationAccess("auto-1", "worker", { queryClient, t })).resolves.toEqual({
			status: "desktop_only",
			message: "automations.lado.accessDesktopOnly",
		});
		changeAutomationAccessMock.mockResolvedValueOnce({ status: "cancelled" });
		await expect(changeLadoAutomationAccess("auto-1", "worker", { queryClient, t })).resolves.toEqual({ status: "cancelled" });
		expect(put).not.toHaveBeenCalled();
		expect(queryClient.getQueryData(ladoAutomationAccessQueryKey("auto-1"))).toBeUndefined();
	});

	it("words main's refusal and a failed bridge", async () => {
		changeAutomationAccessMock.mockResolvedValueOnce({ status: "error", code: "LADO_PRESENCE_REPLAYED", message: "replayed" });
		await expect(changeLadoAutomationAccess("auto-1", "worker", { queryClient, t })).resolves.toEqual({
			status: "error",
			code: "LADO_PRESENCE_REPLAYED",
			message: "lado.error.presenceReplayed",
		});
		changeAutomationAccessMock.mockRejectedValueOnce(new Error("ipc down"));
		await expect(changeLadoAutomationAccess("auto-1", "worker", { queryClient, t })).resolves.toEqual({
			status: "error",
			message: "lado.error.unreachable",
		});
	});

	it("lowers the access with a plain call and words its refusal", async () => {
		put.mockResolvedValueOnce({ data: view });
		await expect(changeLadoAutomationAccess("auto-1", "read_only", { queryClient, t })).resolves.toEqual({ status: "changed", view });
		expect(put).toHaveBeenCalledWith("/api/v1/lado/automations/{automationId}/access", {
			params: { path: { automationId: "auto-1" } },
			body: { access: "read_only" },
		});
		expect(changeAutomationAccessMock).not.toHaveBeenCalled();
		expect(queryClient.getQueryData(ladoAutomationAccessQueryKey("auto-1"))).toEqual(view);

		put.mockResolvedValueOnce({ error: { code: "LADO_AUTOMATION_ACCESS_INVALID", message: "bad access" } });
		await expect(changeLadoAutomationAccess("auto-1", "writes", { queryClient, t })).resolves.toEqual({
			status: "error",
			code: "LADO_AUTOMATION_ACCESS_INVALID",
			message: "lado.error.automationAccessInvalid",
		});
	});
});

describe("fetchLadoAutomationRunReports", () => {
	beforeEach(() => {
		vi.clearAllMocks();
	});

	it("reads the reports that closed the latest runs", async () => {
		const report = { runId: "run-1", sessionId: "s1", reportId: "r1", state: "done", note: "ok", reportedAt: "2026-12-13T09:00:00Z", settledAt: "2026-12-13T09:00:05Z" };
		get.mockResolvedValueOnce({ data: { items: [report] } });
		await expect(fetchLadoAutomationRunReports("auto-1")).resolves.toEqual([report]);
		expect(get).toHaveBeenCalledWith("/api/v1/lado/automations/{automationId}/run-reports", {
			params: { path: { automationId: "auto-1" }, query: { limit: 100 } },
		});
		get.mockResolvedValueOnce({ error: { code: "AUTOMATION_NOT_FOUND", message: "automation not found" } });
		await expect(fetchLadoAutomationRunReports("auto-1")).rejects.toMatchObject({ code: "AUTOMATION_NOT_FOUND" });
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
