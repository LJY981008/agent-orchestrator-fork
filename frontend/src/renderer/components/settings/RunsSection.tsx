// LADO fork: Settings → Runs (docs/LJY-PRD/TDD.md §5.3, §5.4). How many
// approved tasks of LADO projects run at once, how many LADO workers run at
// once (a task split into parts runs several), how long one may run, and
// whether queued work waits while memory is tight or the disk is low; then, in their own card, how many plan
// requests run their plan workers at once and when a small plan skips its
// review (§5.1). A change saves at once, all values together; each project
// also has its own cap (Project settings → LADO). Then the completion check
// (issue #122): its mode, whether parts are judged, its verdict cap and its
// observation stats. Then the global model and
// effort of each LADO stage's workers (issue #103) and last the worker
// watch's global defaults (issue #42); a project can override both. The
// worker CPU cap and the heavy runs at once (issue #257) each offer
// automatic, off or a number.
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useLadoDispatchSettings, useUpdateLadoDispatchSettings } from "../../hooks/useLado";
import { LADO_HEAVY_AUTO, LADO_MAX_HEAVY_RUNS, LADO_MAX_WORKER_CPU_LIMIT, type LadoDispatchSettings, type LadoRunMinutes } from "../../lib/lado";
import { ladoErrorText } from "../../lib/lado-errors";
import { LadoCompletionSettingsCard } from "../lado/LadoCompletionSettingsCard";
import { LadoPlanReviewPatternsDialog } from "../lado/LadoPlanReviewPatternsDialog";
import { LadoStageAgentsCard } from "../lado/LadoStageAgentsCard";
import { LadoWatchSettingsCard } from "../lado/LadoWatchSettingsCard";
import { Button } from "../ui/button";
import { Switch } from "../ui/switch";
import { SettingsOptionMenu, type SettingsOption } from "./SettingsOptionMenu";
import { SettingsRow } from "./SettingsRow";
import { SettingsSection } from "./SettingsSection";

/** The caps on concurrent runs the daemon accepts, overall and per project: 1 to 8. */
export const ladoConcurrentRunOptions: SettingsOption<string>[] = Array.from({ length: 8 }, (_, index) => {
	const value = String(index + 1);
	return { value, label: value };
});

/** The caps on concurrent LADO workers the daemon accepts: 1 to 12. */
const workerOptions: SettingsOption<string>[] = Array.from({ length: 12 }, (_, index) => {
	const value = String(index + 1);
	return { value, label: value };
});

/** The worker CPU caps on offer, in cores, up to the daemon's highest. */
const cpuLimitChoices = [1, 2, 3, 4, 5, 6, 7, 8, 10, 12, 16, 24, 32, 48, LADO_MAX_WORKER_CPU_LIMIT];

/** The heavy runs at once on offer: 1 to 8. */
const heavyRunChoices = Array.from({ length: LADO_MAX_HEAVY_RUNS }, (_, index) => index + 1);

/** The free disk thresholds on offer, in gigabytes. */
const diskChoices = [5, 10, 20, 50, 100];

/** The maximum run times on offer, in minutes; 0 means no limit. */
const runMinuteChoices: readonly LadoRunMinutes[] = [0, 60, 120, 240, 480, 720, 1440];

/** The affected paths a plan may name and skip its review: 1 to 20. */
const reviewMaxPathChoices = Array.from({ length: 20 }, (_, index) => index + 1);

/** The values a change sends, all of them every time. */
type RunsValues = Pick<
	LadoDispatchSettings,
	"maxConcurrent" | "maxRunMinutes" | "holdOnMemoryTight" | "maxPlanWorkers" | "planReview" | "maxWorkers" | "holdOnDiskLow" | "minFreeDiskGb" | "lowerWorkerPriority" | "workerCpuLimit" | "maxHeavyRuns"
>;

/** The row a change comes from, to put a refusal under it. */
type RunsSetting =
	| "maxConcurrent"
	| "maxWorkers"
	| "maxRunMinutes"
	| "holdOnMemoryTight"
	| "holdOnDiskLow"
	| "minFreeDiskGb"
	| "lowerWorkerPriority"
	| "workerCpuLimit"
	| "maxHeavyRuns"
	| "maxPlanWorkers"
	| "reviewSkip"
	| "reviewMaxPaths";

export function RunsSection({ titleHidden }: { titleHidden?: boolean }) {
	const { t } = useTranslation();
	const settings = useLadoDispatchSettings();
	const update = useUpdateLadoDispatchSettings();
	// The row whose change failed shows the daemon's answer under it.
	const [changed, setChanged] = useState<RunsSetting | null>(null);
	// The values a change sends, shown while it saves.
	const [sending, setSending] = useState<RunsValues | null>(null);
	// Each opening mounts the patterns dialog again, from the saved patterns.
	const [patterns, setPatterns] = useState({ key: 0, open: false });
	const saved = settings.data;
	// A change shows while it saves; a failed save falls back to the saved values.
	const shown: RunsValues | undefined = update.isPending && sending ? sending : saved;

	const save = (setting: RunsSetting, change: Partial<RunsValues>) => {
		if (!saved || update.isPending) return;
		const current: RunsValues = {
			maxConcurrent: saved.maxConcurrent,
			maxRunMinutes: saved.maxRunMinutes,
			holdOnMemoryTight: saved.holdOnMemoryTight,
			maxPlanWorkers: saved.maxPlanWorkers,
			planReview: saved.planReview,
			maxWorkers: saved.maxWorkers,
			holdOnDiskLow: saved.holdOnDiskLow,
			minFreeDiskGb: saved.minFreeDiskGb,
			lowerWorkerPriority: saved.lowerWorkerPriority,
			workerCpuLimit: saved.workerCpuLimit,
			maxHeavyRuns: saved.maxHeavyRuns,
		};
		const next = { ...current, ...change };
		if (JSON.stringify(next) === JSON.stringify(current)) return;
		setChanged(setting);
		setSending(next);
		update.mutate(next);
	};

	const failure = (setting: RunsSetting) =>
		update.isError && changed === setting ? (
			<span role="alert" className="block text-error">
				{ladoErrorText(t, update.error)}
			</span>
		) : undefined;

	const runTimeOptions: SettingsOption<string>[] = runMinuteChoices.map((minutes) => ({
		value: String(minutes),
		label: minutes === 0 ? t("lado.runs.maxRunTimeOff") : t("lado.runs.hours", { count: minutes / 60 }),
	}));

	// A threshold set outside the menu's choices still shows as itself.
	const diskOptions: SettingsOption<string>[] = [...new Set([...diskChoices, shown?.minFreeDiskGb ?? 10])]
		.sort((a, b) => a - b)
		.map((gb) => ({ value: String(gb), label: t("lado.runs.diskGb", { gb }) }));

	// Automatic shows what it means on this computer; a cap set outside the
	// menu's choices still shows as itself.
	const heavyOptions = (choices: number[], current: number | undefined, auto: number | undefined): SettingsOption<string>[] => [
		{ value: String(LADO_HEAVY_AUTO), label: t("lado.runs.heavyAuto", { value: auto ?? "" }) },
		{ value: "0", label: t("lado.runs.heavyOff") },
		...[...new Set([...choices, ...(current !== undefined && current > 0 ? [current] : [])])]
			.sort((a, b) => a - b)
			.map((value) => ({ value: String(value), label: String(value) })),
	];
	const cpuLimitOptions = heavyOptions(cpuLimitChoices, shown?.workerCpuLimit, saved?.autoWorkerCpuLimit);
	const heavyRunOptions = heavyOptions(heavyRunChoices, shown?.maxHeavyRuns, saved?.autoMaxHeavyRuns);

	const reviewMaxPathOptions: SettingsOption<string>[] = reviewMaxPathChoices.map((limit) => ({
		value: String(limit),
		label: t("lado.runs.reviewSkipMaxPathsOption", { limit }),
	}));

	return (
		<>
			<SettingsSection
				title={t("lado.runs.title")}
				sectionId="runs"
				titleHidden={titleHidden}
				grouped={Boolean(shown)}
				toolbar={
					<p className="px-(--settings-row-inset) pb-(--size-settings-section-inner-gap) text-control leading-4 text-settings-muted">
						{t("lado.runs.note")}
					</p>
				}
			>
				{settings.isPending ? (
					<p className="px-(--settings-row-inset) text-sm text-settings-muted" role="status">
						{t("common.loading")}
					</p>
				) : !shown ? (
					<p className="px-(--settings-row-inset) text-xs text-error" role="alert">
						{ladoErrorText(t, settings.error)}
					</p>
				) : (
					<>
						<SettingsRow label={t("lado.runs.maxConcurrent")} description={failure("maxConcurrent")}>
							<SettingsOptionMenu
								aria-label={t("lado.runs.maxConcurrent")}
								value={String(shown.maxConcurrent)}
								options={ladoConcurrentRunOptions}
								disabled={update.isPending}
								onChange={(value) => save("maxConcurrent", { maxConcurrent: Number(value) })}
							/>
						</SettingsRow>
						<SettingsRow
							label={t("lado.runs.maxWorkers")}
							description={
								<>
									{t("lado.runs.maxWorkersHint")}
									{failure("maxWorkers")}
								</>
							}
						>
							<SettingsOptionMenu
								aria-label={t("lado.runs.maxWorkers")}
								value={String(shown.maxWorkers)}
								options={workerOptions}
								disabled={update.isPending}
								onChange={(value) => save("maxWorkers", { maxWorkers: Number(value) })}
							/>
						</SettingsRow>
						<SettingsRow label={t("lado.runs.maxRunTime")} description={failure("maxRunMinutes")}>
							<SettingsOptionMenu
								aria-label={t("lado.runs.maxRunTime")}
								value={String(shown.maxRunMinutes)}
								options={runTimeOptions}
								disabled={update.isPending}
								onChange={(value) => {
									const minutes = runMinuteChoices.find((choice) => String(choice) === value);
									if (minutes !== undefined) save("maxRunMinutes", { maxRunMinutes: minutes });
								}}
							/>
						</SettingsRow>
						<SettingsRow
							label={t("lado.runs.holdOnMemoryTight")}
							description={
								<>
									{t("lado.runs.holdOnMemoryTightHint")}
									{failure("holdOnMemoryTight")}
								</>
							}
						>
							<Switch
								aria-label={t("lado.runs.holdOnMemoryTight")}
								checked={shown.holdOnMemoryTight}
								disabled={update.isPending}
								onCheckedChange={(on) => save("holdOnMemoryTight", { holdOnMemoryTight: on })}
							/>
						</SettingsRow>
						<SettingsRow
							label={t("lado.runs.holdOnDiskLow")}
							description={
								<>
									{t("lado.runs.holdOnDiskLowHint")}
									{failure("holdOnDiskLow")}
								</>
							}
						>
							<Switch
								aria-label={t("lado.runs.holdOnDiskLow")}
								checked={shown.holdOnDiskLow}
								disabled={update.isPending}
								onCheckedChange={(on) => save("holdOnDiskLow", { holdOnDiskLow: on })}
							/>
						</SettingsRow>
						<SettingsRow label={t("lado.runs.minFreeDisk")} description={failure("minFreeDiskGb")}>
							{/* Without the wait the threshold does not count. */}
							<SettingsOptionMenu
								aria-label={t("lado.runs.minFreeDisk")}
								value={String(shown.minFreeDiskGb)}
								options={diskOptions}
								disabled={update.isPending || !shown.holdOnDiskLow}
								onChange={(value) => save("minFreeDiskGb", { minFreeDiskGb: Number(value) })}
							/>
						</SettingsRow>
						<SettingsRow
							label={t("lado.runs.lowerWorkerPriority")}
							description={
								<>
									{t("lado.runs.lowerWorkerPriorityHint")}
									{failure("lowerWorkerPriority")}
								</>
							}
						>
							<Switch
								aria-label={t("lado.runs.lowerWorkerPriority")}
								checked={shown.lowerWorkerPriority}
								disabled={update.isPending}
								onCheckedChange={(on) => save("lowerWorkerPriority", { lowerWorkerPriority: on })}
							/>
						</SettingsRow>
						<SettingsRow
							label={t("lado.runs.workerCpuLimit")}
							description={
								<>
									{t("lado.runs.workerCpuLimitHint")}
									{failure("workerCpuLimit")}
								</>
							}
						>
							<SettingsOptionMenu
								aria-label={t("lado.runs.workerCpuLimit")}
								value={String(shown.workerCpuLimit)}
								options={cpuLimitOptions}
								disabled={update.isPending}
								onChange={(value) => save("workerCpuLimit", { workerCpuLimit: Number(value) })}
							/>
						</SettingsRow>
						<SettingsRow
							label={t("lado.runs.maxHeavyRuns")}
							description={
								<>
									{t("lado.runs.maxHeavyRunsHint")}
									{failure("maxHeavyRuns")}
								</>
							}
						>
							<SettingsOptionMenu
								aria-label={t("lado.runs.maxHeavyRuns")}
								value={String(shown.maxHeavyRuns)}
								options={heavyRunOptions}
								disabled={update.isPending}
								onChange={(value) => save("maxHeavyRuns", { maxHeavyRuns: Number(value) })}
							/>
						</SettingsRow>
					</>
				)}
			</SettingsSection>
			{shown && saved ? (
				<SettingsSection title={t("lado.runs.planWorkers")} grouped testId="lado-plan-worker-settings">
					<SettingsRow
						label={t("lado.runs.maxPlanWorkers")}
						description={
							<>
								{t("lado.runs.maxPlanWorkersHint")}
								{failure("maxPlanWorkers")}
							</>
						}
					>
						<SettingsOptionMenu
							aria-label={t("lado.runs.maxPlanWorkers")}
							value={String(shown.maxPlanWorkers)}
							options={ladoConcurrentRunOptions}
							disabled={update.isPending}
							onChange={(value) => save("maxPlanWorkers", { maxPlanWorkers: Number(value) })}
						/>
					</SettingsRow>
					<SettingsRow
						label={t("lado.runs.reviewSkip")}
						description={
							<>
								{t("lado.runs.reviewSkipHint")}
								{failure("reviewSkip")}
							</>
						}
					>
						<Switch
							aria-label={t("lado.runs.reviewSkip")}
							checked={shown.planReview.skip}
							disabled={update.isPending}
							onCheckedChange={(skip) => save("reviewSkip", { planReview: { ...saved.planReview, skip } })}
						/>
					</SettingsRow>
					<SettingsRow label={t("lado.runs.reviewSkipMaxPaths")} description={failure("reviewMaxPaths")}>
						{/* Without the skip every draft is reviewed, so the size does not count. */}
						<SettingsOptionMenu
							aria-label={t("lado.runs.reviewSkipMaxPaths")}
							value={String(shown.planReview.maxPaths)}
							options={reviewMaxPathOptions}
							disabled={update.isPending || !shown.planReview.skip}
							onChange={(value) => save("reviewMaxPaths", { planReview: { ...saved.planReview, maxPaths: Number(value) } })}
						/>
					</SettingsRow>
					<SettingsRow label={t("lado.runs.reviewPatterns")} description={t("lado.runs.reviewPatternsHint")}>
						<Button
							type="button"
							variant="ghost"
							size="sm"
							aria-label={t("lado.runs.reviewPatterns")}
							className="text-settings-muted hover:text-settings-label"
							disabled={update.isPending || !shown.planReview.skip}
							onClick={() => setPatterns((current) => ({ key: current.key + 1, open: true }))}
						>
							<span className="text-sm">{t("lado.runs.reviewPatternsEdit")}</span>
						</Button>
					</SettingsRow>
				</SettingsSection>
			) : null}
			<LadoCompletionSettingsCard />
			<LadoStageAgentsCard />
			<LadoWatchSettingsCard />
			{saved ? (
				<LadoPlanReviewPatternsDialog
					key={`patterns-${patterns.key}`}
					open={patterns.open}
					settings={saved}
					onOpenChange={(open) => setPatterns((current) => ({ ...current, open }))}
				/>
			) : null}
		</>
	);
}
