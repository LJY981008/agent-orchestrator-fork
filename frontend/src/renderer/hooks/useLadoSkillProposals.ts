// LADO fork: query hooks of a project's skill proposals (issue #237).
import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { ladoTasksQueryKey } from "../lib/lado";
import { ladoSkillNotesQueryKey } from "../lib/lado-skill-notes";
import {
	approveLadoSkillProposal,
	fetchLadoSkillProposals,
	LADO_SKILL_PROPOSAL_RUN_REFRESH_MS,
	ladoSkillProposalRunning,
	ladoSkillProposalsQueryKey,
	rejectLadoSkillProposal,
	requestLadoSkillProposalRun,
	updateLadoSkillProposalSettings,
	type LadoSkillProposalSettings,
	type LadoSkillProposalsView,
} from "../lib/lado-skill-proposals";

/**
 * The project's skill proposal view. No event says a run ended or added a
 * proposal, so it is read on every look, and every few seconds while a run
 * of the project runs.
 */
export function useLadoSkillProposals(projectId: string) {
	return useQuery({
		queryKey: ladoSkillProposalsQueryKey(projectId),
		queryFn: ({ signal }) => fetchLadoSkillProposals(projectId, signal),
		refetchInterval: (query) => (ladoSkillProposalRunning(query.state.data) ? LADO_SKILL_PROPOSAL_RUN_REFRESH_MS : false),
		staleTime: 0,
		retry: false,
	});
}

function invalidateProposals(queryClient: QueryClient, projectId: string): Promise<void> {
	return queryClient.invalidateQueries({ queryKey: ladoSkillProposalsQueryKey(projectId) });
}

/** Saves the settings; the view shows them at once, and a read begun before the save cannot put the old ones back. */
export function useUpdateLadoSkillProposalSettings(projectId: string) {
	const queryClient = useQueryClient();
	const queryKey = ladoSkillProposalsQueryKey(projectId);
	return useMutation({
		mutationFn: (settings: LadoSkillProposalSettings) => updateLadoSkillProposalSettings(projectId, settings),
		onSuccess: async (settings) => {
			await queryClient.cancelQueries({ queryKey });
			queryClient.setQueryData<LadoSkillProposalsView>(queryKey, (view) => (view ? { ...view, settings } : view));
			await invalidateProposals(queryClient, projectId);
		},
		retry: false,
	});
}

/** Starts a check by hand; the view is read again, and then every few seconds while the run runs. */
export function useRequestLadoSkillProposalRun(projectId: string) {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: () => requestLadoSkillProposalRun(projectId),
		onSettled: () => invalidateProposals(queryClient, projectId),
		retry: false,
	});
}

/**
 * Approves a proposal (retry: an interrupted approval). The approval assigns
 * the proposal's skill notes to the task it makes, so the notes and the
 * tasks are read again too; so they are after a refusal, which means the
 * card was out of date.
 */
export function useApproveLadoSkillProposal(projectId: string) {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: ({ proposalId, retry = false }: { proposalId: string; retry?: boolean }) =>
			approveLadoSkillProposal(projectId, proposalId, retry),
		onSettled: () =>
			Promise.all([
				invalidateProposals(queryClient, projectId),
				queryClient.invalidateQueries({ queryKey: ladoSkillNotesQueryKey(projectId) }),
				queryClient.invalidateQueries({ queryKey: ladoTasksQueryKey(projectId) }),
			]),
		retry: false,
	});
}

/** Rejects a pending or interrupted proposal. */
export function useRejectLadoSkillProposal(projectId: string) {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: ({ proposalId, reason }: { proposalId: string; reason: string }) => rejectLadoSkillProposal(projectId, proposalId, reason),
		onSettled: () => invalidateProposals(queryClient, projectId),
		retry: false,
	});
}
