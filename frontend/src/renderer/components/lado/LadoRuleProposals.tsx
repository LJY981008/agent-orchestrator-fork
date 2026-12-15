// LADO fork: the rule change proposals waiting for the developer (issue #125,
// HAR-006 in docs/LJY-PRD/HARNESS.md §8). Each card shows what approving
// starts and where, how LADO applies it (an instruction to workers, advice),
// the review comments and verification failures it came from, the three
// critiques it survived, the rules it relates to, and the approved tasks it
// would send back for review. Approving opens the proposal's text to edit and
// its scope to change, with the impact of the scope chosen; rejecting takes a
// reason later runs read. A retire proposal archives its target rule; once
// that rule changed some other way the proposal is stale and cannot be
// approved.
import type { TFunction } from "i18next";
import { useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { useApproveLadoRuleProposal, useLadoRuleProposalProjects, useLadoRuleProposals, useRejectLadoRuleProposal } from "../../hooks/useLadoRuleProposals";
import type { LadoRule, LadoRuleImpact } from "../../lib/lado";
import { ladoErrorText } from "../../lib/lado-errors";
import {
	LADO_RULE_PROPOSAL_INSTRUCTION_MAX,
	LADO_RULE_PROPOSAL_REASON_MAX,
	ladoRuleCritiqueLensKeys,
	ladoRuleCritiqueVerdictKeys,
	ladoRuleProposalApproval,
	ladoRuleProposalImpact,
	ladoRuleProposalPRLabel,
	ladoRuleProposalStateKeys,
	type LadoRuleEvidence,
	type LadoRuleProposal,
	type LadoRuleProposalScope,
} from "../../lib/lado-rule-proposals";
import { ladoRuleName } from "../../lib/lado-rules";
import { cn } from "../../lib/utils";
import { ConfirmDialog } from "../ConfirmDialog";
import { ProductExternalLink } from "../ProductExternalLink";
import { SettingsOptionMenu } from "../settings/SettingsOptionMenu";
import { SettingsSection } from "../settings/SettingsSection";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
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
 * The pending proposals, and the stale ones the developer has not seen
 * closed yet. rules names the related and target rules.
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
	const shown = (proposals.data ?? []).filter((proposal) => proposal.state === "pending" || proposal.state === "stale");
	const pending = shown.filter((proposal) => proposal.state === "pending").length;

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
			{approving.proposal ? (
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
	const time = (iso: string) => new Date(iso).toLocaleString(i18n.language, { dateStyle: "medium", timeStyle: "short" });
	const title = retire ? (proposal.targetName ?? proposal.name) : proposal.name;
	const text = retire ? (proposal.targetInstruction ?? proposal.instruction) : proposal.instruction;
	const meta = [
		t(retire ? "lado.ruleProposals.kind.retire" : "lado.ruleProposals.kind.add"),
		scopeLabel(t, names, proposal, proposal.scope),
		proposal.category,
	].filter(Boolean);
	return (
		<article
			className="settings-content-row flex flex-col gap-2.5"
			aria-label={title}
			data-testid="lado-rule-proposal"
			data-proposal-id={proposal.id}
			data-state={proposal.state}
		>
			<div className="flex items-start justify-between gap-3">
				<div className="min-w-0">
					<p className="break-words text-sm font-medium leading-5 text-settings-label">{title}</p>
					<p className="text-caption leading-4 text-settings-muted">{meta.join(" · ")}</p>
				</div>
				<div className="flex shrink-0 items-center gap-1">
					<Button type="button" variant="ghost" size="sm" disabled={stale} onClick={onReject}>
						<span className="text-control">{t("lado.ruleProposals.reject")}</span>
					</Button>
					<Button
						type="button"
						variant="accent"
						size="sm"
						disabled={stale}
						title={stale ? t("lado.ruleProposals.staleBlocked") : undefined}
						onClick={onApprove}
					>
						<span className="text-control">{t(retire ? "lado.ruleProposals.approveRetire" : "lado.ruleProposals.approve")}</span>
					</Button>
				</div>
			</div>
			{stale ? (
				<p className="text-caption leading-4 text-[var(--color-status-needs-you)]" role="status" data-testid="lado-rule-proposal-stale">
					{t(ladoRuleProposalStateKeys.stale)} — {t("lado.ruleProposals.staleBlocked")}
				</p>
			) : null}
			<p className="whitespace-pre-wrap break-words text-control leading-5 text-settings-label" data-testid="lado-rule-proposal-text">
				{text}
			</p>
			{retire ? (
				<>
					<Detail label={t("lado.ruleProposals.retire.lastHit")} testId="lado-rule-proposal-last-hit">
						<span className="text-control leading-4 text-settings-label">
							{proposal.targetLastHitAt ? time(proposal.targetLastHitAt) : t("lado.ruleProposals.retire.never")}
						</span>
					</Detail>
					<p className="text-caption leading-4 text-settings-muted">{t("lado.ruleProposals.retire.why")}</p>
				</>
			) : (
				<Detail label={t("lado.ruleProposals.enforcement")}>
					<span className="text-control leading-4 text-settings-label">{t("lado.ruleProposals.enforcementPrompt")}</span>
				</Detail>
			)}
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
			{proposal.relatedRules.length > 0 ? (
				<Detail label={t("lado.ruleProposals.related")}>
					<span className="text-control leading-4 text-settings-label">{proposal.relatedRules.map(names.rule).join(", ")}</span>
				</Detail>
			) : null}
			{proposal.state === "pending" ? (
				<Detail label={t("lado.ruleProposals.impact")}>
					<ImpactSummary impact={ladoRuleProposalImpact(proposal, proposal.scope)} testId="lado-rule-proposal-impact" />
				</Detail>
			) : null}
		</article>
	);
}

function EvidenceItem({ evidence }: { evidence: LadoRuleEvidence }) {
	const { t } = useTranslation();
	const pr = ladoRuleProposalPRLabel(evidence.prUrl);
	const where =
		evidence.kind === "review_comment"
			? evidence.file
				? `${evidence.file}${evidence.line ? `:${evidence.line}` : ""}`
				: ""
			: t("lado.ruleProposals.evidenceVerify", { name: [evidence.verifyKind, evidence.verifyName].filter(Boolean).join(" · ") });
	return (
		<li className="flex min-w-0 flex-col gap-0.5" data-testid="lado-rule-proposal-evidence">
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
			confirmDisabled={incomplete || proposal.state !== "pending"}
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
