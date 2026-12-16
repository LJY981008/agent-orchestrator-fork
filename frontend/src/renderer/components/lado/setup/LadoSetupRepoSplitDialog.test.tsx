import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { apiClient } from "../../../lib/api-client";
import { aoBridge } from "../../../lib/bridge";
import type { LadoSetupRepoSplitPreview } from "../../../lib/lado-setup";
import { presenceSplit, splitCandidate, splitPreview, splitView } from "./lado-setup-repo-split.fixtures";
import { LadoSetupRepoSplitDialog } from "./LadoSetupRepoSplitDialog";

vi.mock("../../../lib/api-client", async (original) => ({
	...(await original<typeof import("../../../lib/api-client")>()),
	apiClient: { GET: vi.fn(), POST: vi.fn(), PUT: vi.fn(), PATCH: vi.fn(), DELETE: vi.fn() },
}));

const entries = [
	splitCandidate({ name: "model", kind: "setting", proposal: "move", reason: "session_setting", repoPath: ".claude/settings.json", key: "model" }),
	splitCandidate({ name: "reviewer.md", kind: "agent", proposal: "move", reason: "role_agent", repoPath: ".claude/agents/reviewer.md" }),
	splitCandidate({
		name: "search",
		kind: "mcp_server",
		proposal: "move",
		reason: "connector",
		target: "connector",
		repoPath: ".mcp.json",
		key: "search",
		connectorKey: "search-tool",
		warnings: ["connector_key_renamed"],
	}),
	splitCandidate({ name: "CLAUDE.md", kind: "instructions", proposal: "decide", reason: "root_instructions", target: "instructions" }),
	splitCandidate({
		name: "hooks",
		kind: "setting",
		proposal: "decide",
		reason: "repo_relative_path",
		movable: false,
		repoPath: ".claude/settings.json",
		key: "hooks",
	}),
	splitCandidate({ name: "domain", kind: "skill", proposal: "keep", reason: "repo_knowledge", repoPath: ".claude/skills/domain" }),
];

function renderDialog(preview: LadoSetupRepoSplitPreview = splitPreview({ entries }), onOpenChange = vi.fn()) {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	render(
		<QueryClientProvider client={client}>
			<LadoSetupRepoSplitDialog open projectId="demo" preview={preview} onOpenChange={onOpenChange} />
		</QueryClientProvider>,
	);
	return onOpenChange;
}

function group(proposal: string): HTMLElement {
	const found = document.querySelector<HTMLElement>(`[data-testid="lado-setup-repo-split-group"][data-proposal="${proposal}"]`);
	if (!found) throw new Error(`no group ${proposal}`);
	return found;
}

function row(name: string): HTMLElement {
	const found = document.querySelector<HTMLElement>(`[data-testid="lado-setup-repo-split-entry"][data-name="${name}"]`);
	if (!found) throw new Error(`no entry ${name}`);
	return found;
}

const approveButton = () => screen.getByRole("button", { name: /^Move \d+ entr/ });

// LADO fork: splitting a project's repository harness (#119).
describe("LadoSetupRepoSplitDialog", () => {
	beforeEach(() => {
		vi.resetAllMocks();
	});

	afterEach(() => {
		cleanup();
		vi.restoreAllMocks();
	});

	it("shows what moves, what needs a decision and what stays, with reasons and destinations", () => {
		renderDialog();

		expect(within(group("move")).getAllByTestId("lado-setup-repo-split-entry").map((entry) => entry.dataset.name)).toEqual([
			"model",
			"reviewer.md",
			"search",
		]);
		expect(within(group("decide")).getAllByTestId("lado-setup-repo-split-entry").map((entry) => entry.dataset.name)).toEqual([
			"CLAUDE.md",
			"hooks",
		]);
		expect(within(group("keep")).getAllByTestId("lado-setup-repo-split-entry").map((entry) => entry.dataset.name)).toEqual(["domain"]);
		expect(screen.getByText("Move to LADO")).toBeInTheDocument();
		expect(screen.getByText("Needs a decision")).toBeInTheDocument();
		expect(screen.getByText("Keep in the repository")).toBeInTheDocument();

		expect(within(row("model")).getByText("A session setting")).toBeInTheDocument();
		expect(within(row("model")).getByText(".claude/settings.json · model")).toBeInTheDocument();
		expect(within(row("model")).getByText("Goes to a LADO item of this project")).toBeInTheDocument();
		expect(within(row("search")).getByText("Goes to a project connector, key search-tool")).toBeInTheDocument();
		expect(within(row("search")).getByText(/permissions rules for mcp__<name>__ no longer match/)).toBeInTheDocument();
		expect(within(row("CLAUDE.md")).getByText("Stays in the repository")).toBeInTheDocument();
		expect(within(row("domain")).getByText("Points at the repository's folders: knowledge of the project")).toBeInTheDocument();
		expect(screen.getByTestId("lado-setup-repo-split-base")).toHaveTextContent("Read at origin/main cccccccccccc.");

		// Only what LADO proposes to move starts chosen.
		expect(screen.getByRole("checkbox", { name: "Move model to LADO" })).toBeChecked();
		expect(screen.getByRole("checkbox", { name: "Move CLAUDE.md to LADO" })).not.toBeChecked();
		expect(screen.getByRole("checkbox", { name: "Move domain to LADO" })).not.toBeChecked();
		expect(approveButton()).toHaveTextContent("Move 3 entries");
	});

	it("does not let an entry that cannot move be chosen", async () => {
		const user = userEvent.setup();
		renderDialog();

		const hooks = screen.getByRole("checkbox", { name: "Move hooks to LADO" });
		expect(hooks).toBeDisabled();
		expect(within(row("hooks")).getByTestId("lado-setup-repo-split-reason")).toHaveTextContent(
			"Cannot move: It uses a path inside the repository, which breaks once it moves",
		);
		await user.click(hooks);
		expect(hooks).not.toBeChecked();
		expect(row("hooks").dataset.movable).toBe("false");
	});

	it("lists the paths the cleanup deletes and the keys it removes", async () => {
		const user = userEvent.setup();
		renderDialog();

		const changes = screen.getByTestId("lado-setup-repo-split-changes");
		expect(within(changes).getAllByTestId("lado-setup-repo-split-delete").map((item) => item.textContent)).toEqual([
			"Delete.claude/agents/reviewer.md",
		]);
		expect(within(changes).getAllByTestId("lado-setup-repo-split-edit").map((item) => item.textContent)).toEqual([
			"Remove.claude/settings.json · model",
			"Remove.mcp.json · search",
		]);

		await user.click(screen.getByRole("checkbox", { name: "Move reviewer.md to LADO" }));
		expect(within(changes).queryAllByTestId("lado-setup-repo-split-delete")).toHaveLength(0);
	});

	it("approves through the desktop app with each instruction file's target", async () => {
		const user = userEvent.setup();
		const splitRepoSetup = vi
			.spyOn(aoBridge.lado.presence, "splitRepoSetup")
			.mockResolvedValue({ status: "split", split: presenceSplit("split-1", "pending_merge") });
		const onOpenChange = renderDialog();

		await user.click(screen.getByRole("checkbox", { name: "Move CLAUDE.md to LADO" }));
		expect(within(row("CLAUDE.md")).getByText("Goes to the project's instructions")).toBeInTheDocument();
		expect(screen.getByText(/Project instructions reach every agent's sessions/)).toBeInTheDocument();
		await user.click(screen.getByRole("button", { name: "Who gets CLAUDE.md" }));
		await user.click(await screen.findByRole("menuitem", { name: "Workers" }));
		await user.click(screen.getByRole("checkbox", { name: "Move search to LADO" }));
		await user.click(approveButton());

		await waitFor(() =>
			expect(splitRepoSetup).toHaveBeenCalledWith({
				projectId: "demo",
				entries: [
					{ tool: "claude-code", kind: "setting", name: "model", action: "move" },
					{ tool: "claude-code", kind: "agent", name: "reviewer.md", action: "move" },
					{ tool: "claude-code", kind: "instructions", name: "CLAUDE.md", action: "move", instructionTarget: "worker" },
				],
			}),
		);
		await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false));
		// The desktop app previewed and signed it; the renderer sent nothing itself.
		expect(apiClient.POST).not.toHaveBeenCalled();
	});

	it("stays open when the developer cancels the confirmation, and shows a refusal", async () => {
		const user = userEvent.setup();
		const splitRepoSetup = vi.spyOn(aoBridge.lado.presence, "splitRepoSetup").mockResolvedValue({ status: "cancelled" });
		const onOpenChange = renderDialog();

		await user.click(approveButton());
		await waitFor(() => expect(splitRepoSetup).toHaveBeenCalledTimes(1));
		expect(onOpenChange).not.toHaveBeenCalled();

		splitRepoSetup.mockResolvedValue({
			status: "error",
			code: "LADO_SETUP_SPLIT_NOT_MOVABLE",
			message: "An entry chosen to move cannot move to LADO.",
			details: { reason: "connector_key_taken" },
		});
		await user.click(approveButton());
		expect(await screen.findByRole("alert")).toHaveTextContent("would take a connector key another connector already has");
		expect(onOpenChange).not.toHaveBeenCalled();
	});

	const holds: [Partial<LadoSetupRepoSplitPreview>, string][] = [
		[{ ladoMode: false }, "Turn LADO mode on for this project first."],
		[{ repositoryConnected: false }, "Connect this project's repository to LADO first."],
		[{ osVerified: false, os: "windows" }, "Not available on Windows yet: LADO has not checked that sessions get project items here."],
		[{ baseCommit: "", baseRef: "" }, "LADO cannot find the remote default branch. Fetch it in the project folder."],
		[
			{ splits: [splitView({ id: "split-0", state: "pending_merge" })] },
			"A split of this project is waiting or being put back. Finish or discard it first.",
		],
	];

	it.each(holds)("blocks the approval and says why: %o", async (fields, reason) => {
		const splitRepoSetup = vi.spyOn(aoBridge.lado.presence, "splitRepoSetup");
		renderDialog(splitPreview({ entries, ...fields }));

		expect(approveButton()).toBeDisabled();
		expect(screen.getByTestId("lado-setup-repo-split-hold")).toHaveTextContent(reason);
		await userEvent.setup().click(approveButton());
		expect(splitRepoSetup).not.toHaveBeenCalled();
	});

	it("asks for a choice when nothing is chosen to move", async () => {
		const user = userEvent.setup();
		renderDialog();

		for (const name of ["model", "reviewer.md", "search"]) {
			await user.click(screen.getByRole("checkbox", { name: `Move ${name} to LADO` }));
		}
		expect(approveButton()).toBeDisabled();
		expect(screen.getByTestId("lado-setup-repo-split-hold")).toHaveTextContent("Choose at least one entry to move.");
		expect(screen.queryByTestId("lado-setup-repo-split-changes")).not.toBeInTheDocument();
	});
});
