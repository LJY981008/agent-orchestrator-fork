// LADO fork: what a rule observed (#124, docs/LJY-PRD/HARNESS.md §6). A rule
// in observe mode blocks nothing; each head it would have blocked is kept
// with its run, pull request and verdict, and a head that passes later drops
// out. The counts lead, runs first: one English commit left on a branch adds
// a head for every push. The list is read again at each opening, and a new
// verdict refreshes it while it is open (the lado_rule_outcomes event).
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { useRestoreFocusOnClose } from "../../hooks/useRestoreFocusOnClose";
import {
	fetchLadoRuleObservations,
	ladoRuleObservationsQueryKey,
	type LadoRule,
	type LadoRuleObservations,
} from "../../lib/lado";
import { ladoErrorText, ladoReasonText } from "../../lib/lado-errors";
import { ladoRuleProposalPRLabel } from "../../lib/lado-rule-proposals";
import { ladoRuleName } from "../../lib/lado-rules";
import { cn } from "../../lib/utils";
import { ProductExternalLink } from "../ProductExternalLink";
import {
	Dialog,
	DialogClose,
	DialogContent,
	DialogTitle,
	settingsDialogBodyClass,
	settingsDialogContentClass,
	settingsDialogHeaderClass,
} from "../ui/dialog";
import { CloseButton } from "../ui/close-button";

type LadoRuleObservation = LadoRuleObservations["observations"][number];

/** Open while rule is set and open is true. Mount it again for each opening. */
export function LadoRuleObservationsDialog({
	rule,
	open,
	onOpenChange,
}: {
	rule: LadoRule | null;
	open: boolean;
	onOpenChange: (open: boolean) => void;
}) {
	const { t } = useTranslation();
	const restoreFocusOnClose = useRestoreFocusOnClose(open);
	const ruleId = rule?.id ?? "";
	const observations = useQuery({
		queryKey: ladoRuleObservationsQueryKey(ruleId),
		queryFn: () => fetchLadoRuleObservations(ruleId),
		enabled: open && rule !== null,
		// Each opening reads the list again; events refresh it while open.
		refetchOnMount: "always",
		staleTime: 0,
	});
	const data = observations.data;

	return (
		<Dialog open={open && rule !== null} onOpenChange={onOpenChange}>
			<DialogContent
				showCloseButton={false}
				aria-describedby={undefined}
				className={settingsDialogContentClass}
				data-testid="lado-rule-observations"
				onCloseAutoFocus={restoreFocusOnClose}
			>
				<DialogClose asChild>
					<CloseButton floating aria-label={t("common.close")} />
				</DialogClose>
				<div className={cn(settingsDialogHeaderClass, "border-b-0 p-5 pr-12")}>
					<DialogTitle className="settings-dialog-title text-base">
						{t("lado.rules.observations.title", { name: rule ? ladoRuleName(t, rule.id, rule.name) : "" })}
					</DialogTitle>
				</div>
				<div className={cn(settingsDialogBodyClass, "px-5 pt-0 pb-5")}>
					{observations.isPending ? (
						<p className="text-control text-settings-muted" role="status">
							{t("common.loading")}
						</p>
					) : observations.isError ? (
						<p className="text-caption leading-4 text-error" role="alert">
							{ladoErrorText(t, observations.error)}
						</p>
					) : data ? (
						<>
							<p className="text-control tabular-nums text-settings-label" data-testid="lado-rule-observations-summary">
								{t("lado.rules.observations.summary", { runs: data.runs, heads: data.heads })}
							</p>
							{data.observations.length === 0 ? (
								<p className="text-control text-settings-muted" role="status">
									{t("lado.rules.observations.empty")}
								</p>
							) : (
								<ul className="settings-grouped-rows flex w-full flex-col">
									{data.observations.map((observation) => (
										<ObservationItem
											key={`${observation.sessionId}\u0000${observation.prUrl}\u0000${observation.headSha}\u0000${observation.kind}`}
											observation={observation}
										/>
									))}
								</ul>
							)}
						</>
					) : null}
				</div>
			</DialogContent>
		</Dialog>
	);
}

/**
 * One head the rule would have blocked: the verdict and its summary, then the
 * task, the pull request, the head and when it was recorded, muted.
 */
function ObservationItem({ observation }: { observation: LadoRuleObservation }) {
	const { t, i18n } = useTranslation();
	const time = new Date(observation.createdAt).toLocaleString(i18n.language, { dateStyle: "medium", timeStyle: "short" });
	const verdict = ladoReasonText(t, observation.code) || observation.code;
	const pr = observation.prUrl ? ladoRuleProposalPRLabel(observation.prUrl) : "";
	return (
		<li
			className="flex min-w-0 flex-col gap-1 px-(--settings-row-inset) py-2.5"
			data-testid="lado-rule-observation"
			data-outcome={observation.outcome}
		>
			<span className="text-sm text-settings-label">{verdict}</span>
			{observation.summary ? (
				<span className="line-clamp-3 whitespace-pre-wrap break-words text-caption leading-4 text-settings-muted">{observation.summary}</span>
			) : null}
			<span className="flex min-w-0 flex-wrap items-baseline gap-x-1.5 text-caption leading-4 text-settings-muted">
				<span className="font-mono">{observation.taskId}</span>
				{pr ? (
					<>
						<span aria-hidden="true">·</span>
						<ProductExternalLink href={observation.prUrl} className="font-mono text-settings-label hover:text-foreground">
							{pr}
						</ProductExternalLink>
					</>
				) : null}
				{observation.headSha ? (
					<>
						<span aria-hidden="true">·</span>
						<span>
							{t("lado.rules.observations.head")} <span className="font-mono">{observation.headSha.slice(0, 7)}</span>
						</span>
					</>
				) : null}
				<span aria-hidden="true">·</span>
				<span className="tabular-nums">{time}</span>
			</span>
		</li>
	);
}
