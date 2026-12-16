// LADO fork: a project's review and verification metrics (issue #126,
// docs/LJY-PRD/TDD.md §5.13). The daemon computes them at read time from the
// records LADO keeps; this file reads them and says how their numbers read.
// Durations come in whole milliseconds, multipliers and shares as numbers
// rounded to two decimals, and a median over nothing comes as 0, so the
// helpers take the count it is over and show a dash for none.
import type { TFunction } from "i18next";
import type { components } from "../../api/schema";
import { apiClient } from "./api-client";
import { ladoError } from "./lado";

export type LadoReviewMetrics = components["schemas"]["LadoReviewMetricsResponse"];
export type LadoReviewMetricsMerged = components["schemas"]["LadoReviewMetricsMergedResponse"];
export type LadoReviewMetricsMergedItem = components["schemas"]["LadoReviewMetricsMergedItemResponse"];
export type LadoReviewMetricsBase = components["schemas"]["LadoReviewMetricsBaseResponse"];
export type LadoReviewMetricsBeforeIntegration = components["schemas"]["LadoReviewMetricsBeforeIntegrationBody"];
export type LadoReviewMetricsReview = components["schemas"]["LadoReviewMetricsReviewResponse"];
export type LadoReviewMetricsComments = components["schemas"]["LadoReviewMetricsCommentsResponse"];
export type LadoReviewMetricsVerifyKind = components["schemas"]["LadoReviewMetricsVerifyKindResponse"];
export type LadoReviewMetricsParallel = components["schemas"]["LadoReviewMetricsParallelResponse"];
export type LadoReviewMetricsPhaseBucket = components["schemas"]["LadoReviewMetricsPhaseBucketResponse"];
export type LadoReviewMetricsSpan = components["schemas"]["LadoReviewMetricsSpanResponse"];

/** The periods the card offers, in days; the daemon takes 1 to 3650. */
export const LADO_REVIEW_METRICS_PERIODS = [30, 90, 365] as const;
export type LadoReviewMetricsPeriod = (typeof LADO_REVIEW_METRICS_PERIODS)[number];
/** The daemon's own default period. */
export const LADO_REVIEW_METRICS_DEFAULT_DAYS: LadoReviewMetricsPeriod = 90;

/** Under the LADO root, so one invalidation of LADO's data reaches the metrics too. */
export const ladoReviewMetricsQueryKey = (projectId: string, days: number) =>
	["lado", "review-metrics", projectId, days] as const;

/** The project's metrics over the last days. */
export async function fetchLadoReviewMetrics(
	projectId: string,
	days: number,
	signal?: AbortSignal,
): Promise<LadoReviewMetrics> {
	const { data, error } = await apiClient.GET("/api/v1/lado/projects/{projectId}/review-metrics", {
		params: { path: { projectId }, query: { days } },
		signal,
	});
	if (error) throw ladoError(error, "Could not load the project's review metrics");
	return data;
}

/** What a value over nothing shows: a median of no spans, a rate of no runs. */
export const LADO_METRICS_NONE = "—";

const SECOND = 1_000;
const MINUTE = 60 * SECOND;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

/**
 * A duration in its two largest units, as the task timings write it: "45 s",
 * "12 min", "3 h 5 min", "2 d 4 h". A count of 0 means the median is over
 * nothing and reads as a dash, not as "0 s".
 */
export function ladoMetricsDurationText(t: TFunction, ms: number, count?: number): string {
	if (count === 0) return LADO_METRICS_NONE;
	const value = Math.max(0, ms);
	if (value < MINUTE) return t("lado.timings.duration.seconds", { seconds: Math.round(value / SECOND) });
	if (value < HOUR) return t("lado.timings.duration.minutes", { minutes: Math.floor(value / MINUTE) });
	if (value < DAY) {
		return t("lado.timings.duration.hours", { hours: Math.floor(value / HOUR), minutes: Math.floor((value % HOUR) / MINUTE) });
	}
	return t("lado.timings.duration.days", { days: Math.floor(value / DAY), hours: Math.floor((value % DAY) / HOUR) });
}

/** A span's median and how many spans it is over. */
export function ladoMetricsSpanText(t: TFunction, span: LadoReviewMetricsSpan): string {
	return ladoMetricsDurationText(t, span.medianMs, span.count);
}

/** A whole number in the locale's grouping: 1,234. */
export function ladoMetricsCountText(value: number, locale: string): string {
	return new Intl.NumberFormat(locale, { maximumFractionDigits: 0 }).format(value);
}

/** A multiplier with at most two decimals: "1.25×", "2×". A count of 0 reads as a dash. */
export function ladoMetricsMultiplierText(value: number, locale: string, count?: number): string {
	if (count === 0) return LADO_METRICS_NONE;
	return `${new Intl.NumberFormat(locale, { maximumFractionDigits: 2 }).format(Math.max(0, value))}×`;
}

/** A share of a whole, 0 to 1, as a whole percent: "50%". A count of 0 reads as a dash. */
export function ladoMetricsShareText(value: number, locale: string, count?: number): string {
	if (count === 0) return LADO_METRICS_NONE;
	return new Intl.NumberFormat(locale, { style: "percent", maximumFractionDigits: 0 }).format(Math.max(0, value));
}

/** How many of a whole, as a whole percent; a dash when the whole is nothing. */
export function ladoMetricsRateText(part: number, whole: number, locale: string): string {
	if (whole <= 0) return LADO_METRICS_NONE;
	return ladoMetricsShareText(part / whole, locale);
}

/** The card's rows of verification items reuse the verification section's item names. */
export const ladoMetricsVerifyKindKeys = {
	required_checks: "lado.verify.item.requiredChecks",
	commands: "lado.verify.item.commands",
	commit_messages: "lado.verify.item.commitMessages",
	paths: "lado.verify.item.paths",
	base_branch: "lado.verify.item.baseBranch",
	protection: "lado.verify.item.protection",
	review: "lado.verify.item.review",
	evidence: "lado.verify.item.evidence",
	db_changes: "lado.verify.item.dbChanges",
} as const satisfies Record<LadoReviewMetricsVerifyKind["kind"], string>;

/** What happened to a merged PR in the list. */
export const ladoMetricsMergedKindKeys = {
	revert: "lado.reviewMetrics.merged.kind.revert",
	fix: "lado.reviewMetrics.merged.kind.fix",
	unknown: "lado.reviewMetrics.merged.kind.unknown",
} as const satisfies Record<LadoReviewMetricsMergedItem["kind"], string>;

/** Why a merged PR could not be checked. */
export const ladoMetricsUnknownReasonKeys = {
	no_commit_reader: "lado.reviewMetrics.merged.reason.noCommitReader",
	no_merge_commit: "lado.reviewMetrics.merged.reason.noMergeCommit",
	read_failed: "lado.reviewMetrics.merged.reason.readFailed",
} as const satisfies Record<NonNullable<LadoReviewMetricsMergedItem["reason"]>, string>;
