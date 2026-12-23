// LADO fork: a project's skill proposals (issue #237, a follow-up of #236). A
// run groups the project's merged tasks by the folders their plans changed,
// adds the skill notes workers reported and the knowledge notes on those
// folders, and only a group above the thresholds goes to an agent, which
// proposes a new skill or the fix of one. The developer approves or rejects a
// proposal; only an approval files an issue in the project's tracker and
// requests its plan, and the usual plan approval, pull request and
// integration approval follow. Scheduled runs are off until turned on; a
// check by hand works either way. This file reads and changes them for the
// project's settings card.
import type { components } from "../../api/schema";
import type { MessageKey } from "../i18n/messages";
import { apiClient } from "./api-client";
import { ladoError } from "./lado";
import { compareLadoSkillRepos } from "./lado-skill-repos";

// The repository fields (#239) are typed here until the integration
// regenerates schema.ts with them; the daemon leaves them out for a
// single-repository project. repo is the workspace child the proposal's issue
// goes to; otherRepos are the other children the feature spans, whose skills
// only point at the proposal's skill.
export type LadoSkillProposal = components["schemas"]["LadoSkillProposal"] & { repo?: string; otherRepos?: string[] };
export type LadoSkillProposalsView = Omit<components["schemas"]["LadoSkillProposalsResponse"], "proposals"> & {
	proposals: LadoSkillProposal[];
};
export type LadoSkillProposalKind = LadoSkillProposal["kind"];
export type LadoSkillProposalState = LadoSkillProposal["state"];
export type LadoSkillProposalFilingState = NonNullable<LadoSkillProposal["filingState"]>;
export type LadoSkillProposalRun = components["schemas"]["LadoSkillProposalRun"];
export type LadoSkillProposalRunState = LadoSkillProposalRun["state"];
export type LadoSkillProposalRunTrigger = LadoSkillProposalRun["trigger"];
export type LadoSkillSignal = components["schemas"]["LadoSkillSignal"];
export type LadoSkillSignalKind = LadoSkillSignal["kind"];
/** The project's settings as the daemon answers them, defaults (off) included. */
export type LadoSkillProposalSettingsState = components["schemas"]["LadoSkillProposalSettings"];
/** What a save sends: every setting but the project and the time. */
export type LadoSkillProposalSettings = components["schemas"]["LadoSkillProposalSettingsRequest"];

/** The numeric settings, in the order the card lists them. */
export type LadoSkillProposalNumberSetting = Exclude<keyof LadoSkillProposalSettings, "enabled">;
export const ladoSkillProposalNumberSettings: readonly LadoSkillProposalNumberSetting[] = [
	"windowDays",
	"minTasks",
	"minReports",
	"minNotes",
	"maxProposals",
	"intervalHours",
	"maxRunsPerDay",
	"maxInputKiB",
];

/**
 * The ranges the daemon accepts (domain.LadoSkillProposalSettings.Validate).
 * The daemon does not send them; a value outside answers 400
 * LADO_SKILL_PROPOSAL_SETTINGS_INVALID, so the card stops the save first.
 */
export const ladoSkillProposalSettingRanges: Record<LadoSkillProposalNumberSetting, { min: number; max: number }> = {
	windowDays: { min: 30, max: 180 },
	minTasks: { min: 3, max: 20 },
	minReports: { min: 2, max: 20 },
	minNotes: { min: 1, max: 20 },
	maxProposals: { min: 1, max: 5 },
	intervalHours: { min: 6, max: 720 },
	maxRunsPerDay: { min: 1, max: 6 },
	maxInputKiB: { min: 16, max: 256 },
};

export const ladoSkillProposalSettingKeys: Record<LadoSkillProposalNumberSetting, { label: MessageKey; hint: MessageKey }> = {
	windowDays: { label: "lado.skillProposal.settings.windowDays", hint: "lado.skillProposal.settings.windowDaysHint" },
	minTasks: { label: "lado.skillProposal.settings.minTasks", hint: "lado.skillProposal.settings.minTasksHint" },
	minReports: { label: "lado.skillProposal.settings.minReports", hint: "lado.skillProposal.settings.minReportsHint" },
	minNotes: { label: "lado.skillProposal.settings.minNotes", hint: "lado.skillProposal.settings.minNotesHint" },
	maxProposals: { label: "lado.skillProposal.settings.maxProposals", hint: "lado.skillProposal.settings.maxProposalsHint" },
	intervalHours: { label: "lado.skillProposal.settings.intervalHours", hint: "lado.skillProposal.settings.intervalHoursHint" },
	maxRunsPerDay: { label: "lado.skillProposal.settings.maxRunsPerDay", hint: "lado.skillProposal.settings.maxRunsPerDayHint" },
	maxInputKiB: { label: "lado.skillProposal.settings.maxInputKiB", hint: "lado.skillProposal.settings.maxInputKiBHint" },
};

export const ladoSkillProposalKindKeys: Record<LadoSkillProposalKind, MessageKey> = {
	create: "lado.skillProposal.kind.create",
	update: "lado.skillProposal.kind.update",
};

export const ladoSkillProposalStateKeys: Record<LadoSkillProposalState, MessageKey> = {
	pending: "lado.skillProposal.state.pending",
	approved: "lado.skillProposal.state.approved",
	rejected: "lado.skillProposal.state.rejected",
	stale: "lado.skillProposal.state.stale",
};

export const ladoSkillProposalFilingKeys: Record<LadoSkillProposalFilingState, MessageKey> = {
	filing: "lado.skillProposal.filing.filing",
	filed: "lado.skillProposal.filing.filed",
	unconfirmed: "lado.skillProposal.filing.unconfirmed",
	interrupted: "lado.skillProposal.filing.interrupted",
};

export const ladoSkillSignalKindKeys: Record<LadoSkillSignalKind, MessageKey> = {
	task: "lado.skillProposal.signal.task",
	note: "lado.skillProposal.signal.note",
	knowledge: "lado.skillProposal.signal.knowledge",
};

export const ladoSkillProposalRunStateKeys: Record<LadoSkillProposalRunState, MessageKey> = {
	running: "lado.skillProposal.run.state.running",
	done: "lado.skillProposal.run.state.done",
	nothing_to_do: "lado.skillProposal.run.state.nothingToDo",
	failed: "lado.skillProposal.run.state.failed",
};

export const ladoSkillProposalTriggerKeys: Record<LadoSkillProposalRunTrigger, MessageKey> = {
	schedule: "lado.skillProposal.run.trigger.schedule",
	manual: "lado.skillProposal.run.trigger.manual",
};

const runReasonKeys: Partial<Record<string, MessageKey>> = {
	below_threshold: "lado.skillProposal.run.reason.belowThreshold",
	no_new_signals: "lado.skillProposal.run.reason.noNewSignals",
	all_held: "lado.skillProposal.run.reason.allHeld",
	agent_unsupported: "lado.skillProposal.run.reason.agentUnsupported",
	interrupted: "lado.skillProposal.run.reason.interrupted",
};

/** The key of a run's known reason; a failed run's error summary has none and shows as it is. */
export function ladoSkillProposalRunReasonKey(reason: string | undefined): MessageKey | undefined {
	return reason ? runReasonKeys[reason] : undefined;
}

/** Under the LADO root, so one invalidation of LADO's data reaches it too. */
export const ladoSkillProposalsQueryKey = (projectId: string) => ["lado", "skill-proposals", projectId] as const;

/** How often the card reads the view again while a run of the project runs; only then. */
export const LADO_SKILL_PROPOSAL_RUN_REFRESH_MS = 5_000;
/** The daemon's limit on a reject reason, in characters. */
export const LADO_SKILL_PROPOSAL_REJECT_REASON_MAX = 500;

/** The project's settings, whether LADO can propose skills for it, its proposals and its latest runs. */
export async function fetchLadoSkillProposals(projectId: string, signal?: AbortSignal): Promise<LadoSkillProposalsView> {
	const { data, error } = await apiClient.GET("/api/v1/lado/projects/{projectId}/skill-proposals", {
		params: { path: { projectId } },
		signal,
	});
	if (error) throw ladoError(error, "Could not load the skill proposals");
	return data;
}

/** Replaces the project's settings; 400 LADO_SKILL_PROPOSAL_SETTINGS_INVALID outside the ranges. */
export async function updateLadoSkillProposalSettings(
	projectId: string,
	settings: LadoSkillProposalSettings,
): Promise<LadoSkillProposalSettingsState> {
	const { data, error } = await apiClient.PUT("/api/v1/lado/projects/{projectId}/skill-proposals/settings", {
		params: { path: { projectId } },
		body: settings,
	});
	if (error) throw ladoError(error, "Could not save the skill proposal settings");
	return data;
}

/**
 * Starts a check by hand, scheduled runs on or off; a running run of the
 * project is answered instead. 409 LADO_SKILL_PROPOSAL_DAILY_LIMIT past the
 * day's runs, LADO_SKILL_PROPOSAL_UNSUPPORTED for a project LADO cannot list
 * skills for.
 */
export async function requestLadoSkillProposalRun(projectId: string): Promise<LadoSkillProposalRun> {
	const { data, error } = await apiClient.POST("/api/v1/lado/projects/{projectId}/skill-proposals/runs", {
		params: { path: { projectId } },
	});
	if (error) throw ladoError(error, "Could not start a skill proposal check");
	return data;
}

/**
 * Approves a pending proposal: LADO files its issue and requests its plan.
 * retry approves an interrupted one again; without it that is 409
 * LADO_SKILL_PROPOSAL_INTERRUPTED. An open upkeep task is 409
 * LADO_SKILL_UPKEEP_OPEN and leaves the proposal pending.
 */
export async function approveLadoSkillProposal(projectId: string, proposalId: string, retry = false): Promise<LadoSkillProposal> {
	const { data, error } = await apiClient.POST("/api/v1/lado/projects/{projectId}/skill-proposals/{proposalId}/approve", {
		params: { path: { projectId, proposalId } },
		body: retry ? { retry: true } : {},
	});
	if (error) throw ladoError(error, "Could not approve the skill proposal");
	return data;
}

/** Closes a pending or interrupted proposal; its signals no longer count toward the same target. */
export async function rejectLadoSkillProposal(projectId: string, proposalId: string, reason: string): Promise<LadoSkillProposal> {
	const { data, error } = await apiClient.POST("/api/v1/lado/projects/{projectId}/skill-proposals/{proposalId}/reject", {
		params: { path: { projectId, proposalId } },
		body: { reason },
	});
	if (error) throw ladoError(error, "Could not reject the skill proposal");
	return data;
}

/** The settings a save sends, read from what the daemon answered. */
export function ladoSkillProposalSettingsOf(state: LadoSkillProposalSettingsState): LadoSkillProposalSettings {
	const settings = { enabled: state.enabled } as LadoSkillProposalSettings;
	for (const key of ladoSkillProposalNumberSettings) settings[key] = state[key];
	return settings;
}

/** The numeric settings that are not whole numbers inside their range. */
export function ladoSkillProposalSettingsOutOfRange(settings: LadoSkillProposalSettings): LadoSkillProposalNumberSetting[] {
	return ladoSkillProposalNumberSettings.filter((key) => {
		const value = settings[key];
		const { min, max } = ladoSkillProposalSettingRanges[key];
		return !Number.isInteger(value) || value < min || value > max;
	});
}

export function sameLadoSkillProposalSettings(a: LadoSkillProposalSettings, b: LadoSkillProposalSettings): boolean {
	return a.enabled === b.enabled && ladoSkillProposalNumberSettings.every((key) => a[key] === b[key]);
}

/** Whether a run of the project is running, so the view is read again until it ends. */
export function ladoSkillProposalRunning(view: LadoSkillProposalsView | undefined): boolean {
	return Boolean(view?.runs.some((run) => run.state === "running"));
}

/** An approval that stopped while its issue was being made; it waits for a retry or a rejection. */
export function ladoSkillProposalInterrupted(proposal: LadoSkillProposal): boolean {
	return proposal.state === "approved" && proposal.filingState === "interrupted";
}

/** The proposals that wait for the developer: pending ones and interrupted approvals. */
export function ladoSkillProposalsWaiting(view: LadoSkillProposalsView): LadoSkillProposal[] {
	return view.proposals.filter((proposal) => proposal.state === "pending" || ladoSkillProposalInterrupted(proposal));
}

/** Whether a proposal names its repository: a workspace project's (#239). */
export function ladoSkillProposalsByRepo(proposals: readonly LadoSkillProposal[]): boolean {
	return proposals.some((proposal) => Boolean(proposal.repo));
}

/** Proposals by their repository, in the cards' repository order; each keeps the order it came in. */
export function ladoSkillProposalRepoGroups(proposals: readonly LadoSkillProposal[]): { repo: string; proposals: LadoSkillProposal[] }[] {
	const groups = new Map<string, LadoSkillProposal[]>();
	for (const proposal of proposals) {
		const repo = proposal.repo ?? "";
		groups.set(repo, [...(groups.get(repo) ?? []), proposal]);
	}
	return [...groups].map(([repo, list]) => ({ repo, proposals: list })).sort((a, b) => compareLadoSkillRepos(a.repo, b.repo));
}
