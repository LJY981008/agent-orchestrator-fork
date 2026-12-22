// LADO fork: the query hook of a run's skill use (issue #236).
import { useQuery } from "@tanstack/react-query";
import { fetchLadoSkillUse, LADO_SKILL_USE_REFRESH_MS, ladoSkillUseQueryKey } from "../lib/lado-skill-use";

/**
 * Whether the workers of the run's plan approval read the skills their plan
 * named. The daemon finds new reads once a minute, so the block reads again at
 * that pace while it is on screen. A failed read is not retried: the block
 * says so and the next interval tries again.
 */
export function useLadoSkillUse(sessionId: string, enabled = true) {
	return useQuery({
		queryKey: ladoSkillUseQueryKey(sessionId),
		queryFn: ({ signal }) => fetchLadoSkillUse(sessionId, signal),
		enabled: enabled && Boolean(sessionId),
		refetchInterval: LADO_SKILL_USE_REFRESH_MS,
		retry: false,
	});
}
