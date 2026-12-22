// LADO fork: the pieces the review metrics card (issue #126) and its parallel
// efficiency group share: a group of the card under its own heading, a grid
// of labelled figures, a muted note and the frame of a small table.
import type { ReactNode } from "react";
import { cn } from "../../lib/utils";

/** One group of the card: a direct child of the grouped settings card. */
export function MetricsGroup({ title, testId, children }: { title: string; testId: string; children: ReactNode }) {
	return (
		<section className="settings-content-row flex flex-col gap-2" aria-label={title} data-testid={testId}>
			<h3 className="text-xs font-semibold text-foreground">{title}</h3>
			{children}
		</section>
	);
}

/** A sub-heading inside a group. */
export function MetricsSubheading({ children }: { children: ReactNode }) {
	return <h4 className="pt-1 text-caption font-medium text-muted-foreground">{children}</h4>;
}

export type MetricsFigure = { label: string; value: string; testId: string };

/** Labelled figures in a grid; the label and the number sit apart. */
export function MetricsFigures({ figures, className }: { figures: MetricsFigure[]; className?: string }) {
	return (
		<dl
			className={cn(
				"grid grid-cols-2 gap-px overflow-hidden rounded-md border border-[var(--color-border-settings-dialog)] bg-[var(--color-border-settings-dialog)] sm:grid-cols-3",
				className,
			)}
		>
			{figures.map((figure) => (
				<div key={figure.testId} className="flex min-w-0 flex-col gap-0.5 bg-surface px-3 py-2">
					<dt className="truncate text-caption text-muted-foreground" title={figure.label}>
						{figure.label}
					</dt>
					<dd className="truncate text-sm font-semibold tabular-nums text-foreground" data-testid={figure.testId}>
						{figure.value}
					</dd>
				</div>
			))}
		</dl>
	);
}

/** A muted line under a group's figures. */
export function MetricsNote({ children, testId }: { children: ReactNode; testId?: string }) {
	return (
		<p className="text-caption leading-4 text-settings-muted" data-testid={testId}>
			{children}
		</p>
	);
}

/** The outline around a small table. */
export function MetricsTableFrame({ children }: { children: ReactNode }) {
	return <div className="overflow-hidden rounded-md border border-[var(--color-border-settings-dialog)]">{children}</div>;
}

/** The header and cell classes of the card's tables. */
export const metricsHeadClass = "h-8 px-2 text-caption first:pl-3 last:pr-3";
export const metricsNumberHeadClass = cn(metricsHeadClass, "text-right");
export const metricsCellClass = "px-2 py-1.5 first:pl-3 last:pr-3";
export const metricsNumberCellClass = cn(metricsCellClass, "text-right tabular-nums");
