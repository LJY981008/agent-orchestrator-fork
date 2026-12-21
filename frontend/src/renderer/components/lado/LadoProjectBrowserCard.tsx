// LADO fork: Project settings → LADO → Worker browser (#193,
// docs/LJY-PRD/TDD.md §5.16). Which of the project's execution workers get
// the isolated worker browser (`ao lado browser`, #189): the worker of a
// whole plan, a part's worker and the integration worker, all on by default.
// Read-only roles have no switch, since they never get one. A change ends in
// the desktop app's native confirmation, so each switch shows only the value
// the daemon holds and a cancelled confirmation never flips it.
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useUpdateLadoBrowserRoles } from "../../hooks/useLado";
import { LadoApiError, type LadoBrowserRoles, type LadoProjectSettings } from "../../lib/lado";
import { ladoErrorText } from "../../lib/lado-errors";
import { SettingsRow } from "../settings/SettingsRow";
import { SettingsSection } from "../settings/SettingsSection";
import { Switch } from "../ui/switch";

type BrowserRole = keyof LadoBrowserRoles;

const roles: readonly BrowserRole[] = ["single", "part", "integration"];

export function LadoProjectBrowserCard({ projectId, settings }: { projectId: string; settings: LadoProjectSettings }) {
	const { t } = useTranslation();
	const update = useUpdateLadoBrowserRoles(projectId);
	// The row whose change failed shows the answer under it.
	const [changed, setChanged] = useState<BrowserRole | null>(null);
	const saved = settings.browserRoles;

	const save = (role: BrowserRole, on: boolean) => {
		if (update.isPending || saved[role] === on) return;
		setChanged(role);
		update.mutate({ ...saved, [role]: on });
	};
	// Without the desktop app, the daemon answers with the code whose text asks
	// to approve; this card changes a setting.
	const errorText = (error: unknown) =>
		error instanceof LadoApiError && error.code === "LADO_PRESENCE_UNAVAILABLE"
			? t("lado.project.browser.unavailable")
			: ladoErrorText(t, error);

	return (
		<SettingsSection
			title={t("lado.project.browser.title")}
			description={t("lado.project.browser.note")}
			grouped
			testId="lado-project-browser"
		>
			{roles.map((role) => (
				<SettingsRow
					key={role}
					// The confirmation names the roles with the same words.
					label={t(`lado.presence.browserRoles.${role}`)}
					description={
						<>
							{t(`lado.project.browser.${role}Hint`)}
							{update.isError && changed === role ? (
								<span role="alert" className="block text-error">
									{errorText(update.error)}
								</span>
							) : null}
						</>
					}
				>
					<Switch
						aria-label={t(`lado.presence.browserRoles.${role}`)}
						checked={saved[role]}
						disabled={update.isPending}
						onCheckedChange={(on) => save(role, on)}
					/>
				</SettingsRow>
			))}
		</SettingsSection>
	);
}
