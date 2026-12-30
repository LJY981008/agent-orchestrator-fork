// LADO fork: the My turn page (issue #280): every LADO project's decisions that
// wait for the developer in one divided list, each handled in place with the
// approval, answer and database components the board and the inspector use.
import type { TFunction } from "i18next";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useLadoExecution, useLadoRepositories } from "../../hooks/useLado";
import { useLadoMyTurn, useLadoMyTurnHandled } from "../../hooks/useLadoMyTurn";
import { formatTimeCompact } from "../../lib/format-time";
import { ladoErrorText } from "../../lib/lado-errors";
import type { LadoMyTurnItem } from "../../lib/lado-my-turn";
import { ladoTurnLine, ladoTurnUnblockText } from "../../lib/lado-turn";
import { cn } from "../../lib/utils";
import { LadoApprovalBundleDock } from "../chat/LadoApprovalBundleDock";
import { DashboardSubhead } from "../DashboardSubhead";
import { Button } from "../ui/button";
import { Pressable } from "../ui/pressable";
import { LadoAskItems } from "./LadoAskItems";
import { LadoAskNonBlocking } from "./LadoAskNonBlocking";
import { ladoTaskToneDotClass } from "./lado-task-status";
import type { LadoTaskTab } from "./LadoTaskDialog";
import { LadoTaskDialog } from "./LadoTaskDialog";
import { LadoVerificationSection } from "./LadoVerificationSection";

type Selection = { id: string; index: number };
type OpenTask = { projectId: string; taskId: string; tab: LadoTaskTab; itemId: string };

/** The selected item: the one picked, or the one now at its place once it left the list. */
function selectedItem(items: readonly LadoMyTurnItem[], selection: Selection | null): LadoMyTurnItem | undefined {
	if (items.length === 0) return undefined;
	if (!selection) return items[0];
	return items.find((item) => item.id === selection.id) ?? items[Math.min(selection.index, items.length - 1)];
}

function itemName(item: LadoMyTurnItem): string {
	return item.title || item.sessionId || item.projectName;
}

/** The turn as one line: whose turn, why, and what moves it on. */
export function ladoMyTurnLine(t: TFunction, item: Pick<LadoMyTurnItem, "turn">): string {
	return ladoTurnLine(t, item.turn);
}

export function LadoMyTurnPage() {
	const { t } = useTranslation();
	const query = useLadoMyTurn();
	const items = query.data?.items ?? [];
	const failed = query.data?.failedProjects ?? [];
	useLadoMyTurnHandled(items);
	const [selection, setSelection] = useState<Selection | null>(null);
	const [openTask, setOpenTask] = useState<OpenTask | null>(null);
	const selected = selectedItem(items, selection);
	const select = (item: LadoMyTurnItem) => setSelection({ id: item.id, index: items.indexOf(item) });
	const closeTask = () => {
		const index = openTask ? items.findIndex((item) => item.id === openTask.itemId) : -1;
		setOpenTask(null);
		if (index < 0) return;
		const next = items[index + 1] ?? items[index];
		setSelection({ id: next.id, index: index + 1 < items.length ? index + 1 : index });
	};
	const open = (item: LadoMyTurnItem, tab: LadoTaskTab) => {
		if (item.taskId) setOpenTask({ projectId: item.projectId, taskId: item.taskId, tab, itemId: item.id });
	};
	return (
		<div className="flex h-full min-h-0 flex-col" data-testid="lado-my-turn">
			<DashboardSubhead count={query.data ? items.length : undefined} subtitle={t("lado.myTurn.list")} title={t("lado.myTurn.title")} />
			<div className="flex min-h-0 flex-1 flex-col gap-3 p-4.5">
				{failed.length > 0 ? (
					<ul className="flex flex-col gap-1" data-testid="lado-my-turn-failed">
						{failed.map((project) => (
							<li className="text-xs text-destructive" key={project.projectId} role="alert">
								{`${project.projectName} · ${t("lado.myTurn.unreadable")}`}
							</li>
						))}
					</ul>
				) : null}
				{query.isError ? (
					<p className="text-xs text-destructive" role="alert">{ladoErrorText(t, query.error)}</p>
				) : query.isPending ? (
					<p className="text-control text-muted-foreground" role="status">{t("common.loading")}</p>
				) : items.length === 0 ? (
					<p className="text-control text-muted-foreground" data-testid="lado-my-turn-empty">{t("lado.myTurn.empty")}</p>
				) : (
					<div className="flex min-h-0 flex-1 gap-4">
						<ul aria-label={t("lado.myTurn.list")} className="max-h-full w-80 shrink-0 self-start divide-y divide-border overflow-y-auto rounded-md bg-settings-row">
							{items.map((item) => (
								<MyTurnRow item={item} key={item.id} onSelect={() => select(item)} selected={item.id === selected?.id} />
							))}
						</ul>
						<div className="min-h-0 min-w-0 flex-1 overflow-y-auto">
							{selected ? <MyTurnDetail item={selected} key={selected.id} onOpenTask={open} /> : <p className="text-control text-muted-foreground">{t("lado.myTurn.select")}</p>}
						</div>
					</div>
				)}
			</div>
			{openTask ? <MyTurnTaskDialog onClose={closeTask} task={openTask} /> : null}
		</div>
	);
}

function MyTurnRow({ item, selected, onSelect }: { item: LadoMyTurnItem; selected: boolean; onSelect: () => void }) {
	const { t } = useTranslation();
	return (
		<li data-lado-my-turn-item={item.id} data-lado-my-turn-kind={item.kind}>
			<Pressable
				aria-current={selected ? "true" : undefined}
				className={cn("group flex w-full min-w-0 flex-col gap-0.5 px-3 py-2", selected ? "bg-interactive-hover" : "hover:bg-interactive-hover")}
				onClick={onSelect}
			>
				<span className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
					<span className="min-w-0 truncate">{[item.projectName, item.issue > 0 ? t("lado.ask.issue", { number: item.issue }) : ""].filter(Boolean).join(" · ")}</span>
					<span className="ml-auto shrink-0 tabular-nums" title={item.waitingSince ? new Date(item.waitingSince).toLocaleString() : undefined}>
						{formatTimeCompact(item.waitingSince)}
					</span>
				</span>
				<span className="truncate text-sm text-foreground">{itemName(item)}</span>
				<span className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
					<span aria-hidden className={cn("size-1.5 shrink-0 rounded-full", ladoTaskToneDotClass[item.blocking ? "attention" : "muted"])} />
					<span className="truncate">{[t(`lado.myTurn.kind.${item.kind}`), ladoTurnUnblockText(t, item.turn.unblock)].join(" · ")}</span>
				</span>
			</Pressable>
		</li>
	);
}

function MyTurnDetail({ item, onOpenTask }: { item: LadoMyTurnItem; onOpenTask: (item: LadoMyTurnItem, tab: LadoTaskTab) => void }) {
	const { t } = useTranslation();
	return (
		<section aria-label={itemName(item)} className="flex min-w-0 flex-col gap-3" data-testid="lado-my-turn-detail">
			<div className="flex min-w-0 flex-col gap-1">
				<p className="truncate text-xs text-muted-foreground">
					{[item.projectName, item.issue > 0 ? t("lado.ask.issue", { number: item.issue }) : "", t(`lado.myTurn.kind.${item.kind}`)].filter(Boolean).join(" · ")}
				</p>
				<h2 className="text-subtitle font-medium text-foreground">{itemName(item)}</h2>
				<p title={t("lado.turn.label")} className="text-xs text-muted-foreground" data-testid="lado-my-turn-turn">
					{ladoMyTurnLine(t, item)}
				</p>
			</div>
			<MyTurnAction item={item} onOpenTask={onOpenTask} />
		</section>
	);
}

function MyTurnAction({ item, onOpenTask }: { item: LadoMyTurnItem; onOpenTask: (item: LadoMyTurnItem, tab: LadoTaskTab) => void }) {
	const { t } = useTranslation();
	switch (item.kind) {
		case "plan_approval":
			return item.taskId ? (
				<div>
					<Button onClick={() => onOpenTask(item, "plan")} size="sm" variant="primary">
						{t("lado.myTurn.openPlan")}
					</Button>
				</div>
			) : null;
		case "plan_bundle":
			return item.orchestratorSessionId ? <LadoApprovalBundleDock sessionId={item.orchestratorSessionId} /> : <MyTurnNoRun />;
		case "integration_approval":
		case "merge":
		case "db_change":
			return item.sessionId ? <MyTurnRun projectId={item.projectId} sessionId={item.sessionId} /> : <MyTurnNoRun />;
		case "ask":
			if (!item.ask) return null;
			return item.blocking ? (
				<LadoAskItems asks={[item.ask]} projectId={item.projectId} workerName={itemName(item)} />
			) : (
				<LadoAskNonBlocking asks={[item.ask]} projectId={item.projectId} workerName={() => itemName(item)} />
			);
		case "attention":
			return (
				<div className="flex flex-col gap-3">
					{item.taskId ? (
						<div>
							{item.turn.unblock === "check_completion" ? (
								<Button onClick={() => onOpenTask(item, "completion")} size="sm" variant="primary">
									{t("lado.myTurn.openCompletion")}
								</Button>
							) : (
								<Button onClick={() => onOpenTask(item, "plan")} size="sm" variant="secondary">
									{t("lado.ask.openTask")}
								</Button>
							)}
						</div>
					) : null}
					{item.sessionId ? <MyTurnRun projectId={item.projectId} sessionId={item.sessionId} /> : null}
				</div>
			);
	}
}

function MyTurnNoRun() {
	const { t } = useTranslation();
	return <p className="text-xs text-muted-foreground">{t("lado.myTurn.noRun")}</p>;
}

function MyTurnRun({ projectId, sessionId }: { projectId: string; sessionId: string }) {
	const { t } = useTranslation();
	const execution = useLadoExecution(sessionId);
	if (execution.isPending) return <p className="text-control text-muted-foreground" role="status">{t("common.loading")}</p>;
	if (execution.isError) return <p className="text-xs text-destructive" role="alert">{ladoErrorText(t, execution.error)}</p>;
	if (!execution.data) return <MyTurnNoRun />;
	return <LadoVerificationSection execution={execution.data} projectId={projectId} />;
}

function MyTurnTaskDialog({ task, onClose }: { task: OpenTask; onClose: () => void }) {
	const repositories = useLadoRepositories(task.projectId);
	return (
		<LadoTaskDialog
			initialTab={task.tab}
			onOpenChange={(open) => {
				if (!open) onClose();
			}}
			projectId={task.projectId}
			repositories={repositories.data ?? []}
			taskId={task.taskId}
		/>
	);
}
