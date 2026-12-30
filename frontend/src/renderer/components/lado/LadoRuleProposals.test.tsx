import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import * as lado from "../../lib/lado";
import * as proposals from "../../lib/lado-rule-proposals";
import { LadoRuleProposalSettings } from "./LadoRuleProposalSettings";
import { LadoRuleProposals } from "./LadoRuleProposals";

vi.mock("../../lib/lado", async (original) => ({
	...(await original<typeof import("../../lib/lado")>()),
	fetchLadoProjectSettings: vi.fn(),
	fetchLadoProjectRepositories: vi.fn(),
}));
vi.mock("../../lib/lado-rule-proposals", async (original) => ({
	...(await original<typeof import("../../lib/lado-rule-proposals")>()),
	fetchLadoRuleProposals: vi.fn(),
	fetchLadoRuleProposalRuns: vi.fn(),
	fetchLadoRuleProposalSettings: vi.fn(),
	updateLadoRuleProposalSettings: vi.fn(),
	requestLadoRuleProposalRun: vi.fn(),
	approveLadoRuleProposal: vi.fn(),
	rejectLadoRuleProposal: vi.fn(),
}));
vi.mock("../../hooks/useWorkspaceQuery", () => ({
	useWorkspaceQuery: () => ({
		data: [
			{ id: "demo", name: "Demo", sessions: [] },
			{ id: "other", name: "Other", sessions: [] },
			{ id: "remote", name: "Remote", hostId: "host-1", sessions: [] },
		],
	}),
}));

const projectImpact: lado.LadoRuleImpact = {
	projects: [{ id: "demo", name: "Demo" }],
	tasks: [{ id: "lado-task-1", projectId: "demo", title: "Add login", issueRef: "github:acme/demo#4" }],
};
const globalImpact: lado.LadoRuleImpact = {
	projects: [
		{ id: "demo", name: "Demo" },
		{ id: "other", name: "Other" },
	],
	tasks: [
		{ id: "lado-task-1", projectId: "demo", title: "Add login", issueRef: "github:acme/demo#4" },
		{ id: "lado-task-9", projectId: "other", title: "Billing export", issueRef: "github:acme/other#9" },
	],
};

function proposal(fields: Partial<proposals.LadoRuleProposal> = {}): proposals.LadoRuleProposal {
	return {
		id: "rp-1",
		projectId: "demo",
		kind: "add",
		state: "pending",
		key: "no-console-log",
		scope: "project",
		scopeId: "demo",
		name: "No console.log",
		category: "code",
		instruction: "Remove console.log calls before you push.",
		enforcement: "prompt",
		role: "",
		ruledOut: [],
		needsRejudge: false,
		evidence: [
			{
				kind: "review_comment",
				signalKey: "review:https://github.com/acme/demo/pull/3#c1",
				taskId: "lado-task-a",
				prUrl: "https://github.com/acme/demo/pull/3",
				url: "https://github.com/acme/demo/pull/3#discussion_r1",
				file: "src/app.ts",
				line: 12,
				excerpt: "Please drop this console.log.",
			},
			{
				kind: "review_comment",
				signalKey: "review:https://github.com/acme/demo/pull/7#c9",
				taskId: "lado-task-b",
				prUrl: "https://github.com/acme/demo/pull/7",
				url: "https://github.com/acme/demo/pull/7#discussion_r9",
				file: "src/api.ts",
				excerpt: "console.log again.",
			},
		],
		critiques: [
			{ lens: "prevents", verdict: "hold", reason: "Both comments were about leftover logs." },
			{ lens: "false_positive", verdict: "hold", reason: "Tests may still log." },
			{ lens: "checkable", verdict: "hold", reason: "A diff shows added console.log calls." },
		],
		relatedRules: ["lado-rule-review"],
		createdAt: "2026-12-01T00:00:00Z",
		impactProject: projectImpact,
		impactGlobal: globalImpact,
		...fields,
	};
}

const retire = proposal({
	id: "rp-2",
	projectId: "",
	kind: "retire",
	key: "retire:lado-rule-old:v2",
	scope: "global",
	scopeId: "",
	name: "Old rule",
	category: "",
	instruction: "Old text",
	evidence: [],
	critiques: [],
	relatedRules: [],
	targetRuleId: "lado-rule-old",
	targetVersion: 2,
	targetCurrentVersion: 2,
	targetName: "Write a changelog",
	targetInstruction: "Add a changelog entry to every PR.",
	impactProject: undefined,
	impactGlobal: { projects: [], tasks: [] },
});

const rules = [
	{ id: "lado-rule-review", name: "Ask for a review" },
	{ id: "lado-rule-old", name: "Write a changelog" },
] as lado.LadoRule[];

const range = (min: number, max: number) => ({ min, max });
const settings: proposals.LadoRuleProposalSettingsState = {
	enabled: false,
	intervalHours: 168,
	windowDays: 60,
	maxCandidates: 3,
	maxInputKiB: 48,
	maxRunsPerDay: 5,
	retireAfterDays: 120,
	ranges: {
		intervalHours: range(24, 720),
		windowDays: range(7, 180),
		maxCandidates: range(1, 10),
		maxInputKiB: range(8, 128),
		maxRunsPerDay: range(1, 50),
		retireAfterDays: range(30, 365),
	},
};

function run(fields: Partial<proposals.LadoRuleProposalRun> = {}): proposals.LadoRuleProposalRun {
	return {
		id: "run-1",
		projectId: "demo",
		trigger: "manual",
		state: "done",
		calls: 4,
		signals: 6,
		prs: 3,
		candidates: 2,
		proposed: 1,
		skippedSignals: 0,
		rejudged: 0,
		refuted: [{ key: "small-prs", name: "Keep PRs small", lens: "checkable", reason: "Size is not a rule a diff can judge." }],
		startedAt: "2026-12-10T01:00:00Z",
		finishedAt: "2026-12-10T01:05:00Z",
		...fields,
	};
}

function wrap(children: ReactNode) {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	return render(<QueryClientProvider client={client}>{children}</QueryClientProvider>);
}

async function findCard(id: string): Promise<HTMLElement> {
	return waitFor(() => {
		const card = document.querySelector<HTMLElement>(`[data-testid="lado-rule-proposal"][data-proposal-id="${id}"]`);
		if (!card) throw new Error(`no card for ${id}`);
		return card;
	});
}

// LADO fork: the rule change proposals (issue #125).
describe("LadoRuleProposals", () => {
	beforeEach(() => {
		vi.resetAllMocks();
		vi.mocked(proposals.fetchLadoRuleProposals).mockResolvedValue([
			proposal(),
			retire,
			proposal({ id: "rp-3", name: "Already decided", state: "approved" }),
			proposal({ id: "rp-4", name: "Turned down", state: "rejected" }),
		]);
		vi.mocked(proposals.fetchLadoRuleProposalRuns).mockResolvedValue([]);
		vi.mocked(proposals.approveLadoRuleProposal).mockImplementation(async (id) => ({ ...proposal({ id }), state: "approved" }));
		vi.mocked(proposals.rejectLadoRuleProposal).mockImplementation(async (id) => ({ ...proposal({ id }), state: "rejected" }));
	});

	afterEach(() => {
		cleanup();
		vi.restoreAllMocks();
	});

	it("lists the waiting proposals with where they apply, their evidence, critiques, related rules and impact", async () => {
		const user = userEvent.setup();
		wrap(<LadoRuleProposals rules={rules} />);

		const card = await findCard("rp-1");
		expect(within(card).getByText("No console.log")).toBeInTheDocument();
		expect(within(card).getByText("New rule · Project Demo · code")).toBeInTheDocument();
		expect(within(card).getByTestId("lado-rule-proposal-text")).toHaveTextContent("Remove console.log calls before you push.");
		expect(within(card).getByText("An instruction to workers (advice; nothing checks it)")).toBeInTheDocument();
		expect(within(card).queryByTestId("lado-rule-proposal-evidence")).not.toBeInTheDocument();
		await user.click(within(card).getByTestId("lado-rule-proposal-details-toggle"));
		const evidence = within(card).getAllByTestId("lado-rule-proposal-evidence");
		expect(evidence).toHaveLength(2);
		expect(within(evidence[0]).getByRole("link", { name: "Open acme/demo#3" })).toHaveAttribute(
			"href",
			"https://github.com/acme/demo/pull/3#discussion_r1",
		);
		expect(evidence[0]).toHaveTextContent("src/app.ts:12");
		expect(evidence[0]).toHaveTextContent("Please drop this console.log.");
		expect(within(card).getByTestId("lado-rule-proposal-critiques").querySelectorAll("li")).toHaveLength(3);
		expect(within(card).getByText("Ask for a review")).toBeInTheDocument();
		const impact = within(card).getByTestId("lado-rule-proposal-impact");
		expect(impact).toHaveAttribute("data-count", "1");
		expect(within(impact).getByText("Add login")).toBeInTheDocument();
		// Decided proposals are not waiting any more.
		expect(screen.queryByText("Already decided")).not.toBeInTheDocument();
		expect(screen.queryByText("Turned down")).not.toBeInTheDocument();
		expect(screen.getByText("2 waiting")).toBeInTheDocument();
	});

	it("approves with the developer's edits and the scope chosen, showing that scope's impact", async () => {
		const user = userEvent.setup();
		wrap(<LadoRuleProposals rules={rules} />);

		await user.click(within(await findCard("rp-1")).getByRole("button", { name: "Approve" }));
		const dialog = await screen.findByRole("dialog");
		const impact = within(dialog).getByTestId("lado-rule-proposal-approve-impact");
		expect(impact).toHaveAttribute("data-count", "1");
		expect(within(impact).queryByText("Billing export")).not.toBeInTheDocument();

		const name = within(dialog).getByLabelText("Name");
		await user.clear(name);
		await user.type(name, "No debug logs");
		const text = within(dialog).getByLabelText("Rule text");
		await user.clear(text);
		await user.type(text, "Remove debug logs.");
		await user.click(within(dialog).getByRole("button", { name: "Scope" }));
		await user.click(await screen.findByRole("menuitem", { name: "All LADO projects" }));

		// The global scope reaches the other project's approved task too.
		await waitFor(() => expect(within(dialog).getByTestId("lado-rule-proposal-approve-impact")).toHaveAttribute("data-count", "2"));
		expect(within(dialog).getByText("Billing export")).toBeInTheDocument();
		expect(within(dialog).getByText("2 approved tasks will need a new approval.")).toBeInTheDocument();

		await user.click(within(dialog).getByRole("button", { name: "Approve" }));
		await waitFor(() =>
			expect(proposals.approveLadoRuleProposal).toHaveBeenCalledWith("rp-1", {
				scope: "global",
				name: "No debug logs",
				instruction: "Remove debug logs.",
			}),
		);
		await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
	});

	it("approves unchanged with only the scope, and shows a refusal in the dialog", async () => {
		const user = userEvent.setup();
		vi.mocked(proposals.approveLadoRuleProposal).mockRejectedValueOnce(
			new lado.LadoApiError("The rule changed", "LADO_RULE_CHANGED", { currentVersion: 3 }),
		);
		wrap(<LadoRuleProposals rules={rules} />);

		await user.click(within(await findCard("rp-1")).getByRole("button", { name: "Approve" }));
		const dialog = await screen.findByRole("dialog");
		await user.click(within(dialog).getByRole("button", { name: "Approve" }));
		await waitFor(() => expect(proposals.approveLadoRuleProposal).toHaveBeenCalledWith("rp-1", { scope: "project" }));
		// The rule service's own refusal, in the developer's language.
		expect(await within(dialog).findByRole("alert")).toHaveTextContent(
			"The rule changed since you opened it. Review the latest version and try again.",
		);
	});

	it("rejects with the developer's reason", async () => {
		const user = userEvent.setup();
		wrap(<LadoRuleProposals rules={rules} />);

		await user.click(within(await findCard("rp-1")).getByRole("button", { name: "Reject" }));
		const dialog = await screen.findByRole("dialog");
		expect(within(dialog).getByText("Reject “No console.log”")).toBeInTheDocument();
		await user.type(within(dialog).getByLabelText("Reason"), "  our linter already checks this  ");
		await user.click(within(dialog).getByRole("button", { name: "Reject" }));
		await waitFor(() => expect(proposals.rejectLadoRuleProposal).toHaveBeenCalledWith("rp-1", "our linter already checks this"));
	});

	it("shows a retire proposal's target rule and when a related comment was last seen", async () => {
		const user = userEvent.setup();
		wrap(<LadoRuleProposals rules={rules} />);

		const card = await findCard("rp-2");
		expect(within(card).getByText("Write a changelog")).toBeInTheDocument();
		expect(within(card).getByText("Retire rule · All LADO projects")).toBeInTheDocument();
		expect(within(card).getByTestId("lado-rule-proposal-text")).toHaveTextContent("Add a changelog entry to every PR.");
		expect(within(card).getByTestId("lado-rule-proposal-last-hit")).toHaveTextContent("No record");

		await user.click(within(card).getByRole("button", { name: "Archive" }));
		const dialog = await screen.findByRole("dialog");
		expect(within(dialog).getByText("Archive the rule")).toBeInTheDocument();
		expect(within(dialog).queryByLabelText("Name")).not.toBeInTheDocument();
		await user.click(within(dialog).getByRole("button", { name: "Archive" }));
		await waitFor(() => expect(proposals.approveLadoRuleProposal).toHaveBeenCalledWith("rp-2", { scope: "global" }));
	});

	it("blocks approving a stale retire proposal and says the target rule changed", async () => {
		vi.mocked(proposals.fetchLadoRuleProposals).mockResolvedValue([
			{ ...retire, state: "stale", targetCurrentVersion: 3, targetLastHitAt: "2026-08-01T00:00:00Z" },
		]);
		wrap(<LadoRuleProposals rules={rules} />);

		const card = await findCard("rp-2");
		expect(within(card).getByRole("button", { name: "Archive" })).toBeDisabled();
		expect(within(card).getByRole("button", { name: "Reject" })).toBeDisabled();
		expect(within(card).getByTestId("lado-rule-proposal-stale")).toHaveTextContent("Target rule changed");
		expect(within(card).getByTestId("lado-rule-proposal-last-hit")).not.toHaveTextContent("No record");
		expect(screen.queryByText(/waiting$/)).not.toBeInTheDocument();
	});

	it("files an issue draft with the developer's edits in the project chosen, and blocks one that needs judging again", async () => {
		const user = userEvent.setup();
		const issue = proposal({
			id: "rp-5",
			kind: "issue",
			name: "Gate pushes on tests",
			means: "tool_gate",
			role: "worker",
			failureCase: { asked: "Run tests before push", did: "Pushed without tests", right: "Run the tests, then push" },
			issueDraft: { title: "Add a push gate", body: "Block git push until tests ran.", links: ["https://github.com/acme/demo/pull/3"] },
			evidence: [
				{
					kind: "correction",
					signalKey: "correction:m-1",
					taskId: "",
					prUrl: "",
					url: "",
					file: "",
					excerpt: "Run the tests first [redacted]",
					occurredAt: "2026-12-05T00:00:00Z",
				},
			],
		});
		vi.mocked(proposals.fetchLadoRuleProposals).mockResolvedValue([issue, proposal({ id: "rp-6", name: "Old style", needsRejudge: true })]);
		vi.mocked(lado.fetchLadoProjectRepositories).mockResolvedValue([
			{ ref: "github:acme/api", name: "api" },
			{ ref: "github:acme/web", name: "web" },
		] as lado.LadoRepository[]);
		wrap(<LadoRuleProposals rules={rules} />);

		const old = await findCard("rp-6");
		expect(within(old).getByRole("button", { name: "Approve" })).toBeDisabled();
		expect(within(old).getByTestId("lado-rule-proposal-rejudge")).toBeInTheDocument();

		const card = await findCard("rp-5");
		expect(within(card).getByTestId("lado-rule-proposal-case")).toHaveTextContent("Pushed without tests");
		await user.click(within(card).getByTestId("lado-rule-proposal-details-toggle"));
		const correction = within(card).getByTestId("lado-rule-proposal-evidence");
		expect(correction).toHaveAttribute("data-kind", "correction");
		expect(correction).toHaveTextContent("Run the tests first [redacted]");
		expect(within(correction).queryByRole("link")).not.toBeInTheDocument();

		await user.click(within(card).getByRole("button", { name: "File issue" }));
		const dialog = await screen.findByRole("dialog");
		expect(within(dialog).getByTestId("lado-rule-proposal-issue-public")).toBeInTheDocument();
		expect(within(dialog).getByTestId("lado-rule-proposal-issue-links")).toHaveTextContent("https://github.com/acme/demo/pull/3");
		const confirm = within(dialog).getByRole("button", { name: "File issue" });
		await waitFor(() => expect(within(dialog).getByRole("button", { name: "Repository" })).toBeInTheDocument());
		expect(confirm).toBeDisabled();

		await user.click(within(dialog).getByRole("button", { name: "Project" }));
		await user.click(await screen.findByRole("menuitem", { name: "Other" }));
		expect(within(dialog).getByTestId("lado-rule-proposal-issue-links")).not.toHaveTextContent("https://github.com/acme/demo/pull/3");
		await user.click(await within(dialog).findByRole("button", { name: "Repository" }));
		await user.click(await screen.findByRole("menuitem", { name: "web" }));
		const title = within(dialog).getByLabelText("Title");
		await user.clear(title);
		await user.type(title, "Gate git push");
		await waitFor(() => expect(confirm).toBeEnabled());
		await user.click(confirm);
		await waitFor(() =>
			expect(proposals.approveLadoRuleProposal).toHaveBeenCalledWith("rp-5", {
				issue: { title: "Gate git push", body: "Block git push until tests ran.", projectId: "other", repository: "github:acme/web" },
			}),
		);
	});

	it("says when nothing is waiting", async () => {
		vi.mocked(proposals.fetchLadoRuleProposals).mockResolvedValue([]);
		wrap(<LadoRuleProposals rules={rules} />);
		expect(await screen.findByTestId("lado-rule-proposals-empty")).toHaveTextContent("No proposals are waiting.");
	});
});

describe("LadoRuleProposalSettings", () => {
	beforeEach(() => {
		vi.resetAllMocks();
		vi.mocked(proposals.fetchLadoRuleProposalSettings).mockResolvedValue(settings);
		vi.mocked(proposals.fetchLadoRuleProposalRuns).mockResolvedValue([
			run(),
			run({ id: "run-0", projectId: "other", trigger: "schedule", state: "nothing_to_do", reason: "too_few_prs", calls: 0, refuted: [] }),
		]);
		vi.mocked(proposals.updateLadoRuleProposalSettings).mockImplementation(async (next) => ({ ...settings, ...next }));
		vi.mocked(proposals.requestLadoRuleProposalRun).mockResolvedValue(run({ id: "run-2", state: "running", finishedAt: undefined }));
		vi.mocked(lado.fetchLadoProjectSettings).mockResolvedValue({ ladoMode: true } as lado.LadoProjectSettings);
	});

	afterEach(() => {
		cleanup();
		vi.restoreAllMocks();
	});

	it("saves the seven settings at once, and not while one is out of range", async () => {
		const user = userEvent.setup();
		wrap(<LadoRuleProposalSettings />);

		const save = await screen.findByTestId("lado-rule-proposal-settings-save");
		expect(save).toBeDisabled();
		await user.click(screen.getByRole("switch", { name: "Scheduled runs" }));
		const interval = screen.getByLabelText("Interval (hours)");
		await user.clear(interval);
		await user.type(interval, "12");
		expect(screen.getByTestId("lado-rule-proposal-range-intervalHours")).toHaveTextContent("Enter a whole number from 24 to 720.");
		expect(save).toBeDisabled();

		await user.clear(interval);
		await user.type(interval, "72");
		expect(screen.queryByTestId("lado-rule-proposal-range-intervalHours")).not.toBeInTheDocument();
		await user.click(save);
		await waitFor(() =>
			expect(proposals.updateLadoRuleProposalSettings).toHaveBeenCalledWith({
				enabled: true,
				intervalHours: 72,
				windowDays: 60,
				maxCandidates: 3,
				maxInputKiB: 48,
				maxRunsPerDay: 5,
				retireAfterDays: 120,
			}),
		);
		await waitFor(() => expect(save).toBeDisabled());
	});

	it("shows the recent runs with their calls and the drafts they dropped", async () => {
		wrap(<LadoRuleProposalSettings />);

		const runs = await screen.findAllByTestId("lado-rule-proposal-run");
		expect(runs).toHaveLength(2);
		expect(runs[0]).toHaveTextContent("Demo");
		expect(within(runs[0]).getByTestId("lado-rule-proposal-run-counts")).toHaveTextContent("Agent calls 4");
		expect(within(runs[0]).getByTestId("lado-rule-proposal-refuted")).toHaveTextContent(
			"Keep PRs small · Can it be decided from what it reads — Size is not a rule a diff can judge.",
		);
		expect(runs[1]).toHaveTextContent("Other");
		expect(runs[1]).toHaveTextContent("Nothing to do — No comment or failure repeated in two different tasks.");
	});

	it("runs one project now and words the daily limit's refusal", async () => {
		const user = userEvent.setup();
		vi.mocked(proposals.requestLadoRuleProposalRun).mockRejectedValueOnce(
			new lado.LadoApiError("The daily limit of rule proposal runs is reached", "LADO_RULE_PROPOSAL_LIMIT"),
		);
		wrap(<LadoRuleProposalSettings />);

		const runNow = await screen.findByTestId("lado-rule-proposal-run-now");
		expect(runNow).toBeDisabled();
		await user.click(screen.getByRole("button", { name: "Project" }));
		// Only local projects are offered.
		expect(screen.queryByRole("menuitem", { name: "Remote" })).not.toBeInTheDocument();
		await user.click(await screen.findByRole("menuitem", { name: "Demo" }));
		await waitFor(() => expect(runNow).toBeEnabled());
		await user.click(runNow);
		await waitFor(() => expect(proposals.requestLadoRuleProposalRun).toHaveBeenCalledWith("demo"));
		expect(await screen.findByTestId("lado-rule-proposal-run-error")).toHaveTextContent(
			"Today's limit of rule proposal runs is reached. Try again later, or raise Runs per day.",
		);

		await user.click(runNow);
		await waitFor(() => expect(proposals.requestLadoRuleProposalRun).toHaveBeenCalledTimes(2));
	});

	it("says a project out of LADO mode cannot run", async () => {
		const user = userEvent.setup();
		vi.mocked(lado.fetchLadoProjectSettings).mockResolvedValue({ ladoMode: false } as lado.LadoProjectSettings);
		wrap(<LadoRuleProposalSettings />);

		await user.click(await screen.findByRole("button", { name: "Project" }));
		await user.click(await screen.findByRole("menuitem", { name: "Other" }));
		expect(await screen.findByText("This project is not in LADO mode.")).toBeInTheDocument();
		expect(screen.getByTestId("lado-rule-proposal-run-now")).toBeDisabled();
	});
});
