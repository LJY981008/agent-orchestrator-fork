// LADO fork: the automation form's LADO run mode (issue #135). A local
// automation of a project in LADO mode runs as a read-only session by default;
// "worker access" runs it up to the project's permission ceiling without an
// allowance list, which only the desktop app's confirmation turns on (#164);
// "changes code" makes LADO mode refuse to start it. The value lives in LADO's
// own table, so the form keeps it apart from the automation's AO body and the
// view saves it with its own call after the automation is saved.
import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { ShieldCheck } from "@/components/app-icons";
import { useLadoAutomationAccess, useLadoMode, useUpdateLadoAutomationAccess } from "../../hooks/useLado";
import { daemonProjectId } from "../../hooks/useAutomations";
import { LADO_AUTOMATION_DEFAULT_ACCESS, type LadoAutomationAccessValue } from "../../lib/lado-automations";
import { ladoErrorText } from "../../lib/lado-errors";
import { onboardingFieldHintClass } from "../../lib/onboarding-ui";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "../ui/select";

/** The form's run mode: shown or not, the value to show, and the value to save, if any. */
export type LadoAutomationAccessDraft = {
	/** Only a local automation of a project in LADO mode has a run mode to pick. */
	visible: boolean;
	value: LadoAutomationAccessValue;
	setValue: (value: LadoAutomationAccessValue) => void;
	/** The picked value when it differs from the one stored (read_only for a new automation); else undefined. */
	changed: LadoAutomationAccessValue | undefined;
};

/**
 * The run mode of the automation a form edits or creates. It starts untouched
 * each time the form opens; an edited automation shows its stored value.
 */
export function useLadoAutomationAccessDraft({
	open,
	local,
	projectId,
	automationId,
}: {
	open: boolean;
	/** Whether the automation runs on this computer; a cloud automation has no LADO run mode. */
	local: boolean;
	/** The app's project id, the Scratchpad's included. */
	projectId: string;
	/** The edited automation; unset for a new one. */
	automationId?: string;
}): LadoAutomationAccessDraft {
	const ladoProjectId = local ? daemonProjectId(projectId) : "";
	const ladoMode = useLadoMode(ladoProjectId || undefined);
	const visible = open && local && ladoMode;
	const stored = useLadoAutomationAccess(automationId, visible);
	const [picked, setPicked] = useState<LadoAutomationAccessValue | undefined>(undefined);
	useEffect(() => {
		if (open) setPicked(undefined);
	}, [open, automationId]);
	// A new automation starts read-only; an edited one compares with what LADO holds.
	const baseline = automationId ? stored.data?.access : LADO_AUTOMATION_DEFAULT_ACCESS;
	const value = picked ?? baseline ?? LADO_AUTOMATION_DEFAULT_ACCESS;
	return {
		visible,
		value,
		setValue: setPicked,
		changed: visible && picked !== undefined && picked !== baseline ? picked : undefined,
	};
}

/** Each run mode's name and what it means, in the order the form offers them. */
const ACCESS_OPTIONS = [
	{ value: "read_only", label: "automations.lado.accessReadOnly", hint: "automations.lado.accessHint" },
	{ value: "worker", label: "automations.lado.accessWorker", hint: "automations.lado.accessWorkerHint" },
	{ value: "writes", label: "automations.lado.accessWrites", hint: "automations.lado.accessWritesHint" },
] as const satisfies readonly { value: LadoAutomationAccessValue; label: string; hint: string }[];

/**
 * Saves a form's changed run mode after the automation itself is saved, so a
 * new automation has its id. Nothing to save is a no-op. A refusal, a
 * cancelled confirmation or a renderer without the desktop app goes to
 * onError in the developer's language rather than failing the saved form,
 * since saving the automation again would create it twice.
 */
export function useSaveLadoAutomationAccess(onError: (message: string) => void) {
	const { t } = useTranslation();
	const { mutateAsync } = useUpdateLadoAutomationAccess();
	return useCallback(
		async (automationId: string, access: LadoAutomationAccessValue | undefined) => {
			if (!access) return;
			try {
				const outcome = await mutateAsync({ automationId, access });
				if (outcome.status === "cancelled") onError(t("automations.lado.accessCancelled"));
				else if (outcome.status !== "changed") onError(outcome.message);
			} catch (error) {
				onError(ladoErrorText(t, error));
			}
		},
		[mutateAsync, onError, t],
	);
}

/** The run mode section of the form, with what the picked mode means; nothing when the automation has no run mode. */
export function LadoAutomationAccessField({ draft, disabled = false }: { draft: LadoAutomationAccessDraft; disabled?: boolean }) {
	const { t } = useTranslation();
	if (!draft.visible) return null;
	const label = t("automations.lado.accessLabel");
	const picked = ACCESS_OPTIONS.find((option) => option.value === draft.value) ?? ACCESS_OPTIONS[0];
	return (
		<section className="flex flex-col gap-2" aria-labelledby="automation-lado-access" data-testid="lado-automation-access-field">
			<h3 id="automation-lado-access" className="text-xs font-medium text-muted-foreground">{label}</h3>
			<Select value={draft.value} disabled={disabled} onValueChange={(value) => draft.setValue(value as LadoAutomationAccessValue)}>
				<SelectTrigger size="sm" className="w-full text-control" aria-label={label}>
					<span className="flex min-w-0 items-center gap-2">
						<ShieldCheck aria-hidden="true" className="size-icon-sm shrink-0 text-muted-foreground" />
						<SelectValue />
					</span>
				</SelectTrigger>
				<SelectContent position="popper" side="bottom" align="start" sideOffset={4} className="max-h-64">
					{ACCESS_OPTIONS.map((option) => (
						<SelectItem key={option.value} value={option.value}>{t(option.label)}</SelectItem>
					))}
				</SelectContent>
			</Select>
			<p className={onboardingFieldHintClass} data-testid="lado-automation-access-hint">{t(picked.hint)}</p>
		</section>
	);
}
