import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { apiClient } from "../../../lib/api-client";
import { aoBridge } from "../../../lib/bridge";
import type { LadoSetupRepoSplit } from "../../../lib/lado-setup";
import { daemonCalls, routeDaemon } from "../../../test/lado-setup-fixtures";
import { presenceSplit, revertPreview, splitView, splitViewEntry } from "./lado-setup-repo-split.fixtures";
import { LadoSetupRepoSplitCard } from "./LadoSetupRepoSplitCard";

vi.mock("../../../lib/api-client", async (original) => ({
	...(await original<typeof import("../../../lib/api-client")>()),
	apiClient: { GET: vi.fn(), POST: vi.fn(), PUT: vi.fn(), PATCH: vi.fn(), DELETE: vi.fn() },
}));

const movedEntries = [
	splitViewEntry({ position: 0, name: "model", kind: "setting", target: "item", repoPath: ".claude/settings.json", key: "model", content: '"opus"' }),
	splitViewEntry({
		position: 1,
		name: "CLAUDE.md",
		kind: "instructions",
		target: "instructions",
		instructionTarget: "both",
		content: "# Way of working\nPlan first.",
	}),
];

function renderCard(split: LadoSetupRepoSplit) {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	render(
		<QueryClientProvider client={client}>
			<LadoSetupRepoSplitCard split={split} />
		</QueryClientProvider>,
	);
}

const status = () => screen.getByTestId("lado-setup-repo-split-status");

// LADO fork: a repository harness split as it goes (#119).
describe("LadoSetupRepoSplitCard", () => {
	beforeEach(() => {
		vi.resetAllMocks();
	});

	afterEach(() => {
		cleanup();
		vi.restoreAllMocks();
	});

	it("waits for the cleanup pull request and links its issue", () => {
		renderCard(splitView({ id: "split-1", state: "pending_merge", issueUrl: "https://github.com/o/r/issues/7", entries: movedEntries }));

		expect(status()).toHaveTextContent("Waiting for the cleanup pull request");
		expect(screen.getByText(/turn on for this project once the cleanup pull request merges/)).toBeInTheDocument();
		expect(screen.getByRole("link", { name: "Cleanup issue" })).toHaveAttribute("href", "https://github.com/o/r/issues/7");
		expect(screen.getByText("2 entries")).toBeInTheDocument();
		expect(screen.queryByRole("button", { name: "Put back…" })).not.toBeInTheDocument();
		expect(screen.queryByRole("button", { name: "Discard" })).not.toBeInTheDocument();
	});

	it("says a failed cleanup task waits to be approved again or cancelled", () => {
		renderCard(splitView({ id: "split-1", state: "pending_merge", taskState: "failed" }));

		expect(status()).toHaveTextContent("Cleanup task failed");
		expect(screen.getByText("Approve the cleanup task's plan again on the board, or cancel the task.")).toBeInTheDocument();
	});

	it("discards a split that never got its cleanup task", async () => {
		const user = userEvent.setup();
		routeDaemon(apiClient, {
			"POST /api/v1/lado/setup/repo-splits/{splitId}/discard": ({ params }) => ({
				data: { split: splitView({ id: params?.path?.splitId ?? "", state: "abandoned", abandonReason: "discarded" }) },
			}),
		});
		renderCard(splitView({ id: "split-1", state: "pending_merge", taskId: "", taskState: "" }));

		expect(status()).toHaveTextContent("No cleanup task");
		expect(screen.getByText(/Check the tracker for its issue, then discard the split/)).toBeInTheDocument();
		await user.click(screen.getByRole("button", { name: "Discard" }));

		await waitFor(() =>
			expect(daemonCalls(apiClient, "POST", "/api/v1/lado/setup/repo-splits/{splitId}/discard")).toEqual([
				{ params: { path: { splitId: "split-1" } } },
			]),
		);
	});

	it("names why an abandoned split ended", () => {
		renderCard(splitView({ id: "split-1", state: "abandoned", abandonReason: "task_closed_unmerged" }));

		expect(status()).toHaveTextContent("Abandoned · the cleanup pull request closed without merging");
	});

	it("warns about moved paths still in the checkout, a missing instructions block and connectors it could not make", () => {
		renderCard(
			splitView({
				id: "split-1",
				state: "active",
				instructionsMissing: true,
				stillInRepo: [".claude/agents/reviewer.md", ".mcp.json#search"],
				entries: [
					...movedEntries,
					splitViewEntry({
						position: 2,
						name: "search",
						kind: "mcp_server",
						target: "connector",
						repoPath: ".mcp.json",
						key: "search",
						connectorKey: "search",
						entryState: "skipped",
						skipReason: "connector_key_taken",
						content: '{"command":"search-mcp"}',
					}),
				],
			}),
		);

		expect(status()).toHaveTextContent("Active");
		const still = screen.getByTestId("lado-setup-repo-split-still");
		expect(within(still).getByText(".claude/agents/reviewer.md")).toBeInTheDocument();
		expect(within(still).getByText(".mcp.json#search")).toBeInTheDocument();
		expect(screen.getByTestId("lado-setup-repo-split-instructions-missing")).toHaveTextContent(
			"A moved instructions block is no longer in the project's instructions.",
		);
		const skipped = screen.getByTestId("lado-setup-repo-split-skipped");
		expect(within(skipped).getByText("search (key search): Another connector already has its key")).toBeInTheDocument();
		expect(within(skipped).getByText('{"command":"search-mcp"}')).toBeInTheDocument();
	});

	it("shows the moved content", async () => {
		const user = userEvent.setup();
		const split = splitView({ id: "split-1", state: "reverted", entries: movedEntries });
		routeDaemon(apiClient, { "GET /api/v1/lado/setup/repo-splits/{splitId}": () => ({ data: split }) });
		renderCard(split);

		expect(status()).toHaveTextContent("Put back");
		await user.click(screen.getByRole("button", { name: "Original content" }));

		const dialog = await screen.findByTestId("lado-setup-repo-split-content");
		expect(within(dialog).getByText("Moved content")).toBeInTheDocument();
		const entries = within(dialog).getAllByTestId("lado-setup-repo-split-content-entry");
		expect(entries.map((entry) => entry.dataset.name)).toEqual(["model", "CLAUDE.md"]);
		expect(within(entries[1]).getByText("Goes to the project's instructions · Workers and orchestrator")).toBeInTheDocument();
		expect(within(entries[1]).getByText(/Plan first\./)).toBeInTheDocument();
		// A viewer has nothing to put back.
		expect(within(dialog).queryByRole("button", { name: "Put back" })).not.toBeInTheDocument();
	});

	it("puts an active split back through the desktop app, naming what changed in LADO", async () => {
		const user = userEvent.setup();
		const split = splitView({ id: "split-1", state: "active", entries: movedEntries });
		routeDaemon(apiClient, {
			"GET /api/v1/lado/setup/repo-splits/{splitId}": () => ({ data: split }),
			"POST /api/v1/lado/setup/repo-splits/{splitId}/revert": () => ({
				data: revertPreview({
					changedCount: 1,
					entries: [
						{
							target: "item",
							name: "model",
							repoPath: ".claude/settings.json",
							key: "model",
							originalSha256: "1".repeat(64),
							currentSha256: "2".repeat(64),
							version: 2,
							changed: true,
							secretSuspected: false,
						},
					],
				}),
			}),
		});
		const revertRepoSplit = vi
			.spyOn(aoBridge.lado.presence, "revertRepoSplit")
			.mockResolvedValue({ status: "reverting", split: presenceSplit("split-1", "reverting") });
		renderCard(split);

		await user.click(screen.getByRole("button", { name: "Put back…" }));
		const dialog = await screen.findByTestId("lado-setup-repo-split-content");
		expect(within(dialog).getByText("Put the harness back in the repository?")).toBeInTheDocument();
		expect(await within(dialog).findByTestId("lado-setup-repo-split-changed")).toHaveTextContent(
			"Changed in LADO since the move: 111111111111 → 222222222222",
		);
		expect(within(dialog).getByText("1 entry changed in LADO since the move")).toBeInTheDocument();
		// Only the dry run went to the daemon; main signs the revert.
		expect(daemonCalls(apiClient, "POST", "/api/v1/lado/setup/repo-splits/{splitId}/revert")).toEqual([
			{ params: { path: { splitId: "split-1" } }, body: { dryRun: true } },
		]);

		await user.click(within(dialog).getByRole("button", { name: "Put back" }));
		await waitFor(() => expect(revertRepoSplit).toHaveBeenCalledWith("split-1"));
		await waitFor(() => expect(screen.queryByTestId("lado-setup-repo-split-content")).not.toBeInTheDocument());
	});

	it("does not put back content that looks like a secret", async () => {
		const user = userEvent.setup();
		const split = splitView({ id: "split-1", state: "active", entries: movedEntries });
		routeDaemon(apiClient, {
			"GET /api/v1/lado/setup/repo-splits/{splitId}": () => ({ data: split }),
			"POST /api/v1/lado/setup/repo-splits/{splitId}/revert": () => ({
				data: revertPreview({
					changedCount: 1,
					entries: [
						{
							target: "item",
							name: "env",
							repoPath: ".claude/settings.json",
							key: "env",
							originalSha256: "1".repeat(64),
							currentSha256: "2".repeat(64),
							version: 2,
							changed: true,
							secretSuspected: true,
						},
					],
				}),
			}),
		});
		const revertRepoSplit = vi.spyOn(aoBridge.lado.presence, "revertRepoSplit");
		renderCard(split);

		await user.click(screen.getByRole("button", { name: "Put back…" }));
		const hold = await screen.findByTestId("lado-setup-repo-split-revert-hold");
		expect(hold).toHaveTextContent("These changed entries look like they hold a secret: .claude/settings.json · env.");
		const putBack = within(screen.getByTestId("lado-setup-repo-split-content")).getByRole("button", { name: "Put back" });
		expect(putBack).toBeDisabled();
		await user.click(putBack);
		expect(revertRepoSplit).not.toHaveBeenCalled();
	});
});
