// LADO fork: the skill names a plan's steps mark with (스킬: <name>) that the
// plan view warns about (issues #236, #239). unknownSkills are names no skill
// of the project has; in a project with several repositories,
// ambiguousSkills are names skills of two or more repositories have, which
// the plan should write as <repository>/<skill> (back/verify). The daemon
// leaves a list out when it has no name or LADO could not check.
import type { LadoPlan } from "./lado";

/**
 * The plan's content with the ambiguous names (#239), typed here until the
 * integration regenerates schema.ts with them.
 */
export type LadoPlanSkillNames = LadoPlan["plan"] & { ambiguousSkills?: string[] };

/** The names of each warning, in the daemon's order; an empty list shows no warning. */
export function ladoPlanSkillWarnings(content: LadoPlanSkillNames): { unknown: string[]; ambiguous: string[] } {
	return { unknown: content.unknownSkills ?? [], ambiguous: content.ambiguousSkills ?? [] };
}
