// LADO fork: the inspector's Ask tab (#129) shows for a local session of a
// LADO mode project only, with the project's open questions.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ladoAskCountsQueryKey } from "../lib/lado-asks";
import type { WorkspaceSession } from "../types/workspace";
import { TooltipProvider } from "./ui/tooltip";

const { get } = vi.hoisted(() => ({ get: vi.fn() }));

vi.mock("../lib/api-client", async (importOriginal) => ({
	...(await importOriginal<typeof import("../lib/api-client")>()),
	apiClient: { GET: get, POST: get, PATCH: get, PUT: get, DELETE: get },
}));
vi.mock("../lib/telemetry", () => ({ captureRendererEvent: vi.fn() }));
vi.mock("@tanstack/react-router", async (importOriginal) => ({
	...(await importOriginal<typeof import("@tanstack/react-router")>()),
	useNavigate: () => vi.fn(),
}));
vi.mock("../hooks/useCloudCp", () => ({ useCloudCp: () => ({ ready: false, baseUrl: "", client: {} }) }));
vi.mock("../hooks/useLado", async (importOriginal) => ({
	...(await importOriginal<typeof import("../hooks/useLado")>()),
	useLadoMode: (projectId: string | undefined) => projectId === "lado-project",
}));
vi.mock("./lado/LadoAskPanel", () => ({
	LadoAskPanel: ({ session }: { session: WorkspaceSession }) => <div data-testid="lado-ask-panel">{session.workspaceId}</div>,
}));

import { SessionInspector } from "./SessionInspector";

function session(overrides: Partial<WorkspaceSession> = {}): WorkspaceSession {
	return {
		id: "w-1",
		workspaceId: "lado-project",
		workspaceName: "lado",
		title: "LADO part",
		provider: "claude-code",
		kind: "worker",
		status: "working",
		mode: "chat",
		createdAt: "2026-12-14T00:00:00Z",
		updatedAt: "2026-12-14T00:00:00Z",
		prs: [],
		...overrides,
	} as WorkspaceSession;
}

function renderInspector(props: { session: WorkspaceSession; hostId?: string; orchestrator?: boolean }) {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Number.POSITIVE_INFINITY }, mutations: { retry: false } } });
	client.setQueryData(ladoAskCountsQueryKey, { projects: [{ projectId: "lado-project", open: 2 }] });
	return render(
		<QueryClientProvider client={client}>
			<TooltipProvider>
				<SessionInspector {...props} />
			</TooltipProvider>
		</QueryClientProvider>,
	);
}

beforeEach(() => {
	get.mockReset();
	get.mockResolvedValue({ data: undefined, error: { message: "unavailable" } });
});

describe("SessionInspector Ask tab", () => {
	it("shows on a local LADO worker with the project's open questions, and opens the Ask list", async () => {
		const user = userEvent.setup();
		renderInspector({ session: session() });
		await user.click(screen.getByTestId("inspector-add-tab"));
		const item = await screen.findByTestId("inspector-launcher-item-ask");
		expect(item).toHaveTextContent("2");
		await user.click(item);
		const tab = screen.getByRole("tab", { name: /Ask/ });
		expect(tab).toHaveAttribute("data-telemetry-id", "inspector.tab_lado_ask");
		expect(await screen.findByTestId("lado-ask-panel")).toHaveTextContent("lado-project");
	});

	it("shows on a local LADO orchestrator too", async () => {
		const user = userEvent.setup();
		renderInspector({ orchestrator: true, session: session({ id: "orch-1", kind: "orchestrator" }) });
		await user.click(screen.getByTestId("inspector-add-tab"));
		expect(await screen.findByTestId("inspector-launcher-item-ask")).toBeInTheDocument();
	});

	it("is not offered outside LADO mode, on a remote host or in the cloud", async () => {
		const user = userEvent.setup();
		for (const props of [
			{ session: session({ workspaceId: "plain-project" }) },
			{ hostId: "box-a", session: session({ hostId: "box-a" }) },
			{ session: session({ cloud: { orgId: "org-1" } } as Partial<WorkspaceSession>) },
		]) {
			const view = renderInspector(props);
			await user.click(screen.getByTestId("inspector-add-tab"));
			expect(await screen.findByTestId("inspector-tab-menu")).toBeInTheDocument();
			expect(screen.queryByTestId("inspector-launcher-item-ask")).not.toBeInTheDocument();
			view.unmount();
		}
	});
});
