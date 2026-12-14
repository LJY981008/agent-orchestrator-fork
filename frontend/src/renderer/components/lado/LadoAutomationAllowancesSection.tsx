// LADO fork: a LADO mode project's local automation in the details panel
// (issue #135): its run mode, and the extra commands, HTTP GET URL prefixes and
// tools its read-only sessions may also run. The list is empty by default, and
// a worker access automation's sessions do not use it (#164).
// Saving goes only through the desktop main process, which shows what changes
// and signs the list; this panel never sends the list to the daemon itself.
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Pencil, Plus, Trash2 } from "@/components/app-icons";
import { daemonProjectId } from "../../hooks/useAutomations";
import { useLadoAutomationAccess, useLadoMode } from "../../hooks/useLado";
import {
	changeLadoAutomationAllowances,
	LADO_AUTOMATION_ALLOWANCE_KINDS,
	LADO_AUTOMATION_MAX_ALLOWANCES,
	type LadoAutomationAllowance,
	type LadoAutomationAccessValue,
	type LadoAutomationAllowanceKind,
} from "../../lib/lado-automations";
import { ladoErrorText } from "../../lib/lado-errors";
import { onboardingFieldHintClass } from "../../lib/onboarding-ui";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "../ui/select";

const CAPTION_CLASS = "text-xs font-medium text-muted-foreground";

const KIND_LABEL_KEYS = {
	command: "automations.lado.allowanceKindCommand",
	http_get: "automations.lado.allowanceKindHttpGet",
	tool: "automations.lado.allowanceKindTool",
} as const satisfies Record<LadoAutomationAllowanceKind, string>;

const VALUE_PLACEHOLDER_KEYS = {
	command: "automations.lado.allowanceValueCommand",
	http_get: "automations.lado.allowanceValueHttpGet",
	tool: "automations.lado.allowanceValueTool",
} as const satisfies Record<LadoAutomationAllowanceKind, string>;

const ACCESS_LABEL_KEYS = {
	read_only: "automations.lado.accessReadOnly",
	worker: "automations.lado.accessWorker",
	writes: "automations.lado.accessWrites",
} as const satisfies Record<LadoAutomationAccessValue, string>;

type DraftRow = LadoAutomationAllowance & { key: number };

/** The run mode and extra allowances of a local automation; nothing outside LADO mode. */
export function LadoAutomationAllowancesSection({ automation }: { automation: { id: string; projectId: string } }) {
	const projectId = daemonProjectId(automation.projectId);
	const ladoMode = useLadoMode(projectId || undefined);
	if (!ladoMode) return null;
	return <AllowancesBody automationId={automation.id} />;
}

function AllowancesBody({ automationId }: { automationId: string }) {
	const { t } = useTranslation();
	const queryClient = useQueryClient();
	const access = useLadoAutomationAccess(automationId);
	const [rows, setRows] = useState<DraftRow[] | null>(null);
	const [nextKey, setNextKey] = useState(0);
	const [saving, setSaving] = useState(false);
	const [message, setMessage] = useState<string | null>(null);
	const view = access.data;
	const editing = rows !== null;

	function startEditing() {
		const current = view?.allowances ?? [];
		setRows(current.map((entry, index) => ({ ...entry, key: index })));
		setNextKey(current.length);
		setMessage(null);
	}

	function patchRow(key: number, patch: Partial<LadoAutomationAllowance>) {
		setRows((current) => current?.map((row) => (row.key === key ? { ...row, ...patch } : row)) ?? current);
	}

	async function save() {
		if (!rows) return;
		setSaving(true);
		setMessage(null);
		const allowances = rows
			.map(({ kind, value }) => ({ kind, value: value.trim() }))
			.filter((entry) => entry.value !== "");
		try {
			const outcome = await changeLadoAutomationAllowances(automationId, allowances, { queryClient, t });
			if (outcome.status === "changed") setRows(null);
			else if (outcome.status !== "cancelled") setMessage(outcome.message);
		} finally {
			setSaving(false);
		}
	}

	return (
		<>
			<section className="flex flex-col gap-1" data-testid="lado-automation-access">
				<h3 className={CAPTION_CLASS}>{t("automations.lado.accessLabel")}</h3>
				{access.error ? (
					<p role="alert" className="text-xs text-destructive">{ladoErrorText(t, access.error)}</p>
				) : view ? (
					<p className="text-sm text-foreground">{t(ACCESS_LABEL_KEYS[view.access])}</p>
				) : null}
			</section>
			{view ? (
				<section className="flex flex-col gap-2" aria-labelledby="lado-automation-allowances-title" data-testid="lado-automation-allowances">
					<div className="flex min-h-control-sm items-center gap-2">
						<h3 id="lado-automation-allowances-title" className={`${CAPTION_CLASS} min-w-0 flex-1`}>{t("automations.lado.allowancesTitle")}</h3>
						{editing ? null : (
							<Button type="button" size="sm" variant="quiet" className="-me-2" onClick={startEditing}>
								<Pencil aria-hidden="true" className="size-icon-sm" />
								{t("automations.lado.allowancesEdit")}
							</Button>
						)}
					</div>
					{editing ? (
						<AllowanceEditor
							rows={rows}
							saving={saving}
							onPatch={patchRow}
							onRemove={(key) => setRows((current) => current?.filter((row) => row.key !== key) ?? current)}
							onAdd={() => {
								setRows((current) => [...(current ?? []), { key: nextKey, kind: "command", value: "" }]);
								setNextKey(nextKey + 1);
							}}
							onCancel={() => { setRows(null); setMessage(null); }}
							onSave={() => void save()}
						/>
					) : view.allowances.length === 0 ? (
						<p className="text-sm text-muted-foreground">{t("automations.lado.allowancesEmpty")}</p>
					) : (
						<ul className="flex flex-col gap-1">
							{view.allowances.map((entry) => (
								<li key={`${entry.kind}:${entry.value}`} className="flex min-w-0 items-baseline gap-2 text-sm">
									<span className="shrink-0 text-xs text-muted-foreground">{t(KIND_LABEL_KEYS[entry.kind])}</span>
									<code className="min-w-0 truncate font-mono text-caption text-foreground" title={entry.value}>{entry.value}</code>
								</li>
							))}
						</ul>
					)}
					{view.access === "worker" ? (
						// Worker sessions run up to the project's ceiling, so the list adds nothing to them.
						<p className={onboardingFieldHintClass} data-testid="lado-automation-allowances-unused">{t("automations.lado.allowancesUnusedWorker")}</p>
					) : null}
					{message ? <p role="alert" className="text-xs text-destructive">{message}</p> : null}
				</section>
			) : null}
		</>
	);
}

function AllowanceEditor({
	rows,
	saving,
	onPatch,
	onRemove,
	onAdd,
	onCancel,
	onSave,
}: {
	rows: DraftRow[];
	saving: boolean;
	onPatch: (key: number, patch: Partial<LadoAutomationAllowance>) => void;
	onRemove: (key: number) => void;
	onAdd: () => void;
	onCancel: () => void;
	onSave: () => void;
}) {
	const { t } = useTranslation();
	const atLimit = rows.length >= LADO_AUTOMATION_MAX_ALLOWANCES;
	return (
		<div className="flex flex-col gap-2" data-testid="lado-automation-allowance-editor">
			{rows.map((row) => {
				const kindLabel = t(KIND_LABEL_KEYS[row.kind]);
				return (
					<div key={row.key} className="flex min-w-0 items-center gap-1.5" data-testid="lado-automation-allowance-row">
						<Select value={row.kind} disabled={saving} onValueChange={(value) => onPatch(row.key, { kind: value as LadoAutomationAllowanceKind })}>
							<SelectTrigger size="sm" className="w-36 shrink-0 text-control" aria-label={kindLabel}>
								<SelectValue />
							</SelectTrigger>
							<SelectContent position="popper" side="bottom" align="start" sideOffset={4}>
								{LADO_AUTOMATION_ALLOWANCE_KINDS.map((kind) => (
									<SelectItem key={kind} value={kind}>{t(KIND_LABEL_KEYS[kind])}</SelectItem>
								))}
							</SelectContent>
						</Select>
						<Input
							value={row.value}
							disabled={saving}
							autoComplete="off"
							spellCheck={false}
							maxLength={512}
							placeholder={t(VALUE_PLACEHOLDER_KEYS[row.kind])}
							aria-label={t(VALUE_PLACEHOLDER_KEYS[row.kind])}
							className="min-w-0 flex-1 font-mono"
							onChange={(event) => onPatch(row.key, { value: event.target.value })}
						/>
						<Button
							type="button"
							size="icon-sm"
							variant="destructive-ghost"
							disabled={saving}
							aria-label={t("automations.lado.allowanceRemove")}
							title={t("automations.lado.allowanceRemove")}
							onClick={() => onRemove(row.key)}
						>
							<Trash2 aria-hidden="true" className="size-icon-sm" />
						</Button>
					</div>
				);
			})}
			<Button type="button" size="sm" variant="quiet" className="-ms-2.5 self-start" disabled={saving || atLimit} onClick={onAdd}>
				<Plus aria-hidden="true" className="size-icon-sm" />
				{t("automations.lado.allowanceAdd")}
			</Button>
			<p className={onboardingFieldHintClass}>{t("automations.lado.allowancesHint")}</p>
			<div className="flex items-center justify-end gap-2">
				<Button type="button" size="sm" variant="secondary" disabled={saving} onClick={onCancel}>
					{t("automations.cancel")}
				</Button>
				<Button type="button" size="sm" variant="primary" disabled={saving} onClick={onSave}>
					{t("automations.lado.allowancesSave")}
				</Button>
			</div>
		</div>
	);
}
