// LADO fork: the inspector's Ask tab (issue #129,
// docs/LJY-PRD/adr/0019-ask-list.md): a local LADO project's open worker
// questions, answered in place. From the top: the questions of workers that
// ended (always open, since upstream's list folds ended workers under Done),
// the questions of done reports waiting for an answer that goes to the
// orchestrator (#191), upstream's Workers list fed with the project's LADO workers, each asking
// worker under Needs you with its questions under its row, and the closed
// questions, folded. Above them, the sends and refunds any session of the
// project was stopped from (#282), so a terminal session, a worker or an
// automation can be let through from here.
import { InspectorSection } from "@aoagents/product-ui";
import type { TFunction } from "i18next";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { useWorkspaceQuery } from "../../hooks/useWorkspaceQuery";
import { formatTimeCompact } from "../../lib/format-time";
import {
	type LadoAsk,
	type LadoAskClosed,
	type LadoAskList,
	ladoAskNonBlocking,
	toLadoWorkerChildren,
	useLadoAsks,
	useResolveLadoAsk,
} from "../../lib/lado-asks";
import { ladoErrorText } from "../../lib/lado-errors";
import type { WorkspaceSession } from "../../types/workspace";
import { LadoSendPermitDock } from "../chat/LadoSendPermitCard";
import { OrchestratorChildrenSection, type OrchestratorChildrenSource } from "../OrchestratorChildrenSection";
import { Button } from "../ui/button";
import { LadoAskItems, LadoAskMeta, LadoAskQuestion } from "./LadoAskItems";
import { LadoAskNonBlocking } from "./LadoAskNonBlocking";

/** The Ask tab's body for a session of a local LADO project. `active` while the tab is on screen; the list is read again only then. */
export function LadoAskPanel({ session, active = true }: { session: WorkspaceSession; active?: boolean }) {
	const projectId = session.workspaceId;
	const asks = useLadoAsks(projectId, active);
	const workspace = useWorkspaceQuery({ includeCloud: false });
	const sessions = useMemo(
		() => workspace.data?.find((project) => project.id === projectId && !project.hostId)?.sessions ?? [],
		[projectId, workspace.data],
	);
	const list = asks.data;
	const children = useMemo(() => toLadoWorkerChildren(list, sessions), [list, sessions]);
	const openBySession = useMemo(() => {
		const map = new Map<string, LadoAsk[]>();
		for (const ask of list?.open ?? []) map.set(ask.sessionId, [...(map.get(ask.sessionId) ?? []), ask]);
		return map;
	}, [list]);
	const source: OrchestratorChildrenSource = {
		query: { data: list ? children : undefined, isLoading: asks.isLoading, isError: asks.isError },
		rowDetail: (child) => {
			const open = openBySession.get(child.id);
			return open ? <LadoAskItems asks={open} harness={child.provider} projectId={projectId} workerName={child.title} /> : null;
		},
	};
	const workerName = (sessionId: string) => children.find((child) => child.id === sessionId)?.title ?? sessionId;
	const sessionName = (sessionId: string) => children.find((child) => child.id === sessionId)?.title || sessions.find((item) => item.id === sessionId)?.title || sessionId;
	const nonBlocking = ladoAskNonBlocking(list);
	return (
		<div className="flex flex-col gap-3" data-testid="lado-ask-panel">
			<LadoSendPermitDock enabled={active} scope={{ projectId }} sessionName={sessionName} surface="inspector" />
			{list && list.gone.length > 0 ? <LadoAskGone asks={list.gone} projectId={projectId} workerName={workerName} /> : null}
			{nonBlocking.length > 0 ? <LadoAskNonBlocking asks={nonBlocking} projectId={projectId} workerName={workerName} /> : null}
			<OrchestratorChildrenSection session={session} source={source} />
			{list && list.resolved.length > 0 ? <LadoAskResolved closed={list.resolved} workerName={workerName} /> : null}
		</div>
	);
}

/** The open questions of workers that ended: no answer reaches them, so they only move to resolved. */
export function LadoAskGone({ asks, projectId, workerName }: { asks: LadoAskList["gone"]; projectId: string; workerName: (sessionId: string) => string }) {
	const { t } = useTranslation();
	return (
		<InspectorSection meta={<span className="tabular-nums">{asks.length}</span>} surface={false} title={t("lado.ask.goneTitle")}>
			<ul className="flex flex-col gap-2" data-testid="lado-ask-gone">
				{asks.map((ask) => (
					<LadoAskGoneItem ask={ask} key={`${ask.sessionId}/${ask.key}`} name={workerName(ask.sessionId)} projectId={projectId} />
				))}
			</ul>
		</InspectorSection>
	);
}

function LadoAskGoneItem({ ask, name, projectId }: { ask: LadoAsk; name: string; projectId: string }) {
	const { t } = useTranslation();
	const resolve = useResolveLadoAsk(projectId);
	return (
		<li className="flex min-w-0 flex-col gap-1.5 rounded-(--radius-control) bg-settings-row px-2.5 py-2" data-lado-ask-gone="">
			<LadoAskMeta ask={ask} name={name} />
			<LadoAskQuestion kind={ask.kind} text={ask.question} />
			<p className="text-xs text-settings-muted">{t("lado.ask.goneNote")}</p>
			<div>
				<Button
					disabled={resolve.isPending}
					onClick={() => resolve.mutate({ projectId, sessionId: ask.sessionId, key: ask.key })}
					size="xs"
					variant="secondary"
				>
					{t("lado.ask.resolve")}
				</Button>
			</div>
			{resolve.error ? (
				<p className="text-xs text-destructive" role="alert">
					{ladoErrorText(t, resolve.error)}
				</p>
			) : null}
		</li>
	);
}

/** How a question closed, in the developer's words. */
function closedHowText(t: TFunction, closed: LadoAskClosed): string {
	if (closed.by === "relay") return t("lado.ask.closedRelay");
	if (closed.by === "chat_message") return t("lado.ask.closedChatMessage");
	if (closed.outcome === "resolved") return t("lado.ask.closedResolved");
	// A question of a done report takes its answer to the orchestrator (#191).
	return closed.kind === "report_question" ? t("lado.ask.closedAnsweredOrchestrator") : t("lado.ask.closedAnswered");
}

/** The questions closed recently, newest first; folded. */
export function LadoAskResolved({ closed, workerName }: { closed: readonly LadoAskClosed[]; workerName: (sessionId: string) => string }) {
	const { t } = useTranslation();
	return (
		<InspectorSection defaultOpen={false} meta={<span className="tabular-nums">{closed.length}</span>} surface={false} title={t("lado.ask.resolvedTitle")}>
			<ul className="flex flex-col gap-2" data-testid="lado-ask-resolved">
				{closed.map((item) => (
					<li className="flex min-w-0 flex-col gap-1 rounded-(--radius-control) bg-settings-row px-2.5 py-2" data-lado-ask-closed={item.by ?? item.outcome ?? ""} key={`${item.sessionId}/${item.key}/${item.at}`}>
						<p className="truncate text-xs text-settings-muted" title={new Date(item.at).toLocaleString()}>
							{[workerName(item.sessionId), item.issue > 0 ? t("lado.ask.issue", { number: item.issue }) : undefined, closedHowText(t, item), formatTimeCompact(item.at)]
								.filter(Boolean)
								.join(" · ")}
						</p>
						{item.kind === "needs_input" || item.kind === "chat_approval" || item.kind === "chat_input" ? (
							<LadoAskQuestion kind={item.kind} text={item.question} />
						) : (
							<p className="line-clamp-3 select-text whitespace-pre-wrap break-words text-sm text-foreground">{item.question}</p>
						)}
						{item.answer ? (
							<p className="select-text whitespace-pre-wrap break-words text-xs text-settings-muted">
								<span className="font-medium">{t("lado.ask.answer")}</span> {item.answer}
							</p>
						) : null}
					</li>
				))}
			</ul>
		</InspectorSection>
	);
}
