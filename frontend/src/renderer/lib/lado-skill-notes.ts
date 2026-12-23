// LADO fork: a project's skill upkeep (issue #236). Workers report a skill
// that says something wrong (update) and a feature no skill covers
// (candidate). LADO opens a report once the reporting task's pull request
// merged; the developer dismisses one or makes one LADO task that fixes them
// all, through the usual plan approval, pull request and integration
// approval. One upkeep task is open at a time. This file reads and changes
// them for the project's settings card. In a project with several
// repositories (#239) each note names its repository, one upkeep task is open
// per repository, and the card groups the notes by it.
import type { components } from "../../api/schema";
import { apiClient } from "./api-client";
import { ladoError } from "./lado";
import { compareLadoSkillRepos, LADO_SKILL_REPO_ROOT } from "./lado-skill-repos";

// The repository fields (#239) are typed here until the integration
// regenerates schema.ts with them; they are all optional, as the daemon
// leaves them out for a single-repository project.

/** Why a workspace repository's notes cannot go to an upkeep task (domain.LadoSkillNoteRepo.Blocked). */
export type LadoSkillNoteRepoBlocked = "root" | "no_origin" | "unread" | "unknown_repo";
/** One workspace repository's notes as the daemon counts them. */
export type LadoSkillNoteRepo = {
	/** "" holds the notes whose repository LADO could not tell; "." is the root folder. */
	repo: string;
	open: number;
	waiting: number;
	upkeepTaskId?: string;
	blocked?: LadoSkillNoteRepoBlocked;
};
export type LadoSkillNote = components["schemas"]["LadoSkillNoteBody"] & { repo?: string };
export type LadoSkillNotes = Omit<components["schemas"]["LadoSkillNotesResponse"], "open"> & {
	open: LadoSkillNote[];
	/** A workspace's notes by repository; empty or left out for a single-repository project. */
	repos?: LadoSkillNoteRepo[];
	/** The workspace repositories whose skills LADO could not read. */
	unread?: string[];
};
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
 * Makes the one LADO task that fixes the open notes; in a workspace, of one
 * repository, which the request names (#239). 409 LADO_SKILL_UPKEEP_OPEN
 * while another is open, 409 LADO_SKILL_NOTES_EMPTY when none is open, 400
 * LADO_SKILL_REPO_REQUIRED for a workspace request without a repository.
 */
export async function createLadoSkillUpkeep(projectId: string, repo?: string): Promise<LadoSkillUpkeep> {
	// The request body (#239) is cast in until schema.ts has it; a
	// single-repository request sends none, as before.
	const init = { params: { path: { projectId } }, ...(repo === undefined ? {} : { body: { repo } }) } as { params: { path: { projectId: string } } };
	const { data, error } = await apiClient.POST("/api/v1/lado/projects/{projectId}/skill-notes/upkeep", init);
	if (error) throw ladoError(error, "Could not create the skill upkeep task");
	return data;
}

/** Whether the developer can make an upkeep task now: an open note and no open upkeep task. */
export function ladoSkillUpkeepOffered(notes: LadoSkillNotes): boolean {
	return notes.open.length > 0 && !notes.upkeepTaskId;
}

/** Whether the daemon counted the notes by repository: a workspace project with notes (#239). */
export function ladoSkillNotesByRepo(notes: LadoSkillNotes): boolean {
	return (notes.repos?.length ?? 0) > 0;
}

/** One repository's group on the card: the daemon's counts, its open notes and whether it offers an upkeep task. */
export type LadoSkillNoteRepoGroup = LadoSkillNoteRepo & { notes: LadoSkillNote[]; offered: boolean };

/**
 * A workspace's open notes by repository, in the cards' repository order. A
 * note of a repository the daemon did not count goes with the notes whose
 * repository LADO could not tell, which never go to an upkeep task. A
 * repository offers an upkeep task when it has an open note, no open upkeep
 * task and nothing blocks it.
 */
export function ladoSkillNoteRepoGroups(notes: LadoSkillNotes): LadoSkillNoteRepoGroup[] {
	const repos = notes.repos ?? [];
	const counted = new Set(repos.map((repo) => repo.repo));
	const groups: LadoSkillNoteRepoGroup[] = repos.map((repo) => ({
		...repo,
		notes: notes.open.filter((note) => (note.repo ?? "") === repo.repo),
		// The root folder and untold items never go to an upkeep task, even unflagged.
		offered: repo.open > 0 && !repo.upkeepTaskId && !repo.blocked && repo.repo !== "" && repo.repo !== LADO_SKILL_REPO_ROOT,
	}));
	const stray = notes.open.filter((note) => !counted.has(note.repo ?? ""));
	if (stray.length > 0) {
		const untold = groups.find((group) => group.repo === "");
		if (untold) {
			untold.notes = [...untold.notes, ...stray];
			untold.open += stray.length;
		} else groups.push({ repo: "", open: stray.length, waiting: 0, blocked: "unknown_repo", notes: stray, offered: false });
	}
	return groups.sort((a, b) => compareLadoSkillRepos(a.repo, b.repo));
}
