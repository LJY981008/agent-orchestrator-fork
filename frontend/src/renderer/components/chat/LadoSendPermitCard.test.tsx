import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { LadoSendPermit } from "../../hooks/useLadoSendPermits";
import { apiClient } from "../../lib/api-client";
import { LADO_SEND_USED_SHOWN_MS, LadoSendPermitCard, LadoSendPermitDock } from "./LadoSendPermitCard";

const { approveSendPermit } = vi.hoisted(() => ({ approveSendPermit: vi.fn() }));
vi.mock("../../lib/bridge", () => ({ aoBridge: { lado: { presence: { approveSendPermit } } } }));

const ok = (data: unknown) => ({ data, error: undefined, response: new Response() }) as never;
const sha = "c".repeat(64);

function permit(over: Partial<LadoSendPermit> = {}): LadoSendPermit {
	return {
		id: "sp1",
		sessionId: "s1",
		projectId: "p1",
		source: "blocked",
		status: "pending",
		sha256: sha,
		createdAt: new Date().toISOString(),
		items: [
			{
				kind: "message",
				via: "browser",
				place: "mail.example.com",
				page: "New message - https://mail.example.com/compose",
				to: "buyer@example.com",
				toKnown: true,
				content: "To: buyer@example.com\nBody: Your order ships on Friday.",
				summary: "Click the send button",
				used: false,
			},
		],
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
	approveSendPermit.mockReset();
});

describe("LadoSendPermitCard", () => {
	it("shows the kind, the place, the recipient, the whole content and the agent's words", () => {
		wrap(<LadoSendPermitCard permit={permit()} />);
		const card = screen.getByRole("group", { name: "A message send is waiting for you" });
		expect(card).toHaveAttribute("data-state", "pending");
		expect(within(card).getByText("mail.example.com")).toBeInTheDocument();
		expect(within(card).getByText("New message - https://mail.example.com/compose")).toBeInTheDocument();
		expect(within(card).getByText("buyer@example.com")).toBeInTheDocument();
		expect(within(card).queryByText("Recipient not read; the screen is shown instead")).toBeNull();
		expect(screen.getByTestId("lado-send-permit-content").textContent).toBe("To: buyer@example.com\nBody: Your order ships on Friday.");
		expect(within(card).getByText("Click the send button")).toBeInTheDocument();
		expect(within(card).getByRole("button", { name: "Allow" })).toBeEnabled();
		expect(within(card).getByRole("button", { name: "Decline" })).toBeEnabled();
	});

	it("titles a refund and several items, and says when the recipient was not read", () => {
		const refund = permit().items[0]!;
		const { unmount } = wrap(<LadoSendPermitCard permit={permit({ items: [{ ...refund, kind: "refund", to: "Order 1042 - /orders/1042", toKnown: false }] })} />);
		const card = screen.getByRole("group", { name: "A refund is waiting for you" });
		expect(within(card).getByText("Recipient not read; the screen is shown instead")).toBeInTheDocument();
		unmount();
		wrap(<LadoSendPermitCard permit={permit({ items: [refund, { ...refund, to: "other@example.com" }] })} />);
		const many = screen.getByRole("group", { name: "2 sends and refunds are waiting for you" });
		expect(many.querySelectorAll("[data-lado-send-item]")).toHaveLength(2);
	});

	it("allows through the desktop confirmation with the id and the sha256 the card showed", async () => {
		const user = userEvent.setup();
		const post = vi.spyOn(apiClient, "POST");
		approveSendPermit.mockResolvedValue({ status: "approved", permit: permit({ status: "approved" }) });
		wrap(<LadoSendPermitCard permit={permit()} />);
		await user.click(screen.getByRole("button", { name: "Allow" }));
		await waitFor(() => expect(approveSendPermit).toHaveBeenCalledWith({ permitId: "sp1", sha256: sha }));
		expect(post).not.toHaveBeenCalled();
		expect(screen.queryByRole("alert")).toBeNull();
	});

	it("says it failed when main refuses or there is no desktop app", async () => {
		const user = userEvent.setup();
		approveSendPermit.mockResolvedValueOnce({ status: "error", message: "The permit changed." }).mockResolvedValueOnce(null);
		wrap(<LadoSendPermitCard permit={permit()} />);
		await user.click(screen.getByRole("button", { name: "Allow" }));
		const alert = await screen.findByRole("alert");
		expect(alert).toHaveTextContent("Allowing or declining failed. Try again.");
		expect(alert).toHaveTextContent("The permit changed.");
		await user.click(screen.getByRole("button", { name: "Allow" }));
		await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("Only the AO desktop app can ask you to confirm this."));
	});

	it("declines through the daemon with the sha256 and without the desktop confirmation", async () => {
		const user = userEvent.setup();
		const post = vi.spyOn(apiClient, "POST").mockImplementation((async () => ok({ permit: permit({ status: "declined" }) })) as never);
		wrap(<LadoSendPermitCard permit={permit()} />);
		await user.click(screen.getByRole("button", { name: "Decline" }));
		await waitFor(() =>
			expect(post).toHaveBeenCalledWith("/api/v1/lado/send-permits/{permitId}/decline", { params: { path: { permitId: "sp1" } }, body: { sha256: sha } }),
		);
		expect(approveSendPermit).not.toHaveBeenCalled();
	});

	it("offers allowing again only on a declined permit and nothing on an allowed or used one", async () => {
		const user = userEvent.setup();
		approveSendPermit.mockResolvedValue({ status: "cancelled" });
		for (const [status, words] of [["approved", "Allowed. The agent may do exactly this once."], ["used", "Done. Doing it again asks again."]] as const) {
			const { unmount } = wrap(<LadoSendPermitCard permit={permit({ status })} />);
			expect(screen.getByTestId("lado-send-permit-state")).toHaveTextContent(words);
			expect(screen.queryByRole("button")).toBeNull();
			unmount();
		}
		wrap(<LadoSendPermitCard permit={permit({ status: "declined" })} />);
		expect(screen.getByTestId("lado-send-permit-state")).toHaveTextContent("Declined. The agent was told not to do it.");
		expect(screen.queryByRole("button", { name: "Decline" })).toBeNull();
		await user.click(screen.getByRole("button", { name: "Allow after all" }));
		await waitFor(() => expect(approveSendPermit).toHaveBeenCalledWith({ permitId: "sp1", sha256: sha }));
		expect(screen.queryByRole("alert")).toBeNull();
	});
});

describe("LadoSendPermitDock", () => {
	it("reads a project's permits, names their sessions and hides a used one after an hour", async () => {
		const old = new Date(Date.now() - LADO_SEND_USED_SHOWN_MS - 1000).toISOString();
		const get = vi.spyOn(apiClient, "GET").mockImplementation((async () =>
			ok({
				permits: [
					permit({ id: "gone", status: "used", createdAt: old }),
					permit({ id: "fresh", status: "used", sessionId: "w1" }),
					permit({ id: "wait", sessionId: "auto-1" }),
					permit({ id: "no", status: "declined", createdAt: old }),
				],
			})) as never);
		const { container } = wrap(<LadoSendPermitDock scope={{ projectId: "p1" }} sessionName={(id) => `name of ${id}`} surface="inspector" />);
		await waitFor(() => expect(container.querySelectorAll("[data-lado-send-permit]")).toHaveLength(3));
		expect(get).toHaveBeenCalledWith("/api/v1/lado/send-permits", expect.objectContaining({ params: { query: { projectId: "p1" } } }));
		expect(container.querySelector('[data-lado-send-permit="gone"]')).toBeNull();
		expect(within(container.querySelector('[data-lado-send-permit="wait"]') as HTMLElement).getByText("name of auto-1")).toBeInTheDocument();
	});

	it("renders nothing when there is no permit", async () => {
		const get = vi.spyOn(apiClient, "GET").mockImplementation((async () => ok({ permits: [] })) as never);
		const { container } = wrap(<LadoSendPermitDock scope={{ sessionId: "s2" }} />);
		await waitFor(() => expect(get).toHaveBeenCalled());
		expect(container).toBeEmptyDOMElement();
	});
});
