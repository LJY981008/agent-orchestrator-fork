// LADO fork: the plan view's warnings about the skill names its steps mark
// with (스킬: <name>) (issues #236, #239). A name no skill of the project has
// cannot be read. In a project with several repositories a name skills of
// two or more repositories have is ambiguous: the plan should write it with
// its repository (back/verify), and a name it already wrote so shows with it.
// The daemon leaves the names out when there are none or it could not check,
// as for a repository it could not read. Like the plan's other warnings they
// do not block the approval: the task itself can be the one that makes the
// skill.
import { useTranslation } from "react-i18next";
import { type LadoPlanSkillNames, ladoPlanSkillWarnings } from "../../lib/lado-skill-names";

const warningClass = "text-caption leading-4 text-status-in-review";

export function LadoSkillNameWarning({ content }: { content: LadoPlanSkillNames }) {
	const { t } = useTranslation();
	const { unknown, ambiguous } = ladoPlanSkillWarnings(content);
	if (unknown.length === 0 && ambiguous.length === 0) return null;
	return (
		<>
			{unknown.length > 0 ? (
				<p className={warningClass} role="note" data-testid="lado-plan-unknown-skills">
					{t("lado.view.planWarning.unknown_skills", { names: unknown.join(", ") })}
				</p>
			) : null}
			{ambiguous.length > 0 ? (
				<p className={warningClass} role="note" data-testid="lado-plan-ambiguous-skills">
					{t("lado.view.planWarning.ambiguous_skills", { names: ambiguous.join(", ") })}
				</p>
			) : null}
		</>
	);
}
