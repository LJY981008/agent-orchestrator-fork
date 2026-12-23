// LADO fork: query hooks of a project's skill upkeep (issue #236).
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ladoTasksQueryKey } from "../lib/lado";
import { createLadoSkillUpkeep, dismissLadoSkillNote, fetchLadoSkillNotes, ladoSkillNotesQueryKey } from "../lib/lado-skill-notes";

/**
 * The project's open skill notes. A merge opens notes and no event says so,
 * so the card reads them again whenever it opens.
 */
export function useLadoSkillNotes(projectId: string) {
	return useQuery({
		queryKey: ladoSkillNotesQueryKey(projectId),
		queryFn: ({ signal }) => fetchLadoSkillNotes(projectId, signal),
		staleTime: 0,
		retry: false,
	});
}

/**
 * Dismisses one note. A note another window already closed answers 404, so a
 * refusal reads the notes again too.
 */
export function useDismissLadoSkillNote(projectId: string) {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: (noteId: number) => dismissLadoSkillNote(projectId, noteId),
		onSettled: () => queryClient.invalidateQueries({ queryKey: ladoSkillNotesQueryKey(projectId) }),
		retry: false,
	});
}

/**
 * Makes the upkeep task; in a workspace, of the repository the card names
 * (#239), and a single-repository project names none. A refusal reads the
 * notes again as well: the daemon ties the notes to a task whose issue it
 * could not confirm, and another window may have made the task first.
 */
export function useCreateLadoSkillUpkeep(projectId: string) {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: (repo?: string) => (repo === undefined ? createLadoSkillUpkeep(projectId) : createLadoSkillUpkeep(projectId, repo)),
		onSettled: () =>
			Promise.all([
				queryClient.invalidateQueries({ queryKey: ladoSkillNotesQueryKey(projectId) }),
				queryClient.invalidateQueries({ queryKey: ladoTasksQueryKey(projectId) }),
			]),
		retry: false,
	});
}
