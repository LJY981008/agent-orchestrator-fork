import { act, renderHook } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import * as lado from "../lib/lado";
import { useApproveLadoPlan } from "./useLado";

vi.mock("../lib/lado", async (original) => ({
	...(await original<typeof import("../lib/lado")>()),
	approveLadoPlan: vi.fn(),
}));

function wrapper() {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	return function Wrapper({ children }: { children: ReactNode }) {
		return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
	};
}

const approval: lado.LadoPlanApproval = { id: "a-1", revisionId: "lado-plan-1", taskId: "lado-task-1", sha256: "a".repeat(64), approvedAt: "2026-10-20T10:00:00Z" };

beforeEach(() => {
	vi.resetAllMocks();
	vi.mocked(lado.approveLadoPlan).mockResolvedValue(approval);
});

// LADO fork: approvals, and approvals that ignore the issue's changes (#134).
describe("useApproveLadoPlan", () => {
	it("approves with the revision, its hash and the rules' hash", async () => {
		const { result } = renderHook(() => useApproveLadoPlan("demo", "lado-task-1"), { wrapper: wrapper() });
		await act(() => result.current.mutateAsync({ revisionId: "lado-plan-1", sha256: "a".repeat(64), policySha256: "e".repeat(64) }));
		expect(lado.approveLadoPlan).toHaveBeenCalledWith("lado-plan-1", "a".repeat(64), "e".repeat(64));
	});

	it("passes the issue snapshot the developer reviewed when ignoring the issue's changes", async () => {
		const { result } = renderHook(() => useApproveLadoPlan("demo", "lado-task-1"), { wrapper: wrapper() });
		await act(() =>
			result.current.mutateAsync({
				revisionId: "lado-plan-1",
				sha256: "a".repeat(64),
				policySha256: "e".repeat(64),
				acceptIssueSnapshotSha256: "b".repeat(64),
			}),
		);
		expect(lado.approveLadoPlan).toHaveBeenCalledWith("lado-plan-1", "a".repeat(64), "e".repeat(64), "b".repeat(64));
	});
});
