import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { apiClient } from "../../lib/api-client";
import type { LadoProjectSettings } from "../../lib/lado";
import { LadoProjectOrchestratorAutoClearCard } from "./LadoProjectOrchestratorAutoClearCard";

vi.mock("../../lib/api-client", async (original) => ({
	...(await original<typeof import("../../lib/api-client")>()),
	apiClient: { GET: vi.fn(), POST: vi.fn(), PATCH: vi.fn(), PUT: vi.fn() },
}));

const settings: LadoProjectSettings = {
	projectId: "demo",
	ladoMode: true,
	maxConcurrent: 1,
	checkCommands: [],
	checkCommandsSha256: "4f53cda18c2baa0c0354bb5f9a3ecbe5ed12ab4d8e11ba873c2f11161202b945",
	checkTimeoutMinutes: 30,
	overlapWait: false,
	overlapIgnore: [],
	overlapIgnoreIsDefault: true,
	reviewStart: "with_checks",
	orchestratorAutoClear: { enabled: true, idleMinutes: 60, contextTokens: 80000 }, browserRoles: { single: true, part: true, integration: true },
};

const put = apiClient.PUT as unknown as ReturnType<typeof vi.fn>;
const path = "/api/v1/lado/projects/{projectId}/settings";
const SWITCH = "Clear an idle orchestrator chat with a large context";
const IDLE = "Idle minutes";
const CONTEXT = "Context size (thousand tokens)";

function renderCard(current = settings) {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	return render(
		<QueryClientProvider client={client}>
			<LadoProjectOrchestratorAutoClearCard projectId="demo" settings={current} />
		</QueryClientProvider>,
	);
}

afterEach(() => {
	cleanup();
	vi.clearAllMocks();
});

beforeEach(() => {
	put.mockImplementation(
		async (_path: string, init: { body: { orchestratorAutoClear: LadoProjectSettings["orchestratorAutoClear"] } }) => ({
			data: { ...settings, orchestratorAutoClear: init.body.orchestratorAutoClear },
			error: undefined,
		}),
	);
});

// #186: on by default at 60 minutes and 80k tokens; the switch saves at once,
// the numbers wait for Save and are saved in tokens.
describe("LadoProjectOrchestratorAutoClearCard", () => {
	it("shows the saved setting and says what it does", () => {
		renderCard();
		expect(screen.getByRole("switch", { name: SWITCH })).toBeChecked();
		expect(screen.getByRole("textbox", { name: IDLE })).toHaveValue("60");
		expect(screen.getByRole("textbox", { name: CONTEXT })).toHaveValue("80");
		const card = screen.getByTestId("lado-project-orchestrator-auto-clear");
		expect(card).toHaveTextContent("Only LADO-mode orchestrator chats on Claude");
		expect(card).toHaveTextContent("If the memo cannot be saved, nothing is cleared.");
	});

	it("turning it off sends the whole setting with enabled false", async () => {
		const user = userEvent.setup();
		renderCard();
		await user.click(screen.getByRole("switch", { name: SWITCH }));
		await waitFor(() =>
			expect(put).toHaveBeenCalledWith(path, {
				params: { path: { projectId: "demo" } },
				body: { orchestratorAutoClear: { enabled: false, idleMinutes: 60, contextTokens: 80000 } },
			}),
		);
	});

	it("turning it on again sends enabled true and the numbers are disabled while off", async () => {
		const user = userEvent.setup();
		renderCard({ ...settings, orchestratorAutoClear: { enabled: false, idleMinutes: 30, contextTokens: 120000 } });
		expect(screen.getByRole("textbox", { name: IDLE })).toBeDisabled();
		expect(screen.getByRole("textbox", { name: CONTEXT })).toBeDisabled();
		expect(screen.getByTestId("lado-auto-clear-save")).toBeDisabled();
		await user.click(screen.getByRole("switch", { name: SWITCH }));
		await waitFor(() =>
			expect(put).toHaveBeenCalledWith(path, expect.objectContaining({ body: { orchestratorAutoClear: { enabled: true, idleMinutes: 30, contextTokens: 120000 } } })),
		);
	});

	it("saves the numbers in tokens", async () => {
		const user = userEvent.setup();
		renderCard();
		const save = screen.getByTestId("lado-auto-clear-save");
		expect(save).toBeDisabled();
		await user.clear(screen.getByRole("textbox", { name: IDLE }));
		await user.type(screen.getByRole("textbox", { name: IDLE }), "90");
		await user.clear(screen.getByRole("textbox", { name: CONTEXT }));
		await user.type(screen.getByRole("textbox", { name: CONTEXT }), "150");
		expect(screen.getByText("Unsaved changes")).toBeInTheDocument();
		await user.click(save);
		await waitFor(() =>
			expect(put).toHaveBeenCalledWith(path, {
				params: { path: { projectId: "demo" } },
				body: { orchestratorAutoClear: { enabled: true, idleMinutes: 90, contextTokens: 150000 } },
			}),
		);
	});

	it("shows a size saved off the thousand rounded and keeps it when only the minutes change", async () => {
		const user = userEvent.setup();
		renderCard({ ...settings, orchestratorAutoClear: { enabled: true, idleMinutes: 60, contextTokens: 80500 } });
		expect(screen.getByRole("textbox", { name: CONTEXT })).toHaveValue("81");
		expect(screen.queryByTestId("lado-auto-clear-range-contextThousands")).not.toBeInTheDocument();
		await user.clear(screen.getByRole("textbox", { name: IDLE }));
		await user.type(screen.getByRole("textbox", { name: IDLE }), "45");
		await user.click(screen.getByTestId("lado-auto-clear-save"));
		await waitFor(() =>
			expect(put).toHaveBeenCalledWith(path, {
				params: { path: { projectId: "demo" } },
				body: { orchestratorAutoClear: { enabled: true, idleMinutes: 45, contextTokens: 80500 } },
			}),
		);
	});

	it("names an out-of-range value and does not save it", async () => {
		const user = userEvent.setup();
		renderCard();
		await user.clear(screen.getByRole("textbox", { name: IDLE }));
		await user.type(screen.getByRole("textbox", { name: IDLE }), "4");
		expect(screen.getByTestId("lado-auto-clear-range-idleMinutes")).toHaveTextContent("Enter a whole number from 5 to 1440.");
		expect(screen.getByRole("textbox", { name: IDLE })).toHaveAttribute("aria-invalid", "true");
		await user.clear(screen.getByRole("textbox", { name: CONTEXT }));
		await user.type(screen.getByRole("textbox", { name: CONTEXT }), "2001");
		expect(screen.getByTestId("lado-auto-clear-range-contextThousands")).toHaveTextContent("Enter a whole number from 10 to 2000.");
		await user.clear(screen.getByRole("textbox", { name: CONTEXT }));
		await user.type(screen.getByRole("textbox", { name: CONTEXT }), "8.5");
		expect(screen.getByTestId("lado-auto-clear-range-contextThousands")).toBeInTheDocument();
		const save = screen.getByTestId("lado-auto-clear-save");
		expect(save).toBeDisabled();
		await user.click(save);
		expect(put).not.toHaveBeenCalled();
	});

	it("shows a refused change below the setting", async () => {
		put.mockResolvedValue({
			data: undefined,
			error: { code: "LADO_ORCHESTRATOR_AUTO_CLEAR_INVALID", message: "orchestratorAutoClear.idleMinutes must be between 5 and 1440" },
		});
		const user = userEvent.setup();
		renderCard();
		await user.click(screen.getByRole("switch", { name: SWITCH }));
		expect(await screen.findByTestId("lado-auto-clear-error")).toHaveAttribute("role", "alert");
	});
});
