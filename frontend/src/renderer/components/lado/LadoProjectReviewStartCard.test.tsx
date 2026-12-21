import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { apiClient } from "../../lib/api-client";
import type { LadoProjectSettings } from "../../lib/lado";
import { LadoProjectReviewStartCard } from "./LadoProjectReviewStartCard";

vi.mock("../../lib/api-client", async (original) => ({
	...(await original<typeof import("../../lib/api-client")>()),
	apiClient: { GET: vi.fn(), POST: vi.fn(), PATCH: vi.fn(), PUT: vi.fn() },
}));

const settings: LadoProjectSettings = {
	projectId: "demo",
	ladoMode: true,
	maxConcurrent: 1,
	checkCommands: [],
	checkCommandsSha256: "4f53cda18c2baa0c0354bb5f9a3ecbe5ed12ab4d8e11ba873c2f11161202b945",
	checkTimeoutMinutes: 30,
	overlapWait: false,
	overlapIgnore: [],
	overlapIgnoreIsDefault: true,
	reviewStart: "with_checks",
	orchestratorAutoClear: { enabled: true, idleMinutes: 60, contextTokens: 80000 }, browserRoles: { single: true, part: true, integration: true },
};

const put = apiClient.PUT as unknown as ReturnType<typeof vi.fn>;

function renderCard(current = settings) {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	return render(
		<QueryClientProvider client={client}>
			<LadoProjectReviewStartCard projectId="demo" settings={current} />
		</QueryClientProvider>,
	);
}

afterEach(() => {
	cleanup();
	vi.clearAllMocks();
});

beforeEach(() => {
	put.mockImplementation(async (_path: string, init: { body: { reviewStart: LadoProjectSettings["reviewStart"] } }) => ({
		data: { ...settings, reviewStart: init.body.reviewStart },
		error: undefined,
	}));
});

// #107: the review starts with the checks by default; turning the switch off
// waits for every check.
describe("LadoProjectReviewStartCard", () => {
	it("is on by default and turning it off sends after_checks", async () => {
		const user = userEvent.setup();
		renderCard();
		const toggle = screen.getByRole("switch", { name: "Start the review without waiting for CI" });
		expect(toggle).toBeChecked();
		expect(screen.getByTestId("lado-project-review-start")).toHaveTextContent("still waits for the commit message and path checks");
		await user.click(toggle);
		await waitFor(() =>
			expect(put).toHaveBeenCalledWith("/api/v1/lado/projects/{projectId}/settings", {
				params: { path: { projectId: "demo" } },
				body: { reviewStart: "after_checks" },
			}),
		);
	});

	it("turning it on again sends with_checks", async () => {
		const user = userEvent.setup();
		renderCard({ ...settings, reviewStart: "after_checks" });
		const toggle = screen.getByRole("switch", { name: "Start the review without waiting for CI" });
		expect(toggle).not.toBeChecked();
		await user.click(toggle);
		await waitFor(() => expect(put).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ body: { reviewStart: "with_checks" } })));
	});

	it("shows a refused change next to the switch", async () => {
		put.mockResolvedValue({ data: undefined, error: { code: "LADO_REVIEW_START_INVALID", message: "reviewStart must be with_checks or after_checks" } });
		const user = userEvent.setup();
		renderCard();
		await user.click(screen.getByRole("switch", { name: "Start the review without waiting for CI" }));
		expect(await screen.findByRole("alert")).toBeInTheDocument();
	});
});
