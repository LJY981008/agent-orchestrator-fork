import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { apiClient } from "../../lib/api-client";
import { aoBridge } from "../../lib/bridge";
import type { LadoBundle } from "../../lib/lado-bundles";
import { LadoApprovalBundleDock } from "./LadoApprovalBundleDock";

// Stage 1 #A (high risk, 3 parts) and #B (issue changed), stage 2 #D, after #9.
function bundle(overrides: Partial<LadoBundle> = {}): LadoBundle {
	const item = (position: number, stage: number, task: string, fields: Partial<LadoBundle["items"][number]> = {}) => ({
		position,
		stage,
		taskId: `lado-task-${task}`,
		issue: `github:acme/demo#${task}`,
		title: `Task ${task}`,
		revisionId: `rev-${task}`,
		revisionNumber: 2,
		sha256: "a".repeat(64),
		risk: "low",
		parts: 0,
		issueChanged: false,
		current: true,
		approvable: true,
		...fields,
	});
	return {
		id: "lado-bundle-1",
		projectId: "demo",
		orchestratorSessionId: "demo-orchestrator-1",
		state: "proposed",
		note: "A first, D after it",
		supersededCount: 1,
		after: [{ taskId: "lado-task-9", issue: "github:acme/demo#9" }],
		items: [item(0, 1, "A", { risk: "high", parts: 3, revisionNumber: 4 }), item(1, 1, "B", { issueChanged: true }), item(2, 2, "D")],
		createdAt: "2026-12-15T00:00:00Z",
		...overrides,
	};
}

function renderDock(bundles: LadoBundle[] = [bundle()]) {
	const get = vi.spyOn(apiClient, "GET").mockResolvedValue({ data: { bundles } } as never);
	const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
	const view = render(
		<QueryClientProvider client={client}>
			<LadoApprovalBundleDock sessionId="demo-orchestrator-1" />
		</QueryClientProvider>,
	);
	return { ...view, get, client };
}

function approveBundleSpy(result: unknown) {
	const presence = aoBridge.lado?.presence;
	if (!presence) throw new Error("the test bridge has no presence");
	return vi.spyOn(presence, "approveBundle").mockResolvedValue(result as never);
}

const row = (revisionId: string) => document.querySelector(`[data-lado-bundle-item="${revisionId}"]`) as HTMLElement;

describe("LadoApprovalBundleDock", () => {
	afterEach(() => {
		vi.restoreAllMocks();
	});

	it("shows nothing without an open proposal", async () => {
		const { container, get } = renderDock([bundle({ state: "dismissed" })]);
		await waitFor(() => expect(get).toHaveBeenCalled());
		expect(container).toBeEmptyDOMElement();
	});

	it("shows each plan with its revision, risk, parts, issue change and waits", async () => {
		renderDock();
		await screen.findByText("The orchestrator proposes this approval order");
		expect(screen.getByText("Replaces earlier proposals: 1")).toBeInTheDocument();
		expect(screen.getByText("A first, D after it")).toBeInTheDocument();
		const a = within(row("rev-A"));
		expect(a.getByText("#A Task A")).toBeInTheDocument();
		expect(a.getByText("revision 4")).toBeInTheDocument();
		expect(a.getByText("risk high")).toBeInTheDocument();
		expect(a.getByText("parts 3")).toBeInTheDocument();
		expect(a.getByText("Starts after #9 merge")).toBeInTheDocument();
		// The changed issue is shown and left out until the developer includes it.
		const b = within(row("rev-B"));
		expect(b.getByText("Issue changed")).toBeInTheDocument();
		expect(b.getByRole("checkbox", { name: "Include #B Task B" })).not.toBeChecked();
		// Stage 2 waits for both stage 1 tasks, the one left out included.
		expect(within(row("rev-D")).getByText("Starts after #9, #A, #B merge")).toBeInTheDocument();
		expect(screen.getByRole("button", { name: "Approve (2)" })).toBeEnabled();
	});

	it("shows each plan's sha in short with the whole sha on hover", async () => {
		const sha = "0123456789abcdef".repeat(4);
		const shown = bundle();
		shown.items[0] = { ...shown.items[0], sha256: sha };
		renderDock([shown]);
		await screen.findByText("#A Task A");
		const short = within(row("rev-A")).getByText("sha256 0123456789ab");
		expect(short).toHaveAttribute("title", sha);
		expect(short).toHaveClass("font-mono");
	});

	it("disables a plan that is no longer the latest or cannot be approved", async () => {
		const stale = bundle();
		stale.items[0] = { ...stale.items[0], current: false };
		renderDock([stale]);
		await screen.findByText("#A Task A");
		const a = within(row("rev-A"));
		expect(a.getByRole("checkbox")).toBeDisabled();
		expect(a.getByRole("checkbox")).not.toBeChecked();
		expect(a.getByText("A newer plan exists")).toBeInTheDocument();
	});

	it("sends the items kept, their stages and the waits released, then shows the bundle approved", async () => {
		const approve = approveBundleSpy({ status: "approved", approval: { bundle: bundle({ state: "approved" }), approvals: [] } });
		renderDock();
		await screen.findByText("#A Task A");
		// Leave #A out: #D still waits for it until the developer releases it.
		fireEvent.click(within(row("rev-A")).getByRole("checkbox", { name: "Include #A Task A" }));
		expect(within(row("rev-D")).getByText("Starts after #9, #A, #B merge")).toBeInTheDocument();
		const waitA = document.querySelector('[data-lado-bundle-wait="lado-task-A"]') as HTMLElement;
		expect(within(waitA).getByText("#A · left out")).toBeInTheDocument();
		fireEvent.click(within(waitA).getByRole("button", { name: "Release" }));
		expect(within(row("rev-D")).getByText("Starts after #9, #B merge")).toBeInTheDocument();
		fireEvent.click(screen.getByRole("button", { name: "Approve (1)" }));
		await waitFor(() =>
			expect(approve).toHaveBeenCalledWith({ bundleId: "lado-bundle-1", items: [{ revisionId: "rev-D", stage: 2 }], dropWaits: ["lado-task-A"] }),
		);
		expect(await screen.findByText("Approved 1 plans. Each starts after the tasks it waits for merge.")).toBeInTheDocument();
		expect(document.querySelector("[data-lado-bundle]")).toHaveAttribute("data-state", "approved");
	});

	it("leaves out a kept plan that a poll shows can no longer be approved", async () => {
		const approve = approveBundleSpy({ status: "approved", approval: { bundle: bundle({ state: "approved" }), approvals: [] } });
		const { get, client } = renderDock();
		await screen.findByText("#D Task D");
		// A change makes a draft that keeps #A.
		fireEvent.click(within(row("rev-D")).getByRole("button", { name: "Move to an earlier stage" }));
		expect(screen.getByRole("button", { name: "Approve (2)" })).toBeEnabled();
		// Then #A gets a newer plan: it is left out, so the rest can still be approved.
		const stale = bundle();
		stale.items[0] = { ...stale.items[0], current: false };
		get.mockResolvedValue({ data: { bundles: [stale] } } as never);
		await act(() => client.invalidateQueries());
		await within(row("rev-A")).findByText("A newer plan exists");
		const a = within(row("rev-A")).getByRole("checkbox", { name: "Include #A Task A" });
		expect(a).not.toBeChecked();
		expect(a).toBeDisabled();
		expect(within(row("rev-D")).getByText("Starts after #9 merge")).toBeInTheDocument();
		fireEvent.click(screen.getByRole("button", { name: "Approve (1)" }));
		await waitFor(() =>
			expect(approve).toHaveBeenCalledWith({ bundleId: "lado-bundle-1", items: [{ revisionId: "rev-D", stage: 1 }], dropWaits: [] }),
		);
	});

	it("moves a plan to another stage", async () => {
		const approve = approveBundleSpy({ status: "approved", approval: { bundle: bundle({ state: "approved" }), approvals: [] } });
		renderDock();
		await screen.findByText("#D Task D");
		fireEvent.click(within(row("rev-D")).getByRole("button", { name: "Move to an earlier stage" }));
		expect(within(row("rev-D")).getByText("Stage 1")).toBeInTheDocument();
		expect(within(row("rev-D")).getByText("Starts after #9 merge")).toBeInTheDocument();
		fireEvent.click(screen.getByRole("button", { name: "Approve (2)" }));
		await waitFor(() =>
			expect(approve).toHaveBeenCalledWith({
				bundleId: "lado-bundle-1",
				items: [
					{ revisionId: "rev-A", stage: 1 },
					{ revisionId: "rev-D", stage: 1 },
				],
				dropWaits: [],
			}),
		);
	});

	it("keeps the card open when the developer cancels, and shows a refusal", async () => {
		const approve = approveBundleSpy({ status: "cancelled" });
		renderDock();
		fireEvent.click(await screen.findByRole("button", { name: "Approve (2)" }));
		await waitFor(() => expect(approve).toHaveBeenCalledTimes(1));
		expect(document.querySelector("[data-lado-bundle]")).toHaveAttribute("data-state", "proposed");
		approve.mockResolvedValueOnce({ status: "error", code: "LADO_BUNDLE_WAIT_CYCLE", message: "The waits would loop." } as never);
		fireEvent.click(screen.getByRole("button", { name: "Approve (2)" }));
		expect(await screen.findByRole("alert")).toHaveTextContent("The waits would loop.");
	});

	it("dismisses the proposal", async () => {
		const post = vi.spyOn(apiClient, "POST").mockResolvedValue({ data: bundle({ state: "dismissed" }) } as never);
		renderDock();
		fireEvent.click(await screen.findByRole("button", { name: "Dismiss" }));
		await waitFor(() =>
			expect(post).toHaveBeenCalledWith("/api/v1/lado/approval-bundles/{bundleId}/dismiss", { params: { path: { bundleId: "lado-bundle-1" } } }),
		);
	});
});
