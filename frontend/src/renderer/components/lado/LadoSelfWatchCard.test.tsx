import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { apiClient } from "../../lib/api-client";
import * as lado from "../../lib/lado";
import type { LadoSelfIncident, LadoSelfWatch, LadoSelfWatchInput } from "../../lib/lado-self-watch";
import { TooltipProvider } from "../ui/tooltip";
import { LadoSelfWatchCard } from "./LadoSelfWatchCard";

vi.mock("../../lib/lado", async (original) => ({
	...await original<typeof import("../../lib/lado")>(),
	fetchLadoProjectRepositories: vi.fn(),
	fetchLadoTasks: vi.fn(),
}));

const demo: lado.LadoRepository = { ref: "github:acme/demo", name: "demo", provider: "github", host: "github.example.test", path: "acme/demo" };
const fork: lado.LadoRepository = { ref: "github:acme/fork", name: "fork", provider: "github", host: "github.example.test", path: "acme/fork" };

function incident(fields: Partial<LadoSelfIncident> = {}): LadoSelfIncident {
	return {
		id: 7,
		source: "daemon_log",
		level: "error",
		kind: "lado verify: check run failed",
		location: "backend/internal/service/ladoverify/verify.go:120",
		count: 4,
		cycleCount: 4,
		firstSeenAt: "2026-12-16T00:00:00Z",
		lastSeenAt: "2026-12-16T01:00:00Z",
		state: "queued",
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
		settings: {
			enabled: true,
			sources: ["daemon_log", "lado_failure"],
			repository: "",
			errorMinCount: 3,
			warnMinCount: 20,
			dailyIssueCap: 3,
			autoPlan: false,
			autoPlanDailyCap: 2,
			analysisDailyCap: 5,
			analysisTimeoutMinutes: 30,
			redactTerms: ["Example Corp"],
		},
		today: { issues: 1, plans: 0, analyses: 2 },
		incidents: [],
		...fields,
	};
}

// What openapi-fetch hands back: the body on success, the error envelope on failure.
const ok = (data: unknown) => ({ data, error: undefined, response: new Response() }) as never;
const failed = (error: unknown) => ({ data: undefined, error, response: new Response(null, { status: 409 }) }) as never;

function serve(current: LadoSelfWatch) {
	vi.spyOn(apiClient, "GET").mockImplementation((async () => ok(current)) as never);
}

function renderCard() {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	return render(
		<QueryClientProvider client={client}>
			<TooltipProvider delayDuration={0}>
				<LadoSelfWatchCard projectId="demo" />
			</TooltipProvider>
		</QueryClientProvider>,
	);
}

beforeEach(() => {
	vi.mocked(lado.fetchLadoProjectRepositories).mockResolvedValue([demo]);
	vi.mocked(lado.fetchLadoTasks).mockResolvedValue([]);
});

afterEach(() => {
	cleanup();
	vi.restoreAllMocks();
	vi.mocked(lado.fetchLadoProjectRepositories).mockReset();
	vi.mocked(lado.fetchLadoTasks).mockReset();
});

test("shows the saved settings and the last 24 hours against their caps", async () => {
	serve(view());
	renderCard();

	const card = await screen.findByTestId("lado-self-watch-card");
	expect(await within(card).findByRole("switch", { name: "Watch LADO's failures" })).toBeChecked();
	expect(within(card).getByRole("switch", { name: "Daemon log" })).toBeChecked();
	expect(within(card).getByRole("switch", { name: "LADO failures" })).toBeChecked();
	expect(within(card).getByRole("switch", { name: "Flaky CI" })).not.toBeChecked();
	expect(within(card).getByRole("button", { name: "Errors before analysis" })).toHaveTextContent("3");
	expect(within(card).getByRole("button", { name: "Analysis time limit" })).toHaveTextContent("30 min");
	expect(within(card).getByTestId("lado-self-watch-redact-terms")).toHaveValue("Example Corp");
	expect(within(card).getByTestId("lado-self-watch-today")).toHaveTextContent("Issues 1/3 · Analyses 2/5 · Plans 0/2");
	// With auto plan off, its daily cap waits for it.
	expect(within(card).getByRole("button", { name: "Plans a day" })).toBeDisabled();
	// One repository: nothing to choose.
	expect(within(card).queryByRole("button", { name: "Issue repository" })).not.toBeInTheDocument();
	expect(within(card).getByTestId("lado-self-watch-save")).toBeDisabled();
	expect(within(card).queryByTestId("lado-self-watch-mode-off")).not.toBeInTheDocument();
	expect(within(card).queryByTestId("lado-self-watch-taken")).not.toBeInTheDocument();
});

test("saves every edit in one PUT and shows what the daemon kept", async () => {
	vi.mocked(lado.fetchLadoProjectRepositories).mockResolvedValue([demo, fork]);
	serve(view());
	const put = vi.spyOn(apiClient, "PUT").mockImplementation((async (_path: string, init: { body: LadoSelfWatchInput }) =>
		ok(view({ settings: { ...init.body, updatedAt: "2026-12-17T00:00:00Z" } }))) as never);
	renderCard();

	const card = await screen.findByTestId("lado-self-watch-card");
	await userEvent.click(await within(card).findByRole("switch", { name: "Flaky CI" }));
	await userEvent.click(within(card).getByRole("switch", { name: "Daemon log" }));
	await userEvent.click(within(card).getByRole("button", { name: "Errors before analysis" }));
	await userEvent.click(await screen.findByRole("menuitem", { name: "5" }));
	await userEvent.click(await within(card).findByRole("button", { name: "Issue repository" }));
	await userEvent.click(await screen.findByRole("menuitem", { name: "fork" }));
	await userEvent.click(within(card).getByRole("switch", { name: "Request a plan" }));
	const terms = within(card).getByTestId("lado-self-watch-redact-terms");
	await userEvent.type(terms, "{Enter} acme-internal {Enter}{Enter}Example Corp");
	expect(within(card).getByText("Unsaved changes")).toBeInTheDocument();

	await userEvent.click(within(card).getByTestId("lado-self-watch-save"));
	await waitFor(() => expect(put).toHaveBeenCalledTimes(1));
	expect(put.mock.calls[0]?.[1]).toEqual({
		params: { path: { projectId: "demo" } },
		body: {
			enabled: true,
			sources: ["lado_failure", "ci_flake"],
			repository: "github:acme/fork",
			errorMinCount: 5,
			warnMinCount: 20,
			dailyIssueCap: 3,
			autoPlan: true,
			autoPlanDailyCap: 2,
			analysisDailyCap: 5,
			analysisTimeoutMinutes: 30,
			redactTerms: ["Example Corp", "acme-internal"],
		},
	});
	await waitFor(() => expect(within(card).queryByText("Unsaved changes")).not.toBeInTheDocument());
	expect(within(card).getByTestId("lado-self-watch-redact-terms")).toHaveValue("Example Corp\nacme-internal");
	expect(within(card).getByRole("button", { name: "Plans a day" })).toBeEnabled();
});

test("names the project that already has self-watch on, and keeps the switch off", async () => {
	serve(view({ takenBy: "other", settings: { ...view().settings, enabled: false } }));
	renderCard();

	const card = await screen.findByTestId("lado-self-watch-card");
	expect(await within(card).findByTestId("lado-self-watch-taken")).toHaveTextContent("Self-watch is on in project other.");
	expect(within(card).getByRole("switch", { name: "Watch LADO's failures" })).toBeDisabled();
});

test("shows the daemon's refusal near the save button", async () => {
	serve(view({ settings: { ...view().settings, enabled: false } }));
	vi.spyOn(apiClient, "PUT").mockResolvedValue(
		failed({ code: "LADO_SELF_WATCH_TAKEN", message: "taken", details: { projectId: "other" } }),
	);
	renderCard();

	const card = await screen.findByTestId("lado-self-watch-card");
	await userEvent.click(await within(card).findByRole("switch", { name: "Watch LADO's failures" }));
	await userEvent.click(within(card).getByTestId("lado-self-watch-save"));
	expect(await within(card).findByRole("alert")).toHaveTextContent("Self-watch is already on in project other.");
});

test("says self-watch does not run while the LADO mode is off", async () => {
	serve(view({ ladoMode: false }));
	renderCard();

	expect(await screen.findByTestId("lado-self-watch-mode-off")).toHaveTextContent("The project's LADO mode is off");
});

test("lists incidents with their source, count, state and issue, and ignores one", async () => {
	const filed = incident({ id: 9, state: "filed", issueRef: "github:acme/demo#41", taskId: "task-41", lastSeenAt: "2026-12-16T05:00:00Z" });
	const held = incident({ id: 8, source: "ci_flake", kind: "flaky check go / backend", state: "held", held: "issue_cap", count: 2 });
	const ignored = incident({ id: 10, state: "collecting", ignored: true, upstreamCandidate: true });
	const queued = incident({ lastSeenAt: "2026-12-16T03:00:00Z" });
	serve(view({ incidents: [filed, held, ignored, queued] }));
	vi.mocked(lado.fetchLadoTasks).mockResolvedValue([
		{ id: "task-41", issue: { url: "https://github.example.test/acme/demo/issues/41" } } as unknown as lado.LadoTask,
	]);
	const post = vi.spyOn(apiClient, "POST").mockResolvedValue(ok(incident({ ignored: true })));
	renderCard();

	const card = await screen.findByTestId("lado-self-watch-card");
	const items = await within(card).findAllByTestId("lado-self-watch-incident");
	// Those that need a look first, the newest seen first among them; then the settled ones.
	expect(items.map((item) => item.getAttribute("data-state"))).toEqual(["queued", "held", "filed", "collecting"]);
	expect(items[0]).toHaveTextContent("lado verify: check run failed");
	expect(items[0]).toHaveTextContent("Daemon log");
	expect(items[0]).toHaveTextContent("Occurrences: 4");
	expect(items[0]).toHaveTextContent("Waiting for analysis");
	expect(items[1]).toHaveTextContent("Flaky CI");
	expect(items[1]).toHaveTextContent("On hold: daily issue limit");
	expect(await within(items[2]!).findByRole("link", { name: "Open issue acme/demo#41" })).toHaveAttribute(
		"href",
		"https://github.example.test/acme/demo/issues/41",
	);
	expect(items[3]).toHaveTextContent("Ignored");
	expect(items[3]).toHaveTextContent("Upstream candidate");
	expect(within(items[3]!).getByRole("button", { name: "Stop ignoring" })).toBeInTheDocument();

	await userEvent.click(within(items[0]!).getByRole("button", { name: "Ignore" }));
	await waitFor(() => expect(post).toHaveBeenCalledTimes(1));
	expect(post.mock.calls[0]).toEqual([
		"/api/v1/lado/projects/{projectId}/self-watch/incidents/{incidentId}/ignore",
		{ params: { path: { projectId: "demo", incidentId: 7 } }, body: { ignored: true } },
	]);
	await waitFor(() => expect(within(card).getAllByRole("button", { name: "Stop ignoring" })).toHaveLength(2));
});

test("shows a filed issue without a link while its task is unknown", async () => {
	serve(view({ incidents: [incident({ state: "linked", duplicateOf: "gitlab:grp/demo#3" })] }));
	renderCard();

	expect(await screen.findByTestId("lado-self-watch-incident-issue")).toHaveTextContent("grp/demo#3");
	expect(lado.fetchLadoTasks).not.toHaveBeenCalled();
});
