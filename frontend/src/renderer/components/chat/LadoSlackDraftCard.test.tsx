import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { LadoSlackDraft } from "../../hooks/useLadoConnectors";
import { apiClient } from "../../lib/api-client";
import { LADO_SLACK_FINISHED_SHOWN_MS, LadoSlackDraftCard, LadoSlackDraftDock } from "./LadoSlackDraftCard";

const { approveSlackDraft } = vi.hoisted(() => ({ approveSlackDraft: vi.fn() }));
vi.mock("../../lib/bridge", () => ({ aoBridge: { lado: { presence: { approveSlackDraft } } } }));

const ok = (data: unknown) => ({ data, error: undefined, response: new Response() }) as never;
const now = Date.now();
const iso = (offset: number) => new Date(now + offset).toISOString();

// Thirty lines, the last one far past anything a preview would keep.
const longText = Array.from({ length: 30 }, (_, line) => `line ${line + 1}: the build for the partner goes out on Friday`).join("\n") + "\nLAST-LINE-MARKER";

function draft(over: Partial<LadoSlackDraft> = {}): LadoSlackDraft {
	return {
		id: "d1",
		connectorId: "c9",
		connectorName: "Slack",
		projectId: "p1",
		sessionId: "s1",
		sha256: "a".repeat(64),
		state: "pending",
		text: longText,
		channel: { id: "C0PARTNER", name: "partner" },
		thread: "1712345678.000100",
		identity: { teamId: "T1", teamName: "Partners", userId: "U1", userName: "jun" },
		createdAt: iso(-60_000),
		expiresAt: iso(29 * 60_000),
		...over,
	};
}

function wrap(node: React.ReactNode) {
	const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
	return render(<QueryClientProvider client={client}>{node}</QueryClientProvider>);
}

afterEach(() => {
	cleanup();
	vi.restoreAllMocks();
	approveSlackDraft.mockReset();
});

describe("LadoSlackDraftCard", () => {
	it("shows the workspace, the user, the channel, the thread and the whole message uncut", () => {
		wrap(<LadoSlackDraftCard draft={draft()} />);
		const card = screen.getByRole("group", { name: "Slack message" });
		expect(card).toHaveAttribute("data-state", "pending");
		expect(within(card).getByText("Slack message for your approval")).toBeInTheDocument();
		expect(within(card).getByText("Partners (T1)")).toBeInTheDocument();
		expect(within(card).getByText("jun (U1)")).toBeInTheDocument();
		expect(within(card).getByText("#partner (C0PARTNER)")).toBeInTheDocument();
		expect(within(card).getByText("1712345678.000100")).toBeInTheDocument();
		// The text node holds every character, newlines included.
		expect(screen.getByTestId("lado-slack-draft-text").textContent).toBe(longText);
		expect(screen.getByTestId("lado-slack-draft-state")).toHaveTextContent("Not sent yet. It goes to Slack only after you approve it here and in the confirmation.");
		expect(within(card).getByText(/^Approve by .+\. To change the words, ask the orchestrator for a new draft\.$/)).toBeInTheDocument();
		expect(within(card).getByRole("button", { name: "Approve and send" })).toBeEnabled();
		expect(within(card).getByRole("button", { name: "Decline" })).toBeEnabled();
		expect(within(card).queryByRole("textbox")).toBeNull();
	});

	it("names a new message and shows ids alone when Slack gave no names", () => {
		wrap(<LadoSlackDraftCard draft={draft({ thread: undefined, channel: { id: "G0SECRET" }, identity: { teamId: "T9", userId: "U9" } })} />);
		const card = screen.getByRole("group", { name: "Slack message" });
		expect(within(card).getByText("A new message, not a thread reply")).toBeInTheDocument();
		expect(within(card).getByText("T9")).toBeInTheDocument();
		expect(within(card).getByText("U9")).toBeInTheDocument();
		expect(within(card).getByText("G0SECRET")).toBeInTheDocument();
	});

	it("approves through the desktop confirmation with the id and the sha256 the card showed", async () => {
		const user = userEvent.setup();
		approveSlackDraft.mockResolvedValue({ status: "approved", draft: draft({ state: "sending" }) });
		wrap(<LadoSlackDraftCard draft={draft()} />);
		await user.click(screen.getByRole("button", { name: "Approve and send" }));
		await waitFor(() => expect(approveSlackDraft).toHaveBeenCalledWith({ draftId: "d1", sha256: "a".repeat(64) }));
		expect(screen.queryByRole("alert")).toBeNull();
	});

	it("says so when the confirmation was cancelled, and that only the desktop app can approve", async () => {
		const user = userEvent.setup();
		approveSlackDraft.mockResolvedValueOnce({ status: "cancelled" }).mockResolvedValueOnce(null);
		wrap(<LadoSlackDraftCard draft={draft()} />);
		await user.click(screen.getByRole("button", { name: "Approve and send" }));
		expect(await screen.findByRole("status")).toHaveTextContent("Not sent: the confirmation was cancelled.");
		await user.click(screen.getByRole("button", { name: "Approve and send" }));
		expect(await screen.findByRole("alert")).toBeInTheDocument();
		expect(screen.queryByRole("status")).toBeNull();
	});

	it("declines through the daemon without the desktop confirmation", async () => {
		const user = userEvent.setup();
		const post = vi.spyOn(apiClient, "POST").mockImplementation((async () => ok({ draft: draft({ state: "declined" }) })) as never);
		wrap(<LadoSlackDraftCard draft={draft()} />);
		await user.click(screen.getByRole("button", { name: "Decline" }));
		await waitFor(() => expect(post).toHaveBeenCalledWith("/api/v1/lado/connectors/slack/drafts/{draftId}/decline", { params: { path: { draftId: "d1" } } }));
		expect(approveSlackDraft).not.toHaveBeenCalled();
	});

	it("tells sent, declined, expired, failed and unknown apart and offers no approval for them", () => {
		const cases: Array<[LadoSlackDraft["state"], string]> = [
			["sending", "Sending…"],
			["sent", "Sent to Slack."],
			["declined", "Declined. Nothing was sent."],
			["expired", "Expired before you approved it. Nothing was sent."],
			["failed", "Not sent. Slack or the connector refused it."],
			["unknown", "It is not known whether this reached Slack, and it will not be sent again. Check the channel in Slack."],
		];
		for (const [state, words] of cases) {
			const onClose = vi.fn();
			const { unmount } = wrap(<LadoSlackDraftCard draft={draft({ id: state, state, finishedAt: iso(0), detail: state === "failed" ? "channel_not_found" : undefined })} onClose={onClose} />);
			const card = screen.getByRole("group", { name: "Slack message" });
			expect(card).toHaveAttribute("data-state", state);
			expect(screen.getByTestId("lado-slack-draft-state")).toHaveTextContent(words);
			// Only a pending message is titled as waiting for approval.
			expect(within(card).queryByText("Slack message for your approval")).toBeNull();
			expect(within(card).getByText("Slack message")).toBeInTheDocument();
			expect(within(card).queryByRole("button", { name: "Approve and send" })).toBeNull();
			expect(within(card).queryByRole("button", { name: "Decline" })).toBeNull();
			// The message stays readable after it is settled.
			expect(screen.getByTestId("lado-slack-draft-text").textContent).toBe(longText);
			if (state === "sending") expect(within(card).queryByRole("button", { name: "Close" })).toBeNull();
			else expect(within(card).getByRole("button", { name: "Close" })).toBeInTheDocument();
			if (state === "failed") expect(within(card).getByText("channel_not_found")).toBeInTheDocument();
			unmount();
		}
	});
});

describe("LadoSlackDraftDock", () => {
	it("keeps open drafts, hides old finished ones and a closed one", async () => {
		const user = userEvent.setup();
		const get = vi.spyOn(apiClient, "GET").mockImplementation((async () =>
			ok({
				drafts: [
					draft({ id: "old", state: "sent", finishedAt: iso(-LADO_SLACK_FINISHED_SHOWN_MS - 1000) }),
					draft({ id: "done", state: "declined", finishedAt: iso(-1000) }),
					draft({ id: "wait", state: "pending" }),
				],
			})) as never);
		const { container } = wrap(<LadoSlackDraftDock sessionId="s1" />);
		await waitFor(() => expect(container.querySelectorAll("[data-lado-slack-draft]")).toHaveLength(2));
		expect(get).toHaveBeenCalledWith("/api/v1/lado/connectors/slack/drafts", expect.objectContaining({ params: { query: { sessionId: "s1" } } }));
		expect(container.querySelector('[data-lado-slack-draft="old"]')).toBeNull();
		const done = container.querySelector('[data-lado-slack-draft="done"]') as HTMLElement;
		await user.click(within(done).getByRole("button", { name: "Close" }));
		await waitFor(() => expect(container.querySelector('[data-lado-slack-draft="done"]')).toBeNull());
		expect(container.querySelector('[data-lado-slack-draft="wait"]')).not.toBeNull();
	});

	it("renders nothing when the session has no Slack message", async () => {
		const get = vi.spyOn(apiClient, "GET").mockImplementation((async () => ok({ drafts: [] })) as never);
		const { container } = wrap(<LadoSlackDraftDock sessionId="s2" />);
		await waitFor(() => expect(get).toHaveBeenCalled());
		expect(container).toBeEmptyDOMElement();
	});
});
