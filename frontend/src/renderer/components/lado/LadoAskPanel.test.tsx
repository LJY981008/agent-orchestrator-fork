import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { aoBridge } from "../../lib/bridge";
import type { LadoAsk, LadoAskList } from "../../lib/lado-asks";
import { resetWorkerListOptionsForTests } from "../../lib/worker-list-options";
import type { WorkspaceSession } from "../../types/workspace";
import { TooltipProvider } from "../ui/tooltip";

const { get, post, navigate } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), navigate: vi.fn() }));

vi.mock("../../lib/api-client", async (importOriginal) => ({
	...(await importOriginal<typeof import("../../lib/api-client")>()),
	apiClient: { GET: get, POST: post },
}));
vi.mock("../../lib/telemetry", () => ({ captureRendererEvent: vi.fn() }));
vi.mock("@tanstack/react-router", () => ({ useNavigate: () => navigate }));
vi.mock("../../hooks/useWorkspaceQuery", () => ({
	useWorkspaceQuery: () => ({ data: [{ id: "p-1", sessions: [] }] }),
}));

import { LadoAskPanel } from "./LadoAskPanel";

const session = { id: "orch-1", workspaceId: "p-1", kind: "orchestrator" } as unknown as WorkspaceSession;
const recent = new Date(Date.now() - 5 * 60_000).toISOString();

const ask = (overrides: Partial<LadoAsk> = {}): LadoAsk => ({
	key: "ni:0123456789abcdef",
	kind: "needs_input",
	projectId: "p-1",
	sessionId: "w-ask",
	taskId: "lado-task-1",
	issue: 129,
	question: "Which base branch should the part use?",
	repeatCount: 2,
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
	taskId: "lado-task-1",
	issue: 129,
	...overrides,
});

const list = (overrides: Partial<LadoAskList> = {}): LadoAskList => ({
	projectId: "p-1",
	ladoMode: true,
	workers: [worker("w-ask", "lado-frontend"), worker("w-busy", "lado-store", { activity: "active" })],
	open: [ask()],
	gone: [],
	nonBlocking: [],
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
	navigate.mockReset();
	localStorage.clear();
	resetWorkerListOptionsForTests();
});

describe("LadoAskPanel", () => {
	it("puts an asking worker under Needs you with its question, and sends a written answer", async () => {
		const user = userEvent.setup();
		renderPanel(list());
		expect(get).toHaveBeenCalledWith("/api/v1/lado/projects/{projectId}/asks", expect.objectContaining({ params: { path: { projectId: "p-1" } } }));
		const needsYou = await screen.findByTestId("worker-group-needs_you");
		expect(within(needsYou).getByText("lado-frontend")).toBeInTheDocument();
		expect(within(needsYou).getByText("Which base branch should the part use?")).toBeInTheDocument();
		expect(within(needsYou).getByText(/#129 · Asked .* · Times asked: 2/)).toBeInTheDocument();
		expect(within(screen.getByTestId("worker-group-working")).getByText("lado-store")).toBeInTheDocument();
		// The cloud-only actions stay away from the local list.
		expect(screen.queryByRole("button", { name: /^Send .* a message$/ })).not.toBeInTheDocument();

		const after = { data: list({ open: [] }), error: undefined };
		post.mockResolvedValue(after);
		get.mockResolvedValue(after);
		const send = screen.getByRole("button", { name: "Send" });
		expect(send).toBeDisabled();
		await user.type(screen.getByRole("textbox", { name: "Answer to lado-frontend" }), "  Use main.  ");
		await user.click(send);
		expect(post).toHaveBeenCalledWith("/api/v1/lado/asks/answer", {
			body: { projectId: "p-1", sessionId: "w-ask", key: "ni:0123456789abcdef", text: "Use main." },
		});
		await waitFor(() => expect(screen.queryByText("Which base branch should the part use?")).not.toBeInTheDocument());
	});

	it("keeps the question open with the reason and Send again when the answer did not reach the worker", async () => {
		const user = userEvent.setup();
		renderPanel(list());
		post.mockResolvedValue({ data: undefined, error: { code: "LADO_ASK_DELIVERY_FAILED", message: "The answer did not reach the worker: tmux" } });
		await user.type(await screen.findByRole("textbox", { name: "Answer to lado-frontend" }), "Use main.");
		await user.click(screen.getByRole("button", { name: "Send" }));
		expect(await screen.findByRole("alert")).toHaveTextContent("The answer did not reach the worker. The question stays open; send it again.");
		expect(screen.getByRole("button", { name: "Send again" })).toBeEnabled();
		expect(screen.getByRole("textbox", { name: "Answer to lado-frontend" })).toHaveValue("Use main.");
	});

	it("moves a question answered elsewhere to resolved without sending anything", async () => {
		const user = userEvent.setup();
		renderPanel(list());
		post.mockResolvedValue({ data: list({ open: [] }), error: undefined });
		await user.click(await screen.findByRole("button", { name: "Resolve without sending" }));
		expect(post).toHaveBeenCalledWith("/api/v1/lado/asks/resolve", { body: { projectId: "p-1", sessionId: "w-ask", key: "ni:0123456789abcdef" } });
		expect(post).not.toHaveBeenCalledWith("/api/v1/lado/asks/answer", expect.anything());
	});

	it("shows a question of an ended worker, by default, with the advice and only a move to resolved", async () => {
		const user = userEvent.setup();
		renderPanel(
			list({
				workers: [worker("w-gone", "lado-api", { isTerminated: true, live: false })],
				open: [],
				gone: [ask({ sessionId: "w-gone", gone: true, question: "Should the route be public?" })],
			}),
		);
		const gone = await screen.findByTestId("lado-ask-gone");
		expect(screen.getByRole("button", { name: /Worker ended/ })).toHaveAttribute("aria-expanded", "true");
		expect(within(gone).getByText("Should the route be public?")).toBeInTheDocument();
		expect(within(gone).getByText(/^lado-api · #129/)).toBeInTheDocument();
		expect(within(gone).getByText(/The worker ended, so an answer can no longer reach it/)).toBeInTheDocument();
		expect(within(gone).queryByRole("textbox")).not.toBeInTheDocument();

		const after = { data: list({ workers: [], open: [], gone: [] }), error: undefined };
		post.mockResolvedValue(after);
		get.mockResolvedValue(after);
		await user.click(within(gone).getByRole("button", { name: "Move to resolved" }));
		expect(post).toHaveBeenCalledWith("/api/v1/lado/asks/resolve", { body: { projectId: "p-1", sessionId: "w-gone", key: "ni:0123456789abcdef" } });
		await waitFor(() => expect(screen.queryByTestId("lado-ask-gone")).not.toBeInTheDocument());
	});

	it("draws a worker's raw HTML as text, never as an element", async () => {
		renderPanel(list({ open: [ask({ question: "Is this safe? <script>window.pwned = true</script> <img src=x onerror=alert(1)>" })] }));
		await screen.findByTestId("worker-group-needs_you");
		const question = document.querySelector("[data-lado-ask-question]");
		expect(question).not.toBeNull();
		expect(question?.querySelector("script")).toBeNull();
		expect(question?.querySelector("img")).toBeNull();
		expect((window as unknown as { pwned?: boolean }).pwned).toBeUndefined();
	});

	it("answers a chat approval with the decision the developer picks", async () => {
		const user = userEvent.setup();
		const approval = ask({
			key: "chat:req-1",
			kind: "chat_approval",
			repeatCount: 1,
			requestId: "req-1",
			question: "Run npm test",
			activity: {
				kind: "activity",
				id: "act-1",
				turnId: "turn-1",
				sequence: 3,
				revision: 1,
				activityKind: "approval",
				status: "pending",
				summary: "Run npm test",
				requestId: "req-1",
				detail: {
					command: "npm test",
					decisions: [
						{ id: "allow", label: "Allow", kind: "allow_once" },
						{ id: "deny", label: "Deny", kind: "reject_once" },
					],
				},
				createdAt: recent,
			} as never,
		});
		renderPanel(list({ open: [approval] }));
		await screen.findByTestId("worker-group-needs_you");
		post.mockResolvedValue({ data: list({ open: [] }), error: undefined });
		await user.click(screen.getByRole("button", { name: /^Allow/ }));
		expect(post).toHaveBeenCalledWith("/api/v1/lado/asks/answer", {
			body: { projectId: "p-1", sessionId: "w-ask", key: "chat:req-1", decisionId: "allow" },
		});
	});

	it("says why LADO did not approve a run worker's request by itself (#196)", async () => {
		const approval = (key: string, detail: Record<string, unknown>) =>
			ask({
				key,
				kind: "chat_approval",
				repeatCount: 1,
				requestId: key,
				question: "Run rm -rf build",
				activity: {
					kind: "activity",
					id: `act-${key}`,
					turnId: "turn-1",
					sequence: 3,
					revision: 1,
					activityKind: "approval",
					status: "pending",
					summary: "Run rm -rf build",
					requestId: key,
					detail: { command: "rm -rf build", decisions: [{ id: "allow", label: "Allow", kind: "allow_once" }], ...detail },
					createdAt: recent,
				} as never,
			});
		const { container } = renderPanel(
			list({
				open: [
					approval("chat:req-1", { ladoRoutineReason: "되돌릴 수 없는 삭제", ladoRoutineCategory: "build_test" }),
					approval("chat:req-2", { ladoRoutineReason: "목록 밖 명령" }),
					approval("chat:req-3", {}),
				],
			}),
		);
		await screen.findByTestId("worker-group-needs_you");
		await waitFor(() => expect(container.querySelectorAll("[data-lado-ask-routine-reason]")).toHaveLength(2));
		const reasons = Array.from(container.querySelectorAll("[data-lado-ask-routine-reason]"), (node) => node.textContent);
		expect(reasons).toEqual(["Not approved automatically (Build, test and lint): 되돌릴 수 없는 삭제", "Not approved automatically: 목록 밖 명령"]);
	});

	it("folds the resolved questions and says how each closed", async () => {
		const user = userEvent.setup();
		renderPanel(
			list({
				open: [],
				resolved: [
					{ sessionId: "w-ask", key: "ni:a", kind: "needs_input", taskId: "t", issue: 129, question: "Which base?", outcome: "answered", answer: "main", at: recent },
					{ sessionId: "w-busy", key: "ni:b", taskId: "t", issue: 0, question: "Retry the job?", by: "relay", at: recent },
				],
			}),
		);
		const toggle = await screen.findByRole("button", { name: /Resolved/ });
		expect(toggle).toHaveAttribute("aria-expanded", "false");
		await user.click(toggle);
		const resolved = screen.getByTestId("lado-ask-resolved");
		expect(within(resolved).getByText(/lado-frontend · #129 · Answered here/)).toBeInTheDocument();
		expect(within(resolved).getByText("main")).toBeInTheDocument();
		expect(within(resolved).getByText(/lado-store · Answered through the orchestrator/)).toBeInTheDocument();
	});

	it("says a done report's question was answered to the orchestrator", async () => {
		const user = userEvent.setup();
		renderPanel(
			list({
				open: [],
				resolved: [
					{ sessionId: "w-ask", key: "rq:lado-report-question-1", kind: "report_question", taskId: "t", issue: 191, question: "Keep the old route?", outcome: "answered", answer: "Keep it.", at: recent },
					{ sessionId: "w-busy", key: "rq:lado-report-question-2", kind: "report_question", taskId: "t", issue: 191, question: "Rename it?", outcome: "resolved", at: recent },
				],
			}),
		);
		await user.click(await screen.findByRole("button", { name: /Resolved/ }));
		const resolved = screen.getByTestId("lado-ask-resolved");
		expect(within(resolved).getByText(/lado-frontend · #191 · Answered to the orchestrator/)).toBeInTheDocument();
		expect(within(resolved).getByText("Keep it.")).toBeInTheDocument();
		expect(within(resolved).getByText(/lado-store · #191 · Moved to resolved/)).toBeInTheDocument();
	});

	it("puts the done reports' questions after the ended workers' and before the Workers list", async () => {
		renderPanel(
			list({
				workers: [worker("w-ask", "lado-frontend"), worker("w-gone", "lado-api", { isTerminated: true, live: false })],
				gone: [ask({ sessionId: "w-gone", gone: true, question: "Should the route be public?" })],
				nonBlocking: [ask({ key: "rq:lado-report-question-1", kind: "report_question", sessionId: "w-gone", issue: 191, question: "Keep the old route?" })],
			}),
		);
		const gone = await screen.findByTestId("lado-ask-gone");
		const nonBlocking = screen.getByTestId("lado-ask-non-blocking");
		const needsYou = screen.getByTestId("worker-group-needs_you");
		expect(gone.compareDocumentPosition(nonBlocking) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
		expect(nonBlocking.compareDocumentPosition(needsYou) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
		// Only the blocking question puts its worker under Needs you.
		expect(within(needsYou).getByText("lado-frontend")).toBeInTheDocument();
		expect(within(needsYou).queryByText("Keep the old route?")).not.toBeInTheDocument();
	});

	// #192: a needs-input question leads with its first line, a risk badge, and folds its background.
	it("shows a needs-input question's first line as its title, the risk badge, and the background folded", async () => {
		const user = userEvent.setup();
		const note = "[risk] Apply the SQL to the production database?\nOptions:\n- yes: run it now\n- no: keep it for review\nRecommendation: no\nBackground: the test run passed on the copy.\nRow ids 12, 13.";
		renderPanel(list({ open: [ask({ question: note })] }));
		const needsYou = await screen.findByTestId("worker-group-needs_you");
		const question = needsYou.querySelector("[data-lado-ask-question]") as HTMLElement;
		expect(within(question).getByText("Apply the SQL to the production database?")).toHaveAttribute("data-lado-ask-title");
		expect(within(question).getByText("Risky")).toBeInTheDocument();
		// The options stay open; only the background folds, and opening it shows all of it.
		expect(within(question).getByText(/Recommendation: no/).closest("details")).toBeNull();
		const fold = question.querySelector("[data-lado-ask-background]") as HTMLDetailsElement;
		expect(within(fold).getByText(/the test run passed on the copy/)).toBeInTheDocument();
		expect(within(fold).getByText(/Row ids 12, 13/)).toBeInTheDocument();
		expect(fold).not.toHaveAttribute("open");
		await user.click(within(question).getByText("Background"));
		expect(fold).toHaveAttribute("open");
	});

	// #192: the worker instructions put each part of the note on a line of its own; Markdown must not join them.
	it("keeps each line of a needs-input note on its own line", async () => {
		const note = "Should the cache key include the locale?\nOptions: yes (one entry per locale) / no (one shared entry)\nRecommendation: yes, the pages differ by locale.\nIf no answer: the work waits.\nBackground: the home page renders `fr` and `ko` copies.\nHits fell after #130.";
		renderPanel(list({ open: [ask({ question: note })] }));
		const needsYou = await screen.findByTestId("worker-group-needs_you");
		const question = needsYou.querySelector("[data-lado-ask-question]") as HTMLElement;
		const body = within(question).getByText(/Recommendation: yes/).closest("p") as HTMLElement;
		expect(body.querySelectorAll("br")).toHaveLength(2);
		expect(body.textContent?.replaceAll("\n", "")).toBe("Options: yes (one entry per locale) / no (one shared entry)Recommendation: yes, the pages differ by locale.If no answer: the work waits.");
		const fold = question.querySelector("[data-lado-ask-background]") as HTMLDetailsElement;
		expect(within(fold).getByText(/Hits fell after #130/).closest("p")?.querySelectorAll("br")).toHaveLength(1);
	});

	it("shows no risk badge for an ordinary question", async () => {
		renderPanel(list());
		const needsYou = await screen.findByTestId("worker-group-needs_you");
		expect(within(needsYou).getByText("Which base branch should the part use?")).toHaveAttribute("data-lado-ask-title");
		expect(within(needsYou).queryByText("Risky")).not.toBeInTheDocument();
		expect(needsYou.querySelector("[data-lado-ask-background]")).toBeNull();
	});

	it("keeps a resolved chat approval's original command letter for letter, folded, and copies it", async () => {
		const user = userEvent.setup();
		const writeText = vi.spyOn(aoBridge.clipboard, "writeText").mockResolvedValue(undefined);
		const original = "for f in *.md; do grep -n '_draft_' \"$f\"; done\n# then\necho **done** | tee out_1.txt";
		renderPanel(
			list({
				open: [],
				resolved: [{ sessionId: "w-ask", key: "chat:req-9", kind: "chat_approval", taskId: "t", issue: 192, question: `Find the drafts\n\n${original}`, outcome: "answered", at: recent }],
			}),
		);
		await user.click(await screen.findByRole("button", { name: /Resolved/ }));
		const resolved = screen.getByTestId("lado-ask-resolved");
		expect(within(resolved).getByText("Find the drafts")).toHaveAttribute("data-lado-ask-title");
		const pre = resolved.querySelector("pre") as HTMLElement;
		expect(pre.textContent).toBe(original);
		// The section folding open animates, so the fold's own state is what this checks.
		const fold = pre.closest("details") as HTMLDetailsElement;
		expect(fold).not.toHaveAttribute("open");
		await user.click(within(resolved).getByText("Full text"));
		expect(fold).toHaveAttribute("open");
		// No Markdown: the characters stay as they are, never turned into emphasis or a heading.
		expect(resolved.querySelector("em, strong, h1")).toBeNull();
		await user.click(within(resolved).getByRole("button", { name: "Copy full text" }));
		await waitFor(() => expect(writeText).toHaveBeenCalledWith(original));
		writeText.mockRestore();
	});

	it("shows the sends and refunds every session of the project was stopped from, named, and allows one in place", async () => {
		const user = userEvent.setup();
		const item = { kind: "refund" as const, via: "browser" as const, place: "shop.example.com", page: "Order 1042", to: "Order 1042 - /orders/1042", toKnown: false, content: "Amount: 12.00", summary: "", used: false };
		const permit = (id: string, sessionId: string) => ({ id, sessionId, projectId: "p-1", source: "blocked", status: "pending", sha256: "d".repeat(64), items: [item], createdAt: recent });
		get.mockImplementation(async (path: string) => path === "/api/v1/lado/send-permits"
			? { data: { permits: [permit("sp-worker", "w-ask"), permit("sp-term", "term-7")] }, error: undefined }
			: { data: list(), error: undefined });
		const approve = vi.spyOn(aoBridge.lado.presence, "approveSendPermit").mockResolvedValue({ status: "cancelled" });
		const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
		render(
			<QueryClientProvider client={client}>
				<TooltipProvider>
					<LadoAskPanel session={session} />
				</TooltipProvider>
			</QueryClientProvider>,
		);
		const permits = await screen.findByTestId("lado-send-permits");
		expect(get).toHaveBeenCalledWith("/api/v1/lado/send-permits", expect.objectContaining({ params: { query: { projectId: "p-1" } } }));
		const cards = within(permits).getAllByRole("group", { name: "A refund is waiting for you" });
		expect(cards).toHaveLength(2);
		expect(within(cards[0]!).getByText("lado-frontend")).toBeInTheDocument();
		expect(within(cards[1]!).getByText("term-7")).toBeInTheDocument();
		await user.click(within(cards[1]!).getByRole("button", { name: "Allow" }));
		await waitFor(() => expect(approve).toHaveBeenCalledWith({ permitId: "sp-term", sha256: "d".repeat(64) }));
		approve.mockRestore();
	});

	it("titles an ended worker's chat approval with its headline and folds the command", async () => {
		renderPanel(
			list({
				workers: [worker("w-gone", "lado-api", { isTerminated: true, live: false })],
				open: [],
				gone: [ask({ sessionId: "w-gone", gone: true, key: "chat:req-2", kind: "chat_approval", question: "Run: npm\n\nnpm test -- --grep '*x*'" })],
			}),
		);
		const gone = await screen.findByTestId("lado-ask-gone");
		expect(within(gone).getByText("Run: npm")).toHaveAttribute("data-lado-ask-title");
		expect(gone.querySelector("pre")?.textContent).toBe("npm test -- --grep '*x*'");
	});

	// #280: a question's recommendation is shown and taken with one click; answering otherwise stays.
	it("shows a needs-input question's recommendation beside its button and sends it as the answer", async () => {
		const user = userEvent.setup();
		const risky = ask({ question: "[risk] Drop the legacy table?\n\n1. Drop it\n2. Keep it\n\nBackground: nothing reads it.", recommendation: "Drop it after the backup." } as Partial<LadoAsk>);
		renderPanel(list({ open: [risky] }));
		const block = await screen.findByText("Recommended");
		const recommendation = block.closest("[data-lado-ask-recommendation]") as HTMLElement;
		expect(within(recommendation).getByText("Drop it after the backup.")).toBeInTheDocument();
		// The risk badge stays beside a single button.
		expect(document.querySelector("[data-lado-ask-risky]")).not.toBeNull();
		expect(screen.getByRole("textbox", { name: "Answer to lado-frontend" })).toBeInTheDocument();
		expect(screen.getByRole("button", { name: "Resolve without sending" })).toBeInTheDocument();
		expect(screen.getByText("Background")).toBeInTheDocument();

		post.mockResolvedValue({ data: list({ open: [] }), error: undefined });
		await user.click(within(recommendation).getByRole("button", { name: "Use the recommendation" }));
		expect(post).toHaveBeenCalledWith("/api/v1/lado/asks/answer", {
			body: { projectId: "p-1", sessionId: "w-ask", key: "ni:0123456789abcdef", text: "Drop it after the backup." },
		});
	});

	it("offers no recommendation button for a question without one", async () => {
		renderPanel(list({ open: [ask({ recommendation: "  " } as Partial<LadoAsk>)] }));
		await screen.findByRole("textbox", { name: "Answer to lado-frontend" });
		expect(screen.queryByRole("button", { name: "Use the recommendation" })).not.toBeInTheDocument();
		expect(document.querySelector("[data-lado-ask-recommendation]")).toBeNull();
	});

	it("takes a done report question's recommendation as the answer to the orchestrator", async () => {
		const user = userEvent.setup();
		renderPanel(
			list({
				open: [],
				nonBlocking: [ask({ key: "rq:lado-report-question-1", kind: "report_question", question: "Keep the old route?", recommendation: "Keep it for a release." } as Partial<LadoAsk>)],
			}),
		);
		const nonBlocking = await screen.findByTestId("lado-ask-non-blocking");
		post.mockResolvedValue({ data: list({ open: [] }), error: undefined });
		expect(within(nonBlocking).getByRole("textbox")).toBeInTheDocument();
		await user.click(within(nonBlocking).getByRole("button", { name: "Use the recommendation" }));
		expect(post).toHaveBeenCalledWith("/api/v1/lado/asks/answer", {
			body: { projectId: "p-1", sessionId: "w-ask", key: "rq:lado-report-question-1", text: "Keep it for a release." },
		});
	});

	const choiceQuestion = (languages: { const: string; title: string }[]) =>
		ask({
			key: "chat:req-3",
			kind: "chat_input",
			repeatCount: 1,
			requestId: "req-3",
			question: "Pick the approach",
			activity: {
				kind: "activity",
				id: "act-3",
				turnId: "turn-1",
				sequence: 4,
				revision: 1,
				activityKind: "user_input",
				status: "pending",
				summary: "Pick the approach",
				requestId: "req-3",
				detail: {
					message: "Pick the approach",
					inputMode: "form",
					schema: {
						type: "object",
						required: ["question_0", "question_1"],
						properties: {
							question_0: {
								type: "string",
								title: "Approach",
								description: "Which approach?",
								oneOf: [
									{ const: "Native", title: "Native (Recommended)" },
									{ const: "Bridge", title: "Bridge" },
								],
							},
							question_1: { type: "string", title: "Language", description: "Which language?", oneOf: languages },
						},
					},
				},
				createdAt: recent,
			} as never,
		});

	it("takes a choice question's recommended options with one click when each question marks exactly one", async () => {
		const user = userEvent.setup();
		renderPanel(list({ open: [choiceQuestion([{ const: "Go", title: "Go (권장)" }, { const: "TypeScript", title: "TypeScript" }])] }));
		const recommendation = (await screen.findByText("Recommended")).closest("[data-lado-ask-recommendation]") as HTMLElement;
		expect(within(recommendation).getByText("Which approach?: Native")).toBeInTheDocument();
		expect(within(recommendation).getByText("Which language?: Go")).toBeInTheDocument();
		// The form stays for another answer.
		expect(screen.getAllByRole("radio").length).toBeGreaterThan(0);

		post.mockResolvedValue({ data: list({ open: [] }), error: undefined });
		await user.click(within(recommendation).getByRole("button", { name: "Use the recommendation" }));
		expect(post).toHaveBeenCalledWith("/api/v1/lado/asks/answer", {
			body: { projectId: "p-1", sessionId: "w-ask", key: "chat:req-3", action: "accept", content: { question_0: "Native", question_1: "Go" } },
		});
	});

	it("offers no recommendation for a choice question when a question marks none or more than one", async () => {
		renderPanel(list({ open: [choiceQuestion([{ const: "Go", title: "Go" }, { const: "TypeScript", title: "TypeScript" }])] }));
		await screen.findAllByRole("radio");
		expect(screen.queryByRole("button", { name: "Use the recommendation" })).not.toBeInTheDocument();
		cleanup();

		renderPanel(list({ open: [choiceQuestion([{ const: "Go", title: "Go (추천)" }, { const: "TypeScript", title: "TypeScript (Recommended)" }])] }));
		await screen.findAllByRole("radio");
		expect(screen.queryByRole("button", { name: "Use the recommendation" })).not.toBeInTheDocument();
	});
});
