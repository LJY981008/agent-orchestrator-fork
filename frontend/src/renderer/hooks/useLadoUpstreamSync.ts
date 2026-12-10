// LADO fork: query hooks for a project's upstream sync (issue #136). The
// daemon answers a save and a check with the whole setting, so neither needs
// a second read.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
	checkLadoUpstreamSync,
	fetchLadoUpstreamSync,
	type LadoUpstreamSync,
	type LadoUpstreamSyncInput,
	ladoUpstreamSyncQueryKey,
	updateLadoUpstreamSync,
} from "../lib/lado-upstream-sync";

/** The project's upstream sync setting with the last check. */
export function useLadoUpstreamSync(projectId: string) {
	return useQuery({
		queryKey: ladoUpstreamSyncQueryKey(projectId),
		queryFn: ({ signal }) => fetchLadoUpstreamSync(projectId, signal),
		// A periodic check may have run since the last look; no event says so.
		staleTime: 0,
		retry: false,
	});
}

function useStoreAnswer(projectId: string) {
	const queryClient = useQueryClient();
	return async (state: LadoUpstreamSync) => {
		// A read that began before the call must not put the old state back.
		await queryClient.cancelQueries({ queryKey: ladoUpstreamSyncQueryKey(projectId) });
		queryClient.setQueryData(ladoUpstreamSyncQueryKey(projectId), state);
	};
}

/** Replaces the setting. */
export function useUpdateLadoUpstreamSync(projectId: string) {
	const store = useStoreAnswer(projectId);
	return useMutation({
		mutationFn: (input: LadoUpstreamSyncInput) => updateLadoUpstreamSync(projectId, input),
		onSuccess: store,
		retry: false,
	});
}

/**
 * Checks the upstream now, whatever the interval. A check that failed is
 * recorded before the daemon answers 503 LADO_UPSTREAM_SYNC_FAILED, so a
 * refusal reads the setting again for that last check.
 */
export function useCheckLadoUpstreamSync(projectId: string) {
	const queryClient = useQueryClient();
	const store = useStoreAnswer(projectId);
	return useMutation({
		mutationFn: () => checkLadoUpstreamSync(projectId),
		onSuccess: store,
		onError: () => queryClient.invalidateQueries({ queryKey: ladoUpstreamSyncQueryKey(projectId) }),
		retry: false,
	});
}
