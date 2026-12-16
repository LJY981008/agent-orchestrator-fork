// LADO fork: query hooks for local setup: the inventory and its scan, the
// managed items and conflicts of a scope, one item or adoption, and adopting
// and restoring through the desktop app's confirmation, and a project's
// repository harness split (#119). Changes to managed
// items go through useLadoSetupChange (lib/lado-setup.ts).
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ladoEffectiveQueryRoot } from "../lib/lado";
import {
	adoptLadoSetup,
	discardLadoSetupRepoSplit,
	fetchLadoSetupRepoSplit,
	fetchLadoSetupRepoSplitPreview,
	ladoSetupRepoSplitPreviewQueryKey,
	ladoSetupRepoSplitQueryKey,
	ladoSetupRepoSplitRevertQueryKey,
	previewLadoSetupRepoSplitRevert,
	revertLadoSetupRepoSplit,
	splitLadoSetupRepo,
	type LadoSetupRepoSplitChoice,
	fetchLadoSetupAdoption,
	fetchLadoSetupConflicts,
	fetchLadoSetupInventory,
	fetchLadoSetupItem,
	fetchLadoSetupItems,
	invalidateLadoSetupQueries,
	ladoSetupAdoptionPreviewQueryKey,
	ladoSetupAdoptionQueryKey,
	ladoSetupConflictsQueryKey,
	ladoSetupConflictsQueryRoot,
	ladoSetupInventoryQueryKey,
	ladoSetupItemQueryKey,
	ladoSetupItemsQueryKey,
	ladoSetupItemsQueryRoot,
	previewLadoSetupAdoption,
	restoreLadoSetup,
	scanLadoSetup,
	type LadoSetupAdoptEntry,
	type LadoSetupScope,
} from "../lib/lado-setup";

/** The setup the daemon found at its last scan, with the managed items at Global, drift and adoptions. */
export function useLadoSetupInventory(enabled = true) {
	return useQuery({
		queryKey: ladoSetupInventoryQueryKey,
		queryFn: fetchLadoSetupInventory,
		enabled,
		retry: false,
	});
}

/**
 * Scans again; the inventory shows the new scan, and the conflicts, the
 * managed items and the effective views, which read the same folders, load
 * again.
 */
export function useScanLadoSetup() {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: scanLadoSetup,
		onSuccess: (inventory) => {
			queryClient.setQueryData(ladoSetupInventoryQueryKey, inventory);
			for (const queryKey of [ladoSetupConflictsQueryRoot, ladoSetupItemsQueryRoot, ladoEffectiveQueryRoot]) {
				void queryClient.invalidateQueries({ queryKey });
			}
		},
		retry: false,
	});
}

/** The managed items of both tools in a scope; Global without ids. */
export function useLadoSetupItems(scope: LadoSetupScope = {}, enabled = true) {
	return useQuery({
		queryKey: ladoSetupItemsQueryKey(scope),
		queryFn: () => fetchLadoSetupItems(scope),
		enabled,
		retry: false,
	});
}

/** The conflicts of the setup that applies in a scope; Global without ids. */
export function useLadoSetupConflicts(scope: LadoSetupScope = {}, enabled = true) {
	return useQuery({
		queryKey: ladoSetupConflictsQueryKey(scope),
		queryFn: () => fetchLadoSetupConflicts(scope),
		enabled,
		retry: false,
	});
}

/** One managed item with its version history. */
export function useLadoSetupItem(itemId: string | null) {
	return useQuery({
		queryKey: ladoSetupItemQueryKey(itemId ?? ""),
		queryFn: () => fetchLadoSetupItem(itemId ?? ""),
		enabled: Boolean(itemId),
		retry: false,
	});
}

/** One adoption with its items, backup and restore report. */
export function useLadoSetupAdoption(adoptionId: string | null) {
	return useQuery({
		queryKey: ladoSetupAdoptionQueryKey(adoptionId ?? ""),
		queryFn: () => fetchLadoSetupAdoption(adoptionId ?? ""),
		enabled: Boolean(adoptionId),
		retry: false,
	});
}

/**
 * What adopting the entries would do. The daemon scans again for each
 * preview, so it does not refetch when the window regains focus.
 */
export function useLadoSetupAdoptionPreview(entries: LadoSetupAdoptEntry[], enabled = true) {
	return useQuery({
		queryKey: ladoSetupAdoptionPreviewQueryKey(entries),
		queryFn: () => previewLadoSetupAdoption(entries),
		enabled: enabled && entries.length > 0,
		refetchOnWindowFocus: false,
		retry: false,
	});
}

/**
 * Adopts the previewed entries. Resolves to null when the developer cancelled
 * the desktop confirmation. A failed adoption can still have moved some
 * setup (a partial one), so the views refresh either way.
 */
export function useAdoptLadoSetup() {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: (input: { entries: LadoSetupAdoptEntry[]; planSha256: string }) => adoptLadoSetup(input.entries, input.planSha256),
		onSettled: (result, error) => {
			if (result || error) invalidateLadoSetupQueries(queryClient);
		},
		retry: false,
	});
}

/**
 * Restores an adoption. Resolves to null when the developer cancelled the
 * desktop confirmation; a failed restore can have put back some originals.
 */
export function useRestoreLadoSetup() {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: (adoptionId: string) => restoreLadoSetup(adoptionId),
		onSettled: (result, error) => {
			if (result || error) invalidateLadoSetupQueries(queryClient);
		},
		retry: false,
	});
}

/**
 * A project's repository harness, classified, with the project's splits
 * (#119). The daemon reads the repository for each answer, so it does not
 * refetch when the window regains focus; the setup's change feed and a
 * split's actions refresh it.
 */
export function useLadoSetupRepoSplitPreview(projectId: string, enabled = true) {
	return useQuery({
		queryKey: ladoSetupRepoSplitPreviewQueryKey(projectId),
		queryFn: () => fetchLadoSetupRepoSplitPreview(projectId),
		enabled: enabled && Boolean(projectId),
		refetchOnWindowFocus: false,
		retry: false,
	});
}

/** One split with its entries' moved content. */
export function useLadoSetupRepoSplit(splitId: string | null) {
	return useQuery({
		queryKey: ladoSetupRepoSplitQueryKey(splitId ?? ""),
		queryFn: () => fetchLadoSetupRepoSplit(splitId ?? ""),
		enabled: Boolean(splitId),
		retry: false,
	});
}

/** What putting an active split back would write; it changes nothing. */
export function useLadoSetupRepoSplitRevertPreview(splitId: string | null, enabled = true) {
	return useQuery({
		queryKey: ladoSetupRepoSplitRevertQueryKey(splitId ?? ""),
		queryFn: () => previewLadoSetupRepoSplitRevert(splitId ?? ""),
		enabled: enabled && Boolean(splitId),
		refetchOnWindowFocus: false,
		retry: false,
	});
}

/**
 * Approves a split through the desktop app's confirmation. Resolves to null
 * when the developer cancelled. A refused or failed approval can still have
 * recorded the split (a cleanup task LADO could not confirm), so the views
 * refresh either way.
 */
export function useSplitLadoSetupRepo() {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: (input: { projectId: string; entries: LadoSetupRepoSplitChoice[] }) => splitLadoSetupRepo(input.projectId, input.entries),
		onSettled: (result, error) => {
			if (result !== null || error) invalidateLadoSetupQueries(queryClient);
		},
		retry: false,
	});
}

/** Starts putting a split back; null when the developer cancelled. */
export function useRevertLadoSetupRepoSplit() {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: (splitId: string) => revertLadoSetupRepoSplit(splitId),
		onSettled: (result, error) => {
			if (result !== null || error) invalidateLadoSetupQueries(queryClient);
		},
		retry: false,
	});
}

/** Ends a split that never got its cleanup task. */
export function useDiscardLadoSetupRepoSplit() {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: (splitId: string) => discardLadoSetupRepoSplit(splitId),
		onSettled: () => invalidateLadoSetupQueries(queryClient),
		retry: false,
	});
}
