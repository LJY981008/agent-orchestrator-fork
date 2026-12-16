// LADO fork: Settings → Runs → Completion check (issue #122). Before a
// worker's done counts, a separate model judges it against the plan's
// conditions. The mode (off, observe by default, enforce), whether parts are
// judged too and how many verdicts a session gets before LADO stops for the
// developer; every change goes through the desktop app's confirmation, so a
// control shows only what the daemon holds and a cancelled confirmation
// changes nothing. Under them, the observation stats since the mode last
// changed: how many done reports were judged, how many the judge found
// incomplete and how the developer rated those, how long the judges took and
// what they cost. Once observe ran its 14 days, a line asks the developer to
// decide from these stats whether to enforce; LADO never switches by itself.
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useLadoCompletionSettings, useLadoCompletionStats, useUpdateLadoCompletionSettings } from "../../hooks/useLado";
import {
	LADO_COMPLETION_MAX_CHECKS,
	LADO_COMPLETION_MODES,
	ladoSameCompletionSettings,
	type LadoCompletionMode,
	type LadoCompletionSettingsInput,
	type LadoCompletionStats,
} from "../../lib/lado-completion";
import { ladoErrorText } from "../../lib/lado-errors";
import { ladoCostText } from "../../lib/lado-usage";
import { SettingsOptionMenu, type SettingsOption } from "../settings/SettingsOptionMenu";
import { SettingsRow } from "../settings/SettingsRow";
import { SettingsSection } from "../settings/SettingsSection";
import { Switch } from "../ui/switch";
import { ladoDurationText } from "./LadoTaskTimings";

/** The row a change comes from, to put a refusal under it. */
type CompletionSetting = "mode" | "parts" | "maxChecks";

export const ladoCompletionModeKeys = {
	off: "lado.completion.mode.off",
	observe: "lado.completion.mode.observe",
	enforce: "lado.completion.mode.enforce",
} as const satisfies Record<LadoCompletionMode, string>;

const modeHintKeys = {
	off: "lado.completion.modeHint.off",
	observe: "lado.completion.modeHint.observe",
	enforce: "lado.completion.modeHint.enforce",
} as const satisfies Record<LadoCompletionMode, string>;

export function LadoCompletionSettingsCard() {
	const { t, i18n } = useTranslation();
	const settings = useLadoCompletionSettings();
	const update = useUpdateLadoCompletionSettings();
	const [changed, setChanged] = useState<CompletionSetting | null>(null);
	const saved = settings.data;

	const save = (setting: CompletionSetting, change: Partial<LadoCompletionSettingsInput>) => {
		if (!saved || update.isPending) return;
		const current: LadoCompletionSettingsInput = { mode: saved.mode, parts: saved.parts, maxChecks: saved.maxChecks };
		const next = { ...current, ...change };
		if (ladoSameCompletionSettings(current, next)) return;
		setChanged(setting);
		update.mutate(next);
	};

	const failure = (setting: CompletionSetting) =>
		update.isError && changed === setting ? (
			<span role="alert" className="block text-error">
				{ladoErrorText(t, update.error)}
			</span>
		) : undefined;

	const modeOptions: SettingsOption<LadoCompletionMode>[] = LADO_COMPLETION_MODES.map((mode) => ({
		value: mode,
		label: t(ladoCompletionModeKeys[mode]),
	}));
	const maxCheckOptions: SettingsOption<string>[] = LADO_COMPLETION_MAX_CHECKS.map((count) => ({
		value: String(count),
		label: t("lado.completion.maxChecksOption", { count }),
	}));
	const dateText = (value: string) => new Date(value).toLocaleDateString(i18n.language, { dateStyle: "medium" });

	return (
		<SettingsSection
			title={t("lado.completion.title")}
			grouped={Boolean(saved)}
			testId="lado-completion-settings"
			toolbar={
				<p className="px-(--settings-row-inset) pb-(--size-settings-section-inner-gap) text-control leading-4 text-settings-muted">
					{t("lado.completion.note")}
				</p>
			}
		>
			{settings.isPending ? (
				<p className="px-(--settings-row-inset) text-sm text-settings-muted" role="status">
					{t("common.loading")}
				</p>
			) : !saved ? (
				<p className="px-(--settings-row-inset) text-xs text-error" role="alert">
					{ladoErrorText(t, settings.error)}
				</p>
			) : (
				<>
					<SettingsRow
						label={t("lado.completion.mode")}
						description={
							<>
								{t(modeHintKeys[saved.mode])}
								<span className="block" data-testid="lado-completion-mode-since">
									{t("lado.completion.modeSince", { date: dateText(saved.modeSince) })}
								</span>
								{failure("mode")}
							</>
						}
					>
						<SettingsOptionMenu
							aria-label={t("lado.completion.mode")}
							value={saved.mode}
							options={modeOptions}
							disabled={update.isPending}
							onChange={(mode) => save("mode", { mode })}
						/>
					</SettingsRow>
					<SettingsRow
						label={t("lado.completion.parts")}
						description={
							<>
								{t("lado.completion.partsHint")}
								{failure("parts")}
							</>
						}
					>
						{/* With the mode off nothing is judged, so the switch does not count. */}
						<Switch
							aria-label={t("lado.completion.parts")}
							checked={saved.parts}
							disabled={update.isPending || saved.mode === "off"}
							onCheckedChange={(parts) => save("parts", { parts })}
						/>
					</SettingsRow>
					<SettingsRow
						label={t("lado.completion.maxChecks")}
						description={
							<>
								{t("lado.completion.maxChecksHint")}
								{failure("maxChecks")}
							</>
						}
					>
						{/* Only enforce sends verdicts back, so only enforce stops for the developer. */}
						<SettingsOptionMenu
							aria-label={t("lado.completion.maxChecks")}
							value={String(saved.maxChecks)}
							options={maxCheckOptions}
							disabled={update.isPending || saved.mode !== "enforce"}
							onChange={(value) => save("maxChecks", { maxChecks: Number(value) })}
						/>
					</SettingsRow>
					{saved.mode !== "off" ? (
						<CompletionStats
							observationDue={saved.observationDue}
							observationEndsAt={saved.mode === "observe" ? (saved.observationEndsAt ?? undefined) : undefined}
							dateText={dateText}
						/>
					) : null}
				</>
			)}
		</SettingsSection>
	);
}

function CompletionStats({
	observationDue,
	observationEndsAt,
	dateText,
}: {
	observationDue: boolean;
	observationEndsAt?: string;
	dateText: (value: string) => string;
}) {
	const { t } = useTranslation();
	const stats = useLadoCompletionStats();
	return (
		<>
			{observationDue ? (
				<SettingsRow
					label={<span className="text-warning">{t("lado.completion.observationDue")}</span>}
					description={<span data-testid="lado-completion-observation-due">{t("lado.completion.observationDueHint")}</span>}
				/>
			) : null}
			<SettingsRow
				label={t("lado.completion.stats")}
				description={
					stats.isPending ? (
						<span role="status">{t("common.loading")}</span>
					) : stats.isError ? (
						<span role="alert" className="text-error">
							{ladoErrorText(t, stats.error)}
						</span>
					) : (
						<StatsLines
							stats={stats.data}
							observationEndsAt={!observationDue && observationEndsAt ? dateText(observationEndsAt) : undefined}
							since={dateText(stats.data.since)}
						/>
					)
				}
			/>
		</>
	);
}

function StatsLines({ stats, since, observationEndsAt }: { stats: LadoCompletionStats; since: string; observationEndsAt?: string }) {
	const { t, i18n } = useTranslation();
	const locale = i18n.language;
	return (
		<span className="flex flex-col tabular-nums" data-testid="lado-completion-stats">
			<span data-testid="lado-completion-stats-period">
				{observationEndsAt
					? t("lado.completion.statsPeriodUntil", { since, until: observationEndsAt })
					: t("lado.completion.statsPeriod", { since })}
			</span>
			<span data-testid="lado-completion-stats-checks">
				{t("lado.completion.statsChecks", { count: stats.checks, judged: stats.judged, complete: stats.complete, incomplete: stats.incomplete })}
			</span>
			<span data-testid="lado-completion-stats-ratings">
				{t("lado.completion.statsRatings", {
					agree: stats.incompleteAgree,
					disagree: stats.incompleteDisagree,
					unrated: stats.incompleteUnrated,
				})}
			</span>
			{stats.judged > 0 ? (
				<span data-testid="lado-completion-stats-time">
					{t("lado.completion.statsTime", {
						median: ladoDurationText(t, stats.judgeMedianMs),
						max: ladoDurationText(t, stats.judgeMaxMs),
					})}
				</span>
			) : null}
			{stats.pricedChecks > 0 ? (
				<span data-testid="lado-completion-stats-cost">
					{t("lado.completion.statsCost", {
						total: ladoCostText(stats.costNanos, locale),
						average: ladoCostText(stats.costAverageNanos, locale),
						count: stats.pricedChecks,
					})}
				</span>
			) : null}
		</span>
	);
}
