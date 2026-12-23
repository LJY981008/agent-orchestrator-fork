// LADO fork: Project settings → LADO → Skill proposals (issue #237, a
// follow-up of #236). A run groups the project's merged tasks by the folders
// their plans changed and adds the skill notes and knowledge notes of each
// group; only a group above the thresholds goes to the agent, which proposes
// a new skill or the fix of one. The card shows the scheduled runs' switch
// (off by default) and limits, a check by hand, and each proposal with its
// target, evidence and outline. Only Approve files an issue in the project's
// tracker and requests its plan; Reject closes the proposal and its signals
// no longer count toward the same target. An approval that stopped while its
// issue was being created waits here for a retry or a rejection. In a
// project with several repositories (#239) the waiting proposals are grouped
// by the repository their issue goes to, and each names the other
// repositories its feature spans; a single-repository project's card stays
// as it was.
import type { TFunction } from "i18next";
import { useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import {
	useApproveLadoSkillProposal,
	useLadoSkillProposals,
	useRejectLadoSkillProposal,
	useRequestLadoSkillProposalRun,
	useUpdateLadoSkillProposalSettings,
} from "../../hooks/useLadoSkillProposals";
import { ladoErrorText } from "../../lib/lado-errors";
import {
	LADO_SKILL_PROPOSAL_REJECT_REASON_MAX,
	ladoSkillProposalFilingKeys,
	ladoSkillProposalInterrupted,
	ladoSkillProposalKindKeys,
	ladoSkillProposalNumberSettings,
	ladoSkillProposalRepoGroups,
	ladoSkillProposalsByRepo,
	ladoSkillProposalRunReasonKey,
	ladoSkillProposalRunStateKeys,
	ladoSkillProposalSettingKeys,
	ladoSkillProposalSettingRanges,
	ladoSkillProposalSettingsOf,
	ladoSkillProposalSettingsOutOfRange,
	ladoSkillProposalStateKeys,
	ladoSkillProposalTriggerKeys,
	ladoSkillProposalsWaiting,
	ladoSkillSignalKindKeys,
	sameLadoSkillProposalSettings,
	type LadoSkillProposal,
	type LadoSkillProposalNumberSetting,
	type LadoSkillProposalRun,
	type LadoSkillProposalSettings as Settings,
	type LadoSkillProposalsView,
} from "../../lib/lado-skill-proposals";
import { LADO_SKILL_REPO_ROOT, ladoSkillDisplayName, ladoSkillRepoLabel } from "../../lib/lado-skill-repos";
import { cn } from "../../lib/utils";
import { SettingsRow } from "../settings/SettingsRow";
import { SettingsSection } from "../settings/SettingsSection";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import { Switch } from "../ui/switch";

const inputClass = "settings-field-control h-(--size-settings-action-height) rounded-md!";
/** The decided proposals the card lists under the waiting ones; the daemon answers up to 50. */
const RECENT_DECIDED = 5;

export function LadoSkillProposalCard({ projectId }: { projectId: string }) {
	const { t } = useTranslation();
	const view = useLadoSkillProposals(projectId);
	const data = view.data;
	return (
		<div className="flex w-full flex-col gap-(--size-settings-section-inner-gap)" data-testid="lado-skill-proposals">
			<SettingsSection title={t("lado.skillProposal.title")} description={t("lado.skillProposal.hint")} grouped={Boolean(data)}>
				{view.isPending ? (
					<p className="px-(--settings-row-inset) text-sm text-settings-muted" role="status">
						{t("common.loading")}
					</p>
				) : !data ? (
					<p className="px-(--settings-row-inset) text-xs text-error" role="alert">
						{t("lado.skillProposal.loadError", { error: ladoErrorText(t, view.error) })}
					</p>
				) : (
					<CardBody projectId={projectId} view={data} />
				)}
			</SettingsSection>
		</div>
	);
}

function CardBody({ projectId, view }: { projectId: string; view: LadoSkillProposalsView }) {
	const { t } = useTranslation();
	const waiting = ladoSkillProposalsWaiting(view);
	const decided = view.proposals.filter((proposal) => !waiting.includes(proposal)).slice(0, RECENT_DECIDED);
	const byRepo = ladoSkillProposalsByRepo(view.proposals);
	return (
		<>
			{view.supported ? (
				<>
					<SummaryRow projectId={projectId} view={view} waiting={waiting.length} />
					<SettingsForm projectId={projectId} view={view} />
				</>
			) : (
				<SettingsRow
					data-testid="lado-skill-proposal-unsupported"
					label={t("lado.skillProposal.unsupported")}
					description={<span role="status">{t("lado.skillProposal.unsupportedHint")}</span>}
				/>
			)}
			{byRepo
				? ladoSkillProposalRepoGroups(waiting).map((group) => (
						<RepoGroup key={group.repo} projectId={projectId} repo={group.repo} proposals={group.proposals} />
					))
				: waiting.map((proposal) => <ProposalItem key={proposal.id} projectId={projectId} proposal={proposal} />)}
			{decided.length > 0 ? (
				<div className="settings-content-row flex flex-col gap-2" data-testid="lado-skill-proposal-decided-list">
					<span className="text-sm text-settings-label">{t("lado.skillProposal.decided")}</span>
					<ul className="flex flex-col gap-2">
						{decided.map((proposal) => (
							<DecidedItem key={proposal.id} proposal={proposal} />
						))}
					</ul>
				</div>
			) : null}
		</>
	);
}

/** A workspace repository's waiting proposals under its name. */
function RepoGroup({ projectId, repo, proposals }: { projectId: string; repo: string; proposals: LadoSkillProposal[] }) {
	const { t } = useTranslation();
	const label = ladoSkillRepoLabel(t, repo);
	return (
		<>
			<SettingsRow
				data-testid="lado-skill-proposal-repo"
				data-repo={repo}
				label={
					<span className="flex min-w-0 items-baseline gap-2">
						<span className={cn("min-w-0 truncate", repoIsFolder(repo) && "font-mono")} title={label}>
							{label}
						</span>
						<span className="shrink-0 text-settings-muted">{t("lado.skillProposal.count", { count: proposals.length })}</span>
					</span>
				}
			/>
			{proposals.map((proposal) => (
				<ProposalItem key={proposal.id} projectId={projectId} proposal={proposal} />
			))}
		</>
	);
}

function repoIsFolder(repo: string): boolean {
	return repo !== "" && repo !== LADO_SKILL_REPO_ROOT;
}

/** How many proposals wait, the latest run, and the check by hand. */
function SummaryRow({ projectId, view, waiting }: { projectId: string; view: LadoSkillProposalsView; waiting: number }) {
	const { t } = useTranslation();
	const request = useRequestLadoSkillProposalRun(projectId);
	const latest = view.runs[0];
	const running = latest?.state === "running";
	const blocked = running || request.isPending;
	return (
		<SettingsRow
			data-testid="lado-skill-proposal-summary"
			label={waiting > 0 ? t("lado.skillProposal.count", { count: waiting }) : t("lado.skillProposal.empty")}
			description={
				<>
					{latest ? <RunLine run={latest} /> : <span className="block">{t("lado.skillProposal.run.none")}</span>}
					{request.isError ? (
						<span className="block text-error" role="alert" data-testid="lado-skill-proposal-run-error">
							{ladoErrorText(t, request.error)}
						</span>
					) : (
						<span className="block">{t("lado.skillProposal.runNowHint")}</span>
					)}
				</>
			}
		>
			<Button
				type="button"
				variant="secondary"
				size="sm"
				disabled={blocked}
				data-testid="lado-skill-proposal-run-now"
				onClick={() => {
					if (!blocked) request.mutate();
				}}
			>
				<span className="text-control">
					{request.isPending
						? t("lado.skillProposal.requesting")
						: running
							? t("lado.skillProposal.run.state.running")
							: t("lado.skillProposal.runNow")}
				</span>
			</Button>
		</SettingsRow>
	);
}

function RunLine({ run }: { run: LadoSkillProposalRun }) {
	const { t, i18n } = useTranslation();
	const time = new Date(run.startedAt).toLocaleString(i18n.language, { dateStyle: "medium", timeStyle: "short" });
	const reasonKey = ladoSkillProposalRunReasonKey(run.reason);
	const reason = reasonKey ? t(reasonKey) : run.reason;
	const failed = run.state === "failed";
	return (
		<>
			<span className="block" data-testid="lado-skill-proposal-last-run" data-state={run.state}>
				{t("lado.skillProposal.run.last")} <span className="tabular-nums">{time}</span>
				{" · "}
				{t(ladoSkillProposalTriggerKeys[run.trigger])}
				{" · "}
				<span className={cn(failed && "text-error")}>{t(ladoSkillProposalRunStateKeys[run.state])}</span>
				{reason ? <span className="break-words">{` — ${reason}`}</span> : null}
			</span>
			{run.state !== "running" ? (
				<span className="block tabular-nums" data-testid="lado-skill-proposal-run-counts">
					{t("lado.skillProposal.run.counts", { groups: run.groups, calls: run.calls, proposed: run.proposed })}
				</span>
			) : null}
			{run.truncated ? (
				<span className="block text-warning" data-testid="lado-skill-proposal-run-truncated">
					{t("lado.skillProposal.run.truncated")}
				</span>
			) : null}
		</>
	);
}

/** The draft keeps what the developer typed; a number is read from it on save. */
type Draft = { enabled: boolean } & Record<LadoSkillProposalNumberSetting, string>;

function draftOf(settings: Settings): Draft {
	const draft = { enabled: settings.enabled } as Draft;
	for (const key of ladoSkillProposalNumberSettings) draft[key] = String(settings[key]);
	return draft;
}

function settingsOf(draft: Draft): Settings {
	const settings = { enabled: draft.enabled } as Settings;
	for (const key of ladoSkillProposalNumberSettings) {
		const text = draft[key].trim();
		settings[key] = text === "" ? Number.NaN : Number(text);
	}
	return settings;
}

function sameDraft(a: Draft, b: Draft): boolean {
	return a.enabled === b.enabled && ladoSkillProposalNumberSettings.every((key) => a[key] === b[key]);
}

function SettingsForm({ projectId, view }: { projectId: string; view: LadoSkillProposalsView }) {
	const { t } = useTranslation();
	const update = useUpdateLadoSkillProposalSettings(projectId);
	const saved = ladoSkillProposalSettingsOf(view.settings);
	const [draft, setDraft] = useState(() => draftOf(saved));
	// The settings the draft started from. A refresh that changed them (another
	// window, a save) moves the draft too unless the developer has edits.
	const [base, setBase] = useState(saved);
	if (!sameLadoSkillProposalSettings(saved, base)) {
		setBase(saved);
		if (sameDraft(draft, draftOf(base))) setDraft(draftOf(saved));
	}
	const busy = update.isPending;
	const next = settingsOf(draft);
	const invalid = ladoSkillProposalSettingsOutOfRange(next);
	const dirty = !sameDraft(draft, draftOf(saved));
	const set = <K extends keyof Draft>(key: K, value: Draft[K]) => {
		update.reset();
		setDraft((current) => ({ ...current, [key]: value }));
	};
	const save = () => {
		if (!dirty || busy || invalid.length > 0) return;
		update.mutate(next, {
			onSuccess: (result) => {
				const settings = ladoSkillProposalSettingsOf(result);
				setBase(settings);
				setDraft(draftOf(settings));
			},
		});
	};
	return (
		<>
			<SettingsRow label={t("lado.skillProposal.settings.enabled")} description={t("lado.skillProposal.settings.enabledHint")}>
				<Switch
					aria-label={t("lado.skillProposal.settings.enabled")}
					checked={draft.enabled}
					disabled={busy}
					onCheckedChange={(on) => set("enabled", on)}
				/>
			</SettingsRow>
			{ladoSkillProposalNumberSettings.map((key) => {
				const label = t(ladoSkillProposalSettingKeys[key].label);
				const bad = invalid.includes(key);
				return (
					<SettingsRow
						key={key}
						label={label}
						description={
							<>
								{t(ladoSkillProposalSettingKeys[key].hint)}
								{bad ? (
									<span className="block text-error" data-testid={`lado-skill-proposal-range-${key}`}>
										{t("lado.skillProposal.settings.range", ladoSkillProposalSettingRanges[key])}
									</span>
								) : null}
							</>
						}
					>
						<input
							aria-label={label}
							aria-invalid={bad || undefined}
							inputMode="numeric"
							autoComplete="off"
							disabled={busy}
							value={draft[key]}
							onChange={(event) => set(key, event.target.value)}
							className={cn(inputClass, "w-24 text-right tabular-nums")}
						/>
					</SettingsRow>
				);
			})}
			<div className="settings-content-row flex flex-col gap-1.5">
				<div className="flex items-center justify-end gap-3">
					{dirty ? <span className="text-caption leading-4 text-settings-muted">{t("lado.skillProposal.settings.unsaved")}</span> : null}
					<Button
						type="button"
						size="sm"
						disabled={busy || !dirty || invalid.length > 0}
						data-testid="lado-skill-proposal-settings-save"
						onClick={save}
					>
						<span className="text-control">{busy ? t("lado.skillProposal.settings.saving") : t("lado.skillProposal.settings.save")}</span>
					</Button>
				</div>
				{update.isError ? (
					<p role="alert" className="text-caption leading-4 text-error">
						{ladoErrorText(t, update.error)}
					</p>
				) : null}
			</div>
		</>
	);
}

/** A pending proposal or an interrupted approval, with what it would make and why, and its two decisions. */
function ProposalItem({ projectId, proposal }: { projectId: string; proposal: LadoSkillProposal }) {
	const { t } = useTranslation();
	const approve = useApproveLadoSkillProposal(projectId);
	const reject = useRejectLadoSkillProposal(projectId);
	const [rejecting, setRejecting] = useState(false);
	const [reason, setReason] = useState("");
	const interrupted = ladoSkillProposalInterrupted(proposal);
	const busy = approve.isPending || reject.isPending;
	const tooLong = [...reason].length > LADO_SKILL_PROPOSAL_REJECT_REASON_MAX;
	const failed = approve.isError ? approve.error : reject.isError ? reject.error : null;

	const approveNow = () => {
		if (busy) return;
		reject.reset();
		approve.mutate({ proposalId: proposal.id, retry: interrupted });
	};
	const rejectNow = () => {
		if (busy || tooLong) return;
		approve.reset();
		reject.mutate({ proposalId: proposal.id, reason: reason.trim() });
	};
	const cancelReject = () => {
		reject.reset();
		setRejecting(false);
		setReason("");
	};

	return (
		<article
			className="settings-content-row flex flex-col gap-2.5"
			aria-label={proposal.title}
			data-testid="lado-skill-proposal"
			data-proposal-id={proposal.id}
			data-kind={proposal.kind}
			data-state={proposal.state}
			data-filing-state={proposal.filingState ?? ""}
		>
			<div className="flex items-start justify-between gap-3">
				<div className="min-w-0">
					<p className="break-words text-sm font-medium leading-5 text-settings-label">{proposal.title}</p>
					<p className="flex min-w-0 items-baseline gap-2 text-caption leading-4 text-settings-muted">
						<span className="shrink-0">{t(ladoSkillProposalKindKeys[proposal.kind])}</span>
						<span className="min-w-0 truncate font-mono text-settings-label" title={proposal.skill} data-testid="lado-skill-proposal-skill">
							{proposal.skill}
						</span>
					</p>
				</div>
				{rejecting ? null : (
					<div className="flex shrink-0 items-center gap-1">
						<Button type="button" variant="ghost" size="sm" disabled={busy} onClick={() => setRejecting(true)}>
							<span className="text-control">{t("lado.skillProposal.reject")}</span>
						</Button>
						<Button type="button" variant="accent" size="sm" disabled={busy} onClick={approveNow}>
							<span className="text-control">
								{approve.isPending
									? t("lado.skillProposal.approving")
									: interrupted
										? t("lado.skillProposal.retry")
										: t("lado.skillProposal.approve")}
							</span>
						</Button>
					</div>
				)}
			</div>
			{interrupted ? (
				<p className="text-caption leading-4 text-warning" role="status" data-testid="lado-skill-proposal-interrupted">
					{t("lado.skillProposal.interruptedHint")}
					{proposal.taskId ? <TaskLink taskId={proposal.taskId} issueRef={proposal.issueRef} /> : null}
				</p>
			) : null}
			{proposal.repo ? (
				<Detail label={t("lado.skillProposal.repo")}>
					<span className="break-all font-mono text-caption leading-4 text-settings-label" data-testid="lado-skill-proposal-repo-name">
						{ladoSkillRepoLabel(t, proposal.repo)}
					</span>
					{proposal.otherRepos && proposal.otherRepos.length > 0 ? (
						<span className="break-words text-caption leading-4 text-settings-muted" data-testid="lado-skill-proposal-other-repos">
							{t("lado.skillProposal.otherRepos", { repos: proposal.otherRepos.map((repo) => ladoSkillRepoLabel(t, repo)).join(", ") })}
						</span>
					) : null}
				</Detail>
			) : null}
			{proposal.feature ? (
				<Detail label={t("lado.skillProposal.feature")}>
					<span className="break-words text-control leading-4 text-settings-label">{proposal.feature}</span>
				</Detail>
			) : null}
			{proposal.folders.length > 0 ? (
				<Detail label={t("lado.skillProposal.folders")}>
					<span className="break-all font-mono text-caption leading-4 text-settings-label" data-testid="lado-skill-proposal-folders">
						{proposal.folders.join(", ")}
					</span>
				</Detail>
			) : null}
			<Detail label={t("lado.skillProposal.reason")}>
				<span className="whitespace-pre-wrap break-words text-control leading-5 text-settings-label" data-testid="lado-skill-proposal-reason">
					{proposal.reason}
				</span>
			</Detail>
			{proposal.outline.length > 0 ? (
				<Detail label={t(proposal.kind === "update" ? "lado.skillProposal.outlineUpdate" : "lado.skillProposal.outlineCreate")}>
					<ul className="flex list-disc flex-col gap-0.5 pl-4" data-testid="lado-skill-proposal-outline">
						{proposal.outline.map((item, index) => (
							// The outline may repeat a line; its place keeps the key unique.
							<li key={`${index}:${item}`} className="break-words text-control leading-5 text-settings-label">
								{item}
							</li>
						))}
					</ul>
				</Detail>
			) : null}
			{proposal.evidence.length > 0 ? (
				<Detail label={t("lado.skillProposal.evidence", { count: proposal.signalCount })}>
					<ul className="flex flex-col gap-0.5" data-testid="lado-skill-proposal-evidence">
						{proposal.evidence.map((signal) => (
							<li
								key={`${signal.kind}:${signal.ref}`}
								className="flex min-w-0 items-baseline gap-2 text-caption leading-4 text-settings-muted"
								data-testid="lado-skill-proposal-signal"
								data-kind={signal.kind}
							>
								<span className="shrink-0">{t(ladoSkillSignalKindKeys[signal.kind])}</span>
								<span className="shrink-0 font-mono text-settings-label">{signal.ref}</span>
								{signal.title ? (
									<span className="min-w-0 truncate" title={signal.title}>
										{signal.title}
									</span>
								) : null}
							</li>
						))}
					</ul>
				</Detail>
			) : null}
			{rejecting ? (
				<div className="flex flex-col gap-1.5" data-testid="lado-skill-proposal-reject-form">
					<label className="text-caption leading-4 text-settings-muted" htmlFor={`lado-skill-proposal-reason-${proposal.id}`}>
						{t("lado.skillProposal.rejectReason")}
					</label>
					<Input
						id={`lado-skill-proposal-reason-${proposal.id}`}
						value={reason}
						disabled={busy}
						aria-invalid={tooLong || undefined}
						onChange={(event) => {
							reject.reset();
							setReason(event.target.value);
						}}
					/>
					{tooLong ? (
						<span className="text-caption leading-4 text-error">
							{t("lado.skillProposal.rejectReasonTooLong", { max: LADO_SKILL_PROPOSAL_REJECT_REASON_MAX })}
						</span>
					) : null}
					<div className="flex items-center justify-end gap-1">
						<Button type="button" variant="secondary" size="sm" disabled={busy} onClick={cancelReject}>
							<span className="text-control">{t("confirm.cancel")}</span>
						</Button>
						<Button type="button" variant="destructive-ghost" size="sm" disabled={busy || tooLong} onClick={rejectNow}>
							<span className="text-control">
								{reject.isPending ? t("lado.skillProposal.rejecting") : t("lado.skillProposal.confirmReject")}
							</span>
						</Button>
					</div>
				</div>
			) : (
				<p className="text-caption leading-4 text-settings-muted" data-testid="lado-skill-proposal-approve-note">
					{t("lado.skillProposal.approveNote")}
				</p>
			)}
			{failed ? (
				<p role="alert" className="text-caption leading-4 text-error" data-testid="lado-skill-proposal-error">
					{ladoErrorText(t, failed)}
				</p>
			) : null}
		</article>
	);
}

/** A decided proposal: its state, the task an approval made and how far its plan request got, or why it was rejected. */
function DecidedItem({ proposal }: { proposal: LadoSkillProposal }) {
	const { t } = useTranslation();
	const filing = proposal.state === "approved" && proposal.filingState ? t(ladoSkillProposalFilingKeys[proposal.filingState]) : null;
	return (
		<li
			className="flex min-w-0 flex-col gap-0.5 text-caption leading-4 text-settings-muted"
			data-testid="lado-skill-proposal-decided"
			data-proposal-id={proposal.id}
			data-state={proposal.state}
		>
			<span className="min-w-0">
				<span className="text-settings-label">{proposal.title}</span>
				{" · "}
				{t(ladoSkillProposalKindKeys[proposal.kind])}{" "}
				<span className="font-mono" data-testid="lado-skill-proposal-decided-skill">
					{ladoSkillDisplayName(proposal.repo, proposal.skill)}
				</span>
				{" · "}
				{t(ladoSkillProposalStateKeys[proposal.state])}
				{filing ? ` · ${filing}` : null}
			</span>
			{proposal.taskId ? <TaskLink taskId={proposal.taskId} issueRef={proposal.issueRef} /> : null}
			{proposal.state === "approved" ? planLine(t, proposal) : null}
			{proposal.state === "rejected" && proposal.rejectReason ? (
				<span className="break-words" data-testid="lado-skill-proposal-reject-reason">
					{proposal.rejectReason}
				</span>
			) : null}
		</li>
	);
}

/** Whether LADO requested the task's plan, or how many tries failed and why. */
function planLine(t: TFunction, proposal: LadoSkillProposal): ReactNode {
	if (proposal.planRequestedAt) {
		return (
			<span className="block" data-testid="lado-skill-proposal-plan">
				{t("lado.skillProposal.planRequested")}
			</span>
		);
	}
	if (proposal.planError) {
		return (
			<span className="block break-words text-error" data-testid="lado-skill-proposal-plan-error">
				{t("lado.skillProposal.planFailed", { count: proposal.planAttempts, error: proposal.planError })}
			</span>
		);
	}
	return null;
}

function TaskLink({ taskId, issueRef }: { taskId: string; issueRef?: string }) {
	const { t } = useTranslation();
	return (
		<span className="block" data-testid="lado-skill-proposal-task" data-task-id={taskId}>
			{t("lado.skillProposal.task")} <span className="font-mono text-settings-label">{issueRef || taskId}</span>
		</span>
	);
}

function Detail({ label, children }: { label: string; children: ReactNode }) {
	return (
		<div className="flex min-w-0 flex-col gap-0.5">
			<span className="text-caption leading-4 text-settings-muted">{label}</span>
			{children}
		</div>
	);
}
