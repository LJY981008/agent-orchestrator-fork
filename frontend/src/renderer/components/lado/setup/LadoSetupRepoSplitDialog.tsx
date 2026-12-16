// LADO fork: splitting a project's repository harness (#119,
// docs/LJY-PRD/HARNESS.md §9). The daemon read the harness at the tip of the
// remote default branch and proposed, for each entry, to keep it in the
// repository (a fact of the project), to move it to LADO (the way of
// working) or to leave the decision to the developer. One screen shows the
// three groups with their reasons, where each moved entry goes (a LADO item
// of the project, the project's instructions with whom they reach, or a
// project connector and its key), and what the cleanup's pull request
// deletes or edits in the repository. Approving goes through the desktop
// app's confirmation; nothing turns on until that pull request merges.
import { agentLabel } from "@aoagents/product-ui";
import type { TFunction } from "i18next";
import { useId, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { useSplitLadoSetupRepo } from "../../../hooks/useLadoSetup";
import { useRestoreFocusOnClose } from "../../../hooks/useRestoreFocusOnClose";
import { ladoErrorText, ladoSetupKindLabel } from "../../../lib/lado-errors";
import type { LadoSetupRepoSplitCandidate, LadoSetupRepoSplitInstructionTarget, LadoSetupRepoSplitPreview } from "../../../lib/lado-setup";
import { cn } from "../../../lib/utils";
import { SettingsOptionMenu } from "../../settings/SettingsOptionMenu";
import { SettingsRow } from "../../settings/SettingsRow";
import { Button } from "../../ui/button";
import { Checkbox } from "../../ui/checkbox";
import {
	Dialog,
	DialogContent,
	DialogTitle,
	settingsDialogBodyClass,
	settingsDialogContentClass,
	settingsDialogFooterClass,
	settingsDialogHeaderClass,
} from "../../ui/dialog";
import { ladoSetupOSLabel } from "./lado-setup-view";
import {
	ladoRepoSplitChoices,
	ladoRepoSplitDestination,
	ladoRepoSplitEntryKey,
	ladoRepoSplitInstructionTargetKeys,
	ladoRepoSplitInstructionTargets,
	ladoRepoSplitOpen,
	ladoRepoSplitPlace,
	ladoRepoSplitProposalKeys,
	ladoRepoSplitProposals,
	ladoRepoSplitReasonText,
	ladoRepoSplitRepoChanges,
	ladoRepoSplitWarningText,
} from "./lado-setup-repo-split-view";

type Choice = { move: boolean; instructionTarget: LadoSetupRepoSplitInstructionTarget };

function initialChoice(entry: LadoSetupRepoSplitCandidate): Choice {
	// Only what LADO proposes to move starts chosen; a decision is the developer's.
	return { move: entry.movable && entry.proposal === "move", instructionTarget: "both" };
}

/**
 * Why Approve is off, in the order the daemon refuses: LADO mode, the
 * repository's connection, the OS, the remote default branch, a split in
 * play, then the choices. Null when the split can be approved.
 */
export function ladoRepoSplitHold(
	t: TFunction,
	preview: LadoSetupRepoSplitPreview,
	moving: number,
): string | null {
	if (!preview.ladoMode) return t("lado.setup.repoSplit.hold.ladoMode");
	if (!preview.repositoryConnected) return t("lado.setup.repoSplit.hold.repository");
	if (!preview.osVerified) return t("lado.setup.repoSplit.hold.os", { os: ladoSetupOSLabel(preview.os) });
	if (!preview.baseCommit) return t("lado.setup.repoSplit.hold.noBase");
	if (preview.splits.some(ladoRepoSplitOpen)) return t("lado.setup.repoSplit.hold.pending");
	if (moving === 0) return t("lado.setup.repoSplit.hold.choose");
	return null;
}

/**
 * Open while the developer splits the project's repository harness. Mount it
 * again for each opening so it starts from the preview as it is then.
 */
export function LadoSetupRepoSplitDialog({
	open,
	projectId,
	preview,
	onOpenChange,
}: {
	open: boolean;
	projectId: string;
	preview: LadoSetupRepoSplitPreview;
	onOpenChange: (open: boolean) => void;
}) {
	const { t } = useTranslation();
	const restoreFocusOnClose = useRestoreFocusOnClose(open);
	const cancelRef = useRef<HTMLButtonElement>(null);
	const split = useSplitLadoSetupRepo();
	const [choices, setChoices] = useState<Record<string, Choice>>(() =>
		Object.fromEntries(preview.entries.map((entry) => [ladoRepoSplitEntryKey(entry), initialChoice(entry)])),
	);
	const [error, setError] = useState<unknown>(null);
	const choiceOf = (entry: LadoSetupRepoSplitCandidate): Choice => choices[ladoRepoSplitEntryKey(entry)] ?? initialChoice(entry);
	const choose = (entry: LadoSetupRepoSplitCandidate, change: Partial<Choice>) => {
		// A new choice makes a refused approval's message stale.
		setError(null);
		setChoices((current) => ({ ...current, [ladoRepoSplitEntryKey(entry)]: { ...choiceOf(entry), ...change } }));
	};

	const requested = ladoRepoSplitChoices(preview.entries, choiceOf);
	const moved = preview.entries.filter((entry) => entry.movable && choiceOf(entry).move);
	const changes = ladoRepoSplitRepoChanges(moved);
	const instructionsMoved = moved.some((entry) => entry.target === "instructions");
	const needsValues = preview.entries.some((entry) => entry.reason === "needs_connector_values");
	const busy = split.isPending;
	const reason = ladoRepoSplitHold(t, preview, requested.length);

	const approve = () => {
		if (reason || busy) return;
		setError(null);
		split
			.mutateAsync({ projectId, entries: requested })
			.then((id) => {
				// null: the developer cancelled the desktop confirmation. Otherwise
				// the project's card shows the split waiting for its cleanup.
				if (id !== null) onOpenChange(false);
			})
			.catch((failure: unknown) => setError(failure));
	};

	const close = () => {
		if (!busy) onOpenChange(false);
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
				data-testid="lado-setup-repo-split"
				onOpenAutoFocus={(event) => {
					if (!cancelRef.current) return;
					event.preventDefault();
					cancelRef.current.focus();
				}}
				onCloseAutoFocus={restoreFocusOnClose}
			>
				<div className={cn(settingsDialogHeaderClass, "border-b-0 p-5")}>
					<DialogTitle className="settings-dialog-title text-base">{t("lado.setup.repoSplit.title")}</DialogTitle>
				</div>
				{/* The body scrolls; a fieldset does not, so it only disables the choices while approving. */}
				<div className={cn(settingsDialogBodyClass, "min-w-0 px-5 pt-0 pb-4")}>
					<fieldset disabled={busy} className="flex min-w-0 flex-col gap-(--size-settings-section-inner-gap)">
						<p className="text-control leading-5 text-settings-muted" data-testid="lado-setup-repo-split-base">
							{preview.baseCommit
								? t("lado.setup.repoSplit.base", { ref: preview.baseRef, commit: preview.baseCommit.slice(0, 12) })
								: t("lado.setup.repoSplit.hold.noBase")}
						</p>
						{preview.headDiffers ? (
							<p className="text-caption leading-4 text-[var(--color-status-in-review)]">{ladoRepoSplitWarningText(t, "head_differs")}</p>
						) : null}
						{ladoRepoSplitProposals.map((proposal) => {
							const entries = preview.entries.filter((entry) => entry.proposal === proposal);
							if (entries.length === 0) return null;
							return (
								<Part key={proposal} title={t(ladoRepoSplitProposalKeys[proposal])} count={entries.length}>
									<ul className="settings-grouped-rows flex w-full flex-col" data-testid="lado-setup-repo-split-group" data-proposal={proposal}>
										{entries.map((entry) => (
											<EntryRow
												key={ladoRepoSplitEntryKey(entry)}
												entry={entry}
												choice={choiceOf(entry)}
												onChange={(change) => choose(entry, change)}
											/>
										))}
									</ul>
								</Part>
							);
						})}
						{preview.entries.length === 0 ? (
							<p className="text-control leading-5 text-settings-muted">{t("lado.setup.repoSplit.nothing")}</p>
						) : null}
						{changes.deletePaths.length + changes.editKeys.length > 0 ? (
							<Part title={t("lado.setup.repoSplit.repoChanges")}>
								<ul className="settings-grouped-rows flex w-full flex-col" data-testid="lado-setup-repo-split-changes">
									{changes.deletePaths.map((path) => (
										<li key={`delete:${path}`} className="settings-content-row flex min-w-0 items-baseline gap-2 text-caption leading-4" data-testid="lado-setup-repo-split-delete">
											<span className="shrink-0 text-settings-muted">{t("lado.setup.repoSplit.delete")}</span>
											<span className="min-w-0 break-all font-mono text-settings-label">{path}</span>
										</li>
									))}
									{changes.editKeys.map((edit) => (
										<li
											key={`edit:${edit.path}#${edit.key}`}
											className="settings-content-row flex min-w-0 items-baseline gap-2 text-caption leading-4"
											data-testid="lado-setup-repo-split-edit"
										>
											<span className="shrink-0 text-settings-muted">{t("lado.setup.repoSplit.removeKey")}</span>
											<span className="min-w-0 break-all font-mono text-settings-label">{ladoRepoSplitPlace({ repoPath: edit.path, key: edit.key })}</span>
										</li>
									))}
								</ul>
							</Part>
						) : null}
						{instructionsMoved ? <p className="text-caption leading-4 text-settings-muted">{t("lado.setup.repoSplit.instructionsNote")}</p> : null}
						{needsValues ? <p className="text-caption leading-4 text-settings-muted">{t("lado.setup.repoSplit.connectorValuesNote")}</p> : null}
						{requested.length > 0 ? <p className="text-caption leading-4 text-settings-muted">{t("lado.setup.repoSplit.afterMerge")}</p> : null}
					</fieldset>
				</div>
				<div className={cn(settingsDialogFooterClass, "gap-2 border-t-0 p-4 pt-1")}>
					{error ? (
						<p role="alert" className="mr-auto text-caption leading-4 text-error">
							{ladoErrorText(t, error)}
						</p>
					) : reason ? (
						<p role="status" className="mr-auto text-caption leading-4 text-settings-muted" data-testid="lado-setup-repo-split-hold">
							{reason}
						</p>
					) : null}
					<Button ref={cancelRef} type="button" variant="secondary" disabled={busy} onClick={close}>
						{t("confirm.cancel")}
					</Button>
					<Button type="button" variant="primary" disabled={busy || reason !== null} onClick={approve}>
						{busy ? t("lado.setup.repoSplit.approving") : t("lado.setup.repoSplit.approve", { count: requested.length })}
					</Button>
				</div>
			</DialogContent>
		</Dialog>
	);
}

/** A group of the dialog's body under its own quiet heading, with its count. */
function Part({ title, count, children }: { title: string; count?: number; children: ReactNode }) {
	const headingId = useId();
	return (
		<section aria-labelledby={headingId} className="flex flex-col gap-2">
			<h3 id={headingId} className="flex min-h-5 items-center gap-1.5 text-sm font-medium leading-5 text-settings-label">
				{title}
				{count !== undefined ? <span className="font-normal tabular-nums text-settings-muted">{count}</span> : null}
			</h3>
			{children}
		</section>
	);
}

/**
 * One entry of the harness: whether it moves, where it is, why LADO proposes
 * what it does, where it would go, and for an instruction file whom the
 * project's instructions give it to. An entry that cannot move cannot be chosen.
 */
function EntryRow({
	entry,
	choice,
	onChange,
}: {
	entry: LadoSetupRepoSplitCandidate;
	choice: Choice;
	onChange: (change: Partial<Choice>) => void;
}) {
	const { t } = useTranslation();
	const moving = entry.movable && choice.move;
	return (
		<li
			data-testid="lado-setup-repo-split-entry"
			data-name={entry.name}
			data-movable={entry.movable ? "true" : "false"}
			data-target={entry.target}
		>
			<SettingsRow
				leading={
					<Checkbox
						aria-label={t("lado.setup.repoSplit.moveLabel", { name: entry.name })}
						checked={moving}
						disabled={!entry.movable}
						onCheckedChange={(checked) => onChange({ move: checked === true })}
					/>
				}
				label={entry.name}
				description={
					<>
						<span className="block">{[agentLabel(entry.tool), ladoSetupKindLabel(t, entry.kind)].join(" · ")}</span>
						<span className="block break-all font-mono text-xs">{ladoRepoSplitPlace(entry)}</span>
						<span className={cn("block text-xs", !entry.movable && "text-[var(--color-status-in-review)]")} data-testid="lado-setup-repo-split-reason">
							{entry.movable
								? ladoRepoSplitReasonText(t, entry.reason)
								: t("lado.setup.repoSplit.notMovable", { reason: ladoRepoSplitReasonText(t, entry.reason) })}
						</span>
						{entry.movable ? (
							<span className="block text-xs" data-testid="lado-setup-repo-split-destination">
								{moving ? ladoRepoSplitDestination(t, entry) : t("lado.setup.repoSplit.stays")}
							</span>
						) : null}
						{entry.warnings
							.filter((code) => code !== "head_differs")
							.map((code) => (
								<span key={code} className="block text-xs text-[var(--color-status-in-review)]">
									{ladoRepoSplitWarningText(t, code)}
								</span>
							))}
					</>
				}
			>
				{entry.target === "instructions" && moving ? (
					<SettingsOptionMenu<LadoSetupRepoSplitInstructionTarget>
						aria-label={t("lado.setup.repoSplit.targetLabel", { name: entry.name })}
						value={choice.instructionTarget}
						options={ladoRepoSplitInstructionTargets.map((target) => ({ value: target, label: t(ladoRepoSplitInstructionTargetKeys[target]) }))}
						triggerClassName="w-fit"
						onChange={(instructionTarget) => onChange({ instructionTarget })}
					/>
				) : null}
			</SettingsRow>
		</li>
	);
}
