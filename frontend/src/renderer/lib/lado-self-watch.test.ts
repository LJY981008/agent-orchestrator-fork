import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { createFullAppI18n } from "../i18n/all-messages";
import { apiClient } from "./api-client";
import { LadoApiError } from "./lado";
import {
	fetchLadoSelfWatch,
	ladoSelfIncidentsOrdered,
	ladoSelfIssueText,
	ladoSelfRedactTerms,
	ladoSelfStateText,
	ladoSelfWatchActive,
	ladoSelfWatchDraft,
	ladoSelfWatchErrorText,
	ladoSelfWatchInput,
	ladoSelfWatchQueryKey,
	ladoSelfWatchRefetchInterval,
	ladoSelfWatchSameInput,
	LADO_SELF_WATCH_ACTIVE_REFRESH_MS,
	setLadoSelfIncidentIgnored,
	updateLadoSelfWatch,
	useSetLadoSelfIncidentIgnored,
	useUpdateLadoSelfWatch,
	type LadoSelfIncident,
	type LadoSelfWatch,
	type LadoSelfWatchSettings,
} from "./lado-self-watch";

const settings: LadoSelfWatchSettings = {
	enabled: true,
	sources: ["worker_report", "daemon_log"],
	repository: "",
	errorMinCount: 3,
	warnMinCount: 20,
	dailyIssueCap: 3,
	autoPlan: false,
	autoPlanDailyCap: 2,
	analysisDailyCap: 5,
	analysisTimeoutMinutes: 30,
	redactTerms: ["Example Corp", "acme-internal"],
};

function incident(fields: Partial<LadoSelfIncident> = {}): LadoSelfIncident {
	return {
		id: 7,
		source: "daemon_log",
		level: "error",
		kind: "lado verify: check run failed",
		location: "backend/internal/service/ladoverify/verify.go:120",
		count: 3,
		cycleCount: 3,
		firstSeenAt: "2026-12-16T00:00:00Z",
		lastSeenAt: "2026-12-16T01:00:00Z",
		state: "collecting",
		analysisAttempts: 0,
		upstreamCandidate: false,
		ignored: false,
		affectedSessions: [],
		affectedTasks: [],
		...fields,
	};
}

function view(fields: Partial<LadoSelfWatch> = {}): LadoSelfWatch {
	return {
		projectId: "demo",
		ladoMode: true,
		settings,
		today: { issues: 1, plans: 0, analyses: 2 },
		incidents: [],
		...fields,
	};
}

// What openapi-fetch hands back: the body on success, the error envelope on failure.
const ok = (data: unknown) => ({ data, error: undefined, response: new Response() }) as never;
const failed = (error: unknown) => ({ data: undefined, error, response: new Response(null, { status: 409 }) }) as never;

afterEach(() => {
	vi.restoreAllMocks();
});

describe("the draft", () => {
	it("keeps the sources in their fixed order and the redact terms one per line", () => {
		const draft = ladoSelfWatchDraft(settings);
		expect(draft.sources).toEqual(["daemon_log", "worker_report"]);
		expect(draft.redactTerms).toBe("Example Corp\nacme-internal");
		expect(ladoSelfWatchInput(draft)).toEqual({ ...settings, sources: ["daemon_log", "worker_report"] });
	});

	it("trims the redact terms and drops blank lines and repeats", () => {
		expect(ladoSelfRedactTerms("  Example Corp \n\n acme-internal\nExample Corp\n   ")).toEqual(["Example Corp", "acme-internal"]);
	});

	it("saves sources in their fixed order whatever order the developer turned them on in", () => {
		const draft = { ...ladoSelfWatchDraft(settings), sources: ["automation", "ci_flake", "daemon_log"] as const };
		expect(ladoSelfWatchInput({ ...draft, sources: [...draft.sources] }).sources).toEqual(["daemon_log", "ci_flake", "automation"]);
	});

	it("treats a whitespace-only edit of the redact terms as no change", () => {
		const draft = ladoSelfWatchDraft(settings);
		expect(ladoSelfWatchSameInput(draft, { ...draft, redactTerms: " Example Corp\n\nacme-internal \n" })).toBe(true);
		expect(ladoSelfWatchSameInput(draft, { ...draft, errorMinCount: 5 })).toBe(false);
	});
});

describe("the refresh", () => {
	it("reads the view every 15 seconds while an incident waits for or runs its analysis", () => {
		const interval = (incidents: LadoSelfIncident[]) => ladoSelfWatchRefetchInterval({ state: { data: view({ incidents }) } } as never);
		expect(interval([incident({ state: "queued" })])).toBe(LADO_SELF_WATCH_ACTIVE_REFRESH_MS);
		expect(interval([incident({ state: "analyzing" })])).toBe(15_000);
		expect(interval([incident({ state: "queued", ignored: true })])).toBe(false);
		expect(interval([incident({ state: "filed" }), incident({ id: 8, state: "held", held: "issue_cap" })])).toBe(false);
		expect(interval([])).toBe(false);
		expect(ladoSelfWatchActive(undefined)).toBe(false);
	});
});

describe("the incidents", () => {
	it("lists those that need a look first, then the newest seen", () => {
		const filed = incident({ id: 1, state: "filed", lastSeenAt: "2026-12-16T09:00:00Z" });
		const ignored = incident({ id: 2, ignored: true, lastSeenAt: "2026-12-16T08:00:00Z" });
		const older = incident({ id: 3, state: "held", held: "issue_cap", lastSeenAt: "2026-12-16T02:00:00Z" });
		const newer = incident({ id: 4, state: "queued", lastSeenAt: "2026-12-16T03:00:00Z" });
		expect(ladoSelfIncidentsOrdered([filed, ignored, older, newer]).map((known) => known.id)).toEqual([4, 3, 1, 2]);
	});

	it("reads an issue ref without its provider", () => {
		expect(ladoSelfIssueText("github:acme/demo#12")).toBe("acme/demo#12");
		expect(ladoSelfIssueText("gitlab:grp/demo#3")).toBe("grp/demo#3");
		expect(ladoSelfIssueText("acme/demo#12")).toBe("acme/demo#12");
	});

	it("says why a held incident waits, and that an ignored one is ignored", () => {
		const t = createFullAppI18n("en").t;
		expect(ladoSelfStateText(t, incident({ state: "held", held: "analysis_cap" }))).toBe("On hold: daily analysis limit");
		expect(ladoSelfStateText(t, incident({ state: "held" }))).toBe("On hold");
		expect(ladoSelfStateText(t, incident({ state: "queued", ignored: true }))).toBe("Ignored");
		expect(ladoSelfStateText(t, incident({ state: "analyzing" }))).toBe("Analyzing");
	});
});

describe("the API", () => {
	it("reads, saves and ignores through the self-watch routes", async () => {
		const get = vi.spyOn(apiClient, "GET").mockResolvedValue(ok(view()));
		const put = vi.spyOn(apiClient, "PUT").mockResolvedValue(ok(view()));
		const post = vi.spyOn(apiClient, "POST").mockResolvedValue(ok(incident({ ignored: true })));

		await expect(fetchLadoSelfWatch("demo")).resolves.toEqual(view());
		expect(get).toHaveBeenCalledWith("/api/v1/lado/projects/{projectId}/self-watch", { params: { path: { projectId: "demo" } } });

		await updateLadoSelfWatch("demo", settings);
		expect(put).toHaveBeenCalledWith("/api/v1/lado/projects/{projectId}/self-watch", { params: { path: { projectId: "demo" } }, body: settings });

		await expect(setLadoSelfIncidentIgnored("demo", 7, true)).resolves.toMatchObject({ id: 7, ignored: true });
		expect(post).toHaveBeenCalledWith("/api/v1/lado/projects/{projectId}/self-watch/incidents/{incidentId}/ignore", {
			params: { path: { projectId: "demo", incidentId: 7 } },
			body: { ignored: true },
		});
	});

	it("turns the daemon's error envelope into a LADO error with its code and details", async () => {
		vi.spyOn(apiClient, "PUT").mockResolvedValue(
			failed({ code: "LADO_SELF_WATCH_TAKEN", message: "self-watch is on in another project", details: { projectId: "other" } }),
		);
		const error = await updateLadoSelfWatch("demo", settings).catch((caught: unknown) => caught);
		expect(error).toBeInstanceOf(LadoApiError);
		expect(error).toMatchObject({ code: "LADO_SELF_WATCH_TAKEN", details: { projectId: "other" } });
	});
});

describe("the hooks", () => {
	function wrapper() {
		const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
		const Wrapper = ({ children }: { children: ReactNode }) => createElement(QueryClientProvider, { client }, children);
		return { client, Wrapper };
	}

	it("puts the saved view in the cache", async () => {
		const saved = view({ settings: { ...settings, errorMinCount: 5 } });
		const put = vi.spyOn(apiClient, "PUT").mockResolvedValue(ok(saved));
		const { client, Wrapper } = wrapper();
		client.setQueryData(ladoSelfWatchQueryKey("demo"), view());
		const { result } = renderHook(() => useUpdateLadoSelfWatch("demo"), { wrapper: Wrapper });

		act(() => result.current.mutate({ ...settings, errorMinCount: 5 }));
		await waitFor(() => expect(result.current.isSuccess).toBe(true));
		// The fetcher gets exactly the project and the body, not TanStack's mutation context.
		expect(put).toHaveBeenCalledTimes(1);
		expect(put.mock.calls[0]?.[1]).toEqual({ params: { path: { projectId: "demo" } }, body: { ...settings, errorMinCount: 5 } });
		expect(client.getQueryData<LadoSelfWatch>(ladoSelfWatchQueryKey("demo"))?.settings.errorMinCount).toBe(5);
	});

	it("replaces only the incident the daemon answered for", async () => {
		vi.spyOn(apiClient, "POST").mockResolvedValue(ok(incident({ id: 8, ignored: true })));
		const { client, Wrapper } = wrapper();
		client.setQueryData(ladoSelfWatchQueryKey("demo"), view({ incidents: [incident({ id: 7 }), incident({ id: 8 })] }));
		const { result } = renderHook(() => useSetLadoSelfIncidentIgnored("demo"), { wrapper: Wrapper });

		act(() => result.current.mutate({ incidentId: 8, ignored: true }));
		await waitFor(() => expect(result.current.isSuccess).toBe(true));
		const incidents = client.getQueryData<LadoSelfWatch>(ladoSelfWatchQueryKey("demo"))?.incidents ?? [];
		expect(incidents.map((known) => [known.id, known.ignored])).toEqual([
			[7, false],
			[8, true],
		]);
	});
});

describe("the error text", () => {
	const t = createFullAppI18n("en").t;

	it("names the setting the daemon refused", () => {
		const error = new LadoApiError("bad", "LADO_SELF_WATCH_INVALID", { field: "analysisTimeoutMinutes" });
		expect(ladoSelfWatchErrorText(t, error)).toBe("The daemon refused Analysis time limit. Check the value.");
		const unknown = new LadoApiError("bad", "LADO_SELF_WATCH_INVALID", { field: "something" });
		expect(ladoSelfWatchErrorText(t, unknown)).toContain("something");
	});

	it("names the project that has self-watch on", () => {
		const error = new LadoApiError("taken", "LADO_SELF_WATCH_TAKEN", { projectId: "other" });
		expect(ladoSelfWatchErrorText(t, error)).toBe("Self-watch is already on in project other.");
	});

	it("says a gone incident is gone and a failed store is LADO's", () => {
		expect(ladoSelfWatchErrorText(t, new LadoApiError("gone", "LADO_SELF_INCIDENT_NOT_FOUND"))).toBe("This incident no longer exists.");
		expect(ladoSelfWatchErrorText(t, new LadoApiError("failed", "LADO_SELF_WATCH_FAILED"))).toBe(t("lado.error.internal"));
	});

	it("reads in Korean too", () => {
		const ko = createFullAppI18n("ko").t;
		expect(ladoSelfWatchErrorText(ko, new LadoApiError("taken", "LADO_SELF_WATCH_TAKEN", { projectId: "other" }))).toBe(
			"other 프로젝트에서 자가 감시가 이미 켜져 있습니다.",
		);
	});
});
