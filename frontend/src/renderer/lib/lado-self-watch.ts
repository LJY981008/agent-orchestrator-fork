// LADO fork: LADO's self-watch in the app (issue #170). LADO watches its own
// failures (the daemon log, its own failed runs, flaky CI, worker reports and
// automation runs), groups the same failure into an incident, has a read-only
// session analyse an incident that crossed its minimum count, and files it as
// an issue on the project with the cause candidates. Only one project can
// have it on. The settings card edits a draft that the developer saves in one
// PUT; while an incident waits for or runs its analysis, the card reads the
// view every 15 seconds, since no event tells the app about that.
import { useMutation, useQuery, useQueryClient, type Query } from "@tanstack/react-query";
import type { TFunction } from "i18next";
import type { components } from "../../api/schema";
import type { MessageKey } from "../i18n/messages";
import { apiClient } from "./api-client";
import { ladoError, LadoApiError } from "./lado";
import { ladoErrorText } from "./lado-errors";

export type LadoSelfWatch = components["schemas"]["LadoSelfWatchResponse"];
export type LadoSelfWatchSettings = components["schemas"]["LadoSelfWatchSettingsResponse"];
export type LadoSelfWatchToday = components["schemas"]["LadoSelfWatchTodayResponse"];
export type LadoSelfIncident = components["schemas"]["LadoSelfIncidentResponse"];
export type LadoSelfWatchInput = components["schemas"]["UpdateLadoSelfWatchRequest"];
export type LadoSelfWatchSource = LadoSelfIncident["source"];
export type LadoSelfIncidentState = LadoSelfIncident["state"];
export type LadoSelfHold = NonNullable<LadoSelfIncident["held"]>;

/** The sources in the order the card offers them (domain.LadoSelfWatchSources). */
export const ladoSelfWatchSources: readonly LadoSelfWatchSource[] = ["daemon_log", "lado_failure", "ci_flake", "worker_report", "automation"];

/** The limits the daemon holds the redact terms to (domain.ValidateLadoSelfWatchInput). */
export const LADO_SELF_MAX_REDACT_TERMS = 50;

/** How often the card reads the view while an incident waits for or runs its analysis. */
export const LADO_SELF_WATCH_ACTIVE_REFRESH_MS = 15_000;

export const ladoSelfWatchQueryKey = (projectId: string) => ["lado", "self-watch", projectId] as const;

/** The project's self-watch: its settings (the defaults when it never saved any), the last 24 hours and its incidents. */
export async function fetchLadoSelfWatch(projectId: string): Promise<LadoSelfWatch> {
	const { data, error } = await apiClient.GET("/api/v1/lado/projects/{projectId}/self-watch", { params: { path: { projectId } } });
	if (error) throw ladoError(error, "Could not load the self-watch");
	return data;
}

/** Replaces the project's self-watch settings. */
export async function updateLadoSelfWatch(projectId: string, body: LadoSelfWatchInput): Promise<LadoSelfWatch> {
	const { data, error } = await apiClient.PUT("/api/v1/lado/projects/{projectId}/self-watch", {
		params: { path: { projectId } },
		body,
	});
	if (error) throw ladoError(error, "Could not save the self-watch");
	return data;
}

/** Ignores an incident, so it is never analysed or filed, or takes it back. */
export async function setLadoSelfIncidentIgnored(projectId: string, incidentId: number, ignored: boolean): Promise<LadoSelfIncident> {
	const { data, error } = await apiClient.POST("/api/v1/lado/projects/{projectId}/self-watch/incidents/{incidentId}/ignore", {
		params: { path: { projectId, incidentId } },
		body: { ignored },
	});
	if (error) throw ladoError(error, "Could not change the incident");
	return data;
}

/** Whether an incident waits for or runs its analysis, which only a refresh shows moving on. */
export function ladoSelfWatchActive(view: Pick<LadoSelfWatch, "incidents"> | undefined): boolean {
	return (view?.incidents ?? []).some((incident) => !incident.ignored && (incident.state === "queued" || incident.state === "analyzing"));
}

/** The refresh interval of the view: 15 seconds while an analysis is due or runs, else none. */
export function ladoSelfWatchRefetchInterval(query: Pick<Query<LadoSelfWatch, Error>, "state">): number | false {
	return ladoSelfWatchActive(query.state.data) ? LADO_SELF_WATCH_ACTIVE_REFRESH_MS : false;
}

export function useLadoSelfWatch(projectId: string, enabled = true) {
	return useQuery({
		queryKey: ladoSelfWatchQueryKey(projectId),
		queryFn: () => fetchLadoSelfWatch(projectId),
		enabled: enabled && Boolean(projectId),
		refetchInterval: ladoSelfWatchRefetchInterval,
		retry: false,
	});
}

/** Saves the project's whole self-watch settings; the card shows what the daemon kept. */
export function useUpdateLadoSelfWatch(projectId: string) {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: (input: LadoSelfWatchInput) => updateLadoSelfWatch(projectId, input),
		onSuccess: (view) => queryClient.setQueryData(ladoSelfWatchQueryKey(projectId), view),
		retry: false,
	});
}

/** Ignores an incident or takes it back; the incident in the view takes the daemon's answer. */
export function useSetLadoSelfIncidentIgnored(projectId: string) {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: ({ incidentId, ignored }: { incidentId: number; ignored: boolean }) => setLadoSelfIncidentIgnored(projectId, incidentId, ignored),
		onSuccess: (incident) =>
			queryClient.setQueryData<LadoSelfWatch>(ladoSelfWatchQueryKey(projectId), (view) =>
				view ? { ...view, incidents: view.incidents.map((known) => (known.id === incident.id ? incident : known)) } : view,
			),
		retry: false,
	});
}

/** The settings as the card edits them; the redact terms are one per line. */
export type LadoSelfWatchDraft = {
	enabled: boolean;
	sources: LadoSelfWatchSource[];
	repository: string;
	errorMinCount: number;
	warnMinCount: number;
	dailyIssueCap: number;
	autoPlan: boolean;
	autoPlanDailyCap: number;
	analysisDailyCap: number;
	analysisTimeoutMinutes: number;
	redactTerms: string;
};

export type LadoSelfWatchNumber = "errorMinCount" | "warnMinCount" | "dailyIssueCap" | "autoPlanDailyCap" | "analysisDailyCap" | "analysisTimeoutMinutes";

/** The draft of saved settings. */
export function ladoSelfWatchDraft(saved: LadoSelfWatchSettings): LadoSelfWatchDraft {
	return {
		enabled: saved.enabled,
		sources: ladoSelfWatchSources.filter((source) => saved.sources.includes(source)),
		repository: saved.repository,
		errorMinCount: saved.errorMinCount,
		warnMinCount: saved.warnMinCount,
		dailyIssueCap: saved.dailyIssueCap,
		autoPlan: saved.autoPlan,
		autoPlanDailyCap: saved.autoPlanDailyCap,
		analysisDailyCap: saved.analysisDailyCap,
		analysisTimeoutMinutes: saved.analysisTimeoutMinutes,
		redactTerms: saved.redactTerms.join("\n"),
	};
}

/** The redact terms of the draft: each line trimmed, blank lines and repeats dropped. */
export function ladoSelfRedactTerms(text: string): string[] {
	return [
		...new Set(
			text
				.split("\n")
				.map((line) => line.trim())
				.filter((line) => line !== ""),
		),
	];
}

/** What a save sends: the sources in their fixed order, each once. */
export function ladoSelfWatchInput(draft: LadoSelfWatchDraft): LadoSelfWatchInput {
	return {
		enabled: draft.enabled,
		sources: ladoSelfWatchSources.filter((source) => draft.sources.includes(source)),
		repository: draft.repository,
		errorMinCount: draft.errorMinCount,
		warnMinCount: draft.warnMinCount,
		dailyIssueCap: draft.dailyIssueCap,
		autoPlan: draft.autoPlan,
		autoPlanDailyCap: draft.autoPlanDailyCap,
		analysisDailyCap: draft.analysisDailyCap,
		analysisTimeoutMinutes: draft.analysisTimeoutMinutes,
		redactTerms: ladoSelfRedactTerms(draft.redactTerms),
	};
}

/** Whether two drafts save the same settings. */
export function ladoSelfWatchSameInput(left: LadoSelfWatchDraft, right: LadoSelfWatchDraft): boolean {
	return JSON.stringify(ladoSelfWatchInput(left)) === JSON.stringify(ladoSelfWatchInput(right));
}

/** An issue ref without its provider, as people read it: github:acme/demo#12 → acme/demo#12. */
export function ladoSelfIssueText(issueRef: string): string {
	return issueRef.replace(/^[a-z]+:/, "");
}

/** The incidents the card lists: those that need a look first, then the newest seen. */
export function ladoSelfIncidentsOrdered(incidents: readonly LadoSelfIncident[]): LadoSelfIncident[] {
	const settled = (incident: LadoSelfIncident) => incident.ignored || incident.state === "filed" || incident.state === "linked";
	return [...incidents].sort((a, b) => Number(settled(a)) - Number(settled(b)) || Date.parse(b.lastSeenAt) - Date.parse(a.lastSeenAt));
}

export const ladoSelfSourceKeys: Record<LadoSelfWatchSource, MessageKey> = {
	daemon_log: "lado.selfWatch.source.daemon_log",
	lado_failure: "lado.selfWatch.source.lado_failure",
	ci_flake: "lado.selfWatch.source.ci_flake",
	worker_report: "lado.selfWatch.source.worker_report",
	automation: "lado.selfWatch.source.automation",
};

export const ladoSelfSourceHintKeys: Record<LadoSelfWatchSource, MessageKey> = {
	daemon_log: "lado.selfWatch.sourceHint.daemon_log",
	lado_failure: "lado.selfWatch.sourceHint.lado_failure",
	ci_flake: "lado.selfWatch.sourceHint.ci_flake",
	worker_report: "lado.selfWatch.sourceHint.worker_report",
	automation: "lado.selfWatch.sourceHint.automation",
};

export const ladoSelfStateKeys: Record<LadoSelfIncidentState, MessageKey> = {
	collecting: "lado.selfWatch.state.collecting",
	queued: "lado.selfWatch.state.queued",
	analyzing: "lado.selfWatch.state.analyzing",
	analyzed: "lado.selfWatch.state.analyzed",
	filed: "lado.selfWatch.state.filed",
	linked: "lado.selfWatch.state.linked",
	held: "lado.selfWatch.state.held",
};

export const ladoSelfHoldKeys: Record<LadoSelfHold, MessageKey> = {
	issue_cap: "lado.selfWatch.held.issue_cap",
	analysis_cap: "lado.selfWatch.held.analysis_cap",
	create_failed: "lado.selfWatch.held.create_failed",
	mode_off: "lado.selfWatch.held.mode_off",
};

/** An incident's state in the developer's language; a held one says why. */
export function ladoSelfStateText(t: TFunction, incident: Pick<LadoSelfIncident, "state" | "held" | "ignored">): string {
	if (incident.ignored) return t("lado.selfWatch.state.ignored");
	if (incident.state === "held" && incident.held) return t(ladoSelfHoldKeys[incident.held]);
	return t(ladoSelfStateKeys[incident.state]);
}

// The labels of the settings the daemon names in LADO_SELF_WATCH_INVALID.
const fieldKeys: Partial<Record<string, MessageKey>> = {
	sources: "lado.selfWatch.sources",
	repository: "lado.selfWatch.repository",
	errorMinCount: "lado.selfWatch.errorMinCount",
	warnMinCount: "lado.selfWatch.warnMinCount",
	dailyIssueCap: "lado.selfWatch.dailyIssueCap",
	autoPlanDailyCap: "lado.selfWatch.autoPlanDailyCap",
	analysisDailyCap: "lado.selfWatch.analysisDailyCap",
	analysisTimeoutMinutes: "lado.selfWatch.analysisTimeoutMinutes",
	redactTerms: "lado.selfWatch.redactTerms",
};

/**
 * What to show for a failed self-watch call: the setting the daemon refused,
 * the project that already has self-watch on, a gone incident; any other
 * error as every LADO error reads.
 */
export function ladoSelfWatchErrorText(t: TFunction, error: unknown): string {
	if (error instanceof LadoApiError) {
		const detail = (name: string) => (typeof error.details?.[name] === "string" ? (error.details[name] as string) : "");
		switch (error.code) {
			case "LADO_SELF_WATCH_INVALID": {
				const field = detail("field");
				const key = fieldKeys[field];
				return t("lado.selfWatch.error.invalid", { field: key ? t(key) : field });
			}
			case "LADO_SELF_WATCH_TAKEN":
				return t("lado.selfWatch.error.taken", { project: detail("projectId") });
			case "LADO_SELF_INCIDENT_NOT_FOUND":
				return t("lado.selfWatch.error.incidentNotFound");
			case "LADO_SELF_WATCH_FAILED":
				return t("lado.error.internal");
			default:
				break;
		}
	}
	return ladoErrorText(t, error);
}
