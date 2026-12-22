import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { apiClient } from "../../../lib/api-client";
import { aoBridge } from "../../../lib/bridge";
import * as hostClients from "../../../lib/host-clients";
import type { AgentMcpServer } from "../../../hooks/useAgentMcpServers";
import type { AgentId } from "../../../lib/agent-options";
import { useUiStore } from "../../../stores/ui-store";
import { daemonCalls, routeDaemon, setupInventory, setupItem, type DaemonAnswer } from "../../../test/lado-setup-fixtures";
import { HarnessConnectorsPanel } from "./HarnessConnectorsPanel";

vi.mock("../../../lib/api-client", async (original) => ({
	...(await original<typeof import("../../../lib/api-client")>()),
	apiClient: { GET: vi.fn(), POST: vi.fn(), PUT: vi.fn(), PATCH: vi.fn(), DELETE: vi.fn() },
}));

const INVENTORY = "/api/v1/lado/setup/inventory";

const server = (over: Partial<AgentMcpServer>): AgentMcpServer => ({
	name: "", source: "user", transport: "http", target: "", status: "connected",
	canSignIn: false, canSignOut: false, canRemove: false, canToggle: false, ...over,
});

/** LADO's local setup as the daemon answers it; by default nothing adopted. */
let inventory: DaemonAnswer;

beforeEach(() => {
	inventory = { data: setupInventory() };
	routeDaemon(apiClient, { [`GET ${INVENTORY}`]: () => inventory });
	useUiStore.setState({ settingsModal: null });
});

function mount(agentId: AgentId, servers: AgentMcpServer[], hostId?: string) {
	const post = vi.fn(async () => ({ data: undefined }));
	const client = { GET: vi.fn(async () => ({ data: { servers } })), POST: post, DELETE: vi.fn() };
	const forHost = vi.spyOn(hostClients, "clientForSessionHost").mockReturnValue(client as never);
	render(
		<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
			<HarnessConnectorsPanel agentId={agentId} hostId={hostId} />
		</QueryClientProvider>,
	);
	return { post, client, forHost };
}

afterEach(() => vi.restoreAllMocks());

it("groups Claude Code's servers by where they come from and offers what each allows", async () => {
	const { post, client, forHost } = mount("claude-code", [
		server({ name: "linear", target: "https://mcp.linear.app/mcp", canSignOut: true, canRemove: true }),
		server({ name: "plugin:context7:context7", source: "plugin", plugin: "context7", status: "needs-auth", canSignIn: true }),
		server({ name: "claude.ai Slack", source: "claude.ai", status: "needs-auth" }),
	], "air");
	const user = userEvent.setup();
	await screen.findByText("linear");
	const yours = screen.getByRole("heading", { name: "Your servers" }).closest("section")!;
	expect(within(yours).getByText("linear")).toBeInTheDocument();
	expect(within(yours).getByText("Connected")).toBeInTheDocument();
	const plugins = screen.getByRole("heading", { name: "From plugins" }).closest("section")!;
	expect(within(plugins).getByText("context7")).toBeInTheDocument();
	expect(within(plugins).getByRole("button", { name: "Sign in" })).toBeInTheDocument();
	const claudeAi = screen.getByRole("heading", { name: "From claude.ai" }).closest("section")!;
	expect(within(claudeAi).getByText("Slack")).toBeInTheDocument();
	expect(within(claudeAi).getByRole("button", { name: "Connect on claude.ai" })).toBeInTheDocument();
	expect(within(claudeAi).queryByRole("button", { name: "Sign in" })).not.toBeInTheDocument();
	expect(forHost).toHaveBeenCalledWith("air");

	await user.click(within(yours).getByRole("button", { name: "Actions for linear" }));
	await user.click(await screen.findByRole("menuitem", { name: "Remove" }));
	await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Remove" }));
	expect(post).toHaveBeenCalledWith("/api/v1/agents/{agent}/mcp-servers/remove", { params: { path: { agent: "claude-code" } }, body: { name: "linear" } });
	await vi.waitFor(() => expect(client.GET).toHaveBeenCalledTimes(2));
});

it("says Signed in once the agent finishes a sign-in the browser completed", async () => {
	vi.spyOn(aoBridge.app, "openExternal").mockResolvedValue(undefined as never);
	const { client } = mount("claude-code", [
		server({ name: "plugin:context7:context7", source: "plugin", plugin: "context7", status: "needs-auth", canSignIn: true }),
	]);
	client.POST.mockResolvedValue({ data: { id: "s1", authorizationUrl: "https://context7.example/authorize?redirect_uri=x", needsAddress: true } } as never);
	let finished = false;
	client.GET.mockImplementation((async (path: string) => (path.endsWith("{signInId}")
		? { data: { id: "s1", authorizationUrl: "", needsAddress: !finished, output: finished ? "Authentication successful." : undefined } }
		: { data: { servers: [] } })) as never);
	const user = userEvent.setup();
	await user.click(await screen.findByRole("button", { name: "Sign in" }));
	await vi.waitFor(() => expect(client.GET).toHaveBeenCalledWith("/api/v1/agents/{agent}/mcp-servers/sign-ins/{signInId}", { params: { path: { agent: "claude-code", signInId: "s1" } } }));
	expect(screen.queryByText("Signed in.")).not.toBeInTheDocument();
	finished = true;
	expect(await screen.findByText("Signed in.", undefined, { timeout: 4000 })).toBeInTheDocument();
});

it("keeps waiting after a pasted address until the agent reports how the sign-in ended", async () => {
	vi.spyOn(aoBridge.app, "openExternal").mockResolvedValue(undefined as never);
	const { client } = mount("codex", [
		server({ name: "tracker", status: "needs-auth", canSignIn: true }),
	]);
	client.POST.mockImplementation((async (path: string) => ({ data: { id: "s1", authorizationUrl: path.endsWith("/finish") ? "" : "https://tracker.example/authorize", needsAddress: true } })) as never);
	let ended = false;
	client.GET.mockImplementation((async (path: string) => (path.endsWith("{signInId}")
		? { data: { id: "s1", authorizationUrl: "", needsAddress: !ended, error: ended ? "The sign-in did not finish. Start again." : undefined } }
		: { data: { servers: [] } })) as never);
	const user = userEvent.setup();
	await user.click(await screen.findByRole("button", { name: "Sign in" }));
	await user.type(await screen.findByLabelText("Page did not load after you approved? Paste its address."), "http://127.0.0.1:9/cb?code=1");
	await user.click(screen.getByRole("button", { name: "Finish" }));
	await vi.waitFor(() => expect(client.POST).toHaveBeenCalledWith("/api/v1/agents/{agent}/mcp-servers/sign-ins/{signInId}/finish", expect.anything()));
	expect(screen.queryByText("Signed in.")).not.toBeInTheDocument();
	ended = true;
	expect(await screen.findByRole("alert", undefined, { timeout: 4000 })).toHaveTextContent("The sign-in did not finish.");
	expect(screen.queryByText("Signed in.")).not.toBeInTheDocument();
});

it("turns a Codex server off with its switch and adds one from a URL", async () => {
	const nodeRepl = server({ name: "node_repl", transport: "stdio", target: "node repl", status: "on", enabled: true, canToggle: true, canRemove: true });
	const servers = [nodeRepl, server({ name: "codex_app", source: "plugin", transport: "stdio", status: "off", enabled: false })];
	const { post } = mount("codex", servers);
	post.mockImplementation(async () => {
		servers[0] = { ...nodeRepl, status: "off", enabled: false };
		return { data: undefined };
	});
	const user = userEvent.setup();
	const toggle = await screen.findByRole("switch", { name: "Use node_repl" });
	expect(toggle).toBeChecked();
	await user.click(toggle);
	expect(post).toHaveBeenCalledWith("/api/v1/agents/{agent}/mcp-servers/enabled", { params: { path: { agent: "codex" } }, body: { name: "node_repl", enabled: false } });
	await vi.waitFor(() => expect(screen.getByRole("switch", { name: "Use node_repl" })).not.toBeChecked());
	expect(screen.queryByRole("switch", { name: "Use codex_app" })).not.toBeInTheDocument();

	await user.click(screen.getByRole("button", { name: "Add server" }));
	const dialog = await screen.findByRole("dialog");
	await user.type(within(dialog).getByLabelText("Name"), "linear");
	await user.type(within(dialog).getByLabelText("URL or command"), "https://mcp.linear.app/mcp");
	await user.click(within(dialog).getByRole("button", { name: "Add" }));
	expect(post).toHaveBeenCalledWith("/api/v1/agents/{agent}/mcp-servers", { params: { path: { agent: "codex" } }, body: { name: "linear", target: "https://mcp.linear.app/mcp" } });
	await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
});

// LADO fork (#162): what LADO sessions get from this list.

const CLAUDE_NOTICE = "LADO work sessions get only the servers you adopt from this list. A server you add here reaches them once you adopt it.";
const CODEX_NOTICE = "Codex sessions use this list as it is and also get the servers you adopt. Adopt a server to pin its version.";

function adoptedGroup() {
	return screen.getByRole("heading", { name: "Adopted by LADO" }).closest("section")!;
}

it("shows only this tool's adopted MCP servers, read-only, beside its own", async () => {
	inventory = { data: setupInventory({ items: [
		setupItem({ itemId: "m1", kind: "mcp_server", name: "linear", tool: "claude-code", version: 3 }),
		setupItem({ itemId: "m2", kind: "mcp_server", name: "sentry", tool: "claude-code", global: "off" }),
		setupItem({ itemId: "m3", kind: "mcp_server", name: "tracker", tool: "codex" }),
		setupItem({ itemId: "s1", kind: "skill", name: "review", tool: "claude-code" }),
	] }) };
	mount("claude-code", [server({ name: "notion", canRemove: true })]);
	await screen.findByRole("heading", { name: "Adopted by LADO" });
	const group = adoptedGroup();
	expect(within(group).getByText("linear")).toBeInTheDocument();
	expect(within(group).getByText("Version 3")).toBeInTheDocument();
	expect(within(group).getByText("On at Global")).toBeInTheDocument();
	expect(within(group).getByText("sentry")).toBeInTheDocument();
	expect(within(group).getByText("Off at Global")).toBeInTheDocument();
	expect(within(group).queryByText("tracker")).not.toBeInTheDocument();
	expect(within(group).queryByText("review")).not.toBeInTheDocument();
	expect(within(group).queryByRole("button")).not.toBeInTheDocument();
	expect(within(group).queryByRole("switch")).not.toBeInTheDocument();
	expect(screen.getByText(/each project's are in Local setup/)).toHaveTextContent("sign in from the Connectors menu in a LADO session's chat");
	expect(within(screen.getByRole("heading", { name: "Your servers" }).closest("section")!).getByText("notion")).toBeInTheDocument();
});

it("shows the adopted group when the tool has no servers of its own, and only the notice when nothing is adopted", async () => {
	inventory = { data: setupInventory({ items: [setupItem({ itemId: "m3", kind: "mcp_server", name: "tracker", tool: "codex" })] }) };
	mount("codex", []);
	expect(await screen.findByText("No servers yet")).toBeInTheDocument();
	expect(await screen.findByRole("heading", { name: "Adopted by LADO" })).toBeInTheDocument();
	expect(within(adoptedGroup()).getByText("tracker")).toBeInTheDocument();
	cleanup();

	inventory = { data: setupInventory() };
	mount("claude-code", []);
	expect(await screen.findByText("No servers yet")).toBeInTheDocument();
	await vi.waitFor(() => expect(daemonCalls(apiClient, "GET", INVENTORY).length).toBeGreaterThan(0));
	expect(screen.getByText(CLAUDE_NOTICE)).toBeInTheDocument();
	expect(screen.queryByRole("heading", { name: "Adopted by LADO" })).not.toBeInTheDocument();
});

it("words the notice for Claude Code and Codex differently", async () => {
	mount("claude-code", []);
	expect(await screen.findByText(CLAUDE_NOTICE)).toBeInTheDocument();
	expect(screen.queryByText(CODEX_NOTICE)).not.toBeInTheDocument();
	cleanup();

	mount("codex", []);
	expect(await screen.findByText(CODEX_NOTICE)).toBeInTheDocument();
	expect(screen.queryByText(CLAUDE_NOTICE)).not.toBeInTheDocument();
});

it("sends adopting to Settings → Local setup", async () => {
	mount("claude-code", []);
	const user = userEvent.setup();
	await user.click(await screen.findByRole("button", { name: "Open local setup" }));
	expect(useUiStore.getState().settingsModal).toMatchObject({ scope: "global", section: "localSetup" });
});

it("asks LADO nothing and shows nothing for a remote host or another agent", async () => {
	inventory = { data: setupInventory({ items: [setupItem({ itemId: "m1", kind: "mcp_server", name: "linear", tool: "claude-code" })] }) };
	mount("claude-code", [server({ name: "notion" })], "air");
	expect(await screen.findByText("notion")).toBeInTheDocument();
	expect(screen.queryByText(CLAUDE_NOTICE)).not.toBeInTheDocument();
	expect(screen.queryByRole("heading", { name: "Adopted by LADO" })).not.toBeInTheDocument();
	cleanup();
	mount("cursor", [server({ name: "notion" })]);
	expect(await screen.findByText("notion")).toBeInTheDocument();

	expect(daemonCalls(apiClient, "GET", INVENTORY)).toHaveLength(0);
	expect(screen.queryByText(CLAUDE_NOTICE)).not.toBeInTheDocument();
	expect(screen.queryByRole("button", { name: "Open local setup" })).not.toBeInTheDocument();
	expect(screen.queryByRole("heading", { name: "Adopted by LADO" })).not.toBeInTheDocument();
});

it("keeps the tool's own list and Add server working when LADO cannot answer", async () => {
	inventory = { error: { code: "INTERNAL", message: "LADO is down" } };
	const { post } = mount("claude-code", [server({ name: "notion" })]);
	expect(await screen.findByText("notion")).toBeInTheDocument();
	await vi.waitFor(() => expect(daemonCalls(apiClient, "GET", INVENTORY)).toHaveLength(1));
	expect(screen.queryByRole("heading", { name: "Adopted by LADO" })).not.toBeInTheDocument();
	expect(screen.queryByText("LADO is down")).not.toBeInTheDocument();

	const user = userEvent.setup();
	await user.click(screen.getByRole("button", { name: "Add server" }));
	const dialog = await screen.findByRole("dialog");
	await user.type(within(dialog).getByLabelText("Name"), "linear");
	await user.type(within(dialog).getByLabelText("URL or command"), "https://mcp.linear.app/mcp");
	await user.click(within(dialog).getByRole("button", { name: "Add" }));
	expect(post).toHaveBeenCalledWith("/api/v1/agents/{agent}/mcp-servers", { params: { path: { agent: "claude-code" } }, body: { name: "linear", target: "https://mcp.linear.app/mcp" } });
});
