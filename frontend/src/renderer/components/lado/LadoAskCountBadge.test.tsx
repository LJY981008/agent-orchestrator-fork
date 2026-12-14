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
	get.mockResolvedValue({ data: { projects: [{ projectId: "lado-1", open: 3 }, { projectId: "lado-2", open: 0 }] }, error: undefined });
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
