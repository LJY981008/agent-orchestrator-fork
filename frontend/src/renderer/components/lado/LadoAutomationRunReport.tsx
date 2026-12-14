// LADO fork: the report that closed a LADO mode automation's run (#164). Once
// the session reports done, stuck or needs input and goes idle, LADO closes
// the run and keeps that report; the details panel's run row shows its state
// and the first line of its note, the whole note one hover or focus away when
// the row cuts it off. Nothing outside LADO mode, and nothing for a run that
// no report closed.
import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { daemonProjectId } from "../../hooks/useAutomations";
import { useLadoAutomationRunReports, useLadoMode } from "../../hooks/useLado";
import { useTruncatedText } from "../../hooks/useTruncatedText";
import type { LadoAutomationRunReport as RunReport } from "../../lib/lado-automations";
import { cn } from "../../lib/utils";
import { Tooltip, TooltipContent, TooltipTrigger } from "../ui/tooltip";

const STATE_KEYS = {
	done: "automations.lado.runReport.done",
	stuck: "automations.lado.runReport.stuck",
	needs_input: "automations.lado.runReport.needs_input",
} as const satisfies Record<RunReport["state"], string>;

const EMPTY: ReadonlyMap<string, RunReport> = new Map();

/** The reports that closed a local automation's runs, by run id; empty outside LADO mode. */
export function useLadoAutomationRunReportsByRun(automation: { id: string; projectId: string }): ReadonlyMap<string, RunReport> {
	const projectId = daemonProjectId(automation.projectId);
	const ladoMode = useLadoMode(projectId || undefined);
	const reports = useLadoAutomationRunReports(automation.id, ladoMode);
	const items = ladoMode ? reports.data : undefined;
	return useMemo(() => (items ? new Map(items.map((report) => [report.runId, report])) : EMPTY), [items]);
}

/** A run's closing report as one muted line: its state and the note's first line. */
export function LadoAutomationRunReport({ report }: { report: RunReport | undefined }) {
	const { t } = useTranslation();
	const state = report ? t(STATE_KEYS[report.state]) : "";
	const note = report ? firstLine(report.note) : "";
	const text = note ? t("automations.lado.runReport.line", { state, note }) : state;
	const { ref, isTruncated } = useTruncatedText<HTMLSpanElement>(text);
	if (!report) return null;
	const line = (
		<span
			ref={ref}
			// Focusable only when cut off, so the whole note stays reachable without a pointer.
			tabIndex={isTruncated ? 0 : undefined}
			className={cn(
				// Muted: a failed run's status already carries the failure color.
				"min-w-0 max-w-[60%] shrink truncate text-xs text-muted-foreground",
				isTruncated && "rounded-sm outline-none focus-visible:ring-2 focus-visible:ring-ring/60",
			)}
			data-testid="lado-automation-run-report"
		>
			{text}
		</span>
	);
	return (
		// The tooltip stays mounted but shut while the line fits, so the measured
		// element is never swapped for another.
		<Tooltip open={isTruncated ? undefined : false}>
			<TooltipTrigger asChild>{line}</TooltipTrigger>
			<TooltipContent side="bottom" className="max-w-72 whitespace-pre-wrap">{report.note.trim()}</TooltipContent>
		</Tooltip>
	);
}

function firstLine(note: string): string {
	return note.split(/\r?\n/).map((part) => part.trim()).find((part) => part !== "") ?? "";
}
