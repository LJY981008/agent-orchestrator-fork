// LADO fork: the review metrics card's fifth group, parallel efficiency
// (issue #126, docs/LJY-PRD/TDD.md §5.11). How much parts runs gained by
// running parts at once: the medians of the runs whose parts all merged, one
// row per phase count, the serial spans of the integration, each part's fixed
// cost, the overlaps that held work back and how many workers ran at once.
// A median over nothing reads as a dash.
import { useTranslation } from "react-i18next";
import {
	type LadoReviewMetricsParallel,
	type LadoReviewMetricsSpan,
	LADO_METRICS_NONE,
	ladoMetricsCountText,
	ladoMetricsDurationText,
	ladoMetricsMultiplierText,
	ladoMetricsShareText,
	ladoMetricsSpanText,
} from "../../lib/lado-metrics";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../ui/table";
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

const serialKeys = {
	integrationToPr: "lado.reviewMetrics.parallel.serial.integrationToPr",
	prToVerified: "lado.reviewMetrics.parallel.serial.prToVerified",
	verifiedToApproval: "lado.reviewMetrics.parallel.serial.verifiedToApproval",
} as const satisfies Record<keyof LadoReviewMetricsParallel["serial"], string>;

const perPartKeys = {
	spawnToFirstSignal: "lado.reviewMetrics.parallel.perPart.spawnToFirstSignal",
	doneToMerged: "lado.reviewMetrics.parallel.perPart.doneToMerged",
} as const satisfies Record<keyof LadoReviewMetricsParallel["perPart"], string>;

export function LadoParallelEfficiencySection({ parallel }: { parallel: LadoReviewMetricsParallel }) {
	const { t, i18n } = useTranslation();
	const locale = i18n.language;
	const count = (value: number) => ladoMetricsCountText(value, locale);
	// The medians are over the complete runs; none reads as a dash.
	const complete = parallel.completeRuns;
	const concurrency = parallel.concurrency;
	const overlap = parallel.overlap;
	return (
		<MetricsGroup title={t("lado.reviewMetrics.parallel.title")} testId="lado-review-metrics-parallel">
			{parallel.partRuns === 0 ? (
				<MetricsNote testId="lado-review-metrics-parallel-none">{t("lado.reviewMetrics.parallel.none")}</MetricsNote>
			) : null}
			<MetricsFigures
				figures={[
					{ label: t("lado.reviewMetrics.parallel.partRuns"), value: count(parallel.partRuns), testId: "lado-review-metrics-parallel-part-runs" },
					{ label: t("lado.reviewMetrics.parallel.completeRuns"), value: count(complete), testId: "lado-review-metrics-parallel-complete-runs" },
					{
						label: t("lado.reviewMetrics.parallel.medianWall"),
						value: ladoMetricsDurationText(t, parallel.medianWallMs, complete),
						testId: "lado-review-metrics-parallel-wall",
					},
					{
						label: t("lado.reviewMetrics.parallel.medianWork"),
						value: ladoMetricsDurationText(t, parallel.medianWorkMs, complete),
						testId: "lado-review-metrics-parallel-work",
					},
					{
						label: t("lado.reviewMetrics.parallel.multiplier"),
						value: ladoMetricsMultiplierText(parallel.medianMultiplier, locale, complete),
						testId: "lado-review-metrics-parallel-multiplier",
					},
					{
						label: t("lado.reviewMetrics.parallel.partsShare"),
						value: ladoMetricsShareText(parallel.medianPartsShare, locale, complete),
						testId: "lado-review-metrics-parallel-parts-share",
					},
					{
						label: t("lado.reviewMetrics.parallel.overallMultiplier"),
						value: ladoMetricsMultiplierText(parallel.medianOverallMultiplier, locale, complete),
						testId: "lado-review-metrics-parallel-overall",
					},
				]}
			/>
			<MetricsNote>{t("lado.reviewMetrics.parallel.medianNote")}</MetricsNote>

			<MetricsSubheading>{t("lado.reviewMetrics.parallel.byPhases.title")}</MetricsSubheading>
			<MetricsTableFrame>
				<Table className="text-xs" data-testid="lado-review-metrics-phases">
					<TableHeader>
						<TableRow>
							<TableHead className={metricsHeadClass}>{t("lado.reviewMetrics.parallel.column.phases")}</TableHead>
							<TableHead className={metricsNumberHeadClass}>{t("lado.reviewMetrics.parallel.column.runs")}</TableHead>
							<TableHead className={metricsNumberHeadClass}>{t("lado.reviewMetrics.parallel.column.parts")}</TableHead>
							<TableHead className={metricsNumberHeadClass}>{t("lado.reviewMetrics.parallel.column.wall")}</TableHead>
							<TableHead className={metricsNumberHeadClass}>{t("lado.reviewMetrics.parallel.column.multiplier")}</TableHead>
						</TableRow>
					</TableHeader>
					<TableBody>
						{parallel.byPhases.map((bucket) => (
							<TableRow key={bucket.phases} data-testid="lado-review-metrics-phase" data-phases={bucket.phases}>
								<TableCell className={metricsCellClass}>{bucket.phases}</TableCell>
								<TableCell className={metricsNumberCellClass}>{count(bucket.runs)}</TableCell>
								<TableCell className={metricsNumberCellClass}>{bucket.runs === 0 ? LADO_METRICS_NONE : count(bucket.medianParts)}</TableCell>
								<TableCell className={metricsNumberCellClass}>{ladoMetricsDurationText(t, bucket.medianWallMs, bucket.runs)}</TableCell>
								<TableCell className={metricsNumberCellClass}>{ladoMetricsMultiplierText(bucket.medianMultiplier, locale, bucket.runs)}</TableCell>
							</TableRow>
						))}
					</TableBody>
				</Table>
			</MetricsTableFrame>

			<MetricsSubheading>{t("lado.reviewMetrics.parallel.serial.title")}</MetricsSubheading>
			<SpanTable
				testId="lado-review-metrics-serial"
				rows={(Object.keys(serialKeys) as Array<keyof typeof serialKeys>).map((key) => ({
					key,
					label: t(serialKeys[key]),
					span: parallel.serial[key],
				}))}
			/>
			<MetricsNote>{t("lado.reviewMetrics.parallel.serial.note")}</MetricsNote>

			<MetricsSubheading>{t("lado.reviewMetrics.parallel.perPart.title")}</MetricsSubheading>
			<SpanTable
				testId="lado-review-metrics-per-part"
				rows={(Object.keys(perPartKeys) as Array<keyof typeof perPartKeys>).map((key) => ({
					key,
					label: t(perPartKeys[key]),
					span: parallel.perPart[key],
				}))}
			/>

			<MetricsSubheading>{t("lado.reviewMetrics.parallel.overlap.title")}</MetricsSubheading>
			<MetricsFigures
				figures={[
					{ label: t("lado.reviewMetrics.parallel.overlap.approvalsRevoked"), value: count(overlap.approvalsRevoked), testId: "lado-review-metrics-overlap-revoked" },
					{ label: t("lado.reviewMetrics.parallel.overlap.siblingsRevoked"), value: count(overlap.siblingsRevoked), testId: "lado-review-metrics-overlap-siblings" },
					{ label: t("lado.reviewMetrics.parallel.overlap.baseOverlapBlocks"), value: count(overlap.baseOverlapBlocks), testId: "lado-review-metrics-overlap-blocks" },
					{ label: t("lado.reviewMetrics.parallel.overlap.waitingTasksNow"), value: count(overlap.waitingTasksNow), testId: "lado-review-metrics-overlap-tasks" },
					{ label: t("lado.reviewMetrics.parallel.overlap.waitingPartsNow"), value: count(overlap.waitingPartsNow), testId: "lado-review-metrics-overlap-parts" },
				]}
			/>
			<MetricsNote testId="lado-review-metrics-overlap-note">{t("lado.reviewMetrics.parallel.overlap.note")}</MetricsNote>

			<MetricsSubheading>{t("lado.reviewMetrics.parallel.concurrency.title")}</MetricsSubheading>
			<MetricsFigures
				className="sm:grid-cols-4"
				figures={[
					{
						label: t("lado.reviewMetrics.parallel.concurrency.avgWorkers"),
						value:
							concurrency.workers === 0
								? LADO_METRICS_NONE
								: new Intl.NumberFormat(locale, { maximumFractionDigits: 2 }).format(concurrency.avgWorkers),
						testId: "lado-review-metrics-concurrency-avg",
					},
					{
						label: t("lado.reviewMetrics.parallel.concurrency.peakWorkers"),
						value: concurrency.workers === 0 ? LADO_METRICS_NONE : count(concurrency.peakWorkers),
						testId: "lado-review-metrics-concurrency-peak",
					},
					{ label: t("lado.reviewMetrics.parallel.concurrency.workers"), value: count(concurrency.workers), testId: "lado-review-metrics-concurrency-workers" },
					{ label: t("lado.reviewMetrics.parallel.concurrency.unknownEnd"), value: count(concurrency.unknownEnd), testId: "lado-review-metrics-concurrency-unknown" },
				]}
			/>
			<MetricsNote>{t("lado.reviewMetrics.parallel.concurrency.note")}</MetricsNote>
			{concurrency.unknownEnd > 0 ? (
				<MetricsNote testId="lado-review-metrics-unknown-end-note">{t("lado.reviewMetrics.parallel.concurrency.unknownEndNote")}</MetricsNote>
			) : null}
		</MetricsGroup>
	);
}

/** A span's median and how many spans it is over, one row each. */
function SpanTable({ rows, testId }: { rows: Array<{ key: string; label: string; span: LadoReviewMetricsSpan }>; testId: string }) {
	const { t, i18n } = useTranslation();
	return (
		<MetricsTableFrame>
			<Table className="text-xs" data-testid={testId}>
				<TableHeader>
					<TableRow>
						<TableHead className={metricsHeadClass}>{t("lado.reviewMetrics.parallel.column.span")}</TableHead>
						<TableHead className={metricsNumberHeadClass}>{t("lado.reviewMetrics.parallel.column.median")}</TableHead>
						<TableHead className={metricsNumberHeadClass}>{t("lado.reviewMetrics.parallel.column.count")}</TableHead>
					</TableRow>
				</TableHeader>
				<TableBody>
					{rows.map((row) => (
						<TableRow key={row.key} data-testid="lado-review-metrics-span" data-span={row.key}>
							<TableCell className={metricsCellClass}>{row.label}</TableCell>
							<TableCell className={metricsNumberCellClass}>{ladoMetricsSpanText(t, row.span)}</TableCell>
							<TableCell className={metricsNumberCellClass}>{ladoMetricsCountText(row.span.count, i18n.language)}</TableCell>
						</TableRow>
					))}
				</TableBody>
			</Table>
		</MetricsTableFrame>
	);
}
