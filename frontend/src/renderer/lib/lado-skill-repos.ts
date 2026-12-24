// LADO fork: the repository of a skill in a project with several repositories
// (issue #239). A workspace project's skills are read from its root folder
// and from each registered child repository, so the daemon sends a repository
// with each skill, note and proposal: "" for a single-repository project (and
// for a workspace note whose repository LADO could not tell), "." for the
// workspace's root folder, otherwise the child's folder. A single-repository
// project sends no repository and its screens stay as they were.
import type { TFunction } from "i18next";

/** The repository value of a workspace's root folder (domain.LadoSkillRepoRoot). */
export const LADO_SKILL_REPO_ROOT = ".";

/**
 * How a skill of repo is named, as the daemon's LadoSkillDisplayName: the name
 * alone without a repository, "./<name>" for the root folder and
 * "<repo>/<name>" otherwise. A name the plan already wrote with its
 * repository keeps it once.
 */
export function ladoSkillDisplayName(repo: string | undefined, name: string): string {
	if (!repo) return name;
	const prefix = repo === LADO_SKILL_REPO_ROOT ? "./" : `${repo}/`;
	return name.startsWith(prefix) ? name : `${prefix}${name}`;
}

/** A repository as the cards head it: the root folder and an untold repository in words, a child by its folder. */
export function ladoSkillRepoLabel(t: TFunction, repo: string): string {
	if (repo === LADO_SKILL_REPO_ROOT) return t("lado.skillRepo.root");
	if (repo === "") return t("lado.skillRepo.unknown");
	return repo;
}

/** The repositories in the order the cards list them: children by folder, then the root folder, then an untold one. */
export function compareLadoSkillRepos(a: string, b: string): number {
	const rank = (repo: string) => (repo === "" ? 2 : repo === LADO_SKILL_REPO_ROOT ? 1 : 0);
	return rank(a) - rank(b) || (a < b ? -1 : a > b ? 1 : 0);
}
