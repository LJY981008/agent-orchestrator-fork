// LADO fork: the query hook of a project's review and verification metrics
// (issue #126).
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { fetchLadoReviewMetrics, ladoReviewMetricsQueryKey } from "../lib/lado-metrics";

/**
 * The project's metrics over the last days. The daemon computes them on each
 * read, reading git for every merged PR, so they are read once per opening
 * of the page and not again on focus. A change of period keeps the last
 * numbers on screen until the new ones come.
 */
export function useLadoReviewMetrics(projectId: string, days: number) {
	return useQuery({
		queryKey: ladoReviewMetricsQueryKey(projectId, days),
		queryFn: ({ signal }) => fetchLadoReviewMetrics(projectId, days, signal),
		placeholderData: keepPreviousData,
		refetchOnWindowFocus: false,
		refetchOnMount: "always",
		retry: false,
	});
}
