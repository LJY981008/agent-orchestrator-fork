// LADO fork: rule change proposals (issue #125, HAR-006 in
// docs/LJY-PRD/HARNESS.md §8; cases and means #278). A run reads the review
// comments, verification failures and the developer's chat corrections that
// repeat across LADO tasks, drafts a failure case and the strongest means that
// stops it, and keeps only the drafts the critiques could not refute. The
// developer approves a proposal, possibly changed, or rejects it with a
// reason; only an approval makes the rule service create (or, for a retire
// proposal, archive) a rule, or, for an issue proposal, files its issue. The
// settings turn the scheduled runs on and set their limits.
import type { components } from "../../api/schema";
import type { MessageKey } from "../i18n/messages";
import { apiClient } from "./api-client";
import { ladoError, type LadoRuleImpact } from "./lado";

export type LadoRuleProposal = components["schemas"]["LadoRuleProposalResponse"];
export type LadoRuleProposalState = LadoRuleProposal["state"];
export type LadoRuleProposalScope = LadoRuleProposal["scope"];
export type LadoRuleEvidence = components["schemas"]["LadoRuleEvidenceResponse"];
export type LadoRuleCritique = components["schemas"]["LadoRuleCritiqueResponse"];
export type LadoRuleCritiqueLens = LadoRuleCritique["lens"];
export type LadoRuleProposalRun = components["schemas"]["LadoRuleProposalRunResponse"];
export type LadoRuleProposalRunState = LadoRuleProposalRun["state"];
export type LadoRuleRefutedCandidate = components["schemas"]["LadoRuleRefutedCandidateResponse"];
export type LadoRuleProposalSettingsState = components["schemas"]["LadoRuleProposalSettingsResponse"];
/** The seven settings a save sends, without the ranges and enabledAt the daemon answers with. */
export type LadoRuleProposalSettings = components["schemas"]["UpdateLadoRuleProposalSettingsRequest"];
export type LadoRuleProposalApproval = components["schemas"]["ApproveLadoRuleProposalRequest"];
export type LadoRuleProposalFilter = { state?: LadoRuleProposalState; projectId?: string };
export type LadoRuleMeans = NonNullable<LadoRuleProposal["means"]>;
export type LadoRuleFilingState = NonNullable<LadoRuleProposal["filing"]>["state"];
export type LadoRuleIssueApproval = NonNullable<LadoRuleProposalApproval["issue"]>;
export type LadoRuleIssueDraftEdit = { title: string; body: string; projectId: string; repository: string };

/** The numeric settings, each with its range in the daemon's answer. */
export type LadoRuleProposalNumberSetting = Exclude<keyof LadoRuleProposalSettings, "enabled">;
export const ladoRuleProposalNumberSettings: readonly LadoRuleProposalNumberSetting[] = [
	"intervalHours",
	"windowDays",
	"maxCandidates",
	"maxInputKiB",
	"maxRunsPerDay",
	"retireAfterDays",
];

/** Every rule proposal query starts with this root; it is not under the rules' root. */
export const ladoRuleProposalsQueryRoot = ["lado", "rule-proposals"] as const;
export const ladoRuleProposalsQueryKey = (filter: LadoRuleProposalFilter = {}) =>
	["lado", "rule-proposals", "list", filter.state ?? "", filter.projectId ?? ""] as const;
export const ladoRuleProposalRunsQueryKey = (projectId?: string) => ["lado", "rule-proposals", "runs", projectId ?? ""] as const;
export const ladoRuleProposalSettingsQueryKey = ["lado", "rule-proposals", "settings"] as const;

/** How often the runs, and the proposals a run can add, are read again while a run runs; only then. */
export const LADO_RULE_PROPOSAL_RUN_REFRESH_MS = 5_000;
/** The daemon's limits on what the approval and rejection carry. */
export const LADO_RULE_PROPOSAL_INSTRUCTION_MAX = 2000;
export const LADO_RULE_PROPOSAL_REASON_MAX = 500;

/** The proposals newest first, at most 200; a pending one carries its impact, read again. */
export async function fetchLadoRuleProposals(filter: LadoRuleProposalFilter = {}, signal?: AbortSignal): Promise<LadoRuleProposal[]> {
	const query: LadoRuleProposalFilter = {};
	if (filter.state) query.state = filter.state;
	if (filter.projectId) query.projectId = filter.projectId;
	const { data, error } = await apiClient.GET("/api/v1/lado/rule-proposals", { params: { query }, signal });
	if (error) throw ladoError(error, "Could not load the rule proposals");
	return data.proposals;
}

/** The runs newest first, at most 200, with what each dropped and why. */
export async function fetchLadoRuleProposalRuns(projectId?: string, signal?: AbortSignal): Promise<LadoRuleProposalRun[]> {
	const { data, error } = await apiClient.GET("/api/v1/lado/rule-proposals/runs", {
		params: { query: projectId ? { projectId } : {} },
		signal,
	});
	if (error) throw ladoError(error, "Could not load the rule proposal runs");
	return data.runs;
}

/** Starts a run over one LADO project; a running run of the project is answered instead. */
export async function requestLadoRuleProposalRun(projectId: string): Promise<LadoRuleProposalRun> {
	const { data, error } = await apiClient.POST("/api/v1/lado/rule-proposals/runs", { body: { projectId } });
	if (error) throw ladoError(error, "Could not start a rule proposal run");
	return data;
}

export async function fetchLadoRuleProposalSettings(signal?: AbortSignal): Promise<LadoRuleProposalSettingsState> {
	const { data, error } = await apiClient.GET("/api/v1/lado/rule-proposals/settings", { signal });
	if (error) throw ladoError(error, "Could not load the rule proposal settings");
	return data;
}

export async function updateLadoRuleProposalSettings(settings: LadoRuleProposalSettings): Promise<LadoRuleProposalSettingsState> {
	const { data, error } = await apiClient.PUT("/api/v1/lado/rule-proposals/settings", { body: settings });
	if (error) throw ladoError(error, "Could not save the rule proposal settings");
	return data;
}

/** Approves a pending proposal with the developer's changes; only the changed fields need sending. */
export async function approveLadoRuleProposal(proposalId: string, approval: LadoRuleProposalApproval): Promise<LadoRuleProposal> {
	const { data, error } = await apiClient.POST("/api/v1/lado/rule-proposals/{proposalId}/approve", {
		params: { path: { proposalId } },
		body: approval,
	});
	if (error) throw ladoError(error, "Could not approve the rule proposal");
	return data;
}

export async function rejectLadoRuleProposal(proposalId: string, reason: string): Promise<LadoRuleProposal> {
	const { data, error } = await apiClient.POST("/api/v1/lado/rule-proposals/{proposalId}/reject", {
		params: { path: { proposalId } },
		body: { reason },
	});
	if (error) throw ladoError(error, "Could not reject the rule proposal");
	return data;
}

/** The seven settings out of the daemon's answer, as a save sends them. */
export function ladoRuleProposalSettingsOf(state: LadoRuleProposalSettingsState): LadoRuleProposalSettings {
	return {
		enabled: state.enabled,
		intervalHours: state.intervalHours,
		windowDays: state.windowDays,
		maxCandidates: state.maxCandidates,
		maxInputKiB: state.maxInputKiB,
		maxRunsPerDay: state.maxRunsPerDay,
		retireAfterDays: state.retireAfterDays,
	};
}

export function sameLadoRuleProposalSettings(a: LadoRuleProposalSettings, b: LadoRuleProposalSettings): boolean {
	return a.enabled === b.enabled && ladoRuleProposalNumberSettings.every((key) => a[key] === b[key]);
}

/** The numeric settings outside their range, so the form can say so before the daemon refuses. */
export function ladoRuleProposalSettingsOutOfRange(
	settings: LadoRuleProposalSettings,
	ranges: LadoRuleProposalSettingsState["ranges"],
): LadoRuleProposalNumberSetting[] {
	return ladoRuleProposalNumberSettings.filter((key) => {
		const value = settings[key];
		return !Number.isInteger(value) || value < ranges[key].min || value > ranges[key].max;
	});
}

/** What approving reaches in the chosen scope; a retire proposal has only the global one. */
export function ladoRuleProposalImpact(proposal: LadoRuleProposal, scope: LadoRuleProposalScope): LadoRuleImpact | undefined {
	if (proposal.kind === "retire") return proposal.impactGlobal;
	return scope === "global" ? proposal.impactGlobal : proposal.impactProject;
}

/**
 * The approval body: the scope always, and each text field only when the
 * developer changed it, so the daemon keeps the proposal's own text otherwise.
 */
export function ladoRuleProposalApproval(
	proposal: LadoRuleProposal,
	draft: { name: string; category: string; instruction: string; scope: LadoRuleProposalScope },
): LadoRuleProposalApproval {
	const approval: LadoRuleProposalApproval = { scope: draft.scope };
	if (proposal.kind === "retire") return approval;
	if (draft.name !== proposal.name) approval.name = draft.name;
	if (draft.category !== proposal.category) approval.category = draft.category;
	if (draft.instruction !== proposal.instruction) approval.instruction = draft.instruction;
	return approval;
}

/** An approved issue proposal whose filing stopped with the daemon; the developer retries or rejects it. */
export function ladoRuleProposalInterrupted(proposal: LadoRuleProposal): boolean {
	return proposal.state === "approved" && proposal.filing?.state === "interrupted";
}

/** What the list shows: the undecided proposals, and an approved issue proposal until its task ends. */
export function ladoRuleProposalShown(proposal: LadoRuleProposal): boolean {
	if (proposal.state === "pending" || proposal.state === "stale") return true;
	return proposal.kind === "issue" && proposal.state === "approved" && Boolean(proposal.filing) && !proposal.filing?.closedAt;
}

/** What waits for the developer: a pending proposal, or an interrupted filing to retry. */
export function ladoRuleProposalWaiting(proposal: LadoRuleProposal): boolean {
	return proposal.state === "pending" || ladoRuleProposalInterrupted(proposal);
}

/** Whether an issue is being created, so the list is read again until it is. */
export function ladoRuleProposalsFiling(proposals: readonly LadoRuleProposal[] | undefined): boolean {
	return Boolean(proposals?.some((proposal) => proposal.filing?.state === "filing"));
}

/**
 * An issue proposal's approval: the title and body as the dialog showed them,
 * the project only when it is not the proposal's, the repository when one was
 * chosen, and a retry for an interrupted filing. Without a draft to show there
 * is no issue text to send, and the daemon files the proposal's own.
 */
export function ladoRuleIssueApproval(proposal: LadoRuleProposal, edit: LadoRuleIssueDraftEdit): LadoRuleProposalApproval {
	const approval: LadoRuleProposalApproval = {};
	if (ladoRuleProposalInterrupted(proposal)) approval.retry = true;
	if (!proposal.issueDraft) return approval;
	const issue: LadoRuleIssueApproval = { title: edit.title, body: edit.body };
	if (edit.projectId && edit.projectId !== proposal.projectId) issue.projectId = edit.projectId;
	if (edit.repository) issue.repository = edit.repository;
	approval.issue = issue;
	return approval;
}

/** "acme/demo#12" from a pull or merge request URL; the URL itself when it is not one. */
export function ladoRuleProposalPRLabel(prUrl: string): string {
	try {
		const url = new URL(prUrl);
		const github = /^\/([^/]+\/[^/]+)\/pull\/(\d+)/.exec(url.pathname);
		if (github) return `${github[1]}#${github[2]}`;
		const gitlab = /^\/(.+?)\/-\/merge_requests\/(\d+)/.exec(url.pathname);
		if (gitlab) return `${gitlab[1]}!${gitlab[2]}`;
	} catch {
		// Not a URL: show it as it is.
	}
	return prUrl;
}

/** The distinct pull requests a proposal's evidence cites, in the order it cites them. */
export function ladoRuleProposalPRs(proposal: LadoRuleProposal): string[] {
	return [...new Set(proposal.evidence.map((evidence) => evidence.prUrl).filter(Boolean))];
}

export const ladoRuleProposalStateKeys: Record<LadoRuleProposalState, MessageKey> = {
	pending: "lado.ruleProposals.state.pending",
	approved: "lado.ruleProposals.state.approved",
	rejected: "lado.ruleProposals.state.rejected",
	stale: "lado.ruleProposals.state.stale",
	superseded: "lado.ruleProposals.state.superseded",
};

export const ladoRuleProposalKindKeys: Record<LadoRuleProposal["kind"], MessageKey> = {
	add: "lado.ruleProposals.kind.add",
	retire: "lado.ruleProposals.kind.retire",
	issue: "lado.ruleProposals.kind.issue",
};

/** The means strongest first, as the daemon orders them. */
export const ladoRuleMeansKeys: Record<LadoRuleMeans, MessageKey> = {
	tool_gate: "lado.ruleProposals.means.toolGate",
	stop_check: "lado.ruleProposals.means.stopCheck",
	workflow_check: "lado.ruleProposals.means.workflowCheck",
	tool_change: "lado.ruleProposals.means.toolChange",
	skill: "lado.ruleProposals.means.skill",
	instruction: "lado.ruleProposals.means.instruction",
};

const roleKeys: Partial<Record<string, MessageKey>> = {
	worker: "lado.ruleProposals.role.worker",
	orchestrator: "lado.ruleProposals.role.orchestrator",
	planner: "lado.ruleProposals.role.planner",
	other: "lado.ruleProposals.role.other",
};

/** The key that names whose failure the case is, or undefined for none or one the app does not know. */
export function ladoRuleRoleKey(role: string): MessageKey | undefined {
	return roleKeys[role];
}

export const ladoRuleFilingKeys: Record<LadoRuleFilingState, MessageKey> = {
	filing: "lado.ruleProposals.filing.filing",
	filed: "lado.ruleProposals.filing.filed",
	unconfirmed: "lado.ruleProposals.filing.unconfirmed",
	interrupted: "lado.ruleProposals.filing.interrupted",
};

export const ladoRuleCritiqueLensKeys: Record<LadoRuleCritiqueLens, MessageKey> = {
	prevents: "lado.ruleProposals.lens.prevents",
	false_positive: "lado.ruleProposals.lens.falsePositive",
	checkable: "lado.ruleProposals.lens.checkable",
	strongest: "lado.ruleProposals.lens.strongest",
};

export const ladoRuleCritiqueVerdictKeys: Record<LadoRuleCritique["verdict"], MessageKey> = {
	hold: "lado.ruleProposals.verdict.hold",
	refute: "lado.ruleProposals.verdict.refute",
};

export const ladoRuleProposalRunStateKeys: Record<LadoRuleProposalRunState, MessageKey> = {
	running: "lado.ruleProposals.run.state.running",
	done: "lado.ruleProposals.run.state.done",
	nothing_to_do: "lado.ruleProposals.run.state.nothingToDo",
	failed: "lado.ruleProposals.run.state.failed",
};

export const ladoRuleProposalTriggerKeys: Record<LadoRuleProposalRun["trigger"], MessageKey> = {
	schedule: "lado.ruleProposals.run.trigger.schedule",
	manual: "lado.ruleProposals.run.trigger.manual",
};

// Why a run ended without proposals, as the daemon records it.
const runReasonKeys: Partial<Record<string, MessageKey>> = {
	too_few_prs: "lado.ruleProposals.run.reason.tooFewPrs",
	no_new_signals: "lado.ruleProposals.run.reason.noNewSignals",
	agent_unsupported: "lado.ruleProposals.run.reason.agentUnsupported",
	interrupted: "lado.ruleProposals.run.reason.interrupted",
};

// Why the code refused a candidate before the critiques.
const refutedReasonKeys: Partial<Record<string, MessageKey>> = {
	duplicate_key: "lado.ruleProposals.refused.duplicateKey",
	no_signals: "lado.ruleProposals.refused.noSignals",
	unknown_signal: "lado.ruleProposals.refused.unknownSignal",
	too_few_tasks: "lado.ruleProposals.refused.tooFewTasks",
	invalid_text: "lado.ruleProposals.refused.invalidText",
	over_limit: "lado.ruleProposals.refused.overLimit",
	invalid_case: "lado.ruleProposals.refused.invalidCase",
	means_unjustified: "lado.ruleProposals.refused.meansUnjustified",
	instruction_failed: "lado.ruleProposals.refused.instructionFailed",
	quotes_correction: "lado.ruleProposals.refused.quotesCorrection",
};

/** The key that words a run's reason, or undefined for one the app does not know. */
export function ladoRuleProposalRunReasonKey(reason: string | undefined): MessageKey | undefined {
	return reason ? runReasonKeys[reason] : undefined;
}

/**
 * The key that words why the code refused a candidate, or undefined when a
 * critique refuted it: then the reason is the critique's own text.
 */
export function ladoRuleRefutedReasonKey(candidate: LadoRuleRefutedCandidate): MessageKey | undefined {
	return candidate.lens ? undefined : refutedReasonKeys[candidate.reason];
}

export const ladoRuleProposalSettingKeys: Record<LadoRuleProposalNumberSetting, { label: MessageKey; hint: MessageKey }> = {
	intervalHours: { label: "lado.ruleProposals.settings.intervalHours", hint: "lado.ruleProposals.settings.intervalHoursHint" },
	windowDays: { label: "lado.ruleProposals.settings.windowDays", hint: "lado.ruleProposals.settings.windowDaysHint" },
	maxCandidates: { label: "lado.ruleProposals.settings.maxCandidates", hint: "lado.ruleProposals.settings.maxCandidatesHint" },
	maxInputKiB: { label: "lado.ruleProposals.settings.maxInputKiB", hint: "lado.ruleProposals.settings.maxInputKiBHint" },
	maxRunsPerDay: { label: "lado.ruleProposals.settings.maxRunsPerDay", hint: "lado.ruleProposals.settings.maxRunsPerDayHint" },
	retireAfterDays: { label: "lado.ruleProposals.settings.retireAfterDays", hint: "lado.ruleProposals.settings.retireAfterDaysHint" },
};
