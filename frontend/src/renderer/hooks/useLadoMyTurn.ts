// LADO fork: the My turn page's list and the sidebar's count (issue #280), and
// the handled record a decision made on the page sends.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";
import {
	fetchLadoMyTurn,
	LADO_MY_TURN_REFRESH_MS,
	ladoHandledItem,
	ladoMyTurnQueryKey,
	type LadoMyTurnItem,
	sendLadoMyTurnHandled,
} from "../lib/lado-my-turn";

/** Every LADO project's decisions that wait for the developer, read again every 10 seconds while `enabled`. */
export function useLadoMyTurn(enabled = true) {
	return useQuery({
		queryKey: ladoMyTurnQueryKey,
		queryFn: ({ signal }) => fetchLadoMyTurn(signal),
		enabled,
		refetchInterval: enabled ? LADO_MY_TURN_REFRESH_MS : false,
		retry: false,
	});
}

/** How many items the page lists; 0 until the list is read. */
export function useLadoMyTurnCount(enabled = true): number {
	return useLadoMyTurn(enabled).data?.items.length ?? 0;
}

/**
 * Sends the handled record for each decision on the page's items that
 * succeeds while the page is open, and reads the list again.
 */
export function useLadoMyTurnHandled(items: readonly LadoMyTurnItem[]) {
	const queryClient = useQueryClient();
	const current = useRef(items);
	current.current = items;
	useEffect(
		() =>
			queryClient.getMutationCache().subscribe((event) => {
				if (event.type !== "updated" || event.action.type !== "success") return;
				const decided = ladoHandledItem(event.mutation, event.action.data, current.current);
				if (!decided) return;
				void sendLadoMyTurnHandled(decided.handled);
				void queryClient.invalidateQueries({ queryKey: ladoMyTurnQueryKey });
			}),
		[queryClient],
	);
}
