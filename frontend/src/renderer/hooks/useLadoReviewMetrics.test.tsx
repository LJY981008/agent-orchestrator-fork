import { renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import * as metrics from "../lib/lado-metrics";
import { useLadoReviewMetrics } from "./useLadoReviewMetrics";

vi.mock("../lib/lado-metrics", async (original) => ({
	...(await original<typeof import("../lib/lado-metrics")>()),
	fetchLadoReviewMetrics: vi.fn(),
}));

function wrapper() {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
	return function Wrapper({ children }: { children: ReactNode }) {
		return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
	};
}

function answer(projectId: string, days: number) {
	return { projectId, days } as unknown as metrics.LadoReviewMetrics;
}

beforeEach(() => {
	vi.resetAllMocks();
});

// LADO fork: review and verification metrics (#126).
describe("useLadoReviewMetrics", () => {
	it("keeps the project's last numbers while another period loads", async () => {
		const pending = new Promise<metrics.LadoReviewMetrics>(() => {});
		vi.mocked(metrics.fetchLadoReviewMetrics).mockResolvedValueOnce(answer("demo", 90)).mockReturnValueOnce(pending);
		const { result, rerender } = renderHook(({ days }) => useLadoReviewMetrics("demo", days), {
			wrapper: wrapper(),
			initialProps: { days: 90 },
		});
		await waitFor(() => expect(result.current.data?.days).toBe(90));
		rerender({ days: 30 });
		await waitFor(() => expect(metrics.fetchLadoReviewMetrics).toHaveBeenCalledTimes(2));
		expect(result.current.isPlaceholderData).toBe(true);
		expect(result.current.data?.projectId).toBe("demo");
	});

	it("does not show another project's numbers while the new project loads", async () => {
		const pending = new Promise<metrics.LadoReviewMetrics>(() => {});
		vi.mocked(metrics.fetchLadoReviewMetrics).mockResolvedValueOnce(answer("demo", 90)).mockReturnValueOnce(pending);
		const { result, rerender } = renderHook(({ projectId }) => useLadoReviewMetrics(projectId, 90), {
			wrapper: wrapper(),
			initialProps: { projectId: "demo" },
		});
		await waitFor(() => expect(result.current.data?.projectId).toBe("demo"));
		rerender({ projectId: "other" });
		await waitFor(() => expect(metrics.fetchLadoReviewMetrics).toHaveBeenCalledTimes(2));
		expect(result.current.data).toBeUndefined();
		expect(result.current.isPending).toBe(true);
	});
});
