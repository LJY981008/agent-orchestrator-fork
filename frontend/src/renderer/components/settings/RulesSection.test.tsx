import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { aoBridge } from "../../lib/bridge";
import * as lado from "../../lib/lado";
import * as ladoRuleProposals from "../../lib/lado-rule-proposals";
import { RulesSection } from "./RulesSection";

vi.mock("../../lib/lado", async (original) => ({
	...(await original<typeof import("../../lib/lado")>()),
	fetchLadoRules: vi.fn(),
	fetchLadoRule: vi.fn(),
	createLadoRule: vi.fn(),
	updateLadoRule: vi.fn(),
	setLadoBinding: vi.fn(),
	deleteLadoRule: vi.fn(),
	// The operation mode's switch and observations (#124).
	changeLadoRuleOperation: vi.fn(),
	fetchLadoRuleObservations: vi.fn(),
}));

// The rule proposal cards at the top of the page (issue #125); their own
// suite is LadoRuleProposals.test.tsx.
vi.mock("../../lib/lado-rule-proposals", async (original) => ({
	...(await original<typeof import("../../lib/lado-rule-proposals")>()),
	fetchLadoRuleProposals: vi.fn(),
	fetchLadoRuleProposalRuns: vi.fn(),
	fetchLadoRuleProposalSettings: vi.fn(),
}));
vi.mock("../../hooks/useWorkspaceQuery", () => ({ useWorkspaceQuery: () => ({ data: [] }) }));

const proposalSettings: ladoRuleProposals.LadoRuleProposalSettingsState = {
	enabled: false,
	intervalHours: 168,
	windowDays: 60,
	maxCandidates: 3,
	maxInputKiB: 48,
	maxRunsPerDay: 5,
	retireAfterDays: 120,
	ranges: {
		intervalHours: { min: 24, max: 720 },
		windowDays: { min: 7, max: 180 },
		maxCandidates: { min: 1, max: 10 },
		maxInputKiB: { min: 8, max: 128 },
		maxRunsPerDay: { min: 1, max: 50 },
		retireAfterDays: { min: 30, max: 365 },
	},
};

function rule(fields: Partial<lado.LadoRule> & Pick<lado.LadoRule, "id" | "name">): lado.LadoRule {
	return {
		builtin: false,
		protected: false,
		archived: false,
		category: "",
		instruction: "",
		enforcement: ["prompt"],
		strength: "advisory",
		conflictsWith: [],
		global: "on",
		overrides: [],
		version: 1,
		versionId: `${fields.id}-v${fields.version ?? 1}`,
		sha256: "a".repeat(64),
		createdAt: "2026-10-22T09:00:00Z",
		updatedAt: "2026-10-22T09:00:00Z",
		...fields,
	};
}

const planApproval = rule({
	id: "plan.approval.required",
	name: "Plan approval required",
	builtin: true,
	protected: true,
	category: "workflow",
	enforcement: ["workflow_gate"],
	strength: "prevents",
});
const ceiling = rule({
	id: "agent.permission.ceiling",
	name: "Permission ceiling",
	builtin: true,
	protected: true,
	category: "tools",
	enforcement: ["tool_policy"],
	strength: "prevents",
	ceiling: { mode: "auto" },
});
const korean = rule({
	id: "git.commit.message.korean",
	name: "Commit messages in Korean",
	builtin: true,
	category: "git",
	global: "off",
	instruction: "Write Git commit subjects and bodies primarily in Korean.",
});
const review = rule({
	id: "lado-rule-review",
	name: "Ask for a review",
	category: "process",
	instruction: "Ask a teammate to review the change.",
	version: 2,
	overrides: [
		{ scope: "project", scopeId: "demo", state: "force_on", label: "Demo" },
		{ scope: "task", scopeId: "lado-task-1", state: "force_off", label: "Add login" },
		{ scope: "task", scopeId: "lado-task-2", state: "force_off", label: "Add logout" },
	],
});

// The gates of a pull request (step 8), protected like the two above.
const gate = (id: string, name: string, category: string, enforcement: string[]) =>
	rule({ id, name, builtin: true, protected: true, category, enforcement, strength: "prevents" });
const integrationApproval = gate("integration.approval.required", "Integration approval required", "workflow", ["workflow_gate", "prompt"]);
const noDirectWrite = gate("git.protected_branch.no_direct_write", "No direct writes to the base branch", "git", ["workflow_gate", "prompt"]);
const testsMustPass = gate("test.command.must_pass", "Tests must pass", "workflow", ["validator", "prompt"]);
const DEFAULT_PATHS = [".github/**", ".gitlab-ci.yml", ".gitlab/**", "**/CLAUDE.md", "**/AGENTS.md", ".claude/**", ".codex/**", ".mcp.json", ".ao/**"];
const protectedPaths = {
	...gate("paths.protected", "Protected paths", "git", ["validator", "prompt"]),
	strength: "detects" as const,
	paths: { globs: DEFAULT_PATHS },
};

const noImpact: lado.LadoRuleImpact = { projects: [], tasks: [] };
const impact: lado.LadoRuleImpact = {
	projects: [{ id: "demo", name: "Demo" }],
	tasks: [{ id: "lado-task-3", projectId: "demo", title: "Add the settings page", issueRef: "github:acme/demo#12" }],
};

function row(ruleId: string): HTMLElement | null {
	return document.querySelector<HTMLElement>(`[data-testid="lado-rule-row"][data-rule-id="${ruleId}"]`);
}

async function findRow(ruleId: string): Promise<HTMLElement> {
	return waitFor(() => {
		const element = row(ruleId);
		if (!element) throw new Error(`no row for ${ruleId}`);
		return element;
	});
}

function renderSection() {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	return render(
		<QueryClientProvider client={client}>
			<RulesSection />
		</QueryClientProvider>,
	);
}

// LADO fork: Settings → Rules (docs/LJY-PRD/HARNESS.md §12).
describe("RulesSection", () => {
	beforeEach(() => {
		vi.resetAllMocks();
		vi.mocked(lado.fetchLadoRules).mockResolvedValue([planApproval, ceiling, korean, review]);
		vi.mocked(ladoRuleProposals.fetchLadoRuleProposals).mockResolvedValue([]);
		vi.mocked(ladoRuleProposals.fetchLadoRuleProposalRuns).mockResolvedValue([]);
		vi.mocked(ladoRuleProposals.fetchLadoRuleProposalSettings).mockResolvedValue(proposalSettings);
	});

	afterEach(() => {
		cleanup();
		vi.restoreAllMocks();
	});

	it("puts the rule proposals and their run settings above the protected rules (issue #125)", async () => {
		renderSection();

		await findRow(planApproval.id);
		const proposals = screen.getByTestId("lado-rule-proposals");
		const settings = screen.getByTestId("lado-rule-proposal-settings");
		const protectedCard = screen.getByRole("heading", { name: "Protected rules" }).closest("section")!;
		expect(proposals.compareDocumentPosition(settings) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
		expect(settings.compareDocumentPosition(protectedCard) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
		expect(await within(proposals).findByText("No proposals are waiting.")).toBeInTheDocument();
		expect(await within(settings).findByRole("switch", { name: "Scheduled runs" })).not.toBeChecked();
	});

	it("lists protected rules as always on", async () => {
		renderSection();

		const approvalRow = await findRow(planApproval.id);
		const protectedCard = screen.getByRole("heading", { name: "Protected rules" }).closest("section")!;
		expect(protectedCard).toContainElement(approvalRow);
		expect(protectedCard).toContainElement(row(ceiling.id));
		expect(within(approvalRow).getByText("Plan approval required")).toBeInTheDocument();
		expect(within(approvalRow).getByText("LADO starts work only from a plan you approved.")).toBeInTheDocument();
		expect(within(approvalRow).getByText("Always on")).toBeInTheDocument();

		const ceilingRow = row(ceiling.id)!;
		expect(within(ceilingRow).getByRole("button", { name: "Permission ceiling" })).toHaveTextContent("Auto");
		// Protected rules take no switch; their menu only opens the history.
		for (const protectedRow of [approvalRow, ceilingRow]) {
			expect(within(protectedRow).queryByRole("switch")).not.toBeInTheDocument();
			expect(within(protectedRow).getByRole("button", { name: /^Actions for/ })).toBeInTheDocument();
		}

		// Other rules sit in their category's card with their Global switch.
		const reviewRow = row(review.id)!;
		expect(screen.getByRole("heading", { name: "process" }).closest("section")).toContainElement(reviewRow);
		expect(screen.getByRole("heading", { name: "Git" }).closest("section")).toContainElement(row(korean.id));
		expect(within(reviewRow).getByRole("switch", { name: "Ask for a review for every LADO project" })).toBeChecked();
		expect(within(row(korean.id)!).getByRole("switch", { name: "Commit messages in Korean for every LADO project" })).not.toBeChecked();
		expect(within(reviewRow).getByText("Advisory · On in 1 project · Off in 2 tasks")).toBeInTheDocument();
	});

	it("lists the gates of a pull request with the protected rules", async () => {
		vi.mocked(lado.fetchLadoRules).mockResolvedValue([planApproval, ceiling, integrationApproval, noDirectWrite, testsMustPass, protectedPaths, korean, review]);
		renderSection();

		const protectedCard = (await screen.findByRole("heading", { name: "Protected rules" })).closest("section")!;
		await findRow(protectedPaths.id);
		const expected: [lado.LadoRule, string, string][] = [
			[integrationApproval, "Integration approval required", "Workers never merge their pull requests; you approve each head's integration in LADO."],
			[
				noDirectWrite,
				"No direct writes to the base branch",
				"Workers never push to, reset or update the base branch; their work reaches it only through a pull request.",
			],
			[testsMustPass, "Tests must pass", "A pull request's head is ready only when the project's check commands and the required CI checks pass."],
			[protectedPaths, "Protected paths", "Workers change a protected path only when the approved plan names it."],
		];
		for (const [gateRule, name, description] of expected) {
			const gateRow = row(gateRule.id)!;
			expect(protectedCard).toContainElement(gateRow);
			expect(within(gateRow).getByText(name)).toBeInTheDocument();
			expect(within(gateRow).getByText(description)).toBeInTheDocument();
			expect(within(gateRow).queryByRole("switch")).not.toBeInTheDocument();
		}
		for (const gateRule of [integrationApproval, noDirectWrite, testsMustPass]) {
			expect(within(row(gateRule.id)!).getByText("Always on")).toBeInTheDocument();
		}
		// The protected paths show how many there are and open their editor instead.
		const pathsRow = row(protectedPaths.id)!;
		expect(within(pathsRow).queryByText("Always on")).not.toBeInTheDocument();
		expect(within(pathsRow).getByText("9 paths")).toBeInTheDocument();
		expect(within(pathsRow).getByRole("button", { name: "Edit protected paths" })).toHaveTextContent("Edit");
	});

	it("edits the protected paths through the desktop confirmation", async () => {
		const user = userEvent.setup();
		const changed = { ...protectedPaths, version: 2, paths: { globs: [...DEFAULT_PATHS, "deploy/**"] } };
		vi.mocked(lado.fetchLadoRules)
			.mockResolvedValueOnce([planApproval, ceiling, protectedPaths, korean, review])
			.mockResolvedValue([planApproval, ceiling, changed, korean, review]);
		const changeRule = vi.spyOn(aoBridge.lado.presence, "changeRule").mockResolvedValue({ status: "changed", rule: changed });
		vi.mocked(lado.updateLadoRule).mockResolvedValue({ applied: false, impact: noImpact, rule: changed });
		renderSection();

		await user.click(within(await findRow(protectedPaths.id)).getByRole("button", { name: "Edit protected paths" }));
		const dialog = await screen.findByRole("dialog", { name: "Edit protected paths" });
		const field = within(dialog).getByRole("textbox", { name: "Paths and patterns" });
		expect(field).toHaveValue(DEFAULT_PATHS.join("\n"));

		await user.type(field, "{Enter}deploy/**");
		await user.click(within(dialog).getByRole("button", { name: "Save paths" }));

		await waitFor(() => expect(changeRule).toHaveBeenCalledWith("paths.protected", { globs: [...DEFAULT_PATHS, "deploy/**"] }));
		await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
		expect(await within(row(protectedPaths.id)!).findByText("10 paths")).toBeInTheDocument();
		// The desktop app made the change; the renderer sent only its dry run,
		// from the rule's version shown (U3 of #15).
		expect(vi.mocked(lado.updateLadoRule).mock.calls).toEqual([
			[protectedPaths.id, { baseVersion: protectedPaths.version, paths: { globs: [...DEFAULT_PATHS, "deploy/**"] }, dryRun: true }],
		]);
	});

	it("changes the permission ceiling through the desktop confirmation", async () => {
		const user = userEvent.setup();
		const changed = { ...ceiling, version: 2, ceiling: { mode: "bypass-permissions" as const } };
		vi.mocked(lado.updateLadoRule).mockResolvedValue({ applied: false, impact: noImpact, rule: changed });
		const changeRule = vi.spyOn(aoBridge.lado.presence, "changeRule").mockResolvedValue({ status: "changed", rule: changed });
		renderSection();

		await user.click(within(await findRow(ceiling.id)).getByRole("button", { name: "Permission ceiling" }));
		await user.click(await screen.findByRole("menuitem", { name: "Bypass permissions" }));

		await waitFor(() => expect(changeRule).toHaveBeenCalledWith("agent.permission.ceiling", "bypass-permissions"));
		// The renderer only asked what the change reaches; the desktop app made it.
		expect(vi.mocked(lado.updateLadoRule).mock.calls).toEqual([
			["agent.permission.ceiling", { baseVersion: 1, ceiling: { mode: "bypass-permissions" }, dryRun: true }],
		]);
		await waitFor(() => expect(lado.fetchLadoRules).toHaveBeenCalledTimes(2));
	});

	it("keeps the permission ceiling when the desktop confirmation is cancelled", async () => {
		const user = userEvent.setup();
		vi.mocked(lado.updateLadoRule).mockResolvedValue({ applied: false, impact: noImpact, rule: ceiling });
		const changeRule = vi.spyOn(aoBridge.lado.presence, "changeRule").mockResolvedValue({ status: "cancelled" });
		renderSection();

		const trigger = within(await findRow(ceiling.id)).getByRole("button", { name: "Permission ceiling" });
		await user.click(trigger);
		await user.click(await screen.findByRole("menuitem", { name: "Accept edits" }));

		await waitFor(() => expect(changeRule).toHaveBeenCalledWith("agent.permission.ceiling", "accept-edits"));
		await waitFor(() => expect(trigger).toBeEnabled());
		expect(trigger).toHaveTextContent("Auto");
		expect(lado.fetchLadoRules).toHaveBeenCalledTimes(1);
	});

	it("opens the history of a protected rule", async () => {
		const user = userEvent.setup();
		const version = (number: number, mode: lado.LadoCeilingMode, actor: string): lado.LadoRuleVersion => ({
			id: `agent.permission.ceiling-v${number}`,
			number,
			name: "Permission ceiling",
			category: "tools",
			instruction: "",
			enforcement: ["tool_policy"],
			ceiling: { mode },
			conflictsWith: [],
			sha256: String(number).repeat(64),
			actor,
			createdAt: `2026-10-22T0${number}:00:00Z`,
		});
		const changed = { ...ceiling, version: 2, ceiling: { mode: "accept-edits" as const } };
		vi.mocked(lado.fetchLadoRules).mockResolvedValue([planApproval, changed, korean, review]);
		vi.mocked(lado.fetchLadoRule).mockResolvedValue({ rule: changed, versions: [version(1, "auto", "lado"), version(2, "accept-edits", "human")] });
		renderSection();

		await user.click(within(await findRow(ceiling.id)).getByRole("button", { name: "Actions for Permission ceiling" }));
		// A protected rule is not edited, archived or deleted, so History is all its menu holds.
		const menu = await screen.findByRole("menu");
		expect(within(menu).getAllByRole("menuitem").map((item) => item.textContent)).toEqual(["History"]);
		await user.click(within(menu).getByRole("menuitem", { name: "History" }));

		const dialog = await screen.findByRole("dialog", { name: "History of Permission ceiling" });
		expect(lado.fetchLadoRule).toHaveBeenCalledWith(ceiling.id);
		// The ceiling's mode of each version is what its history is for.
		expect(await within(dialog).findByText("Accept edits")).toBeInTheDocument();
		expect(within(dialog).getByText("Version 1")).toBeInTheDocument();
	});

	it("turns a rule off globally after a dry run", async () => {
		const user = userEvent.setup();
		const off = { ...review, global: "off" as const };
		vi.mocked(lado.fetchLadoRules)
			.mockResolvedValueOnce([planApproval, ceiling, korean, review])
			.mockResolvedValue([planApproval, ceiling, korean, off]);
		vi.mocked(lado.setLadoBinding).mockImplementation(async (input) => ({ applied: !input.dryRun, impact: noImpact, rule: off }));
		renderSection();

		const toggle = within(await findRow(review.id)).getByRole("switch", { name: "Ask for a review for every LADO project" });
		await user.click(toggle);

		await waitFor(() => expect(lado.setLadoBinding).toHaveBeenCalledTimes(2));
		const binding = { ruleId: review.id, scope: "global", scopeId: "", state: "off" };
		expect(vi.mocked(lado.setLadoBinding).mock.calls).toEqual([[{ ...binding, dryRun: true }], [binding]]);
		await waitFor(() => expect(toggle).not.toBeChecked());
		expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
	});

	it("asks before a change that affects approved tasks", async () => {
		const user = userEvent.setup();
		vi.mocked(lado.setLadoBinding).mockImplementation(async (input) => ({ applied: !input.dryRun, impact, rule: { ...review, global: "off" } }));
		renderSection();
		const toggle = within(await findRow(review.id)).getByRole("switch", { name: "Ask for a review for every LADO project" });

		await user.click(toggle);
		let dialog = await screen.findByRole("dialog", { name: "Change the rules for approved tasks?" });
		const task = within(dialog).getByTestId("lado-impact-task");
		expect(within(task).getByText("Add the settings page")).toBeInTheDocument();
		expect(within(task).getByText("acme/demo#12")).toHaveClass("font-mono");
		expect(lado.setLadoBinding).toHaveBeenCalledTimes(1);

		// Cancelling drops the change: only the dry run was sent.
		await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
		await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
		expect(lado.setLadoBinding).toHaveBeenCalledTimes(1);

		await user.click(toggle);
		dialog = await screen.findByRole("dialog", { name: "Change the rules for approved tasks?" });
		await user.click(within(dialog).getByRole("button", { name: "Change" }));

		await waitFor(() => expect(lado.setLadoBinding).toHaveBeenCalledTimes(3));
		expect(lado.setLadoBinding).toHaveBeenLastCalledWith({ ruleId: review.id, scope: "global", scopeId: "", state: "off" });
		await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
	});

	it("archives and restores a rule", async () => {
		const user = userEvent.setup();
		const archived = { ...review, archived: true, archivedAt: "2026-10-22T10:00:00Z", version: 3 };
		vi.mocked(lado.fetchLadoRules)
			.mockResolvedValueOnce([planApproval, ceiling, korean, review])
			.mockResolvedValueOnce([planApproval, ceiling, korean, archived])
			.mockResolvedValue([planApproval, ceiling, korean, { ...review, version: 4 }]);
		vi.mocked(lado.updateLadoRule).mockImplementation(async (_ruleId, input) => ({ applied: !input.dryRun, impact: noImpact, rule: archived }));
		renderSection();

		await user.click(within(await findRow(review.id)).getByRole("button", { name: "Actions for Ask for a review" }));
		await user.click(await screen.findByRole("menuitem", { name: "Archive" }));

		await waitFor(() => expect(lado.updateLadoRule).toHaveBeenCalledTimes(2));
		expect(vi.mocked(lado.updateLadoRule).mock.calls).toEqual([
			[review.id, { baseVersion: 2, archived: true, dryRun: true }],
			[review.id, { baseVersion: 2, archived: true }],
		]);

		// Archived rules wait in a collapsed group, without a switch.
		const group = await screen.findByRole("button", { name: /^Archived/ });
		expect(group).toHaveAttribute("aria-expanded", "false");
		expect(row(review.id)).toBeNull();
		await user.click(group);
		const archivedRow = await findRow(review.id);
		expect(within(archivedRow).queryByRole("switch")).not.toBeInTheDocument();
		expect(within(archivedRow).getByText("process · Advisory · On in 1 project · Off in 2 tasks")).toBeInTheDocument();

		await user.click(within(archivedRow).getByRole("button", { name: "Actions for Ask for a review" }));
		expect(screen.queryByRole("menuitem", { name: "Archive" })).not.toBeInTheDocument();
		await user.click(await screen.findByRole("menuitem", { name: "Unarchive" }));

		await waitFor(() => expect(lado.updateLadoRule).toHaveBeenCalledTimes(4));
		expect(lado.updateLadoRule).toHaveBeenLastCalledWith(review.id, { baseVersion: 3, archived: false });
		await waitFor(() => expect(screen.queryByRole("button", { name: /^Archived/ })).not.toBeInTheDocument());
		expect(within(await findRow(review.id)).getByRole("switch")).toBeInTheDocument();
	});

	// LADO fork: what LADO tells its plan workers (docs/LJY-PRD/TDD.md §5.1).
	it("keeps the plan worker roles in a Planning card, always used, edited and restored from their history", async () => {
		const user = userEvent.setup();
		const designer = rule({
			id: "plan.role.designer",
			name: "Plan designer",
			builtin: true,
			category: "planning",
			enforcement: ["plan_role"],
			instruction: "Design the plan, then answer the review.",
			version: 2,
		});
		const critic = rule({ id: "plan.role.critic", name: "Plan critic", builtin: true, category: "planning", enforcement: ["plan_role"], instruction: "Review the draft." });
		const version = (number: number, instruction: string): lado.LadoRuleVersion => ({
			id: `plan.role.designer-v${number}`,
			number,
			name: "Plan designer",
			category: "planning",
			instruction,
			enforcement: ["plan_role"],
			conflictsWith: [],
			sha256: String(number).repeat(64),
			actor: number === 1 ? "lado" : "human",
			createdAt: `2026-10-22T0${number}:00:00Z`,
		});
		vi.mocked(lado.fetchLadoRules).mockResolvedValue([planApproval, ceiling, korean, review, designer, critic]);
		vi.mocked(lado.fetchLadoRule).mockResolvedValue({ rule: designer, versions: [version(1, "Design the plan."), version(2, designer.instruction)] });
		vi.mocked(lado.updateLadoRule).mockImplementation(async (_ruleId, input) => ({ applied: !input.dryRun, impact: noImpact, rule: { ...designer, version: 3 } }));
		renderSection();

		const designerRow = await findRow(designer.id);
		const card = designerRow.closest("section")!;
		expect(within(card).getByRole("heading", { name: "Planning" })).toBeInTheDocument();
		expect(card).toContainElement(row(critic.id));
		expect(within(designerRow).getByText("Plan designer")).toBeInTheDocument();
		expect(within(designerRow).getByText("What the plan worker that writes each plan is told.")).toBeInTheDocument();
		// Always used: no switch, no strength, no archive.
		expect(within(designerRow).getByText("Always used")).toBeInTheDocument();
		expect(within(designerRow).queryByRole("switch")).not.toBeInTheDocument();
		expect(designerRow).not.toHaveTextContent("Advisory");
		await user.click(within(designerRow).getByRole("button", { name: "Actions for Plan designer" }));
		const menu = await screen.findByRole("menu");
		expect(within(menu).getAllByRole("menuitem").map((item) => item.textContent)).toEqual(["Edit", "History"]);
		await user.click(within(menu).getByRole("menuitem", { name: "History" }));

		const history = await screen.findByRole("dialog", { name: "History of Plan designer" });
		await within(history).findByText("Version 1");
		// The current version has nothing to restore.
		expect(within(history).queryByRole("button", { name: "Restore this version…" })).not.toBeInTheDocument();
		await user.click(within(history).getByRole("button", { name: /^Version 1/ }));
		await user.click(within(history).getByRole("button", { name: "Restore this version…" }));

		const editor = await screen.findByTestId("lado-rule-editor");
		expect(within(editor).getByTestId("lado-rule-editor-from")).toHaveTextContent("This is the text of version 1.");
		expect(within(editor).getByLabelText("Instruction")).toHaveValue("Design the plan.");
		// A plan worker role keeps its category and takes no conflicts.
		expect(within(editor).queryByLabelText("Category")).not.toBeInTheDocument();
		expect(within(editor).queryByText("Conflicts with")).not.toBeInTheDocument();
		await user.click(within(editor).getByRole("button", { name: "Save" }));

		await waitFor(() => expect(lado.updateLadoRule).toHaveBeenCalledTimes(2));
		expect(vi.mocked(lado.updateLadoRule).mock.calls).toEqual([
			[designer.id, { baseVersion: 2, instruction: "Design the plan.", dryRun: true }],
			[designer.id, { baseVersion: 2, instruction: "Design the plan." }],
		]);
		await waitFor(() => expect(screen.queryByTestId("lado-rule-editor")).not.toBeInTheDocument());
	});

	it("deletes an unused rule after confirmation", async () => {
		const user = userEvent.setup();
		vi.mocked(lado.fetchLadoRules)
			.mockResolvedValueOnce([planApproval, ceiling, korean, review])
			.mockResolvedValue([planApproval, ceiling, korean]);
		vi.mocked(lado.deleteLadoRule).mockResolvedValue(undefined);
		renderSection();

		// LADO's own rules are never deleted, so their menu leaves it out.
		await user.click(within(await findRow(korean.id)).getByRole("button", { name: "Actions for Commit messages in Korean" }));
		expect(await screen.findByRole("menuitem", { name: "Archive" })).toBeInTheDocument();
		expect(screen.queryByRole("menuitem", { name: "Delete" })).not.toBeInTheDocument();
		await user.keyboard("{Escape}");

		await user.click(within(row(review.id)!).getByRole("button", { name: "Actions for Ask for a review" }));
		await user.click(await screen.findByRole("menuitem", { name: "Delete" }));
		const dialog = await screen.findByRole("dialog", { name: "Delete Ask for a review?" });
		expect(lado.deleteLadoRule).not.toHaveBeenCalled();

		await user.click(within(dialog).getByRole("button", { name: "Delete" }));

		await waitFor(() => expect(lado.deleteLadoRule).toHaveBeenCalledWith(review.id));
		await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
		await waitFor(() => expect(row(review.id)).toBeNull());
	});

	it("says to archive a rule an approval used instead of deleting it", async () => {
		const user = userEvent.setup();
		vi.mocked(lado.deleteLadoRule).mockRejectedValue(
			new lado.LadoApiError("a rule snapshot uses the rule", "LADO_RULE_REFERENCED", { rule: review.id }),
		);
		renderSection();

		await user.click(within(await findRow(review.id)).getByRole("button", { name: "Actions for Ask for a review" }));
		await user.click(await screen.findByRole("menuitem", { name: "Delete" }));
		const dialog = await screen.findByRole("dialog", { name: "Delete Ask for a review?" });
		await user.click(within(dialog).getByRole("button", { name: "Delete" }));

		expect(await within(dialog).findByRole("alert")).toHaveTextContent(
			"An approved plan used this rule, so LADO keeps it. Archive it instead.",
		);
		expect(within(dialog).getByRole("button", { name: "Delete" })).toBeDisabled();
		expect(row(review.id)).not.toBeNull();
	});

	it("filters rules by search", async () => {
		const user = userEvent.setup();
		renderSection();
		await findRow(review.id);
		const search = screen.getByRole("searchbox", { name: "Search rules" });

		await user.type(search, "REVIEW");
		expect(row(review.id)).not.toBeNull();
		expect(row(korean.id)).toBeNull();
		expect(row(planApproval.id)).toBeNull();
		expect(screen.queryByRole("heading", { name: "Protected rules" })).not.toBeInTheDocument();

		// Instructions and translated categories match too.
		await user.clear(search);
		await user.type(search, "primarily in korean");
		expect(row(korean.id)).not.toBeNull();
		expect(row(review.id)).toBeNull();
		await user.clear(search);
		await user.type(search, "workflow");
		expect(row(planApproval.id)).not.toBeNull();
		expect(row(ceiling.id)).toBeNull();

		await user.clear(search);
		await user.type(search, "nothing like this");
		expect(screen.getByText("No rules match your search.")).toBeInTheDocument();
		expect(document.querySelectorAll('[data-testid="lado-rule-row"]')).toHaveLength(0);
	});

	it("shows a failed change under its row", async () => {
		const user = userEvent.setup();
		vi.mocked(lado.setLadoBinding).mockRejectedValue(new lado.LadoApiError("archived", "LADO_RULE_ARCHIVED", {}));
		renderSection();

		await user.click(within(await findRow(review.id)).getByRole("switch", { name: "Ask for a review for every LADO project" }));

		expect(await within(row(review.id)!).findByRole("alert")).toHaveTextContent("This rule is archived. Unarchive it first.");
		expect(lado.setLadoBinding).toHaveBeenCalledTimes(1);
	});

	// Rule operation modes (#124).
	describe("operation mode", () => {
		const observing = {
			...korean,
			global: "on" as const,
			enforcement: ["validator", "prompt"],
			strength: "detects" as const,
			operation: "observe" as const,
			observedRuns: 3,
			observedHeads: 7,
		} as lado.LadoRule;
		const enforcing = { ...observing, version: 2, operation: "enforce" as const, observedRuns: 0, observedHeads: 0 } as lado.LadoRule;

		it("shows an observing rule's badge and counts, runs first", async () => {
			vi.mocked(lado.fetchLadoRules).mockResolvedValue([planApproval, ceiling, observing, review]);
			renderSection();

			const koreanRow = await findRow(korean.id);
			expect(within(koreanRow).getByTestId("lado-rule-operation")).toHaveTextContent("Observing");
			expect(koreanRow).toHaveTextContent("Runs: 3 · heads: 7");
			// A rule with only an instruction blocks nothing, so it has no mode.
			expect(within(row(review.id)!).queryByTestId("lado-rule-operation")).not.toBeInTheDocument();
			// Protected rules always enforce and never show the mode either.
			expect(within(row(planApproval.id)!).queryByTestId("lado-rule-operation")).not.toBeInTheDocument();
		});

		it("shows an enforcing rule without counts it never had", async () => {
			vi.mocked(lado.fetchLadoRules).mockResolvedValue([planApproval, ceiling, enforcing, review]);
			renderSection();

			const koreanRow = await findRow(korean.id);
			expect(within(koreanRow).getByTestId("lado-rule-operation")).toHaveTextContent("Enforcing");
			expect(koreanRow).not.toHaveTextContent("Runs:");
		});

		it("switches an observing rule to enforce through the desktop confirmation", async () => {
			const user = userEvent.setup();
			vi.mocked(lado.fetchLadoRules)
				.mockResolvedValueOnce([planApproval, ceiling, observing, review])
				.mockResolvedValue([planApproval, ceiling, enforcing, review]);
			vi.mocked(lado.changeLadoRuleOperation).mockResolvedValue(enforcing);
			renderSection();

			await user.click(within(await findRow(korean.id)).getByRole("button", { name: "Actions for Commit messages in Korean" }));
			const menu = await screen.findByRole("menu");
			expect(within(menu).getAllByRole("menuitem").map((item) => item.textContent)).toEqual([
				"Edit",
				"History",
				"Switch to enforce…",
				"View observations…",
				"Archive",
			]);
			await user.click(within(menu).getByRole("menuitem", { name: "Switch to enforce…" }));

			await waitFor(() => expect(lado.changeLadoRuleOperation).toHaveBeenCalledWith(korean.id, "enforce"));
			// The desktop app made the change; the renderer sent no PATCH of its own.
			expect(lado.updateLadoRule).not.toHaveBeenCalled();
			await waitFor(() => expect(within(row(korean.id)!).getByTestId("lado-rule-operation")).toHaveTextContent("Enforcing"));
		});

		it("keeps the mode when the desktop confirmation is cancelled", async () => {
			const user = userEvent.setup();
			vi.mocked(lado.fetchLadoRules).mockResolvedValue([planApproval, ceiling, enforcing, review]);
			vi.mocked(lado.changeLadoRuleOperation).mockResolvedValue(null);
			renderSection();

			await user.click(within(await findRow(korean.id)).getByRole("button", { name: "Actions for Commit messages in Korean" }));
			await user.click(await screen.findByRole("menuitem", { name: "Switch to observe…" }));

			await waitFor(() => expect(lado.changeLadoRuleOperation).toHaveBeenCalledWith(korean.id, "observe"));
			await waitFor(() => expect(within(row(korean.id)!).getByRole("button", { name: "Actions for Commit messages in Korean" })).toBeEnabled());
			expect(lado.fetchLadoRules).toHaveBeenCalledTimes(1);
		});

		it("shows a refused switch under its row", async () => {
			const user = userEvent.setup();
			vi.mocked(lado.fetchLadoRules).mockResolvedValue([planApproval, ceiling, observing, review]);
			vi.mocked(lado.changeLadoRuleOperation).mockRejectedValue(new lado.LadoApiError("invalid", "LADO_RULE_OPERATION_INVALID", {}));
			renderSection();

			await user.click(within(await findRow(korean.id)).getByRole("button", { name: "Actions for Commit messages in Korean" }));
			await user.click(await screen.findByRole("menuitem", { name: "Switch to enforce…" }));

			expect(await within(row(korean.id)!).findByRole("alert")).toHaveTextContent(
				"Only an unprotected rule with a validator, a tool policy or a workflow gate has an operation mode",
			);
		});

		it("opens what a rule observed and reads it again at each opening", async () => {
			const user = userEvent.setup();
			vi.mocked(lado.fetchLadoRules).mockResolvedValue([planApproval, ceiling, observing, review]);
			vi.mocked(lado.fetchLadoRuleObservations).mockResolvedValue({
				runs: 3,
				heads: 7,
				observations: [
					{
						taskId: "lado-task-9",
						sessionId: "demo-7",
						prUrl: "https://github.com/acme/demo/pull/45",
						headSha: "abcdef1234567890abcdef1234567890abcdef12",
						kind: "commit_messages",
						outcome: "fail",
						code: "commit_messages_failed",
						summary: "feat: add login",
						ruleVersion: 1,
						createdAt: "2026-12-16T09:00:00Z",
					},
				],
			} as lado.LadoRuleObservations);
			renderSection();

			const open = async () => {
				await user.click(within(await findRow(korean.id)).getByRole("button", { name: "Actions for Commit messages in Korean" }));
				await user.click(await screen.findByRole("menuitem", { name: "View observations…" }));
				return screen.findByRole("dialog", { name: "Observations of Commit messages in Korean" });
			};
			const dialog = await open();
			expect(await within(dialog).findByTestId("lado-rule-observations-summary")).toHaveTextContent(
				"Would have blocked. Runs: 3 · heads: 7",
			);
			const item = within(dialog).getByTestId("lado-rule-observation");
			expect(item).toHaveTextContent("Commit messages are not in Korean");
			expect(item).toHaveTextContent("feat: add login");
			expect(item).toHaveTextContent("lado-task-9");
			expect(item).toHaveTextContent("acme/demo#45");
			expect(item).toHaveTextContent("Head abcdef1");
			expect(lado.fetchLadoRuleObservations).toHaveBeenCalledWith(korean.id);

			await user.click(within(dialog).getByRole("button", { name: "Close" }));
			await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
			await open();
			await waitFor(() => expect(lado.fetchLadoRuleObservations).toHaveBeenCalledTimes(2));
		});

		it("says when a rule observed nothing", async () => {
			const user = userEvent.setup();
			vi.mocked(lado.fetchLadoRules).mockResolvedValue([planApproval, ceiling, { ...observing, observedRuns: 0, observedHeads: 0 } as lado.LadoRule, review]);
			vi.mocked(lado.fetchLadoRuleObservations).mockResolvedValue({ runs: 0, heads: 0, observations: [] } as lado.LadoRuleObservations);
			renderSection();

			await user.click(within(await findRow(korean.id)).getByRole("button", { name: "Actions for Commit messages in Korean" }));
			await user.click(await screen.findByRole("menuitem", { name: "View observations…" }));
			const dialog = await screen.findByRole("dialog", { name: "Observations of Commit messages in Korean" });
			expect(await within(dialog).findByText("This rule has not recorded anything it would have blocked.")).toBeInTheDocument();
		});

		it("names each version's mode in the history", async () => {
			const user = userEvent.setup();
			const version = (number: number, operation: lado.LadoRuleOperation): lado.LadoRuleVersion =>
				({
					id: `${korean.id}-v${number}`,
					number,
					name: korean.name,
					category: "git",
					instruction: korean.instruction,
					enforcement: ["validator", "prompt"],
					conflictsWith: [],
					sha256: String(number).repeat(64),
					actor: number === 1 ? "lado" : "human",
					createdAt: `2026-12-1${number}T09:00:00Z`,
					operation,
				}) as lado.LadoRuleVersion;
			vi.mocked(lado.fetchLadoRules).mockResolvedValue([planApproval, ceiling, enforcing, review]);
			vi.mocked(lado.fetchLadoRule).mockResolvedValue({ rule: enforcing, versions: [version(1, "observe"), version(2, "enforce")] });
			renderSection();

			await user.click(within(await findRow(korean.id)).getByRole("button", { name: "Actions for Commit messages in Korean" }));
			await user.click(await screen.findByRole("menuitem", { name: "History" }));
			const dialog = await screen.findByRole("dialog", { name: "History of Commit messages in Korean" });
			expect(await within(dialog).findByTestId("lado-rule-version-operation")).toHaveTextContent("Operation mode: Enforcing");
			await user.click(within(dialog).getByRole("button", { name: /Version 1/ }));
			expect(within(dialog).getByTestId("lado-rule-version-operation")).toHaveTextContent("Operation mode: Observing");
		});
	});
});
