// LADO fork (#253): a Slack message an orchestrator drafted, shown whole in
// the chat that drafted it. Nothing reaches Slack until the developer approves
// here and again in the desktop confirmation; the daemon then sends exactly
// what this card showed, once. The card approves or declines only: to change
// the words, the developer asks the orchestrator for a new draft.
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { TriangleAlert } from "@/components/app-icons";
import {
	ladoSlackDraftOpen,
	slackChannelText,
	useLadoSlackDraftActions,
	useLadoSlackDrafts,
	type LadoConnectorOutcome,
	type LadoSlackDraft,
	type LadoSlackDraftState,
} from "../../hooks/useLadoConnectors";
import type { MessageKey } from "../../i18n/messages";
import { Button } from "../ui/button";

const dockClass =
	"animate-in fade-in-0 slide-in-from-bottom-1 duration-moderate mb-2 flex flex-col gap-3 rounded-(--radius-chat-composer) border border-border-strong bg-surface p-3 text-sm shadow-sm";

const stateKeys: Record<LadoSlackDraftState, MessageKey> = {
	pending: "chat.ladoSlack.state.pending",
	sending: "chat.ladoSlack.state.sending",
	sent: "chat.ladoSlack.state.sent",
	failed: "chat.ladoSlack.state.failed",
	unknown: "chat.ladoSlack.state.unknown",
	declined: "chat.ladoSlack.state.declined",
	expired: "chat.ladoSlack.state.expired",
};

const stateTone: Record<LadoSlackDraftState, string> = {
	pending: "text-muted-foreground",
	sending: "text-muted-foreground",
	sent: "text-success",
	failed: "text-error",
	unknown: "text-warning",
	declined: "text-muted-foreground",
	expired: "text-muted-foreground",
};

/** A finished message stays this long unless closed; the daemon keeps it a day. */
export const LADO_SLACK_FINISHED_SHOWN_MS = 60 * 60 * 1000;
// Closed for the rest of this app run, across chat switches.
const closedDrafts = new Set<string>();

function named(name: string | undefined, id: string): string {
	return name && name !== id ? `${name} (${id})` : id;
}

export function LadoSlackDraftCard({ draft, onClose }: { draft: LadoSlackDraft; onClose?: () => void }) {
	const { t, i18n } = useTranslation();
	const { approve, decline } = useLadoSlackDraftActions(draft.sessionId, t);
	const [notice, setNotice] = useState<{ tone: "error" | "muted"; text: string } | null>(null);
	const pending = draft.state === "pending";
	const busy = approve.isPending || decline.isPending;
	const settle = (outcome: LadoConnectorOutcome<LadoSlackDraft>) => {
		if (outcome.status === "done") setNotice(null);
		else if (outcome.status === "cancelled") setNotice({ tone: "muted", text: t("chat.ladoSlack.cancelled") });
		else setNotice({ tone: "error", text: outcome.message });
	};
	const expires = new Date(draft.expiresAt);
	const rows: Array<{ label: MessageKey; value: string; mono?: boolean }> = [
		{ label: "chat.ladoSlack.workspace", value: named(draft.identity.teamName, draft.identity.teamId) },
		{ label: "chat.ladoSlack.user", value: named(draft.identity.userName, draft.identity.userId) },
		{ label: "chat.ladoSlack.channel", value: slackChannelText(draft.channel) },
		{ label: "chat.ladoSlack.thread", value: draft.thread ?? t("chat.ladoSlack.newMessage"), mono: Boolean(draft.thread) },
	];
	return (
		<div role="group" aria-label={t("chat.ladoSlack.dock")} data-lado-slack-draft={draft.id} data-state={draft.state} className={dockClass}>
			<div className="flex flex-col gap-0.5">
				{/* Only a waiting message is titled as one; the state line says the rest. */}
				<p className="font-medium text-foreground">{t(pending ? "chat.ladoSlack.title" : "chat.ladoSlack.dock")}</p>
				<p className={`flex items-start gap-1.5 text-xs leading-snug ${stateTone[draft.state]}`} data-testid="lado-slack-draft-state">
					{draft.state === "unknown" ? <TriangleAlert className="mt-px size-icon-xs shrink-0" aria-hidden /> : null}
					<span>{t(stateKeys[draft.state])}</span>
				</p>
				{draft.state === "failed" && draft.detail ? <p className="whitespace-pre-wrap break-words text-xs leading-snug text-error">{draft.detail}</p> : null}
			</div>
			{/* oxlint-disable-next-line shadcn/no-arbitrary-values -- label and value columns; no grid token */}
			<dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-xs">
				{rows.map((row) => (
					<div key={row.label} className="contents">
						<dt className="text-muted-foreground">{t(row.label)}</dt>
						<dd className={row.mono ? "break-all font-mono text-foreground" : "break-words text-foreground"}>{row.value}</dd>
					</div>
				))}
			</dl>
			<p
				data-testid="lado-slack-draft-text"
				className="max-h-64 overflow-y-auto whitespace-pre-wrap break-words rounded-sm border border-border bg-input/50 px-2 py-1.5 text-sm text-foreground"
			>
				{draft.text}
			</p>
			{pending ? (
				<p className="text-xs leading-snug text-muted-foreground">
					{t("chat.ladoSlack.expires", { time: expires.toLocaleTimeString(i18n.language, { hour: "2-digit", minute: "2-digit" }) })}
				</p>
			) : null}
			{notice ? (
				<p role={notice.tone === "error" ? "alert" : "status"} className={`text-xs leading-snug ${notice.tone === "error" ? "text-error" : "text-muted-foreground"}`}>
					{notice.text}
				</p>
			) : null}
			<div className="flex items-center justify-end gap-2">
				{pending ? (
					<>
						<Button type="button" variant="secondary" size="sm" disabled={busy} onClick={() => void decline.mutateAsync(draft).then(settle)}>
							{t("chat.ladoSlack.decline")}
						</Button>
						<Button type="button" variant="accent" size="sm" disabled={busy} onClick={() => void approve.mutateAsync(draft).then(settle)}>
							{t("chat.ladoSlack.approve")}
						</Button>
					</>
				) : !ladoSlackDraftOpen(draft.state) && onClose ? (
					<Button type="button" variant="secondary" size="sm" onClick={onClose}>
						{t("chat.ladoSlack.close")}
					</Button>
				) : null}
			</div>
		</div>
	);
}

/**
 * The Slack messages of one local session, oldest first: every one still
 * waiting or sending, and a finished one until it is closed or an hour old.
 * Mounted only for a session that gets a Slack connector.
 */
export function LadoSlackDraftDock({ sessionId }: { sessionId: string }) {
	const query = useLadoSlackDrafts(sessionId, true);
	// State, not the module set alone, so the compiled render sees a close; the
	// time of the last answer (every few seconds) ages finished messages out.
	const [closed, setClosed] = useState<ReadonlySet<string>>(() => new Set(closedDrafts));
	const now = query.dataUpdatedAt;
	const drafts = (query.data ?? []).filter((draft) =>
		ladoSlackDraftOpen(draft.state) ||
		(!closed.has(draft.id) && now - Date.parse(draft.finishedAt ?? draft.createdAt) < LADO_SLACK_FINISHED_SHOWN_MS));
	if (drafts.length === 0) return null;
	return (
		<>
			{drafts.map((draft) => (
				<LadoSlackDraftCard
					key={draft.id}
					draft={draft}
					onClose={() => {
						closedDrafts.add(draft.id);
						setClosed(new Set(closedDrafts));
					}}
				/>
			))}
		</>
	);
}
