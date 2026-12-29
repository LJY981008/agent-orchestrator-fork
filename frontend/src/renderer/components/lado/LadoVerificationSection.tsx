// LADO fork: what LADO verified on a run's pull request head, in the run's
// inspector under its snapshot (docs/LJY-PRD/TDD.md §8, PRD §6 "Review and
// evidence"): where the integration stands, one row per verification item,
// the check commands with their output, the evidence per acceptance
// criterion with what the worker reported of running the change (issue #123),
// the run's production SQL (issue #97), each part's review in a run in parts
// with the boundary review of its pull request (issue #106), whether the
// run's workers read the skills their plan named (issue #236), and the
// developer's next decision on the head: approve its integration, which the
// desktop app confirms, then merge it.
import { InspectorSection } from "@aoagents/product-ui";
import type { TFunction } from "i18next";
import { ChevronDown } from "@/components/app-icons";
import { type ReactNode, useState } from "react";
import { useTranslation } from "react-i18next";
import {
	useApproveLadoIntegration,
	useLadoCheckLog,
	useLadoPlan,
	useMergeLadoPR,
	useRepostLadoIntegrationStatus,
	useRunLadoChecks,
} from "../../hooks/useLado";
import type { MessageKey } from "../../i18n/messages";
import type {
	LadoEvidenceCriterion,
	LadoExecution,
	LadoExecutionTrackedPR,
	LadoRunArtifact,
	LadoRunEvidence,
	LadoVerification,
	LadoVerifyCommandRun,
	LadoVerifyItem,
	LadoVerifyKind,
	LadoVerifyOutcome,
} from "../../lib/lado";
import { LADO_PROTECTION_ANY_SOURCE, ladoErrorText, ladoProtectionPartText, ladoReasonText } from "../../lib/lado-errors";
import {
	type LadoPartReviewSummary,
	ladoPartReviewStateText,
	ladoPartReviewUnapproved,
	ladoReviewBoundary,
	ladoReviewParts,
	ladoUnapprovedParts,
} from "../../lib/lado-part-reviews";
import { ladoCommitUpstream, type LadoMergeMethod, ladoMergeMethodToSend, ladoUpstreamRefText, ladoUpstreamSyncPR } from "../../lib/lado-upstream-sync";
import { cn } from "../../lib/utils";
import { formatDuration } from "../SessionMemoryPanel";
import { SettingsOptionMenu, type SettingsOption } from "../settings/SettingsOptionMenu";
import { Button } from "../ui/button";
import { LadoDBChangePanel } from "./LadoDBChangePanel";
import { LadoSkillUse } from "./LadoSkillUse";
import { ladoModelEffortText } from "./lado-stage-agents";
import { Pressable } from "@/components/ui/pressable";
import {
	ladoMergeable,
	ladoMissingPRRepos,
	type LadoRunState,
	ladoRunStatus,
	ladoTaskToneDotClass,
	ladoTrackedPRs,
	ladoTrackedPRStatus,
} from "./lado-task-status";

// LADO asks AO's reviewer at most this often per run (domain.LadoReviewRoundCap).
const REVIEW_ROUNDS = 3;
// A one-line list names this many, then how many more.
const LISTED = 3;

// The states of a run with a pull request.
const prRunStates: readonly string[] = ["validating", "integration_pending", "integrating", "completed", "closed_unmerged"];

/**
 * Where the run's pull request stands, as the daemon derives it and sends it
 * with the run (backend/internal/domain/lado_task.go taskState): the panel
 * never works it out again, so it cannot show another state than the task
 * lists do. Null for a run without a PR.
 */
function ladoRunState(execution: LadoExecution): { state: LadoRunState; reason?: string } | null {
	if (!execution.pr || !prRunStates.includes(execution.state)) return null;
	return { state: execution.state as LadoRunState, reason: execution.stateReason || undefined };
}

export function LadoVerificationSection({ execution, projectId }: { execution: LadoExecution; projectId: string }) {
	const { t } = useTranslation();
	const run = ladoRunState(execution);
	const { pr, verification, integration } = execution;
	if (!run || !pr) return null;
	const tracked = ladoTrackedPRs(execution);
	if (tracked.length > 1) return <TrackedPRsVerification execution={execution} projectId={projectId} run={run} tracked={tracked} />;
	const status = ladoRunStatus(run.state, run.reason, t);
	const missing = ladoMissingPRRepos(execution, run.reason);
	const open = !pr.merged && !pr.closed;
	const head = verification?.headSha ?? pr.headSha ?? "";
	return (
		<InspectorSection title={t("lado.verify.title")}>
			<div className="flex flex-col gap-2.5" data-testid="lado-verification">
				<div className="flex min-w-0 items-start gap-3">
					{!verification && open && !integration ? (
						<p className="flex min-w-0 flex-1 items-center gap-2 text-sm" role="status">
							<span className={cn("size-1.5 shrink-0 rounded-full", ladoTaskToneDotClass.validating)} aria-hidden="true" />
							<span className="text-muted-foreground">{t("lado.verify.checking")}</span>
						</p>
					) : (
						<p className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-0.5 text-sm" role="status" data-testid="lado-verify-state">
							<span className={cn("size-1.5 shrink-0 rounded-full", ladoTaskToneDotClass[status.tone])} aria-hidden="true" />
							<span className="font-medium text-foreground">{status.label}</span>
							{run.reason ? (
								<>
									{/* Spaces for the text read aloud; the flex gap lays the row out. */}
									{" "}
									<span aria-hidden="true" className="text-passive">·</span>{" "}
									<span className="text-muted-foreground">{ladoReasonText(t, run.reason)}</span>
								</>
							) : null}
						</p>
					)}
					{head ? (
						<span className="shrink-0 pt-0.5 text-xs text-muted-foreground" title={head}>
							{t("lado.verify.head")} <span className="font-mono">{head.slice(0, 7)}</span>
						</span>
					) : null}
				</div>
				{missing.length > 0 ? <MissingRepos repos={missing} /> : null}
				{/* A merged or closed PR needs no status any more. */}
				{integration?.statusState === "failed" && open ? (
					<div className="flex min-w-0 flex-col items-start gap-0.5 pl-3.5">
						{integration.statusError ? (
							<p className="w-full truncate text-xs text-muted-foreground" title={integration.statusError}>
								{integration.statusError}
							</p>
						) : null}
						<LadoRepostStatus projectId={projectId} sessionId={execution.sessionId} />
					</div>
				) : null}
				<ReviewThreads count={verification?.unresolvedReviewThreads} />
				{verification ? (
					<ul className="flex flex-col gap-2" data-testid="lado-verify-items">
						{verification.items.map((item) => (
							<VerifyItemRow key={item.kind} item={item} execution={execution} verification={verification} projectId={projectId} canRun={open} />
						))}
					</ul>
				) : null}
				<LadoSkillUse sessionId={execution.sessionId} />
				<LadoDBChangePanel execution={execution} projectId={projectId} />
				{run.state === "integration_pending" ? (
					<LadoIntegrationAction projectId={projectId} sessionId={execution.sessionId} action="approve" pr={pr} />
				) : run.state === "integrating" && integration ? (
					<LadoIntegrationAction
						projectId={projectId}
						sessionId={execution.sessionId}
						action="merge"
						pr={pr}
						headSha={integration.headSha}
						upstreamSync={ladoUpstreamSyncPR(verification, tracked.find((one) => one.url === pr.url)?.verification)}
					/>
				) : null}
			</div>
		</InspectorSection>
	);
}

/**
 * The task's state, then each pull request LADO tracks for it in merge order
 * with its repository, its own state and its head's verification, then the
 * one approval that names them all. Only the next pull request in merge
 * order offers its merge.
 */
function TrackedPRsVerification({
	execution,
	projectId,
	run,
	tracked,
}: {
	execution: LadoExecution;
	projectId: string;
	run: { state: LadoRunState; reason?: string };
	tracked: readonly LadoExecutionTrackedPR[];
}) {
	const { t } = useTranslation();
	const status = ladoRunStatus(run.state, run.reason, t);
	const missing = ladoMissingPRRepos(execution, run.reason);
	const open = tracked.filter((pr) => !pr.merged && !pr.closed);
	// LADO runs the check commands again for the first open PR only.
	const first = open[0];
	return (
		<InspectorSection title={t("lado.verify.title")}>
			<div className="flex flex-col gap-3" data-testid="lado-verification">
				<p className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5 text-sm" role="status" data-testid="lado-verify-state">
					<span className={cn("size-1.5 shrink-0 rounded-full", ladoTaskToneDotClass[status.tone])} aria-hidden="true" />
					<span className="font-medium text-foreground">{status.label}</span>
					{run.reason ? (
						<>
							{/* Spaces for the text read aloud; the flex gap lays the row out. */}
							{" "}
							<span aria-hidden="true" className="text-passive">·</span>{" "}
							<span className="text-muted-foreground">{ladoReasonText(t, run.reason)}</span>
						</>
					) : null}
				</p>
				{missing.length > 0 ? <MissingRepos repos={missing} /> : null}
				<ul className="flex flex-col gap-3" data-testid="lado-verify-prs">
					{tracked.map((pr) => (
						<TrackedPRVerification
							key={pr.url}
							execution={execution}
							projectId={projectId}
							pr={pr}
							canRun={pr === first}
							mergeable={ladoMergeable(execution, pr)}
						/>
					))}
				</ul>
				<LadoSkillUse sessionId={execution.sessionId} />
				<LadoDBChangePanel execution={execution} projectId={projectId} />
				{run.state === "integration_pending" && first ? (
					<LadoIntegrationAction projectId={projectId} sessionId={execution.sessionId} action="approve" pr={first} task />
				) : null}
			</div>
		</InspectorSection>
	);
}

/** One tracked pull request: its repository, number, state and head, then its verification items. */
function TrackedPRVerification({
	execution,
	projectId,
	pr,
	canRun,
	mergeable,
}: {
	execution: LadoExecution;
	projectId: string;
	pr: LadoExecutionTrackedPR;
	canRun: boolean;
	mergeable: boolean;
}) {
	const { t } = useTranslation();
	const status = ladoTrackedPRStatus(pr, t);
	const open = !pr.merged && !pr.closed;
	const record = pr.record;
	const head = record?.headSha ?? pr.headSha ?? "";
	const revoked = open && !pr.integration.headApproved ? pr.integration.revokedReason : undefined;
	return (
		<li
			className="flex min-w-0 flex-col gap-2 border-t border-[var(--color-border-settings-dialog)] pt-2.5"
			data-testid="lado-verify-pr"
			data-repo={pr.repo}
			data-state={pr.state}
		>
			<div className="flex min-w-0 items-start gap-3">
				<p className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-0.5 text-sm">
					<span className={cn("size-1.5 shrink-0 rounded-full", ladoTaskToneDotClass[status.tone])} aria-hidden="true" />
					{pr.repo ? <span className="font-mono text-foreground">{pr.repo}</span> : null}
					<span className="text-foreground">{t("lado.view.prNumber", { number: pr.number })}</span>
					{" "}
					<span aria-hidden="true" className="text-passive">·</span>{" "}
					<span className="font-medium text-foreground">{status.label}</span>
					{pr.stateReason ? (
						<>
							{" "}
							<span aria-hidden="true" className="text-passive">·</span>{" "}
							<span className="text-muted-foreground">{ladoReasonText(t, pr.stateReason)}</span>
						</>
					) : null}
				</p>
				{head ? (
					<span className="shrink-0 pt-0.5 text-xs text-muted-foreground" title={head}>
						{t("lado.verify.head")} <span className="font-mono">{head.slice(0, 7)}</span>
					</span>
				) : null}
			</div>
			{revoked ? (
				<p className="pl-3.5 text-xs text-[var(--color-status-in-review)]" data-testid="lado-verify-revoked">
					{t(revoked === "sibling_revoked" ? "lado.verify.revoked.sibling" : "lado.verify.revoked.baseOverlap")}
				</p>
			) : null}
			{pr.approval?.statusState === "failed" && open ? (
				<div className="flex min-w-0 flex-col items-start gap-0.5 pl-3.5">
					{pr.approval.statusError ? (
						<p className="w-full truncate text-xs text-muted-foreground" title={pr.approval.statusError}>
							{pr.approval.statusError}
						</p>
					) : null}
					<LadoRepostStatus projectId={projectId} sessionId={execution.sessionId} prUrl={pr.url} />
				</div>
			) : null}
			<ReviewThreads count={record?.unresolvedReviewThreads} />
			{record ? (
				<ul className="flex flex-col gap-2" data-testid="lado-verify-items">
					{record.items.map((item) => (
						<VerifyItemRow
							key={item.kind}
							item={item}
							execution={execution}
							verification={record}
							projectId={projectId}
							canRun={open && canRun}
						/>
					))}
				</ul>
			) : open ? (
				<p className="pl-3.5 text-xs text-muted-foreground" role="status">
					{t("lado.verify.checking")}
				</p>
			) : null}
			{mergeable ? (
				<LadoIntegrationAction
					projectId={projectId}
					sessionId={execution.sessionId}
					action="merge"
					pr={pr}
					headSha={pr.approval?.headSha ?? pr.headSha}
					upstreamSync={ladoUpstreamSyncPR(record, pr.verification)}
				/>
			) : null}
		</li>
	);
}

/**
 * How many review threads of the pull request are still unresolved (LADO
 * #85): they keep it from being ready to merge until the worker resolves
 * the threads it addressed. Hidden while there are none.
 */
function ReviewThreads({ count }: { count?: number }) {
	const { t } = useTranslation();
	const threads = count ?? 0;
	if (threads <= 0) return null;
	return (
		<p className="pl-3.5 text-xs text-muted-foreground" data-testid="lado-verify-review-threads">
			{t("lado.verify.reviewThreads", { count: threads })}
		</p>
	);
}

/** The repositories the task still waits for a pull request in. */
function MissingRepos({ repos }: { repos: readonly string[] }) {
	const { t } = useTranslation();
	return (
		<p className="pl-3.5 text-xs text-muted-foreground" data-testid="lado-verify-missing">
			{t("lado.verify.prMissingRepos", { repos: repos.join(", ") })}
		</p>
	);
}

const kindKeys: Record<LadoVerifyKind, MessageKey> = {
	required_checks: "lado.verify.item.requiredChecks",
	commands: "lado.verify.item.commands",
	commit_messages: "lado.verify.item.commitMessages",
	paths: "lado.verify.item.paths",
	base_branch: "lado.verify.item.baseBranch",
	protection: "lado.verify.item.protection",
	review: "lado.verify.item.review",
	evidence: "lado.verify.item.evidence",
	db_changes: "lado.verify.item.dbChanges",
	completion: "lado.verify.item.completion",
};

// A pass is ready, a wait is LADO's verification in progress, a failure is
// the worker's to fix (LADO asks it to), and a confirm is the developer's
// call. The dot is not the only sign: each row names its outcome for screen
// readers too (DESIGN.md §6, U5 of #15).
const outcomeDotClass: Record<LadoVerifyOutcome, string> = {
	pass: "bg-[var(--color-status-ready)]",
	wait: "bg-[var(--color-status-validating)]",
	fail: "bg-[var(--color-status-exited)]",
	confirm: "bg-[var(--color-status-needs-you)]",
	info: "bg-[var(--color-status-idle)]",
};

const outcomeKeys: Record<LadoVerifyOutcome, MessageKey> = {
	pass: "lado.verify.outcome.pass",
	wait: "lado.verify.outcome.wait",
	fail: "lado.verify.outcome.fail",
	confirm: "lado.verify.outcome.confirm",
	info: "lado.verify.outcome.info",
};

function VerifyItemRow({
	item,
	execution,
	verification,
	projectId,
	canRun,
}: {
	item: LadoVerifyItem;
	execution: LadoExecution;
	verification: LadoVerification;
	projectId: string;
	canRun: boolean;
}) {
	const { t } = useTranslation();
	// An item that does not apply to this run stays in its place, quieter.
	const quiet = item.code === "not_required";
	const detail = itemDetail(t, item, verification);
	const runs = item.kind === "commands" && !quiet ? (item.details.runs ?? []) : [];
	const partReviews = item.kind === "review" && !quiet ? ladoReviewParts(item.details) : [];
	return (
		<li className="flex min-w-0 flex-col gap-0.5" data-testid="lado-verify-item" data-kind={item.kind} data-outcome={item.outcome}>
			<div className="flex min-w-0 items-center gap-2">
				<span className={cn("size-1.5 shrink-0 rounded-full", outcomeDotClass[item.outcome])} aria-hidden="true" />
				<span className={cn("min-w-0 flex-1 truncate text-sm", quiet ? "text-passive" : "text-foreground")}>
					{t(kindKeys[item.kind])}
					<span className="sr-only">
						{", "}
						{t(outcomeKeys[item.outcome])}
					</span>
				</span>
			</div>
			{detail ? (
				<p className={cn("truncate pl-3.5 text-xs", quiet ? "text-passive" : "text-muted-foreground")} title={detail}>
					{detail}
				</p>
			) : null}
			{item.kind === "protection" && (item.details.missing ?? []).includes(LADO_PROTECTION_ANY_SOURCE) ? (
				<p className="pl-3.5 text-xs text-muted-foreground">{t("lado.protection.anySourceGuide")}</p>
			) : null}
			{item.kind === "commit_messages" && !quiet ? <CommitUpstream verification={verification} /> : null}
			{item.kind === "base_branch" && item.code === "base_overlap" ? <OverlapFiles item={item} /> : null}
			{item.kind === "commands" && item.code === "worktree_dirty" ? <DirtyFiles item={item} /> : null}
			{partReviews.length > 0 ? <PartReviews parts={partReviews} /> : null}
			{runs.length > 0 ? <CommandRuns projectId={projectId} sessionId={execution.sessionId} runs={runs} canRun={canRun} /> : null}
			{item.kind === "evidence" && item.details.run ? <RunEvidenceLine run={item.details.run} /> : null}
			{item.kind === "evidence" && verification.evidence.length > 0 ? (
				<EvidenceList execution={execution} verification={verification} />
			) : null}
			{item.kind === "evidence" && item.details.run && runReported(item.details.run) ? <RunEvidenceList run={item.details.run} /> : null}
		</li>
	);
}

/**
 * Each part's review in a run in parts (issue #106): the part, how its newest
 * review ended or stands, its round and the reviewer's model. A part merged
 * without its reviewer's approval stands out, as the developer confirms it.
 */
function PartReviews({ parts }: { parts: LadoPartReviewSummary[] }) {
	const { t } = useTranslation();
	return (
		<ul className="flex flex-col pl-3.5 text-xs text-muted-foreground" aria-label={t("lado.verify.review.parts")} data-testid="lado-verify-part-reviews">
			{parts.map((part) => (
				<li key={part.part} className="flex min-w-0 items-center gap-2" data-testid="lado-verify-part-review" data-part={part.part} data-state={part.state}>
					<span className="font-mono text-foreground">{part.part}</span>
					<span
						className={cn(
							part.state === "handed_off" || part.state === "failed" ? "text-[var(--color-status-needs-you)]" : "text-muted-foreground",
						)}
					>
						{ladoPartReviewStateText(t, part.state)}
					</span>
					<span className="min-w-0 truncate tabular-nums">
						{t("lado.parts.review.round", { round: part.round })}
						{part.model || part.effort ? ` · ${ladoModelEffortText(t, part.model, part.effort)}` : ""}
					</span>
				</li>
			))}
		</ul>
	);
}

/**
 * How the project's upstream shaped the commits LADO judged (issue #136): how
 * many upstream commits it left out by which pinned commit, that it judged an
 * upstream merge commit's subject alone, or why it left nothing out though
 * the project names an upstream. Hidden for a pull request the upstream did
 * not touch.
 */
function CommitUpstream({ verification }: { verification: LadoVerification }) {
	const { t } = useTranslation();
	const upstream = ladoCommitUpstream(verification);
	if (!upstream) return null;
	const at = ladoUpstreamRefText(upstream);
	const text = upstream.error
		? t(upstream.error === "remote_changed" ? "lado.verify.commits.upstreamRemoteChanged" : "lado.verify.commits.upstreamRefMissing", { at })
		: upstream.excluded > 0
			? t("lado.verify.commits.upstreamExcluded", { count: upstream.excluded, at })
			: upstream.sync
				? t("lado.verify.commits.upstreamMergeOnly", { at })
				: "";
	if (!text) return null;
	return (
		<p
			className={cn("truncate pl-3.5 text-xs", upstream.error ? "text-[var(--color-status-needs-you)]" : "text-muted-foreground")}
			title={upstream.sha ? `${upstream.ref} ${upstream.sha}` : upstream.ref}
			data-testid="lado-verify-commits-upstream"
			data-error={upstream.error || undefined}
		>
			{text}
		</p>
	);
}

/**
 * The files the remote base branch changed that this head changed too or the
 * plan names: the first ones LADO kept, then how many more there are.
 */
function OverlapFiles({ item }: { item: LadoVerifyItem }) {
	const { t } = useTranslation();
	const files = item.details.overlap ?? [];
	if (files.length === 0) return null;
	const rest = Math.max(0, (item.details.overlapCount ?? 0) - files.length);
	return (
		<ul className="flex min-w-0 flex-col pl-3.5 text-xs text-muted-foreground" data-testid="lado-verify-overlap">
			{files.map((file) => (
				<li key={file} className="truncate font-mono" title={file}>
					{file}
				</li>
			))}
			{rest > 0 ? <li>{t("lado.verify.base.overlapMore", { count: rest })}</li> : null}
		</ul>
	);
}

/**
 * The uncommitted or untracked files that keep the checks waiting on a
 * worktree that is at the head (#22): the first ones LADO kept, then how
 * many more there are.
 */
function DirtyFiles({ item }: { item: LadoVerifyItem }) {
	const { t } = useTranslation();
	const files = item.details.dirty ?? [];
	if (files.length === 0) return null;
	const rest = Math.max(0, (item.details.dirtyCount ?? 0) - files.length);
	return (
		<ul className="flex min-w-0 flex-col pl-3.5 text-xs text-muted-foreground" data-testid="lado-verify-dirty">
			{files.map((file) => (
				<li key={file} className="truncate font-mono" title={file}>
					{file}
				</li>
			))}
			{rest > 0 ? <li>{t("lado.verify.commands.dirtyMore", { count: rest })}</li> : null}
		</ul>
	);
}

/** Up to three names, then how many more of the total. */
function nameList(t: TFunction, names: readonly string[], total = names.length): string {
	const shown = names.slice(0, LISTED).join(", ");
	return total > LISTED ? t("lado.verify.more", { names: shown, rest: total - Math.min(names.length, LISTED) }) : shown;
}

const passedCheck = (status: string) => status === "passed" || status === "skipped";
const failedCheck = (status: string) => status === "failed" || status === "cancelled";
const finishedRun = (run: LadoVerifyCommandRun) => run.status === "passed" || run.status === "failed" || run.status === "timed_out" || run.status === "error";

// How often an enforced rule may block a pull request's heads after fix
// requests before LADO hands it to the developer (domain.LadoRuleBlockLimit);
// the item's details carry it, this is for a daemon that left it out.
const LADO_RULE_BLOCK_LIMIT = 2;

// The worker's reviewer that AO does not know (service/ladoverify/review.go planReviewer).
const unknownReviewer = /^unknown reviewer (.+); AO chose$/;

/**
 * The item's one muted line: what passed, what LADO waits for, what failed
 * or what the developer is asked to confirm, from the item's details. A
 * code this app does not know yet reads as its task reason or as is.
 */
function itemDetail(t: TFunction, item: LadoVerifyItem, verification: LadoVerification): string {
	const { code, details } = item;
	if (code === "not_required") return t("lado.verify.notRequired");
	// A rule in observe mode turns what it would have blocked into info, the
	// original code in observed; an enforced rule still blocked after its fix
	// requests goes to the developer (#124). Both lines add what the item
	// found, as the original verdict would have said it.
	if (code === "rule_observed" || code === "rule_block_limit") {
		const original = code === "rule_observed" ? details.observed : item.kind === "commit_messages" ? "commit_messages_failed" : undefined;
		const originalText = original ? ladoReasonText(t, original) : "";
		const head =
			code === "rule_observed"
				? t("lado.verify.ruleObserved", { code: originalText })
				: t("lado.verify.ruleBlockLimit", { limit: details.blockLimit ?? LADO_RULE_BLOCK_LIMIT });
		const found = original ? itemDetail(t, { ...item, code: original as LadoVerifyItem["code"], outcome: "fail" }, verification) : "";
		return found && found !== originalText ? `${head} · ${found}` : head;
	}
	const fallback = code ? ladoReasonText(t, code) : "";
	switch (item.kind) {
		case "required_checks": {
			if (code === "none_reported") return t("lado.verify.checks.noneReported");
			const checks = details.checks ?? [];
			const required = checks.filter((check) => check.required);
			// A context the ruleset requires that the head has no check for yet waits too.
			const unreported = (details.required ?? []).filter((name) => !checks.some((check) => check.name.toLowerCase() === name.toLowerCase()));
			if (item.outcome === "fail") {
				const failed = required.filter((check) => failedCheck(check.status)).map((check) => check.name);
				return failed.length > 0 ? t("lado.verify.failed", { names: nameList(t, failed) }) : fallback;
			}
			if (item.outcome === "wait") {
				const waiting = [...required.filter((check) => !passedCheck(check.status) && !failedCheck(check.status)).map((check) => check.name), ...unreported];
				return waiting.length > 0 ? t("lado.verify.checks.waiting", { names: nameList(t, waiting) }) : fallback;
			}
			return t("lado.verify.checks.passed", {
				passed: required.filter((check) => passedCheck(check.status)).length,
				count: required.length + unreported.length,
			});
		}
		case "commands": {
			const runs = details.runs ?? [];
			const named = (status: LadoVerifyCommandRun["status"][]) => runs.filter((run) => status.includes(run.status)).map((run) => run.name);
			switch (code) {
				case "none_configured":
					return t("lado.verify.commands.noneConfigured");
				case "no_tests":
					return t("lado.verify.commands.noTests");
				case "commands_running":
					return t("lado.verify.commands.finished", { done: runs.filter(finishedRun).length, count: runs.length });
				case "commands_failed": {
					const failed = named(["failed", "error"]);
					return failed.length > 0 ? t("lado.verify.failed", { names: nameList(t, failed) }) : fallback;
				}
				case "command_timed_out": {
					const late = named(["timed_out"]);
					return late.length > 0 ? t("lado.verify.commands.timedOut", { names: nameList(t, late) }) : fallback;
				}
				case "worktree_dirty": {
					// A daemon that could not list the files sends only the code.
					const count = Math.max(details.dirtyCount ?? 0, details.dirty?.length ?? 0);
					return count > 0 ? t("lado.verify.commands.dirty", { count }) : fallback;
				}
				default:
					break;
			}
			if (code) return fallback;
			return t("lado.verify.commands.passed", { passed: named(["passed"]).length, count: runs.length });
		}
		case "commit_messages": {
			const commits = details.commits ?? [];
			const results: string[] = commits.map((commit) => commit.result);
			if (details.prTitle) results.push(details.prTitle.result);
			if (code === "commit_messages_failed") return t("lado.verify.commits.notKorean", { count: results.filter((result) => result === "not_korean").length });
			if (code === "commit_messages_unclear") {
				return t("lado.verify.commits.unclear", { count: results.filter((result) => result === "unclear" || result === "body_unclear").length });
			}
			return code ? fallback : t("lado.verify.commits.passed", { count: commits.length });
		}
		case "paths": {
			if (code === "protected_path") return t("lado.verify.paths.protected", { paths: nameList(t, details.protected ?? []) });
			if (code === "outside_plan") {
				const outside = details.outsidePlan ?? [];
				const count = Math.max(details.outsideCount ?? 0, outside.length);
				return t("lado.verify.paths.outside", { count, paths: nameList(t, outside, count) });
			}
			return code ? fallback : t("lado.verify.paths.passed");
		}
		case "base_branch": {
			const branch = details.branch ?? "";
			switch (code) {
				case "base_moved":
					return t("lado.verify.base.moved", { count: Math.max(1, details.moved?.length ?? 0), branch, remote: details.remote ?? "" });
				case "reflog_off":
					return t("lado.verify.base.reflogOff", { branch });
				case "already_on_base":
					return t("lado.verify.base.alreadyOnBase", { branch });
				case "base_deleted":
					return t("lado.verify.base.deleted", { branch });
				case "no_local_branch":
					return t("lado.verify.base.noLocalBranch", { branch });
				case "base_advanced":
					return t("lado.verify.base.advanced", { branch });
				case "base_overlap":
					return t("lado.verify.base.overlap", { count: Math.max(1, details.overlapCount ?? 0, details.overlap?.length ?? 0), branch });
				// The PR's repository, not the issue's (#59).
				case "pr_repo_not_in_workspace":
					return details.prRepo ? t("lado.verify.base.prRepoNotInWorkspace", { repo: details.prRepo }) : fallback;
				case "base_not_default":
					return details.defaultBranch
						? t("lado.verify.base.notDefault", {
								branch,
								dispatchBranch: details.dispatchBranch || branch,
								defaultBranch: details.defaultBranch,
							})
						: fallback;
				default:
					break;
			}
			return code ? fallback : t("lado.verify.base.passed", { branch });
		}
		case "protection": {
			switch (code) {
				case "unprotected": {
					const missing = (details.missing ?? []).map((part) => ladoProtectionPartText(t, part)).join(", ");
					// GitLab has protected branches and project settings, not rulesets (#21).
					return details.provider === "gitlab"
						? t("lado.verify.protection.unprotectedGitlab", { missing })
						: t("lado.verify.protection.unprotected", { missing });
				}
				case "protection_unknown":
					return details.error ? t("lado.verify.protection.unknownError", { error: details.error }) : t("lado.verify.protection.unknown");
				case "unprotected_gitlab":
					return t("lado.verify.protection.gitlab");
				default:
					break;
			}
			return code ? fallback : t("lado.verify.protection.passed", { branch: details.branch ?? "" });
		}
		case "review": {
			const parts: string[] = [];
			const rounds = details.rounds ?? 0;
			// The AO review of a run in parts reads the boundaries between its parts (#106).
			if (ladoReviewBoundary(details)) parts.push(t("lado.verify.review.boundary"));
			if (ladoPartReviewUnapproved(item)) {
				const unapproved = ladoUnapprovedParts(details).map((part) => `${part.part} (${ladoPartReviewStateText(t, part.state)})`);
				parts.push(t("lado.verify.review.partsUnapproved", { parts: nameList(t, unapproved) }));
			} else if (code === "review_pending" || code === "changes_requested") {
				parts.push(fallback);
				if (rounds > 0) parts.push(t("lado.verify.review.round", { round: rounds, max: REVIEW_ROUNDS }));
				// The review runs alongside the checks (#107).
				if (details.running) parts.push(t("lado.verify.review.running"));
			} else if (code === "review_inconclusive") parts.push(t("lado.verify.review.inconclusive", { max: REVIEW_ROUNDS }));
			else parts.push(code ? fallback : t("lado.verify.review.passed"));
			const note = details.note ?? "";
			const reviewer = unknownReviewer.exec(note)?.[1];
			if (reviewer) parts.push(t("lado.verify.review.unknownReviewer", { reviewer }));
			else if (note) parts.push(note);
			return parts.filter(Boolean).join(" · ");
		}
		case "evidence": {
			if (!details.fileVersion) return t("lado.verify.evidence.noFile");
			if (details.fileHead && details.fileHead !== verification.headSha) return t("lado.verify.evidence.staleFile");
			const criteria = verification.evidence;
			return t("lado.verify.evidence.linked", { linked: criteria.filter((criterion) => criterion.state === "linked").length, count: criteria.length });
		}
		// The SQL files the head adds (issue #97); whether LADO applied them
		// is in the database change panel below, outside the record.
		case "db_changes": {
			const files = details.files ?? [];
			switch (code) {
				case "no_db_changes":
					return t("lado.verify.db.none");
				case "db_change_secrets_missing":
					return t("lado.verify.db.secretsMissing");
				case "db_change_applied_modified":
					return t("lado.verify.db.appliedModified", { count: Math.max(1, details.modified?.length ?? 0) });
				case "db_change_unplanned":
					return t("lado.verify.db.unplanned", { count: files.length });
				default:
					break;
			}
			if (code) return fallback;
			const afterDeploy = files.filter((file) => file.phase === "after_deploy").length;
			return afterDeploy > 0
				? t("lado.verify.db.filesAfterDeploy", { count: files.length, after: afterDeploy })
				: t("lado.verify.db.files", { count: files.length });
		}
		// The enforce completion check of the run (issue #122): whether the
		// judge found the plan's conditions done at a head the PR holds.
		case "completion": {
			const missing = details.missing ?? [];
			switch (code) {
				case "completion_pending":
					return t("lado.verify.completion.pending");
				case "completion_incomplete":
					return missing.length > 0
						? t("lado.verify.completion.incomplete", { conditions: missing.join(", ") })
						: t("lado.reason.completion_incomplete");
				case "completion_stale":
					return t("lado.verify.completion.stale");
				case "completion_escalated":
					switch (details.escalation) {
						case "same_reason":
							return t("lado.verify.completion.escalatedSameReason");
						case "max_checks":
							return t("lado.verify.completion.escalatedMaxChecks");
						case "judge_failed":
							return t("lado.verify.completion.escalatedJudgeFailed");
						default:
							return t("lado.reason.completion_escalated");
					}
				case "completion_released":
					return t("lado.verify.completion.released");
				default:
					break;
			}
			return code ? fallback : t("lado.verify.completion.passed");
		}
	}
}

/**
 * Posts the approved head's lado/integration status again, as after its token
 * was fixed: the daemon stops trying after twelve failed posts (S8 of #15).
 */
export function LadoRepostStatus({ projectId, sessionId, prUrl }: { projectId: string; sessionId: string; prUrl?: string }) {
	const { t } = useTranslation();
	const repost = useRepostLadoIntegrationStatus(projectId, sessionId);
	return (
		<div className="flex flex-col items-start gap-0.5">
			{/* Pulled left by its padding, so the label lines up with the line above. */}
			<Button
				type="button"
				variant="ghost"
				size="sm"
				className="-ml-2 h-6 px-2 text-muted-foreground hover:text-foreground"
				disabled={repost.isPending}
				onClick={() => repost.mutate(prUrl)}
				data-testid="lado-repost-status"
			>
				{/* The app styles buttons outside Tailwind's layers, so the type sits on the span. */}
				<span className="text-xs">{repost.isPending ? t("lado.verify.repostingStatus") : t("lado.verify.repostStatus")}</span>
			</Button>
			{repost.error ? (
				<p className="text-caption leading-4 text-error" role="alert">
					{ladoErrorText(t, repost.error)}
				</p>
			) : null}
		</div>
	);
}

/** Runs every check command again on the head; the commands row waits for them. */
function RunAgain({ projectId, sessionId }: { projectId: string; sessionId: string }) {
	const { t } = useTranslation();
	const run = useRunLadoChecks(projectId, sessionId);
	return (
		<div className="flex flex-col items-start gap-0.5">
			{/* Pulled left by its padding, so the label lines up with the commands. */}
			<Button
				type="button"
				variant="ghost"
				size="sm"
				className="-ml-2 h-6 px-2 text-muted-foreground hover:text-foreground"
				disabled={run.isPending}
				onClick={() => run.mutate()}
			>
				{/* The app styles buttons outside Tailwind's layers, so the type sits on the span. */}
				<span className="text-xs">{run.isPending ? t("lado.verify.runningAgain") : t("lado.verify.runAgain")}</span>
			</Button>
			{run.error ? (
				<p className="text-caption leading-4 text-error" role="alert">
					{ladoErrorText(t, run.error)}
				</p>
			) : null}
		</div>
	);
}

const runStatusKeys: Record<NonNullable<LadoVerifyCommandRun["status"]>, MessageKey> = {
	running: "lado.verify.run.running",
	passed: "lado.verify.run.passed",
	failed: "lado.verify.run.failed",
	timed_out: "lado.verify.run.timedOut",
	cancelled: "lado.verify.run.cancelled",
	error: "lado.verify.run.error",
};

function runStatusText(t: TFunction, run: LadoVerifyCommandRun): string {
	if (!run.status) return t("lado.verify.run.notStarted");
	if (run.status === "failed" && run.exitCode !== null) return t("lado.verify.run.exited", { code: run.exitCode });
	return t(runStatusKeys[run.status]);
}

/** The commands that ran on the head, then a quiet way to run them all again while the PR is open. */
function CommandRuns({
	projectId,
	sessionId,
	runs,
	canRun,
}: {
	projectId: string;
	sessionId: string;
	runs: readonly LadoVerifyCommandRun[];
	canRun: boolean;
}) {
	return (
		<div className="flex flex-col gap-1 pt-1 pl-3.5">
			<ul className="flex flex-col gap-1" data-testid="lado-verify-commands">
				{runs.map((run) => (
					<CommandRun key={run.name} sessionId={sessionId} run={run} />
				))}
			</ul>
			{canRun ? <RunAgain projectId={projectId} sessionId={sessionId} /> : null}
		</div>
	);
}

/** One command's state and time, with its output folded until asked for. */
function CommandRun({ sessionId, run }: { sessionId: string; run: LadoVerifyCommandRun }) {
	const { t } = useTranslation();
	const [open, setOpen] = useState(false);
	const log = useLadoCheckLog(sessionId, run.checkRunId, run.status, open);
	return (
		<li className="flex min-w-0 flex-col gap-1" data-testid="lado-verify-command">
			<div className="flex min-w-0 items-center gap-1.5 text-xs">
				<span className="min-w-0 truncate text-foreground">{run.name}</span>
				<span aria-hidden="true" className="text-passive">·</span>
				<span className="shrink-0 text-muted-foreground">{runStatusText(t, run)}</span>
				{run.status && run.status !== "running" && run.durationMs > 0 ? (
					<>
						<span aria-hidden="true" className="text-passive">·</span>
						<span className="shrink-0 tabular-nums text-muted-foreground">{formatDuration(run.durationMs)}</span>
					</>
				) : null}
				{/* Output shows once the command ended: while it runs there is none to read yet. */}
				{run.checkRunId && finishedRun(run) ? (
					<Pressable
						type="button"
						aria-expanded={open}
						aria-label={t("lado.verify.run.outputOf", { name: run.name })}
						onClick={() => setOpen((current) => !current)}
						className="ml-auto flex shrink-0 items-center gap-1 rounded-sm text-muted-foreground outline-none hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring"
					>
						{/* The app styles buttons outside Tailwind's layers, so the type sits on the span. */}
						<span className="text-xs">{t("lado.verify.run.output")}</span>
						<ChevronDown aria-hidden="true" className={cn("size-icon-xs transition-transform duration-fast", open && "rotate-180")} />
					</Pressable>
				) : null}
			</div>
			{open ? (
				log.isPending ? (
					<p className="text-xs text-muted-foreground" role="status">{t("common.loading")}</p>
				) : log.isError ? (
					<p className="text-xs text-error" role="alert">{ladoErrorText(t, log.error)}</p>
				) : log.data ? (
					<pre
						className="settings-thin-scrollbar max-h-48 overflow-auto whitespace-pre-wrap break-all rounded-md bg-(--color-bg-secondary) px-2.5 py-2 font-mono text-caption leading-4 text-foreground"
						data-testid="lado-verify-log"
					>
						{log.data}
					</pre>
				) : (
					<p className="text-xs text-muted-foreground">{t("lado.verify.run.noOutput")}</p>
				)
			) : null}
		</li>
	);
}

const evidenceStateKeys: Record<LadoEvidenceCriterion["state"], MessageKey> = {
	linked: "lado.verify.evidence.state.linked",
	claimed: "lado.verify.evidence.state.claimed",
	inferred: "lado.verify.evidence.state.inferred",
	stale: "lado.verify.evidence.state.stale",
};

const refKindKeys: Partial<Record<LadoEvidenceCriterion["refs"][number]["kind"], MessageKey>> = {
	pr_check: "lado.verify.ref.check",
	lado_check_run: "lado.verify.ref.command",
	commit: "lado.verify.ref.commit",
	claim: "lado.verify.ref.claim",
	review_run: "lado.verify.ref.review",
};

/**
 * Each acceptance criterion of the approved plan with what backs it: records
 * LADO matched, the worker's claim alone, nothing (inferred), or an evidence
 * file about another head. Folded until asked for; the criteria's words come
 * from the pinned plan once it opens.
 */
function EvidenceList({ execution, verification }: { execution: LadoExecution; verification: LadoVerification }) {
	const { t } = useTranslation();
	const [open, setOpen] = useState(false);
	const plan = useLadoPlan(open ? execution.plan.revisionId : null);
	const criteria = plan.data?.plan.acceptanceCriteria ?? [];
	// A command's check run reads as the command's name.
	const commandNames = new Map<string, string>();
	for (const item of verification.items) {
		if (item.kind !== "commands") continue;
		for (const run of item.details.runs ?? []) if (run.checkRunId) commandNames.set(run.checkRunId, run.name);
	}
	return (
		<div className="flex flex-col gap-1.5 pt-1 pl-3.5">
			<Pressable
				type="button"
				aria-expanded={open}
				onClick={() => setOpen((current) => !current)}
				className="flex w-fit items-center gap-1 rounded-sm text-muted-foreground outline-none hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring"
			>
				{/* The app styles buttons outside Tailwind's layers, so the type sits on the span. */}
				<span className="text-xs">{t("lado.verify.evidence.toggle")}</span>
				<ChevronDown aria-hidden="true" className={cn("size-icon-xs transition-transform duration-fast", open && "rotate-180")} />
			</Pressable>
			{open ? (
				<ol className="flex flex-col gap-1.5" data-testid="lado-verify-evidence">
					{verification.evidence.map((criterion) => (
						<li key={criterion.index} className="flex min-w-0 flex-col gap-0.5 text-xs" data-testid="lado-verify-criterion" data-state={criterion.state}>
							<p className="break-words text-foreground">
								<span className="tabular-nums text-muted-foreground">{criterion.index}.</span>{" "}
								{criteria[criterion.index - 1] ?? t("lado.verify.evidence.criterion", { number: criterion.index })}
							</p>
							<p className="break-words text-muted-foreground">
								{t(evidenceStateKeys[criterion.state])}
								{criterion.refs.map((reference, index) => {
									const key = refKindKeys[reference.kind];
									if (!key) return null;
									return (
										<span key={`${reference.kind}:${reference.key}:${index}`}>
											{" · "}
											{t(key)} <EvidenceRefValue kind={reference.kind} value={refValue(reference, commandNames)} />
										</span>
									);
								})}
							</p>
						</li>
					))}
				</ol>
			) : null}
		</div>
	);
}

const runStateKeys: Record<LadoRunEvidence["state"], MessageKey> = {
	present: "lado.verify.runEvidence.present",
	none: "lado.verify.runEvidence.none",
	not_applicable: "lado.verify.runEvidence.notApplicable",
};

/**
 * The run evidence's one line under the evidence item (issue #123): whether
 * the worker reported running the change, that the head holds a verify skill
 * it reported no run of, or that LADO could not look for one. A record from
 * before the run evidence has no run and shows no line.
 */
function runEvidenceText(t: TFunction, run: LadoRunEvidence): string {
	const parts = [t(runStateKeys[run.state])];
	if (run.verifySkillUnread) parts.push(t("lado.verify.runEvidence.skillUnread"));
	else if (run.state === "none" && run.verifySkill) parts.push(t("lado.verify.runEvidence.skillNotRun", { path: run.verifySkill }));
	return parts.join(" · ");
}

function RunEvidenceLine({ run }: { run: LadoRunEvidence }) {
	const { t } = useTranslation();
	const text = runEvidenceText(t, run);
	return (
		<p className="truncate pl-3.5 text-xs text-muted-foreground" title={text} data-testid="lado-verify-run" data-state={run.state}>
			{text}
		</p>
	);
}

/** Whether the run section holds anything the worker wrote. */
function runReported(run: LadoRunEvidence): boolean {
	return Boolean(run.skill || run.result || run.reason || run.steps.length > 0 || run.artifacts.length > 0);
}

/**
 * What the worker wrote in the evidence file's run section, folded until asked
 * for: the skill it ran, its steps, the result, why there was nothing to run,
 * and its screenshots and logs with the version AO holds of each. These are
 * the worker's words, not LADO's finding, and the toggle says so.
 */
function RunEvidenceList({ run }: { run: LadoRunEvidence }) {
	const { t } = useTranslation();
	const [open, setOpen] = useState(false);
	return (
		<div className="flex flex-col gap-1.5 pt-1 pl-3.5">
			<Pressable
				type="button"
				aria-expanded={open}
				onClick={() => setOpen((current) => !current)}
				className="flex w-fit items-center gap-1 rounded-sm text-muted-foreground outline-none hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring"
			>
				{/* The app styles buttons outside Tailwind's layers, so the type sits on the span. */}
				<span className="text-xs">{t("lado.verify.runEvidence.toggle")}</span>
				<ChevronDown aria-hidden="true" className={cn("size-icon-xs transition-transform duration-fast", open && "rotate-180")} />
			</Pressable>
			{open ? (
				<div className="flex min-w-0 flex-col gap-1 text-xs" data-testid="lado-verify-run-report">
					{run.skill ? <p className="break-words text-muted-foreground">{t("lado.verify.runEvidence.skill", { skill: run.skill })}</p> : null}
					{run.steps.length > 0 ? (
						<>
							<p className="text-muted-foreground">{t("lado.verify.runEvidence.steps", { count: run.steps.length })}</p>
							<ol className="flex list-decimal flex-col gap-0.5 pl-4 text-foreground" data-testid="lado-verify-run-steps">
								{run.steps.map((step, index) => (
									<li key={`${index}:${step}`} className="break-words">
										{step}
									</li>
								))}
							</ol>
						</>
					) : null}
					{run.result ? <p className="break-words text-foreground">{t("lado.verify.runEvidence.result", { result: run.result })}</p> : null}
					{run.reason ? <p className="break-words text-foreground">{t("lado.verify.runEvidence.reason", { reason: run.reason })}</p> : null}
					{run.artifacts.length > 0 ? (
						<>
							<p className="text-muted-foreground">{t("lado.verify.runEvidence.artifacts", { count: run.artifacts.length })}</p>
							<ul className="flex flex-col gap-0.5 pl-4" data-testid="lado-verify-run-artifacts">
								{run.artifacts.map((artifact) => (
									<li key={artifact.path} className="min-w-0 break-all" data-state={artifact.state}>
										<span className="font-mono text-foreground">{artifact.path}</span>{" "}
										<span className="text-muted-foreground">{artifactStateText(t, artifact)}</span>
									</li>
								))}
							</ul>
						</>
					) : null}
				</div>
			) : null}
		</div>
	);
}

/** The version AO holds of an attachment, or why there is none to name. */
function artifactStateText(t: TFunction, artifact: LadoRunArtifact): string {
	switch (artifact.state) {
		case "found":
			return t("lado.verify.runEvidence.artifactVersion", { version: artifact.version });
		case "missing":
			return t("lado.verify.runEvidence.artifactMissing");
		case "unread":
			return t("lado.verify.runEvidence.artifactUnread");
	}
}

function refValue(reference: LadoEvidenceCriterion["refs"][number], commandNames: ReadonlyMap<string, string>): string {
	switch (reference.kind) {
		case "commit":
			return (reference.sha || reference.key).slice(0, 7);
		case "lado_check_run":
			return commandNames.get(reference.key) ?? reference.key;
		default:
			return reference.key;
	}
}

/** Names and SHAs are code-like; a claim is the worker's own words. */
function EvidenceRefValue({ kind, value }: { kind: string; value: string }): ReactNode {
	if (!value) return null;
	return kind === "claim" ? <span className="text-foreground">{value}</span> : <span className="font-mono">{value}</span>;
}

/**
 * The developer's next decision on a run's pull request head: approve its
 * integration, which the desktop app confirms, or merge the approved head
 * through AO's merge route. A cancelled confirmation changes nothing; a
 * refusal shows the daemon's reason under the control. A merge offers squash
 * or a merge commit (issue #136): an upstream sync pull request merges with a
 * merge commit by default and warns, without stopping it, when squash is
 * picked, which would drop the upstream's history.
 */
export function LadoIntegrationAction({
	projectId,
	sessionId,
	action,
	pr,
	headSha,
	task = false,
	upstreamSync = false,
	placement = "inline",
	className,
}: {
	projectId: string;
	sessionId: string;
	action: "approve" | "merge";
	pr: { number: number; url: string };
	headSha?: string;
	/** The approval names every open pull request of the task together (#64). */
	task?: boolean;
	/** LADO verified the pull request as an upstream sync (ladoUpstreamSyncPR). */
	upstreamSync?: boolean;
	/** "footer" lays the action out for a dialog footer. */
	placement?: "inline" | "footer";
	className?: string;
}) {
	const { t } = useTranslation();
	const approve = useApproveLadoIntegration(projectId, sessionId);
	const merge = useMergeLadoPR(projectId, sessionId);
	// The developer's pick; until there is one the menu shows the default.
	const [chosen, setChosen] = useState<LadoMergeMethod | null>(null);
	const method: LadoMergeMethod = chosen ?? (upstreamSync ? "merge" : "squash");
	// A merge that went through leaves the button off until the PR shows it
	// merged and the action leaves (U6 of #15); AO sees the merge on its next
	// read of the PR.
	const merged = action === "merge" && merge.isSuccess;
	const busy = approve.isPending || merge.isPending || merged;
	const error = action === "approve" ? approve.error : merge.error;
	const label =
		action === "approve"
			? approve.isPending
				? t("lado.verify.approving")
				: task
					? t("lado.verify.approveTask")
					: t("lado.verify.approve")
			: merge.isPending
				? t("lado.verify.merging")
				: merged
					? t("lado.verify.mergeSent")
					: t("lado.verify.merge");
	const footer = placement === "footer";
	const methodOptions: SettingsOption<LadoMergeMethod>[] = [
		{ value: "merge", label: t("lado.verify.mergeMethod.merge") },
		{ value: "squash", label: t("lado.verify.mergeMethod.squash") },
	];
	return (
		<div className={cn("flex min-w-0 flex-col gap-1", footer ? "items-end" : "items-start")}>
			<div className="flex min-w-0 items-center gap-2">
				{action === "merge" ? (
					<SettingsOptionMenu
						aria-label={t("lado.verify.mergeMethod.label")}
						value={method}
						options={methodOptions}
						disabled={busy}
						triggerClassName="w-fit"
						menuAlign={footer ? "end" : "start"}
						onChange={setChosen}
					/>
				) : null}
				<Button
					type="button"
					variant="primary"
					size={footer ? "default" : "sm"}
					className={className}
					disabled={busy || (action === "merge" && !headSha)}
					onClick={() => {
						if (action === "approve") approve.mutate();
						else if (headSha) {
							const send = ladoMergeMethodToSend(upstreamSync, chosen);
							merge.mutate(send ? { number: pr.number, url: pr.url, headSha, method: send } : { number: pr.number, url: pr.url, headSha });
						}
					}}
				>
					{/* The app styles buttons outside Tailwind's layers, so the type sits on the span. */}
					<span className={footer ? "text-sm" : "text-xs font-medium"}>{label}</span>
				</Button>
			</div>
			{action === "merge" && upstreamSync && method === "squash" ? (
				<p
					className={cn("max-w-md text-caption leading-4 text-[var(--color-status-needs-you)]", footer && "text-right")}
					role="note"
					data-testid="lado-merge-squash-warning"
				>
					{t("lado.verify.mergeMethod.squashWarning")}
				</p>
			) : null}
			{error ? (
				<p className="text-caption leading-4 text-error" role="alert" data-testid="lado-integration-error">
					{ladoErrorText(t, error)}
				</p>
			) : null}
		</div>
	);
}
