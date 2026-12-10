import { beforeEach, describe, expect, it, vi } from "vitest";
import { appCatalogs } from "../i18n/all-messages";
import { apiClient } from "./api-client";
import { LadoApiError, type LadoVerification } from "./lado";
import {
	checkLadoUpstreamSync,
	fetchLadoUpstreamSync,
	type LadoUpstreamSync,
	ladoCommitUpstream,
	ladoMergeMethodToSend,
	ladoUpstreamRefText,
	ladoUpstreamSyncDraft,
	ladoUpstreamSyncErrorText,
	ladoUpstreamSyncInput,
	ladoUpstreamSyncInvalidFields,
	ladoUpstreamSyncPR,
	ladoUpstreamSyncSameDraft,
	updateLadoUpstreamSync,
} from "./lado-upstream-sync";

vi.mock("./api-client", () => ({
	apiClient: { POST: vi.fn(), GET: vi.fn(), PUT: vi.fn() },
	apiErrorCode: (error: unknown) => (error as { code?: string } | undefined)?.code,
	apiErrorDetails: (error: unknown) => (error as { details?: Record<string, unknown> } | undefined)?.details,
	apiErrorMessage: (error: unknown, fallback: string) => (error as { message?: string } | undefined)?.message ?? fallback,
}));

const post = apiClient.POST as unknown as ReturnType<typeof vi.fn>;
const get = apiClient.GET as unknown as ReturnType<typeof vi.fn>;
const put = apiClient.PUT as unknown as ReturnType<typeof vi.fn>;

const upstreamSyncDefaults: LadoUpstreamSync = {
	projectId: "demo",
	remote: "",
	remoteUrl: "",
	branch: "main",
	ref: "",
	checkEnabled: false,
	intervalDays: 7,
	commitThreshold: 200,
	overlapThreshold: 0,
	minIntervalDays: 1,
	maxIntervalDays: 30,
	minCommitThreshold: 1,
	maxCommitThreshold: 100000,
	maxOverlapThreshold: 10000,
};

function record(upstream?: { sync: boolean; ref: string; sha: string; excluded: number }): Pick<LadoVerification, "items"> {
	return { items: [{ kind: "commit_messages", outcome: "pass", details: { commits: [], ...(upstream ? { upstream } : {}) } }] };
}

const en = appCatalogs.en;
const t = ((key: string, values?: Record<string, unknown>) =>
	String(en[key as keyof typeof en] ?? key).replace(/\{\{(\w+)\}\}/g, (_, name: string) => String(values?.[name] ?? ""))) as never;

beforeEach(() => vi.resetAllMocks());

describe("upstream sync API", () => {
	it("reads, saves and checks the project's setting", async () => {
		get.mockResolvedValue({ data: upstreamSyncDefaults, error: undefined });
		put.mockResolvedValue({ data: upstreamSyncDefaults, error: undefined });
		post.mockResolvedValue({ data: upstreamSyncDefaults, error: undefined });
		await fetchLadoUpstreamSync("demo");
		const input = { remote: "upstream", branch: "main", checkEnabled: true, intervalDays: 7, commitThreshold: 200, overlapThreshold: 0 };
		await updateLadoUpstreamSync("demo", input);
		await checkLadoUpstreamSync("demo");
		expect(get).toHaveBeenCalledWith("/api/v1/lado/projects/{projectId}/upstream-sync", { params: { path: { projectId: "demo" } }, signal: undefined });
		expect(put).toHaveBeenCalledWith("/api/v1/lado/projects/{projectId}/upstream-sync", { params: { path: { projectId: "demo" } }, body: input });
		expect(post).toHaveBeenCalledWith("/api/v1/lado/projects/{projectId}/upstream-sync/check", { params: { path: { projectId: "demo" } } });
	});

	it("keeps the daemon's refusal", async () => {
		put.mockResolvedValue({
			data: undefined,
			error: { code: "LADO_UPSTREAM_SYNC_INVALID", message: "the remote has the base remote's URL", details: { field: "remote" } },
		});
		const error = await updateLadoUpstreamSync("demo", ladoUpstreamSyncInput(ladoUpstreamSyncDraft(upstreamSyncDefaults))).catch((caught) => caught);
		expect(error).toMatchObject({ code: "LADO_UPSTREAM_SYNC_INVALID", details: { field: "remote" } });
		expect(ladoUpstreamSyncErrorText(t, error)).toBe("Remote: the remote has the base remote's URL");
		expect(ladoUpstreamSyncErrorText(t, new LadoApiError("x", "LADO_UPSTREAM_SYNC_NOT_FOUND"))).toBe(
			"Upstream sync works only in a LADO project with one repository.",
		);
	});
});

describe("upstream sync draft", () => {
	it("checks the numbers against the daemon's ranges and trims the request", () => {
		const draft = ladoUpstreamSyncDraft(upstreamSyncDefaults);
		expect(ladoUpstreamSyncInvalidFields(draft, upstreamSyncDefaults)).toEqual([]);
		expect(ladoUpstreamSyncInvalidFields({ ...draft, intervalDays: "31", commitThreshold: "0", overlapThreshold: "1.5" }, upstreamSyncDefaults)).toEqual([
			"intervalDays",
			"commitThreshold",
			"overlapThreshold",
		]);
		const edited = { ...draft, remote: " upstream ", intervalDays: " 14 " };
		expect(ladoUpstreamSyncSameDraft(edited, draft)).toBe(false);
		expect(ladoUpstreamSyncInput(edited)).toEqual({ remote: "upstream", branch: "main", checkEnabled: false, intervalDays: 14, commitThreshold: 200, overlapThreshold: 0 });
	});
});

describe("upstream sync PRs", () => {
	const sync = { sync: true, ref: "refs/remotes/upstream/main", sha: "7e8f9a0b".padEnd(40, "1"), excluded: 3 };

	it("reads a short summary or a full record", () => {
		expect(ladoUpstreamSyncPR({ upstreamSync: true })).toBe(true);
		expect(ladoUpstreamSyncPR(record(sync))).toBe(true);
		expect(ladoUpstreamSyncPR(record({ ...sync, sync: false }), { upstreamSync: false }, null, undefined)).toBe(false);
		expect(ladoUpstreamSyncPR(record())).toBe(false);
		expect(ladoCommitUpstream(record(sync))).toEqual(sync);
		expect(ladoUpstreamRefText(sync)).toBe("upstream/main @7e8f9a0");
		expect(ladoUpstreamRefText({ ref: sync.ref, sha: "" })).toBe("upstream/main");
	});

	it("sends a merge commit for a sync unless the developer picked a method", () => {
		expect(ladoMergeMethodToSend(true, null)).toBe("merge");
		expect(ladoMergeMethodToSend(true, "squash")).toBe("squash");
		expect(ladoMergeMethodToSend(false, null)).toBeUndefined();
		expect(ladoMergeMethodToSend(false, "merge")).toBe("merge");
	});
});
