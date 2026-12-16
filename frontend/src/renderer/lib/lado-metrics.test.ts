import type { TFunction } from "i18next";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { appI18n } from "../i18n";
import enMessages from "../i18n/en.json";
import { apiClient } from "./api-client";
import {
	fetchLadoReviewMetrics,
	LADO_METRICS_NONE,
	LADO_REVIEW_METRICS_DEFAULT_DAYS,
	LADO_REVIEW_METRICS_PERIODS,
	ladoMetricsCountText,
	ladoMetricsDurationText,
	ladoMetricsMergedKindKeys,
	ladoMetricsMultiplierText,
	ladoMetricsRateText,
	ladoMetricsShareText,
	ladoMetricsSpanText,
	ladoMetricsUnknownReasonKeys,
	ladoMetricsVerifyKindKeys,
	ladoReviewMetricsQueryKey,
	type LadoReviewMetrics,
} from "./lado-metrics";

const t = appI18n.t.bind(appI18n) as unknown as TFunction;

beforeEach(() => {
	vi.restoreAllMocks();
});

describe("review metrics calls", () => {
	it("keys the query by project and period under the LADO root", () => {
		expect(ladoReviewMetricsQueryKey("demo", 30)).toEqual(["lado", "review-metrics", "demo", 30]);
		expect(ladoReviewMetricsQueryKey("demo", 30)).not.toEqual(ladoReviewMetricsQueryKey("demo", 90));
		expect(LADO_REVIEW_METRICS_PERIODS).toContain(LADO_REVIEW_METRICS_DEFAULT_DAYS);
	});

	it("sends the project and the days", async () => {
		const metrics = { projectId: "demo", days: 30 } as LadoReviewMetrics;
		const get = vi.spyOn(apiClient, "GET").mockResolvedValue({ data: metrics, error: undefined } as never);
		const signal = new AbortController().signal;

		expect(await fetchLadoReviewMetrics("demo", 30, signal)).toBe(metrics);
		expect(get).toHaveBeenCalledWith("/api/v1/lado/projects/{projectId}/review-metrics", {
			params: { path: { projectId: "demo" }, query: { days: 30 } },
			signal,
		});
	});

	it("throws the daemon's code from the error envelope", async () => {
		const error = { code: "PROJECT_NOT_FOUND", message: "Unknown project" };
		vi.spyOn(apiClient, "GET").mockResolvedValue({ data: undefined, error } as never);
		await expect(fetchLadoReviewMetrics("gone", 90)).rejects.toMatchObject({
			name: "LadoApiError",
			code: "PROJECT_NOT_FOUND",
			message: "Unknown project",
		});
	});
});

describe("review metrics text", () => {
	it("writes a duration in its two largest units, and a dash over nothing", () => {
		expect(ladoMetricsDurationText(t, 45_000)).toBe("45 s");
		expect(ladoMetricsDurationText(t, 12 * 60_000 + 59_000)).toBe("12 min");
		expect(ladoMetricsDurationText(t, 3 * 3_600_000 + 5 * 60_000)).toBe("3 h 5 min");
		expect(ladoMetricsDurationText(t, 2 * 86_400_000 + 4 * 3_600_000)).toBe("2 d 4 h");
		expect(ladoMetricsDurationText(t, -1)).toBe("0 s");
		expect(ladoMetricsDurationText(t, 0, 0)).toBe(LADO_METRICS_NONE);
		expect(ladoMetricsDurationText(t, 60_000, 3)).toBe("1 min");
		expect(ladoMetricsSpanText(t, { count: 0, medianMs: 0 })).toBe("—");
		expect(ladoMetricsSpanText(t, { count: 4, medianMs: 90 * 60_000 })).toBe("1 h 30 min");
	});

	it("writes multipliers with at most two decimals", () => {
		expect(ladoMetricsMultiplierText(1.5, "en")).toBe("1.5×");
		expect(ladoMetricsMultiplierText(1.25, "en")).toBe("1.25×");
		expect(ladoMetricsMultiplierText(2, "en")).toBe("2×");
		expect(ladoMetricsMultiplierText(1.25, "de")).toBe("1,25×");
		expect(ladoMetricsMultiplierText(0, "en", 0)).toBe("—");
	});

	it("writes shares and rates as whole percents, and a dash over nothing", () => {
		expect(ladoMetricsShareText(0.5, "en")).toBe("50%");
		expect(ladoMetricsShareText(0.666, "en")).toBe("67%");
		expect(ladoMetricsShareText(0, "en", 0)).toBe("—");
		expect(ladoMetricsRateText(3, 4, "en")).toBe("75%");
		expect(ladoMetricsRateText(0, 0, "en")).toBe("—");
		expect(ladoMetricsCountText(2000, "en")).toBe("2,000");
	});

	it("names every verification item, result and reason with a key the catalog has", () => {
		const keys = [
			...Object.values(ladoMetricsVerifyKindKeys),
			...Object.values(ladoMetricsMergedKindKeys),
			...Object.values(ladoMetricsUnknownReasonKeys),
		];
		for (const key of keys) expect(enMessages).toHaveProperty([key]);
		expect(t(ladoMetricsVerifyKindKeys.db_changes)).toBe("Database changes");
		expect(t(ladoMetricsUnknownReasonKeys.no_merge_commit)).toBe("No merge commit");
	});
});
