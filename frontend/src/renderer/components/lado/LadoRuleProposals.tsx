// LADO fork: the rule change proposals waiting for the developer (issue #125,
// HAR-006 in docs/LJY-PRD/HARNESS.md §8; cases and means #278). Each card
// shows the proposal's name, the means it chose and the failure case first;
// the check the means runs, the stronger means it left out and why, the
// review comments, verification failures and chat corrections it came from,
// and the critiques it survived open on demand. An add proposal's approval
// opens its text to edit and its scope to change, with the impact of the
// scope chosen; an issue proposal's opens the issue it files, title and body
// to edit, in the project and repository chosen, and then shows how the
// filing went. Rejecting takes a reason later runs read. A retire proposal
// archives its target rule; once that rule changed some other way the
// proposal is stale and cannot be approved. A proposal made before means
// cannot be approved until a run judges it again.
import { ChevronDown } from "@/components/app-icons";
import type { TFunction } from "i18next";
import { useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { useLadoRepositories } from "../../hooks/useLado";
import {
	useApproveLadoRuleProposal,
	useLadoRuleProposalProjects,
	useLadoRuleProposals,
	useRejectLadoRuleProposal,
	type LadoRuleProposalProject,
} from "../../hooks/useLadoRuleProposals";
import type { LadoRule, LadoRuleImpact } from "../../lib/lado";
import { ladoErrorText } from "../../lib/lado-errors";
import {
	LADO_RULE_PROPOSAL_INSTRUCTION_MAX,
	LADO_RULE_PROPOSAL_REASON_MAX,
	ladoRuleCritiqueLensKeys,
	ladoRuleCritiqueVerdictKeys,
	ladoRuleFilingKeys,
	ladoRuleIssueApproval,
	ladoRuleMeansKeys,
	ladoRuleProposalApproval,
	ladoRuleProposalImpact,
	ladoRuleProposalInterrupted,
	ladoRuleProposalKindKeys,
	ladoRuleProposalPRLabel,
	ladoRuleProposalShown,
	ladoRuleProposalStateKeys,
	ladoRuleProposalWaiting,
	ladoRuleRoleKey,
	type LadoRuleEvidence,
	type LadoRuleIssueDraftEdit,
	type LadoRuleProposal,
	type LadoRuleProposalScope,
} from "../../lib/lado-rule-proposals";
import { ladoRuleName } from "../../lib/lado-rules";
import { cn } from "../../lib/utils";
import { ConfirmDialog } from "../ConfirmDialog";
import { ProductExternalLink } from "../ProductExternalLink";
import { SettingsOptionMenu, type SettingsOption } from "../settings/SettingsOptionMenu";
import { SettingsSection } from "../settings/SettingsSection";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import { Pressable } from "../ui/pressable";
import { Textarea } from "../ui/textarea";

const fieldClass = "settings-field-control rounded-md!";

/** "acme/demo#12" from "github:acme/demo#12" or "gitlab:group/project#7@host". */
function issueLabel(issueRef: string): string {
	return issueRef.slice(issueRef.indexOf(":") + 1).replace(/@.*$/, "");
}

type Names = { project: (projectId: string) => string; rule: (ruleId: string) => string };

function scopeLabel(t: TFunction, names: Names, proposal: LadoRuleProposal, scope: LadoRuleProposalScope): string {
	return scope === "global" || !proposal.projectId
		? t("lado.ruleProposals.scope.global")
		: t("lado.ruleProposals.scope.project", { project: names.project(proposal.projectId) });
}

type Opening = { key: number; open: boolean; proposal: LadoRuleProposal | null };

/**
 * The pending proposals, the stale ones the developer has not seen closed
 * yet, and the approved issue proposals until their task ends. rules names
 * the related and target rules.
 */
export function LadoRuleProposals({ rules }: { rules: readonly LadoRule[] }) {
	const { t } = useTranslation();
	const proposals = useLadoRuleProposals();
	const projects = useLadoRuleProposalProjects();
	const [approving, setApproving] = useState<Opening>({ key: 0, open: false, proposal: null });
	const [rejecting, setRejecting] = useState<Opening>({ key: 0, open: false, proposal: null });
	const projectNames = new Map(projects.map((project) => [project.id, project.name]));
	const ruleNames = new Map(rules.map((rule) => [rule.id, ladoRuleName(t, rule.id, rule.name)]));
	const names: Names = {
		project: (projectId) => projectNames.get(projectId) ?? projectId,
		rule: (ruleId) => ruleNames.get(ruleId) ?? ruleId,
	};
	const shown = (proposals.data ?? []).filter(ladoRuleProposalShown);
	const pending = shown.filter(ladoRuleProposalWaiting).length;

	return (
		<>
			<SettingsSection
				title={t("lado.ruleProposals.title")}
				description={t("lado.ruleProposals.description")}
				grouped
				testId="lado-rule-proposals"
				action={
					pending > 0 ? (
						<span className="text-sm tabular-nums text-settings-muted">{t("lado.ruleProposals.pendingCount", { count: pending })}</span>
					) : undefined
				}
			>
				{proposals.isPending ? (
					<p className="settings-content-row text-sm text-settings-muted" role="status">
						{t("common.loading")}
					</p>
				) : proposals.isError ? (
					<p className="settings-content-row text-xs text-error" role="alert">
						{ladoErrorText(t, proposals.error)}
					</p>
				) : shown.length === 0 ? (
					<p className="settings-content-row text-sm text-settings-muted" role="status" data-testid="lado-rule-proposals-empty">
						{t("lado.ruleProposals.empty")}
					</p>
				) : (
					shown.map((proposal) => (
						<ProposalCard
							key={proposal.id}
							proposal={proposal}
							names={names}
							onApprove={() => setApproving((current) => ({ key: current.key + 1, open: true, proposal }))}
							onReject={() => setRejecting((current) => ({ key: current.key + 1, open: true, proposal }))}
						/>
					))
				)}
			</SettingsSection>
			{approving.proposal?.kind === "issue" ? (
				<IssueApproveDialog
					key={`approve-${approving.key}`}
					open={approving.open}
					proposal={approving.proposal}
					projects={projects}
					names={names}
					onOpenChange={(open) => setApproving((current) => ({ ...current, open }))}
				/>
			) : approving.proposal ? (
				<ApproveDialog
					key={`approve-${approving.key}`}
					open={approving.open}
					proposal={approving.proposal}
					names={names}
					onOpenChange={(open) => setApproving((current) => ({ ...current, open }))}
				/>
			) : null}
			{rejecting.proposal ? (
				<RejectDialog
					key={`reject-${rejecting.key}`}
					open={rejecting.open}
					proposal={rejecting.proposal}
					onOpenChange={(open) => setRejecting((current) => ({ ...current, open }))}
				/>
			) : null}
		</>
	);
}

function Detail({ label, children, testId }: { label: string; children: ReactNode; testId?: string }) {
	return (
		<div className="flex min-w-0 flex-col gap-0.5" data-testid={testId}>
			<span className="text-caption font-medium leading-4 text-settings-muted">{label}</span>
			{children}
		</div>
	);
}

function ProposalCard({
	proposal,
	names,
	onApprove,
	onReject,
}: {
	proposal: LadoRuleProposal;
	names: Names;
	onApprove: () => void;
	onReject: () => void;
}) {
	const { t, i18n } = useTranslation();
	const stale = proposal.state === "stale";
	const retire = proposal.kind === "retire";
	const issue = proposal.kind === "issue";
	const interrupted = ladoRuleProposalInterrupted(proposal);
	const decidable = proposal.state === "pending" || stale || interrupted;
	const approveBlocked = stale || proposal.needsRejudge;
	const time = (iso: string) => new Date(iso).toLocaleString(i18n.language, { dateStyle: "medium", timeStyle: "short" });
	const title = retire ? (proposal.targetName ?? proposal.name) : proposal.name;
	const text = retire ? (proposal.targetInstruction ?? proposal.instruction) : proposal.instruction;
	const roleKey = ladoRuleRoleKey(proposal.role);
	const meta = [
		t(ladoRuleProposalKindKeys[proposal.kind]),
		proposal.means ? t(ladoRuleMeansKeys[proposal.means]) : "",
		roleKey ? t(roleKey) : "",
		issue ? "" : scopeLabel(t, names, proposal, proposal.scope),
		proposal.category,
	].filter(Boolean);
	const approveLabel = retire
		? t("lado.ruleProposals.approveRetire")
		: issue
			? t(interrupted ? "lado.ruleProposals.retry" : "lado.ruleProposals.fileIssue")
			: t("lado.ruleProposals.approve");
	const hasDetails = Boolean(proposal.check) || proposal.ruledOut.length > 0 || proposal.evidence.length > 0 || proposal.critiques.length > 0;
	return (
		<article
			className="settings-content-row flex flex-col gap-2.5"
			aria-label={title}
			data-testid="lado-rule-proposal"
			data-proposal-id={proposal.id}
			data-kind={proposal.kind}
			data-state={proposal.state}
			data-filing-state={proposal.filing?.state ?? ""}
		>
			<div className="flex items-start justify-between gap-3">
				<div className="min-w-0">
					<p className="break-words text-sm font-medium leading-5 text-settings-label">{title}</p>
					<p className="text-caption leading-4 text-settings-muted">{meta.join(" · ")}</p>
				</div>
				{decidable ? (
					<div className="flex shrink-0 items-center gap-1">
						<Button type="button" variant="ghost" size="sm" disabled={stale} onClick={onReject}>
							<span className="text-control">{t("lado.ruleProposals.reject")}</span>
						</Button>
						<Button
							type="button"
							variant="accent"
							size="sm"
							disabled={approveBlocked}
							title={stale ? t("lado.ruleProposals.staleBlocked") : proposal.needsRejudge ? t("lado.ruleProposals.rejudgeBlocked") : undefined}
							onClick={onApprove}
						>
							<span className="text-control">{approveLabel}</span>
						</Button>
					</div>
				) : null}
			</div>
			{stale ? (
				<p className="text-caption leading-4 text-status-needs-you" role="status" data-testid="lado-rule-proposal-stale">
					{t(ladoRuleProposalStateKeys.stale)} — {t("lado.ruleProposals.staleBlocked")}
				</p>
			) : null}
			{proposal.needsRejudge ? (
				<p className="text-caption leading-4 text-status-needs-you" role="status" data-testid="lado-rule-proposal-rejudge">
					{t("lado.ruleProposals.rejudgeBlocked")}
				</p>
			) : null}
			{proposal.recurrenceOf ? (
				<p className="text-caption leading-4 text-warning" role="status" data-testid="lado-rule-proposal-recurrence">
					{t("lado.ruleProposals.recurrence")}
				</p>
			) : null}
			{proposal.state === "approved" ? <FilingStatus proposal={proposal} /> : null}
			{proposal.failureCase ? (
				<Detail label={t("lado.ruleProposals.case.title")} testId="lado-rule-proposal-case">
					<Lines
						lines={[
							[t("lado.ruleProposals.case.asked"), proposal.failureCase.asked],
							[t("lado.ruleProposals.case.did"), proposal.failureCase.did],
							[t("lado.ruleProposals.case.right"), proposal.failureCase.right],
						]}
					/>
				</Detail>
			) : null}
			{issue ? (
				<Detail label={t("lado.ruleProposals.change")}>
					<p className="whitespace-pre-wrap break-words text-control leading-5 text-settings-label" data-testid="lado-rule-proposal-change">
						{proposal.change}
					</p>
				</Detail>
			) : (
				<p className="whitespace-pre-wrap break-words text-control leading-5 text-settings-label" data-testid="lado-rule-proposal-text">
					{text}
				</p>
			)}
			{retire ? (
				<>
					<Detail label={t("lado.ruleProposals.retire.lastHit")} testId="lado-rule-proposal-last-hit">
						<span className="text-control leading-4 text-settings-label">
							{proposal.targetLastHitAt ? time(proposal.targetLastHitAt) : t("lado.ruleProposals.retire.never")}
						</span>
					</Detail>
					<p className="text-caption leading-4 text-settings-muted">{t("lado.ruleProposals.retire.why")}</p>
				</>
			) : issue ? null : (
				<Detail label={t("lado.ruleProposals.enforcement")}>
					<span className="text-control leading-4 text-settings-label">{t("lado.ruleProposals.enforcementPrompt")}</span>
				</Detail>
			)}
			{hasDetails ? (
				<Folded>
					{proposal.check ? (
						<Detail label={t("lado.ruleProposals.check.title")} testId="lado-rule-proposal-check">
							<Lines
								lines={[
									[t("lado.ruleProposals.check.input"), proposal.check.input],
									[t("lado.ruleProposals.check.decides"), proposal.check.decides],
									[t("lado.ruleProposals.check.blocks"), proposal.check.blocks],
									[t("lado.ruleProposals.check.allows"), proposal.check.allows],
								]}
							/>
						</Detail>
					) : null}
					{proposal.ruledOut.length > 0 ? (
						<Detail label={t("lado.ruleProposals.ruledOut")}>
							<ul className="flex flex-col gap-1" data-testid="lado-rule-proposal-ruled-out">
								{proposal.ruledOut.map((item) => (
									<li key={item.means} className="break-words text-caption leading-4 text-settings-muted">
										<span className="text-settings-label">{t(ladoRuleMeansKeys[item.means])}</span>
										{` — ${item.why}`}
									</li>
								))}
							</ul>
						</Detail>
					) : null}
					{proposal.evidence.length > 0 ? (
						<Detail label={t("lado.ruleProposals.evidence")}>
							<ul className="flex flex-col gap-1.5">
								{proposal.evidence.map((evidence) => (
									<EvidenceItem key={evidence.signalKey} evidence={evidence} />
								))}
							</ul>
						</Detail>
					) : null}
					{proposal.critiques.length > 0 ? (
						<Detail label={t("lado.ruleProposals.critiques")}>
							<ul className="flex flex-col gap-1" data-testid="lado-rule-proposal-critiques">
								{proposal.critiques.map((critique) => (
									<li key={critique.lens} className="text-caption leading-4 text-settings-muted">
										<span className="text-settings-label">{t(ladoRuleCritiqueLensKeys[critique.lens])}</span>
										{" · "}
										<span className={cn(critique.verdict === "refute" && "text-error")}>{t(ladoRuleCritiqueVerdictKeys[critique.verdict])}</span>
										{critique.reason ? <span className="break-words">{` — ${critique.reason}`}</span> : null}
									</li>
								))}
							</ul>
						</Detail>
					) : null}
				</Folded>
			) : null}
			{proposal.relatedRules.length > 0 ? (
				<Detail label={t("lado.ruleProposals.related")}>
					<span className="text-control leading-4 text-settings-label">{proposal.relatedRules.map(names.rule).join(", ")}</span>
				</Detail>
			) : null}
			{proposal.state === "pending" && !issue ? (
				<Detail label={t("lado.ruleProposals.impact")}>
					<ImpactSummary impact={ladoRuleProposalImpact(proposal, proposal.scope)} testId="lado-rule-proposal-impact" />
				</Detail>
			) : null}
		</article>
	);
}

/** Labelled lines, such as a failure case's three. */
function Lines({ lines }: { lines: [label: string, value: string][] }) {
	return (
		<div className="flex flex-col gap-0.5">
			{lines.map(([label, value]) => (
				<p key={label} className="whitespace-pre-wrap break-words text-control leading-5 text-settings-label">
					<span className="text-settings-muted">{label}</span> {value}
				</p>
			))}
		</div>
	);
}

/** The check, the means left out, the evidence and the critiques, folded away until asked for. */
function Folded({ children }: { children: ReactNode }) {
	const { t } = useTranslation();
	const [open, setOpen] = useState(false);
	return (
		<div className="flex flex-col gap-2.5">
			<Pressable
				aria-expanded={open}
				onClick={() => setOpen((current) => !current)}
				data-testid="lado-rule-proposal-details-toggle"
				className="flex h-5 w-fit items-center gap-1 rounded-sm text-settings-muted hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring"
			>
				<span className="text-caption font-medium">{t("lado.ruleProposals.details")}</span>
				<ChevronDown aria-hidden="true" className={cn("size-icon-xs transition-transform duration-fast", open && "rotate-180")} />
			</Pressable>
			{open ? (
				<div className="flex flex-col gap-2.5" data-testid="lado-rule-proposal-details">
					{children}
				</div>
			) : null}
		</div>
	);
}

/** How an approved issue proposal's filing went: the issue, its task and its plan request. */
function FilingStatus({ proposal }: { proposal: LadoRuleProposal }) {
	const { t } = useTranslation();
	const filing = proposal.filing;
	if (!filing) return null;
	return (
		<div className="flex flex-col gap-0.5 text-caption leading-4 text-settings-muted" role="status" data-testid="lado-rule-proposal-filing">
			<span>
				{t(ladoRuleProposalStateKeys.approved)}
				{" · "}
				<span className={cn(filing.state === "interrupted" && "text-warning")}>{t(ladoRuleFilingKeys[filing.state])}</span>
			</span>
			{filing.state === "interrupted" ? (
				<span className="text-warning" data-testid="lado-rule-proposal-interrupted">
					{t("lado.ruleProposals.interruptedHint")}
				</span>
			) : null}
			{filing.issueRef || filing.taskId ? (
				<span data-testid="lado-rule-proposal-task">
					{t("lado.ruleProposals.task")}{" "}
					<span className="font-mono text-settings-label">{filing.issueRef ? issueLabel(filing.issueRef) : filing.taskId}</span>
				</span>
			) : null}
			{filing.planRequestedAt ? (
				<span data-testid="lado-rule-proposal-plan">{t("lado.ruleProposals.planRequested")}</span>
			) : filing.planError ? (
				<span className="break-words text-error" data-testid="lado-rule-proposal-plan-error">
					{t("lado.ruleProposals.planFailed", { error: filing.planError })}
				</span>
			) : null}
		</div>
	);
}

function EvidenceItem({ evidence }: { evidence: LadoRuleEvidence }) {
	const { t, i18n } = useTranslation();
	if (evidence.kind === "correction") {
		const when = evidence.occurredAt ? new Date(evidence.occurredAt).toLocaleDateString(i18n.language, { dateStyle: "medium" }) : "";
		return (
			<li className="flex min-w-0 flex-col gap-0.5" data-testid="lado-rule-proposal-evidence" data-kind={evidence.kind}>
				<span className="text-caption leading-4 text-settings-muted">
					<span className="text-settings-label">{t("lado.ruleProposals.evidenceCorrection")}</span>
					{when ? <span className="tabular-nums">{` · ${when}`}</span> : null}
					{" · "}
					{evidence.taskId ? (
						<span className="break-all font-mono">{evidence.taskId}</span>
					) : (
						t("lado.ruleProposals.evidenceNoTask")
					)}
				</span>
				{evidence.excerpt ? (
					<span className="line-clamp-3 whitespace-pre-wrap break-words text-caption leading-4 text-settings-muted">{evidence.excerpt}</span>
				) : null}
			</li>
		);
	}
	const pr = ladoRuleProposalPRLabel(evidence.prUrl);
	const where =
		evidence.kind === "review_comment"
			? evidence.file
				? `${evidence.file}${evidence.line ? `:${evidence.line}` : ""}`
				: ""
			: t("lado.ruleProposals.evidenceVerify", { name: [evidence.verifyKind, evidence.verifyName].filter(Boolean).join(" · ") });
	return (
		<li className="flex min-w-0 flex-col gap-0.5" data-testid="lado-rule-proposal-evidence" data-kind={evidence.kind}>
			<span className="text-caption leading-4 text-settings-muted">
				<ProductExternalLink
					href={evidence.url || evidence.prUrl}
					ariaLabel={t("lado.ruleProposals.openEvidence", { pr })}
					className="font-mono text-settings-label hover:text-foreground"
				>
					{pr}
				</ProductExternalLink>
				{where ? <span className="break-all">{` · ${where}`}</span> : null}
			</span>
			{evidence.excerpt ? (
				<span className="line-clamp-3 whitespace-pre-wrap break-words text-caption leading-4 text-settings-muted">{evidence.excerpt}</span>
			) : null}
		</li>
	);
}

/** The approved tasks a change sends back for review, or that none is. */
function ImpactSummary({ impact, testId }: { impact: LadoRuleImpact | undefined; testId: string }) {
	const { t } = useTranslation();
	const tasks = impact?.tasks ?? [];
	if (tasks.length === 0) {
		return (
			<span className="text-control leading-4 text-settings-label" data-testid={testId} data-count={0}>
				{t("lado.ruleProposals.impactNone")}
			</span>
		);
	}
	return (
		<div className="flex flex-col gap-1" data-testid={testId} data-count={tasks.length}>
			<span className="text-control leading-4 text-settings-label">{t("lado.ruleProposals.impactCount", { count: tasks.length })}</span>
			<ul className="flex flex-col gap-0.5">
				{tasks.map((task) => (
					<li key={task.id} className="flex min-w-0 items-baseline justify-between gap-3 text-caption leading-4" data-testid="lado-rule-proposal-impact-task">
						<span className="min-w-0 truncate text-settings-label" title={task.title}>
							{task.title}
						</span>
						<span className="shrink-0 font-mono text-settings-muted">{issueLabel(task.issueRef)}</span>
					</li>
				))}
			</ul>
		</div>
	);
}

function ApproveDialog({
	open,
	proposal,
	names,
	onOpenChange,
}: {
	open: boolean;
	proposal: LadoRuleProposal;
	names: Names;
	onOpenChange: (open: boolean) => void;
}) {
	const { t } = useTranslation();
	const approve = useApproveLadoRuleProposal();
	const nameRef = useRef<HTMLInputElement>(null);
	const retire = proposal.kind === "retire";
	const [draft, setDraft] = useState({
		name: proposal.name,
		category: proposal.category,
		instruction: proposal.instruction,
		scope: proposal.scope,
	});
	const edit = (change: Partial<typeof draft>) => {
		approve.reset();
		setDraft((current) => ({ ...current, ...change }));
	};
	const tooLong = draft.instruction.length > LADO_RULE_PROPOSAL_INSTRUCTION_MAX;
	const incomplete = !retire && (draft.name.trim() === "" || draft.instruction.trim() === "" || tooLong);
	const scopes: { value: LadoRuleProposalScope; label: string }[] = [
		...(proposal.projectId ? [{ value: "project" as const, label: scopeLabel(t, names, proposal, "project") }] : []),
		{ value: "global", label: scopeLabel(t, names, proposal, "global") },
	];
	return (
		<ConfirmDialog
			open={open}
			title={t(retire ? "lado.ruleProposals.approveDialog.retireTitle" : "lado.ruleProposals.approveDialog.title")}
			description={t(retire ? "lado.ruleProposals.approveDialog.retireDescription" : "lado.ruleProposals.approveDialog.description")}
			confirmLabel={t(retire ? "lado.ruleProposals.approveRetire" : "lado.ruleProposals.approve")}
			initialFocusRef={retire ? undefined : nameRef}
			busy={approve.isPending}
			confirmDisabled={incomplete || proposal.state !== "pending" || proposal.needsRejudge}
			error={approve.error ? ladoErrorText(t, approve.error) : null}
			onConfirm={() =>
				approve.mutate(
					{ proposalId: proposal.id, approval: ladoRuleProposalApproval(proposal, draft) },
					{ onSuccess: () => onOpenChange(false) },
				)
			}
			onOpenChange={onOpenChange}
		>
			<div className="flex flex-col gap-(--size-settings-section-inner-gap)" data-testid="lado-rule-proposal-approve">
				{retire ? (
					<div className="flex flex-col gap-1">
						<span className="text-sm font-medium text-settings-label">{proposal.targetName ?? proposal.name}</span>
						<p className="whitespace-pre-wrap break-words text-control leading-5 text-settings-muted">
							{proposal.targetInstruction ?? proposal.instruction}
						</p>
					</div>
				) : (
					<>
						<Field id={`${proposal.id}-name`} label={t("lado.ruleProposals.approveDialog.name")}>
							<Input
								ref={nameRef}
								id={`${proposal.id}-name`}
								autoComplete="off"
								value={draft.name}
								onChange={(event) => edit({ name: event.target.value })}
								className={cn(fieldClass, "h-(--size-settings-action-height)")}
							/>
						</Field>
						<Field id={`${proposal.id}-category`} label={t("lado.ruleProposals.approveDialog.category")}>
							<Input
								id={`${proposal.id}-category`}
								autoComplete="off"
								value={draft.category}
								onChange={(event) => edit({ category: event.target.value })}
								className={cn(fieldClass, "h-(--size-settings-action-height)")}
							/>
						</Field>
						<Field
							id={`${proposal.id}-instruction`}
							label={t("lado.ruleProposals.approveDialog.instruction")}
							error={tooLong ? t("lado.ruleProposals.approveDialog.instructionTooLong", { max: LADO_RULE_PROPOSAL_INSTRUCTION_MAX }) : undefined}
						>
							<Textarea
								id={`${proposal.id}-instruction`}
								value={draft.instruction}
								aria-invalid={tooLong || undefined}
								onChange={(event) => edit({ instruction: event.target.value })}
								className={cn(fieldClass, "min-h-(--size-textarea-min) resize-none py-2.5")}
							/>
						</Field>
						<div className="flex items-center justify-between gap-3">
							<span className="settings-field-label">{t("lado.ruleProposals.approveDialog.scope")}</span>
							<SettingsOptionMenu
								aria-label={t("lado.ruleProposals.approveDialog.scope")}
								value={draft.scope}
								options={scopes}
								disabled={approve.isPending}
								onChange={(scope) => edit({ scope })}
							/>
						</div>
					</>
				)}
				<div className="flex flex-col gap-1">
					<span className="settings-field-label">{t("lado.ruleProposals.impact")}</span>
					<ImpactSummary impact={ladoRuleProposalImpact(proposal, draft.scope)} testId="lado-rule-proposal-approve-impact" />
				</div>
			</div>
		</ConfirmDialog>
	);
}

/**
 * An issue proposal's approval: the issue it files, as it will go up, in the
 * project and repository chosen. Another project than the proposal's does
 * not get the original repository's links. A retry without a draft to show
 * files the proposal's own issue again.
 */
function IssueApproveDialog({
	open,
	proposal,
	projects,
	names,
	onOpenChange,
}: {
	open: boolean;
	proposal: LadoRuleProposal;
	projects: readonly LadoRuleProposalProject[];
	names: Names;
	onOpenChange: (open: boolean) => void;
}) {
	const { t } = useTranslation();
	const approve = useApproveLadoRuleProposal();
	const titleRef = useRef<HTMLInputElement>(null);
	const draft = proposal.issueDraft;
	const interrupted = ladoRuleProposalInterrupted(proposal);
	const [edit, setEdit] = useState<LadoRuleIssueDraftEdit>({
		title: draft?.title ?? "",
		body: draft?.body ?? "",
		projectId: proposal.projectId,
		repository: "",
	});
	const repositories = useLadoRepositories(edit.projectId, Boolean(draft));
	const repos = repositories.data ?? [];
	const change = (next: Partial<LadoRuleIssueDraftEdit>) => {
		approve.reset();
		setEdit((current) => ({ ...current, ...next }));
	};
	const sameProject = edit.projectId === proposal.projectId;
	const links = sameProject ? (draft?.links ?? []) : [];
	const projectOptions: SettingsOption<string>[] = [
		...(projects.some((project) => project.id === proposal.projectId) ? [] : [{ value: proposal.projectId, label: names.project(proposal.projectId) }]),
		...projects.map((project) => ({ value: project.id, label: project.name })),
	];
	const repositoryOptions: SettingsOption<string>[] = [
		...(edit.repository === "" ? [{ value: "", label: t("lado.ruleProposals.issueDialog.repositoryChoose") }] : []),
		...repos.map((repository) => ({ value: repository.ref, label: repository.name })),
	];
	const incomplete =
		Boolean(draft) && (edit.title.trim() === "" || edit.body.trim() === "" || repositories.isLoading || (repos.length > 1 && edit.repository === ""));
	const decidable = proposal.state === "pending" || interrupted;
	return (
		<ConfirmDialog
			open={open}
			title={t(interrupted ? "lado.ruleProposals.issueDialog.retryTitle" : "lado.ruleProposals.issueDialog.title")}
			description={t("lado.ruleProposals.issueDialog.description")}
			confirmLabel={t(interrupted ? "lado.ruleProposals.retry" : "lado.ruleProposals.fileIssue")}
			initialFocusRef={draft ? titleRef : undefined}
			busy={approve.isPending}
			confirmDisabled={incomplete || !decidable}
			error={approve.error ? ladoErrorText(t, approve.error) : null}
			onConfirm={() =>
				approve.mutate({ proposalId: proposal.id, approval: ladoRuleIssueApproval(proposal, edit) }, { onSuccess: () => onOpenChange(false) })
			}
			onOpenChange={onOpenChange}
		>
			<div className="flex flex-col gap-(--size-settings-section-inner-gap)" data-testid="lado-rule-proposal-issue-approve">
				<p className="text-control leading-5 text-warning" role="note" data-testid="lado-rule-proposal-issue-public">
					{t("lado.ruleProposals.issueDialog.public")}
				</p>
				{interrupted ? <p className="text-caption leading-4 text-warning">{t("lado.ruleProposals.interruptedHint")}</p> : null}
				{draft ? (
					<>
						<div className="flex items-center justify-between gap-3">
							<span className="settings-field-label">{t("lado.ruleProposals.issueDialog.project")}</span>
							<SettingsOptionMenu
								aria-label={t("lado.ruleProposals.issueDialog.project")}
								value={edit.projectId}
								options={projectOptions}
								disabled={approve.isPending}
								onChange={(projectId) => change({ projectId, repository: "" })}
							/>
						</div>
						{repos.length > 1 ? (
							<div className="flex items-center justify-between gap-3">
								<span className="settings-field-label">{t("lado.ruleProposals.issueDialog.repository")}</span>
								<SettingsOptionMenu
									aria-label={t("lado.ruleProposals.issueDialog.repository")}
									value={edit.repository}
									options={repositoryOptions}
									disabled={approve.isPending}
									onChange={(repository) => change({ repository })}
								/>
							</div>
						) : null}
						<Field id={`${proposal.id}-issue-title`} label={t("lado.ruleProposals.issueDialog.issueTitle")}>
							<Input
								ref={titleRef}
								id={`${proposal.id}-issue-title`}
								autoComplete="off"
								value={edit.title}
								onChange={(event) => change({ title: event.target.value })}
								className="h-(--size-settings-action-height)"
							/>
						</Field>
						<Field id={`${proposal.id}-issue-body`} label={t("lado.ruleProposals.issueDialog.body")}>
							<Textarea
								id={`${proposal.id}-issue-body`}
								value={edit.body}
								onChange={(event) => change({ body: event.target.value })}
								className="min-h-40 max-h-80 resize-none"
							/>
						</Field>
						<div className="flex flex-col gap-1" data-testid="lado-rule-proposal-issue-links">
							<span className="settings-field-label">{t("lado.ruleProposals.issueDialog.links")}</span>
							{!sameProject && draft.links.length > 0 ? (
								<span className="text-caption leading-4 text-settings-muted">{t("lado.ruleProposals.issueDialog.linksDropped")}</span>
							) : links.length === 0 ? (
								<span className="text-caption leading-4 text-settings-muted">{t("lado.ruleProposals.issueDialog.linksNone")}</span>
							) : (
								<ul className="flex flex-col gap-0.5">
									{links.map((link) => (
										<li key={link} className="break-all font-mono text-caption leading-4 text-settings-label">
											{link}
										</li>
									))}
								</ul>
							)}
						</div>
					</>
				) : (
					<p className="text-control leading-5 text-settings-muted">{t("lado.ruleProposals.issueDialog.retryAsDrafted")}</p>
				)}
			</div>
		</ConfirmDialog>
	);
}

function RejectDialog({ open, proposal, onOpenChange }: { open: boolean; proposal: LadoRuleProposal; onOpenChange: (open: boolean) => void }) {
	const { t } = useTranslation();
	const reject = useRejectLadoRuleProposal();
	const reasonRef = useRef<HTMLTextAreaElement>(null);
	const [reason, setReason] = useState("");
	const tooLong = reason.length > LADO_RULE_PROPOSAL_REASON_MAX;
	const id = `${proposal.id}-reason`;
	return (
		<ConfirmDialog
			open={open}
			title={t("lado.ruleProposals.rejectDialog.title", { name: proposal.kind === "retire" ? (proposal.targetName ?? proposal.name) : proposal.name })}
			description={t("lado.ruleProposals.rejectDialog.description")}
			confirmLabel={t("lado.ruleProposals.reject")}
			initialFocusRef={reasonRef}
			busy={reject.isPending}
			confirmDisabled={tooLong}
			error={reject.error ? ladoErrorText(t, reject.error) : null}
			onConfirm={() => reject.mutate({ proposalId: proposal.id, reason: reason.trim() }, { onSuccess: () => onOpenChange(false) })}
			onOpenChange={onOpenChange}
		>
			<Field
				id={id}
				label={t("lado.ruleProposals.rejectDialog.reason")}
				error={tooLong ? t("lado.ruleProposals.rejectDialog.reasonTooLong", { max: LADO_RULE_PROPOSAL_REASON_MAX }) : undefined}
			>
				<Textarea
					ref={reasonRef}
					id={id}
					value={reason}
					aria-invalid={tooLong || undefined}
					placeholder={t("lado.ruleProposals.rejectDialog.reasonPlaceholder")}
					onChange={(event) => {
						reject.reset();
						setReason(event.target.value);
					}}
					className={cn(fieldClass, "min-h-20 resize-none py-2.5")}
				/>
			</Field>
		</ConfirmDialog>
	);
}

function Field({ id, label, error, children }: { id: string; label: string; error?: string; children: ReactNode }) {
	return (
		<div className="flex flex-col gap-1.5">
			<label htmlFor={id} className="settings-field-label">
				{label}
			</label>
			{children}
			{error ? (
				<p role="alert" className="text-caption leading-4 text-error">
					{error}
				</p>
			) : null}
		</div>
	);
}
