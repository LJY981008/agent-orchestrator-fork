import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useLadoProjectSettings } from "../../hooks/useLado";
import { apiClient } from "../../lib/api-client";
import { aoBridge } from "../../lib/bridge";
import type { LadoProjectSettings } from "../../lib/lado";
import { LadoProjectBrowserCard } from "./LadoProjectBrowserCard";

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
	orchestratorAutoClear: { enabled: true, idleMinutes: 60, contextTokens: 80000 },
	browserRoles: { single: true, part: true, integration: true },
};

const get = apiClient.GET as unknown as ReturnType<typeof vi.fn>;
const put = apiClient.PUT as unknown as ReturnType<typeof vi.fn>;

// The card gets the settings the page read, as in LadoProjectSection.
function Page() {
	const { data } = useLadoProjectSettings("demo");
	return data ? <LadoProjectBrowserCard projectId="demo" settings={data} /> : null;
}

async function renderCard(current = settings) {
	get.mockResolvedValue({ data: current, error: undefined });
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	render(
		<QueryClientProvider client={client}>
			<Page />
		</QueryClientProvider>,
	);
	return screen.findByTestId("lado-project-browser");
}

const toggle = (name: string) => screen.getByRole("switch", { name });

afterEach(() => {
	cleanup();
	vi.restoreAllMocks();
	vi.clearAllMocks();
});

beforeEach(() => {
	put.mockReset();
});

// #193: which execution workers get the isolated worker browser. The change
// goes through the desktop app's confirmation.
describe("LadoProjectBrowserCard", () => {
	it("shows a switch for each execution role, on by default, and what it cannot change", async () => {
		const card = await renderCard();
		expect(within(card).getAllByRole("switch")).toHaveLength(3);
		for (const name of ["Execution worker", "Part worker", "Integration worker"]) expect(toggle(name)).toBeChecked();
		expect(card).toHaveTextContent("fully applies to runs dispatched afterwards");
		expect(card).toHaveTextContent("Read-only roles such as planning, plan review, the knowledge gardener and the completion judge can never use it.");
	});

	it("shows the roles the project turned off", async () => {
		await renderCard({ ...settings, browserRoles: { single: true, part: false, integration: true } });
		expect(toggle("Execution worker")).toBeChecked();
		expect(toggle("Part worker")).not.toBeChecked();
		expect(toggle("Integration worker")).toBeChecked();
	});

	it("asks the desktop app for all three roles and shows the value it saved", async () => {
		const browserRoles = { single: true, part: true, integration: false };
		const change = vi
			.spyOn(aoBridge.lado!.presence!, "changeBrowserRoles")
			.mockResolvedValue({ status: "changed", settings: { ...settings, browserRoles } });
		await renderCard();
		await userEvent.setup().click(toggle("Integration worker"));
		expect(change).toHaveBeenCalledWith("demo", browserRoles);
		await waitFor(() => expect(toggle("Integration worker")).not.toBeChecked());
		expect(toggle("Execution worker")).toBeChecked();
		expect(put).not.toHaveBeenCalled();
	});

	it("keeps the saved value when the developer cancels", async () => {
		const change = vi.spyOn(aoBridge.lado!.presence!, "changeBrowserRoles").mockResolvedValue({ status: "cancelled" });
		await renderCard();
		await userEvent.setup().click(toggle("Execution worker"));
		expect(change).toHaveBeenCalledOnce();
		await waitFor(() => expect(toggle("Execution worker")).toBeEnabled());
		expect(toggle("Execution worker")).toBeChecked();
		expect(screen.queryByRole("alert")).not.toBeInTheDocument();
		expect(put).not.toHaveBeenCalled();
	});

	it("keeps the saved value and says why when the change fails", async () => {
		vi.spyOn(aoBridge.lado!.presence!, "changeBrowserRoles").mockResolvedValue({
			status: "error",
			code: "LADO_PRESENCE_EXPIRED",
			message: "expired",
		});
		await renderCard();
		await userEvent.setup().click(toggle("Part worker"));
		expect(await screen.findByRole("alert")).toBeInTheDocument();
		expect(toggle("Part worker")).toBeChecked();
	});

	it("without the desktop app asks the daemon, and points to the app when it refuses", async () => {
		put.mockResolvedValue({ data: undefined, error: { code: "LADO_PRESENCE_UNAVAILABLE", message: "no desktop" } });
		await renderCard();
		await userEvent.setup().click(toggle("Execution worker"));
		expect(await screen.findByRole("alert")).toHaveTextContent("Changing the worker browser needs the AO desktop app.");
		expect(put).toHaveBeenCalledWith("/api/v1/lado/projects/{projectId}/settings", {
			params: { path: { projectId: "demo" } },
			body: { browserRoles: { single: false, part: true, integration: true } },
		});
		expect(toggle("Execution worker")).toBeChecked();
	});
});
