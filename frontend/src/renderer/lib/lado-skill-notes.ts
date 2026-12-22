// LADO fork: a project's skill upkeep (issue #236). Workers report a skill
// that says something wrong (update) and a feature no skill covers
// (candidate). LADO opens a report once the reporting task's pull request
// merged; the developer dismisses one or makes one LADO task that fixes them
// all, through the usual plan approval, pull request and integration
// approval. One upkeep task is open at a time. This file reads and changes
// them for the project's settings card.
import type { components } from "../../api/schema";
import { apiClient } from "./api-client";
import { ladoError } from "./lado";

export type LadoSkillNotes = components["schemas"]["LadoSkillNotesResponse"];
export type LadoSkillNote = components["schemas"]["LadoSkillNoteBody"];
export type LadoSkillNoteKind = LadoSkillNote["kind"];
export type LadoSkillUpkeep = components["schemas"]["LadoSkillUpkeepResponse"];

/** Under the LADO root, so one invalidation of LADO's data reaches it too. */
export const ladoSkillNotesQueryKey = (projectId: string) => ["lado", "skill-notes", projectId] as const;

/** The project's open notes, how many still wait for their work to merge, and the open upkeep task. */
export async function fetchLadoSkillNotes(projectId: string, signal?: AbortSignal): Promise<LadoSkillNotes> {
	const { data, error } = await apiClient.GET("/api/v1/lado/projects/{projectId}/skill-notes", {
		params: { path: { projectId } },
		signal,
	});
	if (error) throw ladoError(error, "Could not load the skill upkeep items");
	return data;
}

/** Closes one open note without fixing it; 404 LADO_SKILL_NOTE_NOT_FOUND when it is no longer open. */
export async function dismissLadoSkillNote(projectId: string, noteId: number): Promise<void> {
	const { error } = await apiClient.POST("/api/v1/lado/projects/{projectId}/skill-notes/{noteId}/dismiss", {
		params: { path: { projectId, noteId } },
	});
	if (error) throw ladoError(error, "Could not dismiss the skill upkeep item");
}

/**
 * Makes the one LADO task that fixes the open notes. 409 LADO_SKILL_UPKEEP_OPEN
 * while another is open, 409 LADO_SKILL_NOTES_EMPTY when none is open.
 */
export async function createLadoSkillUpkeep(projectId: string): Promise<LadoSkillUpkeep> {
	const { data, error } = await apiClient.POST("/api/v1/lado/projects/{projectId}/skill-notes/upkeep", {
		params: { path: { projectId } },
	});
	if (error) throw ladoError(error, "Could not create the skill upkeep task");
	return data;
}

/** Whether the developer can make an upkeep task now: an open note and no open upkeep task. */
export function ladoSkillUpkeepOffered(notes: LadoSkillNotes): boolean {
	return notes.open.length > 0 && !notes.upkeepTaskId;
}
