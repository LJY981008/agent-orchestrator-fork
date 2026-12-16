import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { LadoApiError } from "../../lib/lado";
import * as metricsLib from "../../lib/lado-metrics";
import type { LadoReviewMetrics, LadoReviewMetricsVerifyKind } from "../../lib/lado-metrics";
import { LadoReviewMetricsCard } from "./LadoReviewMetricsCard";

vi.mock("../../lib/lado-metrics", async (original) => ({
	...(await original<typeof import("../../lib/lado-metrics")>()),
	fetchLadoReviewMetrics: vi.fn(),
}));

const span = (count: number, medianMs: number) => ({ count, medianMs });

function verifyRow(kind: LadoReviewMetricsVerifyKind["kind"], fields: Partial<LadoReviewMetricsVerifyKind> = {}): LadoReviewMetricsVerifyKind {
	return { kind, blocked: 0, fixed: 0, sameHead: 0, resolvedOffCode: 0, overridden: 0, abandoned: 0, open: 0, ...fields };
}

/** A project's metrics over 90 days with something in every group. */
function sampleMetrics(fields: Partial<LadoReviewMetrics> = {}): LadoReviewMetrics {
	return {
		projectId: "demo",
		days: 90,
		since: "2026-09-17T00:00:00Z",
		computedAt: "2026-12-16T03:00:00Z",
		truncated: false,
		sameHeadSince: "2026-12-10T02:00:00Z",
		merged: {
			total: 7,
			reverted: 1,
			followedByFix: 1,
			clean: 4,
			unknown: 1,
			bases: [{ ref: "origin/main", tipSha: "a".repeat(40), tipAt: "2026-12-16T02:30:00Z" }],
			items: [
				{
					taskId: "task-1",
					issueRef: "github:o/r#116",
					prUrl: "https://github.com/o/r/pull/118",
					prNumber: 118,
					mergedAt: "2026-12-01T00:00:00Z",
					kind: "revert",
					commitSha: "0123456789abcdef0123456789abcdef01234567",
					subject: 'Revert "feat(x): y (#116)" (#120)',
				},
				{
					taskId: "task-2",
					prUrl: "https://github.com/o/r/pull/121",
					prNumber: 121,
					mergedAt: "2026-12-02T00:00:00Z",
					kind: "fix",
					commitSha: "fedcba9876543210fedcba9876543210fedcba98",
					subject: "fix(x): close the leak (#121)",
				},
				{
					taskId: "task-3",
					prUrl: "https://github.com/o/r/pull/122",
					prNumber: 122,
					mergedAt: "2026-12-03T00:00:00Z",
					kind: "unknown",
					reason: "no_merge_commit",
				},
			],
		},
		beforeIntegration: { executions: 12, approved: 9, merged: 7, rejected: 2, replanned: 1, relayed: 3 },
		review: {
			changesRequested: 4,
			followedByPush: 3,
			approvedAfter: 2,
			comments: { p0: 1, p1: 5, p2: 8, untagged: 2, approximate: false },
		},
		verify: [
			verifyRow("required_checks", { blocked: 3, fixed: 1, sameHead: 1, open: 1 }),
			verifyRow("commands"),
			verifyRow("commit_messages", { blocked: 2, resolvedOffCode: 2 }),
			verifyRow("paths"),
			verifyRow("base_branch", { blocked: 1, overridden: 1 }),
			verifyRow("protection"),
			verifyRow("review", { blocked: 1, abandoned: 1 }),
			verifyRow("evidence"),
			verifyRow("db_changes"),
		],
		parallel: {
			partRuns: 3,
			completeRuns: 2,
			medianWallMs: 60 * 60_000,
			medianWorkMs: 90 * 60_000,
			medianMultiplier: 1.5,
			medianPartsShare: 0.5,
			medianOverallMultiplier: 1.25,
			byPhases: [
				{ phases: "1", runs: 0, medianParts: 0, medianWallMs: 0, medianMultiplier: 0 },
				{ phases: "2", runs: 2, medianParts: 3, medianWallMs: 60 * 60_000, medianMultiplier: 1.5 },
				{ phases: "3", runs: 0, medianParts: 0, medianWallMs: 0, medianMultiplier: 0 },
				{ phases: "4+", runs: 0, medianParts: 0, medianWallMs: 0, medianMultiplier: 0 },
			],
			serial: {
				integrationToPr: span(2, 5 * 60_000),
				prToVerified: span(2, 20 * 60_000),
				verifiedToApproval: span(0, 0),
			},
			perPart: { spawnToFirstSignal: span(6, 30_000), doneToMerged: span(6, 4 * 60_000) },
			overlap: { approvalsRevoked: 1, siblingsRevoked: 2, baseOverlapBlocks: 1, waitingTasksNow: 0, waitingPartsNow: 1 },
			concurrency: { avgWorkers: 1.25, peakWorkers: 2, workers: 9, unknownEnd: 0 },
		},
		...fields,
	};
}

const fetchMetrics = () => vi.mocked(metricsLib.fetchLadoReviewMetrics);

function renderCard() {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
	return render(
		<QueryClientProvider client={client}>
			<LadoReviewMetricsCard projectId="demo" />
		</QueryClientProvider>,
	);
}

const card = () => screen.getByTestId("lado-review-metrics-card");
const figure = (testId: string) => screen.getByTestId(testId).textContent;

// LADO fork: the review and verification metrics card (issue #126).
describe("LadoReviewMetricsCard", () => {
	beforeEach(() => {
		vi.resetAllMocks();
		fetchMetrics().mockResolvedValue(sampleMetrics());
	});

	afterEach(cleanup);

	it("shows the five groups over the default 90 days", async () => {
		renderCard();

		expect(await screen.findByTestId("lado-review-metrics-merged")).toBeInTheDocument();
		expect(fetchMetrics()).toHaveBeenCalledWith("demo", 90, expect.anything());
		for (const group of ["merged", "before", "review", "verify", "parallel"]) {
			expect(screen.getByTestId(`lado-review-metrics-${group}`)).toBeInTheDocument();
		}
		expect(screen.getByRole("button", { name: "Period" })).toHaveTextContent("Last 90 days");
		expect(screen.getByTestId("lado-review-metrics-period-note")).toHaveTextContent(/^Since .+ · Computed .+$/);
		expect(screen.queryByTestId("lado-review-metrics-truncated")).not.toBeInTheDocument();
		expect(screen.queryByTestId("lado-review-metrics-empty")).not.toBeInTheDocument();
	});

	it("shows what happened after merge, the base read and the listed PRs", async () => {
		renderCard();
		await screen.findByTestId("lado-review-metrics-merged");

		expect(figure("lado-review-metrics-merged-total")).toBe("7");
		expect(figure("lado-review-metrics-merged-reverted")).toBe("1");
		expect(figure("lado-review-metrics-merged-fix")).toBe("1");
		expect(figure("lado-review-metrics-merged-clean")).toBe("4");
		expect(figure("lado-review-metrics-merged-unknown")).toBe("1");
		const base = screen.getByTestId("lado-review-metrics-base");
		expect(base).toHaveTextContent(/^origin\/main at .+/);
		expect(screen.getByTestId("lado-review-metrics-bases")).toHaveTextContent("Commits on the base after this time are not counted.");

		const items = screen.getAllByTestId("lado-review-metrics-merged-item");
		expect(items.map((item) => item.dataset.kind)).toEqual(["revert", "fix", "unknown"]);
		expect(items[0]).toHaveTextContent("#118");
		expect(items[0]).toHaveTextContent("Reverted");
		expect(items[0]).toHaveTextContent("0123456");
		expect(items[0]).toHaveTextContent('Revert "feat(x): y (#116)" (#120)');
		expect(items[1]).toHaveTextContent("Fix followed");
		expect(items[2]).toHaveTextContent("Could not check");
		expect(items[2]).toHaveTextContent("No merge commit");
	});

	it("says when no PR merged and names a base's repository", async () => {
		const base = sampleMetrics();
		fetchMetrics().mockResolvedValue(
			sampleMetrics({
				merged: {
					...base.merged,
					total: 0,
					reverted: 0,
					followedByFix: 0,
					clean: 0,
					unknown: 0,
					items: [],
					bases: [{ repo: "back", ref: "origin/main", tipSha: "b".repeat(40), tipAt: "2026-12-16T02:30:00Z" }],
				},
			}),
		);
		renderCard();
		const merged = await screen.findByTestId("lado-review-metrics-merged");

		expect(merged).toHaveTextContent("No PRs merged in this period.");
		expect(screen.getByTestId("lado-review-metrics-base")).toHaveTextContent(/^back: origin\/main at /);
		expect(screen.queryByTestId("lado-review-metrics-merged-items")).not.toBeInTheDocument();
	});

	it("shows the developer's work before the integration approval", async () => {
		renderCard();
		const before = await screen.findByTestId("lado-review-metrics-before");

		expect(within(before).getByText("Fixed by developer instructions")).toBeInTheDocument();
		expect(figure("lado-review-metrics-before-executions")).toBe("12");
		expect(figure("lado-review-metrics-before-approved")).toBe("9");
		expect(figure("lado-review-metrics-before-merged")).toBe("7");
		expect(figure("lado-review-metrics-before-rejected")).toBe("2");
		expect(figure("lado-review-metrics-before-replanned")).toBe("1");
		expect(figure("lado-review-metrics-before-relayed")).toBe("3");
	});

	it("shows the review's push rate and its comments by priority", async () => {
		renderCard();
		const review = await screen.findByTestId("lado-review-metrics-review");

		expect(figure("lado-review-metrics-review-requested")).toBe("4");
		expect(figure("lado-review-metrics-review-pushed")).toBe("3");
		expect(figure("lado-review-metrics-review-rate")).toBe("75%");
		expect(figure("lado-review-metrics-review-approved")).toBe("2");
		expect(screen.getByTestId("lado-review-metrics-push-note")).toHaveTextContent("first saw the new head");
		for (const [label, testId, value] of [
			["P0", "p0", "1"],
			["P1", "p1", "5"],
			["P2", "p2", "8"],
			["Untagged", "untagged", "2"],
		]) {
			expect(within(review).getByText(label)).toBeInTheDocument();
			expect(figure(`lado-review-metrics-comments-${testId}`)).toBe(value);
		}
		expect(screen.queryByTestId("lado-review-metrics-approximate")).not.toBeInTheDocument();
	});

	it("says the GitLab comment count is approximate, and a dash for a rate of no reviews", async () => {
		const base = sampleMetrics();
		fetchMetrics().mockResolvedValue(
			sampleMetrics({
				review: { changesRequested: 0, followedByPush: 0, approvedAfter: 0, comments: { ...base.review.comments, approximate: true } },
			}),
		);
		renderCard();

		expect(await screen.findByTestId("lado-review-metrics-approximate")).toHaveTextContent("including threads people opened");
		expect(figure("lado-review-metrics-review-rate")).toBe("—");
	});

	it("lists the verification items that blocked with how their blocks ended", async () => {
		renderCard();
		const verify = await screen.findByTestId("lado-review-metrics-verify");

		const table = within(verify).getByTestId("lado-review-metrics-verify-table");
		const headers = within(table).getAllByRole("columnheader").map((cell) => cell.textContent);
		expect(headers).toEqual(["Item", "Blocked", "Fixed", "Same head false positive", "Resolved outside code", "Merged anyway", "Abandoned", "Open"]);
		const rows = within(table).getAllByTestId("lado-review-metrics-verify-row");
		expect(rows.map((row) => row.dataset.kind)).toEqual(["required_checks", "commit_messages", "base_branch", "review"]);
		const cell = (row: HTMLElement, column: string) => row.querySelector(`[data-column="${column}"]`)?.textContent;
		expect(rows[0]).toHaveTextContent("Required checks");
		expect(cell(rows[0], "blocked")).toBe("3");
		expect(cell(rows[0], "sameHead")).toBe("1");
		expect(rows[1]).toHaveTextContent("Commit messages");
		expect(cell(rows[1], "resolvedOffCode")).toBe("2");
		expect(cell(rows[1], "sameHead")).toBe("0");
		expect(cell(rows[2], "overridden")).toBe("1");
		expect(cell(rows[3], "abandoned")).toBe("1");
		expect(screen.getByTestId("lado-review-metrics-same-head-since")).toHaveTextContent(/^Same-head results are recorded since .+\.$/);
	});

	it("says when no same-head result is recorded yet and nothing blocked", async () => {
		fetchMetrics().mockResolvedValue(
			sampleMetrics({ sameHeadSince: null, verify: sampleMetrics().verify.map((row) => verifyRow(row.kind)) }),
		);
		renderCard();

		expect(await screen.findByTestId("lado-review-metrics-same-head-since")).toHaveTextContent("No same-head results recorded yet.");
		expect(screen.getByTestId("lado-review-metrics-verify-none")).toHaveTextContent("No verification blocks in this period.");
		expect(screen.queryByTestId("lado-review-metrics-verify-table")).not.toBeInTheDocument();
	});

	it("reads another period", async () => {
		const user = userEvent.setup();
		renderCard();
		await screen.findByTestId("lado-review-metrics-merged");

		await user.click(screen.getByRole("button", { name: "Period" }));
		expect((await screen.findAllByRole("menuitem")).map((item) => item.textContent)).toEqual([
			"Last 30 days",
			"Last 90 days",
			"Last 365 days",
		]);
		fetchMetrics().mockResolvedValue(sampleMetrics({ days: 30, beforeIntegration: { ...sampleMetrics().beforeIntegration, executions: 4 } }));
		await user.click(screen.getByRole("menuitem", { name: "Last 30 days" }));

		await waitFor(() => expect(figure("lado-review-metrics-before-executions")).toBe("4"));
		expect(fetchMetrics()).toHaveBeenLastCalledWith("demo", 30, expect.anything());
		expect(screen.getByRole("button", { name: "Period" })).toHaveTextContent("Last 30 days");
	});

	it("says when the period has no executions", async () => {
		const base = sampleMetrics();
		fetchMetrics().mockResolvedValue(
			sampleMetrics({
				beforeIntegration: { executions: 0, approved: 0, merged: 0, rejected: 0, replanned: 0, relayed: 0 },
				parallel: { ...base.parallel, partRuns: 0, completeRuns: 0 },
			}),
		);
		renderCard();

		expect(await screen.findByTestId("lado-review-metrics-empty")).toHaveTextContent("No LADO executions started in this period.");
		expect(screen.queryByTestId("lado-review-metrics-merged")).not.toBeInTheDocument();
		expect(screen.queryByTestId("lado-review-metrics-parallel")).not.toBeInTheDocument();
	});

	it("says when only the newest runs were read", async () => {
		fetchMetrics().mockResolvedValue(sampleMetrics({ truncated: true }));
		renderCard();

		expect(await screen.findByTestId("lado-review-metrics-truncated")).toHaveTextContent("only the newest are counted");
	});

	it("shows loading, then the daemon's error", async () => {
		let reject: (error: unknown) => void = () => undefined;
		fetchMetrics().mockReturnValue(new Promise((_resolve, fail) => { reject = fail; }));
		renderCard();

		expect(within(card()).getByRole("status")).toHaveTextContent("Loading");
		reject(new LadoApiError("Unknown project", "PROJECT_NOT_FOUND"));

		expect(await within(card()).findByRole("alert")).toBeInTheDocument();
		expect(screen.queryByTestId("lado-review-metrics-merged")).not.toBeInTheDocument();
		expect(within(card()).queryByRole("status")).not.toBeInTheDocument();
	});
});
