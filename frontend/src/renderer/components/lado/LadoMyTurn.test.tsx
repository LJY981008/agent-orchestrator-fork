import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import { aoBridge } from "../../lib/bridge";
import type * as lado from "../../lib/lado";
import type { LadoAsk } from "../../lib/lado-asks";
import type * as dbChanges from "../../lib/lado-db-changes";
import type { LadoMyTurnItem, LadoMyTurnResponse } from "../../lib/lado-my-turn";
import { TooltipProvider } from "../ui/tooltip";

const { get, post, navigate } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), navigate: vi.fn() }));

vi.mock("../../lib/api-client", async (importOriginal) => ({
	...(await importOriginal<typeof import("../../lib/api-client")>()),
	apiClient: { GET: get, POST: post },
}));
vi.mock("../../lib/telemetry", () => ({ captureRendererEvent: vi.fn() }));
vi.mock("@tanstack/react-router", async (original) => ({
	...(await original<typeof import("@tanstack/react-router")>()),
	useNavigate: () => navigate,
}));

import { LadoMyTurnPage } from "./LadoMyTurnPage";

const HEAD = "1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b";
const since = new Date(Date.now() - 30 * 60_000).toISOString();

function item(fields: Partial<LadoMyTurnItem> & Pick<LadoMyTurnItem, "id" | "kind" | "ref" | "projectId">): LadoMyTurnItem {
	return {
		projectName: fields.projectId,
		issue: 12,
		title: "Add login",
		turn: { owner: "developer", reason: "", unblock: "approve_integration", detail: "" },
		waitingSince: since,
		blocking: true,
		...fields,
	};
}

const integration = item({ id: "alpha/integration", kind: "integration_approval", ref: "alpha-7", projectId: "alpha", projectName: "Alpha", sessionId: "alpha-7", taskId: "task-a", title: "Add login" });
const dbChange = item({
	id: "beta/db",
	kind: "db_change",
	ref: "beta-3",
	projectId: "beta",
	projectName: "Beta",
	sessionId: "beta-3",
	taskId: "task-b",
	issue: 40,
	title: "Add the orders table",
	turn: { owner: "developer", reason: "apply_failed", unblock: "apply_db_change", detail: "" },
});
const question: LadoAsk = {
	key: "ni:0123456789abcdef",
	kind: "needs_input",
	projectId: "gamma",
	sessionId: "gamma-2",
	taskId: "task-c",
	issue: 7,
	question: "Which base branch should the part use?",
	repeatCount: 1,
	firstAskedAt: since,
	lastAskedAt: since,
	gone: false,
};
const askItem = item({
	id: "gamma/ask",
	kind: "ask",
	ref: question.key,
	projectId: "gamma",
	projectName: "Gamma",
	sessionId: "gamma-2",
	issue: 7,
	title: "lado-store",
	turn: { owner: "developer", reason: "ask_open", unblock: "answer", detail: "" },
	ask: question,
});

function verification(prUrl: string, extra: lado.LadoVerifyItem[] = []): lado.LadoVerification {
	return {
		headSha: HEAD,
		prUrl,
		outcome: "pass",
		sha256: "9".repeat(64),
		items: [{ kind: "required_checks", outcome: "pass", details: { required: ["unit"], rulesetRead: true, checks: [{ name: "unit", status: "passed", required: true }] } }, ...extra],
		evidence: [],
		computedAt: since,
	};
}

function execution(sessionId: string, prUrl: string, extra: lado.LadoVerifyItem[] = []): lado.LadoExecution {
	return {
		sessionId,
		attempt: 1,
		state: "integration_pending",
		task: { id: `task-${sessionId}`, title: "Add login", issueRef: "github:acme/demo#12", issueUrl: "https://github.com/acme/demo/issues/12" },
		plan: { revisionId: "lado-plan-3", number: 3, sha256: "a".repeat(64), approvedAt: since },
		snapshot: {
			sha256: "1a2b3c4d".padEnd(64, "0"),
			agent: "claude-code",
			permissionMode: "accept-edits",
			permissionCeiling: "auto",
			rules: [],
			prompt: "",
			setup: [],
			stages: { integration: { model: "", effort: "" }, resolve: { model: "", effort: "" }, partReview: { model: "", effort: "" }, boundaryReview: { harness: "", model: "", effort: "" } },
		},
		base: { planSha: "c".repeat(40), commitsAhead: 0 },
		startedAt: since,
		sessionEnded: true,
		pr: { url: prUrl, number: 45, merged: false, closed: false, headSha: HEAD, targetBranch: "main", title: "Add login" },
		verification: verification(prUrl, extra),
	};
}

const ALPHA_PR = "https://github.com/acme/alpha/pull/45";
const BETA_PR = "https://github.com/acme/beta/pull/46";
const dbItem: lado.LadoVerifyItem = {
	kind: "db_changes",
	outcome: "pass",
	details: { files: [{ path: "scripts/migrations/001_orders.sql", blobSha: "b1", phase: "pre_merge" }], planned: true },
};
const failedRun: dbChanges.LadoDBChangeRun = {
	id: "run-1",
	kind: "pre_merge",
	trigger: "approval",
	state: "failed",
	attempts: 1,
	createdAt: since,
	updatedAt: since,
	headSha: HEAD,
	prUrl: BETA_PR,
	repo: "",
	sessionId: "beta-3",
	taskId: "task-b",
	error: "psql exited 3",
};
const betaDB: dbChanges.LadoDBChangeExecution = {
	sessionId: "beta-3",
	taskId: "task-b",
	prs: [
		{
			prUrl: BETA_PR,
			headSha: HEAD,
			repo: "",
			files: [{ path: "scripts/migrations/001_orders.sql", blobSha: "b1", phase: "pre_merge", status: "failed", attempts: 1 }],
			modified: [],
			runs: [failedRun],
		},
	],
};

let myTurn: LadoMyTurnResponse;

function route(path: string, init?: { params?: { path?: { sessionId?: string } } }) {
	const sessionId = init?.params?.path?.sessionId;
	if (path === "/api/v1/lado/my-turn") return { data: myTurn };
	if (path === "/api/v1/lado/executions/{sessionId}" && sessionId === "alpha-7") return { data: execution("alpha-7", ALPHA_PR) };
	if (path === "/api/v1/lado/executions/{sessionId}" && sessionId === "beta-3") return { data: execution("beta-3", BETA_PR, [dbItem]) };
	if (path === "/api/v1/lado/executions/{sessionId}/db-changes" && sessionId === "beta-3") return { data: betaDB };
	return { error: { code: "NOT_FOUND", message: "not here" } };
}

function renderPage() {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	return render(
		<QueryClientProvider client={client}>
			<TooltipProvider>
				<LadoMyTurnPage />
			</TooltipProvider>
		</QueryClientProvider>,
	);
}

function handledCalls() {
	return post.mock.calls.filter(([path]) => path === "/api/v1/lado/my-turn/handled").map(([, init]) => (init as { body: unknown }).body);
}

function selectedRow(): HTMLElement | null {
	return screen.getByRole("list", { name: "Waiting for you" }).querySelector("[aria-current='true']");
}

beforeEach(() => {
	get.mockReset();
	post.mockReset();
	navigate.mockReset();
	vi.restoreAllMocks();
	get.mockImplementation(async (path: string, init?: { params?: { path?: { sessionId?: string } } }) => route(path, init));
	post.mockImplementation(async (path: string) => (path === "/api/v1/lado/asks/answer" ? { data: { projectId: "gamma", ladoMode: true, workers: [], open: [], gone: [], nonBlocking: [], resolved: [] } } : { data: undefined }));
	myTurn = { items: [integration, dbChange, askItem], failedProjects: [{ projectId: "delta", projectName: "Delta" }] };
});

test("handles items from different projects in turn, each through its desktop confirmation, without leaving the page", async () => {
	const user = userEvent.setup();
	const approveIntegration = vi.spyOn(aoBridge.lado.presence, "approveIntegration").mockResolvedValue({
		status: "approved",
		integration: { approval: { id: "approval-1" } },
	} as never);
	const applyDbChanges = vi.spyOn(aoBridge.lado.presence, "applyDbChanges").mockResolvedValue({ status: "applied", run: { ...failedRun, state: "queued" } } as never);
	renderPage();

	expect(await screen.findByTestId("lado-my-turn-failed")).toHaveTextContent("Delta · Could not read");
	const list = screen.getByRole("list", { name: "Waiting for you" });
	expect(within(list).getAllByRole("listitem").map((row) => row.dataset.ladoMyTurnKind)).toEqual(["integration_approval", "db_change", "ask"]);
	expect(selectedRow()).toHaveTextContent("Alpha · #12");
	expect(screen.getByTestId("lado-my-turn-turn")).toHaveTextContent("Your turn · Approve the integration");

	myTurn = { ...myTurn, items: [dbChange, askItem] };
	await user.click(await screen.findByRole("button", { name: "Approve integration…" }));
	await waitFor(() => expect(approveIntegration).toHaveBeenCalledWith("alpha-7"));
	await waitFor(() => expect(handledCalls()).toEqual([{ projectId: "alpha", kind: "integration_approval", ref: "alpha-7" }]));

	// The approved item left the list: the next one, from another project, is selected.
	await waitFor(() => expect(selectedRow()).toHaveTextContent("Beta · #40"));
	const detail = screen.getByTestId("lado-my-turn-detail");
	expect(within(detail).getByRole("heading", { name: "Add the orders table" })).toBeInTheDocument();
	myTurn = { ...myTurn, items: [askItem] };
	await user.click(await within(detail).findByTestId("lado-db-change-retry"));
	await waitFor(() => expect(applyDbChanges).toHaveBeenCalledWith({ sessionId: "beta-3", prUrl: BETA_PR, phase: "pre_merge" }));
	await waitFor(() => expect(handledCalls()).toContainEqual({ projectId: "beta", kind: "db_change", ref: "beta-3" }));

	await waitFor(() => expect(selectedRow()).toHaveTextContent("Gamma · #7"));
	myTurn = { ...myTurn, items: [] };
	await user.type(screen.getByRole("textbox", { name: "Answer to lado-store" }), "Use main.");
	await user.click(screen.getByRole("button", { name: "Send" }));
	await waitFor(() => expect(handledCalls()).toContainEqual({ projectId: "gamma", kind: "ask", ref: question.key, sessionId: "gamma-2" }));
	expect(await screen.findByTestId("lado-my-turn-empty")).toHaveTextContent("Nothing waits for you");
	expect(navigate).not.toHaveBeenCalled();
});

test("a cancelled confirmation sends no handled record, and a failed record keeps the approval", async () => {
	const user = userEvent.setup();
	const approveIntegration = vi.spyOn(aoBridge.lado.presence, "approveIntegration").mockResolvedValueOnce({ status: "cancelled" } as never);
	renderPage();

	await user.click(await screen.findByRole("button", { name: "Approve integration…" }));
	await waitFor(() => expect(approveIntegration).toHaveBeenCalledTimes(1));
	expect(await screen.findByRole("button", { name: "Approve integration…" })).toBeEnabled();
	expect(handledCalls()).toEqual([]);

	approveIntegration.mockResolvedValueOnce({ status: "approved", integration: { approval: { id: "approval-1" } } } as never);
	post.mockRejectedValue(new Error("offline"));
	myTurn = { ...myTurn, items: [dbChange, askItem] };
	await user.click(screen.getByRole("button", { name: "Approve integration…" }));
	await waitFor(() => expect(handledCalls()).toHaveLength(1));
	await waitFor(() => expect(selectedRow()).toHaveTextContent("Beta · #40"));
	expect(screen.queryByText("offline")).not.toBeInTheDocument();
});

test("selects another item in place and keeps it while the list reads again", async () => {
	const user = userEvent.setup();
	renderPage();

	const list = await screen.findByRole("list", { name: "Waiting for you" });
	await user.click(within(list).getByRole("button", { name: /Gamma/ }));
	expect(selectedRow()).toHaveTextContent("Gamma · #7");
	expect(screen.getByTestId("lado-my-turn-turn")).toHaveTextContent("Your turn · A question waits for your answer · Answer the question");
	expect(screen.getByText("Which base branch should the part use?")).toBeInTheDocument();
	expect(navigate).not.toHaveBeenCalled();
});
