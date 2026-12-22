// LADO fork: Project settings → LADO → Skill upkeep (issue #236). Workers
// report a skill that says something wrong and a feature no skill covers;
// LADO opens each report once the reporting task's pull request merged, and
// counts the reports still waiting for that. The card lists the open ones
// with what is wrong and what is true now, and the task that reported each.
// The developer dismisses one, or makes one LADO task that fixes them all:
// an issue in the project's tracker, then the usual plan approval, pull
// request and integration approval. Nothing is made without the button, and
// while an upkeep task is open the card says so and offers no second one.
import type { TFunction } from "i18next";
import { type ReactNode, useState } from "react";
import { useTranslation } from "react-i18next";
import { useCreateLadoSkillUpkeep, useDismissLadoSkillNote, useLadoSkillNotes } from "../../hooks/useLadoSkillNotes";
import type { MessageKey } from "../../i18n/messages";
import { ladoErrorText } from "../../lib/lado-errors";
import { type LadoSkillNote, type LadoSkillNoteKind, ladoSkillUpkeepOffered } from "../../lib/lado-skill-notes";
import { SettingsRow } from "../settings/SettingsRow";
import { SettingsSection } from "../settings/SettingsSection";
import { Button } from "../ui/button";

const kindKeys: Record<LadoSkillNoteKind, MessageKey> = {
	update: "lado.skillUpkeep.kind.update",
	candidate: "lado.skillUpkeep.kind.candidate",
};

export function LadoSkillUpkeepCard({ projectId }: { projectId: string }) {
	const { t } = useTranslation();
	const notes = useLadoSkillNotes(projectId);
	const dismiss = useDismissLadoSkillNote(projectId);
	const create = useCreateLadoSkillUpkeep(projectId);
	// How many items the task made from this card took, until the card closes.
	const [created, setCreated] = useState<number | null>(null);
	const data = notes.data;
	const open = data?.open ?? [];
	const offered = data ? ladoSkillUpkeepOffered(data) : false;
	const busy = dismiss.isPending || create.isPending;

	const createTask = () => {
		if (busy) return;
		dismiss.reset();
		create.mutate(undefined, { onSuccess: (result) => setCreated(result.items) });
	};
	const dismissNote = (note: LadoSkillNote) => {
		if (busy) return;
		create.reset();
		dismiss.mutate(note.id);
	};
	const failed = create.isError ? create.error : dismiss.isError ? dismiss.error : null;

	return (
		<div className="flex w-full flex-col gap-(--size-settings-section-inner-gap)" data-testid="lado-skill-upkeep">
			<SettingsSection title={t("lado.skillUpkeep.title")} description={t("lado.skillUpkeep.hint")} grouped={Boolean(data)}>
				{notes.isPending ? (
					<p className="px-(--settings-row-inset) text-sm text-settings-muted" role="status">
						{t("common.loading")}
					</p>
				) : !data ? (
					<p className="px-(--settings-row-inset) text-xs text-error" role="alert">
						{t("lado.skillUpkeep.loadError", { error: ladoErrorText(t, notes.error) })}
					</p>
				) : (
					<>
						<SettingsRow
							data-testid="lado-skill-upkeep-summary"
							label={open.length > 0 ? t("lado.skillUpkeep.count", { count: open.length }) : t("lado.skillUpkeep.empty")}
							description={summaryDescription(t, data.waiting, data.upkeepTaskId, created)}
						>
							{offered ? (
								<Button type="button" variant="outline" size="sm" disabled={busy} onClick={createTask}>
									<span className="text-control">{create.isPending ? t("lado.skillUpkeep.creating") : t("lado.skillUpkeep.create")}</span>
								</Button>
							) : null}
						</SettingsRow>
						{open.map((note) => (
							<SkillNoteRow
								key={note.id}
								note={note}
								disabled={busy}
								onDismiss={() => dismissNote(note)}
							/>
						))}
					</>
				)}
			</SettingsSection>
			{offered ? (
				<p className="px-(--settings-row-inset) text-control leading-4 text-settings-muted" data-testid="lado-skill-upkeep-note">
					{t("lado.skillUpkeep.createNote")}
				</p>
			) : null}
			{failed ? (
				<p role="alert" className="px-(--settings-row-inset) text-caption leading-4 text-error">
					{ladoErrorText(t, failed)}
				</p>
			) : null}
		</div>
	);
}

/** How many wait for their work to merge, and the upkeep task in progress or just made. */
function summaryDescription(t: TFunction, waiting: number, upkeepTaskId: string | undefined, created: number | null): ReactNode {
	const lines = [
		waiting > 0 ? (
			<span key="waiting" className="block" data-testid="lado-skill-upkeep-waiting">
				{t("lado.skillUpkeep.waiting", { count: waiting })}
			</span>
		) : null,
		created !== null ? (
			<span key="created" className="block" role="status" data-testid="lado-skill-upkeep-created">
				{t("lado.skillUpkeep.created", { count: created })}
			</span>
		) : null,
		upkeepTaskId ? (
			<span key="progress" className="block" data-testid="lado-skill-upkeep-in-progress" data-task-id={upkeepTaskId}>
				{t("lado.skillUpkeep.inProgress")} <span className="font-mono">{upkeepTaskId}</span>
			</span>
		) : null,
	].filter(Boolean);
	return lines.length > 0 ? <>{lines}</> : undefined;
}

function SkillNoteRow({
	note,
	disabled,
	onDismiss,
}: {
	note: LadoSkillNote;
	disabled: boolean;
	onDismiss: () => void;
}) {
	const { t } = useTranslation();
	const source = t("lado.skillUpkeep.source", { issue: note.issueRef || note.taskId });
	return (
		<SettingsRow
			data-testid="lado-skill-upkeep-item"
			data-kind={note.kind}
			data-note-id={note.id}
			label={
				<span className="flex min-w-0 items-baseline gap-2">
					<span className="shrink-0">{t(kindKeys[note.kind])}</span>
					<span className="min-w-0 truncate font-mono" title={note.skill}>
						{note.skill}
					</span>
				</span>
			}
			description={
				<>
					{note.kind === "update" ? (
						<>
							<span className="block break-words" data-testid="lado-skill-upkeep-wrong">
								{t("lado.skillUpkeep.wrong")}: {note.wrong}
							</span>
							{note.right ? (
								<span className="block break-words" data-testid="lado-skill-upkeep-right">
									{t("lado.skillUpkeep.right")}: {note.right}
								</span>
							) : null}
						</>
					) : (
						<span className="block break-words" data-testid="lado-skill-upkeep-covers">
							{note.wrong}
						</span>
					)}
					<span className="block truncate" title={source} data-testid="lado-skill-upkeep-source">
						{source}
					</span>
				</>
			}
		>
			<Button type="button" variant="ghost" size="sm" disabled={disabled} onClick={onDismiss} aria-label={`${t("lado.skillUpkeep.dismiss")}: ${note.skill}`}>
				<span className="text-control">{t("lado.skillUpkeep.dismiss")}</span>
			</Button>
		</SettingsRow>
	);
}
