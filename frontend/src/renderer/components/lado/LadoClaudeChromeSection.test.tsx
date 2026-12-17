import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { appI18n } from "../../i18n";
import { apiClient } from "../../lib/api-client";
import { aoBridge } from "../../lib/bridge";
import * as chrome from "../../lib/lado-chrome";
import { LadoClaudeChromeSection } from "./LadoClaudeChromeSection";

vi.mock("../../lib/lado-chrome", async (original) => ({
	...(await original<typeof import("../../lib/lado-chrome")>()),
	fetchLadoClaudeChrome: vi.fn(),
	fetchLadoClaudeChromeNativeHosts: vi.fn(),
}));

const defaults: chrome.LadoClaudeChromeSettings = { chatSessions: true, ladoWorkers: false };
// What the daemon holds: a change it accepts is what the next read gets.
let held: chrome.LadoClaudeChromeSettings = defaults;

// The native host diagnosis (issue #185): nothing to say by default.
const healthy: chrome.LadoClaudeChromeNativeHosts = {
	hosts: [
		{
			browser: "Google Chrome",
			host: "claude_code",
			manifestPath: "/home/u/.config/google-chrome/NativeMessagingHosts/com.anthropic.claude_code_browser_extension.json",
			targetPath: "/home/u/.ao/data/lado/homes/egm-1/claude/chrome/chrome-native-host",
			state: "ok",
			homeSessionId: "egm-1",
		},
	],
	broken: false,
	desktopHostFound: false,
};
const nativeHosts = () => vi.mocked(chrome.fetchLadoClaudeChromeNativeHosts);
const hostLine = (kind: "broken" | "desktop") => document.querySelector(`[data-claude-chrome-host="${kind}"]`);

// The desktop app's confirmation of turning Claude in Chrome on (lib/lado-chrome.ts).
const confirmOn = () => vi.mocked(aoBridge.lado.presence.changeClaudeChrome);
const put = () => vi.mocked(apiClient.PUT);
const chatSwitch = () => screen.findByRole("switch", { name: "Chat sessions" });
const workersSwitch = () => screen.findByRole("switch", { name: "LADO workers" });

function renderSection() {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	const invalidate = vi.spyOn(client, "invalidateQueries");
	render(
		<QueryClientProvider client={client}>
			<LadoClaudeChromeSection />
		</QueryClientProvider>,
	);
	return { client, invalidate };
}

// LADO fork: Settings → General → Claude in Chrome (issue #40).
describe("LadoClaudeChromeSection", () => {
	beforeEach(async () => {
		vi.resetAllMocks();
		await appI18n.changeLanguage("en");
		held = defaults;
		vi.mocked(chrome.fetchLadoClaudeChrome).mockImplementation(async () => held);
		nativeHosts().mockResolvedValue(healthy);
		vi.spyOn(aoBridge.lado.presence, "changeClaudeChrome").mockResolvedValue({ status: "cancelled" });
		vi.spyOn(apiClient, "PUT").mockImplementation((async (_path: string, init: { body: chrome.LadoClaudeChromeSettings }) => {
			held = init.body;
			return { data: init.body, error: undefined };
		}) as never);
	});

	afterEach(() => {
		cleanup();
	});

	it("draws both switches from the daemon's setting and says when a change applies", async () => {
		renderSection();
		expect(await chatSwitch()).toBeChecked();
		expect(await workersSwitch()).not.toBeChecked();
		expect(screen.getByText("Claude in Chrome")).toBeInTheDocument();
		expect(screen.getByText(/applies to sessions that start afterwards/)).toBeInTheDocument();
	});

	it("turns a part off with a plain call, without the desktop confirmation", async () => {
		const user = userEvent.setup();
		const { invalidate } = renderSection();
		await user.click(await chatSwitch());

		await waitFor(() => expect(put()).toHaveBeenCalledWith("/api/v1/lado/claude-chrome", { body: { chatSessions: false, ladoWorkers: false } }));
		expect(confirmOn()).not.toHaveBeenCalled();
		await waitFor(() => expect(screen.getByRole("switch", { name: "Chat sessions" })).not.toBeChecked());
		// Every session's state reads the setting for its next start.
		expect(invalidate).toHaveBeenCalledWith({ queryKey: ["lado", "claude-chrome"] });
	});

	it("turns a part on through the desktop confirmation", async () => {
		const user = userEvent.setup();
		confirmOn().mockImplementation(async (settings) => {
			held = settings;
			return { status: "changed", settings };
		});
		const { invalidate } = renderSection();
		await user.click(await workersSwitch());

		await waitFor(() => expect(confirmOn()).toHaveBeenCalledWith({ chatSessions: true, ladoWorkers: true }));
		expect(put()).not.toHaveBeenCalled();
		await waitFor(() => expect(screen.getByRole("switch", { name: "LADO workers" })).toBeChecked());
		expect(invalidate).toHaveBeenCalledWith({ queryKey: ["lado", "claude-chrome"] });
	});

	it("keeps the switch off after a cancelled confirmation", async () => {
		const user = userEvent.setup();
		const { invalidate } = renderSection();
		await user.click(await workersSwitch());

		await waitFor(() => expect(confirmOn()).toHaveBeenCalled());
		await waitFor(() => expect(screen.getByRole("switch", { name: "LADO workers" })).toBeEnabled());
		expect(screen.getByRole("switch", { name: "LADO workers" })).not.toBeChecked();
		expect(screen.queryByRole("alert")).not.toBeInTheDocument();
		expect(invalidate).not.toHaveBeenCalled();
	});

	it("shows a refusal under the row that changed", async () => {
		const user = userEvent.setup();
		confirmOn().mockResolvedValue({
			status: "error",
			code: "LADO_PRESENCE_REPLAYED",
			message: "This confirmation was already used.",
		});
		renderSection();
		await user.click(await workersSwitch());

		const alert = await screen.findByRole("alert");
		expect(alert.textContent).not.toBe("");
		expect(screen.getByRole("switch", { name: "LADO workers" })).not.toBeChecked();
	});

	it("shows nothing when the setting cannot be read", async () => {
		vi.mocked(chrome.fetchLadoClaudeChrome).mockRejectedValue(new Error("down"));
		renderSection();
		await waitFor(() => expect(chrome.fetchLadoClaudeChrome).toHaveBeenCalled());
		// The app reports a daemon that is down elsewhere; this adds no second alert.
		await new Promise((resolve) => setTimeout(resolve, 20));
		expect(screen.queryByText("Claude in Chrome")).not.toBeInTheDocument();
		expect(screen.queryByRole("alert")).not.toBeInTheDocument();
	});

	describe("native host diagnosis (issue #185)", () => {
		const manifest = (browser: string, host: "claude_code" | "claude_desktop", state: "ok" | "target_missing" | "manifest_missing" | "unreadable") => ({
			browser,
			host,
			manifestPath: `/home/u/.config/${browser}/NativeMessagingHosts/manifest.json`,
			state,
		});

		it("says the Claude Code manifest points at a missing file, names the browsers and how to fix it", async () => {
			nativeHosts().mockResolvedValue({
				hosts: [
					manifest("Google Chrome", "claude_code", "target_missing"),
					manifest("Chromium", "claude_code", "ok"),
					manifest("Brave", "claude_code", "unreadable"),
					// One browser read from two config roots is named once.
					manifest("Google Chrome", "claude_code", "target_missing"),
				],
				broken: true,
				desktopHostFound: false,
			});
			renderSection();

			const status = await screen.findByRole("status");
			expect(status).toHaveAttribute("data-claude-chrome-host", "broken");
			expect(status).toHaveClass("text-warning");
			expect(status.textContent).toContain("(Google Chrome, Brave)");
			expect(status.textContent).not.toContain("Chromium");
			expect(status.textContent).toContain("@browser does not connect");
			expect(status.textContent).toContain("/clear");
			expect(status.textContent).toContain("start a new chat");
			// The path is long and stays out of the card.
			expect(status.textContent).not.toContain("NativeMessagingHosts");
			expect(hostLine("desktop")).toBeNull();
			// The switches stay as they are.
			expect(await chatSwitch()).toBeChecked();
			expect(await workersSwitch()).not.toBeChecked();
			expect(screen.queryByRole("alert")).not.toBeInTheDocument();
		});

		it("says a Claude Desktop manifest is there", async () => {
			nativeHosts().mockResolvedValue({
				hosts: [manifest("Google Chrome", "claude_code", "ok"), manifest("Google Chrome", "claude_desktop", "ok"), manifest("Vivaldi", "claude_desktop", "target_missing")],
				broken: false,
				desktopHostFound: true,
			});
			renderSection();

			const status = await screen.findByRole("status");
			expect(status).toHaveAttribute("data-claude-chrome-host", "desktop");
			expect(status.textContent).toContain("Claude Desktop connection file (Google Chrome, Vivaldi).");
			expect(status.textContent).toContain("picks Claude Desktop first");
			expect(hostLine("broken")).toBeNull();
		});

		it("shows both lines when both hold", async () => {
			nativeHosts().mockResolvedValue({
				hosts: [manifest("Google Chrome", "claude_code", "manifest_missing"), manifest("Google Chrome", "claude_desktop", "ok")],
				broken: true,
				desktopHostFound: true,
			});
			renderSection();

			await waitFor(() => expect(screen.getAllByRole("status")).toHaveLength(2));
			expect(hostLine("broken")?.textContent).toContain("(Google Chrome)");
			expect(hostLine("desktop")?.textContent).toContain("(Google Chrome)");
		});

		it("shows no line when nothing is wrong", async () => {
			renderSection();
			expect(await chatSwitch()).toBeChecked();
			await waitFor(() => expect(nativeHosts()).toHaveBeenCalled());
			await new Promise((resolve) => setTimeout(resolve, 20));
			expect(screen.queryByRole("status")).not.toBeInTheDocument();
		});

		it("shows no line and keeps the switches when the diagnosis cannot be read", async () => {
			nativeHosts().mockRejectedValue(new Error("not implemented"));
			renderSection();
			expect(await chatSwitch()).toBeChecked();
			expect(await workersSwitch()).not.toBeChecked();
			await waitFor(() => expect(nativeHosts()).toHaveBeenCalled());
			await new Promise((resolve) => setTimeout(resolve, 20));
			expect(screen.queryByRole("status")).not.toBeInTheDocument();
			expect(screen.queryByRole("alert")).not.toBeInTheDocument();
		});
	});
});
