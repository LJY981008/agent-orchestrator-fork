// LADO fork: Project settings → LADO → Self-watch (issue #170). Whether LADO
// watches its own failures for this project, from which sources, how many
// occurrences of an error or a warning make an incident worth analysing, the
// caps on issues, analyses and automatic plan requests in 24 hours, how long
// an analysis may run, and the terms LADO hides in the issues it files. Only
// one project can have it on; the card names the project that has. Below the
// settings, what self-watch did in the last 24 hours and its incidents, each
// of which can be ignored or taken back. Every settings edit stays in a draft
// until Save, which replaces the settings in one PUT.
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useLadoRepositories, useLadoTasks } from "../../hooks/useLado";
import {
	ladoSelfIncidentsOrdered,
	ladoSelfIssueText,
	ladoSelfSourceHintKeys,
	ladoSelfSourceKeys,
	ladoSelfStateText,
	ladoSelfWatchDraft,
	ladoSelfWatchErrorText,
	ladoSelfWatchInput,
	ladoSelfWatchSameInput,
	ladoSelfWatchSources,
	LADO_SELF_MAX_REDACT_TERMS,
	useLadoSelfWatch,
	useSetLadoSelfIncidentIgnored,
	useUpdateLadoSelfWatch,
	type LadoSelfIncident,
	type LadoSelfWatch,
	type LadoSelfWatchDraft,
	type LadoSelfWatchNumber,
} from "../../lib/lado-self-watch";
import { ProductExternalLink } from "../ProductExternalLink";
import { SettingsOptionMenu, type SettingsOption } from "../settings/SettingsOptionMenu";
import { SettingsRow } from "../settings/SettingsRow";
import { SettingsSection } from "../settings/SettingsSection";
import { Button } from "../ui/button";
import { Switch } from "../ui/switch";

/** The choices each number offers; a value saved outside them still shows as itself. */
const choices: Record<LadoSelfWatchNumber, readonly number[]> = {
	errorMinCount: [1, 2, 3, 5, 10, 20, 50, 100],
	warnMinCount: [5, 10, 20, 50, 100, 200, 500, 1000],
	dailyIssueCap: [1, 2, 3, 5, 10, 20],
	autoPlanDailyCap: [1, 2, 3, 5, 10, 20],
	analysisDailyCap: [1, 2, 3, 5, 10, 20],
	analysisTimeoutMinutes: [5, 10, 15, 30, 60, 90, 120],
};

export function LadoSelfWatchCard({ projectId }: { projectId: string }) {
	const { t } = useTranslation();
	const view = useLadoSelfWatch(projectId);
	return (
		<SettingsSection
			title={t("lado.selfWatch.title")}
			grouped
			testId="lado-self-watch-card"
			toolbar={
				<p className="px-(--settings-row-inset) pb-(--size-settings-section-inner-gap) text-control leading-4 text-settings-muted">
					{t("lado.selfWatch.description")}
				</p>
			}
		>
			{view.data ? (
				<SelfWatchForm projectId={projectId} view={view.data} />
			) : view.isPending ? (
				<p className="px-(--settings-row-inset) text-sm text-settings-muted" role="status">
					{t("common.loading")}
				</p>
			) : (
				<p className="px-(--settings-row-inset) text-xs text-error" role="alert">
					{ladoSelfWatchErrorText(t, view.error)}
				</p>
			)}
		</SettingsSection>
	);
}

function SelfWatchForm({ projectId, view }: { projectId: string; view: LadoSelfWatch }) {
	const { t } = useTranslation();
	const update = useUpdateLadoSelfWatch(projectId);
	const repositories = useLadoRepositories(projectId);
	const savedDraft = ladoSelfWatchDraft(view.settings);
	const [draft, setDraft] = useState(savedDraft);
	// The settings the draft started from. A refresh that changed them (another
	// window, a save) moves the draft too unless the developer has edits.
	const [base, setBase] = useState(savedDraft);
	if (!ladoSelfWatchSameInput(savedDraft, base)) {
		setBase(savedDraft);
		if (ladoSelfWatchSameInput(draft, base)) setDraft(savedDraft);
	}

	const busy = update.isPending;
	const dirty = !ladoSelfWatchSameInput(draft, savedDraft);
	// Another project has self-watch on: this one cannot turn it on until that one turns it off.
	const takenBy = view.takenBy && view.takenBy !== projectId ? view.takenBy : "";
	const edit = (next: LadoSelfWatchDraft) => {
		update.reset();
		setDraft(next);
	};
	const set = <K extends keyof LadoSelfWatchDraft>(key: K, value: LadoSelfWatchDraft[K]) => edit({ ...draft, [key]: value });
	const toggleSource = (source: LadoSelfWatchDraft["sources"][number], on: boolean) =>
		set("sources", on ? [...draft.sources, source] : draft.sources.filter((known) => known !== source));
	const save = () => {
		if (!dirty || busy) return;
		update.mutate(ladoSelfWatchInput(draft), {
			onSuccess: (result) => {
				const next = ladoSelfWatchDraft(result.settings);
				setBase(next);
				setDraft(next);
			},
		});
	};

	const numberOptions = (setting: LadoSelfWatchNumber, label: (value: number) => string): SettingsOption<string>[] =>
		[...new Set([...choices[setting], draft[setting]])].sort((a, b) => a - b).map((value) => ({ value: String(value), label: label(value) }));
	const numberRow = (setting: LadoSelfWatchNumber, hint: string, text: (value: number) => string, disabled = false) => {
		const label = t(`lado.selfWatch.${setting}`);
		return (
			<SettingsRow label={label} description={hint}>
				<SettingsOptionMenu
					aria-label={label}
					value={String(draft[setting])}
					options={numberOptions(setting, text)}
					disabled={busy || disabled}
					onChange={(value) => set(setting, Number(value))}
				/>
			</SettingsRow>
		);
	};
	const plain = (value: number) => String(value);
	const perDay = (value: number) => t("lado.selfWatch.perDay", { value });

	const repos = repositories.data ?? [];
	const repositoryOptions: SettingsOption<string>[] = [
		...(draft.repository === "" ? [{ value: "", label: t("lado.selfWatch.repositoryDefault") }] : []),
		...repos.map((repository) => ({ value: repository.ref, label: repository.name })),
	];
	const termCount = draft.redactTerms.split("\n").filter((line) => line.trim() !== "").length;

	return (
		<>
			{!view.ladoMode ? (
				<p className="settings-content-row text-caption leading-4 text-[var(--color-status-needs-you)]" role="status" data-testid="lado-self-watch-mode-off">
					{t("lado.selfWatch.modeOff")}
				</p>
			) : null}
			{takenBy ? (
				<p className="settings-content-row text-caption leading-4 text-[var(--color-status-needs-you)]" role="status" data-testid="lado-self-watch-taken">
					{t("lado.selfWatch.takenBy", { project: takenBy })}
				</p>
			) : null}
			<SettingsRow label={t("lado.selfWatch.enabled")} description={t("lado.selfWatch.enabledHint")}>
				<Switch
					aria-label={t("lado.selfWatch.enabled")}
					checked={draft.enabled}
					disabled={busy || (takenBy !== "" && !draft.enabled)}
					onCheckedChange={(on) => set("enabled", on)}
				/>
			</SettingsRow>
			{ladoSelfWatchSources.map((source) => (
				<SettingsRow key={source} label={t(ladoSelfSourceKeys[source])} description={t(ladoSelfSourceHintKeys[source])}>
					<Switch
						aria-label={t(ladoSelfSourceKeys[source])}
						checked={draft.sources.includes(source)}
						disabled={busy}
						onCheckedChange={(on) => toggleSource(source, on)}
					/>
				</SettingsRow>
			))}
			{draft.enabled && draft.sources.length === 0 ? (
				<p className="settings-content-row text-caption leading-4 text-[var(--color-status-needs-you)]" role="status" data-testid="lado-self-watch-no-sources">
					{t("lado.selfWatch.sourcesEmpty")}
				</p>
			) : null}
			{repos.length > 1 ? (
				<SettingsRow label={t("lado.selfWatch.repository")} description={t("lado.selfWatch.repositoryHint")}>
					<SettingsOptionMenu
						aria-label={t("lado.selfWatch.repository")}
						value={draft.repository}
						options={repositoryOptions}
						disabled={busy}
						onChange={(value) => set("repository", value)}
					/>
				</SettingsRow>
			) : null}
			{numberRow("errorMinCount", t("lado.selfWatch.errorMinCountHint"), plain)}
			{numberRow("warnMinCount", t("lado.selfWatch.warnMinCountHint"), plain)}
			{numberRow("dailyIssueCap", t("lado.selfWatch.dailyIssueCapHint"), perDay)}
			{numberRow("analysisDailyCap", t("lado.selfWatch.analysisDailyCapHint"), perDay)}
			{numberRow("analysisTimeoutMinutes", t("lado.selfWatch.analysisTimeoutMinutesHint"), (value) => t("lado.selfWatch.minutes", { value }))}
			<SettingsRow label={t("lado.selfWatch.autoPlan")} description={t("lado.selfWatch.autoPlanHint")}>
				<Switch aria-label={t("lado.selfWatch.autoPlan")} checked={draft.autoPlan} disabled={busy} onCheckedChange={(on) => set("autoPlan", on)} />
			</SettingsRow>
			{numberRow("autoPlanDailyCap", t("lado.selfWatch.autoPlanDailyCapHint"), perDay, !draft.autoPlan)}
			<div className="settings-content-row">
				<label className="flex flex-col gap-1">
					<span className="settings-field-label">{t("lado.selfWatch.redactTerms")}</span>
					<span className="text-caption leading-4 text-settings-muted">
						{t("lado.selfWatch.redactTermsHint", { max: LADO_SELF_MAX_REDACT_TERMS })}
					</span>
					{/* The textarea takes its font from here (the app's form reset). */}
					<span className="font-mono">
						<textarea
							value={draft.redactTerms}
							rows={3}
							spellCheck={false}
							autoComplete="off"
							disabled={busy}
							data-testid="lado-self-watch-redact-terms"
							onChange={(event) => set("redactTerms", event.target.value)}
							className="settings-field-control min-h-(--size-textarea-min) resize-y overflow-y-auto rounded-md! py-2"
						/>
					</span>
					{termCount > LADO_SELF_MAX_REDACT_TERMS ? (
						<span className="text-caption leading-4 text-error" role="alert">
							{t("lado.selfWatch.redactTermsTooMany", { max: LADO_SELF_MAX_REDACT_TERMS })}
						</span>
					) : null}
				</label>
			</div>
			<div className="settings-content-row flex flex-col gap-1.5">
				<div className="flex items-center justify-end gap-3">
					{dirty ? <span className="text-caption leading-4 text-settings-muted">{t("lado.selfWatch.unsaved")}</span> : null}
					<Button type="button" size="sm" disabled={busy || !dirty} data-testid="lado-self-watch-save" onClick={save}>
						<span className="text-control">{busy ? t("lado.selfWatch.saving") : t("lado.selfWatch.save")}</span>
					</Button>
				</div>
				{update.error ? (
					<p role="alert" className="text-caption leading-4 text-error">
						{ladoSelfWatchErrorText(t, update.error)}
					</p>
				) : null}
			</div>
			<SettingsRow label={t("lado.selfWatch.today")}>
				<span className="text-control tabular-nums text-settings-muted" data-testid="lado-self-watch-today">
					{t("lado.selfWatch.todayCounts", {
						issues: view.today.issues,
						issueCap: view.settings.dailyIssueCap,
						analyses: view.today.analyses,
						analysisCap: view.settings.analysisDailyCap,
						plans: view.today.plans,
						planCap: view.settings.autoPlanDailyCap,
					})}
				</span>
			</SettingsRow>
			<Incidents projectId={projectId} incidents={view.incidents} />
		</>
	);
}

/** The incidents, those that need a look first; each can be ignored or taken back. */
function Incidents({ projectId, incidents }: { projectId: string; incidents: readonly LadoSelfIncident[] }) {
	const { t } = useTranslation();
	const setIgnored = useSetLadoSelfIncidentIgnored(projectId);
	// The tasks give a filed or linked incident's issue its link.
	const withTask = incidents.some((incident) => incident.taskId || incident.linkedTaskId);
	const tasks = useLadoTasks(projectId, withTask);
	const issueURL = (taskId: string | undefined) => (taskId ? tasks.data?.find((task) => task.id === taskId)?.issue.url : undefined);
	const ordered = ladoSelfIncidentsOrdered(incidents);
	return (
		<div className="settings-content-row flex flex-col gap-1.5" data-testid="lado-self-watch-incidents">
			<span className="text-sm font-medium text-settings-label">{t("lado.selfWatch.incidents")}</span>
			{ordered.length === 0 ? (
				<p className="text-caption leading-4 text-settings-muted">{t("lado.selfWatch.incidentsEmpty")}</p>
			) : (
				<ul className="flex flex-col divide-y divide-[var(--color-border-settings-dialog)]">
					{ordered.map((incident) => {
						const issueRef = incident.issueRef || incident.duplicateOf || "";
						const url = issueURL(incident.taskId || incident.linkedTaskId);
						const issue = issueRef ? ladoSelfIssueText(issueRef) : "";
						return (
							<li
								key={incident.id}
								className="flex min-w-0 items-center gap-2 py-1.5 text-control"
								data-testid="lado-self-watch-incident"
								data-state={incident.state}
							>
								<div className="flex min-w-0 flex-1 flex-col gap-0.5">
									<span className="min-w-0 truncate font-mono text-settings-label" title={incident.location || incident.kind}>
										{incident.kind}
									</span>
									<span className="flex min-w-0 flex-wrap items-center gap-x-1.5 text-caption leading-4 text-settings-muted">
										<span>{t(ladoSelfSourceKeys[incident.source])}</span>
										<span aria-hidden="true">·</span>
										<span className="tabular-nums">{t("lado.selfWatch.occurrences", { value: incident.count })}</span>
										<span aria-hidden="true">·</span>
										<span data-testid="lado-self-watch-incident-state">{ladoSelfStateText(t, incident)}</span>
										{issue ? (
											<>
												<span aria-hidden="true">·</span>
												{url ? (
													<ProductExternalLink
														href={url}
														ariaLabel={t("lado.selfWatch.openIssue", { issue })}
														className="truncate font-mono hover:text-settings-label"
													>
														{issue}
													</ProductExternalLink>
												) : (
													<span className="truncate font-mono" data-testid="lado-self-watch-incident-issue">
														{issue}
													</span>
												)}
											</>
										) : null}
										{incident.upstreamCandidate ? (
											<>
												<span aria-hidden="true">·</span>
												<span>{t("lado.selfWatch.upstreamCandidate")}</span>
											</>
										) : null}
									</span>
								</div>
								<Button
									type="button"
									variant="ghost"
									size="sm"
									className="shrink-0 text-settings-muted hover:text-settings-label"
									disabled={setIgnored.isPending}
									onClick={() => setIgnored.mutate({ incidentId: incident.id, ignored: !incident.ignored })}
								>
									<span className="text-control">{incident.ignored ? t("lado.selfWatch.unignore") : t("lado.selfWatch.ignore")}</span>
								</Button>
							</li>
						);
					})}
				</ul>
			)}
			{setIgnored.isError ? (
				<p className="text-caption leading-4 text-error" role="alert">
					{ladoSelfWatchErrorText(t, setIgnored.error)}
				</p>
			) : null}
		</div>
	);
}
