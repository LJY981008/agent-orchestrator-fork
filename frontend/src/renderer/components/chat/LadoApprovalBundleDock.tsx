// LADO fork: the approval card of an orchestrator's chat (#141). It shows the
// orchestrator's open approval bundle above the composer, where the developer
// keeps or leaves out each plan, moves it between stages, releases waits on
// purpose, and approves the rest with one desktop confirmation.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { ladoQueryRoot } from "../../lib/lado";
import {
	approveLadoBundle,
	dismissLadoBundle,
	ladoBundleDefaultChoice,
	ladoBundleItemWaits,
	ladoBundleReleasableWaits,
	ladoBundlesQueryKey,
	openLadoBundle,
	useLadoBundles,
	type LadoBundle,
	type LadoBundleChoice,
	type LadoBundleItem,
} from "../../lib/lado-bundles";
import { ladoErrorText } from "../../lib/lado-errors";
import { ChevronDown, ChevronUp } from "../app-icons";
import { ladoIssueLabel } from "../lado/lado-task-status";
import { Badge } from "../ui/badge";
import { Button } from "../ui/button";
import { Checkbox } from "../ui/checkbox";

const dockClass =
	"animate-in fade-in-0 slide-in-from-bottom-1 duration-moderate mb-2 flex flex-col gap-3 rounded-[var(--radius-chat-composer)] border border-border-strong bg-surface p-3 text-sm shadow-sm";

type Draft = { bundleId: string } & LadoBundleChoice;

export function LadoApprovalBundleDock({ sessionId }: { sessionId: string }) {
	const { t } = useTranslation();
	const queryClient = useQueryClient();
	const query = useLadoBundles(sessionId, true);
	const bundle = openLadoBundle(query.data);
	const [draft, setDraft] = useState<Draft | null>(null);
	const [approved, setApproved] = useState<{ bundleId: string; count: number } | null>(null);
	const stored: LadoBundleChoice = bundle && draft?.bundleId === bundle.id ? draft : bundle ? ladoBundleDefaultChoice(bundle) : { items: [], dropWaits: [] };
	const refresh = () => {
		void queryClient.invalidateQueries({ queryKey: ladoBundlesQueryKey(sessionId) });
		void queryClient.invalidateQueries({ queryKey: ladoQueryRoot });
	};
	const approve = useMutation({
		mutationFn: ({ id, sent }: { id: string; sent: LadoBundleChoice }) => approveLadoBundle(id, sent),
		onSuccess: (result, { id, sent }) => {
			if (!result) return; // The developer cancelled the confirmation.
			setApproved({ bundleId: id, count: sent.items.length });
			setDraft(null);
			refresh();
		},
	});
	const dismiss = useMutation({
		mutationFn: (id: string) => dismissLadoBundle(id),
		onSuccess: () => {
			setDraft(null);
			refresh();
		},
	});

	if (approved && (!bundle || bundle.id === approved.bundleId)) {
		return (
			<div role="group" aria-label={t("lado.bundle.dock")} data-lado-bundle={approved.bundleId} data-state="approved" className={dockClass}>
				<div className="flex flex-wrap items-center justify-between gap-3">
					<p className="min-w-0 text-foreground">{t("lado.bundle.approved", { count: approved.count })}</p>
					<Button type="button" variant="secondary" size="sm" onClick={() => setApproved(null)}>
						{t("lado.bundle.hide")}
					</Button>
				</div>
			</div>
		);
	}
	if (!bundle) return null;

	// An item the draft kept that a poll shows no longer current or approvable
	// (a newer revision, a separate approval) is left out: its checkbox is
	// disabled, so it could not be unchecked, and sending it would refuse the
	// whole bundle. Later stages keep waiting for it, as for any item left out.
	const usable = new Set(bundle.items.filter((item) => item.current && item.approvable).map((item) => item.revisionId));
	const choice: LadoBundleChoice = { ...stored, items: stored.items.filter((one) => usable.has(one.revisionId)) };
	const update = (next: LadoBundleChoice) => setDraft({ bundleId: bundle.id, ...next });
	const stageOf = (item: LadoBundleItem) => choice.items.find((one) => one.revisionId === item.revisionId)?.stage;
	const maxStage = Math.max(bundle.items.length, ...bundle.items.map((item) => item.stage));
	const toggle = (item: LadoBundleItem, on: boolean) =>
		update({
			...choice,
			items: on
				? [...choice.items, { revisionId: item.revisionId, stage: item.stage }]
				: choice.items.filter((one) => one.revisionId !== item.revisionId),
		});
	const move = (item: LadoBundleItem, stage: number) =>
		update({ ...choice, items: choice.items.map((one) => (one.revisionId === item.revisionId ? { ...one, stage } : one)) });
	const releasable = ladoBundleReleasableWaits(bundle, choice.items);
	const dropWaits = choice.dropWaits.filter((task) => releasable.includes(task));
	const waits = ladoBundleItemWaits(bundle, { items: choice.items, dropWaits });
	const release = (task: string, on: boolean) =>
		update({ ...choice, dropWaits: on ? [...dropWaits, task] : dropWaits.filter((one) => one !== task) });
	const label = taskLabel(bundle);
	const kept = new Set(choice.items.map((item) => item.revisionId));
	const leftOut = new Set(bundle.items.filter((item) => !kept.has(item.revisionId)).map((item) => item.taskId));
	const rows = [...bundle.items].sort((a, b) => (stageOf(a) ?? a.stage) - (stageOf(b) ?? b.stage) || a.position - b.position);
	const busy = approve.isPending || dismiss.isPending;
	const error = approve.error ?? dismiss.error ?? query.error;

	return (
		<div role="group" aria-label={t("lado.bundle.dock")} data-lado-bundle={bundle.id} data-state="proposed" className={dockClass}>
			<div className="flex flex-col gap-0.5">
				<p className="font-medium text-foreground">{t("lado.bundle.title")}</p>
				{bundle.supersededCount > 0 ? (
					<p className="text-xs leading-snug text-muted-foreground">{t("lado.bundle.supersedes", { count: bundle.supersededCount })}</p>
				) : null}
				{bundle.note ? <p className="whitespace-pre-wrap break-words text-xs leading-snug text-muted-foreground">{bundle.note}</p> : null}
			</div>
			<ul className="flex flex-col divide-y divide-border">
				{rows.map((item) => {
					const stage = stageOf(item);
					const included = stage !== undefined;
					const name = `${label(item.taskId)} ${item.title ?? ""}`.trim();
					const itemWaits = waits.get(item.revisionId) ?? [];
					return (
						<li key={item.revisionId} data-lado-bundle-item={item.revisionId} className="flex flex-col gap-1 py-2 first:pt-0 last:pb-0">
							<div className="flex min-w-0 items-center gap-2">
								<Checkbox
									checked={included}
									disabled={!usable.has(item.revisionId) || busy}
									aria-label={t("lado.bundle.include", { task: name })}
									onCheckedChange={(checked) => toggle(item, checked === true)}
								/>
								<span className="w-14 shrink-0 text-xs text-muted-foreground">{t("lado.bundle.stage", { stage: stage ?? item.stage })}</span>
								<span className={included ? "min-w-0 truncate text-foreground" : "min-w-0 truncate text-muted-foreground"}>{name}</span>
								{stage !== undefined ? (
									<span className="ml-auto flex shrink-0 items-center">
										<Button
											type="button"
											variant="quiet"
											size="icon-xs"
											aria-label={t("lado.bundle.stageEarlier")}
											disabled={busy || stage <= 1}
											onClick={() => move(item, stage - 1)}
										>
											<ChevronUp aria-hidden="true" />
										</Button>
										<Button
											type="button"
											variant="quiet"
											size="icon-xs"
											aria-label={t("lado.bundle.stageLater")}
											disabled={busy || stage >= maxStage}
											onClick={() => move(item, stage + 1)}
										>
											<ChevronDown aria-hidden="true" />
										</Button>
									</span>
								) : null}
							</div>
							<div className="flex flex-wrap items-center gap-x-2 gap-y-1 pl-6 text-xs text-muted-foreground">
								<span>{t("lado.bundle.revision", { revision: item.revisionNumber })}</span>
								{/* The desktop confirmation names a plan by its sha's first 8 characters (#177). */}
								{item.sha256 ? (
									<span data-lado-bundle-sha className="font-mono" title={item.sha256}>
										{t("lado.bundle.sha", { sha: item.sha256.slice(0, 12) })}
									</span>
								) : null}
								{item.risk ? <Badge variant={item.risk === "high" ? "warning" : "neutral"}>{t("lado.bundle.risk", { risk: item.risk })}</Badge> : null}
								{item.parts > 0 ? <span>{t("lado.bundle.parts", { count: item.parts })}</span> : null}
								{item.issueChanged ? <Badge variant="warning">{t("lado.bundle.issueChanged")}</Badge> : null}
								{!item.current ? <span>{t("lado.bundle.notCurrent")}</span> : item.approvable ? null : <span>{t("lado.bundle.notApprovable")}</span>}
								{included ? (
									<span data-lado-bundle-waits>
										{itemWaits.length > 0 ? t("lado.bundle.waitsFor", { tasks: itemWaits.map(label).join(", ") }) : t("lado.bundle.waitsNone")}
									</span>
								) : null}
							</div>
						</li>
					);
				})}
			</ul>
			{releasable.length > 0 ? (
				<div className="flex flex-col gap-1">
					<p className="text-xs text-muted-foreground">{t("lado.bundle.waitsTitle")}</p>
					<ul className="flex flex-col divide-y divide-border">
						{releasable.map((task) => {
							const released = dropWaits.includes(task);
							return (
								<li key={task} data-lado-bundle-wait={task} className="flex items-center justify-between gap-2 py-1">
									<span className={released ? "min-w-0 truncate text-xs text-muted-foreground line-through" : "min-w-0 truncate text-xs text-foreground"}>
										{label(task)}
										{leftOut.has(task) ? ` · ${t("lado.bundle.leftOut")}` : ""}
										{released ? ` · ${t("lado.bundle.released")}` : ""}
									</span>
									<Button type="button" variant="quiet" size="xs" disabled={busy} onClick={() => release(task, !released)}>
										{t(released ? "lado.bundle.keep" : "lado.bundle.release")}
									</Button>
								</li>
							);
						})}
					</ul>
				</div>
			) : null}
			{error ? (
				<p role="alert" className="text-xs leading-snug text-destructive">
					{ladoErrorText(t, error)}
				</p>
			) : null}
			<div className="flex items-center justify-end gap-2">
				<Button type="button" variant="secondary" size="sm" disabled={busy} onClick={() => dismiss.mutate(bundle.id)}>
					{t("lado.bundle.dismiss")}
				</Button>
				<Button
					type="button"
					variant="accent"
					size="sm"
					disabled={busy || choice.items.length === 0}
					onClick={() => approve.mutate({ id: bundle.id, sent: { items: choice.items, dropWaits } })}
				>
					{t("lado.bundle.approve", { count: choice.items.length })}
				</Button>
			</div>
		</div>
	);
}

// A task the card names: its issue number, or its id without one.
function taskLabel(bundle: LadoBundle): (taskId: string) => string {
	const issues = new Map<string, string>();
	for (const task of [...bundle.after, ...bundle.items]) if (task.issue) issues.set(task.taskId, ladoIssueLabel(task.issue));
	return (taskId) => issues.get(taskId) ?? taskId;
}
