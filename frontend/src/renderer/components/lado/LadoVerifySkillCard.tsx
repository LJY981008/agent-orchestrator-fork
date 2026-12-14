// LADO fork: Project settings → LADO → Verify skill (issue #123,
// docs/LJY-PRD/TDD.md §8.6). Whether the base branch of each of the project's
// repositories holds a verify skill, the file that tells an agent how to start
// the app, drive it and check what it did. LADO's workers run it before they
// open a pull request and report what they saw. A repository without one is
// offered a LADO task that adds it: an issue in the project's tracker, then a
// plan the developer approves and a worker's pull request. Repositories
// without an origin on a host LADO supports cannot take a task and are left
// out by the daemon.
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useCreateLadoTask, useLadoVerifySkill } from "../../hooks/useLado";
import type { MessageKey } from "../../i18n/messages";
import type { LadoVerifySkillRepo } from "../../lib/lado";
import { ladoErrorText } from "../../lib/lado-errors";
import { cn } from "../../lib/utils";
import { SettingsRow } from "../settings/SettingsRow";
import { SettingsSection } from "../settings/SettingsSection";
import { Button } from "../ui/button";

type SkillState = "found" | "missing" | "unread";

const stateKeys: Record<SkillState, MessageKey> = {
	found: "lado.verifySkill.state.found",
	missing: "lado.verifySkill.state.missing",
	unread: "lado.verifySkill.state.unread",
};

function skillState(repo: LadoVerifySkillRepo): SkillState {
	if (repo.path) return "found";
	return repo.error ? "unread" : "missing";
}

/** The folder in a workspace; "acme/demo" from "github:acme/demo" or "gitlab:group/project@host" otherwise. */
function repoLabel(repo: LadoVerifySkillRepo): string {
	if (repo.folder) return repo.folder;
	return repo.repo.slice(repo.repo.indexOf(":") + 1).replace(/@.*$/, "");
}

export function LadoVerifySkillCard({ projectId }: { projectId: string }) {
	const { t } = useTranslation();
	const skill = useLadoVerifySkill(projectId);
	const create = useCreateLadoTask(projectId);
	// The issue each offer opened, by repository, until the base branch holds the skill.
	const [created, setCreated] = useState<Record<string, string>>({});
	const repositories = skill.data?.repositories ?? [];
	const offered = repositories.some((repo) => skillState(repo) === "missing" && !created[repo.repo]);

	const createTask = (repo: LadoVerifySkillRepo) => {
		if (create.isPending) return;
		create.mutate(
			{ repository: repo.repo, text: t("lado.verifySkill.taskText", { repo: repoLabel(repo) }) },
			{ onSuccess: (task) => setCreated((current) => ({ ...current, [repo.repo]: task.issue.ref || task.id })) },
		);
	};

	return (
		<div className="flex w-full flex-col gap-(--size-settings-section-inner-gap)" data-testid="lado-verify-skill">
			<SettingsSection title={t("lado.verifySkill.title")} description={t("lado.verifySkill.hint")} grouped={repositories.length > 0}>
				{skill.isPending ? (
					<p className="px-(--settings-row-inset) text-sm text-settings-muted" role="status">
						{t("common.loading")}
					</p>
				) : !skill.data ? (
					<p className="px-(--settings-row-inset) text-xs text-error" role="alert">
						{ladoErrorText(t, skill.error)}
					</p>
				) : repositories.length === 0 ? (
					<p className="px-(--settings-row-inset) text-sm text-settings-muted" role="status">
						{t("lado.verifySkill.none")}
					</p>
				) : (
					repositories.map((repo) => (
						<VerifySkillRow
							key={`${repo.repo}\n${repo.folder}`}
							repo={repo}
							issue={created[repo.repo]}
							creating={create.isPending && create.variables?.repository === repo.repo}
							disabled={create.isPending}
							onCreate={() => createTask(repo)}
						/>
					))
				)}
			</SettingsSection>
			{offered ? (
				<p className="px-(--settings-row-inset) text-control leading-4 text-settings-muted" data-testid="lado-verify-skill-note">
					{t("lado.verifySkill.createNote")}
				</p>
			) : null}
			{create.isError ? (
				<p role="alert" className="px-(--settings-row-inset) text-caption leading-4 text-error">
					{ladoErrorText(t, create.error)}
				</p>
			) : null}
		</div>
	);
}

function VerifySkillRow({
	repo,
	issue,
	creating,
	disabled,
	onCreate,
}: {
	repo: LadoVerifySkillRepo;
	issue?: string;
	creating: boolean;
	disabled: boolean;
	onCreate: () => void;
}) {
	const { t } = useTranslation();
	const state = skillState(repo);
	const label = repoLabel(repo);
	const description =
		state === "found" ? (
			<span className="font-mono">{repo.path}</span>
		) : state === "unread" ? (
			t("lado.verifySkill.error", { error: repo.error ?? "" })
		) : issue ? (
			t("lado.verifySkill.created", { issue })
		) : (
			t("lado.verifySkill.missingHint")
		);
	return (
		<SettingsRow
			data-testid="lado-verify-skill-repository"
			data-state={state}
			label={<span className="min-w-0 font-mono">{label}</span>}
			description={description}
		>
			<span className="flex items-center gap-2">
				<span className="flex items-center gap-1.5 text-sm text-settings-label">
					<span
						aria-hidden="true"
						className={cn(
							"size-1.5 shrink-0 rounded-full",
							state === "found" ? "bg-[var(--color-status-ready)]" : "bg-[var(--color-status-in-review)]",
						)}
					/>
					{t(stateKeys[state])}
				</span>
				{state === "missing" && !issue ? (
					<Button type="button" variant="outline" size="sm" disabled={disabled} onClick={onCreate} aria-label={t("lado.verifySkill.createFor", { repo: label })}>
						<span className="text-control">{creating ? t("lado.verifySkill.creating") : t("lado.verifySkill.create")}</span>
					</Button>
				) : null}
			</span>
		</SettingsRow>
	);
}
