import { cleanup, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import type { LadoReviewMetricsParallel } from "../../lib/lado-metrics";
import { LadoParallelEfficiencySection } from "./LadoParallelEfficiencySection";

const span = (count: number, medianMs: number) => ({ count, medianMs });

/** Two two-phase runs of three parts: 90 minutes of work in 60 minutes of wall time. */
function parallel(fields: Partial<LadoReviewMetricsParallel> = {}): LadoReviewMetricsParallel {
	return {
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
			{ phases: "4+", runs: 1, medianParts: 6, medianWallMs: 2 * 3_600_000 + 5 * 60_000, medianMultiplier: 2.4 },
		],
		serial: {
			integrationToPr: span(2, 5 * 60_000),
			prToVerified: span(2, 20 * 60_000),
			verifiedToApproval: span(0, 0),
		},
		perPart: { spawnToFirstSignal: span(6, 30_000), doneToMerged: span(6, 4 * 60_000) },
		overlap: { approvalsRevoked: 1, siblingsRevoked: 2, baseOverlapBlocks: 3, waitingTasksNow: 4, waitingPartsNow: 5 },
		concurrency: { avgWorkers: 1.25, peakWorkers: 2, workers: 3, unknownEnd: 0 },
		...fields,
	};
}

const text = (testId: string) => screen.getByTestId(testId).textContent;

// LADO fork: the parallel efficiency group of the review metrics card (issue #126).
describe("LadoParallelEfficiencySection", () => {
	afterEach(cleanup);

	it("shows the medians of the complete runs", () => {
		render(<LadoParallelEfficiencySection parallel={parallel()} />);

		expect(text("lado-review-metrics-parallel-part-runs")).toBe("3");
		expect(text("lado-review-metrics-parallel-complete-runs")).toBe("2");
		expect(text("lado-review-metrics-parallel-wall")).toBe("1 h 0 min");
		expect(text("lado-review-metrics-parallel-work")).toBe("1 h 30 min");
		expect(text("lado-review-metrics-parallel-multiplier")).toBe("1.5×");
		expect(text("lado-review-metrics-parallel-parts-share")).toBe("50%");
		expect(text("lado-review-metrics-parallel-overall")).toBe("1.25×");
		expect(screen.getByText("Medians over runs whose parts all merged.", { exact: false })).toBeInTheDocument();
		expect(screen.queryByTestId("lado-review-metrics-parallel-none")).not.toBeInTheDocument();
	});

	it("has one row per phase count, with a dash for a count without runs", () => {
		render(<LadoParallelEfficiencySection parallel={parallel()} />);

		const rows = within(screen.getByTestId("lado-review-metrics-phases")).getAllByTestId("lado-review-metrics-phase");
		expect(rows.map((row) => row.dataset.phases)).toEqual(["1", "2", "3", "4+"]);
		const cells = (row: HTMLElement) => within(row).getAllByRole("cell").map((cell) => cell.textContent);
		expect(cells(rows[0])).toEqual(["1", "0", "—", "—", "—"]);
		expect(cells(rows[1])).toEqual(["2", "2", "3", "1 h 0 min", "1.5×"]);
		expect(cells(rows[3])).toEqual(["4+", "1", "6", "2 h 5 min", "2.4×"]);
	});

	it("shows the serial spans and each part's fixed cost with their counts, a dash over none", () => {
		render(<LadoParallelEfficiencySection parallel={parallel()} />);

		const serial = within(screen.getByTestId("lado-review-metrics-serial")).getAllByTestId("lado-review-metrics-span");
		const cells = (row: HTMLElement) => within(row).getAllByRole("cell").map((cell) => cell.textContent);
		expect(serial.map((row) => row.dataset.span)).toEqual(["integrationToPr", "prToVerified", "verifiedToApproval"]);
		expect(cells(serial[0])).toEqual(["Integration start to PR", "5 min", "2"]);
		expect(cells(serial[2])[1]).toBe("—");
		expect(cells(serial[2])[2]).toBe("0");
		expect(screen.getByText("Integration executions only; estimated times are left out.", { exact: false })).toBeInTheDocument();

		const perPart = within(screen.getByTestId("lado-review-metrics-per-part")).getAllByTestId("lado-review-metrics-span");
		expect(perPart.map((row) => row.dataset.span)).toEqual(["spawnToFirstSignal", "doneToMerged"]);
		expect(cells(perPart[0])[1]).toBe("30 s");
		expect(cells(perPart[1])[1]).toBe("4 min");
	});

	it("shows the overlaps and says the waits are the current state only", () => {
		render(<LadoParallelEfficiencySection parallel={parallel()} />);

		expect(text("lado-review-metrics-overlap-revoked")).toBe("1");
		expect(text("lado-review-metrics-overlap-siblings")).toBe("2");
		expect(text("lado-review-metrics-overlap-blocks")).toBe("3");
		expect(text("lado-review-metrics-overlap-tasks")).toBe("4");
		expect(text("lado-review-metrics-overlap-parts")).toBe("5");
		expect(text("lado-review-metrics-overlap-note")).toBe("Overlap waits show the current state only.");
	});

	it("shows the workers at once without resolve workers, and the workers whose end is unknown", () => {
		const { rerender } = render(<LadoParallelEfficiencySection parallel={parallel()} />);

		expect(text("lado-review-metrics-concurrency-avg")).toBe("1.25");
		expect(text("lado-review-metrics-concurrency-peak")).toBe("2");
		expect(text("lado-review-metrics-concurrency-workers")).toBe("3");
		expect(screen.getByText("Resolve workers are not counted.", { exact: false })).toBeInTheDocument();
		expect(screen.queryByTestId("lado-review-metrics-unknown-end-note")).not.toBeInTheDocument();

		rerender(<LadoParallelEfficiencySection parallel={parallel({ concurrency: { avgWorkers: 1.25, peakWorkers: 2, workers: 3, unknownEnd: 1 } })} />);
		expect(text("lado-review-metrics-concurrency-unknown")).toBe("1");
		expect(screen.getByTestId("lado-review-metrics-unknown-end-note")).toBeInTheDocument();
	});

	it("shows dashes for medians over nothing", () => {
		const none = span(0, 0);
		render(
			<LadoParallelEfficiencySection
				parallel={parallel({
					partRuns: 0,
					completeRuns: 0,
					medianWallMs: 0,
					medianWorkMs: 0,
					medianMultiplier: 0,
					medianPartsShare: 0,
					medianOverallMultiplier: 0,
					byPhases: (["1", "2", "3", "4+"] as const).map((phases) => ({ phases, runs: 0, medianParts: 0, medianWallMs: 0, medianMultiplier: 0 })),
					serial: { integrationToPr: none, prToVerified: none, verifiedToApproval: none },
					perPart: { spawnToFirstSignal: none, doneToMerged: none },
					concurrency: { avgWorkers: 0, peakWorkers: 0, workers: 0, unknownEnd: 0 },
				})}
			/>,
		);

		expect(screen.getByTestId("lado-review-metrics-parallel-none")).toBeInTheDocument();
		for (const testId of ["wall", "work", "multiplier", "parts-share", "overall"]) {
			expect(text(`lado-review-metrics-parallel-${testId}`)).toBe("—");
		}
		expect(text("lado-review-metrics-concurrency-avg")).toBe("—");
		expect(text("lado-review-metrics-concurrency-peak")).toBe("—");
		expect(screen.getAllByTestId("lado-review-metrics-phase")).toHaveLength(4);
		for (const row of screen.getAllByTestId("lado-review-metrics-span")) {
			expect(within(row).getAllByRole("cell")[1].textContent).toBe("—");
		}
	});
});
