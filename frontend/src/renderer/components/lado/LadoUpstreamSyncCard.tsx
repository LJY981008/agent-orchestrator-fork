// LADO fork: Project settings → LADO → Upstream sync (issue #136). The fork's
// upstream remote and branch, which commit_messages leaves the commits of
// out and whose sync pull requests merge with a merge commit by default, then
// the periodic check: its interval and the new commit and overlapping file
// counts past which it opens a sync issue and task, and the last check with
// "Check now". Every edit stays in a draft until Save, which replaces the
// setting in one PUT; LADO pins the remote's URL when it saves.
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useCheckLadoUpstreamSync, useLadoUpstreamSync, useUpdateLadoUpstreamSync } from "../../hooks/useLadoUpstreamSync";
import type { MessageKey } from "../../i18n/messages";
import { ladoErrorText } from "../../lib/lado-errors";
import {
	type LadoUpstreamCheck,
	type LadoUpstreamCheckOutcome,
	type LadoUpstreamSync,
	type LadoUpstreamSyncDraft,
	ladoUpstreamSyncDraft,
	ladoUpstreamSyncErrorText,
	ladoUpstreamSyncInput,
	ladoUpstreamSyncInvalidFields,
	ladoUpstreamSyncRange,
	ladoUpstreamSyncSameDraft,
} from "../../lib/lado-upstream-sync";
import { cn } from "../../lib/utils";
import { ProductExternalLink } from "../ProductExternalLink";
import { SettingsRow } from "../settings/SettingsRow";
import { SettingsSection } from "../settings/SettingsSection";
import { Button } from "../ui/button";
import { Switch } from "../ui/switch";

const inputClass = "settings-field-control h-(--size-settings-action-height) rounded-md!";

const outcomeKeys = {
	up_to_date: "lado.upstreamSync.outcome.upToDate",
	notified: "lado.upstreamSync.outcome.notified",
	issue_created: "lado.upstreamSync.outcome.issueCreated",
	open_task: "lado.upstreamSync.outcome.openTask",
	error: "lado.upstreamSync.outcome.error",
} as const satisfies Record<LadoUpstreamCheckOutcome, MessageKey>;

export function LadoUpstreamSyncCard({ projectId }: { projectId: string }) {
	const { t } = useTranslation();
	const sync = useLadoUpstreamSync(projectId);
	return (
		<SettingsSection
			title={t("lado.upstreamSync.title")}
			grouped
			testId="lado-upstream-sync-card"
			toolbar={
				<p className="px-(--settings-row-inset) pb-(--size-settings-section-inner-gap) text-control leading-4 text-settings-muted">
					{t("lado.upstreamSync.description")}
				</p>
			}
		>
			{sync.data ? (
				<UpstreamSyncForm projectId={projectId} saved={sync.data} />
			) : sync.isPending ? (
				<p className="px-(--settings-row-inset) text-sm text-settings-muted" role="status">
					{t("common.loading")}
				</p>
			) : (
				<p className="px-(--settings-row-inset) text-xs text-error" role="alert">
					{ladoErrorText(t, sync.error)}
				</p>
			)}
		</SettingsSection>
	);
}

type NumberField = "intervalDays" | "commitThreshold" | "overlapThreshold";

function UpstreamSyncForm({ projectId, saved }: { projectId: string; saved: LadoUpstreamSync }) {
	const { t } = useTranslation();
	const update = useUpdateLadoUpstreamSync(projectId);
	const check = useCheckLadoUpstreamSync(projectId);
	const [draft, setDraft] = useState(() => ladoUpstreamSyncDraft(saved));
	// The setting the draft started from. A read that changed it (a save,
	// another window) moves the draft too unless the developer has edits; a
	// check changes only the last check.
	const [base, setBase] = useState(() => ladoUpstreamSyncDraft(saved));
	const savedDraft = ladoUpstreamSyncDraft(saved);
	if (!ladoUpstreamSyncSameDraft(savedDraft, base)) {
		setBase(savedDraft);
		if (ladoUpstreamSyncSameDraft(draft, base)) setDraft(savedDraft);
	}

	const busy = update.isPending;
	const dirty = !ladoUpstreamSyncSameDraft(draft, savedDraft);
	const invalid = ladoUpstreamSyncInvalidFields(draft, saved);
	const set = <K extends keyof LadoUpstreamSyncDraft>(key: K, value: LadoUpstreamSyncDraft[K]) => {
		update.reset();
		setDraft({ ...draft, [key]: value });
	};
	const save = () => {
		if (!dirty || busy || invalid.length > 0) return;
		update.mutate(ladoUpstreamSyncInput(draft), {
			onSuccess: (result) => {
				const next = ladoUpstreamSyncDraft(result);
				setBase(next);
				setDraft(next);
			},
		});
	};

	const numberRow = (field: NumberField, label: string, hint: string) => {
		const range = ladoUpstreamSyncRange(saved, field);
		const bad = invalid.includes(field);
		return (
			<SettingsRow
				label={label}
				description={
					<>
						{hint}
						{bad ? (
							<span className="block text-error" data-testid={`lado-upstream-sync-range-${field}`}>
								{t("lado.upstreamSync.range", range)}
							</span>
						) : null}
					</>
				}
			>
				<input
					aria-label={label}
					aria-invalid={bad || undefined}
					inputMode="numeric"
					autoComplete="off"
					disabled={busy}
					value={draft[field]}
					onChange={(event) => set(field, event.target.value)}
					className={cn(inputClass, "w-24 text-right tabular-nums")}
				/>
			</SettingsRow>
		);
	};

	const off = draft.remote.trim() === "";
	return (
		<>
			<SettingsRow label={t("lado.upstreamSync.remote")} description={t("lado.upstreamSync.remoteHint")}>
				{/* Inputs take their font from here (the app's form reset). */}
				<span className="font-mono">
					<input
						aria-label={t("lado.upstreamSync.remote")}
						autoComplete="off"
						spellCheck={false}
						disabled={busy}
						placeholder={t("lado.upstreamSync.remotePlaceholder")}
						value={draft.remote}
						onChange={(event) => set("remote", event.target.value)}
						className={cn(inputClass, "w-40")}
					/>
				</span>
			</SettingsRow>
			{saved.remote && saved.remoteUrl ? (
				<p className="settings-content-row truncate text-caption leading-4 text-settings-muted" title={saved.remoteUrl} data-testid="lado-upstream-sync-url">
					{t("lado.upstreamSync.pinnedUrl", { url: saved.remoteUrl })}
				</p>
			) : null}
			<SettingsRow label={t("lado.upstreamSync.branch")} description={t("lado.upstreamSync.branchHint")}>
				<span className="font-mono">
					<input
						aria-label={t("lado.upstreamSync.branch")}
						autoComplete="off"
						spellCheck={false}
						disabled={busy}
						placeholder={t("lado.upstreamSync.branchPlaceholder")}
						value={draft.branch}
						onChange={(event) => set("branch", event.target.value)}
						className={cn(inputClass, "w-40")}
					/>
				</span>
			</SettingsRow>
			<SettingsRow label={t("lado.upstreamSync.checkEnabled")} description={t("lado.upstreamSync.checkEnabledHint")}>
				<Switch
					aria-label={t("lado.upstreamSync.checkEnabled")}
					checked={draft.checkEnabled}
					disabled={busy || (off && !draft.checkEnabled)}
					onCheckedChange={(on) => set("checkEnabled", on)}
				/>
			</SettingsRow>
			{numberRow("intervalDays", t("lado.upstreamSync.intervalDays"), t("lado.upstreamSync.intervalDaysHint"))}
			{numberRow("commitThreshold", t("lado.upstreamSync.commitThreshold"), t("lado.upstreamSync.commitThresholdHint"))}
			{numberRow("overlapThreshold", t("lado.upstreamSync.overlapThreshold"), t("lado.upstreamSync.overlapThresholdHint"))}
			<div className="settings-content-row flex flex-col gap-1.5">
				<div className="flex items-center justify-end gap-3">
					{dirty ? <span className="text-caption leading-4 text-settings-muted">{t("lado.upstreamSync.unsaved")}</span> : null}
					<Button
						type="button"
						size="sm"
						disabled={busy || !dirty || invalid.length > 0}
						data-testid="lado-upstream-sync-save"
						onClick={save}
					>
						<span className="text-control">{busy ? t("lado.upstreamSync.saving") : t("lado.upstreamSync.save")}</span>
					</Button>
				</div>
				{update.error ? (
					<p role="alert" className="text-caption leading-4 text-error" data-testid="lado-upstream-sync-error">
						{ladoUpstreamSyncErrorText(t, update.error)}
					</p>
				) : null}
			</div>
			<SettingsRow
				label={t("lado.upstreamSync.lastCheck")}
				description={
					<>
						<LastCheck check={saved.lastCheck} />
						{saved.syncIssueRef ? <SyncIssue issueRef={saved.syncIssueRef} /> : null}
						{check.error ? (
							<span role="alert" className="block text-error" data-testid="lado-upstream-sync-check-error">
								{ladoUpstreamSyncErrorText(t, check.error)}
							</span>
						) : null}
					</>
				}
			>
				<Button
					type="button"
					variant="secondary"
					size="sm"
					disabled={check.isPending || busy || !saved.remote}
					data-testid="lado-upstream-sync-check"
					onClick={() => check.mutate()}
				>
					<span className="text-control">{check.isPending ? t("lado.upstreamSync.checking") : t("lado.upstreamSync.checkNow")}</span>
				</Button>
			</SettingsRow>
		</>
	);
}

/** When the last check ran, what it counted and how it ended; its error under it. */
function LastCheck({ check }: { check?: LadoUpstreamCheck }) {
	const { t, i18n } = useTranslation();
	if (!check) return <span data-testid="lado-upstream-sync-last-check">{t("lado.upstreamSync.neverChecked")}</span>;
	const time = new Date(check.at).toLocaleString(i18n.language, { dateStyle: "medium", timeStyle: "short" });
	const parts = [time];
	if (check.outcome !== "error") {
		parts.push(t("lado.upstreamSync.newCommits", { count: check.newCommits }), t("lado.upstreamSync.overlapFiles", { count: check.overlapFiles }));
	}
	parts.push(t(outcomeKeys[check.outcome]));
	return (
		<>
			<span className="block" data-testid="lado-upstream-sync-last-check" data-outcome={check.outcome}>
				{parts.join(" · ")}
			</span>
			{check.error ? (
				<span className="block break-words text-error" data-testid="lado-upstream-sync-last-error">
					{check.error}
				</span>
			) : null}
		</>
	);
}

// github:owner/name#12, the form AO stores issue ids in.
const githubIssue = /^github:([^/#\s]+\/[^/#\s]+)#(\d+)$/;

/** The sync issue a check created last; a GitHub issue links to its page. */
function SyncIssue({ issueRef }: { issueRef: string }) {
	const { t } = useTranslation();
	const github = githubIssue.exec(issueRef);
	return (
		<span className="block" data-testid="lado-upstream-sync-issue">
			{t("lado.upstreamSync.syncIssue")}{" "}
			{github ? (
				<ProductExternalLink href={`https://github.com/${github[1]}/issues/${github[2]}`} className="font-mono hover:text-foreground">
					{issueRef}
				</ProductExternalLink>
			) : (
				<span className="font-mono">{issueRef}</span>
			)}
		</span>
	);
}
