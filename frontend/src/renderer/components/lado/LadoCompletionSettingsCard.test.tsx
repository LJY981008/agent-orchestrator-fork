import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { appI18n } from "../../i18n";
import { apiClient } from "../../lib/api-client";
import { aoBridge } from "../../lib/bridge";
import * as completion from "../../lib/lado-completion";
import { LadoCompletionSettingsCard } from "./LadoCompletionSettingsCard";

vi.mock("../../lib/lado-completion", async (original) => ({
	...(await original<typeof import("../../lib/lado-completion")>()),
	fetchLadoCompletionSettings: vi.fn(),
	fetchLadoCompletionStats: vi.fn(),
}));

const DOLLAR = 1_000_000_000;

// What the daemon answers after the migration: observe, parts off, 5 checks.
const defaults: completion.LadoCompletionSettings = {
	mode: "observe",
	parts: false,
	maxChecks: 5,
	modeSince: "2026-12-01T00:00:00Z",
	observationDue: false,
	observationEndsAt: "2026-12-15T00:00:00Z",
};

const stats: completion.LadoCompletionStats = {
	since: "2026-12-01T00:00:00Z",
	checks: 12,
	judged: 11,
	complete: 7,
	incomplete: 4,
	agree: 5,
	disagree: 1,
	incompleteAgree: 3,
	incompleteDisagree: 1,
	incompleteUnrated: 0,
	judgeMedianMs: 4 * 60_000,
	judgeMaxMs: 12 * 60_000,
	costNanos: 4.4 * DOLLAR,
	costAverageNanos: 0.4 * DOLLAR,
	pricedChecks: 11,
	byState: [],
};

// What the daemon holds: a change the desktop app confirms is what the next read gets.
let held: completion.LadoCompletionSettings = defaults;

const confirmChange = () => vi.mocked(aoBridge.lado.presence.changeCompletionSettings);
const modeMenu = () => screen.findByRole("button", { name: "Mode" });
const partsSwitch = () => screen.getByRole("switch", { name: "Judge parts too" });
const capMenu = () => screen.getByRole("button", { name: "Checks before LADO stops for you" });

function renderCard() {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	render(
		<QueryClientProvider client={client}>
			<LadoCompletionSettingsCard />
		</QueryClientProvider>,
	);
}

async function choose(trigger: HTMLElement, option: string) {
	const user = userEvent.setup();
	await user.click(trigger);
	await user.click(await screen.findByRole("menuitem", { name: option }));
}

// LADO fork: Settings → Runs → Completion check (issue #122).
describe("LadoCompletionSettingsCard", () => {
	beforeEach(async () => {
		vi.resetAllMocks();
		await appI18n.changeLanguage("en");
		held = defaults;
		vi.mocked(completion.fetchLadoCompletionSettings).mockImplementation(async () => held);
		vi.mocked(completion.fetchLadoCompletionStats).mockResolvedValue(stats);
		vi.spyOn(aoBridge.lado.presence, "changeCompletionSettings").mockResolvedValue({ status: "cancelled" });
		vi.spyOn(apiClient, "PUT").mockResolvedValue({ data: undefined, error: { code: "LADO_PRESENCE_REQUIRED", message: "no" } } as never);
	});

	afterEach(cleanup);

	it("shows observe by default with parts off, the cap off outside enforce, and the observation stats", async () => {
		renderCard();
		expect(await modeMenu()).toHaveTextContent("Observe");
		expect(screen.getByText(/the verdict only recorded/)).toBeInTheDocument();
		expect(screen.getByTestId("lado-completion-mode-since")).toHaveTextContent("Since Dec 1, 2026");
		expect(partsSwitch()).not.toBeChecked();
		expect(partsSwitch()).toBeEnabled();
		// Only enforce stops for the developer.
		expect(capMenu()).toHaveTextContent("5 checks");
		expect(capMenu()).toBeDisabled();

		expect(await screen.findByTestId("lado-completion-stats-period")).toHaveTextContent("Since Dec 1, 2026, observing until Dec 15, 2026");
		expect(screen.getByTestId("lado-completion-stats-checks")).toHaveTextContent("12 checks: 11 judged, 7 complete, 4 incomplete");
		expect(screen.getByTestId("lado-completion-stats-ratings")).toHaveTextContent("3 right, 1 wrong, 0 not rated");
		expect(screen.getByTestId("lado-completion-stats-time")).toHaveTextContent("median 4 min, longest 12 min");
		expect(screen.getByTestId("lado-completion-stats-cost")).toHaveTextContent("$4.40 in all, $0.40 per check (11 checks with a known cost)");
		expect(screen.queryByTestId("lado-completion-observation-due")).not.toBeInTheDocument();
	});

	it("asks to decide on enforce once the observation period is over", async () => {
		held = { ...defaults, observationDue: true };
		renderCard();
		expect(await screen.findByTestId("lado-completion-observation-due")).toHaveTextContent("decide whether to switch to Enforce");
		expect(screen.getByText("Observation period over")).toBeInTheDocument();
		// The period no longer names an end.
		expect(await screen.findByTestId("lado-completion-stats-period")).toHaveTextContent(/^Since Dec 1, 2026$/);
	});

	it("sends every change through the desktop confirmation and shows only what the daemon holds", async () => {
		renderCard();
		// Cancelled: nothing changes.
		await choose(await modeMenu(), "Enforce");
		await waitFor(() => expect(confirmChange()).toHaveBeenCalledWith({ mode: "enforce", parts: false, maxChecks: 5 }));
		expect(await modeMenu()).toHaveTextContent("Observe");

		confirmChange().mockImplementation(async (settings) => {
			held = { ...held, ...settings, modeSince: "2026-12-16T00:00:00Z", observationEndsAt: null };
			return { status: "changed", settings: { ...settings, modeSince: held.modeSince } };
		});
		await choose(await modeMenu(), "Enforce");
		await waitFor(async () => expect(await modeMenu()).toHaveTextContent("Enforce"));
		expect(screen.getByText(/Runs that start under Enforce/)).toBeInTheDocument();
		await waitFor(() => expect(capMenu()).toBeEnabled());

		await userEvent.setup().click(partsSwitch());
		await waitFor(() => expect(confirmChange()).toHaveBeenLastCalledWith({ mode: "enforce", parts: true, maxChecks: 5 }));
		await waitFor(() => expect(partsSwitch()).toBeChecked());

		await choose(capMenu(), "3 checks");
		await waitFor(() => expect(confirmChange()).toHaveBeenLastCalledWith({ mode: "enforce", parts: true, maxChecks: 3 }));
		// The desktop app took every change; nothing went to the daemon directly.
		expect(apiClient.PUT).not.toHaveBeenCalled();
	});

	it("shows the daemon's refusal under the row that changed", async () => {
		confirmChange().mockResolvedValue({ status: "error", code: "LADO_PRESENCE_REQUIRED", message: "Confirm in the AO desktop app." });
		renderCard();
		await choose(await modeMenu(), "Off");
		expect(await screen.findByRole("alert")).toBeInTheDocument();
		expect(await modeMenu()).toHaveTextContent("Observe");
	});

	it("hides the stats and the parts switch's effect with the mode off", async () => {
		held = { ...defaults, mode: "off", observationEndsAt: null };
		renderCard();
		expect(await modeMenu()).toHaveTextContent("Off");
		expect(partsSwitch()).toBeDisabled();
		expect(screen.queryByTestId("lado-completion-stats")).not.toBeInTheDocument();
		expect(completion.fetchLadoCompletionStats).not.toHaveBeenCalled();
	});
});
