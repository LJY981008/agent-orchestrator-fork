// LADO fork: query hooks for the rule change proposals (issue #125).
import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useMemo } from "react";
import { invalidateLadoRuleQueries, ladoRulesQueryRoot } from "../lib/lado";
import {
	approveLadoRuleProposal,
	fetchLadoRuleProposalRuns,
	fetchLadoRuleProposals,
	fetchLadoRuleProposalSettings,
	LADO_RULE_PROPOSAL_RUN_REFRESH_MS,
	ladoRuleProposalRunsQueryKey,
	ladoRuleProposalSettingsQueryKey,
	ladoRuleProposalsQueryKey,
	ladoRuleProposalsFiling,
	ladoRuleProposalsQueryRoot,
	rejectLadoRuleProposal,
	requestLadoRuleProposalRun,
	updateLadoRuleProposalSettings,
	type LadoRuleProposalApproval,
	type LadoRuleProposalFilter,
	type LadoRuleProposalRun,
	type LadoRuleProposalSettings,
} from "../lib/lado-rule-proposals";
import { CLOUD_PROJECT_KIND, STANDALONE_WORKSPACE_ID } from "../types/workspace";
import { useWorkspaceQuery } from "./useWorkspaceQuery";

export type LadoRuleProposalProject = { id: string; name: string };

/**
 * The local projects by name, to name a proposal's and a run's project and
 * to pick one for a run. A run reads LADO's own records, so a project on a
 * remote host or in the cloud has none.
 */
export function useLadoRuleProposalProjects(): LadoRuleProposalProject[] {
	const workspaces = useWorkspaceQuery({ includeCloud: false }).data;
	return useMemo(
		() =>
			(workspaces ?? [])
				.filter((workspace) => !workspace.hostId && workspace.kind !== CLOUD_PROJECT_KIND && workspace.id !== STANDALONE_WORKSPACE_ID)
				.map((workspace) => ({ id: workspace.id, name: workspace.name })),
		[workspaces],
	);
}

/** Whether a run is running, so the runs and the proposals it can add are read again. */
function runsRunning(runs: readonly LadoRuleProposalRun[] | undefined): boolean {
	return Boolean(runs?.some((run) => run.state === "running"));
}

/** Refreshes the proposals, their runs and settings, and the rule list beside them. */
function invalidateProposals(queryClient: QueryClient): void {
	void queryClient.invalidateQueries({ queryKey: ladoRuleProposalsQueryRoot });
	void queryClient.invalidateQueries({ queryKey: ladoRulesQueryRoot });
}

/** After a decision, also what the changed rule reaches: the effective rules and the tasks. */
function invalidateAfterDecision(queryClient: QueryClient): void {
	void queryClient.invalidateQueries({ queryKey: ladoRuleProposalsQueryRoot });
	invalidateLadoRuleQueries(queryClient);
}

/** The runs newest first; read again every few seconds while one runs. */
export function useLadoRuleProposalRuns(projectId?: string) {
	return useQuery({
		queryKey: ladoRuleProposalRunsQueryKey(projectId),
		queryFn: ({ signal }) => fetchLadoRuleProposalRuns(projectId, signal),
		refetchInterval: (query) => (runsRunning(query.state.data) ? LADO_RULE_PROPOSAL_RUN_REFRESH_MS : false),
		retry: false,
	});
}

/**
 * The proposals. While a run runs they are read again with the runs, so a
 * proposal the run adds shows without a reload, and while an issue is being
 * created, so its state shows; a pending one's impact is read again on every
 * look.
 */
export function useLadoRuleProposals(filter: LadoRuleProposalFilter = {}) {
	const runs = useLadoRuleProposalRuns();
	const running = runsRunning(runs.data);
	return useQuery({
		queryKey: ladoRuleProposalsQueryKey(filter),
		queryFn: ({ signal }) => fetchLadoRuleProposals(filter, signal),
		refetchInterval: (query) => (running || ladoRuleProposalsFiling(query.state.data) ? LADO_RULE_PROPOSAL_RUN_REFRESH_MS : false),
		staleTime: 0,
		retry: false,
	});
}

export function useLadoRuleProposalSettings() {
	return useQuery({
		queryKey: ladoRuleProposalSettingsQueryKey,
		queryFn: ({ signal }) => fetchLadoRuleProposalSettings(signal),
		retry: false,
	});
}

export function useUpdateLadoRuleProposalSettings() {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: (settings: LadoRuleProposalSettings) => updateLadoRuleProposalSettings(settings),
		onSuccess: async (state) => {
			// A read that began before the save must not put the old settings back.
			await queryClient.cancelQueries({ queryKey: ladoRuleProposalSettingsQueryKey });
			queryClient.setQueryData(ladoRuleProposalSettingsQueryKey, state);
			invalidateProposals(queryClient);
		},
		retry: false,
	});
}

/** Starts a run over one project; the runs are read again, and then every few seconds while it runs. */
export function useRequestLadoRuleProposalRun() {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: (projectId: string) => requestLadoRuleProposalRun(projectId),
		onSettled: () => invalidateProposals(queryClient),
		retry: false,
	});
}

/** Approves a proposal; the rules change with it, so their lists are read again. */
export function useApproveLadoRuleProposal() {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: ({ proposalId, approval }: { proposalId: string; approval: LadoRuleProposalApproval }) =>
			approveLadoRuleProposal(proposalId, approval),
		// A refusal (decided, stale, a changed rule) also means the list was out of date.
		onSettled: () => invalidateAfterDecision(queryClient),
		retry: false,
	});
}

export function useRejectLadoRuleProposal() {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: ({ proposalId, reason }: { proposalId: string; reason: string }) => rejectLadoRuleProposal(proposalId, reason),
		onSettled: () => invalidateAfterDecision(queryClient),
		retry: false,
	});
}
