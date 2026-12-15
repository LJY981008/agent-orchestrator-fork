import { beforeEach, describe, expect, it, vi } from "vitest";
import { apiClient } from "./api-client";
import {
	approveLadoBundle,
	dismissLadoBundle,
	fetchLadoBundles,
	ladoBundleDefaultChoice,
	ladoBundleItemWaits,
	ladoBundleReleasableWaits,
	openLadoBundle,
	type LadoBundle,
} from "./lado-bundles";
import { LadoApiError } from "./lado";

const { approveBundleMock } = vi.hoisted(() => ({ approveBundleMock: vi.fn() }));

vi.mock("./api-client", () => ({
	apiClient: { POST: vi.fn(), GET: vi.fn() },
	apiErrorCode: (error: unknown) => (error as { code?: string } | undefined)?.code,
	apiErrorDetails: (error: unknown) => (error as { details?: Record<string, unknown> } | undefined)?.details,
	apiErrorMessage: (error: unknown, fallback: string) => (error as { message?: string } | undefined)?.message ?? fallback,
}));

vi.mock("./bridge", () => ({ aoBridge: { lado: { presence: { approveBundle: approveBundleMock } } } }));

const post = apiClient.POST as unknown as ReturnType<typeof vi.fn>;
const get = apiClient.GET as unknown as ReturnType<typeof vi.fn>;

// Stage 1 #A and #B, stage 2 #D, after #9; #B's issue changed.
function bundle(overrides: Partial<LadoBundle> = {}): LadoBundle {
	const item = (position: number, stage: number, task: string, issueChanged = false) => ({
		position,
		stage,
		taskId: `lado-task-${task}`,
		issue: `github:acme/demo#${task}`,
		title: task,
		revisionId: `rev-${task}`,
		revisionNumber: 1,
		sha256: "a".repeat(64),
		risk: "low",
		parts: 0,
		issueChanged,
		current: true,
		approvable: true,
	});
	return {
		id: "lado-bundle-1",
		projectId: "demo",
		orchestratorSessionId: "demo-orchestrator-1",
		state: "proposed",
		supersededCount: 0,
		after: [{ taskId: "lado-task-9", issue: "github:acme/demo#9" }],
		items: [item(0, 1, "A"), item(1, 1, "B", true), item(2, 2, "D")],
		createdAt: "2026-12-15T00:00:00Z",
		...overrides,
	};
}

describe("approval bundle choices", () => {
	it("starts from every approvable item at its stage, leaving out a changed issue", () => {
		const blocked = bundle();
		blocked.items[2] = { ...blocked.items[2], approvable: false };
		expect(ladoBundleDefaultChoice(bundle())).toEqual({
			items: [
				{ revisionId: "rev-A", stage: 1 },
				{ revisionId: "rev-D", stage: 2 },
			],
			dropWaits: [],
		});
		expect(ladoBundleDefaultChoice(blocked).items.map((item) => item.revisionId)).toEqual(["rev-A"]);
	});

	it("keeps a stage 1 item left out among stage 2's waits until it is released", () => {
		const only = [{ revisionId: "rev-D", stage: 2 }];
		expect(ladoBundleItemWaits(bundle(), { items: only, dropWaits: [] }).get("rev-D")).toEqual(["lado-task-9", "lado-task-A", "lado-task-B"]);
		expect(ladoBundleItemWaits(bundle(), { items: only, dropWaits: ["lado-task-A"] }).get("rev-D")).toEqual(["lado-task-9", "lado-task-B"]);
		expect(ladoBundleReleasableWaits(bundle(), only)).toEqual(["lado-task-9", "lado-task-A", "lado-task-B"]);
		// Moved to stage 1, #D waits only for the after task.
		expect(ladoBundleItemWaits(bundle(), { items: [{ revisionId: "rev-D", stage: 1 }], dropWaits: [] }).get("rev-D")).toEqual(["lado-task-9"]);
	});

	it("picks the newest open proposal", () => {
		expect(openLadoBundle([bundle({ id: "lado-bundle-2", state: "approved" }), bundle()])?.id).toBe("lado-bundle-1");
		expect(openLadoBundle([bundle({ state: "dismissed" })])).toBeUndefined();
	});
});

describe("approveLadoBundle", () => {
	beforeEach(() => vi.clearAllMocks());
	const choice = { items: [{ revisionId: "rev-D", stage: 2 }], dropWaits: ["lado-task-A"] };

	it("asks the desktop app with only the bundle, the kept items and the released waits", async () => {
		const approval = { bundle: bundle({ state: "approved" }), approvals: [] };
		approveBundleMock.mockResolvedValue({ status: "approved", approval });
		await expect(approveLadoBundle("lado-bundle-1", choice)).resolves.toEqual(approval);
		expect(approveBundleMock).toHaveBeenCalledWith({ bundleId: "lado-bundle-1", items: choice.items, dropWaits: ["lado-task-A"] });
		expect(post).not.toHaveBeenCalled();
	});

	it("resolves null on a cancel and throws the daemon's refusal", async () => {
		approveBundleMock.mockResolvedValueOnce({ status: "cancelled" });
		await expect(approveLadoBundle("lado-bundle-1", choice)).resolves.toBeNull();
		approveBundleMock.mockResolvedValueOnce({ status: "error", code: "LADO_BUNDLE_WAIT_CYCLE", message: "loop", details: { cycle: [] } });
		const error = await approveLadoBundle("lado-bundle-1", choice).catch((caught: unknown) => caught);
		expect(error).toBeInstanceOf(LadoApiError);
		expect(error).toMatchObject({ code: "LADO_BUNDLE_WAIT_CYCLE" });
		expect(post).not.toHaveBeenCalled();
	});

	it("posts the daemon's hashes itself without the desktop app", async () => {
		approveBundleMock.mockResolvedValue(null);
		get.mockImplementation(async (path: string) =>
			path === "/api/v1/lado/plans/{revisionId}"
				? { data: { task: { id: "lado-task-D" }, revision: { sha256: "d".repeat(64) } } }
				: { data: { snapshotSha256: "c".repeat(64) } },
		);
		post.mockResolvedValue({ data: { bundle: bundle({ state: "approved" }), approvals: [] } });
		await approveLadoBundle("lado-bundle-1", choice);
		expect(get).toHaveBeenCalledWith("/api/v1/lado/effective", { params: { query: { taskId: "lado-task-D" } } });
		expect(post).toHaveBeenCalledWith("/api/v1/lado/approval-bundles/{bundleId}/approve", {
			params: { path: { bundleId: "lado-bundle-1" } },
			body: { items: [{ revisionId: "rev-D", sha256: "d".repeat(64), policySha256: "c".repeat(64), stage: 2 }], dropWaits: ["lado-task-A"] },
		});
	});
});

describe("bundle reads", () => {
	beforeEach(() => vi.clearAllMocks());

	it("lists an orchestrator's bundles and dismisses one", async () => {
		get.mockResolvedValue({ data: { bundles: [bundle()] } });
		await expect(fetchLadoBundles("demo-orchestrator-1")).resolves.toHaveLength(1);
		expect(get).toHaveBeenCalledWith("/api/v1/lado/approval-bundles", { params: { query: { sessionId: "demo-orchestrator-1" } } });
		post.mockResolvedValue({ data: bundle({ state: "dismissed" }) });
		await expect(dismissLadoBundle("lado-bundle-1")).resolves.toMatchObject({ state: "dismissed" });
		get.mockResolvedValue({ error: { code: "LADO_BUNDLE_INVALID", message: "Name the orchestrator session." } });
		await expect(fetchLadoBundles("")).rejects.toMatchObject({ code: "LADO_BUNDLE_INVALID" });
	});
});
