import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { ContextClearButton } from "./ContextClearButton";

// #186: the button beside the context meter runs the shared clear, and says
// why when it cannot.
describe("ContextClearButton", () => {
	it("runs the clear once when pressed", async () => {
		const onRun = vi.fn();
		render(<ContextClearButton onRun={onRun} />);
		const button = screen.getByRole("button", { name: "Leave a memo and start a new conversation" });
		await userEvent.hover(button);
		expect(await screen.findByRole("tooltip")).toHaveTextContent("Leave a memo and start a new conversation");
		await userEvent.click(button);
		expect(onRun).toHaveBeenCalledTimes(1);
	});

	it("does not run while disabled and names the reason in its tooltip", async () => {
		const onRun = vi.fn();
		render(<ContextClearButton onRun={onRun} disabledReason="Wait for the current turn to finish" />);
		const button = screen.getByRole("button", { name: "Leave a memo and start a new conversation" });
		expect(button).toHaveAttribute("aria-disabled", "true");
		await userEvent.hover(button);
		expect(await screen.findByRole("tooltip")).toHaveTextContent("Wait for the current turn to finish");
		await userEvent.click(button);
		expect(onRun).not.toHaveBeenCalled();
	});

	it("shows progress while clearing", async () => {
		const onRun = vi.fn();
		render(<ContextClearButton onRun={onRun} clearing />);
		const button = screen.getByRole("button", { name: "Leave a memo and start a new conversation" });
		expect(button).toHaveAttribute("aria-busy", "true");
		await userEvent.hover(button);
		expect(await screen.findByRole("tooltip")).toHaveTextContent("Clearing the context…");
		await userEvent.click(button);
		expect(onRun).not.toHaveBeenCalled();
	});
});
