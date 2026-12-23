// LADO fork: whether the run's workers read the skills their plan named
// (issue #236), in the run's verification under its items. LADO judges a read
// from the worker's tool use in its transcript, not from what the worker says,
// and keeps it apart from the verification record: the block informs the
// integration approval and never holds it back. Each worker session of the
// plan approval gets its names by state, when LADO last read its transcript
// and why it could not, then the skills it reported reading beyond the plan.
// The block ends with what LADO cannot see. A run whose plan named no skill
// shows nothing. In a project with several repositories (#239) a skill is
// named with its repository (back/verify, ./verify for the root folder).
import type { TFunction } from "i18next";
import { useTranslation } from "react-i18next";
import { useLadoSkillUse } from "../../hooks/useLadoSkillUse";
import type { MessageKey } from "../../i18n/messages";
import { formatTimeCompact } from "../../lib/format-time";
import { ladoErrorText } from "../../lib/lado-errors";
import {
	type LadoSkillUseSession,
	type LadoSkillUseState,
	ladoSkillUseByState,
	ladoSkillUseName,
	ladoSkillUseSessions,
} from "../../lib/lado-skill-use";
import { cn } from "../../lib/utils";

const stateKeys: Record<LadoSkillUseState, MessageKey> = {
	read: "lado.skillUse.state.read",
	not_read: "lado.skillUse.state.not_read",
	unconfirmed: "lado.skillUse.state.unconfirmed",
};

// A read skill is done; one not read is the developer's to weigh before the
// approval; one LADO could not judge stays neutral. The state is written out
// beside the dot, so the dot is never the only sign.
const stateDotClass: Record<LadoSkillUseState, string> = {
	read: "bg-[var(--color-status-ready)]",
	not_read: "bg-[var(--color-status-in-review)]",
	unconfirmed: "bg-[var(--color-status-idle)]",
};

/** The session's place in the run: nothing for a run of one worker. */
function sessionLabel(t: TFunction, session: LadoSkillUseSession): string {
	switch (session.role) {
		case "part":
			return t("lado.skillUse.part", { part: session.partId || "—" });
		case "integration":
			return t("lado.timings.role.integration");
		case "merge":
			return t("lado.timings.role.merge");
		default:
			return "";
	}
}

/** Who, when LADO last read the transcript, and why it could not read it whole. */
function sessionHeader(t: TFunction, session: LadoSkillUseSession): string {
	const scanned = session.scannedAt ? t("lado.skillUse.scannedAt", { time: formatTimeCompact(session.scannedAt) }) : t("lado.skillUse.notScanned");
	return [sessionLabel(t, session), scanned, session.problem ?? ""].filter(Boolean).join(" · ");
}

export function LadoSkillUse({ sessionId }: { sessionId: string }) {
	const { t } = useTranslation();
	const use = useLadoSkillUse(sessionId);
	if (use.isPending) return null;
	if (!use.data) {
		return (
			<p className="truncate text-xs text-muted-foreground" role="status" data-testid="lado-skill-use-error">
				{t("lado.skillUse.loadError", { error: ladoErrorText(t, use.error) })}
			</p>
		);
	}
	const sessions = ladoSkillUseSessions(use.data);
	if (sessions.length === 0) return null;
	return (
		<div className="flex min-w-0 flex-col gap-2" data-testid="lado-skill-use">
			<p className="text-sm text-foreground">{t("lado.skillUse.title")}</p>
			<ul className="flex min-w-0 flex-col gap-2">
				{sessions.map((session) => (
					<SkillUseSession key={session.sessionId} session={session} />
				))}
			</ul>
			<p className="text-xs text-muted-foreground" data-testid="lado-skill-use-limits">
				{t("lado.skillUse.limits")}
			</p>
		</div>
	);
}

function SkillUseSession({ session }: { session: LadoSkillUseSession }) {
	const { t } = useTranslation();
	const header = sessionHeader(t, session);
	return (
		<li className="flex min-w-0 flex-col gap-0.5" data-testid="lado-skill-use-session" data-session={session.sessionId} data-role={session.role}>
			<p className="truncate text-xs text-muted-foreground" title={header} data-testid="lado-skill-use-header">
				{header}
			</p>
			{ladoSkillUseByState(session).map(({ state, names }) => (
				<p key={state} className="flex min-w-0 items-center gap-2 text-xs" data-testid="lado-skill-use-state" data-state={state}>
					<span className={cn("size-1.5 shrink-0 rounded-full", stateDotClass[state])} aria-hidden="true" />
					<span className="shrink-0 text-foreground">{t(stateKeys[state])}</span>
					<span className="min-w-0 truncate font-mono text-muted-foreground" title={names.join(", ")}>
						{names.join(", ")}
					</span>
				</p>
			))}
			{session.extra.length > 0 ? <ExtraSkills session={session} /> : null}
		</li>
	);
}

/** The skills the worker reported reading beyond the plan, each with what its transcript shows. */
function ExtraSkills({ session }: { session: LadoSkillUseSession }) {
	const { t } = useTranslation();
	const text = session.extra.map((skill) => `${ladoSkillUseName(skill)} (${t(stateKeys[skill.state])})`).join(", ");
	return (
		<p className="truncate pl-3.5 text-xs text-muted-foreground" title={text} data-testid="lado-skill-use-extra">
			{t("lado.skillUse.extra")}:{" "}
			{session.extra.map((skill, index) => (
				<span key={ladoSkillUseName(skill)} data-state={skill.state}>
					{index > 0 ? ", " : null}
					<span className="font-mono">{ladoSkillUseName(skill)}</span> ({t(stateKeys[skill.state])})
				</span>
			))}
		</p>
	);
}
