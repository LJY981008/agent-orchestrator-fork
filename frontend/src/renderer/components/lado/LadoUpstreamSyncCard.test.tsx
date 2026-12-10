import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { LadoApiError } from "../../lib/lado";
import * as upstream from "../../lib/lado-upstream-sync";
import { LadoUpstreamSyncCard } from "./LadoUpstreamSyncCard";

vi.mock("../../lib/lado-upstream-sync", async (original) => ({
	...await original<typeof import("../../lib/lado-upstream-sync")>(),
	fetchLadoUpstreamSync: vi.fn(),
	updateLadoUpstreamSync: vi.fn(),
	checkLadoUpstreamSync: vi.fn(),
}));

const UPSTREAM_SHA = "7e8f9a0b".padEnd(40, "1");

function setting(fields: Partial<upstream.LadoUpstreamSync> = {}): upstream.LadoUpstreamSync {
	return {
		projectId: "demo",
		remote: "upstream",
		remoteUrl: "https://github.com/acme/upstream.git",
		branch: "main",
		ref: "refs/remotes/upstream/main",
		checkEnabled: true,
		intervalDays: 7,
		commitThreshold: 200,
		overlapThreshold: 0,
		minIntervalDays: 1,
		maxIntervalDays: 30,
		minCommitThreshold: 1,
		maxCommitThreshold: 100000,
		maxOverlapThreshold: 10000,
		...fields,
	};
}

function renderCard() {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	return render(
		<QueryClientProvider client={client}>
			<LadoUpstreamSyncCard projectId="demo" />
		</QueryClientProvider>,
	);
}

beforeEach(() => {
	vi.resetAllMocks();
});

afterEach(cleanup);

test("saves the draft in one PUT and follows the daemon's answer", async () => {
	const user = userEvent.setup();
	vi.mocked(upstream.fetchLadoUpstreamSync).mockResolvedValue(setting({ remote: "", remoteUrl: "", ref: "", checkEnabled: false }));
	vi.mocked(upstream.updateLadoUpstreamSync).mockImplementation(async (_projectId, input) => setting({ ...input, remoteUrl: "https://github.com/acme/upstream.git" }));
	renderCard();

	const save = await screen.findByTestId("lado-upstream-sync-save");
	expect(save).toBeDisabled();
	expect(screen.getByTestId("lado-upstream-sync-check")).toBeDisabled();
	await user.type(screen.getByRole("textbox", { name: "Remote" }), "upstream");
	await user.click(screen.getByRole("switch", { name: "Periodic check" }));
	const interval = screen.getByRole("textbox", { name: "Interval (days)" });
	await user.clear(interval);
	await user.type(interval, "14");
	const overlap = screen.getByRole("textbox", { name: "Overlapping file threshold" });
	await user.clear(overlap);
	await user.type(overlap, "30");
	expect(screen.getByText("Unsaved changes")).toBeInTheDocument();
	await user.click(save);

	await waitFor(() =>
		expect(upstream.updateLadoUpstreamSync).toHaveBeenCalledWith("demo", {
			remote: "upstream",
			branch: "main",
			checkEnabled: true,
			intervalDays: 14,
			commitThreshold: 200,
			overlapThreshold: 30,
		}),
	);
	expect(await screen.findByTestId("lado-upstream-sync-url")).toHaveTextContent("Pinned URL: https://github.com/acme/upstream.git");
	expect(screen.queryByText("Unsaved changes")).not.toBeInTheDocument();
	expect(screen.getByTestId("lado-upstream-sync-check")).toBeEnabled();
});

test("marks a number out of range and shows the daemon's refusal by its field", async () => {
	const user = userEvent.setup();
	vi.mocked(upstream.fetchLadoUpstreamSync).mockResolvedValue(setting());
	vi.mocked(upstream.updateLadoUpstreamSync).mockRejectedValue(
		new LadoApiError("the remote has the base remote's URL", "LADO_UPSTREAM_SYNC_INVALID", { field: "remote" }),
	);
	renderCard();

	const interval = await screen.findByRole("textbox", { name: "Interval (days)" });
	await user.clear(interval);
	await user.type(interval, "31");
	expect(screen.getByTestId("lado-upstream-sync-range-intervalDays")).toHaveTextContent("Enter a whole number from 1 to 30.");
	expect(interval).toHaveAttribute("aria-invalid", "true");
	expect(screen.getByTestId("lado-upstream-sync-save")).toBeDisabled();

	await user.clear(interval);
	await user.type(interval, "10");
	await user.click(screen.getByTestId("lado-upstream-sync-save"));
	expect(await screen.findByTestId("lado-upstream-sync-error")).toHaveTextContent("Remote: the remote has the base remote's URL");
});

test("checks now with a POST and shows the last check with the sync issue", async () => {
	const user = userEvent.setup();
	vi.mocked(upstream.fetchLadoUpstreamSync).mockResolvedValue(setting());
	vi.mocked(upstream.checkLadoUpstreamSync).mockResolvedValue(
		setting({
			syncTaskId: "lado-task-9",
			syncIssueRef: "github:acme/fork#136",
			lastCheck: { at: "2026-12-10T00:00:00Z", upstreamSha: UPSTREAM_SHA, baseSha: "c".repeat(40), newCommits: 412, overlapFiles: 9, outcome: "issue_created" },
		}),
	);
	renderCard();

	expect(await screen.findByTestId("lado-upstream-sync-last-check")).toHaveTextContent("Not checked yet");
	await user.click(screen.getByTestId("lado-upstream-sync-check"));
	await waitFor(() => expect(upstream.checkLadoUpstreamSync).toHaveBeenCalledWith("demo"));
	const last = await screen.findByTestId("lado-upstream-sync-last-check");
	expect(last).toHaveAttribute("data-outcome", "issue_created");
	expect(last).toHaveTextContent("412 new commits · 9 overlapping files · Sync issue created");
	expect(screen.getByRole("link", { name: "github:acme/fork#136" })).toHaveAttribute("href", "https://github.com/acme/fork/issues/136");
	expect(upstream.updateLadoUpstreamSync).not.toHaveBeenCalled();
});

test("shows a failed check's error and a refused check under the button", async () => {
	const user = userEvent.setup();
	vi.mocked(upstream.fetchLadoUpstreamSync).mockResolvedValue(
		setting({ lastCheck: { at: "2026-12-10T00:00:00Z", upstreamSha: "", baseSha: "", newCommits: 0, overlapFiles: 0, outcome: "error", error: "fetch upstream: exit status 128" } }),
	);
	vi.mocked(upstream.checkLadoUpstreamSync).mockRejectedValue(new LadoApiError("x", "LADO_UPSTREAM_SYNC_FAILED"));
	renderCard();

	const last = await screen.findByTestId("lado-upstream-sync-last-check");
	expect(last).toHaveTextContent("Check failed");
	expect(last).not.toHaveTextContent("new commit");
	expect(screen.getByTestId("lado-upstream-sync-last-error")).toHaveTextContent("fetch upstream: exit status 128");
	await user.click(screen.getByTestId("lado-upstream-sync-check"));
	expect(await screen.findByTestId("lado-upstream-sync-check-error")).toHaveTextContent("LADO could not read the project's remotes.");
});

test("reads the setting again after a check that failed, for the failure the daemon recorded", async () => {
	const user = userEvent.setup();
	vi.mocked(upstream.fetchLadoUpstreamSync)
		.mockResolvedValueOnce(setting())
		.mockResolvedValue(
			setting({ lastCheck: { at: "2026-12-10T00:00:00Z", upstreamSha: "", baseSha: "", newCommits: 0, overlapFiles: 0, outcome: "error", error: "fetch upstream: exit status 128" } }),
		);
	vi.mocked(upstream.checkLadoUpstreamSync).mockRejectedValue(new LadoApiError("x", "LADO_UPSTREAM_SYNC_FAILED"));
	renderCard();

	expect(await screen.findByTestId("lado-upstream-sync-last-check")).toHaveTextContent("Not checked yet");
	await user.click(screen.getByTestId("lado-upstream-sync-check"));
	expect(await screen.findByTestId("lado-upstream-sync-check-error")).toHaveTextContent("LADO could not read the project's remotes.");
	expect(await screen.findByTestId("lado-upstream-sync-last-error")).toHaveTextContent("fetch upstream: exit status 128");
	expect(screen.getByTestId("lado-upstream-sync-last-check")).toHaveAttribute("data-outcome", "error");
});
