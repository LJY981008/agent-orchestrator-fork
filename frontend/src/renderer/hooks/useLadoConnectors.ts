// LADO fork: which sessions get a connector, the Slack channels each project
// may read and send in, and the Slack messages waiting for the developer's
// approval (issue #253, docs/LJY-PRD/adr/0030-slack-connector.md).
//
// Reading is a plain daemon call. Changing the access and approving a
// message go only through the desktop main process, which reads the state
// again, names what changes, asks the developer and signs the request; the
// bridge answers null where there is no desktop app, and the daemon refuses
// any change without the signature. Declining a message sends nothing, so it
// is a plain call.
import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import type { TFunction } from "i18next";
import type { components } from "../../api/schema";
import { apiClient } from "../lib/api-client";
import { aoBridge } from "../lib/bridge";
import { LadoApiError, ladoError } from "../lib/lado";
import { ladoErrorText } from "../lib/lado-errors";
import type { MessageKey } from "../i18n/messages";
import { usesPreviewWorkspaceData } from "../lib/preview-mode";
import { connectorsApi, connectorsQueryKey, type Connector } from "./useConnectors";

export type LadoConnectorAccess = components["schemas"]["LadoConnectorAccess"];
export type LadoConnectorInfo = components["schemas"]["LadoConnectorInfo"];
export type LadoConnectorReceivers = LadoConnectorAccess["receivers"];
export type LadoSlackChannel = components["schemas"]["LadoSlackChannel"];
export type LadoSlackIdentity = components["schemas"]["LadoSlackIdentity"];
export type LadoBlockedTool = components["schemas"]["LadoBlockedTool"];
export type LadoConnectorRedirects = components["schemas"]["LadoConnectorRedirects"];
export type LadoSlackDraft = components["schemas"]["LadoSlackDraft"];
export type LadoSlackDraftState = LadoSlackDraft["state"];
export type LadoRedirectMode = components["schemas"]["LadoConnectorApp"]["redirect"];

/** The user scopes a Slack sign-in asks for (lado_slack_tools.go slackScopes); the app needs them. */
export const LADO_SLACK_SCOPES = ["channels:history", "groups:history", "chat:write"] as const;
/** The limits the daemon and main check (lado_scope.go). */
export const LADO_MAX_CHANNELS_PER_PROJECT = 50;
export const LADO_MAX_SLACK_CHANNEL_NAME = 80;
/** A Slack channel ID the relay accepts: a public (C) or private (G) channel, never a DM. */
export const LADO_SLACK_CHANNEL_ID = /^[CG][A-Z0-9]{2,31}$/;

export const ladoConnectorRedirectsQueryKey = ["lado", "connectors", "redirects"] as const;
export const ladoConnectorAccessQueryKey = (connectorId: string) => ["lado", "connectors", "access", connectorId] as const;
export const ladoSlackDraftsQueryKey = (sessionId: string) => ["lado", "connectors", "slack-drafts", sessionId] as const;

/** Whether a server URL is Slack's: slack.com or a subdomain, as the daemon decides it. */
export function isSlackServerUrl(raw: string | undefined): boolean {
	if (!raw) return false;
	try {
		const host = new URL(raw.trim()).hostname.toLowerCase().replace(/\.+$/, "");
		return host === "slack.com" || host.endsWith(".slack.com");
	} catch {
		return false;
	}
}

/** The receivers of a connector: an old connector without the field goes to every session. */
export function connectorReceivers(connector: Pick<Connector, "lado">): LadoConnectorReceivers {
	return connector.lado?.receivers ?? "all";
}

/**
 * Whether a connector reaches a session of this kind: one only orchestrators
 * get skips every other session (worker, bot, a chat a person opened).
 */
export function ladoConnectorReaches(connector: Pick<Connector, "lado">, sessionKind: string | undefined): boolean {
	return connectorReceivers(connector) === "all" || sessionKind === "orchestrator";
}

/**
 * Whether a local session gets a Slack connector, so its chat asks the daemon
 * for the Slack messages waiting for approval. A remote host's session never asks.
 */
export function useLadoSessionGetsSlack(sessionKind: string | undefined, local: boolean): boolean {
	const query = useQuery({ queryKey: connectorsQueryKey, queryFn: connectorsApi.list, enabled: local, staleTime: 30_000, refetchInterval: local ? 30_000 : false, retry: false });
	return local && (query.data ?? []).some((connector) => connector.enabled && connector.lado?.slack === true && ladoConnectorReaches(connector, sessionKind));
}

/** Whether the saved app's redirect URL is not the daemon's one now (the port moved). */
export function redirectMismatch(connector: Pick<Connector, "lado">): { registered: string; current: string } | undefined {
	const app = connector.lado?.app;
	if (!app?.registeredRedirectUrl || !app.redirectUrl || app.registeredRedirectUrl === app.redirectUrl) return undefined;
	return { registered: app.registeredRedirectUrl, current: app.redirectUrl };
}

/** A workspace and user as people read them: names when known, else ids. */
export function slackIdentityText(identity: LadoSlackIdentity): { team: string; user: string } {
	return { team: identity.teamName || identity.teamId, user: identity.userName || identity.userId };
}

/** A channel as people read it: #name (ID), or the ID alone. */
export function slackChannelText(channel: LadoSlackChannel): string {
	return channel.name ? `#${channel.name} (${channel.id})` : channel.id;
}

/** Why a channel the developer typed cannot be added, or undefined when it can. */
export function slackChannelProblem(
	id: string,
	existing: readonly LadoSlackChannel[],
): "invalid" | "duplicate" | "tooMany" | undefined {
	if (!LADO_SLACK_CHANNEL_ID.test(id)) return "invalid";
	if (existing.some((channel) => channel.id === id)) return "duplicate";
	if (existing.length >= LADO_MAX_CHANNELS_PER_PROJECT) return "tooMany";
	return undefined;
}

/** A typed channel name as it is saved: one line, no leading #, at most 80 characters. */
export function slackChannelName(raw: string): string {
	return raw.replace(/[\r\n\t]+/g, " ").trim().replace(/^#+/, "").trim().slice(0, LADO_MAX_SLACK_CHANNEL_NAME);
}

/** The text the copy button puts on the clipboard: one blocked tool on each line. */
export function blockedToolsText(blocked: readonly LadoBlockedTool[]): string {
	return blocked.map((tool) => `${tool.name}(${tool.args.join(", ")}) ${tool.reason}`).join("\n");
}

function unreadable(): LadoApiError {
	return new LadoApiError("The AO daemon's answer about the connector could not be read.");
}

export async function fetchLadoConnectorRedirects(signal?: AbortSignal): Promise<LadoConnectorRedirects> {
	if (usesPreviewWorkspaceData) {
		return { http: "http://localhost:3011/oauth/mcp/callback", https: "https://localhost:3011/oauth/mcp/callback" };
	}
	const { data, error } = await apiClient.GET("/api/v1/lado/connectors/redirects", { signal });
	if (error) throw ladoError(error, "Could not read the redirect URLs");
	if (!data || typeof data.http !== "string" || typeof data.https !== "string") throw unreadable();
	return data;
}

export async function fetchLadoConnectorAccess(connectorId: string, signal?: AbortSignal): Promise<LadoConnectorAccess> {
	const { data, error } = await apiClient.GET("/api/v1/lado/connectors/{connectorId}/access", {
		params: { path: { connectorId } },
		signal,
	});
	if (error) throw ladoError(error, "Could not read the connector's access");
	if (!data || typeof data.sha256 !== "string" || !Array.isArray(data.blocked)) throw unreadable();
	return data;
}

export async function fetchLadoSlackDrafts(sessionId: string, signal?: AbortSignal): Promise<LadoSlackDraft[]> {
	const { data, error } = await apiClient.GET("/api/v1/lado/connectors/slack/drafts", {
		params: { query: { sessionId } },
		signal,
	});
	if (error) throw ladoError(error, "Could not read the Slack messages");
	if (!data || !Array.isArray(data.drafts)) throw unreadable();
	return data.drafts;
}

export async function declineLadoSlackDraft(draftId: string): Promise<LadoSlackDraft> {
	const { data, error } = await apiClient.POST("/api/v1/lado/connectors/slack/drafts/{draftId}/decline", {
		params: { path: { draftId } },
	});
	if (error) throw ladoError(error, "Could not decline the Slack message");
	if (!data?.draft) throw unreadable();
	return data.draft;
}

export function useLadoConnectorRedirects(enabled = true) {
	return useQuery({ queryKey: ladoConnectorRedirectsQueryKey, queryFn: ({ signal }) => fetchLadoConnectorRedirects(signal), enabled, retry: false });
}

export function useLadoConnectorAccess(connectorId: string) {
	return useQuery({
		queryKey: ladoConnectorAccessQueryKey(connectorId),
		queryFn: ({ signal }) => fetchLadoConnectorAccess(connectorId, signal),
		enabled: connectorId !== "",
		retry: false,
	});
}

/** Whether a draft can still change by itself, so the card keeps asking. */
export function ladoSlackDraftOpen(state: LadoSlackDraftState): boolean {
	return state === "pending" || state === "sending";
}

/**
 * The session's Slack messages, oldest first. Only a local session with a
 * Slack connector asks; while one is pending or sending the list refreshes.
 */
export function useLadoSlackDrafts(sessionId: string, enabled: boolean) {
	return useQuery({
		queryKey: ladoSlackDraftsQueryKey(sessionId),
		queryFn: ({ signal }) => fetchLadoSlackDrafts(sessionId, signal),
		enabled: enabled && sessionId !== "" && !usesPreviewWorkspaceData,
		retry: false,
		refetchInterval: (query) => ((query.state.data ?? []).some((draft) => ladoSlackDraftOpen(draft.state)) ? 2000 : 10000),
	});
}

/**
 * What came of a change or an approval: done (the daemon's view), cancelled
 * in the desktop confirmation, refused or failed with the words to show, or
 * not possible here because only the desktop app can ask the developer.
 */
export type LadoConnectorOutcome<T> =
	| { status: "done"; value: T }
	| { status: "cancelled" }
	| { status: "error"; message: string; code?: string }
	| { status: "desktop_only"; message: string };

const errorKeys: Record<string, MessageKey> = {
	LADO_CONNECTOR_ACCESS_CHANGED: "settings.connectors.lado.error.changed",
	INVALID_CONNECTOR_CHANNELS: "settings.connectors.lado.error.invalidChannels",
	INVALID_CONNECTOR_RECEIVERS: "settings.connectors.lado.error.invalidReceivers",
	CONNECTOR_NOT_FOUND: "settings.connectors.lado.error.notFound",
	SLACK_DRAFT_NOT_FOUND: "settings.connectors.lado.error.draftNotFound",
	SLACK_DRAFT_NOT_PENDING: "settings.connectors.lado.error.draftNotPending",
	SLACK_DRAFT_CHANGED: "settings.connectors.lado.error.draftChanged",
	SLACK_DRAFT_REFUSED: "settings.connectors.lado.error.draftRefused",
};

/** A refused or failed connector call in the developer's language. */
export function ladoConnectorErrorText(t: TFunction, error: unknown): string {
	const key = error instanceof LadoApiError && error.code ? errorKeys[error.code] : undefined;
	return key ? t(key) : ladoErrorText(t, error);
}

type DesktopFailure = { status: "error"; message: string; code?: string; details?: Record<string, unknown> };

function desktopFailure(t: TFunction, result: DesktopFailure): LadoConnectorOutcome<never> {
	const error = new LadoApiError(result.message, result.code, result.details);
	return { status: "error", message: ladoConnectorErrorText(t, error), ...(result.code ? { code: result.code } : {}) };
}

/**
 * Changes who gets a connector and, for Slack, the channels of each project.
 * Main reads the access again, names what changes, asks and signs.
 */
export async function changeLadoConnectorAccess(
	connectorId: string,
	change: { receivers: LadoConnectorReceivers; channels: Record<string, LadoSlackChannel[]> },
	{ queryClient, t }: { queryClient: QueryClient; t: TFunction },
): Promise<LadoConnectorOutcome<LadoConnectorAccess>> {
	let result;
	try {
		// The bridge answers null when there is no desktop main process to ask.
		result = (await aoBridge.lado?.presence?.changeConnectorAccess?.({ connectorId, receivers: change.receivers, channels: change.channels })) ?? null;
	} catch {
		return { status: "error", message: t("lado.error.unreachable") };
	}
	if (!result) return { status: "desktop_only", message: t("settings.connectors.lado.desktopOnly") };
	if (result.status === "cancelled") return result;
	if (result.status === "error") {
		if (result.code === "LADO_CONNECTOR_ACCESS_CHANGED") void queryClient.invalidateQueries({ queryKey: ladoConnectorAccessQueryKey(connectorId) });
		return desktopFailure(t, result);
	}
	queryClient.setQueryData(ladoConnectorAccessQueryKey(connectorId), result.access);
	void queryClient.invalidateQueries({ queryKey: connectorsQueryKey });
	return { status: "done", value: result.access };
}

/** Approves one Slack message as the card showed it; main reads it again and asks. */
export async function approveLadoSlackDraft(
	draft: Pick<LadoSlackDraft, "id" | "sha256" | "sessionId">,
	{ queryClient, t }: { queryClient: QueryClient; t: TFunction },
): Promise<LadoConnectorOutcome<LadoSlackDraft>> {
	let result;
	try {
		result = (await aoBridge.lado?.presence?.approveSlackDraft?.({ draftId: draft.id, sha256: draft.sha256 })) ?? null;
	} catch {
		return { status: "error", message: t("lado.error.unreachable") };
	}
	if (!result) return { status: "desktop_only", message: t("settings.connectors.lado.desktopOnly") };
	if (result.status === "cancelled") return result;
	void queryClient.invalidateQueries({ queryKey: ladoSlackDraftsQueryKey(draft.sessionId) });
	if (result.status === "error") return desktopFailure(t, result);
	return { status: "done", value: result.draft };
}

/** The access change, resolving to the outcome and never throwing. */
export function useChangeLadoConnectorAccess(connectorId: string, t: TFunction) {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: (change: { receivers: LadoConnectorReceivers; channels: Record<string, LadoSlackChannel[]> }) =>
			changeLadoConnectorAccess(connectorId, change, { queryClient, t }),
		retry: false,
	});
}

/** Approving and declining a session's Slack messages, resolving to the outcome. */
export function useLadoSlackDraftActions(sessionId: string, t: TFunction) {
	const queryClient = useQueryClient();
	const approve = useMutation({
		mutationFn: (draft: LadoSlackDraft) => approveLadoSlackDraft(draft, { queryClient, t }),
		retry: false,
	});
	const decline = useMutation({
		mutationFn: async (draft: LadoSlackDraft): Promise<LadoConnectorOutcome<LadoSlackDraft>> => {
			try {
				return { status: "done", value: await declineLadoSlackDraft(draft.id) };
			} catch (error) {
				return { status: "error", message: ladoConnectorErrorText(t, error) };
			} finally {
				void queryClient.invalidateQueries({ queryKey: ladoSlackDraftsQueryKey(sessionId) });
			}
		},
		retry: false,
	});
	return { approve, decline };
}
