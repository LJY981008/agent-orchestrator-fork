import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import type { ReactElement } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const { get } = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock("../../lib/api-client", async (importOriginal) => ({
	...(await importOriginal<typeof import("../../lib/api-client")>()),
	apiClient: { GET: get },
}));

import { LadoAskCountBadge } from "./LadoAskCountBadge";

function renderBadge(ui: ReactElement) {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
	return render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>);
}

beforeEach(() => {
	get.mockReset();
	get.mockResolvedValue({
		data: {
			projects: [
				{ projectId: "lado-1", open: 3, nonBlocking: 0 },
				{ projectId: "lado-2", open: 0, nonBlocking: 0 },
				{ projectId: "lado-3", open: 1, nonBlocking: 2 },
				{ projectId: "lado-4", open: 0, nonBlocking: 4 },
			],
		},
		error: undefined,
	});
});

describe("LadoAskCountBadge", () => {
	it("shows a local LADO project's open questions with a label", async () => {
		renderBadge(<LadoAskCountBadge projectId="lado-1" />);
		const badge = await screen.findByRole("img", { name: "Open questions: 3" });
		expect(badge).toHaveTextContent("3");
		// The collapsed icon rail hides it.
		expect(badge).toHaveClass("group-data-[collapsible=icon]:hidden");
		expect(get).toHaveBeenCalledWith("/api/v1/lado/asks/counts", expect.anything());
	});

	it("shows the questions of done reports apart, in a muted badge, and leaves the open count alone", async () => {
		renderBadge(
			<>
				<LadoAskCountBadge projectId="lado-3" />
				<LadoAskCountBadge projectId="lado-4" />
			</>,
		);
		expect(await screen.findByRole("img", { name: "Open questions: 1" })).toHaveTextContent("1");
		const both = screen.getByRole("img", { name: "Questions waiting for an answer, work done: 2" });
		expect(both).toHaveTextContent("2");
		expect(both).toHaveClass("text-muted-foreground", "group-data-[collapsible=icon]:hidden");
		// Only questions of done reports: no open-question badge.
		expect(screen.getByRole("img", { name: "Questions waiting for an answer, work done: 4" })).toHaveTextContent("4");
		expect(screen.queryByRole("img", { name: "Open questions: 0" })).not.toBeInTheDocument();
		expect(screen.getAllByRole("img")).toHaveLength(3);
	});

	it("shows nothing for no open questions or a project outside LADO mode", async () => {
		const { container } = renderBadge(
			<>
				<LadoAskCountBadge projectId="lado-2" />
				<LadoAskCountBadge projectId="plain" />
			</>,
		);
		await vi.waitFor(() => expect(get).toHaveBeenCalled());
		await new Promise((resolve) => setTimeout(resolve, 0));
		expect(container.querySelector("[data-lado-ask-count]")).toBeNull();
		expect(container.querySelector("[data-lado-ask-non-blocking-count]")).toBeNull();
	});

	it("reads nothing for a remote host's or a cloud project", async () => {
		const { container } = renderBadge(
			<>
				<LadoAskCountBadge hostId="box-a" projectId="lado-1" />
				<LadoAskCountBadge cloud projectId="lado-1" />
			</>,
		);
		await new Promise((resolve) => setTimeout(resolve, 0));
		expect(get).not.toHaveBeenCalled();
		expect(container.querySelector("[data-lado-ask-count]")).toBeNull();
	});
});
