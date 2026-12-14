import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, renderHook, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { LadoApiError } from "../../lib/lado";
import {
	LadoAutomationAccessField,
	useLadoAutomationAccessDraft,
	useSaveLadoAutomationAccess,
	type LadoAutomationAccessDraft,
} from "./LadoAutomationAccessField";

const mocks = vi.hoisted(() => ({
	ladoProjects: [] as string[],
	stored: {} as Record<string, { access: "read_only" | "worker" | "writes" }>,
	accessReads: [] as Array<{ automationId?: string; enabled?: boolean }>,
	updateAccess: vi.fn(),
}));

vi.mock("../../hooks/useLado", () => ({
	useLadoMode: (projectId?: string) => Boolean(projectId && mocks.ladoProjects.includes(projectId)),
	useLadoAutomationAccess: (automationId?: string, enabled = true) => {
		mocks.accessReads.push({ automationId, enabled });
		return { data: automationId && enabled ? mocks.stored[automationId] : undefined };
	},
	useUpdateLadoAutomationAccess: () => ({ mutateAsync: mocks.updateAccess }),
}));

function wrapper({ children }: { children: ReactNode }) {
	return <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider>;
}

type DraftProps = Parameters<typeof useLadoAutomationAccessDraft>[0];

function draftHook(props: DraftProps) {
	return renderHook((current: DraftProps) => useLadoAutomationAccessDraft(current), { initialProps: props, wrapper });
}

beforeEach(() => {
	mocks.ladoProjects = ["demo"];
	mocks.stored = {};
	mocks.accessReads = [];
	mocks.updateAccess.mockReset();
});

describe("useLadoAutomationAccessDraft", () => {
	it("is shown only for a local automation of a LADO mode project", () => {
		expect(draftHook({ open: true, local: true, projectId: "demo" }).result.current.visible).toBe(true);
		expect(draftHook({ open: true, local: true, projectId: "plain" }).result.current.visible).toBe(false);
		expect(draftHook({ open: true, local: false, projectId: "demo" }).result.current.visible).toBe(false);
		expect(draftHook({ open: false, local: true, projectId: "demo" }).result.current.visible).toBe(false);
		// The Scratchpad is no project LADO governs.
		mocks.ladoProjects.push("__standalone__");
		expect(draftHook({ open: true, local: true, projectId: "__standalone__" }).result.current.visible).toBe(false);
	});

	it("starts a new automation read-only and saves only a change from that", () => {
		const { result } = draftHook({ open: true, local: true, projectId: "demo" });
		expect(result.current.value).toBe("read_only");
		expect(result.current.changed).toBeUndefined();
		act(() => result.current.setValue("writes"));
		expect(result.current).toMatchObject({ value: "writes", changed: "writes" });
		act(() => result.current.setValue("read_only"));
		expect(result.current.changed).toBeUndefined();
	});

	it("shows an edited automation's stored value and compares with it", () => {
		mocks.stored = { "automation-1": { access: "writes" } };
		const { result } = draftHook({ open: true, local: true, projectId: "demo", automationId: "automation-1" });
		expect(result.current).toMatchObject({ value: "writes", changed: undefined });
		act(() => result.current.setValue("read_only"));
		expect(result.current.changed).toBe("read_only");
	});

	it("reads no stored value outside LADO mode and forgets a pick when the form opens again", () => {
		draftHook({ open: true, local: true, projectId: "plain", automationId: "automation-1" });
		expect(mocks.accessReads.every((read) => read.enabled === false)).toBe(true);

		const { result, rerender } = draftHook({ open: true, local: true, projectId: "demo" });
		act(() => result.current.setValue("writes"));
		rerender({ open: false, local: true, projectId: "demo" });
		expect(result.current.changed).toBeUndefined();
		rerender({ open: true, local: true, projectId: "demo" });
		expect(result.current).toMatchObject({ value: "read_only", changed: undefined });
	});
});

describe("LadoAutomationAccessField", () => {
	function draft(fields: Partial<LadoAutomationAccessDraft> = {}): LadoAutomationAccessDraft {
		return { visible: true, value: "read_only", setValue: vi.fn(), changed: undefined, ...fields };
	}

	it("renders nothing when the automation has no run mode", () => {
		const { container } = render(<LadoAutomationAccessField draft={draft({ visible: false })} />);
		expect(container).toBeEmptyDOMElement();
	});

	it("offers read-only, worker access and changes code with what read-only means", async () => {
		const user = userEvent.setup();
		const setValue = vi.fn();
		render(<LadoAutomationAccessField draft={draft({ setValue })} />);
		const select = screen.getByRole("combobox", { name: "LADO run mode" });
		expect(select).toHaveTextContent("Read-only");
		expect(screen.getByText(/runs as a read-only session/)).toBeInTheDocument();
		await user.click(select);
		expect(screen.getAllByRole("option").map((option) => option.textContent)).toEqual([
			"Read-only",
			"Worker access — up to the project's permission ceiling",
			"Changes code — does not start in LADO mode",
		]);
		await user.click(screen.getByRole("option", { name: "Changes code — does not start in LADO mode" }));
		expect(setValue).toHaveBeenCalledWith("writes");
	});

	it("says what the picked mode means: worker access names what it blocks and what it does not", () => {
		const { rerender } = render(<LadoAutomationAccessField draft={draft({ value: "worker" })} />);
		const hint = screen.getByTestId("lado-automation-access-hint");
		expect(hint).toHaveTextContent(/up to the project's permission ceiling, without an allowance list/);
		expect(hint).toHaveTextContent(/cannot push, open or merge pull requests, claim a pull request, or start or message other sessions/);
		expect(hint).toHaveTextContent(/does not stop writes to a production database or changes to files outside the repository/);
		expect(hint).toHaveTextContent(/asks for your confirmation in the desktop app/);
		rerender(<LadoAutomationAccessField draft={draft({ value: "writes" })} />);
		expect(screen.getByTestId("lado-automation-access-hint")).toHaveTextContent("LADO mode does not start an automation that changes code.");
	});
});

describe("useSaveLadoAutomationAccess", () => {
	it("saves a changed run mode and does nothing without one", async () => {
		const onError = vi.fn();
		const { result } = renderHook(() => useSaveLadoAutomationAccess(onError), { wrapper });
		await act(() => result.current("automation-1", undefined));
		expect(mocks.updateAccess).not.toHaveBeenCalled();
		mocks.updateAccess.mockResolvedValueOnce({ status: "changed", view: { access: "writes" } });
		await act(() => result.current("automation-1", "writes"));
		expect(mocks.updateAccess).toHaveBeenCalledWith({ automationId: "automation-1", access: "writes" });
		expect(onError).not.toHaveBeenCalled();
	});

	it("words a refusal instead of failing the saved form", async () => {
		mocks.updateAccess.mockRejectedValueOnce(new LadoApiError("bad", "LADO_AUTOMATION_ACCESS_INVALID"));
		const onError = vi.fn();
		const { result } = renderHook(() => useSaveLadoAutomationAccess(onError), { wrapper });
		await act(() => result.current("automation-1", "writes"));
		expect(onError).toHaveBeenCalledWith("Choose read-only, worker access or changes code as the automation's run mode.");
	});

	it("says why worker access was not saved: cancelled, desktop only or refused", async () => {
		const onError = vi.fn();
		const { result } = renderHook(() => useSaveLadoAutomationAccess(onError), { wrapper });
		mocks.updateAccess.mockResolvedValueOnce({ status: "cancelled" });
		await act(() => result.current("automation-1", "worker"));
		expect(onError).toHaveBeenLastCalledWith("Worker access was not confirmed, so the run mode did not change.");
		mocks.updateAccess.mockResolvedValueOnce({ status: "desktop_only", message: "Worker access can be turned on only in the desktop app." });
		await act(() => result.current("automation-1", "worker"));
		expect(onError).toHaveBeenLastCalledWith("Worker access can be turned on only in the desktop app.");
		mocks.updateAccess.mockResolvedValueOnce({ status: "error", message: "The presence proof was already used.", code: "LADO_PRESENCE_REPLAYED" });
		await act(() => result.current("automation-1", "worker"));
		expect(onError).toHaveBeenLastCalledWith("The presence proof was already used.");
		expect(mocks.updateAccess).toHaveBeenCalledWith({ automationId: "automation-1", access: "worker" });
	});
});
