// LADO fork: Project settings → LADO → Orchestrator auto clear (#186,
// docs/LJY-PRD/TDD.md). Whether a LADO-mode Claude orchestrator chat that sat
// idle long enough and holds a large context leaves a project memo and clears
// itself before a human message, which then opens the new conversation. The
// switch saves at once; the idle minutes and the context size (shown in
// thousands of tokens, saved in tokens) stay in a draft until Save. A value
// out of range is named below its field and not saved. No presence proof.
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useUpdateLadoProjectOrchestratorAutoClear } from "../../hooks/useLado";
import { type LadoOrchestratorAutoClear, type LadoProjectSettings, ladoOrchestratorAutoClearRange } from "../../lib/lado";
import { ladoErrorText } from "../../lib/lado-errors";
import { cn } from "../../lib/utils";
import { SettingsRow } from "../settings/SettingsRow";
import { SettingsSection } from "../settings/SettingsSection";
import { Button } from "../ui/button";
import { Switch } from "../ui/switch";

const inputClass = "settings-field-control h-(--size-settings-action-height) rounded-md!";

type Draft = { idleMinutes: string; contextThousands: string };
type Field = keyof Draft;

// A size the API saved off the thousand (say 80500) shows rounded, so the
// field stays a whole number and the other field can still be saved.
function draftOf(value: LadoOrchestratorAutoClear): Draft {
	return { idleMinutes: String(value.idleMinutes), contextThousands: String(Math.round(value.contextTokens / 1000)) };
}

function sameDraft(a: Draft, b: Draft): boolean {
	return a.idleMinutes === b.idleMinutes && a.contextThousands === b.contextThousands;
}

/** The whole number a field holds, or null when it holds anything else. */
function wholeNumber(text: string): number | null {
	const trimmed = text.trim();
	return /^\d+$/.test(trimmed) ? Number(trimmed) : null;
}

const fieldRange = {
	idleMinutes: ladoOrchestratorAutoClearRange.idleMinutes,
	contextThousands: {
		min: ladoOrchestratorAutoClearRange.contextTokens.min / 1000,
		max: ladoOrchestratorAutoClearRange.contextTokens.max / 1000,
	},
} as const satisfies Record<Field, { min: number; max: number }>;

function fieldValid(draft: Draft, field: Field): boolean {
	const value = wholeNumber(draft[field]);
	const range = fieldRange[field];
	return value !== null && value >= range.min && value <= range.max;
}

export function LadoProjectOrchestratorAutoClearCard({ projectId, settings }: { projectId: string; settings: LadoProjectSettings }) {
	const { t } = useTranslation();
	const update = useUpdateLadoProjectOrchestratorAutoClear(projectId);
	const saved = settings.orchestratorAutoClear;
	const shown = update.isPending && update.variables ? update.variables : saved;
	const savedDraft = draftOf(saved);
	const [draft, setDraft] = useState(savedDraft);
	// The setting the draft started from. A read that changed it (a save,
	// another window) moves the draft too unless the developer has edits.
	const [base, setBase] = useState(savedDraft);
	if (!sameDraft(savedDraft, base)) {
		setBase(savedDraft);
		if (sameDraft(draft, base)) setDraft(savedDraft);
	}

	const busy = update.isPending;
	const dirty = !sameDraft(draft, savedDraft);
	const invalid = (["idleMinutes", "contextThousands"] as const).filter((field) => !fieldValid(draft, field));
	const set = (field: Field, text: string) => {
		update.reset();
		setDraft({ ...draft, [field]: text });
	};
	const save = () => {
		if (!dirty || busy || invalid.length > 0 || !saved.enabled) return;
		update.mutate({
			enabled: saved.enabled,
			idleMinutes: wholeNumber(draft.idleMinutes) ?? saved.idleMinutes,
			// An untouched size keeps its exact saved tokens.
			contextTokens:
				draft.contextThousands === savedDraft.contextThousands
					? saved.contextTokens
					: (wholeNumber(draft.contextThousands) ?? 0) * 1000,
		});
	};

	const numberRow = (field: Field, label: string, hint: string) => {
		const bad = invalid.includes(field);
		return (
			<SettingsRow
				label={label}
				description={
					<>
						{hint}
						{bad ? (
							<span className="block text-error" data-testid={`lado-auto-clear-range-${field}`}>
								{t("lado.project.autoClearRange", fieldRange[field])}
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
					disabled={busy || !shown.enabled}
					value={draft[field]}
					onChange={(event) => set(field, event.target.value)}
					className={cn(inputClass, "w-24 text-right tabular-nums")}
				/>
			</SettingsRow>
		);
	};

	return (
		<SettingsSection title={t("lado.project.autoClearSection")} grouped testId="lado-project-orchestrator-auto-clear">
			<SettingsRow label={t("lado.project.autoClear")} description={t("lado.project.autoClearHint")}>
				<Switch
					aria-label={t("lado.project.autoClear")}
					checked={shown.enabled}
					disabled={busy}
					onCheckedChange={(on) => update.mutate({ ...saved, enabled: on })}
				/>
			</SettingsRow>
			{numberRow("idleMinutes", t("lado.project.autoClearIdle"), t("lado.project.autoClearIdleHint"))}
			{numberRow("contextThousands", t("lado.project.autoClearContext"), t("lado.project.autoClearContextHint"))}
			<div className="settings-content-row flex flex-col gap-1.5">
				<div className="flex items-center justify-end gap-3">
					{dirty ? <span className="text-caption leading-4 text-settings-muted">{t("lado.project.autoClearUnsaved")}</span> : null}
					<Button
						type="button"
						size="sm"
						disabled={busy || !dirty || invalid.length > 0 || !shown.enabled}
						data-testid="lado-auto-clear-save"
						onClick={save}
					>
						<span className="text-control">{busy ? t("lado.project.autoClearSaving") : t("lado.project.autoClearSave")}</span>
					</Button>
				</div>
				{update.isError ? (
					<p role="alert" className="text-caption leading-4 text-error" data-testid="lado-auto-clear-error">
						{ladoErrorText(t, update.error)}
					</p>
				) : null}
			</div>
		</SettingsSection>
	);
}
