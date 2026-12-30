// LADO fork (#282): a message send or refund the gate stopped, shown with
// what was going where, allowed or declined in place. Allowing lets the agent
// do exactly that once; declining tells it not to.
import type { TFunction } from "i18next";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import {
	type LadoSendPermit,
	type LadoSendPermitOutcome,
	type LadoSendPermitScope,
	type LadoSendPermitStatus,
	useLadoSendPermitActions,
	useLadoSendPermits,
} from "../../hooks/useLadoSendPermits";
import type { MessageKey } from "../../i18n/messages";
import { Button } from "../ui/button";

type Surface = "composer" | "inspector";

const surfaceClass: Record<Surface, string> = {
	composer:
		"animate-in fade-in-0 slide-in-from-bottom-1 duration-moderate mb-2 flex flex-col gap-3 rounded-(--radius-chat-composer) border border-border-strong bg-surface p-3 text-sm shadow-sm",
	inspector: "flex min-w-0 flex-col gap-2 rounded-(--radius-control) bg-settings-row px-2.5 py-2 text-sm",
};

const statusKeys: Partial<Record<LadoSendPermitStatus, MessageKey>> = {
	approved: "chat.ladoSendPermit.approved",
	used: "chat.ladoSendPermit.used",
	declined: "chat.ladoSendPermit.declined",
};

const statusTone: Partial<Record<LadoSendPermitStatus, string>> = {
	approved: "text-success",
	used: "text-muted-foreground",
	declined: "text-muted-foreground",
};

/** A used permit stays in view this long after it was asked for. */
export const LADO_SEND_USED_SHOWN_MS = 60 * 60 * 1000;

function permitTitle(t: TFunction, permit: LadoSendPermit): string {
	if (permit.items.length > 1) return t("chat.ladoSendPermit.titleMany", { count: permit.items.length });
	return t(permit.items[0]?.kind === "refund" ? "chat.ladoSendPermit.titleRefund" : "chat.ladoSendPermit.titleMessage");
}

export function LadoSendPermitCard({ permit, sessionName, surface = "composer" }: { permit: LadoSendPermit; sessionName?: string; surface?: Surface }) {
	const { t } = useTranslation();
	const { approve, decline } = useLadoSendPermitActions(t);
	const [failure, setFailure] = useState<string | null>(null);
	const busy = approve.isPending || decline.isPending;
	const settle = (outcome: LadoSendPermitOutcome) => setFailure(outcome.status === "error" ? outcome.message : null);
	const statusKey = statusKeys[permit.status];
	const title = permitTitle(t, permit);
	return (
		<div role="group" aria-label={title} data-lado-send-permit={permit.id} data-state={permit.status} className={surfaceClass[surface]}>
			<div className="flex flex-col gap-0.5">
				<p className="font-medium text-foreground">{title}</p>
				{statusKey ? (
					<p className={`text-xs leading-snug ${statusTone[permit.status]}`} data-testid="lado-send-permit-state">
						{t(statusKey)}
					</p>
				) : null}
			</div>
			{sessionName ? (
				// oxlint-disable-next-line shadcn/no-arbitrary-values -- label and value columns; no grid token
				<dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-xs">
					<dt className="text-muted-foreground">{t("chat.ladoSendPermit.session")}</dt>
					<dd className="break-words text-foreground">{sessionName}</dd>
				</dl>
			) : null}
			{permit.items.map((item, index) => (
				<div key={index} className="flex flex-col gap-1.5" data-lado-send-item={item.kind}>
					{/* oxlint-disable-next-line shadcn/no-arbitrary-values -- label and value columns; no grid token */}
					<dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-xs">
						<dt className="text-muted-foreground">{t("chat.ladoSendPermit.place")}</dt>
						<dd className="break-words text-foreground">
							<span className="break-all font-mono">{item.place}</span>
							{item.page ? <span className="block break-words text-muted-foreground">{item.page}</span> : null}
						</dd>
						<dt className="text-muted-foreground">{t("chat.ladoSendPermit.to")}</dt>
						<dd className="break-words text-foreground">
							<span className="break-all">{item.to}</span>
							{item.toKnown ? null : <span className="block text-muted-foreground">{t("chat.ladoSendPermit.toUnknown")}</span>}
						</dd>
						<dt className="text-muted-foreground">{t("chat.ladoSendPermit.content")}</dt>
						<dd>
							<p
								data-testid="lado-send-permit-content"
								className="max-h-48 overflow-y-auto whitespace-pre-wrap break-words rounded-sm border border-border bg-input/50 px-2 py-1.5 font-mono text-xs text-foreground"
							>
								{item.content}
							</p>
						</dd>
						{item.summary ? (
							<>
								<dt className="text-muted-foreground">{t("chat.ladoSendPermit.summary")}</dt>
								<dd className="whitespace-pre-wrap break-words text-muted-foreground">{item.summary}</dd>
							</>
						) : null}
					</dl>
				</div>
			))}
			{failure ? (
				<div role="alert" className="flex flex-col gap-0.5 text-xs leading-snug text-error">
					<p>{t("chat.ladoSendPermit.failed")}</p>
					<p className="whitespace-pre-wrap break-words">{failure}</p>
				</div>
			) : null}
			{permit.status === "pending" || permit.status === "declined" ? (
				<div className="flex items-center justify-end gap-2">
					{permit.status === "pending" ? (
						<Button type="button" variant="secondary" size="sm" disabled={busy} onClick={() => void decline.mutateAsync(permit).then(settle)}>
							{t("chat.ladoSendPermit.decline")}
						</Button>
					) : null}
					<Button type="button" variant="accent" size="sm" disabled={busy} onClick={() => void approve.mutateAsync(permit).then(settle)}>
						{t(permit.status === "pending" ? "chat.ladoSendPermit.approve" : "chat.ladoSendPermit.approveAgain")}
					</Button>
				</div>
			) : null}
		</div>
	);
}

/** Whether the dock shows a permit: every one not used yet, and a used one for an hour. */
export function ladoSendPermitShown(permit: LadoSendPermit, now: number): boolean {
	return permit.status !== "used" || now - Date.parse(permit.createdAt) < LADO_SEND_USED_SHOWN_MS;
}

/**
 * The send permits of one session above its composer, or of every session of
 * a project in the Ask tab, oldest first. Renders nothing when there are none.
 */
export function LadoSendPermitDock({
	scope,
	sessionName,
	surface = "composer",
	enabled = true,
}: {
	scope: LadoSendPermitScope;
	sessionName?: (sessionId: string) => string;
	surface?: Surface;
	enabled?: boolean;
}) {
	const query = useLadoSendPermits(scope, enabled);
	const now = query.dataUpdatedAt;
	const permits = (query.data ?? []).filter((permit) => ladoSendPermitShown(permit, now));
	if (permits.length === 0) return null;
	const cards = permits.map((permit) => (
		<LadoSendPermitCard key={permit.id} permit={permit} sessionName={sessionName?.(permit.sessionId)} surface={surface} />
	));
	return surface === "inspector" ? (
		<div className="flex flex-col gap-2" data-testid="lado-send-permits">
			{cards}
		</div>
	) : (
		<>{cards}</>
	);
}
