// LADO fork: Project settings → LADO, the review and verification metrics
// (issue #126, docs/LJY-PRD/TDD.md §5.13). Whether the reviews and the
// verification caught real problems, over a period the card picks: what
// happened to merged PRs (reverted, followed by a fix, clean, not checked),
// what the developer did before the integration approval, whether AO
// reviews asking for changes were followed by a push and how their inline
// comments split by priority, how each verification item's blocks ended,
// and how much parts runs gained by running at once. The daemon computes the
// numbers on each read from LADO's records; the card only shows them.
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useLadoReviewMetrics } from "../../hooks/useLadoReviewMetrics";
import { ladoErrorText } from "../../lib/lado-errors";
import {
	LADO_REVIEW_METRICS_DEFAULT_DAYS,
	LADO_REVIEW_METRICS_PERIODS,
	type LadoReviewMetrics,
	type LadoReviewMetricsMergedItem,
	ladoMetricsCountText,
	ladoMetricsMergedKindKeys,
	ladoMetricsRateText,
	ladoMetricsUnknownReasonKeys,
	ladoMetricsVerifyKindKeys,
} from "../../lib/lado-metrics";
import { SettingsOptionMenu } from "../settings/SettingsOptionMenu";
import { SettingsRow } from "../settings/SettingsRow";
import { SettingsSection } from "../settings/SettingsSection";
import { Badge } from "../ui/badge";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../ui/table";
import { LadoParallelEfficiencySection } from "./LadoParallelEfficiencySection";
import {
	MetricsFigures,
	MetricsGroup,
	MetricsNote,
	MetricsSubheading,
	MetricsTableFrame,
	metricsCellClass,
	metricsHeadClass,
	metricsNumberCellClass,
	metricsNumberHeadClass,
} from "./LadoReviewMetricsCardParts";

const mergedKindVariant = {
	revert: "error",
	fix: "warning",
	unknown: "neutral",
} as const satisfies Record<LadoReviewMetricsMergedItem["kind"], "error" | "warning" | "neutral">;

export function LadoReviewMetricsCard({ projectId }: { projectId: string }) {
	const { t, i18n } = useTranslation();
	const [days, setDays] = useState<number>(LADO_REVIEW_METRICS_DEFAULT_DAYS);
	const metrics = useLadoReviewMetrics(projectId, days);
	const data = metrics.data;
	const time = (iso: string) => new Date(iso).toLocaleString(i18n.language, { dateStyle: "medium", timeStyle: "short" });
	const date = (iso: string) => new Date(iso).toLocaleDateString(i18n.language, { dateStyle: "medium" });
	const periodOptions = LADO_REVIEW_METRICS_PERIODS.map((value) => ({
		value: String(value),
		label: t("lado.reviewMetrics.periodDays", { days: value }),
	}));
	// Until the new period's numbers come, the last period's stay on screen.
	const shown = data && !metrics.isPlaceholderData ? data : undefined;
	const empty = data ? data.beforeIntegration.executions === 0 && data.parallel.partRuns === 0 : false;
	return (
		<SettingsSection title={t("lado.reviewMetrics.title")} grouped testId="lado-review-metrics-card">
			<SettingsRow
				label={t("lado.reviewMetrics.period")}
				description={
					shown ? (
						<span data-testid="lado-review-metrics-period-note">
							{t("lado.reviewMetrics.since", { date: date(shown.since) })}
							{" · "}
							{t("lado.reviewMetrics.computedAt", { time: time(shown.computedAt) })}
						</span>
					) : undefined
				}
			>
				<SettingsOptionMenu
					aria-label={t("lado.reviewMetrics.period")}
					value={String(days)}
					options={periodOptions}
					onChange={(value) => setDays(Number(value))}
				/>
			</SettingsRow>
			{metrics.isPending || metrics.isPlaceholderData ? (
				<p className="settings-content-row text-sm text-settings-muted" role="status">
					{t("common.loading")}
				</p>
			) : null}
			{metrics.isError ? (
				<p className="settings-content-row text-xs text-error" role="alert" data-testid="lado-review-metrics-error">
					{ladoErrorText(t, metrics.error)}
				</p>
			) : null}
			{data?.truncated ? (
				<p className="settings-content-row text-caption leading-4 text-settings-muted" data-testid="lado-review-metrics-truncated">
					{t("lado.reviewMetrics.truncated")}
				</p>
			) : null}
			{data && empty ? (
				<p className="settings-content-row text-sm leading-5 text-settings-muted" data-testid="lado-review-metrics-empty">
					{t("lado.reviewMetrics.empty")}
				</p>
			) : null}
			{data && !empty ? (
				<>
					<MergedGroup data={data} time={time} />
					<BeforeIntegrationGroup data={data} />
					<ReviewGroup data={data} />
					<VerifyGroup data={data} time={time} />
					<LadoParallelEfficiencySection parallel={data.parallel} />
				</>
			) : null}
		</SettingsSection>
	);
}

function MergedGroup({ data, time }: { data: LadoReviewMetrics; time: (iso: string) => string }) {
	const { t, i18n } = useTranslation();
	const count = (value: number) => ladoMetricsCountText(value, i18n.language);
	const merged = data.merged;
	return (
		<MetricsGroup title={t("lado.reviewMetrics.merged.title")} testId="lado-review-metrics-merged">
			<MetricsFigures
				figures={[
					{ label: t("lado.reviewMetrics.merged.total"), value: count(merged.total), testId: "lado-review-metrics-merged-total" },
					{ label: t("lado.reviewMetrics.merged.reverted"), value: count(merged.reverted), testId: "lado-review-metrics-merged-reverted" },
					{ label: t("lado.reviewMetrics.merged.followedByFix"), value: count(merged.followedByFix), testId: "lado-review-metrics-merged-fix" },
					{ label: t("lado.reviewMetrics.merged.clean"), value: count(merged.clean), testId: "lado-review-metrics-merged-clean" },
					{ label: t("lado.reviewMetrics.merged.unknown"), value: count(merged.unknown), testId: "lado-review-metrics-merged-unknown" },
				]}
			/>
			{merged.total === 0 ? <MetricsNote>{t("lado.reviewMetrics.merged.none")}</MetricsNote> : null}
			{merged.bases.length > 0 ? (
				<div className="flex flex-col gap-0.5" data-testid="lado-review-metrics-bases">
					{merged.bases.map((base) => (
						<MetricsNote key={`${base.repo ?? ""}\u0000${base.ref}`} testId="lado-review-metrics-base">
							<span className="font-mono" title={base.tipSha}>
								{t("lado.reviewMetrics.merged.base", {
									ref: base.repo ? `${base.repo}: ${base.ref}` : base.ref,
									time: time(base.tipAt),
								})}
							</span>
						</MetricsNote>
					))}
					<MetricsNote>{t("lado.reviewMetrics.merged.baseNote")}</MetricsNote>
				</div>
			) : null}
			{merged.items.length > 0 ? (
				<>
					<MetricsSubheading>{t("lado.reviewMetrics.merged.items")}</MetricsSubheading>
					<MetricsTableFrame>
						<Table className="text-xs" data-testid="lado-review-metrics-merged-items">
							<TableHeader>
								<TableRow>
									<TableHead className={metricsHeadClass}>{t("lado.reviewMetrics.merged.column.pr")}</TableHead>
									<TableHead className={metricsHeadClass}>{t("lado.reviewMetrics.merged.column.result")}</TableHead>
									<TableHead className={metricsHeadClass}>{t("lado.reviewMetrics.merged.column.commit")}</TableHead>
									<TableHead className={metricsHeadClass}>{t("lado.reviewMetrics.merged.column.detail")}</TableHead>
								</TableRow>
							</TableHeader>
							<TableBody>
								{merged.items.map((item) => {
									const detail = item.subject ?? (item.reason ? t(ladoMetricsUnknownReasonKeys[item.reason]) : "");
									return (
										<TableRow
											key={`${item.prUrl}\u0000${item.kind}`}
											data-testid="lado-review-metrics-merged-item"
											data-kind={item.kind}
										>
											<TableCell className={metricsCellClass}>
												<span className="whitespace-nowrap tabular-nums" title={item.prUrl}>
													{item.repo ? `${item.repo}#${item.prNumber}` : `#${item.prNumber}`}
												</span>
											</TableCell>
											<TableCell className={metricsCellClass}>
												<Badge variant={mergedKindVariant[item.kind]}>{t(ladoMetricsMergedKindKeys[item.kind])}</Badge>
											</TableCell>
											<TableCell className={metricsCellClass}>
												{item.commitSha ? (
													<span className="font-mono" title={item.commitSha}>
														{item.commitSha.slice(0, 7)}
													</span>
												) : null}
											</TableCell>
											<TableCell className={metricsCellClass}>
												<span className="block max-w-80 truncate" title={detail}>
													{detail}
												</span>
											</TableCell>
										</TableRow>
									);
								})}
							</TableBody>
						</Table>
					</MetricsTableFrame>
				</>
			) : null}
		</MetricsGroup>
	);
}

function BeforeIntegrationGroup({ data }: { data: LadoReviewMetrics }) {
	const { t, i18n } = useTranslation();
	const count = (value: number) => ladoMetricsCountText(value, i18n.language);
	const before = data.beforeIntegration;
	return (
		<MetricsGroup title={t("lado.reviewMetrics.before.title")} testId="lado-review-metrics-before">
			<MetricsFigures
				figures={[
					{ label: t("lado.reviewMetrics.before.executions"), value: count(before.executions), testId: "lado-review-metrics-before-executions" },
					{ label: t("lado.reviewMetrics.before.approved"), value: count(before.approved), testId: "lado-review-metrics-before-approved" },
					{ label: t("lado.reviewMetrics.before.merged"), value: count(before.merged), testId: "lado-review-metrics-before-merged" },
					{ label: t("lado.reviewMetrics.before.rejected"), value: count(before.rejected), testId: "lado-review-metrics-before-rejected" },
					{ label: t("lado.reviewMetrics.before.replanned"), value: count(before.replanned), testId: "lado-review-metrics-before-replanned" },
					{ label: t("lado.reviewMetrics.before.relayed"), value: count(before.relayed), testId: "lado-review-metrics-before-relayed" },
				]}
			/>
		</MetricsGroup>
	);
}

function ReviewGroup({ data }: { data: LadoReviewMetrics }) {
	const { t, i18n } = useTranslation();
	const locale = i18n.language;
	const count = (value: number) => ladoMetricsCountText(value, locale);
	const review = data.review;
	const comments = review.comments;
	return (
		<MetricsGroup title={t("lado.reviewMetrics.review.title")} testId="lado-review-metrics-review">
			<MetricsFigures
				className="sm:grid-cols-4"
				figures={[
					{ label: t("lado.reviewMetrics.review.changesRequested"), value: count(review.changesRequested), testId: "lado-review-metrics-review-requested" },
					{ label: t("lado.reviewMetrics.review.followedByPush"), value: count(review.followedByPush), testId: "lado-review-metrics-review-pushed" },
					{
						label: t("lado.reviewMetrics.review.pushRate"),
						value: ladoMetricsRateText(review.followedByPush, review.changesRequested, locale),
						testId: "lado-review-metrics-review-rate",
					},
					{ label: t("lado.reviewMetrics.review.approvedAfter"), value: count(review.approvedAfter), testId: "lado-review-metrics-review-approved" },
				]}
			/>
			<MetricsNote testId="lado-review-metrics-push-note">{t("lado.reviewMetrics.review.pushNote")}</MetricsNote>
			<MetricsSubheading>{t("lado.reviewMetrics.review.comments")}</MetricsSubheading>
			<MetricsFigures
				className="sm:grid-cols-4"
				figures={[
					{ label: t("lado.reviewMetrics.review.priority.p0"), value: count(comments.p0), testId: "lado-review-metrics-comments-p0" },
					{ label: t("lado.reviewMetrics.review.priority.p1"), value: count(comments.p1), testId: "lado-review-metrics-comments-p1" },
					{ label: t("lado.reviewMetrics.review.priority.p2"), value: count(comments.p2), testId: "lado-review-metrics-comments-p2" },
					{ label: t("lado.reviewMetrics.review.priority.untagged"), value: count(comments.untagged), testId: "lado-review-metrics-comments-untagged" },
				]}
			/>
			{comments.approximate ? (
				<MetricsNote testId="lado-review-metrics-approximate">{t("lado.reviewMetrics.review.approximate")}</MetricsNote>
			) : null}
		</MetricsGroup>
	);
}

function VerifyGroup({ data, time }: { data: LadoReviewMetrics; time: (iso: string) => string }) {
	const { t, i18n } = useTranslation();
	const count = (value: number) => ladoMetricsCountText(value, i18n.language);
	// Only the items that blocked in the period; the rest would be rows of zeros.
	const rows = data.verify.filter((row) => row.blocked > 0);
	return (
		<MetricsGroup title={t("lado.reviewMetrics.verify.title")} testId="lado-review-metrics-verify">
			{rows.length === 0 ? (
				<MetricsNote testId="lado-review-metrics-verify-none">{t("lado.reviewMetrics.verify.none")}</MetricsNote>
			) : (
				<MetricsTableFrame>
					<Table className="text-xs" data-testid="lado-review-metrics-verify-table">
						<TableHeader>
							<TableRow>
								<TableHead className={metricsHeadClass}>{t("lado.reviewMetrics.verify.column.kind")}</TableHead>
								<TableHead className={metricsNumberHeadClass}>{t("lado.reviewMetrics.verify.column.blocked")}</TableHead>
								<TableHead className={metricsNumberHeadClass}>{t("lado.reviewMetrics.verify.column.fixed")}</TableHead>
								<TableHead className={metricsNumberHeadClass}>{t("lado.reviewMetrics.verify.column.sameHead")}</TableHead>
								<TableHead className={metricsNumberHeadClass}>{t("lado.reviewMetrics.verify.column.resolvedOffCode")}</TableHead>
								<TableHead className={metricsNumberHeadClass}>{t("lado.reviewMetrics.verify.column.overridden")}</TableHead>
								<TableHead className={metricsNumberHeadClass}>{t("lado.reviewMetrics.verify.column.abandoned")}</TableHead>
								<TableHead className={metricsNumberHeadClass}>{t("lado.reviewMetrics.verify.column.open")}</TableHead>
							</TableRow>
						</TableHeader>
						<TableBody>
							{rows.map((row) => (
								<TableRow key={row.kind} data-testid="lado-review-metrics-verify-row" data-kind={row.kind}>
									<TableCell className={metricsCellClass}>{t(ladoMetricsVerifyKindKeys[row.kind])}</TableCell>
									<TableCell className={metricsNumberCellClass} data-column="blocked">{count(row.blocked)}</TableCell>
									<TableCell className={metricsNumberCellClass} data-column="fixed">{count(row.fixed)}</TableCell>
									<TableCell className={metricsNumberCellClass} data-column="sameHead">{count(row.sameHead)}</TableCell>
									<TableCell className={metricsNumberCellClass} data-column="resolvedOffCode">{count(row.resolvedOffCode)}</TableCell>
									<TableCell className={metricsNumberCellClass} data-column="overridden">{count(row.overridden)}</TableCell>
									<TableCell className={metricsNumberCellClass} data-column="abandoned">{count(row.abandoned)}</TableCell>
									<TableCell className={metricsNumberCellClass} data-column="open">{count(row.open)}</TableCell>
								</TableRow>
							))}
						</TableBody>
					</Table>
				</MetricsTableFrame>
			)}
			<MetricsNote testId="lado-review-metrics-same-head-since">
				{data.sameHeadSince
					? t("lado.reviewMetrics.verify.sameHeadSince", { time: time(data.sameHeadSince) })
					: t("lado.reviewMetrics.verify.sameHeadNone")}
			</MetricsNote>
		</MetricsGroup>
	);
}
