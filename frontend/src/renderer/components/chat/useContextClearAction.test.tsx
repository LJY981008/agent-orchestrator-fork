import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { CONTEXT_CLEAR_BUSY, clearMemoOutcome, useContextClearAction } from "./useContextClearAction";

// #186: the composer's /clear and the button beside the context meter share
// this action. It never rejects: a refused clear is an error to show.
describe("useContextClearAction", () => {
	const unhandled = vi.fn();
	beforeEach(() => process.on("unhandledRejection", unhandled));
	afterEach(() => {
		process.off("unhandledRejection", unhandled);
		unhandled.mockReset();
	});

	it("keeps a saved memo outcome after a clear", async () => {
		const onClear = vi.fn().mockResolvedValue({ memo: { status: "saved" } });
		const { result } = renderHook(() => useContextClearAction(onClear));
		let cleared: boolean | undefined;
		await act(async () => {
			cleared = await result.current.run();
		});
		expect(cleared).toBe(true);
		expect(onClear).toHaveBeenCalledTimes(1);
		expect(result.current.memoOutcome).toEqual({ status: "saved" });
		expect(result.current.error).toBeNull();
	});

	it("keeps a failed memo outcome with its reason", async () => {
		const onClear = vi.fn().mockResolvedValue({ memo: { status: "failed", code: "memo_missing", message: "The orchestrator did not write a memo." } });
		const { result } = renderHook(() => useContextClearAction(onClear));
		await act(async () => {
			await result.current.run();
		});
		expect(result.current.memoOutcome).toEqual({ status: "failed", reason: "The orchestrator did not write a memo" });
	});

	it("turns a 409 refusal into an error without an unhandled rejection", async () => {
		const onClear = vi.fn().mockRejectedValue({ error: { code: "CHAT_TURN_ACTIVE", message: "A turn is still running." } });
		const { result } = renderHook(() => useContextClearAction(onClear));
		let cleared: boolean | undefined;
		await act(async () => {
			cleared = await result.current.run();
		});
		expect(cleared).toBe(false);
		expect(result.current.error).toBe("A turn is still running.");
		expect(result.current.memoOutcome).toBeNull();
		await new Promise((resolve) => setTimeout(resolve, 0));
		expect(unhandled).not.toHaveBeenCalled();
	});

	it("refuses while a clear is running and does not call onClear", async () => {
		const onClear = vi.fn().mockResolvedValue(undefined);
		const { result } = renderHook(() => useContextClearAction(onClear, true));
		let cleared: boolean | undefined;
		await act(async () => {
			cleared = await result.current.run();
		});
		expect(cleared).toBe(false);
		expect(onClear).not.toHaveBeenCalled();
		expect(result.current.error).toBe(CONTEXT_CLEAR_BUSY);
	});

	it("refuses a second run before the first answers", async () => {
		let finish: (value: unknown) => void = () => {};
		const onClear = vi.fn(() => new Promise((resolve) => (finish = resolve)));
		const { result } = renderHook(() => useContextClearAction(onClear));
		let first: Promise<boolean> | undefined;
		let second: boolean | undefined;
		await act(async () => {
			first = result.current.run();
			second = await result.current.run();
		});
		expect(second).toBe(false);
		expect(onClear).toHaveBeenCalledTimes(1);
		await act(async () => {
			finish({ memo: { status: "saved" } });
			await first;
		});
		expect(result.current.memoOutcome).toEqual({ status: "saved" });
		expect(result.current.error).toBeNull();
	});

	it("reset forgets the outcome and the error", async () => {
		const onClear = vi.fn().mockResolvedValue({ memo: { status: "saved" } });
		const { result } = renderHook(() => useContextClearAction(onClear));
		await act(async () => {
			await result.current.run();
		});
		act(() => result.current.reset());
		expect(result.current.memoOutcome).toBeNull();
		expect(result.current.error).toBeNull();
	});

	it("returns false without onClear", async () => {
		const { result } = renderHook(() => useContextClearAction(undefined));
		await expect(result.current.run()).resolves.toBe(false);
	});
});

describe("clearMemoOutcome", () => {
	it("reads only saved and failed", () => {
		expect(clearMemoOutcome(undefined)).toBeNull();
		expect(clearMemoOutcome({ memo: { status: "skipped" } })).toBeNull();
		expect(clearMemoOutcome({ memo: { status: "failed", code: "memo_turn_failed" } })).toEqual({ status: "failed", reason: "memo_turn_failed" });
	});
});
