// LADO fork: Project settings → LADO → Automatic approval (issue #196). LADO
// answers a run worker's request itself when every piece of the command is on
// the routine list: its own ao commands, reading, building, testing and
// linting in its worktree, writing to its artifact folder, and the extra
// commands the developer adds here. The card shows the built-in list by
// category (the code's list, not edited here), turns automatic approval off
// or on, edits the extra commands and lists the requests LADO allowed without
// asking. Turning it on or adding a command goes through the desktop's
// confirmation (lib/lado-routine.ts); a change reaches a running worker when
// it next starts or resumes.
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Pencil, Plus, Trash2 } from "@/components/app-icons";
import {
	LADO_AUTO_APPROVAL_RETENTION_DAYS,
	LADO_ROUTINE_BUILT_IN_CATEGORIES,
	LADO_ROUTINE_MAX_EXTRA_COMMAND,
	LADO_ROUTINE_MAX_EXTRA_COMMANDS,
	ladoRoutineCategoryHintKeys,
	ladoRoutineCategoryKeys,
	ladoRoutineCategoryText,
	ladoRoutineErrorText,
	ladoRoutineRebase,
	ladoRoutineSameChange,
	useChangeLadoRoutineSettings,
	useLadoAutoApprovals,
	useLadoRoutineSettings,
	type LadoRoutineSettings,
} from "../../lib/lado-routine";
import { SettingsRow } from "../settings/SettingsRow";
import { SettingsSection } from "../settings/SettingsSection";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import { Switch } from "../ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../ui/table";
import { MetricsTableFrame, metricsCellClass, metricsHeadClass } from "./LadoReviewMetricsCardParts";

type DraftRow = { key: number; value: string };

/** The extra commands being edited, and the settings the editing started from. */
type Draft = { base: LadoRoutineSettings; rows: DraftRow[]; nextKey: number; added: number | null };

function draftOf(base: LadoRoutineSettings, commands: string[]): Draft {
	return { base, rows: commands.map((value, key) => ({ key, value })), nextKey: commands.length, added: null };
}

export function LadoRoutineSection({ projectId }: { projectId: string }) {
	const { t } = useTranslation();
	const settings = useLadoRoutineSettings(projectId);
	return (
		<SettingsSection
			title={t("lado.routine.title")}
			grouped
			testId="lado-routine-card"
			toolbar={
				<p className="px-(--settings-row-inset) pb-(--size-settings-section-inner-gap) text-control leading-4 text-settings-muted">
					{t("lado.routine.description")}
				</p>
			}
		>
			{settings.data ? (
				<RoutineForm key={projectId} projectId={projectId} saved={settings.data} />
			) : settings.isPending ? (
				<p className="px-(--settings-row-inset) text-sm text-settings-muted" role="status">
					{t("common.loading")}
				</p>
			) : (
				<p className="px-(--settings-row-inset) text-xs text-error" role="alert">
					{ladoRoutineErrorText(t, settings.error)}
				</p>
			)}
			<AutoApprovals projectId={projectId} />
		</SettingsSection>
	);
}

function RoutineForm({ projectId, saved }: { projectId: string; saved: LadoRoutineSettings }) {
	const { t } = useTranslation();
	const change = useChangeLadoRoutineSettings(projectId, t);
	const [draft, setDraft] = useState<Draft | null>(null);
	const [message, setMessage] = useState<string | null>(null);
	const busy = change.isPending;
	const editing = draft !== null;
	const patchDraft = (patch: (current: Draft) => Partial<Draft>) => setDraft((current) => (current ? { ...current, ...patch(current) } : current));

	async function toggle(on: boolean) {
		setMessage(null);
		const outcome = await change.mutateAsync({ saved, change: { disabled: !on, extraCommands: saved.extraCommands } });
		if (outcome.status === "error" || outcome.status === "desktop_only") setMessage(outcome.message);
	}

	// Saves against the settings the editing started from, not the latest
	// ones: a change made elsewhere meanwhile is then refused, and joins the
	// draft for the developer to look at instead of being overwritten.
	async function save() {
		if (!draft) return;
		setMessage(null);
		const { base } = draft;
		const rows = draft.rows.map((row) => ({ ...row, value: row.value.trim() })).filter((row) => row.value !== "");
		const extraCommands = rows.map((row) => row.value);
		const next = { disabled: base.disabled, extraCommands };
		if (ladoRoutineSameChange(base, next)) {
			setDraft(null);
			return;
		}
		// Without the blank lines, a refusal's line number is the line shown.
		patchDraft(() => ({ rows }));
		const outcome = await change.mutateAsync({ saved: base, change: next });
		if (outcome.status === "changed") {
			setDraft(null);
			return;
		}
		if (outcome.status === "cancelled") return;
		setMessage(outcome.message);
		if (outcome.status === "error" && outcome.current) {
			setDraft(draftOf(outcome.current, ladoRoutineRebase(extraCommands, base.extraCommands, outcome.current.extraCommands)));
		}
	}

	return (
		<>
			<SettingsRow label={t("lado.routine.enabled")} description={t("lado.routine.enabledHint")}>
				<Switch
					aria-label={t("lado.routine.enabled")}
					checked={!saved.disabled}
					disabled={busy || editing}
					data-testid="lado-routine-enabled"
					onCheckedChange={(on) => void toggle(on)}
				/>
			</SettingsRow>
			<div className="settings-content-row flex flex-col gap-1.5" data-testid="lado-routine-built-in">
				<span className="text-sm font-medium text-settings-label">{t("lado.routine.builtIn")}</span>
				<ul className="flex flex-col gap-1">
					{LADO_ROUTINE_BUILT_IN_CATEGORIES.map((category) => (
						<li key={category} className="flex min-w-0 flex-col gap-0.5" data-lado-routine-category={category}>
							<span className="text-control leading-4 text-settings-label">{t(ladoRoutineCategoryKeys[category])}</span>
							<span className="text-caption leading-4 text-settings-muted">{t(ladoRoutineCategoryHintKeys[category])}</span>
						</li>
					))}
				</ul>
			</div>
			<div className="settings-content-row flex flex-col gap-1.5" data-testid="lado-routine-extra">
				<div className="flex min-h-control-sm items-center gap-2">
					<span className="min-w-0 flex-1 text-sm font-medium text-settings-label">{t("lado.routine.extra")}</span>
					{editing ? null : (
						<Button
							type="button"
							size="sm"
							variant="quiet"
							className="-me-2"
							disabled={busy}
							onClick={() => {
								setDraft(draftOf(saved, saved.extraCommands));
								setMessage(null);
							}}
						>
							<Pencil aria-hidden="true" className="size-icon-sm" />
							{t("lado.routine.extraEdit")}
						</Button>
					)}
				</div>
				{draft ? (
					<ExtraEditor
						rows={draft.rows}
						added={draft.added}
						saving={busy}
						onPatch={(key, value) => patchDraft(({ rows }) => ({ rows: rows.map((row) => (row.key === key ? { ...row, value } : row)) }))}
						onRemove={(key) => patchDraft(({ rows }) => ({ rows: rows.filter((row) => row.key !== key) }))}
						onAdd={() => patchDraft(({ rows, nextKey }) => ({ rows: [...rows, { key: nextKey, value: "" }], nextKey: nextKey + 1, added: nextKey }))}
						onCancel={() => {
							setDraft(null);
							setMessage(null);
						}}
						onSave={() => void save()}
					/>
				) : saved.extraCommands.length === 0 ? (
					<p className="text-caption leading-4 text-settings-muted">{t("lado.routine.extraEmpty")}</p>
				) : (
					<ul className="flex flex-col gap-1" data-testid="lado-routine-extra-list">
						{saved.extraCommands.map((command) => (
							<li key={command} className="flex min-w-0">
								<code className="min-w-0 truncate font-mono text-caption text-settings-label" title={command}>
									{command}
								</code>
							</li>
						))}
					</ul>
				)}
				{message ? (
					<p role="alert" className="text-caption leading-4 text-error" data-testid="lado-routine-error">
						{message}
					</p>
				) : null}
				<p className="text-caption leading-4 text-settings-muted">{t("lado.routine.nextStart")}</p>
			</div>
		</>
	);
}

function ExtraEditor({
	rows,
	added,
	saving,
	onPatch,
	onRemove,
	onAdd,
	onCancel,
	onSave,
}: {
	rows: DraftRow[];
	/** The row just added, which takes the focus. */
	added: number | null;
	saving: boolean;
	onPatch: (key: number, value: string) => void;
	onRemove: (key: number) => void;
	onAdd: () => void;
	onCancel: () => void;
	onSave: () => void;
}) {
	const { t } = useTranslation();
	const atLimit = rows.length >= LADO_ROUTINE_MAX_EXTRA_COMMANDS;
	return (
		<div className="flex flex-col gap-2" data-testid="lado-routine-extra-editor">
			{rows.map((row, index) => (
				<div key={row.key} className="flex min-w-0 items-center gap-1.5">
					<Input
						value={row.value}
						disabled={saving}
						autoComplete="off"
						autoFocus={row.key === added}
						spellCheck={false}
						maxLength={LADO_ROUTINE_MAX_EXTRA_COMMAND}
						placeholder={t("lado.routine.extraPlaceholder")}
						aria-label={t("lado.routine.extraCommand", { line: index + 1 })}
						className="min-w-0 flex-1 font-mono"
						onChange={(event) => onPatch(row.key, event.target.value)}
					/>
					<Button
						type="button"
						size="icon-sm"
						variant="destructive-ghost"
						disabled={saving}
						aria-label={t("lado.routine.extraRemove", { line: index + 1 })}
						title={t("lado.routine.extraRemove", { line: index + 1 })}
						onClick={() => onRemove(row.key)}
					>
						<Trash2 aria-hidden="true" className="size-icon-sm" />
					</Button>
				</div>
			))}
			<Button type="button" size="sm" variant="quiet" className="-ms-2.5 self-start" disabled={saving || atLimit} onClick={onAdd}>
				<Plus aria-hidden="true" className="size-icon-sm" />
				{t("lado.routine.extraAdd")}
			</Button>
			<p className="text-caption leading-4 text-settings-muted">{t("lado.routine.extraHint", { max: LADO_ROUTINE_MAX_EXTRA_COMMANDS })}</p>
			<div className="flex items-center justify-end gap-2">
				<Button type="button" size="sm" variant="secondary" disabled={saving} onClick={onCancel}>
					{t("confirm.cancel")}
				</Button>
				<Button type="button" size="sm" variant="primary" disabled={saving} data-testid="lado-routine-extra-save" onClick={onSave}>
					{t("lado.routine.extraSave")}
				</Button>
			</div>
		</div>
	);
}

/** The latest requests LADO allowed without asking, newest first. */
function AutoApprovals({ projectId }: { projectId: string }) {
	const { t, i18n } = useTranslation();
	const approvals = useLadoAutoApprovals(projectId);
	const time = (iso: string) => new Date(iso).toLocaleString(i18n.language, { dateStyle: "medium", timeStyle: "short" });
	return (
		<div className="settings-content-row flex flex-col gap-1.5" data-testid="lado-routine-history">
			<span className="text-sm font-medium text-settings-label">{t("lado.routine.history")}</span>
			{approvals.data ? (
				approvals.data.length === 0 ? (
					<p className="text-caption leading-4 text-settings-muted">{t("lado.routine.historyEmpty", { days: LADO_AUTO_APPROVAL_RETENTION_DAYS })}</p>
				) : (
					<MetricsTableFrame>
						{/* Up to 100 records: the table scrolls so the settings below stay near. */}
						<div className="max-h-80 overflow-y-auto">
							<Table className="text-xs" data-testid="lado-routine-history-table">
								<TableHeader>
									<TableRow>
										<TableHead className={metricsHeadClass}>{t("lado.routine.column.time")}</TableHead>
										<TableHead className={metricsHeadClass}>{t("lado.routine.column.category")}</TableHead>
										<TableHead className={metricsHeadClass}>{t("lado.routine.column.command")}</TableHead>
										<TableHead className={metricsHeadClass}>{t("lado.routine.column.session")}</TableHead>
									</TableRow>
								</TableHeader>
								<TableBody>
									{approvals.data.map((approval) => (
										<TableRow key={approval.id} data-lado-auto-approval={approval.id}>
											<TableCell className={`${metricsCellClass} whitespace-nowrap tabular-nums`}>{time(approval.createdAt)}</TableCell>
											<TableCell className={`${metricsCellClass} whitespace-nowrap`}>{ladoRoutineCategoryText(t, approval.category)}</TableCell>
											<TableCell className={`${metricsCellClass} max-w-64`}>
												<code className="block truncate font-mono" title={approval.cwd ? `${approval.command}\n${approval.cwd}` : approval.command}>
													{approval.command}
												</code>
											</TableCell>
											<TableCell className={`${metricsCellClass} whitespace-nowrap font-mono`}>{approval.sessionId}</TableCell>
										</TableRow>
									))}
								</TableBody>
							</Table>
						</div>
					</MetricsTableFrame>
				)
			) : approvals.isPending ? (
				<p className="text-caption leading-4 text-settings-muted" role="status">
					{t("common.loading")}
				</p>
			) : (
				<p className="text-caption leading-4 text-error" role="alert">
					{ladoRoutineErrorText(t, approvals.error)}
				</p>
			)}
		</div>
	);
}
