// LADO fork (#282): the message sends and refunds an agent was stopped from
// doing until the developer allows them. Reading and declining are plain
// daemon calls; allowing goes only through the desktop main process, which
// reads the permit again, asks the developer and signs the approval.
import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import type { TFunction } from "i18next";
import type { LadoPresenceSendItem, LadoPresenceSendPermit } from "../../shared/lado-presence";
import { apiClient } from "../lib/api-client";
import { aoBridge } from "../lib/bridge";
import { LadoApiError, ladoError } from "../lib/lado";
import { ladoErrorText } from "../lib/lado-errors";
import { usesPreviewWorkspaceData } from "../lib/preview-mode";

export type LadoSendItem = LadoPresenceSendItem;
export type LadoSendPermit = LadoPresenceSendPermit;
export type LadoSendPermitStatus = LadoSendPermit["status"];

/** Whose permits a list holds: one session's, or every session's of a project. */
export type LadoSendPermitScope = { sessionId: string } | { projectId: string };

export const ladoSendPermitsQueryRoot = ["lado", "send-permits"] as const;
export const ladoSendPermitsQueryKey = (scope: LadoSendPermitScope) =>
	"sessionId" in scope ? ([...ladoSendPermitsQueryRoot, "session", scope.sessionId] as const) : ([...ladoSendPermitsQueryRoot, "project", scope.projectId] as const);

function unreadable(): LadoApiError {
	return new LadoApiError("The AO daemon's answer about the send permits could not be read.");
}

export async function fetchLadoSendPermits(scope: LadoSendPermitScope, signal?: AbortSignal): Promise<LadoSendPermit[]> {
	const { data, error } = await apiClient.GET("/api/v1/lado/send-permits", { params: { query: scope }, signal });
	if (error) throw ladoError(error, "Could not read the send permits");
	if (!data || !Array.isArray(data.permits)) throw unreadable();
	return data.permits;
}

export async function declineLadoSendPermit(permit: Pick<LadoSendPermit, "id" | "sha256">): Promise<LadoSendPermit> {
	const { data, error } = await apiClient.POST("/api/v1/lado/send-permits/{permitId}/decline", {
		params: { path: { permitId: permit.id } },
		body: { sha256: permit.sha256 },
	});
	if (error) throw ladoError(error, "Could not decline the send");
	if (!data?.permit) throw unreadable();
	return data.permit;
}

/** Whether a permit still waits on the developer or the agent, so the list keeps asking. */
export function ladoSendPermitOpen(status: LadoSendPermitStatus): boolean {
	return status === "pending" || status === "approved";
}

/** The permits in scope, oldest first; while one is open the list refreshes every two seconds. */
export function useLadoSendPermits(scope: LadoSendPermitScope, enabled: boolean) {
	const id = "sessionId" in scope ? scope.sessionId : scope.projectId;
	return useQuery({
		queryKey: ladoSendPermitsQueryKey(scope),
		queryFn: ({ signal }) => fetchLadoSendPermits(scope, signal),
		enabled: enabled && id !== "" && !usesPreviewWorkspaceData,
		retry: false,
		refetchInterval: (query) => ((query.state.data ?? []).some((permit) => ladoSendPermitOpen(permit.status)) ? 2000 : 10000),
	});
}

/** What came of allowing or declining: the daemon's view, a cancelled confirmation, or the words to show. */
export type LadoSendPermitOutcome =
	| { status: "done"; permit: LadoSendPermit }
	| { status: "cancelled" }
	| { status: "error"; message: string };

/** Allows a permit as the card showed it; main reads it again, asks and signs. */
export async function approveLadoSendPermit(
	permit: Pick<LadoSendPermit, "id" | "sha256">,
	{ queryClient, t }: { queryClient: QueryClient; t: TFunction },
): Promise<LadoSendPermitOutcome> {
	let result;
	try {
		// The bridge answers null when there is no desktop main process to ask.
		result = (await aoBridge.lado?.presence?.approveSendPermit?.({ permitId: permit.id, sha256: permit.sha256 })) ?? null;
	} catch {
		return { status: "error", message: t("lado.error.unreachable") };
	}
	if (!result) return { status: "error", message: t("settings.connectors.lado.desktopOnly") };
	if (result.status === "cancelled") return result;
	void queryClient.invalidateQueries({ queryKey: ladoSendPermitsQueryRoot });
	if (result.status === "error") {
		return { status: "error", message: result.code ? ladoErrorText(t, new LadoApiError(result.message, result.code, result.details)) : result.message };
	}
	return { status: "done", permit: result.permit };
}

/** Allowing and declining permits, resolving to the outcome and never throwing. */
export function useLadoSendPermitActions(t: TFunction) {
	const queryClient = useQueryClient();
	const approve = useMutation({
		mutationFn: (permit: LadoSendPermit) => approveLadoSendPermit(permit, { queryClient, t }),
		retry: false,
	});
	const decline = useMutation({
		mutationFn: async (permit: LadoSendPermit): Promise<LadoSendPermitOutcome> => {
			try {
				return { status: "done", permit: await declineLadoSendPermit(permit) };
			} catch (error) {
				return { status: "error", message: ladoErrorText(t, error) };
			} finally {
				void queryClient.invalidateQueries({ queryKey: ladoSendPermitsQueryRoot });
			}
		},
		retry: false,
	});
	return { approve, decline };
}
