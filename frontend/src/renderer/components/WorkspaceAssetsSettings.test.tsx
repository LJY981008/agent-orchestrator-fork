// LADO fork (#22, #137): Project settings → Scripts → Workspace folders.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ProjectScriptsSettings } from "./ProjectScriptsSettings";
import { DEFAULT_WORKSPACE_ASSET_EXCLUDES } from "./WorkspaceAssetsSettings";

const { getMock, putMock } = vi.hoisted(() => ({ getMock: vi.fn(), putMock: vi.fn() }));
vi.mock("../lib/api-client", () => ({ apiClient: { GET: getMock, PUT: putMock, POST: vi.fn() }, apiErrorMessage: () => "request failed" }));

// Other settings the card must keep as stored.
const others = { postCreate: ["npm ci"], env: { TOKEN: "kept" }, autoReview: true };

function project(config: Record<string, unknown>, kind = "workspace") {
	return { id: "p", name: "Example", kind, config: { ...others, ...config } };
}

type Folder = { path: string; source: "registered" | "ignored"; excluded: boolean };

const assetsPath = "/api/v1/lado/projects/{projectId}/workspace-assets";

// The folders a new session gets, as GET .../workspace-assets answers; an
// Error makes that request fail.
let folders: Folder[] | Error = [{ path: "local-assets", source: "ignored", excluded: false }];

function serve(config: Record<string, unknown>, kind = "workspace") {
	getMock.mockReset().mockImplementation(async (path: string) => {
		if (path === assetsPath) {
			if (folders instanceof Error) return { error: { message: folders.message } };
			return { data: { projectId: "p", applies: kind === "workspace", folders: kind === "workspace" ? folders : [] } };
		}
		return { data: { status: "ok", project: project(config, kind) } };
	});
}

/** The project GET answers this from now on; the folder list stays as served. */
function serveProject(value: Record<string, unknown>) {
	const folderAnswer = getMock.getMockImplementation();
	getMock.mockImplementation(async (path: string, ...rest: unknown[]) =>
		path === assetsPath ? folderAnswer?.(path, ...rest) : { data: { status: "ok", project: value } },
	);
}

function assetCalls() {
	return getMock.mock.calls.filter(([path]) => path === assetsPath);
}

beforeEach(() => {
	folders = [{ path: "local-assets", source: "ignored", excluded: false }];
	serve({});
	putMock.mockReset().mockResolvedValue({ data: { status: "ok" } });
});

function renderSettings() {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	return render(<QueryClientProvider client={client}><ProjectScriptsSettings projectId="p" /></QueryClientProvider>);
}

/** The card once the folder list has loaded and the settings rows show. */
async function settingsCard() {
	await screen.findByTestId("workspace-assets-exclude-count");
	return screen.getByTestId("workspace-assets-settings");
}

async function openEditor() {
	const card = await settingsCard();
	await userEvent.click(within(card).getByRole("button", { name: "Not copied" }));
	return screen.findByTestId("workspace-assets-exclude-dialog");
}

function savedConfig() {
	expect(putMock).toHaveBeenCalledOnce();
	return putMock.mock.calls[0][1].body.config as Record<string, unknown>;
}

describe("WorkspaceAssetsSettings", () => {
	it("shows the daemon's defaults while the project sets none", async () => {
		renderSettings();
		const card = await settingsCard();
		expect(within(card).getByTestId("workspace-assets-exclude-count")).toHaveTextContent("Using the defaults (12)");
		expect(within(card).getByTestId("workspace-assets-exclude-list")).toHaveTextContent(".venv, venv, node_modules, __pycache__");
		expect(within(card).getByText("To use an excluded folder from the original as it is in sessions, add it to symlinks.")).toBeInTheDocument();
		expect(within(card).getByText(/Skipped links are written to the daemon log/)).toBeInTheDocument();
		expect(within(card).getByRole("button", { name: "Links outside the workspace" })).toHaveTextContent("Skip");
		const dialog = await openEditor();
		expect(within(dialog).getByLabelText("Patterns, one per line")).toHaveValue(DEFAULT_WORKSPACE_ASSET_EXCLUDES.join("\n"));
		// Saving the defaults unchanged would pin them to the project.
		expect(within(dialog).getByRole("button", { name: "Save patterns" })).toBeDisabled();
		expect(within(dialog).queryByRole("button", { name: "Restore defaults" })).not.toBeInTheDocument();
	});

	it("saves an edited list over the latest settings", async () => {
		renderSettings();
		const dialog = await openEditor();
		fireEvent.change(within(dialog).getByLabelText("Patterns, one per line"), { target: { value: " .venv \n\ndata/raw\n" } });
		// A change made elsewhere since the screen loaded is kept.
		serveProject({ ...project({}), name: "Renamed", config: { ...others, preRemove: ["make clean"] } });
		await userEvent.click(within(dialog).getByRole("button", { name: "Save patterns" }));
		await waitFor(() => expect(putMock).toHaveBeenCalledOnce());
		expect(putMock.mock.calls[0][1].body).toEqual({
			displayName: "Renamed",
			config: { ...others, preRemove: ["make clean"], workspaceAssets: { exclude: [".venv", "data/raw"], absoluteLinks: "skip" } },
		});
		await waitFor(() => expect(screen.queryByTestId("workspace-assets-exclude-dialog")).not.toBeInTheDocument());
		// The saved patterns change which folders are copied, so the list is read again.
		await waitFor(() => expect(assetCalls().length).toBeGreaterThan(1));
	});

	it("saves an empty list as [] so every folder is copied", async () => {
		renderSettings();
		const dialog = await openEditor();
		fireEvent.change(within(dialog).getByLabelText("Patterns, one per line"), { target: { value: "" } });
		await userEvent.click(within(dialog).getByRole("button", { name: "Save patterns" }));
		await waitFor(() => expect(savedConfig().workspaceAssets).toEqual({ exclude: [], absoluteLinks: "skip" }));
	});

	it("shows a saved empty list as nothing excluded", async () => {
		serve({ workspaceAssets: { exclude: [], absoluteLinks: "skip" } });
		renderSettings();
		const card = await settingsCard();
		expect(within(card).getByTestId("workspace-assets-exclude-count")).toHaveTextContent("Nothing; the folders are copied whole");
		expect(within(card).queryByTestId("workspace-assets-exclude-list")).not.toBeInTheDocument();
	});

	it("keeps links without sending an exclude list while the defaults apply", async () => {
		// The daemon answers a missing list as null.
		serve({ workspaceAssets: { exclude: null } });
		renderSettings();
		const card = await settingsCard();
		expect(within(card).getByTestId("workspace-assets-exclude-count")).toHaveTextContent("Using the defaults (12)");
		await userEvent.click(within(card).getByRole("button", { name: "Links outside the workspace" }));
		await userEvent.click(await screen.findByRole("menuitem", { name: "Keep" }));
		await waitFor(() => expect(putMock).toHaveBeenCalledOnce());
		const assets = savedConfig().workspaceAssets;
		expect(assets).toEqual({ absoluteLinks: "keep" });
		expect(assets).not.toHaveProperty("exclude");
	});

	it("restores the defaults by leaving the exclude key out", async () => {
		serve({ workspaceAssets: { exclude: ["data"], absoluteLinks: "keep" } });
		renderSettings();
		const card = await settingsCard();
		expect(within(card).getByTestId("workspace-assets-exclude-count")).toHaveTextContent("1 pattern");
		const dialog = await openEditor();
		expect(within(dialog).getByLabelText("Patterns, one per line")).toHaveValue("data");
		await userEvent.click(within(dialog).getByRole("button", { name: "Restore defaults" }));
		await waitFor(() => expect(savedConfig().workspaceAssets).toEqual({ absoluteLinks: "keep" }));
	});

	it("drops workspaceAssets when both settings return to their defaults", async () => {
		serve({ workspaceAssets: { exclude: ["data"], absoluteLinks: "skip" } });
		renderSettings();
		const dialog = await openEditor();
		await userEvent.click(within(dialog).getByRole("button", { name: "Restore defaults" }));
		await waitFor(() => expect(putMock).toHaveBeenCalledOnce());
		expect(savedConfig()).toEqual(others);
	});

	it("shows the daemon's refusal in the dialog", async () => {
		putMock.mockResolvedValue({ error: { message: "invalid" } });
		renderSettings();
		const dialog = await openEditor();
		fireEvent.change(within(dialog).getByLabelText("Patterns, one per line"), { target: { value: "/abs" } });
		await userEvent.click(within(dialog).getByRole("button", { name: "Save patterns" }));
		expect(await within(dialog).findByRole("alert")).toHaveTextContent("request failed");
	});

	it("is not shown for a project that is not a workspace", async () => {
		serve({}, "single_repo");
		renderSettings();
		expect(await screen.findByLabelText("Step 1")).toHaveValue("npm ci");
		expect(screen.queryByTestId("workspace-assets-settings")).not.toBeInTheDocument();
		// Only workspace sessions get folders, so the list is never asked for.
		expect(assetCalls()).toHaveLength(0);
	});

	it("lists the folders a new session gets with the settings", async () => {
		folders = [
			{ path: "data", source: "registered", excluded: false },
			{ path: "local-assets", source: "registered", excluded: false },
		];
		serve({});
		renderSettings();
		const row = await screen.findByTestId("workspace-assets-folders");
		expect(within(row).getByTestId("workspace-assets-folders-count")).toHaveTextContent("2 folders, copied into each new session");
		expect(within(row).getByTestId("workspace-assets-folders-list")).toHaveTextContent("data, local-assets");
		expect(within(row).queryByTestId("workspace-assets-folders-excluded")).not.toBeInTheDocument();
		// Registered folders are copied whatever the session branch ignores.
		expect(within(row).queryByText(/session branch's .gitignore/)).not.toBeInTheDocument();
		const card = screen.getByTestId("workspace-assets-settings");
		expect(within(card).getByTestId("workspace-assets-exclude-count")).toHaveTextContent("Using the defaults (12)");
		expect(within(card).getByRole("button", { name: "Links outside the workspace" })).toBeInTheDocument();
		expect(assetCalls()[0][1]).toEqual({ params: { path: { projectId: "p" } } });
	});

	it("says ignored folders must be ignored on the session branch too", async () => {
		renderSettings();
		const row = await screen.findByTestId("workspace-assets-folders");
		expect(within(row).getByTestId("workspace-assets-folders-count")).toHaveTextContent("1 folder, copied into each new session");
		expect(within(row).getByTestId("workspace-assets-folders-list")).toHaveTextContent("local-assets");
		expect(
			within(row).getByText("Folders the root repository ignores are copied only when the session branch's .gitignore ignores them too."),
		).toBeInTheDocument();
	});

	it("names the folders the patterns leave out", async () => {
		folders = [
			{ path: "data", source: "ignored", excluded: true },
			{ path: "local-assets", source: "ignored", excluded: false },
			{ path: "models", source: "ignored", excluded: true },
		];
		serve({ workspaceAssets: { exclude: ["data", "models"], absoluteLinks: "skip" } });
		renderSettings();
		const row = await screen.findByTestId("workspace-assets-folders");
		expect(within(row).getByTestId("workspace-assets-folders-count")).toHaveTextContent("1 folder");
		expect(within(row).getByTestId("workspace-assets-folders-list")).toHaveTextContent(/^local-assets$/);
		expect(within(row).getByTestId("workspace-assets-folders-excluded")).toHaveTextContent("Left out by the patterns below: data, models");
		expect(screen.getByTestId("workspace-assets-exclude-count")).toHaveTextContent("2 patterns");
	});

	it("keeps the settings when every folder is left out, so the patterns can be undone", async () => {
		folders = [{ path: "data", source: "registered", excluded: true }];
		serve({ workspaceAssets: { exclude: ["data"], absoluteLinks: "skip" } });
		renderSettings();
		const row = await screen.findByTestId("workspace-assets-folders");
		expect(within(row).queryByTestId("workspace-assets-folders-count")).not.toBeInTheDocument();
		expect(within(row).getByTestId("workspace-assets-folders-excluded")).toHaveTextContent("data");
		expect(screen.getByTestId("workspace-assets-exclude-count")).toHaveTextContent("1 pattern");
	});

	it("shows only the rule when no folder is copied", async () => {
		folders = [];
		serve({});
		renderSettings();
		const none = await screen.findByTestId("workspace-assets-none");
		expect(none).toHaveTextContent("A workspace without registered folders copies the top-level folders that are not repositories");
		expect(none).toHaveTextContent("Folders listed in symlinks and build output folders");
		const card = screen.getByTestId("workspace-assets-settings");
		expect(within(card).queryByTestId("workspace-assets-folders")).not.toBeInTheDocument();
		expect(within(card).queryByTestId("workspace-assets-exclude-count")).not.toBeInTheDocument();
		expect(within(card).queryByRole("button", { name: "Not copied" })).not.toBeInTheDocument();
		expect(within(card).queryByRole("button", { name: "Links outside the workspace" })).not.toBeInTheDocument();
	});

	it("hides the settings while the folders load", async () => {
		let answer: (value: unknown) => void = () => {};
		const project = getMock.getMockImplementation();
		getMock.mockImplementation((path: string, ...rest: unknown[]) =>
			path === assetsPath ? new Promise((resolve) => (answer = resolve)) : project?.(path, ...rest),
		);
		renderSettings();
		const card = await screen.findByTestId("workspace-assets-settings");
		expect(within(card).getByTestId("workspace-assets-loading")).toHaveTextContent("Loading…");
		expect(within(card).queryByTestId("workspace-assets-exclude-count")).not.toBeInTheDocument();
		answer({ data: { projectId: "p", applies: true, folders: [{ path: "local-assets", source: "ignored", excluded: false }] } });
		expect(await within(card).findByTestId("workspace-assets-exclude-count")).toBeInTheDocument();
		expect(within(card).queryByTestId("workspace-assets-loading")).not.toBeInTheDocument();
	});

	it("keeps the settings with an alert when the folders cannot be read", async () => {
		folders = new Error("daemon is down");
		serve({});
		renderSettings();
		const row = await screen.findByTestId("workspace-assets-folders");
		expect(within(row).getByRole("alert")).toHaveTextContent("Could not read which folders are copied.");
		const card = screen.getByTestId("workspace-assets-settings");
		expect(within(card).getByTestId("workspace-assets-exclude-count")).toHaveTextContent("Using the defaults (12)");
		expect(within(card).getByRole("button", { name: "Links outside the workspace" })).toBeInTheDocument();
	});
});
