import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { LadoApiError } from "../../lib/lado";
import * as proposals from "../../lib/lado-skill-proposals";
import { LadoSkillProposalCard } from "./LadoSkillProposalCard";

vi.mock("../../lib/lado-skill-proposals", async (original) => ({
	...(await original<typeof import("../../lib/lado-skill-proposals")>()),
	fetchLadoSkillProposals: vi.fn(),
	updateLadoSkillProposalSettings: vi.fn(),
	requestLadoSkillProposalRun: vi.fn(),
	approveLadoSkillProposal: vi.fn(),
	rejectLadoSkillProposal: vi.fn(),
}));

const settings: proposals.LadoSkillProposalSettingsState = {
	projectId: "demo",
	enabled: false,
	windowDays: 90,
	minTasks: 4,
	minReports: 3,
	minNotes: 3,
	maxProposals: 2,
	intervalHours: 24,
	maxRunsPerDay: 2,
	maxInputKiB: 64,
};

const create: proposals.LadoSkillProposal = {
	id: "sp-1",
	projectId: "demo",
	runId: "run-1",
	kind: "create",
	state: "pending",
	targetKey: "folder:backend/internal/service/ladologwatch",
	skill: "log-watch",
	title: "Add a log-watch skill",
	feature: "Production Docker log watch",
	reason: "Five merged tasks changed these folders and two reported a log-watch skill candidate.",
	outline: ["How the runner picks its targets", "Where the CI gate reads its state"],
	folders: ["backend/internal/service/ladologwatch", "frontend/src/renderer/components/lado"],
	evidence: [
		{ kind: "task", ref: "github:acme/demo#87", title: "Watch production logs" },
		{ kind: "note", ref: "12" },
		{ kind: "knowledge", ref: "log-watch-runner-map", title: "Log watch runner map" },
	],
	signalCount: 7,
	planAttempts: 0,
	createdAt: "2026-12-21T09:00:00Z",
};

const fix: proposals.LadoSkillProposal = {
	...create,
	id: "sp-2",
	kind: "update",
	targetKey: "skill:verify",
	skill: "verify",
	title: "Fix the verify skill",
	feature: "",
	reason: "Three tasks reported the same wrong port.",
	outline: ["The dev server listens on 5180"],
	folders: [],
	evidence: [{ kind: "note", ref: "7" }],
	signalCount: 1,
};

function viewOf(over: Partial<proposals.LadoSkillProposalsView> = {}): proposals.LadoSkillProposalsView {
	return { supported: true, settings, proposals: [create, fix], runs: [], ...over };
}

function renderCard() {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	return render(
		<QueryClientProvider client={client}>
			<LadoSkillProposalCard projectId="demo" />
		</QueryClientProvider>,
	);
}

function proposalOf(id: string): HTMLElement {
	const item = screen.getAllByTestId("lado-skill-proposal").find((element) => element.getAttribute("data-proposal-id") === id);
	if (!item) throw new Error(`no proposal ${id}`);
	return item;
}

// LADO fork: Project settings → LADO → Skill proposals (issue #237).
describe("LadoSkillProposalCard", () => {
	beforeEach(() => {
		vi.resetAllMocks();
		vi.mocked(proposals.fetchLadoSkillProposals).mockResolvedValue(viewOf());
	});

	afterEach(cleanup);

	it("shows scheduled checks off with their limits, and each waiting proposal with its target, evidence and outline", async () => {
		renderCard();

		expect(await screen.findByRole("heading", { name: "Skill proposals" })).toBeInTheDocument();
		await waitFor(() => expect(screen.getAllByTestId("lado-skill-proposal")).toHaveLength(2));
		expect(proposals.fetchLadoSkillProposals).toHaveBeenCalledWith("demo", expect.anything());

		const summary = screen.getByTestId("lado-skill-proposal-summary");
		expect(summary).toHaveTextContent("2 proposals wait for you");
		expect(summary).toHaveTextContent("No check has run yet.");
		expect(within(summary).getByRole("button", { name: "Check now" })).toBeEnabled();

		expect(screen.getByRole("switch", { name: "Scheduled checks" })).not.toBeChecked();
		expect(screen.getByRole("textbox", { name: "Days of history" })).toHaveValue("90");
		expect(screen.getByRole("textbox", { name: "Merged tasks per folder" })).toHaveValue("4");
		expect(screen.getByRole("textbox", { name: "Checks per day" })).toHaveValue("2");
		expect(screen.getByRole("textbox", { name: "Input limit (KiB)" })).toHaveValue("64");
		expect(screen.getByTestId("lado-skill-proposal-settings-save")).toBeDisabled();

		const created = proposalOf("sp-1");
		expect(created).toHaveAttribute("data-kind", "create");
		expect(within(created).getByText("Add a log-watch skill")).toBeInTheDocument();
		expect(within(created).getByText("New skill")).toBeInTheDocument();
		expect(within(created).getByTestId("lado-skill-proposal-skill")).toHaveTextContent("log-watch");
		expect(within(created).getByText("Production Docker log watch")).toBeInTheDocument();
		expect(within(created).getByTestId("lado-skill-proposal-folders")).toHaveTextContent(
			"backend/internal/service/ladologwatch, frontend/src/renderer/components/lado",
		);
		expect(within(created).getByTestId("lado-skill-proposal-reason")).toHaveTextContent("Five merged tasks changed these folders");
		expect(within(created).getByText("What the skill should cover")).toBeInTheDocument();
		expect(within(within(created).getByTestId("lado-skill-proposal-outline")).getAllByRole("listitem")).toHaveLength(2);
		expect(within(created).getByText("Evidence (from 7 signals)")).toBeInTheDocument();
		const signals = within(created).getAllByTestId("lado-skill-proposal-signal");
		expect(signals.map((signal) => signal.getAttribute("data-kind"))).toEqual(["task", "note", "knowledge"]);
		expect(within(signals[0]).getByText("Task")).toBeInTheDocument();
		expect(within(signals[0]).getByText("github:acme/demo#87")).toHaveClass("font-mono");
		expect(within(signals[0]).getByText("Watch production logs")).toBeInTheDocument();
		expect(within(signals[1]).getByText("Report")).toBeInTheDocument();
		expect(within(signals[2]).getByText("Knowledge note")).toBeInTheDocument();
		expect(within(signals[2]).getByText("log-watch-runner-map")).toBeInTheDocument();
		expect(within(created).getByTestId("lado-skill-proposal-approve-note")).toHaveTextContent(
			"Approve opens one issue in the project's tracker and requests its plan",
		);

		const fixed = proposalOf("sp-2");
		expect(within(fixed).getByText("Skill fix")).toBeInTheDocument();
		expect(within(fixed).getByText("Items to fix")).toBeInTheDocument();
		expect(within(fixed).getByText("Evidence (from 1 signal)")).toBeInTheDocument();
		expect(within(fixed).queryByTestId("lado-skill-proposal-folders")).not.toBeInTheDocument();

		expect(proposals.approveLadoSkillProposal).not.toHaveBeenCalled();
		expect(proposals.rejectLadoSkillProposal).not.toHaveBeenCalled();
	});

	it("approves a proposal only on its button, then reads the proposals again", async () => {
		const user = userEvent.setup();
		vi.mocked(proposals.approveLadoSkillProposal).mockResolvedValue({ ...create, state: "approved", filingState: "filed", taskId: "lado-task-5" });
		renderCard();
		await waitFor(() => expect(screen.getAllByTestId("lado-skill-proposal")).toHaveLength(2));
		vi.mocked(proposals.fetchLadoSkillProposals).mockResolvedValue(
			viewOf({ proposals: [{ ...create, state: "approved", filingState: "filed", taskId: "lado-task-5", issueRef: "github:acme/demo#300" }, fix] }),
		);

		await user.click(within(proposalOf("sp-1")).getByRole("button", { name: "Approve" }));

		expect(proposals.approveLadoSkillProposal).toHaveBeenCalledWith("demo", "sp-1", false);
		await waitFor(() => expect(screen.getAllByTestId("lado-skill-proposal")).toHaveLength(1));
		const decided = screen.getByTestId("lado-skill-proposal-decided");
		expect(decided).toHaveAttribute("data-state", "approved");
		expect(decided).toHaveTextContent("Add a log-watch skill · New skill log-watch · Approved · Issue created");
		expect(within(decided).getByTestId("lado-skill-proposal-task")).toHaveAttribute("data-task-id", "lado-task-5");
		expect(within(decided).getByTestId("lado-skill-proposal-task")).toHaveTextContent("Task: github:acme/demo#300");
		expect(screen.getByTestId("lado-skill-proposal-summary")).toHaveTextContent("1 proposal waits for you");
		expect(proposals.rejectLadoSkillProposal).not.toHaveBeenCalled();
	});

	it("rejects a proposal with the reason typed, and cancel leaves it waiting", async () => {
		const user = userEvent.setup();
		vi.mocked(proposals.rejectLadoSkillProposal).mockResolvedValue({ ...fix, state: "rejected", rejectReason: "Already covered" });
		renderCard();
		await waitFor(() => expect(screen.getAllByTestId("lado-skill-proposal")).toHaveLength(2));

		await user.click(within(proposalOf("sp-2")).getByRole("button", { name: "Reject" }));
		await user.click(within(proposalOf("sp-2")).getByRole("button", { name: "Cancel" }));
		expect(within(proposalOf("sp-2")).queryByTestId("lado-skill-proposal-reject-form")).not.toBeInTheDocument();
		expect(proposals.rejectLadoSkillProposal).not.toHaveBeenCalled();

		await user.click(within(proposalOf("sp-2")).getByRole("button", { name: "Reject" }));
		const form = within(proposalOf("sp-2")).getByTestId("lado-skill-proposal-reject-form");
		await user.type(within(form).getByLabelText("Reason (optional)"), "  Already covered ");
		vi.mocked(proposals.fetchLadoSkillProposals).mockResolvedValue(
			viewOf({ proposals: [create, { ...fix, state: "rejected", rejectReason: "Already covered" }] }),
		);
		await user.click(within(form).getByRole("button", { name: "Reject proposal" }));

		expect(proposals.rejectLadoSkillProposal).toHaveBeenCalledWith("demo", "sp-2", "Already covered");
		await waitFor(() => expect(screen.getAllByTestId("lado-skill-proposal")).toHaveLength(1));
		const decided = screen.getByTestId("lado-skill-proposal-decided");
		expect(decided).toHaveTextContent("Rejected");
		expect(within(decided).getByTestId("lado-skill-proposal-reject-reason")).toHaveTextContent("Already covered");
		expect(proposals.approveLadoSkillProposal).not.toHaveBeenCalled();
	});

	it("refuses a rejection reason over 500 characters", async () => {
		const user = userEvent.setup();
		renderCard();
		await waitFor(() => expect(screen.getAllByTestId("lado-skill-proposal")).toHaveLength(2));

		await user.click(within(proposalOf("sp-1")).getByRole("button", { name: "Reject" }));
		const form = within(proposalOf("sp-1")).getByTestId("lado-skill-proposal-reject-form");
		await user.click(within(form).getByLabelText("Reason (optional)"));
		await user.paste("x".repeat(501));

		expect(form).toHaveTextContent("Keep the reason within 500 characters.");
		expect(within(form).getByRole("button", { name: "Reject proposal" })).toBeDisabled();
	});

	it("shows an interrupted approval with its warning and task, and retries it", async () => {
		const user = userEvent.setup();
		const stopped: proposals.LadoSkillProposal = { ...create, state: "approved", filingState: "interrupted", taskId: "lado-task-6" };
		vi.mocked(proposals.fetchLadoSkillProposals).mockResolvedValue(viewOf({ proposals: [stopped] }));
		vi.mocked(proposals.approveLadoSkillProposal).mockResolvedValue({ ...stopped, filingState: "filed" });
		renderCard();

		const item = await screen.findByTestId("lado-skill-proposal");
		expect(item).toHaveAttribute("data-filing-state", "interrupted");
		expect(screen.getByTestId("lado-skill-proposal-summary")).toHaveTextContent("1 proposal waits for you");
		const warning = within(item).getByTestId("lado-skill-proposal-interrupted");
		expect(warning).toHaveClass("text-warning");
		expect(warning).toHaveTextContent("Before you retry, check the board and the repository for the issue");
		expect(within(warning).getByTestId("lado-skill-proposal-task")).toHaveAttribute("data-task-id", "lado-task-6");
		expect(within(item).queryByRole("button", { name: "Approve" })).not.toBeInTheDocument();
		expect(within(item).getByRole("button", { name: "Reject" })).toBeEnabled();

		await user.click(within(item).getByRole("button", { name: "Retry" }));

		expect(proposals.approveLadoSkillProposal).toHaveBeenCalledWith("demo", "sp-1", true);
	});

	it("words the daemon's refusal next to the proposal it refused", async () => {
		const user = userEvent.setup();
		vi.mocked(proposals.approveLadoSkillProposal).mockRejectedValue(
			new LadoApiError("skill proposal is stale", "LADO_SKILL_PROPOSAL_STALE"),
		);
		renderCard();
		await waitFor(() => expect(screen.getAllByTestId("lado-skill-proposal")).toHaveLength(2));

		await user.click(within(proposalOf("sp-2")).getByRole("button", { name: "Approve" }));

		expect(await within(proposalOf("sp-2")).findByTestId("lado-skill-proposal-error")).toHaveTextContent(
			"The reports behind this proposal changed, so it was closed.",
		);
		expect(within(proposalOf("sp-1")).queryByTestId("lado-skill-proposal-error")).not.toBeInTheDocument();
	});

	it("lists decided proposals with their plan state", async () => {
		vi.mocked(proposals.fetchLadoSkillProposals).mockResolvedValue(
			viewOf({
				proposals: [
					{ ...create, state: "approved", filingState: "filed", taskId: "lado-task-5", planRequestedAt: "2026-12-21T10:00:00Z" },
					{ ...fix, state: "approved", filingState: "filed", taskId: "lado-task-7", planAttempts: 2, planError: "planner is busy" },
					{ ...fix, id: "sp-3", state: "stale" },
				],
			}),
		);
		renderCard();

		await waitFor(() => expect(screen.getAllByTestId("lado-skill-proposal-decided")).toHaveLength(3));
		expect(screen.queryByTestId("lado-skill-proposal")).not.toBeInTheDocument();
		expect(screen.getByTestId("lado-skill-proposal-summary")).toHaveTextContent("No proposals waiting");
		const [requested, failed, stale] = screen.getAllByTestId("lado-skill-proposal-decided");
		expect(within(requested).getByTestId("lado-skill-proposal-plan")).toHaveTextContent("Plan requested");
		expect(within(requested).getByTestId("lado-skill-proposal-task")).toHaveTextContent("Task: lado-task-5");
		expect(within(failed).getByTestId("lado-skill-proposal-plan-error")).toHaveTextContent(
			"The plan request failed 2 times: planner is busy",
		);
		expect(stale).toHaveTextContent("Closed: the reports changed");
		expect(within(stale).queryByTestId("lado-skill-proposal-task")).not.toBeInTheDocument();
		expect(within(stale).queryByTestId("lado-skill-proposal-plan")).not.toBeInTheDocument();
	});

	it("checks by hand and shows the latest run, its reason and counts", async () => {
		const user = userEvent.setup();
		vi.mocked(proposals.fetchLadoSkillProposals).mockResolvedValue(
			viewOf({
				proposals: [],
				runs: [
					{
						id: "run-2",
						projectId: "demo",
						trigger: "schedule",
						state: "nothing_to_do",
						reason: "below_threshold",
						truncated: true,
						groups: 3,
						calls: 0,
						proposed: 0,
						startedAt: "2026-12-21T09:00:00Z",
						finishedAt: "2026-12-21T09:00:05Z",
					},
				],
			}),
		);
		vi.mocked(proposals.requestLadoSkillProposalRun).mockResolvedValue({
			id: "run-3",
			projectId: "demo",
			trigger: "manual",
			state: "running",
			truncated: false,
			groups: 0,
			calls: 0,
			proposed: 0,
			startedAt: "2026-12-21T11:00:00Z",
		});
		renderCard();

		const last = await screen.findByTestId("lado-skill-proposal-last-run");
		expect(last).toHaveTextContent("Last check:");
		expect(last).toHaveTextContent("Scheduled · Nothing to propose — No feature has enough signals yet");
		expect(screen.getByTestId("lado-skill-proposal-run-counts")).toHaveTextContent("Groups: 3 · agent calls: 0 · proposals: 0");
		expect(screen.getByTestId("lado-skill-proposal-run-truncated")).toHaveTextContent("only the newest 500 were read");
		expect(proposals.requestLadoSkillProposalRun).not.toHaveBeenCalled();

		await user.click(screen.getByRole("button", { name: "Check now" }));

		expect(proposals.requestLadoSkillProposalRun).toHaveBeenCalledWith("demo");
	});

	it("disables the check by hand while a run is running, and words the daily limit", async () => {
		const user = userEvent.setup();
		vi.mocked(proposals.requestLadoSkillProposalRun).mockRejectedValue(
			new LadoApiError("daily limit", "LADO_SKILL_PROPOSAL_DAILY_LIMIT"),
		);
		renderCard();
		await user.click(await screen.findByRole("button", { name: "Check now" }));

		expect(await screen.findByTestId("lado-skill-proposal-run-error")).toHaveTextContent(
			"Today's checks are used up. Try again later, or raise Checks per day.",
		);

		cleanup();
		vi.mocked(proposals.fetchLadoSkillProposals).mockResolvedValue(
			viewOf({
				runs: [
					{
						id: "run-4",
						projectId: "demo",
						trigger: "manual",
						state: "running",
						truncated: false,
						groups: 0,
						calls: 0,
						proposed: 0,
						startedAt: "2026-12-21T11:00:00Z",
					},
				],
			}),
		);
		renderCard();
		const button = await screen.findByTestId("lado-skill-proposal-run-now");
		expect(button).toBeDisabled();
		expect(button).toHaveTextContent("Checking…");
		expect(screen.queryByTestId("lado-skill-proposal-run-counts")).not.toBeInTheDocument();
	});

	it("checks each limit's range and saves the settings only on Save", async () => {
		const user = userEvent.setup();
		vi.mocked(proposals.updateLadoSkillProposalSettings).mockImplementation(async (_projectId, next) => {
			const saved = { ...settings, ...next, updatedAt: "2026-12-21T12:00:00Z" };
			vi.mocked(proposals.fetchLadoSkillProposals).mockResolvedValue(viewOf({ settings: saved }));
			return saved;
		});
		renderCard();
		const minTasks = await screen.findByRole("textbox", { name: "Merged tasks per folder" });
		const save = screen.getByTestId("lado-skill-proposal-settings-save");

		await user.clear(minTasks);
		await user.type(minTasks, "2");
		expect(screen.getByTestId("lado-skill-proposal-range-minTasks")).toHaveTextContent("Enter a whole number from 3 to 20.");
		expect(minTasks).toHaveAttribute("aria-invalid", "true");
		expect(save).toBeDisabled();

		await user.clear(minTasks);
		await user.type(minTasks, "6");
		await user.click(screen.getByRole("switch", { name: "Scheduled checks" }));
		expect(screen.queryByTestId("lado-skill-proposal-range-minTasks")).not.toBeInTheDocument();
		expect(screen.getByText("Unsaved changes")).toBeInTheDocument();
		expect(proposals.updateLadoSkillProposalSettings).not.toHaveBeenCalled();

		await user.click(save);

		expect(proposals.updateLadoSkillProposalSettings).toHaveBeenCalledWith("demo", {
			enabled: true,
			windowDays: 90,
			minTasks: 6,
			minReports: 3,
			minNotes: 3,
			maxProposals: 2,
			intervalHours: 24,
			maxRunsPerDay: 2,
			maxInputKiB: 64,
		});
		await waitFor(() => expect(screen.queryByText("Unsaved changes")).not.toBeInTheDocument());
		expect(screen.getByRole("switch", { name: "Scheduled checks" })).toBeChecked();
		expect(minTasks).toHaveValue("6");
	});

	it("words the daemon's refusal of the settings", async () => {
		const user = userEvent.setup();
		vi.mocked(proposals.updateLadoSkillProposalSettings).mockRejectedValue(
			new LadoApiError("bad settings", "LADO_SKILL_PROPOSAL_SETTINGS_INVALID"),
		);
		renderCard();
		await user.click(await screen.findByRole("switch", { name: "Scheduled checks" }));
		await user.click(screen.getByTestId("lado-skill-proposal-settings-save"));

		expect(await screen.findByRole("alert")).toHaveTextContent("A skill proposal setting is outside its range.");
	});

	it("says a project LADO cannot propose skills for has no settings or check", async () => {
		vi.mocked(proposals.fetchLadoSkillProposals).mockResolvedValue(viewOf({ supported: false, proposals: [] }));
		renderCard();

		expect(await screen.findByTestId("lado-skill-proposal-unsupported")).toHaveTextContent(
			"Skill proposals are not available for this project",
		);
		expect(screen.queryByTestId("lado-skill-proposal-summary")).not.toBeInTheDocument();
		expect(screen.queryByRole("switch")).not.toBeInTheDocument();
		expect(screen.queryByRole("button")).not.toBeInTheDocument();
	});

	it("says it could not load the proposals", async () => {
		vi.mocked(proposals.fetchLadoSkillProposals).mockRejectedValue(new LadoApiError("failed", "LADO_SKILL_PROPOSAL_FAILED"));
		renderCard();

		expect(await screen.findByRole("alert")).toHaveTextContent(
			"Could not load skill proposals: LADO could not run or save the skill proposal.",
		);
	});

	// LADO fork (#239): a project with several repositories.
	it("groups the waiting proposals by the repository their issue goes to and names the others a feature spans", async () => {
		vi.mocked(proposals.fetchLadoSkillProposals).mockResolvedValue(
			viewOf({
				proposals: [
					{ ...fix, repo: "front" },
					{ ...create, repo: "back", otherRepos: ["front"] },
					{ ...fix, id: "sp-3", skill: "release", repo: "back", state: "approved", filingState: "filed", taskId: "lado-task-5" },
				],
			}),
		);
		renderCard();

		await waitFor(() => expect(screen.getAllByTestId("lado-skill-proposal-repo")).toHaveLength(2));
		const groups = screen.getAllByTestId("lado-skill-proposal-repo");
		expect(groups.map((row) => row.getAttribute("data-repo"))).toEqual(["back", "front"]);
		expect(groups[0]).toHaveTextContent("back");
		// Each group's proposals follow it, before the next group.
		expect(groups[0].compareDocumentPosition(proposalOf("sp-1"))).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
		expect(proposalOf("sp-1").compareDocumentPosition(groups[1])).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
		expect(groups[1].compareDocumentPosition(proposalOf("sp-2"))).toBe(Node.DOCUMENT_POSITION_FOLLOWING);

		const created = proposalOf("sp-1");
		expect(within(created).getByTestId("lado-skill-proposal-repo-name")).toHaveTextContent("back");
		expect(within(created).getByTestId("lado-skill-proposal-other-repos")).toHaveTextContent("Also spans front");
		expect(within(proposalOf("sp-2")).queryByTestId("lado-skill-proposal-other-repos")).not.toBeInTheDocument();

		// A decided proposal names its skill with the repository.
		expect(within(screen.getByTestId("lado-skill-proposal-decided")).getByTestId("lado-skill-proposal-decided-skill")).toHaveTextContent("back/release");
	});

	it("shows no repository groups for a single-repository project", async () => {
		renderCard();

		await waitFor(() => expect(screen.getAllByTestId("lado-skill-proposal")).toHaveLength(2));
		expect(screen.queryByTestId("lado-skill-proposal-repo")).not.toBeInTheDocument();
		expect(screen.queryByTestId("lado-skill-proposal-repo-name")).not.toBeInTheDocument();
	});
});
