import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { apiClient } from "../../lib/api-client";
import { aoBridge } from "../../lib/bridge";
import type { LadoAutomationAccess } from "../../lib/lado-automations";
import { LadoAutomationAllowancesSection } from "./LadoAutomationAllowancesSection";

const mocks = vi.hoisted(() => ({
	ladoProjects: [] as string[],
	view: undefined as LadoAutomationAccess | undefined,
}));

vi.mock("../../hooks/useLado", () => ({
	useLadoMode: (projectId?: string) => Boolean(projectId && mocks.ladoProjects.includes(projectId)),
	useLadoAutomationAccess: () => ({ data: mocks.view, error: null }),
}));

const automation = { id: "automation-1", projectId: "demo" };
const view: LadoAutomationAccess = {
	automationId: "automation-1",
	name: "Morning check",
	projectId: "demo",
	ladoMode: true,
	access: "read_only",
	allowances: [],
	allowancesSha256: "e".repeat(64),
};

function renderSection() {
	return render(
		<QueryClientProvider client={new QueryClient()}>
			<LadoAutomationAllowancesSection automation={automation} />
		</QueryClientProvider>,
	);
}

let change: ReturnType<typeof vi.spyOn>;
let put: ReturnType<typeof vi.spyOn>;

beforeEach(() => {
	mocks.ladoProjects = ["demo"];
	mocks.view = view;
	change = vi.spyOn(aoBridge.lado.presence, "changeAutomationAllowances").mockResolvedValue(null);
	put = vi.spyOn(apiClient, "PUT");
});

afterEach(() => {
	change.mockRestore();
	put.mockRestore();
});

describe("LadoAutomationAllowancesSection", () => {
	it("renders nothing outside LADO mode", () => {
		mocks.ladoProjects = [];
		const { container } = renderSection();
		expect(container).toBeEmptyDOMElement();
	});

	it("shows the run mode and no extra allowances by default", () => {
		renderSection();
		expect(screen.getByTestId("lado-automation-access")).toHaveTextContent("LADO run modeRead-only");
		expect(screen.getByText("No extra allowances")).toBeInTheDocument();
	});

	it("says a worker access automation's sessions do not use the extra allowances", () => {
		mocks.view = { ...view, access: "worker", allowances: [{ kind: "command", value: "psql -X -h db.internal -U readonly app" }] };
		renderSection();
		expect(screen.getByTestId("lado-automation-access")).toHaveTextContent("Worker access — up to the project's permission ceiling");
		expect(screen.getByTestId("lado-automation-allowances-unused")).toHaveTextContent(
			"With worker access these allowances are not used: the sessions run up to the project's permission ceiling.",
		);
	});

	it("does not say so for a read-only automation", () => {
		renderSection();
		expect(screen.queryByTestId("lado-automation-allowances-unused")).not.toBeInTheDocument();
	});

	it("lists the stored allowances with their kinds and a code-changing run mode", () => {
		mocks.view = {
			...view,
			access: "writes",
			allowances: [
				{ kind: "command", value: "psql -X -h db.internal -U readonly app" },
				{ kind: "http_get", value: "https://api.example.com/v1/" },
				{ kind: "tool", value: "mcp__claude-in-chrome__read_page" },
			],
		};
		renderSection();
		expect(screen.getByTestId("lado-automation-access")).toHaveTextContent("Changes code — does not start in LADO mode");
		const items = within(screen.getByTestId("lado-automation-allowances")).getAllByRole("listitem");
		expect(items.map((item) => item.textContent)).toEqual([
			"Command prefixpsql -X -h db.internal -U readonly app",
			"HTTP GET URL prefixhttps://api.example.com/v1/",
			"Tool namemcp__claude-in-chrome__read_page",
		]);
	});

	it("edits rows and saves the trimmed list through the desktop bridge only", async () => {
		const user = userEvent.setup();
		mocks.view = { ...view, allowances: [{ kind: "command", value: "psql -X -h db.internal -U readonly app" }] };
		change.mockResolvedValue({ status: "changed", view: { ...mocks.view, allowances: [] } });
		renderSection();
		await user.click(screen.getByRole("button", { name: "Edit" }));
		const editor = screen.getByTestId("lado-automation-allowance-editor");
		expect(within(editor).getByText(/Saving asks for your confirmation in the desktop app/)).toBeInTheDocument();
		expect(within(editor).getByRole("textbox", { name: /^Command words/ })).toHaveValue("psql -X -h db.internal -U readonly app");

		// A new row, turned into an HTTP GET prefix; a blank one is left out.
		await user.click(within(editor).getByRole("button", { name: "Add allowance" }));
		const rows = within(editor).getAllByTestId("lado-automation-allowance-row");
		await user.click(within(rows[1]!).getByRole("combobox", { name: "Command prefix" }));
		await user.click(screen.getByRole("option", { name: "HTTP GET URL prefix" }));
		await user.type(within(editor).getByRole("textbox", { name: /^URL prefix/ }), "  https://api.example.com/v1/ ");
		await user.click(within(editor).getByRole("button", { name: "Add allowance" }));
		await user.click(within(editor).getByRole("button", { name: "Save allowances" }));

		await waitFor(() => expect(change).toHaveBeenCalledWith({
			automationId: "automation-1",
			allowances: [
				{ kind: "command", value: "psql -X -h db.internal -U readonly app" },
				{ kind: "http_get", value: "https://api.example.com/v1/" },
			],
		}));
		expect(put).not.toHaveBeenCalled();
		// Saved: the editor closes.
		await waitFor(() => expect(screen.queryByTestId("lado-automation-allowance-editor")).not.toBeInTheDocument());
	});

	it("removes a row", async () => {
		const user = userEvent.setup();
		mocks.view = { ...view, allowances: [{ kind: "tool", value: "mcp__claude-in-chrome__read_page" }] };
		change.mockResolvedValue({ status: "changed", view });
		renderSection();
		await user.click(screen.getByRole("button", { name: "Edit" }));
		await user.click(screen.getByRole("button", { name: "Remove allowance" }));
		expect(screen.queryAllByTestId("lado-automation-allowance-row")).toHaveLength(0);
		await user.click(screen.getByRole("button", { name: "Save allowances" }));
		await waitFor(() => expect(change).toHaveBeenCalledWith({ automationId: "automation-1", allowances: [] }));
	});

	it("keeps editing when the developer cancels the desktop confirmation", async () => {
		const user = userEvent.setup();
		change.mockResolvedValue({ status: "cancelled" });
		renderSection();
		await user.click(screen.getByRole("button", { name: "Edit" }));
		await user.click(screen.getByRole("button", { name: "Save allowances" }));
		await waitFor(() => expect(change).toHaveBeenCalled());
		expect(screen.getByTestId("lado-automation-allowance-editor")).toBeInTheDocument();
		expect(screen.queryByRole("alert")).not.toBeInTheDocument();
	});

	it("words a refusal from LADO next to the editor", async () => {
		const user = userEvent.setup();
		change.mockResolvedValue({ status: "error", code: "LADO_AUTOMATION_ALLOWANCES_INVALID", message: "invalid", details: { problems: [] } });
		renderSection();
		await user.click(screen.getByRole("button", { name: "Edit" }));
		await user.click(screen.getByRole("button", { name: "Save allowances" }));
		expect(await screen.findByRole("alert")).toHaveTextContent(/An allowance is not valid/);
		expect(screen.getByTestId("lado-automation-allowance-editor")).toBeInTheDocument();
	});

	it("says only the desktop app can change the list when there is no bridge", async () => {
		const user = userEvent.setup();
		renderSection();
		await user.click(screen.getByRole("button", { name: "Edit" }));
		await user.click(screen.getByRole("button", { name: "Save allowances" }));
		expect(await screen.findByRole("alert")).toHaveTextContent("Extra allowances can be changed only in the desktop app.");
		expect(put).not.toHaveBeenCalled();
	});

	it("holds Add at the daemon's limit of 20 and closes on Cancel without saving", async () => {
		const user = userEvent.setup();
		mocks.view = { ...view, allowances: Array.from({ length: 20 }, (_, index) => ({ kind: "tool" as const, value: `tool_${index}` })) };
		renderSection();
		await user.click(screen.getByRole("button", { name: "Edit" }));
		expect(screen.getByRole("button", { name: "Add allowance" })).toBeDisabled();
		await user.click(screen.getByRole("button", { name: "Cancel" }));
		expect(screen.queryByTestId("lado-automation-allowance-editor")).not.toBeInTheDocument();
		expect(change).not.toHaveBeenCalled();
	});
});
