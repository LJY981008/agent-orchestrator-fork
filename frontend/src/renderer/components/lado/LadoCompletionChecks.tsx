// LADO fork: the task view's Completion tab (issue #122). Each done report a
// worker gave is judged by a separate model against the plan's conditions;
// this tab lists those checks, newest first. A check shows its state and the
// mode it was made under (observe only records, enforce sends what is missing
// back and holds the merge), the role and part, the head of each repository
// LADO recorded when the worker reported done, the conditions the judge found
// missing with its reasons, the judge's model, how long it took and what its
// sessions cost (from the task's usage). The developer rates a verdict right
// or wrong for the observation stats, and may accept the work of an enforce
// check that is incomplete or stopped for them; accepting goes through the
// desktop app's confirmation.
import type { TFunction } from "i18next";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import {
	useAcceptLadoCompletionCheck,
	useLadoCompletionSettings,
	useLadoTaskCompletionChecks,
	useLadoTaskUsage,
	useRateLadoCompletionCheck,
} from "../../hooks/useLado";
import {
	ladoCompletionAcceptable,
	ladoCompletionCheckCost,
	ladoCompletionRatable,
	type LadoCompletionCheck,
	type LadoCompletionCheckState,
	type LadoCompletionEscalation,
	type LadoCompletionRating,
} from "../../lib/lado-completion";
import { ladoErrorText } from "../../lib/lado-errors";
import { ladoCostText } from "../../lib/lado-usage";
import { cn } from "../../lib/utils";
import { Badge } from "../ui/badge";
import { Button } from "../ui/button";
import { ladoCompletionModeKeys } from "./LadoCompletionSettingsCard";
import { ladoModelEffortText } from "./lado-stage-agents";
import { type LadoTaskStatusTone, ladoTaskToneDotClass } from "./lado-task-status";
import { ladoDurationText } from "./LadoTaskTimings";

const stateKeys = {
	waiting: "lado.completion.state.waiting",
	judging: "lado.completion.state.judging",
	complete: "lado.completion.state.complete",
	incomplete: "lado.completion.state.incomplete",
	judge_failed: "lado.completion.state.judgeFailed",
	escalated: "lado.completion.state.escalated",
	accepted: "lado.completion.state.accepted",
} as const satisfies Record<LadoCompletionCheckState, string>;

// Waiting for or in a judgement is LADO working, a pass or an acceptance is
// ready, a check that stopped for the developer needs them, and a verdict of
// missing conditions or a failed judge is muted: under observe it holds
// nothing, and under enforce LADO already sent it back.
const stateTones: Record<LadoCompletionCheckState, LadoTaskStatusTone> = {
	waiting: "working",
	judging: "working",
	complete: "ready",
	incomplete: "validating",
	judge_failed: "muted",
	escalated: "attention",
	accepted: "ready",
};

const escalationKeys = {
	same_reason: "lado.completion.escalation.sameReason",
	max_checks: "lado.completion.escalation.maxChecks",
	judge_failed: "lado.completion.escalation.judgeFailed",
} as const satisfies Record<LadoCompletionEscalation, string>;

const roleKeys = {
	single: "lado.completion.role.single",
	part: "lado.completion.role.part",
	integration: "lado.completion.role.integration",
} as const satisfies Record<LadoCompletionCheck["role"], string>;

export function LadoCompletionChecks({ taskId }: { taskId: string }) {
	const { t } = useTranslation();
	const checks = useLadoTaskCompletionChecks(taskId);
	const settings = useLadoCompletionSettings();
	// The judges' sessions cost what the task's usage says they did.
	const usage = useLadoTaskUsage(taskId);
	const costBySession = useMemo(
		() => new Map((usage.data?.sessions ?? []).filter((session) => session.role === "judge").map((session) => [session.sessionId, session.totals.costNanos])),
		[usage.data],
	);
	const accept = useAcceptLadoCompletionCheck(taskId);
	const rate = useRateLadoCompletionCheck(taskId);

	if (checks.isPending) {
		return <p className="text-control text-settings-muted" role="status">{t("common.loading")}</p>;
	}
	if (checks.isError) {
		return <p className="text-caption leading-4 text-error" role="alert">{ladoErrorText(t, checks.error)}</p>;
	}
	const newestFirst = [...checks.data].reverse();
	return (
		<div className="flex flex-col gap-3" data-testid="lado-completion-checks">
			<p className="text-caption leading-4 text-settings-muted" data-testid="lado-completion-checks-note">
				{settings.data ? t("lado.completion.tabNote", { mode: t(ladoCompletionModeKeys[settings.data.mode]) }) : t("lado.completion.tabNoteNoMode")}
			</p>
			{newestFirst.length === 0 ? (
				<p className="text-xs text-muted-foreground">{t("lado.completion.none")}</p>
			) : (
				<ul className="flex flex-col divide-y divide-[var(--color-border-settings-dialog)] overflow-hidden rounded-md border border-[var(--color-border-settings-dialog)]">
					{newestFirst.map((check) => (
						<CheckRow
							key={check.id}
							check={check}
							cost={ladoCompletionCheckCost(check, costBySession)}
							busy={accept.isPending || rate.isPending}
							onAccept={() => accept.mutate(check.id)}
							onRate={(rating) => rate.mutate({ checkId: check.id, rating })}
							error={
								accept.isError && accept.variables === check.id
									? accept.error
									: rate.isError && rate.variables?.checkId === check.id
										? rate.error
										: undefined
							}
						/>
					))}
				</ul>
			)}
		</div>
	);
}

function CheckRow({
	check,
	cost,
	busy,
	onAccept,
	onRate,
	error,
}: {
	check: LadoCompletionCheck;
	cost: number | undefined;
	busy: boolean;
	onAccept: () => void;
	onRate: (rating: LadoCompletionRating) => void;
	error: unknown;
}) {
	const { t, i18n } = useTranslation();
	const locale = i18n.language;
	const reported = new Date(check.reportedAt).toLocaleString(locale, { dateStyle: "medium", timeStyle: "short" });
	const judge = judgeLine(t, check, cost, locale);
	return (
		<li
			className="flex min-w-0 flex-col gap-1 px-3 py-2 text-xs leading-5"
			data-testid="lado-completion-check"
			data-check-id={check.id}
			data-state={check.state}
			data-mode={check.mode}
		>
			<div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
				<span className={cn("size-1.5 shrink-0 rounded-full", ladoTaskToneDotClass[stateTones[check.state]])} aria-hidden="true" />
				<span className="font-medium text-foreground" role="status" data-testid="lado-completion-check-state">
					{t(stateKeys[check.state])}
				</span>
				<Badge variant="neutral" data-testid="lado-completion-check-mode">
					{t(ladoCompletionModeKeys[check.mode])}
				</Badge>
				<span className="text-muted-foreground">{t(roleKeys[check.role])}</span>
				{check.partId ? <span className="font-mono text-muted-foreground">{check.partId}</span> : null}
				<span className="ml-auto shrink-0 tabular-nums text-caption text-muted-foreground">{t("lado.completion.reportedAt", { time: reported })}</span>
			</div>
			{check.escalation && check.state === "escalated" ? (
				<p className="pl-3.5 text-foreground" data-testid="lado-completion-check-escalation">
					{t(escalationKeys[check.escalation])}
				</p>
			) : null}
			<Heads check={check} />
			{check.dirty.length > 0 ? (
				<p className="pl-3.5 text-muted-foreground" data-testid="lado-completion-check-dirty" title={check.dirty.join("\n")}>
					{t("lado.completion.dirty", { count: check.dirty.length })}
				</p>
			) : null}
			{check.missing.length > 0 ? (
				<ul className="flex flex-col gap-0.5 pl-3.5" aria-label={t("lado.completion.missing")} data-testid="lado-completion-check-missing">
					{check.missing.map((missing) => (
						<li key={missing.id} className="min-w-0 text-foreground">
							<span className="font-mono">{missing.id}</span>
							<span className="text-muted-foreground"> · {missing.reason}</span>
						</li>
					))}
				</ul>
			) : null}
			{check.summary ? <p className="pl-3.5 text-muted-foreground" data-testid="lado-completion-check-summary">{check.summary}</p> : null}
			{judge ? (
				<p className="pl-3.5 tabular-nums text-caption text-muted-foreground" data-testid="lado-completion-check-judge">
					{judge}
				</p>
			) : null}
			<Actions check={check} busy={busy} onAccept={onAccept} onRate={onRate} />
			{error ? (
				<p className="pl-3.5 text-caption leading-4 text-error" role="alert">
					{ladoErrorText(t, error)}
				</p>
			) : null}
		</li>
	);
}

/** "model · effort · 4 min · $0.40", leaving out what the check does not have yet. */
function judgeLine(t: TFunction, check: LadoCompletionCheck, cost: number | undefined, locale: string): string {
	const parts: string[] = [];
	if (check.judgeModel || check.judgeEffort) parts.push(ladoModelEffortText(t, check.judgeModel, check.judgeEffort));
	if (check.judgeMs !== undefined && check.judgeMs > 0) parts.push(ladoDurationText(t, check.judgeMs));
	if (cost !== undefined) parts.push(ladoCostText(cost, locale));
	if (check.attempts > 1) parts.push(t("lado.completion.attempts", { count: check.attempts }));
	return parts.length > 0 ? t("lado.completion.judge", { details: parts.join(" · ") }) : "";
}

/** The head LADO recorded in each repository when the worker reported done. */
function Heads({ check }: { check: LadoCompletionCheck }) {
	const { t } = useTranslation();
	if (check.heads.length === 0) return null;
	return (
		<p className="flex min-w-0 flex-wrap gap-x-3 pl-3.5 text-muted-foreground" data-testid="lado-completion-check-heads">
			<span>{t("lado.completion.heads")}</span>
			{check.heads.map((head) => (
				<span key={head.repo} className="font-mono text-caption text-passive" title={head.sha}>
					{head.repo ? `${head.repo}@${head.sha.slice(0, 7)}` : head.sha.slice(0, 7)}
				</span>
			))}
		</p>
	);
}

function Actions({
	check,
	busy,
	onAccept,
	onRate,
}: {
	check: LadoCompletionCheck;
	busy: boolean;
	onAccept: () => void;
	onRate: (rating: LadoCompletionRating) => void;
}) {
	const { t } = useTranslation();
	const ratable = ladoCompletionRatable(check);
	const acceptable = ladoCompletionAcceptable(check);
	if (!ratable && !acceptable) return null;
	return (
		<div className="flex flex-wrap items-center gap-2 pl-3.5">
			{ratable ? (
				<>
					<span className="text-caption text-muted-foreground">{t("lado.completion.rate")}</span>
					<Button
						type="button"
						variant="ghost"
						size="xs"
						aria-pressed={check.rating === "agree"}
						data-active={check.rating === "agree"}
						disabled={busy}
						onClick={() => onRate("agree")}
					>
						<span className="text-caption">{t("lado.completion.agree")}</span>
					</Button>
					<Button
						type="button"
						variant="ghost"
						size="xs"
						aria-pressed={check.rating === "disagree"}
						data-active={check.rating === "disagree"}
						disabled={busy}
						onClick={() => onRate("disagree")}
					>
						<span className="text-caption">{t("lado.completion.disagree")}</span>
					</Button>
				</>
			) : null}
			{acceptable ? (
				<Button type="button" variant="secondary" size="xs" className="ml-auto" disabled={busy} onClick={onAccept}>
					<span className="text-caption">{t("lado.completion.accept")}</span>
				</Button>
			) : null}
		</div>
	);
}
