import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { apiClient } from "../../../lib/api-client";
import type { LadoSetupInventory } from "../../../lib/lado-setup";
import { MANAGED, routeDaemon, setupEntry, setupInventory, setupItem } from "../../../test/lado-setup-fixtures";
import { splitCandidate, splitPreview, splitView } from "./lado-setup-repo-split.fixtures";
import { LadoSetupItemList } from "./LadoSetupItemList";
import { LadoSetupProjectSection, LadoSetupRepositorySection } from "./LadoSetupScopeRows";
import { ladoSetupAdoptable } from "./lado-setup-view";

vi.mock("../../../lib/api-client", async (original) => ({
	...(await original<typeof import("../../../lib/api-client")>()),
	apiClient: { GET: vi.fn(), POST: vi.fn(), PUT: vi.fn(), PATCH: vi.fn(), DELETE: vi.fn() },
}));

// A Global agent, a project's own agent of another name, and the demo
// project's own model setting, which shares its name with a Global one.
const inventory: LadoSetupInventory = setupInventory({
	entries: [
		setupEntry({ tool: "claude-code", kind: "agent", name: "planner.md", status: "managed", location: "managed", itemId: "item-global", path: `${MANAGED}/claude/agents/planner.md` }),
		setupEntry({
			tool: "claude-code",
			kind: "agent",
			name: "reviewer.md",
			status: "managed",
			location: "managed",
			itemId: "item-demo-agent",
			projectId: "demo",
			path: `${MANAGED}/projects/demo/claude/agents/reviewer.md`,
		}),
		setupEntry({
			tool: "claude-code",
			kind: "setting",
			name: "model",
			status: "managed",
			location: "managed",
			itemId: "item-other-model",
			projectId: "other",
			path: `${MANAGED}/projects/other/claude/settings.json#model`,
		}),
		// Adoptable at Global: a project's item of the name does not hold it.
		setupEntry({ tool: "claude-code", kind: "setting", name: "model", status: "adoptable", path: "/home/dev/.claude/settings.json#model" }),
		setupEntry({
			tool: "claude-code",
			kind: "",
			name: "CLAUDE.md",
			status: "repo_tracked",
			location: "project",
			projectId: "demo",
			path: "/home/dev/demo/CLAUDE.md",
			sha256: "a".repeat(64),
			size: 20,
		}),
	],
	items: [setupItem({ itemId: "item-global", kind: "agent", name: "planner.md" })],
});

function renderWith(node: React.ReactNode) {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	render(<QueryClientProvider client={client}>{node}</QueryClientProvider>);
}

function serve(preview = splitPreview()) {
	routeDaemon(apiClient, {
		"GET /api/v1/lado/setup/inventory": () => ({ data: inventory }),
		"GET /api/v1/lado/setup/items": () => ({
			data: {
				items: [
					setupItem({ itemId: "item-global", kind: "agent", name: "planner.md" }),
					setupItem({ itemId: "item-demo-agent", kind: "agent", name: "reviewer.md" }),
				],
			},
		}),
		"GET /api/v1/lado/projects/{projectId}/setup/repo-split": () => ({ data: preview }),
	});
}

// LADO fork: a project's own items (#119) and its repository harness split.
describe("project setup items and the repository harness split", () => {
	beforeEach(() => {
		vi.resetAllMocks();
		serve();
	});

	afterEach(() => {
		cleanup();
		vi.restoreAllMocks();
	});

	it("leaves projects' own items out of the Global list", () => {
		renderWith(<LadoSetupItemList tool="claude-code" inventory={inventory} />);

		const names = screen.getAllByTestId("lado-setup-entry").map((entry) => entry.textContent ?? "");
		expect(names.some((name) => name.includes("planner.md"))).toBe(true);
		expect(names.some((name) => name.includes("reviewer.md"))).toBe(false);
		expect(screen.getAllByRole("switch")).toHaveLength(1);
		// A project's item of the name does not make the Global setting unadoptable.
		expect(ladoSetupAdoptable(inventory).map((entry) => entry.name)).toEqual(["model"]);
	});

	it("lists a project's own items on its page as project only, without a Global switch", async () => {
		renderWith(<LadoSetupProjectSection projectId="demo" />);

		const own = await screen.findByTestId("lado-setup-project-items");
		const rows = within(own).getAllByTestId("lado-setup-entry");
		expect(rows.map((row) => row.dataset.path)).toEqual([`${MANAGED}/projects/demo/claude/agents/reviewer.md`]);
		expect(within(own).getByText("Claude Code · project only")).toBeInTheDocument();
		expect(within(rows[0]).getByText("Project only")).toBeInTheDocument();
		expect(within(own).queryByRole("switch")).not.toBeInTheDocument();
		expect(within(own).getByRole("button", { name: /reviewer\.md/ })).toBeInTheDocument();
		// The other project's item is not here, and the inherit card keeps only Global items.
		expect(screen.queryByText("model")).not.toBeInTheDocument();
		const card = await screen.findByTestId("lado-setup-project");
		expect(within(card).getAllByTestId("lado-setup-scope-item").map((row) => row.dataset.itemId)).toEqual(["item-global"]);
	});

	it("offers the cleanup when the daemon proposes to move entries, and opens the dialog", async () => {
		const user = userEvent.setup();
		serve(
			splitPreview({
				entries: [splitCandidate({ name: "model", kind: "setting", proposal: "move", reason: "session_setting", repoPath: ".claude/settings.json", key: "model" })],
			}),
		);
		renderWith(<LadoSetupRepositorySection projectId="demo" />);

		await user.click(await screen.findByRole("button", { name: "Clean up repository harness" }));
		expect(await screen.findByTestId("lado-setup-repo-split")).toBeInTheDocument();
		expect(screen.getByRole("checkbox", { name: "Move model to LADO" })).toBeChecked();
	});

	it("offers no cleanup when everything stays, and shows the project's splits", async () => {
		serve(
			splitPreview({
				entries: [splitCandidate({ name: "domain", kind: "skill", proposal: "keep", reason: "repo_knowledge" })],
				splits: [
					splitView({ id: "split-2", state: "active" }),
					splitView({ id: "split-1", state: "abandoned", abandonReason: "discarded" }),
					splitView({ id: "split-0", state: "reverted" }),
				],
			}),
		);
		renderWith(<LadoSetupRepositorySection projectId="demo" />);

		const splits = await screen.findByTestId("lado-setup-repo-splits");
		// What is in play, and the newest only if it ended.
		expect(within(splits).getAllByTestId("lado-setup-repo-split-card").map((card) => card.dataset.state)).toEqual(["active"]);
		expect(screen.queryByRole("button", { name: "Clean up repository harness" })).not.toBeInTheDocument();
		expect(screen.getByTestId("lado-setup-repo-file")).toHaveAttribute("data-path", "/home/dev/demo/CLAUDE.md");
	});

	it("hides the cleanup for a project it does not apply to", async () => {
		routeDaemon(apiClient, {
			"GET /api/v1/lado/setup/inventory": () => ({ data: inventory }),
			"GET /api/v1/lado/projects/{projectId}/setup/repo-split": () => ({
				error: { code: "LADO_SETUP_SPLIT_INVALID", message: "Only a project with one repository can move its harness to LADO." },
			}),
		});
		renderWith(<LadoSetupRepositorySection projectId="demo" />);

		expect(await screen.findByTestId("lado-setup-repo-file")).toBeInTheDocument();
		expect(screen.queryByRole("alert")).not.toBeInTheDocument();
		expect(screen.queryByRole("button", { name: "Clean up repository harness" })).not.toBeInTheDocument();
	});
});
