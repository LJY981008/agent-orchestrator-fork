import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { apiClient } from "../../lib/api-client";
import type { LadoAutoApproval, LadoRoutineSettings } from "../../lib/lado-routine";
import { LadoRoutineSection } from "./LadoRoutineSection";

const { changeRoutineSettings } = vi.hoisted(() => ({ changeRoutineSettings: vi.fn() }));
vi.mock("../../lib/bridge", () => ({ aoBridge: { lado: { presence: { changeRoutineSettings } } } }));

const settings: LadoRoutineSettings = { projectId: "demo", disabled: false, extraCommands: ["make lint"], sha256: "a".repeat(64) };
const approval: LadoAutoApproval = {
	id: 11,
	projectId: "demo",
	sessionId: "demo-7",
	harness: "claude-code",
	category: "build_test",
	command: "npm test -- --run",
	cwd: "/w/demo-7",
	createdAt: "2026-12-18T01:00:00Z",
};

// What openapi-fetch hands back: the body on success, the error envelope on failure.
const ok = (data: unknown) => ({ data, error: undefined, response: new Response() }) as never;

let get: ReturnType<typeof vi.spyOn>;
let put: ReturnType<typeof vi.spyOn>;

function serve(current: LadoRoutineSettings, approvals: LadoAutoApproval[] = [approval]) {
	get = vi.spyOn(apiClient, "GET").mockImplementation((async (url: string) =>
		ok(url.endsWith("/auto-approvals") ? { items: approvals } : current)) as never);
}

function renderSection() {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	return render(
		<QueryClientProvider client={client}>
			<LadoRoutineSection projectId="demo" />
		</QueryClientProvider>,
	);
}

beforeEach(() => {
	put = vi.spyOn(apiClient, "PUT");
});

afterEach(() => {
	cleanup();
	vi.restoreAllMocks();
	changeRoutineSettings.mockReset();
});

describe("LadoRoutineSection", () => {
	it("shows the built-in list by category, the extra commands and the recent approvals", async () => {
		serve(settings);
		renderSection();
		const card = await screen.findByTestId("lado-routine-card");
		expect(await within(card).findByRole("switch", { name: "Approve routine commands" })).toBeChecked();
		const builtIn = within(card).getByTestId("lado-routine-built-in");
		expect(within(builtIn).getByText("LADO's own commands")).toBeInTheDocument();
		expect(within(builtIn).getByText("Reading")).toBeInTheDocument();
		expect(within(builtIn).getByText("Build, test and lint")).toBeInTheDocument();
		expect(within(builtIn).getByText("Artifact folder")).toBeInTheDocument();
		// The built-in list is shown, never edited.
		expect(within(builtIn).queryByRole("button")).toBeNull();
		expect(within(card).getByTestId("lado-routine-extra-list")).toHaveTextContent("make lint");

		const table = await within(card).findByTestId("lado-routine-history-table");
		const row = within(table).getAllByRole("row")[1];
		expect(row).toHaveTextContent("Build, test and lint");
		expect(row).toHaveTextContent("npm test -- --run");
		expect(row).toHaveTextContent("demo-7");
		expect(get).toHaveBeenCalledWith("/api/v1/lado/projects/{projectId}/auto-approvals", expect.objectContaining({
			params: { path: { projectId: "demo" }, query: { limit: 100 } },
		}));
	});

	it("says when nothing was approved automatically", async () => {
		serve(settings, []);
		renderSection();
		expect(await screen.findByText("Nothing was approved automatically in the last 30 days.")).toBeInTheDocument();
	});

	it("turns automatic approval off with a plain call, without the desktop", async () => {
		const user = userEvent.setup();
		serve(settings);
		put.mockResolvedValue(ok({ ...settings, disabled: true, sha256: "b".repeat(64) }));
		renderSection();
		await user.click(await screen.findByRole("switch", { name: "Approve routine commands" }));
		await waitFor(() => expect(screen.getByRole("switch", { name: "Approve routine commands" })).not.toBeChecked());
		expect(put).toHaveBeenCalledWith("/api/v1/lado/projects/{projectId}/routine", {
			params: { path: { projectId: "demo" } },
			body: { disabled: true, extraCommands: ["make lint"], baseSha256: settings.sha256 },
		});
		expect(changeRoutineSettings).not.toHaveBeenCalled();
	});

	it("adds a command only through the desktop confirmation", async () => {
		const user = userEvent.setup();
		serve(settings);
		changeRoutineSettings.mockResolvedValue({
			status: "changed",
			settings: { ...settings, extraCommands: ["make lint", "make check"], sha256: "c".repeat(64) },
		});
		renderSection();
		const card = await screen.findByTestId("lado-routine-card");
		await user.click(await within(card).findByRole("button", { name: "Edit" }));
		await user.click(within(card).getByRole("button", { name: "Add command" }));
		const inputs = within(card).getAllByRole("textbox", { name: /^Extra command, line/ });
		expect(inputs[1]).toHaveFocus();
		await user.type(inputs[1], "  make check ");
		await user.click(within(card).getByTestId("lado-routine-extra-save"));
		await waitFor(() => expect(within(card).getByTestId("lado-routine-extra-list")).toHaveTextContent("make check"));
		expect(changeRoutineSettings).toHaveBeenCalledWith({ projectId: "demo", disabled: false, extraCommands: ["make lint", "make check"] });
		expect(put).not.toHaveBeenCalled();
	});

	it("turning it on outside the desktop app says only the app can", async () => {
		const user = userEvent.setup();
		serve({ ...settings, disabled: true });
		changeRoutineSettings.mockResolvedValue(null);
		renderSection();
		const toggle = await screen.findByRole("switch", { name: "Approve routine commands" });
		expect(toggle).not.toBeChecked();
		await user.click(toggle);
		expect(await screen.findByTestId("lado-routine-error")).toHaveTextContent("Only the desktop app can turn automatic approval on or add a command.");
		expect(put).not.toHaveBeenCalled();
	});

	it("removing a command saves with a plain call", async () => {
		const user = userEvent.setup();
		serve(settings);
		put.mockResolvedValue(ok({ ...settings, extraCommands: [], sha256: "d".repeat(64) }));
		renderSection();
		const card = await screen.findByTestId("lado-routine-card");
		await user.click(await within(card).findByRole("button", { name: "Edit" }));
		await user.click(within(card).getByRole("button", { name: "Remove line 1" }));
		await user.click(within(card).getByTestId("lado-routine-extra-save"));
		expect(await within(card).findByText("No extra commands.")).toBeInTheDocument();
		expect(put).toHaveBeenCalledWith("/api/v1/lado/projects/{projectId}/routine", {
			params: { path: { projectId: "demo" } },
			body: { disabled: false, extraCommands: [], baseSha256: settings.sha256 },
		});
		expect(changeRoutineSettings).not.toHaveBeenCalled();
	});

	it("does not overwrite a change made elsewhere while editing: it joins the draft for another look", async () => {
		const user = userEvent.setup();
		serve(settings);
		put.mockImplementation((async () => {
			// Somebody added a command after the editing started.
			serve({ ...settings, extraCommands: ["make lint", "make docs"], sha256: "e".repeat(64) });
			return { data: undefined, error: { code: "LADO_ROUTINE_SETTINGS_CHANGED", message: "changed" }, response: new Response(null, { status: 409 }) };
		}) as never);
		renderSection();
		const card = await screen.findByTestId("lado-routine-card");
		await user.click(await within(card).findByRole("button", { name: "Edit" }));
		await user.click(within(card).getByRole("button", { name: "Remove line 1" }));
		await user.click(within(card).getByTestId("lado-routine-extra-save"));
		expect(await within(card).findByTestId("lado-routine-error")).toHaveTextContent("The settings changed since you opened them.");
		// The removal stays, the other change is there, and nothing was saved.
		expect(within(card).getAllByRole("textbox").map((input) => (input as HTMLInputElement).value)).toEqual(["make docs"]);

		put.mockResolvedValue(ok({ ...settings, extraCommands: ["make docs"], sha256: "f".repeat(64) }));
		await user.click(within(card).getByTestId("lado-routine-extra-save"));
		await waitFor(() => expect(within(card).getByTestId("lado-routine-extra-list")).toHaveTextContent(/^make docs$/));
		expect(put).toHaveBeenLastCalledWith("/api/v1/lado/projects/{projectId}/routine", {
			params: { path: { projectId: "demo" } },
			body: { disabled: false, extraCommands: ["make docs"], baseSha256: "e".repeat(64) },
		});
	});

	it("names the refused line as it shows it, without the blank lines above", async () => {
		const user = userEvent.setup();
		serve(settings);
		changeRoutineSettings.mockResolvedValue({
			status: "error",
			code: "LADO_ROUTINE_SETTINGS_INVALID",
			message: "bad",
			details: { problems: [{ index: 1, field: "value", reason: "denied" }] },
		});
		renderSection();
		const card = await screen.findByTestId("lado-routine-card");
		await user.click(await within(card).findByRole("button", { name: "Edit" }));
		await user.click(within(card).getByRole("button", { name: "Add command" }));
		await user.click(within(card).getByRole("button", { name: "Add command" }));
		await user.type(within(card).getByRole("textbox", { name: "Extra command, line 3" }), "git push");
		await user.click(within(card).getByTestId("lado-routine-extra-save"));
		expect(await within(card).findByTestId("lado-routine-error")).toHaveTextContent("Line 2: This command cannot be approved automatically");
		expect(within(card).getByRole("textbox", { name: "Extra command, line 2" })).toHaveValue("git push");
	});
});
