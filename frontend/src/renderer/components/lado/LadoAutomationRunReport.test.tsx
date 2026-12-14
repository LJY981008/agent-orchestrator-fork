import { act, render, renderHook, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { LadoAutomationRunReport as RunReport } from "../../lib/lado-automations";
import { TooltipProvider } from "../ui/tooltip";
import { LadoAutomationRunReport, useLadoAutomationRunReportsByRun } from "./LadoAutomationRunReport";

const mocks = vi.hoisted(() => ({
	ladoProjects: [] as string[],
	reports: undefined as RunReport[] | undefined,
	reads: [] as Array<{ automationId?: string; enabled?: boolean }>,
}));

vi.mock("../../hooks/useLado", () => ({
	useLadoMode: (projectId?: string) => Boolean(projectId && mocks.ladoProjects.includes(projectId)),
	useLadoAutomationRunReports: (automationId?: string, enabled = true) => {
		mocks.reads.push({ automationId, enabled });
		return { data: enabled ? mocks.reports : undefined };
	},
}));

const done: RunReport = {
	runId: "run-2",
	sessionId: "sess-2",
	reportId: "rep-2",
	state: "done",
	note: "\n  Wrote the report to the artifacts  \nsecond line",
	reportedAt: "2026-12-13T09:19:00Z",
	settledAt: "2026-12-13T09:19:05Z",
};

beforeEach(() => {
	mocks.ladoProjects = ["demo"];
	mocks.reports = undefined;
	mocks.reads = [];
});

describe("useLadoAutomationRunReportsByRun", () => {
	it("maps the reports by run in a LADO mode project", () => {
		mocks.reports = [done, { ...done, runId: "run-1", state: "stuck", note: "the DB is down" }];
		const { result } = renderHook(() => useLadoAutomationRunReportsByRun({ id: "automation-1", projectId: "demo" }));
		expect(result.current.get("run-2")).toBe(done);
		expect(result.current.get("run-1")?.state).toBe("stuck");
		expect(mocks.reads.at(-1)).toEqual({ automationId: "automation-1", enabled: true });
	});

	it("reads nothing outside LADO mode", () => {
		mocks.reports = [done];
		const { result } = renderHook(() => useLadoAutomationRunReportsByRun({ id: "automation-1", projectId: "plain" }));
		expect(result.current.size).toBe(0);
		expect(mocks.reads.every((read) => read.enabled === false)).toBe(true);
	});
});

describe("LadoAutomationRunReport", () => {
	afterEach(() => {
		vi.restoreAllMocks();
	});

	function renderReport(report: RunReport | undefined) {
		return render(
			<TooltipProvider delayDuration={0}>
				<LadoAutomationRunReport report={report} />
			</TooltipProvider>,
		);
	}

	it("renders nothing for a run no report closed", () => {
		const { container } = renderReport(undefined);
		expect(container).toBeEmptyDOMElement();
	});

	it("shows the state and the note's first line, without a tooltip while it fits", () => {
		renderReport(done);
		const line = screen.getByTestId("lado-automation-run-report");
		expect(line).toHaveTextContent("Reported done: Wrote the report to the artifacts");
		expect(line).not.toHaveAttribute("tabindex");
	});

	it("names each state, and only the state for an empty note", () => {
		const { rerender } = renderReport({ ...done, state: "needs_input", note: "  " });
		expect(screen.getByTestId("lado-automation-run-report")).toHaveTextContent(/^Reported needs input$/);
		rerender(
			<TooltipProvider delayDuration={0}>
				<LadoAutomationRunReport report={{ ...done, state: "stuck", note: "the DB is down" }} />
			</TooltipProvider>,
		);
		expect(screen.getByTestId("lado-automation-run-report")).toHaveTextContent("Reported stuck: the DB is down");
	});

	it("shows the whole note on hover and focus once the row cuts the line off", async () => {
		// jsdom lays nothing out: make every element wider than its box.
		vi.spyOn(HTMLElement.prototype, "scrollWidth", "get").mockReturnValue(400);
		vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(100);
		const user = userEvent.setup();
		renderReport(done);
		const line = screen.getByTestId("lado-automation-run-report");
		await act(async () => {});
		expect(line).toHaveAttribute("tabindex", "0");
		await user.hover(line);
		expect(await screen.findByRole("tooltip")).toHaveTextContent("Wrote the report to the artifacts second line");
	});
});
