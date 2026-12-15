// LADO fork: Project settings → LADO → Review start (#107,
// docs/LJY-PRD/TDD.md §8.5). Whether LADO starts its AO review round on a PR
// head alongside the required CI checks and the check commands (on, the
// default) or only after every check passed (off). The commit message and
// path checks are waited for either way. It changes without a presence proof
// and saves at once.
import { useTranslation } from "react-i18next";
import { useUpdateLadoProjectReviewStart } from "../../hooks/useLado";
import type { LadoProjectSettings } from "../../lib/lado";
import { ladoErrorText } from "../../lib/lado-errors";
import { SettingsRow } from "../settings/SettingsRow";
import { SettingsSection } from "../settings/SettingsSection";
import { Switch } from "../ui/switch";

export function LadoProjectReviewStartCard({ projectId, settings }: { projectId: string; settings: LadoProjectSettings }) {
	const { t } = useTranslation();
	const update = useUpdateLadoProjectReviewStart(projectId);
	const start = update.isPending && update.variables ? update.variables : settings.reviewStart;
	return (
		<SettingsSection title={t("lado.project.reviewStartSection")} grouped testId="lado-project-review-start">
			<SettingsRow
				label={t("lado.project.reviewStart")}
				description={
					<>
						{t("lado.project.reviewStartHint")}
						{update.isError ? (
							<span role="alert" className="block text-error">
								{ladoErrorText(t, update.error)}
							</span>
						) : null}
					</>
				}
			>
				<Switch
					aria-label={t("lado.project.reviewStart")}
					checked={start !== "after_checks"}
					disabled={update.isPending}
					onCheckedChange={(on) => update.mutate(on ? "with_checks" : "after_checks")}
				/>
			</SettingsRow>
		</SettingsSection>
	);
}
