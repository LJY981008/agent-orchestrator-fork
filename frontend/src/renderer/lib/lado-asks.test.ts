import { beforeEach, describe, expect, it, vi } from "vitest";
import type { WorkspaceSession } from "../types/workspace";
import { apiClient } from "./api-client";
import {
	answerLadoAsk,
	fetchLadoAskCounts,
	fetchLadoAsks,
	ladoAskActivity,
	ladoAskNonBlocking,
	ladoAskNonBlockingCount,
	ladoAskOpenCount,
	resolveLadoAsk,
	toLadoWorkerChildren,
	type LadoAsk,
	type LadoAskList,
	type LadoAskWorker,
} from "./lado-asks";

const worker = (overrides: Partial<LadoAskWorker> = {}): LadoAskWorker => ({
	sessionId: "w-1",
	displayName: "lado-part",
	harness: "claude-code",
	activity: "idle",
	isTerminated: false,
	live: true,
	createdAt: "2026-12-14T00:00:00Z",
	updatedAt: "2026-12-14T01:00:00Z",
	taskId: "lado-task-1",
	issue: 129,
	...overrides,
});

const ask = (overrides: Partial<LadoAsk> = {}): LadoAsk => ({
	key: "ni:0123456789abcdef",
	kind: "needs_input",
	projectId: "p-1",
	sessionId: "w-1",
	taskId: "lado-task-1",
	issue: 129,
	question: "Which base branch?",
	repeatCount: 1,
	firstAskedAt: "2026-12-14T01:00:00Z",
	lastAskedAt: "2026-12-14T01:00:00Z",
	gone: false,
	...overrides,
});

const list = (overrides: Partial<LadoAskList> = {}): LadoAskList => ({
	projectId: "p-1",
	ladoMode: true,
	workers: [worker()],
	open: [],
	gone: [],
	nonBlocking: [],
	resolved: [],
	...overrides,
});

beforeEach(() => {
	vi.restoreAllMocks();
});

describe("Ask calls", () => {
	it("reads the list and the counts and sends answers and resolves to their routes", async () => {
		const answer = { data: list(), error: undefined } as never;
		const get = vi.spyOn(apiClient, "GET").mockResolvedValue(answer);
		const post = vi.spyOn(apiClient, "POST").mockResolvedValue(answer);

		await fetchLadoAsks("p-1");
		expect(get).toHaveBeenLastCalledWith("/api/v1/lado/projects/{projectId}/asks", { params: { path: { projectId: "p-1" } }, signal: undefined });
		await fetchLadoAskCounts();
		expect(get).toHaveBeenLastCalledWith("/api/v1/lado/asks/counts", { signal: undefined });

		const body = { projectId: "p-1", sessionId: "w-1", key: "ni:0123456789abcdef", text: "main" };
		expect(await answerLadoAsk(body)).toEqual(list());
		expect(post).toHaveBeenLastCalledWith("/api/v1/lado/asks/answer", { body });
		await resolveLadoAsk({ projectId: "p-1", sessionId: "w-1", key: "ni:0123456789abcdef" });
		expect(post).toHaveBeenLastCalledWith("/api/v1/lado/asks/resolve", { body: { projectId: "p-1", sessionId: "w-1", key: "ni:0123456789abcdef" } });
	});

	it("throws the daemon's code and details", async () => {
		const error = { code: "LADO_ASK_WORKER_GONE", message: "gone", details: { issue: 129 } };
		vi.spyOn(apiClient, "POST").mockResolvedValue({ data: undefined, error } as never);
		await expect(answerLadoAsk({ projectId: "p-1", sessionId: "w-1", key: "k", text: "x" })).rejects.toMatchObject({
			name: "LadoApiError",
			code: "LADO_ASK_WORKER_GONE",
			details: { issue: 129 },
		});
	});
});

describe("ladoAskOpenCount", () => {
	it("is the project's open count, 0 when the project is not listed", () => {
		const counts = { projects: [{ projectId: "p-1", open: 3, nonBlocking: 1 }] };
		expect(ladoAskOpenCount(counts, "p-1")).toBe(3);
		expect(ladoAskOpenCount(counts, "p-2")).toBe(0);
		expect(ladoAskOpenCount(undefined, "p-1")).toBe(0);
		// An answer that is not a count list reads as none.
		expect(ladoAskOpenCount({} as never, "p-1")).toBe(0);
	});
});

describe("ladoAskNonBlockingCount", () => {
	it("is the project's count of done reports' questions, apart from the open count", () => {
		const counts = { projects: [{ projectId: "p-1", open: 3, nonBlocking: 2 }] };
		expect(ladoAskNonBlockingCount(counts, "p-1")).toBe(2);
		expect(ladoAskOpenCount(counts, "p-1")).toBe(3);
		expect(ladoAskNonBlockingCount(counts, "p-2")).toBe(0);
		expect(ladoAskNonBlockingCount(undefined, "p-1")).toBe(0);
		// A daemon that does not count them yet.
		expect(ladoAskNonBlockingCount({ projects: [{ projectId: "p-1", open: 3 }] } as never, "p-1")).toBe(0);
	});
});

describe("ladoAskNonBlocking", () => {
	it("lists the done reports' questions, none from a daemon that does not list them", () => {
		const question = ask({ key: "rq:lado-report-question-1", kind: "report_question" });
		expect(ladoAskNonBlocking(list({ nonBlocking: [question] }))).toEqual([question]);
		expect(ladoAskNonBlocking(undefined)).toEqual([]);
		const { nonBlocking: _omitted, ...older } = list();
		expect(ladoAskNonBlocking(older as LadoAskList)).toEqual([]);
	});
});

describe("toLadoWorkerChildren", () => {
	const session = {
		id: "w-1",
		workspaceId: "p-1",
		title: "Part frontend",
		provider: "codex",
		status: "pr_open",
		activity: { state: "active", lastActivityAt: "2026-12-14T02:00:00Z" },
		isTerminated: false,
		updatedAt: "2026-12-14T02:00:00Z",
		prs: [{ url: "https://github.com/acme/app/pull/7", number: 7 }],
		branch: "lado/x/frontend",
	} as unknown as WorkspaceSession;

	it("takes the workspace session's facts when it knows the worker", () => {
		const [child] = toLadoWorkerChildren(list(), [session]);
		expect(child).toMatchObject({
			id: "w-1",
			title: "Part frontend",
			provider: "codex",
			status: "pr_open",
			activity: { state: "active" },
			branch: "lado/x/frontend",
			updatedAt: "2026-12-14T02:00:00Z",
		});
		expect(child?.prs).toHaveLength(1);
	});

	it("falls back to the Ask list's facts for a worker the workspace does not list", () => {
		const [child] = toLadoWorkerChildren(list(), []);
		expect(child).toEqual({
			id: "w-1",
			title: "lado-part",
			provider: "claude-code",
			status: "unknown",
			activity: { state: "idle", lastActivityAt: "2026-12-14T01:00:00Z" },
			isTerminated: false,
			updatedAt: "2026-12-14T01:00:00Z",
			prs: [],
			branch: "",
		});
		const [ended] = toLadoWorkerChildren(list({ workers: [worker({ isTerminated: true, displayName: "" })] }), []);
		expect(ended).toMatchObject({ title: "w-1", status: "terminated", isTerminated: true });
	});

	it("marks a live worker with an open question as needs_input, but not an ended one", () => {
		const asking = list({
			workers: [worker(), worker({ sessionId: "w-2", isTerminated: true })],
			open: [ask(), ask({ sessionId: "w-2" })],
		});
		const [live, ended] = toLadoWorkerChildren(asking, [session]);
		expect(live?.status).toBe("needs_input");
		expect(ended?.status).toBe("terminated");
		expect(toLadoWorkerChildren(undefined, [session])).toEqual([]);
	});

	it("leaves a worker whose only questions are its done report's where its status puts it", () => {
		const [child] = toLadoWorkerChildren(list({ nonBlocking: [ask({ key: "rq:lado-report-question-1", kind: "report_question" })] }), [session]);
		expect(child?.status).toBe("pr_open");
	});
});

describe("ladoAskActivity", () => {
	it("reads a chat request's activity with its decisions, and nothing for a needs-input question", () => {
		const activity = ladoAskActivity(
			ask({
				key: "chat:req-1",
				kind: "chat_approval",
				requestId: "req-1",
				activity: {
					kind: "activity",
					id: "act-1",
					turnId: "turn-1",
					sequence: 4,
					revision: 1,
					activityKind: "approval",
					status: "pending",
					summary: "Run npm test",
					requestId: "req-1",
					detail: { decisions: [{ id: "allow", label: "Allow", kind: "allow_once" }] },
					createdAt: "2026-12-14T01:00:00Z",
				} as never,
			}),
		);
		expect(activity).toMatchObject({ kind: "activity", requestId: "req-1", activityKind: "approval", status: "pending" });
		expect(activity?.decisions?.[0]).toMatchObject({ id: "allow" });
		expect(ladoAskActivity(ask())).toBeUndefined();
	});
});
