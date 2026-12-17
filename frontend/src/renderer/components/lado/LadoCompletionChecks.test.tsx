import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { appI18n } from "../../i18n";
import { apiClient } from "../../lib/api-client";
import { aoBridge } from "../../lib/bridge";
import * as lado from "../../lib/lado";
import * as completion from "../../lib/lado-completion";
import { LadoCompletionChecks } from "./LadoCompletionChecks";

vi.mock("../../lib/lado-completion", async (original) => ({
	...(await original<typeof import("../../lib/lado-completion")>()),
	fetchLadoCompletionSettings: vi.fn(),
	fetchLadoTaskCompletionChecks: vi.fn(),
}));

vi.mock("../../lib/lado", async (original) => ({
	...(await original<typeof import("../../lib/lado")>()),
	fetchLadoTaskUsage: vi.fn(),
}));

const DOLLAR = 1_000_000_000;
const SHA = "c".repeat(40);

function check(change: Partial<completion.LadoCompletionCheck> = {}): completion.LadoCompletionCheck {
	return {
		id: "chk-1",
		taskId: "lado-task-1",
		executionSessionId: "demo-7",
		reportId: "r-1",
		reportedAt: "2026-12-10T09:00:00Z",
		createdAt: "2026-12-10T09:00:05Z",
		mode: "observe",
		role: "single",
		state: "complete",
		result: "complete",
		attempts: 1,
		conditions: [{ id: "W1", kind: "commit", text: "Every change is committed" }],
		heads: [{ repo: "", sha: SHA }],
		dirty: [],
		missing: [],
		judgeSessions: ["demo-9"],
		judgeSessionId: "demo-9",
		judgeModel: "claude-sonnet-5-5",
		judgeEffort: "medium",
		judgeMs: 4 * 60_000,
		...change,
	};
}

function usage(sessions: lado.LadoSessionUsage[]): lado.LadoTaskUsage {
	const totals = { inputTokens: 0, cachedInputTokens: 0, outputTokens: 0, costNanos: 0, subagentInputTokens: 0, subagentOutputTokens: 0, subagentCostNanos: 0 };
	return {
		task: {
			taskId: "lado-task-1",
			title: "Add login",
			compactions: 0,
			elapsedMs: 0,
			endReason: "in_progress",
			endedAt: "2026-12-10T10:00:00Z",
			inProgress: true,
			incomplete: false,
			sessionsMissing: 0,
			totals,
		},
		sessions: sessions.map((session) => ({ ...session, totals: { ...totals, ...session.totals } })),
	};
}

function judgeUsage(sessionId: string, costNanos: number): lado.LadoSessionUsage {
	return {
		sessionId,
		role: "judge",
		attempt: 1,
		compactions: 0,
		contextUsed: 0,
		contextWindow: 0,
		incomplete: false,
		usageMissing: false,
		totals: { inputTokens: 0, cachedInputTokens: 0, outputTokens: 0, costNanos, subagentInputTokens: 0, subagentOutputTokens: 0, subagentCostNanos: 0 },
	};
}

function renderTab() {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	render(
		<QueryClientProvider client={client}>
			<LadoCompletionChecks taskId="lado-task-1" />
		</QueryClientProvider>,
	);
}

const rows = () => screen.findAllByTestId("lado-completion-check");

// LADO fork: the task view's Completion tab (issue #122).
describe("LadoCompletionChecks", () => {
	beforeEach(async () => {
		vi.resetAllMocks();
		await appI18n.changeLanguage("en");
		vi.mocked(completion.fetchLadoCompletionSettings).mockResolvedValue({
			mode: "enforce",
			parts: false,
			maxChecks: 5,
			modeSince: "2026-12-01T00:00:00Z",
			observationDue: false,
		});
		vi.mocked(lado.fetchLadoTaskUsage).mockResolvedValue(usage([judgeUsage("demo-9", 0.4 * DOLLAR), judgeUsage("demo-12", 0.2 * DOLLAR), judgeUsage("demo-13", 0.3 * DOLLAR)]));
		vi.spyOn(aoBridge.lado.presence, "acceptCompletion").mockResolvedValue({ status: "cancelled" });
	});

	afterEach(cleanup);

	it("lists the checks newest first with their state, mode, heads, judge, time and cost", async () => {
		vi.mocked(completion.fetchLadoTaskCompletionChecks).mockResolvedValue([
			check(),
			check({
				id: "chk-2",
				mode: "enforce",
				role: "part",
				partId: "store",
				state: "incomplete",
				result: "incomplete",
				heads: [
					{ repo: "back", sha: "a".repeat(40) },
					{ repo: "front", sha: "b".repeat(40) },
				],
				dirty: ["src/a.ts", "src/b.ts"],
				missing: [
					{ id: "S2", reason: "The store migration is not there" },
					{ id: "T1", reason: "No evidence the tests ran" },
				],
				judgeSessions: ["demo-12", "demo-13"],
				judgeSessionId: "demo-13",
				attempts: 2,
				judgeMs: 90_000,
			}),
		]);
		renderTab();

		const [newest, oldest] = await rows();
		expect(screen.getByTestId("lado-completion-checks-note")).toHaveTextContent("Mode now: Enforce.");
		expect(newest.dataset.checkId).toBe("chk-2");
		expect(within(newest).getByTestId("lado-completion-check-state")).toHaveTextContent("Incomplete");
		expect(within(newest).getByTestId("lado-completion-check-mode")).toHaveTextContent("Enforce");
		expect(newest).toHaveTextContent("Part");
		expect(newest).toHaveTextContent("store");
		expect(within(newest).getByTestId("lado-completion-check-heads")).toHaveTextContent("back@aaaaaaa");
		expect(within(newest).getByTestId("lado-completion-check-heads")).toHaveTextContent("front@bbbbbbb");
		expect(within(newest).getByTestId("lado-completion-check-dirty")).toHaveTextContent("2 uncommitted paths at done");
		const missing = within(newest).getByTestId("lado-completion-check-missing");
		expect(missing).toHaveTextContent("S2 · The store migration is not there");
		expect(missing).toHaveTextContent("T1 · No evidence the tests ran");
		// Both judge attempts' sessions count toward its cost.
		await waitFor(() => expect(within(newest).getByTestId("lado-completion-check-judge")).toHaveTextContent("$0.50"));
		expect(within(newest).getByTestId("lado-completion-check-judge")).toHaveTextContent("claude-sonnet-5-5 · Medium · 1 min · $0.50 · 2 attempts");

		expect(within(oldest).getByTestId("lado-completion-check-state")).toHaveTextContent("Complete");
		expect(within(oldest).getByTestId("lado-completion-check-mode")).toHaveTextContent("Observe");
		expect(within(oldest).getByTestId("lado-completion-check-heads")).toHaveTextContent("ccccccc");
		await waitFor(() => expect(within(oldest).getByTestId("lado-completion-check-judge")).toHaveTextContent("4 min · $0.40"));
		// Observe checks never offer to accept.
		expect(within(oldest).queryByRole("button", { name: "Accept the work" })).not.toBeInTheDocument();
	});

	it("says when nothing was judged yet", async () => {
		vi.mocked(completion.fetchLadoTaskCompletionChecks).mockResolvedValue([]);
		renderTab();
		expect(await screen.findByText("No done report has been judged yet.")).toBeInTheDocument();
	});

	it("rates a verdict right or wrong and shows the rating it got back", async () => {
		const user = userEvent.setup();
		vi.mocked(completion.fetchLadoTaskCompletionChecks).mockResolvedValue([check({ state: "incomplete", result: "incomplete", missing: [{ id: "A1", reason: "missing" }] })]);
		const post = vi.spyOn(apiClient, "POST").mockResolvedValue({
			data: check({ state: "incomplete", result: "incomplete", rating: "agree", missing: [{ id: "A1", reason: "missing" }] }),
			error: undefined,
		} as never);
		renderTab();

		const [row] = await rows();
		const right = within(row).getByRole("button", { name: "Right" });
		expect(right).toHaveAttribute("aria-pressed", "false");
		await user.click(right);
		await waitFor(() =>
			expect(post).toHaveBeenCalledWith("/api/v1/lado/completion-checks/{checkId}/rating", {
				params: { path: { checkId: "chk-1" } },
				body: { rating: "agree" },
			}),
		);
		await waitFor(() => expect(within(row).getByRole("button", { name: "Right" })).toHaveAttribute("aria-pressed", "true"));
		expect(within(row).getByRole("button", { name: "Wrong" })).toHaveAttribute("aria-pressed", "false");
	});

	it("does not offer a rating before a verdict", async () => {
		vi.mocked(completion.fetchLadoTaskCompletionChecks).mockResolvedValue([check({ state: "judging", result: undefined, judgeMs: undefined })]);
		renderTab();
		const [row] = await rows();
		expect(within(row).getByTestId("lado-completion-check-state")).toHaveTextContent("Judging");
		expect(within(row).queryByRole("button", { name: "Right" })).not.toBeInTheDocument();
	});

	it("accepts an escalated enforce check through the desktop confirmation and names why it stopped", async () => {
		const user = userEvent.setup();
		const escalated = check({ id: "chk-3", mode: "enforce", state: "escalated", result: "incomplete", escalation: "same_reason", missing: [{ id: "S1", reason: "not done" }] });
		vi.mocked(completion.fetchLadoTaskCompletionChecks).mockResolvedValue([escalated]);
		const post = vi.spyOn(apiClient, "POST");
		renderTab();

		const [row] = await rows();
		expect(within(row).getByTestId("lado-completion-check-state")).toHaveTextContent("Stopped for you");
		expect(within(row).getByTestId("lado-completion-check-escalation")).toHaveTextContent("The same conditions were missing three times in a row.");

		// Cancelled in the desktop app: nothing is sent.
		await user.click(within(row).getByRole("button", { name: "Accept the work" }));
		await waitFor(() => expect(aoBridge.lado.presence.acceptCompletion).toHaveBeenCalledWith({ taskId: "lado-task-1", checkId: "chk-3" }));
		expect(post).not.toHaveBeenCalled();

		// Accepted: the checks read again.
		vi.mocked(aoBridge.lado.presence.acceptCompletion).mockResolvedValue({
			status: "accepted",
			check: { id: "chk-3", taskId: "lado-task-1", mode: "enforce", state: "accepted", role: "single", missing: [] },
		});
		vi.mocked(completion.fetchLadoTaskCompletionChecks).mockResolvedValue([{ ...escalated, state: "accepted" }]);
		await user.click(within(row).getByRole("button", { name: "Accept the work" }));
		await waitFor(async () => expect(within((await rows())[0]).getByTestId("lado-completion-check-state")).toHaveTextContent("Accepted"));
		expect(screen.queryByRole("button", { name: "Accept the work" })).not.toBeInTheDocument();
	});

	it("shows a refused acceptance under its check", async () => {
		const user = userEvent.setup();
		vi.mocked(completion.fetchLadoTaskCompletionChecks).mockResolvedValue([check({ mode: "enforce", state: "incomplete", result: "incomplete", missing: [{ id: "S1", reason: "x" }] })]);
		vi.mocked(aoBridge.lado.presence.acceptCompletion).mockResolvedValue({
			status: "error",
			code: "LADO_COMPLETION_ACCEPT_REFUSED",
			message: "Only an enforce check that is incomplete or stopped for you can be accepted.",
		});
		renderTab();
		const [row] = await rows();
		await user.click(within(row).getByRole("button", { name: "Accept the work" }));
		expect(await within(row).findByRole("alert")).toBeInTheDocument();
	});
});
