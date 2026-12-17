import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import ko from "../../i18n/ko.json";
import type { LadoAsk, LadoAskList } from "../../lib/lado-asks";
import { resetWorkerListOptionsForTests } from "../../lib/worker-list-options";
import type { WorkspaceSession } from "../../types/workspace";
import { TooltipProvider } from "../ui/tooltip";

const { get, post, navigateToSession, requestLadoTaskOpen, showProjectBoard } = vi.hoisted(() => ({
	get: vi.fn(),
	post: vi.fn(),
	navigateToSession: vi.fn(),
	requestLadoTaskOpen: vi.fn(),
	showProjectBoard: vi.fn(),
}));

vi.mock("../../lib/api-client", async (importOriginal) => ({
	...(await importOriginal<typeof import("../../lib/api-client")>()),
	apiClient: { GET: get, POST: post },
}));
vi.mock("../../lib/telemetry", () => ({ captureRendererEvent: vi.fn() }));
vi.mock("@tanstack/react-router", () => ({ useNavigate: () => vi.fn() }));
vi.mock("../../lib/navigate-to-session", () => ({ useNavigateToSession: () => navigateToSession }));
vi.mock("../../lib/lado-alert-notifications", async (importOriginal) => ({
	...(await importOriginal<typeof import("../../lib/lado-alert-notifications")>()),
	requestLadoTaskOpen,
	showProjectBoard,
}));
vi.mock("../../hooks/useWorkspaceQuery", () => ({
	useWorkspaceQuery: () => ({ data: [{ id: "p-1", sessions: [] }] }),
}));

import { LadoAskPanel } from "./LadoAskPanel";

const session = { id: "orch-1", workspaceId: "p-1", kind: "orchestrator" } as unknown as WorkspaceSession;
const recent = new Date(Date.now() - 5 * 60_000).toISOString();
const question = "Keep the **old** route?\n\n- yes\n- no";

const reportQuestion = (overrides: Partial<LadoAsk> = {}): LadoAsk => ({
	key: "rq:lado-report-question-1",
	kind: "report_question",
	projectId: "p-1",
	sessionId: "w-done",
	taskId: "lado-task-191",
	issue: 191,
	question,
	repeatCount: 1,
	firstAskedAt: recent,
	lastAskedAt: recent,
	gone: false,
	...overrides,
});

const worker = (sessionId: string, displayName: string, overrides = {}) => ({
	sessionId,
	displayName,
	harness: "claude-code",
	activity: "idle",
	isTerminated: false,
	live: true,
	createdAt: recent,
	updatedAt: recent,
	taskId: "lado-task-191",
	issue: 191,
	...overrides,
});

const list = (overrides: Partial<LadoAskList> = {}): LadoAskList => ({
	projectId: "p-1",
	ladoMode: true,
	// A live worker with a question of its done report is not waiting on the developer.
	workers: [worker("w-done", "lado-report")],
	open: [],
	gone: [],
	nonBlocking: [reportQuestion()],
	resolved: [],
	...overrides,
});

function renderPanel(answer: LadoAskList) {
	get.mockResolvedValue({ data: answer, error: undefined });
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	return render(
		<QueryClientProvider client={client}>
			<TooltipProvider>
				<LadoAskPanel session={session} />
			</TooltipProvider>
		</QueryClientProvider>,
	);
}

beforeEach(() => {
	get.mockReset();
	post.mockReset();
	navigateToSession.mockReset();
	requestLadoTaskOpen.mockReset();
	showProjectBoard.mockReset();
	localStorage.clear();
	resetWorkerListOptionsForTests();
});

describe("LadoAskNonBlocking", () => {
	it("shows a done report's question as the worker wrote it, in its own section, and leaves Needs you alone", async () => {
		renderPanel(list());
		const section = await screen.findByTestId("lado-ask-non-blocking");
		expect(screen.getByRole("button", { name: /Waiting for an answer \(work done\)/ })).toHaveAttribute("aria-expanded", "true");
		expect(ko["lado.ask.nonBlockingTitle"]).toBe("답 대기 (작업은 완료)");
		expect(within(section).getByText(/^lado-report · #191 · Asked /)).toBeInTheDocument();
		const shown = section.querySelector("[data-lado-ask-question]");
		expect(shown?.querySelector("strong")).toHaveTextContent("old");
		expect(shown?.querySelectorAll("li")).toHaveLength(2);
		// The worker stays where its own status puts it.
		expect(screen.queryByTestId("worker-group-needs_you")).not.toBeInTheDocument();
		expect(screen.queryByTestId("lado-ask-gone")).not.toBeInTheDocument();
	});

	it("opens the worker's session and its task", async () => {
		const user = userEvent.setup();
		renderPanel(list());
		const section = await screen.findByTestId("lado-ask-non-blocking");
		await user.click(within(section).getByRole("button", { name: "Open session" }));
		expect(navigateToSession).toHaveBeenCalledWith("p-1", "w-done");
		await user.click(within(section).getByRole("button", { name: "Open task" }));
		expect(requestLadoTaskOpen).toHaveBeenCalledWith({ projectId: "p-1", taskId: "lado-task-191", tab: "plan" });
		expect(showProjectBoard).toHaveBeenCalledWith("p-1");
		expect(requestLadoTaskOpen.mock.invocationCallOrder[0]).toBeLessThan(showProjectBoard.mock.invocationCallOrder[0] ?? 0);
	});

	it("hides the task link when the question names no task", async () => {
		renderPanel(list({ nonBlocking: [reportQuestion({ taskId: "" })] }));
		const section = await screen.findByTestId("lado-ask-non-blocking");
		expect(within(section).getByRole("button", { name: "Open session" })).toBeInTheDocument();
		expect(within(section).queryByRole("button", { name: "Open task" })).not.toBeInTheDocument();
	});

	it("sends the answer to the orchestrator with the question's key", async () => {
		const user = userEvent.setup();
		renderPanel(list());
		const section = await screen.findByTestId("lado-ask-non-blocking");
		const send = within(section).getByRole("button", { name: "Send to the orchestrator" });
		expect(send).toBeDisabled();
		const after = { data: list({ nonBlocking: [] }), error: undefined };
		post.mockResolvedValue(after);
		get.mockResolvedValue(after);
		await user.type(within(section).getByRole("textbox", { name: "Answer to the orchestrator about lado-report's question" }), "  Keep it.  ");
		await user.click(send);
		expect(post).toHaveBeenCalledWith("/api/v1/lado/asks/answer", {
			body: { projectId: "p-1", sessionId: "w-done", key: "rq:lado-report-question-1", text: "Keep it." },
		});
		await waitFor(() => expect(screen.queryByTestId("lado-ask-non-blocking")).not.toBeInTheDocument());
	});

	it("closes a question without an answer, and shows the daemon's reason when it fails", async () => {
		const user = userEvent.setup();
		renderPanel(list());
		const section = await screen.findByTestId("lado-ask-non-blocking");
		post.mockResolvedValue({ data: undefined, error: { code: "LADO_ASK_NOT_OPEN", message: "not open" } });
		await user.click(within(section).getByRole("button", { name: "Close" }));
		expect(post).toHaveBeenCalledWith("/api/v1/lado/asks/resolve", { body: { projectId: "p-1", sessionId: "w-done", key: "rq:lado-report-question-1" } });
		expect(post).not.toHaveBeenCalledWith("/api/v1/lado/asks/answer", expect.anything());
		expect(await within(section).findByRole("alert")).toHaveTextContent("This question is no longer open.");
	});

	it("shows nothing for a daemon that does not list these questions", async () => {
		const { nonBlocking: _omitted, ...older } = list();
		renderPanel(older as LadoAskList);
		await screen.findByTestId("lado-ask-panel");
		await waitFor(() => expect(get).toHaveBeenCalled());
		expect(screen.queryByTestId("lado-ask-non-blocking")).not.toBeInTheDocument();
	});
});
