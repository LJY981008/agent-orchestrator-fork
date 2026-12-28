import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Connector } from "../../hooks/useConnectors";
import { blockedToolsText, type LadoConnectorAccess } from "../../hooks/useLadoConnectors";
import { apiClient } from "../../lib/api-client";
import { LADO_BLOCKED_TOOLS_SHOWN, LadoConnectorAccessDialog } from "./LadoConnectorAccessDialog";

const { changeConnectorAccess } = vi.hoisted(() => ({ changeConnectorAccess: vi.fn() }));
vi.mock("../../lib/bridge", () => ({ aoBridge: { lado: { presence: { changeConnectorAccess } } } }));
vi.mock("../../hooks/useWorkspaceQuery", () => ({
	useWorkspaceQuery: vi.fn(() => ({ data: [{ id: "__standalone__", name: "Sessions" }, { id: "p1", name: "api" }, { id: "p2", name: "website" }, { id: "remote", name: "remote", hostId: "vm" }] })),
}));

const SECRET = "lab-secret-marker-253";
const stamp = new Date(0).toISOString();
const slack: Connector = {
	id: "c9", key: "slack", name: "Slack", transport: "http", url: "https://mcp.slack.com/mcp", args: [], envKeys: [], headerKeys: [],
	auth: "oauth", signedIn: true, enabled: true, status: "connected", tools: [], createdAt: stamp, updatedAt: stamp, projectIds: ["p1", "p2"],
	lado: {
		receivers: "orchestrator",
		slack: true,
		identity: { teamId: "T1", teamName: "Partners", userId: "U1", userName: "jun" },
		app: { clientId: "123.456", redirect: "http", redirectUrl: "http://localhost:3001/oauth/mcp/callback", secretSaved: true },
	},
};
const access: LadoConnectorAccess = {
	connectorId: "c9",
	name: "Slack",
	receivers: "orchestrator",
	slack: true,
	sha256: "b".repeat(64),
	identity: { teamId: "T1", teamName: "Partners", userId: "U1", userName: "jun" },
	channels: { p1: [{ id: "C0PARTNER", name: "partner" }] },
	blocked: [
		{ name: "slack_search_public", args: ["query", "sort"], reason: "not_in_table" },
		{ name: "slack_read_channel", args: ["channel", "limit"], reason: "missing_args" },
	],
};

const ok = (data: unknown) => ({ data, error: undefined, response: new Response() }) as never;

function serve(current: LadoConnectorAccess = access) {
	return vi.spyOn(apiClient, "GET").mockImplementation((async () => ok(current)) as never);
}

function renderDialog(connector: Connector = slack, onClose = vi.fn()) {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	render(
		<QueryClientProvider client={client}>
			<LadoConnectorAccessDialog connector={connector} onClose={onClose} />
		</QueryClientProvider>,
	);
	return onClose;
}

afterEach(() => {
	cleanup();
	vi.restoreAllMocks();
	changeConnectorAccess.mockReset();
});

describe("LadoConnectorAccessDialog", () => {
	it("shows the blocked tools with the names, arguments and reasons the server announced", async () => {
		serve();
		renderDialog();
		const blocked = await screen.findByTestId("lado-blocked-tools");
		expect(within(blocked).getByText("slack_search_public(query, sort)")).toBeInTheDocument();
		expect(within(blocked).getByText("Not in Orchestrator's Slack tool table")).toBeInTheDocument();
		expect(within(blocked).getByText("slack_read_channel(channel, limit)")).toBeInTheDocument();
		expect(within(blocked).getByText("An expected argument is missing")).toBeInTheDocument();
		// No way to allow a tool from here: only a copy button.
		expect(within(blocked).getAllByRole("button").map((button) => button.textContent)).toEqual(["Copy all"]);
	});

	it("copies every blocked tool, one per line, and caps the list it shows", async () => {
		const many = Array.from({ length: LADO_BLOCKED_TOOLS_SHOWN + 3 }, (_, index) => ({ name: `tool_${index}`, args: ["a"], reason: "not_in_table" as const }));
		serve({ ...access, blocked: many });
		const user = userEvent.setup();
		const writeText = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
		renderDialog();
		const blocked = await screen.findByTestId("lado-blocked-tools");
		expect(blocked.querySelectorAll("[data-blocked-tool]")).toHaveLength(LADO_BLOCKED_TOOLS_SHOWN);
		expect(blocked).toHaveTextContent("…and 3 more. Copy all includes them.");
		await user.click(within(blocked).getByRole("button", { name: "Copy all" }));
		expect(writeText).toHaveBeenCalledWith(blockedToolsText(many));
		expect(blockedToolsText(many).split("\n")).toHaveLength(many.length);
	});

	it("shows who gets it, the Slack account and each project's channels, and never the secret", async () => {
		serve();
		renderDialog();
		expect(await screen.findByTestId("lado-access-identity")).toHaveTextContent("Partners as jun");
		expect(screen.getByRole("button", { name: "Sessions that get it" })).toHaveTextContent("Orchestrator only");
		expect(screen.getByText(/A chat you open yourself is a worker session/)).toBeInTheDocument();
		const api = document.querySelector('[data-project-channels="p1"]') as HTMLElement;
		expect(api).toHaveTextContent("api");
		expect(within(api).getByText("#partner (C0PARTNER)")).toBeInTheDocument();
		const website = document.querySelector('[data-project-channels="p2"]') as HTMLElement;
		expect(website).toHaveTextContent("No channels: nothing can be read or sent for this project.");
		expect(document.body.textContent).not.toContain(SECRET);
	});

	it("checks a typed channel next to the field and saves through the desktop confirmation", async () => {
		serve();
		changeConnectorAccess.mockResolvedValue({ status: "changed", access: { ...access, receivers: "all" } });
		const user = userEvent.setup();
		const onClose = renderDialog();
		const website = await waitFor(() => {
			const found = document.querySelector('[data-project-channels="p2"]') as HTMLElement | null;
			expect(found).not.toBeNull();
			return found as HTMLElement;
		});
		const id = within(website).getByRole("textbox", { name: "Channel ID for website" });
		await user.type(id, "D0DIRECT");
		expect(within(website).getByRole("alert")).toHaveTextContent("Use a channel ID that starts with C or G");
		expect(within(website).getByRole("button", { name: "Add" })).toBeDisabled();
		await user.clear(id);
		await user.type(id, "g0private");
		await user.type(within(website).getByRole("textbox", { name: "Channel name for website" }), "#ops");
		await user.click(within(website).getByRole("button", { name: "Add" }));
		expect(within(website).getByText("#ops (G0PRIVATE)")).toBeInTheDocument();

		await user.click(screen.getByRole("button", { name: "Sessions that get it" }));
		await user.click(await screen.findByRole("menuitem", { name: "Workers too" }));
		await user.click(screen.getByRole("button", { name: "Save" }));
		expect(changeConnectorAccess).toHaveBeenCalledWith({
			connectorId: "c9",
			receivers: "all",
			channels: { p1: [{ id: "C0PARTNER", name: "partner" }], p2: [{ id: "G0PRIVATE", name: "ops" }] },
		});
		await waitFor(() => expect(onClose).toHaveBeenCalled());
	});

	it("says only the desktop app can change it when there is no desktop bridge, and keeps the dialog", async () => {
		serve();
		changeConnectorAccess.mockResolvedValue(null);
		const user = userEvent.setup();
		const onClose = renderDialog();
		await screen.findByTestId("lado-access-identity");
		const api = document.querySelector('[data-project-channels="p1"]') as HTMLElement;
		await user.click(within(api).getByRole("button", { name: "Remove #partner (C0PARTNER)" }));
		await user.click(screen.getByRole("button", { name: "Save" }));
		expect(await screen.findByRole("alert")).toHaveTextContent("Only the AO desktop app can ask you to confirm this.");
		expect(changeConnectorAccess).toHaveBeenCalledWith({ connectorId: "c9", receivers: "orchestrator", channels: {} });
		expect(onClose).not.toHaveBeenCalled();
	});

	it("shows a refusal in words and a cancelled confirmation as unchanged", async () => {
		serve();
		changeConnectorAccess
			.mockResolvedValueOnce({ status: "error", code: "LADO_CONNECTOR_ACCESS_CHANGED", message: "changed" })
			.mockResolvedValueOnce({ status: "cancelled" });
		const user = userEvent.setup();
		renderDialog();
		await screen.findByTestId("lado-access-identity");
		await user.click(screen.getByRole("button", { name: "Sessions that get it" }));
		await user.click(await screen.findByRole("menuitem", { name: "Workers too" }));
		await user.click(screen.getByRole("button", { name: "Save" }));
		expect(await screen.findByRole("alert")).toHaveTextContent("The connector's access changed while this was open.");
		await user.click(screen.getByRole("button", { name: "Save" }));
		expect(await screen.findByRole("status")).toHaveTextContent("Not changed: the confirmation was cancelled.");
	});

	it("offers only who gets it for a connector that is not Slack, and sends no channels", async () => {
		const notion: Connector = { ...slack, id: "c2", key: "notion", name: "Notion", url: "https://mcp.notion.com/mcp", lado: { receivers: "all", slack: false } };
		serve({ ...access, connectorId: "c2", name: "Notion", slack: false, receivers: "all", identity: undefined, channels: null, blocked: [] });
		changeConnectorAccess.mockResolvedValue({ status: "cancelled" });
		const user = userEvent.setup();
		renderDialog(notion);
		expect(await screen.findByRole("button", { name: "Sessions that get it" })).toHaveTextContent("Workers too");
		expect(screen.queryByTestId("lado-blocked-tools")).toBeNull();
		expect(document.querySelector("[data-project-channels]")).toBeNull();
		expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
		await user.click(screen.getByRole("button", { name: "Sessions that get it" }));
		await user.click(await screen.findByRole("menuitem", { name: "Orchestrator only" }));
		await user.click(screen.getByRole("button", { name: "Save" }));
		expect(changeConnectorAccess).toHaveBeenCalledWith({ connectorId: "c2", receivers: "orchestrator", channels: {} });
	});
});
