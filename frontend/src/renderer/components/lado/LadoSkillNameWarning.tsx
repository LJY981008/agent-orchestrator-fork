// LADO fork: the plan view's warning about skill names the project does not
// list (issue #236). A step marks the skills its worker reads first with
// (스킬: <name>); a name no skill of the project's repository has cannot be
// read. The daemon leaves the names out when there are none or it could not
// check, as for a workspace project. Like the plan's other warnings it does
// not block the approval: the task itself can be the one that makes the skill.
import { useTranslation } from "react-i18next";
import type { LadoPlan } from "../../lib/lado";

export function LadoSkillNameWarning({ content }: { content: LadoPlan["plan"] }) {
	const { t } = useTranslation();
	const names = content.unknownSkills ?? [];
	if (names.length === 0) return null;
	return (
		<p className="text-caption leading-4 text-[var(--color-status-in-review)]" role="note" data-testid="lado-plan-unknown-skills">
			{t("lado.view.planWarning.unknown_skills", { names: names.join(", ") })}
		</p>
	);
}
