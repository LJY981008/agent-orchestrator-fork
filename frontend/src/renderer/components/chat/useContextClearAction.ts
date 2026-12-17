// LADO fork (#186): the one context-clear action an orchestrator chat shares
// between the composer's `/clear` and the button beside the context meter.
// Both run the same request, and its result (what happened to the project
// memo, or why the clear failed) is shown once, in the composer's notices.
import { useCallback, useRef, useState } from "react";
import { apiErrorMessage } from "../../lib/api-client";

/** LADO fork (#50): what an orchestrator's `/clear` did with the project memo. */
export type ClearMemoOutcome = { status: "saved" } | { status: "failed"; reason: string };

/**
 * Reads the memo outcome from a `/clear` response. Only saved and failed are
 * worth a line: skipped (a worker, or nothing to hand off) and a daemon that
 * does not write memos answer as before.
 */
export function clearMemoOutcome(result: unknown): ClearMemoOutcome | null {
	if (typeof result !== "object" || result === null) return null;
	const memo = (result as { memo?: { status?: unknown; code?: unknown; message?: unknown } | null }).memo;
	if (!memo) return null;
	if (memo.status === "saved") return { status: "saved" };
	if (memo.status !== "failed") return null;
	const reason = typeof memo.message === "string" && memo.message.trim()
		? memo.message.trim().replace(/[.。]+$/u, "")
		: typeof memo.code === "string" ? memo.code : "";
	return { status: "failed", reason };
}

export const CONTEXT_CLEAR_BUSY = "The agent's context is already being cleared.";
const CONTEXT_CLEAR_FAILED = "The agent's context could not be cleared. Try again.";

export interface ContextClearAction {
	/**
	 * Clears the agent's context. Resolves true once the daemon cleared it, and
	 * false when it was refused (already clearing, a running turn, a 409); it
	 * never rejects, and the reason is in error.
	 */
	run: () => Promise<boolean>;
	/** What the last successful clear did with the project memo. */
	memoOutcome: ClearMemoOutcome | null;
	/** Why the last clear failed, until the next run or reset. */
	error: string | null;
	/** Forgets the last outcome and error, as the next message does. */
	reset: () => void;
}

export function useContextClearAction(
	onClear: (() => void | Promise<unknown>) | undefined,
	clearing = false,
): ContextClearAction {
	const [memoOutcome, setMemoOutcome] = useState<ClearMemoOutcome | null>(null);
	const [error, setError] = useState<string | null>(null);
	// A second press before the parent reports clearing must not send twice.
	const inFlight = useRef(false);
	const run = useCallback(async () => {
		if (!onClear) return false;
		if (clearing || inFlight.current) {
			setError(CONTEXT_CLEAR_BUSY);
			return false;
		}
		inFlight.current = true;
		setError(null);
		setMemoOutcome(null);
		try {
			const cleared = await onClear();
			// The context is cleared either way; a memo that could not be saved
			// is a caveat to show, not a failed clear.
			setMemoOutcome(clearMemoOutcome(cleared));
			// A press refused while this clear ran is stale once it finished.
			setError(null);
			return true;
		} catch (reason) {
			// The daemon says why: a running turn, or a controller that is not ready.
			setError(apiErrorMessage(reason, CONTEXT_CLEAR_FAILED));
			return false;
		} finally {
			inFlight.current = false;
		}
	}, [clearing, onClear]);
	const reset = useCallback(() => {
		setMemoOutcome(null);
		setError(null);
	}, []);
	return { run, memoOutcome, error, reset };
}
