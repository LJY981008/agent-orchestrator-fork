// LADO fork: whether the workers of a run read the skills their plan named
// (issue #236). The daemon reads each worker's transcript once a minute and
// keeps what it found apart from the verification record, so a late read never
// changes what an integration approval signed. This file reads it and orders it
// for the run's inspector. In a project with several repositories (#239) each
// skill names its repository, and the block names the skill with it.
import type { components } from "../../api/schema";
import { apiClient } from "./api-client";
import { ladoError } from "./lado";
import { ladoSkillDisplayName } from "./lado-skill-repos";

// The repository fields (#239) are typed here until the integration
// regenerates schema.ts with them; the daemon leaves them out for a
// single-repository project and for a name it could not place.
export type LadoSkillUseSkill = components["schemas"]["LadoSkillUseSkillBody"] & { repo?: string };
export type LadoSkillUseExtra = components["schemas"]["LadoSkillUseExtraBody"] & { repo?: string };
export type LadoSkillUseSession = Omit<components["schemas"]["LadoSkillUseSessionBody"], "skills" | "extra"> & {
	skills: LadoSkillUseSkill[];
	extra: LadoSkillUseExtra[];
};
export type LadoSkillUse = Omit<components["schemas"]["LadoSkillUseResponse"], "sessions"> & { sessions: LadoSkillUseSession[] };
export type LadoSkillUseState = LadoSkillUseSkill["state"];

/** The states in the order the block lists them: what needs a look first. */
export const LADO_SKILL_USE_STATES: readonly LadoSkillUseState[] = ["not_read", "unconfirmed", "read"];

/** The daemon reads transcripts once a minute; reading more often finds nothing new. */
export const LADO_SKILL_USE_REFRESH_MS = 60_000;

/** Under the LADO root, so one invalidation of LADO's data reaches it too. */
export const ladoSkillUseQueryKey = (sessionId: string) => ["lado", "skill-use", sessionId] as const;

/** The skill use of every session of the run's plan approval. */
export async function fetchLadoSkillUse(sessionId: string, signal?: AbortSignal): Promise<LadoSkillUse> {
	const { data, error } = await apiClient.GET("/api/v1/lado/executions/{sessionId}/skill-use", {
		params: { path: { sessionId } },
		signal,
	});
	if (error) throw ladoError(error, "Could not load the run's skill use");
	return data;
}

/** How the block names a skill: with its repository when it has one (back/verify, ./verify). */
export function ladoSkillUseName(skill: { name: string; repo?: string }): string {
	return ladoSkillDisplayName(skill.repo, skill.name);
}

/** A session's named skills by state, in LADO_SKILL_USE_STATES's order; a state with no skill is left out. */
export function ladoSkillUseByState(session: LadoSkillUseSession): { state: LadoSkillUseState; names: string[] }[] {
	return LADO_SKILL_USE_STATES.map((state) => ({
		state,
		names: session.skills.filter((skill) => skill.state === state).map(ladoSkillUseName),
	})).filter((group) => group.names.length > 0);
}

/** Sessions with something to show: a named skill or a skill reported beyond the plan. */
export function ladoSkillUseSessions(use: LadoSkillUse | undefined): LadoSkillUseSession[] {
	return (use?.sessions ?? []).filter((session) => session.skills.length > 0 || session.extra.length > 0);
}
