// LADO fork: a project's upstream sync in the app (issue #136). The setting
// names the fork's upstream remote and branch: commit_messages leaves the
// commits the pinned upstream commit reaches out, and a periodic check counts
// the upstream's new commits and the files both sides changed, then opens a
// sync issue and task or tells the orchestrator. A pull request whose record
// has commit_messages upstream.sync merges with a merge commit by default, so
// the upstream's history stays (a squash lost it in #131).
import type { TFunction } from "i18next";
import type { components } from "../../api/schema";
import type { MessageKey } from "../i18n/messages";
import { apiClient } from "./api-client";
import { ladoError, LadoApiError, type LadoVerification, type LadoVerifyItem } from "./lado";
import { ladoErrorText } from "./lado-errors";

export type LadoUpstreamSync = components["schemas"]["LadoUpstreamSyncResponse"];
export type LadoUpstreamCheck = components["schemas"]["LadoUpstreamCheckResponse"];
export type LadoUpstreamCheckOutcome = LadoUpstreamCheck["outcome"];
export type LadoUpstreamSyncInput = components["schemas"]["UpdateLadoUpstreamSyncRequest"];
export type LadoCommitUpstream = components["schemas"]["LadoVerifyCommitUpstreamResponse"];

/** How the app merges a pull request through AO's merge route; rebase is not offered. */
export type LadoMergeMethod = "squash" | "merge";

export const ladoUpstreamSyncQueryKey = (projectId: string) => ["lado", "upstream-sync", projectId] as const;

/** The project's upstream sync setting with the last check; the defaults, off, when it never saved one. */
export async function fetchLadoUpstreamSync(projectId: string, signal?: AbortSignal): Promise<LadoUpstreamSync> {
	const { data, error } = await apiClient.GET("/api/v1/lado/projects/{projectId}/upstream-sync", {
		params: { path: { projectId } },
		signal,
	});
	if (error) throw ladoError(error, "Could not load the upstream sync");
	return data;
}

/** Replaces the setting; LADO pins the remote's URL and keeps the sync task and the last check. */
export async function updateLadoUpstreamSync(projectId: string, body: LadoUpstreamSyncInput): Promise<LadoUpstreamSync> {
	const { data, error } = await apiClient.PUT("/api/v1/lado/projects/{projectId}/upstream-sync", {
		params: { path: { projectId } },
		body,
	});
	if (error) throw ladoError(error, "Could not save the upstream sync");
	return data;
}

/** Checks the upstream now, whatever the interval, and returns the setting with that check. */
export async function checkLadoUpstreamSync(projectId: string): Promise<LadoUpstreamSync> {
	const { data, error } = await apiClient.POST("/api/v1/lado/projects/{projectId}/upstream-sync/check", {
		params: { path: { projectId } },
	});
	if (error) throw ladoError(error, "Could not check the upstream");
	return data;
}

/** What the settings card edits; the numbers stay text while the developer types. */
export type LadoUpstreamSyncDraft = {
	remote: string;
	branch: string;
	checkEnabled: boolean;
	intervalDays: string;
	commitThreshold: string;
	overlapThreshold: string;
};

export function ladoUpstreamSyncDraft(saved: LadoUpstreamSync): LadoUpstreamSyncDraft {
	return {
		remote: saved.remote,
		branch: saved.branch,
		checkEnabled: saved.checkEnabled,
		intervalDays: String(saved.intervalDays),
		commitThreshold: String(saved.commitThreshold),
		overlapThreshold: String(saved.overlapThreshold),
	};
}

/** Whether two drafts would save the same setting. */
export function ladoUpstreamSyncSameDraft(a: LadoUpstreamSyncDraft, b: LadoUpstreamSyncDraft): boolean {
	return (
		a.remote.trim() === b.remote.trim() &&
		a.branch.trim() === b.branch.trim() &&
		a.checkEnabled === b.checkEnabled &&
		a.intervalDays.trim() === b.intervalDays.trim() &&
		a.commitThreshold.trim() === b.commitThreshold.trim() &&
		a.overlapThreshold.trim() === b.overlapThreshold.trim()
	);
}

type NumberField = "intervalDays" | "commitThreshold" | "overlapThreshold";

/** The range the daemon holds each number to, as its answer names it. */
export function ladoUpstreamSyncRange(saved: LadoUpstreamSync, field: NumberField): { min: number; max: number } {
	switch (field) {
		case "intervalDays":
			return { min: saved.minIntervalDays, max: saved.maxIntervalDays };
		case "commitThreshold":
			return { min: saved.minCommitThreshold, max: saved.maxCommitThreshold };
		case "overlapThreshold":
			return { min: 0, max: saved.maxOverlapThreshold };
	}
}

/**
 * The draft's numbers that are no whole number in their range, for the card
 * to mark before it sends anything; the daemon checks them again.
 */
export function ladoUpstreamSyncInvalidFields(draft: LadoUpstreamSyncDraft, saved: LadoUpstreamSync): NumberField[] {
	const fields: NumberField[] = ["intervalDays", "commitThreshold", "overlapThreshold"];
	return fields.filter((field) => {
		const text = draft[field].trim();
		if (!/^\d+$/.test(text)) return true;
		const value = Number(text);
		const { min, max } = ladoUpstreamSyncRange(saved, field);
		return value < min || value > max;
	});
}

/** The request a valid draft saves. */
export function ladoUpstreamSyncInput(draft: LadoUpstreamSyncDraft): LadoUpstreamSyncInput {
	return {
		remote: draft.remote.trim(),
		branch: draft.branch.trim(),
		checkEnabled: draft.checkEnabled,
		intervalDays: Number(draft.intervalDays.trim()),
		commitThreshold: Number(draft.commitThreshold.trim()),
		overlapThreshold: Number(draft.overlapThreshold.trim()),
	};
}

const fieldKeys: Record<string, MessageKey> = {
	remote: "lado.upstreamSync.remote",
	remoteUrl: "lado.upstreamSync.remote",
	branch: "lado.upstreamSync.branch",
	checkEnabled: "lado.upstreamSync.checkEnabled",
	intervalDays: "lado.upstreamSync.intervalDays",
	commitThreshold: "lado.upstreamSync.commitThreshold",
	overlapThreshold: "lado.upstreamSync.overlapThreshold",
};

/**
 * Why the daemon refused a change or a check: a refused setting names its
 * field in the card's words with the daemon's reason; every other code reads
 * as ladoErrorText words it.
 */
export function ladoUpstreamSyncErrorText(t: TFunction, error: unknown): string {
	if (error instanceof LadoApiError && error.code === "LADO_UPSTREAM_SYNC_INVALID") {
		const field = typeof error.details?.field === "string" ? error.details.field : "";
		const key = fieldKeys[field];
		return t("lado.upstreamSync.invalid", { field: key ? t(key) : field, message: error.message }).trim();
	}
	return ladoErrorText(t, error);
}

/** The commit_messages item's upstream, when the record has one. */
export function ladoCommitUpstream(verification: Pick<LadoVerification, "items"> | null | undefined): LadoCommitUpstream | undefined {
	return verification?.items.find((item: LadoVerifyItem) => item.kind === "commit_messages")?.details.upstream;
}

/** The upstream ref without refs/remotes/, then the pinned commit's short SHA: upstream/main @1a2b3c4. */
export function ladoUpstreamRefText(upstream: Pick<LadoCommitUpstream, "ref" | "sha">): string {
	const ref = upstream.ref.replace(/^refs\/remotes\//, "");
	return upstream.sha ? `${ref} @${upstream.sha.slice(0, 7)}` : ref;
}

/**
 * What tells a pull request apart as an upstream sync: a short summary's
 * upstreamSync (a task's tracked PRs) or a full record's (with its
 * commit_messages details' upstream.sync).
 */
export type LadoUpstreamSyncSource = { upstreamSync?: boolean; items?: LadoVerification["items"] } | null | undefined;

/**
 * Whether LADO verified the pull request as an upstream sync, which merges
 * with a merge commit by default. Any source that says so is enough; the
 * daemon decides again for a merge that names no method.
 */
export function ladoUpstreamSyncPR(...sources: LadoUpstreamSyncSource[]): boolean {
	return sources.some((source) => {
		if (!source) return false;
		if (source.upstreamSync) return true;
		return source.items ? ladoCommitUpstream({ items: source.items })?.sync === true : false;
	});
}

/**
 * The method a merge sends: the developer's choice when there is one, a
 * merge commit for an upstream sync, else none, so the daemon applies its own
 * default (squash, or a merge commit for a head it verified as a sync).
 */
export function ladoMergeMethodToSend(sync: boolean, chosen: LadoMergeMethod | null): LadoMergeMethod | undefined {
	if (chosen) return chosen;
	return sync ? "merge" : undefined;
}
