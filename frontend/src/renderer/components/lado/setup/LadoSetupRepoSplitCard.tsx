// LADO fork: a project's repository harness split as it goes (#119,
// docs/LJY-PRD/HARNESS.md §9): waiting for its cleanup pull request, its
// cleanup task failed (the task is approved again or cancelled from the
// board) or never made (discard it), active, being put back, put back, or
// abandoned and why. The card links the cleanup and revert issues, warns
// about moved paths the main checkout still has, about a moved instructions
// block that is no longer in the project's instructions, and about servers
// LADO could not make project connectors of, with their original
// definitions. The moved content shows in a dialog, which also puts an
// active split back through the desktop app's confirmation.
import { useState } from "react";
import { useTranslation } from "react-i18next";
import {
	useDiscardLadoSetupRepoSplit,
	useLadoSetupRepoSplit,
	useLadoSetupRepoSplitRevertPreview,
	useRevertLadoSetupRepoSplit,
} from "../../../hooks/useLadoSetup";
import { useRestoreFocusOnClose } from "../../../hooks/useRestoreFocusOnClose";
import { ladoErrorText, ladoSetupKindLabel } from "../../../lib/lado-errors";
import type { LadoSetupRepoSplit, LadoSetupRepoSplitViewEntry } from "../../../lib/lado-setup";
import { cn } from "../../../lib/utils";
import { ProductExternalLink } from "../../ProductExternalLink";
import { Button } from "../../ui/button";
import { CloseButton } from "../../ui/close-button";
import {
	Dialog,
	DialogClose,
	DialogContent,
	DialogTitle,
	settingsDialogBodyClass,
	settingsDialogContentClass,
	settingsDialogFooterClass,
	settingsDialogHeaderClass,
} from "../../ui/dialog";
import {
	ladoRepoSplitAbandonText,
	ladoRepoSplitDestination,
	ladoRepoSplitInstructionTargetKeys,
	ladoRepoSplitPlace,
	ladoRepoSplitReasonText,
	ladoRepoSplitStatus,
	ladoRepoSplitStatusKeys,
	type LadoRepoSplitStatus,
} from "./lado-setup-repo-split-view";

const statusTone: Record<LadoRepoSplitStatus, string> = {
	waiting: "bg-[var(--color-status-in-review)]",
	taskFailed: "bg-[var(--color-status-needs-you)]",
	noTask: "bg-[var(--color-status-needs-you)]",
	active: "bg-[var(--color-status-ready)]",
	reverting: "bg-[var(--color-status-in-review)]",
	revertFailed: "bg-[var(--color-status-needs-you)]",
	reverted: "bg-[var(--color-status-idle)]",
	abandoned: "bg-[var(--color-status-idle)]",
};

const statusNoteKeys = {
	waiting: "lado.setup.repoSplit.note.waiting",
	taskFailed: "lado.setup.repoSplit.note.taskFailed",
	noTask: "lado.setup.repoSplit.note.noTask",
	reverting: "lado.setup.repoSplit.note.reverting",
	revertFailed: "lado.setup.repoSplit.note.revertFailed",
} as const;

type Viewing = { key: number; open: boolean; revert: boolean };

/** One split of the project, as a block of the repository section's card. */
export function LadoSetupRepoSplitCard({ split }: { split: LadoSetupRepoSplit }) {
	const { t } = useTranslation();
	const discard = useDiscardLadoSetupRepoSplit();
	const [viewing, setViewing] = useState<Viewing>({ key: 0, open: false, revert: false });
	const status = ladoRepoSplitStatus(split);
	const note = status in statusNoteKeys ? statusNoteKeys[status as keyof typeof statusNoteKeys] : null;
	const skipped = split.entries.filter((entry) => entry.entryState === "skipped");
	const show = (revert: boolean) => setViewing((current) => ({ key: current.key + 1, open: true, revert }));

	return (
		<div className="settings-content-row flex min-w-0 flex-col gap-1.5" data-testid="lado-setup-repo-split-card" data-state={split.state} data-status={status}>
			<div className="flex min-w-0 items-center gap-2">
				<span className={cn("size-1.5 shrink-0 rounded-full", statusTone[status])} aria-hidden="true" />
				<span className="min-w-0 flex-1 truncate text-sm text-settings-label" data-testid="lado-setup-repo-split-status">
					{status === "abandoned"
						? t("lado.setup.repoSplit.state.abandonedBecause", { reason: ladoRepoSplitAbandonText(t, split.abandonReason) })
						: t(ladoRepoSplitStatusKeys[status])}
				</span>
				<span className="shrink-0 text-xs tabular-nums text-settings-muted">
					{t("lado.setup.repoSplit.entries", { count: split.entries.length })}
				</span>
			</div>
			{note ? <p className="text-caption leading-4 text-settings-muted">{t(note)}</p> : null}
			{split.issueUrl || split.revertIssueUrl ? (
				<p className="flex flex-wrap gap-x-3 gap-y-1 text-caption leading-4">
					{split.issueUrl ? (
						<ProductExternalLink href={split.issueUrl} className="text-settings-muted underline-offset-2 hover:text-settings-label hover:underline">
							{t("lado.setup.repoSplit.cleanupIssue")}
						</ProductExternalLink>
					) : null}
					{split.revertIssueUrl ? (
						<ProductExternalLink href={split.revertIssueUrl} className="text-settings-muted underline-offset-2 hover:text-settings-label hover:underline">
							{t("lado.setup.repoSplit.revertIssue")}
						</ProductExternalLink>
					) : null}
				</p>
			) : null}
			{split.stillInRepo.length > 0 ? (
				<div className="text-caption leading-4 text-[var(--color-status-in-review)]" data-testid="lado-setup-repo-split-still">
					<p>{t("lado.setup.repoSplit.stillInRepo")}</p>
					<ul className="font-mono">
						{split.stillInRepo.map((path) => (
							<li key={path} className="break-all">
								{path}
							</li>
						))}
					</ul>
				</div>
			) : null}
			{split.instructionsMissing ? (
				<p className="text-caption leading-4 text-[var(--color-status-in-review)]" data-testid="lado-setup-repo-split-instructions-missing">
					{t("lado.setup.repoSplit.instructionsMissing")}
				</p>
			) : null}
			{skipped.length > 0 ? (
				<div className="flex flex-col gap-1" data-testid="lado-setup-repo-split-skipped">
					<p className="text-caption leading-4 text-[var(--color-status-in-review)]">{t("lado.setup.repoSplit.skipped")}</p>
					{skipped.map((entry) => (
						<div key={entry.position} className="flex min-w-0 flex-col gap-0.5" data-testid="lado-setup-repo-split-skipped-entry">
							<p className="text-caption leading-4 text-settings-label">
								{t("lado.setup.repoSplit.skippedEntry", { name: entry.name, key: entry.connectorKey, reason: ladoRepoSplitReasonText(t, entry.skipReason) })}
							</p>
							{entry.content ? <Content text={entry.content} /> : null}
						</div>
					))}
				</div>
			) : null}
			{split.error ? (
				<p className="text-caption leading-4 text-error" role="alert">
					{t("lado.setup.repoSplit.lastError", { error: split.error })}
				</p>
			) : null}
			{discard.error ? (
				<p className="text-caption leading-4 text-error" role="alert">
					{ladoErrorText(t, discard.error)}
				</p>
			) : null}
			<div className="flex flex-wrap justify-end gap-1">
				{status === "noTask" ? (
					<Button type="button" variant="destructive-ghost" size="sm" disabled={discard.isPending} onClick={() => discard.mutate(split.id)}>
						<span className="text-control">{t("lado.setup.repoSplit.discard")}</span>
					</Button>
				) : null}
				{split.entries.length > 0 ? (
					<Button type="button" variant="ghost" size="sm" className="text-settings-muted hover:text-settings-label" onClick={() => show(false)}>
						<span className="text-control">{t("lado.setup.repoSplit.showContent")}</span>
					</Button>
				) : null}
				{split.state === "active" ? (
					<Button type="button" variant="ghost" size="sm" className="text-settings-muted hover:text-settings-label" onClick={() => show(true)}>
						<span className="text-control">{t("lado.setup.repoSplit.revert")}</span>
					</Button>
				) : null}
			</div>
			<LadoSetupRepoSplitContentDialog
				key={viewing.key}
				split={split}
				revert={viewing.revert}
				open={viewing.open}
				onOpenChange={(open) => setViewing((current) => ({ ...current, open }))}
			/>
		</div>
	);
}

function Content({ text, truncated = false }: { text: string; truncated?: boolean }) {
	const { t } = useTranslation();
	return (
		<>
			<pre className="settings-thin-scrollbar max-h-48 overflow-auto whitespace-pre-wrap break-all rounded-md bg-(--color-bg-secondary) px-2.5 py-2 font-mono text-caption leading-4 text-foreground">
				{text}
			</pre>
			{truncated ? <p className="text-caption leading-4 text-settings-muted">{t("lado.setup.repoSplit.truncated")}</p> : null}
		</>
	);
}

/**
 * The split's moved content, entry by entry, as the repository held it. To
 * put an active split back it also shows the revert's dry run: which entries
 * LADO changed since the move (their current content goes back) and which
 * look like secrets, which the daemon refuses to publish.
 */
export function LadoSetupRepoSplitContentDialog({
	split,
	revert,
	open,
	onOpenChange,
}: {
	split: LadoSetupRepoSplit;
	revert: boolean;
	open: boolean;
	onOpenChange: (open: boolean) => void;
}) {
	const { t } = useTranslation();
	const restoreFocusOnClose = useRestoreFocusOnClose(open);
	// The split view holds the moved content; the card's copy can be older.
	const view = useLadoSetupRepoSplit(open ? split.id : null);
	const canRevert = revert && split.state === "active";
	const dryRun = useLadoSetupRepoSplitRevertPreview(open && canRevert ? split.id : null);
	const put = useRevertLadoSetupRepoSplit();
	const entries = view.data?.entries ?? split.entries;
	const changes = new Map((dryRun.data?.entries ?? []).map((entry) => [`${entry.repoPath}#${entry.key}`, entry]));
	const secrets = (dryRun.data?.entries ?? []).filter((entry) => entry.secretSuspected);
	const busy = put.isPending;
	const hold = !canRevert
		? null
		: dryRun.isError
			? ""
			: !dryRun.data
				? t("lado.setup.repoSplit.checking")
				: secrets.length > 0
					? t("lado.setup.repoSplit.revertSecret", { entries: secrets.map((entry) => ladoRepoSplitPlace(entry)).join(", ") })
					: null;

	const putBack = () => {
		if (busy || hold !== null) return;
		put
			.mutateAsync(split.id)
			.then((id) => {
				if (id !== null) onOpenChange(false);
			})
			.catch(() => undefined);
	};

	return (
		<Dialog
			open={open}
			onOpenChange={(next) => {
				if (!next && busy) return;
				onOpenChange(next);
			}}
		>
			<DialogContent
				showCloseButton={false}
				aria-describedby={undefined}
				className={settingsDialogContentClass}
				data-testid="lado-setup-repo-split-content"
				onCloseAutoFocus={restoreFocusOnClose}
			>
				{/* A viewer has no Cancel, so it keeps the corner ✕; putting back has Cancel instead. */}
				{canRevert ? null : (
					<DialogClose asChild>
						<CloseButton floating aria-label={t("common.close")} />
					</DialogClose>
				)}
				<div className={cn(settingsDialogHeaderClass, "border-b-0 p-5", !canRevert && "pr-12")}>
					<DialogTitle className="settings-dialog-title text-base">
						{canRevert ? t("lado.setup.repoSplit.revertTitle") : t("lado.setup.repoSplit.contentTitle")}
					</DialogTitle>
				</div>
				<div className={cn(settingsDialogBodyClass, "min-w-0 gap-3 px-5 pt-0 pb-4")}>
					{canRevert ? <p className="text-control leading-5 text-settings-muted">{t("lado.setup.repoSplit.revertNote")}</p> : null}
					{view.isError ? (
						<p role="alert" className="text-caption leading-4 text-error">
							{ladoErrorText(t, view.error)}
						</p>
					) : null}
					{dryRun.isError ? (
						<p role="alert" className="text-caption leading-4 text-error">
							{ladoErrorText(t, dryRun.error)}
						</p>
					) : null}
					<ul className="flex flex-col gap-3">
						{entries.map((entry) => (
							<ContentEntry key={entry.position} entry={entry} change={changes.get(`${entry.repoPath}#${entry.key}`)} />
						))}
					</ul>
				</div>
				{canRevert ? (
					<div className={cn(settingsDialogFooterClass, "gap-2 border-t-0 p-4 pt-1")}>
						{put.error ? (
							<p role="alert" className="mr-auto text-caption leading-4 text-error">
								{ladoErrorText(t, put.error)}
							</p>
						) : hold ? (
							<p role="status" className="mr-auto text-caption leading-4 text-settings-muted" data-testid="lado-setup-repo-split-revert-hold">
								{hold}
							</p>
						) : dryRun.data ? (
							<p role="status" className="mr-auto text-caption leading-4 text-settings-muted">
								{t("lado.setup.repoSplit.changedCount", { count: dryRun.data.changedCount })}
							</p>
						) : null}
						<Button type="button" variant="secondary" disabled={busy} onClick={() => onOpenChange(false)}>
							{t("confirm.cancel")}
						</Button>
						<Button type="button" variant="primary" disabled={busy || hold !== null} onClick={putBack}>
							{busy ? t("lado.setup.repoSplit.reverting") : t("lado.setup.repoSplit.putBack")}
						</Button>
					</div>
				) : null}
			</DialogContent>
		</Dialog>
	);
}

type RevertEntry = NonNullable<ReturnType<typeof useLadoSetupRepoSplitRevertPreview>["data"]>["entries"][number];

function ContentEntry({ entry, change }: { entry: LadoSetupRepoSplitViewEntry; change: RevertEntry | undefined }) {
	const { t } = useTranslation();
	const target =
		entry.target === "instructions" && entry.instructionTarget in ladoRepoSplitInstructionTargetKeys
			? `${ladoRepoSplitDestination(t, entry)} · ${t(ladoRepoSplitInstructionTargetKeys[entry.instructionTarget as keyof typeof ladoRepoSplitInstructionTargetKeys])}`
			: ladoRepoSplitDestination(t, entry);
	return (
		<li className="flex min-w-0 flex-col gap-1" data-testid="lado-setup-repo-split-content-entry" data-name={entry.name}>
			<p className="text-sm text-settings-label">
				{entry.name}
				<span className="text-settings-muted"> · {ladoSetupKindLabel(t, entry.kind)}</span>
			</p>
			<p className="break-all font-mono text-xs text-settings-muted">{ladoRepoSplitPlace(entry)}</p>
			<p className="text-xs text-settings-muted">
				{target}
				{entry.entryState === "skipped" ? ` · ${t("lado.setup.repoSplit.entrySkipped", { reason: ladoRepoSplitReasonText(t, entry.skipReason) })}` : ""}
			</p>
			{change?.changed ? (
				<p className="text-xs text-[var(--color-status-in-review)]" data-testid="lado-setup-repo-split-changed">
					{t("lado.setup.repoSplit.changedSince", { from: change.originalSha256.slice(0, 12), to: change.currentSha256.slice(0, 12) })}
				</p>
			) : null}
			{change?.secretSuspected ? <p className="text-xs text-error">{t("lado.setup.repoSplit.secretSuspected")}</p> : null}
			<Content text={entry.content} truncated={entry.truncated} />
		</li>
	);
}
