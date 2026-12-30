// LADO fork: the settings of rule proposal runs (issue #125). The seven
// settings are edited in a draft that Save sends in one PUT; scheduled runs
// are off until turned on. A run over one project can be asked for now, on or
// off, within the daily limit. The recent runs show how they ended, how many
// agent calls they made and the drafts they dropped, with why.
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useLadoProjectSettings } from "../../hooks/useLado";
import {
	useLadoRuleProposalProjects,
	useLadoRuleProposalRuns,
	useLadoRuleProposalSettings,
	useRequestLadoRuleProposalRun,
	useUpdateLadoRuleProposalSettings,
	type LadoRuleProposalProject,
} from "../../hooks/useLadoRuleProposals";
import { ladoErrorText } from "../../lib/lado-errors";
import {
	ladoRuleCritiqueLensKeys,
	ladoRuleProposalNumberSettings,
	ladoRuleProposalRunReasonKey,
	ladoRuleProposalRunStateKeys,
	ladoRuleProposalSettingKeys,
	ladoRuleProposalSettingsOf,
	ladoRuleProposalSettingsOutOfRange,
	ladoRuleProposalTriggerKeys,
	ladoRuleRefutedReasonKey,
	sameLadoRuleProposalSettings,
	type LadoRuleProposalNumberSetting,
	type LadoRuleProposalRun,
	type LadoRuleProposalSettings as Settings,
	type LadoRuleProposalSettingsState,
} from "../../lib/lado-rule-proposals";
import { cn } from "../../lib/utils";
import { SettingsOptionMenu } from "../settings/SettingsOptionMenu";
import { SettingsRow } from "../settings/SettingsRow";
import { SettingsSection } from "../settings/SettingsSection";
import { Button } from "../ui/button";
import { Switch } from "../ui/switch";

const inputClass = "settings-field-control h-(--size-settings-action-height) rounded-md!";
/** The runs the card lists; the daemon keeps more. */
const RECENT_RUNS = 5;

export function LadoRuleProposalSettings() {
	const { t } = useTranslation();
	const settings = useLadoRuleProposalSettings();
	const projects = useLadoRuleProposalProjects();
	return (
		<SettingsSection title={t("lado.ruleProposals.settings.title")} grouped testId="lado-rule-proposal-settings">
			{settings.data ? (
				<SettingsForm saved={settings.data} />
			) : settings.isPending ? (
				<p className="settings-content-row text-sm text-settings-muted" role="status">
					{t("common.loading")}
				</p>
			) : (
				<p className="settings-content-row text-xs text-error" role="alert">
					{ladoErrorText(t, settings.error)}
				</p>
			)}
			<RunNowRow projects={projects} />
			<RecentRuns projects={projects} />
		</SettingsSection>
	);
}

/** The draft keeps what the developer typed; a number is read from it on save. */
type Draft = { enabled: boolean } & Record<LadoRuleProposalNumberSetting, string>;

function draftOf(settings: Settings): Draft {
	const draft = { enabled: settings.enabled } as Draft;
	for (const key of ladoRuleProposalNumberSettings) draft[key] = String(settings[key]);
	return draft;
}

function settingsOf(draft: Draft): Settings {
	const settings = { enabled: draft.enabled } as Settings;
	for (const key of ladoRuleProposalNumberSettings) {
		const text = draft[key].trim();
		settings[key] = text === "" ? Number.NaN : Number(text);
	}
	return settings;
}

function SettingsForm({ saved }: { saved: LadoRuleProposalSettingsState }) {
	const { t } = useTranslation();
	const update = useUpdateLadoRuleProposalSettings();
	const savedSettings = ladoRuleProposalSettingsOf(saved);
	const [draft, setDraft] = useState(() => draftOf(savedSettings));
	// The settings the draft started from. A refresh that changed them (another
	// window, a save) moves the draft too unless the developer has edits.
	const [base, setBase] = useState(savedSettings);
	if (!sameLadoRuleProposalSettings(savedSettings, base)) {
		setBase(savedSettings);
		if (sameDraft(draft, draftOf(base))) setDraft(draftOf(savedSettings));
	}
	const busy = update.isPending;
	const next = settingsOf(draft);
	const invalid = ladoRuleProposalSettingsOutOfRange(next, saved.ranges);
	const dirty = !sameDraft(draft, draftOf(savedSettings));
	const set = <K extends keyof Draft>(key: K, value: Draft[K]) => {
		update.reset();
		setDraft((current) => ({ ...current, [key]: value }));
	};
	const save = () => {
		if (!dirty || busy || invalid.length > 0) return;
		update.mutate(next, {
			onSuccess: (result) => {
				const settings = ladoRuleProposalSettingsOf(result);
				setBase(settings);
				setDraft(draftOf(settings));
			},
		});
	};
	return (
		<>
			<SettingsRow label={t("lado.ruleProposals.settings.enabled")} description={t("lado.ruleProposals.settings.enabledHint")}>
				<Switch
					aria-label={t("lado.ruleProposals.settings.enabled")}
					checked={draft.enabled}
					disabled={busy}
					onCheckedChange={(on) => set("enabled", on)}
				/>
			</SettingsRow>
			{ladoRuleProposalNumberSettings.map((key) => {
				const label = t(ladoRuleProposalSettingKeys[key].label);
				const bad = invalid.includes(key);
				return (
					<SettingsRow
						key={key}
						label={label}
						description={
							<>
								{t(ladoRuleProposalSettingKeys[key].hint)}
								{bad ? (
									<span className="block text-error" data-testid={`lado-rule-proposal-range-${key}`}>
										{t("lado.ruleProposals.settings.range", saved.ranges[key])}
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
							value={draft[key]}
							onChange={(event) => set(key, event.target.value)}
							className={cn(inputClass, "w-24 text-right tabular-nums")}
						/>
					</SettingsRow>
				);
			})}
			<div className="settings-content-row flex flex-col gap-1.5">
				<div className="flex items-center justify-end gap-3">
					{dirty ? <span className="text-caption leading-4 text-settings-muted">{t("lado.ruleProposals.settings.unsaved")}</span> : null}
					<Button
						type="button"
						size="sm"
						disabled={busy || !dirty || invalid.length > 0}
						data-testid="lado-rule-proposal-settings-save"
						onClick={save}
					>
						<span className="text-control">{busy ? t("lado.ruleProposals.settings.saving") : t("lado.ruleProposals.settings.save")}</span>
					</Button>
				</div>
				{update.isError ? (
					<p role="alert" className="text-caption leading-4 text-error">
						{ladoErrorText(t, update.error)}
					</p>
				) : null}
			</div>
		</>
	);
}

function sameDraft(a: Draft, b: Draft): boolean {
	return a.enabled === b.enabled && ladoRuleProposalNumberSettings.every((key) => a[key] === b[key]);
}

function RunNowRow({ projects }: { projects: readonly LadoRuleProposalProject[] }) {
	const { t } = useTranslation();
	const request = useRequestLadoRuleProposalRun();
	const runs = useLadoRuleProposalRuns();
	const [chosen, setChosen] = useState("");
	const projectId = projects.some((project) => project.id === chosen) ? chosen : "";
	// The daemon refuses a project out of LADO mode; the button says so before it is pressed.
	const modeOff = useLadoProjectSettings(projectId || undefined).data?.ladoMode === false;
	const running = Boolean(projectId) && Boolean(runs.data?.some((run) => run.projectId === projectId && run.state === "running"));
	const blocked = !projectId || modeOff || running || request.isPending;
	return (
		<SettingsRow
			label={t("lado.ruleProposals.settings.runNowLabel")}
			description={
				request.isError ? (
					<span className="text-error" role="alert" data-testid="lado-rule-proposal-run-error">
						{ladoErrorText(t, request.error)}
					</span>
				) : modeOff ? (
					<span role="status">{t("lado.ruleProposals.settings.needsLadoMode")}</span>
				) : (
					t("lado.ruleProposals.settings.runNowHint")
				)
			}
		>
			<div className="flex items-center gap-2">
				<SettingsOptionMenu
					aria-label={t("lado.ruleProposals.settings.project")}
					value={projectId}
					placeholder={projects.length === 0 ? t("lado.ruleProposals.settings.noProjects") : t("lado.ruleProposals.settings.chooseProject")}
					options={projects.map((project) => ({ value: project.id, label: project.name }))}
					disabled={projects.length === 0 || request.isPending}
					onChange={(value) => {
						request.reset();
						setChosen(value);
					}}
				/>
				<Button
					type="button"
					variant="secondary"
					size="sm"
					disabled={blocked}
					data-testid="lado-rule-proposal-run-now"
					onClick={() => {
						if (!blocked) request.mutate(projectId);
					}}
				>
					<span className="text-control">
						{request.isPending
							? t("lado.ruleProposals.settings.requesting")
							: running
								? t("lado.ruleProposals.run.state.running")
								: t("lado.ruleProposals.settings.runNow")}
					</span>
				</Button>
			</div>
		</SettingsRow>
	);
}

function RecentRuns({ projects }: { projects: readonly LadoRuleProposalProject[] }) {
	const { t } = useTranslation();
	const runs = useLadoRuleProposalRuns();
	const names = new Map(projects.map((project) => [project.id, project.name]));
	const recent = (runs.data ?? []).slice(0, RECENT_RUNS);
	if (runs.isError) {
		return (
			<p className="settings-content-row text-xs text-error" role="alert">
				{ladoErrorText(t, runs.error)}
			</p>
		);
	}
	if (runs.isPending) return null;
	if (recent.length === 0) {
		return <SettingsRow label={t("lado.ruleProposals.settings.runs")} description={t("lado.ruleProposals.settings.runsEmpty")} />;
	}
	return (
		<div className="settings-content-row flex flex-col gap-2" data-testid="lado-rule-proposal-runs">
			<span className="text-sm text-settings-label">{t("lado.ruleProposals.settings.runs")}</span>
			<ul className="flex flex-col gap-2">
				{recent.map((run) => (
					<RunItem key={run.id} run={run} project={names.get(run.projectId) ?? run.projectId} />
				))}
			</ul>
		</div>
	);
}

function RunItem({ run, project }: { run: LadoRuleProposalRun; project: string }) {
	const { t, i18n } = useTranslation();
	const time = new Date(run.startedAt).toLocaleString(i18n.language, { dateStyle: "medium", timeStyle: "short" });
	const reasonKey = ladoRuleProposalRunReasonKey(run.reason);
	const reason = reasonKey ? t(reasonKey) : run.reason;
	const failed = run.state === "failed";
	return (
		<li className="flex flex-col gap-0.5 text-caption leading-4 text-settings-muted" data-testid="lado-rule-proposal-run" data-state={run.state}>
			<span>
				<span className="text-settings-label">{project}</span>
				{" · "}
				<span className="tabular-nums">{time}</span>
				{" · "}
				{t(ladoRuleProposalTriggerKeys[run.trigger])}
				{" · "}
				<span className={cn(failed && "text-[var(--color-status-needs-you)]")}>{t(ladoRuleProposalRunStateKeys[run.state])}</span>
				{reason ? ` — ${reason}` : null}
			</span>
			{run.state !== "running" ? (
				<span className="tabular-nums" data-testid="lado-rule-proposal-run-counts">
					{t("lado.ruleProposals.run.counts", {
						calls: run.calls,
						prs: run.prs,
						signals: run.signals,
						candidates: run.candidates,
						proposed: run.proposed,
					})}
					{" · "}
					{t("lado.ruleProposals.run.countsMore", { skipped: run.skippedSignals, rejudged: run.rejudged })}
					{run.correctionSignals != null ? ` · ${t("lado.ruleProposals.run.corrections", { corrections: run.correctionSignals })}` : null}
				</span>
			) : null}
			{failed && run.error ? <span className="break-words">{run.error}</span> : null}
			{run.refuted.length > 0 ? (
				<ul className="flex flex-col gap-0.5 pl-3" aria-label={t("lado.ruleProposals.run.refuted")}>
					{run.refuted.map((candidate) => {
						const refusedKey = ladoRuleRefutedReasonKey(candidate);
						return (
							<li key={`${candidate.key}\n${candidate.lens ?? ""}`} data-testid="lado-rule-proposal-refuted">
								<span className="text-settings-label">{candidate.name || candidate.key}</span>
								{" · "}
								{candidate.lens ? t(ladoRuleCritiqueLensKeys[candidate.lens]) : t("lado.ruleProposals.run.refusedByCheck")}
								<span className="break-words">{` — ${refusedKey ? t(refusedKey) : candidate.reason}`}</span>
							</li>
						);
					})}
				</ul>
			) : null}
		</li>
	);
}
